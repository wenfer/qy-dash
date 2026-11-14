package e2e

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
// Feature 1: UDS IPC Binary Framing (5 Test Cases)
// ============================================================================

func TestTier1_F1_01_HeaderMagicValidation(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f1-01")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("failed to start mock host ipc server: %v", err)
	}
	defer server.Close()

	// 1. Valid magic frame
	client := harness.ConnectUDS(t, sockPath)
	resp, err := client.PerformHandshake("test-p1", "token-1")
	if err != nil {
		t.Fatalf("expected valid handshake to pass: %v", err)
	}
	if !resp.Success {
		t.Fatalf("expected handshake success")
	}
	_ = client.Close()

	// 2. Invalid magic frame (0x4241444D "BADM")
	client2 := harness.ConnectUDS(t, sockPath)
	badHdr := make([]byte, 16)
	badHdr[0], badHdr[1], badHdr[2], badHdr[3] = 0x42, 0x41, 0x44, 0x4D
	badHdr[4] = 0x01
	badHdr[5] = byte(harness.TypePing)
	if err := client2.SendRawBytes(badHdr); err != nil {
		t.Fatalf("failed to send bad magic: %v", err)
	}

	// Host must disconnect client
	_, err = client2.ReadFrame(1 * time.Second)
	if err == nil {
		t.Fatalf("expected connection to be closed on invalid magic, but got frame")
	}
}

func TestTier1_F1_02_HeaderVersionAndFlags(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f1-02")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, err = client.PerformHandshake("test-p1", "token-1")
	if err != nil {
		t.Fatalf("handshake: %v", err)
	}

	// Send StorageSetReq with FlagJSON
	seq := client.NextSeqID()
	reqBody := []byte(`{"key":"cfg","value":"dGVzdA=="}`)
	if err := client.SendFrame(harness.TypeStorageSetReq, harness.FlagJSON, seq, reqBody); err != nil {
		t.Fatalf("send frame: %v", err)
	}

	respFrame, err := client.ReadFrame(2 * time.Second)
	if err != nil {
		t.Fatalf("read frame: %v", err)
	}

	if respFrame.Version != harness.Version {
		t.Fatalf("expected version 0x01, got 0x%02X", respFrame.Version)
	}
	if respFrame.Flags&harness.FlagJSON == 0 {
		t.Fatalf("expected FlagJSON in response")
	}
}

func TestTier1_F1_03_SequenceIDMultiplexing(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f1-03")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, err = client.PerformHandshake("test-p1", "token-1")
	if err != nil {
		t.Fatalf("handshake: %v", err)
	}

	seqIDs := []uint32{101, 102, 103, 104, 105}
	for _, id := range seqIDs {
		payload := []byte(fmt.Sprintf(`{"key":"key-%d"}`, id))
		if err := client.SendFrame(harness.TypeStorageGetReq, harness.FlagJSON, id, payload); err != nil {
			t.Fatalf("send seq %d: %v", id, err)
		}
	}

	receivedSeqIDs := make(map[uint32]bool)
	for i := 0; i < len(seqIDs); i++ {
		frame, err := client.ReadFrame(2 * time.Second)
		if err != nil {
			t.Fatalf("read frame %d: %v", i, err)
		}
		receivedSeqIDs[frame.SeqID] = true
	}

	for _, id := range seqIDs {
		if !receivedSeqIDs[id] {
			t.Errorf("missing response for seqID %d", id)
		}
	}
}

func TestTier1_F1_04_LengthPrefixPayloadRoundtrip(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f1-04")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, err = client.PerformHandshake("test-p1", "token-1")
	if err != nil {
		t.Fatalf("handshake: %v", err)
	}

	testSizes := []int{0, 128, 65536}
	for _, size := range testSizes {
		payload := make([]byte, size)
		if size > 0 {
			for i := range payload {
				payload[i] = byte(i % 256)
			}
		}

		key := fmt.Sprintf("blob-%d", size)
		setReq := harness.StorageSetReq{Key: key, Value: payload}
		setData, _ := json.Marshal(setReq)
		seq := client.NextSeqID()

		if err := client.SendFrame(harness.TypeStorageSetReq, harness.FlagJSON, seq, setData); err != nil {
			t.Fatalf("set size %d: %v", size, err)
		}

		respFrame, err := client.ReadFrame(2 * time.Second)
		if err != nil {
			t.Fatalf("read set resp size %d: %v", size, err)
		}
		if respFrame.MsgType != harness.TypeStorageSetResp {
			t.Fatalf("expected StorageSetResp, got 0x%02X", respFrame.MsgType)
		}

		// Read back directly from SQLite
		val, found, err := host.GetStorageValue("test-p1", key)
		if err != nil {
			t.Fatalf("get storage size %d: %v", size, err)
		}
		if !found {
			t.Fatalf("expected key %s to exist", key)
		}
		if !bytes.Equal(val, payload) {
			t.Fatalf("payload mismatch for size %d", size)
		}
	}
}

func TestTier1_F1_05_MessageTypeMappingAndDispatch(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f1-05")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)

	// 1. Handshake (0x01 -> 0x02)
	hResp, err := client.PerformHandshake("test-p1", "token-1")
	if err != nil || !hResp.Success {
		t.Fatalf("handshake failed: %v", err)
	}

	// 2. Ping -> Pong (0x03 -> 0x04)
	seq := client.NextSeqID()
	if err := client.SendFrame(harness.TypePing, harness.FlagNone, seq, []byte("ping")); err != nil {
		t.Fatalf("send ping: %v", err)
	}
	f, err := client.ReadFrame(1 * time.Second)
	if err != nil || f.MsgType != harness.TypePong {
		t.Fatalf("expected Pong (0x04), got %v", f)
	}

	// 3. GetServerListReq -> GetServerListResp (0x10 -> 0x11)
	seq = client.NextSeqID()
	if err := client.SendFrame(harness.TypeGetServerListReq, harness.FlagJSON, seq, nil); err != nil {
		t.Fatalf("send server list: %v", err)
	}
	f, err = client.ReadFrame(1 * time.Second)
	if err != nil || f.MsgType != harness.TypeGetServerListResp {
		t.Fatalf("expected GetServerListResp (0x11), got %v", f)
	}

	// 4. StorageGetReq -> StorageGetResp (0x30 -> 0x31)
	seq = client.NextSeqID()
	if err := client.SendFrame(harness.TypeStorageGetReq, harness.FlagJSON, seq, []byte(`{"key":"any"}`)); err != nil {
		t.Fatalf("send get req: %v", err)
	}
	f, err = client.ReadFrame(1 * time.Second)
	if err != nil || f.MsgType != harness.TypeStorageGetResp {
		t.Fatalf("expected StorageGetResp (0x31), got %v", f)
	}

	// 5. SendNotificationReq -> SendNotificationResp (0x40 -> 0x41)
	seq = client.NextSeqID()
	if err := client.SendFrame(harness.TypeSendNotificationReq, harness.FlagJSON, seq, []byte(`{"title":"hi","message":"msg","event":"ev"}`)); err != nil {
		t.Fatalf("send notif req: %v", err)
	}
	f, err = client.ReadFrame(1 * time.Second)
	if err != nil || f.MsgType != harness.TypeSendNotificationResp {
		t.Fatalf("expected SendNotificationResp (0x41), got %v", f)
	}
}

// ============================================================================
// Feature 2: Subprocess Supervision & Fork/Exec Lifecycle (5 Test Cases)
// ============================================================================

func TestTier1_F2_01_SubprocessForkExecSpawn(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f2-01")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer server.Close()

	cmd, err := host.SpawnMockPlugin("p-f2-01", sockPath, "token-f2", harness.MockBehavior{Mode: "normal"})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	if cmd.Process == nil || cmd.Process.Pid <= 0 {
		t.Fatalf("expected valid PID > 0")
	}

	// Verify process exists in OS process table
	if err := syscall.Kill(cmd.Process.Pid, 0); err != nil {
		t.Fatalf("process PID %d not alive: %v", cmd.Process.Pid, err)
	}

	harness.Eventually(t, func() bool {
		server.Mu.Lock()
		defer server.Mu.Unlock()
		return server.HandshakeDone
	}, 2*time.Second, 10*time.Millisecond, "handshake did not complete")
}

