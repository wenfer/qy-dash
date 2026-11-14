package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"qy-dash/internal/plugin/market"
)

func TestPluginMarketRepositories_APIs(t *testing.T) {
	srv, _, _, cleanup := setupPluginTestServer(t)
	defer cleanup()

	// 1. GET /api/v1/plugins/market/repositories -> returns official repo
	req := httptest.NewRequest(http.MethodGet, "/api/v1/plugins/market/repositories", nil)
	w := httptest.NewRecorder()
	srv.handlePluginMarketRepositoriesRoute(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET repositories expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp struct {
		Repositories []market.PluginRepository `json:"repositories"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Unmarshal response failed: %v", err)
	}
	if len(resp.Repositories) != 1 || resp.Repositories[0].ID != "official" || !resp.Repositories[0].IsDefault {
		t.Fatalf("Expected default official repository, got: %+v", resp.Repositories)
	}

	// Mock third-party catalog server
	mockCat := market.MarketCatalog{
		Version:   1,
		UpdatedAt: time.Now().Format(time.RFC3339),
		Plugins: []market.MarketPlugin{
			{
				ID:          "third-party-widget",
				Name:        "Third Party Widget",
				Version:     "1.0.0",
				Description: "External plugin",
			},
		},
	}
	mockServer := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(rw).Encode(mockCat)
	}))
	defer mockServer.Close()

	// 2. POST /api/v1/plugins/market/repositories/test -> tests connectivity
	testPayload, _ := json.Marshal(map[string]string{
		"url": mockServer.URL + "/index.json",
	})
	testReq := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/market/repositories/test", bytes.NewReader(testPayload))
	testReq.Header.Set("Content-Type", "application/json")
	wTest := httptest.NewRecorder()
	srv.handlePluginMarketRepositoriesRoute(wTest, testReq)

	if wTest.Code != http.StatusOK {
		t.Fatalf("Test endpoint expected 200, got %d: %s", wTest.Code, wTest.Body.String())
	}
	var testResp struct {
		Success     bool `json:"success"`
		PluginCount int  `json:"plugin_count"`
	}
	_ = json.Unmarshal(wTest.Body.Bytes(), &testResp)
	if !testResp.Success || testResp.PluginCount != 1 {
		t.Fatalf("Test endpoint returned unexpected: %+v, raw body: %s", testResp, wTest.Body.String())
	}

	// 3. POST /api/v1/plugins/market/repositories -> add new repo
	addPayload, _ := json.Marshal(map[string]any{
		"name":       "社区精品插件源",
		"url":        mockServer.URL + "/index.json",
		"enabled":    true,
		"test_first": true,
	})
	addReq := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/market/repositories", bytes.NewReader(addPayload))
	addReq.Header.Set("Content-Type", "application/json")
	wAdd := httptest.NewRecorder()
	srv.handlePluginMarketRepositoriesRoute(wAdd, addReq)

	if wAdd.Code != http.StatusCreated {
		t.Fatalf("Add repository expected 201, got %d: %s", wAdd.Code, wAdd.Body.String())
	}
	var addResp struct {
		Repository market.PluginRepository `json:"repository"`
	}
	_ = json.Unmarshal(wAdd.Body.Bytes(), &addResp)
	customID := addResp.Repository.ID
	if customID == "" || customID == "official" {
		t.Fatalf("Unexpected custom repo ID: %s", customID)
	}

	// 4. POST /api/v1/plugins/market/repositories/:id/toggle -> disable repo
	togglePayload, _ := json.Marshal(map[string]bool{"enabled": false})
	toggleReq := httptest.NewRequest(http.MethodPost, "/api/v1/plugins/market/repositories/"+customID+"/toggle", bytes.NewReader(togglePayload))
	wToggle := httptest.NewRecorder()
	srv.handlePluginMarketRepositories(wToggle, toggleReq, []string{customID, "toggle"})

	if wToggle.Code != http.StatusOK {
		t.Fatalf("Toggle expected 200, got %d: %s", wToggle.Code, wToggle.Body.String())
	}

	// 5. DELETE official -> should fail
	delOfficialReq := httptest.NewRequest(http.MethodDelete, "/api/v1/plugins/market/repositories/official", nil)
	wDelOfficial := httptest.NewRecorder()
	srv.handlePluginMarketRepositories(wDelOfficial, delOfficialReq, []string{"official"})

	if wDelOfficial.Code != http.StatusBadRequest {
		t.Fatalf("Expected 400 when deleting official repo, got %d", wDelOfficial.Code)
	}

	// 6. DELETE custom -> should succeed
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/plugins/market/repositories/"+customID, nil)
	wDel := httptest.NewRecorder()
	srv.handlePluginMarketRepositories(wDel, delReq, []string{customID})

	if wDel.Code != http.StatusOK {
		t.Fatalf("Delete custom expected 200, got %d", wDel.Code)
	}
}
