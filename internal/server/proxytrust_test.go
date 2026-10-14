package server

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// ============================================================
// 反向代理信任策略回归测试
//
// 修复前：getClientIP 无条件采信 CF-Connecting-IP / X-Forwarded-For，
// 而默认部署是 2026:2026 直连公网，任何人都能伪造这两个头：
//   - 公开订阅端点限流被绕过（换头即得新令牌桶）
//   - Agent 上报写入 servers.Host / DetectedIPv4
//
// 修复后：默认不信任任何代理头；仅当对端属于显式配置的可信网段时才采信。
// ============================================================

// newRequest 构造一个指定对端与代理头的请求。
// IPv6 对端按 net 包约定写作 [addr]:port。
func newRequest(peer, cfIP, xff string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/sub/whatever", nil)
	if ip := net.ParseIP(peer); ip != nil && ip.To4() == nil {
		req.RemoteAddr = "[" + peer + "]:40000"
	} else {
		req.RemoteAddr = peer + ":40000"
	}
	if cfIP != "" {
		req.Header.Set("CF-Connecting-IP", cfIP)
	}
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	return req
}

// srvWithProxies 构造指定可信代理配置的面板。
func srvWithProxies(t *testing.T, cidrs string) *Server {
	t.Helper()
	srv, cleanup := setupTestServer(t)
	srv.trustedProxies = newProxyTrust(cidrs)
	t.Cleanup(cleanup)
	return srv
}

// TestClientIPIgnoresSpoofedHeadersByDefault 是核心断言：
// 默认（未配置可信代理）时，伪造的代理头必须被完全忽略。
func TestClientIPIgnoresSpoofedHeadersByDefault(t *testing.T) {
	srv := srvWithProxies(t, "")

	cases := []struct {
		name string
		peer string
		cfIP string
		xff  string
		want string
	}{
		{"无任何头", "203.0.113.5", "", "", "203.0.113.5"},
		{"伪造 CF-Connecting-IP", "203.0.113.5", "1.2.3.4", "", "203.0.113.5"},
		{"伪造 XFF", "203.0.113.5", "", "1.2.3.4", "203.0.113.5"},
		{"两个头都伪造", "203.0.113.5", "1.2.3.4", "5.6.7.8", "203.0.113.5"},
		{"伪造回环地址", "203.0.113.5", "127.0.0.1", "", "203.0.113.5"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := srv.getClientIP(newRequest(c.peer, c.cfIP, c.xff)); got != c.want {
				t.Fatalf("clientIP = %q, want %q（伪造头不应被采信）", got, c.want)
			}
		})
	}
}

// TestClientIPTrustsHeadersFromConfiguredProxy 确认配置后能正确还原真实客户端。
func TestClientIPTrustsHeadersFromConfiguredProxy(t *testing.T) {
	// 同时声明 IPv4 与 IPv6 可信网段，覆盖双栈反代
	srv := srvWithProxies(t, "10.0.0.0/8, 172.16.0.0/12, fd00::/8")

	cases := []struct {
		name string
		peer string
		cfIP string
		xff  string
		want string
	}{
		{"可信代理+CF头", "10.0.0.1", "1.2.3.4", "", "1.2.3.4"},
		{"可信代理+XFF", "10.0.0.1", "", "5.6.7.8", "5.6.7.8"},
		{"CF头优先于XFF", "10.0.0.1", "1.2.3.4", "5.6.7.8", "1.2.3.4"},
		{"可信代理但无头", "10.0.0.1", "", "", "10.0.0.1"},
		{"非可信对端即使有头也忽略", "203.0.113.5", "1.2.3.4", "5.6.7.8", "203.0.113.5"},
		{"IPv6 可信代理", "fd00::1", "", "2001:db8::5", "2001:db8::5"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := srv.getClientIP(newRequest(c.peer, c.cfIP, c.xff)); got != c.want {
				t.Fatalf("clientIP = %q, want %q", got, c.want)
			}
		})
	}
}

// TestClientIPXFFTakesRightmostUntrusted 确认 XFF 取「最右侧不可信项」，
// 而不是最左侧——最左侧由客户端自行填写，取它等于允许伪造。
func TestClientIPXFFTakesRightmostUntrusted(t *testing.T) {
	srv := srvWithProxies(t, "10.0.0.0/8")

	cases := []struct {
		name string
		xff  string
		want string
	}{
		{
			name: "攻击者在最左侧塞入伪造IP",
			xff:  "1.1.1.1, 9.9.9.9, 10.0.0.1",
			want: "9.9.9.9", // 10.0.0.1 可信被跳过，9.9.9.9 才是最近的不可信项
		},
		{
			name: "多级可信代理全部跳过",
			xff:  "1.1.1.1, 10.0.0.2, 10.0.0.3",
			want: "1.1.1.1",
		},
		{
			name: "全部可信则回退到对端",
			xff:  "10.0.0.5, 10.0.0.6",
			want: "10.0.0.1",
		},
		{
			name: "含空条目应被跳过",
			xff:  "1.1.1.1,, 10.0.0.1",
			want: "1.1.1.1",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := srv.getClientIP(newRequest("10.0.0.1", "", c.xff)); got != c.want {
				t.Fatalf("clientIP = %q, want %q", got, c.want)
			}
		})
	}
}

