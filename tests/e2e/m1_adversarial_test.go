package e2e

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/plugin/ipc"
	"qy-dash/internal/plugin/supervisor"
	"qy-dash/internal/store"
	"qy-dash/tests/e2e/harness"
)

// 1. Adversarial Test: UDS IPC Framing Boundary Limits & Corruption
func TestAdversarial_FramingBoundaryAndCorruption(t *testing.T) {
	// A. Exact 16MB boundary payload
	exactPayload := make([]byte, ipc.MaxPayloadSize)
	exactPayload[0] = 0xAA
	exactPayload[len(exactPayload)-1] = 0xBB

	frame := ipc.NewFrame(ipc.TypeMetricsEvent, 100, exactPayload)
	if err := frame.Validate(); err != nil {
		t.Fatalf("16MB exact frame should be valid, got: %v", err)
	}

	// B. Oversized 16MB + 1 byte
	oversized := make([]byte, ipc.MaxPayloadSize+1)
	badFrame := ipc.NewFrame(ipc.TypeMetricsEvent, 101, oversized)
	if err := badFrame.Validate(); err == nil {
		t.Fatalf("16MB + 1 byte frame should be rejected by Validate()")
	}

	// C. Over short UDS socket (avoid macOS 104-byte limit): Send corrupted magic and verify rejection
	sockDir, err := os.MkdirTemp("", "qys-")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(sockDir)
	sockPath := filepath.Join(sockDir, "fuzz.sock")

	l, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("failed to listen on UDS: %v", err)
	}
	defer l.Close()

	readErrCh := make(chan error, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			readErrCh <- err
			return
		}
		defer conn.Close()

		_, rErr := ipc.ReadFrame(conn)
		readErrCh <- rErr
	}()

	clientConn, err := net.Dial("unix", sockPath)
	if err != nil {
		t.Fatalf("failed to dial UDS: %v", err)
	}
	defer clientConn.Close()

	// Send header with corrupt magic
	var corruptHdr [ipc.HeaderSize]byte
	binary.BigEndian.PutUint32(corruptHdr[0:4], 0xDEADBEEF)
	corruptHdr[4] = ipc.Version
	_, _ = clientConn.Write(corruptHdr[:])

	select {
	case rErr := <-readErrCh:
		if rErr == nil {
			t.Errorf("expected ReadFrame to fail on corrupted magic")
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("ReadFrame timed out waiting for corrupted magic rejection")
	}
}

// 2. Adversarial Test: sync.Pool High Throughput Buffer Churn
func TestAdversarial_SyncPoolBufferChurn(t *testing.T) {
	const (
		concurrency = 25
		iterations  = 1000
	)

	var wg sync.WaitGroup
	wg.Add(concurrency)

	for c := 0; c < concurrency; c++ {
		go func(cid int) {
			defer wg.Done()
			p1, p2 := net.Pipe()
			defer p1.Close()
			defer p2.Close()

			payload := bytes.Repeat([]byte{byte(cid)}, 2048) // 2KB payload
			sendFrame := ipc.NewFrame(ipc.TypePing, uint32(cid), payload)
			encoded, _ := ipc.EncodeFrame(sendFrame)

			go func() {
				for i := 0; i < iterations; i++ {
					_, _ = p1.Write(encoded)
				}
			}()

			for i := 0; i < iterations; i++ {
				f, err := ipc.ReadFramePooled(p2)
				if err != nil {
					t.Errorf("worker %d iter %d: ReadFramePooled failed: %v", cid, i, err)
					return
				}
				if f.SeqID != uint32(cid) {
					t.Errorf("worker %d: seqID mismatch", cid)
				}
				ipc.ReleaseFrame(f)
			}
		}(c)
	}

	wg.Wait()
}

