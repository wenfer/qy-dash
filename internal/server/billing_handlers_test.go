package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"qy-xray/internal/model"
)

func TestServerBillingHandlersAndAutoCalc(t *testing.T) {
	srv, serverRepo := setupAgentTestServer(t)
	handler := srv.Router()
	token := srv.GenerateAuthToken("admin", time.Hour)

	// 1. Pre-register a server
	node := &model.Server{
		ID:          "vps-billing-test-01",
		Name:        "Test-VPS-01",
		Host:        "1.1.1.1",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	if err := serverRepo.Create(node); err != nil {
		t.Fatalf("failed to create node: %v", err)
	}

	// 2. PUT with billing details and auto_calc_expires = true
	startAt := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	payload := map[string]any{
		"name":              "Test-VPS-Renamed",
		"provider":          "搬瓦工 BandwagonHost",
		"provider_url":      "https://bandwagonhost.com",
		"billing_price":     49.99,
		"billing_currency":  "USD",
		"billing_cycle":     "annually",
		"billing_start_at":  startAt.Format(time.RFC3339),
		"auto_calc_expires": true,
	}
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/servers/vps-billing-test-01", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}

	var updated model.Server
	if err := json.Unmarshal(w.Body.Bytes(), &updated); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if updated.Provider != "搬瓦工 BandwagonHost" {
		t.Errorf("expected provider '搬瓦工 BandwagonHost', got '%s'", updated.Provider)
	}
	if updated.ProviderURL != "https://bandwagonhost.com" {
		t.Errorf("expected provider_url 'https://bandwagonhost.com', got '%s'", updated.ProviderURL)
	}
	if updated.BillingPrice != 49.99 {
		t.Errorf("expected billing price 49.99, got %f", updated.BillingPrice)
	}
	if updated.BillingCycle != "annually" {
		t.Errorf("expected cycle annually, got '%s'", updated.BillingCycle)
	}
	if updated.ExpiresAt == nil {
		t.Fatalf("expected auto calculated expires_at to be non-nil")
	}

	// Annually from 2026-05-10 -> 2027-05-10
	expectedExp := time.Date(2027, 5, 10, 0, 0, 0, 0, time.UTC)
	if !updated.ExpiresAt.Equal(expectedExp) {
		t.Errorf("expected expires at %v, got %v", expectedExp, updated.ExpiresAt)
	}
}
