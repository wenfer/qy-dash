package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"qy-xray/internal/model"
)

func TestGFWFieldsPersistenceAndMigration(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "qy-xray-gfw-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "gfw_test.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	repo := NewServerRepository(db)

	checkTime := time.Date(2026, 10, 30, 18, 0, 0, 0, time.UTC)
	srv := &model.Server{
		Name:         "US-Test-01",
		Host:         "198.51.100.1",
		SSHPort:      22,
		AuthType:     model.AuthTypePassword,
		SSHUser:      "root",
		NetworkType:  model.NetworkTypeDualStack,
		DetectedIPv4: "198.51.100.1",
		DetectedIPv6: "2001:db8::1",
		GFWStatusV4:  model.GFWStatusBlocked,
		GFWStatusV6:  model.GFWStatusNormal,
		GFWCheckedAt: &checkTime,
		Status:       model.ServerStatusOnline,
	}

	if err := repo.Create(srv); err != nil {
		t.Fatalf("failed to create server with gfw fields: %v", err)
	}

	loaded, err := repo.GetByID(srv.ID)
	if err != nil {
		t.Fatalf("failed to get server: %v", err)
	}
	if loaded == nil {
		t.Fatalf("server not found")
	}

	if loaded.GFWStatusV4 != model.GFWStatusBlocked {
		t.Errorf("expected GFWStatusV4 to be %v, got %v", model.GFWStatusBlocked, loaded.GFWStatusV4)
	}
	if loaded.GFWStatusV6 != model.GFWStatusNormal {
		t.Errorf("expected GFWStatusV6 to be %v, got %v", model.GFWStatusNormal, loaded.GFWStatusV6)
	}
	if loaded.GFWCheckedAt == nil || !loaded.GFWCheckedAt.Equal(checkTime) {
		t.Errorf("expected GFWCheckedAt %v, got %v", checkTime, loaded.GFWCheckedAt)
	}

	// Test UpdateGFWStatus
	newTime := time.Date(2026, 10, 30, 19, 0, 0, 0, time.UTC)
	if err := repo.UpdateGFWStatus(srv.ID, model.GFWStatusNormal, model.GFWStatusBlocked, newTime); err != nil {
		t.Fatalf("failed to update gfw status: %v", err)
	}

	updated, err := repo.GetByID(srv.ID)
	if err != nil {
		t.Fatalf("failed to reload server: %v", err)
	}
	if updated.GFWStatusV4 != model.GFWStatusNormal {
		t.Errorf("expected updated GFWStatusV4 to be %v, got %v", model.GFWStatusNormal, updated.GFWStatusV4)
	}
	if updated.GFWStatusV6 != model.GFWStatusBlocked {
		t.Errorf("expected updated GFWStatusV6 to be %v, got %v", model.GFWStatusBlocked, updated.GFWStatusV6)
	}
	if updated.GFWCheckedAt == nil || !updated.GFWCheckedAt.Equal(newTime) {
		t.Errorf("expected updated GFWCheckedAt %v, got %v", newTime, updated.GFWCheckedAt)
	}
}