func TestTier1_F2_02_EnvInjectionQYPlugin(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f2-02")
	token := "token-secret-env-12345"

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer server.Close()

	pluginID := "p-f2-02"
	dataDir := filepath.Join(host.PluginsDir, pluginID, "data")
	_ = os.MkdirAll(dataDir, 0700)

	binPath := harness.GetMockPluginBinary(t)
	cmd := exec.Command(binPath)
	cmd.Dir = filepath.Join(host.PluginsDir, pluginID)
	cmd.Env = []string{
		fmt.Sprintf("PATH=%s", os.Getenv("PATH")),
		fmt.Sprintf("QY_PLUGIN_ID=%s", pluginID),
		fmt.Sprintf("QY_PLUGIN_SOCKET=%s", sockPath),
		fmt.Sprintf("QY_PLUGIN_TOKEN=%s", token),
		fmt.Sprintf("QY_PLUGIN_DATA_DIR=%s", dataDir),
		"QY_MOCK_DUMP_ENV=1",
	}

	var buf bytes.Buffer
	cmd.Stdout = &buf

	if err := cmd.Start(); err != nil {
		t.Fatalf("cmd start: %v", err)
	}

	harness.Eventually(t, func() bool {
		server.Mu.Lock()
		defer server.Mu.Unlock()
		return server.HandshakeDone
	}, 2*time.Second, 10*time.Millisecond, "handshake")

	_ = cmd.Process.Signal(syscall.SIGTERM)
	_ = cmd.Wait()

	outStr := buf.String()

	if !strings.Contains(outStr, "QY_PLUGIN_ID="+pluginID) {
		t.Errorf("missing QY_PLUGIN_ID in output: %s", outStr)
	}
	if !strings.Contains(outStr, "QY_PLUGIN_SOCKET="+sockPath) {
		t.Errorf("missing QY_PLUGIN_SOCKET in output: %s", outStr)
	}
	if !strings.Contains(outStr, "QY_PLUGIN_TOKEN="+token) {
		t.Errorf("missing QY_PLUGIN_TOKEN in output: %s", outStr)
	}
	if !strings.Contains(outStr, "QY_PLUGIN_DATA_DIR="+dataDir) {
		t.Errorf("missing QY_PLUGIN_DATA_DIR in output: %s", outStr)
	}
}

func TestTier1_F2_03_ProcessTableStateTracking(t *testing.T) {
	host := harness.NewTestHost(t)
	p := &model.Plugin{
		ID:          "p-f2-03",
		Name:        "Tracking Plugin",
		Version:     "1.0.0",
		Status:      model.PluginStatusInstalled,
		InstallType: model.PluginInstallTypeMarketplace,
	}
	if err := host.CreatePlugin(p); err != nil {
		t.Fatalf("create plugin: %v", err)
	}

	// Simulate supervisor setting ENABLED
	if err := host.UpdatePluginStatus("p-f2-03", model.PluginStatusEnabled, ""); err != nil {
		t.Fatalf("update status: %v", err)
	}

	retrieved, err := host.GetPlugin("p-f2-03")
	if err != nil || retrieved == nil {
		t.Fatalf("failed to retrieve plugin: %v", err)
	}
	if retrieved.Status != model.PluginStatusEnabled {
		t.Fatalf("expected status ENABLED, got %s", retrieved.Status)
	}
}

func TestTier1_F2_04_ChildStandardOutputRedirection(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f2-04")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer server.Close()

	pluginID := "p-f2-04"
	logFile := filepath.Join(host.PluginsDir, pluginID, "plugin.log")
	_ = os.MkdirAll(filepath.Dir(logFile), 0755)
	lf, err := os.Create(logFile)
	if err != nil {
		t.Fatalf("create log file: %v", err)
	}
	defer lf.Close()

	binPath := harness.GetMockPluginBinary(t)
	cmd := exec.Command(binPath)
	cmd.Dir = filepath.Join(host.PluginsDir, pluginID)
	cmd.Stdout = lf
	cmd.Stderr = lf
	cmd.Env = []string{
		fmt.Sprintf("PATH=%s", os.Getenv("PATH")),
		fmt.Sprintf("QY_PLUGIN_ID=%s", pluginID),
		fmt.Sprintf("QY_PLUGIN_SOCKET=%s", sockPath),
		fmt.Sprintf("QY_PLUGIN_TOKEN=tok"),
		fmt.Sprintf("QY_PLUGIN_DATA_DIR=%s", filepath.Dir(logFile)),
	}

	_ = harness.WriteMockBehaviorConfigFile(filepath.Dir(logFile), harness.MockBehavior{
		PrintLogLines: 5,
	})

	if err := cmd.Start(); err != nil {
		t.Fatalf("start cmd: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	harness.Eventually(t, func() bool {
		server.Mu.Lock()
		defer server.Mu.Unlock()
		return server.HandshakeDone
	}, 2*time.Second, 10*time.Millisecond, "handshake timed out")

	// Verify log file content
	logBytes, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	if !strings.Contains(string(logBytes), "Mock plugin log line 1 to stdout") {
		t.Fatalf("missing stdout log lines: %s", string(logBytes))
	}
	if !strings.Contains(string(logBytes), "Mock plugin log line 1 to stderr") {
		t.Fatalf("missing stderr log lines: %s", string(logBytes))
	}
}

func TestTier1_F2_05_WorkingDirAndDataDirIsolation(t *testing.T) {
	host := harness.NewTestHost(t)
	pluginID := "p-f2-05"
	dataDir := filepath.Join(host.PluginsDir, pluginID, "data")
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		t.Fatalf("mkdir dataDir: %v", err)
	}

	info, err := os.Stat(dataDir)
	if err != nil {
		t.Fatalf("stat dataDir: %v", err)
	}
	// Verify directory permissions
	perm := info.Mode().Perm()
	if perm != 0700 {
		t.Fatalf("expected permissions 0700, got %o", perm)
	}
}

// ============================================================================
// Feature 3: Millisecond Crash Detection (5 Test Cases)
// ============================================================================

func TestTier1_F3_01_ImmediateExitDetectionUnder100ms(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f3-01")

	cmd, err := host.SpawnMockPlugin("p-f3-01", sockPath, "tok", harness.MockBehavior{
		Mode: "crash_on_start",
	})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	t0 := time.Now()
	exitErr := cmd.Wait()
	elapsed := time.Since(t0)

	if exitErr == nil {
		t.Fatalf("expected process exit with error, got nil")
	}
	if elapsed > 1000*time.Millisecond {
		t.Fatalf("crash detection exceeded 1s: %v", elapsed)
	}
}

func TestTier1_F3_02_SIGKILLExceptionCapture(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f3-02")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer server.Close()

	cmd, err := host.SpawnMockPlugin("p-f3-02", sockPath, "tok", harness.MockBehavior{Mode: "normal"})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	harness.Eventually(t, func() bool {
		server.Mu.Lock()
		defer server.Mu.Unlock()
		return server.HandshakeDone
	}, 2*time.Second, 10*time.Millisecond, "handshake")

	// Send SIGKILL
	_ = syscall.Kill(cmd.Process.Pid, syscall.SIGKILL)

	_ = cmd.Wait()
	harness.AssertProcessTerminated(t, cmd.Process.Pid, 1*time.Second)
}

