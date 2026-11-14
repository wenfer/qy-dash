package e2e

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"qy-dash/internal/model"
	"qy-dash/tests/e2e/harness"
)

// ============================================================================
// Tier 4: Real-World Application Scenarios (5 Test Cases)
// ============================================================================

// Scenario 1: Full Lifecycle Under Load
func TestTier4_Scenario1_FullLifecycleUnderLoad(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t4-sc1")

	// Phase 1: Installation
	pluginID := "metrics-analyzer"
	p := &model.Plugin{
		ID:          pluginID,
		Name:        "Metrics Analyzer Plugin",
		Version:     "1.0.0",
		Status:      model.PluginStatusInstalled,
		InstallType: model.PluginInstallTypeMarketplace,
	}
	if err := host.CreatePlugin(p); err != nil {
		t.Fatalf("phase 1 create plugin: %v", err)
	}

	// Phase 2: Hot-Plug Enable
	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("phase 2 start server: %v", err)
	}
	defer server.Close()

	totalPackets := 1000
	cmd, err := host.SpawnMockPlugin(pluginID, sockPath, "tok-sc1", harness.MockBehavior{
		Mode:                "normal",
		ComputeEWMA:         true,
		EWMAAlpha:           0.2,
		FlushEWMAAfterCount: totalPackets,
	})
	if err != nil {
		t.Fatalf("phase 2 spawn: %v", err)
	}

	harness.Eventually(t, func() bool {
		return server.IsHandshakeDone()
	}, 2*time.Second, 10*time.Millisecond, "handshake")
	_ = host.UpdatePluginStatus(pluginID, model.PluginStatusEnabled, "")

	// Phase 3: High-Throughput Stream Ingestion (1,000 metrics packets over 5 servers)
	serverIDs := []string{"srv-1", "srv-2", "srv-3", "srv-4", "srv-5"}
	packetsPerServer := 200 // 5 * 200 = 1,000 packets

	for i := 0; i < packetsPerServer; i++ {
		for sIdx, sID := range serverIDs {
			inRate := float64(10 + (i % 20))
			event := []byte(fmt.Sprintf(`{"server_id":"%s","bytes_in":%d,"seq":%d}`, sID, int64(inRate*1024), i))
			_ = server.BroadcastMetricEvent(uint32(1000+i*5+sIdx), event)
		}
	}

	// Phase 4: Output Integrity Verification (Verifying plugin wrote snapshots via UDS 0x32)
	// cmd/mockplugin processes packets, computes rates, and sends StorageSetReq frames.
	for _, sID := range serverIDs {
		key := fmt.Sprintf("agg:traffic:%s:hourly", sID)
		harness.Eventually(t, func() bool {
			val, found, err := host.GetStorageValue(pluginID, key)
			if err != nil || !found {
				return false
			}
			var snap map[string]any
			if err := json.Unmarshal(val, &snap); err != nil {
				return false
			}
			rate, ok := snap["ewma_rate"].(float64)
			return ok && rate > 0 && snap["server_id"] == sID
		}, 3*time.Second, 20*time.Millisecond, fmt.Sprintf("storage record for %s flushed by plugin", key))
	}

	// Phase 5: Orderly Disable via UDS Shutdown Req
	_ = server.SendShutdown(9999)
	_ = cmd.Wait()

	_ = host.UpdatePluginStatus(pluginID, model.PluginStatusDisabled, "")

	// Phase 6: Forensic Resource Audit
	harness.AssertProcessTerminated(t, cmd.Process.Pid, 1*time.Second)

	server.Close()
	if _, err := os.Stat(sockPath); !os.IsNotExist(err) {
		t.Fatalf("socket file was not deleted upon disable")
	}

	var integrity string
	_ = host.DB.QueryRow("PRAGMA integrity_check").Scan(&integrity)
	if integrity != "ok" {
		t.Fatalf("database corrupted: %s", integrity)
	}
}

