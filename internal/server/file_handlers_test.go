package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/agent"
	"qy-dash/internal/model"

	"github.com/gorilla/websocket"
)

func startLiveTestAgent(t *testing.T, srv *Server, repo interface{ Create(*model.Server) error }, serverID string) (*httptest.Server, string) {
	t.Helper()
	ts := httptest.NewServer(srv.Router())
	t.Cleanup(ts.Close)

	if err := repo.Create(&model.Server{
		ID:   serverID,
		Name: "live-node-" + serverID,
		Host: "127.0.0.1",
	}); err != nil {
		t.Fatalf("create server failed: %v", err)
	}

	client, err := agent.NewClient(agent.Config{
		ServerURL: ts.URL,
		Secret:    "test-agent-secret",
		ClientID:  serverID,
		NodeName:  "live-node",
		Interval:  5 * time.Second,
		Version:   "20265003",
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		_ = client.Start(ctx)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if a := srv.agentHub.GetAgent(serverID); a != nil && a.HasCapability(model.AgentCapFile) && a.HasCapability(model.AgentCapTunnel) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	a := srv.agentHub.GetAgent(serverID)
	if a == nil || !a.HasCapability(model.AgentCapFile) {
		t.Fatalf("agent %s did not come online with file capability", serverID)
	}

	adminToken := srv.GenerateAuthToken("admin", time.Hour)
	return ts, adminToken
}

func TestFileHandlersEndToEndAndSecurity(t *testing.T) {
	srv, repo := setupAgentTestServer(t)
	ts, adminToken := startLiveTestAgent(t, srv, repo, "file-node-1")

	workDir := t.TempDir()
	// 600 KiB payload > 512 KiB window to exercise credit-window streaming
	bigPayload := make([]byte, 600*1024+42)
	if _, err := rand.Read(bigPayload); err != nil {
		t.Fatal(err)
	}
	remoteFile := filepath.Join(workDir, "sample.bin")
	if err := os.WriteFile(remoteFile, bigPayload, 0644); err != nil {
		t.Fatal(err)
	}

	httpClient := ts.Client()

	// 1. Directory listing
	listReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/servers/file-node-1/files?path="+workDir, nil)
	listReq.Header.Set("Authorization", "Bearer "+adminToken)
	listRes, err := httpClient.Do(listReq)
	if err != nil {
		t.Fatal(err)
	}
	defer listRes.Body.Close()
	if listRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on file list, got %d", listRes.StatusCode)
	}
	var listBody model.FileListResp
	if err := json.NewDecoder(listRes.Body).Decode(&listBody); err != nil {
		t.Fatal(err)
	}
	if len(listBody.Entries) != 1 || listBody.Entries[0].Name != "sample.bin" || listBody.Entries[0].Size != int64(len(bigPayload)) {
		t.Fatalf("unexpected listBody: %+v", listBody)
	}

	// 2. Single-use download ticket + streaming download + replay rejection
	ticketBody, _ := json.Marshal(map[string]string{"path": remoteFile})
	tktReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/servers/file-node-1/files/download-ticket", bytes.NewReader(ticketBody))
	tktReq.Header.Set("Authorization", "Bearer "+adminToken)
	tktReq.Header.Set("Content-Type", "application/json")
	tktRes, err := httpClient.Do(tktReq)
	if err != nil {
		t.Fatal(err)
	}
	defer tktRes.Body.Close()
	if tktRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for download ticket, got %d", tktRes.StatusCode)
	}
	var tktData struct {
		Ticket string `json:"ticket"`
	}
	_ = json.NewDecoder(tktRes.Body).Decode(&tktData)
	if tktData.Ticket == "" {
		t.Fatal("empty download ticket")
	}

	// AuthMiddleware security: reject traversal / wrong method / cross-server use with ticket
	badTicketReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/servers/other-node/files/download?ticket="+tktData.Ticket, nil)
	badRes, _ := httpClient.Do(badTicketReq)
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when using ticket for different server, got %d", badRes.StatusCode)
	}

	traversalReq := httptest.NewRequest(http.MethodGet, "/api/v1/servers/file-node-1/../servers/file-node-1/files/download?ticket=abc", nil)
	if isTicketFileDownloadRequest(traversalReq) {
		t.Fatal("isTicketFileDownloadRequest must reject '..' traversal")
	}
	postTicketReq := httptest.NewRequest(http.MethodPost, "/api/v1/servers/file-node-1/files/download?ticket=abc", nil)
	if isTicketFileDownloadRequest(postTicketReq) {
		t.Fatal("isTicketFileDownloadRequest must reject POST")
	}

	// Note: re-issue fresh ticket since cross-server check doesn't consume file-node-1's ticket?
	// ConsumeFileDownloadTicket deletes on key lookup before ServerID check, so let's test replay with a fresh ticket!
	tktReq2, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/servers/file-node-1/files/download-ticket", bytes.NewReader(ticketBody))
	tktReq2.Header.Set("Authorization", "Bearer "+adminToken)
	tktReq2.Header.Set("Content-Type", "application/json")
	tktRes2, _ := httpClient.Do(tktReq2)
	var tktData2 struct {
		Ticket string `json:"ticket"`
	}
	_ = json.NewDecoder(tktRes2.Body).Decode(&tktData2)
	_ = tktRes2.Body.Close()

	dlReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/servers/file-node-1/files/download?ticket="+tktData2.Ticket, nil)
	dlReq.Header.Set("Accept-Encoding", "gzip")
	dlRes, err := httpClient.Do(dlReq)
	if err != nil {
		t.Fatal(err)
	}
	dlBytes, _ := io.ReadAll(dlRes.Body)
	_ = dlRes.Body.Close()
	if dlRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on download, got %d: %s", dlRes.StatusCode, string(dlBytes))
	}
	if !strings.HasPrefix(dlRes.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("expected attachment Content-Disposition, got %q", dlRes.Header.Get("Content-Disposition"))
	}
	if dlRes.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff header")
	}
	if dlRes.Header.Get("Content-Encoding") != "" {
		t.Fatalf("expected gzip to be skipped on file download, got %q", dlRes.Header.Get("Content-Encoding"))
	}
	if !bytes.Equal(dlBytes, bigPayload) {
		t.Fatalf("downloaded bytes mismatch: got=%d want=%d", len(dlBytes), len(bigPayload))
	}

	// Ticket replay must fail 401
	replayReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/servers/file-node-1/files/download?ticket="+tktData2.Ticket, nil)
	replayRes, _ := httpClient.Do(replayReq)
	_ = replayRes.Body.Close()
	if replayRes.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on replayed ticket, got %d", replayRes.StatusCode)
	}

	// 3. Upload conflict (overwrite=0 -> 409) then overwrite=1 -> 200
	uploadData := bytes.Repeat([]byte("Z"), 610*1024+9)
	upConflictReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/servers/file-node-1/files/upload?dir="+workDir+"&name=sample.bin&overwrite=0", bytes.NewReader(uploadData))
	upConflictReq.Header.Set("Authorization", "Bearer "+adminToken)
	upConflictRes, err := httpClient.Do(upConflictReq)
	if err != nil {
		t.Fatal(err)
	}
	var conflictErr map[string]string
	_ = json.NewDecoder(upConflictRes.Body).Decode(&conflictErr)
	_ = upConflictRes.Body.Close()
	if upConflictRes.StatusCode != http.StatusConflict || conflictErr["code"] != "already_exists" {
		t.Fatalf("expected 409 already_exists, got %d %+v", upConflictRes.StatusCode, conflictErr)
	}

	upOverwriteReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/servers/file-node-1/files/upload?dir="+workDir+"&name=sample.bin&overwrite=1", bytes.NewReader(uploadData))
	upOverwriteReq.Header.Set("Authorization", "Bearer "+adminToken)
	upOverwriteRes, err := httpClient.Do(upOverwriteReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = upOverwriteRes.Body.Close()
	if upOverwriteRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on overwrite upload, got %d", upOverwriteRes.StatusCode)
	}
	onDisk, err := os.ReadFile(remoteFile)
	if err != nil || !bytes.Equal(onDisk, uploadData) {
		t.Fatalf("overwritten content mismatch: err=%v len=%d", err, len(onDisk))
	}

	// 4. Old Agent without "file" capability returns 501 agent_upgrade_required
	_ = repo.Create(&model.Server{ID: "legacy-node", Name: "legacy", Host: "127.0.0.1"})
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/agent/ws"
	legacyHdr := http.Header{}
	legacyHdr.Set("X-Agent-Client-ID", "legacy-node")
	legacyHdr.Set("X-Agent-Secret", "test-agent-secret")
	legacyConn, _, err := websocket.DefaultDialer.Dial(wsURL, legacyHdr)
	if err != nil {
		t.Fatal(err)
	}
	defer legacyConn.Close()

	time.Sleep(50 * time.Millisecond)
	legReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/servers/legacy-node/files", nil)
	legReq.Header.Set("Authorization", "Bearer "+adminToken)
	legRes, _ := httpClient.Do(legReq)
	var legErr map[string]string
	_ = json.NewDecoder(legRes.Body).Decode(&legErr)
	_ = legRes.Body.Close()
	if legRes.StatusCode != http.StatusNotImplemented || legErr["code"] != "agent_upgrade_required" {
		t.Fatalf("expected 501 agent_upgrade_required for legacy agent, got %d %+v", legRes.StatusCode, legErr)
	}

	// 5. StealthNoTunnel blocks file ops cleanly with 409
	_ = repo.Create(&model.Server{
		ID:              "stealth-node",
		Name:            "stealth",
		Host:            "127.0.0.1",
		StealthReport:   true,
		StealthNoTunnel: true,
	})
	stReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/servers/stealth-node/files", nil)
	stReq.Header.Set("Authorization", "Bearer "+adminToken)
	stRes, _ := httpClient.Do(stReq)
	_ = stRes.Body.Close()
	if stRes.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 for stealth_no_tunnel server, got %d", stRes.StatusCode)
	}

	// 6. Cross-node IDOR protection on AgentHub file dispatch
	fakeCh := make(chan []byte, 1)
	srv.agentHub.fileMu.Lock()
	srv.agentHub.fileWaiters[777] = &fileRPCWaiter{clientID: "file-node-1", respType: model.FrameFileListResp, ch: fakeCh}
	srv.agentHub.fileMu.Unlock()
	srv.agentHub.DispatchFileRPCForClient("legacy-node", 777, model.FrameFileListResp, []byte(`{"entries":[]}`))
	select {
	case <-fakeCh:
		t.Fatal("cross-node file RPC dispatch leaked across clientID")
	default:
	}
}

