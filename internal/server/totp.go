package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"qy-dash/internal/model"
)

const totpPeriodSeconds = 30

func generateTOTPSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b), nil
}

func buildOtpAuthURL(issuer, account, secret string) string {
	label := url.PathEscape(fmt.Sprintf("%s:%s", issuer, account))
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return fmt.Sprintf("otpauth://totp/%s?%s", label, q.Encode())
}

func computeTOTPCode(secret string, counter int64) (string, error) {
	norm := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(norm)
	if err != nil {
		return "", err
	}
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(counter))
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	codeInt := (int(sum[offset]&0x7f) << 24) |
		(int(sum[offset+1]&0xff) << 16) |
		(int(sum[offset+2]&0xff) << 8) |
		int(sum[offset+3]&0xff)
	codeInt %= 1000000
	return fmt.Sprintf("%06d", codeInt), nil
}

func verifyTOTPCode(secret, code string, now time.Time) bool {
	_, ok := verifyTOTPCodeStep(secret, code, now)
	return ok
}

func verifyTOTPCodeStep(secret, code string, now time.Time) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return 0, false
	}
	step := now.Unix() / totpPeriodSeconds
	for delta := int64(-1); delta <= 1; delta++ {
		expected, err := computeTOTPCode(secret, step+delta)
		if err != nil {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(code), []byte(expected)) == 1 {
			return step + delta, true
		}
	}
	return 0, false
}

func generateRecoveryCodes(count int) (plain []string, hashed []string, err error) {
	for i := 0; i < count; i++ {
		b := make([]byte, 5)
		if _, err := rand.Read(b); err != nil {
			return nil, nil, err
		}
		raw := strings.ToUpper(hex.EncodeToString(b))
		formatted := raw[:5] + "-" + raw[5:]
		plain = append(plain, formatted)
		hashed = append(hashed, hashRecoveryCode(formatted))
	}
	return plain, hashed, nil
}

func hashRecoveryCode(code string) string {
	norm := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))
	sum := sha256.Sum256([]byte("qy-2fa-recovery:" + norm))
	return hex.EncodeToString(sum[:])
}

func (s *Server) verifyTOTPOrRecovery(code string) bool {
	s.totpMu.Lock()
	defer s.totpMu.Unlock()

	cfg, err := s.settingsRepo.GetTOTPConfig(s.crypto)
	if err != nil || !cfg.Enabled || cfg.Secret == "" {
		return false
	}
	if matchedStep, ok := verifyTOTPCodeStep(cfg.Secret, code, time.Now()); ok {
		if matchedStep <= s.lastTOTPStep {
			return false
		}
		s.lastTOTPStep = matchedStep
		return true
	}
	targetHash := hashRecoveryCode(code)
	for i, h := range cfg.RecoveryCodes {
		if subtle.ConstantTimeCompare([]byte(h), []byte(targetHash)) == 1 {
			// Consume recovery code atomically under totpMu
			cfg.RecoveryCodes = append(cfg.RecoveryCodes[:i], cfg.RecoveryCodes[i+1:]...)
			_ = s.settingsRepo.SaveTOTPConfig(cfg, s.crypto)
			return true
		}
	}
	return false
}

// Generate2FATempToken issues a short-lived signed token valid ONLY for completing the 2FA step.
func (s *Server) Generate2FATempToken(username string) string {
	expiresAt := time.Now().Add(5 * time.Minute).Unix()
	payload := fmt.Sprintf("2fa:%s:%d", username, expiresAt)
	mac := hmac.New(sha256.New, s.authKey)
	mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%s:%s", payload, sig)))
}

func (s *Server) Validate2FATempToken(tokenStr string) (string, bool) {
	if tokenStr == "" || s.loginGuard.isRevoked(tokenStr) {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(tokenStr)
	if err != nil {
		return "", false
	}
	parts := strings.Split(string(raw), ":")
	if len(parts) != 4 || parts[0] != "2fa" {
		return "", false
	}
	username, expStr, sig := parts[1], parts[2], parts[3]
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return "", false
	}
	payload := fmt.Sprintf("2fa:%s:%s", username, expStr)
	mac := hmac.New(sha256.New, s.authKey)
	mac.Write([]byte(payload))
	expectedSig := hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(sig), []byte(expectedSig)) != 1 {
		return "", false
	}
	return username, true
}

