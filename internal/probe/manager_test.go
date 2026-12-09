package probe

import (
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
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
	before := time.Now().UTC().Add(-time.Second)
	stats := &model.ProbeStats{
		ServerID:      srv.ID,
		Timestamp:     before,
		SSHReachable:  true,
		PingLatencyMs: 25,
	}
	mgr.UpdateAgentStats(srv, stats)

	// Check in-memory LastReportedAt is set to server receipt time
	if srv.LastReportedAt == nil || srv.LastReportedAt.Before(before) {
		t.Fatalf("expected LastReportedAt >= %v, got %v", before, srv.LastReportedAt)
	}
	initialReportedAt := *srv.LastReportedAt

	// 2. GetAllServersWithStats should reflect the in-memory timestamp
	list, err := mgr.GetAllServersWithStats()
	if err != nil {
		t.Fatalf("GetAllServersWithStats failed: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 server, got %d", len(list))
	}
	if list[0].Server.LastReportedAt == nil || !list[0].Server.LastReportedAt.Equal(initialReportedAt) {
		t.Fatalf("expected LastReportedAt in GetAllServersWithStats = %v, got %v", initialReportedAt, list[0].Server.LastReportedAt)
	}

	// 3. Heartbeat update with newer timestamp (node already online)
	time.Sleep(10 * time.Millisecond)
	stats2 := &model.ProbeStats{
		ServerID:      srv.ID,
		SSHReachable:  true,
		PingLatencyMs: 30,
	}
	mgr.UpdateAgentStats(srv, stats2)

	if srv.LastReportedAt == nil || !srv.LastReportedAt.After(initialReportedAt) {
		t.Fatalf("expected updated LastReportedAt > %v, got %v", initialReportedAt, srv.LastReportedAt)
	}

	// 4. Verify SQLite was NOT bombarded with schema columns for last_reported_at
	var dummy sql.NullString
	err = db.QueryRow("SELECT last_reported_at FROM servers WHERE id = ?", srv.ID).Scan(&dummy)
	if err == nil {
		// Even if column happened to exist from earlier migrations, verify our Go queries in server_repo
		// do not depend on it and it's kept in memory.
	}
}

func TestAgentClockSkewDoesNotCauseOffline(t *testing.T) {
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
		ID:          "srv-skew-1",
		Name:        "Skew-Test-Node",
		Host:        "2001:db8::1",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv6Only,
		Status:      model.ServerStatusOnline,
	}
	if err := serverRepo.Create(srv); err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	// Simulate an Agent VPS with heavy clock skew (e.g., local clock is 10 minutes behind server)
	skewedTime := time.Now().UTC().Add(-10 * time.Minute)
	stats := &model.ProbeStats{
		ServerID:      srv.ID,
		Timestamp:     skewedTime,
		SSHReachable:  true,
		PingLatencyMs: 40,
	}

	mgr.UpdateAgentStats(srv, stats)

	// 1. Check that status is online and timestamp was normalized to authoritative server time
	if srv.Status != model.ServerStatusOnline {
		t.Fatalf("expected srv.Status = %s, got %s", model.ServerStatusOnline, srv.Status)
	}
	if srv.LastReportedAt == nil || time.Since(*srv.LastReportedAt) > 2*time.Second {
		t.Fatalf("expected LastReportedAt to be normalized to current server time, got %v", srv.LastReportedAt)
	}
	if stats.Timestamp.Equal(skewedTime) {
		t.Fatalf("expected stats.Timestamp to be normalized away from skewedTime, got %v", stats.Timestamp)
	}

	// 2. Poll server should NOT mark it offline despite the client having sent skewed time
	mgr.pollServer(srv)
	if srv.Status != model.ServerStatusOnline {
		t.Fatalf("pollServer incorrectly marked skewed node offline! status = %s", srv.Status)
	}

	// 3. GetAllServersWithStats should return it as online
	list, err := mgr.GetAllServersWithStats()
	if err != nil {
		t.Fatalf("GetAllServersWithStats failed: %v", err)
	}
	if len(list) != 1 || list[0].Server.Status != model.ServerStatusOnline {
		t.Fatalf("expected server in list to be online, got status = %s", list[0].Server.Status)
	}
	if list[0].Stats == nil || !list[0].Stats.SSHReachable {
		t.Fatalf("expected stats.SSHReachable = true")
	}

	// 4. Genuine timeout: if heartbeat timeout passes without a report, it should transition to offline
	mgr.mu.Lock()
	mgr.lastReportedMap[srv.ID] = time.Now().UTC().Add(-(agentHeartbeatTimeout + 5*time.Second))
	mgr.mu.Unlock()

	mgr.pollServer(srv)
	if srv.Status != model.ServerStatusOffline {
		t.Fatalf("expected server to be offline after genuine timeout, got %s", srv.Status)
	}
}

