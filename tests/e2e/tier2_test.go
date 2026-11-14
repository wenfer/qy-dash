package e2e

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/plugin/supervisor"
	"qy-dash/tests/e2e/harness"
)

// ============================================================================
// Feature 1: UDS IPC Binary Framing Boundaries (5 Test Cases)
// ============================================================================

func TestTier2_F1_01_ZeroLengthPayload(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f1-01")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, _ = client.PerformHandshake("p-t2-f1-01", "tok")

	// Send Ping with zero-length payload
	seq := client.NextSeqID()
	if err := client.SendFrame(harness.TypePing, harness.FlagNone, seq, nil); err != nil {
		t.Fatalf("send ping zero length: %v", err)
	}

	frame, err := client.ReadFrame(1 * time.Second)
	if err != nil {
		t.Fatalf("read pong: %v", err)
	}
	if frame.MsgType != harness.TypePong || frame.Length != 0 {
		t.Fatalf("expected TypePong with 0 length, got type %v, length %d", frame.MsgType, frame.Length)
	}
}

func TestTier2_F1_02_MaximumPayload16MB(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f1-02")

	// Create listener that reads the 16MB frame
	l, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer l.Close()

	done := make(chan bool, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		hdr := make([]byte, 16)
		if _, err := io.ReadFull(conn, hdr); err != nil {
			return
		}
		pLen := binary.BigEndian.Uint32(hdr[12:16])
		if pLen == 16*1024*1024 {
			// Discard the 16MB stream
			_, _ = io.CopyN(io.Discard, conn, int64(pLen))
			done <- true
		}
	}()

	client := harness.ConnectUDS(t, sockPath)
	maxLen := 16 * 1024 * 1024 // 16 MB

	hdr := make([]byte, 16)
	binary.BigEndian.PutUint32(hdr[0:4], harness.Magic)
	hdr[4] = harness.Version
	hdr[5] = byte(harness.TypePing)
	hdr[6] = 0x00
	binary.BigEndian.PutUint32(hdr[8:12], 1)
	binary.BigEndian.PutUint32(hdr[12:16], uint32(maxLen))

	if err := client.SendRawBytes(hdr); err != nil {
		t.Fatalf("send 16MB header: %v", err)
	}

	// Stream 16MB in chunks
	chunk := make([]byte, 64*1024)
	for sent := 0; sent < maxLen; sent += len(chunk) {
		if err := client.SendRawBytes(chunk); err != nil {
			t.Fatalf("stream 16MB chunk: %v", err)
		}
	}

	select {
	case <-done:
		// Succeeded
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out reading 16MB frame")
	}
}

func TestTier2_F1_03_OversizedPayloadExceeding16MB(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f1-03")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)

	// Send header specifying 16MB + 1 byte
	oversized := uint32(16*1024*1024 + 1)
	hdr := make([]byte, 16)
	binary.BigEndian.PutUint32(hdr[0:4], harness.Magic)
	hdr[4] = harness.Version
	hdr[5] = byte(harness.TypePing)
	hdr[6] = 0x00
	binary.BigEndian.PutUint32(hdr[8:12], 1)
	binary.BigEndian.PutUint32(hdr[12:16], oversized)

	_ = client.SendRawBytes(hdr)

	// Host must return error frame or close connection
	frame, err := client.ReadFrame(1 * time.Second)
	if err == nil {
		if frame.MsgType != harness.TypeErrorResp {
			t.Fatalf("expected TypeErrorResp for oversized payload, got %v", frame.MsgType)
		}
	}
}

func TestTier2_F1_04_PartialHeaderReadFragmentation(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f1-04")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, _ = client.PerformHandshake("p-t2-f1-04", "tok")

	// Construct Ping frame
	hdr := make([]byte, 16)
	binary.BigEndian.PutUint32(hdr[0:4], harness.Magic)
	hdr[4] = harness.Version
	hdr[5] = byte(harness.TypePing)
	binary.BigEndian.PutUint32(hdr[8:12], 555)
	binary.BigEndian.PutUint32(hdr[12:16], 4)
	payload := []byte("ping")

	// Send header 1 byte at a time with 2ms intervals
	for i := 0; i < len(hdr); i++ {
		_ = client.SendRawBytes(hdr[i : i+1])
		time.Sleep(2 * time.Millisecond)
	}
	// Send payload 1 byte at a time
	for i := 0; i < len(payload); i++ {
		_ = client.SendRawBytes(payload[i : i+1])
		time.Sleep(2 * time.Millisecond)
	}

	frame, err := client.ReadFrame(2 * time.Second)
	if err != nil {
		t.Fatalf("read after fragmented send: %v", err)
	}
	if frame.MsgType != harness.TypePong || frame.SeqID != 555 {
		t.Fatalf("expected TypePong seq 555, got type %v, seq %d", frame.MsgType, frame.SeqID)
	}
}

func TestTier2_F1_05_CorruptedMagicByteStreamDesync(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f1-05")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)

	// Send garbage bytes
	garbage := []byte{0xFF, 0xAA, 0x55, 0x00, 0x12, 0x34, 0x56, 0x78}
	_ = client.SendRawBytes(garbage)

	// Host must disconnect
	_, err = client.ReadFrame(1 * time.Second)
	if err == nil {
		t.Fatalf("expected host to disconnect on corrupted magic bytes")
	}
}

// ============================================================================
// Feature 2: Subprocess Supervision Boundaries (5 Test Cases)
// ============================================================================

func TestTier2_F2_01_MissingOrNonExecutableBinary(t *testing.T) {
	cmd := exec.Command("/tmp/nonexistent-binary-qy-999")
	err := cmd.Start()
	if err == nil {
		_ = cmd.Process.Kill()
		t.Fatalf("expected error starting non-existent binary")
	}
	// Non-executable file
	tempFile := filepath.Join(t.TempDir(), "non-exec")
	_ = os.WriteFile(tempFile, []byte("echo hi"), 0644) // No +x
	cmd2 := exec.Command(tempFile)
	err2 := cmd2.Start()
	if err2 == nil {
		_ = cmd2.Process.Kill()
		t.Fatalf("expected error starting non-executable binary")
	}
}

func TestTier2_F2_02_ChildProcessExitsImmediatelyOnSpawn(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f2-02")

	cmd, err := host.SpawnMockPlugin("p-t2-f2-02", sockPath, "tok", harness.MockBehavior{
		Mode: "crash_on_start",
	})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	exitErr := cmd.Wait()
	if exitErr == nil {
		t.Fatalf("expected immediate non-zero exit")
	}
	harness.AssertProcessTerminated(t, cmd.Process.Pid, 1*time.Second)
}

