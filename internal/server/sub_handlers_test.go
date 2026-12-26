package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/subscriber"
)

// testFetcherAllowLoopback 放行 loopback 的取源器，便于测试驱动 httptest 上游。
// 生产代码一律使用 subscriber.NewFetcher()（含完整 SSRF 防护）。
func testFetcherAllowLoopback() *subscriber.Fetcher {
	return subscriber.NewFetcherWithIPGuard(func(ip net.IP) error {
		if ip.IsLoopback() {
			return nil
		}
		return fmt.Errorf("目标 %s 不允许访问", ip)
	})
}

// authedReq 构造带管理端鉴权头的请求。
func authedReq(srv *Server, method, path string, body any) *http.Request {
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+srv.GenerateAuthToken("admin", 3600_000_000_000))
	return req
}

func doJSON(t *testing.T, srv *Server, method, path string, body any, wantStatus int) map[string]any {
	t.Helper()
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, authedReq(srv, method, path, body))
	if w.Code != wantStatus {
		t.Fatalf("%s %s: 期望状态 %d, 实际 %d, body=%s", method, path, wantStatus, w.Code, w.Body.String())
	}
	var out map[string]any
	if w.Body.Len() > 0 {
		_ = json.Unmarshal(w.Body.Bytes(), &out)
	}
	return out
}

func doJSONList(t *testing.T, srv *Server, method, path string, body any, wantStatus int) []map[string]any {
	t.Helper()
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, authedReq(srv, method, path, body))
	if w.Code != wantStatus {
		t.Fatalf("%s %s: 期望状态 %d, 实际 %d, body=%s", method, path, wantStatus, w.Code, w.Body.String())
	}
	var out []map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

// ---- 鉴权 ----

func TestSubManagementEndpointsRequireAuth(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	for _, path := range []string{
		"/api/v1/subscriptions/sources",
		"/api/v1/subscriptions/rules",
		"/api/v1/subscriptions/outputs",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		srv.Router().ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s 未鉴权应返回 401, got %d", path, w.Code)
		}
	}
}

// ---- 订阅源 ----

func TestSubSourceCRUDAPI(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 创建
	created := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name":        "机场 A",
		"source_type": "remote",
		"url":         "https://sub.example.com/link/abc?token=secret",
		"format":      "auto",
		"sort_order":  1,
		"timeout_sec": 20,
		"enabled":     true,
	}, http.StatusCreated)
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatalf("创建应返回 id: %v", created)
	}

	// 列表：URL 必须脱敏，且不得出现明文 token
	list := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/sources", nil, http.StatusOK)
	if len(list) != 1 {
		t.Fatalf("列表应有 1 条, got %d", len(list))
	}
	raw, _ := json.Marshal(list[0])
	if strings.Contains(string(raw), "token=secret") {
		t.Fatalf("响应泄露明文 URL: %s", raw)
	}
	masked, _ := list[0]["url_masked"].(string)
	if !strings.HasPrefix(masked, "https://sub.example.com/") || !strings.HasSuffix(masked, "****") {
		t.Fatalf("脱敏格式错误: %q", masked)
	}

	// 更新
	updated := doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/sources/"+id, map[string]any{
		"name": "机场 A 改名",
	}, http.StatusOK)
	if updated["name"] != "机场 A 改名" {
		t.Fatalf("更新未生效: %v", updated)
	}
	// 更新后 URL 仍应脱敏且可解密（通过 preview 可间接验证）
	masked2, _ := updated["url_masked"].(string)
	if masked2 != masked {
		t.Fatalf("未传 URL 时脱敏值不应变化: %q vs %q", masked2, masked)
	}

	// 获取完整订阅 URL 用于一键复制
	urlResp := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/sources/"+id+"/url", nil, http.StatusOK)
	if urlResp["url"] != "https://sub.example.com/link/abc?token=secret" {
		t.Fatalf("获取完整订阅 URL 失败: %v", urlResp)
	}

	// 删除
	doJSON(t, srv, http.MethodDelete, "/api/v1/subscriptions/sources/"+id, nil, http.StatusOK)
	doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/sources/"+id, nil, http.StatusNotFound)
}

func TestSubSourceValidation(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 名称为空
	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "  ", "url": "https://a.example.com/sub",
	}, http.StatusBadRequest)

	// 远端源缺 URL
	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "无URL", "source_type": "remote",
	}, http.StatusBadRequest)

	// 非法源类型
	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "X", "source_type": "unknown", "url": "https://a.example.com/sub",
	}, http.StatusBadRequest)
}

func TestSubSourceURLNormalization(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. 无 scheme 自动补全 https://
	res1 := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name":        "源1",
		"source_type": "remote",
		"url":         "sub.example.com/link1",
	}, http.StatusCreated)
	id1, _ := res1["id"].(string)

	urlResp1 := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/sources/"+id1+"/url", nil, http.StatusOK)
	if urlResp1["url"] != "https://sub.example.com/link1" {
		t.Fatalf("自动补齐 https 失败: %v", urlResp1)
	}

	// 2. 剪切丢失 scheme 只剩 ://
	res2 := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name":        "源2",
		"source_type": "remote",
		"url":         "://sub.example.com/link2",
	}, http.StatusCreated)
	id2, _ := res2["id"].(string)

	urlResp2 := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/sources/"+id2+"/url", nil, http.StatusOK)
	if urlResp2["url"] != "https://sub.example.com/link2" {
		t.Fatalf("补全 :// 失败: %v", urlResp2)
	}

	// 3. 客户端一键导入链接提取 URL
	res3 := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name":        "源3",
		"source_type": "remote",
		"url":         "clash://install-config?url=https%3A%2F%2Fsub.example.com%2Flink3",
	}, http.StatusCreated)
	id3, _ := res3["id"].(string)

	urlResp3 := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/sources/"+id3+"/url", nil, http.StatusOK)
	if urlResp3["url"] != "https://sub.example.com/link3" {
		t.Fatalf("解析客户端一键导入链接失败: %v", urlResp3)
	}
}

// TestSubSourceBuiltinTypeRejected 验证 builtin_xray 伪源入口已被关闭。
//
// 该类型曾用于并入自建节点，但与转换规则上的 embed_local_nodes 开关读取
// 同一份 xray_nodes.share_link，功能完全重叠。入口关闭后若仍能创建，
// 用户会继续遇到「勾了自建源却没并入」的困惑。
func TestSubSourceBuiltinTypeRejected(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "自建节点", "source_type": "builtin_xray",
	}, http.StatusBadRequest)
}

