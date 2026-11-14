package supervisor_test

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"testing"
	"time"

	"qy-dash/internal/plugin/supervisor"
)

// TestHelperProcess serves as the mock child subprocess invoked by exec.Command in tests.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	defer os.Exit(0)

	args := os.Args
	for len(args) > 0 {
		if args[0] == "--" {
			args = args[1:]
			break
		}
		args = args[1:]
	}
	if len(args) == 0 {
		return
	}

	switch args[0] {
	case "exit-immediately":
		code, _ := strconv.Atoi(args[1])
		os.Exit(code)

	case "sleep":
		d, _ := time.ParseDuration(args[1])
		time.Sleep(d)

	case "check-stripped-env":
		// Verify forbidden host secrets are stripped
		if val := os.Getenv("SECRET"); val != "" {
			fmt.Fprintf(os.Stderr, "FORBIDDEN_ENV_LEAK: SECRET=%s\n", val)
			os.Exit(10)
		}
		if val := os.Getenv("ADMIN_PASS"); val != "" {
			fmt.Fprintf(os.Stderr, "FORBIDDEN_ENV_LEAK: ADMIN_PASS=%s\n", val)
			os.Exit(11)
		}
		// Verify required plugin parameters are present
		if os.Getenv("QY_PLUGIN_ID") == "" || os.Getenv("QY_PLUGIN_SOCKET") == "" || os.Getenv("QY_PLUGIN_TOKEN") == "" {
			fmt.Fprintf(os.Stderr, "MISSING_REQUIRED_PLUGIN_ENV\n")
			os.Exit(12)
		}
		os.Exit(0)

	case "handle-sigterm":
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGTERM)
		<-sigCh
		os.Exit(0) // Clean exit upon SIGTERM

	case "ignore-sigterm":
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGTERM)
		for {
			<-sigCh // Trap and ignore SIGTERM
		}
	}
}

// helperCommand builds an exec command targeting TestHelperProcess.
func helperCommand(subcmd string, extra ...string) (string, []string) {
	binary := os.Args[0]
	args := []string{"-test.run=TestHelperProcess", "--", subcmd}
	args = append(args, extra...)
	return binary, args
}