// TestClientIPMalformedHeadersFallback 确认畸形头安全回退到对端而非报错。
func TestClientIPMalformedHeadersFallback(t *testing.T) {
	srv := srvWithProxies(t, "10.0.0.0/8")

	cases := []struct{ name, cfIP, xff string }{
		{"CF头不是IP", "not-an-ip", ""},
		{"XFF含不可解析项", "", "garbage, 1.2.3.4"},
		{"XFF全为空", "", " , , "},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := srv.getClientIP(newRequest("10.0.0.1", c.cfIP, c.xff))
			if got == "" {
				t.Fatalf("不应返回空 IP")
			}
			// 畸形 CF 头：应忽略它并继续看 XFF / 对端
			if c.name == "CF头不是IP" && got != "10.0.0.1" {
				t.Fatalf("畸形 CF 头应被忽略并回退到对端, got %q", got)
			}
		})
	}
}

// TestProxyTrustParsing 覆盖 CIDR 解析的边界。
func TestProxyTrustParsing(t *testing.T) {
	cases := []struct {
		name        string
		cidrs       string
		wantEmpty   bool
		trustedIP   string
		untrustedIP string
	}{
		{"空字符串", "", true, "", ""},
		{"仅空白", "   ", true, "", ""},
		{"单个CIDR", "10.0.0.0/8", false, "10.1.2.3", "203.0.113.1"},
		{"多个CIDR", "10.0.0.0/8,192.168.1.0/24", false, "192.168.1.9", "8.8.8.8"},
		{"单个IP", "203.0.113.7", false, "203.0.113.7", "203.0.113.8"},
		{"IPv6", "fd00::/8", false, "fd00::99", "2001:db8::1"},
		{"混入非法项应被忽略而非全盘失效", "10.0.0.0/8,garbage,192.168.0.0/16", false, "192.168.5.5", "8.8.8.8"},
		{"全非法则视为不信任", "garbage,bad", true, "", ""},
		{"尾随逗号", "10.0.0.0/8,", false, "10.9.9.9", "1.1.1.1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			trust := newProxyTrust(c.cidrs)
			if trust.empty() != c.wantEmpty {
				t.Fatalf("empty = %v, want %v", trust.empty(), c.wantEmpty)
			}
			if c.wantEmpty {
				return
			}
			if !trust.isTrusted(parseIP(t, c.trustedIP)) {
				t.Fatalf("%s 应被信任", c.trustedIP)
			}
			if trust.isTrusted(parseIP(t, c.untrustedIP)) {
				t.Fatalf("%s 不应被信任", c.untrustedIP)
			}
		})
	}
}

// TestRateLimitNotBypassableBySpoofedHeader 是本次修复的落点：
// 攻击者换 XFF 不得获得新的令牌桶。
func TestRateLimitNotBypassableBySpoofedHeader(t *testing.T) {
	srv := srvWithProxies(t, "")
	// 额度设为 1 次，第二次必须被限流
	srv.subRateLimiter = newSubLimiterWith(1, 1)

	spoofed := []string{"1.1.1.1", "2.2.2.2", "3.3.3.4", "4.4.4.4", "5.5.5.5"}
	limited := false
	for _, fake := range spoofed {
		req := httptest.NewRequest(http.MethodGet, "/sub/tok", nil)
		req.RemoteAddr = "203.0.113.99:12345" // 对端固定
		req.Header.Set("X-Forwarded-For", fake)
		req.Header.Set("CF-Connecting-IP", fake)
		w := httptest.NewRecorder()
		srv.Router().ServeHTTP(w, req)

		if w.Code == http.StatusTooManyRequests {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatalf("连续 %d 次伪造不同 XFF 仍未触发限流 —— 限流绕过依然存在", len(spoofed))
	}
}

// TestRateLimitStillWorksBehindTrustedProxy 确认配置反代后限流仍按真实客户端分桶。
func TestRateLimitStillWorksBehindTrustedProxy(t *testing.T) {
	srv := srvWithProxies(t, "10.0.0.0/8")
	srv.subRateLimiter = newSubLimiterWith(1, 1)

	// 同一真实客户端的多次请求应共享桶
	req := httptest.NewRequest(http.MethodGet, "/sub/tok", nil)
	req.RemoteAddr = "10.0.0.1:12345"
	req.Header.Set("X-Forwarded-For", "198.51.100.7")

	first := httptest.NewRecorder()
	srv.Router().ServeHTTP(first, req)
	if first.Code == http.StatusTooManyRequests {
		t.Fatalf("首次请求不应被限流")
	}
	second := httptest.NewRecorder()
	srv.Router().ServeHTTP(second, req)
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("同一真实客户端第二次请求应被限流, got %d", second.Code)
	}
}

func parseIP(t *testing.T, s string) net.IP {
	t.Helper()
	ip := net.ParseIP(s)
	if ip == nil {
		t.Fatalf("测试数据 %q 不是合法 IP", s)
	}
	return ip
}