func TestSubSourcePreviewAPI(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 上游（loopback 在生产会被 SSRF 拦截，这里替换 Manager 的 fetcher 放行）
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("subscription-userinfo", "total=100")
		body := base64.StdEncoding.EncodeToString([]byte(
			"vless://u1@a.example.com:443#A\ntrojan://pw@b.example.com:8443#B\nvless://u2@c.example.com:443#C"))
		_, _ = w.Write([]byte(body))
	}))
	defer upstream.Close()
	srv.subManager.SetFetcher(testFetcherAllowLoopback())

	created := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "机场 A", "url": upstream.URL,
	}, http.StatusCreated)
	id := created["id"].(string)

	preview := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources/"+id+"/preview", nil, http.StatusOK)
	if preview["ok"] != true {
		t.Fatalf("预览应成功: %v", preview)
	}
	if preview["format_detected"] != "v2ray" {
		t.Fatalf("格式嗅探错误: %v", preview["format_detected"])
	}
	count := int(preview["node_count"].(float64))
	if count != 3 {
		t.Fatalf("节点数应为 3, got %d", count)
	}
	if preview["userinfo"] != "total=100" {
		t.Fatalf("userinfo 应回显: %v", preview["userinfo"])
	}
	breakdown := preview["protocol_breakdown"].(map[string]any)
	if int(breakdown["vless"].(float64)) != 2 || int(breakdown["trojan"].(float64)) != 1 {
		t.Fatalf("协议分布错误: %v", breakdown)
	}
}

func TestSubSourceRefreshAPI(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte("vless://u1@a.example.com:443#A"))))
	}))
	defer upstream.Close()
	srv.subManager.SetFetcher(testFetcherAllowLoopback())

	created := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "机场 A", "url": upstream.URL,
	}, http.StatusCreated)
	id := created["id"].(string)

	refreshed := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources/"+id+"/refresh", nil, http.StatusOK)
	if refreshed["last_status"] != "ok" {
		t.Fatalf("刷新后状态应为 ok: %v", refreshed)
	}
	if int(refreshed["node_count"].(float64)) != 1 {
		t.Fatalf("节点数应为 1: %v", refreshed)
	}
}

func TestSubSourceRefreshFailureReturnsError(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer upstream.Close()
	srv.subManager.SetFetcher(testFetcherAllowLoopback())

	created := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "坏源", "url": upstream.URL,
	}, http.StatusCreated)
	id := created["id"].(string)

	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, authedReq(srv, http.MethodPost, "/api/v1/subscriptions/sources/"+id+"/refresh", nil))
	if w.Code != http.StatusBadGateway {
		t.Fatalf("上游故障应返回 502, got %d", w.Code)
	}
}

// ---- 转换规则 ----

func TestSubRuleCRUDAPI(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	created := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/rules", map[string]any{
		"name":             "默认规则",
		"include_keywords": "香港",
		"exclude_keywords": "过期",
		"protocols":        "vless",
		"filter_expired":   true,
		"dedup_by":         "host_port",
		"sort_by":          "name",
		"max_nodes":        50,
	}, http.StatusCreated)
	id := created["id"].(string)

	if created["dedup_by"] != "host_port" || created["sort_by"] != "name" {
		t.Fatalf("枚举值错误: %v", created)
	}
	if int(created["max_nodes"].(float64)) != 50 {
		t.Fatalf("max_nodes 错误: %v", created)
	}

	// 非法枚举归一为默认值
	bad := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/rules", map[string]any{
		"name": "坏枚举", "dedup_by": "bogus", "sort_by": "bogus", "max_nodes": -5,
	}, http.StatusCreated)
	if bad["dedup_by"] != "host_port" || bad["sort_by"] != "source" {
		t.Fatalf("非法枚举应归一: %v", bad)
	}
	if int(bad["max_nodes"].(float64)) != 0 {
		t.Fatalf("负数 max_nodes 应归零: %v", bad)
	}

	updated := doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/rules/"+id, map[string]any{
		"name": "改名规则", "sort_by": "region",
	}, http.StatusOK)
	if updated["name"] != "改名规则" || updated["sort_by"] != "region" {
		t.Fatalf("更新未生效: %v", updated)
	}

	list := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/rules", nil, http.StatusOK)
	if len(list) != 2 {
		t.Fatalf("列表应有 2 条, got %d", len(list))
	}

	// 输出引用该规则，删除后引用应被清理。
	// 引用必须是真实存在的规则——保存时会校验存在性。
	otherRule := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/rules", map[string]any{
		"name": "另一个规则",
	}, http.StatusCreated)
	srcForRule := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "源", "url": "https://a.example.com/sub",
	}, http.StatusCreated)
	outRef := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs", map[string]any{
		"name": "引用规则的输出", "format": "v2ray",
		"source_ids": []string{srcForRule["id"].(string)},
		"rule_ids":   []string{id, otherRule["id"].(string)},
	}, http.StatusCreated)

	doJSON(t, srv, http.MethodDelete, "/api/v1/subscriptions/rules/"+id, nil, http.StatusOK)
	doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/rules/"+id, nil, http.StatusNotFound)

	afterDelete := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/outputs/"+outRef["id"].(string), nil, http.StatusOK)
	remaining, _ := afterDelete["rule_ids"].([]any)
	if len(remaining) != 1 || remaining[0] != otherRule["id"] {
		t.Fatalf("删除规则后输出应仅保留其他引用: %v（期望保留 %v）", afterDelete["rule_ids"], otherRule["id"])
	}
}

// TestSubRuleRenameTemplateValidation 覆盖保存期的模板占位符校验。
//
// 分三层断言：坏模板创建被拒（400）、坏模板更新同样被拒、两者都不得落库。
// 更新路径容易被漏掉——它是覆盖语义，坏模板一样能写进库。
func TestSubRuleRenameTemplateValidation(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 拼错的占位符：渲染时会原样留在节点名里，用户只会以为是系统故障
	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/rules", map[string]any{
		"name": "坏模板", "rename_template": "{protocl} | {name}",
	}, http.StatusBadRequest)

	// 空占位符与大小写错误同样拒绝
	for _, tpl := range []string{"{} 前缀", "{Name}", "价格 {100} 元"} {
		doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/rules", map[string]any{
			"name": "坏模板", "rename_template": tpl,
		}, http.StatusBadRequest)
	}

	// 合法模板正常创建
	good := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/rules", map[string]any{
		"name": "好模板", "rename_template": "{region} | {protocol} | {index}",
	}, http.StatusCreated)
	id := good["id"].(string)

	// 更新路径同样拦截，且不破坏已存的数据。
	// PUT 是全量替换语义，必须带上 name——否则会因名称为空被拒，
	// 那是另一条校验，测不到模板这一层。
	doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/rules/"+id, map[string]any{
		"name": "好模板", "rename_template": "{typo}",
	}, http.StatusBadRequest)
	after := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/rules/"+id, nil, http.StatusOK)
	if after["rename_template"] != "{region} | {protocol} | {index}" {
		t.Fatalf("被拒的更新不应改动已存模板: %v", after["rename_template"])
	}

	// 坏模板一条都不该落库
	list := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/rules", nil, http.StatusOK)
	if len(list) != 1 {
		t.Fatalf("被拒的创建不应落库, 列表应有 1 条, got %d", len(list))
	}

	// 空模板合法：表示不重命名
	doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/rules/"+id, map[string]any{
		"name": "好模板", "rename_template": "",
	}, http.StatusOK)
}

// ---- 输出订阅 ----