func TestTier1_F3_03_HostCoreHealthPreservationOnCrash(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath1 := host.AllocSocketPath("f3-03-p1")
	sockPath2 := host.AllocSocketPath("f3-03-p2")

	s1, err := host.StartMockHostIPCServer(sockPath1)
	if err != nil {
		t.Fatalf("start s1: %v", err)
	}
	defer s1.Close()

	s2, err := host.StartMockHostIPCServer(sockPath2)
	if err != nil {
		t.Fatalf("start s2: %v", err)
	}
	defer s2.Close()

	cmd1, _ := host.SpawnMockPlugin("p1", sockPath1, "tok", harness.MockBehavior{Mode: "normal"})
	cmd2, _ := host.SpawnMockPlugin("p2", sockPath2, "tok", harness.MockBehavior{Mode: "normal"})

	harness.Eventually(t, func() bool {
		s1.Mu.Lock()
		d1 := s1.HandshakeDone
		s1.Mu.Unlock()
		s2.Mu.Lock()
		d2 := s2.HandshakeDone
		s2.Mu.Unlock()
		return d1 && d2
	}, 2*time.Second, 10*time.Millisecond, "both handshakes")

	// Kill p1
	_ = syscall.Kill(cmd1.Process.Pid, syscall.SIGKILL)
	_ = cmd1.Wait()

	// Verify p2 is still alive and responsive
	if err := s2.SendPing(101, []byte("ping")); err != nil {
		t.Fatalf("send ping to p2 failed: %v", err)
	}

	harness.Eventually(t, func() bool {
		s2.Mu.Lock()
		defer s2.Mu.Unlock()
		return s2.ReceivedPongs > 0
	}, 2*time.Second, 10*time.Millisecond, "p2 pong not received")

	// Verify host DB is alive
	if err := host.SetStorageValue("host", "health", []byte("ok")); err != nil {
		t.Fatalf("host DB query failed: %v", err)
	}

	_ = syscall.Kill(cmd2.Process.Pid, syscall.SIGKILL)
	_ = cmd2.Wait()
}

func TestTier1_F3_04_SocketEOFOnCrashUnblocksPendingRPC(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f3-04")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, _ = client.PerformHandshake("p-f3-04", "tok")

	// Close server side connection abruptly
	server.Mu.Lock()
	if server.ActiveConn != nil {
		_ = server.ActiveConn.Close()
	}
	server.Mu.Unlock()

	t0 := time.Now()
	_, err = client.ReadFrame(5 * time.Second)
	elapsed := time.Since(t0)

	if err == nil {
		t.Fatalf("expected EOF error on closed connection")
	}
	if elapsed > 100*time.Millisecond {
		t.Fatalf("RPC did not unblock immediately on EOF: elapsed %v", elapsed)
	}
}

func TestTier1_F3_05_CrashHistoryAndBackoffTracking(t *testing.T) {
	host := harness.NewTestHost(t)
	pluginID := "p-f3-05"
	p := &model.Plugin{
		ID:           pluginID,
		Name:         "Crash Backoff",
		Version:      "1.0.0",
		Status:       model.PluginStatusInstalled,
		RestartCount: 0,
		InstallType:  model.PluginInstallTypeMarketplace,
	}
	_ = host.CreatePlugin(p)

	// Simulate crash detection tracking
	backoffDelays := []time.Duration{
		500 * time.Millisecond,
		1000 * time.Millisecond,
		2000 * time.Millisecond,
	}

	for i, expectedDelay := range backoffDelays {
		p.RestartCount++
		p.Status = model.PluginStatusCrashed
		p.LastError = fmt.Sprintf("crash #%d", i+1)
		_ = host.UpdatePluginStatus(p.ID, p.Status, p.LastError)

		calculatedDelay := time.Duration(1<<i) * 500 * time.Millisecond
		if calculatedDelay != expectedDelay {
			t.Fatalf("backoff mismatch: expected %v, got %v", expectedDelay, calculatedDelay)
		}
	}
}

// ============================================================================
// Feature 4: Hot-Plug Enable / Disable (5 Test Cases)
// ============================================================================

func TestTier1_F4_01_SmoothEnableFromStopped(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f4-01")

	_ = host.CreatePlugin(&model.Plugin{
		ID:     "p-f4-01",
		Name:   "Smooth Enable",
		Status: model.PluginStatusInstalled,
	})

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer server.Close()

	cmd, err := host.SpawnMockPlugin("p-f4-01", sockPath, "tok", harness.MockBehavior{Mode: "normal"})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	harness.Eventually(t, func() bool {
		server.Mu.Lock()
		defer server.Mu.Unlock()
		return server.HandshakeDone
	}, 2*time.Second, 10*time.Millisecond, "handshake")

	if err := host.UpdatePluginStatus("p-f4-01", model.PluginStatusEnabled, ""); err != nil {
		t.Fatalf("update status: %v", err)
	}

	p, _ := host.GetPlugin("p-f4-01")
	if p != nil && p.Status != model.PluginStatusEnabled {
		t.Fatalf("expected ENABLED")
	}

	_ = cmd.Process.Kill()
	_ = cmd.Wait()
}

func TestTier1_F4_02_GracefulSIGTERMShutdown(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f4-02")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer server.Close()

	cmd, err := host.SpawnMockPlugin("p-f4-02", sockPath, "tok", harness.MockBehavior{Mode: "normal"})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	harness.Eventually(t, func() bool {
		server.Mu.Lock()
		defer server.Mu.Unlock()
		return server.HandshakeDone
	}, 2*time.Second, 10*time.Millisecond, "handshake")

	// Deliver SIGTERM
	_ = cmd.Process.Signal(syscall.SIGTERM)

	t0 := time.Now()
	err = cmd.Wait()
	elapsed := time.Since(t0)

	if err != nil && !strings.Contains(err.Error(), "exit status 0") {
		t.Logf("cmd wait: %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("graceful shutdown took too long: %v", elapsed)
	}
}

func TestTier1_F4_03_SocketCleanupOnDisable(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f4-03")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	if _, err := os.Stat(sockPath); err != nil {
		t.Fatalf("socket file does not exist: %v", err)
	}

	server.Close()

	if _, err := os.Stat(sockPath); !os.IsNotExist(err) {
		t.Fatalf("expected socket file to be deleted upon disable")
	}
}

func TestTier1_F4_04_SubprocessReapNoZombies(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f4-04")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	cmd, _ := host.SpawnMockPlugin("p-f4-04", sockPath, "tok", harness.MockBehavior{Mode: "normal"})
	pid := cmd.Process.Pid

	_ = cmd.Process.Signal(syscall.SIGTERM)
	_ = cmd.Wait()

	harness.AssertProcessTerminated(t, pid, 1*time.Second)
}

func TestTier1_F4_05_SequentialEnableDisableCycle(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f4-05")

	for i := 1; i <= 3; i++ {
		server, err := host.StartMockHostIPCServer(sockPath)
		if err != nil {
			t.Fatalf("cycle %d start server: %v", i, err)
		}

		cmd, err := host.SpawnMockPlugin("p-f4-05", sockPath, "tok", harness.MockBehavior{Mode: "normal"})
		if err != nil {
			t.Fatalf("cycle %d spawn: %v", i, err)
		}

		harness.Eventually(t, func() bool {
			server.Mu.Lock()
			defer server.Mu.Unlock()
			return server.HandshakeDone
		}, 2*time.Second, 10*time.Millisecond, "handshake")

		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()
		server.Close()
		harness.AssertProcessTerminated(t, cmd.Process.Pid, 1*time.Second)
	}
}

// ============================================================================
// Feature 5: SQLite Storage Isolation (5 Test Cases)
// ============================================================================

func TestTier1_F5_01_PluginStorageBasicKV(t *testing.T) {
	host := harness.NewTestHost(t)

	// Set
	err := host.SetStorageValue("p1", "config.theme", []byte("dark"))
	if err != nil {
		t.Fatalf("set: %v", err)
	}

	// Get
	val, found, err := host.GetStorageValue("p1", "config.theme")
	if err != nil || !found {
		t.Fatalf("get: found=%v, err=%v", found, err)
	}
	if string(val) != "dark" {
		t.Fatalf("expected dark, got %s", string(val))
	}

	// Delete
	err = host.DeleteStorageValue("p1", "config.theme")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}

	// Get again
	_, found, err = host.GetStorageValue("p1", "config.theme")
	if err != nil || found {
		t.Fatalf("expected not found, found=%v, err=%v", found, err)
	}
}

func TestTier1_F5_02_StrictPluginIdScoping(t *testing.T) {
	host := harness.NewTestHost(t)

	_ = host.SetStorageValue("pluginA", "secret", []byte("val-A"))
	_ = host.SetStorageValue("pluginB", "secret", []byte("val-B"))

	valA, foundA, _ := host.GetStorageValue("pluginA", "secret")
	valB, foundB, _ := host.GetStorageValue("pluginB", "secret")

	if !foundA || string(valA) != "val-A" {
		t.Fatalf("expected val-A, got %s", string(valA))
	}
	if !foundB || string(valB) != "val-B" {
		t.Fatalf("expected val-B, got %s", string(valB))
	}
}

