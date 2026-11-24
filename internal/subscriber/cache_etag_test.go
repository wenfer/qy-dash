package subscriber

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"qy-dash/internal/model"
)

// ============================================================
// 订阅缓存键与 ETag 协商机制单元测试
//
// 这三个用例对应三个曾被漏掉的真实场景盲区：
//   1. 上游支持 ETag（返回 304）
//   2. 真实 Clash 订阅以 mixed-port: 等端口键打头
//   3. vmess 携带 scy 加密方式且开启 TLS
// ============================================================

// ---- P0-1：渲染路径复用 ETag 导致 304 被当成拉取失败 → 客户端 502 ----

// etagUpstream 启动一个支持 ETag 协商的上游。
func etagUpstream(t *testing.T, content string, conditional bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		if conditional && r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write([]byte(content))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestServeOutputWithETagSource 回归：后台刷新记录 ETag 后，
// 客户端拉取必须仍能拿到内容，而不是「全部源拉取失败」。
func TestServeOutputWithETagSource(t *testing.T) {
	f := newMgrFixture(t)
	content := base64Encode("vless://u1@a.example.com:443#A")
	srv := etagUpstream(t, content, true) // 支持 304
	f.mgr.fetcher = newTestFetcher()

	src := f.seedRemoteSource(t, "支持ETag的机场", srv.URL, 0)
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("首次刷新失败: %v", err)
	}
	stored, _ := f.sourceRepo.GetByID(src.ID)
	if stored.LastETag == "" {
		t.Fatalf("前置条件不成立：LastETag 应已记录")
	}

	out := &model.SubscriptionOutput{
		Name: "输出", Token: "tok_etag", Format: model.OutputFormatV2ray,
		SourceIDs: []string{src.ID}, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatal(err)
	}

	// 关键：此刻 LastETag 已存在，渲染路径若复用它就会拿到 304
	served, err := f.mgr.ServeOutput(context.Background(), out.ID, "")
	if err != nil {
		t.Fatalf("上游支持 ETag 时客户端拉取不应失败（曾稳定返回 502）: %v", err)
	}
	if served.NodeCount != 1 {
		t.Fatalf("应服务 1 个节点, got %d", served.NodeCount)
	}
	decoded, _ := base64.StdEncoding.DecodeString(served.Content)
	if !contains(string(decoded), "vless://u1@a.example.com:443") {
		t.Fatalf("服务内容错误: %q", string(decoded))
	}
}

// TestServeOutputWithETagAfterCacheExpiry 回归：缓存过期后再次拉取，
// 仍不得因 304 而失败（这是线上稳定 502 的那条路径）。
func TestServeOutputWithETagAfterCacheExpiry(t *testing.T) {
	f := newMgrFixture(t)
	// Keep liveness deterministic: background probes must not depend on
	// example.com DNS resolving or the CI runner's external network timing.
	live := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(live.Close)
	content := base64Encode("vless://u1@" + strings.TrimPrefix(live.URL, "http://") + "#A")
	srv := etagUpstream(t, content, true)
	f.mgr.fetcher = newTestFetcher()

	src := f.seedRemoteSource(t, "支持ETag的机场", srv.URL, 0)
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatal(err)
	}
	out := &model.SubscriptionOutput{
		Name: "输出", Token: "tok_etag2", Format: model.OutputFormatV2ray,
		SourceIDs: []string{src.ID}, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatal(err)
	}
	if _, err := f.mgr.ServeOutput(context.Background(), out.ID, ""); err != nil {
		t.Fatalf("首次服务失败: %v", err)
	}

	// 模拟后台再次刷新（上游返回 304，last_success_at 更新 → 缓存键变化）
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("二次刷新（304）不应视为失败: %v", err)
	}
	// 并让缓存过期，强制走重建路径
	if err := f.markCacheExpired(out.ID); err != nil {
		t.Fatal(err)
	}

	served, err := f.mgr.ServeOutput(context.Background(), out.ID, "")
	if err != nil {
		t.Fatalf("缓存过期后拉取不应因 304 失败（线上稳定 502 的根因）: %v", err)
	}
	if served.NodeCount != 1 {
		t.Fatalf("应仍服务 1 个节点, got %d", served.NodeCount)
	}
}

