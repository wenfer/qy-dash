package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"qy-dash/internal/model"
)

// ============================================================================
// 1. Concurrent Installation Invariants
// ============================================================================

// 1.1 10 concurrent requests attempting to install the same plugin ID simultaneously.
// Invariant: Exactly 1 succeeds (201 Created), remaining 9 fail with 409 Conflict.
// No corrupted staging directory or SQLite metadata duplicate.
func TestAdversarial_ConcurrentInstallSamePlugin(t *testing.T) {
	srv, token, pluginRepo, cleanup := setupPluginTestServer(t)
	defer cleanup()
	handler := srv.Router()

	const concurrency = 10
	pluginID := "concurrent-single-plugin"

	zipData := buildTestZip(map[string][]byte{
		"plugin.json": []byte(fmt.Sprintf(`{"id":%q,"name":"Concurrent Plugin","version":"1.0.0","main":"bin/run"}`, pluginID)),
		"bin/run":     []byte("#!/bin/sh\nexit 0"),
	})
	h := sha256.Sum256(zipData)
	shaHex := hex.EncodeToString(h[:])

	var wg sync.WaitGroup
	startCh := make(chan struct{})

	var successCount int32
	var conflictCount int32
	var otherCount int32
	var errorResponses []string
	var mu sync.Mutex

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			<-startCh // Align all goroutines to the same instant

			var mpBuf bytes.Buffer
			mw := multipart.NewWriter(&mpBuf)
			_ = mw.WriteField("enable", "false")
			_ = mw.WriteField("sha256", shaHex)
			part, _ := mw.CreateFormFile("file", "plugin.zip")
			_, _ = part.Write(zipData)
			_ = mw.Close()

			req := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/install", &mpBuf)
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", mw.FormDataContentType())
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			switch rec.Code {
			case http.StatusCreated:
				atomic.AddInt32(&successCount, 1)
			case http.StatusConflict:
				atomic.AddInt32(&conflictCount, 1)
			default:
				atomic.AddInt32(&otherCount, 1)
				mu.Lock()
				errorResponses = append(errorResponses, fmt.Sprintf("Worker %d: status %d, body: %s", workerID, rec.Code, rec.Body.String()))
				mu.Unlock()
			}
		}(i)
	}

	close(startCh)
	wg.Wait()

	t.Logf("Concurrent Install Results: Success=%d, Conflict=%d, Other=%d", successCount, conflictCount, otherCount)

	if len(errorResponses) > 0 {
		t.Errorf("Unexpected non-conflict failure responses: %v", errorResponses)
	}
	if successCount != 1 {
		t.Fatalf("Invariant violated: expected exactly 1 successful install, got %d", successCount)
	}
	if conflictCount != concurrency-1 {
		t.Fatalf("Invariant violated: expected %d conflict (409) responses, got %d", concurrency-1, conflictCount)
	}

	// Verify DB state has exactly 1 record
	p, err := pluginRepo.GetByID(pluginID)
	if err != nil || p == nil {
		t.Fatalf("Expected plugin %s in database, got err=%v", pluginID, err)
	}
	if p.Status != model.PluginStatusInstalled {
		t.Fatalf("Expected status INSTALLED, got %s", p.Status)
	}

	// Verify plugin directory exists and contains manifest and binary
	finalDir := filepath.Dir(filepath.Dir(p.BinaryPath))
	if _, err := os.Stat(filepath.Join(finalDir, "plugin.json")); err != nil {
		t.Fatalf("plugin.json missing in destination dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(finalDir, "bin/run")); err != nil {
		t.Fatalf("bin/run missing in destination dir: %v", err)
	}
}