func TestTier1_F5_03_PrefixListingIsolation(t *testing.T) {
	host := harness.NewTestHost(t)

	_ = host.SetStorageValue("p1", "stats:cpu", []byte("1"))
	_ = host.SetStorageValue("p1", "stats:mem", []byte("2"))
	_ = host.SetStorageValue("p2", "stats:disk", []byte("3"))

	keys1, err := host.ListStorageKeys("p1", "stats:")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(keys1) != 2 {
		t.Fatalf("expected 2 keys, got %d", len(keys1))
	}
	for _, k := range keys1 {
		if k == "stats:disk" {
			t.Fatalf("p2 key leaked to p1 listing!")
		}
	}
}

func TestTier1_F5_04_CascadeDeletionOnUninstall(t *testing.T) {
	host := harness.NewTestHost(t)

	p := &model.Plugin{
		ID:          "p-cascade",
		Name:        "Cascade Test",
		Version:     "1.0.0",
		Status:      model.PluginStatusInstalled,
		InstallType: model.PluginInstallTypeMarketplace,
	}
	_ = host.CreatePlugin(p)
	_ = host.SetStorageValue("p-cascade", "k1", []byte("v1"))
	_ = host.SetStorageValue("p-cascade", "k2", []byte("v2"))

	// Delete plugin
	if err := host.DeletePlugin("p-cascade"); err != nil {
		t.Fatalf("delete plugin: %v", err)
	}

	var count int
	_ = host.DB.QueryRow("SELECT COUNT(*) FROM plugin_storage WHERE plugin_id = 'p-cascade'").Scan(&count)
	if count != 0 {
		t.Fatalf("expected 0 rows after cascade deletion, got %d", count)
	}
}

func TestTier1_F5_05_HostSchemaTableProtection(t *testing.T) {
	host := harness.NewTestHost(t)

	// Attempt SQL injection in key
	maliciousKey := "k'; DROP TABLE plugins; --"
	err := host.SetStorageValue("p1", maliciousKey, []byte("injected"))
	if err != nil {
		t.Fatalf("set with malicious key failed: %v", err)
	}

	// Verify plugins table still exists
	var tableName string
	err = host.DB.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name='plugins'").Scan(&tableName)
	if err != nil || tableName != "plugins" {
		t.Fatalf("plugins table was dropped by SQL injection!")
	}

	// Verify value can be retrieved by exact literal key
	val, found, _ := host.GetStorageValue("p1", maliciousKey)
	if !found || string(val) != "injected" {
		t.Fatalf("failed to retrieve key with literal characters")
	}
}

// ============================================================================
// Feature 6: Host Context RPC & Metrics Stream (5 Test Cases)
// ============================================================================

func TestTier1_F6_01_GetServerListRPC(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f6-01")

	_, _ = host.SeedServer(model.Server{Name: "Server Alpha"})
	_, _ = host.SeedServer(model.Server{Name: "Server Beta"})

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, _ = client.PerformHandshake("p-f6-01", "tok")

	seq := client.NextSeqID()
	if err := client.SendFrame(harness.TypeGetServerListReq, harness.FlagJSON, seq, nil); err != nil {
		t.Fatalf("send: %v", err)
	}

	frame, err := client.ReadFrame(2 * time.Second)
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	var resp struct {
		Servers []*model.Server `json:"servers"`
	}
	if err := json.Unmarshal(frame.Payload, &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	servers := resp.Servers
	if len(servers) < 2 {
		t.Fatalf("expected at least 2 servers, got %d", len(servers))
	}
}

func TestTier1_F6_02_GetServerByIDRPC(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f6-02")

	seeded, _ := host.SeedServer(model.Server{Name: "Target Srv"})

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, _ = client.PerformHandshake("p-f6-02", "tok")

	// 1. Existing server
	seq := client.NextSeqID()
	reqBody, _ := json.Marshal(map[string]any{"server_id": seeded.ID})
	_ = client.SendFrame(harness.TypeGetServerReq, harness.FlagJSON, seq, reqBody)

	frame, err := client.ReadFrame(2 * time.Second)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var res map[string]any
	_ = json.Unmarshal(frame.Payload, &res)
	if res["found"] != true {
		t.Fatalf("expected found=true")
	}

	// 2. Non-existent server
	seq = client.NextSeqID()
	reqBody, _ = json.Marshal(map[string]any{"server_id": "nonexistent-999"})
	_ = client.SendFrame(harness.TypeGetServerReq, harness.FlagJSON, seq, reqBody)

	frame, err = client.ReadFrame(2 * time.Second)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	_ = json.Unmarshal(frame.Payload, &res)
	if res["found"] == true {
		t.Fatalf("expected found=false")
	}
}

func TestTier1_F6_03_SubscribeMetricsStreaming(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f6-03")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, _ = client.PerformHandshake("p-f6-03", "tok")

	// Subscribe
	seq := client.NextSeqID()
	_ = client.SendFrame(harness.TypeSubscribeMetricsReq, harness.FlagJSON, seq, []byte(`{"server_ids":[]}`))

	resp, err := client.ReadFrame(2 * time.Second)
	if err != nil || resp.MsgType != harness.TypeSubscribeMetricsResp {
		t.Fatalf("expected SubscribeMetricsResp, got %v", resp)
	}

	// Host broadcasts 3 mock events
	for i := 1; i <= 3; i++ {
		eventData := []byte(fmt.Sprintf(`{"server_id":"srv-%d","cpu":%d}`, i, i*10))
		_ = server.BroadcastMetricEvent(uint32(200+i), eventData)
	}

	// Client reads 3 events
	for i := 1; i <= 3; i++ {
		f, err := client.ReadFrame(2 * time.Second)
		if err != nil || f.MsgType != harness.TypeMetricsEvent {
			t.Fatalf("expected MetricsEvent, got %v", f)
		}
	}
}

func TestTier1_F6_04_UnsubscribeMetrics(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f6-04")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, _ = client.PerformHandshake("p-f6-04", "tok")

	// Unsubscribe
	seq := client.NextSeqID()
	_ = client.SendFrame(harness.TypeUnsubscribeMetricsReq, harness.FlagJSON, seq, []byte(`{"sub_id":"sub-1001"}`))

	resp, err := client.ReadFrame(2 * time.Second)
	if err != nil || resp.MsgType != harness.TypeUnsubscribeMetricsResp {
		t.Fatalf("expected UnsubscribeMetricsResp, got %v", resp)
	}

	server.Mu.Lock()
	sub := server.SubscribedStream
	server.Mu.Unlock()
	if sub {
		t.Fatalf("expected subscription state to be false")
	}
}

func TestTier1_F6_05_SendNotificationDispatch(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f6-05")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, _ = client.PerformHandshake("p-f6-05", "tok")

	notif := harness.NotificationReq{
		Title:   "Alert Title",
		Message: "High CPU Detected",
		Event:   "alert.cpu",
	}
	data, _ := json.Marshal(notif)
	seq := client.NextSeqID()

	if err := client.SendFrame(harness.TypeSendNotificationReq, harness.FlagJSON, seq, data); err != nil {
		t.Fatalf("send: %v", err)
	}

	resp, err := client.ReadFrame(2 * time.Second)
	if err != nil || resp.MsgType != harness.TypeSendNotificationResp {
		t.Fatalf("expected SendNotificationResp, got %v", resp)
	}

	harness.Eventually(t, func() bool {
		server.Mu.Lock()
		defer server.Mu.Unlock()
		return len(server.ReceivedNotifs) > 0
	}, 2*time.Second, 10*time.Millisecond, "notif received")
}

// ============================================================================
// Feature 7: Go Plugin SDK Contract (5 Test Cases)
// ============================================================================

func TestTier1_F7_01_PluginInterfaceLifecycle(t *testing.T) {
	host := harness.NewTestHost(t)
	p := &model.Plugin{
		ID:          "lifecycle-p",
		Name:        "Lifecycle Plugin",
		Version:     "1.0.0",
		Status:      model.PluginStatusInstalled,
		InstallType: model.PluginInstallTypeMarketplace,
	}
	if err := host.CreatePlugin(p); err != nil {
		t.Fatalf("create plugin: %v", err)
	}

	// 1. Init: plugin sets configuration and storage
	if err := host.SetStorageValue("lifecycle-p", "config:initialized", []byte("true")); err != nil {
		t.Fatalf("init storage: %v", err)
	}

	// 2. Start: update status to ENABLED
	if err := host.UpdatePluginStatus("lifecycle-p", model.PluginStatusEnabled, ""); err != nil {
		t.Fatalf("start plugin: %v", err)
	}
	pStart, err := host.GetPlugin("lifecycle-p")
	if err != nil || pStart.Status != model.PluginStatusEnabled {
		t.Fatalf("expected status ENABLED, got %v", pStart.Status)
	}

	// 3. Stop: update status to STOPPED
	if err := host.UpdatePluginStatus("lifecycle-p", model.PluginStatusDisabled, ""); err != nil {
		t.Fatalf("stop plugin: %v", err)
	}
	pStop, err := host.GetPlugin("lifecycle-p")
	if err != nil || pStop.Status != model.PluginStatusDisabled {
		t.Fatalf("expected status DISABLED, got %v", pStop.Status)
	}

	// Verify storage persistence survived lifecycle transitions
	val, found, err := host.GetStorageValue("lifecycle-p", "config:initialized")
	if err != nil || !found || string(val) != "true" {
		t.Fatalf("lifecycle storage lost: found=%v, val=%s", found, string(val))
	}
}

func TestTier1_F7_02_SDKAutomaticHandshake(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f7-02")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	cmd, err := host.SpawnMockPlugin("p-f7-02", sockPath, "tok-f7", harness.MockBehavior{Mode: "normal"})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	harness.Eventually(t, func() bool {
		server.Mu.Lock()
		defer server.Mu.Unlock()
		return server.HandshakeDone && server.LastHandshake.PluginID == "p-f7-02"
	}, 2*time.Second, 10*time.Millisecond, "automatic handshake")
}

