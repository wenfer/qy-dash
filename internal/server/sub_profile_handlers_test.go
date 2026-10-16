package server

import (
	"net/http"
	"testing"
)

// ============================================================
// 整形方案管理端 API 测试
//
// 两条最重要的线：
//  1. 校验失败绝不能落库——方案被多个输出共享，写入一份客户端会拒绝加载的
//     配置，会一次性打挂所有引用它的订阅。
//  2. 输出绑定不存在的方案必须 400。运行期对查不到的方案是静默退回默认方案，
//     用户会看到「界面显示已绑定方案，但订阅里只有默认的两个组」。
// ============================================================

// validProfileBody 一份能通过校验的方案请求体。
func validProfileBody() map[string]any {
	return map[string]any{
		"name": "我的方案",
		"groups": []map[string]any{
			{"name": "港区", "type": "url-test", "regions": []string{"HK"},
				"url": "http://www.gstatic.com/generate_204", "interval": 300},
			{"name": "主出口", "type": "select", "includes": []string{"港区", "DIRECT"}},
		},
		"rules": []string{"GEOIP,CN,DIRECT", "MATCH,主出口"},
	}
}

func TestSubProfileCRUDAPI(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	created := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/profiles",
		validProfileBody(), http.StatusCreated)
	id, ok := created["id"].(string)
	if !ok || id == "" {
		t.Fatalf("创建响应缺少 id: %v", created)
	}
	if created["name"] != "我的方案" {
		t.Errorf("名称不符: %v", created["name"])
	}
	groups, ok := created["groups"].([]any)
	if !ok || len(groups) != 2 {
		t.Fatalf("策略组未完整返回: %v", created["groups"])
	}

	list := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/profiles", nil, http.StatusOK)
	if len(list) != 1 {
		t.Errorf("列表数量不符: %d", len(list))
	}

	got := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/profiles/"+id, nil, http.StatusOK)
	if got["id"] != id {
		t.Errorf("单查 ID 不符: %v", got)
	}

	// 全量替换语义：rules 整份换掉
	body := validProfileBody()
	body["name"] = "改名后"
	body["rules"] = []string{"MATCH,主出口"}
	updated := doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/profiles/"+id, body, http.StatusOK)
	if updated["name"] != "改名后" {
		t.Errorf("更新未生效: %v", updated)
	}
	if rules, _ := updated["rules"].([]any); len(rules) != 1 {
		t.Errorf("规则应被整份替换为 1 条: %v", updated["rules"])
	}

	doJSON(t, srv, http.MethodDelete, "/api/v1/subscriptions/profiles/"+id, nil, http.StatusOK)
	doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/profiles/"+id, nil, http.StatusNotFound)
}

func TestSubProfileAPIRejectsInvalid(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	cases := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"名称为空", func(b map[string]any) { b["name"] = "  " }},
		{"规则目标不存在", func(b map[string]any) { b["rules"] = []string{"MATCH,不存在的组"} }},
		{"规则结构错误", func(b map[string]any) { b["rules"] = []string{"DOMAIN-SUFFIX,主出口"} }},
		{"选择器正则非法", func(b map[string]any) {
			b["groups"] = []map[string]any{{"name": "坏组", "type": "select", "filter": "(["}}
			b["rules"] = []string{"MATCH,坏组"}
		}},
		{"组名重复", func(b map[string]any) {
			b["groups"] = []map[string]any{
				{"name": "重名", "type": "select"},
				{"name": "重名", "type": "select", "includes": []string{"DIRECT"}},
			}
			b["rules"] = []string{"MATCH,重名"}
		}},
		{"RULE-SET 引用未定义的规则集", func(b map[string]any) {
			b["rules"] = []string{"RULE-SET,没定义过,主出口", "MATCH,主出口"}
		}},
		{"规则集缺 URL", func(b map[string]any) {
			b["rule_providers"] = []map[string]any{{"name": "a", "type": "http", "behavior": "domain"}}
			b["rules"] = []string{"RULE-SET,a,主出口", "MATCH,主出口"}
		}},
	}

	for _, c := range cases {
		body := validProfileBody()
		c.mutate(body)
		resp := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/profiles", body, http.StatusBadRequest)
		if resp["error"] == nil || resp["error"] == "" {
			t.Errorf("%s: 应返回错误说明", c.name)
		}
	}

	// 全部被拒后库里不该留下任何方案
	list := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/profiles", nil, http.StatusOK)
	if len(list) != 0 {
		t.Errorf("校验失败的方案不得落库，实际留下 %d 份", len(list))
	}
}

// TestSubProfileUpdateRejectionDoesNotCorruptStored 校验失败的更新不得改动已存的方案。
//
// 方案被多个输出共享：写进一份客户端会拒绝加载的配置，等于一次性打挂所有
// 引用它的订阅。所以「拒绝」必须是完全没有副作用的。
func TestSubProfileUpdateRejectionDoesNotCorruptStored(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	created := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/profiles",
		validProfileBody(), http.StatusCreated)
	id := created["id"].(string)

	bad := validProfileBody()
	bad["rules"] = []string{"MATCH,不存在的组"}
	doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/profiles/"+id, bad, http.StatusBadRequest)

	after := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/profiles/"+id, nil, http.StatusOK)
	rules, _ := after["rules"].([]any)
	if len(rules) != 2 {
		t.Fatalf("原有规则应完好无损，实际 %v", after["rules"])
	}
	if rules[1] != "MATCH,主出口" {
		t.Errorf("规则被失败的更新改动了: %v", rules)
	}
}