// 3. Adversarial Test: Sub-10ms Crash Detection Latency SLA
func TestAdversarial_CrashDetectionLatencySLA(t *testing.T) {
	mockBin := harness.GetMockPluginBinary(t)

	const runs = 20
	latencies := make([]time.Duration, runs)

	for i := 0; i < runs; i++ {
		sockDir, err := os.MkdirTemp("", "qys-")
		if err != nil {
			t.Fatalf("failed to create temp dir: %v", err)
		}
		defer os.RemoveAll(sockDir)
		sockPath := filepath.Join(sockDir, "sla.sock")

		l, err := net.Listen("unix", sockPath)
		if err != nil {
			t.Fatalf("failed to listen on socket: %v", err)
		}
		defer l.Close()

		go func() {
			c, _ := l.Accept()
			if c != nil {
				defer c.Close()
				buf := make([]byte, 256)
				for {
					if _, err := c.Read(buf); err != nil {
						break
					}
				}
			}
		}()

		detectedCh := make(chan time.Time, 1)

		dataDir := t.TempDir()
		_ = harness.WriteMockBehaviorConfigFile(dataDir, harness.MockBehavior{
			Mode: "hang",
		})

		sup := supervisor.NewSupervisor(supervisor.SupervisorConfig{
			PluginID:   fmt.Sprintf("sla-plugin-%d", i),
			BinaryPath: mockBin,
			SocketPath: sockPath,
			Token:      "tok",
			DataDir:    dataDir,
			OnExit: func(id string, code int, err error, unexpected bool) {
				detectedCh <- time.Now()
			},
		})

		if err := sup.Start(context.Background()); err != nil {
			t.Fatalf("run %d Start failed: %v", i, err)
		}

		// Wait for process to establish and enter running state
		time.Sleep(30 * time.Millisecond)
		pid := sup.PID()
		if pid <= 0 {
			t.Fatalf("run %d: process PID not recorded", i)
		}

		// Abruptly kill the running process with SIGKILL (simulating unhandled crash/OOM)
		killTime := time.Now()
		_ = syscall.Kill(pid, syscall.SIGKILL)

		select {
		case exitTime := <-detectedCh:
			lat := exitTime.Sub(killTime)
			latencies[i] = lat
			state, _ := sup.FSM().Current()
			if state != supervisor.StateCrashed {
				t.Fatalf("expected state %s after SIGKILL crash, got %s", supervisor.StateCrashed, state)
			}
		case <-time.After(1 * time.Second):
			t.Fatalf("run %d crash not detected in 1s", i)
		}
	}

	// Verify SLA: pure crash detection must be well below 10ms
	var total time.Duration
	for i, lat := range latencies {
		total += lat
		if lat > 10*time.Millisecond {
			t.Errorf("run %d latency %v exceeds 10ms", i, lat)
		}
	}
	avg := total / time.Duration(runs)
	t.Logf("Empirical crash detection SLA check over %d runs: average=%v", runs, avg)
	if avg > 10*time.Millisecond {
		t.Errorf("average crash detection latency %v exceeds 10ms target", avg)
	}
}

