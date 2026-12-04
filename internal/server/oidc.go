package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"qy-dash/internal/model"
)

type oidcDiscoveryDoc struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
}

func validateHTTPSScheme(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("无效的 URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("仅支持 http/https 协议，拒绝 %q", u.Scheme)
	}
	if u.Hostname() == "" {
		return fmt.Errorf("URL 缺少主机名")
	}
	return nil
}

func (s *Server) resolveOIDCEndpoints(ctx context.Context, cfg *model.OIDCConfig) (authURL, tokenURL, userInfoURL string, err error) {
	if cfg.AuthURL != "" && cfg.TokenURL != "" {
		if err := validateHTTPSScheme(cfg.AuthURL); err != nil {
			return "", "", "", fmt.Errorf("OIDC 授权端点不合法: %w", err)
		}
		if err := validateHTTPSScheme(cfg.TokenURL); err != nil {
			return "", "", "", fmt.Errorf("OIDC 令牌端点不合法: %w", err)
		}
		if cfg.UserInfoURL != "" {
			if err := validateHTTPSScheme(cfg.UserInfoURL); err != nil {
				return "", "", "", fmt.Errorf("OIDC UserInfo 端点不合法: %w", err)
			}
		}
		return cfg.AuthURL, cfg.TokenURL, cfg.UserInfoURL, nil
	}
	issuer := strings.TrimRight(strings.TrimSpace(cfg.IssuerURL), "/")
	if issuer == "" {
		return "", "", "", fmt.Errorf("未配置 OIDC Issuer URL 或手动端点")
	}
	if err := validateHTTPSScheme(issuer); err != nil {
		return "", "", "", fmt.Errorf("OIDC Issuer URL 不合法: %w", err)
	}
	wellKnown := issuer + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wellKnown, nil)
	if err != nil {
		return "", "", "", err
	}
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", "", fmt.Errorf("拉取 OIDC Discovery 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", "", fmt.Errorf("OIDC Discovery 返回状态码 %d", resp.StatusCode)
	}
	var doc oidcDiscoveryDoc
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return "", "", "", fmt.Errorf("解析 OIDC Discovery JSON 失败: %w", err)
	}
	if doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" {
		return "", "", "", fmt.Errorf("OIDC Discovery 缺少必要端点")
	}
	if err := validateHTTPSScheme(doc.AuthorizationEndpoint); err != nil {
		return "", "", "", fmt.Errorf("Discovery 授权端点不合法: %w", err)
	}
	if err := validateHTTPSScheme(doc.TokenEndpoint); err != nil {
		return "", "", "", fmt.Errorf("Discovery 令牌端点不合法: %w", err)
	}
	if doc.UserinfoEndpoint != "" {
		if err := validateHTTPSScheme(doc.UserinfoEndpoint); err != nil {
			return "", "", "", fmt.Errorf("Discovery UserInfo 端点不合法: %w", err)
		}
	}
	return doc.AuthorizationEndpoint, doc.TokenEndpoint, doc.UserinfoEndpoint, nil
}

func (s *Server) signOIDCState(verifier string) string {
	nonceBytes := make([]byte, 8)
	_, _ = rand.Read(nonceBytes)
	nonce := hex.EncodeToString(nonceBytes)
	exp := time.Now().Add(10 * time.Minute).Unix()
	payload := fmt.Sprintf("%s|%s|%d", nonce, verifier, exp)
	mac := hmac.New(sha256.New, s.authKey)
	mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))
	return base64.RawURLEncoding.EncodeToString([]byte(payload + "|" + sig))
}

func (s *Server) verifyOIDCState(stateStr string) (verifier string, ok bool) {
	raw, err := base64.RawURLEncoding.DecodeString(stateStr)
	if err != nil {
		return "", false
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 4 {
		return "", false
	}
	nonce, ver, expStr, sig := parts[0], parts[1], parts[2], parts[3]
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return "", false
	}
	payload := fmt.Sprintf("%s|%s|%s", nonce, ver, expStr)
	mac := hmac.New(sha256.New, s.authKey)
	mac.Write([]byte(payload))
	expected := hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) != 1 {
		return "", false
	}
	return ver, true
}

func generatePKCEPair() (verifier, challenge string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	verifier = base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge
}

// GET /api/v1/auth/providers (public)
func (s *Server) handleAuthProviders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	oidcCfg, _ := s.settingsRepo.GetOIDCConfig(s.crypto)
	oidcEnabled := oidcCfg != nil && oidcCfg.Enabled && oidcCfg.ClientID != ""
	providerName := "SSO"
	if oidcCfg != nil && strings.TrimSpace(oidcCfg.ProviderName) != "" {
		providerName = strings.TrimSpace(oidcCfg.ProviderName)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"password_enabled":   true,
		"oidc_enabled":       oidcEnabled,
		"oidc_provider_name": providerName,
	})
}

