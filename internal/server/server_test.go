package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/probe"
	"qy-dash/internal/store"
	"qy-dash/internal/xray"

	"github.com/gorilla/websocket"
)

type mockConn struct {
	net.Conn
}

func (m *mockConn) Close() error {
	return nil
}

func setupTestServer(t *testing.T) (*Server, func()) {
	tempDir, err := os.MkdirTemp("", "qy-server-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	t.Setenv("HOME", tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	db, err := store.InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}

	crypto, err := config.NewCryptoService("test-secret-key-123", tempDir)
	if err != nil {
		t.Fatalf("failed to create crypto: %v", err)
	}

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)

	probeMgr := probe.NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)

	srv := NewServer(
		Config{ListenAddr: ":2026"},
		db,
		serverRepo,
		nodeRepo,
		settingsRepo,
		crypto,
		probeMgr,
	)

	cleanup := func() {
		db.Close()
		os.RemoveAll(tempDir)
	}

	return srv, cleanup
}

func TestServerRESTEndpoints(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	handler := srv.Router()

	// 1. Test GET / (Embedded Web UI)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for Web UI, got %d", w.Code)
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("QY-DASH")) {
		t.Fatalf("expected page to contain QY-DASH title")
	}

	// 2. Test unauthenticated request -> 401
	req = httptest.NewRequest(http.MethodGet, "/api/v1/overview", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized for unauthenticated overview, got %d", w.Code)
	}

	// 3. Test Login with invalid credentials -> 401
	badLoginPayload, _ := json.Marshal(map[string]string{"username": "admin", "password": "wrongpassword"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(badLoginPayload))
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad login, got %d", w.Code)
	}

	// 4. Test Login with valid credentials -> 200 with Token
	loginPayload, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin123"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginPayload))
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for login, got %d: %s", w.Code, w.Body.String())
	}

	var loginResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &loginResp); err != nil || loginResp.Token == "" {
		t.Fatalf("failed to parse login token: %v", err)
	}
	token := loginResp.Token

	// 5. Test Auth Status
	req = httptest.NewRequest(http.MethodGet, "/api/v1/auth/status", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for auth status, got %d", w.Code)
	}

	// 6. Test GET /api/v1/overview with Token
	req = httptest.NewRequest(http.MethodGet, "/api/v1/overview", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for /api/v1/overview, got %d", w.Code)
	}

	var ov model.GlobalOverview
	if err := json.Unmarshal(w.Body.Bytes(), &ov); err != nil {
		t.Fatalf("invalid json from overview: %v", err)
	}
	if ov.TotalServers != 0 {
		t.Fatalf("expected 0 servers initially, got %d", ov.TotalServers)
	}

	// 7. Test POST /api/v1/servers is rejected (SSH registration removed)
	createPayload := map[string]any{
		"name":           "JP-NAT-Test",
		"host":           "103.1.2.3",
		"ssh_port":       22,
		"ssh_user":       "root",
		"auth_type":      "password",
		"credential":     "P@ssw0rd123!",
		"network_type":   "ipv4_nat",
		"nat_port_range": "10000-10020",
	}
	bodyBytes, _ := json.Marshal(createPayload)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for manual POST /api/v1/servers, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "已移除 SSH 账号密码连接方式") {
		t.Fatalf("expected error message to mention SSH removal, got %s", w.Body.String())
	}

	// 7.1 Register node via Agent report
	agentReport := model.AgentReport{
		ClientID: "node-test-123",
		Secret:   srv.getAgentSecret(),
		Name:     "JP-NAT-Test",
		IPv4:     "103.1.2.3",
		Stats: &model.ProbeStats{
			HostName: "JP-NAT-Host",
		},
	}
	repBytes, _ := json.Marshal(agentReport)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/agent/report", bytes.NewReader(repBytes))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for agent report registration, got %d: %s", w.Code, w.Body.String())
	}

	// 8. Test GET /api/v1/servers
	req = httptest.NewRequest(http.MethodGet, "/api/v1/servers", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for GET /api/v1/servers, got %d", w.Code)
	}

	var list []*model.ServerWithStats
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatalf("failed to parse server list: %v", err)
	}
	if len(list) != 1 || list[0].Server.Name != "JP-NAT-Test" {
		t.Fatalf("expected 1 server with name JP-NAT-Test, got %d", len(list))
	}

	// 8.1 Test PUT /api/v1/servers/:id (Update name and nat port range)
	updatePayload := map[string]any{
		"name":           "JP-NAT-Renamed",
		"network_type":   "ipv4_nat",
		"nat_port_range": "10000-10020",
	}
	updateBody, _ := json.Marshal(updatePayload)
	req = httptest.NewRequest(http.MethodPut, "/api/v1/servers/node-test-123", bytes.NewReader(updateBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for PUT /api/v1/servers/:id, got %d: %s", w.Code, w.Body.String())
	}

	var updatedServer model.Server
	if err := json.Unmarshal(w.Body.Bytes(), &updatedServer); err != nil {
		t.Fatalf("failed to parse updated server: %v", err)
	}
	if updatedServer.Name != "JP-NAT-Renamed" || updatedServer.NATPortRange != "10000-10020" {
		t.Fatalf("server update did not take effect: %+v", updatedServer)
	}

	// 9. Test DELETE /api/v1/servers/:id
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/servers/node-test-123", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for DELETE, got %d: %s", w.Code, w.Body.String())
	}

	// Verify server was removed
	req = httptest.NewRequest(http.MethodGet, "/api/v1/servers", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	var emptyList []*model.ServerWithStats
	_ = json.Unmarshal(w.Body.Bytes(), &emptyList)
	if len(emptyList) != 0 {
		t.Fatalf("expected 0 servers after delete, got %d", len(emptyList))
	}
}

