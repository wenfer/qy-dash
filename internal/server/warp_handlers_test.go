package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"qy-dash/internal/model"
)

func TestWARPConfigSaveOrderAndSecretPreservation(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()
	router := srv.Router()

	loginBody, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "admin123",
	})
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	var loginResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(loginRec.Body.Bytes(), &loginResp)

	authedReq := func(method, target string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, target, &buf)
		req.Header.Set("Authorization", "Bearer "+loginResp.Token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	targetSrv := &model.Server{
		ID:          "warp-srv-1",
		Name:        "JP-WARP",
		Host:        "203.0.113.10",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
	}
	if err := srv.serverRepo.Create(targetSrv); err != nil {
		t.Fatalf("create server: %v", err)
	}
	anyPassEnc, _ := srv.crypto.EncryptString("any-base-secret")
	if err := srv.nodeRepo.Create(&model.XrayNode{
		ID:                  "any-node-1",
		ServerID:            targetSrv.ID,
		Protocol:            model.ProtocolAnyTLS,
		Core:                model.ProxyCoreSingBox,
		Transport:           "tcp",
		ListenPort:          9443,
		ServerName:          "node.example.com",
		PrivateKeyEncrypted: []byte{},
		CredentialEncrypted: anyPassEnc,
		ShareLink:           "anytls://any-base-secret@203.0.113.10:9443?sni=node.example.com&insecure=1#JP-WARP",
	}); err != nil {
		t.Fatalf("create anytls node: %v", err)
	}

	// 1. Failing runner MUST NOT persist WARP config to DB
	srv.runnerProvider = func(ctx context.Context, s *model.Server) (func(string) (string, error), string, error) {
		return func(script string) (string, error) {
			return "sing-box check failed", fmt.Errorf("simulated check failure")
		}, "", nil
	}
	failRec := authedReq(http.MethodPut, "/api/v1/servers/"+targetSrv.ID+"/warp", model.ServerWARPConfig{
		Enabled:      true,
		Mode:         "wireguard",
		RouteMode:    "domains",
		Presets:      []string{"openai"},
		WGPrivateKey: "secret-wg-key-1",
		WGAddressV4:  "172.16.0.2/32",
	})
	if failRec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 when core sync fails, got %d %s", failRec.Code, failRec.Body.String())
	}
	storedAfterFail, _ := srv.serverRepo.GetWARPConfig(targetSrv.ID, srv.crypto)
	if storedAfterFail.Enabled {
		t.Fatalf("WARP config must NOT be persisted when core sync fails")
	}

	// 2. Working runner applies AnyTLS + WARP config first, then persists
	var deployedScript string
	srv.runnerProvider = func(ctx context.Context, s *model.Server) (func(string) (string, error), string, error) {
		return func(script string) (string, error) {
			deployedScript = script
			return "ok", nil
		}, "", nil
	}
	okRec := authedReq(http.MethodPut, "/api/v1/servers/"+targetSrv.ID+"/warp", model.ServerWARPConfig{
		Enabled:      true,
		Mode:         "wireguard",
		RouteMode:    "domains",
		Presets:      []string{"openai"},
		WGPrivateKey: "secret-wg-key-1",
		WGAddressV4:  "172.16.0.2/32",
	})
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on WARP apply, got %d %s", okRec.Code, okRec.Body.String())
	}
	if !strings.Contains(deployedScript, `"type": "anytls"`) || !strings.Contains(deployedScript, `"type": "wireguard"`) || !strings.Contains(deployedScript, `"openai.com"`) {
		t.Fatalf("expected sing-box config with anytls + wireguard warp, got: %s", deployedScript)
	}

	// 3. GET returns redacted private key with has_wg_private_key=true
	getRec := authedReq(http.MethodGet, "/api/v1/servers/"+targetSrv.ID+"/warp", nil)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET warp failed: %d", getRec.Code)
	}
	var getResp struct {
		Config model.ServerWARPConfig `json:"config"`
	}
	_ = json.Unmarshal(getRec.Body.Bytes(), &getResp)
	if getResp.Config.WGPrivateKey != "" || !getResp.Config.HasWGPrivateKey {
		t.Fatalf("expected redacted private key on GET, got %+v", getResp.Config)
	}

	// 4. Subsequent PUT omitting WGPrivateKey preserves existing secret
	updateRec := authedReq(http.MethodPut, "/api/v1/servers/"+targetSrv.ID+"/warp", model.ServerWARPConfig{
		Enabled:     true,
		Mode:        "wireguard",
		RouteMode:   "global",
		WGAddressV4: "172.16.0.2/32",
	})
	if updateRec.Code != http.StatusOK {
		t.Fatalf("second PUT warp failed: %d %s", updateRec.Code, updateRec.Body.String())
	}
	if !strings.Contains(deployedScript, `"secret-wg-key-1"`) || !strings.Contains(deployedScript, `"final": "warp-out"`) {
		t.Fatalf("expected preserved WGPrivateKey and global route, got: %s", deployedScript)
	}
}
