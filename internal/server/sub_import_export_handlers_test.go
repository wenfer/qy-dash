package server

import (
	"net/http"
	"testing"
)

func TestSubExportAPI(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. 初始化 1 条规则与 1 条分流规则
	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/rules", map[string]any{
		"name":             "测试转换规则",
		"include_keywords": "HK,TW",
	}, http.StatusCreated)

	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/profiles", validProfileBody(), http.StatusCreated)

	// 2. 测试全量导出 (scope=all)
	allBundle := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/export", nil, http.StatusOK)
	rules, _ := allBundle["rules"].([]any)
	profiles, _ := allBundle["profiles"].([]any)
	if len(rules) != 1 || len(profiles) != 1 {
		t.Fatalf("全量导出数量不符: rules=%d profiles=%d", len(rules), len(profiles))
	}

	// 3. 测试仅导出规则 (scope=rules)
	ruleBundle := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/export?scope=rules", nil, http.StatusOK)
	if len(ruleBundle["rules"].([]any)) != 1 {
		t.Fatalf("仅规则导出应包含 1 条规则")
	}
	if ruleBundle["profiles"] != nil {
		t.Fatalf("仅规则导出不应包含 profiles 字段")
	}

	// 4. 测试仅导出分流规则 (scope=profiles)
	profBundle := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/export?scope=profiles", nil, http.StatusOK)
	if len(profBundle["profiles"].([]any)) != 1 {
		t.Fatalf("仅分流导出应包含 1 条分流规则")
	}
	if profBundle["rules"] != nil {
		t.Fatalf("仅分流导出不应包含 rules 字段")
	}
}

func TestSubExportAPIEmptyDB(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. 空库时全量导出 (scope=all / 默认)
	allBundle := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/export", nil, http.StatusOK)
	rules, ok1 := allBundle["rules"].([]any)
	profiles, ok2 := allBundle["profiles"].([]any)
	if !ok1 || !ok2 {
		t.Fatalf("空库时全量导出必须始终包含 rules 与 profiles 数组, got: %+v", allBundle)
	}
	if len(rules) != 0 || len(profiles) != 0 {
		t.Fatalf("空库时 rules 与 profiles 应为空数组, got rules=%d profiles=%d", len(rules), len(profiles))
	}

	// 2. 空库时仅规则导出 (scope=rules)
	ruleBundle := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/export?scope=rules", nil, http.StatusOK)
	if r, ok := ruleBundle["rules"].([]any); !ok || len(r) != 0 {
		t.Fatalf("空库时仅规则导出必须包含空的 rules 数组, got: %+v", ruleBundle)
	}
	if ruleBundle["profiles"] != nil {
		t.Fatalf("仅规则导出不应包含 profiles 字段")
	}

	// 3. 空库时仅分流导出 (scope=profiles)
	profBundle := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/export?scope=profiles", nil, http.StatusOK)
	if p, ok := profBundle["profiles"].([]any); !ok || len(p) != 0 {
		t.Fatalf("空库时仅分流导出必须包含空的 profiles 数组, got: %+v", profBundle)
	}
	if profBundle["rules"] != nil {
		t.Fatalf("仅分流导出不应包含 rules 字段")
	}
}

func TestSubImportAPIBundle(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	bundle := map[string]any{
		"rules": []map[string]any{
			{
				"name":             "导入规则A",
				"include_keywords": "HK",
				"rename_template":  "{region} - {name}",
				"script":           "function convert(nodes) { return nodes; }",
			},
			{
				"name":             "导入规则B",
				"exclude_keywords": "过期",
			},
		},
		"profiles": []map[string]any{
			validProfileBody(),
		},
	}

	resp := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/import", bundle, http.StatusOK)
	if resp["imported_rules"] != float64(2) || resp["imported_profiles"] != float64(1) {
		t.Fatalf("导入统计不符: %v", resp)
	}

	// 检查数据库记录已落库，且 filter_emoji 默认为 true
	rules := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/rules", nil, http.StatusOK)
	if len(rules) != 2 {
		t.Fatalf("转换规则列表应有 2 条，实际 %d 条", len(rules))
	}
	for _, r := range rules {
		if fe, ok := r["filter_emoji"].(bool); !ok || !fe {
			t.Fatalf("导入规则 filter_emoji 应默认为 true, got: %v", r["filter_emoji"])
		}
	}
	profs := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/profiles", nil, http.StatusOK)
	if len(profs) != 1 {
		t.Fatalf("分流规则列表应有 1 条，实际 %d 条", len(profs))
	}
}

func TestSubImportAPIArrayAndSingle(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. 导入单条转换规则
	singleRule := map[string]any{
		"name":             "单条规则",
		"include_keywords": "US",
	}
	r1 := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/import", singleRule, http.StatusOK)
	if r1["imported_rules"] != float64(1) || r1["imported_profiles"] != float64(0) {
		t.Fatalf("单条规则导入统计不符: %v", r1)
	}

	// 2. 导入单条分流规则
	singleProf := validProfileBody()
	r2 := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/import", singleProf, http.StatusOK)
	if r2["imported_profiles"] != float64(1) || r2["imported_rules"] != float64(0) {
		t.Fatalf("单条分流规则导入统计不符: %v", r2)
	}

	// 3. 导入混合数组
	mixedArray := []any{
		map[string]any{
			"name": "数组规则1",
		},
		validProfileBody(),
	}
	r3 := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/import", mixedArray, http.StatusOK)
	if r3["imported_rules"] != float64(1) || r3["imported_profiles"] != float64(1) {
		t.Fatalf("混合数组导入统计不符: %v", r3)
	}
}

func TestSubImportAPIValidationErrors(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. 空内容
	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/import", map[string]any{}, http.StatusBadRequest)

	// 2. 规则名称为空
	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/import", map[string]any{
		"name": "   ",
	}, http.StatusBadRequest)

	// 3. 规则模板占位符非法
	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/import", map[string]any{
		"name":            "坏模板",
		"rename_template": "{unknown_tag}",
	}, http.StatusBadRequest)

	// 4. 分流规则目标组不存在
	badProf := validProfileBody()
	badProf["rules"] = []string{"MATCH,不存在的组"}
	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/import", badProf, http.StatusBadRequest)

	// 验证以上错误未导致任何脏数据入库
	rules := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/rules", nil, http.StatusOK)
	if len(rules) != 0 {
		t.Fatalf("报错后不应产生任何脏规则")
	}
	profs := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/profiles", nil, http.StatusOK)
	if len(profs) != 0 {
		t.Fatalf("报错后不应产生任何脏分流规则")
	}
}