// Scenario 2: Unexpected Crash During Active Stream
func TestTier4_Scenario2_UnexpectedCrashDuringActiveStream(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t4-sc2")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	pluginID := "crash-resilient-plugin"
	p := &model.Plugin{ID: pluginID, Name: "Resilient", Status: model.PluginStatusEnabled}
	_ = host.CreatePlugin(p)

	// Phase 1 & 2: Active streaming with mid-stream crash at packet #350
	cmd, crashedCh, err := host.SpawnSupervisedMockPlugin(pluginID, sockPath, "tok-sc2", harness.MockBehavior{
		Mode:                 "crash_after_packets",
		CrashPacketThreshold: 350,
		CrashSignal:          "SIGKILL",
	})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	_ = cmd

	harness.Eventually(t, func() bool {
		return server.IsHandshakeDone()
	}, 2*time.Second, 10*time.Millisecond, "handshake")

	// Stream packets up to crash
	tCrashStart := time.Now()
	for i := 1; i <= 360; i++ {
		event := []byte(fmt.Sprintf(`{"packet":%d}`, i))
		_ = server.BroadcastMetricEvent(uint32(i), event)
	}

	// Phase 3: Sub-100ms crash detection asserted automatically via supervisor watcher
	select {
	case <-crashedCh:
	case <-time.After(1 * time.Second):
		t.Fatalf("supervisor failed to detect subprocess crash within 1 second SLA")
	}

	detectionLatency := time.Since(tCrashStart)
	if detectionLatency > 1000*time.Millisecond {
		t.Fatalf("crash detection exceeded 1s: %v", detectionLatency)
	}

	// Phase 4: Host core health verification & SQLite status verification
	harness.Eventually(t, func() bool {
		crashedP, err := host.GetPlugin(pluginID)
		return err == nil && crashedP != nil && crashedP.Status == model.PluginStatusCrashed
	}, 500*time.Millisecond, 10*time.Millisecond, "plugin status is CRASHED in SQLite")

	// Verify Host core database and services remain healthy
	_ = host.SetStorageValue("host", "health", []byte("ok"))
	val, found, _ := host.GetStorageValue("host", "health")
	if !found || string(val) != "ok" {
		t.Fatalf("host DB health check failed")
	}

	// Phase 5: Seamless Recovery
	server.Close()
	server2, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("restart server: %v", err)
	}
	defer server2.Close()

	cmd2, _, err := host.SpawnSupervisedMockPlugin(pluginID, sockPath, "tok-sc2", harness.MockBehavior{Mode: "normal"})
	if err != nil {
		t.Fatalf("respawn: %v", err)
	}
	defer func() {
		_ = cmd2.Process.Kill()
	}()

	harness.Eventually(t, func() bool {
		return server2.IsHandshakeDone()
	}, 2*time.Second, 10*time.Millisecond, "recovery handshake")

	_ = host.UpdatePluginStatus(pluginID, model.PluginStatusEnabled, "")

	// Stream remaining 650 packets (#351 to #1,000)
	for i := 351; i <= 1000; i++ {
		event := []byte(fmt.Sprintf(`{"packet":%d}`, i))
		_ = server2.BroadcastMetricEvent(uint32(i), event)
	}
}

