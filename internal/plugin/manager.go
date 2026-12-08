package plugin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/notification"
	"qy-dash/internal/plugin/host"
	"qy-dash/internal/plugin/ipc"
	"qy-dash/internal/plugin/supervisor"
	"qy-dash/internal/probe"
	"qy-dash/internal/store"
)

// maxSocketPathLen defines the POSIX limit for Unix Domain Sockets on macOS (104 bytes in sockaddr_un including null terminator).
const maxSocketPathLen = 103

var validPluginID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// defaultSocketDir returns a safe default directory for Unix domain sockets.
// On macOS and Linux, /tmp/qy-plugins is used to guarantee socket path lengths
// remain well below the 104-byte limit imposed by POSIX sockaddr_un.
func defaultSocketDir() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(os.TempDir(), "qy-plugins")
	}
	return "/tmp/qy-plugins"
}

// validatePluginID validates that the plugin ID contains only safe characters,
// preventing directory traversal and malicious filenames.
func validatePluginID(id string) error {
	if id == "" {
		return fmt.Errorf("plugin ID cannot be empty")
	}
	if !validPluginID.MatchString(id) {
		return fmt.Errorf("invalid plugin ID %q: must contain only alphanumeric characters, dashes, or underscores", id)
	}
	return nil
}

// EngineConfig holds dependencies for the central plugin engine.
type EngineConfig struct {
	HostVersion string
	SocketDir   string
	PluginRepo  *store.PluginRepository
	ServerRepo  *store.ServerRepository
	ProbeMgr    *probe.Manager
	NotifyMgr   *notification.Manager
}

type runningPlugin struct {
	id         string
	metadata   *model.Plugin
	sup        *supervisor.Supervisor
	listener   net.Listener
	session    *host.Session
	bridge     *host.ContextBridge
	socketPath string
	token      string
	cancel     context.CancelFunc
}

// PluginEngine is the top-level coordinator for microkernel plugin processes and host RPC.
type PluginEngine struct {
	mu        sync.RWMutex
	cfg       EngineConfig
	plugins   map[string]*runningPlugin
	stopping  bool
	appCtxMu  sync.RWMutex
	appCtx    context.Context
	appCancel context.CancelFunc
}

// NewPluginEngine creates a new PluginEngine.
func NewPluginEngine(cfg EngineConfig) (*PluginEngine, error) {
	if cfg.SocketDir == "" {
		cfg.SocketDir = defaultSocketDir()
	}
	if err := os.MkdirAll(cfg.SocketDir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create socket directory %s: %w", cfg.SocketDir, err)
	}
	_ = os.Chmod(cfg.SocketDir, 0700)

	appCtx, appCancel := context.WithCancel(context.Background())
	return &PluginEngine{
		cfg:       cfg,
		plugins:   make(map[string]*runningPlugin),
		appCtx:    appCtx,
		appCancel: appCancel,
	}, nil
}