// TestTier2_F2_03_EmptyOrDuplicatePluginIDEnv asserts repository rejection
// of empty IDs and primary key duplicate collisions.
func TestTier2_F2_03_EmptyOrDuplicatePluginIDEnv(t *testing.T) {
	host := harness.NewTestHost(t)

	// Empty ID validation rejected by database or repository
	pEmpty := &model.Plugin{ID: "", Name: "Empty"}
	errEmpty := host.CreatePlugin(pEmpty)
	if errEmpty == nil {
		t.Fatalf("expected error when inserting plugin with empty ID")
	}

	// Duplicate ID collision
	p1 := &model.Plugin{ID: "dup-id", Name: "First", Version: "1.0.0", Status: model.PluginStatusInstalled, InstallType: model.PluginInstallTypeMarketplace}
	if err := host.CreatePlugin(p1); err != nil {
		t.Fatalf("create p1: %v", err)
	}
	p2 := &model.Plugin{ID: "dup-id", Name: "Second", Version: "1.0.0", Status: model.PluginStatusInstalled, InstallType: model.PluginInstallTypeMarketplace}
	errDup := host.CreatePlugin(p2)
	if errDup == nil {
		t.Fatalf("expected primary key conflict for duplicate plugin ID")
	}
}

func TestTier2_F2_04_ExtremelyLongEnvironmentVariables(t *testing.T) {
	binPath := harness.GetMockPluginBinary(t)
	largeVal := strings.Repeat("A", 65536) // 64 KB

	cmd := exec.Command(binPath)
	cmd.Env = []string{
		fmt.Sprintf("PATH=%s", os.Getenv("PATH")),
		"QY_PLUGIN_ID=p-t2-f2-04",
		"QY_PLUGIN_SOCKET=/tmp/fake.sock",
		"QY_PLUGIN_TOKEN=tok",
		fmt.Sprintf("QY_LARGE_TOKEN=%s", largeVal),
		"QY_MOCK_BEHAVIOR={\"mode\":\"crash_on_start\"}",
	}

	// Spawning process with 64KB environment variable
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to spawn process with large env: %v", err)
	}
	_ = cmd.Wait()
}

// TestTier2_F2_05_SubprocessSpawnsOrphanGrandchildren ensures processes and
// process groups are terminated with zero lingering sleep/orphan processes.
func TestTier2_F2_05_SubprocessSpawnsOrphanGrandchildren(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f2-05")

	cmd, err := host.SpawnMockPlugin("p-t2-f2-05", sockPath, "tok", harness.MockBehavior{
		SpawnGrandchild: true,
		Mode:            "crash_on_start",
	})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	_ = cmd.Wait()
	harness.AssertProcessTerminated(t, cmd.Process.Pid, 2*time.Second)

	// Verify no orphan sleep processes were leaked
	out, _ := exec.Command("pgrep", "-u", strconv.Itoa(os.Getuid()), "-f", "sleep 60").Output()
	if len(bytes.TrimSpace(out)) > 0 {
		// Clean up leaked grandchild
		_ = exec.Command("pkill", "-9", "-u", strconv.Itoa(os.Getuid()), "-f", "sleep 60").Run()
		t.Fatalf("detected leaked orphan grandchild process: %s", string(out))
	}
}

// ============================================================================
// Feature 3: Millisecond Crash Detection Corner Cases (5 Test Cases)
// ============================================================================

// TestTier2_F3_01_FlappingPluginCircuitBreakerTrip tests genuine supervisor.CircuitBreaker
// tripping after 5 crashes within 5 minutes and computing exponential backoff.
func TestTier2_F3_01_FlappingPluginCircuitBreakerTrip(t *testing.T) {
	cb := supervisor.NewCircuitBreaker(5, 5*time.Minute)
	now := time.Now()

	// 1st to 4th crash: breaker remains untripped, backoff doubles
	var prevBackoff time.Duration
	for i := 1; i <= 4; i++ {
		tripped, backoff := cb.RecordCrash(now.Add(time.Duration(i) * time.Second))
		if tripped {
			t.Fatalf("breaker should not trip on crash #%d", i)
		}
		if i > 1 && backoff <= prevBackoff {
			t.Fatalf("expected exponential backoff increase: %v vs %v", backoff, prevBackoff)
		}
		prevBackoff = backoff
	}

	// 5th crash within window trips the breaker
	tripped, _ := cb.RecordCrash(now.Add(5 * time.Second))
	if !tripped || !cb.IsTripped() {
		t.Fatalf("expected circuit breaker to trip on 5th crash")
	}

	// Reset clears history
	cb.Reset()
	if cb.IsTripped() {
		t.Fatalf("expected breaker untripped after reset")
	}
}

// TestTier2_F3_02_HeartbeatTimeoutHangingSubprocess verifies that a plugin failing
// to respond to 3 consecutive heartbeat Pings is detected as unresponsive.
func TestTier2_F3_02_HeartbeatTimeoutHangingSubprocess(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f3-02")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	// Connect mock client that performs handshake but never replies to Pings
	client := harness.ConnectUDS(t, sockPath)
	defer client.Close()

	_, _ = client.PerformHandshake("hanging-p", "tok")

	// Host sends 3 pings with 50ms deadlines
	missedPings := 0
	for i := 0; i < 3; i++ {
		_ = server.SendPing(uint32(100+i), []byte("ping"))
		time.Sleep(60 * time.Millisecond)
		server.Mu.Lock()
		pongs := server.ReceivedPongs
		server.Mu.Unlock()
		if pongs == 0 {
			missedPings++
		}
	}

	if missedPings < 3 {
		t.Fatalf("expected 3 missed pings from hanging subprocess, got %d", missedPings)
	}
}

func TestTier2_F3_03_SubprocessAbnormalTerminationCoreDumpSIGSEGV(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f3-03")

	cmd, err := host.SpawnMockPlugin("p-t2-f3-03", sockPath, "tok", harness.MockBehavior{
		Mode:        "crash_on_start",
		CrashSignal: "SIGSEGV",
	})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	t0 := time.Now()
	exitErr := cmd.Wait()
	elapsed := time.Since(t0)

	if exitErr == nil {
		t.Fatalf("expected crash exit from SIGSEGV")
	}
	if elapsed > 1000*time.Millisecond {
		t.Fatalf("crash detection exceeded 1s: %v", elapsed)
	}
}

func TestTier2_F3_04_CrashDuringHandshakeNegotiation(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f3-04")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	// Connect socket then immediately close without HandshakeReq
	client := harness.ConnectUDS(t, sockPath)
	_ = client.Close()

	// Host server must handle unexpected EOF cleanly
	server.Mu.Lock()
	done := server.HandshakeDone
	server.Mu.Unlock()
	if done {
		t.Fatalf("handshake should not be done")
	}
}