func TestSubOutputCRUDAndSubURL(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	src := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "机场 A", "url": "https://a.example.com/sub",
	}, http.StatusCreated)
	srcID := src["id"].(string)

	// 引用必须是真实存在的规则——保存时会校验存在性
	ruleA := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/rules", map[string]any{"name": "规则A"}, http.StatusCreated)
	ruleB := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/rules", map[string]any{"name": "规则B"}, http.StatusCreated)

	created := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs", map[string]any{
		"name":          "我的全量订阅",
		"format":        "clash_meta",
		"source_ids":    []string{srcID},
		"rule_ids":      []string{ruleA["id"].(string), ruleB["id"].(string)},
		"strip_prefix":  "【精品】",
		"cache_ttl_sec": 600,
		"enabled":       true,
	}, http.StatusCreated)
	if ids, _ := created["rule_ids"].([]any); len(ids) != 2 {
		t.Fatalf("rule_ids 应保留两个规则: %v", created["rule_ids"])
	}
	id := created["id"].(string)

	raw, _ := json.Marshal(created)
	if strings.Contains(string(raw), "\"token\"") {
		t.Fatalf("响应不应直接暴露 token 字段: %s", raw)
	}
	subURL, _ := created["sub_url"].(string)
	if !strings.Contains(subURL, "/sub/") {
		t.Fatalf("sub_url 未拼装: %q", subURL)
	}
	// sub_url 中的 token 应能命中 GetByToken
	token := subURL[strings.LastIndex(subURL, "/")+1:]
	found, err := srv.subOutputRepo.GetByToken(token)
	if err != nil || found == nil {
		t.Fatalf("sub_url 中的 token 无法命中: %v", err)
	}

	// 更新
	updated := doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/outputs/"+id, map[string]any{
		"name": "改名订阅", "format": "v2ray",
	}, http.StatusOK)
	if updated["name"] != "改名订阅" || updated["format"] != "v2ray" {
		t.Fatalf("更新未生效: %v", updated)
	}

	// 非法格式
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, authedReq(srv, http.MethodPut, "/api/v1/subscriptions/outputs/"+id, map[string]any{"format": "bogus"}))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("非法格式应 400, got %d", w.Code)
	}

	// Token 轮换：旧链接立即失效
	rotated := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs/"+id+"/rotate-token", nil, http.StatusOK)
	newURL := rotated["sub_url"].(string)
	newToken := newURL[strings.LastIndex(newURL, "/")+1:]
	if newToken == token {
		t.Fatalf("轮换后 token 应变化")
	}
	if _, err := srv.subOutputRepo.GetByToken(token); err != nil {
		t.Fatalf("查询旧 token 出错: %v", err)
	} else if old, _ := srv.subOutputRepo.GetByToken(token); old != nil {
		t.Fatalf("旧 token 应失效")
	}

	// 列表含 sub_url
	list := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/outputs", nil, http.StatusOK)
	if len(list) != 1 {
		t.Fatalf("列表应有 1 条, got %d", len(list))
	}
	if list[0]["sub_url"] == nil || list[0]["sub_url"] == "" {
		t.Fatalf("列表应返回 sub_url")
	}

	doJSON(t, srv, http.MethodDelete, "/api/v1/subscriptions/outputs/"+id, nil, http.StatusOK)
}

// ---- 公开端点 ----

// alwaysAliveNodeProber 为公开订阅与预览测试提供稳定的假探针实现，
// 避免后台异步 DetectSongzhongForNodes 对测试假域名发起真实网络测活引发竞态。
type alwaysAliveNodeProber struct{}

func (alwaysAliveNodeProber) ProbeNodesViaNode(_ context.Context, _ string, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error) {
	return alwaysAliveProbeResults(targets), nil
}

func (alwaysAliveNodeProber) ProbeNodesWithAutoNode(_ context.Context, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error) {
	return alwaysAliveProbeResults(targets), nil
}

func alwaysAliveProbeResults(targets []model.RemoteNodeProbeTarget) []model.RemoteNodeProbeResult {
	out := make([]model.RemoteNodeProbeResult, len(targets))
	for i, tgt := range targets {
		out[i] = model.RemoteNodeProbeResult{
			Key:       tgt.Key,
			IsAlive:   true,
			LatencyMs: 10,
		}
	}
	return out
}

func seedPublicOutput(t *testing.T, srv *Server, format model.SubOutputFormat, body string) string {
	t.Helper()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("subscription-userinfo", "total=107374182400; expire=1767225600")
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(body))))
	}))
	t.Cleanup(upstream.Close)
	srv.subManager.SetFetcher(testFetcherAllowLoopback())
	srv.subManager.SetNodeProber(alwaysAliveNodeProber{})

	src := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources", map[string]any{
		"name": "机场 A", "url": upstream.URL, "probe_mode": "auto",
	}, http.StatusCreated)
	srcID := src["id"].(string)

	out := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs", map[string]any{
		"name": "公开订阅", "format": format, "source_ids": []string{srcID},
	}, http.StatusCreated)

	// 预热一次以写入源状态
	doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/sources/"+srcID+"/refresh", nil, http.StatusOK)

	subURL := out["sub_url"].(string)
	idx := strings.Index(subURL, "/sub/")
	if idx < 0 {
		t.Fatalf("sub_url 缺少 /sub/ 段: %q", subURL)
	}
	return subURL[idx:]
}

