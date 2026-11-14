package host_test

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/plugin/host"
	"qy-dash/internal/plugin/ipc"
	"qy-dash/internal/probe"
	"qy-dash/internal/store"
)

func setupTestHostDB(t *testing.T) (*store.ServerRepository, *store.NodeRepository, *store.PluginRepository, func()) {
	t.Helper()
	tempDir, err := os.MkdirTemp("", "qy-host-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	dbPath := filepath.Join(tempDir, "host_test.db")
	db, err := store.InitDB(dbPath)
	if err != nil {
		_ = os.RemoveAll(tempDir)
		t.Fatalf("failed to init db: %v", err)
	}

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	pluginRepo := store.NewPluginRepository(db)

	cleanup := func() {
		_ = db.Close()
		_ = os.RemoveAll(tempDir)
	}
	return serverRepo, nodeRepo, pluginRepo, cleanup
}

func TestContextBridge_StorageAndPing(t *testing.T) {
	serverRepo, _, pluginRepo, cleanup := setupTestHostDB(t)
	defer cleanup()

	// Register test plugin in database
	p := &model.Plugin{ID: "test-plugin", Name: "Test", Version: "1.0.0"}
	if err := pluginRepo.Create(p); err != nil {
		t.Fatalf("create plugin failed: %v", err)
	}

	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	session := host.NewSession("test-plugin", serverConn)
	bridge := host.NewContextBridge(host.BridgeConfig{
		ServerRepo: serverRepo,
		PluginRepo: pluginRepo,
	}, session)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		_ = bridge.Serve(ctx)
	}()

	// 1. Test Ping / Pong
	pingFrame := ipc.NewFrame(ipc.TypePing, 1, []byte("ping-data"))
	if err := ipc.WriteFrame(clientConn, pingFrame); err != nil {
		t.Fatalf("write ping failed: %v", err)
	}

	pongFrame, err := ipc.ReadFrame(clientConn)
	if err != nil {
		t.Fatalf("read pong failed: %v", err)
	}
	if pongFrame.Type != ipc.TypePong || pongFrame.SeqID != 1 {
		t.Errorf("unexpected pong: type=%v, seq=%d", pongFrame.Type, pongFrame.SeqID)
	}

	// 2. Test StorageSet
	setReq := ipc.StorageSetReq{Key: "test:key", Value: "hello-world"}
	setFrame, _ := ipc.NewJSONFrame(ipc.TypeStorageSetReq, 2, setReq)
	if err := ipc.WriteFrame(clientConn, setFrame); err != nil {
		t.Fatalf("write storage set failed: %v", err)
	}

	setRespFrame, err := ipc.ReadFrame(clientConn)
	if err != nil {
		t.Fatalf("read set resp failed: %v", err)
	}
	if setRespFrame.Type != ipc.TypeStorageSetResp || setRespFrame.SeqID != 2 {
		t.Errorf("unexpected set resp: type=%v, seq=%d", setRespFrame.Type, setRespFrame.SeqID)
	}

	// Verify directly in DB
	val, err := pluginRepo.StorageGet("test-plugin", "test:key")
	if err != nil || string(val) != "hello-world" {
		t.Errorf("direct DB check failed: val=%s, err=%v", string(val), err)
	}

	// 3. Test StorageGet
	getReq := ipc.StorageGetReq{Key: "test:key"}
	getFrame, _ := ipc.NewJSONFrame(ipc.TypeStorageGetReq, 3, getReq)
	if err := ipc.WriteFrame(clientConn, getFrame); err != nil {
		t.Fatalf("write storage get failed: %v", err)
	}

	getRespFrame, err := ipc.ReadFrame(clientConn)
	if err != nil {
		t.Fatalf("read get resp failed: %v", err)
	}
	var getResp ipc.StorageGetResp
	if err := getRespFrame.UnmarshalPayload(&getResp); err != nil {
		t.Fatalf("unmarshal get resp failed: %v", err)
	}
	if !getResp.Found || getResp.Value != "hello-world" {
		t.Errorf("unexpected getResp: %+v", getResp)
	}

	// 4. Test StorageDelete
	delReq := ipc.StorageDeleteReq{Key: "test:key"}
	delFrame, _ := ipc.NewJSONFrame(ipc.TypeStorageDeleteReq, 4, delReq)
	if err := ipc.WriteFrame(clientConn, delFrame); err != nil {
		t.Fatalf("write storage del failed: %v", err)
	}

	delRespFrame, err := ipc.ReadFrame(clientConn)
	if err != nil {
		t.Fatalf("read del resp failed: %v", err)
	}
	if delRespFrame.Type != ipc.TypeStorageDeleteResp {
		t.Errorf("unexpected del resp: type=%v", delRespFrame.Type)
	}

	// Direct check
	valAfter, _ := pluginRepo.StorageGet("test-plugin", "test:key")
	if valAfter != nil {
		t.Errorf("expected key to be deleted, got %v", valAfter)
	}
}