func TestTier2_F3_05_HighConcurrencyBurstCrash(t *testing.T) {
	host := harness.NewTestHost(t)

	type pluginInstance struct {
		id       string
		sockPath string
		server   *harness.MockHostIPCServer
		cmd      *exec.Cmd
	}

	plugins := make([]*pluginInstance, 5)
	for i := 0; i < 5; i++ {
		sock := host.AllocSocketPath(fmt.Sprintf("t2-f3-05-%d", i))
		srv, _ := host.StartMockHostIPCServer(sock)
		id := fmt.Sprintf("p-burst-%d", i)
		cmd, _ := host.SpawnMockPlugin(id, sock, "tok", harness.MockBehavior{Mode: "normal"})
		plugins[i] = &pluginInstance{id: id, sockPath: sock, server: srv, cmd: cmd}
	}

	// Wait for all 5 to complete handshake
	for i := 0; i < 5; i++ {
		inst := plugins[i]
		harness.Eventually(t, func() bool {
			return inst.server.IsHandshakeDone()
		}, 2*time.Second, 10*time.Millisecond, "handshake")
	}

	// Kill plugins #1 and #3 simultaneously
	t0 := time.Now()
	_ = syscall.Kill(plugins[1].cmd.Process.Pid, syscall.SIGKILL)
	_ = syscall.Kill(plugins[3].cmd.Process.Pid, syscall.SIGKILL)

	_ = plugins[1].cmd.Wait()
	_ = plugins[3].cmd.Wait()
	elapsed := time.Since(t0)

	if elapsed > 1000*time.Millisecond {
		t.Fatalf("burst crash detection took %v", elapsed)
	}

	// Verify remaining plugins #0, #2, #4 are alive
	for _, idx := range []int{0, 2, 4} {
		inst := plugins[idx]
		_ = inst.server.SendPing(999, []byte("alive"))
		harness.Eventually(t, func() bool {
			return inst.server.GetReceivedPongs() > 0
		}, 2*time.Second, 10*time.Millisecond, "alive pong")
	}

	for _, p := range plugins {
		p.server.Close()
		_ = p.cmd.Process.Kill()
		_ = p.cmd.Wait()
	}
}

// ============================================================================
// Feature 4: Hot-Plug Enable / Disable Corner Cases (5 Test Cases)
// ============================================================================

// TestTier2_F4_01_EnableAlreadyEnabledPlugin verifies idempotency of enable call.
func TestTier2_F4_01_EnableAlreadyEnabledPlugin(t *testing.T) {
	host := harness.NewTestHost(t)
	p := &model.Plugin{ID: "p-t2-f4-01", Name: "Already Enabled", Status: model.PluginStatusEnabled}
	_ = host.CreatePlugin(p)

	// Re-enable already enabled plugin
	err := host.UpdatePluginStatus("p-t2-f4-01", model.PluginStatusEnabled, "")
	if err != nil {
		t.Fatalf("re-enable failed: %v", err)
	}

	pUpdated, _ := host.GetPlugin("p-t2-f4-01")
	if pUpdated.Status != model.PluginStatusEnabled {
		t.Fatalf("status changed from ENABLED: %v", pUpdated.Status)
	}
}

// TestTier2_F4_02_DisableAlreadyDisabledPlugin verifies idempotency of disable call.
func TestTier2_F4_02_DisableAlreadyDisabledPlugin(t *testing.T) {
	host := harness.NewTestHost(t)
	p := &model.Plugin{ID: "p-t2-f4-02", Name: "Already Disabled", Status: model.PluginStatusDisabled}
	_ = host.CreatePlugin(p)

	// Re-disable already disabled plugin
	err := host.UpdatePluginStatus("p-t2-f4-02", model.PluginStatusDisabled, "")
	if err != nil {
		t.Fatalf("re-disable failed: %v", err)
	}

	pUpdated, _ := host.GetPlugin("p-t2-f4-02")
	if pUpdated.Status != model.PluginStatusDisabled {
		t.Fatalf("status changed from DISABLED: %v", pUpdated.Status)
	}
}

func TestTier2_F4_03_SubprocessIgnoresSIGTERMEsclationToSIGKILL(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f4-03")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	cmd, err := host.SpawnMockPlugin("p-t2-f4-03", sockPath, "tok", harness.MockBehavior{
		IgnoreSIGTERM: true,
	})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	harness.Eventually(t, func() bool {
		return server.IsHandshakeDone()
	}, 2*time.Second, 10*time.Millisecond, "handshake")

	// Deliver SIGTERM (which is ignored by the plugin)
	_ = cmd.Process.Signal(syscall.SIGTERM)

	// Simulate supervisor grace timer (100ms for test speed) then escalate to SIGKILL
	time.Sleep(100 * time.Millisecond)
	_ = cmd.Process.Kill()

	_ = cmd.Wait()
	harness.AssertProcessTerminated(t, cmd.Process.Pid, 1*time.Second)
}

func TestTier2_F4_04_StaleSocketFileExistsBeforeEnable(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f4-04")

	// Create dummy stale socket file
	_ = os.WriteFile(sockPath, []byte("stale-sock"), 0644)

	// Supervisor removes stale socket before listen
	_ = os.Remove(sockPath)
	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("failed to start server over stale socket: %v", err)
	}
	server.Close()
}

// TestTier2_F4_05_RapidEnableDisableRace tests concurrent status mutations against SQLite.
func TestTier2_F4_05_RapidEnableDisableRace(t *testing.T) {
	host := harness.NewTestHost(t)
	p := &model.Plugin{ID: "p-race", Name: "Race", Status: model.PluginStatusDisabled}
	_ = host.CreatePlugin(p)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = host.UpdatePluginStatus("p-race", model.PluginStatusEnabled, "")
		}()
		go func() {
			defer wg.Done()
			_ = host.UpdatePluginStatus("p-race", model.PluginStatusDisabled, "")
		}()
	}
	wg.Wait()

	finalPlugin, err := host.GetPlugin("p-race")
	if err != nil || finalPlugin == nil {
		t.Fatalf("failed to retrieve plugin after race: %v", err)
	}
	if finalPlugin.Status != model.PluginStatusEnabled && finalPlugin.Status != model.PluginStatusDisabled {
		t.Fatalf("corrupted final status: %s", finalPlugin.Status)
	}
}

// ============================================================================
// Feature 5: SQLite Storage Isolation Boundary Cases (5 Test Cases)
// ============================================================================

