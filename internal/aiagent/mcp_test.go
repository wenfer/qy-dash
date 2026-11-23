package aiagent

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
	"qy-dash/internal/subscriber"
)

func setupMCPTest(t *testing.T) (*MCPHandler, *store.AgentRepository, string, string) {
	tempDir := t.TempDir()
	db, err := store.InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}

	settingsRepo := store.NewSettingsRepository(db)
	agentRepo := store.NewAgentRepository(db, settingsRepo)
	crypto, _ := config.NewCryptoService(filepath.Join(tempDir, "master.key"))

	srcRepo := store.NewSubscriptionSourceRepo(db, crypto)
	ruleRepo := store.NewConversionRuleRepo(db)
	profileRepo := store.NewSubProfileRepo(db)
	outputRepo := store.NewSubscriptionOutputRepo(db)
	cacheRepo := store.NewSubCacheRepo(db)
	mgr := subscriber.NewManager(srcRepo, ruleRepo, outputRepo, cacheRepo, nil, profileRepo)

	registry := NewSkillRegistry(mgr, srcRepo, ruleRepo, profileRepo, outputRepo, crypto)
	handler := NewMCPHandler(agentRepo, registry)

	// Create a readonly token
	roPlain := "test-readonly-token-32-chars-long-12345678"
	roHash := sha256.Sum256([]byte(roPlain))
	roToken := &model.AgentMCPToken{
		ID:          "token-ro",
		UserID:      "admin",
		TokenPrefix: roPlain[:8],
		TokenHash:   hex.EncodeToString(roHash[:]),
		Scope:       "readonly",
		TTLSec:      3600,
		ExpiresAt:   time.Now().UTC().Add(time.Hour),
	}
	_ = agentRepo.CreateMCPToken(roToken)

	// Create a readwrite token
	rwPlain := "test-readwrite-token-32-chars-long-12345678"
	rwHash := sha256.Sum256([]byte(rwPlain))
	rwToken := &model.AgentMCPToken{
		ID:          "token-rw",
		UserID:      "admin",
		TokenPrefix: rwPlain[:8],
		TokenHash:   hex.EncodeToString(rwHash[:]),
		Scope:       "readwrite",
		TTLSec:      3600,
		ExpiresAt:   time.Now().UTC().Add(time.Hour),
	}
	_ = agentRepo.CreateMCPToken(rwToken)

	return handler, agentRepo, roPlain, rwPlain
}

func TestMCPInitializeAndToolsList(t *testing.T) {
	handler, _, roPlain, rwPlain := setupMCPTest(t)

	// Test initialize
	reqBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`
	req := httptest.NewRequest(http.MethodPost, "/mcp/"+roPlain, bytes.NewBufferString(reqBody))
	rec := httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, roPlain)

	if rec.Code != http.StatusOK {
		t.Fatalf("initialize returned code %d, body: %s", rec.Code, rec.Body.String())
	}

	var resp JSONRPCResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Error != nil {
		t.Fatalf("initialize returned RPC error: %v", resp.Error)
	}

	// Test tools/list with readonly token: only readonly tools
	reqBody = `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+roPlain, bytes.NewBufferString(reqBody))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, roPlain)

	var toolsResp struct {
		JSONRPC string `json:"jsonrpc"`
		Result  struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &toolsResp)
	for _, tool := range toolsResp.Result.Tools {
		if tool.Name == "create_source" || tool.Name == "apply_plan" {
			t.Errorf("readonly token should NOT expose write tool %s", tool.Name)
		}
	}

	// Test tools/list with readwrite token: contains write tools
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBufferString(reqBody))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	_ = json.Unmarshal(rec.Body.Bytes(), &toolsResp)
	foundApplyPlan := false
	for _, tool := range toolsResp.Result.Tools {
		if tool.Name == "apply_plan" {
			foundApplyPlan = true
			break
		}
	}
	if !foundApplyPlan {
		t.Errorf("readwrite token should expose apply_plan tool")
	}
}

func TestMCPDoubleConfirmation(t *testing.T) {
	handler, agentRepo, _, rwPlain := setupMCPTest(t)

	// Step 1: Call write tool apply_plan without confirm_id -> should return status=pending_confirmation
	callPayload := map[string]any{
		"jsonrpc": "2.0",
		"id":      10,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "apply_plan",
			"arguments": map[string]any{
				"plan": map[string]any{
					"plan_id": "test_plan",
					"summary": "创建规则",
					"steps": []map[string]any{
						{
							"seq":        1,
							"skill":      "create_rule",
							"params":     map[string]any{"name": "MCP规则"},
							"reason":     "测试",
							"impact":     "new",
							"reversible": true,
						},
					},
				},
			},
		},
	}
	bodyBytes, _ := json.Marshal(callPayload)
	req := httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec := httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	var callResp struct {
		Result struct {
			Status    string `json:"status"`
			ConfirmID string `json:"confirm_id"`
		} `json:"result"`
		Error *JSONRPCError `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &callResp)
	if callResp.Error != nil {
		t.Fatalf("expected pending confirmation, got error: %v", callResp.Error)
	}
	if callResp.Result.Status != "pending_confirmation" {
		t.Fatalf("expected pending_confirmation status, got %s", callResp.Result.Status)
	}
	confirmID := callResp.Result.ConfirmID
	if confirmID == "" {
		t.Fatalf("expected non-empty confirm_id")
	}

	// Step 2: Retry with unapproved confirm_id -> must fail
	callPayload["params"].(map[string]any)["confirm_id"] = confirmID
	bodyBytes, _ = json.Marshal(callPayload)
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	var retryResp JSONRPCResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &retryResp)
	if retryResp.Error == nil {
		t.Fatalf("expected error submitting unapproved confirm_id, got success")
	}

	// Step 3: Admin approves the confirmation in UI
	if err := agentRepo.ApproveConfirmation(confirmID); err != nil {
		t.Fatalf("ApproveConfirmation failed: %v", err)
	}

	// Step 4: Retry with approved confirm_id -> must succeed
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	var successResp JSONRPCResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &successResp)
	if successResp.Error != nil {
		t.Fatalf("expected write to succeed after approval, got error: %v", successResp.Error)
	}

	// Step 5: Replay attack with same confirm_id -> must be rejected (cannot replay)
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	var replayResp JSONRPCResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &replayResp)
	if replayResp.Error == nil {
		t.Fatalf("expected replay attack to fail, got success")
	}
}

func TestMCPPromptsAndResources(t *testing.T) {
	handler, _, roPlain, _ := setupMCPTest(t)

	// 1. Prompts list & get
	reqBody := `{"jsonrpc":"2.0","id":1,"method":"prompts/list","params":{}}`
	req := httptest.NewRequest(http.MethodPost, "/mcp/"+roPlain, bytes.NewBufferString(reqBody))
	rec := httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, roPlain)

	var promptsResp struct {
		Result struct {
			Prompts []struct {
				Name string `json:"name"`
			} `json:"prompts"`
		} `json:"result"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &promptsResp)
	if len(promptsResp.Result.Prompts) == 0 {
		t.Fatalf("expected prompts to be returned")
	}

	// 2. Resources list & read
	reqBody = `{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"qydash://capabilities"}}`
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+roPlain, bytes.NewBufferString(reqBody))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, roPlain)

	var resReadResp JSONRPCResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resReadResp)
	if resReadResp.Error != nil {
		t.Fatalf("resources/read returned error: %v", resReadResp.Error)
	}
}