func TestContextBridge_MetricsStream(t *testing.T) {
	serverRepo, nodeRepo, pluginRepo, cleanup := setupTestHostDB(t)
	defer cleanup()

	probeMgr := probe.NewManager(serverRepo, nodeRepo, nil, 3*time.Second)
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	session := host.NewSession("metrics-subscriber", serverConn)
	bridge := host.NewContextBridge(host.BridgeConfig{
		ServerRepo: serverRepo,
		PluginRepo: pluginRepo,
		ProbeMgr:   probeMgr,
	}, session)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		_ = bridge.Serve(ctx)
	}()

	// 1. Subscribe
	subReq := ipc.SubscribeMetricsReq{ServerIDs: []string{"srv-1"}}
	subFrame, _ := ipc.NewJSONFrame(ipc.TypeSubscribeMetricsReq, 10, subReq)
	if err := ipc.WriteFrame(clientConn, subFrame); err != nil {
		t.Fatalf("write subscribe failed: %v", err)
	}

	subRespFrame, err := ipc.ReadFrame(clientConn)
	if err != nil {
		t.Fatalf("read subscribe resp failed: %v", err)
	}
	if subRespFrame.Type != ipc.TypeSubscribeMetricsResp {
		t.Errorf("unexpected sub resp type: %v", subRespFrame.Type)
	}

	// 2. Broadcast a matching metric event from probe manager
	go func() {
		time.Sleep(20 * time.Millisecond)
		probeMgr.BroadcastServer(&model.Server{ID: "srv-1", Name: "Server One"})
	}()

	metricFrame, err := ipc.ReadFrame(clientConn)
	if err != nil {
		t.Fatalf("read metric event frame failed: %v", err)
	}
	if metricFrame.Type != ipc.TypeMetricsEvent {
		t.Errorf("expected MetricsEvent, got %v", metricFrame.Type)
	}

	var sws model.ServerWithStats
	if err := metricFrame.UnmarshalPayload(&sws); err != nil {
		t.Fatalf("unmarshal metric event failed: %v", err)
	}
	if sws.Server.ID != "srv-1" {
		t.Errorf("expected server ID 'srv-1', got %s", sws.Server.ID)
	}

	// 3. Unsubscribe
	unsubReq := ipc.UnsubscribeMetricsReq{}
	unsubFrame, _ := ipc.NewJSONFrame(ipc.TypeUnsubscribeMetricsReq, 11, unsubReq)
	if err := ipc.WriteFrame(clientConn, unsubFrame); err != nil {
		t.Fatalf("write unsub failed: %v", err)
	}

	unsubRespFrame, err := ipc.ReadFrame(clientConn)
	if err != nil {
		t.Fatalf("read unsub resp failed: %v", err)
	}
	if unsubRespFrame.Type != ipc.TypeUnsubscribeMetricsResp {
		t.Errorf("unexpected unsub resp type: %v", unsubRespFrame.Type)
	}
}

