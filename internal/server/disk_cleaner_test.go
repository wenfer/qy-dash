package server

import (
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

func TestHandleServerCleanDiskValidation(t *testing.T) {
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

	// 1. Method Not Allowed
	req := httptest.NewRequest(http.MethodGet, "/api/v1/servers/test-id/clean-disk", nil)
	w := httptest.NewRecorder()
	srv.handleServerCleanDisk(w, req, "test-id")
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 Method Not Allowed, got %d", w.Code)
	}

	// 2. Server Not Found
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/non-existent/clean-disk", nil)
	w = httptest.NewRecorder()
	srv.handleServerCleanDisk(w, req, "non-existent")
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found, got %d", w.Code)
	}
}

func TestCheckAutoCleanDiskLogic(t *testing.T) {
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

	serverModel := &model.Server{
		ID:          "nat-test-1",
		Name:        "NAT-Node",
		NetworkType: model.NetworkTypeIPv4NAT,
	}

	// 1. Normal disk (e.g. 50%), should not trigger
	statsLow := &model.ProbeStats{
		DiskTotal:   2 * 1024 * 1024 * 1024,
		DiskPercent: 50.0,
	}
	srv.checkAutoCleanDisk(serverModel, statsLow)
	if _, ok := srv.lastAutoDiskClean.Load(serverModel.ID); ok {
		t.Fatalf("checkAutoCleanDisk should not trigger for 50%% usage")
	}

	// 2. NAT disk >= 75%, should record lastAutoDiskClean timestamp
	statsHigh := &model.ProbeStats{
		DiskTotal:   2 * 1024 * 1024 * 1024,
		DiskPercent: 78.5,
	}
	srv.checkAutoCleanDisk(serverModel, statsHigh)
	if _, ok := srv.lastAutoDiskClean.Load(serverModel.ID); !ok {
		t.Fatalf("checkAutoCleanDisk should trigger for NAT node with 78.5%% usage")
	}
}
