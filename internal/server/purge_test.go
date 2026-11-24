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

// authedDelete issues an authenticated DELETE against the host endpoint and
// decodes the purge report.
func authedDelete(t *testing.T, s *Server, handler http.Handler, token, serverID, query string) (*httptest.ResponseRecorder, PurgeResult) {
	t.Helper()

	url := "/api/v1/servers/" + serverID
	if query != "" {
		url += "?" + query
	}
	req := httptest.NewRequest(http.MethodDelete, url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	var report PurgeResult
	_ = json.Unmarshal(w.Body.Bytes(), &report)
	return w, report
}

func loginForPurge(t *testing.T, handler http.Handler) string {
	t.Helper()
	payload, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin123"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(payload))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	var resp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Token == "" {
		t.Fatalf("登录失败，无法获取 token: %v", err)
	}
	return resp.Token
}

// stepByStage indexes the report so assertions read clearly.
func stepByStage(report PurgeResult) map[string]PurgeStep {
	byStage := make(map[string]PurgeStep, len(report.Steps))
	for _, step := range report.Steps {
		byStage[step.Stage] = step
	}
	return byStage
}

// An unreachable host must still lose its database row and DNS records; the
// remote teardown is reported as skipped with an explicit warning rather than
// silently failing.
func TestPurgeOfflineHostStillCleansLocalRecords(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	handler := s.Router()
	token := loginForPurge(t, handler)

	srv := &model.Server{
		ID:          "srv-offline",
		Name:        "OFFLINE-01",
		Host:        "203.0.113.10",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeDualStack,
		Status:      model.ServerStatusOffline,
	}
	if err := s.serverRepo.Create(srv); err != nil {
		t.Fatalf("创建测试主机失败: %v", err)
	}

	w, report := authedDelete(t, s, handler, token, srv.ID, "uninstall_agent=false")
	if w.Code != http.StatusOK {
		t.Fatalf("离线主机应仍可删除，期望 200，实际 %d: %s", w.Code, w.Body.String())
	}

	// Local record must be gone despite the host being unreachable.
	remaining, err := s.serverRepo.GetByID(srv.ID)
	if err != nil {
		t.Fatalf("查询主机失败: %v", err)
	}
	if remaining != nil {
		t.Fatalf("离线主机删除后仍残留在数据库中")
	}

	steps := stepByStage(report)
	if steps["database"].Status != "done" {
		t.Errorf("本地记录清理应完成，实际 %q", steps["database"].Status)
	}
	// No Xray node was deployed, so that stage must be reported as skipped.
	if steps["xray"].Status != "skipped" {
		t.Errorf("未部署 Xray 的主机该步骤应为 skipped，实际 %q", steps["xray"].Status)
	}
	// No subdomain bound, so DNS cleanup is skipped rather than attempted.
	if steps["dns"].Status != "skipped" {
		t.Errorf("未绑定域名的主机 DNS 步骤应为 skipped，实际 %q", steps["dns"].Status)
	}
	if len(report.Warnings) != 0 {
		t.Errorf("保留探针且无节点时不应产生残留警告，实际: %v", report.Warnings)
	}
}

