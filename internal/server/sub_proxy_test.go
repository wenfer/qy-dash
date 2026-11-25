package server

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/probe"
	"qy-dash/internal/store"
	"qy-dash/internal/subscriber"

	"github.com/gorilla/websocket"
)

func TestSubProxyNodesAPIAndSelection(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := store.InitDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)
	crypto, _ := config.NewCryptoService("test-secret", t.TempDir())
	probeManager := probe.NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)

	srv := NewServer(Config{Secret: "test-secret"}, db, serverRepo, nodeRepo, settingsRepo, crypto, probeManager)

	// Create 2 servers: srv1 (latency 120ms) and srv2 (latency 35ms)
	_ = serverRepo.Create(&model.Server{
		ID:            "srv-hk",
		Name:          "HongKong-01",
		CountryCode:   "HK",
		Status:        model.ServerStatusOnline,
		PingLatencyMs: 120,
	})
	_ = serverRepo.Create(&model.Server{
		ID:            "srv-jp",
		Name:          "Tokyo-01",
		CountryCode:   "JP",
		Status:        model.ServerStatusOnline,
		PingLatencyMs: 35,
	})
	_ = serverRepo.Create(&model.Server{
		ID:            "srv-us-offline",
		Name:          "US-Offline",
		CountryCode:   "US",
		Status:        model.ServerStatusOffline,
		PingLatencyMs: 250,
	})

	// Before agents connect: ListAvailableNodes should be empty
	nodes, err := srv.ListAvailableNodes(context.Background())
	if err != nil {
		t.Fatalf("ListAvailableNodes error: %v", err)
	}
	if len(nodes) != 0 {
		t.Fatalf("expected 0 available nodes before agent connection, got %d", len(nodes))
	}

	// Register dummy agent connections for srv-hk and srv-jp
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			if _, _, err := c.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer wsSrv.Close()

	dialer := websocket.Dialer{}
	wsURL := "ws" + wsSrv.URL[4:]
	conn1, _, _ := dialer.Dial(wsURL, nil)
	defer conn1.Close()
	conn2, _, _ := dialer.Dial(wsURL, nil)
	defer conn2.Close()

	srv.agentHub.RegisterAgent("srv-hk", conn1)
	srv.agentHub.RegisterAgent("srv-jp", conn2)

	// Now ListAvailableNodes should return 2 nodes, sorted by latency (srv-jp first, srv-hk second)
	nodes, err = srv.ListAvailableNodes(context.Background())
	if err != nil {
		t.Fatalf("ListAvailableNodes error: %v", err)
	}
	if len(nodes) != 2 {
		t.Fatalf("expected 2 available nodes, got %d", len(nodes))
	}
	if nodes[0].ID != "srv-jp" || nodes[1].ID != "srv-hk" {
		t.Fatalf("expected srv-jp (35ms) to be first, got %+v", nodes)
	}

	// Test GET /api/v1/subscriptions/proxy-nodes API
	req := httptest.NewRequest(http.MethodGet, "/api/v1/subscriptions/proxy-nodes", nil)
	w := httptest.NewRecorder()
	srv.handleSubProxyNodes(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}
	var apiNodes []model.AvailableProxyNode
	if err := json.NewDecoder(w.Body).Decode(&apiNodes); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(apiNodes) != 2 || apiNodes[0].ID != "srv-jp" {
		t.Fatalf("unexpected API response: %+v", apiNodes)
	}
}

