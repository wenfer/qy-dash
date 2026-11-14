package harness

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/notification"
	"qy-dash/internal/plugin"
	"qy-dash/internal/plugin/ipc"
	"qy-dash/internal/plugin/supervisor"
	"qy-dash/internal/probe"
	"qy-dash/internal/store"
)

// HostOption configures TestHost instantiation.
type HostOption func(*TestHost)

// WithProbeInterval sets custom probe polling interval.
func WithProbeInterval(d time.Duration) HostOption {
	return func(h *TestHost) {
		h.probeInterval = d
	}
}

// TestHost represents an ephemeral, fully-isolated host environment for E2E testing.
// It integrates both the genuine PluginEngine and isolated repositories.
type TestHost struct {
	T       *testing.T
	TempDir string
	DBPath  string
	DB      *sql.DB

	Crypto      *config.CryptoService
	ServerRepo  *store.ServerRepository
	NodeRepo    *store.NodeRepository
	SettingRepo *store.SettingsRepository
	TrafficRepo *store.TrafficRepository
	PluginRepo  *store.PluginRepository
	NotifyMgr   *notification.Manager

	ProbeManager  *probe.Manager
	probeInterval time.Duration

	// Authentic PluginEngine from internal/plugin
	Engine *plugin.PluginEngine

	// Socket and Plugin working directories
	SocketDir  string
	PluginsDir string

	Ctx         context.Context
	CancelFunc  context.CancelFunc
	cleanupOnce sync.Once

	// Process supervision tracking
	mu             sync.Mutex
	trackedCmds    []*exec.Cmd
	supervisedWait map[*exec.Cmd]chan struct{}
	listeners      []net.Listener
	isStopping     map[string]bool
}

