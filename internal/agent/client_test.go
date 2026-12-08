package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"qy-dash/internal/model"

	"github.com/gorilla/websocket"
)

func TestAgentRegistrationVsHeartbeatReporting(t *testing.T) {
	var reportsReceived []model.AgentReport
	var mu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/agent/report" {
			var rep model.AgentReport
			if err := json.NewDecoder(r.Body).Decode(&rep); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			mu.Lock()
			reportsReceived = append(reportsReceived, rep)
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		ServerURL: srv.URL,
		Secret:    "test-secret",
		NodeName:  "Test-Node-01",
		Version:   "2.2.40",
	})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}

	ctx := context.Background()

	// 1. First report: initial registration
	client.reportOnce(ctx)

	mu.Lock()
	if len(reportsReceived) != 1 {
		t.Fatalf("expected 1 report, got %d", len(reportsReceived))
	}
	r1 := reportsReceived[0]
	mu.Unlock()

	if r1.Name != "Test-Node-01" {
		t.Errorf("first report (registration) must include NodeName, got %q", r1.Name)
	}
	if r1.Stats == nil || r1.Stats.AgentVersion != "2.2.40" {
		t.Errorf("first report (registration) must include Stats.AgentVersion, got %v", r1.Stats)
	}
	if r1.Stats.HostName == "" {
		t.Errorf("first report (registration) should populate Stats.HostName for fallback")
	}

	// 2. Second report: periodic heartbeat
	client.reportOnce(ctx)

	mu.Lock()
	if len(reportsReceived) != 2 {
		t.Fatalf("expected 2 reports, got %d", len(reportsReceived))
	}
	r2 := reportsReceived[1]
	mu.Unlock()

	// Crucial assertion: heartbeat MUST NOT send Name!
	if r2.Name != "" {
		t.Errorf("second report (heartbeat) MUST NOT send Name, got %q", r2.Name)
	}
	// Version is unified inside Stats.AgentVersion, not duplicated on root
	if r2.Version != "" {
		t.Errorf("second report (heartbeat) should not duplicate root Version, got %q", r2.Version)
	}
	if r2.Stats == nil || r2.Stats.AgentVersion != "2.2.40" {
		t.Errorf("second report (heartbeat) must include Stats.AgentVersion for upgrade checking, got %v", r2.Stats)
	}
	// Heartbeat should not send Stats.HostName
	if r2.Stats != nil && r2.Stats.HostName != "" {
		t.Errorf("second report (heartbeat) MUST NOT send Stats.HostName, got %q", r2.Stats.HostName)
	}
}

func TestNewClientUsesExplicitClientID(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	client, err := NewClient(Config{
		ServerURL: "https://panel.example.com",
		Secret:    "sec",
		ClientID:  "92dcda0602a2ca29",
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	if client.clientID != "92dcda0602a2ca29" {
		t.Fatalf("expected explicit clientID 92dcda0602a2ca29, got %q", client.clientID)
	}
}

func TestAgentRemoteFetchBlocksSSRFAndRedactsURLError(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	frameCh := make(chan model.RemoteFetchResp, 4)
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			ft, _, payload, ok := model.DecodeFrame(msg)
			if !ok {
				continue
			}
			if ft == model.FrameFetchResp {
				var resp model.RemoteFetchResp
				if json.Unmarshal(payload, &resp) == nil {
					frameCh <- resp
				}
			}
		}
	}))
	defer wsSrv.Close()

	wsURL := "ws" + strings.TrimPrefix(wsSrv.URL, "http")
	wsConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws failed: %v", err)
	}
	defer wsConn.Close()

	client, err := NewClient(Config{
		ServerURL: wsSrv.URL,
		Secret:    "sec",
		ClientID:  "ssrf-test-agent",
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	client.wsConn = wsConn

	for _, targetURL := range []string{
		"http://127.0.0.1:8080/sub?token=supersecret123",
		"http://169.254.169.254/latest/meta-data/?secret=awskey",
	} {
		reqBytes, _ := json.Marshal(model.RemoteFetchReq{URL: targetURL, TimeoutSec: 3})
		client.handleRemoteFetch(101, reqBytes)

		select {
		case resp := <-frameCh:
			if resp.Error == "" {
				t.Fatalf("expected SSRF error for %s, got empty error", targetURL)
			}
			if strings.Contains(resp.Error, "supersecret123") || strings.Contains(resp.Error, "awskey") {
				t.Fatalf("remote fetch error leaked sensitive URL query: %s", resp.Error)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for FrameFetchResp for %s", targetURL)
		}
	}

	// Verify redactURLError strips userinfo/path/query from *url.Error
	uErr := &url.Error{
		Op:  "Get",
		URL: "https://user:pass@sub.example.com/api/v1/sub?token=leaky-tok",
		Err: errors.New("dial tcp timeout"),
	}
	redacted := redactURLError(uErr)
	if strings.Contains(redacted, "leaky-tok") || strings.Contains(redacted, "user:pass") {
		t.Fatalf("redactURLError leaked credentials: %s", redacted)
	}
	if !strings.Contains(redacted, "https://sub.example.com/...") {
		t.Fatalf("expected redacted scheme://host, got: %s", redacted)
	}
}