func TestContextBridge_EmptyValueAndUTF8Prefix(t *testing.T) {
	serverRepo, _, pluginRepo, cleanup := setupTestHostDB(t)
	defer cleanup()

	pluginID := "bridge-utf8-plugin"
	p := &model.Plugin{ID: pluginID, Name: "Bridge UTF8", Version: "1.0.0"}
	if err := pluginRepo.Create(p); err != nil {
		t.Fatalf("create plugin failed: %v", err)
	}

	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	session := host.NewSession(pluginID, serverConn)
	bridge := host.NewContextBridge(host.BridgeConfig{
		ServerRepo: serverRepo,
		PluginRepo: pluginRepo,
	}, session)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		_ = bridge.Serve(ctx)
	}()

	// --- Part 1: Empty Value Storage over IPC ---
	setEmptyReq := ipc.StorageSetReq{Key: "empty_val_key", Value: ""}
	setEmptyFrame, _ := ipc.NewJSONFrame(ipc.TypeStorageSetReq, 1, setEmptyReq)
	if err := ipc.WriteFrame(clientConn, setEmptyFrame); err != nil {
		t.Fatalf("write set empty frame failed: %v", err)
	}
	setRespFrame, err := ipc.ReadFrame(clientConn)
	if err != nil || setRespFrame.Type != ipc.TypeStorageSetResp {
		t.Fatalf("expected set resp, got frame=%v, err=%v", setRespFrame, err)
	}

	getEmptyReq := ipc.StorageGetReq{Key: "empty_val_key"}
	getEmptyFrame, _ := ipc.NewJSONFrame(ipc.TypeStorageGetReq, 2, getEmptyReq)
	if err := ipc.WriteFrame(clientConn, getEmptyFrame); err != nil {
		t.Fatalf("write get empty frame failed: %v", err)
	}
	getRespFrame, err := ipc.ReadFrame(clientConn)
	if err != nil {
		t.Fatalf("read get empty resp failed: %v", err)
	}
	var getResp ipc.StorageGetResp
	if err := getRespFrame.UnmarshalPayload(&getResp); err != nil {
		t.Fatalf("unmarshal get resp failed: %v", err)
	}
	if !getResp.Found {
		t.Errorf("expected Found=true for existing key with empty value, got false")
	}
	if getResp.Value != "" {
		t.Errorf("expected Value=\"\", got %q", getResp.Value)
	}

	getMissingReq := ipc.StorageGetReq{Key: "missing_key"}
	getMissingFrame, _ := ipc.NewJSONFrame(ipc.TypeStorageGetReq, 3, getMissingReq)
	if err := ipc.WriteFrame(clientConn, getMissingFrame); err != nil {
		t.Fatalf("write get missing frame failed: %v", err)
	}
	getMissingRespFrame, err := ipc.ReadFrame(clientConn)
	if err != nil {
		t.Fatalf("read get missing resp failed: %v", err)
	}
	var missingResp ipc.StorageGetResp
	if err := getMissingRespFrame.UnmarshalPayload(&missingResp); err != nil {
		t.Fatalf("unmarshal missing resp failed: %v", err)
	}
	if missingResp.Found {
		t.Errorf("expected Found=false for non-existent key, got true")
	}

	// --- Part 2: Multi-Byte UTF-8 Prefix Query over IPC ---
	utf8Items := map[string]string{
		"指标:cpu":    "42%",
		"指标:memory": "78%",
		"其他:disk":   "55%",
	}
	seq := uint32(10)
	for k, v := range utf8Items {
		setReq := ipc.StorageSetReq{Key: k, Value: v}
		f, _ := ipc.NewJSONFrame(ipc.TypeStorageSetReq, seq, setReq)
		seq++
		_ = ipc.WriteFrame(clientConn, f)
		_, _ = ipc.ReadFrame(clientConn)
	}

	listReq := ipc.StorageListReq{Prefix: "指标:"}
	listFrame, _ := ipc.NewJSONFrame(ipc.TypeStorageListReq, 20, listReq)
	if err := ipc.WriteFrame(clientConn, listFrame); err != nil {
		t.Fatalf("write list frame failed: %v", err)
	}
	listRespFrame, err := ipc.ReadFrame(clientConn)
	if err != nil {
		t.Fatalf("read list resp failed: %v", err)
	}
	var listResp ipc.StorageListResp
	if err := listRespFrame.UnmarshalPayload(&listResp); err != nil {
		t.Fatalf("unmarshal list resp failed: %v", err)
	}
	if len(listResp.Keys) != 2 {
		t.Errorf("expected 2 keys for prefix '指标:', got %d (%v)", len(listResp.Keys), listResp.Keys)
	}
	if listResp.Items["指标:cpu"] != "42%" || listResp.Items["指标:memory"] != "78%" {
		t.Errorf("unexpected items for prefix '指标:': %v", listResp.Items)
	}
	if _, exists := listResp.Items["其他:disk"]; exists {
		t.Errorf("'其他:disk' should not be present in prefix '指标:' results")
	}
}
