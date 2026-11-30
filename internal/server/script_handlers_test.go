package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"qy-dash/internal/model"
)

func TestScriptLibraryHandlersCRUDRenameDownloadRun(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	router := srv.Router()

	// Login to obtain Bearer token
	loginBody, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "admin123",
	})
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	var loginResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(loginRec.Body.Bytes(), &loginResp); err != nil || loginResp.Token == "" {
		t.Fatalf("parse login token failed: %v", err)
	}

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

	// 1. Create script
	createRec := authedReq(http.MethodPost, "/api/v1/scripts", map[string]string{
		"name":        "system-info",
		"description": "查看系统信息",
		"tags":        "系统",
		"content":     "#!/bin/sh\nuname -a\n",
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create script failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var created model.ShellScript
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created script: %v", err)
	}

	// 2. Rename script
	renameRec := authedReq(http.MethodPatch, "/api/v1/scripts/"+created.ID+"/rename", map[string]string{
		"name": "系统信息检查",
	})
	if renameRec.Code != http.StatusOK {
		t.Fatalf("rename script failed: %d %s", renameRec.Code, renameRec.Body.String())
	}
	var renamed model.ShellScript
	_ = json.Unmarshal(renameRec.Body.Bytes(), &renamed)
	if renamed.Name != "系统信息检查" {
		t.Fatalf("expected renamed name, got %q", renamed.Name)
	}

	// 3. Download script
	dlRec := authedReq(http.MethodGet, "/api/v1/scripts/"+created.ID+"/download", nil)
	if dlRec.Code != http.StatusOK {
		t.Fatalf("download failed: %d", dlRec.Code)
	}
	if !strings.Contains(dlRec.Header().Get("Content-Disposition"), ".sh") {
		t.Fatalf("missing .sh Content-Disposition: %q", dlRec.Header().Get("Content-Disposition"))
	}
	if dlRec.Body.String() != "#!/bin/sh\nuname -a\n" {
		t.Fatalf("unexpected downloaded content: %q", dlRec.Body.String())
	}

	// 4. Import bundle
	importRec := authedReq(http.MethodPost, "/api/v1/scripts/import", map[string]any{
		"mode":    "file",
		"name":    "disk-check",
		"content": "#!/bin/sh\ndf -h\n",
	})
	if importRec.Code != http.StatusCreated {
		t.Fatalf("import failed: %d %s", importRec.Code, importRec.Body.String())
	}

	// 5. Run script on a registered VPS server via mocked runnerProvider
	testServer := &model.Server{
		ID:          "vps-test-1",
		Name:        "Tokyo-VPS",
		Host:        "203.0.113.10",
		SSHPort:     22,
		AuthType:    model.AuthTypePassword,
		SSHUser:     "root",
		NetworkType: model.NetworkTypeDualStack,
	}
	if err := srv.serverRepo.Create(testServer); err != nil {
		t.Fatalf("create test server: %v", err)
	}

	var capturedScript string
	srv.runnerProvider = func(ctx context.Context, s *model.Server) (func(string) (string, error), string, error) {
		return func(script string) (string, error) {
			capturedScript = script
			return "Linux tokyo-vps 6.8.0\n", nil
		}, "", nil
	}

	runRec := authedReq(http.MethodPost, "/api/v1/scripts/"+created.ID+"/run", map[string]any{
		"server_id":   testServer.ID,
		"args":        "--verbose",
		"timeout_sec": 30,
	})
	if runRec.Code != http.StatusOK {
		t.Fatalf("run script failed: %d %s", runRec.Code, runRec.Body.String())
	}
	var execResp model.ScriptExecution
	if err := json.Unmarshal(runRec.Body.Bytes(), &execResp); err != nil {
		t.Fatalf("decode execResp: %v", err)
	}
	if execResp.Status != "success" || execResp.ExitCode != 0 {
		t.Fatalf("unexpected exec status: %+v", execResp)
	}
	if !strings.Contains(capturedScript, "set -- --verbose") || !strings.Contains(capturedScript, "uname -a") {
		t.Fatalf("unexpected captured script: %q", capturedScript)
	}

	// 6. Verify execution history recorded
	histRec := authedReq(http.MethodGet, "/api/v1/scripts/executions?server_id="+testServer.ID, nil)
	if histRec.Code != http.StatusOK {
		t.Fatalf("list executions failed: %d", histRec.Code)
	}
	var execList []model.ScriptExecution
	_ = json.Unmarshal(histRec.Body.Bytes(), &execList)
	if len(execList) != 1 || execList[0].ScriptName != "系统信息检查" {
		t.Fatalf("unexpected execution history: %+v", execList)
	}

	// 7. Export bundle
	expRec := authedReq(http.MethodGet, "/api/v1/scripts/export", nil)
	if expRec.Code != http.StatusOK {
		t.Fatalf("export failed: %d", expRec.Code)
	}
	if !strings.Contains(expRec.Body.String(), "系统信息检查") {
		t.Fatalf("exported bundle missing script")
	}

	// 8. Stream script execution (?stream=1 SSE)
	streamRec := authedReq(http.MethodPost, "/api/v1/scripts/"+created.ID+"/run?stream=1", map[string]any{
		"server_id":   testServer.ID,
		"args":        "--stream",
		"timeout_sec": 30,
	})
	if streamRec.Code != http.StatusOK {
		t.Fatalf("stream run failed: %d %s", streamRec.Code, streamRec.Body.String())
	}
	if ct := streamRec.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream Content-Type, got %q", ct)
	}
	if ce := streamRec.Header().Get("Content-Encoding"); ce != "" {
		t.Fatalf("SSE stream must not be gzip-encoded, got Content-Encoding=%q", ce)
	}
	sseBody := streamRec.Body.String()
	for _, expected := range []string{"event: log", "event: output", "Linux tokyo-vps 6.8.0", "event: done"} {
		if !strings.Contains(sseBody, expected) {
			t.Fatalf("expected %q in SSE stream, got:\n%s", expected, sseBody)
		}
	}
}

