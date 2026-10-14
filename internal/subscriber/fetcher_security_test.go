package subscriber

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// ============================================================
// 取源安全回归测试（S-5 / S-6 / S-7）
//
// S-5: 拨号层 guard 对主机名不执行（net.ParseIP 返回 nil），
//      「DNS 重绑定防护」实际从未生效。
// S-6: *url.Error 含完整 URL（含 query token），经 last_error 回传前端，
//      绕过 URL 加密泄漏凭据。
// S-7: 重定向把用户配置的凭据头原样转发到别的主机，且允许 https→http 降级。
// ============================================================

// countingFetcher 返回一个统计 guard 调用次数的 Fetcher。
func countingFetcher(allowLoopback bool) (*Fetcher, *int) {
	calls := 0
	guard := func(ip net.IP) error {
		calls++
		if allowLoopback && ip.IsLoopback() {
			return nil
		}
		return defaultIPGuard(ip)
	}
	return &Fetcher{guard: guard, resolver: net.DefaultResolver}, &calls
}

// TestDialGuardRunsForHostname 是 S-5 的核心断言：
// 用主机名（非 IP 字面量）访问时，拨号层 guard 必须被执行。
func TestDialGuardRunsForHostname(t *testing.T) {
	// 必须用主机名而非 IP 字面量：IP 字面量走的是另一条分支
	const hostOnly = "localhost"
	if ip := net.ParseIP(hostOnly); ip != nil {
		t.Fatalf("测试前提不成立：%q 应是主机名", hostOnly)
	}

	f, calls := countingFetcher(true)
	// 端口换成不可达端口，只为触发 DialContext 而不要求连上
	dial := f.dialContext(time.Second)
	_, dialErr := dial(context.Background(), "tcp", net.JoinHostPort(hostOnly, "1"))
	if dialErr == nil {
		t.Skip("意外连接成功")
	}
	if *calls == 0 {
		t.Fatalf("主机名形式的目标未触发任何 guard 调用 —— DNS 重绑定防护仍然失效")
	}
}

// TestRedactURLErrorRemovesCredentials 是 S-6 的断言。
func TestRedactURLErrorRemovesCredentials(t *testing.T) {
	secret := "SUPER-SECRET-TOKEN-12345"
	rawURL := "https://sub.example.com/link/abc?token=" + secret + "&mu=0"
	origErr := &url.Error{Op: "Get", URL: rawURL, Err: context.DeadlineExceeded}

	got := redactURLError("拉取订阅源失败", origErr).Error()

	if strings.Contains(got, secret) {
		t.Fatalf("错误信息仍含订阅凭据: %s", got)
	}
	if strings.Contains(got, "token=") || strings.Contains(got, "/link/abc") {
		t.Fatalf("错误信息仍含 URL 路径/查询: %s", got)
	}
	if !strings.Contains(got, "sub.example.com") {
		t.Fatalf("脱敏后应保留主机名以便排查: %s", got)
	}

	// 非 url.Error 应原样保留语义
	plain := redactURLError("前缀", context.Canceled)
	if !strings.Contains(plain.Error(), "前缀") || !strings.Contains(plain.Error(), "canceled") {
		t.Fatalf("普通错误处理异常: %s", plain)
	}
	if redactURLError("x", nil) != nil {
		t.Fatalf("nil 错误应返回 nil")
	}
}

// TestFetchErrorDoesNotLeakURLCredentials 端到端确认错误信息不含 URL 凭据。
func TestFetchErrorDoesNotLeakURLCredentials(t *testing.T) {
	const secret = "TOKEN-LEAK-CANARY-98765"
	// 指向一个必然连不上的地址，触发网络错误
	f := NewFetcher()
	_, err := f.Fetch(context.Background(),
		"https://sub.invalid.example/link?token="+secret, nil, "", 2)
	if err == nil {
		t.Skip("该地址意外可达")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("Fetch 错误信息泄漏了订阅凭据: %s", err)
	}
}

// TestRedirectDoesNotForwardCredentialHeaders 是 S-7 的断言。
func TestRedirectDoesNotForwardCredentialHeaders(t *testing.T) {
	var leakedAuth, leakedToken string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leakedAuth = r.Header.Get("Authorization")
		leakedToken = r.Header.Get("X-Auth-Token")
		w.Write([]byte("ok"))
	}))
	defer target.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/landing", http.StatusFound)
	}))
	defer origin.Close()

	// 放行 loopback 以驱动本地测试服务器；本用例只验证 header 是否被转发
	f := newTestFetcher()
	headers := map[string]string{
		"Authorization": "Bearer LEAKME",
		"X-Auth-Token":  "SUPER-SECRET-API-KEY",
	}
	if _, err := f.Fetch(context.Background(), origin.URL, headers, "", 5); err != nil {
		t.Fatalf("跨主机重定向应被允许（仅剥离凭据头）: %v", err)
	}
	if leakedAuth != "" || leakedToken != "" {
		t.Fatalf("凭据头被转发到别的主机: Authorization=%q X-Auth-Token=%q", leakedAuth, leakedToken)
	}
}

// TestSameHostRedirectKeepsHeaders 确认同主机重定向仍保留 header。
func TestSameHostRedirectKeepsHeaders(t *testing.T) {
	var got string
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/end", http.StatusFound)
	})
	mux.HandleFunc("/end", func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("X-Auth-Token")
		w.Write([]byte("ok"))
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	f := newTestFetcher()
	if _, err := f.Fetch(context.Background(), srv.URL+"/start",
		map[string]string{"X-Auth-Token": "SAME-HOST-TOKEN"}, "", 5); err != nil {
		t.Fatalf("同主机重定向应成功: %v", err)
	}
	if got != "SAME-HOST-TOKEN" {
		t.Fatalf("同主机重定向不应剥离 header, got %q", got)
	}
}

// TestSameHostHelper 覆盖主机比较的边界。
func TestSameHostHelper(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"a.com", "a.com", true},
		{"A.com", "a.com", true},
		{"a.com:80", "a.com", true}, // 省略端口按 http 默认
		{"a.com", "b.com", false},
		{"a.com:8080", "b.com:8080", false},
		// 不同端口 = 不同来源，绝不能沿用凭据头
		{"127.0.0.1:1234", "127.0.0.1:5678", false},
		{"a.com:443", "a.com", false}, // 443 不可省略为 80
		{"[::1]:80", "[::1]", true},
	}
	for _, c := range cases {
		if got := sameHost(c.a, c.b); got != c.want {
			t.Fatalf("sameHost(%q,%q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
