package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// ExitHandler is called when a subprocess exits.
type ExitHandler func(pluginID string, exitCode int, err error, unexpected bool)

// SupervisorConfig holds settings for subprocess execution.
type SupervisorConfig struct {
	PluginID    string
	BinaryPath  string
	Args        []string
	SocketPath  string
	Token       string
	DataDir     string
	CustomEnv   map[string]string
	LogWriter   io.Writer
	OnExit      ExitHandler
	GracePeriod time.Duration
}

// Supervisor manages a single plugin subprocess lifecycle.
type Supervisor struct {
	mu         sync.Mutex
	cfg        SupervisorConfig
	fsm        *FSM
	breaker    *CircuitBreaker
	cmd        *exec.Cmd
	pid        int
	isStopping bool
	waitDone   chan struct{}
	cancelFn   context.CancelFunc
}

// NewSupervisor instantiates a subprocess supervisor.
func NewSupervisor(cfg SupervisorConfig) *Supervisor {
	if cfg.GracePeriod <= 0 {
		cfg.GracePeriod = 3 * time.Second
	}
	return &Supervisor{
		cfg:      cfg,
		fsm:      NewFSM(cfg.PluginID, StateInstalled),
		breaker:  NewCircuitBreaker(5, 5*time.Minute),
		waitDone: make(chan struct{}),
	}
}

// FSM returns the lifecycle state machine.
func (s *Supervisor) FSM() *FSM { return s.fsm }

// Breaker returns the circuit breaker.
func (s *Supervisor) Breaker() *CircuitBreaker { return s.breaker }

// PID returns current process ID, or 0 if not running.
func (s *Supervisor) PID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pid
}

// Start launches the plugin subprocess and starts the <10ms crash detector goroutine.
func (s *Supervisor) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.breaker.IsTripped() {
		return fmt.Errorf("plugin %s circuit breaker is open (exceeded max crashes)", s.cfg.PluginID)
	}

	state, _ := s.fsm.Current()
	if state == StateStarting || state == StateEnabled {
		return fmt.Errorf("plugin %s is already running", s.cfg.PluginID)
	}

	if err := s.fsm.TransitionTo(StateStarting); err != nil {
		return err
	}

	// Prepare data directory
	if s.cfg.DataDir != "" {
		if err := os.MkdirAll(s.cfg.DataDir, 0700); err != nil {
			_ = s.fsm.TransitionTo(StateCrashed)
			return fmt.Errorf("failed to create plugin data dir %s: %w", s.cfg.DataDir, err)
		}
	}

	subCtx, cancel := context.WithCancel(ctx)
	s.cancelFn = cancel
	cmd := exec.CommandContext(subCtx, s.cfg.BinaryPath, s.cfg.Args...)
	cmd.Dir = s.cfg.DataDir
	cmd.Env = BuildStrippedEnv(EnvConfig{
		PluginID:   s.cfg.PluginID,
		SocketPath: s.cfg.SocketPath,
		Token:      s.cfg.Token,
		DataDir:    s.cfg.DataDir,
		CustomEnv:  s.cfg.CustomEnv,
	})

	if s.cfg.LogWriter != nil {
		cmd.Stdout = s.cfg.LogWriter
		cmd.Stderr = s.cfg.LogWriter
	}

	if err := cmd.Start(); err != nil {
		s.cancelFn()
		s.cancelFn = nil
		_ = s.fsm.TransitionTo(StateCrashed)
		return fmt.Errorf("failed to exec plugin %s: %w", s.cfg.PluginID, err)
	}

	s.cmd = cmd
	s.pid = cmd.Process.Pid
	s.isStopping = false
	s.waitDone = make(chan struct{})

	// Asynchronous cmd.Wait() watcher for <10ms exit detection
	go s.watchExit(cmd)

	return nil
}

// watchExit waits on process termination and triggers immediate state transition.
func (s *Supervisor) watchExit(cmd *exec.Cmd) {
	exitErr := cmd.Wait()
	exitTime := time.Now().UTC()

	s.mu.Lock()
	pid := s.pid
	isStopping := s.isStopping
	waitDone := s.waitDone
	s.pid = 0
	s.cmd = nil
	s.isStopping = false
	if s.cancelFn != nil {
		s.cancelFn()
		s.cancelFn = nil
	}
	s.mu.Unlock()

	exitCode := 0
	if exitErr != nil {
		var exitError *exec.ExitError
		if errors.As(exitErr, &exitError) {
			exitCode = exitError.ExitCode()
		} else {
			exitCode = -1
		}
	}

	unexpected := !isStopping
	if unexpected {
		_ = s.fsm.TransitionTo(StateCrashed)
		tripped, backoff := s.breaker.RecordCrash(exitTime)
		log.Printf("[Supervisor] Plugin %s (PID %d) crashed unexpectedly with code %d (err: %v). Tripped=%v, backoff=%v",
			s.cfg.PluginID, pid, exitCode, exitErr, tripped, backoff)
	} else {
		_ = s.fsm.TransitionTo(StateStopped)
	}

	if s.cfg.OnExit != nil {
		s.cfg.OnExit(s.cfg.PluginID, exitCode, exitErr, unexpected)
	}

	close(waitDone)
}

// Stop executes graceful termination: sends SIGTERM, waits up to timeout (default 3s),
// and escalates to SIGKILL if the process fails to exit.
func (s *Supervisor) Stop(timeout time.Duration) error {
	s.mu.Lock()
	if s.cmd == nil || s.cmd.Process == nil {
		s.mu.Unlock()
		return nil
	}
	if s.isStopping {
		waitCh := s.waitDone
		s.mu.Unlock()
		<-waitCh
		return nil
	}

	s.isStopping = true
	_ = s.fsm.TransitionTo(StateStopping)
	proc := s.cmd.Process
	waitCh := s.waitDone
	s.mu.Unlock()

	if timeout <= 0 {
		timeout = s.cfg.GracePeriod
	}

	// Step 1: Send SIGTERM
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		if errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH) {
			<-waitCh
			return nil
		}
	}

	// Step 2: Await exit or timeout
	select {
	case <-waitCh:
		return nil
	case <-time.After(timeout):
		// Step 3: Escalate to SIGKILL
		log.Printf("[Supervisor] Plugin %s (PID %d) hung after SIGTERM, escalating to SIGKILL", s.cfg.PluginID, proc.Pid)
		_ = proc.Kill()
		select {
		case <-waitCh:
			return nil
		case <-time.After(1 * time.Second):
			return fmt.Errorf("plugin %s process %d could not be reaped", s.cfg.PluginID, proc.Pid)
		}
	}
}
