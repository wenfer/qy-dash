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
	t.Cleanup(func() {
		handler.WaitBackground()
		_ = db.Close()
	})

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

func TestMCPConfirmationTamperingAndCrossTokenIDOR(t *testing.T) {
	handler, agentRepo, roPlain, rwPlain := setupMCPTest(t)

	// Step 1: Request confirmation for a harmless create_rule action
	createPayload := map[string]any{
		"jsonrpc": "2.0",
		"id":      100,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "create_rule",
			"arguments": map[string]any{
				"name": "合法规则A",
			},
		},
	}
	bodyBytes, _ := json.Marshal(createPayload)
	req := httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec := httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	var callResp struct {
		Result struct {
			ConfirmID string `json:"confirm_id"`
		} `json:"result"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &callResp)
	confirmID := callResp.Result.ConfirmID
	if confirmID == "" {
		t.Fatalf("expected non-empty confirm_id")
	}

	// IDOR check: readonly/other token must NOT inspect another token's confirmation
	getReqBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      101,
		"method":  "confirmations/get",
		"params":  map[string]any{"confirm_id": confirmID},
	})
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+roPlain, bytes.NewBuffer(getReqBody))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, roPlain)
	var getResp JSONRPCResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &getResp)
	if getResp.Error == nil {
		t.Fatalf("expected confirmations/get with different token to fail, got success")
	}

	if err := agentRepo.ApproveConfirmation(confirmID); err != nil {
		t.Fatalf("ApproveConfirmation failed: %v", err)
	}

	// Tamper 1: swap tool name from create_rule to apply_plan
	tamperToolPayload := map[string]any{
		"jsonrpc": "2.0",
		"id":      102,
		"method":  "tools/call",
		"params": map[string]any{
			"name":       "apply_plan",
			"confirm_id": confirmID,
			"arguments": map[string]any{
				"name": "合法规则A",
			},
		},
	}
	bodyBytes, _ = json.Marshal(tamperToolPayload)
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)
	var tamperResp1 JSONRPCResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &tamperResp1)
	if tamperResp1.Error == nil {
		t.Fatalf("expected tool name swap with approved confirm_id to be rejected")
	}

	// Tamper 2: keep tool name create_rule, alter arguments
	tamperArgsPayload := map[string]any{
		"jsonrpc": "2.0",
		"id":      103,
		"method":  "tools/call",
		"params": map[string]any{
			"name":       "create_rule",
			"confirm_id": confirmID,
			"arguments": map[string]any{
				"name": "被篡改的恶意规则",
			},
		},
	}
	bodyBytes, _ = json.Marshal(tamperArgsPayload)
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)
	var tamperResp2 JSONRPCResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &tamperResp2)
	if tamperResp2.Error == nil {
		t.Fatalf("expected argument tampering with approved confirm_id to be rejected")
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

	// Read schemas and current profile
	for _, uri := range []string{"qydash://schema/profile", "qydash://schema/rule", "qydash://schema/output", "qydash://profile/current"} {
		reqBody = `{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"` + uri + `"}}`
		req = httptest.NewRequest(http.MethodPost, "/mcp/"+roPlain, bytes.NewBufferString(reqBody))
		rec = httptest.NewRecorder()
		handler.HandleMCPRequest(rec, req, roPlain)
		_ = json.Unmarshal(rec.Body.Bytes(), &resReadResp)
		if resReadResp.Error != nil {
			t.Fatalf("resources/read %s failed: %v", uri, resReadResp.Error)
		}
	}
}

func TestMCPStandaloneWriteToolsConfirmation(t *testing.T) {
	handler, agentRepo, _, rwPlain := setupMCPTest(t)

	// Step 1: Call standalone write tool create_profile without confirm_id
	createProfilePayload := map[string]any{
		"jsonrpc": "2.0",
		"id":      20,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "create_profile",
			"arguments": map[string]any{
				"name": "MCP精简分流",
				"groups": []map[string]any{
					{
						"name":     "🚀 节点选择",
						"type":     "select",
						"includes": []string{"DIRECT", "REJECT"},
					},
					{
						"name":              "🤖 AI服务",
						"type":              "url-test",
						"scope_mode":        "rule",
						"filter":            "美国|US",
						"exclude_songzhong": true,
						"url":               "http://www.gstatic.com/generate_204",
						"interval":          300,
						"tolerance":         50,
					},
				},
				"rules": []string{
					"DOMAIN-SUFFIX,openai.com,🤖 AI服务",
					"MATCH,🚀 节点选择",
				},
			},
		},
	}
	bodyBytes, _ := json.Marshal(createProfilePayload)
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
		t.Fatalf("expected pending_confirmation, got %s", callResp.Result.Status)
	}
	confirmID := callResp.Result.ConfirmID

	// Step 2: Approve confirmation in agentRepo
	if err := agentRepo.ApproveConfirmation(confirmID); err != nil {
		t.Fatalf("ApproveConfirmation failed: %v", err)
	}

	// Step 3: Re-call create_profile with confirm_id passed inside arguments (standard LLM MCP pattern)
	argsMap := createProfilePayload["params"].(map[string]any)["arguments"].(map[string]any)
	argsMap["confirm_id"] = confirmID
	bodyBytes, _ = json.Marshal(createProfilePayload)
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	var successResp struct {
		Result struct {
			Status  string `json:"status"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *JSONRPCError `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &successResp)
	if successResp.Error != nil {
		t.Fatalf("expected standalone create_profile to succeed, got error: %v", successResp.Error)
	}
	if successResp.Result.Status != "success" {
		t.Fatalf("expected status=success, got %s", successResp.Result.Status)
	}

	// Step 4: Verify via inspect_profile
	inspectPayload := map[string]any{
		"jsonrpc": "2.0",
		"id":      21,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "inspect_profile",
			"arguments": map[string]any{
				"profile_id": "MCP精简分流",
			},
		},
	}
	bodyBytes, _ = json.Marshal(inspectPayload)
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	var inspectResp struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *JSONRPCError `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &inspectResp)
	if inspectResp.Error != nil || len(inspectResp.Result.Content) == 0 {
		t.Fatalf("inspect_profile failed: %v", inspectResp.Error)
	}
	var inspectData struct {
		Name   string           `json:"name"`
		Groups []map[string]any `json:"groups"`
		Rules  []string         `json:"rules"`
	}
	_ = json.Unmarshal([]byte(inspectResp.Result.Content[0].Text), &inspectData)
	if inspectData.Name != "MCP精简分流" || len(inspectData.Groups) != 2 || len(inspectData.Rules) != 2 {
		t.Fatalf("inspect_profile returned unexpected data: %+v", inspectData)
	}

	// Step 5: Update the profile with update_profile
	updatePayload := map[string]any{
		"jsonrpc": "2.0",
		"id":      22,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "update_profile",
			"arguments": map[string]any{
				"id":   "MCP精简分流",
				"name": "MCP精简分流-更新版",
				"rules": []string{
					"DOMAIN-SUFFIX,google.com,DIRECT",
					"MATCH,🚀 节点选择",
				},
			},
		},
	}
	bodyBytes, _ = json.Marshal(updatePayload)
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	_ = json.Unmarshal(rec.Body.Bytes(), &callResp)
	if callResp.Result.Status != "pending_confirmation" {
		t.Fatalf("expected update_profile to return pending_confirmation, got %s", callResp.Result.Status)
	}
	updateConfirmID := callResp.Result.ConfirmID

	_ = agentRepo.ApproveConfirmation(updateConfirmID)

	updateArgsMap := updatePayload["params"].(map[string]any)["arguments"].(map[string]any)
	updateArgsMap["confirm_id"] = updateConfirmID
	bodyBytes, _ = json.Marshal(updatePayload)
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	_ = json.Unmarshal(rec.Body.Bytes(), &successResp)
	if successResp.Error != nil || successResp.Result.Status != "success" {
		t.Fatalf("update_profile failed after confirmation: %v", successResp.Error)
	}

	// Step 6: Verify updated profile
	inspectPayload["params"].(map[string]any)["arguments"] = map[string]any{"profile_id": "MCP精简分流-更新版"}
	bodyBytes, _ = json.Marshal(inspectPayload)
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	_ = json.Unmarshal(rec.Body.Bytes(), &inspectResp)
	if inspectResp.Error != nil {
		t.Fatalf("inspect updated profile failed: %v", inspectResp.Error)
	}
	_ = json.Unmarshal([]byte(inspectResp.Result.Content[0].Text), &inspectData)
	if inspectData.Name != "MCP精简分流-更新版" || len(inspectData.Rules) != 2 || inspectData.Rules[0] != "DOMAIN-SUFFIX,google.com,DIRECT" {
		t.Fatalf("expected updated rules, got: %+v", inspectData)
	}
}

