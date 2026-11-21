package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"qy-dash/internal/model"
)

func setupTestServerForTerminalShare(t *testing.T) (*Server, *model.Server) {
	s, cleanup := setupTestServer(t)
	t.Cleanup(cleanup)

	srvRecord := &model.Server{
		ID:        "test-srv-share-1",
		Name:      "DE-TEST-NODE",
		Host:      "de-test.example.com",
		SSHPort:   22,
		Status:    model.ServerStatusOnline,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := s.serverRepo.Create(srvRecord); err != nil {
		t.Fatalf("failed to create test server: %v", err)
	}

	return s, srvRecord
}

func TestTerminalShare_Lifecycle(t *testing.T) {
	s, srv := setupTestServerForTerminalShare(t)

	// 1. Create a share session
	sess, err := s.CreateTerminalShare(srv.ID, 30, "admin")
	if err != nil {
		t.Fatalf("CreateTerminalShare failed: %v", err)
	}

	if sess.Token == "" || len(sess.Token) != 64 {
		t.Errorf("expected 64-char hex token, got %s", sess.Token)
	}
	if sess.ServerID != srv.ID {
		t.Errorf("expected server ID %s, got %s", srv.ID, sess.ServerID)
	}
	if sess.ServerName != srv.Name {
		t.Errorf("expected server name %s, got %s", srv.Name, sess.ServerName)
	}

	// 2. Get active share session
	gotSess, ok := s.GetTerminalShare(sess.Token)
	if !ok || gotSess == nil {
		t.Fatalf("expected to get active session, got ok=%v", ok)
	}
	if gotSess.Token != sess.Token {
		t.Errorf("token mismatch: %s vs %s", gotSess.Token, sess.Token)
	}

	// 3. List shares
	list := s.ListTerminalShares(srv.ID)
	if len(list) != 1 {
		t.Fatalf("expected 1 share in list, got %d", len(list))
	}
	if list[0].Token != sess.Token {
		t.Errorf("expected token %s, got %s", sess.Token, list[0].Token)
	}

	// 4. Test expiration cleanup
	sess.ExpiresAt = time.Now().Add(-1 * time.Minute)
	_, okExpired := s.GetTerminalShare(sess.Token)
	if okExpired {
		t.Errorf("expected expired session to be invalid")
	}

	listAfterExpire := s.ListTerminalShares(srv.ID)
	if len(listAfterExpire) != 0 {
		t.Errorf("expected 0 shares after expiration, got %d", len(listAfterExpire))
	}

	// 5. Create another share and test manual revocation
	sess2, err := s.CreateTerminalShare(srv.ID, 15, "admin")
	if err != nil {
		t.Fatalf("failed to create second share: %v", err)
	}
	if revoked := s.RevokeTerminalShare(sess2.Token); !revoked {
		t.Errorf("expected RevokeTerminalShare to return true")
	}
	if _, ok := s.GetTerminalShare(sess2.Token); ok {
		t.Errorf("expected revoked token to not be found")
	}
}

func TestTerminalShare_AdminHandlers(t *testing.T) {
	s, srv := setupTestServerForTerminalShare(t)

	// POST /api/v1/servers/:id/terminal-share (Create)
	createBody, _ := json.Marshal(CreateTerminalShareRequest{DurationMinutes: 120})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/servers/"+srv.ID+"/terminal-share", bytes.NewReader(createBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.handleServerTerminalShare(w, req, srv.ID, []string{})
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp CreateTerminalShareResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if resp.Token == "" || resp.ServerID != srv.ID {
		t.Errorf("unexpected response: %+v", resp)
	}
	if resp.ShareURL != "/terminal/share/"+resp.Token {
		t.Errorf("unexpected share URL: %s", resp.ShareURL)
	}
	if resp.APIExecURL != "/api/v1/terminal/share/"+resp.Token+"/exec" {
		t.Errorf("unexpected API exec URL: %s", resp.APIExecURL)
	}

	// GET /api/v1/servers/:id/terminal-share (List)
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/servers/"+srv.ID+"/terminal-share", nil)
	wList := httptest.NewRecorder()
	s.handleServerTerminalShare(wList, reqList, srv.ID, []string{})
	if wList.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", wList.Code, wList.Body.String())
	}

	var list []*TerminalShareSession
	if err := json.Unmarshal(wList.Body.Bytes(), &list); err != nil {
		t.Fatalf("failed to unmarshal list: %v", err)
	}
	if len(list) != 1 || list[0].Token != resp.Token {
		t.Fatalf("expected 1 session with token %s, got %v", resp.Token, list)
	}

	// DELETE /api/v1/servers/:id/terminal-share/:token (Revoke)
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/servers/"+srv.ID+"/terminal-share/"+resp.Token, nil)
	wDel := httptest.NewRecorder()
	s.handleServerTerminalShare(wDel, reqDel, srv.ID, []string{resp.Token})
	if wDel.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", wDel.Code, wDel.Body.String())
	}

	// Verify it's revoked
	if _, ok := s.GetTerminalShare(resp.Token); ok {
		t.Errorf("expected session to be revoked")
	}
}