// NewTestHost creates a completely self-contained TestHost in t.TempDir().
func NewTestHost(t *testing.T, opts ...HostOption) *TestHost {
	t.Helper()

	tempDir := t.TempDir()
	dbDir := filepath.Join(tempDir, "db")
	_ = os.MkdirAll(dbDir, 0700)
	dbPath := filepath.Join(dbDir, "test.db")

	pluginsDir := filepath.Join(tempDir, "plugins")
	_ = os.MkdirAll(pluginsDir, 0755)

	// Safe short socket directory to stay well below UNIX domain socket 104-byte limit
	sockDir, err := os.MkdirTemp("", "qysock-*")
	if err != nil {
		t.Fatalf("failed to create safe socket dir: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())

	h := &TestHost{
		T:             t,
		TempDir:       tempDir,
		DBPath:        dbPath,
		SocketDir:     sockDir,
		PluginsDir:    pluginsDir,
		probeInterval: 50 * time.Millisecond,
		Ctx:           ctx,
		CancelFunc:    cancel,
		isStopping:    make(map[string]bool),
		supervisedWait: make(map[*exec.Cmd]chan struct{}),
	}

	for _, opt := range opts {
		opt(h)
	}

	// 1. Initialize CryptoService strictly in tempDir
	crypto, err := config.NewCryptoService("e2e-test-master-secret", tempDir)
	if err != nil {
		t.Fatalf("failed to init crypto service: %v", err)
	}
	h.Crypto = crypto

	// 2. Initialize SQLite DB with schema migrations
	db, err := store.InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to init SQLite database: %v", err)
	}
	h.DB = db

	// 3. Ensure plugin schema is ready
	h.ensurePluginSchema()

	// 4. Initialize Repositories (delegates to store package)
	h.ServerRepo = store.NewServerRepository(db)
	h.NodeRepo = store.NewNodeRepository(db)
	h.SettingRepo = store.NewSettingsRepository(db)
	h.TrafficRepo = store.NewTrafficRepository(db)
	h.PluginRepo = store.NewPluginRepository(db)
	h.NotifyMgr = notification.NewManager(h.SettingRepo, h.ServerRepo, h.Crypto)

	// 5. Initialize Probe Manager
	h.ProbeManager = probe.NewManager(h.ServerRepo, h.NodeRepo, h.Crypto, h.probeInterval)
	h.ProbeManager.SetTrafficRepo(h.TrafficRepo)
	h.ProbeManager.Start(ctx)

	// 6. Initialize Authentic PluginEngine from internal/plugin
	engine, err := plugin.NewPluginEngine(plugin.EngineConfig{
		SocketDir:  h.SocketDir,
		PluginRepo: h.PluginRepo,
		ServerRepo: h.ServerRepo,
		ProbeMgr:   h.ProbeManager,
		NotifyMgr:  h.NotifyMgr,
	})
	if err != nil {
		t.Fatalf("failed to init PluginEngine: %v", err)
	}
	h.Engine = engine
	_ = h.Engine.Start(ctx)

	// Register automatic cleanup hook
	t.Cleanup(func() {
		h.Close()
	})

	return h
}

// ensurePluginSchema creates the plugins and plugin_storage tables if not present.
func (h *TestHost) ensurePluginSchema() {
	schema := `
	CREATE TABLE IF NOT EXISTS plugins (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		version TEXT NOT NULL,
		description TEXT DEFAULT '',
		author TEXT DEFAULT '',
		homepage TEXT DEFAULT '',
		repository TEXT DEFAULT '',
		status TEXT NOT NULL DEFAULT 'INSTALLED',
		manifest_json TEXT DEFAULT '{}',
		binary_path TEXT DEFAULT '',
		ui_bundle_path TEXT DEFAULT '',
		install_type TEXT NOT NULL DEFAULT 'marketplace',
		install_source TEXT DEFAULT '',
		restart_count INTEGER DEFAULT 0,
		last_error TEXT DEFAULT '',
		config_json TEXT DEFAULT '{}',
		last_started_at DATETIME,
		last_stopped_at DATETIME,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS plugin_storage (
		plugin_id TEXT NOT NULL,
		key TEXT NOT NULL,
		value BLOB NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (plugin_id, key),
		FOREIGN KEY (plugin_id) REFERENCES plugins(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_plugin_storage_plugin_id ON plugin_storage(plugin_id);
	`
	if _, err := h.DB.Exec(schema); err != nil {
		h.T.Fatalf("failed to ensure plugin schema: %v", err)
	}
}

// AllocSocketPath generates a short, collision-free UDS path.
func (h *TestHost) AllocSocketPath(prefix string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	sockPath := filepath.Join(h.SocketDir, fmt.Sprintf("%s-%s.sock", prefix, hex.EncodeToString(b)))
	h.T.Cleanup(func() {
		_ = os.Remove(sockPath)
	})
	return sockPath
}

// BroadcastMetric pushes a mock telemetry packet into probe.Manager.
func (h *TestHost) BroadcastMetric(server *model.Server, stats *model.ProbeStats) {
	h.ProbeManager.UpdateAgentStats(server, stats)
}

// SeedServer inserts a server record into the test database.
func (h *TestHost) SeedServer(server model.Server) (*model.Server, error) {
	if server.ID == "" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		server.ID = "srv-" + hex.EncodeToString(b)
	}
	if server.Status == "" {
		server.Status = model.ServerStatusOnline
	}
	err := h.ServerRepo.Create(&server)
	if err != nil {
		return nil, err
	}
	return &server, nil
}

// --- Plugin Engine & Supervisor Bridge Methods ---

// StartPlugin starts a plugin subprocess via the central PluginEngine.
func (h *TestHost) StartPlugin(ctx context.Context, pluginID string) error {
	return h.Engine.StartPlugin(ctx, pluginID)
}

// StopPlugin halts a plugin subprocess gracefully via the central PluginEngine.
func (h *TestHost) StopPlugin(pluginID string) error {
	h.mu.Lock()
	h.isStopping[pluginID] = true
	h.mu.Unlock()
	return h.Engine.StopPlugin(pluginID)
}

// IsPluginRunning queries whether the plugin is actively running in the engine.
func (h *TestHost) IsPluginRunning(pluginID string) bool {
	return h.Engine.IsRunning(pluginID)
}

// GetSupervisor retrieves the active supervisor instance from the PluginEngine.
func (h *TestHost) GetSupervisor(pluginID string) *supervisor.Supervisor {
	return h.Engine.GetSupervisor(pluginID)
}

// --- Delegating Storage & Metadata Methods ---

// GetStorageValue reads directly from isolated SQLite storage via PluginRepository.
func (h *TestHost) GetStorageValue(pluginID, key string) ([]byte, bool, error) {
	val, err := h.PluginRepo.StorageGet(pluginID, key)
	if err != nil {
		return nil, false, err
	}
	return val, val != nil, nil
}

