package store

import (
	"testing"
	"time"

	"qy-dash/internal/model"
)

func TestMetricsHistoryRepo(t *testing.T) {
	db, err := InitDB(":memory:")
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	srvRepo := NewServerRepository(db)
	srv := &model.Server{
		ID:            "srv-metrics-1",
		Name:          "TestNode",
		Host:          "1.2.3.4",
		AuthType:      model.AuthTypeAgent,
		NetworkType:   model.NetworkTypeIPv4Only,
		PublicVisible: true,
	}
	if err := srvRepo.Create(srv); err != nil {
		t.Fatalf("Create server failed: %v", err)
	}

	mRepo := NewMetricsRepository(db)
	now := time.Now().Truncate(time.Minute)
	samples := []*model.MetricSample{
		{
			ServerID:         srv.ID,
			Timestamp:        now.Add(-20 * time.Minute).Unix(),
			CPUPercent:       25.0,
			MemPercent:       40.0,
			DiskPercent:      50.0,
			Load1:            0.5,
			NetUploadSpeed:   1000,
			NetDownloadSpeed: 2000,
			TCPConnCount:     12,
			PingLatencyMs:    30,
		},
		{
			ServerID:         srv.ID,
			Timestamp:        now.Add(-10 * time.Minute).Unix(),
			CPUPercent:       55.0,
			MemPercent:       60.0,
			DiskPercent:      50.0,
			Load1:            1.5,
			NetUploadSpeed:   3000,
			NetDownloadSpeed: 4000,
			TCPConnCount:     24,
			PingLatencyMs:    50,
		},
	}
	if err := mRepo.InsertBatch(samples); err != nil {
		t.Fatalf("InsertBatch failed: %v", err)
	}

	got1h, err := mRepo.QueryHistory(srv.ID, "1h", now)
	if err != nil {
		t.Fatalf("QueryHistory(1h) failed: %v", err)
	}
	if len(got1h) != 2 {
		t.Fatalf("expected 2 samples for 1h, got %d", len(got1h))
	}

	got24h, err := mRepo.QueryHistory(srv.ID, "24h", now)
	if err != nil {
		t.Fatalf("QueryHistory(24h) failed: %v", err)
	}
	if len(got24h) == 0 {
		t.Fatalf("expected downsampled points for 24h, got 0")
	}

	if err := mRepo.PruneOlderThan(now.Add(-15 * time.Minute).Unix()); err != nil {
		t.Fatalf("PruneOlderThan failed: %v", err)
	}
	afterPrune, err := mRepo.QueryHistory(srv.ID, "1h", now)
	if err != nil {
		t.Fatalf("QueryHistory after prune failed: %v", err)
	}
	if len(afterPrune) != 1 {
		t.Fatalf("expected 1 sample after prune, got %d", len(afterPrune))
	}
}

func TestPingRepoAndTrafficQuota(t *testing.T) {
	db, err := InitDB(":memory:")
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	srvRepo := NewServerRepository(db)
	srv := &model.Server{
		ID:                "srv-ping-1",
		Name:              "HK-1",
		Host:              "2.2.2.2",
		AuthType:          model.AuthTypeAgent,
		NetworkType:       model.NetworkTypeIPv4Only,
		TrafficLimitBytes: 1024 * 1024 * 1024,
		TrafficResetDay:   15,
		TrafficCalcMode:   "out",
		PublicVisible:     false,
	}
	if err := srvRepo.Create(srv); err != nil {
		t.Fatalf("Create server failed: %v", err)
	}

	loaded, err := srvRepo.GetByID(srv.ID)
	if err != nil || loaded == nil {
		t.Fatalf("GetByID failed: %v", err)
	}
	if loaded.TrafficLimitBytes != srv.TrafficLimitBytes || loaded.TrafficResetDay != 15 || loaded.TrafficCalcMode != "out" || loaded.PublicVisible {
		t.Fatalf("unexpected persisted server quota/public fields: %+v", loaded)
	}

	pRepo := NewPingRepository(db)
	task := &model.PingTask{
		Name:        "Cloudflare",
		Type:        model.PingTaskTCP,
		Target:      "1.1.1.1:443",
		IntervalSec: 60,
		TimeoutMs:   3000,
		Enabled:     true,
	}
	if err := pRepo.CreateTask(task); err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}

	now := time.Now()
	records := []model.PingRecord{
		{TaskID: task.ID, ServerID: srv.ID, Timestamp: now.Add(-2 * time.Minute).Unix(), LatencyMs: 10, Success: true},
		{TaskID: task.ID, ServerID: srv.ID, Timestamp: now.Add(-1 * time.Minute).Unix(), LatencyMs: 30, Success: true},
		{TaskID: task.ID, ServerID: srv.ID, Timestamp: now.Unix(), LatencyMs: -1, Success: false},
	}
	if err := pRepo.InsertRecords(records); err != nil {
		t.Fatalf("InsertRecords failed: %v", err)
	}

	sum, err := pRepo.QueryRecords(task, srv.ID, "1h", now)
	if err != nil {
		t.Fatalf("QueryRecords failed: %v", err)
	}
	if sum.TotalCount != 3 || sum.FailCount != 1 {
		t.Fatalf("expected 3 total / 1 fail, got %d / %d", sum.TotalCount, sum.FailCount)
	}
	if sum.AvgLatencyMs < 19.9 || sum.AvgLatencyMs > 20.1 {
		t.Fatalf("expected avg latency 20.0ms, got %v", sum.AvgLatencyMs)
	}
	if sum.LossRate < 33.0 || sum.LossRate > 34.0 {
		t.Fatalf("expected ~33.3%% loss rate, got %v", sum.LossRate)
	}

	// Test TrafficBetween & CycleWindow
	tRepo := NewTrafficRepository(db)
	_ = tRepo.RecordDelta(srv.ID, "2026-11-16", 500, 1000)
	_ = tRepo.RecordDelta(srv.ID, "2026-11-20", 300, 400)
	_ = tRepo.RecordDelta(srv.ID, "2026-11-10", 9999, 9999) // before Nov 15 cycle

	refTime := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	start, end, _ := model.TrafficCycleWindow(15, refTime)
	if start != "2026-11-15" || end != "2026-12-14" {
		t.Fatalf("unexpected cycle window: %s ~ %s", start, end)
	}
	sent, recv, err := tRepo.GetServerTrafficBetween(srv.ID, start, end)
	if err != nil {
		t.Fatalf("GetServerTrafficBetween failed: %v", err)
	}
	if sent != 800 || recv != 1400 {
		t.Fatalf("expected 800/1400 in cycle, got %d/%d", sent, recv)
	}
	if eff := model.ComputeEffectiveTraffic(sent, recv, "out"); eff != 800 {
		t.Fatalf("expected out=800, got %d", eff)
	}
	if eff := model.ComputeEffectiveTraffic(sent, recv, "max"); eff != 1400 {
		t.Fatalf("expected max=1400, got %d", eff)
	}
	if eff := model.ComputeEffectiveTraffic(sent, recv, "both"); eff != 2200 {
		t.Fatalf("expected both=2200, got %d", eff)
	}
}
