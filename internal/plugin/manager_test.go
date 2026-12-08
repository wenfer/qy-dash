package plugin_test

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/plugin"
	"qy-dash/internal/plugin/ipc"
	"qy-dash/internal/probe"
	"qy-dash/internal/store"
)

// TestPluginHelperProcess serves as mock plugin subprocesses for integration tests.
func TestPluginHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_PLUGIN_HELPER") != "1" {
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

	subcmd := args[0]
	socketPath := os.Getenv("QY_PLUGIN_SOCKET")
	token := os.Getenv("QY_PLUGIN_TOKEN")
	pluginID := os.Getenv("QY_PLUGIN_ID")

	switch subcmd {
	case "handshake-and-serve":
		conn, err := net.Dial("unix", socketPath)
		if err != nil {
			os.Exit(1)
		}
		defer conn.Close()

		// Send Handshake
		req := ipc.HandshakeReq{Token: token, PluginID: pluginID, Version: "1.0.0"}
		frame, _ := ipc.NewJSONFrame(ipc.TypeHandshakeReq, 1, req)
		if err := ipc.WriteFrame(conn, frame); err != nil {
			os.Exit(2)
		}

		resp, err := ipc.ReadFrame(conn)
		if err != nil || resp.Type != ipc.TypeHandshakeResp {
			os.Exit(3)
		}

		// Await SIGTERM for clean shutdown
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGTERM)
		<-sigCh
		os.Exit(0)

	case "bad-token":
		conn, err := net.Dial("unix", socketPath)
		if err != nil {
			os.Exit(1)
		}
		defer conn.Close()

		// Send invalid token
		req := ipc.HandshakeReq{Token: "invalid-token-123", PluginID: pluginID, Version: "1.0.0"}
		frame, _ := ipc.NewJSONFrame(ipc.TypeHandshakeReq, 1, req)
		_ = ipc.WriteFrame(conn, frame)

		// Wait briefly or exit
		_, _ = ipc.ReadFrame(conn)
		os.Exit(0)

	case "crash-after-handshake":
		conn, err := net.Dial("unix", socketPath)
		if err != nil {
			os.Exit(1)
		}
		req := ipc.HandshakeReq{Token: token, PluginID: pluginID, Version: "1.0.0"}
		frame, _ := ipc.NewJSONFrame(ipc.TypeHandshakeReq, 1, req)
		_ = ipc.WriteFrame(conn, frame)
		_, _ = ipc.ReadFrame(conn)

		// Crash immediately with exit code 77
		os.Exit(77)

	case "storage-worker":
		conn, err := net.Dial("unix", socketPath)
		if err != nil {
			os.Exit(1)
		}
		defer conn.Close()

		// Handshake
		req := ipc.HandshakeReq{Token: token, PluginID: pluginID, Version: "1.0.0"}
		frame, _ := ipc.NewJSONFrame(ipc.TypeHandshakeReq, 1, req)
		_ = ipc.WriteFrame(conn, frame)
		_, _ = ipc.ReadFrame(conn)

		// Set key
		key := args[1]
		val := args[2]
		setReq := ipc.StorageSetReq{Key: key, Value: val}
		setFrame, _ := ipc.NewJSONFrame(ipc.TypeStorageSetReq, 2, setReq)
		_ = ipc.WriteFrame(conn, setFrame)
		_, _ = ipc.ReadFrame(conn)

		// Wait for SIGTERM
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGTERM)
		<-sigCh
		os.Exit(0)
	}
}

func helperManifestJSON(subcmd string, extra ...string) string {
	args := []string{"-test.run=TestPluginHelperProcess", "--", subcmd}
	args = append(args, extra...)
	data, _ := json.Marshal(map[string]any{
		"args": args,
		"env": map[string]string{
			"GO_WANT_PLUGIN_HELPER": "1",
		},
	})
	return string(data)
}