func TestAgentHubExecStreamAndLegacyFallback(t *testing.T) {
	hub := NewAgentHub()

	// 1. 流式 Agent：先发多个 FrameExecOutput，再发仅含 exitCode 的 FrameExecResp
	var chunks []string
	wStream := &execWaiter{
		clientID: "node-stream",
		ch:       make(chan *ExecResult, 1),
		onChunk: func(b []byte) {
			chunks = append(chunks, string(b))
		},
	}
	hub.execMu.Lock()
	hub.execWaiters[101] = wStream
	hub.execMu.Unlock()

	hub.DispatchExecOutput(101, []byte("line1\n"))
	hub.DispatchExecOutput(101, []byte("line2\n"))
	hub.DispatchExecResult(101, 0, "")

	res1 := <-wStream.ch
	if res1.ExitCode != 0 || res1.Output != "line1\nline2\n" {
		t.Fatalf("unexpected streaming ExecResult: %+v", res1)
	}
	if strings.Join(chunks, "") != "line1\nline2\n" || len(chunks) != 2 {
		t.Fatalf("expected 2 streamed chunks, got %v", chunks)
	}

	// 2. 旧版 Agent 回退：无 FrameExecOutput，仅在 FrameExecResp 一次性返回输出
	var legacyChunks []string
	wLegacy := &execWaiter{
		clientID: "node-legacy",
		ch:       make(chan *ExecResult, 1),
		onChunk: func(b []byte) {
			legacyChunks = append(legacyChunks, string(b))
		},
	}
	hub.execMu.Lock()
	hub.execWaiters[102] = wLegacy
	hub.execMu.Unlock()

	hub.DispatchExecResult(102, 2, "legacy output\n")
	res2 := <-wLegacy.ch
	if res2.ExitCode != 2 || res2.Output != "legacy output\n" {
		t.Fatalf("unexpected legacy ExecResult: %+v", res2)
	}
	if len(legacyChunks) != 1 || legacyChunks[0] != "legacy output\n" {
		t.Fatalf("expected legacy fallback chunk, got %v", legacyChunks)
	}
}
