package server

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/netutil"
)

const (
	oidcStateCookieName = "qy_oidc_state"
	maxOIDCStates       = 2048
)

type oidcStateEntry struct {
	verifier   string
	cookieHash string
	exp        time.Time
}

type oidcDiscoveryDoc struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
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

func (s *Server) getOIDCHTTPClient(timeout time.Duration) *http.Client {
	if s.oidcHTTPClient != nil {
		return s.oidcHTTPClient
	}
	return netutil.NewSafeHTTPClient(timeout, nil)
}

func isHTTPSRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return true
	}
	return false
}

func (s *Server) resolveOIDCEndpoints(ctx context.Context, cfg *model.OIDCConfig) (authURL, tokenURL, userInfoURL, jwksURI string, err error) {
	if cfg.AuthURL != "" && cfg.TokenURL != "" {
		if err := validateHTTPSScheme(cfg.AuthURL); err != nil {
			return "", "", "", "", fmt.Errorf("OIDC 授权端点不合法: %w", err)
		}
		if err := validateHTTPSScheme(cfg.TokenURL); err != nil {
			return "", "", "", "", fmt.Errorf("OIDC 令牌端点不合法: %w", err)
		}
		if cfg.UserInfoURL != "" {
			if err := validateHTTPSScheme(cfg.UserInfoURL); err != nil {
				return "", "", "", "", fmt.Errorf("OIDC UserInfo 端点不合法: %w", err)
			}
		}
		return cfg.AuthURL, cfg.TokenURL, cfg.UserInfoURL, "", nil
	}
	issuer := strings.TrimRight(strings.TrimSpace(cfg.IssuerURL), "/")
	if issuer == "" {
		return "", "", "", "", fmt.Errorf("未配置 OIDC Issuer URL 或手动端点")
	}
	if err := validateHTTPSScheme(issuer); err != nil {
		return "", "", "", "", fmt.Errorf("OIDC Issuer URL 不合法: %w", err)
	}
	wellKnown := issuer + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wellKnown, nil)
	if err != nil {
		return "", "", "", "", err
	}
	client := s.getOIDCHTTPClient(8 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return "", "", "", "", fmt.Errorf("拉取 OIDC Discovery 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", "", "", fmt.Errorf("OIDC Discovery 返回状态码 %d", resp.StatusCode)
	}
	var doc oidcDiscoveryDoc
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return "", "", "", "", fmt.Errorf("解析 OIDC Discovery JSON 失败: %w", err)
	}
	if doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" {
		return "", "", "", "", fmt.Errorf("OIDC Discovery 缺少必要端点")
	}
	if err := validateHTTPSScheme(doc.AuthorizationEndpoint); err != nil {
		return "", "", "", "", fmt.Errorf("Discovery 授权端点不合法: %w", err)
	}
	if err := validateHTTPSScheme(doc.TokenEndpoint); err != nil {
		return "", "", "", "", fmt.Errorf("Discovery 令牌端点不合法: %w", err)
	}
	if doc.UserinfoEndpoint != "" {
		if err := validateHTTPSScheme(doc.UserinfoEndpoint); err != nil {
			return "", "", "", "", fmt.Errorf("Discovery UserInfo 端点不合法: %w", err)
		}
	}
	if doc.JWKSURI != "" {
		if err := validateHTTPSScheme(doc.JWKSURI); err != nil {
			return "", "", "", "", fmt.Errorf("Discovery JWKS 端点不合法: %w", err)
		}
	}
	return doc.AuthorizationEndpoint, doc.TokenEndpoint, doc.UserinfoEndpoint, doc.JWKSURI, nil
}

func hashCookieValue(val string) string {
	sum := sha256.Sum256([]byte(val))
	return hex.EncodeToString(sum[:])
}