// SetStorageValue writes directly to isolated SQLite storage via PluginRepository.
func (h *TestHost) SetStorageValue(pluginID, key string, val []byte) error {
	ensurePlugin := `
	INSERT INTO plugins (id, name, version, status, install_type)
	VALUES (?, ?, '1.0.0', 'INSTALLED', 'marketplace')
	ON CONFLICT (id) DO NOTHING
	`
	_, _ = h.DB.Exec(ensurePlugin, pluginID, pluginID)

	return h.PluginRepo.StorageSet(pluginID, key, val)
}

// DeleteStorageValue deletes a key from isolated SQLite storage via PluginRepository.
func (h *TestHost) DeleteStorageValue(pluginID, key string) error {
	return h.PluginRepo.StorageDelete(pluginID, key)
}

// ListStorageKeys returns keys for a plugin matching an optional prefix via PluginRepository.
func (h *TestHost) ListStorageKeys(pluginID, prefix string) ([]string, error) {
	return h.PluginRepo.StorageListKeys(pluginID, prefix)
}

// CreatePlugin inserts a plugin record via PluginRepository.
func (h *TestHost) CreatePlugin(p *model.Plugin) error {
	if strings.TrimSpace(p.ID) == "" {
		return errors.New("plugin id cannot be empty")
	}
	return h.PluginRepo.Create(p)
}

// GetPlugin retrieves a plugin record by ID via PluginRepository.
func (h *TestHost) GetPlugin(id string) (*model.Plugin, error) {
	return h.PluginRepo.GetByID(id)
}

// UpdatePluginStatus updates status and error fields via PluginRepository.
func (h *TestHost) UpdatePluginStatus(id string, status model.PluginStatus, lastErr string) error {
	return h.PluginRepo.UpdateStatus(id, status, lastErr)
}

// DeletePlugin deletes a plugin record by ID via PluginRepository.
func (h *TestHost) DeletePlugin(id string) error {
	return h.PluginRepo.Delete(id)
}

// SpawnMockPlugin launches cmd/mockplugin as an OS subprocess with its own POSIX process group.
func (h *TestHost) SpawnMockPlugin(pluginID, sockPath, token string, behavior MockBehavior) (*exec.Cmd, error) {
	binPath := GetMockPluginBinary(h.T)
	dataDir := filepath.Join(h.PluginsDir, pluginID, "data")
	_ = os.MkdirAll(dataDir, 0700)

	if err := WriteMockBehaviorConfigFile(dataDir, behavior); err != nil {
		return nil, fmt.Errorf("write behavior config: %w", err)
	}

	cmd := exec.Command(binPath)
	cmd.Dir = filepath.Join(h.PluginsDir, pluginID)
	_ = os.MkdirAll(cmd.Dir, 0755)

	// Setpgid: true creates a new process group for the plugin and all its children.
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}

	cmd.Env = []string{
		fmt.Sprintf("PATH=%s", os.Getenv("PATH")),
		fmt.Sprintf("QY_PLUGIN_ID=%s", pluginID),
		fmt.Sprintf("QY_PLUGIN_SOCKET=%s", sockPath),
		fmt.Sprintf("QY_PLUGIN_TOKEN=%s", token),
		fmt.Sprintf("QY_PLUGIN_AUTH_TOKEN=%s", token),
		fmt.Sprintf("QY_PLUGIN_DATA_DIR=%s", dataDir),
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start mockplugin: %w", err)
	}

	h.mu.Lock()
	h.trackedCmds = append(h.trackedCmds, cmd)
	h.mu.Unlock()

	return cmd, nil
}