// TestRefreshSourceStillUsesETag 确认修复没有破坏后台的 ETag 协商：
// 后台刷新仍应发送 If-None-Match 并正确处理 304。
func TestRefreshSourceStillUsesETag(t *testing.T) {
	f := newMgrFixture(t)
	srv := etagUpstream(t, base64Encode("vless://u1@a.example.com:443#A"), true)
	f.mgr.fetcher = newTestFetcher()

	src := f.seedRemoteSource(t, "机场", srv.URL, 0)
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("首次刷新失败: %v", err)
	}
	first, _ := f.sourceRepo.GetByID(src.ID)
	hashAfterFirst := first.ContentHash

	// 第二次刷新会带 If-None-Match → 304 → 应视为成功且内容哈希不变
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("后台 304 刷新应成功而非报错: %v", err)
	}
	second, _ := f.sourceRepo.GetByID(src.ID)
	if second.LastStatus != model.SubStatusOK {
		t.Fatalf("304 后状态应为 ok, got %q (%s)", second.LastStatus, second.LastError)
	}
	if second.ContentHash != hashAfterFirst {
		t.Fatalf("304 表示内容未变，content_hash 应保持不变")
	}
}

// ---- P0-2：真实 Clash 订阅以 mixed-port: 打头时被漏判 ----

const realWorldClash = `mixed-port: 7890
allow-lan: true
mode: rule
log-level: info
ipv6: true
dns:
  enable: true
  nameserver:
    - 223.5.5.5
proxies:
  - name: "🇭🇰 香港 01"
    type: vless
    server: hk01.example.com
    port: 443
    uuid: a8098c1a-f86e-11da-bd1a-00112444be1e
    tls: true
    servername: itunes.apple.com
  - name: "🇯🇵 日本 02"
    type: trojan
    server: jp02.example.com
    port: 8443
    password: pw-jp
proxy-groups:
  - name: "🚀 节点选择"
    type: select
    proxies: ["♻️ 自动选择"]
rules:
  - MATCH,🚀 节点选择
`

// TestDetectFormatRealWorldClash 回归：Clash 判定不能依赖「以 proxies: 开头」。
func TestDetectFormatRealWorldClash(t *testing.T) {
	if got := DetectFormat(realWorldClash); got != FormatClash {
		t.Fatalf("以 mixed-port: 打头的真实 Clash 配置应判为 clash, got %q", got)
	}
	nodes, err := ParseContent(realWorldClash)
	if err != nil {
		t.Fatalf("解析真实 Clash 配置失败: %v", err)
	}
	if len(nodes) != 2 {
		t.Fatalf("应解析出 2 个节点, got %d: %+v", len(nodes), nodes)
	}
}

// TestDetectFormatNoFalsePositive 确认放宽判定不会误伤其它格式。
func TestDetectFormatNoFalsePositive(t *testing.T) {
	cases := []struct{ name, content, want string }{
		{"v2ray base64", base64Encode("vless://u@a.com:443#A"), FormatV2ray},
		{"singbox", `{"outbounds":[{"type":"trojan"}]}`, FormatSingbox},
		{"纯文本 URI", "vless://u@a.com:443#A", FormatPlain},
		{"仅 proxy-groups 无 proxies", "proxy-groups:\n  - name: x\n    type: select\n", FormatPlain},
		{"空内容", "", FormatPlain},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := DetectFormat(c.content); got != c.want {
				t.Fatalf("DetectFormat = %q, want %q", got, c.want)
			}
		})
	}
}

