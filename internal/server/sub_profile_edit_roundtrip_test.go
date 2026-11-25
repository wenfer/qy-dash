package server

import (
	"net/http"
	"testing"
)

// ============================================================
// 策略组编辑回显回归测试
//
// 用户报「Google 规则编辑后保存无效，刷新页面还是编辑前的数据」。
// 这条测试覆盖完整的 POST -> PUT -> GET 链路，锁定每个可编辑字段都必须
// 原样回到前端：既验证 Google 专属组，也验证普通组，避免只修一半。
// scope_mode 曾经只存在于规则编辑器的组件本地 state，从未随方案落库，
// 是「刷新即回退」的根因之一，这里显式锁定其持久化。
// ============================================================

func groupByName(t *testing.T, groups any, name string) map[string]any {
	t.Helper()
	list, ok := groups.([]any)
	if !ok {
		t.Fatalf("groups 类型不符: %T", groups)
	}
	for _, raw := range list {
		if g, ok := raw.(map[string]any); ok && g["name"] == name {
			return g
		}
	}
	t.Fatalf("未找到策略组 %q: %v", name, groups)
	return nil
}

func assertField(t *testing.T, g map[string]any, field string, want any) {
	t.Helper()
	got := g[field]
	// omitempty 会把空串 / false 从响应里省掉；前端把这些当可选字段读，
	// 语义上等价于零值，不算丢失。
	if got == nil {
		switch want {
		case "", false:
			return
		}
	}
	if got != want {
		t.Errorf("%q.%s = %#v, want %#v", g["name"], field, got, want)
	}
}

func TestSubProfileGroupEditRoundTrip(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 初始方案：一个 Google 专属组 + 一个普通测速组
	initial := map[string]any{
		"name": "编辑回显排查",
		"groups": []map[string]any{
			{
				"name": "Google", "type": "select",
				"filter": "(?i)US", "scope_mode": "rule",
				"exclude_songzhong": true, "exclude_invalid": true,
			},
			{
				"name": "港区", "type": "url-test",
				"url": "http://www.gstatic.com/generate_204", "interval": 300,
				"filter": "(?i)HK", "scope_mode": "rule",
			},
		},
		"rules": []string{"DOMAIN-SUFFIX,google.com,Google", "MATCH,港区"},
	}
	created := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/profiles", initial, http.StatusCreated)
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatalf("创建响应缺少 id: %v", created)
	}

	// 模拟用户在编辑弹窗里改动：Google 组切到「全部节点」并加排除词、关闭送中过滤；
	// 普通组切到「仅自建」并换掉筛选条件。
	edited := map[string]any{
		"name": "编辑回显排查",
		"groups": []map[string]any{
			{
				"name": "Google", "type": "select",
				"filter": "", "exclude": "(?i)CN", "scope_mode": "all",
				"exclude_songzhong": false, "exclude_invalid": false, "include_fronting": true,
			},
			{
				"name": "港区", "type": "url-test",
				"url": "http://www.gstatic.com/generate_204", "interval": 300,
				"filter": "", "scope_mode": "self", "only_self_built": true,
			},
		},
		"rules": []string{"DOMAIN-KEYWORD,gmail,Google", "MATCH,港区"},
	}
	doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/profiles/"+id, edited, http.StatusOK)

	// 刷新页面走的就是这个 GET：所有编辑过的字段都必须还在
	got := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/profiles/"+id, nil, http.StatusOK)
	groups := got["groups"]

	g := groupByName(t, groups, "Google")
	assertField(t, g, "scope_mode", "all")
	assertField(t, g, "filter", "")
	assertField(t, g, "exclude", "(?i)CN")
	assertField(t, g, "exclude_songzhong", false)
	assertField(t, g, "exclude_invalid", false)
	assertField(t, g, "include_fronting", true)

	normal := groupByName(t, groups, "港区")
	assertField(t, normal, "scope_mode", "self")
	assertField(t, normal, "only_self_built", true)
	assertField(t, normal, "filter", "")

	rules, _ := got["rules"].([]any)
	if len(rules) != 2 || rules[0] != "DOMAIN-KEYWORD,gmail,Google" {
		t.Errorf("分流规则未按编辑结果保存: %v", rules)
	}
}