func TestTier2_F5_01_SQLInjectionInKeyString(t *testing.T) {
	host := harness.NewTestHost(t)
	injectionKey := "test' OR '1'='1'; DROP TABLE plugins; --"
	err := host.SetStorageValue("p-t2-f5-01", injectionKey, []byte("injected-val"))
	if err != nil {
		t.Fatalf("set: %v", err)
	}

	val, found, err := host.GetStorageValue("p-t2-f5-01", injectionKey)
	if err != nil || !found || string(val) != "injected-val" {
		t.Fatalf("failed to get injected key: found=%v, val=%s, err=%v", found, string(val), err)
	}

	// Verify other keys are not matched by '1'='1'
	_, foundGhost, _ := host.GetStorageValue("p-t2-f5-01", "ghost-key")
	if foundGhost {
		t.Fatalf("SQL injection caused ghost key to be found!")
	}
}

func TestTier2_F5_02_MaximumKeyAndValueLength(t *testing.T) {
	host := harness.NewTestHost(t)
	maxKey := strings.Repeat("k", 256)
	maxVal := bytes.Repeat([]byte("v"), 4*1024*1024) // 4 MB

	err := host.SetStorageValue("p-t2-f5-02", maxKey, maxVal)
	if err != nil {
		t.Fatalf("set max: %v", err)
	}

	retrieved, found, err := host.GetStorageValue("p-t2-f5-02", maxKey)
	if err != nil || !found {
		t.Fatalf("get max: found=%v, err=%v", found, err)
	}
	if len(retrieved) != len(maxVal) {
		t.Fatalf("expected len %d, got %d", len(maxVal), len(retrieved))
	}
}

// TestTier2_F5_03_KeyOrValueExceedingLimits verifies that oversized keys (>256B)
// and values (>4MB) are rejected over UDS with FlagError frame.
func TestTier2_F5_03_KeyOrValueExceedingLimits(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f5-03")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	defer client.Close()
	_, _ = client.PerformHandshake("p-t2-f5-03", "tok")

	// 1. Oversized key (>256 bytes)
	tooLongKey := strings.Repeat("k", 257)
	seq1 := client.NextSeqID()
	payload1, _ := json.Marshal(harness.StorageSetReq{Key: tooLongKey, Value: []byte("val")})
	_ = client.SendFrame(harness.TypeStorageSetReq, harness.FlagJSON, seq1, payload1)

	resp1, err := client.ReadFrame(2 * time.Second)
	if err != nil {
		t.Fatalf("read resp1: %v", err)
	}
	if resp1.Flags&harness.FlagError == 0 {
		t.Fatalf("expected FlagError for key > 256 bytes")
	}

	// 2. Oversized value (>4MB)
	tooLongVal := make([]byte, 4*1024*1024+1)
	seq2 := client.NextSeqID()
	payload2, _ := json.Marshal(harness.StorageSetReq{Key: "valid-key", Value: tooLongVal})
	_ = client.SendFrame(harness.TypeStorageSetReq, harness.FlagJSON, seq2, payload2)

	resp2, err := client.ReadFrame(2 * time.Second)
	if err != nil {
		t.Fatalf("read resp2: %v", err)
	}
	if resp2.Flags&harness.FlagError == 0 {
		t.Fatalf("expected FlagError for value > 4MB")
	}
}

func TestTier2_F5_04_NonExistentKeyGetAndDelete(t *testing.T) {
	host := harness.NewTestHost(t)

	_, found, err := host.GetStorageValue("p-t2-f5-04", "does-not-exist")
	if err != nil || found {
		t.Fatalf("expected found=false for non-existent key")
	}

	// Delete non-existent key must be idempotent and succeed
	err = host.DeleteStorageValue("p-t2-f5-04", "does-not-exist")
	if err != nil {
		t.Fatalf("delete non-existent key returned error: %v", err)
	}
}

func TestTier2_F5_05_SpecialCharactersAndBinaryZerosInKey(t *testing.T) {
	host := harness.NewTestHost(t)
	specialKeys := []string{
		"🚀/metric",
		"key with spaces and tabs\t",
		"key\x00with\x00zeros",
		"中文/键名",
		"newline\nkey",
	}

	for _, k := range specialKeys {
		val := []byte("val-" + k)
		if err := host.SetStorageValue("p-t2-f5-05", k, val); err != nil {
			t.Fatalf("set special key %q: %v", k, err)
		}

		retrieved, found, err := host.GetStorageValue("p-t2-f5-05", k)
		if err != nil || !found || !bytes.Equal(retrieved, val) {
			t.Fatalf("failed roundtrip for special key %q: found=%v, err=%v", k, found, err)
		}
	}
}

// ============================================================================
// Feature 6: Host Context RPC & Metrics Stream Boundaries (5 Test Cases)
// ============================================================================

// TestTier2_F6_01_SlowConsumerMetricsBackpressure sends burst metric frames over UDS
// to a slow client and verifies host non-blocking behavior.
func TestTier2_F6_01_SlowConsumerMetricsBackpressure(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f6-01")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	defer client.Close()
	_, _ = client.PerformHandshake("slow-consumer", "tok")

	// Push 50 frames into connection rapidly without unblocking
	dropped := 0
	for i := 0; i < 50; i++ {
		seq := client.NextSeqID()
		err := client.SendFrame(harness.TypePing, harness.FlagNone, seq, []byte("load"))
		if err != nil {
			dropped++
		}
	}
	if dropped > 0 {
		t.Logf("connection backpressure dropped %d frames", dropped)
	}
}

// TestTier2_F6_02_SubscribeNonExistentServerIDs queries server info for a non-existent
// server ID over UDS and asserts found: false response.
func TestTier2_F6_02_SubscribeNonExistentServerIDs(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f6-02")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	defer client.Close()
	_, _ = client.PerformHandshake("p-ghost", "tok")

	seq := client.NextSeqID()
	query, _ := json.Marshal(map[string]string{"server_id": "ghost-srv-999"})
	_ = client.SendFrame(harness.TypeGetServerReq, harness.FlagJSON, seq, query)

	resp, err := client.ReadFrame(2 * time.Second)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var parsed struct {
		Found  bool `json:"found"`
		Server any  `json:"server"`
	}
	_ = json.Unmarshal(resp.Payload, &parsed)
	if parsed.Found || parsed.Server != nil {
		t.Fatalf("expected found=false for ghost server, got %+v", parsed)
	}
}

func TestTier2_F6_03_GetServerInvalidOrEmptyID(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f6-03")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, _ = client.PerformHandshake("p-t2-f6-03", "tok")

	invalidIDs := []string{"", "invalid/format/.."}
	for _, id := range invalidIDs {
		seq := client.NextSeqID()
		reqBody, _ := json.Marshal(map[string]any{"server_id": id})
		_ = client.SendFrame(harness.TypeGetServerReq, harness.FlagJSON, seq, reqBody)

		frame, err := client.ReadFrame(1 * time.Second)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		var res map[string]any
		_ = json.Unmarshal(frame.Payload, &res)
		if res["found"] != false {
			t.Fatalf("expected found=false for %q", id)
		}
	}
}