func (s *Server) createOIDCStateWithCookie(verifier, cookieVal string) string {
	stateBytes := make([]byte, 24)
	_, _ = rand.Read(stateBytes)
	state := hex.EncodeToString(stateBytes)

	var cookieHash string
	if cookieVal != "" {
		cookieHash = hashCookieValue(cookieVal)
	}
	now := time.Now()
	entry := oidcStateEntry{
		verifier:   verifier,
		cookieHash: cookieHash,
		exp:        now.Add(10 * time.Minute),
	}

	s.oidcStatesMu.Lock()
	defer s.oidcStatesMu.Unlock()
	if s.oidcStates == nil {
		s.oidcStates = make(map[string]oidcStateEntry)
	}
	for k, v := range s.oidcStates {
		if now.After(v.exp) {
			delete(s.oidcStates, k)
		}
	}
	for len(s.oidcStates) >= maxOIDCStates {
		var oldestKey string
		var oldestExp time.Time
		for k, v := range s.oidcStates {
			if oldestKey == "" || v.exp.Before(oldestExp) {
				oldestKey = k
				oldestExp = v.exp
			}
		}
		if oldestKey == "" {
			break
		}
		delete(s.oidcStates, oldestKey)
	}
	s.oidcStates[state] = entry
	return state
}

func (s *Server) consumeOIDCStateWithCookie(stateStr, cookieVal string) (verifier string, ok bool) {
	if stateStr == "" {
		return "", false
	}
	s.oidcStatesMu.Lock()
	entry, exists := s.oidcStates[stateStr]
	if exists {
		delete(s.oidcStates, stateStr)
	}
	s.oidcStatesMu.Unlock()

	if !exists || time.Now().After(entry.exp) {
		return "", false
	}
	if entry.cookieHash != "" {
		if cookieVal == "" {
			return "", false
		}
		gotHash := hashCookieValue(cookieVal)
		if subtle.ConstantTimeCompare([]byte(gotHash), []byte(entry.cookieHash)) != 1 {
			return "", false
		}
	}
	return entry.verifier, true
}

func (s *Server) signOIDCState(verifier string) string {
	return s.createOIDCStateWithCookie(verifier, "")
}

