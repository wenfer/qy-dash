package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/model"

	"github.com/gorilla/websocket"
)

func TestPortForwardEndToEndSubdomainPathWSAndSecurity(t *testing.T) {
	srv, repo := setupAgentTestServer(t)
	ts, adminToken := startLiveTestAgent(t, srv, repo, "pf-node-1")

	// Start a local mock upstream HTTP + WebSocket server on 127.0.0.1:<port>
	wsUpgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ws":
			conn, err := wsUpgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			for {
				mt, msg, err := conn.ReadMessage()
				if err != nil {
					return
				}
				if err := conn.WriteMessage(mt, append([]byte("echo:"), msg...)); err != nil {
					return
				}
			}
		case "/redirect-rel":
			w.Header().Set("Location", "/login")
			w.WriteHeader(http.StatusFound)
		case "/redirect-abs":
			w.Header().Set("Location", "http://127.0.0.1:"+strconv.Itoa(portFromURL(r, w))+"/dash")
			w.WriteHeader(http.StatusFound)
		case "/large":
			w.Header().Set("Set-Cookie", "evil=1; Path=/")
			w.Header().Set("Content-Type", "application/octet-stream")
			// > 256 KiB initial window to verify FrameTunnelWindow replenishment
			_, _ = w.Write(bytes.Repeat([]byte("P"), 340*1024+17))
		default:
			if r.Method == http.MethodOptions {
				w.Header().Set("X-Upstream-Options", "reached")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set("Set-Cookie", "session=leak; Path=/")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"method":     r.Method,
				"path":       r.URL.Path,
				"host":       r.Host,
				"prefix":     r.Header.Get("X-Forwarded-Prefix"),
				"auth":       r.Header.Get("Authorization"),
				"cookie":     r.Header.Get("Cookie"),
				"raw_query":  r.URL.RawQuery,
			})
		}
	}))
	defer upstream.Close()

	u, _ := url.Parse(upstream.URL)
	upstreamPort, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}

	httpClient := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// 1. Create port forward via REST API
	createBody, _ := json.Marshal(map[string]any{
		"port":             upstreamPort,
		"scheme":           "http",
		"duration_minutes": 30,
	})
	createReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/servers/pf-node-1/port-forwards", bytes.NewReader(createBody))
	createReq.Header.Set("Authorization", "Bearer "+adminToken)
	createReq.Header.Set("Content-Type", "application/json")
	createRes, err := httpClient.Do(createReq)
	if err != nil {
		t.Fatal(err)
	}
	var pf PortForwardView
	_ = json.NewDecoder(createRes.Body).Decode(&pf)
	_ = createRes.Body.Close()
	if createRes.StatusCode != http.StatusCreated || len(pf.Token) != 52 || pf.Port != uint16(upstreamPort) {
		t.Fatalf("unexpected create response (%d): %+v", createRes.StatusCode, pf)
	}

	// 2. Path-prefix fallback mode (/pf/<token>/...) security & proxy behavior
	pfReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/pf/"+pf.Token+"/hello?a=1", nil)
	pfReq.Header.Set("Authorization", "Bearer secret-admin-token")
	pfReq.Header.Set("Cookie", "admin_cookie=123")
	pfRes, err := httpClient.Do(pfReq)
	if err != nil {
		t.Fatal(err)
	}
	var echo struct {
		Method   string `json:"method"`
		Path     string `json:"path"`
		Host     string `json:"host"`
		Prefix   string `json:"prefix"`
		Auth     string `json:"auth"`
		Cookie   string `json:"cookie"`
		RawQuery string `json:"raw_query"`
	}
	_ = json.NewDecoder(pfRes.Body).Decode(&echo)
	_ = pfRes.Body.Close()

	if pfRes.StatusCode != http.StatusOK || echo.Path != "/hello" || echo.RawQuery != "a=1" {
		t.Fatalf("unexpected path-prefix echo (%d): %+v", pfRes.StatusCode, echo)
	}
	if echo.Host != "127.0.0.1:"+strconv.Itoa(upstreamPort) {
		t.Fatalf("expected Host 127.0.0.1:%d, got %q", upstreamPort, echo.Host)
	}
	if echo.Auth != "" || echo.Cookie != "" {
		t.Fatalf("admin Authorization/Cookie leaked upstream: auth=%q cookie=%q", echo.Auth, echo.Cookie)
	}
	if echo.Prefix != "/pf/"+pf.Token {
		t.Fatalf("missing X-Forwarded-Prefix, got %q", echo.Prefix)
	}
	if pfRes.Header.Get("Set-Cookie") != "" {
		t.Fatalf("expected Set-Cookie stripped in /pf/ mode, got %q", pfRes.Header.Get("Set-Cookie"))
	}
	if !strings.Contains(pfRes.Header.Get("Content-Security-Policy"), "sandbox") || pfRes.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("expected CSP sandbox & X-Frame-Options DENY, got csp=%q xfo=%q", pfRes.Header.Get("Content-Security-Policy"), pfRes.Header.Get("X-Frame-Options"))
	}

	// 3. OPTIONS preflight must bypass corsMiddleware and hit upstream
	optReq, _ := http.NewRequest(http.MethodOptions, ts.URL+"/pf/"+pf.Token+"/api", nil)
	optRes, _ := httpClient.Do(optReq)
	_ = optRes.Body.Close()
	if optRes.StatusCode != http.StatusNoContent || optRes.Header.Get("X-Upstream-Options") != "reached" {
		t.Fatalf("expected OPTIONS preflight to reach upstream, got status=%d header=%q", optRes.StatusCode, optRes.Header.Get("X-Upstream-Options"))
	}

	// 4. Location header rewriting (relative & loopback absolute)
	locRelReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/pf/"+pf.Token+"/redirect-rel", nil)
	locRelRes, _ := httpClient.Do(locRelReq)
	_ = locRelRes.Body.Close()
	if locRelRes.Header.Get("Location") != "/pf/"+pf.Token+"/login" {
		t.Fatalf("expected rewritten Location, got %q", locRelRes.Header.Get("Location"))
	}

	// 5. Large (> 256 KiB) streamed response testing FrameTunnelWindow replenishment
	bigReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/pf/"+pf.Token+"/large", nil)
	bigRes, err := httpClient.Do(bigReq)
	if err != nil {
		t.Fatal(err)
	}
	bigBytes, _ := io.ReadAll(bigRes.Body)
	_ = bigRes.Body.Close()
	if len(bigBytes) != 340*1024+17 {
		t.Fatalf("expected %d streamed bytes, got %d", 340*1024+17, len(bigBytes))
	}

	// 6. WebSocket upgrade tunneling through port-forward ReverseProxy
	wsTarget := "ws" + strings.TrimPrefix(ts.URL, "http") + "/pf/" + pf.Token + "/ws"
	wsConn, _, err := websocket.DefaultDialer.Dial(wsTarget, nil)
	if err != nil {
		t.Fatalf("WS dial through port forward failed: %v", err)
	}
	if err := wsConn.WriteMessage(websocket.TextMessage, []byte("ping-pf")); err != nil {
		t.Fatal(err)
	}
	_, wsReply, err := wsConn.ReadMessage()
	_ = wsConn.Close()
	if err != nil || string(wsReply) != "echo:ping-pf" {
		t.Fatalf("WS tunnel echo mismatch: err=%v reply=%q", err, string(wsReply))
	}

	// 7. Subdomain mode routing (<token>.pf.panel.example.com)
	srv.cfg.PortForwardDomain = "panel.example.com"
	subReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/sub-root-check", nil)
	subReq.Host = pf.Token + ".pf.panel.example.com"
	subRes, err := httpClient.Do(subReq)
	if err != nil {
		t.Fatal(err)
	}
	var subEcho struct {
		Path string `json:"path"`
		Host string `json:"host"`
	}
	_ = json.NewDecoder(subRes.Body).Decode(&subEcho)
	_ = subRes.Body.Close()
	if subRes.StatusCode != http.StatusOK || subEcho.Path != "/sub-root-check" || subEcho.Host != "127.0.0.1:"+strconv.Itoa(upstreamPort) {
		t.Fatalf("unexpected subdomain proxy response (%d): %+v", subRes.StatusCode, subEcho)
	}
	if subRes.Header.Get("Set-Cookie") == "" {
		t.Fatalf("subdomain mode should preserve upstream Set-Cookie for proxied SPAs")
	}

	// 8. Cross-server revoke check + valid revoke teardown
	badDel, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/servers/other-node/port-forwards/"+pf.Token, nil)
	badDel.Header.Set("Authorization", "Bearer "+adminToken)
	badDelRes, _ := httpClient.Do(badDel)
	_ = badDelRes.Body.Close()
	if badDelRes.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on cross-server revoke, got %d", badDelRes.StatusCode)
	}

	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/servers/pf-node-1/port-forwards/"+pf.Token, nil)
	delReq.Header.Set("Authorization", "Bearer "+adminToken)
	delRes, _ := httpClient.Do(delReq)
	_ = delRes.Body.Close()
	if delRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on revoke, got %d", delRes.StatusCode)
	}

	// After revoke, token returns 404
	afterReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/pf/"+pf.Token+"/hello", nil)
	afterRes, _ := httpClient.Do(afterReq)
	_ = afterRes.Body.Close()
	if afterRes.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after revoke, got %d", afterRes.StatusCode)
	}

	// 9. Cross-node IDOR frame dispatch guard
	st := newTunnelStreamConn(srv.agentHub, srv.agentHub.GetAgent("pf-node-1"), "pf-node-1", 888, time.Minute)
	srv.agentHub.tunnelMu.Lock()
	srv.agentHub.tunnelStreams[888] = st
	srv.agentHub.tunnelMu.Unlock()
	srv.agentHub.DispatchTunnelFrameForClient("other-node", 888, model.FrameTunnelData, []byte("spoof"))
	select {
	case b := <-st.rxCh:
		t.Fatalf("cross-node tunnel data leaked across clientID: %q", string(b))
	default:
	}
	st.closeLocal(nil)

	// 10. StealthNoTunnel blocks creation cleanly with 503
	_ = repo.Create(&model.Server{
		ID:              "pf-stealth",
		Name:            "stealth",
		Host:            "127.0.0.1",
		StealthReport:   true,
		StealthNoTunnel: true,
	})
	stBody, _ := json.Marshal(map[string]any{"port": 8080})
	stReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/servers/pf-stealth/port-forwards", bytes.NewReader(stBody))
	stReq.Header.Set("Authorization", "Bearer "+adminToken)
	stReq.Header.Set("Content-Type", "application/json")
	stRes, _ := httpClient.Do(stReq)
	_ = stRes.Body.Close()
	if stRes.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for stealth_no_tunnel server, got %d", stRes.StatusCode)
	}

	// 11. Old Agent without "tunnel" capability returns 424 agent_upgrade_required
	_ = repo.Create(&model.Server{ID: "pf-legacy", Name: "legacy", Host: "127.0.0.1"})
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/agent/ws"
	legacyHdr := http.Header{}
	legacyHdr.Set("X-Agent-Client-ID", "pf-legacy")
	legacyHdr.Set("X-Agent-Secret", "test-agent-secret")
	legacyConn, _, err := websocket.DefaultDialer.Dial(wsURL, legacyHdr)
	if err != nil {
		t.Fatal(err)
	}
	defer legacyConn.Close()
	time.Sleep(50 * time.Millisecond)

	legReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/servers/pf-legacy/port-forwards", bytes.NewReader(stBody))
	legReq.Header.Set("Authorization", "Bearer "+adminToken)
	legReq.Header.Set("Content-Type", "application/json")
	legRes, _ := httpClient.Do(legReq)
	var legErr map[string]string
	_ = json.NewDecoder(legRes.Body).Decode(&legErr)
	_ = legRes.Body.Close()
	if legRes.StatusCode != http.StatusFailedDependency || legErr["code"] != "agent_upgrade_required" {
		t.Fatalf("expected 424 agent_upgrade_required, got %d %+v", legRes.StatusCode, legErr)
	}
}

func portFromURL(r *http.Request, _ http.ResponseWriter) int {
	if _, p, err := strings.Cut(r.Host, ":"); err {
		n, _ := strconv.Atoi(p)
		return n
	}
	return 80
}
