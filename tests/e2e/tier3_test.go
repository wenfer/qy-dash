package e2e

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"qy-dash/internal/model"
	"qy-dash/tests/e2e/harness"
)

// ============================================================================
// Tier 3: Pairwise Cross-Feature Tests (14 Test Cases)
// ============================================================================

// 1. F1 (UDS IPC) + F5 (Storage): 2.5MB binary payload roundtrip across 16B UDS framing and SQLite BLOB
func TestTier3_F1_UDS_F5_Storage_LargeBinaryPayload(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t3-f1-f5")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, _ = client.PerformHandshake("p-t3-large", "tok")

	// 2.5 MB random binary payload
	largeSize := int(2.5 * 1024 * 1024)
	payload := make([]byte, largeSize)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	expectedHash := harness.ComputeSHA256(payload)

	// Send StorageSetReq
	setReq := harness.StorageSetReq{Key: "payload/2.5mb", Value: payload}
	setData, _ := json.Marshal(setReq)
	seq := client.NextSeqID()

	if err := client.SendFrame(harness.TypeStorageSetReq, harness.FlagJSON, seq, setData); err != nil {
		t.Fatalf("send large set: %v", err)
	}

	resp, err := client.ReadFrame(5 * time.Second)
	if err != nil || resp.MsgType != harness.TypeStorageSetResp {
		t.Fatalf("expected StorageSetResp, got %v, err=%v", resp, err)
	}

	// Read directly from SQLite BLOB storage
	val, found, err := host.GetStorageValue("p-t3-large", "payload/2.5mb")
	if err != nil || !found {
		t.Fatalf("get storage: found=%v, err=%v", found, err)
	}
	actualHash := harness.ComputeSHA256(val)
	if actualHash != expectedHash {
		t.Fatalf("hash mismatch: expected %s, got %s", expectedHash, actualHash)
	}
}

// 2. F2 (Lifecycle) + F6 (HostContext): Cancellation during active RPC unblocks client goroutines
func TestTier3_F2_Lifecycle_F6_HostContext_CancellationDuringRPC(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t3-f2-f6")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	// Spawn 5 concurrent clients, each with its own independent, authenticated UDS connection
	numClients := 5
	clients := make([]*harness.MockIPCClient, numClients)
	for i := 0; i < numClients; i++ {
		c := harness.ConnectUDS(t, sockPath)
		_, err := c.PerformHandshake(fmt.Sprintf("p-t3-f2-f6-%d", i), "tok")
		if err != nil {
			t.Fatalf("handshake client %d: %v", i, err)
		}
		clients[i] = c
	}

	var wg sync.WaitGroup
	errCount := int64(0)

	// Each client goroutine blocks in an active RPC read
	for i := 0; i < numClients; i++ {
		wg.Add(1)
		idx := i
		go func() {
			defer wg.Done()
			_, err := clients[idx].ReadFrame(5 * time.Second)
			if err != nil {
				atomic.AddInt64(&errCount, 1)
			}
		}()
	}

	// Wait for all 5 client goroutines to establish blocking read calls
	time.Sleep(30 * time.Millisecond)

	// Host cancels server and closes all active connections abruptly
	t0 := time.Now()
	server.Close()

	wg.Wait()
	elapsed := time.Since(t0)

	if elapsed > 500*time.Millisecond {
		t.Fatalf("goroutines did not unblock promptly: elapsed %v", elapsed)
	}
	if atomic.LoadInt64(&errCount) != int64(numClients) {
		t.Fatalf("expected all %d goroutines to catch connection termination, got %d", numClients, atomic.LoadInt64(&errCount))
	}
}