func TestPublicSubEndpointServesV2ray(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	path := seedPublicOutput(t, srv, model.OutputFormatV2ray, "vless://u1@a.example.com:443#A")

	req := httptest.NewRequest(http.MethodGet, path, nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("公开端点应 200（无需鉴权）, got %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("Content-Type 错误: %q", ct)
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.Contains(cd, ".txt") {
		t.Fatalf("Content-Disposition 扩展名错误: %q", cd)
	}
	if !strings.HasPrefix(w.Header().Get("Content-Disposition"), "inline") {
		t.Fatalf("Content-Disposition 应该是 inline 避免强制下载: %q", w.Header().Get("Content-Disposition"))
	}
	if w.Header().Get("profile-update-interval") == "" {
		t.Fatalf("应包含 profile-update-interval 头")
	}
	if w.Header().Get("subscription-userinfo") != "" {
		t.Fatalf("subscription-userinfo 不应透传给下游客户端")
	}
	if w.Header().Get("ETag") == "" {
		t.Fatalf("ETag 应存在")
	}
	if w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("Cache-Control 错误: %q", w.Header().Get("Cache-Control"))
	}

	decoded, err := base64.StdEncoding.DecodeString(w.Body.String())
	if err != nil {
		t.Fatalf("v2ray 输出应为 base64: %v", err)
	}
	if !strings.Contains(string(decoded), "vless://u1@a.example.com:443") {
		t.Fatalf("输出内容错误: %q", string(decoded))
	}
}

func TestPublicSubEndpointETagNegotiation(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()
	path := seedPublicOutput(t, srv, model.OutputFormatV2ray, "vless://u1@a.example.com:443#A")

	// 首次取 ETag
	req := httptest.NewRequest(http.MethodGet, path, nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	etag := w.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("首次响应应有 ETag")
	}

	// 带 If-None-Match → 304
	req2 := httptest.NewRequest(http.MethodGet, path, nil)
	req2.Header.Set("If-None-Match", etag)
	w2 := httptest.NewRecorder()
	srv.Router().ServeHTTP(w2, req2)
	if w2.Code != http.StatusNotModified {
		t.Fatalf("ETag 命中应返回 304, got %d", w2.Code)
	}
	if w2.Body.Len() != 0 {
		t.Fatalf("304 不应有响应体")
	}
}

func TestPublicSubEndpointFormatNegotiation(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()
	path := seedPublicOutput(t, srv, model.OutputFormatV2ray, "vless://u1@a.example.com:443#A")

	// 限流按客户端 IP 生效，这里模拟不同设备（不同出口 IP）
	clientIP := func(i int) string { return fmt.Sprintf("203.0.113.%d:12345", i) }

	// 1. UA 嗅探：clash → clash_meta
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr = clientIP(1)
	req.Header.Set("User-Agent", "clash-verge/v1.5.0")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("clash UA 应返回 text/plain, got %q", ct)
	}
	if !strings.Contains(w.Body.String(), "proxies:") {
		t.Fatalf("应返回 Clash 配置")
	}

	// 2. UA 嗅探：v2rayN → v2ray
	req2 := httptest.NewRequest(http.MethodGet, path, nil)
	req2.RemoteAddr = clientIP(2)
	req2.Header.Set("User-Agent", "v2rayN/6.0")
	w2 := httptest.NewRecorder()
	srv.Router().ServeHTTP(w2, req2)
	if !strings.HasPrefix(w2.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("v2rayN UA 应返回 base64 文本, got %q", w2.Header().Get("Content-Type"))
	}

	// 3. UA 嗅探：sing-box → singbox
	req3 := httptest.NewRequest(http.MethodGet, path, nil)
	req3.RemoteAddr = clientIP(3)
	req3.Header.Set("User-Agent", "sing-box 1.9.0")
	w3 := httptest.NewRecorder()
	srv.Router().ServeHTTP(w3, req3)
	if ct := w3.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("sing-box UA 应返回 JSON, got %q", ct)
	}

	// 4. ?format= 显式覆盖
	req4 := httptest.NewRequest(http.MethodGet, path+"?format=clash", nil)
	req4.RemoteAddr = clientIP(4)
	w4 := httptest.NewRecorder()
	srv.Router().ServeHTTP(w4, req4)
	if ct := w4.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("?format=clash 应返回 text/plain, got %q", ct)
	}

	// 5. 路径后缀
	req5 := httptest.NewRequest(http.MethodGet, path+"/singbox", nil)
	req5.RemoteAddr = clientIP(5)
	w5 := httptest.NewRecorder()
	srv.Router().ServeHTTP(w5, req5)
	if ct := w5.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("/singbox 后缀应返回 JSON, got %q", ct)
	}

	// 6. 非法 format
	req6 := httptest.NewRequest(http.MethodGet, path+"?format=bogus", nil)
	req6.RemoteAddr = clientIP(6)
	w6 := httptest.NewRecorder()
	srv.Router().ServeHTTP(w6, req6)
	if w6.Code != http.StatusBadRequest {
		t.Fatalf("非法 format 应 400, got %d", w6.Code)
	}
}

func TestPublicSubEndpointBadToken(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest(http.MethodGet, "/sub/deadbeef-not-exist", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("无效 Token 应 404, got %d", w.Code)
	}
}

func TestPublicSubEndpointRateLimit(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 替换限流器为极小额度，快速触发 429
	srv.subRateLimiter = newSubLimiterWith(1, 1)

	hitCount := 0
	for i := 0; i < 10; i++ {
		req := httptest.NewRequest(http.MethodGet, "/sub/anytoken", nil)
		req.RemoteAddr = "203.0.113.9:12345"
		w := httptest.NewRecorder()
		srv.Router().ServeHTTP(w, req)
		switch w.Code {
		case http.StatusTooManyRequests:
			if w.Header().Get("Retry-After") == "" {
				t.Fatalf("429 应带 Retry-After 头")
			}
			return // 触发即通过
		case http.StatusNotFound:
			hitCount++
		default:
			t.Fatalf("意外状态码 %d: %s", w.Code, w.Body.String())
		}
	}
	t.Fatalf("限流未生效，%d 次请求全部通过", hitCount)
}

func TestPublicSubDisabledOutput(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()
	path := seedPublicOutput(t, srv, model.OutputFormatV2ray, "vless://u1@a.example.com:443#A")

	// 取出 ID 并禁用
	list := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/outputs", nil, http.StatusOK)
	id := list[0]["id"].(string)
	doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/outputs/"+id, map[string]any{"enabled": false}, http.StatusOK)

	req := httptest.NewRequest(http.MethodGet, path, nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("禁用后应 404, got %d", w.Code)
	}
}

func TestSubOutputPreviewAPI(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()
	path := seedPublicOutput(t, srv, model.OutputFormatClashMeta, "vless://u1@a.example.com:443#香港 01\ntrojan://pw@b.example.com:8443#过期")

	list := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/outputs", nil, http.StatusOK)
	id := list[0]["id"].(string)
	_ = path

	preview := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs/"+id+"/preview", nil, http.StatusOK)
	if preview["ok"] != true {
		t.Fatalf("预览应成功: %v", preview)
	}
	if int(preview["node_count"].(float64)) != 2 {
		t.Fatalf("节点数应为 2 (不含虚假流量信息节点): %v", preview)
	}
	nodes := preview["nodes"].([]any)
	if len(nodes) != 2 {
		t.Fatalf("节点列表数量错误: got %d", len(nodes))
	}
	firstNode := nodes[0].(map[string]any)
	if strings.Contains(firstNode["name"].(string), "本月流量") || strings.Contains(firstNode["name"].(string), "订阅流量") {
		t.Fatalf("节点列表中严禁包含虚假流量提示节点: %v", firstNode["name"])
	}
	if !strings.Contains(firstNode["name"].(string), "香港 01") {
		t.Fatalf("首个节点应为实际代理节点: %v", firstNode["name"])
	}
	if preview["format"] != "clash_meta" {
		t.Fatalf("格式错误: %v", preview["format"])
	}
}