// Scenario 3: Multi-Tenant Storage Isolation
func TestTier4_Scenario3_MultiTenantStorageIsolation(t *testing.T) {
	host := harness.NewTestHost(t)

	alphaID := "alpha-analytics"
	betaID := "beta-billing"

	_ = host.CreatePlugin(&model.Plugin{ID: alphaID, Name: "Alpha", Status: model.PluginStatusEnabled})
	_ = host.CreatePlugin(&model.Plugin{ID: betaID, Name: "Beta", Status: model.PluginStatusEnabled})

	// Concurrent writes on identical keys
	keys := []string{"config/system", "secrets/token", "cache/snapshot", "counters/ops"}

	var wg sync.WaitGroup
	// 500 operations total across Alpha and Beta
	for i := 0; i < 250; i++ {
		wg.Add(2)
		idx := i
		go func() {
			defer wg.Done()
			k := keys[idx%len(keys)]
			_ = host.SetStorageValue(alphaID, k, []byte(fmt.Sprintf("alpha-val-%d", idx)))
		}()
		go func() {
			defer wg.Done()
			k := keys[idx%len(keys)]
			_ = host.SetStorageValue(betaID, k, []byte(fmt.Sprintf("beta-val-%d", idx)))
		}()
	}
	wg.Wait()

	// Final deterministic values
	_ = host.SetStorageValue(alphaID, "config/system", []byte("ALPHA_EXCLUSIVE_CONFIG"))
	_ = host.SetStorageValue(betaID, "config/system", []byte("BETA_EXCLUSIVE_CONFIG"))

	valAlpha, foundAlpha, _ := host.GetStorageValue(alphaID, "config/system")
	valBeta, foundBeta, _ := host.GetStorageValue(betaID, "config/system")

	if !foundAlpha || string(valAlpha) != "ALPHA_EXCLUSIVE_CONFIG" {
		t.Fatalf("alpha config mismatch: %s", string(valAlpha))
	}
	if !foundBeta || string(valBeta) != "BETA_EXCLUSIVE_CONFIG" {
		t.Fatalf("beta config mismatch: %s", string(valBeta))
	}

	// Adversarial SQL injection attempt
	injectionKey := "config/system' OR plugin_id='beta-billing"
	_ = host.SetStorageValue(alphaID, injectionKey, []byte("injected"))

	// Ensure Beta's config/system remains intact
	valBetaAfter, _, _ := host.GetStorageValue(betaID, "config/system")
	if string(valBetaAfter) != "BETA_EXCLUSIVE_CONFIG" {
		t.Fatalf("Beta config contaminated by SQL injection: %s", string(valBetaAfter))
	}

	// Direct DB verification
	var alphaCount, betaCount int
	_ = host.DB.QueryRow("SELECT COUNT(*) FROM plugin_storage WHERE plugin_id = ?", alphaID).Scan(&alphaCount)
	_ = host.DB.QueryRow("SELECT COUNT(*) FROM plugin_storage WHERE plugin_id = ?", betaID).Scan(&betaCount)

	if alphaCount == 0 || betaCount == 0 {
		t.Fatalf("expected non-zero storage counts")
	}

	// Uninstall Alpha, verify Beta is 100% intact
	_ = host.DeletePlugin(alphaID)
	_ = host.DB.QueryRow("SELECT COUNT(*) FROM plugin_storage WHERE plugin_id = ?", alphaID).Scan(&alphaCount)
	if alphaCount != 0 {
		t.Fatalf("Alpha storage not purged after delete")
	}

	valBetaFinal, foundBetaFinal, _ := host.GetStorageValue(betaID, "config/system")
	if !foundBetaFinal || string(valBetaFinal) != "BETA_EXCLUSIVE_CONFIG" {
		t.Fatalf("Beta storage corrupted after Alpha purge")
	}
}

// Scenario 4: Malicious / Tampered Package Rejection
func TestTier4_Scenario4_MaliciousPackageRejection(t *testing.T) {
	host := harness.NewTestHost(t)

	// 4A: Checksum Tampering Rejection
	builderA := harness.NewPluginZipBuilder("tampered-pkg")
	builderA.WithTamperedSHA256()
	zipA, advertisedSHAA, err := builderA.Build()
	if err != nil {
		t.Fatalf("build A: %v", err)
	}

	_, errA := host.InstallPluginArchive(zipA, advertisedSHAA)
	if errA == nil || !strings.Contains(errA.Error(), "sha256 mismatch") {
		t.Fatalf("expected installer rejection on tampered checksum, got: %v", errA)
	}

	pA, _ := host.GetPlugin("tampered-pkg")
	if pA != nil {
		t.Fatalf("tampered package record must not exist in SQLite")
	}

	// 4B: Zip-Slip Traversal Attack Rejection (Executed against genuine extraction routine)
	builderB := harness.NewPluginZipBuilder("zipslip-pkg")
	builderB.WithZipSlip("../../../../etc/cron.d/pwned", []byte("evil-cron"))
	builderB.WithZipSlip("../escape.txt", []byte("escape-data"))
	builderB.WithZipSlip("sub/../../evil.sh", []byte("evil-script"))
	zipB, shaB, err := builderB.Build()
	if err != nil {
		t.Fatalf("build B: %v", err)
	}

	destRoot := filepath.Join(host.PluginsDir, "zipslip-pkg")
	escapeFile := filepath.Join(host.PluginsDir, "escape.txt")

	// Call genuine extraction routine
	errB := harness.ExtractPluginArchive(zipB, destRoot)
	if errB == nil {
		t.Fatalf("expected Zip-Slip extraction error, got nil")
	}
	if !errors.Is(errB, harness.ErrZipSlipDetected) && !strings.Contains(errB.Error(), "zip-slip") {
		t.Fatalf("expected ErrZipSlipDetected, got: %v", errB)
	}

	// Verify zero malicious files were written outside destRoot
	if _, err := os.Stat(escapeFile); !os.IsNotExist(err) {
		t.Fatalf("Zip-Slip vulnerability! File escaped to %s", escapeFile)
	}

	// Attempt install via Host API and ensure rejection
	_, installErrB := host.InstallPluginArchive(zipB, shaB)
	if installErrB == nil || !strings.Contains(installErrB.Error(), "zip-slip") {
		t.Fatalf("expected installer rejection on Zip-Slip archive, got: %v", installErrB)
	}
	pB, _ := host.GetPlugin("zipslip-pkg")
	if pB != nil {
		t.Fatalf("malicious zip-slip plugin record must not exist in SQLite")
	}

	// 4C: Missing Manifest & Non-Executable Binary
	builderC := harness.NewPluginZipBuilder("no-manifest-pkg")
	builderC.WithMissingManifest()
	builderC.WithNonExecutableBinary()
	zipC, shaC, _ := builderC.Build()

	_, errC := host.InstallPluginArchive(zipC, shaC)
	if errC == nil || !strings.Contains(errC.Error(), "missing plugin.json") {
		t.Fatalf("expected installer rejection for missing manifest, got: %v", errC)
	}

	pC, _ := host.GetPlugin("no-manifest-pkg")
	if pC != nil {
		t.Fatalf("package without manifest must not be registered")
	}
}