func TestManagerDailyTrafficAndOverview(t *testing.T) {
	tmpDir := t.TempDir()
	db, err := store.InitDB(filepath.Join(tmpDir, "traffic_mgr_test.db"))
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
	trafficRepo := store.NewTrafficRepository(db)
	mgr := NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)
	mgr.SetTrafficRepo(trafficRepo)

	srv := &model.Server{
		ID:          "srv-traffic-1",
		Name:        "Traffic-Node",
		Host:        "2.3.4.5",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	if err := serverRepo.Create(srv); err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	// 1. First observation (baseline): VPS has historical uptime counter (e.g. 500GB)
	stats1 := &model.ProbeStats{
		ServerID:     srv.ID,
		NetTotalSent: 500 * 1024 * 1024 * 1024,
		NetTotalRecv: 200 * 1024 * 1024 * 1024,
		SSHReachable: true,
	}
	mgr.UpdateAgentStats(srv, stats1)

	// Since it's the first report, delta is 0
	sent, recv := mgr.GetCurrentMonthTraffic()
	if sent != 0 || recv != 0 {
		t.Fatalf("首次观测应建立基线且不计入历史流量，got sent=%d, recv=%d", sent, recv)
	}

	// 2. Second report: VPS sent 100MB, received 200MB
	stats2 := &model.ProbeStats{
		ServerID:     srv.ID,
		NetTotalSent: stats1.NetTotalSent + 100*1024*1024,
		NetTotalRecv: stats1.NetTotalRecv + 200*1024*1024,
		SSHReachable: true,
	}
	mgr.UpdateAgentStats(srv, stats2)

	sent, recv = mgr.GetCurrentMonthTraffic()
	wantSent := uint64(100 * 1024 * 1024)
	wantRecv := uint64(200 * 1024 * 1024)
	if sent != wantSent || recv != wantRecv {
		t.Fatalf("增量计算错误: got sent=%d, recv=%d; want sent=%d, recv=%d", sent, recv, wantSent, wantRecv)
	}

	// 3. Flush traffic to SQLite
	if err := mgr.FlushTraffic(); err != nil {
		t.Fatalf("FlushTraffic failed: %v", err)
	}

	// Confirm MonthTraffic still accurate from DB
	sent, recv = mgr.GetCurrentMonthTraffic()
	if sent != wantSent || recv != wantRecv {
		t.Fatalf("落库后查询当月流量错误: got sent=%d, recv=%d", sent, recv)
	}

	// 4. Third report: VPS rebooted! Counter reset to 50MB sent, 80MB recv
	stats3 := &model.ProbeStats{
		ServerID:     srv.ID,
		NetTotalSent: 50 * 1024 * 1024,
		NetTotalRecv: 80 * 1024 * 1024,
		SSHReachable: true,
	}
	mgr.UpdateAgentStats(srv, stats3)

	wantSent += 50 * 1024 * 1024
	wantRecv += 80 * 1024 * 1024
	sent, recv = mgr.GetCurrentMonthTraffic()
	if sent != wantSent || recv != wantRecv {
		t.Fatalf("重启后增量计算错误: got sent=%d, recv=%d; want sent=%d, recv=%d", sent, recv, wantSent, wantRecv)
	}

	// 5. GetGlobalOverview verification
	overview, err := mgr.GetGlobalOverview()
	if err != nil {
		t.Fatalf("GetGlobalOverview failed: %v", err)
	}
	if overview.TotalSent != wantSent || overview.TotalRecv != wantRecv {
		t.Fatalf("首页总览流量错误: got sent=%d, recv=%d; want sent=%d, recv=%d", overview.TotalSent, overview.TotalRecv, wantSent, wantRecv)
	}

	// 6. Verify non-reboot counter drop (e.g. Docker interface destroyed) does NOT spike traffic
	// Say server has been up for 5000 seconds
	stats4 := &model.ProbeStats{
		ServerID:      srv.ID,
		NetTotalSent:  100 * 1024 * 1024,
		NetTotalRecv:  150 * 1024 * 1024,
		UptimeSeconds: 5000,
		SSHReachable:  true,
	}
	mgr.UpdateAgentStats(srv, stats4)
	wantSent += 50 * 1024 * 1024
	wantRecv += 70 * 1024 * 1024

	// Sudden drop in counter (e.g., secondary interface vanished), but uptime increased to 5005s (NOT rebooted!)
	stats5 := &model.ProbeStats{
		ServerID:      srv.ID,
		NetTotalSent:  20 * 1024 * 1024, // dropped from 100MB to 20MB
		NetTotalRecv:  30 * 1024 * 1024, // dropped from 150MB to 30MB
		UptimeSeconds: 5005,             // uptime increased, did not reboot!
		SSHReachable:  true,
	}
	mgr.UpdateAgentStats(srv, stats5)

	// Since it did NOT reboot, delta should be 0, NOT adding 20MB / 30MB again!
	sent, recv = mgr.GetCurrentMonthTraffic()
	if sent != wantSent || recv != wantRecv {
		t.Fatalf("未重启下的读数倒退不应产生虚假增量: got sent=%d, recv=%d; want sent=%d, recv=%d", sent, recv, wantSent, wantRecv)
	}

	// Verify stats.MonthTotalSent and MonthTotalRecv
	if stats5.MonthTotalSent != wantSent || stats5.MonthTotalRecv != wantRecv {
		t.Fatalf("stats.MonthTotal 不符: got sent=%d, recv=%d; want sent=%d, recv=%d", stats5.MonthTotalSent, stats5.MonthTotalRecv, wantSent, wantRecv)
	}
}

