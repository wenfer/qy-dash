package server

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/plugin"
	"qy-dash/internal/plugin/installer"
	"qy-dash/internal/plugin/market"
	"qy-dash/internal/store"

	_ "modernc.org/sqlite"
)

func setupPluginTestServer(t *testing.T) (*Server, string, *store.PluginRepository, func()) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test.db")
	db, err := store.InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}

	crypto, err := config.NewCryptoService("test-secret-key-32-bytes-long!", tempDir)
	if err != nil {
		t.Fatalf("CryptoService: %v", err)
	}

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)
	pluginRepo := store.NewPluginRepository(db)

	cfg := Config{
		WebUser: "admin",
		WebPass: "admin123",
	}

	srv := NewServer(cfg, db, serverRepo, nodeRepo, settingsRepo, crypto, nil)

	// Ensure plugin components are bound
	srv.pluginRepo = pluginRepo
	engineCfg := plugin.EngineConfig{
		PluginRepo: pluginRepo,
		ServerRepo: serverRepo,
	}
	pe, err := plugin.NewPluginEngine(engineCfg)
	if err == nil {
		srv.pluginEngine = pe
	}

	pluginsDir := filepath.Join(tempDir, "plugins")
	_ = os.MkdirAll(pluginsDir, 0755)

	mirrorMgr := market.NewMirrorManager(market.MirrorConfig{
		Prefix:  market.DefaultMirrorURL,
		Enabled: false,
	}, settingsRepo)
	srv.mirrorManager = mirrorMgr

	catClient := market.NewCatalogClient(market.CatalogConfig{
		HostVersion: "1.0.0",
	}, mirrorMgr, nil)
	srv.pluginMarket = catClient

	releaseFetcher := market.NewReleaseFetcher(market.FetcherConfig{}, mirrorMgr, nil)

	inst, err := installer.NewPluginInstaller(installer.Config{
		PluginsDir:    pluginsDir,
		PluginRepo:    pluginRepo,
		MarketService: &MarketServiceAdapter{Catalog: catClient, Fetcher: releaseFetcher},
		MirrorService: mirrorMgr,
	})
	if err == nil {
		srv.pluginInstaller = inst
	}

	token := srv.GenerateAuthToken("admin", 1*time.Hour)

	cleanup := func() {
		db.Close()
	}

	return srv, token, pluginRepo, cleanup
}

func buildTestZip(files map[string][]byte) []byte {
	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)
	for name, content := range files {
		f, _ := zw.Create(name)
		_, _ = f.Write(content)
	}
	_ = zw.Close()
	return buf.Bytes()
}

func TestPluginHandlers_ListAndAuth(t *testing.T) {
	srv, token, pluginRepo, cleanup := setupPluginTestServer(t)
	defer cleanup()

	// 1. Seed two plugins
	p1 := &model.Plugin{
		ID:          "p1",
		Name:        "Plugin One",
		Version:     "1.0.0",
		Status:      model.PluginStatusEnabled,
		InstallType: model.PluginInstallTypeMarketplace,
	}
	p2 := &model.Plugin{
		ID:          "p2",
		Name:        "Plugin Two",
		Version:     "1.1.0",
		Status:      model.PluginStatusDisabled,
		InstallType: model.PluginInstallTypeZip,
	}
	_ = pluginRepo.Create(p1)
	_ = pluginRepo.Create(p2)

	handler := srv.Router()

	// Request without auth token: MUST return 401
	reqUnauth := httptest.NewRequest(http.MethodGet, "/api/v1/plugins", nil)
	recUnauth := httptest.NewRecorder()
	handler.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /api/v1/plugins, got %d", recUnauth.Code)
	}

	// Request with auth token: MUST return 200 and list both
	reqAuth := httptest.NewRequest(http.MethodGet, "/api/v1/plugins", nil)
	reqAuth.Header.Set("Authorization", "Bearer "+token)
	recAuth := httptest.NewRecorder()
	handler.ServeHTTP(recAuth, reqAuth)
	if recAuth.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recAuth.Code)
	}

	var list []map[string]any
	_ = json.NewDecoder(recAuth.Body).Decode(&list)
	if len(list) != 2 {
		t.Fatalf("expected 2 plugins, got %d", len(list))
	}

	// Filter by status=enabled
	reqFiltered := httptest.NewRequest(http.MethodGet, "/api/v1/plugins?status=enabled", nil)
	reqFiltered.Header.Set("Authorization", "Bearer "+token)
	recFiltered := httptest.NewRecorder()
	handler.ServeHTTP(recFiltered, reqFiltered)
	if recFiltered.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recFiltered.Code)
	}
	var filteredList []map[string]any
	_ = json.NewDecoder(recFiltered.Body).Decode(&filteredList)
	if len(filteredList) != 1 || filteredList[0]["id"] != "p1" {
		t.Fatalf("expected only p1 in filtered list, got: %+v", filteredList)
	}
}