// SpawnSupervisedMockPlugin starts cmd/mockplugin with an asynchronous cmd.Wait() exit watcher.
// Abnormal exits automatically update SQLite status to CRASHED without test manual calls.
func (h *TestHost) SpawnSupervisedMockPlugin(pluginID, sockPath, token string, behavior MockBehavior) (*exec.Cmd, chan struct{}, error) {
	cmd, err := h.SpawnMockPlugin(pluginID, sockPath, token, behavior)
	if err != nil {
		return nil, nil, err
	}

	crashedCh := make(chan struct{})
	waitDone := make(chan struct{})

	h.mu.Lock()
	if h.supervisedWait == nil {
		h.supervisedWait = make(map[*exec.Cmd]chan struct{})
	}
	h.supervisedWait[cmd] = waitDone
	h.mu.Unlock()

	go func() {
		defer close(waitDone)
		exitErr := cmd.Wait()
		h.mu.Lock()
		stopping := h.isStopping[pluginID]
		h.mu.Unlock()

		if !stopping {
			exitMsg := "process terminated abnormally"
			if exitErr != nil {
				exitMsg = exitErr.Error()
			}
			_ = h.UpdatePluginStatus(pluginID, model.PluginStatusCrashed, exitMsg)
			close(crashedCh)
		}
	}()

	return cmd, crashedCh, nil
}

// KillProcessGroup forcefully terminates the entire process group of a command.
func (h *TestHost) KillProcessGroup(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil && cmd.Process.Pid > 0 {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
}

// InstallPluginArchive verifies checksum, extracts archive securely, and registers plugin in SQLite.
func (h *TestHost) InstallPluginArchive(zipBytes []byte, expectedSHA string) (*model.Plugin, error) {
	actualSHA := ComputeSHA256(zipBytes)
	if !strings.EqualFold(actualSHA, expectedSHA) {
		return nil, fmt.Errorf("sha256 mismatch: expected %s, got %s", expectedSHA, actualSHA)
	}

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return nil, fmt.Errorf("invalid zip: %w", err)
	}

	var manifestFile *zip.File
	for _, f := range zr.File {
		if f.Name == "plugin.json" {
			manifestFile = f
			break
		}
	}
	if manifestFile == nil {
		return nil, errors.New("missing plugin.json manifest")
	}

	rc, err := manifestFile.Open()
	if err != nil {
		return nil, err
	}
	var manifest struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Main string `json:"main"`
	}
	_ = json.NewDecoder(rc).Decode(&manifest)
	_ = rc.Close()

	if manifest.ID == "" {
		return nil, errors.New("manifest missing plugin id")
	}

	destDir := filepath.Join(h.PluginsDir, manifest.ID)
	if err := ExtractPluginArchive(zipBytes, destDir); err != nil {
		return nil, fmt.Errorf("package extraction failed: %w", err)
	}

	p := &model.Plugin{
		ID:          manifest.ID,
		Name:        manifest.Name,
		Version:     "1.0.0",
		Status:      model.PluginStatusInstalled,
		InstallType: model.PluginInstallTypeZip,
		BinaryPath:  filepath.Join(destDir, manifest.Main),
	}
	if err := h.CreatePlugin(p); err != nil {
		return nil, err
	}
	return p, nil
}

// NewPluginUIAssetServer spins up an HTTP test server simulating the host REST router
// for /api/v1/plugins/:id/ui/*. Returns 200 if plugin status is ENABLED, otherwise 404.
func (h *TestHost) NewPluginUIAssetServer() *httptest.Server {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/plugins/"), "/")
		if len(parts) >= 1 {
			pID := parts[0]
			plugin, err := h.GetPlugin(pID)
			if err != nil || plugin == nil || plugin.Status != model.PluginStatusEnabled {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = w.Write([]byte("export default { name: 'extension-tab', slot: 'navigation' };"))
	})

	server := httptest.NewServer(handler)
	h.T.Cleanup(func() {
		server.Close()
	})
	return server
}

// --- Hardened MockHostIPCServer (with Dynamic Token Validation & Connection Tracking) ---

// MockHostIPCServer runs an in-process UDS IPC server for wire framing and protocol corruption tests.
type MockHostIPCServer struct {
	Listener net.Listener
	SockPath string
	Host     *TestHost

	Mu               sync.Mutex
	ActiveConn       net.Conn
	conns            []net.Conn
	ExpectedToken    string
	HandshakeDone    bool
	LastHandshake    HandshakeReq
	ReceivedPongs    int
	ReceivedNotifs   []NotificationReq
	SubscribedStream bool
	closeChan        chan struct{}
}

// IsHandshakeDone returns true if handshake succeeded.
func (s *MockHostIPCServer) IsHandshakeDone() bool {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	return s.HandshakeDone
}

// GetReceivedPongs returns count of received Pongs.
func (s *MockHostIPCServer) GetReceivedPongs() int {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	return s.ReceivedPongs
}

