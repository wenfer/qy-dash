package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/probe"
	"qy-dash/internal/store"
)

func setupFeatureTestServer(t *testing.T) (*Server, func()) {
	t.Helper()
	db, err := store.InitDB(":memory:")
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	crypto, err := config.NewCryptoService("test-secret-key-32-bytes-long!!", t.TempDir())
	if err != nil {
		t.Fatalf("NewCryptoService failed: %v", err)
	}
	srvRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)
	probeMgr := probe.NewManager(srvRepo, nodeRepo, crypto, 3*time.Second)

	srv := NewServer(Config{
		WebUser: "admin",
		WebPass: "StrongPass!123",
	}, db, srvRepo, nodeRepo, settingsRepo, crypto, probeMgr)

	return srv, func() { _ = db.Close() }
}

func TestPublicStatusSanitizationAndAccess(t *testing.T) {
	srv, cleanup := setupFeatureTestServer(t)
	defer cleanup()

	// Seed a visible server and a hidden server
	pubSrv := &model.Server{
		ID:            "srv-pub",
		Name:          "Public-JP",
		Host:          "198.51.100.10",
		DetectedIPv4:  "198.51.100.10",
		Provider:      "SecretHost",
		ProviderURL:   "https://billing.secret",
		BillingPrice:  99.9,
		NetworkType:   model.NetworkTypeIPv4Only,
		PublicVisible: true,
		Status:        model.ServerStatusOnline,
	}
	privSrv := &model.Server{
		ID:            "srv-priv",
		Name:          "Private-US",
		Host:          "198.51.100.20",
		NetworkType:   model.NetworkTypeIPv4Only,
		PublicVisible: false,
		Status:        model.ServerStatusOnline,
	}
	if err := srv.serverRepo.Create(pubSrv); err != nil {
		t.Fatalf("Create pubSrv: %v", err)
	}
	if err := srv.serverRepo.Create(privSrv); err != nil {
		t.Fatalf("Create privSrv: %v", err)
	}

	router := srv.Router()

	// 1. Disabled by default -> returns enabled=false and zero servers
	req := httptest.NewRequest(http.MethodGet, "/api/v1/public/status", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var disabledResp map[string]any
	_ = json.NewDecoder(rec.Body).Decode(&disabledResp)
	if disabledResp["enabled"] != false {
		t.Fatalf("expected public status disabled initially, got %v", disabledResp)
	}

	// 2. Enable public status
	_ = srv.settingsRepo.SavePublicStatusConfig(&model.PublicStatusConfig{
		Enabled:            true,
		SiteTitle:          "My Status",
		ShowOfflineServers: true,
		ShowPingCharts:     true,
	}, srv.crypto)

	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/public/status", nil)
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec2.Code)
	}
	var enabledResp struct {
		Enabled bool                     `json:"enabled"`
		Servers []*model.ServerWithStats `json:"servers"`
	}
	if err := json.NewDecoder(rec2.Body).Decode(&enabledResp); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if !enabledResp.Enabled || len(enabledResp.Servers) != 1 {
		t.Fatalf("expected 1 visible server, got enabled=%v count=%d", enabledResp.Enabled, len(enabledResp.Servers))
	}
	got := enabledResp.Servers[0].Server
	if got.ID != "srv-pub" {
		t.Fatalf("unexpected server ID %s", got.ID)
	}
	if got.Host != "" || got.DetectedIPv4 != "" || got.ProviderURL != "" || got.BillingPrice != 0 {
		t.Fatalf("sensitive fields leaked in public status: %+v", got)
	}

	// 3. Hidden server metrics blocked
	reqPriv := httptest.NewRequest(http.MethodGet, "/api/v1/public/servers/srv-priv/metrics", nil)
	recPriv := httptest.NewRecorder()
	router.ServeHTTP(recPriv, reqPriv)
	if recPriv.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for hidden server metrics, got %d", recPriv.Code)
	}
}

func TestTOTP2FALoginFlow(t *testing.T) {
	srv, cleanup := setupFeatureTestServer(t)
	defer cleanup()

	secret, err := generateTOTPSecret()
	if err != nil {
		t.Fatalf("generateTOTPSecret: %v", err)
	}
	_, hashedCodes, err := generateRecoveryCodes(4)
	if err != nil {
		t.Fatalf("generateRecoveryCodes: %v", err)
	}
	if err := srv.settingsRepo.SaveTOTPConfig(&model.TOTPConfig{
		Enabled:       true,
		Secret:        secret,
		RecoveryCodes: hashedCodes,
	}, srv.crypto); err != nil {
		t.Fatalf("SaveTOTPConfig: %v", err)
	}

	router := srv.Router()

	// Step 1: password login without TOTP returns requires_2fa + temp_token
	body, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "StrongPass!123",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var step1 struct {
		Requires2FA bool   `json:"requires_2fa"`
		TempToken   string `json:"temp_token"`
	}
	_ = json.NewDecoder(rec.Body).Decode(&step1)
	if !step1.Requires2FA || step1.TempToken == "" {
		t.Fatalf("expected requires_2fa=true and temp_token, got %+v", step1)
	}

	// Temp token must NOT grant access to protected endpoints
	reqProtected := httptest.NewRequest(http.MethodGet, "/api/v1/servers", nil)
	reqProtected.Header.Set("Authorization", "Bearer "+step1.TempToken)
	recProtected := httptest.NewRecorder()
	router.ServeHTTP(recProtected, reqProtected)
	if recProtected.Code != http.StatusUnauthorized {
		t.Fatalf("temp token must be rejected by authMiddleware, got %d", recProtected.Code)
	}

	// Step 2: verify TOTP code -> returns full auth token
	code, err := computeTOTPCode(secret, time.Now().Unix()/totpPeriodSeconds)
	if err != nil {
		t.Fatalf("computeTOTPCode: %v", err)
	}
	body2, _ := json.Marshal(map[string]string{
		"temp_token": step1.TempToken,
		"code":       code,
	})
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/auth/2fa/verify", bytes.NewReader(body2))
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on 2FA verify, got %d: %s", rec2.Code, rec2.Body.String())
	}
	var step2 struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(rec2.Body).Decode(&step2)
	if step2.Token == "" {
		t.Fatalf("expected full JWT/HMAC token after 2FA verify")
	}

	// Full token grants access
	reqOK := httptest.NewRequest(http.MethodGet, "/api/v1/servers", nil)
	reqOK.Header.Set("Authorization", "Bearer "+step2.Token)
	recOK := httptest.NewRecorder()
	router.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 with verified token, got %d", recOK.Code)
	}
}

func TestOIDCStateSigning(t *testing.T) {
	srv, cleanup := setupFeatureTestServer(t)
	defer cleanup()

	verifier, _ := generatePKCEPair()
	state := srv.createOIDCStateWithCookie(verifier, "")
	got, ok := srv.consumeOIDCStateWithCookie(state, "")
	if !ok || got != verifier {
		t.Fatalf("consumeOIDCStateWithCookie failed: ok=%v got=%s want=%s", ok, got, verifier)
	}
	if _, ok := srv.consumeOIDCStateWithCookie(state+"tamper", ""); ok {
		t.Fatalf("tampered state should fail verification")
	}
}
