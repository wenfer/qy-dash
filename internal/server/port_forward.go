package server

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
)

const (
	maxPortForwardsPerServer = 10
	maxStreamsPerForwardRule = 16
	defaultPortForwardTTLMin = 60
	maxPortForwardTTLMin     = 1440
)

var base32LowerNoPad = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// PortForwardSession holds a single ephemeral HTTP/WS port-forward token and reverse proxy.
type PortForwardSession struct {
	Token           string    `json:"token"`
	ServerID        string    `json:"server_id"`
	ServerName      string    `json:"server_name"`
	TargetPort      uint16    `json:"port"`
	Scheme          string    `json:"scheme"` // "http" | "https"
	Mode            string    `json:"mode"`   // "subdomain" | "path"
	URL             string    `json:"url"`
	ExpiresAt       time.Time `json:"expires_at"`
	CreatedAt       time.Time `json:"created_at"`
	CreatedBy       string    `json:"created_by"`
	DurationMinutes int       `json:"duration_minutes"`

	hub         *AgentHub
	transport   *http.Transport
	expiryTimer *time.Timer

	streamsMu     sync.Mutex
	activeStreams map[uint32]*TunnelStreamConn
	revoked       bool
}

type PortForwardView struct {
	Token             string    `json:"token"`
	ServerID          string    `json:"server_id"`
	ServerName        string    `json:"server_name"`
	Port              uint16    `json:"port"`
	Scheme            string    `json:"scheme"`
	Mode              string    `json:"mode"`
	URL               string    `json:"url"`
	ExpiresAt         time.Time `json:"expires_at"`
	CreatedAt         time.Time `json:"created_at"`
	DurationMinutes   int       `json:"duration_minutes"`
	ActiveConnections int       `json:"active_connections"`
}

func (p *PortForwardSession) view() PortForwardView {
	p.streamsMu.Lock()
	active := len(p.activeStreams)
	p.streamsMu.Unlock()
	return PortForwardView{
		Token:             p.Token,
		ServerID:          p.ServerID,
		ServerName:        p.ServerName,
		Port:              p.TargetPort,
		Scheme:            p.Scheme,
		Mode:              p.Mode,
		URL:               p.URL,
		ExpiresAt:         p.ExpiresAt,
		CreatedAt:         p.CreatedAt,
		DurationMinutes:   p.DurationMinutes,
		ActiveConnections: active,
	}
}

func (p *PortForwardSession) attachStream(st *TunnelStreamConn) bool {
	p.streamsMu.Lock()
	defer p.streamsMu.Unlock()
	if p.revoked || len(p.activeStreams) >= maxStreamsPerForwardRule {
		return false
	}
	if p.activeStreams == nil {
		p.activeStreams = make(map[uint32]*TunnelStreamConn)
	}
	p.activeStreams[st.SessionID] = st
	return true
}

func (p *PortForwardSession) detachStream(sessionID uint32) {
	p.streamsMu.Lock()
	delete(p.activeStreams, sessionID)
	p.streamsMu.Unlock()
}

func (p *PortForwardSession) teardown(reason byte, msg string) {
	p.streamsMu.Lock()
	if p.revoked {
		p.streamsMu.Unlock()
		return
	}
	p.revoked = true
	if p.expiryTimer != nil {
		p.expiryTimer.Stop()
		p.expiryTimer = nil
	}
	list := make([]*TunnelStreamConn, 0, len(p.activeStreams))
	for sid, st := range p.activeStreams {
		list = append(list, st)
		delete(p.activeStreams, sid)
	}
	p.streamsMu.Unlock()

	for _, st := range list {
		st.closeWithReason(reason, msg)
	}
	if p.transport != nil {
		p.transport.CloseIdleConnections()
	}
}

func tokenPrefix(token string) string {
	if len(token) <= 8 {
		return token
	}
	return token[:8]
}

func auditPortForward(action, user, serverID string, port uint16, scheme, token, clientIP, errMsg string) {
	log.Printf("[PortForward] action=%s user=%q server=%s target=%s://127.0.0.1:%d token=%s ip=%s err=%q",
		action, user, serverID, scheme, port, tokenPrefix(token), clientIP, errMsg)
}

func isValidBase32Token(tok string) bool {
	if len(tok) != 52 {
		return false
	}
	for i := 0; i < len(tok); i++ {
		c := tok[i]
		if !((c >= 'a' && c <= 'z') || (c >= '2' && c <= '7')) {
			return false
		}
	}
	return true
}

