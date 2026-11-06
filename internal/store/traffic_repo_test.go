package store

import (
	"path/filepath"
	"testing"

	"qy-dash/internal/model"
)

func TestTrafficRepository(t *testing.T) {
	tempDir := t.TempDir()
	db, err := InitDB(filepath.Join(tempDir, "traffic_test.db"))
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	repo := NewTrafficRepository(db)

	// 1. Single Delta Recording
	if err := repo.RecordDelta("srv-1", "2026-11-01", 100, 200); err != nil {
		t.Fatalf("RecordDelta failed: %v", err)
	}
	// Increment on same day
	if err := repo.RecordDelta("srv-1", "2026-11-01", 50, 100); err != nil {
		t.Fatalf("RecordDelta increment failed: %v", err)
	}

	// Another day in same month
	if err := repo.RecordDelta("srv-1", "2026-11-02", 300, 400); err != nil {
		t.Fatalf("RecordDelta failed: %v", err)
	}

	// Another server in same month
	if err := repo.RecordDelta("srv-2", "2026-11-02", 500, 600); err != nil {
		t.Fatalf("RecordDelta failed: %v", err)
	}

	// Day in a different month
	if err := repo.RecordDelta("srv-1", "2026-10-31", 1000, 2000); err != nil {
		t.Fatalf("RecordDelta failed: %v", err)
	}

	// 2. Query Single Day Traffic
	dSent, dRecv, err := repo.GetDayTraffic("2026-11-01")
	if err != nil {
		t.Fatalf("GetDayTraffic failed: %v", err)
	}
	if dSent != 150 || dRecv != 300 {
		t.Errorf("GetDayTraffic(2026-11-01) got sent=%d, recv=%d, want 150, 300", dSent, dRecv)
	}

	// 3. Query Server Month Traffic
	srvSent, srvRecv, err := repo.GetServerMonthTraffic("srv-1", "2026-11")
	if err != nil {
		t.Fatalf("GetServerMonthTraffic failed: %v", err)
	}
	// srv-1 Nov: (100+50+300) = 450 sent, (200+100+400) = 700 recv
	if srvSent != 450 || srvRecv != 700 {
		t.Errorf("GetServerMonthTraffic(srv-1, 2026-11) got sent=%d, recv=%d, want 450, 700", srvSent, srvRecv)
	}

	// 4. Query Total Cluster Month Traffic
	mSent, mRecv, err := repo.GetMonthTraffic("2026-11")
	if err != nil {
		t.Fatalf("GetMonthTraffic failed: %v", err)
	}
	// Total Nov: srv-1 (450/700) + srv-2 (500/600) = 950 sent, 1300 recv
	if mSent != 950 || mRecv != 1300 {
		t.Errorf("GetMonthTraffic(2026-11) got sent=%d, recv=%d, want 950, 1300", mSent, mRecv)
	}

	// 5. Batch Record Deltas
	batch := []*model.DailyTrafficDelta{
		{ServerID: "srv-2", Date: "2026-11-03", Sent: 100, Recv: 150},
		{ServerID: "srv-3", Date: "2026-11-03", Sent: 200, Recv: 250},
	}
	if err := repo.RecordDeltas(batch); err != nil {
		t.Fatalf("RecordDeltas failed: %v", err)
	}

	mSent, mRecv, err = repo.GetMonthTraffic("2026-11")
	if err != nil {
		t.Fatalf("GetMonthTraffic after batch failed: %v", err)
	}
	if mSent != 1250 || mRecv != 1700 {
		t.Errorf("GetMonthTraffic after batch got sent=%d, recv=%d, want 1250, 1700", mSent, mRecv)
	}
}