// POST /api/v1/auth/2fa/verify (public: completes 2FA login challenge)
func (s *Server) handleAuth2FAVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		TempToken string `json:"temp_token"`
		Code      string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
		return
	}
	username, valid := s.Validate2FATempToken(req.TempToken)
	if !valid {
		s.writeError(w, http.StatusUnauthorized, "2FA 验证会话已过期，请重新输入账号密码")
		return
	}

	clientIP := s.getClientIP(r)
	if allowed, retryAfter := s.loginGuard.allow(clientIP, username); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		s.writeError(w, http.StatusTooManyRequests, fmt.Sprintf("验证尝试过于频繁，请在 %d 秒后重试", retryAfter))
		return
	}

	if !s.verifyTOTPOrRecovery(req.Code) {
		s.loginGuard.recordFailure(clientIP, username)
		s.writeError(w, http.StatusUnauthorized, "两步验证码无效或已过期")
		return
	}
	s.loginGuard.recordSuccess(clientIP, username)
	s.loginGuard.revoke(req.TempToken, time.Now().Add(5*time.Minute))

	token := s.GenerateAuthToken(username, 7*24*time.Hour)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"token":      token,
		"username":   username,
		"expires_in": 7 * 24 * 3600,
	})
}

// GET /api/v1/auth/2fa/status (protected)
func (s *Server) handle2FAStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	cfg, err := s.settingsRepo.GetTOTPConfig(s.crypto)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"enabled":              cfg.Enabled,
		"recovery_codes_count": len(cfg.RecoveryCodes),
	})
}

// POST /api/v1/auth/2fa/setup (protected)
func (s *Server) handle2FASetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	secret, err := generateTOTPSecret()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "生成 TOTP 密钥失败")
		return
	}
	// Save pending secret (enabled stays false until verified)
	cur, _ := s.settingsRepo.GetTOTPConfig(s.crypto)
	if cur != nil && cur.Enabled {
		s.writeError(w, http.StatusBadRequest, "两步验证已启用，请先关闭后再重新绑定")
		return
	}
	if err := s.settingsRepo.SaveTOTPConfig(&model.TOTPConfig{
		Enabled: false,
		Secret:  secret,
	}, s.crypto); err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"secret":      secret,
		"otpauth_url": buildOtpAuthURL("QY-DASH", s.cfg.WebUser, secret),
	})
}

// POST /api/v1/auth/2fa/enable (protected)
func (s *Server) handle2FAEnable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析参数失败")
		return
	}
	cfg, err := s.settingsRepo.GetTOTPConfig(s.crypto)
	if err != nil || cfg.Secret == "" {
		s.writeError(w, http.StatusBadRequest, "请先生成两步验证绑定二维码")
		return
	}
	if !verifyTOTPCode(cfg.Secret, req.Code, time.Now()) {
		s.writeError(w, http.StatusBadRequest, "验证码错误，请核对手机端时间与 6 位动态口令")
		return
	}
	plainCodes, hashedCodes, err := generateRecoveryCodes(8)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "生成恢复码失败")
		return
	}
	cfg.Enabled = true
	cfg.RecoveryCodes = hashedCodes
	if err := s.settingsRepo.SaveTOTPConfig(cfg, s.crypto); err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"enabled":        true,
		"recovery_codes": plainCodes,
	})
}

// POST /api/v1/auth/2fa/disable (protected)
func (s *Server) handle2FADisable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clientIP := s.getClientIP(r)
	guardKey := "2fa-disable:" + s.cfg.WebUser
	if allowed, retryAfter := s.loginGuard.allow(clientIP, guardKey); !allowed {
		w.Header().Set("Retry-After", fmt.Sprintf("%d", retryAfter))
		s.writeError(w, http.StatusTooManyRequests, fmt.Sprintf("尝试过于频繁，请在 %d 秒后重试", retryAfter))
		return
	}
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析参数失败")
		return
	}
	if subtle.ConstantTimeCompare([]byte(req.Password), []byte(s.cfg.WebPass)) != 1 {
		s.loginGuard.recordFailure(clientIP, guardKey)
		s.writeError(w, http.StatusUnauthorized, "登录密码不正确")
		return
	}
	if !s.verifyTOTPOrRecovery(req.Code) {
		s.loginGuard.recordFailure(clientIP, guardKey)
		s.writeError(w, http.StatusUnauthorized, "两步验证码或恢复码无效")
		return
	}
	s.loginGuard.recordSuccess(clientIP, guardKey)
	if err := s.settingsRepo.SaveTOTPConfig(&model.TOTPConfig{Enabled: false}, s.crypto); err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
}