// A host bound to a subdomain but with no Cloudflare credentials must still be
// deleted, and the DNS stage must surface why cleanup could not run.
func TestPurgeReportsDNSFailureWithoutBlockingDeletion(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	handler := s.Router()
	token := loginForPurge(t, handler)

	srv := &model.Server{
		ID:          "srv-dnsfail",
		Name:        "DNS-FAIL-01",
		Host:        "203.0.113.20",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeDualStack,
		Status:      model.ServerStatusOffline,
	}
	if err := s.serverRepo.Create(srv); err != nil {
		t.Fatalf("创建测试主机失败: %v", err)
	}

	node := &model.XrayNode{
		ServerID:            srv.ID,
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		Domain:              "dns-fail.example.com",
		CFRecordIDV4:        "managed-a-record",
		PrivateKeyEncrypted: []byte("test-privkey"),
	}
	if err := s.nodeRepo.Create(node); err != nil {
		t.Fatalf("创建测试节点失败: %v", err)
	}

	w, report := authedDelete(t, s, handler, token, srv.ID, "uninstall_agent=false")
	if w.Code != http.StatusOK {
		t.Fatalf("DNS 清理失败不应阻断删除，期望 200，实际 %d: %s", w.Code, w.Body.String())
	}

	steps := stepByStage(report)
	// Without a Cloudflare token the DNS stage cannot run and must say so.
	if steps["dns"].Status != "failed" {
		t.Errorf("未配置 Cloudflare 时 DNS 步骤应为 failed，实际 %q", steps["dns"].Status)
	}
	if len(report.Warnings) == 0 {
		t.Fatalf("DNS 清理失败必须产生警告，提示人工核对")
	}

	// The node row must be gone. Purge deletes it explicitly rather than
	// trusting ON DELETE CASCADE, which depends on a per-connection pragma.
	if remaining, _ := s.nodeRepo.GetByServerID(srv.ID); remaining != nil {
		t.Errorf("删除主机后节点记录应被清理，实际仍存在（可能残留 share link 凭据）")
	}
}

func TestPurgePreservesUserManagedDNS(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	handler := s.Router()
	token := loginForPurge(t, handler)
	srv := &model.Server{ID: "srv-manual-dns", Name: "Manual DNS", Host: "203.0.113.20", AuthType: model.AuthTypeAgent}
	if err := s.serverRepo.Create(srv); err != nil {
		t.Fatal(err)
	}
	if err := s.nodeRepo.Create(&model.XrayNode{
		ServerID: srv.ID, Protocol: model.ProtocolVLESSReality, ListenPort: 443,
		Domain: "manual.example.net", PrivateKeyEncrypted: []byte("test-key"),
	}); err != nil {
		t.Fatal(err)
	}
	w, report := authedDelete(t, s, handler, token, srv.ID, "uninstall_agent=false")
	if w.Code != http.StatusOK || stepByStage(report)["dns"].Status != "skipped" {
		t.Fatalf("manual DNS must be left intact during deletion: HTTP %d, %+v", w.Code, report)
	}
	for _, warning := range report.Warnings {
		if strings.Contains(warning, "Cloudflare") || strings.Contains(warning, "解析记录") {
			t.Fatalf("manual DNS must not produce a DNS cleanup failure: %s", warning)
		}
	}
}

// uninstall_agent=false must leave the probe alone, while the default path
// attempts a full dual-sided teardown.
func TestPurgeAgentUninstallIsOptOut(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	handler := s.Router()
	token := loginForPurge(t, handler)

	// Explicit opt-out.
	srvKeep := &model.Server{
		ID: "srv-keep-agent", Name: "KEEP-01", Host: "203.0.113.30",
		SSHPort: 22, AuthType: model.AuthTypeAgent,
		NetworkType: model.NetworkTypeDualStack, Status: model.ServerStatusOffline,
	}
	if err := s.serverRepo.Create(srvKeep); err != nil {
		t.Fatalf("创建测试主机失败: %v", err)
	}
	_, reportKeep := authedDelete(t, s, handler, token, srvKeep.ID, "uninstall_agent=false")
	if got := stepByStage(reportKeep)["agent"]; got.Status != "skipped" {
		t.Errorf("显式保留探针时 agent 步骤应为 skipped，实际 %q", got.Status)
	}

	// Default path on an unreachable host: cannot uninstall, must warn.
	srvFull := &model.Server{
		ID: "srv-full-purge", Name: "FULL-01", Host: "203.0.113.31",
		SSHPort: 22, AuthType: model.AuthTypeAgent,
		NetworkType: model.NetworkTypeDualStack, Status: model.ServerStatusOffline,
	}
	if err := s.serverRepo.Create(srvFull); err != nil {
		t.Fatalf("创建测试主机失败: %v", err)
	}
	w, reportFull := authedDelete(t, s, handler, token, srvFull.ID, "")
	if w.Code != http.StatusOK {
		t.Fatalf("默认双端卸载路径期望 200，实际 %d: %s", w.Code, w.Body.String())
	}
	agentStep := stepByStage(reportFull)["agent"]
	if agentStep.Status != "skipped" {
		t.Errorf("失联主机 agent 步骤应为 skipped，实际 %q", agentStep.Status)
	}
	if len(reportFull.Warnings) == 0 {
		t.Errorf("失联且无 SSH 凭据时必须警告探针可能残留")
	}
}

