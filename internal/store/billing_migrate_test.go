package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"qy-xray/internal/model"
)

func TestBillingFieldsPersistenceAndMigration(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "qy-xray-billing-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "billing_test.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	repo := NewServerRepository(db)

	startAt := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	expiresAt := time.Date(2027, 5, 1, 0, 0, 0, 0, time.UTC)

	srv := &model.Server{
		Name:            "Bandwagon-HK",
		Host:            "45.67.89.10",
		SSHPort:         22,
		AuthType:        model.AuthTypePassword,
		SSHUser:         "root",
		NetworkType:     model.NetworkTypeIPv4Only,
		Provider:        "搬瓦工 BandwagonHost",
		ProviderURL:     "https://bandwagonhost.com",
		BillingPrice:    49.99,
		BillingCurrency: "USD",
		BillingCycle:    "annually",
		BillingStartAt:  &startAt,
		ExpiresAt:       &expiresAt,
		Status:          model.ServerStatusOnline,
	}

	if err := repo.Create(srv); err != nil {
		t.Fatalf("failed to create server with billing fields: %v", err)
	}

	fetched, err := repo.GetByID(srv.ID)
	if err != nil {
		t.Fatalf("failed to get server: %v", err)
	}
	if fetched == nil {
		t.Fatalf("fetched server is nil")
	}

	if fetched.Provider != "搬瓦工 BandwagonHost" {
		t.Errorf("expected provider '搬瓦工 BandwagonHost', got '%s'", fetched.Provider)
	}
	if fetched.ProviderURL != "https://bandwagonhost.com" {
		t.Errorf("expected provider_url 'https://bandwagonhost.com', got '%s'", fetched.ProviderURL)
	}
	if fetched.BillingPrice != 49.99 {
		t.Errorf("expected billing price 49.99, got %f", fetched.BillingPrice)
	}
	if fetched.BillingCurrency != "USD" {
		t.Errorf("expected billing currency 'USD', got '%s'", fetched.BillingCurrency)
	}
	if fetched.BillingCycle != "annually" {
		t.Errorf("expected billing cycle 'annually', got '%s'", fetched.BillingCycle)
	}
	if fetched.BillingStartAt == nil || !fetched.BillingStartAt.Equal(startAt) {
		t.Errorf("expected billing start at %v, got %v", startAt, fetched.BillingStartAt)
	}
	if fetched.ExpiresAt == nil || !fetched.ExpiresAt.Equal(expiresAt) {
		t.Errorf("expected expires at %v, got %v", expiresAt, fetched.ExpiresAt)
	}

	// Update billing fields
	newExp := time.Date(2028, 5, 1, 0, 0, 0, 0, time.UTC)
	fetched.BillingPrice = 59.99
	fetched.ExpiresAt = &newExp
	fetched.Provider = "RackNerd"
	fetched.ProviderURL = "https://racknerd.com"

	if err := repo.Update(fetched); err != nil {
		t.Fatalf("failed to update server: %v", err)
	}

	updated, err := repo.GetByID(srv.ID)
	if err != nil {
		t.Fatalf("failed to get updated server: %v", err)
	}
	if updated.Provider != "RackNerd" || updated.ProviderURL != "https://racknerd.com" || updated.BillingPrice != 59.99 || !updated.ExpiresAt.Equal(newExp) {
		t.Errorf("update verification failed: %+v", updated)
	}
}