func TestPluginHandlers_InstallSymlinkAndMultipart(t *testing.T) {
	srv, token, _, cleanup := setupPluginTestServer(t)
	defer cleanup()
	handler := srv.Router()

	// 1. Install via Dev Symlink
	devDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(devDir, "bin"), 0755)
	_ = os.WriteFile(filepath.Join(devDir, "plugin.json"), []byte(`{"id":"dev-plugin","name":"Dev","version":"0.1.0","main":"bin/run"}`), 0644)
	_ = os.WriteFile(filepath.Join(devDir, "bin/run"), []byte("#!/bin/sh\ntrap 'exit 0' TERM INT\nwhile true; do sleep 0.1; done\n"), 0755)

	installBody, _ := json.Marshal(map[string]any{
		"source_type": "symlink",
		"source_path": devDir,
		"enable":      false,
	})
	reqSym := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/install", bytes.NewReader(installBody))
	reqSym.Header.Set("Authorization", "Bearer "+token)
	reqSym.Header.Set("Content-Type", "application/json")
	recSym := httptest.NewRecorder()
	handler.ServeHTTP(recSym, reqSym)

	if recSym.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created for symlink install, got %d (body: %s)", recSym.Code, recSym.Body.String())
	}

	// 2. Install via Multipart ZIP upload
	zipData := buildTestZip(map[string][]byte{
		"plugin.json": []byte(`{"id":"zip-plugin","name":"Zip Upload","version":"1.0.0","main":"bin/run"}`),
		"bin/run":     []byte("#!/bin/sh\ntrap 'exit 0' TERM INT\nwhile true; do sleep 0.1; done\n"),
	})
	h := sha256.Sum256(zipData)
	shaHex := hex.EncodeToString(h[:])

	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("enable", "false")
	_ = mw.WriteField("sha256", shaHex)
	part, _ := mw.CreateFormFile("file", "plugin.zip")
	_, _ = part.Write(zipData)
	_ = mw.Close()

	reqUpload := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/install", &mpBuf)
	reqUpload.Header.Set("Authorization", "Bearer "+token)
	reqUpload.Header.Set("Content-Type", mw.FormDataContentType())
	recUpload := httptest.NewRecorder()
	handler.ServeHTTP(recUpload, reqUpload)

	if recUpload.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created for zip upload install, got %d (body: %s)", recUpload.Code, recUpload.Body.String())
	}
}