func TestSubProxyFetchDispatch(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := store.InitDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)
	crypto, _ := config.NewCryptoService("test-secret", t.TempDir())
	probeManager := probe.NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)

	srv := NewServer(Config{Secret: "test-secret"}, db, serverRepo, nodeRepo, settingsRepo, crypto, probeManager)

	// Invalid scheme test
	_, err = srv.FetchViaNode(context.Background(), "srv-1", "ftp://invalid-url.com", nil, "", 5)
	if err == nil {
		t.Fatal("expected error for non-http/https scheme")
	}

	// Offline node test
	_, err = srv.FetchViaNode(context.Background(), "srv-offline", "https://example.com/sub", nil, "", 5)
	if err == nil {
		t.Fatal("expected error for offline agent")
	}

	// Wire mock agent that replies to FrameFetchReq
	reqReceived := make(chan *model.RemoteFetchReq, 10)
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			msgType, data, err := c.ReadMessage()
			if err != nil {
				return
			}
			if msgType == websocket.BinaryMessage {
				fType, sid, payload, ok := model.DecodeFrame(data)
				if ok && fType == model.FrameFetchReq {
					var req model.RemoteFetchReq
					_ = json.Unmarshal(payload, &req)
					select {
					case reqReceived <- &req:
					default:
					}

					// Reply with mock response
					resp := model.RemoteFetchResp{
						StatusCode: http.StatusOK,
						Headers: map[string]string{
							"ETag":                  "v1.0",
							"subscription-userinfo": "upload=100; download=200; total=1000",
						},
						Body: "proxies: []",
					}
					respB, _ := json.Marshal(resp)
					respFrame := model.EncodeFrame(model.FrameFetchResp, sid, respB)
					_ = c.WriteMessage(websocket.BinaryMessage, respFrame)
				}
			}
		}
	}))
	defer wsSrv.Close()

	dialer := websocket.Dialer{}
	wsURL := "ws" + wsSrv.URL[4:]
	conn, _, err := dialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	srv.agentHub.RegisterAgent("srv-active", conn)
	go func() {
		for {
			msgType, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if msgType == websocket.BinaryMessage {
				fType, sid, payload, ok := model.DecodeFrame(data)
				if ok && fType == model.FrameFetchResp {
					srv.agentHub.DispatchFetchResult(sid, payload)
				}
			}
		}
	}()

	res, err := srv.FetchViaNode(context.Background(), "srv-active", "https://airport.com/sub/token", map[string]string{"User-Agent": "test-ua"}, "", 5)
	if err != nil {
		t.Fatalf("FetchViaNode failed: %v", err)
	}
	if res.Content != "proxies: []" {
		t.Fatalf("expected content 'proxies: []', got %s", res.Content)
	}
	if res.ETag != "v1.0" {
		t.Fatalf("expected ETag 'v1.0', got %s", res.ETag)
	}
	if res.UserInfo != "upload=100; download=200; total=1000" {
		t.Fatalf("expected userinfo, got %s", res.UserInfo)
	}

	// Verify manager integration
	subMgr := subscriber.NewManager(srv.subSourceRepo, srv.subRuleRepo, srv.subOutputRepo, srv.subCacheRepo, srv.nodeRepo, srv.subProfileRepo)
	subMgr.SetProxyFetcher(srv)

	// Create source with proxy_mode: "node:srv-active"
	src := &model.SubscriptionSource{
		Name:       "ProxySource",
		SourceType: model.SubSourceRemote,
		URLPlain:   "https://airport.com/sub/token",
		Format:     model.SubFormatClash,
		Enabled:    true,
		ProxyMode:  "node:srv-active",
		TimeoutSec: 10,
	}
	_ = srv.subSourceRepo.Create(src)

	preview := subMgr.PreviewSource(context.Background(), src.ID)
	if preview.Error != "" {
		t.Fatalf("PreviewSource with proxy failed: %s", preview.Error)
	}

	// Test Auto mode with candidate pool
	_ = serverRepo.Create(&model.Server{
		ID:            "srv-active",
		Name:          "Active-Server",
		CountryCode:   "US",
		Status:        model.ServerStatusOnline,
		PingLatencyMs: 40,
	})
	srcAuto := &model.SubscriptionSource{
		Name:       "AutoProxySource",
		SourceType: model.SubSourceRemote,
		URLPlain:   "https://airport.com/sub/token",
		Format:     model.SubFormatClash,
		Enabled:    true,
		ProxyMode:  model.SubProxyModeAuto,
		TimeoutSec: 10,
	}
	_ = srv.subSourceRepo.Create(srcAuto)

	previewAuto := subMgr.PreviewSource(context.Background(), srcAuto.ID)
	if previewAuto.Error != "" {
		t.Fatalf("PreviewSource with auto proxy failed: %s", previewAuto.Error)
	}
}

func TestRemoteProbeScriptAndOutputParser(t *testing.T) {
	// 启动真实临时 TCP 端口 + 关闭端口用于端到端验证生成脚本
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			_ = c.Close()
		}
	}()
	openPort := ln.Addr().(*net.TCPAddr).Port

	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen2 failed: %v", err)
	}
	closedPort := closedLn.Addr().(*net.TCPAddr).Port
	_ = closedLn.Close()

	targets := []model.RemoteNodeProbeTarget{
		{Key: "open-tcp", Host: "127.0.0.1", Port: openPort, Protocol: "vless"},
		{Key: "closed-tcp", Host: "127.0.0.1", Port: closedPort, Protocol: "trojan"},
		{Key: "wg-udp", Host: "127.0.0.1", Port: closedPort, Protocol: "wireguard"},
	}

	script, err := buildRemoteProbeScript(targets)
	if err != nil {
		t.Fatalf("buildRemoteProbeScript failed: %v", err)
	}

	cmd := exec.Command("sh", "-c", script)
	outBytes, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("remote probe script execution failed: %v\noutput:\n%s", err, string(outBytes))
	}

	results, err := parseRemoteProbeOutput(string(outBytes), targets)
	if err != nil {
		t.Fatalf("parseRemoteProbeOutput failed: %v\noutput:\n%s", err, string(outBytes))
	}
	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}

	byKey := make(map[string]model.RemoteNodeProbeResult, len(results))
	for _, r := range results {
		byKey[r.Key] = r
	}
	if !byKey["open-tcp"].IsAlive || byKey["open-tcp"].LatencyMs <= 0 {
		t.Fatalf("expected open-tcp alive with positive latency, got %+v", byKey["open-tcp"])
	}
	if byKey["closed-tcp"].IsAlive {
		t.Fatalf("expected closed-tcp dead, got %+v", byKey["closed-tcp"])
	}
	if byKey["wg-udp"].IsAlive {
		t.Fatalf("expected wg-udp not alive without credential handshake, got %+v", byKey["wg-udp"])
	}

	// 验证 Shell fallback 标记解析与主机安全过滤
	shOut := "Welcome MOTD\nQY_PROBE_SH|0|ok|14.2|\nQY_PROBE_SH|1|fail|0|Connection Refused\n"
	shResults, err := parseRemoteProbeOutput(shOut, targets[:2])
	if err != nil {
		t.Fatalf("parseRemoteProbeOutput sh fallback failed: %v", err)
	}
	if len(shResults) != 2 || !shResults[0].IsAlive || shResults[0].LatencyMs != 14.2 || shResults[1].IsAlive {
		t.Fatalf("unexpected sh fallback results: %+v", shResults)
	}

	if isSafeProbeHost("") || isSafeProbeHost("-bad") || isSafeProbeHost("1.1.1.1;rm -rf /") {
		t.Fatalf("isSafeProbeHost accepted unsafe host")
	}
	if !isSafeProbeHost("res.example-host_1.com") || !isSafeProbeHost("2001:db8::1") {
		t.Fatalf("isSafeProbeHost rejected valid host")
	}
}