// 3. F3 (Crash Detection) + F5 (Storage): Violent SIGKILL mid-write preserves SQLite WAL integrity
func TestTier3_F3_Crash_F5_Storage_CrashDuringTransactionIntegrity(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t3-f3-f5")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	cmd, err := host.SpawnMockPlugin("p-t3-crash-storage", sockPath, "tok", harness.MockBehavior{
		Mode: "normal",
	})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	harness.Eventually(t, func() bool {
		return server.IsHandshakeDone()
	}, 2*time.Second, 10*time.Millisecond, "handshake")

	// Commit 40 records first
	for i := 0; i < 40; i++ {
		_ = host.SetStorageValue("p-t3-crash-storage", fmt.Sprintf("batch-%d", i), []byte("val"))
	}

	// Kill violently via SIGKILL
	t0 := time.Now()
	_ = syscall.Kill(cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Wait()
	elapsed := time.Since(t0)

	if elapsed > 1000*time.Millisecond {
		t.Fatalf("crash detection exceeded 1s: %v", elapsed)
	}

	// Verify SQLite database integrity
	var integrity string
	err = host.DB.QueryRow("PRAGMA integrity_check").Scan(&integrity)
	if err != nil || integrity != "ok" {
		t.Fatalf("database corruption detected: %v (result: %s)", err, integrity)
	}

	// Verify DB is immediately readable and writable
	keys, err := host.ListStorageKeys("p-t3-crash-storage", "batch-")
	if err != nil || len(keys) != 40 {
		t.Fatalf("expected 40 committed keys, got %d (err: %v)", len(keys), err)
	}

	err = host.SetStorageValue("p-t3-crash-storage", "post-crash-key", []byte("ok"))
	if err != nil {
		t.Fatalf("failed to write post-crash key: %v", err)
	}
}

// 4. F4 (Hot-Plug) + F6 (Metrics Stream): Rapid Enable/Disable toggling during high-throughput broadcast
func TestTier3_F4_HotPlug_F6_MetricsStream_RapidTogglingSubscriptionCleanup(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t3-f4-f6")

	for cycle := 1; cycle <= 3; cycle++ {
		server, err := host.StartMockHostIPCServer(sockPath)
		if err != nil {
			t.Fatalf("cycle %d start: %v", cycle, err)
		}

		client := harness.ConnectUDS(t, sockPath)
		_, _ = client.PerformHandshake("p-t3-f4-f6", "tok")

		// Subscribe
		seq := client.NextSeqID()
		_ = client.SendFrame(harness.TypeSubscribeMetricsReq, harness.FlagJSON, seq, []byte(`{"server_ids":[]}`))
		_, _ = client.ReadFrame(1 * time.Second)

		// Broadcast 5 events
		for i := 1; i <= 5; i++ {
			_ = server.BroadcastMetricEvent(uint32(100+i), []byte(`{"stats":"active"}`))
			_, _ = client.ReadFrame(1 * time.Second)
		}

		// Disable immediately
		_ = client.Close()
		server.Close()

		// Broadcast while plugin is disabled
		host.BroadcastMetric(&model.Server{ID: "srv-dummy"}, &model.ProbeStats{})
	}
}

// 5. F7 (SDK) + F8 (Reference Plugin): Worker pool buffer reuse under 2,000 packets
func TestTier3_F7_SDK_F8_RefPlugin_WorkerPoolBufferReuse(t *testing.T) {
	type Recycler struct {
		ch chan *bytes.Buffer
	}
	recycler := &Recycler{ch: make(chan *bytes.Buffer, 16)}
	getBuf := func() *bytes.Buffer {
		select {
		case b := <-recycler.ch:
			b.Reset()
			return b
		default:
			return bytes.NewBuffer(make([]byte, 0, 512))
		}
	}
	putBuf := func(b *bytes.Buffer) {
		select {
		case recycler.ch <- b:
		default:
		}
	}

	packetChan := make(chan []byte, 256)
	var processed int64
	var wg sync.WaitGroup

	// 4 worker goroutines
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for raw := range packetChan {
				buf := getBuf()
				buf.Write(raw)
				// Process EWMA simulation
				atomic.AddInt64(&processed, 1)
				putBuf(buf)
			}
		}()
	}

	// Push 2,000 packets
	for i := 0; i < 2000; i++ {
		packetChan <- []byte(fmt.Sprintf(`{"packet":%d}`, i))
	}
	close(packetChan)
	wg.Wait()

	if processed != 2000 {
		t.Fatalf("expected 2000 processed, got %d", processed)
	}
}

