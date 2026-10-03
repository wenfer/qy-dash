package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"qy-xray/internal/config"
	"qy-xray/internal/model"
	"qy-xray/internal/probe"
	"qy-xray/internal/store"
)

func setupTestServer(t *testing.T) (*Server, func()) {
	tempDir, err := os.MkdirTemp("", "qy-server-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	dbPath := filepath.Join(tempDir, "test.db")
	db, err := store.InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}

	crypto, err := config.NewCryptoService("test-secret-key-123")
	if err != nil {
		t.Fatalf("failed to create crypto: %v", err)
	}

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)

	probeMgr := probe.NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)

	srv := NewServer(
		Config{ListenAddr: ":2026"},
		serverRepo,
		nodeRepo,
		settingsRepo,
		crypto,
		probeMgr,
	)

	cleanup := func() {
		db.Close()
		os.RemoveAll(tempDir)
	}

	return srv, cleanup
}

func TestServerRESTEndpoints(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	handler := srv.Router()

	// 1. Test GET / (Embedded Web UI)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for Web UI, got %d", w.Code)
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("QY-XRAY")) {
		t.Fatalf("expected page to contain QY-XRAY title")
	}

	// 2. Test GET /api/v1/overview
	req = httptest.NewRequest(http.MethodGet, "/api/v1/overview", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for /api/v1/overview, got %d", w.Code)
	}

	var ov model.GlobalOverview
	if err := json.Unmarshal(w.Body.Bytes(), &ov); err != nil {
		t.Fatalf("invalid json from overview: %v", err)
	}
	if ov.TotalServers != 0 {
		t.Fatalf("expected 0 servers initially, got %d", ov.TotalServers)
	}

	// 3. Test POST /api/v1/servers (Create IPv4 NAT Server)
	createPayload := map[string]any{
		"name":           "JP-NAT-Test",
		"host":           "103.1.2.3",
		"ssh_port":       22,
		"ssh_user":       "root",
		"auth_type":      "password",
		"credential":     "P@ssw0rd123!",
		"network_type":   "ipv4_nat",
		"nat_port_range": "10000-10020",
	}
	bodyBytes, _ := json.Marshal(createPayload)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", w.Code, w.Body.String())
	}

	var createdServer model.Server
	if err := json.Unmarshal(w.Body.Bytes(), &createdServer); err != nil {
		t.Fatalf("failed to parse created server: %v", err)
	}
	if createdServer.ID == "" || createdServer.Name != "JP-NAT-Test" {
		t.Fatalf("unexpected server data: %+v", createdServer)
	}

	// 4. Test GET /api/v1/servers
	req = httptest.NewRequest(http.MethodGet, "/api/v1/servers", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for GET /api/v1/servers, got %d", w.Code)
	}

	var list []*model.ServerWithStats
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatalf("failed to parse server list: %v", err)
	}
	if len(list) != 1 || list[0].Server.Name != "JP-NAT-Test" {
		t.Fatalf("expected 1 server, got %d", len(list))
	}

	// 5. Test DELETE /api/v1/servers/:id
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/servers/"+createdServer.ID, nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for DELETE, got %d: %s", w.Code, w.Body.String())
	}

	// Verify server was removed
	req = httptest.NewRequest(http.MethodGet, "/api/v1/servers", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	var emptyList []*model.ServerWithStats
	_ = json.Unmarshal(w.Body.Bytes(), &emptyList)
	if len(emptyList) != 0 {
		t.Fatalf("expected 0 servers after delete, got %d", len(emptyList))
	}
}

func TestProbeManagerOverview(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv.probeManager.Start(ctx)
	defer srv.probeManager.Stop()

	ov, err := srv.probeManager.GetGlobalOverview()
	if err != nil {
		t.Fatalf("unexpected error getting overview: %v", err)
	}
	if ov == nil {
		t.Fatalf("overview should not be nil")
	}
}