// GetReceivedNotifs returns a copy of received notifications.
func (s *MockHostIPCServer) GetReceivedNotifs() []NotificationReq {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	res := make([]NotificationReq, len(s.ReceivedNotifs))
	copy(res, s.ReceivedNotifs)
	return res
}

// IsSubscribed returns stream subscription status.
func (s *MockHostIPCServer) IsSubscribed() bool {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	return s.SubscribedStream
}

// StartMockHostIPCServer starts a live UDS server listening for plugin framing requests.
func (h *TestHost) StartMockHostIPCServer(sockPath string) (*MockHostIPCServer, error) {
	_ = os.Remove(sockPath)
	l, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, err
	}

	h.mu.Lock()
	h.listeners = append(h.listeners, l)
	h.mu.Unlock()

	server := &MockHostIPCServer{
		Listener:  l,
		SockPath:  sockPath,
		Host:      h,
		closeChan: make(chan struct{}),
	}

	go server.acceptLoop()

	return server, nil
}

func (s *MockHostIPCServer) acceptLoop() {
	for {
		conn, err := s.Listener.Accept()
		if err != nil {
			return
		}

		s.Mu.Lock()
		s.ActiveConn = conn
		s.conns = append(s.conns, conn)
		s.Mu.Unlock()

		go s.handleConn(conn)
	}
}