func (s *Server) buildPortForwardURL(r *http.Request, token string) (urlStr, mode string) {
	pfDomain := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s.cfg.PortForwardDomain)), ".")
	baseURL := s.getServerURL(r)
	scheme := "http"
	if strings.HasPrefix(baseURL, "https://") {
		scheme = "https"
	}
	if pfDomain != "" {
		portSuffix := ""
		if u, err := url.Parse(baseURL); err == nil {
			if p := u.Port(); p != "" {
				portSuffix = ":" + p
			}
		}
		return fmt.Sprintf("%s://%s.pf.%s%s/", scheme, token, pfDomain, portSuffix), "subdomain"
	}
	return fmt.Sprintf("%s/pf/%s/", baseURL, token), "path"
}

func (s *Server) CreatePortForward(r *http.Request, serverID string, port uint16, scheme string, durationMinutes int, createdBy string) (*PortForwardSession, int, string, error) {
	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		return nil, http.StatusNotFound, "not_found", fmt.Errorf("目标服务器不存在")
	}
	if srv.StealthReport && srv.StealthNoTunnel {
		return nil, http.StatusServiceUnavailable, "stealth_no_tunnel", fmt.Errorf("当前节点处于静默无长连模式，无法创建端口映射")
	}
	agent := s.agentHub.GetAgent(serverID)
	if agent == nil {
		return nil, http.StatusServiceUnavailable, "agent_offline", fmt.Errorf("目标主机处于离线状态")
	}
	if !agent.HasCapability(model.AgentCapTunnel) {
		return nil, http.StatusFailedDependency, "agent_upgrade_required", fmt.Errorf("当前节点探针版本不支持端口映射")
	}
	if port == 0 {
		return nil, http.StatusBadRequest, "invalid_port", fmt.Errorf("端口号必须在 1–65535 之间")
	}

	scheme = strings.ToLower(strings.TrimSpace(scheme))
	if scheme == "" {
		scheme = "http"
	}
	if scheme != "http" && scheme != "https" {
		return nil, http.StatusBadRequest, "invalid_scheme", fmt.Errorf("协议仅支持 http 或 https")
	}

	if durationMinutes <= 0 {
		durationMinutes = defaultPortForwardTTLMin
	} else if durationMinutes > maxPortForwardTTLMin {
		durationMinutes = maxPortForwardTTLMin
	}

	now := time.Now()
	s.portForwardsMu.Lock()
	if s.portForwards == nil {
		s.portForwards = make(map[string]*PortForwardSession)
	}
	activeCountForServer := 0
	for tok, existing := range s.portForwards {
		if now.After(existing.ExpiresAt) {
			delete(s.portForwards, tok)
			go existing.teardown(model.TunnelCloseExpired, "expired")
			continue
		}
		if existing.ServerID == serverID {
			activeCountForServer++
		}
	}
	if activeCountForServer >= maxPortForwardsPerServer {
		s.portForwardsMu.Unlock()
		return nil, http.StatusTooManyRequests, "rule_limit", fmt.Errorf("单节点最多同时存在 %d 个端口映射", maxPortForwardsPerServer)
	}
	s.portForwardsMu.Unlock()

	rawToken := make([]byte, 32)
	if _, err := rand.Read(rawToken); err != nil {
		return nil, http.StatusInternalServerError, "internal_error", err
	}
	token := base32LowerNoPad.EncodeToString(rawToken)
	fullURL, mode := s.buildPortForwardURL(r, token)
	expiresAt := now.Add(time.Duration(durationMinutes) * time.Minute)

	sess := &PortForwardSession{
		Token:           token,
		ServerID:        serverID,
		ServerName:      srv.Name,
		TargetPort:      port,
		Scheme:          scheme,
		Mode:            mode,
		URL:             fullURL,
		ExpiresAt:       expiresAt,
		CreatedAt:       now,
		CreatedBy:       createdBy,
		DurationMinutes: durationMinutes,
		hub:             s.agentHub,
		activeStreams:   make(map[uint32]*TunnelStreamConn),
	}

	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return s.dialPortForwardStream(ctx, sess)
		},
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		ExpectContinueTimeout: 2 * time.Second,
	}
	if scheme == "https" {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	sess.transport = tr

	sess.expiryTimer = time.AfterFunc(time.Duration(durationMinutes)*time.Minute, func() {
		s.portForwardsMu.Lock()
		cur, exists := s.portForwards[token]
		if exists && cur == sess {
			delete(s.portForwards, token)
		}
		s.portForwardsMu.Unlock()
		sess.teardown(model.TunnelCloseExpired, "port forward expired")
		auditPortForward("expire", createdBy, serverID, port, scheme, token, "", "")
	})

	s.portForwardsMu.Lock()
	s.portForwards[token] = sess
	s.portForwardsMu.Unlock()

	auditPortForward("create", createdBy, serverID, port, scheme, token, s.getClientIP(r), "")
	return sess, http.StatusCreated, "", nil
}

