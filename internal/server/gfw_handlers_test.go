package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/probe"
)

func TestHandleServerGFWCheckAndStatus(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()

	srv := &model.Server{
		Name:         "US-GFW-Test",
		Host:         "198.51.100.10",
		SSHPort:      22,
		AuthType:     model.AuthTypePassword,
		SSHUser:      "root",
		NetworkType:  model.NetworkTypeDualStack,
		DetectedIPv4: "198.51.100.10",
		DetectedIPv6: "2001:db8::10",
		GFWStatusV4:  model.GFWStatusUnknown,
		GFWStatusV6:  model.GFWStatusUnknown,
		Status:       model.ServerStatusOnline,
	}
	if err := s.serverRepo.Create(srv); err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	// 1. Test POST /api/v1/servers/:id/gfw-status
	statusReq := map[string]any{
		"ipv4_status": model.GFWStatusBlocked,
		"ipv6_status": model.GFWStatusNormal,
		"reason":      "Browser probe timeout for v4, success for v6",
	}
	reqBody, _ := json.Marshal(statusReq)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/servers/"+srv.ID+"/gfw-status", bytes.NewReader(reqBody))
	w := httptest.NewRecorder()

	s.handleServerGFWStatus(w, req, srv.ID)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var statusResp struct {
		Success bool          `json:"success"`
		Server  *model.Server `json:"server"`
	}
	if err := json.NewDecoder(w.Body).Decode(&statusResp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if !statusResp.Success {
		t.Errorf("expected success to be true")
	}
	if statusResp.Server.GFWStatusV4 != model.GFWStatusBlocked {
		t.Errorf("expected GFWStatusV4 to be %v, got %v", model.GFWStatusBlocked, statusResp.Server.GFWStatusV4)
	}
	if statusResp.Server.GFWStatusV6 != model.GFWStatusNormal {
		t.Errorf("expected GFWStatusV6 to be %v, got %v", model.GFWStatusNormal, statusResp.Server.GFWStatusV6)
	}
	if statusResp.Server.GFWCheckedAt == nil {
		t.Errorf("expected GFWCheckedAt to be set")
	}

	// 2. Test POST /api/v1/servers/:id/gfw-check with custom probe URL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.URL.Query().Get("host")
		w.Header().Set("Content-Type", "application/json")
		if host == "198.51.100.10" {
			_ = json.NewEncoder(w).Encode(probe.DomesticProbeResponse{
				Open:   true,
				Status: "open",
			})
		} else {
			_ = json.NewEncoder(w).Encode(probe.DomesticProbeResponse{
				Open:   false,
				Status: "timeout",
			})
		}
	}))
	defer ts.Close()

	checkReq := map[string]any{
		"custom_probe_url": ts.URL,
	}
	checkBody, _ := json.Marshal(checkReq)
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/servers/"+srv.ID+"/gfw-check", bytes.NewReader(checkBody))
	w2 := httptest.NewRecorder()

	s.handleServerGFWCheck(w2, req2, srv.ID)

	if w2.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w2.Code, w2.Body.String())
	}

	var checkResp probe.GFWCheckResponse
	if err := json.NewDecoder(w2.Body).Decode(&checkResp); err != nil {
		t.Fatalf("failed to decode check response: %v", err)
	}
	if checkResp.ServerID != srv.ID {
		t.Errorf("expected server ID %s, got %s", srv.ID, checkResp.ServerID)
	}
	if checkResp.CheckedAt.IsZero() {
		t.Errorf("expected CheckedAt to be non-zero")
	}

	// 3. Test desensitized routes via handleServerByID: POST /api/v1/servers/:id/block-check & block-status
	reqBlockCheck := httptest.NewRequest(http.MethodPost, "/api/v1/servers/"+srv.ID+"/block-check", bytes.NewReader(checkBody))
	reqBlockCheck.Header.Set("CF-IPCountry", "hk")
	wBlockCheck := httptest.NewRecorder()
	s.handleServerByID(wBlockCheck, reqBlockCheck)
	if wBlockCheck.Code != http.StatusOK {
		t.Fatalf("expected status 200 for /block-check, got %d: %s", wBlockCheck.Code, wBlockCheck.Body.String())
	}
	var blockCheckResp probe.GFWCheckResponse
	if err := json.NewDecoder(wBlockCheck.Body).Decode(&blockCheckResp); err != nil {
		t.Fatalf("failed to decode /block-check response: %v", err)
	}
	if blockCheckResp.ClientCountry != "HK" {
		t.Errorf("expected ClientCountry HK, got %q", blockCheckResp.ClientCountry)
	}

	// Verify invalid country codes such as XX/T1 are ignored
	reqInvalidCountry := httptest.NewRequest(http.MethodPost, "/api/v1/servers/"+srv.ID+"/block-check", bytes.NewReader(checkBody))
	reqInvalidCountry.Header.Set("CF-IPCountry", "XX")
	wInvalidCountry := httptest.NewRecorder()
	s.handleServerByID(wInvalidCountry, reqInvalidCountry)
	var invalidCountryResp probe.GFWCheckResponse
	if err := json.NewDecoder(wInvalidCountry.Body).Decode(&invalidCountryResp); err != nil {
		t.Fatalf("failed to decode invalid country response: %v", err)
	}
	if invalidCountryResp.ClientCountry != "" {
		t.Errorf("expected empty ClientCountry for XX, got %q", invalidCountryResp.ClientCountry)
	}

	reqBlockStatus := httptest.NewRequest(http.MethodPost, "/api/v1/servers/"+srv.ID+"/block-status", bytes.NewReader(reqBody))
	wBlockStatus := httptest.NewRecorder()
	s.handleServerByID(wBlockStatus, reqBlockStatus)
	if wBlockStatus.Code != http.StatusOK {
		t.Fatalf("expected status 200 for /block-status, got %d: %s", wBlockStatus.Code, wBlockStatus.Body.String())
	}

	_ = time.Second
}
