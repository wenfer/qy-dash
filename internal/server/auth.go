package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ============================================================
// 登录防护
//
// 登录接口此前没有任何失败计数或延迟，叠加全局
// Access-Control-Allow-Origin: *，攻击者可在浏览器里跨源无限次爆破。
// 这里按「客户端 IP + 用户名」维度做失败计数与指数退避锁定。
// ============================================================

const (
	// loginMaxFailures 同一 IP+账号在窗口内允许的失败次数，超过即锁定。
	loginMaxFailures = 10
	// loginFailureWindow 失败计数窗口。
	loginFailureWindow = 5 * time.Minute
	// loginBaseBackoff 锁定退避基数：第 n 次超限等待 n × base（上限 15 分钟）。
	loginBaseBackoff = 30 * time.Second
	// loginMaxBackoff 单次锁定上限。
	loginMaxBackoff = 15 * time.Minute
)

// loginGuard 记录登录失败并维护吊销的 token。
type loginGuard struct {
	mu sync.Mutex
	// failures 计数键为 "ip|username"
	failures map[string]*loginAttempt
	// revoked 已吊销 token 的 SHA-256 摘要 → 过期时刻
	revoked map[string]time.Time
	// lastSweep 上次清理时间
	lastSweep     time.Time
	persistRevoke func(hash string, until time.Time)
	pruneRevoked  func()
}

type loginAttempt struct {
	count     int
	firstFail time.Time
	lockedTil time.Time
}

func newLoginGuard() *loginGuard {
	return &loginGuard{
		failures: make(map[string]*loginAttempt),
		revoked:  make(map[string]time.Time),
	}
}

func loginKey(ip, username string) string { return ip + "|" + username }

// allow 判断该 IP+账号此刻是否允许尝试登录；不允许时返回剩余等待秒数。
func (g *loginGuard) allow(ip, username string) (bool, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sweepLocked()

	key := loginKey(ip, username)
	a, ok := g.failures[key]
	if !ok || !a.lockedTil.After(time.Now()) {
		return true, 0
	}
	return false, int(time.Until(a.lockedTil).Seconds()) + 1
}

// recordFailure 记录一次失败；达到阈值后进入锁定。
func (g *loginGuard) recordFailure(ip, username string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sweepLocked()

	key := loginKey(ip, username)
	now := time.Now()
	a, ok := g.failures[key]
	if !ok || now.Sub(a.firstFail) > loginFailureWindow {
		a = &loginAttempt{firstFail: now}
		g.failures[key] = a
	}
	a.count++
	if a.count >= loginMaxFailures {
		// 超限次数越多等待越久，上限封顶
		over := a.count - loginMaxFailures + 1
		backoff := time.Duration(over) * loginBaseBackoff
		if backoff > loginMaxBackoff || backoff <= 0 {
			backoff = loginMaxBackoff
		}
		a.lockedTil = now.Add(backoff)
	}
}

// recordSuccess 清除计数。
func (g *loginGuard) recordSuccess(ip, username string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.failures, loginKey(ip, username))
}

func hashRevokedToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// loadRevokedHashes imports persisted revoked token hashes on startup.
func (g *loginGuard) loadRevokedHashes(hashes map[string]time.Time) {
	if len(hashes) == 0 {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	for h, until := range hashes {
		if until.After(now) {
			g.revoked[h] = until
		}
	}
}

// revoke 吊销一个 token（直到其自然过期）。
func (g *loginGuard) revoke(token string, until time.Time) {
	if token == "" {
		return
	}
	hash := hashRevokedToken(token)
	g.mu.Lock()
	g.revoked[hash] = until
	persist := g.persistRevoke
	g.mu.Unlock()
	if persist != nil {
		persist(hash, until)
	}
}

// isRevoked 判断 token 是否已被吊销。
func (g *loginGuard) isRevoked(token string) bool {
	if token == "" {
		return false
	}
	hash := hashRevokedToken(token)
	g.mu.Lock()
	defer g.mu.Unlock()
	until, ok := g.revoked[hash]
	if !ok {
		return false
	}
	if time.Now().After(until) {
		delete(g.revoked, hash)
		return false
	}
	return true
}

// sweepLocked 清理过期计数与吊销记录，防止长期运行内存无界增长。
func (g *loginGuard) sweepLocked() {
	now := time.Now()
	if now.Sub(g.lastSweep) < time.Minute {
		return
	}
	g.lastSweep = now
	for k, a := range g.failures {
		if !a.lockedTil.After(now) && now.Sub(a.firstFail) > loginFailureWindow {
			delete(g.failures, k)
		}
	}
	for k, until := range g.revoked {
		if now.After(until) {
			delete(g.revoked, k)
		}
	}
	if g.pruneRevoked != nil {
		go g.pruneRevoked()
	}
}

// GenerateAuthToken generates a signed, tamper-proof, time-limited token for a username.
// Uses v2 JSON+HMAC encoding so identities containing ':' (such as OIDC urn:uuid:... subjects)
// round-trip cleanly without breaking delimiter parsing.
func (s *Server) GenerateAuthToken(username string, duration time.Duration) string {
	expiresAt := time.Now().Add(duration).Unix()
	payloadObj := struct {
		U string `json:"u"`
		E int64  `json:"e"`
	}{
		U: username,
		E: expiresAt,
	}
	payloadBytes, _ := json.Marshal(payloadObj)
	encodedPayload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	signingInput := "v2." + encodedPayload
	mac := hmac.New(sha256.New, s.authKey)
	mac.Write([]byte(signingInput))
	sig := hex.EncodeToString(mac.Sum(nil))
	return signingInput + "." + sig
}

// ValidateAuthToken validates the token string and returns the username if valid
func (s *Server) ValidateAuthToken(tokenStr string) (string, bool) {
	if tokenStr == "" {
		return "", false
	}
	// 已登出的 token 即便签名有效也不得再用——否则「退出登录」形同虚设，
	// 旧 token 在 7 天有效期内仍可继续访问。
	if s.loginGuard.isRevoked(tokenStr) {
		return "", false
	}

	if strings.HasPrefix(tokenStr, "v2.") {
		parts := strings.Split(tokenStr, ".")
		if len(parts) != 3 {
			return "", false
		}
		signingInput := "v2." + parts[1]
		sig := parts[2]
		mac := hmac.New(sha256.New, s.authKey)
		mac.Write([]byte(signingInput))
		expectedSig := hex.EncodeToString(mac.Sum(nil))
		if subtle.ConstantTimeCompare([]byte(sig), []byte(expectedSig)) != 1 {
			return "", false
		}
		raw, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil {
			return "", false
		}
		var payloadObj struct {
			U string `json:"u"`
			E int64  `json:"e"`
		}
		if err := json.Unmarshal(raw, &payloadObj); err != nil || payloadObj.U == "" {
			return "", false
		}
		if time.Now().Unix() > payloadObj.E {
			return "", false
		}
		return payloadObj.U, true
	}

	// Backward-compatible legacy token format: base64(username:exp:sig)
	raw, err := base64.RawURLEncoding.DecodeString(tokenStr)
	if err != nil {
		return "", false
	}
	parts := strings.Split(string(raw), ":")
	if len(parts) != 3 {
		return "", false
	}
	username := parts[0]
	expStr := parts[1]
	sig := parts[2]

	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return "", false
	}

	payload := fmt.Sprintf("%s:%s", username, expStr)
	mac := hmac.New(sha256.New, s.authKey)
	mac.Write([]byte(payload))
	expectedSig := hex.EncodeToString(mac.Sum(nil))

	if subtle.ConstantTimeCompare([]byte(sig), []byte(expectedSig)) != 1 {
		return "", false
	}
	return username, true
}

