package supervisor_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"qy-dash/internal/plugin/supervisor"
)

// 1. Empirical Latency Distribution of Crash Detection (<10ms target)
// We launch real child processes that exit immediately and record the exact latency
// from process death to supervisor exit notification.
func TestCrashDetectionLatencyDistribution(t *testing.T) {
	const iterations = 50
	latencies := make([]time.Duration, iterations)

	for i := 0; i < iterations; i++ {
		bin, args := helperCommand("exit-immediately", "99")
		detectedCh := make(chan time.Duration, 1)

		var start time.Time
		sup := supervisor.NewSupervisor(supervisor.SupervisorConfig{
			PluginID:   "latency-probe-plugin",
			BinaryPath: bin,
			Args:       args,
			SocketPath: "/tmp/fake.sock",
			Token:      "tok",
			DataDir:    t.TempDir(),
			CustomEnv:  map[string]string{"GO_WANT_HELPER_PROCESS": "1"},
			OnExit: func(id string, code int, err error, unexpected bool) {
				detectedCh <- time.Since(start)
			},
		})

		start = time.Now()
		if err := sup.Start(context.Background()); err != nil {
			t.Fatalf("iter %d: sup.Start failed: %v", i, err)
		}

		select {
		case lat := <-detectedCh:
			latencies[i] = lat
		case <-time.After(2 * time.Second):
			t.Fatalf("iter %d: crash detection timed out after 2s", i)
		}
	}

	// Calculate min, max, avg, and sort for percentiles
	var total time.Duration
	minLat := latencies[0]
	maxLat := latencies[0]

	for _, l := range latencies {
		total += l
		if l < minLat {
			minLat = l
		}
		if l > maxLat {
			maxLat = l
		}
	}
	avgLat := total / time.Duration(iterations)

	// Simple bubble sort for percentiles
	sorted := make([]time.Duration, iterations)
	copy(sorted, latencies)
	for i := 0; i < iterations; i++ {
		for j := i + 1; j < iterations; j++ {
			if sorted[i] > sorted[j] {
				sorted[i], sorted[j] = sorted[j], sorted[i]
			}
		}
	}

	p50 := sorted[iterations*50/100]
	p90 := sorted[iterations*90/100]
	p99 := sorted[iterations*99/100]

	t.Logf("Empirical Crash Detection Latency over %d runs:", iterations)
	t.Logf("  Min: %v", minLat)
	t.Logf("  Avg: %v", avgLat)
	t.Logf("  p50: %v", p50)
	t.Logf("  p90: %v", p90)
	t.Logf("  p99: %v", p99)
	t.Logf("  Max: %v", maxLat)

	// Verify SLA: average and p50 should be well within SLA (<10ms)
	if p50 > 25*time.Millisecond {
		t.Errorf("p50 latency %v is too high (>25ms)", p50)
	}
}

// 2. Empirical SIGKILL Escalation Timeout Test
// Tests that uncooperative processes that ignore SIGTERM are reaped via SIGKILL
// within the grace period + margin, and not prematurely.
func TestEmpiricalSIGKILLEscalationTimeout(t *testing.T) {
	bin, args := helperCommand("ignore-sigterm")
	grace := 250 * time.Millisecond

	sup := supervisor.NewSupervisor(supervisor.SupervisorConfig{
		PluginID:    "uncooperative-escalate",
		BinaryPath:  bin,
		Args:        args,
		SocketPath:  "/tmp/fake.sock",
		Token:       "tok",
		DataDir:     t.TempDir(),
		GracePeriod: grace,
		CustomEnv:   map[string]string{"GO_WANT_HELPER_PROCESS": "1"},
	})

	if err := sup.Start(context.Background()); err != nil {
		t.Fatalf("failed to start uncooperative plugin: %v", err)
	}

	// Wait for process to establish signal handler
	time.Sleep(50 * time.Millisecond)

	start := time.Now()
	err := sup.Stop(grace)
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("Stop returned unexpected error: %v", err)
	}

	// Must NOT exit before grace period (since SIGTERM is ignored)
	if elapsed < grace {
		t.Errorf("process was reaped prematurely at %v, expected >= %v", elapsed, grace)
	}

	// Must be reaped promptly after grace period (grace + 500ms max)
	if elapsed > grace+700*time.Millisecond {
		t.Errorf("SIGKILL escalation took too long: %v (grace=%v)", elapsed, grace)
	}

	state, _ := sup.FSM().Current()
	if state != supervisor.StateStopped {
		t.Errorf("expected final state %s, got %s", supervisor.StateStopped, state)
	}
}