func TestSubHelpers(t *testing.T) {
	// parseSubPath
	cases := []struct {
		path       string
		wantToken  string
		wantFormat model.SubOutputFormat
		wantErr    bool
	}{
		{"/sub/abc123", "abc123", "", false},
		{"/sub/abc123/", "abc123", "", false},
		{"/sub/abc123/clash", "abc123", model.OutputFormatClashMeta, false},
		{"/sub/abc123/mihomo", "abc123", model.OutputFormatClashMeta, false},
		{"/sub/abc123/singbox", "abc123", model.OutputFormatSingbox, false},
		{"/sub/abc123/sing-box", "abc123", model.OutputFormatSingbox, false},
		{"/sub/abc123/shoes", "abc123", model.OutputFormatShoes, false},
		{"/sub/abc123/v2ray", "abc123", model.OutputFormatV2ray, false},
		{"/sub/abc123/bogus", "", "", true},
	}
	for _, c := range cases {
		token, format, err := parseSubPath(c.path)
		if c.wantErr {
			if err == nil {
				t.Fatalf("%s 应报错", c.path)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s 解析失败: %v", c.path, err)
		}
		if token != c.wantToken || format != c.wantFormat {
			t.Fatalf("%s = (%q, %q), want (%q, %q)", c.path, token, format, c.wantToken, c.wantFormat)
		}
	}

	// etagMatches
	if !etagMatches(`"abc"`, `"abc"`) || !etagMatches("*", `"abc"`) || !etagMatches(`W/"abc"`, `"abc"`) {
		t.Fatalf("etag 匹配逻辑错误")
	}
	if etagMatches(`"xyz"`, `"abc"`) {
		t.Fatalf("不匹配的 ETag 不应命中")
	}

	// UA 嗅探
	casesUA := map[string]model.SubOutputFormat{
		"clash-verge/v1.5": model.OutputFormatClashMeta,
		"mihomo/1.18":      model.OutputFormatClashMeta,
		"sing-box 1.9":     model.OutputFormatSingbox,
		"SFA/1.0":          model.OutputFormatSingbox,
		"shoes/0.1.0":      model.OutputFormatShoes,
		"v2rayN/6.0":       model.OutputFormatV2ray,
		"Shadowrocket/2.0": model.OutputFormatV2ray,
		"NekoBox/1.0":      model.OutputFormatV2ray,
		"v2rayNG/1.8":      model.OutputFormatV2ray,
		"curl/8.0":         model.OutputFormatV2ray, // 未知 UA 回落到默认
	}
	for ua, want := range casesUA {
		if got := subOutputFormatForUA(ua, model.OutputFormatV2ray); got != want {
			t.Fatalf("UA %q 推断为 %q, want %q", ua, got, want)
		}
	}

	// 归一化
	if got := normalizeSubCacheTTL(0); got != 300 {
		t.Fatalf("默认缓存 TTL 应 300, got %d", got)
	}
	if got := normalizeSubCacheTTL(999999); got != 86400 {
		t.Fatalf("缓存 TTL 应封顶 86400, got %d", got)
	}
	if got := normalizeSubTimeout(0); got != 15 {
		t.Fatalf("默认超时应 15, got %d", got)
	}
	if got := normalizeSubTimeout(9999); got != 120 {
		t.Fatalf("超时应封顶 120, got %d", got)
	}

	// Token 生成：长度与唯一性
	t1, err := generateSubToken()
	if err != nil || len(t1) != 64 {
		t.Fatalf("Token 应为 64 位 hex: %q %v", t1, err)
	}
	t2, _ := generateSubToken()
	if t1 == t2 {
		t.Fatalf("Token 不应重复")
	}

	// buildSubURL
	out := &model.SubscriptionOutput{Token: "abc"}
	if got := buildSubURL("https://h.example.com", out); got != "https://h.example.com/sub/abc" {
		t.Fatalf("buildSubURL 错误: %q", got)
	}
	if got := buildSubURL("https://h.example.com", nil); got != "" {
		t.Fatalf("nil 输出应返回空串: %q", got)
	}
}

func TestSubOutputPreviewFormatOverride(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()
	seedPublicOutput(t, srv, model.OutputFormatV2ray, "vless://u1@a.example.com:443#A")

	list := doJSONList(t, srv, http.MethodGet, "/api/v1/subscriptions/outputs", nil, http.StatusOK)
	id := list[0]["id"].(string)

	preview := doJSON(t, srv, http.MethodPost,
		fmt.Sprintf("/api/v1/subscriptions/outputs/%s/preview?format=clash_meta", id), nil, http.StatusOK)
	if preview["format"] != "clash_meta" {
		t.Fatalf("预览格式覆盖未生效: %v", preview["format"])
	}
}

func TestSubNodesAndDetectAPI(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. GET /api/v1/subscriptions/nodes
	nodesResp := doJSON(t, srv, http.MethodGet, "/api/v1/subscriptions/nodes", nil, http.StatusOK)
	if nodesResp["ok"] != true {
		t.Fatalf("nodesResp ok should be true, got %v", nodesResp["ok"])
	}
	if _, ok := nodesResp["patrol"]; !ok {
		t.Fatalf("nodesResp 应包含 patrol 字段")
	}

	// 2. POST /api/v1/subscriptions/nodes/detect
	detectResp := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/nodes/detect", nil, http.StatusOK)
	if detectResp["ok"] != true {
		t.Fatalf("detectResp ok should be true, got %v", detectResp["ok"])
	}

	// 3. POST /api/v1/subscriptions/nodes/patrol
	patrolResp := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/nodes/patrol", nil, http.StatusOK)
	if patrolResp["ok"] != true {
		t.Fatalf("patrolResp ok should be true, got %v", patrolResp["ok"])
	}
	if _, ok := patrolResp["patrol"]; !ok {
		t.Fatalf("patrolResp 应包含 patrol 字段")
	}
}

func TestSubOutputTrafficControlAndUserinfo(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. 创建带配额与到期时间的订阅输出
	future := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	limit := int64(100 * 1024 * 1024) // 100MB
	created := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs", map[string]any{
		"name":                "TrafficTest",
		"format":              "v2ray",
		"traffic_limit_bytes": limit,
		"traffic_expire_at":   future,
		"over_quota_action":   "block",
		"traffic_reset_day":   1,
	}, http.StatusCreated)

	id := created["id"].(string)
	subURL := created["sub_url"].(string)
	subPath := subURL[strings.Index(subURL, "/sub/"):]

	// 2. 正常拉取：应下发 Subscription-Userinfo 头，并累计流量
	req := httptest.NewRequest(http.MethodGet, subPath, nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("拉取订阅失败, code=%d, body=%s", w.Code, w.Body.String())
	}
	userinfo := w.Header().Get("Subscription-Userinfo")
	if userinfo == "" {
		t.Fatalf("响应缺少 Subscription-Userinfo 头")
	}
	if !strings.Contains(userinfo, "upload=0;") || !strings.Contains(userinfo, fmt.Sprintf("total=%d;", limit)) {
		t.Fatalf("Subscription-Userinfo 内容不符: %s", userinfo)
	}

	// 检查拉取配置文本不会被错误累加为业务流量
	outAfter, err := srv.subOutputRepo.GetByID(id)
	if err != nil || outAfter == nil {
		t.Fatalf("获取输出订阅失败: %v", err)
	}
	if outAfter.TrafficUsedBytes != 0 {
		t.Fatalf("拉取订阅配置文本不应计入业务已用流量, got %d", outAfter.TrafficUsedBytes)
	}

	// 3. 模拟超额（更新已用流量 >= 配额）
	overUsed := limit + 1024
	doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/outputs/"+id, map[string]any{
		"traffic_used_bytes": overUsed,
	}, http.StatusOK)

	// OverQuotaAction = "block" -> 应返回 403 Forbidden
	reqBlock := httptest.NewRequest(http.MethodGet, subPath, nil)
	wBlock := httptest.NewRecorder()
	srv.Router().ServeHTTP(wBlock, reqBlock)
	if wBlock.Code != http.StatusForbidden {
		t.Fatalf("超额应返回 403 Forbidden, got %d", wBlock.Code)
	}

	// 4. 改为 OverQuotaAction = "notice" -> 应返回 200 且包含提示节点
	doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/outputs/"+id, map[string]any{
		"over_quota_action": "notice",
	}, http.StatusOK)

	reqNotice := httptest.NewRequest(http.MethodGet, subPath, nil)
	wNotice := httptest.NewRecorder()
	srv.Router().ServeHTTP(wNotice, reqNotice)
	if wNotice.Code != http.StatusOK {
		t.Fatalf("notice 模式应返回 200, got %d", wNotice.Code)
	}

	// 5. 重置流量接口 POST /reset-traffic
	resetResp := doJSON(t, srv, http.MethodPost, "/api/v1/subscriptions/outputs/"+id+"/reset-traffic", nil, http.StatusOK)
	if resetResp["traffic_used_bytes"].(float64) != 0 {
		t.Fatalf("重置后 traffic_used_bytes 应为 0, got %v", resetResp["traffic_used_bytes"])
	}

	// 6. 重置后再次拉取应恢复正常
	reqRestored := httptest.NewRequest(http.MethodGet, subPath, nil)
	wRestored := httptest.NewRecorder()
	srv.Router().ServeHTTP(wRestored, reqRestored)
	if wRestored.Code != http.StatusOK {
		t.Fatalf("重置后拉取应恢复 200, got %d", wRestored.Code)
	}

	// 7. 测试到期阻断
	past := time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339)
	doJSON(t, srv, http.MethodPut, "/api/v1/subscriptions/outputs/"+id, map[string]any{
		"traffic_expire_at": past,
		"over_quota_action": "block",
	}, http.StatusOK)

	reqExpired := httptest.NewRequest(http.MethodGet, subPath, nil)
	wExpired := httptest.NewRecorder()
	srv.Router().ServeHTTP(wExpired, reqExpired)
	if wExpired.Code != http.StatusForbidden {
		t.Fatalf("过期应返回 403 Forbidden, got %d", wExpired.Code)
	}
}