func (e *PluginEngine) lifecycleContext() context.Context {
	e.appCtxMu.RLock()
	ctx := e.appCtx
	e.appCtxMu.RUnlock()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// ResolveSocketPath generates a safe, POSIX-compliant socket path for pluginID.
// If the standard path exceeds maxSocketPathLen (103 bytes), it shortens the path
// using a deterministic SHA-256 hash or falls back to defaultSocketDir().
func (e *PluginEngine) ResolveSocketPath(pluginID string) (string, error) {
	candidate := filepath.Join(e.cfg.SocketDir, pluginID+".sock")
	if len(candidate) <= maxSocketPathLen {
		return candidate, nil
	}

	// Filename too long: shorten using a deterministic hash of pluginID
	hash := sha256.Sum256([]byte(pluginID))
	hashHex := hex.EncodeToString(hash[:8]) // 16 hex chars
	shortCandidate := filepath.Join(e.cfg.SocketDir, "p-"+hashHex+".sock")
	if len(shortCandidate) <= maxSocketPathLen {
		return shortCandidate, nil
	}

	// SocketDir itself is too deep: fallback to default socket directory
	fallbackDir := defaultSocketDir()
	if err := os.MkdirAll(fallbackDir, 0700); err != nil {
		return "", fmt.Errorf("failed to create fallback socket directory %s: %w", fallbackDir, err)
	}
	_ = os.Chmod(fallbackDir, 0700)

	fallbackCandidate := filepath.Join(fallbackDir, "p-"+hashHex+".sock")
	if len(fallbackCandidate) <= maxSocketPathLen {
		return fallbackCandidate, nil
	}

	return "", fmt.Errorf("socket path length %d exceeds POSIX limit of %d bytes for plugin %s", len(candidate), maxSocketPathLen, pluginID)
}

func (e *PluginEngine) resolveSocketPath(pluginID string) (string, error) {
	return e.ResolveSocketPath(pluginID)
}

// Start boots all plugins registered with status ENABLED.
func (e *PluginEngine) Start(ctx context.Context) error {
	if ctx != nil {
		e.appCtxMu.Lock()
		prevCancel := e.appCancel
		e.appCtx, e.appCancel = context.WithCancel(ctx)
		e.appCtxMu.Unlock()
		if prevCancel != nil {
			prevCancel()
		}
	}
	if e.cfg.PluginRepo == nil {
		return nil
	}
	plugins, err := e.cfg.PluginRepo.List()
	if err != nil {
		return fmt.Errorf("failed to list plugins: %w", err)
	}

	for _, p := range plugins {
		if p.Status == model.PluginStatusEnabled {
			if err := e.StartPlugin(ctx, p.ID); err != nil {
				log.Printf("[PluginEngine] Failed to auto-start plugin %s: %v", p.ID, err)
			}
		}
	}
	return nil
}

// StartPlugin spawns and connects a specific plugin subprocess.
func (e *PluginEngine) StartPlugin(ctx context.Context, pluginID string) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if err := validatePluginID(pluginID); err != nil {
		return err
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.stopping {
		return fmt.Errorf("plugin engine is shutting down")
	}
	if _, exists := e.plugins[pluginID]; exists {
		return fmt.Errorf("plugin %s is already running", pluginID)
	}

	if e.cfg.PluginRepo == nil {
		return fmt.Errorf("plugin repository not configured")
	}

	p, err := e.cfg.PluginRepo.GetByID(pluginID)
	if err != nil || p == nil {
		return fmt.Errorf("plugin %s not found: %w", pluginID, err)
	}
	if p.BinaryPath == "" {
		return fmt.Errorf("plugin %s has no binary executable configured", pluginID)
	}

	// Generate secure session token (32 bytes hex)
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return fmt.Errorf("failed to generate random token: %w", err)
	}
	token := hex.EncodeToString(tokenBytes)

	// Resolve safe socket path respecting POSIX 104-byte limit
	socketPath, err := e.resolveSocketPath(pluginID)
	if err != nil {
		return fmt.Errorf("failed to resolve socket path for %s: %w", pluginID, err)
	}
	_ = os.Remove(socketPath)

	// Bind UDS listener with 0600 permissions
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return fmt.Errorf("failed to listen on UDS socket %s: %w", socketPath, err)
	}
	_ = os.Chmod(socketPath, 0600)

	// Detach subprocess lifecycle from transient HTTP request contexts;
	// plugin processes live until StopPlugin or engine Shutdown.
	pluginCtx, cancel := context.WithCancel(e.lifecycleContext())
	rp := &runningPlugin{
		id:         pluginID,
		metadata:   p,
		listener:   listener,
		socketPath: socketPath,
		token:      token,
		cancel:     cancel,
	}

	var manifest struct {
		Args []string          `json:"args"`
		Env  map[string]string `json:"env"`
	}
	if p.ManifestJSON != "" {
		_ = json.Unmarshal([]byte(p.ManifestJSON), &manifest)
	}

	// Initialize Supervisor
	dataDir := filepath.Join(filepath.Dir(p.BinaryPath), "data")
	sup := supervisor.NewSupervisor(supervisor.SupervisorConfig{
		PluginID:   pluginID,
		BinaryPath: p.BinaryPath,
		Args:       manifest.Args,
		SocketPath: socketPath,
		Token:      token,
		DataDir:    dataDir,
		CustomEnv:  manifest.Env,
		OnExit: func(id string, code int, exitErr error, unexpected bool) {
			e.handleProcessExit(id, code, exitErr, unexpected)
		},
	})
	rp.sup = sup

	// Launch Subprocess
	if err := sup.Start(pluginCtx); err != nil {
		_ = listener.Close()
		_ = os.Remove(socketPath)
		cancel()
		return fmt.Errorf("failed to start supervisor for %s: %w", pluginID, err)
	}

	e.plugins[pluginID] = rp

	// Await handshake in background
	go e.awaitHandshake(pluginCtx, rp)

	return nil
}

