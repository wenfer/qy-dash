package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"qy-dash/internal/model"

	"github.com/gorilla/websocket"
)

func TestStealthRuntimeConfigAndJitter(t *testing.T) {
	c, err := NewClient(Config{
		ServerURL: "http://127.0.0.1:2026",
		Secret:    "sec",
		ClientID:  "stealth-cfg-test",
		Interval:  3 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	if d := c.nextReportDelay(); d != 3*time.Second {
		t.Fatalf("expected 3s normal delay, got %v", d)
	}

	c.applyRuntimeConfig(model.AgentRuntimeConfig{
		StealthReport:        true,
		StealthIntervalSec:   60,
		StealthConnThreshold: 120,
	})

	stealth, interval, threshold := c.currentPolicy()
	if !stealth || interval != 60*time.Second || threshold != 120 {
		t.Fatalf("unexpected policy after applyRuntimeConfig: stealth=%v interval=%v threshold=%d", stealth, interval, threshold)
	}

	// Drain policy notification channel
	select {
	case <-c.policyCh:
	default:
		t.Fatalf("expected policy change signal on policyCh")
	}

	// All jittered intervals must stay within +-15% of 60s ([51s, 69s])
	for i := 0; i < 30; i++ {
		d := c.nextReportDelay()
		if d < 51*time.Second || d > 69*time.Second {
			t.Fatalf("jittered delay %v out of [51s, 69s] range", d)
		}
	}

	// Keepalive delay in stealth mode must be within +-10% of 50s ([45s, 55s])
	kd := c.wsKeepaliveDelay()
	if kd < 45*time.Second || kd > 55*time.Second {
		t.Fatalf("stealth ws keepalive %v out of [45s, 55s]", kd)
	}
	if rt := c.wsReadTimeout(); rt != 180*time.Second {
		t.Fatalf("expected 180s ws read timeout in stealth mode, got %v", rt)
	}
}

func TestStealthHighConnSuppressionAndResume(t *testing.T) {
	fakeProc := t.TempDir()
	netDir := filepath.Join(fakeProc, "net")
	if err := os.MkdirAll(netDir, 0755); err != nil {
		t.Fatal(err)
	}
	writeFakeTCP := func(n int) {
		var sb strings.Builder
		sb.WriteString("  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n")
		for i := 0; i < n; i++ {
			sb.WriteString("   0: 0100007F:0050 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 100\n")
		}
		if err := os.WriteFile(filepath.Join(netDir, "tcp"), []byte(sb.String()), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(netDir, "tcp6"), []byte("header\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	var reportHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/agent/report" {
			http.NotFound(w, r)
			return
		}
		reportHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","agent_config":{"stealth_report":true,"stealth_interval_sec":90,"stealth_conn_threshold":20}}`))
	}))
	defer srv.Close()

	c, err := NewClient(Config{
		ServerURL:            srv.URL,
		Secret:               "sec",
		ClientID:             "stealth-suppression-test",
		StealthReport:        true,
		StealthIntervalSec:   60,
		StealthConnThreshold: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	c.collector.procRoot = fakeProc
	c.setDetectedIP("203.0.113.10", "")
	// Pre-populate geo cache to avoid external DNS/HTTP calls in offline unit test
	c.geo.ip = "203.0.113.10"
	c.geo.cache = "US"
	c.geo.fetchedAt = time.Now()

	// 1. Even if TCP count is above threshold before initial registration, initial registration still goes through once.
	writeFakeTCP(25)
	c.reportOnce(context.Background())
	if got := reportHits.Load(); got != 1 {
		t.Fatalf("expected 1 initial registration report, got %d", got)
	}
	// Server response updated interval to 90s
	if _, interval, _ := c.currentPolicy(); interval != 90*time.Second {
		t.Fatalf("expected server agent_config to update stealth interval to 90s, got %v", interval)
	}

	// 2. Subsequent heartbeats with 25 TCP conns (>= threshold 20) must be suppressed cleanly.
	c.reportOnce(context.Background())
	c.reportOnce(context.Background())
	if got := reportHits.Load(); got != 1 {
		t.Fatalf("expected reports to be suppressed at 25 TCP conns (>=20), got hits=%d", got)
	}

	// 3. Once connections drop below threshold (10 < 20), reporting resumes cleanly.
	writeFakeTCP(10)
	c.reportOnce(context.Background())
	if got := reportHits.Load(); got != 2 {
		t.Fatalf("expected report to resume when TCP conns dropped to 10 (<20), got hits=%d", got)
	}
}

func TestInTunnelPingPongMeasuresRTTWithoutExtraDial(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	var reportsReceived atomic.Int32
	lastLatency := atomic.Int64{}
	lastLatency.Store(-1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/agent/ws" {
			http.NotFound(w, r)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()

		for {
			msgType, data, err := conn.ReadMessage()
			if err != nil || msgType != websocket.BinaryMessage {
				return
			}
			ft, _, payload, ok := model.DecodeFrame(data)
			if !ok {
				continue
			}
			switch ft {
			case model.FramePing:
				time.Sleep(15 * time.Millisecond)
				_ = conn.WriteMessage(websocket.BinaryMessage, model.EncodeFrame(model.FramePong, 0, nil))
			case model.FrameReport:
				var rep model.AgentReport
				if json.Unmarshal(payload, &rep) == nil && rep.Stats != nil {
					lastLatency.Store(rep.Stats.PingLatencyMs)
					reportsReceived.Add(1)
				}
			}
		}
	}))
	defer srv.Close()

	c, err := NewClient(Config{
		ServerURL: srv.URL,
		Secret:    "sec",
		ClientID:  "tunnel-rtt-test",
		Interval:  5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	c.setDetectedIP("203.0.113.10", "")
	c.geo.ip = "203.0.113.10"
	c.geo.cache = "SG"
	c.geo.fetchedAt = time.Now()
	// Point targetAddr at a dead port to prove reportOnce uses in-tunnel RTT rather than dialing targetAddr.
	c.targetAddr = "127.0.0.1:1"

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go c.runControlLoop(ctx)

	select {
	case <-c.wsReadyCh:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for tunnel ready")
	}

	// Wait briefly for initial FramePing -> FramePong RTT calculation
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c.rttMu.RLock()
		ready := c.hasTunnelRTT
		c.rttMu.RUnlock()
		if ready {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	c.reportOnce(ctx)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && reportsReceived.Load() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if reportsReceived.Load() == 0 {
		t.Fatalf("expected FrameReport over single tunnel")
	}
	if got := lastLatency.Load(); got < 10 {
		t.Fatalf("expected in-tunnel RTT >= 10ms (and NOT -1 from dialing dead port), got %d", got)
	}
}

func TestQuickActiveConnStatsConntrackAndNormalProtection(t *testing.T) {
	fakeProc := t.TempDir()
	netDir := filepath.Join(fakeProc, "net")
	nfDir := filepath.Join(fakeProc, "sys", "net", "netfilter")
	if err := os.MkdirAll(netDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(nfDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(netDir, "tcp"), []byte("h\n1\n2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(netDir, "udp"), []byte("h\n1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nfDir, "nf_conntrack_count"), []byte("800\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nfDir, "nf_conntrack_max"), []byte("1000\n"), 0644); err != nil {
		t.Fatal(err)
	}

	c, err := NewClient(Config{
		ServerURL: "http://127.0.0.1:2026",
		Secret:    "sec",
		ClientID:  "conntrack-normal-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	c.collector.procRoot = fakeProc

	active, ctCount, ctMax := c.collector.QuickActiveConnStats()
	if active != 800 || ctCount != 800 || ctMax != 1000 {
		t.Fatalf("expected (800, 800, 1000), got (%d, %d, %d)", active, ctCount, ctMax)
	}
	// Even in normal mode, conntrack >= 70% blocks external IP probes
	if c.beginIPCheck() {
		t.Fatalf("expected normal mode beginIPCheck to be skipped at 80%% conntrack saturation")
	}

	// Lower conntrack below 70% -> normal mode resumes external IP probes
	if err := os.WriteFile(filepath.Join(nfDir, "nf_conntrack_count"), []byte("100\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if !c.beginIPCheck() {
		t.Fatalf("expected normal mode beginIPCheck to proceed at 10%% conntrack usage")
	}
	c.endIPCheck()

	// Stealth mode must ALWAYS suppress third-party IP checks even when connections are idle
	c.applyRuntimeConfig(model.AgentRuntimeConfig{StealthReport: true, StealthIntervalSec: 60, StealthConnThreshold: 300})
	if c.beginIPCheck() {
		t.Fatalf("stealth mode must never initiate external IP probe requests")
	}
}

func TestStealthNoTunnelAndHeaderAuth(t *testing.T) {
	var wsConns atomic.Int32
	var headerMu sync.Mutex
	var gotHeaderID, gotHeaderSecret, gotUA string
	var sendNoTunnel atomic.Bool
	sendNoTunnel.Store(true)

	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/agent/ws":
			headerMu.Lock()
			gotHeaderID = r.Header.Get("X-Agent-Client-ID")
			gotHeaderSecret = r.Header.Get("X-Agent-Secret")
			gotUA = r.Header.Get("User-Agent")
			headerMu.Unlock()
			wsConns.Add(1)
			if r.URL.RawQuery != "" {
				t.Errorf("expected WS URL to omit query secrets, got ?%s", r.URL.RawQuery)
			}
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					return
				}
			}
		case "/api/v1/agent/report":
			w.Header().Set("Content-Type", "application/json")
			if sendNoTunnel.Load() {
				_, _ = w.Write([]byte(`{"status":"ok","agent_config":{"stealth_report":true,"stealth_interval_sec":60,"stealth_conn_threshold":300,"stealth_no_tunnel":true}}`))
			} else {
				_, _ = w.Write([]byte(`{"status":"ok","agent_config":{"stealth_report":true,"stealth_interval_sec":60,"stealth_conn_threshold":300,"stealth_no_tunnel":false}}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := NewClient(Config{
		ServerURL:       srv.URL,
		Secret:          "top-secret",
		ClientID:        "no-tunnel-node",
		StealthReport:   true,
		StealthNoTunnel: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	c.setDetectedIP("203.0.113.10", "")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go c.runControlLoop(ctx)
	time.Sleep(120 * time.Millisecond)
	if wsConns.Load() != 0 {
		t.Fatalf("expected 0 WS dials under stealth_no_tunnel, got %d", wsConns.Load())
	}

	// HTTP report receives stealth_no_tunnel: false -> immediately enables WS tunnel using header auth
	sendNoTunnel.Store(false)
	c.reportOnce(ctx)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && wsConns.Load() == 0 {
		time.Sleep(15 * time.Millisecond)
	}
	if wsConns.Load() == 0 {
		t.Fatalf("expected WS tunnel to connect after server disabled stealth_no_tunnel")
	}
	headerMu.Lock()
	hID, hSecret, ua := gotHeaderID, gotHeaderSecret, gotUA
	headerMu.Unlock()
	if hID != "no-tunnel-node" || hSecret != "top-secret" {
		t.Fatalf("unexpected WS auth headers: id=%q secret=%q", hID, hSecret)
	}
	if strings.Contains(strings.ToLower(ua), "qy-agent") {
		t.Fatalf("WS User-Agent must be neutral, got %q", ua)
	}
}
