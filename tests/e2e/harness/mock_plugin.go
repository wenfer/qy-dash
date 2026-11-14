package harness

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

var (
	mockPluginMu       sync.Mutex
	mockPluginBinPath  string
	mockPluginTempDir  string
	mockPluginOnce     sync.Once
	mockPluginBuildErr error
)

// GetMockPluginBinary compiles cmd/mockplugin into a temporary binary once per test run,
// while pruning any stale directories from previous aborted runs.
func GetMockPluginBinary(t *testing.T) string {
	t.Helper()

	mockPluginMu.Lock()
	defer mockPluginMu.Unlock()

	mockPluginOnce.Do(func() {
		// Clean up any stale directories left behind by previous interrupted test runs
		staleDirs, _ := filepath.Glob(filepath.Join(os.TempDir(), "qy-mockplugin-bin-*"))
		for _, d := range staleDirs {
			_ = os.RemoveAll(d)
		}

		tmpDir, err := os.MkdirTemp("", "qy-mockplugin-bin-*")
		if err != nil {
			mockPluginBuildErr = fmt.Errorf("failed to create temp bin dir: %w", err)
			return
		}
		binPath := filepath.Join(tmpDir, "mockplugin")

		// Compile pure Go binary with CGO_ENABLED=0
		cmd := exec.Command("go", "build", "-o", binPath, "qy-dash/tests/e2e/harness/cmd/mockplugin")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			_ = os.RemoveAll(tmpDir)
			mockPluginBuildErr = fmt.Errorf("failed to compile mockplugin binary: %w (output: %s)", err, string(out))
			return
		}

		mockPluginBinPath = binPath
		mockPluginTempDir = tmpDir
	})

	if mockPluginBuildErr != nil {
		t.Fatalf("mockplugin binary not available: %v", mockPluginBuildErr)
	}
	return mockPluginBinPath
}

// CleanupMockPluginBinary removes the temporary compilation directory and binary.
// Can be called via TestMain or test cleanup hooks to ensure zero temporary directory leakage.
func CleanupMockPluginBinary() {
	mockPluginMu.Lock()
	defer mockPluginMu.Unlock()

	if mockPluginTempDir != "" {
		_ = os.RemoveAll(mockPluginTempDir)
		mockPluginTempDir = ""
		mockPluginBinPath = ""
		mockPluginOnce = sync.Once{}
	}
}

// MockBehavior defines programmed responses and fault injections for MockPlugin.
type MockBehavior struct {
	Mode                 string        `json:"mode,omitempty"`                   // "normal", "crash_on_start", "crash_after_packets", "hang", "fail_init"
	CrashPacketThreshold int           `json:"crash_packet_threshold,omitempty"` // crash when received packet count reaches this
	CrashSignal          string        `json:"crash_signal,omitempty"`           // "SIGKILL", "SIGSEGV", or exit code like "EXIT_1"
	HandshakeDelayMs     int           `json:"handshake_delay_ms,omitempty"`     // duration to sleep before HandshakeReq
	BadAuthToken         bool          `json:"bad_auth_token,omitempty"`         // send corrupted auth token
	IgnoreSIGTERM        bool          `json:"ignore_sigterm,omitempty"`         // trap and ignore SIGTERM
	SendCorruptMagic     bool          `json:"send_corrupt_magic,omitempty"`     // send invalid magic 0xDEADBEEF
	SendOversizedPayload bool          `json:"send_oversized_payload,omitempty"` // send length > 16MB
	HeartbeatDelayMs     int           `json:"heartbeat_delay_ms,omitempty"`     // delay responding to ping
	AutoWriteKVKey       string        `json:"auto_write_kv_key,omitempty"`      // automatically write this key upon start
	AutoWriteKVVal       string        `json:"auto_write_kv_val,omitempty"`      // value to write
	DumpEnvOnStart       bool          `json:"dump_env_on_start,omitempty"`
	SpawnGrandchild      bool          `json:"spawn_grandchild,omitempty"`
	GrandchildPIDFile    string        `json:"grandchild_pid_file,omitempty"`
	PrintLogLines        int           `json:"print_log_lines,omitempty"`
	ComputeEWMA          bool          `json:"compute_ewma,omitempty"`
	EWMAAlpha            float64       `json:"ewma_alpha,omitempty"`
	FlushEWMAAfterCount  int           `json:"flush_ewma_after_count,omitempty"`
	HeartbeatDelay       time.Duration `json:"-"`
}

// WriteMockBehaviorConfigFile writes mock_behavior.json into the target directory.
func WriteMockBehaviorConfigFile(dir string, b MockBehavior) error {
	if b.HeartbeatDelay > 0 && b.HeartbeatDelayMs == 0 {
		b.HeartbeatDelayMs = int(b.HeartbeatDelay.Milliseconds())
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "mock_behavior.json"), data, 0644)
}
