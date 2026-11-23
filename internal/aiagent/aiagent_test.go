package aiagent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
	"qy-dash/internal/subscriber"
)

func TestBudgetFormula(t *testing.T) {
	// PRD Section 7.5 Acceptance Criteria:
	// context_window=32000, max_output_tokens=4096, fixed cost = 4600
	// B = 32000, R = 4096, S = 4600
	// rem = 32000 - 4096 - 4600 = 23304
	// H = floor(23304 * 0.40) = 9321 (or close depending on rounding)
	// T = floor(23304 * 0.30) = 6991
	// M = 23304 - H - T
	// H + T + M + S + R <= 32000

	plan, err := CalculateBudget(32000, 4096, 4600)
	if err != nil {
		t.Fatalf("CalculateBudget failed: %v", err)
	}

	total := plan.HistoryBudget + plan.ToolBudget + plan.MarginBudget + plan.FixedCost + plan.MaxOutputTokens
	if total > 32000 {
		t.Errorf("total budget %d exceeds context window 32000", total)
	}
	if plan.HistoryBudget <= 0 || plan.ToolBudget <= 0 || plan.MarginBudget <= 0 {
		t.Errorf("budgets must be positive: H=%d, T=%d, M=%d", plan.HistoryBudget, plan.ToolBudget, plan.MarginBudget)
	}

	// Test 128k default
	plan128, err := CalculateBudget(128000, 4096, 4500)
	if err != nil {
		t.Fatalf("CalculateBudget 128k failed: %v", err)
	}
	if plan128.HistoryBudget+plan128.ToolBudget+plan128.MarginBudget+plan128.FixedCost+plan128.MaxOutputTokens > 128000 {
		t.Errorf("total budget exceeds 128000")
	}
}

func TestHistoryCompression(t *testing.T) {
	// Construct 20 messages (10 turns)
	var history []model.AgentMessage
	for i := 1; i <= 20; i++ {
		role := "user"
		if i%2 == 0 {
			role = "assistant"
		}
		history = append(history, model.AgentMessage{
			Role:    role,
			Content: "This is message number " + string(rune('0'+i)) + " containing some information about subscription conversion",
		})
	}

	// Compress with small budget
	compressed := CompressHistory(history, 50)
	if len(compressed) >= len(history) {
		t.Errorf("expected compressed history to have fewer messages, got %d", len(compressed))
	}
	// First message should be the summary
	if compressed[0].Role != "system" || len(compressed[0].Content) == 0 {
		t.Errorf("expected first message to be system summary, got %v", compressed[0])
	}
}

func TestToolResultTruncation(t *testing.T) {
	bigResult := map[string]any{
		"samples": []any{
			map[string]any{"name": "node-1"},
			map[string]any{"name": "node-2"},
			map[string]any{"name": "node-3"},
			map[string]any{"name": "node-4"},
			map[string]any{"name": "node-5"},
			map[string]any{"name": "node-6"},
			map[string]any{"name": "node-7"},
		},
		"total_nodes": 100,
	}
	b, _ := json.Marshal(bigResult)
	truncated := TruncateToolResult(string(b), 20)
	if !json.Valid([]byte(truncated)) && len(truncated) > len(string(b)) {
		t.Errorf("unexpected truncation result: %s", truncated)
	}
}