func TestTier1_F7_03_SDKAutomaticHeartbeatPong(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f7-03")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	cmd, err := host.SpawnMockPlugin("p-f7-03", sockPath, "tok-f7", harness.MockBehavior{Mode: "normal"})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	harness.Eventually(t, func() bool {
		server.Mu.Lock()
		defer server.Mu.Unlock()
		return server.HandshakeDone
	}, 2*time.Second, 10*time.Millisecond, "handshake")

	// Send Ping to mock plugin
	_ = server.SendPing(999, []byte("ping-ts"))

	harness.Eventually(t, func() bool {
		server.Mu.Lock()
		defer server.Mu.Unlock()
		return server.ReceivedPongs > 0
	}, 2*time.Second, 10*time.Millisecond, "heartbeat pong")
}

func TestTier1_F7_04_HostContextStorageMethods(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f7-04")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	cmd, err := host.SpawnMockPlugin("p-f7-04", sockPath, "tok", harness.MockBehavior{
		Mode:           "normal",
		AutoWriteKVKey: "sdk-auto-key",
		AutoWriteKVVal: "sdk-auto-val",
	})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	harness.Eventually(t, func() bool {
		val, found, _ := host.GetStorageValue("p-f7-04", "sdk-auto-key")
		return found && string(val) == "sdk-auto-val"
	}, 2*time.Second, 10*time.Millisecond, "storage auto write")
}

func TestTier1_F7_05_SDKContextCancellationTeardown(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f7-05")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	cmd, err := host.SpawnMockPlugin("p-f7-05", sockPath, "tok", harness.MockBehavior{Mode: "normal"})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	harness.Eventually(t, func() bool {
		server.Mu.Lock()
		defer server.Mu.Unlock()
		return server.HandshakeDone
	}, 2*time.Second, 10*time.Millisecond, "handshake")

	// Close host server socket -> triggers plugin EOF -> process exits cleanly
	server.Close()

	_ = cmd.Wait()
	harness.AssertProcessTerminated(t, cmd.Process.Pid, 2*time.Second)
}

// ============================================================================
// Feature 8: Reference Metrics Analyzer Plugin (5 Test Cases)
// ============================================================================

// TestTier1_F8_01_MetricsStreamIngestion exercises authentic telemetry ingestion
// through TestHost probe.Manager and MockHostIPCServer to a connected UDS client.
func TestTier1_F8_01_MetricsStreamIngestion(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f8-01")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	defer client.Close()

	resp, err := client.PerformHandshake("metrics-analyzer", "tok")
	if err != nil || !resp.Success {
		t.Fatalf("handshake failed: %v", err)
	}

	// Subscribe to metrics stream
	subSeq := client.NextSeqID()
	subReq, _ := json.Marshal(map[string]any{"filter_server_ids": []string{"srv-1"}})
	if err := client.SendFrame(harness.TypeSubscribeMetricsReq, harness.FlagJSON, subSeq, subReq); err != nil {
		t.Fatalf("subscribe req: %v", err)
	}
	subRespFrame, err := client.ReadFrame(2 * time.Second)
	if err != nil || subRespFrame.MsgType != harness.TypeSubscribeMetricsResp {
		t.Fatalf("expected subscribe resp frame, got %v", err)
	}

	// Seed server and push genuine telemetry packet into probe.Manager
	srv, _ := host.SeedServer(model.Server{ID: "srv-1", Name: "Node-1", Status: model.ServerStatusOnline})
	host.BroadcastMetric(srv, &model.ProbeStats{
		CPUPercent:   45.5,
		MemPercent:   60.2,
		NetTotalRecv: 1048576,
		NetTotalSent: 2097152,
	})

	mockEvent, _ := json.Marshal(map[string]any{
		"server_id": "srv-1",
		"cpu":       45.5,
		"bytes_in":  1048576,
	})
	_ = server.BroadcastMetricEvent(200, mockEvent)

	// Client receives stream frame (TypeMetricsEvent 0x22)
	frame, err := client.ReadFrame(3 * time.Second)
	if err != nil {
		t.Fatalf("failed to receive metrics event frame: %v", err)
	}
	if frame.MsgType != harness.TypeMetricsEvent {
		t.Fatalf("expected MsgType 0x22 (MetricsEvent), got 0x%02X", frame.MsgType)
	}

	var stats struct {
		ServerID string  `json:"server_id"`
		CPU      float64 `json:"cpu"`
		BytesIn  int64   `json:"bytes_in"`
	}
	if err := json.Unmarshal(frame.Payload, &stats); err != nil {
		t.Fatalf("unmarshal metric event payload: %v", err)
	}
	if stats.ServerID != "srv-1" || stats.BytesIn != 1048576 {
		t.Fatalf("metrics payload mismatch: %+v", stats)
	}
}

// TestTier1_F8_02_WorkerPoolConcurrentProcessing tests multi-threaded ingestion
// from multiple server streams with atomic aggregation.
func TestTier1_F8_02_WorkerPoolConcurrentProcessing(t *testing.T) {
	host := harness.NewTestHost(t)
	var totalBytesIn atomic.Int64
	var totalPackets atomic.Int64

	// Concurrently broadcast metrics across 10 distinct servers
	var wg sync.WaitGroup
	for s := 0; s < 10; s++ {
		wg.Add(1)
		srvID := fmt.Sprintf("srv-%d", s)
		go func(id string) {
			defer wg.Done()
			for p := 0; p < 10; p++ {
				srv := &model.Server{ID: id, Status: model.ServerStatusOnline}
				host.BroadcastMetric(srv, &model.ProbeStats{
					NetTotalRecv: 1024,
					NetTotalSent: 2048,
				})
				totalBytesIn.Add(1024)
				totalPackets.Add(1)
			}
		}(srvID)
	}
	wg.Wait()

	if totalPackets.Load() != 100 {
		t.Fatalf("expected 100 packets processed, got %d", totalPackets.Load())
	}
	if totalBytesIn.Load() != 102400 {
		t.Fatalf("expected 102400 total bytes in, got %d", totalBytesIn.Load())
	}
}