// TestSubProfileAPIReturnsWarnings 告警必须随写入响应返回。
//
// 用户点保存的那一刻才是他最可能读提示的时候。
func TestSubProfileAPIReturnsWarnings(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	body := validProfileBody()
	// 测速组不填 url → 应有告警，但不该被拒
	body["groups"] = []map[string]any{
		{"name": "港区", "type": "url-test", "regions": []string{"HK"}},
		{"name": "主出口", "type": "select", "includes": []string{"港区", "DIRECT"}},
	}
	created := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/profiles", body, http.StatusCreated)

	warnings, ok := created["warnings"].([]any)
	if !ok || len(warnings) == 0 {
		t.Fatalf("创建响应应带上校验告警，实际 %v", created["warnings"])
	}
}

// TestSubProfileValidateEndpoint 试算接口：不落库，且配置错误也返回 200。
//
// 这里的「失败」是用户配置的问题而非请求不合法，前端要当成一份试算结果
// 展示，而不是弹接口报错。
func TestSubProfileValidateEndpoint(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	ok := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/profiles/validate",
		validProfileBody(), http.StatusOK)
	if ok["ok"] != true {
		t.Errorf("合法方案应 ok=true: %v", ok)
	}
	if ok["warnings"] == nil {
		t.Error("warnings 应为空数组而非 null —— 前端遍历 null 会崩")
	}

	bad := validProfileBody()
	bad["rules"] = []string{"MATCH,不存在的组"}
	res := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/profiles/validate",
		bad, http.StatusOK)
	if res["ok"] != false {
		t.Errorf("非法方案应 ok=false: %v", res)
	}
	if res["error"] == nil || res["error"] == "" {
		t.Errorf("应说明哪里错了: %v", res)
	}

	// 试算不得落库
	list := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/profiles", nil, http.StatusOK)
	if len(list) != 0 {
		t.Errorf("试算接口不得创建方案，实际留下 %d 份", len(list))
	}
}

// TestOutputRejectsUnknownProfile 输出绑定不存在的方案必须 400。
//
// 运行期查不到方案是静默退回默认方案的：用户会看到「界面显示已绑定方案，
// 订阅里却只有默认的两个组」，完全无从排查。
func TestOutputRejectsUnknownProfile(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	src := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "源", "url": "https://a.example.com/sub",
	}, http.StatusCreated)

	resp := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs", map[string]any{
		"name": "订阅", "format": "clash_meta",
		"source_ids": []string{src["id"].(string)},
		"profile_id": "不存在的方案",
	}, http.StatusBadRequest)
	if resp["error"] == nil {
		t.Error("应说明是哪个引用不存在")
	}
}

// TestOutputProfileBindingRoundTrip 绑定与解绑都要能往返。
func TestOutputProfileBindingRoundTrip(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	src := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "源", "url": "https://a.example.com/sub",
	}, http.StatusCreated)
	profile := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/profiles",
		validProfileBody(), http.StatusCreated)

	out := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs", map[string]any{
		"name": "订阅", "format": "clash_meta",
		"source_ids": []string{src["id"].(string)},
		"profile_id": profile["id"].(string),
	}, http.StatusCreated)
	if out["profile_id"] != profile["id"] {
		t.Fatalf("profile_id 未落库: %v", out["profile_id"])
	}

	// 传空串应能解绑，回到内置默认方案
	unbound := doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/outputs/"+out["id"].(string),
		map[string]any{"profile_id": ""}, http.StatusOK)
	if unbound["profile_id"] != "" {
		t.Errorf("传空串应解绑方案，实际 %v", unbound["profile_id"])
	}
}

// TestSubProfileDeleteUnbindsOutputs 删除方案要摘除输出的引用。
func TestSubProfileDeleteUnbindsOutputs(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	src := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "源", "url": "https://a.example.com/sub",
	}, http.StatusCreated)
	profile := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/profiles",
		validProfileBody(), http.StatusCreated)
	out := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs", map[string]any{
		"name": "订阅", "format": "clash_meta",
		"source_ids": []string{src["id"].(string)},
		"profile_id": profile["id"].(string),
	}, http.StatusCreated)

	doJSON(t, srv, http.MethodDelete, "/api/v1/subscriptions/profiles/"+profile["id"].(string),
		nil, http.StatusOK)

	after := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/outputs/"+out["id"].(string),
		nil, http.StatusOK)
	if after["profile_id"] != "" {
		t.Errorf("方案删除后输出应解绑，实际仍为 %v", after["profile_id"])
	}
}

func TestSubProfileAPIMethodAndPathGuards(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	doJSON(t, srv, http.MethodPatch, "/api/v1/subscriptions/profiles", nil, http.StatusMethodNotAllowed)
	doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/profiles/", nil, http.StatusNotFound)
	doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/profiles/some-id/unknown", nil, http.StatusNotFound)
	// validate 只接受 POST
	doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/profiles/validate", nil, http.StatusMethodNotAllowed)
}