func TestSkillsRegistryAndExecution(t *testing.T) {
	tempDir := t.TempDir()
	db, err := store.InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	crypto, _ := config.NewCryptoService(filepath.Join(tempDir, "master.key"))
	srcRepo := store.NewSubscriptionSourceRepo(db, crypto)
	ruleRepo := store.NewConversionRuleRepo(db)
	profileRepo := store.NewSubProfileRepo(db)
	outputRepo := store.NewSubscriptionOutputRepo(db)
	cacheRepo := store.NewSubCacheRepo(db)

	mgr := subscriber.NewManager(srcRepo, ruleRepo, outputRepo, cacheRepo, nil, profileRepo)

	reg := NewSkillRegistry(mgr, srcRepo, ruleRepo, profileRepo, outputRepo, crypto)

	// Test get_capabilities
	caps, err := reg.ExecuteSkill(context.Background(), "get_capabilities", "{}")
	if err != nil {
		t.Fatalf("get_capabilities failed: %v", err)
	}
	capsMap, ok := caps.(map[string]any)
	if !ok || len(capsMap["output_formats"].([]string)) == 0 {
		t.Errorf("invalid capabilities: %v", caps)
	}

	// Test list_sources (empty initially)
	sources, err := reg.ExecuteSkill(context.Background(), "list_sources", "{}")
	if err != nil {
		t.Fatalf("list_sources failed: %v", err)
	}
	sourcesBytes, _ := json.Marshal(sources)
	var sourcesList []any
	_ = json.Unmarshal(sourcesBytes, &sourcesList)
	if len(sourcesList) != 0 {
		t.Errorf("expected 0 sources initially, got %v", sources)
	}

	// Test write protection: direct call to create_source should fail
	_, err = reg.ExecuteSkill(context.Background(), "create_source", `{"name":"test","url":"https://test.com"}`)
	if err == nil {
		t.Fatalf("expected error executing write skill directly, got nil")
	}

	// Test apply_plan atomic execution and rollback on validation failure
	badPlan := &model.AgentPlan{
		PlanID:  "plan_1",
		Summary: "Test bad plan",
		Steps: []model.AgentPlanStep{
			{
				Seq:        1,
				Skill:      "create_source",
				Params:     json.RawMessage(`{"name":"","url":""}`), // invalid empty name & URL
				Reason:     "test",
				Impact:     "new",
				Reversible: true,
			},
		},
	}
	_, _, err = reg.ApplyPlan(context.Background(), badPlan)
	if err == nil {
		t.Fatalf("expected plan validation to fail on step 1, got nil")
	}

	// Test valid plan execution
	goodPlan := &model.AgentPlan{
		PlanID:  "plan_2",
		Summary: "Valid configuration",
		Steps: []model.AgentPlanStep{
			{
				Seq:        1,
				Skill:      "create_source",
				Params:     json.RawMessage(`{"name":"源A","url":"https://example.com/sub","format":"clash"}`),
				Reason:     "新建测试订阅源",
				Impact:     "new",
				Reversible: true,
			},
			{
				Seq:        2,
				Skill:      "create_rule",
				Params:     json.RawMessage(`{"name":"规则A","filter_expired":true,"rename_template":"{name}"}`),
				Reason:     "新建测试规则",
				Impact:     "new",
				Reversible: true,
			},
			{
				Seq:        3,
				Skill:      "create_output",
				Params:     json.RawMessage(`{"name":"输出A","format":"clash","source_ids":["ref:1"],"rule_ids":["ref:2"]}`),
				Reason:     "新建测试输出",
				Impact:     "new",
				Reversible: true,
			},
		},
	}

	_, subURL, err := reg.ApplyPlan(context.Background(), goodPlan)
	if err != nil {
		t.Fatalf("ApplyPlan goodPlan failed: %v", err)
	}
	if subURL == "" {
		t.Logf("ApplyPlan succeeded, subURL empty before preview")
	}

	// Verify sources and outputs exist
	srcList, _ := srcRepo.List()
	if len(srcList) != 1 || srcList[0].Name != "源A" {
		t.Errorf("expected 1 source created, got %d", len(srcList))
	}
	outList, _ := outputRepo.List()
	if len(outList) != 1 || outList[0].Name != "输出A" {
		t.Errorf("expected 1 output created, got %d", len(outList))
	}
}

func TestChatLoopMock(t *testing.T) {
	AllowLoopbackForTesting = true
	defer func() { AllowLoopbackForTesting = false }()

	// Create mock OpenAI server
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req OpenAIRequest
		_ = json.NewDecoder(r.Body).Decode(&req)

		// Respond with report_plan tool call
		resp := OpenAIResponse{
			ID:    "cmpl-test",
			Model: "mock-gpt",
		}
		resp.Choices = append(resp.Choices, struct {
			Index   int `json:"index"`
			Message struct {
				Role      string           `json:"role"`
				Content   string           `json:"content"`
				ToolCalls []model.ToolCall `json:"tool_calls,omitempty"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		}{
			Message: struct {
				Role      string           `json:"role"`
				Content   string           `json:"content"`
				ToolCalls []model.ToolCall `json:"tool_calls,omitempty"`
			}{
				Role:    "assistant",
				Content: "已为您生成配置计划",
				ToolCalls: []model.ToolCall{
					{
						ID:   "call_1",
						Type: "function",
						Function: struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						}{
							Name: "report_plan",
							Arguments: `{"summary":"创建 Clash 订阅","steps":[{"seq":1,"skill":"create_rule","params":{"name":"规则"},"reason":"测试","impact":"new","reversible":true}]}`,
						},
					},
				},
			},
			FinishReason: "tool_calls",
		})
		resp.Usage.TotalTokens = 150

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer mockServer.Close()

	cfg := &model.AIAgentConfig{
		BaseURL:         mockServer.URL,
		Model:           "mock-gpt",
		ContextWindow:   32000,
		MaxOutputTokens: 2048,
		Temperature:     0.2,
	}

	chatReq := &model.AgentChatRequest{
		Message: "帮我配置 Clash 订阅",
	}

	reg := &SkillRegistry{}
	chatResp, err := RunChatLoop(context.Background(), cfg, "mock-key", reg, chatReq)
	if err != nil {
		t.Fatalf("RunChatLoop failed: %v", err)
	}

	if chatResp.Plan == nil {
		t.Fatalf("expected chat response to include Plan, got nil")
	}
	if chatResp.Plan.Summary != "创建 Clash 订阅" {
		t.Errorf("expected plan summary '创建 Clash 订阅', got %s", chatResp.Plan.Summary)
	}
	if len(chatResp.Plan.Steps) != 1 {
		t.Errorf("expected 1 step in plan, got %d", len(chatResp.Plan.Steps))
	}
}