// TestClashSubscriptionEndToEnd 回归端到端：以 mixed-port 开头的订阅
// 经 RefreshSource 后必须有节点数，且状态为 ok（曾静默产出 0 节点）。
func TestClashSubscriptionEndToEnd(t *testing.T) {
	f := newMgrFixture(t)
	upstreamURL := f.newUpstream(t, realWorldClash)
	f.mgr.fetcher = newTestFetcher()

	src := f.seedRemoteSource(t, "Clash机场", upstreamURL, 0)
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("刷新失败: %v", err)
	}
	got, _ := f.sourceRepo.GetByID(src.ID)
	if got.LastStatus != model.SubStatusOK {
		t.Fatalf("状态应为 ok, got %q (%s)", got.LastStatus, got.LastError)
	}
	if got.NodeCount != 2 {
		t.Fatalf("应解析出 2 个节点, got %d（曾静默为 0）", got.NodeCount)
	}

	pv := f.mgr.PreviewSource(context.Background(), src.ID)
	if !pv.OK {
		t.Fatalf("预览失败: %s", pv.Error)
	}
	if pv.FormatDetected != FormatClash {
		t.Fatalf("预览应识别为 clash, got %q", pv.FormatDetected)
	}
	if pv.NodeCount != 2 {
		t.Fatalf("预览节点数应为 2, got %d", pv.NodeCount)
	}
}

// ---- P0-3：vmess 的 scy 被 TLS 覆盖，渲染出 cipher: tls ----

// TestVmessScyNotOverwrittenByTLS 回归：scy 与 security 是两个独立维度。
func TestVmessScyNotOverwrittenByTLS(t *testing.T) {
	vm := `{"v":"2","ps":"日本","add":"jp.example.com","port":"443","id":"uuid-1","scy":"aes-128-gcm","net":"ws","tls":"tls","sni":"jp.example.com"}`
	node, err := ParseURI("vmess://" + base64Encode(vm))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if node.Params["scy"] != "aes-128-gcm" {
		t.Fatalf("scy 应为 aes-128-gcm, got %q", node.Params["scy"])
	}
	if node.Params["security"] != "tls" {
		t.Fatalf("security 应为 tls, got %q", node.Params["security"])
	}

	// Clash 输出的 cipher 必须是合法加密方式，不能是 tls
	out, err := Render([]model.ProxyNode{node}, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatal(err)
	}
	if contains(out.Content, "cipher: tls") {
		t.Fatalf("Clash 输出不得出现 cipher: tls（非法值，Mihomo 会拒绝加载）:\n%s", out.Content)
	}
	if !contains(out.Content, "cipher: aes-128-gcm") {
		t.Fatalf("Clash 输出应保留 scy:\n%s", out.Content)
	}

	// sing-box 的 method 字段同样不应被 TLS 状态污染
	sb, err := Render([]model.ProxyNode{node}, model.OutputFormatSingbox)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(sb.Content, `"method": "aes-128-gcm"`) {
		t.Fatalf("sing-box vmess 应输出 method: aes-128-gcm:\n%s", sb.Content)
	}
	if !contains(sb.Content, `"enabled": true`) {
		t.Fatalf("sing-box 应仍正确表达 TLS:\n%s", sb.Content)
	}
}

// TestVmessScyRoundTrip 确认 vmess 的 scy 能经 v2ray 链接往返。
func TestVmessScyRoundTrip(t *testing.T) {
	vm := `{"v":"2","ps":"JP","add":"jp.example.com","port":"443","id":"uuid-1","scy":"chacha20-poly1305","net":"tcp","tls":"tls"}`
	original, err := ParseURI("vmess://" + base64Encode(vm))
	if err != nil {
		t.Fatal(err)
	}
	out, err := Render([]model.ProxyNode{original}, model.OutputFormatV2ray)
	if err != nil {
		t.Fatal(err)
	}
	decoded, _ := base64.StdEncoding.DecodeString(out.Content)
	back, err := ParseURI(strings.TrimSpace(string(decoded)))
	if err != nil {
		t.Fatalf("往返解析失败: %v", err)
	}
	if back.Params["scy"] != "chacha20-poly1305" {
		t.Fatalf("scy 往返丢失: got %q", back.Params["scy"])
	}
	if back.Params["security"] != "tls" {
		t.Fatalf("TLS 状态往返丢失: got %q", back.Params["security"])
	}
}