func TestServer_HandleProxyTrafficDelta(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. 创建测试服务器与自建节点
	testServer := &model.Server{
		ID:          "srv-delta-1",
		Name:        "Test-VPS",
		Host:        "1.2.3.4",
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	if err := srv.serverRepo.Create(testServer); err != nil {
		t.Fatalf("创建服务器失败: %v", err)
	}

	testNode := &model.XrayNode{
		ID:         "node-delta-1",
		ServerID:   testServer.ID,
		Core:       model.ProxyCoreXray,
		Protocol:   model.ProtocolVLESS,
		ListenPort: 443,
		UUID:       "test-uuid-1",
		IsRunning:  true,
	}
	if err := srv.nodeRepo.Create(testNode); err != nil {
		t.Fatalf("创建节点失败: %v", err)
	}

	// 2. 创建规则：包含自建节点
	ruleWithLocal := &model.ConversionRule{
		ID:              "rule-local-1",
		Name:            "Rule With Local",
		EmbedLocalNodes: true,
	}
	if err := srv.subRuleRepo.Create(ruleWithLocal); err != nil {
		t.Fatalf("创建规则失败: %v", err)
	}

	// 规则：不包含自建节点
	ruleWithoutLocal := &model.ConversionRule{
		ID:              "rule-no-local-1",
		Name:            "Rule Without Local",
		EmbedLocalNodes: false,
	}
	if err := srv.subRuleRepo.Create(ruleWithoutLocal); err != nil {
		t.Fatalf("创建规则失败: %v", err)
	}

	// 3. 创建输出订阅：关联包含自建节点的规则
	out1 := &model.SubscriptionOutput{
		ID:                "out-with-local",
		Name:              "Output 1",
		Token:             "token-with-local",
		Format:            model.OutputFormatClash,
		RuleIDs:           []string{ruleWithLocal.ID},
		Enabled:           true,
		TrafficLimitBytes: 10 * 1024 * 1024,
		TrafficUsedBytes:  0,
	}
	if err := srv.subOutputRepo.Create(out1); err != nil {
		t.Fatalf("创建输出 1 失败: %v", err)
	}

	// 输出订阅：关联不包含自建节点的规则
	out2 := &model.SubscriptionOutput{
		ID:                "out-without-local",
		Name:              "Output 2",
		Token:             "token-without-local",
		Format:            model.OutputFormatClash,
		RuleIDs:           []string{ruleWithoutLocal.ID},
		Enabled:           true,
		TrafficLimitBytes: 10 * 1024 * 1024,
		TrafficUsedBytes:  0,
	}
	if err := srv.subOutputRepo.Create(out2); err != nil {
		t.Fatalf("创建输出 2 失败: %v", err)
	}

	// 4. 触发节点流量增量 2MB
	deltaBytes := uint64(2 * 1024 * 1024)
	srv.handleProxyTrafficDelta(testServer.ID, deltaBytes)

	// 5. 校验：out1 应该增加 2MB，out2 保持 0
	got1, err := srv.subOutputRepo.GetByID(out1.ID)
	if err != nil {
		t.Fatalf("GetByID out1 failed: %v", err)
	}
	if got1.TrafficUsedBytes != int64(deltaBytes) {
		t.Fatalf("out1 流量累加不符: want %d, got %d", deltaBytes, got1.TrafficUsedBytes)
	}

	got2, err := srv.subOutputRepo.GetByID(out2.ID)
	if err != nil {
		t.Fatalf("GetByID out2 failed: %v", err)
	}
	if got2.TrafficUsedBytes != 0 {
		t.Fatalf("out2 未并入自建节点，不应累加流量: got %d", got2.TrafficUsedBytes)
	}

	// 6. 另一个没有节点的服务器产生流量，不应累加到任何订阅
	srv.handleProxyTrafficDelta("srv-nonexistent", deltaBytes)
	got1After, _ := srv.subOutputRepo.GetByID(out1.ID)
	if got1After.TrafficUsedBytes != int64(deltaBytes) {
		t.Fatalf("无节点服务器不应累加流量: got %d", got1After.TrafficUsedBytes)
	}
}

// TestUserProxyTrafficAccountingIsolation 验证多订阅共享同一节点时，细粒度流量独立计算与凭据隔离
func TestUserProxyTrafficAccountingIsolation(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 1. 创建服务器和自建节点
	testServer := &model.Server{
		ID:          "srv-shared-node",
		Name:        "Shared Node Host",
		Host:        "8.8.4.4",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeDualStack,
		Status:      model.ServerStatusOnline,
	}
	if err := srv.serverRepo.Create(testServer); err != nil {
		t.Fatalf("创建服务器失败: %v", err)
	}
	testNode := &model.XrayNode{
		ID:         "node-shared-1",
		ServerID:   testServer.ID,
		Protocol:   model.ProtocolVLESSReality,
		ListenPort: 443,
		UUID:       "00000000-0000-0000-0000-000000000001",
		ShareLink:  "vless://00000000-0000-0000-0000-000000000001@8.8.4.4:443?security=reality#Shared",
		IsRunning:  true,
	}
	if err := srv.nodeRepo.Create(testNode); err != nil {
		t.Fatalf("创建节点失败: %v", err)
	}

	// 2. 创建开启了 embed_local_nodes 的规则
	ruleWithLocal := &model.ConversionRule{
		ID:              "rule-embed-local",
		Name:            "Rule With Local",
		EmbedLocalNodes: true,
	}
	if err := srv.subRuleRepo.Create(ruleWithLocal); err != nil {
		t.Fatalf("创建规则失败: %v", err)
	}

	// 3. 创建输出订阅 A 和 B，两者都引用了包含自建节点的规则
	outA := &model.SubscriptionOutput{
		ID:                "out-user-A",
		Name:              "Output A",
		Token:             "token-user-A",
		Format:            model.OutputFormatClashMeta,
		RuleIDs:           []string{ruleWithLocal.ID},
		Enabled:           true,
		TrafficLimitBytes: 10 * 1024 * 1024,
		TrafficUsedBytes:  0,
	}
	if err := srv.subOutputRepo.Create(outA); err != nil {
		t.Fatalf("创建输出 A 失败: %v", err)
	}

	outB := &model.SubscriptionOutput{
		ID:                "out-user-B",
		Name:              "Output B",
		Token:             "token-user-B",
		Format:            model.OutputFormatClashMeta,
		RuleIDs:           []string{ruleWithLocal.ID},
		Enabled:           true,
		TrafficLimitBytes: 10 * 1024 * 1024,
		TrafficUsedBytes:  0,
	}
	if err := srv.subOutputRepo.Create(outB); err != nil {
		t.Fatalf("创建输出 B 失败: %v", err)
	}

	// 4. 验证节点多用户凭据生成与隔离
	clients := srv.getActiveSubClientsForServer(testServer.ID)
	if len(clients) != 2 {
		t.Fatalf("期望为该节点生成 2 个专属客户端，实际 %d", len(clients))
	}
	if clients[0].ID == clients[1].ID {
		t.Fatalf("各输出订阅专有 UUID 严禁相同: %s vs %s", clients[0].ID, clients[1].ID)
	}

	// 5. 模拟仅用户 A 产生了 3MB 代理流量增量
	deltaA := uint64(3 * 1024 * 1024)
	srv.handleUserProxyTrafficDelta(testServer.ID, map[string]uint64{
		outA.ID: deltaA,
	})

	gotA, err := srv.subOutputRepo.GetByID(outA.ID)
	if err != nil {
		t.Fatalf("GetByID outA failed: %v", err)
	}
	if gotA.TrafficUsedBytes != int64(deltaA) {
		t.Fatalf("outA 已用流量应累加为 %d, got %d", deltaA, gotA.TrafficUsedBytes)
	}

	gotB, err := srv.subOutputRepo.GetByID(outB.ID)
	if err != nil {
		t.Fatalf("GetByID outB failed: %v", err)
	}
	if gotB.TrafficUsedBytes != 0 {
		t.Fatalf("outB 未产生流量，已用流量应保持为 0, got %d", gotB.TrafficUsedBytes)
	}

	// 6. 模拟仅用户 B 产生了 1MB 代理流量增量
	deltaB := uint64(1 * 1024 * 1024)
	srv.handleUserProxyTrafficDelta(testServer.ID, map[string]uint64{
		outB.ID: deltaB,
	})

	gotA2, _ := srv.subOutputRepo.GetByID(outA.ID)
	if gotA2.TrafficUsedBytes != int64(deltaA) {
		t.Fatalf("outA 流量不应受 outB 影响: want %d, got %d", deltaA, gotA2.TrafficUsedBytes)
	}

	gotB2, _ := srv.subOutputRepo.GetByID(outB.ID)
	if gotB2.TrafficUsedBytes != int64(deltaB) {
		t.Fatalf("outB 已用流量应累加为 %d, got %d", deltaB, gotB2.TrafficUsedBytes)
	}
}

func TestSyncProxyClientsDynamicUpdate(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	testServer := &model.Server{
		ID:          "srv-sync-test",
		Name:        "Sync Test Server",
		Host:        "1.2.3.4",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeDualStack,
		Status:      model.ServerStatusOnline,
	}
	if err := srv.serverRepo.Create(testServer); err != nil {
		t.Fatalf("创建服务器失败: %v", err)
	}

	testNode := &model.XrayNode{
		ID:         "node-sync-test",
		ServerID:   testServer.ID,
		Core:       model.ProxyCoreXray,
		Protocol:   model.ProtocolVLESSReality,
		ListenPort: 443,
		UUID:       "00000000-0000-0000-0000-000000000001",
		ServerName: "test.example.com",
		ShortID:    "abcd1234",
		IsRunning:  true,
	}
	if err := srv.nodeRepo.Create(testNode); err != nil {
		t.Fatalf("创建节点失败: %v", err)
	}

	ruleWithLocal := &model.ConversionRule{
		ID:              "rule-sync-test",
		Name:            "Rule Sync Test",
		EmbedLocalNodes: true,
	}
	if err := srv.subRuleRepo.Create(ruleWithLocal); err != nil {
		t.Fatalf("创建规则失败: %v", err)
	}

	outA := &model.SubscriptionOutput{
		ID:                "out-sync-A",
		Name:              "Output A",
		Token:             "token-sync-A",
		Format:            model.OutputFormatClashMeta,
		RuleIDs:           []string{ruleWithLocal.ID},
		Enabled:           true,
		TrafficLimitBytes: 10 * 1024 * 1024,
		TrafficUsedBytes:  0,
		OverQuotaAction:   "block",
	}
	if err := srv.subOutputRepo.Create(outA); err != nil {
		t.Fatalf("创建输出 A 失败: %v", err)
	}

	// 记录远端执行的脚本
	var appliedScripts []string
	srv.runnerProvider = func(ctx context.Context, s *model.Server) (func(string) (string, error), error) {
		return func(script string) (string, error) {
			appliedScripts = append(appliedScripts, script)
			if strings.Contains(script, "echo \"BIN:") {
				return "BIN:/usr/local/bin/xray\nCONF:/usr/local/etc/xray/config.json\n", nil
			}
			return "ok", nil
		}, nil
	}

	hasInLastApply := func(target string) bool {
		// 寻找最近一次带有配置写入的 apply 脚本
		for i := len(appliedScripts) - 1; i >= 0; i-- {
			if strings.Contains(appliedScripts[i], "EOF") {
				return strings.Contains(appliedScripts[i], target)
			}
		}
		return false
	}

	// 1. 同步初始状态：配置中应包含 outA 的专属凭据
	err := srv.SyncProxyClientsForServer(context.Background(), testServer.ID)
	if err != nil {
		t.Fatalf("SyncProxyClientsForServer failed: %v", err)
	}

	uuidA := subscriber.DeriveSubClientUUID(outA.ID, testNode.ID)
	tagA := subscriber.SubClientUserTag(outA.ID)
	if !hasInLastApply(uuidA) {
		t.Fatalf("同步生成的配置应包含 outA 的专有 UUID: %s", uuidA)
	}
	if !hasInLastApply(tagA) {
		t.Fatalf("同步生成的配置应包含 outA 的专有 userTag/Email: %s", tagA)
	}

	// 2. 将 outA 标记为超额阻断
	outA.TrafficUsedBytes = 20 * 1024 * 1024
	if err := srv.subOutputRepo.Update(outA); err != nil {
		t.Fatalf("Update outA failed: %v", err)
	}

	err = srv.SyncProxyClientsForServer(context.Background(), testServer.ID)
	if err != nil {
		t.Fatalf("SyncProxyClientsForServer failed: %v", err)
	}
	if hasInLastApply(uuidA) {
		t.Fatalf("超额阻断后，配置严禁继续包含 outA 的 UUID: %s", uuidA)
	}

	// 3. 重置流量，再次同步应恢复凭据
	if err := srv.subOutputRepo.ResetTraffic(outA.ID); err != nil {
		t.Fatalf("ResetTraffic outA failed: %v", err)
	}
	err = srv.SyncProxyClientsForServer(context.Background(), testServer.ID)
	if err != nil {
		t.Fatalf("SyncProxyClientsForServer failed: %v", err)
	}
	if !hasInLastApply(uuidA) {
		t.Fatalf("流量重置后，配置应恢复包含 outA 的 UUID: %s", uuidA)
	}
}

func TestSyncProxyClientsDynamicUpdate_Singbox(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	testServer := &model.Server{
		ID:          "srv-singbox-sync",
		Name:        "Singbox Sync Host",
		Host:        "1.2.3.4",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeDualStack,
		Status:      model.ServerStatusOnline,
	}
	if err := srv.serverRepo.Create(testServer); err != nil {
		t.Fatalf("创建服务器失败: %v", err)
	}

	encPriv, _ := srv.crypto.EncryptString("dGVzdC1wcml2YXRlLWtleS0zMi1ieXRlcw==")
	testNode := &model.XrayNode{
		ID:                  "node-singbox-sync",
		ServerID:            testServer.ID,
		Core:                model.ProxyCoreSingBox,
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		UUID:                "00000000-0000-0000-0000-000000000002",
		PrivateKeyEncrypted: encPriv,
		ServerName:          "singbox.example.com",
		ShortID:             "abcd5678",
		IsRunning:           true,
	}
	if err := srv.nodeRepo.Create(testNode); err != nil {
		t.Fatalf("创建节点失败: %v", err)
	}

	encHyPass, _ := srv.crypto.EncryptString("hy-base-secret")
	hyNode := &model.XrayNode{
		ID:                  "node-singbox-hy",
		ServerID:            testServer.ID,
		Core:                model.ProxyCoreSingBox,
		Protocol:            model.ProtocolHysteria2,
		ListenPort:          8443,
		CredentialEncrypted: encHyPass,
		Domain:              "hy.example.com",
		IsRunning:           true,
	}
	if err := srv.nodeRepo.Create(hyNode); err != nil {
		t.Fatalf("创建 Hy 节点失败: %v", err)
	}

	ruleWithLocal := &model.ConversionRule{
		ID:              "rule-singbox-sync",
		Name:            "Rule Singbox Sync",
		EmbedLocalNodes: true,
	}
	if err := srv.subRuleRepo.Create(ruleWithLocal); err != nil {
		t.Fatalf("创建规则失败: %v", err)
	}

	outA := &model.SubscriptionOutput{
		ID:                "out-singbox-A",
		Name:              "Output Singbox A",
		Token:             "token-singbox-A",
		Format:            model.OutputFormatSingbox,
		RuleIDs:           []string{ruleWithLocal.ID},
		Enabled:           true,
		TrafficLimitBytes: 10 * 1024 * 1024,
		TrafficUsedBytes:  0,
		OverQuotaAction:   "block",
	}
	if err := srv.subOutputRepo.Create(outA); err != nil {
		t.Fatalf("创建输出 A 失败: %v", err)
	}

	var appliedScripts []string
	srv.runnerProvider = func(ctx context.Context, s *model.Server) (func(string) (string, error), error) {
		return func(script string) (string, error) {
			appliedScripts = append(appliedScripts, script)
			return "ok", nil
		}, nil
	}

	hasInLastApply := func(target string) bool {
		for i := len(appliedScripts) - 1; i >= 0; i-- {
			if strings.Contains(appliedScripts[i], "config.json") {
				return strings.Contains(appliedScripts[i], target)
			}
		}
		return false
	}

	// 1. 初始同步
	err := srv.SyncProxyClientsForServer(context.Background(), testServer.ID)
	if err != nil {
		t.Fatalf("SyncProxyClientsForServer failed: %v", err)
	}

	uuidA := subscriber.DeriveSubClientUUID(outA.ID, testNode.ID)
	hyPassA := subscriber.DeriveSubClientPassword(outA.ID, hyNode.ID, "hy-base-secret")
	tagA := subscriber.SubClientUserTag(outA.ID)
	if !hasInLastApply(uuidA) {
		t.Fatalf("Singbox 同步生成的配置应包含 outA 的专有 UUID: %s", uuidA)
	}
	if !hasInLastApply(hyPassA) {
		t.Fatalf("Singbox 同步生成的配置应包含 outA 的专有 Hysteria2 密码: %s", hyPassA)
	}
	if !hasInLastApply(tagA) {
		t.Fatalf("Singbox 同步生成的配置应包含 outA 的专有 userTag/Name: %s", tagA)
	}

	// 2. 超额阻断
	outA.TrafficUsedBytes = 25 * 1024 * 1024
	if err := srv.subOutputRepo.Update(outA); err != nil {
		t.Fatalf("Update outA failed: %v", err)
	}
	err = srv.SyncProxyClientsForServer(context.Background(), testServer.ID)
	if err != nil {
		t.Fatalf("SyncProxyClientsForServer failed: %v", err)
	}
	if hasInLastApply(uuidA) {
		t.Fatalf("Singbox 超额阻断后，配置严禁继续包含 outA 的 UUID: %s", uuidA)
	}
	if hasInLastApply(hyPassA) {
		t.Fatalf("Singbox 超额阻断后，配置严禁继续包含 outA 的 Hysteria2 密码: %s", hyPassA)
	}
}

func TestSubNodesRenameByGeoHandler(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	const path = "/api/v1/subscriptions/nodes/rename-by-geo"

	// 不支持的方法应返回 405
	doJSON(t, srv, http.MethodPut, path, nil, http.StatusMethodNotAllowed)

	// POST 异步启动，立即返回不阻塞
	started := doJSON(t, srv, http.MethodPost, path, nil, http.StatusOK)
	if started["ok"] != true {
		t.Fatalf("启动异步规范命名失败: %v", started)
	}
	task, ok := started["task"].(map[string]any)
	if !ok || task["running"] != true {
		t.Fatalf("应返回运行中任务状态: %v", started)
	}

	// GET 轮询任务结果（空节点池应立即完成）
	var result map[string]any
	for i := 0; i < 50; i++ {
		st := doJSON(t, srv, http.MethodGet, path, nil, http.StatusOK)
		if st["error"] != nil {
			t.Fatalf("异步规范命名返回错误: %v", st["error"])
		}
		if r, ok := st["result"].(map[string]any); ok {
			result = r
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if result == nil {
		t.Fatal("未在预期时间内拿到异步规范命名结果")
	}
	if result["scanned"] == nil || result["renamed"] == nil || result["unlisted"] == nil || result["timed_out"] == nil {
		t.Fatalf("结果统计字段不完整: %v", result)
	}

	// DELETE 恢复原名
	reset := doJSON(t, srv, http.MethodDelete, path, nil, http.StatusOK)
	if reset["ok"] != true {
		t.Fatalf("恢复原名失败: %v", reset)
	}
}