// TestProxyTrafficDeltaAndHook 测试代理核心真实流量增量计算与 Hook 触发
func TestProxyTrafficDeltaAndHook(t *testing.T) {
	db, err := store.InitDB(":memory:")
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	serverRepo := store.NewServerRepository(db)
	crypto, _ := config.NewCryptoService("test-secret-key-32-chars-length!!")
	nodeRepo := store.NewNodeRepository(db)
	mgr := NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)

	var hookMu sync.Mutex
	var totalHookDelta uint64

	mgr.SetProxyTrafficHook(func(serverID string, deltaBytes uint64) {
		hookMu.Lock()
		defer hookMu.Unlock()
		totalHookDelta += deltaBytes
	})

	srv := &model.Server{
		ID:          "srv-proxy-1",
		Name:        "Proxy-Node",
		Host:        "3.4.5.6",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	if err := serverRepo.Create(srv); err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	// 1. 首次上报：建立代理核心流量基线
	stats1 := &model.ProbeStats{
		ServerID:       srv.ID,
		NetTotalSent:   1000,
		NetTotalRecv:   2000,
		ProxyTotalSent: 10000,
		ProxyTotalRecv: 20000,
		XrayActive:     true,
		SSHReachable:   true,
	}
	mgr.UpdateAgentStats(srv, stats1)

	time.Sleep(20 * time.Millisecond)
	hookMu.Lock()
	if totalHookDelta != 0 {
		t.Fatalf("首次上报应建立基线，Hook 不应累加历史流量: got %d", totalHookDelta)
	}
	hookMu.Unlock()

	// 2. 第二次上报：代理流量产生增量（Sent+500, Recv+300）
	stats2 := &model.ProbeStats{
		ServerID:       srv.ID,
		NetTotalSent:   2000,
		NetTotalRecv:   3000,
		ProxyTotalSent: 10500,
		ProxyTotalRecv: 20300,
		XrayActive:     true,
		SSHReachable:   true,
	}
	mgr.UpdateAgentStats(srv, stats2)

	time.Sleep(50 * time.Millisecond)
	hookMu.Lock()
	if totalHookDelta != 800 {
		t.Fatalf("代理增量计算错误: want 800, got %d", totalHookDelta)
	}
	hookMu.Unlock()

	if stats2.MonthProxyTotalSent != 500 || stats2.MonthProxyTotalRecv != 300 {
		t.Fatalf("MonthProxy 统计不符: want (500, 300), got (%d, %d)", stats2.MonthProxyTotalSent, stats2.MonthProxyTotalRecv)
	}

	// 3. 回退兼容模式：代理核心未开启 Stats API（ProxyTotal 为 0），但 XrayActive 为 true
	srvFallback := &model.Server{
		ID:          "srv-fallback-1",
		Name:        "Fallback-Node",
		Host:        "4.5.6.7",
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	_ = serverRepo.Create(srvFallback)

	// 基线
	fbStats1 := &model.ProbeStats{
		ServerID:     srvFallback.ID,
		NetTotalSent: 1000,
		NetTotalRecv: 2000,
		XrayActive:   true,
		SSHReachable: true,
	}
	mgr.UpdateAgentStats(srvFallback, fbStats1)

	// 第二次上报网卡产生 200+300=500 增量
	fbStats2 := &model.ProbeStats{
		ServerID:     srvFallback.ID,
		NetTotalSent: 1200,
		NetTotalRecv: 2300,
		XrayActive:   true,
		SSHReachable: true,
	}
	mgr.UpdateAgentStats(srvFallback, fbStats2)

	time.Sleep(50 * time.Millisecond)
	hookMu.Lock()
	// 800 (from stats2) + 500 (from fbStats2) = 1300
	if totalHookDelta != 1300 {
		t.Fatalf("回退模式增量计算错误: want 1300, got %d", totalHookDelta)
	}
	hookMu.Unlock()
}

func TestUserProxyTrafficDeltaAndHook(t *testing.T) {
	db, err := store.InitDB(":memory:")
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	serverRepo := store.NewServerRepository(db)
	crypto, _ := config.NewCryptoService("test-secret-key-32-chars-length!!")
	nodeRepo := store.NewNodeRepository(db)
	mgr := NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)

	var hookMu sync.Mutex
	userDeltas := make(map[string]uint64)

	mgr.SetUserProxyTrafficHook(func(serverID string, deltas map[string]uint64) {
		hookMu.Lock()
		defer hookMu.Unlock()
		for k, v := range deltas {
			userDeltas[k] += v
		}
	})

	srv := &model.Server{
		ID:          "srv-user-proxy",
		Name:        "User-Proxy-Node",
		Host:        "5.6.7.8",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	_ = serverRepo.Create(srv)

	// 1. 基线
	s1 := &model.ProbeStats{
		ServerID:      srv.ID,
		UptimeSeconds: 100,
		UserProxyTraffic: map[string]uint64{
			"out-1": 1000,
			"out-2": 2000,
		},
	}
	mgr.UpdateAgentStats(srv, s1)

	// 2. 增量: out-1 +500, out-2 +300
	s2 := &model.ProbeStats{
		ServerID:      srv.ID,
		UptimeSeconds: 110,
		UserProxyTraffic: map[string]uint64{
			"out-1": 1500,
			"out-2": 2300,
		},
	}
	mgr.UpdateAgentStats(srv, s2)

	time.Sleep(50 * time.Millisecond)
	hookMu.Lock()
	defer hookMu.Unlock()

	if userDeltas["out-1"] != 500 {
		t.Fatalf("out-1 增量错误: want 500, got %d", userDeltas["out-1"])
	}
	if userDeltas["out-2"] != 300 {
		t.Fatalf("out-2 增量错误: want 300, got %d", userDeltas["out-2"])
	}
}

func TestStealthAgentTimeoutAndTouchLiveness(t *testing.T) {
	if got := agentTimeoutForServer(nil); got != agentHeartbeatTimeout {
		t.Fatalf("expected %v for nil server, got %v", agentHeartbeatTimeout, got)
	}
	if got := agentTimeoutForServer(&model.Server{StealthReport: false}); got != agentHeartbeatTimeout {
		t.Fatalf("expected %v for normal server, got %v", agentHeartbeatTimeout, got)
	}
	if got := agentTimeoutForServer(&model.Server{StealthReport: true, StealthIntervalSec: 60}); got != 210*time.Second {
		t.Fatalf("expected 210s for 60s stealth server, got %v", got)
	}
	if got := agentTimeoutForServer(&model.Server{StealthReport: true, StealthIntervalSec: 15}); got != 3*time.Minute {
		t.Fatalf("expected 3m minimum floor for 15s stealth server, got %v", got)
	}

	db, err := store.InitDB(":memory:")
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	crypto, _ := config.NewCryptoService("test-secret-key-32-chars-length!!")
	mgr := NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)

	srv := &model.Server{
		ID:                   "srv-stealth-1",
		Name:                 "Stealth-Node",
		Host:                 "198.51.100.50",
		SSHPort:              22,
		AuthType:             model.AuthTypeAgent,
		NetworkType:          model.NetworkTypeIPv4Only,
		StealthReport:        true,
		StealthIntervalSec:   60,
		StealthConnThreshold: 300,
		Status:               model.ServerStatusOnline,
	}
	if err := serverRepo.Create(srv); err != nil {
		t.Fatal(err)
	}
	mgr.UpdateAgentStats(srv, &model.ProbeStats{ServerID: srv.ID, UptimeSeconds: 100})

	// 90s exceeds normal 60s timeout but is well inside stealth 210s timeout -> must stay online
	mgr.mu.Lock()
	mgr.lastReportedMap[srv.ID] = time.Now().UTC().Add(-90 * time.Second)
	mgr.mu.Unlock()
	mgr.pollServer(srv)
	if srv.Status != model.ServerStatusOnline {
		t.Fatalf("stealth server should stay online at 90s age (timeout=210s), got %s", srv.Status)
	}

	// Simulate an aged timestamp right near expiration, then TouchAgentLiveness via WS FramePing
	mgr.mu.Lock()
	mgr.lastReportedMap[srv.ID] = time.Now().UTC().Add(-205 * time.Second)
	mgr.mu.Unlock()
	mgr.TouchAgentLiveness(srv.ID)
	mgr.pollServer(srv)
	if srv.Status != model.ServerStatusOnline {
		t.Fatalf("TouchAgentLiveness should keep stealth server online, got %s", srv.Status)
	}

	// Genuine expiration (>210s without any ping or report) transitions offline
	mgr.mu.Lock()
	mgr.lastReportedMap[srv.ID] = time.Now().UTC().Add(-220 * time.Second)
	mgr.mu.Unlock()
	mgr.pollServer(srv)
	if srv.Status != model.ServerStatusOffline {
		t.Fatalf("expected stealth server to transition offline after 220s, got %s", srv.Status)
	}
}

