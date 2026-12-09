package aiagent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
	"qy-dash/internal/subscriber"
)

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