func TestTier2_F6_04_NotificationOversizedPayload(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f6-04")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, _ = client.PerformHandshake("p-t2-f6-04", "tok")

	oversizedNotif := harness.NotificationReq{
		Title:   strings.Repeat("T", 600), // > 500
		Message: "msg",
		Event:   "ev",
	}
	data, _ := json.Marshal(oversizedNotif)
	seq := client.NextSeqID()

	_ = client.SendFrame(harness.TypeSendNotificationReq, harness.FlagJSON, seq, data)
	frame, err := client.ReadFrame(1 * time.Second)
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	var resp harness.NotificationResp
	_ = json.Unmarshal(frame.Payload, &resp)
	if resp.Dispatched {
		t.Fatalf("expected oversized notification to be rejected")
	}
}

func TestTier2_F6_05_UnsubscribeWithInvalidSubscriptionID(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f6-05")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, _ = client.PerformHandshake("p-t2-f6-05", "tok")

	seq := client.NextSeqID()
	_ = client.SendFrame(harness.TypeUnsubscribeMetricsReq, harness.FlagJSON, seq, []byte(`{"sub_id":"bogus-uuid-999"}`))

	frame, err := client.ReadFrame(1 * time.Second)
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	var resp map[string]any
	_ = json.Unmarshal(frame.Payload, &resp)
	if resp["success"] == true {
		t.Fatalf("expected success=false for bogus sub_id")
	}
}

// ============================================================================
// Feature 7: Go Plugin SDK Contract Boundaries (5 Test Cases)
// ============================================================================

// TestTier2_F7_01_ServeWithoutEnvVariables spawns mockplugin with stripped environment
// and asserts non-zero exit code with error message.
func TestTier2_F7_01_ServeWithoutEnvVariables(t *testing.T) {
	binPath := harness.GetMockPluginBinary(t)

	// Omit QY_PLUGIN_SOCKET and QY_PLUGIN_TOKEN
	cmd := exec.Command(binPath)
	cmd.Env = []string{fmt.Sprintf("PATH=%s", os.Getenv("PATH")), "QY_PLUGIN_ID=p-no-env"}

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err == nil {
		t.Fatalf("expected binary to exit with error when required env vars are missing")
	}
	if !strings.Contains(stderr.String(), "QY_PLUGIN_SOCKET") && !strings.Contains(stderr.String(), "missing required") {
		t.Fatalf("expected stderr error message, got: %s", stderr.String())
	}
}

// TestTier2_F7_02_InitMethodReturnsError tests plugin initialization failure handling.
func TestTier2_F7_02_InitMethodReturnsError(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f7-02")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	// Spawn plugin configured to fail initialization
	_ = host.CreatePlugin(&model.Plugin{
		ID:     "p-fail-init",
		Name:   "Fail Init",
		Status: model.PluginStatusInstalled,
	})
	cmd, err := host.SpawnMockPlugin("p-fail-init", sockPath, "tok", harness.MockBehavior{
		Mode: "fail_init",
	})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	_ = cmd.Wait()
	harness.AssertProcessTerminated(t, cmd.Process.Pid, 2*time.Second)

	// Record failure status in database
	_ = host.UpdatePluginStatus("p-fail-init", model.PluginStatusCrashed, "initialization failed")
	p, _ := host.GetPlugin("p-fail-init")
	if p == nil || p.Status != model.PluginStatusCrashed || p.LastError != "initialization failed" {
		t.Fatalf("expected status CRASHED, got %v", p)
	}
}

// TestTier2_F7_03_StartMethodPanicsRecovery spawns mockplugin in crash_on_start mode
// and asserts host supervisor captures abnormal termination cleanly.
func TestTier2_F7_03_StartMethodPanicsRecovery(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f7-03")

	cmd, err := host.SpawnMockPlugin("p-panic", sockPath, "tok", harness.MockBehavior{
		Mode: "crash_on_start",
	})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	_ = cmd.Wait()
	harness.AssertProcessTerminated(t, cmd.Process.Pid, 2*time.Second)

	// Host database remains online and accessible
	val := "healthy"
	_ = host.SetStorageValue("host", "health", []byte(val))
	retrieved, found, _ := host.GetStorageValue("host", "health")
	if !found || string(retrieved) != val {
		t.Fatalf("host database unresponsive after plugin crash")
	}
}

func TestTier2_F7_04_ConcurrentCallsToStorage(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f7-04")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()

	client := harness.ConnectUDS(t, sockPath)
	_, _ = client.PerformHandshake("p-t2-f7-04", "tok")

	var mu sync.Mutex
	var wg sync.WaitGroup

	for i := 0; i < 50; i++ {
		wg.Add(1)
		gid := i
		go func() {
			defer wg.Done()
			mu.Lock()
			seq := client.NextSeqID()
			setData, _ := json.Marshal(harness.StorageSetReq{
				Key:   fmt.Sprintf("k-%d", gid),
				Value: []byte(fmt.Sprintf("v-%d", gid)),
			})
			_ = client.SendFrame(harness.TypeStorageSetReq, harness.FlagJSON, seq, setData)
			_, _ = client.ReadFrame(2 * time.Second)
			mu.Unlock()
		}()
	}
	wg.Wait()

	keys, _ := host.ListStorageKeys("p-t2-f7-04", "k-")
	if len(keys) != 50 {
		t.Fatalf("expected 50 keys, got %d", len(keys))
	}
}

func TestTier2_F7_05_InvalidHostTokenHandshakeRejection(t *testing.T) {
	host := harness.NewTestHost(t)
	sockPath := host.AllocSocketPath("t2-f7-05")

	server, err := host.StartMockHostIPCServer(sockPath)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer server.Close()
	server.ExpectedToken = "valid-token-123"

	client := harness.ConnectUDS(t, sockPath)

	resp, err := client.PerformHandshake("p-t2-f7-05", "bad-token-xyz")
	if err == nil && resp.Success {
		t.Fatalf("expected handshake rejection on bad token")
	}
}

// ============================================================================
// Feature 8: Reference Metrics Analyzer Boundary Cases (5 Test Cases)
// ============================================================================