// Deleting an unknown host must fail cleanly instead of reporting success.
func TestPurgeUnknownServerReturnsError(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	handler := s.Router()
	token := loginForPurge(t, handler)

	w, _ := authedDelete(t, s, handler, token, "does-not-exist", "")
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("删除不存在的主机期望错误状态，实际 %d: %s", w.Code, w.Body.String())
	}
}

func TestPurgeAgentSelfUninstallSuccess(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	handler := s.Router()
	token := loginForPurge(t, handler)

	srv := &model.Server{
		ID:       "srv-online-agent",
		Name:     "ONLINE-AGENT-01",
		Host:     "203.0.113.50",
		AuthType: model.AuthTypeAgent,
		Status:   model.ServerStatusOnline,
	}
	if err := s.serverRepo.Create(srv); err != nil {
		t.Fatalf("创建测试主机失败: %v", err)
	}

	var executedScript string
	s.runnerProvider = func(ctx context.Context, server *model.Server) (func(string) (string, error), string, error) {
		return func(script string) (string, error) {
			executedScript = script
			return "QY_AGENT_UNINSTALL_SCHEDULED\n", nil
		}, "", nil
	}

	w, report := authedDelete(t, s, handler, token, srv.ID, "")
	if w.Code != http.StatusOK {
		t.Fatalf("删除主机期望 200，实际 %d: %s", w.Code, w.Body.String())
	}

	steps := stepByStage(report)
	if steps["agent"].Status != "done" {
		t.Errorf("Agent 自卸载应为 done，实际 %q", steps["agent"].Status)
	}
	if !strings.Contains(executedScript, "systemd-run") || !strings.Contains(executedScript, "sleep 2") {
		t.Errorf("卸载脚本应包含 systemd-run 和 sleep 2 延迟解耦，实际: %s", executedScript)
	}
}

func TestPurgeAgentDisconnectDuringSelfUninstallIsTolerated(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	handler := s.Router()
	token := loginForPurge(t, handler)

	srv := &model.Server{
		ID:       "srv-disconnecting-agent",
		Name:     "DISCONNECT-AGENT-01",
		Host:     "203.0.113.51",
		AuthType: model.AuthTypeAgent,
		Status:   model.ServerStatusOnline,
	}
	if err := s.serverRepo.Create(srv); err != nil {
		t.Fatalf("创建测试主机失败: %v", err)
	}

	s.runnerProvider = func(ctx context.Context, server *model.Server) (func(string) (string, error), string, error) {
		return func(script string) (string, error) {
			// 模拟 Agent 在收到卸载指令后，隧道立即断开
			return "", fmt.Errorf("目标主机 Agent 处于离线状态或连接已断开")
		}, "", nil
	}

	w, report := authedDelete(t, s, handler, token, srv.ID, "")
	if w.Code != http.StatusOK {
		t.Fatalf("删除主机期望 200，实际 %d: %s", w.Code, w.Body.String())
	}

	steps := stepByStage(report)
	if steps["agent"].Status != "done" {
		t.Errorf("Agent 卸载指令下发后连接断开应容错为 done，实际 %q", steps["agent"].Status)
	}
	if len(report.Warnings) > 0 {
		t.Errorf("断开连接正常容错时不应产生警告，实际警告: %v", report.Warnings)
	}
}