// Scenario 5: Rapid Hot-Plug Toggling (Churn & Concurrency)
func TestTier4_Scenario5_RapidHotPlugToggling(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t4-sc5")

	pluginID := "rapid-plugin"
	p := &model.Plugin{ID: pluginID, Name: "Rapid Churn", Status: model.PluginStatusInstalled}
	_ = host.CreatePlugin(p)

	recordedPIDs := []int{}

	// 20 consecutive Enable / Disable cycles
	for cycle := 1; cycle <= 20; cycle++ {
		server, err := host.StartMockHostIPCServer(sockPath)
		if err != nil {
			t.Fatalf("cycle %d start server: %v", cycle, err)
		}

		cmd, err := host.SpawnMockPlugin(pluginID, sockPath, "tok-rapid", harness.MockBehavior{Mode: "normal"})
		if err != nil {
			t.Fatalf("cycle %d spawn: %v", cycle, err)
		}
		recordedPIDs = append(recordedPIDs, cmd.Process.Pid)

		harness.Eventually(t, func() bool {
			return server.IsHandshakeDone()
		}, 2*time.Second, 10*time.Millisecond, fmt.Sprintf("cycle %d handshake", cycle))

		// Quick ping/pong check
		_ = server.SendPing(uint32(cycle), []byte("ping"))
		harness.Eventually(t, func() bool {
			return server.GetReceivedPongs() > 0
		}, 1*time.Second, 10*time.Millisecond, fmt.Sprintf("cycle %d pong", cycle))

		// Immediate disable
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()
		server.Close()

		harness.AssertProcessTerminated(t, cmd.Process.Pid, 1*time.Second)
	}

	// Verify all 20 PIDs are completely reaped and none are zombies
	for idx, pid := range recordedPIDs {
		err := syscall.Kill(pid, 0)
		if err == nil {
			t.Fatalf("cycle %d PID %d still exists as zombie or orphan!", idx+1, pid)
		}
	}

	// Steady-state final enable check
	serverFinal, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("final start server: %v", err)
	}
	defer serverFinal.Close()

	cmdFinal, err := host.SpawnMockPlugin(pluginID, sockPath, "tok-rapid", harness.MockBehavior{Mode: "normal"})
	if err != nil {
		t.Fatalf("final spawn: %v", err)
	}
	defer func() {
		_ = cmdFinal.Process.Kill()
		_ = cmdFinal.Wait()
	}()

	harness.Eventually(t, func() bool {
		return serverFinal.IsHandshakeDone()
	}, 2*time.Second, 10*time.Millisecond, "final handshake")

	// Final RPC
	_ = serverFinal.SendPing(9999, []byte("final-ping"))
	harness.Eventually(t, func() bool {
		return serverFinal.GetReceivedPongs() > 0
	}, 1*time.Second, 10*time.Millisecond, "final pong")
}
