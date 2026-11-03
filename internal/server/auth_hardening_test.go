package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"qy-dash/internal/model"
)

// ============================================================
// S-4 / S-8 回归测试
//
// S-4: WebSocket CheckOrigin 曾无条件放行 → 恶意页面可跨源连 /ws/tty 拿 root shell
// S-8: 登录零失败计数 → 可无限爆破；logout 空实现 → 旧 token 7 天内仍有效
// ============================================================

func loginReq(t *testing.T, srv *Server, user, pass, ip string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": user, "password": pass})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = ip + ":12345"
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	return w
}

// TestLoginBruteForceIsThrottled 确认连续错误登录会被锁定。
func TestLoginBruteForceIsThrottled(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	const ip = "203.0.113.7"
	hitLocked := false
	lockedCode := 0
	for i := 0; i < loginMaxFailures+5; i++ {
		w := loginReq(t, srv, "admin", "wrong-password", ip)
		if w.Code == http.StatusTooManyRequests {
			hitLocked = true
			lockedCode = w.Code
			break
		}
	}
	if !hitLocked {
		t.Fatalf("连续 %d 次错误登录仍未被锁定 —— 登录接口可被无限爆破", loginMaxFailures+5)
	}
	if lockedCode != http.StatusTooManyRequests {
		t.Fatalf("锁定状态码异常: %d", lockedCode)
	}

	// 锁定期间即使密码正确也应被拒（防爆破的核心）
	w := loginReq(t, srv, "admin", "admin123", ip)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("锁定期间正确密码被放行: %d", w.Code)
	}
}

// TestLoginLimitIsPerIPAndUsername 确认不同 IP / 不同账号互不影响，
// 避免一个共享出口 IP 的用户把所有人锁在门外。
func TestLoginLimitIsPerIPAndUsername(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	for i := 0; i < loginMaxFailures+3; i++ {
		loginReq(t, srv, "admin", "wrong", "203.0.113.1")
	}
	// 另一个 IP 的正确登录不受影响
	if w := loginReq(t, srv, "admin", "admin123", "203.0.113.2"); w.Code != http.StatusOK {
		t.Fatalf("其他 IP 的正确登录被误锁: %d %s", w.Code, w.Body.String())
	}
}

// TestLoginSuccessResetsCounter 确认成功登录会清空失败计数。
func TestLoginSuccessResetsCounter(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	const ip = "203.0.113.20"
	for i := 0; i < loginMaxFailures-2; i++ {
		loginReq(t, srv, "admin", "wrong", ip)
	}
	if w := loginReq(t, srv, "admin", "admin123", ip); w.Code != http.StatusOK {
		t.Fatalf("正确登录失败: %d", w.Code)
	}
	// 计数已清零，可以再错几次而不被锁
	for i := 0; i < loginMaxFailures-2; i++ {
		if w := loginReq(t, srv, "admin", "wrong", ip); w.Code == http.StatusTooManyRequests {
			t.Fatalf("成功登录后失败计数未清零，第 %d 次即被锁", i+1)
		}
	}
}

// TestLogoutRevokesToken 确认登出后旧 token 立即失效（修复前是空实现）。
func TestLogoutRevokesToken(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	w := loginReq(t, srv, "admin", "admin123", "203.0.113.30")
	if w.Code != http.StatusOK {
		t.Fatalf("登录失败: %d", w.Code)
	}
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &loginResp)
	if loginResp.Token == "" {
		t.Fatal("未取到 token")
	}

	// 登出前可用
	if _, valid := srv.ValidateAuthToken(loginResp.Token); !valid {
		t.Fatal("登出前 token 应有效")
	}

	// 登出
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	req.Header.Set("Authorization", "Bearer "+loginResp.Token)
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("登出失败: %d", rec.Code)
	}

	// 登出后必须失效
	if _, valid := srv.ValidateAuthToken(loginResp.Token); valid {
		t.Fatal("登出后 token 仍然有效 —— logout 形同虚设")
	}
	// 带该 token 访问受保护端点应 401
	probe := httptest.NewRequest(http.MethodGet, "/api/v1/overview", nil)
	probe.Header.Set("Authorization", "Bearer "+loginResp.Token)
	probeRec := httptest.NewRecorder()
	srv.Router().ServeHTTP(probeRec, probe)
	if probeRec.Code != http.StatusUnauthorized {
		t.Fatalf("登出后仍可访问受保护端点: %d", probeRec.Code)
	}
}

