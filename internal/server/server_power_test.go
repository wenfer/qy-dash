package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/probe"
	"qy-dash/internal/store"
)

func TestHandleServerPowerValidation(t *testing.T) {
	tmpDir := t.TempDir()
	db, err := store.InitDB(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	crypto, err := config.NewCryptoService("test-secret-32-chars-long-123456", tmpDir)
	if err != nil {
		t.Fatalf("NewCryptoService failed: %v", err)
	}

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)
	probeManager := probe.NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)

	srv := NewServer(Config{Secret: "test-secret"}, db, serverRepo, nodeRepo, settingsRepo, crypto, probeManager)

	// 1. Method Not Allowed (GET)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/servers/test-id/power", nil)
	w := httptest.NewRecorder()
	srv.handleServerPower(w, req, "test-id")
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 Method Not Allowed, got %d", w.Code)
	}

	// 2. Bad Request (Invalid JSON)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/test-id/power", bytes.NewBufferString("invalid json"))
	w = httptest.NewRecorder()
	srv.handleServerPower(w, req, "test-id")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request, got %d", w.Code)
	}

	// 3. Bad Request (Unsupported action)
	body, _ := json.Marshal(map[string]string{"action": "sleep"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/test-id/power", bytes.NewBuffer(body))
	w = httptest.NewRecorder()
	srv.handleServerPower(w, req, "test-id")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for unsupported action, got %d", w.Code)
	}

	// 4. Server Not Found
	body, _ = json.Marshal(map[string]string{"action": "reboot"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/non-existent/power", bytes.NewBuffer(body))
	w = httptest.NewRecorder()
	srv.handleServerPower(w, req, "non-existent")
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found, got %d", w.Code)
	}

	// 5. Server offline without SSH
	serverItem := &model.Server{
		ID:   "srv-test-1",
		Name: "Test VPS",
		Host: "192.0.2.1",
	}
	if err := serverRepo.Create(serverItem); err != nil {
		t.Fatalf("Create server failed: %v", err)
	}

	body, _ = json.Marshal(map[string]string{"action": "reboot"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/srv-test-1/power", bytes.NewBuffer(body))
	w = httptest.NewRecorder()
	srv.handleServerPower(w, req, "srv-test-1")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request when offline with no SSH, got %d", w.Code)
	}
}

func TestHandleServerPowerRouteDispatch(t *testing.T) {
	tmpDir := t.TempDir()
	db, err := store.InitDB(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	crypto, err := config.NewCryptoService("test-secret-32-chars-long-123456", tmpDir)
	if err != nil {
		t.Fatalf("NewCryptoService failed: %v", err)
	}

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)
	probeManager := probe.NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)

	srv := NewServer(Config{Secret: "test-secret"}, db, serverRepo, nodeRepo, settingsRepo, crypto, probeManager)

	// Route dispatch test: /api/v1/servers/:id/power
	body, _ := json.Marshal(map[string]string{"action": "reboot"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/servers/non-existent/power", bytes.NewBuffer(body))
	w := httptest.NewRecorder()

	srv.handleServerByID(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected dispatch to handleServerPower returning 404, got %d", w.Code)
	}
}
