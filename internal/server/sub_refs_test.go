package server

import (
	"net/http"
	"testing"
)

// ============================================================
// 订阅输出引用存在性校验测试
//
// 缺陷：输出的 source_ids / rule_ids 不做存在性校验，而运行期对查不到的
// 引用是「静默跳过」——前端传错一个 UUID，订阅会成功返回 200 但少了节点，
// 用户完全无从排查。
//
// 修复：创建/更新输出时校验引用存在；删除源时与删除规则对称地清理引用。
// ============================================================

// TestOutputRejectsUnknownSourceReference 确认引用不存在的源会被拒绝。
func TestOutputRejectsUnknownSourceReference(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs", map[string]any{
		"name":       "引用不存在的源",
		"format":     "v2ray",
		"source_ids": []string{"根本不存在的source-id"},
	}, http.StatusBadRequest)

	list := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/outputs", nil, http.StatusOK)
	if len(list) != 0 {
		t.Fatalf("校验失败的输出不应落库, got %d 条", len(list))
	}
}

// TestOutputRejectsUnknownRuleReference 确认引用不存在的规则会被拒绝。
func TestOutputRejectsUnknownRuleReference(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	src := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "源", "url": "https://a.example.com/sub",
	}, http.StatusCreated)

	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs", map[string]any{
		"name":       "引用不存在的规则",
		"format":     "v2ray",
		"source_ids": []string{src["id"].(string)},
		"rule_ids":   []string{"不存在的规则ID"},
	}, http.StatusBadRequest)

	list := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/outputs", nil, http.StatusOK)
	if len(list) != 0 {
		t.Fatalf("校验失败的输出不应落库, got %d 条", len(list))
	}
}

// TestOutputUpdateValidatesFinalReferences 确认更新时校验的是「最终生效」的引用。
func TestOutputUpdateValidatesFinalReferences(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	src := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "源", "url": "https://a.example.com/sub",
	}, http.StatusCreated)
	out := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs", map[string]any{
		"name": "输出", "format": "v2ray", "source_ids": []string{src["id"].(string)},
	}, http.StatusCreated)
	outID := out["id"].(string)

	// 改成不存在的源 → 拒绝
	doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/outputs/"+outID, map[string]any{
		"source_ids": []string{"不存在的源"},
	}, http.StatusBadRequest)

	// 原有引用不应被这次失败请求改动
	after := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/outputs/"+outID, nil, http.StatusOK)
	ids, _ := after["source_ids"].([]any)
	if len(ids) != 1 || ids[0] != src["id"] {
		t.Fatalf("校验失败后原有引用被改动: %v", after["source_ids"])
	}

	// 只改名字（沿用原引用）→ 应成功
	doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/outputs/"+outID, map[string]any{
		"name": "改名",
	}, http.StatusOK)
}

// TestOutputAcceptsValidReferences 是对照用例：合法引用不应被误拒。
func TestOutputAcceptsValidReferences(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	src := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "源", "url": "https://a.example.com/sub",
	}, http.StatusCreated)
	rule := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/rules", map[string]any{
		"name": "规则",
	}, http.StatusCreated)

	out := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs", map[string]any{
		"name": "合法输出", "format": "v2ray",
		"source_ids": []string{src["id"].(string)},
		"rule_ids":   []string{rule["id"].(string)},
	}, http.StatusCreated)
	if out["id"] == nil {
		t.Fatalf("合法引用不应被拒绝: %v", out)
	}

	// 空引用也是合法的（不挂任何源/规则）
	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs", map[string]any{
		"name": "空引用输出", "format": "v2ray",
	}, http.StatusCreated)
}

// TestDeletingSourceCleansOutputReferences 确认删除源会清理输出中的引用，
// 与删除规则的处理保持对称。
func TestDeletingSourceCleansOutputReferences(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	srcA := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "源A", "url": "https://a.example.com/sub",
	}, http.StatusCreated)
	srcB := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "源B", "url": "https://b.example.com/sub",
	}, http.StatusCreated)
	out := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs", map[string]any{
		"name":       "输出",
		"format":     "v2ray",
		"source_ids": []string{srcA["id"].(string), srcB["id"].(string)},
	}, http.StatusCreated)

	doJSON(t, srv, http.MethodDelete, "/api/v1/subscriptions/sources/"+srcA["id"].(string), nil, http.StatusOK)

	after := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/outputs/"+out["id"].(string), nil, http.StatusOK)
	ids, _ := after["source_ids"].([]any)
	if len(ids) != 1 || ids[0] != srcB["id"] {
		t.Fatalf("删除源后应仅保留其他引用, got %v（期望保留 %v）", after["source_ids"], srcB["id"])
	}
}

// TestValidateOutputReferencesHelper 直接覆盖校验助手的边界。
func TestValidateOutputReferencesHelper(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	src := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "源", "url": "https://a.example.com/sub",
	}, http.StatusCreated)
	rule := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/rules", map[string]any{
		"name": "规则",
	}, http.StatusCreated)

	if err := srv.validateOutputReferences(nil, nil, ""); err != nil {
		t.Fatalf("空引用应合法: %v", err)
	}
	if err := srv.validateOutputReferences(
		[]string{src["id"].(string)}, []string{rule["id"].(string)}, ""); err != nil {
		t.Fatalf("合法引用应通过: %v", err)
	}
	if err := srv.validateOutputReferences([]string{"nope"}, nil, ""); err == nil {
		t.Fatalf("不存在的源应被拒绝")
	}
	if err := srv.validateOutputReferences(nil, []string{"nope"}, ""); err == nil {
		t.Fatalf("不存在的规则应被拒绝")
	}
	if err := srv.validateOutputReferences([]string{""}, nil, ""); err == nil {
		t.Fatalf("空字符串 ID 应被拒绝")
	}
	if err := srv.validateOutputReferences([]string{"   "}, nil, ""); err == nil {
		t.Fatalf("空白 ID 应被拒绝")
	}
	// 分流规则：空串合法（用内置默认规则），不存在的 ID 必须被拒
	if err := srv.validateOutputReferences(nil, nil, "   "); err != nil {
		t.Fatalf("空白方案 ID 应被当作未绑定: %v", err)
	}
	if err := srv.validateOutputReferences(nil, nil, "nope"); err == nil {
		t.Fatalf("不存在的分流规则应被拒绝")
	}
}