func (s *MockHostIPCServer) handleConn(conn net.Conn) {
	defer conn.Close()

	hdr := make([]byte, 16)
	for {
		if _, err := io.ReadFull(conn, hdr); err != nil {
			return
		}

		magicVal := binary.BigEndian.Uint32(hdr[0:4])
		if magicVal != Magic {
			return
		}

		msgType := MsgType(hdr[5])
		seqID := binary.BigEndian.Uint32(hdr[8:12])
		pLen := binary.BigEndian.Uint32(hdr[12:16])

		if pLen > MaxPayloadSize {
			_ = s.sendFrame(conn, TypeErrorResp, FlagJSON|FlagError, seqID, []byte(`{"error":"payload exceeds 16MB"}`))
			return
		}

		var payload []byte
		if pLen > 0 {
			payload = make([]byte, pLen)
			if _, err := io.ReadFull(conn, payload); err != nil {
				return
			}
		}

		switch msgType {
		case TypeHandshakeReq:
			var req HandshakeReq
			_ = json.Unmarshal(payload, &req)
			s.Mu.Lock()
			s.HandshakeDone = true
			s.LastHandshake = req
			expectedToken := s.ExpectedToken
			s.Mu.Unlock()

			token := req.Token
			if token == "" {
				token = req.AuthToken
			}

			// Dynamic token validation (removes hardcoded string bypasses)
			if expectedToken != "" && token != expectedToken {
				resp, _ := json.Marshal(ipc.HandshakeResp{Success: false, Error: "invalid auth token"})
				_ = s.sendFrame(conn, TypeHandshakeResp, FlagJSON|FlagError, seqID, resp)
				return
			}

			resp, _ := json.Marshal(ipc.HandshakeResp{
				Success:      true,
				HostVersion:  "1.0.0",
				Capabilities: []string{"metrics", "storage", "servers", "notifications"},
			})
			_ = s.sendFrame(conn, TypeHandshakeResp, FlagJSON, seqID, resp)

		case TypePing:
			_ = s.sendFrame(conn, TypePong, FlagNone, seqID, payload)

		case TypePong:
			s.Mu.Lock()
			s.ReceivedPongs++
			s.Mu.Unlock()

		case TypeGetServerListReq:
			servers, _ := s.Host.ServerRepo.List()
			data, _ := json.Marshal(map[string]any{"servers": servers})
			_ = s.sendFrame(conn, TypeGetServerListResp, FlagJSON, seqID, data)

		case TypeGetServerReq:
			var req struct {
				ServerID string `json:"server_id"`
			}
			_ = json.Unmarshal(payload, &req)
			if req.ServerID == "" || strings.Contains(req.ServerID, "/") {
				_ = s.sendFrame(conn, TypeGetServerResp, FlagJSON, seqID, []byte(`{"found":false,"server":null}`))
			} else {
				srv, err := s.Host.ServerRepo.GetByID(req.ServerID)
				if err != nil || srv == nil {
					_ = s.sendFrame(conn, TypeGetServerResp, FlagJSON, seqID, []byte(`{"found":false,"server":null}`))
				} else {
					resp, _ := json.Marshal(map[string]any{"found": true, "server": srv})
					_ = s.sendFrame(conn, TypeGetServerResp, FlagJSON, seqID, resp)
				}
			}

		case TypeSubscribeMetricsReq:
			s.Mu.Lock()
			s.SubscribedStream = true
			s.Mu.Unlock()
			resp, _ := json.Marshal(map[string]any{"subscribed": true, "sub_id": "sub-1001"})
			_ = s.sendFrame(conn, TypeSubscribeMetricsResp, FlagJSON, seqID, resp)

		case TypeUnsubscribeMetricsReq:
			s.Mu.Lock()
			s.SubscribedStream = false
			s.Mu.Unlock()
			_ = s.sendFrame(conn, TypeUnsubscribeMetricsResp, FlagJSON, seqID, []byte(`{"unsubscribed":true}`))

		case TypeStorageGetReq:
			var req StorageGetReq
			_ = json.Unmarshal(payload, &req)
			val, found, err := s.Host.GetStorageValue(s.LastHandshake.PluginID, req.Key)
			if err != nil {
				resp, _ := json.Marshal(StorageGetResp{Found: false, Key: req.Key, Error: err.Error()})
				_ = s.sendFrame(conn, TypeStorageGetResp, FlagJSON|FlagError, seqID, resp)
			} else {
				resp, _ := json.Marshal(StorageGetResp{Found: found, Key: req.Key, Value: val})
				_ = s.sendFrame(conn, TypeStorageGetResp, FlagJSON, seqID, resp)
			}

		case TypeStorageSetReq:
			var req StorageSetReq
			_ = json.Unmarshal(payload, &req)
			if len(req.Value) == 0 {
				var altReq struct {
					Key   string `json:"key"`
					Value string `json:"value"`
				}
				if err := json.Unmarshal(payload, &altReq); err == nil && len(altReq.Value) > 0 {
					req.Value = []byte(altReq.Value)
				}
			}

			if len(req.Key) > 256 || len(req.Value) > 4*1024*1024 {
				resp, _ := json.Marshal(StorageSetResp{Success: false, Error: "key or value exceeds max limit"})
				_ = s.sendFrame(conn, TypeStorageSetResp, FlagJSON|FlagError, seqID, resp)
			} else {
				err := s.Host.SetStorageValue(s.LastHandshake.PluginID, req.Key, req.Value)
				if err != nil {
					resp, _ := json.Marshal(StorageSetResp{Success: false, Error: err.Error()})
					_ = s.sendFrame(conn, TypeStorageSetResp, FlagJSON|FlagError, seqID, resp)
				} else {
					resp, _ := json.Marshal(StorageSetResp{Success: true})
					_ = s.sendFrame(conn, TypeStorageSetResp, FlagJSON, seqID, resp)
				}
			}

		case TypeStorageDeleteReq:
			var req StorageDeleteReq
			_ = json.Unmarshal(payload, &req)
			_ = s.Host.DeleteStorageValue(s.LastHandshake.PluginID, req.Key)
			resp, _ := json.Marshal(StorageDeleteResp{Success: true})
			_ = s.sendFrame(conn, TypeStorageDeleteResp, FlagJSON, seqID, resp)

		case TypeStorageListReq:
			var req StorageListReq
			_ = json.Unmarshal(payload, &req)
			keys, err := s.Host.ListStorageKeys(s.LastHandshake.PluginID, req.Prefix)
			if err != nil {
				resp, _ := json.Marshal(StorageListResp{Error: err.Error()})
				_ = s.sendFrame(conn, TypeStorageListResp, FlagJSON|FlagError, seqID, resp)
			} else {
				if keys == nil {
					keys = []string{}
				}
				resp, _ := json.Marshal(StorageListResp{Keys: keys})
				_ = s.sendFrame(conn, TypeStorageListResp, FlagJSON, seqID, resp)
			}

		case TypeSendNotificationReq:
			var req NotificationReq
			_ = json.Unmarshal(payload, &req)
			if len(req.Title) > 500 || len(req.Message) > 100*1024 {
				resp, _ := json.Marshal(NotificationResp{Dispatched: false, Error: "notification payload oversized"})
				_ = s.sendFrame(conn, TypeSendNotificationResp, FlagJSON|FlagError, seqID, resp)
			} else {
				s.Mu.Lock()
				s.ReceivedNotifs = append(s.ReceivedNotifs, req)
				s.Mu.Unlock()
				resp, _ := json.Marshal(NotificationResp{Dispatched: true})
				_ = s.sendFrame(conn, TypeSendNotificationResp, FlagJSON, seqID, resp)
			}

		case TypeShutdownResp:
			return
		}
	}
}