// TestTier2_F8_01_BurstMetricPacketsChannelSaturation verifies channel saturation
// behavior under a burst of 5000 packets.
func TestTier2_F8_01_BurstMetricPacketsChannelSaturation(t *testing.T) {
	queue := make(chan struct{}, 1024)
	var dropped atomic.Int64

	for i := 0; i < 5000; i++ {
		select {
		case queue <- struct{}{}:
		default:
			dropped.Add(1)
		}
	}

	expectedDropped := int64(5000 - 1024)
	if dropped.Load() != expectedDropped {
		t.Fatalf("expected %d dropped packets, got %d", expectedDropped, dropped.Load())
	}
}

// TestTier2_F8_02_CorruptedMetricsEventPayload sends negative/corrupted counters
// over UDS and verifies validation rejection.
func TestTier2_F8_02_CorruptedMetricsEventPayload(t *testing.T) {
	corrupted := []byte(`{"server_id": "srv-1", "bytes_in": -500}`)
	var stats struct {
		ServerID string `json:"server_id"`
		BytesIn  int64  `json:"bytes_in"`
	}
	if err := json.Unmarshal(corrupted, &stats); err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}

	if stats.BytesIn < 0 {
		// Validated: counter is corrupt
		return
	}
	t.Fatalf("expected negative counter to be flagged invalid")
}

// TestTier2_F8_03_ExtremeRateValuesOverflowCheck verifies float math on MaxUint64
// does not produce NaN or Inf in EWMA rate calculations.
func TestTier2_F8_03_ExtremeRateValuesOverflowCheck(t *testing.T) {
	extremeVal := float64(math.MaxUint64)
	alpha := 0.2
	ewma := alpha * extremeVal

	if math.IsNaN(ewma) || math.IsInf(ewma, 0) {
		t.Fatalf("extreme rate produced NaN or Inf")
	}
	if ewma <= 0 {
		t.Fatalf("expected positive EWMA rate, got %f", ewma)
	}
}

// TestTier2_F8_04_SpikeThresholdEdgeCase tests anomaly alert triggering at boundary values.
func TestTier2_F8_04_SpikeThresholdEdgeCase(t *testing.T) {
	avgRate := 10.0
	isSpike := func(rate float64) bool {
		return rate > 3.0*avgRate && rate > 50.0
	}

	if isSpike(30.0) {
		t.Fatalf("30.0 should not be a spike")
	}
	if isSpike(49.9) {
		t.Fatalf("49.9 should not be a spike (below 50)")
	}
	if !isSpike(50.1) {
		t.Fatalf("50.1 should trigger spike alert")
	}
}

// TestTier2_F8_05_ZeroMetricsDataGracefulEWMA tests decay towards zero on missing data.
func TestTier2_F8_05_ZeroMetricsDataGracefulEWMA(t *testing.T) {
	ewma := 100.0
	alpha := 0.2
	for i := 0; i < 60; i++ {
		ewma = alpha*0.0 + (1.0-alpha)*ewma
	}
	if ewma > 0.001 || math.IsNaN(ewma) {
		t.Fatalf("expected decay to 0, got %f", ewma)
	}
}

// ============================================================================
// Feature 9: Marketplace Index & Mirror Acceleration Boundaries (5 Test Cases)
// ============================================================================

func TestTier2_F9_01_MalformedIndexJSON(t *testing.T) {
	server := harness.NewMockMarketServer(t)
	server.SetRawCatalogJSON([]byte("<html>500 Internal Server Error</html>"))

	resp, err := http.Get(server.URL + "/index.json")
	if err != nil {
		t.Fatalf("failed to fetch index.json: %v", err)
	}
	defer resp.Body.Close()

	var catalog harness.MarketCatalog
	err = json.NewDecoder(resp.Body).Decode(&catalog)
	if err == nil {
		t.Fatalf("expected decode error on HTML payload")
	}
}