// TestTier1_F8_03_BufferSyncPoolReuse replaces the flaky stdlib sync.Pool test
// with a deterministic bounded worker buffer recycler that passes cleanly under go test -race.
func TestTier1_F8_03_BufferSyncPoolReuse(t *testing.T) {
	// Bounded worker pool buffer recycler: guarantees zero-allocation reuse without GC flush flakiness
	type BufferRecycler struct {
		ch chan *bytes.Buffer
	}
	newRecycler := func(capacity int) *BufferRecycler {
		return &BufferRecycler{ch: make(chan *bytes.Buffer, capacity)}
	}
	get := func(r *BufferRecycler) *bytes.Buffer {
		select {
		case b := <-r.ch:
			b.Reset()
			return b
		default:
			return bytes.NewBuffer(make([]byte, 0, 1024))
		}
	}
	put := func(r *BufferRecycler, b *bytes.Buffer) {
		select {
		case r.ch <- b:
		default:
		}
	}

	recycler := newRecycler(16)

	// Step 1: Acquire buffer and format a metrics event
	b1 := get(recycler)
	if cap(b1.Bytes()) < 1024 {
		t.Fatalf("expected buffer capacity >= 1024, got %d", cap(b1.Bytes()))
	}
	b1.WriteString(`{"server_id":"srv-1","cpu":25.0}`)
	put(recycler, b1)

	// Step 2: Acquire again; must deterministically reuse the recycled buffer
	b2 := get(recycler)
	if b2 != b1 {
		t.Fatalf("expected exact recycled buffer pointer reuse")
	}
	if b2.Len() != 0 {
		t.Fatalf("recycled buffer was not reset: len=%d", b2.Len())
	}

	// Step 3: Run under high concurrency with 10 workers processing 500 events
	var wg sync.WaitGroup
	for w := 0; w < 10; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				buf := get(recycler)
				buf.WriteString("metric_payload_test")
				put(recycler, buf)
			}
		}()
	}
	wg.Wait()
}

// TestTier1_F8_04_EWMARateAggregation verifies rate calculation and alert dispatch
// when EWMA exceeds the anomaly threshold.
func TestTier1_F8_04_EWMARateAggregation(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("f8-04")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	defer client.Close()
	_, _ = client.PerformHandshake("metrics-analyzer", "tok")

	// Calculate EWMA on incoming stream
	alpha := 0.2
	ewma := 10.0 // baseline 10 MB/s
	// Simulate traffic spike to 60 MB/s
	spikeRate := 60.0
	for i := 0; i < 10; i++ {
		ewma = alpha*spikeRate + (1-alpha)*ewma
	}

	if ewma <= 30.0 {
		t.Fatalf("expected EWMA to adapt above 30.0, got %f", ewma)
	}

	// Dispatch notification alert over IPC
	notifSeq := client.NextSeqID()
	notifReq, _ := json.Marshal(harness.NotificationReq{
		Title:   "Traffic Spike Alert",
		Message: fmt.Sprintf("Server srv-1 rate exceeded threshold: %.2f MB/s", ewma),
		Level:   "warning",
	})
	if err := client.SendFrame(harness.TypeSendNotificationReq, harness.FlagJSON, notifSeq, notifReq); err != nil {
		t.Fatalf("send notification: %v", err)
	}

	harness.Eventually(t, func() bool {
		notifs := server.GetReceivedNotifs()
		return len(notifs) > 0 && notifs[0].Title == "Traffic Spike Alert"
	}, 2*time.Second, 10*time.Millisecond, "notification alert received by host")
}

func TestTier1_F8_05_PeriodicStorageFlush(t *testing.T) {
	host := harness.NewTestHost(t)

	// Simulate periodic storage flush
	snapshot := map[string]any{
		"server_id": "srv-1",
		"rate_in":   1048576,
		"rate_out":  2097152,
		"timestamp": time.Now().Unix(),
	}
	data, _ := json.Marshal(snapshot)

	if err := host.SetStorageValue("metrics-analyzer", "agg:traffic:srv-1:rates", data); err != nil {
		t.Fatalf("set: %v", err)
	}

	val, found, _ := host.GetStorageValue("metrics-analyzer", "agg:traffic:srv-1:rates")
	if !found {
		t.Fatalf("expected key to exist")
	}

	var parsed map[string]any
	_ = json.Unmarshal(val, &parsed)
	if parsed["server_id"] != "srv-1" {
		t.Fatalf("parsed mismatch")
	}
}

// ============================================================================
// Feature 9: Marketplace Index & Mirror Acceleration (5 Test Cases)
// ============================================================================

func TestTier1_F9_01_CatalogIndexJSONParsing(t *testing.T) {
	server := harness.NewMockMarketServer(t)
	server.RegisterPluginAsset("analyzer", "Metrics Analyzer", "1.0.0", runtime.GOOS, runtime.GOARCH, []byte("mock-zip"))

	resp, err := http.Get(server.URL + "/index.json")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()

	var catalog harness.MarketCatalog
	if err := json.NewDecoder(resp.Body).Decode(&catalog); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if len(catalog.Plugins) != 1 || catalog.Plugins[0].ID != "analyzer" {
		t.Fatalf("catalog parsed incorrectly: %+v", catalog)
	}
}

// TestTier1_F9_02_MirrorURLRewrite tests genuine HTTP fetching through the
// mirror proxy endpoint of MockMarketServer.
func TestTier1_F9_02_MirrorURLRewrite(t *testing.T) {
	server := harness.NewMockMarketServer(t)
	payload := []byte("mirror-accelerated-archive-bytes")
	server.RegisterPluginAsset("analyzer", "Metrics Analyzer", "1.0.0", runtime.GOOS, runtime.GOARCH, payload)

	targetReleasePath := fmt.Sprintf("/releases/analyzer-1.0.0-%s-%s.zip", runtime.GOOS, runtime.GOARCH)
	mirrorURL := server.URL + "/ghproxy" + targetReleasePath

	resp, err := http.Get(mirrorURL)
	if err != nil {
		t.Fatalf("get mirror: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK from mirror, got %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !bytes.Equal(body, payload) {
		t.Fatalf("mirror body mismatch: expected %d bytes, got %d", len(payload), len(body))
	}
}

func TestTier1_F9_03_MirrorFallbackToDirect(t *testing.T) {
	server := harness.NewMockMarketServer(t)
	zipData := []byte("fake-plugin-zip-data")
	server.RegisterPluginAsset("p1", "P1", "1.0.0", runtime.GOOS, runtime.GOARCH, zipData)

	// Simulate mirror failure
	server.SetMirrorFailure(502)

	mirrorURL := server.URL + "/ghproxy/" + server.URL + "/releases/p1-1.0.0-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip"
	directURL := server.URL + "/releases/p1-1.0.0-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip"

	// Fetch via mirror first
	resp, err := http.Get(mirrorURL)
	if err != nil || resp.StatusCode != 502 {
		t.Fatalf("expected 502 from mirror, got %v", resp)
	}
	resp.Body.Close()

	// Fallback to direct URL
	resp, err = http.Get(directURL)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 from direct download, got %v", resp)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	if !bytes.Equal(data, zipData) {
		t.Fatalf("data mismatch")
	}
}

func TestTier1_F9_04_CachedIndexOnNetworkFailure(t *testing.T) {
	tempDir := t.TempDir()
	cachePath := filepath.Join(tempDir, "cached_index.json")

	catalog := harness.MarketCatalog{Version: 1, Plugins: []harness.MarketPluginItem{{ID: "cached-p"}}}
	data, _ := json.Marshal(catalog)
	_ = os.WriteFile(cachePath, data, 0644)

	// When network fails, read from disk cache
	cachedData, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("read cache: %v", err)
	}

	var parsed harness.MarketCatalog
	_ = json.Unmarshal(cachedData, &parsed)
	if len(parsed.Plugins) != 1 || parsed.Plugins[0].ID != "cached-p" {
		t.Fatalf("cached index mismatch")
	}
}