func (e *PluginEngine) awaitHandshake(ctx context.Context, rp *runningPlugin) {
	acceptCh := make(chan net.Conn, 1)
	errCh := make(chan error, 1)

	go func() {
		conn, err := rp.listener.Accept()
		if err != nil {
			errCh <- err
			return
		}
		acceptCh <- conn
	}()

	select {
	case <-time.After(5 * time.Second):
		log.Printf("[PluginEngine] Handshake timeout for plugin %s, killing process", rp.id)
		_ = rp.sup.Stop(1 * time.Second)
		e.cleanupPlugin(rp.id)
		if e.cfg.PluginRepo != nil {
			_ = e.cfg.PluginRepo.UpdateStatus(rp.id, model.PluginStatusCrashed, "handshake timed out after 5s")
		}
		return

	case <-ctx.Done():
		return

	case <-errCh:
		return

	case conn := <-acceptCh:
		// Authenticate Handshake with 3-second deadline
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		frame, err := ipc.ReadFrame(conn)
		if err != nil || frame.Type != ipc.TypeHandshakeReq {
			log.Printf("[PluginEngine] Handshake rejected for %s: invalid first frame %v", rp.id, err)
			_ = conn.Close()
			_ = rp.sup.Stop(1 * time.Second)
			e.cleanupPlugin(rp.id)
			if e.cfg.PluginRepo != nil {
				_ = e.cfg.PluginRepo.UpdateStatus(rp.id, model.PluginStatusCrashed, "invalid handshake frame")
			}
			return
		}

		var req ipc.HandshakeReq
		if err := frame.UnmarshalPayload(&req); err != nil || req.PluginID != rp.id || req.Token != rp.token {
			log.Printf("[PluginEngine] Handshake auth failed for %s: token mismatch", rp.id)
			errResp := ipc.NewErrorFrame(frame.SeqID, 401, "unauthorized")
			_ = ipc.WriteFrame(conn, errResp)
			_ = conn.Close()
			_ = rp.sup.Stop(1 * time.Second)
			e.cleanupPlugin(rp.id)
			if e.cfg.PluginRepo != nil {
				_ = e.cfg.PluginRepo.UpdateStatus(rp.id, model.PluginStatusCrashed, "authentication token mismatch")
			}
			return
		}

		// Auth success: reply HandshakeResp
		_ = conn.SetDeadline(time.Time{})
		hostVer := e.cfg.HostVersion
		if hostVer == "" {
			hostVer = "1.0.0"
		}
		respPayload, _ := json.Marshal(ipc.HandshakeResp{
			Success:      true,
			HostVersion:  hostVer,
			Capabilities: []string{"metrics", "storage", "notifications", "servers"},
		})
		resp := ipc.NewFrame(ipc.TypeHandshakeResp, frame.SeqID, respPayload)
		resp.Flags.Set(ipc.FlagJSON)
		_ = ipc.WriteFrame(conn, resp)

		session := host.NewSession(rp.id, conn)
		bridge := host.NewContextBridge(host.BridgeConfig{
			ServerRepo: e.cfg.ServerRepo,
			PluginRepo: e.cfg.PluginRepo,
			ProbeMgr:   e.cfg.ProbeMgr,
			NotifyMgr:  e.cfg.NotifyMgr,
		}, session)

		e.mu.Lock()
		rp.session = session
		rp.bridge = bridge
		_ = rp.sup.FSM().TransitionTo(supervisor.StateEnabled)
		if e.cfg.PluginRepo != nil {
			_ = e.cfg.PluginRepo.UpdateStatus(rp.id, model.PluginStatusEnabled, "")
		}
		e.mu.Unlock()

		log.Printf("[PluginEngine] Plugin %s successfully connected and authenticated via UDS", rp.id)
		go func() {
			if err := bridge.Serve(ctx); err != nil {
				log.Printf("[PluginEngine] Bridge exited for %s: %v", rp.id, err)
			}
		}()
	}
}