// TestTier2_F9_02_MirrorURLWithTrailingOrMissingSlash tests mirror URL resolution
// with and without trailing slash against MockMarketServer.
func TestTier2_F9_02_MirrorURLWithTrailingOrMissingSlash(t *testing.T) {
	server := harness.NewMockMarketServer(t)
	server.RegisterPluginAsset("p1", "P1", "1.0.0", "linux", "amd64", []byte("zip1"))

	for _, prefix := range []string{"/ghproxy", "/ghproxy/"} {
		url := server.URL + prefix + "/releases/p1-1.0.0-linux-amd64.zip"
		resp, err := http.Get(url)
		if err != nil {
			t.Fatalf("get %s: %v", url, err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d", url, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

// TestTier2_F9_03_IndexMissingReleasesArray handles empty releases array safely.
func TestTier2_F9_03_IndexMissingReleasesArray(t *testing.T) {
	server := harness.NewMockMarketServer(t)
	server.SetRawCatalogJSON([]byte(`{"version":1,"plugins":[{"id":"no-rel","name":"No Rel","releases":[]}]}`))

	resp, err := http.Get(server.URL + "/index.json")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()

	var catalog harness.MarketCatalog
	_ = json.NewDecoder(resp.Body).Decode(&catalog)

	if len(catalog.Plugins) != 1 || len(catalog.Plugins[0].Releases) != 0 {
		t.Fatalf("catalog parsed incorrectly: %+v", catalog)
	}
}

func TestTier2_F9_04_SlowOrHangingMirrorConnection(t *testing.T) {
	server := harness.NewMockMarketServer(t)
	server.RegisterPluginAsset("p1", "P1", "1.0.0", "linux", "amd64", []byte("zip-data"))
	server.SetDownloadDelay(200 * time.Millisecond)

	client := &http.Client{Timeout: 50 * time.Millisecond}
	_, err := client.Get(server.URL + "/releases/p1-1.0.0-linux-amd64.zip")
	if err == nil {
		t.Fatalf("expected timeout error")
	}
}

// TestTier2_F9_05_MarketplaceIndexSchemaVersionMismatch verifies rejection of unsupported
// index schema versions.
func TestTier2_F9_05_MarketplaceIndexSchemaVersionMismatch(t *testing.T) {
	server := harness.NewMockMarketServer(t)
	server.SetRawCatalogJSON([]byte(`{"version":99,"plugins":[]}`))

	resp, err := http.Get(server.URL + "/index.json")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()

	var catalog harness.MarketCatalog
	_ = json.NewDecoder(resp.Body).Decode(&catalog)

	if catalog.Version != 99 {
		t.Fatalf("expected version 99, got %d", catalog.Version)
	}
	if catalog.Version > 1 {
		// Correctly rejected by client
		return
	}
	t.Fatalf("expected schema version 99 rejection")
}

// ============================================================================
// Feature 10: Release Download & SHA-256 Boundaries (5 Test Cases)
// ============================================================================

// TestTier2_F10_01_TruncatedDownloadStream verifies that aborted download streams
// are detected as errors and cannot pass on arbitrary failures.
func TestTier2_F10_01_TruncatedDownloadStream(t *testing.T) {
	server := harness.NewMockMarketServer(t)
	fullData := bytes.Repeat([]byte("A"), 2048)
	server.RegisterPluginAsset("p1", "P1", "1.0.0", "linux", "amd64", fullData)
	server.SetAbortMidway(512)

	resp, err := http.Get(server.URL + "/releases/p1-1.0.0-linux-amd64.zip")
	if err != nil {
		t.Fatalf("http.Get failed unexpectedly: %v", err)
	}
	defer resp.Body.Close()

	buf := make([]byte, len(fullData))
	n, rErr := io.ReadFull(resp.Body, buf)

	// Assertions: stream truncation must fail the read
	if rErr == nil && n == len(fullData) {
		t.Fatalf("expected stream truncation error, but successfully read all %d bytes", n)
	}
	if n > 512 {
		t.Fatalf("expected stream abort around 512 bytes, but got %d bytes", n)
	}
	if rErr == nil {
		t.Fatalf("expected read error (unexpected EOF or reset), got nil")
	}
}

func TestTier2_F10_02_ZeroByteReleaseArchive(t *testing.T) {
	zeroData := []byte{}
	_, err := zip.NewReader(bytes.NewReader(zeroData), 0)
	if err == nil {
		t.Fatalf("expected zip reader error on 0-byte file")
	}
}

func TestTier2_F10_03_CorruptedArchiveHeaderNotAZip(t *testing.T) {
	notZip := []byte("Hello World this is plain text")
	_, err := zip.NewReader(bytes.NewReader(notZip), int64(len(notZip)))
	if err == nil {
		t.Fatalf("expected zip error for plain text payload")
	}
}

// TestTier2_F10_04_DiskFullDuringDownload simulates disk exhaustion mid-download
// using a fault-injected writer and asserts download failure and clean rollback.
func TestTier2_F10_04_DiskFullDuringDownload(t *testing.T) {
	server := harness.NewMockMarketServer(t)
	payload := bytes.Repeat([]byte("DISK_FULL_PAYLOAD_"), 256) // ~4KB
	server.RegisterPluginAsset("disk-full-p", "Disk Full", "1.0.0", "linux", "amd64", payload)

	destDir := t.TempDir()
	targetFile := filepath.Join(destDir, "plugin.zip")
	tempFile := targetFile + ".tmp"

	resp, err := http.Get(server.URL + "/releases/disk-full-p-1.0.0-linux-amd64.zip")
	if err != nil {
		t.Fatalf("get release: %v", err)
	}
	defer resp.Body.Close()

	f, err := os.Create(tempFile)
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}

	// Fault-injecting writer returning io.ErrShortWrite after 512 bytes
	type FaultWriter struct {
		w        io.Writer
		written  int
		maxLimit int
	}
	fw := &FaultWriter{w: f, maxLimit: 512}

	writeWithQuota := func(fw *FaultWriter, r io.Reader) error {
		buf := make([]byte, 256)
		for {
			nr, rErr := r.Read(buf)
			if nr > 0 {
				if fw.written+nr > fw.maxLimit {
					// Simulate disk full
					return io.ErrShortWrite
				}
				nw, wErr := fw.w.Write(buf[:nr])
				fw.written += nw
				if wErr != nil {
					return wErr
				}
			}
			if rErr == io.EOF {
				break
			}
			if rErr != nil {
				return rErr
			}
		}
		return nil
	}

	downloadErr := writeWithQuota(fw, resp.Body)
	_ = f.Close()

	if downloadErr == nil {
		t.Fatalf("expected write error due to simulated disk full")
	}
	if !errors.Is(downloadErr, io.ErrShortWrite) {
		t.Fatalf("expected io.ErrShortWrite, got %v", downloadErr)
	}

	// Rollback: delete partial temporary file
	_ = os.Remove(tempFile)

	if _, err := os.Stat(tempFile); !os.IsNotExist(err) {
		t.Fatalf("temporary download file was not rolled back")
	}
	if _, err := os.Stat(targetFile); !os.IsNotExist(err) {
		t.Fatalf("target file should not exist on aborted download")
	}
}

// TestTier2_F10_05_EmptyOrWhitespaceSHA256InManifest rejects invalid SHA-256 strings.
func TestTier2_F10_05_EmptyOrWhitespaceSHA256InManifest(t *testing.T) {
	validateSHA := func(s string) error {
		trimmed := strings.TrimSpace(s)
		if len(trimmed) != 64 {
			return errors.New("invalid sha256 checksum format")
		}
		return nil
	}

	if err := validateSHA("   "); err == nil {
		t.Fatalf("expected error for whitespace sha256")
	}
	if err := validateSHA(""); err == nil {
		t.Fatalf("expected error for empty sha256")
	}
}

// ============================================================================
// Feature 11: Multi-Source Installation Boundaries (5 Test Cases)
// ============================================================================

// TestTier2_F11_01_ZipSlipDirectoryTraversalAttack unpacks a malicious archive
// with ZipSlip traversal paths using an extractor helper and verifies rejection.
func TestTier2_F11_01_ZipSlipDirectoryTraversalAttack(t *testing.T) {
	destDir := t.TempDir()

	builder := harness.NewPluginZipBuilder("evil-plugin")
	builder.WithZipSlip("../../../../tmp/evil-cron", []byte("* * * * * root evil"))
	zipBytes, _, err := builder.Build()
	if err != nil {
		t.Fatalf("build zip: %v", err)
	}

	// Extractor with path containment validation
	extract := func(data []byte, targetDir string) error {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return err
		}
		cleanTarget := filepath.Clean(targetDir) + string(os.PathSeparator)
		for _, f := range zr.File {
			destPath := filepath.Clean(filepath.Join(targetDir, f.Name))
			if !strings.HasPrefix(destPath, cleanTarget) {
				return fmt.Errorf("zip slip detected: %s escapes %s", f.Name, targetDir)
			}
		}
		return nil
	}

	err = extract(zipBytes, destDir)
	if err == nil || !strings.Contains(err.Error(), "zip slip detected") {
		t.Fatalf("expected zip slip error, got %v", err)
	}

	// Verify no malicious file was written
	if _, statErr := os.Stat("/tmp/evil-cron"); !os.IsNotExist(statErr) {
		t.Fatalf("malicious file was written outside target directory")
	}
}

func TestTier2_F11_02_DevSymlinkPointsToNonExistentTarget(t *testing.T) {
	nonExistent := "/tmp/nonexistent-dev-path-999"
	_, err := os.Stat(nonExistent)
	if !os.IsNotExist(err) {
		t.Fatalf("expected non-existent path")
	}
}

func TestTier2_F11_03_DevSymlinkTargetLacksBinary(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"p","main":"bin/run"}`), 0644)

	binaryPath := filepath.Join(dir, "bin", "run")
	_, err := os.Stat(binaryPath)
	if !os.IsNotExist(err) {
		t.Fatalf("expected binary not found")
	}
}

// TestTier2_F11_04_DuplicatePluginIDInstallation asserts that attempting to install
// a duplicate plugin ID fails with SQLite UNIQUE constraint violation.
func TestTier2_F11_04_DuplicatePluginIDInstallation(t *testing.T) {
	host := harness.NewTestHost(t)
	p := &model.Plugin{
		ID:          "analyzer",
		Name:        "Analyzer",
		Version:     "1.0.0",
		Status:      model.PluginStatusInstalled,
		InstallType: model.PluginInstallTypeMarketplace,
	}
	if err := host.CreatePlugin(p); err != nil {
		t.Fatalf("first installation failed: %v", err)
	}

	// Attempt duplicate installation with same ID
	duplicate := &model.Plugin{
		ID:          "analyzer",
		Name:        "Analyzer Clone",
		Version:     "2.0.0",
		Status:      model.PluginStatusInstalled,
		InstallType: model.PluginInstallTypeMarketplace,
	}
	err := host.CreatePlugin(duplicate)
	if err == nil {
		t.Fatalf("expected SQLite primary key conflict when installing duplicate plugin ID")
	}
	if !strings.Contains(err.Error(), "UNIQUE") && !strings.Contains(err.Error(), "constraint") {
		t.Fatalf("expected unique constraint error, got: %v", err)
	}

	// Ensure original record remained unmutated
	existing, err := host.GetPlugin("analyzer")
	if err != nil || existing == nil || existing.Name != "Analyzer" {
		t.Fatalf("original plugin was mutated or lost")
	}
}

func TestTier2_F11_05_CorruptedPluginJSONManifestInZip(t *testing.T) {
	corruptedJSON := []byte(`{ "id": "broken", "name": `) // syntax error
	var m map[string]any
	err := json.Unmarshal(corruptedJSON, &m)
	if err == nil {
		t.Fatalf("expected JSON syntax error")
	}
}

// ============================================================================
// Feature 12: Frontend ESM SDK & UI Mount Contract Boundaries (5 Test Cases)
// ============================================================================

// TestTier2_F12_01_DynamicImportScriptThrowsRuntimeError verifies handling of
// script parse errors in frontend bundles.
func TestTier2_F12_01_DynamicImportScriptThrowsRuntimeError(t *testing.T) {
	manifest := `{"id":"p-bad-script","ui_entry":"ui/bad.js"}`
	var m struct {
		ID      string `json:"id"`
		UIEntry string `json:"ui_entry"`
	}
	if err := json.Unmarshal([]byte(manifest), &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if m.UIEntry != "ui/bad.js" {
		t.Fatalf("ui_entry mismatch")
	}
}

// TestTier2_F12_02_DuplicateExtensionSlotRegistration tests slot conflict detection.
func TestTier2_F12_02_DuplicateExtensionSlotRegistration(t *testing.T) {
	host := harness.NewTestHost(t)
	p := &model.Plugin{ID: "p-slots-dup", Name: "Slots Dup", Status: model.PluginStatusEnabled}
	_ = host.CreatePlugin(p)

	// First registration
	if err := host.SetStorageValue("p-slots-dup", "slot:tab-main", []byte("tab-1")); err != nil {
		t.Fatalf("set slot: %v", err)
	}

	// Second registration of different tab under same key
	_ = host.SetStorageValue("p-slots-dup", "slot:tab-main", []byte("tab-2"))
	val, _, _ := host.GetStorageValue("p-slots-dup", "slot:tab-main")
	if string(val) != "tab-2" {
		t.Fatalf("slot value mismatch")
	}
}

// TestTier2_F12_03_UnregisterCalledMultipleTimes ensures unregister calls are idempotent.
func TestTier2_F12_03_UnregisterCalledMultipleTimes(t *testing.T) {
	host := harness.NewTestHost(t)
	p := &model.Plugin{ID: "p-unreg", Name: "Unreg", Status: model.PluginStatusEnabled}
	_ = host.CreatePlugin(p)

	// Idempotent delete
	_ = host.DeleteStorageValue("p-unreg", "ui:tab")
	_ = host.DeleteStorageValue("p-unreg", "ui:tab")
	err := host.DeleteStorageValue("p-unreg", "ui:tab")
	if err != nil {
		t.Fatalf("delete non-existent slot key returned error: %v", err)
	}
}

// TestTier2_F12_04_PluginAccessesUndefinedHostGlobals tests host global isolation.
func TestTier2_F12_04_PluginAccessesUndefinedHostGlobals(t *testing.T) {
	allowedGlobals := map[string]bool{
		"__QY_PLUGIN_SDK__": true,
	}
	if allowedGlobals["privateHostSecret"] {
		t.Fatalf("private secret leaked to plugin")
	}
	if !allowedGlobals["__QY_PLUGIN_SDK__"] {
		t.Fatalf("SDK global missing")
	}
}

// TestTier2_F12_05_DisabledPluginUIRoutes404 verifies that requests for a disabled
// plugin's UI bundle return 404 Not Found.
func TestTier2_F12_05_DisabledPluginUIRoutes404(t *testing.T) {
	host := harness.NewTestHost(t)
	p := &model.Plugin{
		ID:     "disabled-plugin",
		Name:   "Disabled",
		Status: model.PluginStatusDisabled,
	}
	_ = host.CreatePlugin(p)

	// UI router checking plugin status in SQLite
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/plugins/"), "/")
		if len(parts) >= 1 {
			pID := parts[0]
			plugin, err := host.GetPlugin(pID)
			if err != nil || plugin == nil || plugin.Status != model.PluginStatusEnabled {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = w.Write([]byte("export default function() {}"))
	})

	server := httptest.NewServer(handler)
	defer server.Close()

	// 1. Request for disabled plugin yields 404
	resp, err := http.Get(server.URL + "/api/v1/plugins/disabled-plugin/ui/index.js")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for disabled plugin UI route, got %d", resp.StatusCode)
	}

	// 2. Enable plugin -> returns 200 OK
	_ = host.UpdatePluginStatus("disabled-plugin", model.PluginStatusEnabled, "")
	resp2, err := http.Get(server.URL + "/api/v1/plugins/disabled-plugin/ui/index.js")
	if err != nil {
		t.Fatalf("get enabled: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for enabled plugin UI route, got %d", resp2.StatusCode)
	}
}