func (s *Server) dialPortForwardStream(ctx context.Context, sess *PortForwardSession) (net.Conn, error) {
	if sess == nil {
		return nil, errors.New("port forward session missing")
	}
	remaining := time.Until(sess.ExpiresAt)
	if remaining <= 0 {
		return nil, errors.New("port forward expired")
	}
	st, err := s.agentHub.OpenTunnelStream(ctx, sess.ServerID, sess.TargetPort, remaining)
	if err != nil {
		auditPortForward("dial_err", sess.CreatedBy, sess.ServerID, sess.TargetPort, sess.Scheme, sess.Token, "", err.Error())
		return nil, err
	}
	if !sess.attachStream(st) {
		st.closeWithReason(model.TunnelCloseRevoked, "port forward closed or connection limit reached")
		return nil, errors.New("映射规则并发连接已达上限或已失效")
	}
	st.setOnClose(func() {
		sess.detachStream(st.SessionID)
	})
	return st, nil
}

func (s *Server) GetPortForward(token string) (*PortForwardSession, bool) {
	if !isValidBase32Token(token) {
		return nil, false
	}
	s.portForwardsMu.Lock()
	sess, ok := s.portForwards[token]
	if ok && time.Now().After(sess.ExpiresAt) {
		delete(s.portForwards, token)
		ok = false
	}
	s.portForwardsMu.Unlock()
	if !ok {
		if sess != nil {
			go sess.teardown(model.TunnelCloseExpired, "port forward expired")
		}
		return nil, false
	}
	return sess, true
}

func (s *Server) ListPortForwardsForServer(serverID string) []PortForwardView {
	now := time.Now()
	s.portForwardsMu.Lock()
	var views []PortForwardView
	var expired []*PortForwardSession
	for tok, sess := range s.portForwards {
		if now.After(sess.ExpiresAt) {
			delete(s.portForwards, tok)
			expired = append(expired, sess)
			continue
		}
		if sess.ServerID == serverID {
			views = append(views, sess.view())
		}
	}
	s.portForwardsMu.Unlock()

	for _, e := range expired {
		go e.teardown(model.TunnelCloseExpired, "expired")
	}
	sort.Slice(views, func(i, j int) bool {
		return views[i].CreatedAt.After(views[j].CreatedAt)
	})
	if views == nil {
		views = []PortForwardView{}
	}
	return views
}

func (s *Server) RevokePortForwardForServer(serverID, token, revokedBy, clientIP string) bool {
	if token == "" {
		return false
	}
	s.portForwardsMu.Lock()
	sess, ok := s.portForwards[token]
	if !ok || sess.ServerID != serverID {
		s.portForwardsMu.Unlock()
		return false
	}
	delete(s.portForwards, token)
	s.portForwardsMu.Unlock()

	sess.teardown(model.TunnelCloseRevoked, "revoked by admin")
	auditPortForward("revoke", revokedBy, serverID, sess.TargetPort, sess.Scheme, token, clientIP, "")
	return true
}