// StopPlugin gracefully halts a plugin subprocess and releases resources.
func (e *PluginEngine) StopPlugin(pluginID string) error {
	e.mu.Lock()
	rp, exists := e.plugins[pluginID]
	if !exists {
		e.mu.Unlock()
		return nil
	}
	delete(e.plugins, pluginID)
	e.mu.Unlock()

	rp.cancel()
	if rp.bridge != nil {
		rp.bridge.Close()
	}
	_ = rp.sup.Stop(3 * time.Second)
	_ = rp.listener.Close()
	_ = os.Remove(rp.socketPath)

	if e.cfg.PluginRepo != nil {
		_ = e.cfg.PluginRepo.UpdateStatus(pluginID, model.PluginStatusStopped, "")
	}
	return nil
}

// Enable launches the plugin subprocess and marks it ENABLED in persistence.
func (e *PluginEngine) Enable(ctx context.Context, pluginID string) error {
	if err := validatePluginID(pluginID); err != nil {
		return err
	}
	e.mu.RLock()
	_, running := e.plugins[pluginID]
	e.mu.RUnlock()
	if running {
		if e.cfg.PluginRepo != nil {
			_ = e.cfg.PluginRepo.UpdateStatus(pluginID, model.PluginStatusEnabled, "")
		}
		return nil
	}
	if err := e.StartPlugin(ctx, pluginID); err != nil {
		return err
	}
	if e.cfg.PluginRepo != nil {
		_ = e.cfg.PluginRepo.UpdateStatus(pluginID, model.PluginStatusEnabled, "")
	}
	return nil
}

// Disable halts the plugin subprocess and marks it DISABLED in persistence.
func (e *PluginEngine) Disable(ctx context.Context, pluginID string) error {
	if err := validatePluginID(pluginID); err != nil {
		return err
	}
	if err := e.StopPlugin(pluginID); err != nil {
		return err
	}
	if e.cfg.PluginRepo != nil {
		_ = e.cfg.PluginRepo.UpdateStatus(pluginID, model.PluginStatusDisabled, "")
	}
	return nil
}

func (e *PluginEngine) cleanupPlugin(pluginID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if rp, exists := e.plugins[pluginID]; exists {
		delete(e.plugins, pluginID)
		rp.cancel()
		if rp.bridge != nil {
			rp.bridge.Close()
		}
		_ = rp.listener.Close()
		_ = os.Remove(rp.socketPath)
	}
}

func (e *PluginEngine) handleProcessExit(pluginID string, code int, err error, unexpected bool) {
	e.cleanupPlugin(pluginID)

	if e.cfg.PluginRepo == nil {
		return
	}

	if unexpected {
		msg := fmt.Sprintf("process exited with code %d", code)
		if err != nil {
			msg += ": " + err.Error()
		}
		_ = e.cfg.PluginRepo.UpdateStatus(pluginID, model.PluginStatusCrashed, msg)
		_, _ = e.cfg.PluginRepo.IncrementRestartCount(pluginID)
	} else {
		_ = e.cfg.PluginRepo.UpdateStatus(pluginID, model.PluginStatusStopped, "")
	}
}

// IsRunning reports whether the given plugin is currently active.
func (e *PluginEngine) IsRunning(pluginID string) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	_, exists := e.plugins[pluginID]
	return exists
}

// ListRunning returns a slice of all active plugin IDs.
func (e *PluginEngine) ListRunning() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	ids := make([]string, 0, len(e.plugins))
	for id := range e.plugins {
		ids = append(ids, id)
	}
	return ids
}

// GetSupervisor returns the supervisor instance for a running plugin, if any.
func (e *PluginEngine) GetSupervisor(pluginID string) *supervisor.Supervisor {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if rp, ok := e.plugins[pluginID]; ok {
		return rp.sup
	}
	return nil
}

// Shutdown gracefully halts all running plugins.
func (e *PluginEngine) Shutdown(ctx context.Context) error {
	e.mu.Lock()
	e.stopping = true
	ids := make([]string, 0, len(e.plugins))
	for id := range e.plugins {
		ids = append(ids, id)
	}
	e.mu.Unlock()

	e.appCtxMu.RLock()
	appCancel := e.appCancel
	e.appCtxMu.RUnlock()
	if appCancel != nil {
		appCancel()
	}

	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(pid string) {
			defer wg.Done()
			_ = e.StopPlugin(pid)
		}(id)
	}
	wg.Wait()
	return nil
}