func TestPluginHandlers_EnableDisableDelete(t *testing.T) {
	srv, token, pluginRepo, cleanup := setupPluginTestServer(t)
	defer cleanup()
	handler := srv.Router()

	dummyBin := filepath.Join(t.TempDir(), "dummy-bin")
	_ = os.WriteFile(dummyBin, []byte("#!/bin/sh\ntrap 'exit 0' TERM INT\nwhile true; do sleep 0.1; done\n"), 0755)

	p := &model.Plugin{
		ID:          "p-toggle",
		Name:        "Toggle Plugin",
		Version:     "1.0.0",
		Status:      model.PluginStatusDisabled,
		BinaryPath:  dummyBin,
		InstallType: model.PluginInstallTypeMarketplace,
	}
	_ = pluginRepo.Create(p)

	// 1. Enable
	reqEn := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/p-toggle/enable", nil)
	reqEn.Header.Set("Authorization", "Bearer "+token)
	recEn := httptest.NewRecorder()
	handler.ServeHTTP(recEn, reqEn)

	if recEn.Code != http.StatusOK {
		t.Fatalf("expected 200 for enable, got %d (body: %s)", recEn.Code, recEn.Body.String())
	}

	updated, _ := pluginRepo.GetByID("p-toggle")
	if updated.Status != model.PluginStatusEnabled {
		t.Fatalf("expected status ENABLED, got %s", updated.Status)
	}

	// 2. Disable
	reqDis := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/p-toggle/disable", nil)
	reqDis.Header.Set("Authorization", "Bearer "+token)
	recDis := httptest.NewRecorder()
	handler.ServeHTTP(recDis, reqDis)

	if recDis.Code != http.StatusOK {
		t.Fatalf("expected 200 for disable, got %d (body: %s)", recDis.Code, recDis.Body.String())
	}

	updated, _ = pluginRepo.GetByID("p-toggle")
	if updated.Status != model.PluginStatusDisabled {
		t.Fatalf("expected status DISABLED, got %s", updated.Status)
	}

	// 3. Delete
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/plugins/p-toggle", nil)
	reqDel.Header.Set("Authorization", "Bearer "+token)
	recDel := httptest.NewRecorder()
	handler.ServeHTTP(recDel, reqDel)

	if recDel.Code != http.StatusOK {
		t.Fatalf("expected 200 for delete, got %d (body: %s)", recDel.Code, recDel.Body.String())
	}

	deleted, _ := pluginRepo.GetByID("p-toggle")
	if deleted != nil {
		t.Fatalf("expected plugin deleted from database")
	}
}

func TestPluginHandlers_MarketplaceAndMirror(t *testing.T) {
	srv, token, _, cleanup := setupPluginTestServer(t)
	defer cleanup()
	handler := srv.Router()

	// 1. GET mirror
	reqGetMirror := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/market/mirror", nil)
	reqGetMirror.Header.Set("Authorization", "Bearer "+token)
	recGetMirror := httptest.NewRecorder()
	handler.ServeHTTP(recGetMirror, reqGetMirror)

	if recGetMirror.Code != http.StatusOK {
		t.Fatalf("expected 200 for get mirror, got %d", recGetMirror.Code)
	}

	// 2. POST mirror
	updateMirrorBody, _ := json.Marshal(map[string]any{
		"mirror_url": "https://custom.ghproxy.com",
		"enabled":    true,
	})
	reqPostMirror := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/market/mirror", bytes.NewReader(updateMirrorBody))
	reqPostMirror.Header.Set("Authorization", "Bearer "+token)
	reqPostMirror.Header.Set("Content-Type", "application/json")
	recPostMirror := httptest.NewRecorder()
	handler.ServeHTTP(recPostMirror, reqPostMirror)

	if recPostMirror.Code != http.StatusOK {
		t.Fatalf("expected 200 for post mirror, got %d", recPostMirror.Code)
	}

	if srv.mirrorManager.GetPrefix() != "https://custom.ghproxy.com" {
		t.Fatalf("expected mirror prefix updated, got %s", srv.mirrorManager.GetPrefix())
	}
}