// GET /api/v1/auth/oidc/login (public)
func (s *Server) handleOIDCLogin(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.settingsRepo.GetOIDCConfig(s.crypto)
	if err != nil || !cfg.Enabled || cfg.ClientID == "" {
		s.writeError(w, http.StatusBadRequest, "OIDC 单点登录尚未启用或配置不完整")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	authEndpoint, _, _, err := s.resolveOIDCEndpoints(ctx, cfg)
	if err != nil {
		s.writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	redirectURI := strings.TrimSpace(cfg.RedirectURL)
	if redirectURI == "" {
		redirectURI = s.getServerURL(r) + "/api/v1/auth/oidc/callback"
	}

	verifier, challenge := generatePKCEPair()
	state := s.signOIDCState(verifier)

	scopes := strings.TrimSpace(cfg.Scopes)
	if scopes == "" {
		scopes = "openid profile email"
	}

	u, err := url.Parse(authEndpoint)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "无效的 OIDC 授权地址")
		return
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", scopes)
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()

	http.Redirect(w, r, u.String(), http.StatusFound)
}

// GET /api/v1/auth/oidc/callback (public)
func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	if errParam := r.URL.Query().Get("error"); errParam != "" {
		desc := r.URL.Query().Get("error_description")
		http.Redirect(w, r, "/#oidc_error="+url.QueryEscape(errParam+": "+desc), http.StatusFound)
		return
	}
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	if code == "" || state == "" {
		http.Redirect(w, r, "/#oidc_error="+url.QueryEscape("缺少授权码或状态参数"), http.StatusFound)
		return
	}
	stateKey := "oidc_state:" + state
	if s.loginGuard.isRevoked(stateKey) {
		http.Redirect(w, r, "/#oidc_error="+url.QueryEscape("OIDC 状态参数已被使用，请重新发起登录"), http.StatusFound)
		return
	}
	verifier, ok := s.verifyOIDCState(state)
	if !ok {
		http.Redirect(w, r, "/#oidc_error="+url.QueryEscape("OIDC 状态校验失败或已过期"), http.StatusFound)
		return
	}
	s.loginGuard.revoke(stateKey, time.Now().Add(11*time.Minute))

	cfg, err := s.settingsRepo.GetOIDCConfig(s.crypto)
	if err != nil || !cfg.Enabled {
		http.Redirect(w, r, "/#oidc_error="+url.QueryEscape("OIDC 未启用"), http.StatusFound)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	_, tokenEndpoint, userInfoEndpoint, err := s.resolveOIDCEndpoints(ctx, cfg)
	if err != nil {
		http.Redirect(w, r, "/#oidc_error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}

	redirectURI := strings.TrimSpace(cfg.RedirectURL)
	if redirectURI == "" {
		redirectURI = s.getServerURL(r) + "/api/v1/auth/oidc/callback"
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", cfg.ClientID)
	if cfg.ClientSecret != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}
	form.Set("code_verifier", verifier)

	tReq, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		http.Redirect(w, r, "/#oidc_error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	tReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tReq.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: 12 * time.Second}
	tResp, err := client.Do(tReq)
	if err != nil {
		http.Redirect(w, r, "/#oidc_error="+url.QueryEscape("交换 Token 失败: "+err.Error()), http.StatusFound)
		return
	}
	defer tResp.Body.Close()

	var tokenPayload struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
		Error       string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(tResp.Body, 1<<20)).Decode(&tokenPayload); err != nil || tokenPayload.AccessToken == "" {
		http.Redirect(w, r, "/#oidc_error="+url.QueryEscape("OIDC Token 响应无效"), http.StatusFound)
		return
	}

	claims := map[string]any{}
	if tokenPayload.IDToken != "" {
		parseJWTPayloadClaims(tokenPayload.IDToken, claims)
		if err := validateIDTokenClaims(claims, cfg, time.Now()); err != nil {
			http.Redirect(w, r, "/#oidc_error="+url.QueryEscape("ID Token 校验失败: "+err.Error()), http.StatusFound)
			return
		}
	}
	if userInfoEndpoint != "" {
		if uReq, err := http.NewRequestWithContext(ctx, http.MethodGet, userInfoEndpoint, nil); err == nil {
			uReq.Header.Set("Authorization", "Bearer "+tokenPayload.AccessToken)
			uReq.Header.Set("Accept", "application/json")
			if uResp, err := client.Do(uReq); err == nil {
				defer uResp.Body.Close()
				if uResp.StatusCode == http.StatusOK {
					_ = json.NewDecoder(io.LimitReader(uResp.Body, 1<<20)).Decode(&claims)
				}
			}
		}
	}

	email, _ := claims["email"].(string)
	prefUser, _ := claims["preferred_username"].(string)
	sub, _ := claims["sub"].(string)
	loginName, _ := claims["login"].(string)

	identity := firstNonEmpty(email, prefUser, loginName, sub)
	if identity == "" {
		http.Redirect(w, r, "/#oidc_error="+url.QueryEscape("未能从 OIDC 获取用户身份标识"), http.StatusFound)
		return
	}

	if !cfg.AllowAllUsers {
		allowed := false
		candidates := []string{email, prefUser, loginName, sub}
		for _, allow := range cfg.AllowedUsers {
			allow = strings.TrimSpace(allow)
			if allow == "" {
				continue
			}
			for _, cand := range candidates {
				if cand != "" && strings.EqualFold(allow, cand) {
					allowed = true
					break
				}
			}
			if allowed {
				break
			}
		}
		if !allowed {
			http.Redirect(w, r, "/#oidc_error="+url.QueryEscape("账号 "+identity+" 不在 OIDC 允许登录白名单内"), http.StatusFound)
			return
		}
	}

	dashToken := s.GenerateAuthToken(identity, 7*24*time.Hour)
	target := fmt.Sprintf("/#oidc_token=%s&username=%s", url.QueryEscape(dashToken), url.QueryEscape(identity))
	http.Redirect(w, r, target, http.StatusFound)
}

func parseJWTPayloadClaims(jwtStr string, out map[string]any) {
	parts := strings.Split(jwtStr, ".")
	if len(parts) < 2 {
		return
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return
	}
	_ = json.Unmarshal(raw, &out)
}

func validateIDTokenClaims(claims map[string]any, cfg *model.OIDCConfig, now time.Time) error {
	if expVal, ok := claims["exp"].(float64); ok {
		if int64(expVal)+60 < now.Unix() {
			return fmt.Errorf("id_token 已过期")
		}
	}
	if cfg != nil && strings.TrimSpace(cfg.IssuerURL) != "" {
		if iss, ok := claims["iss"].(string); ok && iss != "" {
			want := strings.TrimRight(strings.TrimSpace(cfg.IssuerURL), "/")
			got := strings.TrimRight(strings.TrimSpace(iss), "/")
			if !strings.EqualFold(want, got) {
				return fmt.Errorf("id_token issuer 不匹配")
			}
		}
	}
	if cfg != nil && strings.TrimSpace(cfg.ClientID) != "" {
		if audRaw, exists := claims["aud"]; exists && audRaw != nil {
			matched := false
			switch v := audRaw.(type) {
			case string:
				matched = v == cfg.ClientID
			case []any:
				for _, item := range v {
					if s, ok := item.(string); ok && s == cfg.ClientID {
						matched = true
						break
					}
				}
			}
			if !matched {
				return fmt.Errorf("id_token audience 不包含当前 client_id")
			}
		}
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// GET & POST /api/v1/settings/oidc (protected)
func (s *Server) handleOIDCSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, err := s.settingsRepo.GetOIDCConfig(s.crypto)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		masked := *cfg
		if masked.ClientSecret != "" {
			masked.ClientSecret = "********"
		}
		s.writeJSON(w, http.StatusOK, masked)

	case http.MethodPost:
		var req model.OIDCConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析 OIDC 配置失败: "+err.Error())
			return
		}
		existing, _ := s.settingsRepo.GetOIDCConfig(s.crypto)
		if req.ClientSecret == "********" && existing != nil {
			req.ClientSecret = existing.ClientSecret
		}
		if req.Enabled {
			if strings.TrimSpace(req.ClientID) == "" {
				s.writeError(w, http.StatusBadRequest, "启用 OIDC 时 Client ID 不能为空")
				return
			}
			if strings.TrimSpace(req.IssuerURL) == "" && (strings.TrimSpace(req.AuthURL) == "" || strings.TrimSpace(req.TokenURL) == "") {
				s.writeError(w, http.StatusBadRequest, "请填写 Issuer URL 或手动指定授权/令牌端点")
				return
			}
		}
		if err := s.settingsRepo.SaveOIDCConfig(&req, s.crypto); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]string{"message": "OIDC 配置已保存"})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}