func (s *Server) extractToken(r *http.Request) string {
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimPrefix(authHeader, "Bearer ")
	}
	// Restrict query-param token fallback strictly to WebSocket upgrade paths (/ws/*)
	// so API tokens never leak into reverse-proxy logs, Referer headers, or browser history.
	if strings.HasPrefix(r.URL.Path, "/ws/") || strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		if token := r.URL.Query().Get("token"); token != "" {
			return token
		}
	}
	return ""
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TOTPCode string `json:"totp_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
		return
	}

	clientIP := s.getClientIP(r)

	// 失败过多时直接拒绝，避免爆破
	if allowed, retryAfter := s.loginGuard.allow(clientIP, req.Username); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		s.writeError(w, http.StatusTooManyRequests,
			fmt.Sprintf("登录尝试过于频繁，请在 %d 秒后重试", retryAfter))
		return
	}

	userMatch := subtle.ConstantTimeCompare([]byte(req.Username), []byte(s.cfg.WebUser)) == 1
	passMatch := subtle.ConstantTimeCompare([]byte(req.Password), []byte(s.cfg.WebPass)) == 1

	if !userMatch || !passMatch {
		// 用户名与密码都参与恒定时间比较，避免通过响应时间区分「用户不存在」与「密码错误」
		s.loginGuard.recordFailure(clientIP, req.Username)
		s.writeError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}

	// Check TOTP 2FA if enabled (fail closed if TOTP config cannot be read/decrypted)
	if s.settingsRepo != nil && s.crypto != nil {
		totpCfg, err := s.settingsRepo.GetTOTPConfig(s.crypto)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, "读取两步验证配置失败，拒绝登录以防绕过")
			return
		}
		if totpCfg != nil && totpCfg.Enabled {
			if strings.TrimSpace(req.TOTPCode) == "" {
				s.writeJSON(w, http.StatusOK, map[string]any{
					"requires_2fa": true,
					"temp_token":   s.Generate2FATempToken(req.Username),
					"username":     req.Username,
				})
				return
			}
			if !s.verifyTOTPOrRecovery(req.TOTPCode) {
				s.loginGuard.recordFailure(clientIP, req.Username)
				s.writeError(w, http.StatusUnauthorized, "两步验证码错误")
				return
			}
		}
	}

	s.loginGuard.recordSuccess(clientIP, req.Username)

	// 7 days token validity
	token := s.GenerateAuthToken(req.Username, 7*24*time.Hour)

	s.writeJSON(w, http.StatusOK, map[string]any{
		"token":      token,
		"username":   req.Username,
		"expires_in": 7 * 24 * 3600,
	})
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	token := s.extractToken(r)
	username, valid := s.ValidateAuthToken(token)
	if !valid {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"authenticated": false,
		})
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"username":      username,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	// 真正吊销当前 token：此前是空实现，签名有效的旧 token 在 7 天内仍可继续使用，
	// 「退出登录」对已泄露的 token 毫无作用。
	token := s.extractToken(r)
	if token != "" {
		s.loginGuard.revoke(token, time.Now().Add(7*24*time.Hour))
	}
	s.writeJSON(w, http.StatusOK, map[string]string{
		"message": "已成功退出登录",
	})
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Allow CORS preflight
		if r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}

		path := r.URL.Path

		// Public endpoints: static frontend assets, favicon, auth routes, agent registration/scripts,
		// and the subscription endpoint (clients cannot attach an Authorization header,
		// so it carries a high-entropy token in the path instead).
		if path == "/" ||
			strings.HasPrefix(path, "/assets/") ||
			path == "/favicon.ico" ||
			path == "/favicon.svg" ||
			path == "/install.sh" ||
			path == "/install.ps1" ||
			path == "/api/v1/agent/install.sh" ||
			path == "/api/v1/agent/install.ps1" ||
			path == "/api/v1/agent/report" ||
			path == "/api/v1/agent/check-id" ||
			path == "/api/v1/agent/ws" ||
			strings.HasPrefix(path, "/api/v1/agent/bin/") ||
			path == "/api/v1/auth/login" ||
			path == "/api/v1/auth/status" ||
			path == "/api/v1/auth/providers" ||
			path == "/api/v1/auth/2fa/verify" ||
			path == "/api/v1/auth/oidc/login" ||
			path == "/api/v1/auth/oidc/callback" ||
			(path == "/api/v1/themes" && r.Method == http.MethodGet) ||
			strings.HasPrefix(path, "/api/v1/public/") ||
			strings.HasPrefix(path, "/ws/public/") ||
			strings.HasPrefix(path, "/sub/") ||
			strings.HasPrefix(path, "/mcp/") ||
			strings.HasPrefix(path, "/terminal/share/") ||
			strings.HasPrefix(path, "/api/v1/terminal/share/") ||
			strings.HasPrefix(path, "/ws/terminal/share/") ||
			((r.Method == http.MethodGet || r.Method == http.MethodHead) && isPluginAssetPath(path)) {
			next.ServeHTTP(w, r)
			return
		}

		// All /api/v1/* and /ws/* endpoints require valid token
		token := s.extractToken(r)
		if token == "" {
			s.writeError(w, http.StatusUnauthorized, "未提供认证凭据，请先登录")
			return
		}

		username, valid := s.ValidateAuthToken(token)
		if !valid {
			s.writeError(w, http.StatusUnauthorized, "认证凭据无效或已过期，请重新登录")
			return
		}

		ctx := context.WithValue(r.Context(), "auth_user", username)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// isPluginAssetPath returns true if the request path points to an unauthenticated plugin asset or ESM UI script.
// Dynamic browser ESM imports (e.g. import('/api/v1/plugins/:id/assets/index.js')) do not support custom
// Authorization headers and are thus exempted from Bearer auth checks.
func isPluginAssetPath(path string) bool {
	if !strings.HasPrefix(path, "/api/v1/plugins/") {
		return false
	}
	// Path traversal sequences are strictly rejected from auth exemption
	if strings.Contains(path, "..") {
		return false
	}
	if unescaped, err := url.PathUnescape(path); err == nil && strings.Contains(unescaped, "..") {
		return false
	}
	trimmed := strings.TrimPrefix(path, "/api/v1/plugins/")
	parts := strings.Split(trimmed, "/")
	// Must have at least 3 segments: [plugin_id, (assets|ui), filename...]
	if len(parts) < 3 {
		return false
	}
	id := parts[0]
	if id == "install" || id == "market" || id == "" {
		return false
	}
	if parts[1] != "assets" && parts[1] != "ui" {
		return false
	}
	if strings.TrimSpace(parts[2]) == "" {
		return false
	}
	return true
}
