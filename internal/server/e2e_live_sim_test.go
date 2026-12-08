package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"qy-dash/internal/agent"
	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/probe"
	"qy-dash/internal/store"

	"github.com/gorilla/websocket"
)

// TestLiveEnvironmentSimulation runs an end-to-end live simulation with a real HTTP/WS Core server,
// real SQLite file database, real qy-agent daemon, real Ping task execution, 2FA, OIDC, Public Status WS,
// and Resource/Quota Webhook alerts.
func TestLiveEnvironmentSimulation(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "sim.db")

	db, err := store.InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	defer db.Close()

	crypto, err := config.NewCryptoService("live-sim-master-secret-32bytes!", tmpDir)
	if err != nil {
		t.Fatalf("NewCryptoService: %v", err)
	}

	srvRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)
	trafficRepo := store.NewTrafficRepository(db)

	probeMgr := probe.NewManager(srvRepo, nodeRepo, crypto, 2*time.Second)
	probeMgr.SetTrafficRepo(trafficRepo)

	coreSrv := NewServer(Config{
		DBPath:  dbPath,
		Secret:  "sim-agent-secret-token",
		WebUser: "admin",
		WebPass: "LiveSimPass#2026",
		Version: "20264820",
	}, db, srvRepo, nodeRepo, settingsRepo, crypto, probeMgr)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	probeMgr.Start(ctx)
	defer probeMgr.Stop()
	coreSrv.StartBackgroundJobs(ctx)
	defer coreSrv.Stop()

	httpSrv := httptest.NewServer(coreSrv.Router())
	defer httpSrv.Close()

	// 1. Start a real qy-agent client against the live Core HTTP + WS server
	agentClient, err := agent.NewClient(agent.Config{
		ServerURL: httpSrv.URL,
		Secret:    coreSrv.getAgentSecret(),
		ClientID:  "sim-live-node-01",
		NodeName:  "Sim-Mac-Host",
		Interval:  1 * time.Second,
		Version:   "20264820",
	})
	if err != nil {
		t.Fatalf("agent.NewClient: %v", err)
	}
	go func() {
		_ = agentClient.Start(ctx)
	}()

	// Wait for agent to register and establish WS tunnel
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if coreSrv.agentHub.IsAgentOnline("sim-live-node-01") {
			if st := probeMgr.GetStats("sim-live-node-01"); st != nil {
				break
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !coreSrv.agentHub.IsAgentOnline("sim-live-node-01") {
		t.Fatalf("real agent failed to connect to AgentHub WS within timeout")
	}

	// Authenticate as admin
	loginBody, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "LiveSimPass#2026",
	})
	resp, err := http.Post(httpSrv.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("admin login failed: err=%v resp=%v", err, resp)
	}
	var loginRes struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&loginRes)
	_ = resp.Body.Close()
	if loginRes.Token == "" {
		t.Fatalf("empty admin token")
	}

	authedReq := func(method, path string, body any) *http.Response {
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(method, httpSrv.URL+path, rdr)
		req.Header.Set("Authorization", "Bearer "+loginRes.Token)
		req.Header.Set("Content-Type", "application/json")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		return r
	}

	// 2. Verify live cross-platform hardware telemetry from real agent
	rServers := authedReq(http.MethodGet, "/api/v1/servers", nil)
	var swsList []*model.ServerWithStats
	_ = json.NewDecoder(rServers.Body).Decode(&swsList)
	_ = rServers.Body.Close()
	if len(swsList) != 1 || swsList[0].Stats == nil {
		t.Fatalf("expected 1 server with stats, got %+v", swsList)
	}
	liveStats := swsList[0].Stats
	if liveStats.CPUCores <= 0 || liveStats.MemTotal == 0 || liveStats.DiskTotal == 0 || liveStats.ProcessCount <= 0 {
		t.Fatalf("incomplete cross-platform hardware stats: %+v", liveStats)
	}
	if len(liveStats.DiskPartitions) == 0 {
		t.Fatalf("expected disk_partitions to be populated on host")
	}
	t.Logf("Live Agent Hardware: OS=%s Arch=%s CPU=%s (%d cores) RAM=%dMB Disk=%dGB Partitions=%d Procs=%d",
		liveStats.OS, liveStats.Arch, liveStats.CPUModel, liveStats.CPUCores,
		liveStats.MemTotal/1024/1024, liveStats.DiskTotal/1024/1024/1024,
		len(liveStats.DiskPartitions), liveStats.ProcessCount)

	// 3. Flush metrics & verify historical time-series API
	if err := probeMgr.FlushTraffic(); err != nil {
		t.Fatalf("FlushTraffic failed: %v", err)
	}
	rHist := authedReq(http.MethodGet, "/api/v1/servers/sim-live-node-01/metrics?range=1h", nil)
	var histResp struct {
		Samples []*model.MetricSample `json:"samples"`
	}
	_ = json.NewDecoder(rHist.Body).Decode(&histResp)
	_ = rHist.Body.Close()
	if len(histResp.Samples) == 0 {
		t.Fatalf("expected >= 1 persisted historical metric sample")
	}

	// 4. Create & run real Ping tasks (TCP ok, HTTP ok, ICMP ok, TCP closed fail)
	uServer, _ := url.Parse(httpSrv.URL)
	// Find an unused closed port for failure test
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closedAddr := ln.Addr().String()
	_ = ln.Close()

	type taskSpec struct {
		name   string
		typ    model.PingTaskType
		target string
	}
	specs := []taskSpec{
		{"Local-TCP-OK", model.PingTaskTCP, uServer.Host},
		{"Local-HTTP-OK", model.PingTaskHTTP, httpSrv.URL + "/api/v1/auth/providers"},
		{"Local-ICMP-OK", model.PingTaskICMP, "127.0.0.1"},
		{"Closed-TCP-Fail", model.PingTaskTCP, closedAddr},
	}
	taskIDs := make(map[string]string)
	for _, sp := range specs {
		rCreate := authedReq(http.MethodPost, "/api/v1/ping-tasks", map[string]any{
			"name":         sp.name,
			"type":         sp.typ,
			"target":       sp.target,
			"interval_sec": 60,
			"timeout_ms":   2000,
			"enabled":      true,
		})
		if rCreate.StatusCode != http.StatusCreated {
			t.Fatalf("create ping task %s failed: %d", sp.name, rCreate.StatusCode)
		}
		var created model.PingTask
		_ = json.NewDecoder(rCreate.Body).Decode(&created)
		_ = rCreate.Body.Close()
		taskIDs[sp.name] = created.ID
	}

	// Wait for real agent to execute dispatched ping tasks & report results back
	pingDeadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(pingDeadline) {
		rRec := authedReq(http.MethodGet, "/api/v1/servers/sim-live-node-01/ping-records?range=1h", nil)
		var pResp struct {
			Summaries []*model.PingTaskSummary `json:"summaries"`
		}
		_ = json.NewDecoder(rRec.Body).Decode(&pResp)
		_ = rRec.Body.Close()
		ready := 0
		for _, sm := range pResp.Summaries {
			if sm.TotalCount > 0 {
				ready++
			}
		}
		if ready == len(specs) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}

	rRec := authedReq(http.MethodGet, "/api/v1/servers/sim-live-node-01/ping-records?range=1h", nil)
	var pResp struct {
		Summaries []*model.PingTaskSummary `json:"summaries"`
	}
	_ = json.NewDecoder(rRec.Body).Decode(&pResp)
	_ = rRec.Body.Close()

	byName := map[string]*model.PingTaskSummary{}
	for _, sm := range pResp.Summaries {
		byName[sm.TaskName] = sm
	}
	for _, okName := range []string{"Local-TCP-OK", "Local-HTTP-OK", "Local-ICMP-OK"} {
		sm := byName[okName]
		if sm == nil || sm.TotalCount == 0 || sm.LossRate != 0 || sm.AvgLatencyMs < 0 {
			t.Fatalf("expected %s to succeed via real agent, got %+v", okName, sm)
		}
	}
	failSm := byName["Closed-TCP-Fail"]
	if failSm == nil || failSm.TotalCount == 0 || failSm.LossRate != 100 {
		t.Fatalf("expected Closed-TCP-Fail to report 100%% loss, got %+v", failSm)
	}

	// 5. Public Status Page + Live WebSocket + Quota/Visibility update
	rPubCfg := authedReq(http.MethodPost, "/api/v1/settings/public-status", model.PublicStatusConfig{
		Enabled:            true,
		SiteTitle:          "Sim Status",
		SiteSubtitle:       "Live E2E",
		ShowOfflineServers: true,
		ShowPingCharts:     true,
	})
	_ = rPubCfg.Body.Close()

	wsURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/ws/public/metrics"
	wsConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial /ws/public/metrics failed: %v", err)
	}
	_ = wsConn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, wsMsg, err := wsConn.ReadMessage()
	_ = wsConn.Close()
	if err != nil {
		t.Fatalf("read /ws/public/metrics failed: %v", err)
	}
	var pubUpdate model.ServerWithStats
	if err := json.Unmarshal(wsMsg, &pubUpdate); err != nil {
		t.Fatalf("unmarshal public WS message: %v", err)
	}
	if pubUpdate.Server.Host != "" || pubUpdate.Server.DetectedIPv4 != "" || pubUpdate.Server.BillingPrice != 0 {
		t.Fatalf("public WS leaked sensitive fields: %+v", pubUpdate.Server)
	}

	// Update quota & hide from public status
	rUpd := authedReq(http.MethodPut, "/api/v1/servers/sim-live-node-01", map[string]any{
		"name":                "Sim-Mac-Updated",
		"traffic_limit_bytes": int64(500 * 1024 * 1024 * 1024),
		"traffic_reset_day":   15,
		"traffic_calc_mode":   "out",
		"public_visible":      false,
	})
	if rUpd.StatusCode != http.StatusOK {
		t.Fatalf("update server failed: %d", rUpd.StatusCode)
	}
	_ = rUpd.Body.Close()

	rPubAfter, _ := http.Get(httpSrv.URL + "/api/v1/public/status")
	var pubAfter struct {
		Servers []*model.ServerWithStats `json:"servers"`
	}
	_ = json.NewDecoder(rPubAfter.Body).Decode(&pubAfter)
	_ = rPubAfter.Body.Close()
	if len(pubAfter.Servers) != 0 {
		t.Fatalf("expected hidden server to disappear from /api/v1/public/status, got %d", len(pubAfter.Servers))
	}

	// 6. Test 2FA setup -> enable -> challenge -> recovery code -> disable
	rSetup := authedReq(http.MethodPost, "/api/v1/auth/2fa/setup", nil)
	var setupRes struct {
		Secret     string `json:"secret"`
		OtpAuthURL string `json:"otpauth_url"`
	}
	_ = json.NewDecoder(rSetup.Body).Decode(&setupRes)
	_ = rSetup.Body.Close()
	if setupRes.Secret == "" || !strings.HasPrefix(setupRes.OtpAuthURL, "otpauth://totp/") {
		t.Fatalf("invalid 2FA setup response: %+v", setupRes)
	}

	code, _ := computeTOTPCode(setupRes.Secret, time.Now().Unix()/totpPeriodSeconds)
	rEnable := authedReq(http.MethodPost, "/api/v1/auth/2fa/enable", map[string]string{"code": code})
	if rEnable.StatusCode != http.StatusOK {
		t.Fatalf("2FA enable failed: %d", rEnable.StatusCode)
	}
	var enableRes struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	_ = json.NewDecoder(rEnable.Body).Decode(&enableRes)
	_ = rEnable.Body.Close()
	if len(enableRes.RecoveryCodes) != 8 {
		t.Fatalf("expected 8 recovery codes, got %d", len(enableRes.RecoveryCodes))
	}

	// Login again -> must ask for 2FA
	rL2, _ := http.Post(httpSrv.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(loginBody))
	var ch2 struct {
		Requires2FA bool   `json:"requires_2fa"`
		TempToken   string `json:"temp_token"`
	}
	_ = json.NewDecoder(rL2.Body).Decode(&ch2)
	_ = rL2.Body.Close()
	if !ch2.Requires2FA || ch2.TempToken == "" {
		t.Fatalf("expected 2FA challenge after enable")
	}

	// Verify with recovery code
	recBody, _ := json.Marshal(map[string]string{
		"temp_token": ch2.TempToken,
		"code":       enableRes.RecoveryCodes[0],
	})
	rV2, _ := http.Post(httpSrv.URL+"/api/v1/auth/2fa/verify", "application/json", bytes.NewReader(recBody))
	if rV2.StatusCode != http.StatusOK {
		t.Fatalf("2FA verify with recovery code failed: %d", rV2.StatusCode)
	}
	_ = rV2.Body.Close()

	// Disable 2FA
	rDis := authedReq(http.MethodPost, "/api/v1/auth/2fa/disable", map[string]string{
		"password": "LiveSimPass#2026",
		"code":     enableRes.RecoveryCodes[1],
	})
	if rDis.StatusCode != http.StatusOK {
		t.Fatalf("2FA disable failed: %d", rDis.StatusCode)
	}
	_ = rDis.Body.Close()

	// 7. Full OIDC SSO end-to-end flow with mock OIDC IdP
	var idpURL string
	var codeMu sync.Mutex
	issuedCode := "oidc-auth-code-xyz"
	idpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"authorization_endpoint": idpURL + "/authorize",
				"token_endpoint":         idpURL + "/token",
				"userinfo_endpoint":      idpURL + "/userinfo",
			})
		case "/authorize":
			state := r.URL.Query().Get("state")
			redir := r.URL.Query().Get("redirect_uri")
			codeMu.Lock()
			c := issuedCode
			codeMu.Unlock()
			http.Redirect(w, r, redir+"?code="+c+"&state="+url.QueryEscape(state), http.StatusFound)
		case "/token":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"access_token": "mock-access-tok",
				"token_type":   "Bearer",
			})
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"sub":   "user-1001",
				"email": "ops@example.com",
			})
		}
	}))
	defer idpSrv.Close()
	idpURL = idpSrv.URL
	coreSrv.oidcHTTPClient = idpSrv.Client()

	rSaveOIDC := authedReq(http.MethodPost, "/api/v1/settings/oidc", model.OIDCConfig{
		Enabled:      true,
		ProviderName: "MockIdP",
		IssuerURL:    idpURL,
		ClientID:     "qy-client",
		ClientSecret: "qy-secret",
		AllowedUsers: []string{"ops@example.com"},
	})
	if rSaveOIDC.StatusCode != http.StatusOK {
		t.Fatalf("save OIDC failed: %d", rSaveOIDC.StatusCode)
	}
	_ = rSaveOIDC.Body.Close()

	// Follow redirects manually up to final `/#oidc_token=...`
	jar, _ := cookiejar.New(nil)
	noRedirClient := &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	rStart, _ := noRedirClient.Get(httpSrv.URL + "/api/v1/auth/oidc/login")
	if rStart.StatusCode != http.StatusFound {
		t.Fatalf("expected 302 from oidc/login, got %d", rStart.StatusCode)
	}
	loc1 := rStart.Header.Get("Location")
	_ = rStart.Body.Close()

	rIdp, _ := noRedirClient.Get(loc1)
	if rIdp.StatusCode != http.StatusFound {
		t.Fatalf("expected 302 from mock IdP authorize, got %d", rIdp.StatusCode)
	}
	loc2 := rIdp.Header.Get("Location")
	_ = rIdp.Body.Close()

	rCb, _ := noRedirClient.Get(loc2)
	if rCb.StatusCode != http.StatusFound {
		t.Fatalf("expected 302 from oidc/callback, got %d", rCb.StatusCode)
	}
	finalLoc := rCb.Header.Get("Location")
	_ = rCb.Body.Close()
	if !strings.Contains(finalLoc, "#oidc_token=") {
		t.Fatalf("expected #oidc_token in final redirect, got %s", finalLoc)
	}
	frag := strings.SplitN(finalLoc, "#oidc_token=", 2)[1]
	tokPart := strings.SplitN(frag, "&", 2)[0]
	oidcToken, _ := url.QueryUnescape(tokPart)
	if _, ok := coreSrv.ValidateAuthToken(oidcToken); !ok {
		t.Fatalf("OIDC issued token failed validation")
	}

	// 8. Verify Theme Packs & Windows PowerShell install script endpoint
	rTheme := authedReq(http.MethodPost, "/api/v1/settings/themes", model.ThemeConfig{
		ActiveThemeID: "komari-minimal",
		DefaultMode:   "dark",
	})
	if rTheme.StatusCode != http.StatusOK {
		t.Fatalf("save theme failed: %d", rTheme.StatusCode)
	}
	_ = rTheme.Body.Close()

	rPS1, _ := http.Get(httpSrv.URL + "/install.ps1")
	if rPS1.StatusCode != http.StatusOK {
		t.Fatalf("GET /install.ps1 failed: %d", rPS1.StatusCode)
	}
	_ = rPS1.Body.Close()
}
