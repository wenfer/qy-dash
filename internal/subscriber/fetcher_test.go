package subscriber

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/model"
)

// testIPGuard 放行 loopback 以便驱动 httptest 服务器，其余网段仍拒绝。
func testIPGuard(ip net.IP) error {
	if ip.IsLoopback() {
		return nil
	}
	return defaultIPGuard(ip)
}

// newTestFetcher 返回 dial/redirect 放行 loopback 的取源器（仅测试）。
func newTestFetcher() *Fetcher {
	return &Fetcher{guard: testIPGuard, resolver: net.DefaultResolver}
}

func TestFetcherSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("subscription-userinfo", "upload=0; download=89423456789; total=107374182400; expire=1767225600")
		w.Write([]byte("vless://uuid@a.com:443#A\n"))
	}))
	defer srv.Close()

	f := newTestFetcher()
	res, err := f.Fetch(context.Background(), srv.URL, nil, "", 5)
	if err != nil {
		t.Fatalf("拉取失败: %v", err)
	}
	if res.Content != "vless://uuid@a.com:443#A\n" {
		t.Fatalf("内容错误: %q", res.Content)
	}
	if res.ETag != `"v1"` {
		t.Fatalf("ETag 未透传: %q", res.ETag)
	}
	if res.UserInfo == "" {
		t.Fatalf("subscription-userinfo 未透传")
	}
}

func TestFetcherExtractUserInfo(t *testing.T) {
	cases := []struct {
		name     string
		header   string
		val      string
		expected string
	}{
		{"standard", "subscription-userinfo", "upload=10; download=20; total=100", "upload=10; download=20; total=100"},
		{"title-case", "Subscription-Userinfo", "upload=10; download=20; total=100", "upload=10; download=20; total=100"},
		{"camel-case", "Subscription-UserInfo", "upload=10; download=20; total=100", "upload=10; download=20; total=100"},
		{"userinfo-header", "userinfo", "upload=10; download=20; total=100", "upload=10; download=20; total=100"},
		{"dummy-null", "subscription-userinfo", "null", ""},
		{"dummy-undefined", "subscription-userinfo", "undefined", ""},
		{"dummy-none", "subscription-userinfo", "none", ""},
		{"whitespace", "subscription-userinfo", "   ", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := &http.Response{
				Header: http.Header{},
			}
			resp.Header.Set(tc.header, tc.val)
			got := extractUserInfo(resp)
			if got != tc.expected {
				t.Fatalf("extractUserInfo() got %q, want %q", got, tc.expected)
			}
		})
	}
}

func TestFetcherETagNegotiation(t *testing.T) {
	var gotINM string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotINM = r.Header.Get("If-None-Match")
		if gotINM == `"v1"` {
			w.Header().Set("ETag", `"v1"`)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Write([]byte("content"))
	}))
	defer srv.Close()

	f := newTestFetcher()

	// 首次：无 etag，正常返回
	res, err := f.Fetch(context.Background(), srv.URL, nil, "", 5)
	if err != nil {
		t.Fatalf("首次拉取失败: %v", err)
	}
	if res.NotModified || res.Content != "content" {
		t.Fatalf("首次应返回完整内容: %+v", res)
	}

	// 二次：带 etag，应 304
	res2, err := f.Fetch(context.Background(), srv.URL, nil, `"v1"`, 5)
	if err != nil {
		t.Fatalf("二次拉取失败: %v", err)
	}
	if !res2.NotModified {
		t.Fatalf("带 If-None-Match 应返回 304: %+v", res2)
	}
}

func TestFetcherCustomHeaders(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	f := newTestFetcher()
	_, err := f.Fetch(context.Background(), srv.URL, map[string]string{"User-Agent": "clash-verge/v1"}, "", 5)
	if err != nil {
		t.Fatalf("拉取失败: %v", err)
	}
	if gotUA != "clash-verge/v1" {
		t.Fatalf("自定义 User-Agent 未生效: %q", gotUA)
	}
}