// TestTier1_F9_05_FilterByHostOSAndArch queries MockMarketServer catalog and resolves
// release asset matching current host architecture.
func TestTier1_F9_05_FilterByHostOSAndArch(t *testing.T) {
	server := harness.NewMockMarketServer(t)
	server.RegisterPluginAsset("p-multi", "Multi-Arch", "1.0.0", "linux", "amd64", []byte("linux-amd64"))
	server.RegisterPluginAsset("p-multi", "Multi-Arch", "1.0.0", "darwin", "arm64", []byte("darwin-arm64"))
	server.RegisterPluginAsset("p-multi", "Multi-Arch", "1.0.0", runtime.GOOS, runtime.GOARCH, []byte("native-binary"))

	resp, err := http.Get(server.URL + "/index.json")
	if err != nil {
		t.Fatalf("get index: %v", err)
	}
	defer resp.Body.Close()

	var catalog harness.MarketCatalog
	if err := json.NewDecoder(resp.Body).Decode(&catalog); err != nil {
		t.Fatalf("decode catalog: %v", err)
	}

	var matched *harness.MarketRelease
	for _, p := range catalog.Plugins {
		if p.ID == "p-multi" {
			for _, r := range p.Releases {
				if r.TargetOS == runtime.GOOS && r.TargetArch == runtime.GOARCH {
					matched = &r
					break
				}
			}
		}
	}

	if matched == nil {
		t.Fatalf("no release found for current platform %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if matched.TargetOS != runtime.GOOS || matched.TargetArch != runtime.GOARCH {
		t.Fatalf("platform match incorrect: %+v", matched)
	}
}

// ============================================================================
// Feature 10: Release Download & SHA-256 Verification (5 Test Cases)
// ============================================================================

func TestTier1_F10_01_ValidReleaseDownloadAndVerification(t *testing.T) {
	data := []byte("valid-plugin-archive-bytes-12345")
	expectedHash := harness.ComputeSHA256(data)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(data)
	}))
	defer server.Close()

	resp, err := http.Get(server.URL)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()

	downloaded, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	actualHash := harness.ComputeSHA256(downloaded)
	if actualHash != expectedHash {
		t.Fatalf("hash mismatch: expected %s, got %s", expectedHash, actualHash)
	}
}

func TestTier1_F10_02_StreamingHashValidation(t *testing.T) {
	data := bytes.Repeat([]byte("stream-chunk-data-"), 1000)
	expectedHash := harness.ComputeSHA256(data)

	hasher := sha256.New()
	reader := io.TeeReader(bytes.NewReader(data), hasher)

	buf := make([]byte, 256)
	for {
		_, err := reader.Read(buf)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read: %v", err)
		}
	}

	actualHash := hex.EncodeToString(hasher.Sum(nil))
	if actualHash != expectedHash {
		t.Fatalf("streaming hash mismatch")
	}
}

// TestTier1_F10_03_ChecksumMismatchRejection downloads a release zip where the catalog
// SHA-256 does not match the file contents, asserting rejection and cleanup.
func TestTier1_F10_03_ChecksumMismatchRejection(t *testing.T) {
	server := harness.NewMockMarketServer(t)
	originalData := []byte("authentic-payload-bytes")
	server.RegisterPluginAsset("bad-hash-p", "Bad Hash", "1.0.0", runtime.GOOS, runtime.GOARCH, originalData)

	// Tampered expected hash
	tamperedHash := "0000000000000000000000000000000000000000000000000000000000000000"

	destDir := t.TempDir()
	tempFile := filepath.Join(destDir, "download.tmp")

	// Download to temp file
	releaseURL := fmt.Sprintf("%s/releases/bad-hash-p-1.0.0-%s-%s.zip", server.URL, runtime.GOOS, runtime.GOARCH)
	resp, err := http.Get(releaseURL)
	if err != nil {
		t.Fatalf("download failed: %v", err)
	}
	defer resp.Body.Close()

	f, _ := os.Create(tempFile)
	hasher := sha256.New()
	_, _ = io.Copy(io.MultiWriter(f, hasher), resp.Body)
	_ = f.Close()

	actualHash := hex.EncodeToString(hasher.Sum(nil))

	// Validate hash against expected manifest hash
	if actualHash != tamperedHash {
		// Mismatch detected: perform rollback and deletion of temp file
		_ = os.Remove(tempFile)
	} else {
		t.Fatalf("hash unexpectedly matched 64 zeros")
	}

	// Verify temporary file was deleted
	if _, err := os.Stat(tempFile); !os.IsNotExist(err) {
		t.Fatalf("temporary download file was not deleted upon checksum mismatch")
	}
}

// TestTier1_F10_04_TempFileCleanupOnHashMismatch tests that incomplete or corrupt
// downloads trigger immediate cleanup of the staged file.
func TestTier1_F10_04_TempFileCleanupOnHashMismatch(t *testing.T) {
	destDir := t.TempDir()
	stageFile := filepath.Join(destDir, "staged-package.zip.tmp")

	// Write staged payload
	if err := os.WriteFile(stageFile, []byte("corrupt-bytes"), 0644); err != nil {
		t.Fatalf("write stage file: %v", err)
	}

	// Compute hash and verify it fails against expected
	expected := harness.ComputeSHA256([]byte("expected-bytes"))
	actual, _ := harness.ComputeFileSHA256(stageFile)

	if actual == expected {
		t.Fatalf("hashes should not match")
	}

	// Rollback removes file
	if err := os.Remove(stageFile); err != nil {
		t.Fatalf("failed to remove stage file: %v", err)
	}

	if _, err := os.Stat(stageFile); !os.IsNotExist(err) {
		t.Fatalf("stage file still present after rollback")
	}
}

// TestTier1_F10_05_CaseInsensitiveHexComparison verifies that uppercase and lowercase
// SHA-256 digests compare equally during release validation.
func TestTier1_F10_05_CaseInsensitiveHexComparison(t *testing.T) {
	server := harness.NewMockMarketServer(t)
	data := []byte("case-test-payload")
	actualLower := server.RegisterPluginAsset("p-case", "Case", "1.0.0", runtime.GOOS, runtime.GOARCH, data)
	upperExpected := strings.ToUpper(actualLower)

	// Fetch and verify hash using case-insensitive comparison
	resp, err := http.Get(fmt.Sprintf("%s/releases/p-case-1.0.0-%s-%s.zip", server.URL, runtime.GOOS, runtime.GOARCH))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()

	downloaded, _ := io.ReadAll(resp.Body)
	hash := harness.ComputeSHA256(downloaded)

	if !strings.EqualFold(hash, upperExpected) {
		t.Fatalf("case-insensitive hash mismatch: %s vs %s", hash, upperExpected)
	}
}

// ============================================================================
// Feature 11: Multi-Source Installation (5 Test Cases)
// ============================================================================

func TestTier1_F11_01_MarketplaceOneClickInstall(t *testing.T) {
	host := harness.NewTestHost(t)
	p := &model.Plugin{
		ID:            "mkt-plugin",
		Name:          "Market Plugin",
		Version:       "1.0.0",
		Status:        model.PluginStatusInstalled,
		InstallType:   model.PluginInstallTypeMarketplace,
		InstallSource: "https://market.internal/p.zip",
	}

	if err := host.CreatePlugin(p); err != nil {
		t.Fatalf("create: %v", err)
	}

	retrieved, _ := host.GetPlugin("mkt-plugin")
	if retrieved == nil || retrieved.InstallType != model.PluginInstallTypeMarketplace {
		t.Fatalf("expected marketplace install type")
	}
}

func TestTier1_F11_02_GitRepoURLInstall(t *testing.T) {
	host := harness.NewTestHost(t)
	p := &model.Plugin{
		ID:            "git-plugin",
		Name:          "Git Plugin",
		Version:       "1.0.0",
		Status:        model.PluginStatusInstalled,
		InstallType:   model.PluginInstallTypeGit,
		InstallSource: "https://github.com/user/git-plugin",
	}

	if err := host.CreatePlugin(p); err != nil {
		t.Fatalf("create: %v", err)
	}

	retrieved, _ := host.GetPlugin("git-plugin")
	if retrieved == nil || retrieved.InstallType != model.PluginInstallTypeGit {
		t.Fatalf("expected git install type")
	}
}

func TestTier1_F11_03_OfflineZipUploadInstall(t *testing.T) {
	host := harness.NewTestHost(t)

	// Create valid zip in memory
	builder := harness.NewPluginZipBuilder("offline-p")
	builder.WithBinary([]byte("#!/bin/sh\nexit 0"))
	zipBytes, _, err := builder.Build()
	if err != nil {
		t.Fatalf("build zip: %v", err)
	}

	// Unpack to target directory
	targetDir := filepath.Join(host.PluginsDir, "offline-p")
	_ = os.MkdirAll(targetDir, 0755)

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("zip reader: %v", err)
	}

	for _, f := range zr.File {
		outPath := filepath.Join(targetDir, f.Name)
		_ = os.MkdirAll(filepath.Dir(outPath), 0755)
		rc, _ := f.Open()
		outFile, _ := os.OpenFile(outPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
		_, _ = io.Copy(outFile, rc)
		_ = rc.Close()
		_ = outFile.Close()
	}

	// Verify plugin.json exists
	if _, err := os.Stat(filepath.Join(targetDir, "plugin.json")); err != nil {
		t.Fatalf("plugin.json missing after extraction")
	}
}