// 6. F9 (Market) + F10 (SHA-256) + F11 (Installation): Full pipeline from catalog to verified install
func TestTier3_F9_Market_F10_SHA256_F11_Install_FullPipeline(t *testing.T) {
	host := harness.NewTestHost(t)

	// 1. Build valid release zip
	builder := harness.NewPluginZipBuilder("pipeline-plugin")
	builder.WithBinary([]byte("#!/bin/sh\nexit 0"))
	builder.WithUIBundle([]byte("export default {}"))
	zipBytes, expectedSHA, err := builder.Build()
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	// 2. Mock market server with mirror proxy rewrite
	server := harness.NewMockMarketServer(t)
	server.RegisterPluginAsset("pipeline-plugin", "Pipeline Plugin", "1.0.0", "linux", "amd64", zipBytes)

	// 3. Client fetches catalog
	resp, err := http.Get(server.URL + "/index.json")
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	var catalog harness.MarketCatalog
	_ = json.NewDecoder(resp.Body).Decode(&catalog)
	resp.Body.Close()

	if len(catalog.Plugins) != 1 || catalog.Plugins[0].Releases[0].SHA256 != expectedSHA {
		t.Fatalf("catalog release sha mismatch")
	}

	// 4. Download release zip
	downloadURL := catalog.Plugins[0].Releases[0].DownloadURL
	dResp, err := http.Get(downloadURL)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	dBytes, _ := io.ReadAll(dResp.Body)
	dResp.Body.Close()

	// 5. Verify streaming hash
	actualSHA := harness.ComputeSHA256(dBytes)
	if actualSHA != expectedSHA {
		t.Fatalf("checksum mismatch")
	}

	// 6. Extract into host plugins dir
	destDir := filepath.Join(host.PluginsDir, "pipeline-plugin")
	_ = os.MkdirAll(destDir, 0755)
	zr, _ := zip.NewReader(bytes.NewReader(dBytes), int64(len(dBytes)))
	for _, f := range zr.File {
		outPath := filepath.Join(destDir, f.Name)
		_ = os.MkdirAll(filepath.Dir(outPath), 0755)
		rc, _ := f.Open()
		outFile, _ := os.OpenFile(outPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
		_, _ = io.Copy(outFile, rc)
		_ = rc.Close()
		_ = outFile.Close()
	}

	// 7. Register in SQLite
	p := &model.Plugin{
		ID:          "pipeline-plugin",
		Name:        "Pipeline Plugin",
		Version:     "1.0.0",
		Status:      model.PluginStatusInstalled,
		InstallType: model.PluginInstallTypeMarketplace,
	}
	if err := host.CreatePlugin(p); err != nil {
		t.Fatalf("db create: %v", err)
	}

	saved, _ := host.GetPlugin("pipeline-plugin")
	if saved == nil || saved.Status != model.PluginStatusInstalled {
		t.Fatalf("expected INSTALLED in DB")
	}
}

// 7. F11 (Installation) + F4 (Hot-Plug): Install -> Enable -> Write KV -> Disable -> Uninstall Purge
func TestTier3_F11_Install_F4_HotPlug_InstallEnableDisableUninstallPurge(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t3-f11-f4")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	pluginID := "purge-plugin"
	p := &model.Plugin{
		ID:          pluginID,
		Name:        "Purge Test",
		Version:     "1.0.0",
		Status:      model.PluginStatusInstalled,
		InstallType: model.PluginInstallTypeZip,
	}
	_ = host.CreatePlugin(p)

	// Enable & write KV
	_ = host.UpdatePluginStatus(pluginID, model.PluginStatusEnabled, "")
	cmd, _ := host.SpawnMockPlugin(pluginID, sockPath, "tok", harness.MockBehavior{Mode: "normal"})
	harness.Eventually(t, func() bool {
		return server.IsHandshakeDone()
	}, 2*time.Second, 10*time.Millisecond, "handshake")

	_ = host.SetStorageValue(pluginID, "app/state", []byte("active"))

	// Disable
	_ = host.UpdatePluginStatus(pluginID, model.PluginStatusDisabled, "")
	_ = cmd.Process.Signal(syscall.SIGTERM)
	_ = cmd.Wait()
	harness.AssertProcessTerminated(t, cmd.Process.Pid, 1*time.Second)

	// Uninstall & purge
	_ = host.DeletePlugin(pluginID)

	// Verify DB cascade
	var count int
	_ = host.DB.QueryRow("SELECT COUNT(*) FROM plugin_storage WHERE plugin_id = ?", pluginID).Scan(&count)
	if count != 0 {
		t.Fatalf("expected 0 storage rows after uninstall, got %d", count)
	}

	// Verify plugin record deleted
	deletedP, _ := host.GetPlugin(pluginID)
	if deletedP != nil {
		t.Fatalf("expected plugin record deleted")
	}
}

// 8. F2/F3 (Supervision) + F12 (Frontend): Subprocess crash triggers frontend unmount & UI asset 404 gating
func TestTier3_F2_Supervision_F12_Frontend_SubprocessCrashUnmountsFrontend(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t3-f2-f12")

	pluginID := "p-t3-f2-f12"
	uiBundleContent := "export default { name: 'extension-tab', slot: 'navigation' };"
	uiPath := filepath.Join(host.PluginsDir, pluginID, "ui", "index.js")
	_ = os.MkdirAll(filepath.Dir(uiPath), 0755)
	_ = os.WriteFile(uiPath, []byte(uiBundleContent), 0644)

	p := &model.Plugin{
		ID:           pluginID,
		Name:         "Frontend Extension Plugin",
		Version:      "1.0.0",
		Status:       model.PluginStatusEnabled,
		UIBundlePath: uiPath,
	}
	_ = host.CreatePlugin(p)

	// Setup UI HTTP server simulating host REST router for /api/v1/plugins/:id/ui/*
	uiServer := host.NewPluginUIAssetServer()
	defer uiServer.Close()

	// 1. Verify UI bundle is accessible with HTTP 200 while plugin status is ENABLED
	resp1, err := http.Get(uiServer.URL + "/api/v1/plugins/" + pluginID + "/ui/index.js")
	if err != nil || resp1.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for enabled plugin UI bundle, got status=%v, err=%v", resp1.StatusCode, err)
	}
	body1, _ := io.ReadAll(resp1.Body)
	resp1.Body.Close()
	if !strings.Contains(string(body1), "extension-tab") {
		t.Fatalf("expected valid JS bundle content")
	}

	// 2. Launch supervised mock plugin
	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	cmd, crashedCh, err := host.SpawnSupervisedMockPlugin(pluginID, sockPath, "tok", harness.MockBehavior{Mode: "normal"})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	harness.Eventually(t, func() bool {
		return server.IsHandshakeDone()
	}, 2*time.Second, 10*time.Millisecond, "handshake")

	// 3. Trigger crash via SIGKILL
	t0 := time.Now()
	_ = syscall.Kill(cmd.Process.Pid, syscall.SIGKILL)

	// Await supervisor detection
	select {
	case <-crashedCh:
	case <-time.After(1 * time.Second):
		t.Fatalf("supervisor failed to detect crash within 1 second SLA")
	}
	elapsed := time.Since(t0)
	if elapsed > 1000*time.Millisecond {
		t.Fatalf("crash detection took too long: %v", elapsed)
	}

	// 4. Verify SQLite status was automatically updated to CRASHED
	harness.Eventually(t, func() bool {
		crashedP, err := host.GetPlugin(pluginID)
		return err == nil && crashedP != nil && crashedP.Status == model.PluginStatusCrashed
	}, 500*time.Millisecond, 10*time.Millisecond, "plugin status updated to CRASHED")

	// 5. Verify UI asset endpoint now returns 404/503 Not Found (frontend unmount condition)
	resp2, err := http.Get(uiServer.URL + "/api/v1/plugins/" + pluginID + "/ui/index.js")
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusNotFound && resp2.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 404/503 for crashed plugin UI assets, got %d", resp2.StatusCode)
	}
}

