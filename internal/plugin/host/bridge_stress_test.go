package host_test

import (
	"context"
	"fmt"
	"net"
	"sync"
	"testing"

	"qy-dash/internal/model"
	"qy-dash/internal/plugin/host"
	"qy-dash/internal/plugin/ipc"
)

// Empirical stress test for ContextBridge UDS IPC Storage Isolation
func TestStressBridgeStorageIsolation(t *testing.T) {
	serverRepo, _, pluginRepo, cleanup := setupTestHostDB(t)
	defer cleanup()

	// 1. Create two separate plugins in store
	pA := &model.Plugin{ID: "plugin-alpha", Name: "Alpha", Version: "1.0.0"}
	pB := &model.Plugin{ID: "plugin-beta", Name: "Beta", Version: "1.0.0"}
	if err := pluginRepo.Create(pA); err != nil {
		t.Fatalf("create pA failed: %v", err)
	}
	if err := pluginRepo.Create(pB); err != nil {
		t.Fatalf("create pB failed: %v", err)
	}

	// 2. Establish two independent UDS client/server sessions
	clientConnA, serverConnA := net.Pipe()
	defer clientConnA.Close()
	defer serverConnA.Close()

	clientConnB, serverConnB := net.Pipe()
	defer clientConnB.Close()
	defer serverConnB.Close()

	sessionA := host.NewSession("plugin-alpha", serverConnA)
	sessionB := host.NewSession("plugin-beta", serverConnB)

	bridgeA := host.NewContextBridge(host.BridgeConfig{
		ServerRepo: serverRepo,
		PluginRepo: pluginRepo,
	}, sessionA)

	bridgeB := host.NewContextBridge(host.BridgeConfig{
		ServerRepo: serverRepo,
		PluginRepo: pluginRepo,
	}, sessionB)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() { _ = bridgeA.Serve(ctx) }()
	go func() { _ = bridgeB.Serve(ctx) }()

	// 3. Plugin A writes key "common_key" = "SECRET_A"
	setFrameA, _ := ipc.NewJSONFrame(ipc.TypeStorageSetReq, 10, ipc.StorageSetReq{
		Key:   "common_key",
		Value: "SECRET_A",
	})
	if err := ipc.WriteFrame(clientConnA, setFrameA); err != nil {
		t.Fatalf("clientA set failed: %v", err)
	}
	respA, err := ipc.ReadFrame(clientConnA)
	if err != nil || respA.Type != ipc.TypeStorageSetResp {
		t.Fatalf("clientA set response invalid: %v, err=%v", respA, err)
	}

	// 4. Plugin B writes key "common_key" = "SECRET_B"
	setFrameB, _ := ipc.NewJSONFrame(ipc.TypeStorageSetReq, 20, ipc.StorageSetReq{
		Key:   "common_key",
		Value: "SECRET_B",
	})
	if err := ipc.WriteFrame(clientConnB, setFrameB); err != nil {
		t.Fatalf("clientB set failed: %v", err)
	}
	respB, err := ipc.ReadFrame(clientConnB)
	if err != nil || respB.Type != ipc.TypeStorageSetResp {
		t.Fatalf("clientB set response invalid: %v, err=%v", respB, err)
	}

	// 5. Plugin A reads "common_key": MUST get "SECRET_A"
	getFrameA, _ := ipc.NewJSONFrame(ipc.TypeStorageGetReq, 11, ipc.StorageGetReq{Key: "common_key"})
	if err := ipc.WriteFrame(clientConnA, getFrameA); err != nil {
		t.Fatalf("clientA get failed: %v", err)
	}
	getRespFrameA, err := ipc.ReadFrame(clientConnA)
	if err != nil {
		t.Fatalf("clientA read get resp failed: %v", err)
	}
	var getRespA ipc.StorageGetResp
	_ = getRespFrameA.UnmarshalPayload(&getRespA)
	if !getRespA.Found || getRespA.Value != "SECRET_A" {
		t.Errorf("Plugin A isolation failure! Got: %+v, want SECRET_A", getRespA)
	}

	// 6. Plugin B reads "common_key": MUST get "SECRET_B"
	getFrameB, _ := ipc.NewJSONFrame(ipc.TypeStorageGetReq, 21, ipc.StorageGetReq{Key: "common_key"})
	if err := ipc.WriteFrame(clientConnB, getFrameB); err != nil {
		t.Fatalf("clientB get failed: %v", err)
	}
	getRespFrameB, err := ipc.ReadFrame(clientConnB)
	if err != nil {
		t.Fatalf("clientB read get resp failed: %v", err)
	}
	var getRespB ipc.StorageGetResp
	_ = getRespFrameB.UnmarshalPayload(&getRespB)
	if !getRespB.Found || getRespB.Value != "SECRET_B" {
		t.Errorf("Plugin B isolation failure! Got: %+v, want SECRET_B", getRespB)
	}

	// 7. Forged IPC payload: Plugin A attempts to inject plugin_id = "plugin-beta" in raw JSON
	forgedPayload := []byte(`{"plugin_id":"plugin-beta","key":"common_key"}`)
	forgedFrame := ipc.NewFrame(ipc.TypeStorageGetReq, 12, forgedPayload)
	if err := ipc.WriteFrame(clientConnA, forgedFrame); err != nil {
		t.Fatalf("clientA forged frame write failed: %v", err)
	}
	forgedRespFrame, err := ipc.ReadFrame(clientConnA)
	if err != nil {
		t.Fatalf("clientA forged resp read failed: %v", err)
	}
	var forgedResp ipc.StorageGetResp
	_ = forgedRespFrame.UnmarshalPayload(&forgedResp)
	if forgedResp.Value != "SECRET_A" {
		t.Errorf("SECURITY BREACH! Forged plugin_id parameter altered storage lookup! Got %q, want SECRET_A", forgedResp.Value)
	}

	// 8. Test Empty Value Bug over IPC:
	// Plugin A sets key "empty_flag" with value ""
	setEmptyFrame, _ := ipc.NewJSONFrame(ipc.TypeStorageSetReq, 13, ipc.StorageSetReq{
		Key:   "empty_flag",
		Value: "",
	})
	if err := ipc.WriteFrame(clientConnA, setEmptyFrame); err != nil {
		t.Fatalf("clientA set empty failed: %v", err)
	}
	_, _ = ipc.ReadFrame(clientConnA)

	// Now Plugin A retrieves "empty_flag"
	getEmptyFrame, _ := ipc.NewJSONFrame(ipc.TypeStorageGetReq, 14, ipc.StorageGetReq{
		Key: "empty_flag",
	})
	if err := ipc.WriteFrame(clientConnA, getEmptyFrame); err != nil {
		t.Fatalf("clientA get empty failed: %v", err)
	}
	getEmptyRespFrame, err := ipc.ReadFrame(clientConnA)
	if err != nil {
		t.Fatalf("clientA get empty resp failed: %v", err)
	}
	var emptyResp ipc.StorageGetResp
	_ = getEmptyRespFrame.UnmarshalPayload(&emptyResp)
	t.Logf("Empty value IPC response: Found=%v, Value=%q", emptyResp.Found, emptyResp.Value)
	if !emptyResp.Found {
		t.Errorf("DEFECT DETECTED: IPC StorageGet returned Found=false for existing key with empty string value!")
	}
}