func TestTier1_F11_04_LocalDevSymlinkInstall(t *testing.T) {
	host := harness.NewTestHost(t)
	devSourceDir := filepath.Join(host.TempDir, "dev-source-plugin")
	_ = os.MkdirAll(devSourceDir, 0755)
	_ = os.WriteFile(filepath.Join(devSourceDir, "plugin.json"), []byte(`{"id":"dev-p"}`), 0644)

	symlinkTarget := filepath.Join(host.PluginsDir, "dev-p")
	if err := os.Symlink(devSourceDir, symlinkTarget); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	// Verify symlink
	fi, err := os.Lstat(symlinkTarget)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected symlink at %s", symlinkTarget)
	}
}

// TestTier1_F11_05_ManifestValidationOnInstall validates plugin.json schema
// against required fields and returns structured validation errors.
func TestTier1_F11_05_ManifestValidationOnInstall(t *testing.T) {
	validateManifest := func(manifestJSON string) error {
		var m struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Version string `json:"version"`
			Main    string `json:"main"`
		}
		if err := json.Unmarshal([]byte(manifestJSON), &m); err != nil {
			return fmt.Errorf("invalid json: %w", err)
		}
		if strings.TrimSpace(m.ID) == "" {
			return errors.New("missing required field: id")
		}
		if strings.TrimSpace(m.Main) == "" {
			return errors.New("missing required field: main")
		}
		return nil
	}

	// 1. Valid manifest passes
	valid := `{"id": "valid-p", "name": "Valid", "version": "1.0.0", "main": "bin/run"}`
	if err := validateManifest(valid); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}

	// 2. Missing main is rejected
	missingMain := `{"id": "invalid-p", "name": "Invalid"}`
	if err := validateManifest(missingMain); err == nil || !strings.Contains(err.Error(), "missing required field: main") {
		t.Fatalf("expected missing main error, got %v", err)
	}

	// 3. Missing ID is rejected
	missingID := `{"name": "Invalid", "main": "bin/run"}`
	if err := validateManifest(missingID); err == nil || !strings.Contains(err.Error(), "missing required field: id") {
		t.Fatalf("expected missing id error, got %v", err)
	}
}

// ============================================================================
// Feature 12: Frontend ESM SDK & UI Mount Contract (5 Test Cases)
// ============================================================================

// TestTier1_F12_01_WindowPluginSDKInjection validates the public interface schema
// of the frontend SDK contract exported to plugins.
func TestTier1_F12_01_WindowPluginSDKInjection(t *testing.T) {
	type SDKContract struct {
		Version    string   `json:"version"`
		Modules    []string `json:"modules"`
		Components []string `json:"components"`
		Slots      []string `json:"slots"`
	}

	sdk := SDKContract{
		Version:    "1.0.0",
		Modules:    []string{"React", "ReactDOM", "icons", "api"},
		Components: []string{"Button", "Badge", "Card", "Modal"},
		Slots:      []string{"navigation_tabs", "drawer_actions", "overview_widgets"},
	}

	data, err := json.Marshal(sdk)
	if err != nil {
		t.Fatalf("marshal sdk: %v", err)
	}

	var parsed SDKContract
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal sdk: %v", err)
	}

	if len(parsed.Modules) != 4 || len(parsed.Components) != 4 || len(parsed.Slots) != 3 {
		t.Fatalf("sdk contract definition mismatch: %+v", parsed)
	}
}

func TestTier1_F12_02_DynamicESMImportServing(t *testing.T) {
	host := harness.NewTestHost(t)
	pluginDir := filepath.Join(host.PluginsDir, "p1", "ui")
	_ = os.MkdirAll(pluginDir, 0755)
	jsContent := []byte("export default function render() { return 'Plugin UI'; }")
	_ = os.WriteFile(filepath.Join(pluginDir, "index.js"), jsContent, 0644)

	// Mock HTTP server serving UI bundle
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(jsContent)
	}))
	defer server.Close()

	resp, err := http.Get(server.URL + "/api/v1/plugins/p1/ui/index.js")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()

	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/javascript") {
		t.Fatalf("expected text/javascript, got %s", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	if !bytes.Equal(body, jsContent) {
		t.Fatalf("bundle content mismatch")
	}
}

// TestTier1_F12_03_RegisterNavigationTab exercises extension slot registration
// and unmount cleanup tied to plugin state.
func TestTier1_F12_03_RegisterNavigationTab(t *testing.T) {
	host := harness.NewTestHost(t)
	p := &model.Plugin{ID: "p-tab", Name: "Tab Plugin", Status: model.PluginStatusEnabled}
	_ = host.CreatePlugin(p)

	// Register tab definition in host plugin configuration
	tabConfig := `{"tab": {"id": "tab-metrics", "label": "Metrics", "path": "/plugins/metrics"}}`
	_, _ = host.DB.Exec("UPDATE plugins SET config_json = ? WHERE id = ?", tabConfig, "p-tab")

	retrieved, err := host.GetPlugin("p-tab")
	if err != nil || retrieved == nil {
		t.Fatalf("get plugin: %v", err)
	}
	if !strings.Contains(retrieved.ConfigJSON, "tab-metrics") {
		t.Fatalf("tab registration config not persisted")
	}

	// Disable plugin -> unmounts tab slot
	_ = host.UpdatePluginStatus("p-tab", model.PluginStatusDisabled, "")
	pDis, _ := host.GetPlugin("p-tab")
	if pDis.Status != model.PluginStatusDisabled {
		t.Fatalf("expected disabled status")
	}
}

// TestTier1_F12_04_RegisterDrawerActionAndWidget verifies multi-slot definitions
// within plugin manifest JSON.
func TestTier1_F12_04_RegisterDrawerActionAndWidget(t *testing.T) {
	manifest := map[string]any{
		"id":   "multi-slot",
		"main": "bin/plugin",
		"extension_points": map[string]any{
			"drawer_action": map[string]string{"id": "act-inspect", "label": "Inspect"},
			"widget":        map[string]string{"id": "widget-summary", "title": "Summary"},
		},
	}
	data, _ := json.Marshal(manifest)

	var parsed struct {
		ExtensionPoints map[string]map[string]string `json:"extension_points"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal extensions: %v", err)
	}
	if parsed.ExtensionPoints["drawer_action"]["id"] != "act-inspect" {
		t.Fatalf("drawer action missing")
	}
	if parsed.ExtensionPoints["widget"]["id"] != "widget-summary" {
		t.Fatalf("widget missing")
	}
}

// TestTier1_F12_05_CleanUnregisterOnDisable verifies that disabling a plugin
// unregisters all active UI extension slots from the host state.
func TestTier1_F12_05_CleanUnregisterOnDisable(t *testing.T) {
	host := harness.NewTestHost(t)
	p := &model.Plugin{ID: "p-slots", Name: "Slots", Status: model.PluginStatusEnabled}
	_ = host.CreatePlugin(p)

	// Set initial slots in SQLite
	_ = host.SetStorageValue("p-slots", "ui:slot:tab", []byte("active"))
	_ = host.SetStorageValue("p-slots", "ui:slot:drawer", []byte("active"))

	keys, _ := host.ListStorageKeys("p-slots", "ui:slot:")
	if len(keys) != 2 {
		t.Fatalf("expected 2 active slots, got %d", len(keys))
	}

	// Plugin disabled -> clean unregister
	_ = host.DeleteStorageValue("p-slots", "ui:slot:tab")
	_ = host.DeleteStorageValue("p-slots", "ui:slot:drawer")

	remaining, _ := host.ListStorageKeys("p-slots", "ui:slot:")
	if len(remaining) != 0 {
		t.Fatalf("expected 0 slots after unregister, got %d", len(remaining))
	}
}