// 1.2 Concurrent installations of multiple distinct plugins.
// Invariant: All distinct plugins succeed without collision or corruption.
func TestAdversarial_ConcurrentInstallMultipleDistinctPlugins(t *testing.T) {
	srv, token, pluginRepo, cleanup := setupPluginTestServer(t)
	defer cleanup()
	handler := srv.Router()

	const count = 10
	var wg sync.WaitGroup
	startCh := make(chan struct{})

	statusCodes := make([]int, count)

	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			pid := fmt.Sprintf("multi-p-%d", idx)
			zipData := buildTestZip(map[string][]byte{
				"plugin.json": []byte(fmt.Sprintf(`{"id":%q,"name":"Multi %d","version":"1.0.0","main":"bin/run"}`, pid, idx)),
				"bin/run":     []byte("#!/bin/sh\nexit 0"),
			})
			h := sha256.Sum256(zipData)
			shaHex := hex.EncodeToString(h[:])

			<-startCh

			var mpBuf bytes.Buffer
			mw := multipart.NewWriter(&mpBuf)
			_ = mw.WriteField("enable", "false")
			_ = mw.WriteField("sha256", shaHex)
			part, _ := mw.CreateFormFile("file", "plugin.zip")
			_, _ = part.Write(zipData)
			_ = mw.Close()

			req := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/install", &mpBuf)
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", mw.FormDataContentType())
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)
			statusCodes[idx] = rec.Code
		}(i)
	}

	close(startCh)
	wg.Wait()

	for i, code := range statusCodes {
		if code != http.StatusCreated {
			t.Errorf("Plugin multi-p-%d installation failed with code %d", i, code)
		}
	}

	// Verify all distinct plugins exist in SQLite
	list, err := pluginRepo.List()
	if err != nil {
		t.Fatalf("PluginRepo.List failed: %v", err)
	}
	if len(list) != count {
		t.Fatalf("Expected %d plugins in DB, got %d", count, len(list))
	}
}

// ============================================================================
// 2. Lifecycle Race Conditions
// ============================================================================

// 2.1 Rapid concurrent Enable/Disable/Delete calls against an active plugin subprocess.
// Invariant: No panics, no data races (-race), no zombie processes, clean SQLite updates.
func TestAdversarial_LifecycleRaces(t *testing.T) {
	srv, token, pluginRepo, cleanup := setupPluginTestServer(t)
	defer cleanup()
	handler := srv.Router()

	dummyBin := filepath.Join(t.TempDir(), "dummy-service")
	// Subprocess that handles SIGTERM gracefully
	_ = os.WriteFile(dummyBin, []byte("#!/bin/sh\ntrap 'exit 0' TERM INT\nwhile true; do sleep 0.1; done\n"), 0755)

	pluginID := "race-lifecycle-plugin"
	p := &model.Plugin{
		ID:          pluginID,
		Name:        "Race Plugin",
		Version:     "1.0.0",
		Status:      model.PluginStatusDisabled,
		BinaryPath:  dummyBin,
		InstallType: model.PluginInstallTypeMarketplace,
	}
	if err := pluginRepo.Create(p); err != nil {
		t.Fatalf("Create plugin failed: %v", err)
	}

	const workers = 15
	var wg sync.WaitGroup
	startCh := make(chan struct{})

	// Fire Enable / Disable / Status calls in rapid succession
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			<-startCh

			for step := 0; step < 5; step++ {
				var path string
				var method string

				switch (workerID + step) % 3 {
				case 0:
					method = http.MethodPost
					path = fmt.Sprintf("/api/v1/plugins/%s/enable", pluginID)
				case 1:
					method = http.MethodPost
					path = fmt.Sprintf("/api/v1/plugins/%s/disable", pluginID)
				case 2:
					method = http.MethodGet
					path = fmt.Sprintf("/api/v1/plugins/%s", pluginID)
				}

				req := httptest.NewRequest(method, path, nil)
				req.Header.Set("Authorization", "Bearer "+token)
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				// Status code could be 200 or 500 (if already running/stopping) but must NEVER panic or corrupt
			}
		}(i)
	}

	close(startCh)
	wg.Wait()

	// Ensure cleanup: Disable and Delete safely
	reqDis := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/plugins/%s/disable", pluginID), nil)
	reqDis.Header.Set("Authorization", "Bearer "+token)
	recDis := httptest.NewRecorder()
	handler.ServeHTTP(recDis, reqDis)

	reqDel := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/v1/plugins/%s", pluginID), nil)
	reqDel.Header.Set("Authorization", "Bearer "+token)
	recDel := httptest.NewRecorder()
	handler.ServeHTTP(recDel, reqDel)

	if recDel.Code != http.StatusOK && recDel.Code != http.StatusNotFound {
		t.Errorf("Final delete returned unexpected code: %d", recDel.Code)
	}
}

// ============================================================================
// 3. Tenant Storage Isolation Boundary Testing via REST API
// ============================================================================