func (s *Server) verifyOIDCState(stateStr string) (verifier string, ok bool) {
	return s.consumeOIDCStateWithCookie(stateStr, "")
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
	authEndpoint, _, _, _, err := s.resolveOIDCEndpoints(ctx, cfg)
	if err != nil {
		s.writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	redirectURI := strings.TrimSpace(cfg.RedirectURL)
	if redirectURI == "" {
		redirectURI = s.getServerURL(r) + "/api/v1/auth/oidc/callback"
	}

	verifier, challenge := generatePKCEPair()
	cookieBytes := make([]byte, 16)
	_, _ = rand.Read(cookieBytes)
	cookieVal := hex.EncodeToString(cookieBytes)
	state := s.createOIDCStateWithCookie(verifier, cookieVal)

	http.SetCookie(w, &http.Cookie{
		Name:     oidcStateCookieName,
		Value:    cookieVal,
		Path:     "/api/v1/auth/oidc/callback",
		MaxAge:   600,
		HttpOnly: true,
		Secure:   isHTTPSRequest(r),
		SameSite: http.SameSiteLaxMode,
	})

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
	var stateCookieVal string
	if c, err := r.Cookie(oidcStateCookieName); err == nil {
		stateCookieVal = c.Value
	}
	// Clear one-time state cookie immediately
	http.SetCookie(w, &http.Cookie{
		Name:     oidcStateCookieName,
		Value:    "",
		Path:     "/api/v1/auth/oidc/callback",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isHTTPSRequest(r),
		SameSite: http.SameSiteLaxMode,
	})

	verifier, ok := s.consumeOIDCStateWithCookie(state, stateCookieVal)
	if !ok {
		http.Redirect(w, r, "/#oidc_error="+url.QueryEscape("OIDC 状态校验失败或已过期"), http.StatusFound)
		return
	}

	cfg, err := s.settingsRepo.GetOIDCConfig(s.crypto)
	if err != nil || !cfg.Enabled {
		http.Redirect(w, r, "/#oidc_error="+url.QueryEscape("OIDC 未启用"), http.StatusFound)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	_, tokenEndpoint, userInfoEndpoint, jwksURI, err := s.resolveOIDCEndpoints(ctx, cfg)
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

	client := s.getOIDCHTTPClient(12 * time.Second)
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
		if jwksURI != "" {
			if err := s.verifyIDTokenWithJWKS(ctx, tokenPayload.IDToken, jwksURI); err != nil {
				http.Redirect(w, r, "/#oidc_error="+url.QueryEscape("ID Token 签名校验失败: "+err.Error()), http.StatusFound)
				return
			}
		}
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
					uiClaims := map[string]any{}
					if err := json.NewDecoder(io.LimitReader(uResp.Body, 1<<20)).Decode(&uiClaims); err == nil {
						idSub, _ := claims["sub"].(string)
						uiSub, _ := uiClaims["sub"].(string)
						if idSub != "" && uiSub != "" && idSub != uiSub {
							http.Redirect(w, r, "/#oidc_error="+url.QueryEscape("UserInfo 与 ID Token 的 sub 不一致"), http.StatusFound)
							return
						}
						for k, v := range uiClaims {
							if _, exists := claims[k]; !exists {
								claims[k] = v
							}
						}
					}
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

type jwkKey struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (s *Server) verifyIDTokenWithJWKS(ctx context.Context, jwtStr, jwksURI string) error {
	parts := strings.Split(jwtStr, ".")
	if len(parts) != 3 {
		return fmt.Errorf("JWT 格式无效")
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return fmt.Errorf("解码 JWT Header 失败: %w", err)
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return fmt.Errorf("解析 JWT Header 失败: %w", err)
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return fmt.Errorf("解码 JWT 签名失败: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return err
	}
	resp, err := s.getOIDCHTTPClient(8 * time.Second).Do(req)
	if err != nil {
		return fmt.Errorf("拉取 JWKS 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("JWKS 返回状态码 %d", resp.StatusCode)
	}
	var jwks struct {
		Keys []jwkKey `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&jwks); err != nil {
		return fmt.Errorf("解析 JWKS 失败: %w", err)
	}

	signingInput := []byte(parts[0] + "." + parts[1])
	for _, k := range jwks.Keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		if hdr.Kid != "" && k.Kid != "" && hdr.Kid != k.Kid {
			continue
		}
		if k.Alg != "" && hdr.Alg != "" && k.Alg != hdr.Alg {
			continue
		}
		if verifyJWTWithJWK(hdr.Alg, signingInput, sigBytes, k) {
			return nil
		}
	}
	return fmt.Errorf("未找到匹配的 JWKS 公钥或签名无效 (alg=%s)", hdr.Alg)
}

func verifyJWTWithJWK(alg string, signingInput, sig []byte, k jwkKey) bool {
	switch alg {
	case "RS256", "RS384", "RS512":
		if k.Kty != "RSA" || k.N == "" || k.E == "" {
			return false
		}
		nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			return false
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			return false
		}
		pub := &rsa.PublicKey{
			N: new(big.Int).SetBytes(nBytes),
			E: int(new(big.Int).SetBytes(eBytes).Int64()),
		}
		if pub.E <= 0 {
			return false
		}
		var hashAlg crypto.Hash
		var h hash.Hash
		switch alg {
		case "RS256":
			hashAlg, h = crypto.SHA256, sha256.New()
		case "RS384":
			hashAlg, h = crypto.SHA384, sha512.New384()
		case "RS512":
			hashAlg, h = crypto.SHA512, sha512.New()
		}
		h.Write(signingInput)
		return rsa.VerifyPKCS1v15(pub, hashAlg, h.Sum(nil), sig) == nil

	case "ES256", "ES384", "ES512":
		if k.Kty != "EC" || k.X == "" || k.Y == "" {
			return false
		}
		xBytes, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil {
			return false
		}
		yBytes, err := base64.RawURLEncoding.DecodeString(k.Y)
		if err != nil {
			return false
		}
		var curve elliptic.Curve
		var h hash.Hash
		var keySize int
		switch alg {
		case "ES256":
			curve, h, keySize = elliptic.P256(), sha256.New(), 32
		case "ES384":
			curve, h, keySize = elliptic.P384(), sha512.New384(), 48
		case "ES512":
			curve, h, keySize = elliptic.P521(), sha512.New(), 66
		}
		if len(sig) != 2*keySize {
			return false
		}
		pub := &ecdsa.PublicKey{
			Curve: curve,
			X:     new(big.Int).SetBytes(xBytes),
			Y:     new(big.Int).SetBytes(yBytes),
		}
		h.Write(signingInput)
		r := new(big.Int).SetBytes(sig[:keySize])
		s := new(big.Int).SetBytes(sig[keySize:])
		return ecdsa.Verify(pub, h.Sum(nil), r, s)
	}
	return false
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
