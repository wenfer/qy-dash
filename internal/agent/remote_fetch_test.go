package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/model"

	"github.com/gorilla/websocket"
)

func TestAgentRemoteFetch(t *testing.T) {
	// 1. Mock upstream subscription server
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == "etag-123" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", "etag-456")
		w.Header().Set("subscription-userinfo", "upload=1024; download=2048; total=10485760; expire=1700000000")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("proxies:\n  - name: test\n    type: ss\n    server: 1.1.1.1\n    port: 8388\n"))
	}))
	defer upstream.Close()

	// 2. Mock panel WebSocket server
	upgrader := websocket.Upgrader{}
	frameChan := make(chan []byte, 10)
	var wsConn *websocket.Conn

	panelServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/agent/ws") {
			c, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			wsConn = c
			for {
				msgType, data, err := c.ReadMessage()
				if err != nil {
					return
				}
				if msgType == websocket.BinaryMessage {
					frameChan <- data
				}
			}
		}
		if r.URL.Path == "/api/v1/agent/report" {
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
			return
		}
		http.NotFound(w, r)
	}))
	defer panelServer.Close()

	client, err := NewClient(Config{
		ServerURL: panelServer.URL,
		Secret:    "test-secret",
		NodeName:  "Test-Node-01",
		Version:   "2.2.40",
	})
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}

	wsURL := "ws" + strings.TrimPrefix(panelServer.URL, "http") + "/api/v1/agent/ws"
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	cConn, _, err := dialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("failed to dial ws: %v", err)
	}
	defer cConn.Close()

	client.wsConn = cConn

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_ = client.handleTunnelFrames(ctx, cConn)
	}()

	// 3. Send FrameFetchReq from panel to agent
	reqPayload, _ := json.Marshal(model.RemoteFetchReq{
		URL:        upstream.URL,
		TimeoutSec: 5,
	})
	sendFrame := model.EncodeFrame(model.FrameFetchReq, 101, reqPayload)
	if err := wsConn.WriteMessage(websocket.BinaryMessage, sendFrame); err != nil {
		t.Fatalf("failed to send FrameFetchReq: %v", err)
	}

	// 4. Read response from frameChan
	select {
	case frame := <-frameChan:
		fType, sid, payload, ok := model.DecodeFrame(frame)
		if !ok || fType != model.FrameFetchResp || sid != 101 {
			t.Fatalf("unexpected frame: type=%x, sid=%d, ok=%v", fType, sid, ok)
		}
		var resp model.RemoteFetchResp
		if err := json.Unmarshal(payload, &resp); err != nil {
			t.Fatalf("failed to unmarshal resp: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected status 200, got %d, err: %s", resp.StatusCode, resp.Error)
		}
		if !strings.Contains(resp.Body, "proxies:") {
			t.Fatalf("expected body to contain 'proxies:', got %s", resp.Body)
		}
		if resp.Headers["Etag"] != "etag-456" && resp.Headers["ETag"] != "etag-456" {
			t.Fatalf("expected ETag header, got %v", resp.Headers)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for FrameFetchResp")
	}
}