// Concurrent read-write over IPC across two sessions
func TestStressBridgeConcurrentIPCStorage(t *testing.T) {
	serverRepo, _, pluginRepo, cleanup := setupTestHostDB(t)
	defer cleanup()

	p1 := &model.Plugin{ID: "ipc-p1", Name: "P1", Version: "1.0.0"}
	p2 := &model.Plugin{ID: "ipc-p2", Name: "P2", Version: "1.0.0"}
	_ = pluginRepo.Create(p1)
	_ = pluginRepo.Create(p2)

	cA, sA := net.Pipe()
	cB, sB := net.Pipe()
	defer cA.Close()
	defer sA.Close()
	defer cB.Close()
	defer sB.Close()

	bA := host.NewContextBridge(host.BridgeConfig{ServerRepo: serverRepo, PluginRepo: pluginRepo}, host.NewSession("ipc-p1", sA))
	bB := host.NewContextBridge(host.BridgeConfig{ServerRepo: serverRepo, PluginRepo: pluginRepo}, host.NewSession("ipc-p2", sB))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() { _ = bA.Serve(ctx) }()
	go func() { _ = bB.Serve(ctx) }()

	const ops = 50
	var wg sync.WaitGroup
	errCh := make(chan error, ops*2)

	// Worker 1 on session A
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < ops; i++ {
			k := fmt.Sprintf("p1_k_%d", i)
			v := fmt.Sprintf("p1_v_%d", i)
			sf, _ := ipc.NewJSONFrame(ipc.TypeStorageSetReq, uint32(100+i), ipc.StorageSetReq{Key: k, Value: v})
			if err := ipc.WriteFrame(cA, sf); err != nil {
				errCh <- err
				return
			}
			rf, err := ipc.ReadFrame(cA)
			if err != nil || rf.Type != ipc.TypeStorageSetResp {
				errCh <- fmt.Errorf("p1 set error: %v", err)
				return
			}
		}
	}()

	// Worker 2 on session B
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < ops; i++ {
			k := fmt.Sprintf("p2_k_%d", i)
			v := fmt.Sprintf("p2_v_%d", i)
			sf, _ := ipc.NewJSONFrame(ipc.TypeStorageSetReq, uint32(200+i), ipc.StorageSetReq{Key: k, Value: v})
			if err := ipc.WriteFrame(cB, sf); err != nil {
				errCh <- err
				return
			}
			rf, err := ipc.ReadFrame(cB)
			if err != nil || rf.Type != ipc.TypeStorageSetResp {
				errCh <- fmt.Errorf("p2 set error: %v", err)
				return
			}
		}
	}()

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Errorf("Concurrent IPC error: %v", err)
	}

	countP1, _ := pluginRepo.StorageCount("ipc-p1")
	countP2, _ := pluginRepo.StorageCount("ipc-p2")
	if countP1 != ops || countP2 != ops {
		t.Errorf("Count mismatch after concurrent IPC: p1=%d, p2=%d, want %d each", countP1, countP2, ops)
	}
}