func TestPluginHandlers_StorageEndpoint(t *testing.T) {
	srv, token, pluginRepo, cleanup := setupPluginTestServer(t)
	defer cleanup()
	handler := srv.Router()

	p := &model.Plugin{
		ID:          "p-store",
		Name:        "Store Plugin",
		Version:     "1.0.0",
		Status:      model.PluginStatusEnabled,
		InstallType: model.PluginInstallTypeMarketplace,
	}
	_ = pluginRepo.Create(p)
	_ = pluginRepo.StorageSet("p-store", "config:theme", []byte("dark"))
	_ = pluginRepo.StorageSet("p-store", "config:rate", []byte("100"))

	// 1. List storage entries
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/p-store/storage", nil)
	reqList.Header.Set("Authorization", "Bearer "+token)
	recList := httptest.NewRecorder()
	handler.ServeHTTP(recList, reqList)

	if recList.Code != http.StatusOK {
		t.Fatalf("expected 200 for storage list, got %d", recList.Code)
	}
	var resList struct {
		Count   int              `json:"count"`
		Entries []map[string]any `json:"entries"`
	}
	_ = json.NewDecoder(recList.Body).Decode(&resList)
	if resList.Count != 2 {
		t.Fatalf("expected 2 storage entries, got %d", resList.Count)
	}

	// 2. Query single key
	reqKey := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/p-store/storage?key=config:theme", nil)
	reqKey.Header.Set("Authorization", "Bearer "+token)
	recKey := httptest.NewRecorder()
	handler.ServeHTTP(recKey, reqKey)

	if recKey.Code != http.StatusOK {
		t.Fatalf("expected 200 for single key storage, got %d", recKey.Code)
	}
	var resKey struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	_ = json.NewDecoder(recKey.Body).Decode(&resKey)
	if resKey.Key != "config:theme" || resKey.Value != "dark" {
		t.Fatalf("unexpected storage key response: %+v", resKey)
	}
}

func TestPluginHandlers_AssetServingAndAuthBypass(t *testing.T) {
	srv, _, pluginRepo, cleanup := setupPluginTestServer(t)
	defer cleanup()
	handler := srv.Router()

	tempDir := t.TempDir()
	sourceDir := filepath.Join(tempDir, "asset-plugin")
	uiDir := filepath.Join(sourceDir, "ui")
	_ = os.MkdirAll(uiDir, 0755)

	jsContent := "export default { name: 'demo-ui' };"
	_ = os.WriteFile(filepath.Join(uiDir, "index.js"), []byte(jsContent), 0644)

	p := &model.Plugin{
		ID:            "asset-p",
		Name:          "Asset Plugin",
		Version:       "1.0.0",
		Status:        model.PluginStatusDisabled, // Start disabled
		InstallType:   model.PluginInstallTypeSymlink,
		InstallSource: sourceDir,
	}
	_ = pluginRepo.Create(p)

	// Case 1: When plugin is DISABLED, asset request MUST return 404 Not Found
	reqDisabled := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/asset-p/ui/index.js", nil)
	recDisabled := httptest.NewRecorder()
	handler.ServeHTTP(recDisabled, reqDisabled)
	if recDisabled.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for disabled plugin asset, got %d", recDisabled.Code)
	}

	// Case 2: Enable the plugin
	_ = pluginRepo.UpdateStatus("asset-p", model.PluginStatusEnabled, "")

	// Asset request WITHOUT Authorization header MUST succeed with 200 OK
	reqEnabled := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/asset-p/ui/index.js", nil)
	recEnabled := httptest.NewRecorder()
	handler.ServeHTTP(recEnabled, reqEnabled)
	if recEnabled.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for enabled plugin asset without auth, got %d (body: %s)", recEnabled.Code, recEnabled.Body.String())
	}

	// Verify Content-Type is text/javascript
	ct := recEnabled.Header().Get("Content-Type")
	if !strings.Contains(ct, "text/javascript") {
		t.Fatalf("expected text/javascript Content-Type, got %s", ct)
	}

	bodyStr := recEnabled.Body.String()
	if !strings.Contains(bodyStr, "demo-ui") {
		t.Fatalf("unexpected asset body: %s", bodyStr)
	}

	// Case 3: Path Traversal attempt MUST be rejected
	reqTraversal := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/asset-p/ui/../escape.txt", nil)
	recTraversal := httptest.NewRecorder()
	handler.ServeHTTP(recTraversal, reqTraversal)
	if recTraversal.Code == http.StatusOK {
		t.Fatalf("traversal request should not succeed with 200 OK")
	}
}