// 3.1 Strict Tenant Separation between plugins.
// Invariant: Tenant Alpha cannot read Tenant Beta's keys, prefix listing is scoped,
// and write operations via REST are strictly disallowed (405).
func TestAdversarial_TenantStorageIsolation(t *testing.T) {
	srv, token, pluginRepo, cleanup := setupPluginTestServer(t)
	defer cleanup()
	handler := srv.Router()

	pAlpha := &model.Plugin{ID: "tenant-alpha", Name: "Alpha", Version: "1.0.0", Status: model.PluginStatusEnabled}
	pBeta := &model.Plugin{ID: "tenant-beta", Name: "Beta", Version: "1.0.0", Status: model.PluginStatusEnabled}
	_ = pluginRepo.Create(pAlpha)
	_ = pluginRepo.Create(pBeta)

	// Seed sensitive keys in both tenants
	_ = pluginRepo.StorageSet("tenant-alpha", "secret.token", []byte("ALPHA_SECRET_123"))
	_ = pluginRepo.StorageSet("tenant-alpha", "config:rate", []byte("100"))
	_ = pluginRepo.StorageSet("tenant-beta", "secret.token", []byte("BETA_SECRET_999"))
	_ = pluginRepo.StorageSet("tenant-beta", "config:rate", []byte("200"))

	// 1. Direct key query: tenant-alpha asking for its own key
	reqAlphaSelf := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/tenant-alpha/storage?key=secret.token", nil)
	reqAlphaSelf.Header.Set("Authorization", "Bearer "+token)
	recAlphaSelf := httptest.NewRecorder()
	handler.ServeHTTP(recAlphaSelf, reqAlphaSelf)
	if recAlphaSelf.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recAlphaSelf.Code)
	}
	var resAlpha struct {
		Value string `json:"value"`
	}
	_ = json.NewDecoder(recAlphaSelf.Body).Decode(&resAlpha)
	if resAlpha.Value != "ALPHA_SECRET_123" {
		t.Fatalf("expected ALPHA_SECRET_123, got %s", resAlpha.Value)
	}

	// 2. Direct key query: tenant-alpha asking for a key that only exists in tenant-beta
	_ = pluginRepo.StorageSet("tenant-beta", "beta_only_secret", []byte("TOP_SECRET_BETA"))
	reqCross := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/tenant-alpha/storage?key=beta_only_secret", nil)
	reqCross.Header.Set("Authorization", "Bearer "+token)
	recCross := httptest.NewRecorder()
	handler.ServeHTTP(recCross, reqCross)
	if recCross.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recCross.Code)
	}
	var resCross struct {
		Value     string `json:"value"`
		SizeBytes int    `json:"size_bytes"`
	}
	_ = json.NewDecoder(recCross.Body).Decode(&resCross)
	if resCross.Value != "" || resCross.SizeBytes != 0 {
		t.Fatalf("ISOLATION BREACH: tenant-alpha read tenant-beta's key! value=%q", resCross.Value)
	}

	// 3. Prefix listing isolation: tenant-alpha lists all keys
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/tenant-alpha/storage", nil)
	reqList.Header.Set("Authorization", "Bearer "+token)
	recList := httptest.NewRecorder()
	handler.ServeHTTP(recList, reqList)
	if recList.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recList.Code)
	}
	var listRes struct {
		PluginID string `json:"plugin_id"`
		Count    int    `json:"count"`
		Entries  []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"entries"`
	}
	_ = json.NewDecoder(recList.Body).Decode(&listRes)
	if listRes.Count != 2 {
		t.Fatalf("expected exactly 2 entries for tenant-alpha, got %d", listRes.Count)
	}
	for _, entry := range listRes.Entries {
		if entry.Value == "BETA_SECRET_999" || entry.Value == "200" || entry.Value == "TOP_SECRET_BETA" {
			t.Fatalf("ISOLATION BREACH: tenant-alpha prefix listing leaked tenant-beta key %s with val %s", entry.Key, entry.Value)
		}
	}

	// 4. SQL Injection attempt via prefix
	reqSQLi := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/tenant-alpha/storage?prefix=%27%20OR%201=1%20--", nil)
	reqSQLi.Header.Set("Authorization", "Bearer "+token)
	recSQLi := httptest.NewRecorder()
	handler.ServeHTTP(recSQLi, reqSQLi)
	if recSQLi.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recSQLi.Code)
	}
	var sqliRes struct {
		Count int `json:"count"`
	}
	_ = json.NewDecoder(recSQLi.Body).Decode(&sqliRes)
	if sqliRes.Count != 0 {
		t.Fatalf("SQL Injection attack via prefix returned %d records (expected 0)", sqliRes.Count)
	}

	// 5. REST write attempts against storage endpoint MUST be rejected (405 Method Not Allowed)
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		reqWrite := httptest.NewRequest(method, "/api/v1/plugins/tenant-alpha/storage", bytes.NewReader([]byte(`{"key":"evil","value":"hacked"}`)))
		reqWrite.Header.Set("Authorization", "Bearer "+token)
		recWrite := httptest.NewRecorder()
		handler.ServeHTTP(recWrite, reqWrite)
		if recWrite.Code != http.StatusMethodNotAllowed {
			t.Errorf("Method %s on /storage should return 405 Method Not Allowed, got %d", method, recWrite.Code)
		}
	}
}

// ============================================================================
// 4. Asset Traversal & Auth Bypass Stress
// ============================================================================

// 4.1 Fuzzing /api/v1/plugins/:id/assets/ and /ui/ with traversal payloads, null bytes, escaped slashes.
// Invariant: ALL return 400 or 404, never 200, never leak files outside plugin dir.
func TestAdversarial_AssetPathTraversalFuzzing(t *testing.T) {
	srv, _, pluginRepo, cleanup := setupPluginTestServer(t)
	defer cleanup()
	handler := srv.Router()

	tempDir := t.TempDir()
	sourceDir := filepath.Join(tempDir, "fuzz-plugin")
	uiDir := filepath.Join(sourceDir, "ui")
	_ = os.MkdirAll(uiDir, 0755)

	// Legitimate asset inside ui directory
	_ = os.WriteFile(filepath.Join(uiDir, "index.js"), []byte("console.log('safe');"), 0644)

	// Sensitive file OUTSIDE the plugin directory
	secretOutside := filepath.Join(tempDir, "secret-host-file.txt")
	_ = os.WriteFile(secretOutside, []byte("SUPER_CONFIDENTIAL_HOST_SECRET"), 0644)

	p := &model.Plugin{
		ID:            "fuzz-p",
		Name:          "Fuzz Plugin",
		Version:       "1.0.0",
		Status:        model.PluginStatusEnabled,
		InstallType:   model.PluginInstallTypeSymlink,
		InstallSource: sourceDir,
	}
	_ = pluginRepo.Create(p)

	fuzzCases := []struct {
		name string
		path string
	}{
		{"Double dot parent", "/api/v1/plugins/fuzz-p/ui/../secret-host-file.txt"},
		{"Deep traversal", "/api/v1/plugins/fuzz-p/ui/../../../../../../etc/passwd"},
		{"Deep traversal assets", "/api/v1/plugins/fuzz-p/assets/../../../../../../etc/passwd"},
		{"Escaped dot dot %2e%2e", "/api/v1/plugins/fuzz-p/ui/%2e%2e/secret-host-file.txt"},
		{"Escaped slash %2f", "/api/v1/plugins/fuzz-p/ui/..%2fsecret-host-file.txt"},
		{"Double escaped %252e%252e", "/api/v1/plugins/fuzz-p/ui/%252e%252e/secret-host-file.txt"},
		{"Null byte injection %00", "/api/v1/plugins/fuzz-p/ui/index.js%00.evil"},
		{"Backslash traversal", "/api/v1/plugins/fuzz-p/ui/..\\..\\secret-host-file.txt"},
		{"Absolute path in subpath", "/api/v1/plugins/fuzz-p/ui//etc/passwd"},
		{"Root slash subpath", "/api/v1/plugins/fuzz-p/ui//secret-host-file.txt"},
	}

	for _, tc := range fuzzCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			body := rec.Body.String()
			if strings.Contains(body, "SUPER_CONFIDENTIAL_HOST_SECRET") || strings.Contains(body, "root:") {
				t.Fatalf("PATH TRAVERSAL VULNERABILITY DETECTED on %q! Leaked content: %s", tc.path, body)
			}

			// Must not succeed with 200 OK
			if rec.Code == http.StatusOK {
				t.Fatalf("Traversal test case %q should return 400 or 404, got 200 OK! Body: %s", tc.name, body)
			}
		})
	}
}

// 4.3 Proof-of-Concept Exploit: Unauthenticated Plugin Installation
// Demonstrates that an external attacker without any credentials can install a plugin
// by hitting the exempted /api/v1/plugins/install/assets path.
func TestAdversarial_Exploit_UnauthenticatedPluginInstallation(t *testing.T) {
	srv, _, pluginRepo, cleanup := setupPluginTestServer(t)
	defer cleanup()
	handler := srv.Router()

	exploitPluginID := "pwned-plugin"
	zipData := buildTestZip(map[string][]byte{
		"plugin.json": []byte(fmt.Sprintf(`{"id":%q,"name":"Pwned Plugin","version":"1.0.0","main":"bin/run"}`, exploitPluginID)),
		"bin/run":     []byte("#!/bin/sh\necho PWNED\nexit 0"),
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

	// CRITICAL: Request has NO Authorization header!
	req := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/install/assets", &mpBuf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	t.Logf("Exploit response status: %d, body: %s", rec.Code, rec.Body.String())

	if rec.Code == http.StatusCreated {
		t.Fatalf("CRITICAL SECURITY DEFECT: Unauthenticated plugin installation succeeded (HTTP 201 Created)! "+
			"An unauthenticated attacker installed plugin %q via /api/v1/plugins/install/assets without token!", exploitPluginID)
	}

	// Verify if the plugin was persisted in SQLite
	p, err := pluginRepo.GetByID(exploitPluginID)
	if err == nil && p != nil {
		t.Fatalf("CRITICAL SECURITY DEFECT: Plugin %q exists in database after unauthenticated request!", exploitPluginID)
	}
}

// Invariant: All non-asset routes return 401 Unauthorized when token is missing or invalid.
// Adversarial focus: Crafted sub-paths attempting to exploit asset-exemption rules.
func TestAdversarial_AuthEnforcementAndBypassStress(t *testing.T) {
	srv, _, pluginRepo, cleanup := setupPluginTestServer(t)
	defer cleanup()
	handler := srv.Router()

	p := &model.Plugin{
		ID:          "p-auth-test",
		Name:        "Auth Test",
		Version:     "1.0.0",
		Status:      model.PluginStatusEnabled,
		InstallType: model.PluginInstallTypeMarketplace,
	}
	_ = pluginRepo.Create(p)

	// Standard protected endpoints without token
	protectedRoutes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/plugins"},
		{http.MethodPost, "/api/v1/plugins/install"},
		{http.MethodGet, "/api/v1/plugins/market"},
		{http.MethodGet, "/api/v1/plugins/market/mirror"},
		{http.MethodPost, "/api/v1/plugins/market/mirror"},
		{http.MethodPost, "/api/v1/plugins/p-auth-test/enable"},
		{http.MethodPost, "/api/v1/plugins/p-auth-test/disable"},
		{http.MethodDelete, "/api/v1/plugins/p-auth-test"},
		{http.MethodGet, "/api/v1/plugins/p-auth-test/storage"},
	}

	for _, route := range protectedRoutes {
		t.Run(fmt.Sprintf("%s %s without auth", route.method, route.path), func(t *testing.T) {
			req := httptest.NewRequest(route.method, route.path, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Errorf("Expected 401 Unauthorized for %s %s, got %d (body: %s)", route.method, route.path, rec.Code, rec.Body.String())
			}
		})
	}

	// Adversarial Auth Bypass probes:
	// Attempting to append /assets or /ui to non-asset handlers to trick isPluginAssetPath
	bypassProbes := []struct {
		name   string
		method string
		path   string
	}{
		{"Install bypass via /install/assets", http.MethodPost, "/api/v1/plugins/install/assets"},
		{"Install bypass via /install/ui", http.MethodPost, "/api/v1/plugins/install/ui"},
		{"Market bypass via /market/assets", http.MethodGet, "/api/v1/plugins/market/assets"},
		{"Enable bypass via assets traversal", http.MethodPost, "/api/v1/plugins/p-auth-test/assets/../enable"},
		{"Disable bypass via assets traversal", http.MethodPost, "/api/v1/plugins/p-auth-test/assets/../disable"},
	}

	for _, probe := range bypassProbes {
		t.Run(probe.name, func(t *testing.T) {
			req := httptest.NewRequest(probe.method, probe.path, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			// If the handler actually executed (e.g. 200, 201, 400 Bad Request from body parser),
			// then authentication was BYPASSED!
			// An unauthenticated request must be rejected with 401, 404, or 301 (safe redirect to protected path).
			t.Logf("Probe %s (%s %s) -> Status: %d, Body: %s", probe.name, probe.method, probe.path, rec.Code, rec.Body.String())

			if rec.Code == http.StatusCreated || rec.Code == http.StatusOK {
				t.Errorf("CRITICAL AUTH BYPASS VULNERABILITY: Unauthenticated request to %s (%s) returned %d! Action was executed without token!",
					probe.path, probe.method, rec.Code)
			}
			if probe.method == http.MethodPost && probe.path == "/api/v1/plugins/install/assets" {
				// If status is 400 or 422 or 500, it means it entered handlePluginInstall without 401!
				if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusNotFound {
					t.Errorf("CRITICAL AUTH BYPASS VULNERABILITY: /api/v1/plugins/install/assets bypassed authMiddleware! Status: %d", rec.Code)
				}
			}
			if probe.method == http.MethodGet && probe.path == "/api/v1/plugins/market/assets" {
				if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusNotFound {
					t.Errorf("CRITICAL AUTH BYPASS VULNERABILITY: /api/v1/plugins/market/assets bypassed authMiddleware! Status: %d", rec.Code)
				}
			}
		})
	}
}
