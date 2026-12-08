package notification

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

func setupTestManager(t *testing.T) (*Manager, *store.SettingsRepository, *store.ServerRepository) {
	tempDir := t.TempDir()
	db, err := store.InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	settingsRepo := store.NewSettingsRepository(db)
	serverRepo := store.NewServerRepository(db)
	crypto, err := config.NewCryptoService("test-secret-key-32-bytes-long!!", tempDir)
	if err != nil {
		t.Fatalf("NewCryptoService failed: %v", err)
	}

	mgr := NewManager(settingsRepo, serverRepo, crypto)
	return mgr, settingsRepo, serverRepo
}

func TestNotificationConfigSaveAndGet(t *testing.T) {
	mgr, _, _ := setupTestManager(t)

	// Default config when empty
	cfg, err := mgr.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig failed: %v", err)
	}
	if cfg.TelegramEnabled || cfg.WebhookEnabled {
		t.Errorf("expected default disabled, got %+v", cfg)
	}
	if !cfg.NotifyOnServerOffline || !cfg.NotifyOnServerOnline {
		t.Errorf("expected default event triggers true, got %+v", cfg)
	}

	// Save custom config
	newCfg := &model.NotificationConfig{
		TelegramEnabled:       true,
		TelegramBotToken:      "123456:ABC-DEF",
		TelegramChatID:        "987654321",
		TelegramAPIHost:       "https://api.telegram.org/",
		WebhookEnabled:        true,
		WebhookURL:            "https://example.com/webhook",
		WebhookSecret:         "my-secret-123",
		NotifyOnServerOffline: true,
		NotifyOnServerOnline:  false,
		NotifyOnServerExpiry:  true,
	}

	if err := mgr.SaveConfig(newCfg); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}

	// Verify normalization and reading back
	loaded, err := mgr.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig after save failed: %v", err)
	}

	if loaded.TelegramAPIHost != "https://api.telegram.org" {
		t.Errorf("expected trimmed host https://api.telegram.org, got %s", loaded.TelegramAPIHost)
	}
	if loaded.TelegramBotToken != "123456:ABC-DEF" {
		t.Errorf("expected token match, got %s", loaded.TelegramBotToken)
	}
	if loaded.WebhookSecret != "my-secret-123" {
		t.Errorf("expected secret match, got %s", loaded.WebhookSecret)
	}
	if loaded.NotifyOnServerOnline != false {
		t.Errorf("expected NotifyOnServerOnline false, got true")
	}
}

func TestNotificationWebhookDelivery(t *testing.T) {
	mgr, _, _ := setupTestManager(t)

	var receivedHeaders http.Header
	var receivedBody map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedHeaders = r.Header.Clone()
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &receivedBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok": true}`))
	}))
	defer server.Close()

	cfg := &model.NotificationConfig{
		WebhookEnabled: true,
		WebhookURL:     server.URL,
		WebhookSecret:  "custom-webhook-secret",
	}

	payload := model.NotificationPayload{
		Event:      model.EventServerOffline,
		Title:      "【测试告警】",
		Message:    "测试内容",
		ServerID:   "srv-1",
		ServerName: "Node-HK",
		ServerHost: "1.2.3.4",
		Timestamp:  time.Now().Unix(),
	}

	err := mgr.sendWebhook(context.Background(), cfg, payload)
	if err != nil {
		t.Fatalf("sendWebhook failed: %v", err)
	}

	if receivedHeaders.Get("X-Webhook-Secret") != "custom-webhook-secret" {
		t.Errorf("expected X-Webhook-Secret custom-webhook-secret, got %s", receivedHeaders.Get("X-Webhook-Secret"))
	}
	if receivedBody["event"] != "server_offline" {
		t.Errorf("expected event server_offline, got %v", receivedBody["event"])
	}
	if receivedBody["server_name"] != "Node-HK" {
		t.Errorf("expected server_name Node-HK, got %v", receivedBody["server_name"])
	}
}

func TestNotificationTelegramDelivery(t *testing.T) {
	mgr, _, _ := setupTestManager(t)

	var receivedPath string
	var receivedBody map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedPath = r.URL.Path
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &receivedBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok": true, "result": {"message_id": 100}}`))
	}))
	defer server.Close()

	cfg := &model.NotificationConfig{
		TelegramEnabled:  true,
		TelegramBotToken: "123456:TOKEN_XYZ",
		TelegramChatID:   "998877",
		TelegramAPIHost:  server.URL,
	}

	payload := model.NotificationPayload{
		Event:      model.EventServerOnline,
		Title:      "【上线恢复】",
		Message:    "主机已恢复",
		ServerID:   "srv-2",
		ServerName: "US-Node",
		ServerHost: "5.6.7.8",
		Timestamp:  time.Now().Unix(),
	}

	err := mgr.sendTelegram(context.Background(), cfg, payload)
	if err != nil {
		t.Fatalf("sendTelegram failed: %v", err)
	}

	if receivedPath != "/bot123456:TOKEN_XYZ/sendMessage" {
		t.Errorf("unexpected path: %s", receivedPath)
	}
	if receivedBody["chat_id"] != "998877" {
		t.Errorf("expected chat_id 998877, got %v", receivedBody["chat_id"])
	}
	if receivedBody["parse_mode"] != "HTML" {
		t.Errorf("expected parse_mode HTML, got %v", receivedBody["parse_mode"])
	}
}

func TestNotificationSendTest(t *testing.T) {
	mgr, _, _ := setupTestManager(t)

	tsWebhook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer tsWebhook.Close()

	tsTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer tsTG.Close()

	testReq := model.NotificationTestRequest{
		Channel: "all",
		Config: &model.NotificationConfig{
			TelegramEnabled:  true,
			TelegramBotToken: "test_bot_token",
			TelegramChatID:   "123456",
			TelegramAPIHost:  tsTG.URL,
			WebhookEnabled:   true,
			WebhookURL:       tsWebhook.URL,
		},
	}

	res, err := mgr.SendTest(context.Background(), testReq)
	if err != nil {
		t.Fatalf("SendTest failed: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected test success, got failure: %+v", res)
	}
	if !res.Telegram.Success || !res.Webhook.Success {
		t.Fatalf("expected both channels success, got: %+v", res)
	}
}

func TestServerStatusChangeCooldown(t *testing.T) {
	mgr, _, _ := setupTestManager(t)

	var hookCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hookCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	cfg := &model.NotificationConfig{
		WebhookEnabled:        true,
		WebhookURL:            server.URL,
		NotifyOnServerOffline: true,
		NotifyOnServerOnline:  true,
	}
	_ = mgr.SaveConfig(cfg)

	srv := &model.Server{
		ID:     "srv-flapping",
		Name:   "Flapping Server",
		Host:   "1.1.1.1",
		Status: model.ServerStatusOnline,
	}

	// 1. First offline alert
	mgr.OnServerStatusChange(srv, model.ServerStatusOnline, model.ServerStatusOffline)
	time.Sleep(50 * time.Millisecond)
	if calls := hookCalls.Load(); calls != 1 {
		t.Fatalf("expected 1 call, got %d", calls)
	}

	// 2. Immediate second offline trigger (within 60s cooldown) should be suppressed
	mgr.OnServerStatusChange(srv, model.ServerStatusOnline, model.ServerStatusOffline)
	time.Sleep(50 * time.Millisecond)
	if calls := hookCalls.Load(); calls != 1 {
		t.Fatalf("expected still 1 call due to cooldown, got %d", calls)
	}
}