func TestMCPOutputInspectionAndUpdate(t *testing.T) {
	handler, agentRepo, _, rwPlain := setupMCPTest(t)

	// Step 1: Create an output via create_output tool
	createPayload := map[string]any{
		"jsonrpc": "2.0",
		"id":      30,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "create_output",
			"arguments": map[string]any{
				"name":       "测试输出订阅",
				"format":     "clash",
				"source_ids": []string{"src-dummy"},
			},
		},
	}
	bodyBytes, _ := json.Marshal(createPayload)
	req := httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec := httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	var callResp struct {
		Result struct {
			Status    string `json:"status"`
			ConfirmID string `json:"confirm_id"`
		} `json:"result"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &callResp)
	if callResp.Result.Status != "pending_confirmation" {
		t.Fatalf("expected pending_confirmation, got %s", callResp.Result.Status)
	}
	confirmID := callResp.Result.ConfirmID

	_ = agentRepo.ApproveConfirmation(confirmID)

	argsMap := createPayload["params"].(map[string]any)["arguments"].(map[string]any)
	argsMap["confirm_id"] = confirmID
	bodyBytes, _ = json.Marshal(createPayload)
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	var successResp struct {
		Result struct {
			Status string `json:"status"`
			SubURL string `json:"sub_url"`
		} `json:"result"`
		Error *JSONRPCError `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &successResp)
	if successResp.Error != nil || successResp.Result.Status != "success" {
		t.Fatalf("create_output failed: %v", successResp.Error)
	}
	if successResp.Result.SubURL == "" {
		t.Fatalf("expected sub_url in response")
	}

	// Step 2: Call inspect_output
	inspectPayload := map[string]any{
		"jsonrpc": "2.0",
		"id":      31,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "inspect_output",
			"arguments": map[string]any{
				"output_id": "测试输出订阅",
			},
		},
	}
	bodyBytes, _ = json.Marshal(inspectPayload)
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	var inspectResp struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *JSONRPCError `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &inspectResp)
	if inspectResp.Error != nil || len(inspectResp.Result.Content) == 0 {
		t.Fatalf("inspect_output failed: %v", inspectResp.Error)
	}
	var outDetail struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Format string `json:"format"`
		SubURL string `json:"sub_url"`
	}
	_ = json.Unmarshal([]byte(inspectResp.Result.Content[0].Text), &outDetail)
	if outDetail.Name != "测试输出订阅" || outDetail.Format != "clash" || outDetail.SubURL == "" {
		t.Fatalf("unexpected output detail: %+v", outDetail)
	}

	// Step 3: Update output via update_output
	updatePayload := map[string]any{
		"jsonrpc": "2.0",
		"id":      32,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "update_output",
			"arguments": map[string]any{
				"id":     outDetail.ID,
				"name":   "测试输出订阅-更新版",
				"format": "singbox",
			},
		},
	}
	bodyBytes, _ = json.Marshal(updatePayload)
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	_ = json.Unmarshal(rec.Body.Bytes(), &callResp)
	updateConfirmID := callResp.Result.ConfirmID
	_ = agentRepo.ApproveConfirmation(updateConfirmID)

	updateArgs := updatePayload["params"].(map[string]any)["arguments"].(map[string]any)
	updateArgs["confirm_id"] = updateConfirmID
	bodyBytes, _ = json.Marshal(updatePayload)
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	_ = json.Unmarshal(rec.Body.Bytes(), &successResp)
	if successResp.Error != nil || successResp.Result.Status != "success" {
		t.Fatalf("update_output failed: %v", successResp.Error)
	}

	// Step 4: Verify with inspect_output
	inspectPayload["params"].(map[string]any)["arguments"] = map[string]any{"output_id": outDetail.ID}
	bodyBytes, _ = json.Marshal(inspectPayload)
	req = httptest.NewRequest(http.MethodPost, "/mcp/"+rwPlain, bytes.NewBuffer(bodyBytes))
	rec = httptest.NewRecorder()
	handler.HandleMCPRequest(rec, req, rwPlain)

	_ = json.Unmarshal(rec.Body.Bytes(), &inspectResp)
	_ = json.Unmarshal([]byte(inspectResp.Result.Content[0].Text), &outDetail)
	if outDetail.Name != "测试输出订阅-更新版" || outDetail.Format != "singbox" {
		t.Fatalf("expected updated output name and format, got: %+v", outDetail)
	}
}