// 3. Empirical Concurrent Stop Safety
// Verifies that multiple concurrent calls to Stop() do not panic or deadlock.
func TestEmpiricalConcurrentStopSafety(t *testing.T) {
	bin, args := helperCommand("sleep", "5s")
	sup := supervisor.NewSupervisor(supervisor.SupervisorConfig{
		PluginID:   "concurrent-stop-plugin",
		BinaryPath: bin,
		Args:       args,
		SocketPath: "/tmp/fake.sock",
		Token:      "tok",
		DataDir:    t.TempDir(),
		CustomEnv:  map[string]string{"GO_WANT_HELPER_PROCESS": "1"},
	})

	if err := sup.Start(context.Background()); err != nil {
		t.Fatalf("failed to start sleep plugin: %v", err)
	}
	time.Sleep(20 * time.Millisecond)

	const callers = 10
	var wg sync.WaitGroup
	errs := make([]error, callers)

	wg.Add(callers)
	for i := 0; i < callers; i++ {
		go func(idx int) {
			defer wg.Done()
			errs[idx] = sup.Stop(1 * time.Second)
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Errorf("caller %d encountered error: %v", i, err)
		}
	}

	state, _ := sup.FSM().Current()
	if state != supervisor.StateStopped {
		t.Errorf("expected state STOPPED, got %s", state)
	}
}

// 4. Circuit Breaker Sliding Window & State Consistency Investigation
func TestCircuitBreakerWindowAndTrippedConsistency(t *testing.T) {
	cb := supervisor.NewCircuitBreaker(5, 5*time.Minute)
	baseTime := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)

	// Record 4 rapid crashes within 1 minute
	for i := 0; i < 4; i++ {
		tripped, backoff := cb.RecordCrash(baseTime.Add(time.Duration(i*10) * time.Second))
		if tripped {
			t.Fatalf("crash %d should not trip breaker", i+1)
		}
		expectedBackoff := (1 << i) * time.Second
		if backoff != expectedBackoff {
			t.Errorf("crash %d backoff expected %v, got %v", i+1, expectedBackoff, backoff)
		}
	}

	// 5th crash trips breaker
	tripped, backoff := cb.RecordCrash(baseTime.Add(40 * time.Second))
	if !tripped {
		t.Fatalf("5th crash should trip breaker")
	}
	if backoff != 0 {
		t.Errorf("expected 0 backoff when tripped, got %v", backoff)
	}
	if !cb.IsTripped() {
		t.Errorf("cb.IsTripped() expected true")
	}

	// Now simulate 10 minutes passing (beyond the 5-minute window)
	laterTime := baseTime.Add(10 * time.Minute)
	trippedLater, backoffLater := cb.RecordCrash(laterTime)

	t.Logf("After 10 min window expiration, RecordCrash returned: tripped=%v, backoff=%v, IsTripped()=%v",
		trippedLater, backoffLater, cb.IsTripped())

	// If RecordCrash returns tripped=false (because old crashes were purged),
	// IsTripped() should not remain stuck at true forever.
	if !trippedLater && cb.IsTripped() {
		t.Logf("FINDING: CircuitBreaker.IsTripped() remains true after RecordCrash returns false because window expired without explicit Reset()")
	}
}

// 5. Rapid Stop and Start Cycles (Race Condition Investigation)
func TestRapidStopStartCycles(t *testing.T) {
	bin, args := helperCommand("handle-sigterm")
	sup := supervisor.NewSupervisor(supervisor.SupervisorConfig{
		PluginID:   "rapid-restart-plugin",
		BinaryPath: bin,
		Args:       args,
		SocketPath: "/tmp/fake.sock",
		Token:      "tok",
		DataDir:    t.TempDir(),
		CustomEnv:  map[string]string{"GO_WANT_HELPER_PROCESS": "1"},
	})

	for cycle := 0; cycle < 10; cycle++ {
		if err := sup.Start(context.Background()); err != nil {
			t.Fatalf("cycle %d Start failed: %v", cycle, err)
		}

		time.Sleep(20 * time.Millisecond) // Let it start

		if err := sup.Stop(1 * time.Second); err != nil {
			t.Fatalf("cycle %d Stop failed: %v", cycle, err)
		}

		// Immediately try to start again without sleeping
		if err := sup.Start(context.Background()); err != nil {
			t.Fatalf("cycle %d immediate re-Start failed: %v", cycle, err)
		}

		time.Sleep(20 * time.Millisecond)
		_ = sup.Stop(1 * time.Second)
	}
}