func TestServersReorderEndpoint(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	handler := srv.Router()

	// Login
	loginPayload, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin123"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginPayload))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &loginResp)
	token := loginResp.Token

	// Create 3 servers
	s1 := &model.Server{ID: "srv-reorder-1", Name: "Node-1", Host: "1.1.1.1", AuthType: model.AuthTypeAgent, NetworkType: model.NetworkTypeIPv4Only}
	s2 := &model.Server{ID: "srv-reorder-2", Name: "Node-2", Host: "2.2.2.2", AuthType: model.AuthTypeAgent, NetworkType: model.NetworkTypeIPv4Only}
	s3 := &model.Server{ID: "srv-reorder-3", Name: "Node-3", Host: "3.3.3.3", AuthType: model.AuthTypeAgent, NetworkType: model.NetworkTypeIPv4Only}
	_ = srv.serverRepo.Create(s1)
	_ = srv.serverRepo.Create(s2)
	_ = srv.serverRepo.Create(s3)

	// Reorder to 3, 1, 2
	reorderPayload, _ := json.Marshal(map[string][]string{
		"server_ids": {"srv-reorder-3", "srv-reorder-1", "srv-reorder-2"},
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/reorder", bytes.NewReader(reorderPayload))
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for reorder, got %d: %s", w.Code, w.Body.String())
	}

	// Fetch /api/v1/servers and verify order
	req = httptest.NewRequest(http.MethodGet, "/api/v1/servers", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for GET /api/v1/servers, got %d", w.Code)
	}

	var list []*model.ServerWithStats
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatalf("failed to parse servers list: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("expected 3 servers, got %d", len(list))
	}
	if list[0].Server.ID != "srv-reorder-3" || list[1].Server.ID != "srv-reorder-1" || list[2].Server.ID != "srv-reorder-2" {
		t.Fatalf("servers not returned in reordered sequence: got [%s, %s, %s]", list[0].Server.ID, list[1].Server.ID, list[2].Server.ID)
	}
}

func TestProbeManagerOverview(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv.probeManager.Start(ctx)
	defer srv.probeManager.Stop()

	ov, err := srv.probeManager.GetGlobalOverview()
	if err != nil {
		t.Fatalf("unexpected error getting overview: %v", err)
	}
	if ov == nil {
		t.Fatalf("overview should not be nil")
	}
}

func TestXrayExtensionEndpoints(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	handler := srv.Router()
	token := srv.GenerateAuthToken("admin", time.Hour)

	// 1. Create a server
	srvRecord := &model.Server{
		Name:                   "Test-Server",
		Host:                   "127.0.0.1",
		SSHPort:                22,
		AuthType:               model.AuthTypePassword,
		SSHCredentialEncrypted: []byte("encrypted"),
		NetworkType:            model.NetworkTypeIPv4Only,
		Status:                 model.ServerStatusOnline,
	}
	if err := srv.serverRepo.Create(srvRecord); err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	// 2. Action when node not installed -> 404
	body, _ := json.Marshal(map[string]string{"action": "start"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/servers/"+srvRecord.ID+"/xray/action", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for action when node not installed, got %d", w.Code)
	}

	// 3. Uninstall when node not installed -> 404
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/servers/"+srvRecord.ID+"/xray", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for delete when node not installed, got %d", w.Code)
	}

	// 4. Manually insert node
	dummyNode := &model.XrayNode{
		ServerID:            srvRecord.ID,
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		UUID:                "11111111-2222-3333-4444-555555555555",
		ServerName:          "itunes.apple.com",
		PublicKey:           "pubkey",
		PrivateKeyEncrypted: []byte("privkey"),
		ShortID:             "1234abcd",
		IsRunning:           true,
	}
	if err := srv.nodeRepo.Create(dummyNode); err != nil {
		t.Fatalf("failed to create dummy node: %v", err)
	}

	// Verify node exists
	node, err := srv.nodeRepo.GetByServerID(srvRecord.ID)
	if err != nil || node == nil {
		t.Fatalf("expected node to exist")
	}

	// 5. Test Invalid JSON on PUT /api/v1/servers/:id/xray/config -> 400
	putBody := []byte(`{"config": "{invalid json"}`)
	req = httptest.NewRequest(http.MethodPut, "/api/v1/servers/"+srvRecord.ID+"/xray/config", bytes.NewReader(putBody))
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid JSON config, got %d: %s", w.Code, w.Body.String())
	}

	// 6. Test GET /api/v1/servers/nonexistent/xray/config -> 404
	req = httptest.NewRequest(http.MethodGet, "/api/v1/servers/nonexistent-id/xray/config", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for nonexistent server xray config, got %d", w.Code)
	}

	// 7. Test Uninstall (DELETE /api/v1/servers/:id/xray)
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/servers/"+srvRecord.ID+"/xray", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unreachable uninstall must fail, got %d: %s", w.Code, w.Body.String())
	}
	nodeAfter, err := srv.nodeRepo.GetByServerID(srvRecord.ID)
	if err != nil || nodeAfter == nil {
		t.Fatal("failed remote uninstall must retain node records")
	}
}