// TestClashParserRoutesCipherByProtocol 确认 Clash 解析按协议路由 cipher 字段。
func TestClashParserRoutesCipherByProtocol(t *testing.T) {
	content := `proxies:
  - name: "ss"
    type: ss
    server: ss.example.com
    port: 8388
    cipher: aes-256-gcm
    password: pw
  - name: "vmess"
    type: vmess
    server: vm.example.com
    port: 443
    uuid: uuid-1
    cipher: aes-128-gcm
    tls: true
`
	nodes, err := ParseClashYAML(content)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 {
		t.Fatalf("应有 2 个节点, got %d", len(nodes))
	}
	if nodes[0].Params["method"] != "aes-256-gcm" {
		t.Fatalf("ss 的 cipher 应落到 method: %+v", nodes[0].Params)
	}
	if nodes[1].Params["scy"] != "aes-128-gcm" {
		t.Fatalf("vmess 的 cipher 应落到 scy: %+v", nodes[1].Params)
	}
	if nodes[1].Params["security"] != "tls" {
		t.Fatalf("vmess 的 tls 应落到 security: %+v", nodes[1].Params)
	}
}

// ============================================================
// 缓存键覆盖源配置维度（回归：改配置后客户端在 TTL 内吃旧内容）
// ============================================================

// TestCacheKeyReflectsSourceConfigChanges 确认所有影响输出的源配置变更都会换键。
func TestCacheKeyReflectsSourceConfigChanges(t *testing.T) {
	f := newMgrFixture(t)
	urlA := f.newUpstream(t, b64Sub("vless://u1@a.example.com:443#A"))
	src := f.seedRemoteSource(t, "机场A", urlA, 0)
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("刷新失败: %v", err)
	}
	out := &model.SubscriptionOutput{
		Name: "输出", Token: "tok_cfg", Format: model.OutputFormatV2ray,
		SourceIDs: []string{src.ID}, CacheTTLSec: 86400, Enabled: true, // 最大 TTL：最易暴露问题
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatal(err)
	}

	keyOf := func(t *testing.T, label string) string {
		t.Helper()
		fetched, _ := f.outputRepo.GetByID(out.ID)
		key, err := f.mgr.cacheKey(fetched, nil, model.OutputFormatV2ray)
		if err != nil {
			t.Fatalf("[%s] 计算缓存键失败: %v", label, err)
		}
		return key
	}
	base := keyOf(t, "初始")

	mutations := []struct {
		label string
		apply func(t *testing.T, s *model.SubscriptionSource)
	}{
		{"URL 变更", func(t *testing.T, s *model.SubscriptionSource) { s.URLPlain = urlA + "?changed=1" }},
		{"启用状态变更", func(t *testing.T, s *model.SubscriptionSource) { s.Enabled = false }},
		{"上游格式变更", func(t *testing.T, s *model.SubscriptionSource) { s.Format = model.SubFormatClash }},
		{"拼接顺序变更", func(t *testing.T, s *model.SubscriptionSource) { s.SortOrder = 9 }},
		{"源名称变更（影响 {source} 占位符）", func(t *testing.T, s *model.SubscriptionSource) { s.Name = "改名了" }},
		{"自定义请求头变更", func(t *testing.T, s *model.SubscriptionSource) { s.RequestHeaders = `{"User-Agent":"x"}` }},
	}

	for _, m := range mutations {
		t.Run(m.label, func(t *testing.T) {
			// 每个子用例都从干净状态开始，避免相互污染
			if err := f.sourceRepo.Delete(src.ID); err != nil {
				t.Fatal(err)
			}
			fresh := f.seedRemoteSource(t, "机场A", urlA, 0)
			if err := f.mgr.RefreshSource(context.Background(), fresh.ID); err != nil {
				t.Fatalf("刷新失败: %v", err)
			}
			outs, _ := f.outputRepo.List()
			if len(outs) == 0 {
				t.Fatal("输出丢失")
			}
			target := outs[0]
			target.SourceIDs = []string{fresh.ID}
			if err := f.outputRepo.Update(target); err != nil {
				t.Fatal(err)
			}
			before, err := f.mgr.cacheKey(target, nil, model.OutputFormatV2ray)
			if err != nil {
				t.Fatal(err)
			}

			cur, _ := f.sourceRepo.GetByID(fresh.ID)
			m.apply(t, cur)
			if err := f.sourceRepo.Update(cur); err != nil {
				t.Fatal(err)
			}
			reloaded, _ := f.sourceRepo.GetByID(fresh.ID)
			after, err := f.mgr.cacheKey(target, nil, model.OutputFormatV2ray)
			if err != nil {
				t.Fatal(err)
			}
			_ = reloaded
			if before == after {
				t.Fatalf("%s 后缓存键未变化，客户端将在 TTL(%ds)内继续吃旧内容", m.label, 86400)
			}
		})
	}
	_ = base
}