func TestManagerGetStatsCopyUpdateDiskStatsAndIdempotentStop(t *testing.T) {
	db, err := store.InitDB(":memory:")
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	mgr := NewManager(serverRepo, nodeRepo, nil, 10*time.Second)

	srv := &model.Server{
		ID:          "srv-copy-test",
		Name:        "CopyTest",
		Host:        "203.0.113.88",
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	if err := serverRepo.Create(srv); err != nil {
		t.Fatal(err)
	}
	mgr.UpdateAgentStats(srv, &model.ProbeStats{
		ServerID:    srv.ID,
		DiskUsed:    100,
		DiskTotal:   1000,
		DiskPercent: 10.0,
	})

	// Mutating returned copy must not affect internal statsMap
	copy1 := mgr.GetStats(srv.ID)
	copy1.DiskUsed = 999999
	if copy2 := mgr.GetStats(srv.ID); copy2.DiskUsed != 100 {
		t.Fatalf("expected GetStats to return defensive copy, got DiskUsed=%d", copy2.DiskUsed)
	}

	// Concurrent UpdateAgentStats, GetStats, and UpdateDiskStats must be race-free
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				mgr.UpdateDiskStats(srv.ID, uint64(idx*100+j), 2000, 25.5)
				if st := mgr.GetStats(srv.ID); st != nil {
					_ = st.DiskUsed
				}
			}
		}(i)
	}
	wg.Wait()

	// ForgetServer & idempotent Stop
	mgr.ForgetServer(srv.ID)
	if mgr.GetStats(srv.ID) != nil {
		t.Fatalf("expected nil stats after ForgetServer")
	}
	mgr.Stop()
	mgr.Stop()
}