func TestXrayProbeEndpoint(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	handler := srv.Router()

	loginPayload, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin123"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginPayload))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("login failed: %d", w.Code)
	}
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &loginResp)
	token := loginResp.Token

	_ = srv.serverRepo.Create(&model.Server{
		ID:       "test-server-01",
		Name:     "Test Server",
		Host:     "127.0.0.1",
		AuthType: model.AuthTypeAgent,
		Status:   model.ServerStatusOnline,
	})

	// 1. Probe when node is not deployed -> 400 Bad Request
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/test-server-01/xray/probe", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when node is not deployed, got %d: %s", w.Code, w.Body.String())
	}

	// 2. Pre-create node record and probe (will fail gracefully with connection refusal since port not actually open in test)
	keyPair, _ := xray.GenerateRealityKeyPair()
	_ = srv.nodeRepo.Create(&model.XrayNode{
		ServerID:            "test-server-01",
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          59998,
		UUID:                xray.GenerateUUID(),
		PublicKey:           keyPair.PublicKey,
		PrivateKeyEncrypted: []byte("test-private-key"),
		ShortID:             "1234abcd",
		ServerName:          "www.apple.com",
	})

	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/test-server-01/xray/probe", bytes.NewReader([]byte(`{"timeout_ms": 300}`)))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 with probe result JSON, got %d: %s", w.Code, w.Body.String())
	}

	var res model.XrayProbeResult
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to unmarshal probe result: %v", err)
	}
	if res.TargetPort != 80 {
		t.Fatalf("expected target port 80, got %d", res.TargetPort)
	}
	if res.Protocol != "vless_reality" {
		t.Fatalf("expected protocol vless_reality, got %s", res.Protocol)
	}
}

