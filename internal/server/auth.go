package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// GenerateAuthToken generates a signed, tamper-proof, time-limited token for a username
func (s *Server) GenerateAuthToken(username string, duration time.Duration) string {
	expiresAt := time.Now().Add(duration).Unix()
	payload := fmt.Sprintf("%s:%d", username, expiresAt)
	mac := hmac.New(sha256.New, s.authKey)
	mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%s:%s", payload, sig)))
}

// ValidateAuthToken validates the token string and returns the username if valid
func (s *Server) ValidateAuthToken(tokenStr string) (string, bool) {
	if tokenStr == "" {
		return "", false
	}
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
	// Fallback to query param (essential for WebSockets: /ws/metrics?token=... & /ws/tty?token=...)
	if token := r.URL.Query().Get("token"); token != "" {
		return token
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
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
		return
	}

	userMatch := subtle.ConstantTimeCompare([]byte(req.Username), []byte(s.cfg.WebUser)) == 1
	passMatch := subtle.ConstantTimeCompare([]byte(req.Password), []byte(s.cfg.WebPass)) == 1

	if !userMatch || !passMatch {
		s.writeError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}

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

		// Public endpoints: static frontend assets, favicon, auth routes, and agent registration/scripts
		if path == "/" ||
			strings.HasPrefix(path, "/assets/") ||
			path == "/favicon.ico" ||
			path == "/favicon.svg" ||
			path == "/install.sh" ||
			path == "/api/v1/agent/install.sh" ||
			path == "/api/v1/agent/report" ||
			path == "/api/v1/agent/ws" ||
			strings.HasPrefix(path, "/api/v1/agent/bin/") ||
			path == "/api/v1/auth/login" ||
			path == "/api/v1/auth/status" {
			next.ServeHTTP(w, r)
			return
		}

		// All /api/v1/* and /ws/* endpoints require valid token
		token := s.extractToken(r)
		if token == "" {
			s.writeError(w, http.StatusUnauthorized, "未提供认证凭据，请先登录")
			return
		}

		_, valid := s.ValidateAuthToken(token)
		if !valid {
			s.writeError(w, http.StatusUnauthorized, "认证凭据无效或已过期，请重新登录")
			return
		}

		next.ServeHTTP(w, r)
	})
}