func (s *MockHostIPCServer) sendFrame(conn net.Conn, msgType MsgType, flags Flag, seqID uint32, payload []byte) error {
	hdr := make([]byte, 16)
	binary.BigEndian.PutUint32(hdr[0:4], Magic)
	hdr[4] = Version
	hdr[5] = byte(msgType)
	hdr[6] = byte(flags)
	hdr[7] = 0x00
	binary.BigEndian.PutUint32(hdr[8:12], seqID)
	binary.BigEndian.PutUint32(hdr[12:16], uint32(len(payload)))

	if _, err := conn.Write(hdr); err != nil {
		return err
	}
	if len(payload) > 0 {
		if _, err := conn.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

// BroadcastMetricEvent sends a MetricsEvent frame to the active connection.
func (s *MockHostIPCServer) BroadcastMetricEvent(seqID uint32, eventData []byte) error {
	s.Mu.Lock()
	conn := s.ActiveConn
	s.Mu.Unlock()
	if conn == nil {
		return fmt.Errorf("no active connection")
	}
	return s.sendFrame(conn, TypeMetricsEvent, FlagJSON, seqID, eventData)
}

// SendPing sends a Ping frame to the active connection.
func (s *MockHostIPCServer) SendPing(seqID uint32, payload []byte) error {
	s.Mu.Lock()
	conn := s.ActiveConn
	s.Mu.Unlock()
	if conn == nil {
		return fmt.Errorf("no active connection")
	}
	return s.sendFrame(conn, TypePing, FlagNone, seqID, payload)
}

// SendShutdown sends a ShutdownReq frame to the active connection.
func (s *MockHostIPCServer) SendShutdown(seqID uint32) error {
	s.Mu.Lock()
	conn := s.ActiveConn
	s.Mu.Unlock()
	if conn == nil {
		return fmt.Errorf("no active connection")
	}
	return s.sendFrame(conn, TypeShutdownReq, FlagNone, seqID, nil)
}

// Close closes the UDS server and all active connections.
func (s *MockHostIPCServer) Close() {
	if s.Listener != nil {
		_ = s.Listener.Close()
	}
	s.Mu.Lock()
	for _, c := range s.conns {
		if c != nil {
			_ = c.Close()
		}
	}
	s.conns = nil
	s.ActiveConn = nil
	s.Mu.Unlock()
	_ = os.Remove(s.SockPath)
}

// Close gracefully terminates all host components and eliminates all descendant processes.
func (h *TestHost) Close() {
	h.cleanupOnce.Do(func() {
		if h.CancelFunc != nil {
			h.CancelFunc()
		}
		if h.Engine != nil {
			_ = h.Engine.Shutdown(context.Background())
		}
		if h.ProbeManager != nil {
			h.ProbeManager.Stop()
		}

		h.mu.Lock()
		listeners := append([]net.Listener(nil), h.listeners...)
		tracked := append([]*exec.Cmd(nil), h.trackedCmds...)
		supervised := make(map[*exec.Cmd]chan struct{}, len(h.supervisedWait))
		for k, v := range h.supervisedWait {
			supervised[k] = v
		}
		h.mu.Unlock()

		for _, l := range listeners {
			_ = l.Close()
		}
		for _, cmd := range tracked {
			if cmd != nil && cmd.Process != nil && cmd.Process.Pid > 0 {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				_ = cmd.Process.Kill()
				if waitDone, isSupervised := supervised[cmd]; isSupervised {
					<-waitDone
				} else {
					_ = cmd.Wait()
				}
			}
		}

		if h.DB != nil {
			_ = h.DB.Close()
		}
		if h.SocketDir != "" {
			_ = os.RemoveAll(h.SocketDir)
		}
	})
}