func (s *Server) handleServerPortForwards(w http.ResponseWriter, r *http.Request, serverID string, rest []string) {
	if len(rest) == 0 || rest[0] == "" {
		switch r.Method {
		case http.MethodGet:
			if srv, err := s.serverRepo.GetByID(serverID); err != nil || srv == nil {
				s.writeError(w, http.StatusNotFound, "目标服务器不存在")
				return
			}
			s.writeJSON(w, http.StatusOK, s.ListPortForwardsForServer(serverID))
		case http.MethodPost:
			var req struct {
				Port            int    `json:"port"`
				Scheme          string `json:"scheme"`
				DurationMinutes int    `json:"duration_minutes"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
				s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
				return
			}
			if req.Port < 1 || req.Port > 65535 {
				s.writeErrorCode(w, http.StatusBadRequest, "端口号必须在 1–65535 之间", "invalid_port")
				return
			}
			sess, status, code, err := s.CreatePortForward(r, serverID, uint16(req.Port), req.Scheme, req.DurationMinutes, authUsernameFromRequest(r))
			if err != nil {
				s.writeErrorCode(w, status, err.Error(), code)
				return
			}
			s.writeJSON(w, http.StatusCreated, sess.view())
		default:
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		}
		return
	}

	if len(rest) == 1 && r.Method == http.MethodDelete {
		token := strings.TrimSpace(rest[0])
		if !s.RevokePortForwardForServer(serverID, token, authUsernameFromRequest(r), s.getClientIP(r)) {
			s.writeError(w, http.StatusNotFound, "端口映射不存在或已过期")
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
		return
	}
	s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
}

func hostWithoutPort(host string) string {
	h := strings.TrimSpace(strings.ToLower(host))
	if h == "" {
		return ""
	}
	if parsed, _, err := net.SplitHostPort(h); err == nil {
		return strings.ToLower(parsed)
	}
	return h
}

func (s *Server) matchSubdomainPortForward(r *http.Request) (string, bool) {
	pfDomain := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s.cfg.PortForwardDomain)), ".")
	if pfDomain == "" {
		return "", false
	}
	suffix := ".pf." + pfDomain

	checkHost := func(raw string) (string, bool) {
		h := hostWithoutPort(raw)
		if !strings.HasSuffix(h, suffix) {
			return "", false
		}
		label := strings.TrimSuffix(h, suffix)
		if strings.Contains(label, ".") || !isValidBase32Token(label) {
			return "", false
		}
		return label, true
	}

	if tok, ok := checkHost(r.Host); ok {
		return tok, true
	}
	if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); fwd != "" {
		if i := strings.IndexByte(fwd, ','); i >= 0 {
			fwd = strings.TrimSpace(fwd[:i])
		}
		if tok, ok := checkHost(fwd); ok {
			return tok, true
		}
	}
	return "", false
}

func matchPathPortForward(urlPath string) (token string, strippedPath string, hasTrailingSlash bool, ok bool) {
	if !strings.HasPrefix(urlPath, "/pf/") {
		return "", "", false, false
	}
	rest := strings.TrimPrefix(urlPath, "/pf/")
	if rest == "" {
		return "", "", false, false
	}
	slashIdx := strings.IndexByte(rest, '/')
	if slashIdx < 0 {
		return rest, "/", false, true
	}
	token = rest[:slashIdx]
	remainder := rest[slashIdx:]
	if remainder == "" {
		remainder = "/"
	}
	return token, remainder, true, true
}

func setPFNoCacheDenyHeaders(h http.Header) {
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
}

func rewritePortForwardLocation(loc string, targetPort uint16, prefix string) string {
	loc = strings.TrimSpace(loc)
	if loc == "" {
		return ""
	}
	if strings.HasPrefix(loc, "/") && !strings.HasPrefix(loc, "//") {
		if strings.HasPrefix(loc, prefix+"/") || loc == prefix {
			return loc
		}
		return prefix + loc
	}
	u, err := url.Parse(loc)
	if err != nil {
		return loc
	}
	portStr := strconv.Itoa(int(targetPort))
	host := strings.ToLower(u.Hostname())
	if (u.Scheme == "http" || u.Scheme == "https") &&
		(host == "127.0.0.1" || host == "localhost" || host == "::1") &&
		(u.Port() == "" || u.Port() == portStr) {
		p := u.EscapedPath()
		if p == "" {
			p = "/"
		}
		if !strings.HasPrefix(p, prefix+"/") && p != prefix {
			p = prefix + p
		}
		out := p
		if u.RawQuery != "" {
			out += "?" + u.RawQuery
		}
		if u.Fragment != "" {
			out += "#" + u.Fragment
		}
		return out
	}
	return loc
}

func isWebSocketUpgradeReq(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket") &&
		strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade")
}

// portForwardDispatcher runs BEFORE corsMiddleware/gzipMiddleware/authMiddleware so
// proxied OPTIONS preflights, SSE/WS streams, and isolation headers stay completely untampered.
func (s *Server) portForwardDispatcher(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var token string
		var upstreamPath string
		isSubdomain := false
		hasSlash := true

		if tok, ok := s.matchSubdomainPortForward(r); ok {
			token = tok
			upstreamPath = r.URL.Path
			if upstreamPath == "" {
				upstreamPath = "/"
			}
			isSubdomain = true
		} else if tok, stripped, trailing, ok := matchPathPortForward(r.URL.Path); ok {
			token = tok
			upstreamPath = stripped
			hasSlash = trailing
		} else {
			next.ServeHTTP(w, r)
			return
		}

		clientIP := s.getClientIP(r)
		sess, ok := s.GetPortForward(token)
		if !ok || sess == nil {
			if s.pfLookupLimiter != nil {
				if allowed, retryAfter := s.pfLookupLimiter.allow(clientIP); !allowed {
					setPFNoCacheDenyHeaders(w.Header())
					if retryAfter > 0 {
						w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
					}
					s.writeError(w, http.StatusTooManyRequests, "请求过于频繁，请稍后重试")
					return
				}
			}
			setPFNoCacheDenyHeaders(w.Header())
			s.writeError(w, http.StatusNotFound, "临时端口映射不存在或已过期")
			return
		}

		if s.pfOpenLimiter != nil {
			if allowed, retryAfter := s.pfOpenLimiter.allow(clientIP); !allowed {
				setPFNoCacheDenyHeaders(w.Header())
				if retryAfter > 0 {
					w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
				}
				s.writeError(w, http.StatusTooManyRequests, "并发连接频率过高，请稍后重试")
				return
			}
		}

		if !isSubdomain && !hasSlash && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			dest := "/pf/" + token + "/"
			if r.URL.RawQuery != "" {
				dest += "?" + r.URL.RawQuery
			}
			setPFNoCacheDenyHeaders(w.Header())
			http.Redirect(w, r, dest, http.StatusTemporaryRedirect)
			return
		}

		rc := http.NewResponseController(w)
		if isWebSocketUpgradeReq(r) {
			_ = rc.SetReadDeadline(time.Time{})
			_ = rc.SetWriteDeadline(time.Time{})
		} else {
			_ = rc.SetWriteDeadline(time.Time{})
			if r.Body != nil {
				r.Body = &deadlineReadCloser{
					rc:      rc,
					body:    r.Body,
					timeout: 60 * time.Second,
				}
			}
		}

		targetURL := &url.URL{
			Scheme: sess.Scheme,
			Host:   fmt.Sprintf("127.0.0.1:%d", sess.TargetPort),
		}
		pathPrefix := "/pf/" + token

		proxy := &httputil.ReverseProxy{
			Transport:     sess.transport,
			FlushInterval: -1,
			Rewrite: func(pr *httputil.ProxyRequest) {
				inScheme := "http"
				if pr.In.TLS != nil || strings.EqualFold(pr.In.Header.Get("X-Forwarded-Proto"), "https") {
					inScheme = "https"
				}
				origHost := pr.In.Host

				pr.SetURL(targetURL)
				pr.Out.Host = targetURL.Host
				if !isSubdomain {
					pr.Out.URL.Path = upstreamPath
					pr.Out.URL.RawPath = ""
					pr.Out.Header.Del("Authorization")
					pr.Out.Header.Del("Cookie")
					pr.Out.Header.Set("X-Forwarded-Prefix", pathPrefix)
				}
				if origHost != "" {
					pr.Out.Header.Set("X-Forwarded-Host", origHost)
				}
				pr.Out.Header.Set("X-Forwarded-Proto", inScheme)
			},
			ModifyResponse: func(resp *http.Response) error {
				if !isSubdomain {
					resp.Header.Del("Set-Cookie")
					if loc := resp.Header.Get("Location"); loc != "" {
						resp.Header.Set("Location", rewritePortForwardLocation(loc, sess.TargetPort, pathPrefix))
					}
					resp.Header.Set("Content-Security-Policy", "sandbox allow-scripts allow-forms allow-popups allow-downloads")
					setPFNoCacheDenyHeaders(resp.Header)
				} else {
					resp.Header.Set("X-Content-Type-Options", "nosniff")
				}
				return nil
			},
			ErrorHandler: func(rw http.ResponseWriter, req *http.Request, pErr error) {
				setPFNoCacheDenyHeaders(rw.Header())
				s.writeError(rw, http.StatusBadGateway, "端口映射转发失败: "+pErr.Error())
			},
		}

		proxy.ServeHTTP(w, r)
	})
}