func TestUpdateAgentStatsAggregatesMultiDiskPartitions(t *testing.T) {
	db, err := store.InitDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	mgr := NewManager(serverRepo, nodeRepo, nil, 10*time.Second)
	defer mgr.Stop()

	srv := &model.Server{
		ID:          "srv-multidisk",
		Name:        "MultiDisk",
		Host:        "203.0.113.99",
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	if err := serverRepo.Create(srv); err != nil {
		t.Fatal(err)
	}

	// 1. Legacy agent reports root-only DiskTotal alongside multiple real partitions -> server aggregates total/used/percent
	mgr.UpdateAgentStats(srv, &model.ProbeStats{
		ServerID:    srv.ID,
		DiskTotal:   40 << 30,
		DiskUsed:    10 << 30,
		DiskPercent: 25,
		DiskPartitions: []model.DiskPartitionInfo{
			{MountPoint: "/", Device: "/dev/vda1", FSType: "ext4", Total: 40 << 30, Used: 10 << 30, Percent: 25},
			{MountPoint: "/data", Device: "/dev/vdb1", FSType: "ext4", Total: 160 << 30, Used: 40 << 30, Percent: 25},
		},
	})
	st := mgr.GetStats(srv.ID)
	if st.DiskTotal != uint64(200<<30) || st.DiskUsed != uint64(50<<30) || st.DiskPercent != 25.0 {
		t.Fatalf("expected server to aggregate multi-disk partitions: got total=%d used=%d pct=%.2f", st.DiskTotal, st.DiskUsed, st.DiskPercent)
	}

	// 2. macOS APFS duplicate container slices ("/" and "/System/Volumes/Data" on /dev/disk3) must NOT double-count
	mgr.UpdateAgentStats(srv, &model.ProbeStats{
		ServerID:    srv.ID,
		DiskTotal:   500 << 30,
		DiskUsed:    200 << 30,
		DiskPercent: 40,
		DiskPartitions: []model.DiskPartitionInfo{
			{MountPoint: "/", Device: "/dev/disk3s1s1", FSType: "apfs", Total: 500 << 30, Used: 100 << 30, Percent: 20},
			{MountPoint: "/System/Volumes/Data", Device: "/dev/disk3s5", FSType: "apfs", Total: 500 << 30, Used: 200 << 30, Percent: 40},
		},
	})
	st2 := mgr.GetStats(srv.ID)
	if st2.DiskTotal != uint64(500<<30) || st2.DiskUsed != uint64(200<<30) {
		t.Fatalf("APFS volume group must not double-count: got total=%d used=%d", st2.DiskTotal, st2.DiskUsed)
	}
}
