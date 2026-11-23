package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"qy-dash/internal/aiagent"
	"qy-dash/internal/model"
)

func TestServerAIConfigAndTest(t *testing.T) {
	aiagent.AllowLoopbackForTesting = true
	defer func() { aiagent.AllowLoopbackForTesting = false }()

	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. Save config
	saveReq := model.AIAgentConfig{
		BaseURL:         "https://api.openai.com/v1",
		APIKey:          "sk-test-super-secret-key-1234",
		Model:           "gpt-4o",
		ContextWindow:   128000,
		MaxOutputTokens: 4096,
		Temperature:     0.2,
	}
	body, _ := json.Marshal(saveReq)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/config", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.handleAIConfig(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("save config returned %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Get config and check masked key
	req = httptest.NewRequest(http.MethodGet, "/api/v1/ai/config", nil)
	rec = httptest.NewRecorder()
	srv.handleAIConfig(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("get config returned %d: %s", rec.Code, rec.Body.String())
	}
	var gotCfg model.AIAgentConfig
	_ = json.Unmarshal(rec.Body.Bytes(), &gotCfg)
	if gotCfg.APIKey != "...1234" {
		t.Errorf("expected masked API key ...1234, got %s", gotCfg.APIKey)
	}
}

func TestServerMCPTokenManagement(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. Issue MCP token
	issueReq := map[string]any{
		"scope":   "readonly",
		"ttl_sec": 3600,
		"note":    "Test Token",
	}
	b, _ := json.Marshal(issueReq)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/mcp/tokens", bytes.NewReader(b))
	rec := httptest.NewRecorder()
	srv.handleAIMCPTokens(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("issue token returned %d: %s", rec.Code, rec.Body.String())
	}

	var issueResp struct {
		Token      model.AgentMCPToken `json:"token"`
		PlainToken string              `json:"plain_token"`
		MCPURL     string              `json:"mcp_url"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &issueResp)
	if issueResp.PlainToken == "" || issueResp.Token.ID == "" {
		t.Fatalf("expected plain token and token ID, got: %v", issueResp)
	}

	// 2. List MCP tokens
	req = httptest.NewRequest(http.MethodGet, "/api/v1/ai/mcp/tokens", nil)
	rec = httptest.NewRecorder()
	srv.handleAIMCPTokens(rec, req)

	var list []model.AgentMCPToken
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list) != 1 {
		t.Fatalf("expected 1 token in list, got %d", len(list))
	}

	// 3. Test public MCP endpoint using plainToken
	mcpReqBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`
	mcpReq := httptest.NewRequest(http.MethodPost, "/mcp/"+issueResp.PlainToken, bytes.NewBufferString(mcpReqBody))
	mcpRec := httptest.NewRecorder()
	srv.handleMCP(mcpRec, mcpReq)

	if mcpRec.Code != http.StatusOK {
		t.Fatalf("handleMCP returned %d: %s", mcpRec.Code, mcpRec.Body.String())
	}

	// 4. Revoke token
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/ai/mcp/tokens/"+issueResp.Token.ID, nil)
	delRec := httptest.NewRecorder()
	srv.handleAIMCPTokenByID(delRec, delReq)

	if delRec.Code != http.StatusOK {
		t.Fatalf("revoke token returned %d: %s", delRec.Code, delRec.Body.String())
	}

	// 5. Public MCP endpoint should now fail for revoked token
	mcpReq = httptest.NewRequest(http.MethodPost, "/mcp/"+issueResp.PlainToken, bytes.NewBufferString(mcpReqBody))
	mcpRec = httptest.NewRecorder()
	srv.handleMCP(mcpRec, mcpReq)

	var rpcResp struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(mcpRec.Body.Bytes(), &rpcResp)
	if rpcResp.Error == nil {
		t.Fatalf("expected revoked token to return error, got nil")
	}
}

func TestServerAIFeedback(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	fb := model.AgentFeedback{
		TraceID:   "tr_123",
		SessionID: "sess_123",
		PlanID:    "plan_123",
		Verdict:   "adopt",
		Reason:    "Perfect configuration",
	}
	b, _ := json.Marshal(fb)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/feedback", bytes.NewReader(b))
	rec := httptest.NewRecorder()
	srv.handleAIFeedback(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("handleAIFeedback returned %d: %s", rec.Code, rec.Body.String())
	}
}
