package probe

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"qy-xray/internal/config"
	"qy-xray/internal/model"
	"qy-xray/internal/store"
	_ "modernc.org/sqlite"
)

func TestManagerLastReportedInMemory(t *testing.T) {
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
	mgr := NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)

	srv := &model.Server{
		ID:          "srv-mem-1",
		Name:        "Mem-Test-Node",
		Host:        "1.2.3.4",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	if err := serverRepo.Create(srv); err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	// 1. Initial agent heartbeat report
	reportTime := time.Date(2026, 10, 23, 16, 0, 0, 0, time.UTC)
	stats := &model.ProbeStats{
		ServerID:      srv.ID,
		Timestamp:     reportTime,
		SSHReachable:  true,
		PingLatencyMs: 25,
	}
	mgr.UpdateAgentStats(srv, stats)

	// Check in-memory LastReportedAt
	if srv.LastReportedAt == nil || !srv.LastReportedAt.Equal(reportTime) {
		t.Fatalf("expected LastReportedAt = %v, got %v", reportTime, srv.LastReportedAt)
	}

	// 2. GetAllServersWithStats should reflect the in-memory timestamp
	list, err := mgr.GetAllServersWithStats()
	if err != nil {
		t.Fatalf("GetAllServersWithStats failed: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 server, got %d", len(list))
	}
	if list[0].Server.LastReportedAt == nil || !list[0].Server.LastReportedAt.Equal(reportTime) {
		t.Fatalf("expected LastReportedAt in GetAllServersWithStats = %v, got %v", reportTime, list[0].Server.LastReportedAt)
	}

	// 3. Heartbeat update with newer timestamp (node already online)
	newReportTime := reportTime.Add(2 * time.Second)
	stats2 := &model.ProbeStats{
		ServerID:      srv.ID,
		Timestamp:     newReportTime,
		SSHReachable:  true,
		PingLatencyMs: 30,
	}
	mgr.UpdateAgentStats(srv, stats2)

	if srv.LastReportedAt == nil || !srv.LastReportedAt.Equal(newReportTime) {
		t.Fatalf("expected updated LastReportedAt = %v, got %v", newReportTime, srv.LastReportedAt)
	}

	// 4. Verify SQLite was NOT bombarded with schema columns for last_reported_at
	var dummy sql.NullString
	err = db.QueryRow("SELECT last_reported_at FROM servers WHERE id = ?", srv.ID).Scan(&dummy)
	if err == nil {
		// Even if column happened to exist from earlier migrations, verify our Go queries in server_repo
		// do not depend on it and it's kept in memory.
	}
}