func setupTestEngine(t *testing.T) (*plugin.PluginEngine, *store.PluginRepository, string, func()) {
	t.Helper()
	tempDir, err := os.MkdirTemp("", "qy-engine-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	dbPath := filepath.Join(tempDir, "engine_test.db")
	db, err := store.InitDB(dbPath)
	if err != nil {
		_ = os.RemoveAll(tempDir)
		t.Fatalf("failed to init db: %v", err)
	}

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	pluginRepo := store.NewPluginRepository(db)
	probeMgr := probe.NewManager(serverRepo, nodeRepo, nil, 3*time.Second)

	socketDir := filepath.Join(tempDir, "socks")
	engine, err := plugin.NewPluginEngine(plugin.EngineConfig{
		SocketDir:  socketDir,
		PluginRepo: pluginRepo,
		ServerRepo: serverRepo,
		ProbeMgr:   probeMgr,
	})
	if err != nil {
		_ = db.Close()
		_ = os.RemoveAll(tempDir)
		t.Fatalf("failed to create plugin engine: %v", err)
	}

	cleanup := func() {
		_ = engine.Shutdown(context.Background())
		_ = db.Close()
		_ = os.RemoveAll(tempDir)
	}
	return engine, pluginRepo, tempDir, cleanup
}

func TestPluginEngine_HandshakeAndLifecycle(t *testing.T) {
	engine, pluginRepo, _, cleanup := setupTestEngine(t)
	defer cleanup()

	// Register plugin in DB
	p := &model.Plugin{
		ID:           "serve-plugin",
		Name:         "Serve Plugin",
		Version:      "1.0.0",
		BinaryPath:   os.Args[0],
		ManifestJSON: helperManifestJSON("handshake-and-serve"),
		Status:       model.PluginStatusInstalled,
	}
	if err := pluginRepo.Create(p); err != nil {
		t.Fatalf("create plugin failed: %v", err)
	}

	ctx := context.Background()
	if err := engine.StartPlugin(ctx, "serve-plugin"); err != nil {
		t.Fatalf("StartPlugin failed: %v", err)
	}

	// Verify plugin is recognized as running
	if !engine.IsRunning("serve-plugin") {
		t.Errorf("expected plugin to be running")
	}

	// Wait for handshake to complete and status to update to ENABLED
	var enabled bool
	for i := 0; i < 50; i++ {
		pRecord, _ := pluginRepo.GetByID("serve-plugin")
		if pRecord != nil && pRecord.Status == model.PluginStatusEnabled {
			enabled = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !enabled {
		t.Fatal("plugin status was not updated to ENABLED after handshake")
	}

	// Stop plugin
	if err := engine.StopPlugin("serve-plugin"); err != nil {
		t.Fatalf("StopPlugin failed: %v", err)
	}

	if engine.IsRunning("serve-plugin") {
		t.Errorf("expected plugin to be stopped")
	}

	pRecord, _ := pluginRepo.GetByID("serve-plugin")
	if pRecord.Status != model.PluginStatusStopped {
		t.Errorf("expected status STOPPED, got %s", pRecord.Status)
	}
}

func TestPluginEngine_HandshakeAuthFailure(t *testing.T) {
	engine, pluginRepo, _, cleanup := setupTestEngine(t)
	defer cleanup()

	p := &model.Plugin{
		ID:           "bad-token-plugin",
		Name:         "Bad Token",
		Version:      "1.0.0",
		BinaryPath:   os.Args[0],
		ManifestJSON: helperManifestJSON("bad-token"),
		Status:       model.PluginStatusInstalled,
	}
	if err := pluginRepo.Create(p); err != nil {
		t.Fatalf("create plugin failed: %v", err)
	}

	if err := engine.StartPlugin(context.Background(), "bad-token-plugin"); err != nil {
		t.Fatalf("StartPlugin failed: %v", err)
	}

	// Wait for rejection
	var crashed bool
	for i := 0; i < 50; i++ {
		pRecord, _ := pluginRepo.GetByID("bad-token-plugin")
		if pRecord != nil && pRecord.Status == model.PluginStatusCrashed {
			crashed = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !crashed {
		t.Fatal("plugin was not marked CRASHED on auth failure")
	}
}

func TestPluginEngine_CrashWatcher(t *testing.T) {
	engine, pluginRepo, _, cleanup := setupTestEngine(t)
	defer cleanup()

	p := &model.Plugin{
		ID:           "crash-test-plugin",
		Name:         "Crash Test",
		Version:      "1.0.0",
		BinaryPath:   os.Args[0],
		ManifestJSON: helperManifestJSON("crash-after-handshake"),
		Status:       model.PluginStatusInstalled,
	}
	if err := pluginRepo.Create(p); err != nil {
		t.Fatalf("create plugin failed: %v", err)
	}

	start := time.Now()
	if err := engine.StartPlugin(context.Background(), "crash-test-plugin"); err != nil {
		t.Fatalf("StartPlugin failed: %v", err)
	}

	// Wait for crash detection
	var crashed bool
	var elapsed time.Duration
	for i := 0; i < 100; i++ {
		pRecord, _ := pluginRepo.GetByID("crash-test-plugin")
		if pRecord != nil && pRecord.Status == model.PluginStatusCrashed {
			crashed = true
			elapsed = time.Since(start)
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	if !crashed {
		t.Fatal("crash was not detected by engine within timeout")
	}

	t.Logf("Engine detected crash in %v", elapsed)

	pRecord, _ := pluginRepo.GetByID("crash-test-plugin")
	if pRecord.RestartCount != 1 {
		t.Errorf("expected restart_count 1, got %d", pRecord.RestartCount)
	}
	if engine.IsRunning("crash-test-plugin") {
		t.Errorf("expected plugin to be removed from running list")
	}
}

func TestPluginEngine_StorageIsolationE2E(t *testing.T) {
	engine, pluginRepo, _, cleanup := setupTestEngine(t)
	defer cleanup()

	// Launch plugin A: sets storage key "app:title" to "Alpha Title"
	pA := &model.Plugin{
		ID:           "worker-a",
		Name:         "Worker A",
		Version:      "1.0",
		BinaryPath:   os.Args[0],
		ManifestJSON: helperManifestJSON("storage-worker", "app:title", "Alpha Title"),
	}
	_ = pluginRepo.Create(pA)

	// Launch plugin B: sets storage key "app:title" to "Beta Title"
	pB := &model.Plugin{
		ID:           "worker-b",
		Name:         "Worker B",
		Version:      "1.0",
		BinaryPath:   os.Args[0],
		ManifestJSON: helperManifestJSON("storage-worker", "app:title", "Beta Title"),
	}
	_ = pluginRepo.Create(pB)

	if err := engine.StartPlugin(context.Background(), "worker-a"); err != nil {
		t.Fatalf("start worker-a failed: %v", err)
	}
	if err := engine.StartPlugin(context.Background(), "worker-b"); err != nil {
		t.Fatalf("start worker-b failed: %v", err)
	}

	// Wait for both to write their storage keys
	var valA, valB []byte
	for i := 0; i < 50; i++ {
		valA, _ = pluginRepo.StorageGet("worker-a", "app:title")
		valB, _ = pluginRepo.StorageGet("worker-b", "app:title")
		if valA != nil && valB != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if string(valA) != "Alpha Title" {
		t.Errorf("worker-a storage mismatch: %s", string(valA))
	}
	if string(valB) != "Beta Title" {
		t.Errorf("worker-b storage mismatch: %s", string(valB))
	}

	// Verify cross-tenant isolation
	scopedA := pluginRepo.Scoped("worker-a")
	scopedB := pluginRepo.Scoped("worker-b")

	valFromScopedA, _ := scopedA.Get("app:title")
	valFromScopedB, _ := scopedB.Get("app:title")
	if string(valFromScopedA) != "Alpha Title" || string(valFromScopedB) != "Beta Title" {
		t.Errorf("scoped isolation failure: a=%s, b=%s", string(valFromScopedA), string(valFromScopedB))
	}
}

func TestPluginEngine_SocketPathLengthGuard(t *testing.T) {
	engine, _, _, cleanup := setupTestEngine(t)
	defer cleanup()

	// 1. Test normal plugin ID resolves to standard path
	normalID := "metrics-analyzer"
	pNormal, err := engine.ResolveSocketPath(normalID)
	if err != nil {
		t.Fatalf("unexpected error resolving normal socket path: %v", err)
	}
	if len(pNormal) > 103 {
		t.Fatalf("expected socket path <= 103 bytes, got %d (%s)", len(pNormal), pNormal)
	}

	// 2. Test very long plugin ID that exceeds 103 bytes with tempDir
	longID := "very-long-descriptive-plugin-name-that-would-exceed-one-hundred-and-four-bytes-on-posix-darwin"
	pLong, err := engine.ResolveSocketPath(longID)
	if err != nil {
		t.Fatalf("unexpected error resolving long socket path: %v", err)
	}
	if len(pLong) > 103 {
		t.Fatalf("expected long socket path <= 103 bytes, got %d (%s)", len(pLong), pLong)
	}
	if !filepath.IsAbs(pLong) {
		t.Fatalf("expected absolute path, got %s", pLong)
	}
}

func TestPluginEngine_InvalidPluginIDValidation(t *testing.T) {
	engine, _, _, cleanup := setupTestEngine(t)
	defer cleanup()

	invalidIDs := []string{
		"",
		"../traversal",
		"sub/dir/plugin",
		"plugin;rm -rf",
		"plugin with spaces",
		"plugin$env",
	}

	ctx := context.Background()
	for _, id := range invalidIDs {
		err := engine.StartPlugin(ctx, id)
		if err == nil {
			t.Errorf("expected error for invalid plugin ID %q, got nil", id)
		}
	}
}

func TestPluginEngine_DefaultSocketDirConfig(t *testing.T) {
	engine, err := plugin.NewPluginEngine(plugin.EngineConfig{})
	if err != nil {
		t.Fatalf("failed to create engine with default config: %v", err)
	}
	_ = engine

	expectedDir := "/tmp/qy-plugins"
	if runtime.GOOS == "windows" {
		expectedDir = filepath.Join(os.TempDir(), "qy-plugins")
	}

	// Check directory exists and permissions
	info, err := os.Stat(expectedDir)
	if err != nil {
		t.Fatalf("default socket directory does not exist: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("expected directory at %s", expectedDir)
	}
}

func TestPluginEngine_EnableDetachesFromHTTPRequestContext(t *testing.T) {
	engine, pluginRepo, _, cleanup := setupTestEngine(t)
	defer cleanup()

	appCtx, appCancel := context.WithCancel(context.Background())
	defer appCancel()
	if err := engine.Start(appCtx); err != nil {
		t.Fatalf("engine.Start failed: %v", err)
	}

	p := &model.Plugin{
		ID:           "detached-ctx-plugin",
		Name:         "Detached Ctx Plugin",
		Version:      "1.0.0",
		BinaryPath:   os.Args[0],
		ManifestJSON: helperManifestJSON("handshake-and-serve"),
		Status:       model.PluginStatusInstalled,
	}
	if err := pluginRepo.Create(p); err != nil {
		t.Fatalf("create plugin failed: %v", err)
	}

	reqCtx, cancelReq := context.WithCancel(context.Background())
	if err := engine.Enable(reqCtx, "detached-ctx-plugin"); err != nil {
		t.Fatalf("engine.Enable failed: %v", err)
	}
	// Simulate HTTP handler returning immediately after writing response
	cancelReq()

	var enabled bool
	for i := 0; i < 40; i++ {
		rec, _ := pluginRepo.GetByID("detached-ctx-plugin")
		if rec != nil && rec.Status == model.PluginStatusEnabled && engine.IsRunning("detached-ctx-plugin") {
			enabled = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !enabled {
		t.Fatal("plugin died after transient HTTP request context was canceled")
	}
	// Keep running slightly longer to confirm no delayed SIGKILL
	time.Sleep(150 * time.Millisecond)
	if !engine.IsRunning("detached-ctx-plugin") {
		t.Fatal("plugin exited unexpectedly after request context cancellation")
	}
}