// 4. Adversarial Test: Graceful Termination SIGTERM -> SIGKILL Escalation
func TestAdversarial_GracefulTerminationEscalation(t *testing.T) {
	mockBin := harness.GetMockPluginBinary(t)

	// Scenario A: Cooperative child handles SIGTERM and exits cleanly
	{
		sockDir, err := os.MkdirTemp("", "qys-")
		if err != nil {
			t.Fatalf("failed to create sock dir: %v", err)
		}
		defer os.RemoveAll(sockDir)
		sockPath := filepath.Join(sockDir, "coop.sock")

		l, err := net.Listen("unix", sockPath)
		if err != nil {
			t.Fatalf("failed to listen on socket: %v", err)
		}
		defer l.Close()

		connected := make(chan struct{})
		go func() {
			c, err := l.Accept()
			if err != nil {
				return
			}
			close(connected)
			if c != nil {
				defer c.Close()
				// Read frames until connection drops
				buf := make([]byte, 256)
				for {
					if _, err := c.Read(buf); err != nil {
						break
					}
				}
			}
		}()

		dataDir := t.TempDir()
		_ = harness.WriteMockBehaviorConfigFile(dataDir, harness.MockBehavior{
			Mode: "hang",
		})

		supCoop := supervisor.NewSupervisor(supervisor.SupervisorConfig{
			PluginID:   "coop-plugin",
			BinaryPath: mockBin,
			SocketPath: sockPath,
			Token:      "tok",
			DataDir:    dataDir,
		})

		if err := supCoop.Start(context.Background()); err != nil {
			t.Fatalf("coop Start failed: %v", err)
		}
		select {
		case <-connected:
		case <-time.After(3 * time.Second):
			t.Fatalf("coop process failed to connect in time")
		}

		start := time.Now()
		if err := supCoop.Stop(2 * time.Second); err != nil {
			t.Fatalf("coop Stop failed: %v", err)
		}
		duration := time.Since(start)

		if duration > 500*time.Millisecond {
			t.Errorf("cooperative process took too long to terminate on SIGTERM: %v", duration)
		}
		state, _ := supCoop.FSM().Current()
		if state != supervisor.StateStopped {
			t.Errorf("expected STOPPED state, got %v", state)
		}
	}

	// Scenario B: Uncooperative child ignores SIGTERM, supervisor must escalate to SIGKILL
	{
		sockDir, err := os.MkdirTemp("", "qys-")
		if err != nil {
			t.Fatalf("failed to create sock dir: %v", err)
		}
		defer os.RemoveAll(sockDir)
		sockPath := filepath.Join(sockDir, "hung.sock")

		l, err := net.Listen("unix", sockPath)
		if err != nil {
			t.Fatalf("failed to listen on socket: %v", err)
		}
		defer l.Close()

		connected := make(chan struct{})
		go func() {
			c, err := l.Accept()
			if err != nil {
				return
			}
			close(connected)
			if c != nil {
				defer c.Close()
				buf := make([]byte, 256)
				for {
					if _, err := c.Read(buf); err != nil {
						break
					}
				}
			}
		}()

		dataDir := t.TempDir()
		_ = harness.WriteMockBehaviorConfigFile(dataDir, harness.MockBehavior{
			Mode:          "hang",
			IgnoreSIGTERM: true, // traps and ignores SIGTERM
		})

		gracePeriod := 200 * time.Millisecond
		supHung := supervisor.NewSupervisor(supervisor.SupervisorConfig{
			PluginID:    "hung-plugin",
			BinaryPath:  mockBin,
			SocketPath:  sockPath,
			Token:       "tok",
			DataDir:     dataDir,
			GracePeriod: gracePeriod,
		})

		if err := supHung.Start(context.Background()); err != nil {
			t.Fatalf("hung Start failed: %v", err)
		}
		select {
		case <-connected:
		case <-time.After(3 * time.Second):
			t.Fatalf("hung process failed to connect in time")
		}

		start := time.Now()
		if err := supHung.Stop(gracePeriod); err != nil {
			t.Fatalf("hung Stop failed: %v", err)
		}
		duration := time.Since(start)

		if duration < gracePeriod {
			t.Errorf("hung process was killed before grace period expired: %v < %v", duration, gracePeriod)
		}
		if duration > gracePeriod+600*time.Millisecond {
			t.Errorf("hung process SIGKILL escalation took too long: %v", duration)
		}
		state, _ := supHung.FSM().Current()
		if state != supervisor.StateStopped {
			t.Errorf("expected STOPPED state, got %v", state)
		}
	}
}

// 5. Adversarial Test: Circuit Breaker Tripping After 5 Rapid Crashes
func TestAdversarial_CircuitBreakerTripping(t *testing.T) {
	cb := supervisor.NewCircuitBreaker(5, 5*time.Minute)
	now := time.Now()

	expectedBackoffs := []time.Duration{
		1 * time.Second,
		2 * time.Second,
		4 * time.Second,
		8 * time.Second,
	}

	for i := 0; i < 4; i++ {
		tripped, backoff := cb.RecordCrash(now.Add(time.Duration(i*5) * time.Second))
		if tripped {
			t.Fatalf("crash %d should not trip breaker", i+1)
		}
		if backoff != expectedBackoffs[i] {
			t.Errorf("crash %d expected backoff %v, got %v", i+1, expectedBackoffs[i], backoff)
		}
	}

	// 5th crash within window must trip
	tripped, backoff := cb.RecordCrash(now.Add(25 * time.Second))
	if !tripped {
		t.Fatalf("5th crash should trip breaker")
	}
	if backoff != 0 {
		t.Errorf("tripped breaker backoff should be 0, got %v", backoff)
	}
	if !cb.IsTripped() {
		t.Errorf("cb.IsTripped() should be true")
	}
}