func TestXrayModifyNodeEndpoint(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	handler := srv.Router()

	token := srv.GenerateAuthToken("admin", time.Hour)

	natServer := &model.Server{
		ID:           "test-nat-server-01",
		Name:         "NAT Server",
		Host:         "127.0.0.1",
		AuthType:     model.AuthTypeAgent,
		NetworkType:  model.NetworkTypeIPv4NAT,
		NATPortRange: "20000-20050",
		Status:       model.ServerStatusOnline,
	}
	_ = srv.serverRepo.Create(natServer)

	// 1. Modify when node is not deployed -> 400 Bad Request
	modifyPayload, _ := json.Marshal(map[string]any{
		"port":     20010,
		"dest_sni": "gateway.icloud.com",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/servers/test-nat-server-01/xray/modify", bytes.NewReader(modifyPayload))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "尚未部署 Xray 节点") {
		t.Fatalf("expected 400 when node not deployed, got %d: %s", w.Code, w.Body.String())
	}

	// 2. Pre-create node record
	keyPair, _ := xray.GenerateRealityKeyPair()
	privKeyEnc, _ := srv.crypto.EncryptString(keyPair.PrivateKey)
	_ = srv.nodeRepo.Create(&model.XrayNode{
		ServerID:            "test-nat-server-01",
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          20001,
		UUID:                xray.GenerateUUID(),
		PublicKey:           keyPair.PublicKey,
		PrivateKeyEncrypted: privKeyEnc,
		ShortID:             "abcdef12",
		ServerName:          "itunes.apple.com",
	})

	// 3. Port out of NAT range -> 400 Bad Request
	modifyBadPort, _ := json.Marshal(map[string]any{
		"port":     30000,
		"dest_sni": "gateway.icloud.com",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/test-nat-server-01/xray/modify", bytes.NewReader(modifyBadPort))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "不在允许的 NAT 端口段") {
		t.Fatalf("expected 400 for NAT port violation, got %d: %s", w.Code, w.Body.String())
	}

	// 4. Invalid port range (< 1 or > 65535) -> 400
	modifyInvalidPort, _ := json.Marshal(map[string]any{
		"port": 70000,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/test-nat-server-01/xray/modify", bytes.NewReader(modifyInvalidPort))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "无效的端口号") {
		t.Fatalf("expected 400 for invalid port, got %d: %s", w.Code, w.Body.String())
	}

	// 5. Offline without credentials -> 400 Bad Request
	modifyValid, _ := json.Marshal(map[string]any{
		"port":     20020,
		"dest_sni": "gateway.icloud.com",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/test-nat-server-01/xray/modify", bytes.NewReader(modifyValid))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "处于离线状态") {
		t.Fatalf("expected 400 when offline without credentials, got %d: %s", w.Code, w.Body.String())
	}
}

func TestVerifyCloudflareToken(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	handler := srv.Router()

	loginPayload, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin123"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginPayload))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("login failed: %d", w.Code)
	}
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &loginResp)
	token := loginResp.Token

	// 1. Verify without token when none configured -> valid: false
	req = httptest.NewRequest(http.MethodPost, "/api/v1/settings/cloudflare/verify", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]any
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp["valid"] != false {
		t.Fatalf("expected valid=false when no token provided, got %v", resp["valid"])
	}

	// 2. Method not allowed for PUT/DELETE
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/settings/cloudflare/verify", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 MethodNotAllowed, got %d", w.Code)
	}
}