func TestFetcherRejectsNonHTTPScheme(t *testing.T) {
	f := NewFetcher()
	for _, u := range []string{
		"file:///etc/passwd",
		"gopher://127.0.0.1:70/_test",
		"dict://127.0.0.1:2628/",
		"ftp://example.com/sub",
	} {
		if _, err := f.Fetch(context.Background(), u, nil, "", 5); err == nil {
			t.Fatalf("scheme %q 应被拒绝", u)
		}
	}
}

func TestFetcherRejectsPrivateIP(t *testing.T) {
	f := NewFetcher()
	cases := []string{
		"http://127.0.0.1/sub",
		"http://10.0.0.1/sub",
		"http://192.168.1.1/sub",
		"http://172.16.0.1/sub",
		"http://169.254.169.254/latest/meta-data", // 云元数据
		"http://[::1]/sub",
		"http://[fc00::1]/sub",
		"http://[::ffff:127.0.0.1]/sub", // IPv4-mapped
		"http://0.0.0.0/sub",
	}
	for _, u := range cases {
		if _, err := f.Fetch(context.Background(), u, nil, "", 5); err == nil {
			t.Fatalf("内网目标 %q 应被拒绝", u)
		}
	}
}

func TestFetcherRejectsRedirectToPrivate(t *testing.T) {
	// 初始服务器在 loopback（测试 guard 放行），重定向到内网 IP 必须被拒。
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://10.0.0.1/evil", http.StatusFound)
	}))
	defer srv.Close()

	f := newTestFetcher()
	if _, err := f.Fetch(context.Background(), srv.URL, nil, "", 5); err == nil {
		t.Fatalf("重定向到内网 IP 应被拒绝")
	}
}

func TestFetcherRedirectLimit(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 无限自重定向
		http.Redirect(w, r, srv.URL+"/loop", http.StatusFound)
	}))
	defer srv.Close()

	f := newTestFetcher()
	_, err := f.Fetch(context.Background(), srv.URL, nil, "", 5)
	if err == nil {
		t.Fatalf("超过 3 跳重定向应报错")
	}
}

func TestFetcherRedirectToFileSchemeRejected(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	}))
	defer srv.Close()

	f := newTestFetcher()
	if _, err := f.Fetch(context.Background(), srv.URL, nil, "", 5); err == nil {
		t.Fatalf("重定向到 file:// 应被拒绝")
	}
}

func TestFetcherBodySizeLimit(t *testing.T) {
	// 响应 10MB+1，应拒绝而非静默截断
	oversized := make([]byte, maxBodySize+1024)
	for i := range oversized {
		oversized[i] = 'A'
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(oversized)
	}))
	defer srv.Close()

	f := newTestFetcher()
	if _, err := f.Fetch(context.Background(), srv.URL, nil, "", 5); err == nil {
		t.Fatalf("超过 10MB 的响应体应被拒绝")
	}
}

func TestFetcherNonOKStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	f := newTestFetcher()
	if _, err := f.Fetch(context.Background(), srv.URL, nil, "", 5); err == nil {
		t.Fatalf("非 200 状态应报错")
	}
}

func TestDefaultIPGuard(t *testing.T) {
	blocked := []string{"127.0.0.1", "10.1.2.3", "192.168.0.1", "172.20.1.1", "169.254.169.254", "100.64.0.1", "::1", "fe80::1", "fc00::1", "::ffff:10.0.0.1"}
	for _, ipStr := range blocked {
		ip := net.ParseIP(ipStr)
		if ip == nil {
			t.Fatalf("测试 IP 无效: %s", ipStr)
		}
		if err := defaultIPGuard(ip); err == nil {
			t.Fatalf("IP %s 应被 defaultIPGuard 拒绝", ipStr)
		}
	}
	allowed := []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111"}
	for _, ipStr := range allowed {
		ip := net.ParseIP(ipStr)
		if err := defaultIPGuard(ip); err != nil {
			t.Fatalf("公网 IP %s 应被放行: %v", ipStr, err)
		}
	}
}

func TestFetcherTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
		w.Write([]byte("slow"))
	}))
	defer srv.Close()

	f := newTestFetcher()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := f.Fetch(ctx, srv.URL, nil, "", 5); err == nil {
		t.Fatalf("超时应报错")
	}
}

func TestFetchBuiltinNodes(t *testing.T) {
	nodes := []*model.XrayNode{
		{ShareLink: "vless://uuid-1@hk.example.com:443?security=reality#HK-01", Domain: "hk.example.com"},
		{ShareLink: "   "}, // 空白链接应跳过
		{ShareLink: "broken-link-without-scheme"},
	}
	out := FetchBuiltinNodes(nodes)
	if len(out) != 2 {
		t.Fatalf("应解析出 2 个内置节点（空白跳过、损坏透传）, got %d: %+v", len(out), out)
	}
	if out[0].Protocol != "vless" || out[0].Host != "hk.example.com" {
		t.Fatalf("内置节点解析错误: %+v", out[0])
	}
	if out[0].SourceName != "本系统自建节点" || out[0].SourceID != "builtin_xray" {
		t.Fatalf("内置节点来源标记错误: %+v", out[0])
	}
	if out[1].RawLink != "broken-link-without-scheme" {
		t.Fatalf("损坏链接应透传: %+v", out[1])
	}
}

func TestFetcherBuildRequestFailsOnBadURL(t *testing.T) {
	f := newTestFetcher()
	if _, err := f.Fetch(context.Background(), "http://", nil, "", 5); err == nil {
		t.Fatalf("缺少主机名应报错")
	}
}

func TestFetchBuiltinDualProtocolNodesWithoutCollision(t *testing.T) {
	// 模拟单台 VPS 上部署了 TCP (VLESS-Reality) 与 UDP (Hysteria2) 双协议节点，
	// 且即使历史原因 link 中的名字重名（未携带协议后缀），FetchBuiltinNodes 也能自动补齐后缀防止去重丢失。
	nodes := []*model.XrayNode{
		{
			Protocol:  model.ProtocolVLESSReality,
			Transport: "tcp",
			ShareLink: "vless://uuid-1@us.example.com:443?security=reality#US-dedirock",
			Domain:    "us.example.com",
		},
		{
			Protocol:  model.ProtocolHysteria2,
			Transport: "udp-quic",
			ShareLink: "hysteria2://pass-1@us.example.com:8443?sni=us.example.com&insecure=1#US-dedirock",
			Domain:    "us.example.com",
		},
	}
	out := FetchBuiltinNodes(nodes)
	if len(out) != 2 {
		t.Fatalf("应包含 2 个自建节点, got %d", len(out))
	}
	if !strings.Contains(out[0].Name, "[VLESS-REALITY]") {
		t.Errorf("TCP 节点应自动追加 [VLESS-REALITY] 后缀, got: %s", out[0].Name)
	}
	if !strings.Contains(out[1].Name, "[HYSTERIA2]") {
		t.Errorf("UDP 节点应自动追加 [HYSTERIA2] 后缀, got: %s", out[1].Name)
	}
	if out[0].Name == out[1].Name {
		t.Errorf("双协议节点名称不应重名冲突: %s vs %s", out[0].Name, out[1].Name)
	}

	// 验证按名称去重规则下不会误杀其中任一协议节点
	rule := &model.ConversionRule{
		DedupBy: model.DedupByName,
	}
	processed := ApplyRules(out, []*model.ConversionRule{rule}, "")
	if len(processed) != 2 {
		t.Fatalf("双协议节点按名称去重时不应被误删, 期望 2 个, 实际 %d 个", len(processed))
	}
}