func TestStrippedEnvironment(t *testing.T) {
	bin, args := helperCommand("check-stripped-env")
	t.Setenv("SECRET", "super-secret-key-that-must-never-leak")
	t.Setenv("ADMIN_PASS", "admin-password-1234")

	exitCh := make(chan int, 1)
	sup := supervisor.NewSupervisor(supervisor.SupervisorConfig{
		PluginID:   "env-test-plugin",
		BinaryPath: bin,
		Args:       args,
		SocketPath: "/tmp/fake.sock",
		Token:      "test-token",
		DataDir:    t.TempDir(),
		CustomEnv:  map[string]string{"GO_WANT_HELPER_PROCESS": "1"},
		OnExit: func(id string, code int, err error, unexpected bool) {
			exitCh <- code
		},
	})

	if err := sup.Start(context.Background()); err != nil {
		t.Fatalf("failed to start supervisor: %v", err)
	}

	select {
	case code := <-exitCh:
		if code != 0 {
			t.Fatalf("check-stripped-env failed with code %d (host env leaked or missing plugin env)", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for env check helper")
	}
}

func TestMillisecondCrashDetection(t *testing.T) {
	bin, args := helperCommand("exit-immediately", "42")
	crashDetected := make(chan time.Duration, 1)
	start := time.Now()

	sup := supervisor.NewSupervisor(supervisor.SupervisorConfig{
		PluginID:   "crash-plugin",
		BinaryPath: bin,
		Args:       args,
		SocketPath: "/tmp/fake.sock",
		Token:      "tok",
		DataDir:    t.TempDir(),
		CustomEnv:  map[string]string{"GO_WANT_HELPER_PROCESS": "1"},
		OnExit: func(id string, code int, err error, unexpected bool) {
			elapsed := time.Since(start)
			if unexpected && code == 42 {
				crashDetected <- elapsed
			}
		},
	})

	start = time.Now()
	if err := sup.Start(context.Background()); err != nil {
		t.Fatalf("failed to start crash helper: %v", err)
	}

	select {
	case elapsed := <-crashDetected:
		t.Logf("Crash detected by supervisor in %v (target <10ms)", elapsed)
		state, _ := sup.FSM().Current()
		if state != supervisor.StateCrashed {
			t.Errorf("expected state %s, got %s", supervisor.StateCrashed, state)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("crash was not detected within 1 second")
	}
}

func TestGracefulTermination_SIGTERM(t *testing.T) {
	bin, args := helperCommand("handle-sigterm")
	sup := supervisor.NewSupervisor(supervisor.SupervisorConfig{
		PluginID:   "sigterm-plugin",
		BinaryPath: bin,
		Args:       args,
		SocketPath: "/tmp/fake.sock",
		Token:      "tok",
		DataDir:    t.TempDir(),
		CustomEnv:  map[string]string{"GO_WANT_HELPER_PROCESS": "1"},
	})

	if err := sup.Start(context.Background()); err != nil {
		t.Fatalf("failed to start: %v", err)
	}
	time.Sleep(50 * time.Millisecond) // Let process initialize

	start := time.Now()
	if err := sup.Stop(3 * time.Second); err != nil {
		t.Fatalf("stop returned error: %v", err)
	}
	elapsed := time.Since(start)

	if elapsed > 2*time.Second {
		t.Errorf("expected fast graceful termination upon SIGTERM, took %v", elapsed)
	}
	state, _ := sup.FSM().Current()
	if state != supervisor.StateStopped {
		t.Errorf("expected state %s, got %s", supervisor.StateStopped, state)
	}
}

func TestEscalationToSIGKILL(t *testing.T) {
	bin, args := helperCommand("ignore-sigterm")
	sup := supervisor.NewSupervisor(supervisor.SupervisorConfig{
		PluginID:    "uncooperative-plugin",
		BinaryPath:  bin,
		Args:        args,
		SocketPath:  "/tmp/fake.sock",
		Token:       "tok",
		DataDir:     t.TempDir(),
		GracePeriod: 300 * time.Millisecond, // Shortened for test speed
		CustomEnv:   map[string]string{"GO_WANT_HELPER_PROCESS": "1"},
	})

	if err := sup.Start(context.Background()); err != nil {
		t.Fatalf("failed to start: %v", err)
	}
	time.Sleep(50 * time.Millisecond)

	start := time.Now()
	// Process ignores SIGTERM; Stop must escalate to SIGKILL after 300ms
	if err := sup.Stop(300 * time.Millisecond); err != nil {
		t.Fatalf("stop failed to reap uncooperative process: %v", err)
	}
	elapsed := time.Since(start)

	if elapsed < 300*time.Millisecond {
		t.Errorf("expected wait before SIGKILL escalation, took %v", elapsed)
	}
	state, _ := sup.FSM().Current()
	if state != supervisor.StateStopped {
		t.Errorf("expected state %s, got %s", supervisor.StateStopped, state)
	}
}

func TestCircuitBreaker(t *testing.T) {
	cb := supervisor.NewCircuitBreaker(5, 5*time.Minute)
	now := time.Now()

	for i := 1; i <= 4; i++ {
		tripped, backoff := cb.RecordCrash(now.Add(time.Duration(i) * time.Second))
		if tripped {
			t.Fatalf("circuit breaker tripped prematurely at crash %d", i)
		}
		if backoff <= 0 {
			t.Fatalf("expected positive backoff at crash %d", i)
		}
	}

	// 5th crash trips breaker
	tripped, _ := cb.RecordCrash(now.Add(5 * time.Second))
	if !tripped || !cb.IsTripped() {
		t.Fatal("circuit breaker failed to trip on 5th crash")
	}

	cb.Reset()
	if cb.IsTripped() {
		t.Fatal("circuit breaker did not reset")
	}
}

func TestCircuitBreaker_SlidingWindowExpiryAndAutoRecovery(t *testing.T) {
	cb := supervisor.NewCircuitBreaker(5, 5*time.Minute)
	now := time.Now()

	// 1. Record 5 crashes to trip the breaker
	for i := 1; i <= 5; i++ {
		tripped, backoff := cb.RecordCrash(now.Add(time.Duration(i) * time.Second))
		if i < 5 {
			if tripped {
				t.Fatalf("crash %d should not have tripped breaker", i)
			}
			if backoff <= 0 {
				t.Fatalf("crash %d expected positive backoff", i)
			}
		} else {
			if !tripped {
				t.Fatal("5th crash should trip breaker")
			}
		}
	}

	if !cb.IsTripped() {
		t.Fatal("breaker should be tripped immediately after 5th crash")
	}

	// 2. Still in window at t + 3 minutes
	if !cb.IsTrippedAt(now.Add(3 * time.Minute)) {
		t.Fatal("breaker should remain tripped within 5-minute sliding window")
	}

	// 3. Purge window after 5 minutes and 10 seconds: auto-recovers WITHOUT a new crash
	if cb.IsTrippedAt(now.Add(5*time.Minute + 10*time.Second)) {
		t.Fatal("breaker should auto-recover (IsTripped=false) after sliding window expires")
	}

	// 4. Record new crash after window expiration: resets tripped to false and backoff to baseBackoff
	trippedLater, backoffLater := cb.RecordCrash(now.Add(6 * time.Minute))
	if trippedLater {
		t.Fatal("crash after window expiration should not trip breaker")
	}
	if backoffLater != 1*time.Second {
		t.Fatalf("expected backoff reset to 1s after window expiration, got %v", backoffLater)
	}
	if cb.IsTrippedAt(now.Add(6 * time.Minute)) {
		t.Fatal("breaker should remain untripped after single crash in new window")
	}
}

func TestSupervisor_RapidStopStartCycleStateConsistency(t *testing.T) {
	bin, args := helperCommand("handle-sigterm")
	sup := supervisor.NewSupervisor(supervisor.SupervisorConfig{
		PluginID:   "rapid-fsm-plugin",
		BinaryPath: bin,
		Args:       args,
		SocketPath: "/tmp/fake.sock",
		Token:      "tok",
		DataDir:    t.TempDir(),
		CustomEnv:  map[string]string{"GO_WANT_HELPER_PROCESS": "1"},
	})

	for cycle := 0; cycle < 10; cycle++ {
		if err := sup.Start(context.Background()); err != nil {
			t.Fatalf("cycle %d: Start failed: %v", cycle, err)
		}

		time.Sleep(10 * time.Millisecond)

		if err := sup.Stop(1 * time.Second); err != nil {
			t.Fatalf("cycle %d: Stop failed: %v", cycle, err)
		}

		// State must be strictly STOPPED immediately upon Stop returning
		state, _ := sup.FSM().Current()
		if state != supervisor.StateStopped {
			t.Fatalf("cycle %d: Stop returned but state is %s, expected STOPPED", cycle, state)
		}

		// Immediate re-Start must succeed (transition STOPPED -> STARTING is valid)
		if err := sup.Start(context.Background()); err != nil {
			t.Fatalf("cycle %d: immediate re-Start failed with: %v", cycle, err)
		}

		time.Sleep(10 * time.Millisecond)
		if err := sup.Stop(1 * time.Second); err != nil {
			t.Fatalf("cycle %d: final Stop failed: %v", cycle, err)
		}
	}
}