func TestDeployWithoutCredentialsReturnsBadRequestNot500(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	handler := srv.Router()
	token := srv.GenerateAuthToken("admin", time.Hour)

	// Create an Agent server with empty SSH credentials
	agentServer := &model.Server{
		Name:                   "Agent-Only-Server",
		Host:                   "10.0.0.1",
		SSHPort:                22,
		AuthType:               model.AuthTypePassword,
		SSHCredentialEncrypted: nil, // No SSH credential
		NetworkType:            model.NetworkTypeIPv4Only,
		Status:                 model.ServerStatusOnline,
	}
	if err := srv.serverRepo.Create(agentServer); err != nil {
		t.Fatalf("failed to create agent server: %v", err)
	}

	// Deploy request when agent is offline and no SSH creds configured
	deployPayload, _ := json.Marshal(map[string]any{
		"port": 443,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/servers/"+agentServer.ID+"/deploy", bytes.NewReader(deployPayload))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	// Must NOT return 500 (decryption error)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request when offline without credentials, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "Agent 处于离线状态") {
		t.Fatalf("expected friendly error message, got: %s", w.Body.String())
	}
}

func TestQualityTestEndpoints(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	handler := srv.Router()
	token := srv.GenerateAuthToken("admin", time.Hour)

	serverRecord := &model.Server{
		Name:                   "Test-Quality-Server",
		Host:                   "10.0.0.2",
		SSHPort:                22,
		AuthType:               model.AuthTypePassword,
		SSHCredentialEncrypted: nil,
		NetworkType:            model.NetworkTypeIPv4Only,
		Status:                 model.ServerStatusOnline,
	}
	_ = srv.serverRepo.Create(serverRecord)

	// 1. GET before test -> {"tested": false}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/servers/"+serverRecord.ID+"/quality-test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}
	var getResp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &getResp)
	if getResp["tested"] != false {
		t.Fatalf("expected tested=false, got %v", getResp["tested"])
	}

	// 2. POST when offline without credentials -> 400
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/"+serverRecord.ID+"/quality-test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request, got %d", w.Code)
	}

	// 3. Put mock result in qualityCache and GET
	cachedResult := &model.IPQualityResult{
		ServerID:       serverRecord.ID,
		ServerName:     serverRecord.Name,
		PublicIP:       "1.2.3.4",
		IsSongzhong:    false,
		GoogleRegion:   "JP",
		YouTubePremium: true,
	}
	srv.qualityCache.Store(serverRecord.ID, cachedResult)

	req = httptest.NewRequest(http.MethodGet, "/api/v1/servers/"+serverRecord.ID+"/quality-test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}
	var res map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	if res["is_songzhong"] != false || res["google_region"] != "JP" {
		t.Fatalf("unexpected cached quality result: %v", res)
	}
}

func TestServerRouteTestEndpoint(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	handler := srv.Router()
	token := srv.GenerateAuthToken("admin", time.Hour)

	serverRecord := &model.Server{
		ID:                     "srv-route-test",
		Name:                   "Route-Test-VPS",
		Host:                   "8.8.8.8",
		SSHPort:                22,
		AuthType:               model.AuthTypePassword,
		SSHUser:                "root",
		SSHCredentialEncrypted: nil,
		NetworkType:            model.NetworkTypeIPv4Only,
		Status:                 model.ServerStatusOnline,
	}
	_ = srv.serverRepo.Create(serverRecord)

	// 1. GET before test -> {"tested": false}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/servers/"+serverRecord.ID+"/route-test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}
	var getResp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &getResp)
	if getResp["tested"] != false {
		t.Fatalf("expected tested=false, got %v", getResp["tested"])
	}

	// 2. POST when offline without credentials -> 400
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/"+serverRecord.ID+"/route-test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request, got %d", w.Code)
	}

	// 3. Put mock result in routeCache and GET
	cachedResult := &model.ServerRouteTestResult{
		ServerID:       serverRecord.ID,
		ServerName:     serverRecord.Name,
		OverallSummary: "联通 9929 精品 / 电信 CN2 GIA",
		CarrierSummaries: []model.CarrierRouteSummary{
			{
				Carrier:     model.RouteCarrierUnicom,
				CarrierName: "中国联通",
				LineCode:    "cu_9929",
				LineName:    "联通 9929 精品",
				IsPremium:   true,
				AvgLatency:  18.5,
			},
		},
		Results: []model.RouteTargetResult{
			{
				Carrier:     model.RouteCarrierUnicom,
				CarrierName: "中国联通",
				City:        "上海",
				TargetIP:    "210.22.97.1",
				LineCode:    "cu_9929",
				LineName:    "联通 9929 精品",
				IsPremium:   true,
				LatencyMs:   18.5,
				HopCount:    3,
				Status:      "success",
			},
		},
	}
	srv.routeCache.Store(serverRecord.ID, cachedResult)

	req = httptest.NewRequest(http.MethodGet, "/api/v1/servers/"+serverRecord.ID+"/route-test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}
	var res map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	if res["overall_summary"] != "联通 9929 精品 / 电信 CN2 GIA" {
		t.Fatalf("unexpected cached route result: %v", res)
	}
}

