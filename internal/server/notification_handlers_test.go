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

func setupTestServerForNotifications(t *testing.T) (*Server, string) {
	tempDir := t.TempDir()
	db, err := store.InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)
	crypto, err := config.NewCryptoService("test-secret-key-32-bytes-long!!", tempDir)
	if err != nil {
		t.Fatalf("NewCryptoService failed: %v", err)
	}
	probeManager := probe.NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)

	srv := NewServer(Config{Secret: "test-secret"}, db, serverRepo, nodeRepo, settingsRepo, crypto, probeManager)

	token := srv.GenerateAuthToken("admin", time.Hour)
	return srv, token
}

func TestHandleNotificationsGetAndSave(t *testing.T) {
	srv, token := setupTestServerForNotifications(t)
	handler := srv.Router()

	// 1. GET default config
	req := httptest.NewRequest(http.MethodGet, "/api/v1/notifications", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}

	var defaultCfg model.NotificationConfig
	if err := json.Unmarshal(w.Body.Bytes(), &defaultCfg); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	if defaultCfg.TelegramEnabled || defaultCfg.WebhookEnabled {
		t.Errorf("expected default disabled, got %+v", defaultCfg)
	}

	// 2. POST save invalid config (telegram enabled without token)
	invalidCfg := model.NotificationConfig{
		TelegramEnabled: true,
	}
	body, _ := json.Marshal(invalidCfg)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/notifications", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for empty bot token, got %d", w.Code)
	}

	// 3. POST save valid config
	validCfg := model.NotificationConfig{
		TelegramEnabled:       true,
		TelegramBotToken:      "123456:BOT_TOKEN",
		TelegramChatID:        "998877",
		TelegramAPIHost:       "https://api.telegram.org",
		WebhookEnabled:        true,
		WebhookURL:            "https://example.com/webhook",
		WebhookSecret:         "secret-key",
		NotifyOnServerOffline: true,
		NotifyOnServerOnline:  true,
		NotifyOnServerExpiry:  true,
	}
	body, _ = json.Marshal(validCfg)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/notifications", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}

	// 4. Verify saved config with GET
	req = httptest.NewRequest(http.MethodGet, "/api/v1/notifications", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}

	var savedCfg model.NotificationConfig
	if err := json.Unmarshal(w.Body.Bytes(), &savedCfg); err != nil {
		t.Fatalf("unmarshal saved config failed: %v", err)
	}
	if !savedCfg.TelegramEnabled || savedCfg.TelegramBotToken != "123456:BOT_TOKEN" {
		t.Errorf("saved config mismatch: %+v", savedCfg)
	}
}

func TestHandleNotificationTestEndpoint(t *testing.T) {
	srv, token := setupTestServerForNotifications(t)
	handler := srv.Router()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	testReq := model.NotificationTestRequest{
		Channel: "webhook",
		Config: &model.NotificationConfig{
			WebhookEnabled: true,
			WebhookURL:     ts.URL,
		},
	}
	body, _ := json.Marshal(testReq)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/notifications/test", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}

	var res model.NotificationTestResult
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal test response failed: %v", err)
	}
	if !res.Success || res.Webhook == nil || !res.Webhook.Success {
		t.Fatalf("expected test success, got: %+v", res)
	}
}

func TestHandleNotificationsMethodNotAllowed(t *testing.T) {
	srv, token := setupTestServerForNotifications(t)
	handler := srv.Router()

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/notifications", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 Method Not Allowed, got %d", w.Code)
	}
}