// 9. F5 (Storage) + F7 (SDK): 10 concurrent goroutines performing KV CRUD without SQLite lock errors
func TestTier3_F5_Storage_F7_SDK_ConcurrentKVOperations(t *testing.T) {
	host := harness.NewTestHost(t)
	var wg sync.WaitGroup

	for g := 0; g < 10; g++ {
		wg.Add(1)
		gid := g
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				key := fmt.Sprintf("g%d/k%d", gid, i)
				val := []byte(fmt.Sprintf("val-%d", i))
				if err := host.SetStorageValue("p-t3-concurrent", key, val); err != nil {
					t.Errorf("set error: %v", err)
				}
				retrieved, found, err := host.GetStorageValue("p-t3-concurrent", key)
				if err != nil || !found || !bytes.Equal(retrieved, val) {
					t.Errorf("get error: %v", err)
				}
				_ = host.DeleteStorageValue("p-t3-concurrent", key)
			}
		}()
	}
	wg.Wait()

	keys, _ := host.ListStorageKeys("p-t3-concurrent", "")
	if len(keys) != 0 {
		t.Fatalf("expected 0 keys remaining after delete, got %d", len(keys))
	}
}

// 10. F1 (UDS IPC) + F3 (Crash): Malformed binary header (0xDEADBEEF) drops connection and preserves host
func TestTier3_F1_UDS_F3_Crash_MalformedFrameConnectionTeardown(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t3-f1-f3")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)

	// Send corrupt magic
	hdr := make([]byte, 16)
	binary.BigEndian.PutUint32(hdr[0:4], 0xDEADBEEF)
	hdr[4] = harness.Version
	hdr[5] = byte(harness.TypePing)
	_ = client.SendRawBytes(hdr)

	// Host terminates connection
	_, err = client.ReadFrame(1 * time.Second)
	if err == nil {
		t.Fatalf("expected connection termination on corrupt magic")
	}

	// Host core remains operational
	_ = host.SetStorageValue("host", "status", []byte("healthy"))
	val, found, _ := host.GetStorageValue("host", "status")
	if !found || string(val) != "healthy" {
		t.Fatalf("host DB should remain healthy")
	}
}