// TestWebSocketOriginCheck 覆盖 CheckOrigin 的判定矩阵。
func TestWebSocketOriginCheck(t *testing.T) {
	cases := []struct {
		name, origin, host, fwdHost string
		want                        bool
	}{
		{"无 Origin（非浏览器客户端）", "", "panel.example.com:2026", "", true},
		{"同源 http", "http://panel.example.com:2026", "panel.example.com:2026", "", true},
		{"同源 https", "https://panel.example.com:2026", "panel.example.com:2026", "", true},
		{"同源大小写不同", "http://Panel.Example.com:2026", "panel.example.com:2026", "", true},
		{"跨源", "http://evil.com", "panel.example.com:2026", "", false},
		{"子域跨源", "http://sub.panel.example.com", "panel.example.com:2026", "", false},
		{"端口不同", "http://panel.example.com:3000", "panel.example.com:2026", "", false},
		{"非法 Origin", "not-a-url", "panel.example.com:2026", "", false},
		{"file:// 协议", "file://", "panel.example.com:2026", "", false},

		// ---- 反向代理场景（线上回归）----
		// 面板在反代之后：后端收到的是上游 Host，浏览器 Origin 是用户访问的域名。
		// 只认 r.Host 会把这些部署的 WS 连接全部拒掉。
		{"反代+透传原 Host", "https://dash.example.com", "127.0.0.1:2026", "dash.example.com", true},
		{"反代+原 Host 带端口", "https://dash.example.com:443", "127.0.0.1:2026", "dash.example.com:443", true},
		{"反代链取第一项", "https://dash.example.com", "backend:2026", "dash.example.com, backend", true},
		{"反代但 Origin 不匹配", "https://evil.com", "127.0.0.1:2026", "dash.example.com", false},
		{"无反代头且 Host 不符", "https://dash.example.com", "127.0.0.1:2026", "", false},
		{"file 协议+反代头", "file://", "127.0.0.1:2026", "dash.example.com", false},
		{"空 X-Forwarded-Host", "https://dash.example.com", "127.0.0.1:2026", "  ", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/ws/tty", nil)
			req.Host = c.host
			if c.origin != "" {
				req.Header.Set("Origin", c.origin)
			}
			if c.fwdHost != "" {
				req.Header.Set("X-Forwarded-Host", c.fwdHost)
			}
			if got := upgrader.CheckOrigin(req); got != c.want {
				t.Fatalf("CheckOrigin(Origin=%q, Host=%q, XFH=%q) = %v, want %v",
					c.origin, c.host, c.fwdHost, got, c.want)
			}
		})
	}
}

// TestWeakPasswordDetection 覆盖弱口令判定。
func TestWeakPasswordDetection(t *testing.T) {
	weak := []string{"", "admin123", "ADMIN123", "admin", "123456", "password", " admin123 "}
	for _, p := range weak {
		if !isDefaultPassword(p) {
			t.Fatalf("弱口令 %q 应被识别", p)
		}
	}
	strong := []string{"Xk9#mQ2vLp", "a-very-long-passphrase-2026"}
	for _, p := range strong {
		if isDefaultPassword(p) {
			t.Fatalf("强口令 %q 被误判为弱口令", p)
		}
	}
}

// TestAuthKeyEncryptedAtRest 确认 authKey 不再明文落库，且重启后保持一致。
func TestAuthKeyEncryptedAtRest(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	raw, err := srv.settingsRepo.Get(model.SettingKeyAuthKey)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) == 32 {
		t.Fatalf("authKey 仍以 32 字节明文落库（加密后长度应为 nonce+密文+tag）")
	}
	if len(raw) == 0 {
		t.Fatal("authKey 未持久化")
	}

	// 解密后应还原为原始 32 字节，且与内存中的一致
	plain, err := srv.crypto.DecryptString(raw)
	if err != nil {
		t.Fatalf("authKey 无法解密: %v", err)
	}
	if len(plain) != 32 {
		t.Fatalf("解密后的 authKey 长度异常: %d", len(plain))
	}
	if plain != string(srv.authKey) {
		t.Fatal("落库内容与内存中的 authKey 不一致")
	}
}

// TestLegacyPlaintextAuthKeyIsMigrated 确认老库明文会被原地升级且密钥不变。
func TestLegacyPlaintextAuthKeyIsMigrated(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	// 模拟 v2.0.13 的明文存储
	legacy := strings.Repeat("k", 32)
	if err := srv.settingsRepo.Set(model.SettingKeyAuthKey, []byte(legacy)); err != nil {
		t.Fatal(err)
	}
	// 重启（复用同一 DB）
	srv2 := setupTestServerOnSameDB(t, srv)
	if string(srv2.authKey) != legacy {
		t.Fatalf("升级后 authKey 变化会把所有在线用户踢下线: got %q", srv2.authKey)
	}
	// 且已改写为密文
	raw, _ := srv2.settingsRepo.Get(model.SettingKeyAuthKey)
	if len(raw) == 32 {
		t.Fatal("明文 authKey 未被升级为密文")
	}
}

func setupTestServerOnSameDB(t *testing.T, srv *Server) *Server {
	t.Helper()
	// 直接复用同一 Server 实例的仓储重建 Server，模拟重启
	settingsRepo := srv.settingsRepo
	serverRepo := srv.serverRepo
	nodeRepo := srv.nodeRepo
	s2 := NewServer(srv.cfg, nil, serverRepo, nodeRepo, settingsRepo, srv.crypto, nil)
	return s2
}