func TestConnectivityCheckEndpoints(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	handler := srv.Router()
	token := srv.GenerateAuthToken("admin", time.Hour)

	serverRecord := &model.Server{
		Name:                   "Conn-Test-Server",
		Host:                   "127.0.0.1",
		SSHPort:                22,
		AuthType:               model.AuthTypePassword,
		SSHCredentialEncrypted: nil,
		NetworkType:            model.NetworkTypeIPv4Only,
		Status:                 model.ServerStatusOnline,
	}
	_ = srv.serverRepo.Create(serverRecord)

	// Inject a mock dialer on srv.portChecker to simulate open & timeout ports
	srv.portChecker.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if strings.HasSuffix(address, ":22") {
			return &mockConn{}, nil
		}
		return nil, errors.New("i/o timeout")
	}

	// 1. POST /api/v1/servers/:id/connectivity-check
	body, _ := json.Marshal(map[string]any{
		"ports": "22, 443",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/servers/"+serverRecord.ID+"/connectivity-check", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}
	var resp model.ConnectivityCheckResponse
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if len(resp.Results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(resp.Results))
	}

	// 2. POST /api/v1/network/connectivity-check
	netBody, _ := json.Marshal(map[string]any{
		"target_host": "1.1.1.1",
		"ports":       "22, 53",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/network/connectivity-check", bytes.NewReader(netBody))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}

	// 3. Test invalid port range -> 400
	badBody, _ := json.Marshal(map[string]any{
		"target_host": "1.1.1.1",
		"ports":       "invalid-port",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/network/connectivity-check", bytes.NewReader(badBody))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for bad port, got %d", w.Code)
	}
}

func TestServerLogs(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	handler := srv.Router()

	loginPayload, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin123"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginPayload))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("login failed: %d", w.Code)
	}
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &loginResp)
	token := loginResp.Token

	// Create test server
	serverRecord := &model.Server{
		ID:          "srv-logs-test",
		Name:        "Log Test Node",
		Host:        "192.168.1.100",
		SSHPort:     22,
		NetworkType: model.NetworkTypeDualStack,
	}
	_ = srv.serverRepo.Create(serverRecord)

	// Test live service log when agent offline and no credentials -> returns 400
	req = httptest.NewRequest(http.MethodGet, "/api/v1/servers/srv-logs-test/logs?service=xray", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request when offline, got %d: %s", w.Code, w.Body.String())
	}
}

func TestGzipMiddleware(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	handler := srv.Router()

	// 1. With gzip Accept-Encoding
	req := httptest.NewRequest(http.MethodGet, "/install.sh", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected Content-Encoding: gzip, got %s", w.Header().Get("Content-Encoding"))
	}

	// 2. Without gzip Accept-Encoding
	reqNoGzip := httptest.NewRequest(http.MethodGet, "/install.sh", nil)
	wNoGzip := httptest.NewRecorder()
	handler.ServeHTTP(wNoGzip, reqNoGzip)

	if wNoGzip.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", wNoGzip.Code)
	}
	if wNoGzip.Header().Get("Content-Encoding") != "" {
		t.Fatalf("expected no Content-Encoding, got %s", wNoGzip.Header().Get("Content-Encoding"))
	}

	// 3. Static Web frontend root "/" through server router
	reqWeb := httptest.NewRequest(http.MethodGet, "/", nil)
	reqWeb.Header.Set("Accept-Encoding", "gzip")
	wWeb := httptest.NewRecorder()
	handler.ServeHTTP(wWeb, reqWeb)

	if wWeb.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", wWeb.Code)
	}
	if wWeb.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected Content-Encoding: gzip for web root, got %s", wWeb.Header().Get("Content-Encoding"))
	}
	if !strings.Contains(wWeb.Header().Get("Cache-Control"), "no-cache") {
		t.Fatalf("expected Cache-Control: no-cache, got %s", wWeb.Header().Get("Cache-Control"))
	}
}