// 6. Adversarial Test: Multi-Tenant Storage Isolation Under Attack
func TestAdversarial_MultiTenantStorageIsolation(t *testing.T) {
	host := harness.NewTestHost(t)
	defer host.Close()

	repo := store.NewPluginRepository(host.DB)

	// Create Plugin A and Plugin B
	err := repo.Create(&model.Plugin{
		ID:          "tenant-alpha",
		Name:        "Tenant Alpha",
		Version:     "1.0.0",
		Status:      model.PluginStatusInstalled,
		InstallType: model.PluginInstallTypeZip,
	})
	if err != nil {
		t.Fatalf("failed to create tenant-alpha: %v", err)
	}

	err = repo.Create(&model.Plugin{
		ID:          "tenant-beta",
		Name:        "Tenant Beta",
		Version:     "1.0.0",
		Status:      model.PluginStatusInstalled,
		InstallType: model.PluginInstallTypeZip,
	})
	if err != nil {
		t.Fatalf("failed to create tenant-beta: %v", err)
	}

	// Attack 1: Key with Path Traversal (e.g. "../tenant-beta/secret")
	attackKey := "../tenant-beta/secret"
	if err := repo.StorageSet("tenant-alpha", attackKey, []byte("alpha_stolen_attempt")); err != nil {
		t.Fatalf("StorageSet failed: %v", err)
	}

	// Verify Tenant Beta cannot see attackKey
	betaVal, err := repo.StorageGet("tenant-beta", attackKey)
	if err != nil {
		t.Fatalf("StorageGet failed: %v", err)
	}
	if betaVal != nil {
		t.Fatalf("breach: tenant-beta could see tenant-alpha's key '%s'!", attackKey)
	}

	// Attack 2: SQL Injection Key (e.g. "' OR 1=1 --")
	sqlInjKey := "' OR '1'='1"
	if err := repo.StorageSet("tenant-alpha", sqlInjKey, []byte("sql_inj_payload")); err != nil {
		t.Fatalf("StorageSet sql injection key failed: %v", err)
	}

	// Tenant Beta listing keys should return 0 keys despite injection attempt
	betaKeys, err := repo.StorageListKeys("tenant-beta", "")
	if err != nil {
		t.Fatalf("StorageListKeys failed: %v", err)
	}
	if len(betaKeys) != 0 {
		t.Fatalf("breach: tenant-beta saw keys from SQL injection: %v", betaKeys)
	}

	// Attack 3: Storage Value Exceeding 4MB limit
	oversizedVal := make([]byte, store.MaxStorageValueLength+1)
	if err := repo.StorageSet("tenant-alpha", "oversized", oversizedVal); err == nil {
		t.Fatalf("expected StorageSet to reject value exceeding 4MB")
	}

	// Attack 4: Storage Key Exceeding 256 bytes
	oversizedKey := string(bytes.Repeat([]byte("K"), store.MaxStorageKeyLength+1))
	if err := repo.StorageSet("tenant-alpha", oversizedKey, []byte("val")); err == nil {
		t.Fatalf("expected StorageSet to reject key exceeding 256 bytes")
	}

	// Attack 5: Cascading Deletion
	// Delete tenant-alpha, its storage must be automatically purged by SQLite foreign key cascade
	if err := repo.Delete("tenant-alpha"); err != nil {
		t.Fatalf("failed to delete tenant-alpha: %v", err)
	}
	count, err := repo.StorageCount("tenant-alpha")
	if err != nil {
		t.Fatalf("StorageCount failed: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 entries after tenant-alpha deletion, got %d", count)
	}
}