// TestCacheKeyStableAcrossBackgroundRefresh 确认后台刷新（含 304）
// 不再让缓存键抖动——修复前 last_success_at 入键会导致每轮刷新都重建。
func TestCacheKeyStableAcrossBackgroundRefresh(t *testing.T) {
	f := newMgrFixture(t)
	content := b64Sub("vless://u1@a.example.com:443#A")
	srv := etagUpstream(t, content, true)
	f.mgr.fetcher = newTestFetcher()

	src := f.seedRemoteSource(t, "机场A", srv.URL, 0)
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatal(err)
	}
	out := &model.SubscriptionOutput{
		Name: "输出", Token: "tok_stable", Format: model.OutputFormatV2ray,
		SourceIDs: []string{src.ID}, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatal(err)
	}
	fetched, _ := f.outputRepo.GetByID(out.ID)
	keyBefore, err := f.mgr.cacheKey(fetched, nil, model.OutputFormatV2ray)
	if err != nil {
		t.Fatal(err)
	}

	// 后台再刷新一次：上游回 304，last_success_at / updated_at 均会变动
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("304 刷新应成功: %v", err)
	}
	keyAfter, err := f.mgr.cacheKey(fetched, nil, model.OutputFormatV2ray)
	if err != nil {
		t.Fatal(err)
	}
	if keyBefore != keyAfter {
		t.Fatalf("上游未变（304）时缓存键不应变化，否则每轮后台刷新都会让客户端缓存失效")
	}
}

// TestHashNodesDetectsCredentialRotation 确认凭据轮换能被内容指纹感知。
func TestHashNodesDetectsCredentialRotation(t *testing.T) {
	base := []model.ProxyNode{{
		Protocol: "vless", Name: "节点", Host: "a.example.com", Port: 443,
		Params: map[string]string{"uuid": "uuid-A", "security": "tls"},
	}}
	rotated := []model.ProxyNode{{
		Protocol: "vless", Name: "节点", Host: "a.example.com", Port: 443,
		Params: map[string]string{"uuid": "uuid-B", "security": "tls"},
	}}
	if hashNodes(base) == hashNodes(rotated) {
		t.Fatalf("uuid 轮换必须改变 content_hash，否则客户端会一直拿到失效凭据")
	}
	// 同一内容、不同 map 写入顺序 → 指纹必须稳定
	shuffled := []model.ProxyNode{{
		Protocol: "vless", Name: "节点", Host: "a.example.com", Port: 443,
		Params: map[string]string{"security": "tls", "uuid": "uuid-A"},
	}}
	if hashNodes(base) != hashNodes(shuffled) {
		t.Fatalf("Params 遍历顺序不同不应影响指纹")
	}
	// 名称变化也应被感知
	renamed := []model.ProxyNode{{
		Protocol: "vless", Name: "新名称", Host: "a.example.com", Port: 443,
		Params: map[string]string{"uuid": "uuid-A", "security": "tls"},
	}}
	if hashNodes(base) == hashNodes(renamed) {
		t.Fatalf("节点改名必须改变 content_hash")
	}
}