// TestServerRefusesToStartWhenAuthKeyCannotBeDecrypted 锁定 P1 的核心纵深防御：
// 当数据库中已存在加密存储的 authKey，但传入的 crypto 密钥无法解密时，
// 服务必须 panic 拒绝启动，绝对不得进入「重新生成并覆盖」分支，否则会导致数据被写掉。
func TestServerRefusesToStartWhenAuthKeyCannotBeDecrypted(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("HOME", tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	db, err := store.InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	// 用合法密钥 A 初始化并存入一个 32 字节 authKey
	cryptoA, err := config.NewCryptoService("secret-A", tempDir)
	if err != nil {
		t.Fatal(err)
	}
	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)

	originalAuthKey := "12345678901234567890123456789012"
	if err := settingsRepo.SetString(cryptoA, model.SettingKeyAuthKey, originalAuthKey); err != nil {
		t.Fatal(err)
	}

	rawEncBefore, err := settingsRepo.Get(model.SettingKeyAuthKey)
	if err != nil || len(rawEncBefore) != 60 { // 12 nonce + 32 ciphertext + 16 tag = 60
		t.Fatalf("authKey 密文应为 60 字节，实际 len=%d, err=%v", len(rawEncBefore), err)
	}

	// 换用错误密钥 B 尝试启动 Server
	cryptoB, err := config.NewCryptoService("secret-B", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	probeMgr := probe.NewManager(serverRepo, nodeRepo, cryptoB, 10*time.Second)

	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("当 authKey 无法解密时，NewServer 必须 panic 阻断启动，却正常退出了！")
		}
		errMsg := fmt.Sprint(r)
		if !strings.Contains(errMsg, "解密失败") && !strings.Contains(errMsg, "无法解密") {
			t.Fatalf("panic 提示信息未包含解密失败说明: %s", errMsg)
		}

		// 最关键断言：数据库中的密文绝对没有被覆写！
		rawEncAfter, err := settingsRepo.Get(model.SettingKeyAuthKey)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(rawEncBefore, rawEncAfter) {
			t.Fatal("严重事故复现：authKey 密文已被新生成的随机 key 覆写，导致原凭据永久丢失！")
		}
	}()

	_ = NewServer(
		Config{ListenAddr: ":2026"},
		db,
		serverRepo,
		nodeRepo,
		settingsRepo,
		cryptoB,
		probeMgr,
	)
}

// TestServerRefusesToStartWhenAuthKeyReadFails 读库失败不得被当成「没有 authKey」。
//
// 修复前读错误被丢弃，rawKey 为空即走「全新部署」分支：生成新随机 authKey 并
// 写回库里——一次瞬时读失败就会覆盖掉真实的 authKey 密文，全部登录 Token 失效。
// 这里用已关闭的连接制造读失败（写同样会失败，所以只能断言拒绝启动本身）。
func TestServerRefusesToStartWhenAuthKeyReadFails(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("HOME", tempDir)

	db, err := store.InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	crypto, err := config.NewCryptoService("secret", tempDir)
	if err != nil {
		t.Fatal(err)
	}
	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)
	probeMgr := probe.NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)
	db.Close()

	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("读取 authKey 失败时 NewServer 必须拒绝启动，而不是当成全新部署生成新密钥")
		}
		if msg := fmt.Sprint(r); !strings.Contains(msg, "读取 authKey 失败") {
			t.Fatalf("应因读取 authKey 失败而拒绝启动，实际 panic: %s", msg)
		}
	}()

	_ = NewServer(Config{ListenAddr: ":2026"}, db, serverRepo, nodeRepo, settingsRepo, crypto, probeMgr)
}

func TestWSMetricsPingPong(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	token := srv.GenerateAuthToken("admin", time.Hour)
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/metrics?token=" + token
	hdr := http.Header{"Origin": {ts.URL}}

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err != nil {
		t.Fatalf("dial /ws/metrics failed: %v", err)
	}
	defer conn.Close()

	if err := conn.WriteMessage(websocket.TextMessage, []byte("ping")); err != nil {
		t.Fatalf("write ping failed: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	mt, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read pong failed: %v", err)
	}
	if mt != websocket.TextMessage || string(msg) != `{"type":"pong"}` {
		t.Fatalf("unexpected pong frame: type=%d payload=%q", mt, string(msg))
	}
}