func TestTerminalShare_PublicAPI_InfoAndExec(t *testing.T) {
	s, srv := setupTestServerForTerminalShare(t)

	sess, err := s.CreateTerminalShare(srv.ID, 60, "admin")
	if err != nil {
		t.Fatalf("failed to create share: %v", err)
	}

	// 1. GET /api/v1/terminal/share/:token/info
	reqInfo := httptest.NewRequest(http.MethodGet, "/api/v1/terminal/share/"+sess.Token+"/info", nil)
	wInfo := httptest.NewRecorder()
	s.handlePublicTerminalShareAPI(wInfo, reqInfo)

	if wInfo.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", wInfo.Code, wInfo.Body.String())
	}

	var info map[string]any
	if err := json.Unmarshal(wInfo.Body.Bytes(), &info); err != nil {
		t.Fatalf("failed to parse info: %v", err)
	}
	if info["valid"] != true || info["server_id"] != srv.ID || info["server_name"] != srv.Name {
		t.Errorf("unexpected info response: %+v", info)
	}

	// 2. GET info with invalid token
	reqInvalid := httptest.NewRequest(http.MethodGet, "/api/v1/terminal/share/invalidtoken123/info", nil)
	wInvalid := httptest.NewRecorder()
	s.handlePublicTerminalShareAPI(wInvalid, reqInvalid)
	if wInvalid.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for invalid token, got %d", wInvalid.Code)
	}

	// 3. POST /api/v1/terminal/share/:token/exec (agent is offline in this unit test)
	execBody, _ := json.Marshal(ExecShareCommandRequest{Command: "uptime"})
	reqExec := httptest.NewRequest(http.MethodPost, "/api/v1/terminal/share/"+sess.Token+"/exec", bytes.NewReader(execBody))
	reqExec.Header.Set("Content-Type", "application/json")
	wExec := httptest.NewRecorder()
	s.handlePublicTerminalShareAPI(wExec, reqExec)

	if wExec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", wExec.Code, wExec.Body.String())
	}

	var execResp ExecShareCommandResponse
	if err := json.Unmarshal(wExec.Body.Bytes(), &execResp); err != nil {
		t.Fatalf("failed to parse exec resp: %v", err)
	}
	// Since agent is offline, exit_code is -1 and error contains offline message
	if execResp.ExitCode != -1 || execResp.Error == "" {
		t.Errorf("expected offline error and exit_code -1, got: %+v", execResp)
	}
}

func TestTerminalShare_AuthMiddlewareExemption(t *testing.T) {
	s, _ := setupTestServerForTerminalShare(t)

	// Test handler protected by authMiddleware
	handler := s.authMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))

	pathsToTest := []struct {
		path     string
		method   string
		expected int
	}{
		{"/terminal/share/abc123456", http.MethodGet, http.StatusOK},
		{"/api/v1/terminal/share/abc123456/info", http.MethodGet, http.StatusOK},
		{"/api/v1/terminal/share/abc123456/exec", http.MethodPost, http.StatusOK},
		{"/ws/terminal/share/abc123456", http.MethodGet, http.StatusOK},
		{"/api/v1/servers", http.MethodGet, http.StatusUnauthorized}, // Unauthenticated API should be blocked
	}

	for _, tc := range pathsToTest {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.expected {
			t.Errorf("path %s [%s]: expected status %d, got %d", tc.path, tc.method, tc.expected, w.Code)
		}
	}
}