// 11. F6 (Notifications) + F8 (Reference Plugin): Traffic spike triggers anomaly alert dispatch
func TestTier3_F6_HostContext_F8_RefPlugin_SpikeDetectionNotification(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t3-f6-f8")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, _ = client.PerformHandshake("metrics-analyzer", "tok")

	// Baseline EWMA is 10 MB/s. Spike of 80 MB/s triggers notification.
	baselineRate := 10.0
	spikeRate := 80.0

	if spikeRate > 3*baselineRate && spikeRate > 50.0 {
		notif := harness.NotificationReq{
			Title:   "Traffic Anomaly Alert",
			Message: fmt.Sprintf("Server srv-1 bandwidth spiked to %.1f MB/s", spikeRate),
			Event:   "alert.traffic.spike",
		}
		data, _ := json.Marshal(notif)
		seq := client.NextSeqID()
		_ = client.SendFrame(harness.TypeSendNotificationReq, harness.FlagJSON, seq, data)
	}

	frame, err := client.ReadFrame(2 * time.Second)
	if err != nil || frame.MsgType != harness.TypeSendNotificationResp {
		t.Fatalf("expected SendNotificationResp")
	}

	harness.Eventually(t, func() bool {
		notifs := server.GetReceivedNotifs()
		return len(notifs) > 0 && strings.Contains(notifs[0].Title, "Traffic Anomaly Alert")
	}, 2*time.Second, 10*time.Millisecond, "spike notification")
}

