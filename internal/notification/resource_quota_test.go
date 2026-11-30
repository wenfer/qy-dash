package notification

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

func TestEvaluateServerStatsResourceAndQuotaAlerts(t *testing.T) {
	db, err := store.InitDB(":memory:")
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	crypto, err := config.NewCryptoService("notif-secret-32-bytes-long!!!!!", t.TempDir())
	if err != nil {
		t.Fatalf("NewCryptoService failed: %v", err)
	}

	var mu sync.Mutex
	var events []string
	wh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		mu.Lock()
		if ev, ok := p["event"].(string); ok {
			events = append(events, ev)
		}
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer wh.Close()

	settingsRepo := store.NewSettingsRepository(db)
	serverRepo := store.NewServerRepository(db)
	mgr := NewManager(settingsRepo, serverRepo, crypto)

	cfg := model.DefaultNotificationConfig()
	cfg.WebhookEnabled = true
	cfg.WebhookURL = wh.URL
	cfg.NotifyOnResourceAlert = true
	cfg.CPUAlertThreshold = 85
	cfg.ResourceAlertDurationSec = 1
	cfg.ResourceAlertCooldownMin = 10
	cfg.NotifyOnTrafficQuota = true
	cfg.TrafficQuotaThresholdPct = 80
	if err := mgr.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}

	srv := &model.Server{
		ID:                "srv-alert-1",
		Name:              "AlertNode",
		Host:              "10.0.0.1",
		TrafficLimitBytes: 1000,
		TrafficCalcMode:   "both",
	}

	// First breach starts timer
	mgr.EvaluateServerStats(srv, &model.ProbeStats{
		CPUPercent:       92,
		TrafficUsedBytes: 850, // triggers warning (>= 80%)
	})
	time.Sleep(1100 * time.Millisecond)

	// Sustained breach fires resource alert (and quota warning already sent once for cycle)
	mgr.EvaluateServerStats(srv, &model.ProbeStats{
		CPUPercent:       93,
		TrafficUsedBytes: 860,
	})
	time.Sleep(200 * time.Millisecond)

	// Drop below hysteresis (85 - 5 = 80) -> fires resource_recover
	mgr.EvaluateServerStats(srv, &model.ProbeStats{
		CPUPercent:       50,
		TrafficUsedBytes: 860,
	})
	time.Sleep(200 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()

	hasEvent := func(target string) bool {
		for _, e := range events {
			if e == target {
				return true
			}
		}
		return false
	}

	if !hasEvent(string(model.EventTrafficQuota)) {
		t.Fatalf("expected traffic_quota event, got %v", events)
	}
	if !hasEvent(string(model.EventResourceAlert)) {
		t.Fatalf("expected resource_alert event, got %v", events)
	}
	if !hasEvent(string(model.EventResourceRecover)) {
		t.Fatalf("expected resource_recover event, got %v", events)
	}
}