func TestFileHandlersTextContentAndMutations(t *testing.T) {
	srv, repo := setupAgentTestServer(t)
	ts, adminToken := startLiveTestAgent(t, srv, repo, "file-ops-node-1")

	workDir := t.TempDir()
	httpClient := ts.Client()
	doReq := func(method, path string, body any) (*http.Response, map[string]any) {
		t.Helper()
		var reader io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, ts.URL+path, reader)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+adminToken)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := httpClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var parsed map[string]any
		_ = json.NewDecoder(res.Body).Decode(&parsed)
		return res, parsed
	}

	// 1. Read > 512 KiB text file (exercises credit-window ack path)
	largeText := strings.Repeat("hello-qy-dash-text-line\n", 26000) // ~624 KiB
	largePath := filepath.Join(workDir, "large.txt")
	if err := os.WriteFile(largePath, []byte(largeText), 0644); err != nil {
		t.Fatal(err)
	}
	res, parsed := doReq(http.MethodGet, "/api/v1/servers/file-ops-node-1/files/content?path="+largePath, nil)
	if res.StatusCode != http.StatusOK || parsed["content"] != largeText {
		t.Fatalf("large text read mismatch: status=%d len=%d want=%d", res.StatusCode, len(strVal(parsed["content"])), len(largeText))
	}

	// 2. Binary file rejected with 415 binary_file
	binPath := filepath.Join(workDir, "bin.dat")
	if err := os.WriteFile(binPath, []byte{0x00, 0x01, 0xff, 0xfe}, 0644); err != nil {
		t.Fatal(err)
	}
	res, parsed = doReq(http.MethodGet, "/api/v1/servers/file-ops-node-1/files/content?path="+binPath, nil)
	if res.StatusCode != http.StatusUnsupportedMediaType || parsed["code"] != "binary_file" {
		t.Fatalf("expected 415 binary_file, got %d %+v", res.StatusCode, parsed)
	}

	// 3. PUT text content and read back
	cfgPath := filepath.Join(workDir, "config.json")
	cfgContent := "{\n  \"ok\": true,\n  \"name\": \"中文配置\"\n}\n"
	res, parsed = doReq(http.MethodPut, "/api/v1/servers/file-ops-node-1/files/content", map[string]string{
		"path":    cfgPath,
		"content": cfgContent,
	})
	if res.StatusCode != http.StatusOK || parsed["status"] != "ok" {
		t.Fatalf("PUT content failed: %d %+v", res.StatusCode, parsed)
	}
	res, parsed = doReq(http.MethodGet, "/api/v1/servers/file-ops-node-1/files/content?path="+cfgPath, nil)
	if res.StatusCode != http.StatusOK || parsed["content"] != cfgContent {
		t.Fatalf("GET updated content mismatch: %d %+v", res.StatusCode, parsed)
	}

	// 4. mkdir (200 + duplicate 409)
	res, parsed = doReq(http.MethodPost, "/api/v1/servers/file-ops-node-1/files/mkdir", map[string]string{
		"dir":  workDir,
		"name": "folder-a",
	})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("mkdir failed: %d %+v", res.StatusCode, parsed)
	}
	res, parsed = doReq(http.MethodPost, "/api/v1/servers/file-ops-node-1/files/mkdir", map[string]string{
		"dir":  workDir,
		"name": "folder-a",
	})
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate mkdir, got %d %+v", res.StatusCode, parsed)
	}

	// 5. rename (200 + conflict 409)
	res, parsed = doReq(http.MethodPost, "/api/v1/servers/file-ops-node-1/files/rename", map[string]string{
		"path":     cfgPath,
		"new_name": "bin.dat",
	})
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on rename conflict, got %d %+v", res.StatusCode, parsed)
	}
	res, parsed = doReq(http.MethodPost, "/api/v1/servers/file-ops-node-1/files/rename", map[string]string{
		"path":     cfgPath,
		"new_name": "config-renamed.json",
	})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("rename failed: %d %+v", res.StatusCode, parsed)
	}
	renamedCfg := filepath.Join(workDir, "config-renamed.json")

	// 6. delete file, non-empty dir recursive=1, and root '/' rejected with 400
	res, parsed = doReq(http.MethodDelete, "/api/v1/servers/file-ops-node-1/files?path="+renamedCfg, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("delete file failed: %d %+v", res.StatusCode, parsed)
	}
	folderA := filepath.Join(workDir, "folder-a")
	if err := os.WriteFile(filepath.Join(folderA, "inside.txt"), []byte("1"), 0644); err != nil {
		t.Fatal(err)
	}
	res, parsed = doReq(http.MethodDelete, "/api/v1/servers/file-ops-node-1/files?path="+folderA+"&recursive=1", nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("recursive delete failed: %d %+v", res.StatusCode, parsed)
	}
	res, parsed = doReq(http.MethodDelete, "/api/v1/servers/file-ops-node-1/files?path=/", nil)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 deleting root, got %d %+v", res.StatusCode, parsed)
	}

	// 7. Legacy agent with only AgentCapFile (no AgentCapFileOps): mkdir returns 501 agent_upgrade_required
	_ = repo.Create(&model.Server{ID: "file-only-node", Name: "file-only", Host: "127.0.0.1"})
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/agent/ws"
	hdr := http.Header{}
	hdr.Set("X-Agent-Client-ID", "file-only-node")
	hdr.Set("X-Agent-Secret", "test-agent-secret")
	hdr.Set("X-Agent-Capabilities", model.AgentCapFile)
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)

	res, parsed = doReq(http.MethodPost, "/api/v1/servers/file-only-node/files/mkdir", map[string]string{
		"dir":  workDir,
		"name": "should-fail",
	})
	if res.StatusCode != http.StatusNotImplemented || parsed["code"] != "agent_upgrade_required" {
		t.Fatalf("expected 501 agent_upgrade_required without file_ops cap, got %d %+v", res.StatusCode, parsed)
	}
}

func strVal(v any) string {
	s, _ := v.(string)
	return s
}