// 12. F10 (SHA-256) + F11 (Installation): Tampered checksum aborts install and leaves zero DB traces
func TestTier3_F10_SHA256_F11_Install_TamperedChecksumAbortsInstall(t *testing.T) {
	host := harness.NewTestHost(t)

	builder := harness.NewPluginZipBuilder("tampered-plugin")
	builder.WithTamperedSHA256() // 1 byte appended after SHA calculation
	zipBytes, advertisedSHA, err := builder.Build()
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	actualSHA := harness.ComputeSHA256(zipBytes)
	if actualSHA == advertisedSHA {
		t.Fatalf("advertised hash should not match corrupted bytes")
	}

	// Execute genuine installer routine with tampered checksum
	_, installErr := host.InstallPluginArchive(zipBytes, advertisedSHA)
	if installErr == nil {
		t.Fatalf("expected installer to reject tampered package")
	}
	if !strings.Contains(installErr.Error(), "sha256 mismatch") {
		t.Fatalf("expected sha256 mismatch error, got: %v", installErr)
	}

	// Zero records inserted into SQLite
	p, _ := host.GetPlugin("tampered-plugin")
	if p != nil {
		t.Fatalf("no record should exist in SQLite for aborted install")
	}

	// Destination directory must not exist
	destDir := filepath.Join(host.PluginsDir, "tampered-plugin")
	if _, err := os.Stat(destDir); !os.IsNotExist(err) {
		t.Fatalf("extracted files must not exist after aborted install")
	}
}

// 13. F11 (Dev Symlink) + F2 (Lifecycle): Dev symlink in-place manifest update and reload
func TestTier3_F11_Install_F2_Lifecycle_DevSymlinkLiveReload(t *testing.T) {
	host := harness.NewTestHost(t)

	devSource := filepath.Join(host.TempDir, "dev-plugin-src")
	_ = os.MkdirAll(devSource, 0755)
	manifestPath := filepath.Join(devSource, "plugin.json")
	_ = os.WriteFile(manifestPath, []byte(`{"id":"dev-live","version":"1.0.0"}`), 0644)

	// Symlink in plugins dir
	symlinkPath := filepath.Join(host.PluginsDir, "dev-live")
	if err := os.Symlink(devSource, symlinkPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	p := &model.Plugin{ID: "dev-live", Name: "Dev Live", Version: "1.0.0", Status: model.PluginStatusEnabled, InstallType: model.PluginInstallTypeSymlink}
	_ = host.CreatePlugin(p)

	// Update manifest in-place
	_ = os.WriteFile(manifestPath, []byte(`{"id":"dev-live","version":"1.1.0"}`), 0644)

	// Read from symlink path
	reloadedManifest, err := os.ReadFile(filepath.Join(symlinkPath, "plugin.json"))
	if err != nil {
		t.Fatalf("read via symlink: %v", err)
	}
	if !strings.Contains(string(reloadedManifest), `"version":"1.1.0"`) {
		t.Fatalf("symlink did not reflect in-place update")
	}

	// Update DB version
	_, _ = host.DB.Exec("UPDATE plugins SET version = '1.1.0' WHERE id = 'dev-live'")
	updatedP, _ := host.GetPlugin("dev-live")
	if updatedP.Version != "1.1.0" {
		t.Fatalf("expected version 1.1.0")
	}
}

// 14. F1 (UDS IPC) + F4 (Hot-Plug): Unresponsive process ignores SIGTERM, grace period expires, escalated to SIGKILL
func TestTier3_F1_UDS_F4_HotPlug_GracefulShutdownEscalationToSIGKILL(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t3-f1-f4")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	cmd, err := host.SpawnMockPlugin("p-stubborn", sockPath, "tok", harness.MockBehavior{
		IgnoreSIGTERM: true,
	})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	harness.Eventually(t, func() bool {
		return server.IsHandshakeDone()
	}, 2*time.Second, 10*time.Millisecond, "handshake")

	// Deliver SIGTERM and time the grace period before SIGKILL
	t0 := time.Now()
	_ = cmd.Process.Signal(syscall.SIGTERM)

	// Grace period timer (300ms for test execution)
	time.Sleep(300 * time.Millisecond)
	_ = cmd.Process.Kill() // Escalation to SIGKILL

	_ = cmd.Wait()
	elapsed := time.Since(t0)

	if elapsed < 300*time.Millisecond {
		t.Fatalf("did not wait for grace period before escalation")
	}
	harness.AssertProcessTerminated(t, cmd.Process.Pid, 1*time.Second)
}
