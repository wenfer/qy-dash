package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qy-xray/internal/config"
	"qy-xray/internal/probe"
	"qy-xray/internal/store"
)

func TestHandleLocationShieldValidation(t *testing.T) {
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

	// 1. Server Not Found
	req := httptest.NewRequest(http.MethodGet, "/api/v1/servers/non-existent/location-shield", nil)
	w := httptest.NewRecorder()
	srv.handleLocationShield(w, req, "non-existent")
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found, got %d", w.Code)
	}

	// 2. Method Not Allowed
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/servers/non-existent/location-shield", nil)
	w = httptest.NewRecorder()
	srv.handleLocationShield(w, req, "non-existent")
	if w.Code != http.StatusNotFound { // should still check server first
		t.Fatalf("expected 404 Not Found, got %d", w.Code)
	}
}

func TestHandleSongzhongInjectValidation(t *testing.T) {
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
	req := httptest.NewRequest(http.MethodGet, "/api/v1/servers/test/songzhong-inject", nil)
	w := httptest.NewRecorder()
	srv.handleSongzhongInject(w, req, "test")
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 Method Not Allowed, got %d", w.Code)
	}

	// 2. Server Not Found (POST)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/non-existent/songzhong-inject", strings.NewReader(`{}`))
	w = httptest.NewRecorder()
	srv.handleSongzhongInject(w, req, "non-existent")
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found, got %d", w.Code)
	}
}
