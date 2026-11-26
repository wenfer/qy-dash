package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/probe"
	"qy-dash/internal/store"
)

func setupAgentTestServer(t *testing.T) (*Server, *store.ServerRepository) {
	t.Setenv("HOME", t.TempDir())
	db, err := store.InitDB(":memory:")
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)
	crypto, _ := config.NewCryptoService("test-secret-key-32-bytes-long!!", t.TempDir())
	probeManager := probe.NewManager(serverRepo, nodeRepo, crypto, 1*time.Second)

	cfg := Config{
		Secret:  "test-agent-secret",
		WebUser: "admin",
		WebPass: "admin123",
	}

	srv := NewServer(cfg, db, serverRepo, nodeRepo, settingsRepo, crypto, probeManager)
	return srv, serverRepo
}

func TestAgentInstallScriptEndpoint(t *testing.T) {
	srv, _ := setupAgentTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/install.sh", nil)
	req.Host = "panel.test.com:2026"
	rec := httptest.NewRecorder()

	srv.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	body := rec.Body.String()
	// 脚本必须是静态的：不含服务端地址与 Agent 密钥，两者一律经命令行参数传入。
	// 该端点在 auth 白名单中是公开的，任何人 curl 一次就能拿到正文。
	if strings.Contains(body, "panel.test.com") {
		t.Errorf("公开脚本不得内嵌服务端地址（Host 头注入 → RCE）")
	}
	if strings.Contains(body, srv.getAgentSecret()) {
		t.Errorf("公开脚本不得内嵌 Agent 密钥")
	}
	if !strings.Contains(body, `SERVER_URL=""`) || !strings.Contains(body, `AGENT_SECRET=""`) {
		t.Errorf("脚本应保留由命令行填充的空默认值: %s", body[:min(400, len(body))])
	}
	if !bytes.Contains([]byte(body), []byte("--secret|--token")) {
		t.Errorf("script should accept --secret from CLI")
	}
	if !bytes.Contains([]byte(body), []byte("qy-agent")) {
		t.Errorf("script does not mention qy-agent")
	}
	if !bytes.Contains([]byte(body), []byte("#!/bin/sh")) {
		t.Errorf("script does not use #!/bin/sh shebang")
	}
	if !bytes.Contains([]byte(body), []byte("rc-service")) || !bytes.Contains([]byte(body), []byte("/etc/init.d/qy-agent")) {
		t.Errorf("script does not contain Alpine OpenRC support")
	}
	if bytes.Contains([]byte(body), []byte("[[")) {
		t.Errorf("script contains non-POSIX [[ syntax")
	}
	if bytes.Contains([]byte(body), []byte("$EUID")) {
		t.Errorf("script contains bash-specific $EUID")
	}
	if bytes.Contains([]byte(body), []byte("&>/dev/null")) {
		t.Errorf("script contains non-POSIX &>/dev/null redirection")
	}
	// SELinux / RHEL / Oracle Linux / CentOS / openSUSE / Arch 适配检查
	if !strings.Contains(body, "install -m 0755") || !strings.Contains(body, "restorecon -F") {
		t.Errorf("script should install binary with new inode and restorecon SELinux context")
	}
	if strings.Contains(body, `mv -f "${AGENT_TMP}"`) {
		t.Errorf("script must not mv from /tmp because mv preserves tmp_t SELinux context")
	}
	for _, pkgMgr := range []string{"apk", "apt-get", "dnf", "microdnf", "yum", "zypper", "pacman", "tdnf"} {
		if !strings.Contains(body, "command -v "+pkgMgr) {
			t.Errorf("script missing package manager support for %s", pkgMgr)
		}
	}
	if !strings.Contains(body, "--id|--client-id") || !strings.Contains(body, `/etc/qy-agent/client.id`) {
		t.Errorf("script should accept --id/--client-id and persist /etc/qy-agent/client.id")
	}
	// 用真实 POSIX sh 做语法检查
	if shPath, err := exec.LookPath("sh"); err == nil {
		cmd := exec.Command(shPath, "-n")
		cmd.Stdin = strings.NewReader(body)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("install.sh failed POSIX sh -n syntax check: %v\n%s", err, string(out))
		}
	}
}

func TestHandleAgentInstallInfoTargetedServer(t *testing.T) {
	srv, serverRepo := setupAgentTestServer(t)

	existing := &model.Server{
		ID:          "reinstall-target-01",
		Name:        "DE-KFC-SHLII",
		Host:        "45.131.65.179",
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4NAT,
		Status:      model.ServerStatusOffline,
	}
	if err := serverRepo.Create(existing); err != nil {
		t.Fatalf("create server failed: %v", err)
	}

	// 1. Generic install-info generates a fresh non-empty node_id and includes --id
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agent/install-info", nil)
	rec := httptest.NewRecorder()
	srv.handleAgentInstallInfo(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var genericResp map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &genericResp); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if len(genericResp["node_id"]) < 8 {
		t.Fatalf("expected generated node_id, got %q", genericResp["node_id"])
	}
	if !strings.Contains(genericResp["install_cmd"], "--id "+genericResp["node_id"]) {
		t.Fatalf("expected install_cmd to contain --id %s, got %q", genericResp["node_id"], genericResp["install_cmd"])
	}

	// 2. Targeted install-info?server_id=... binds to existing server ID
	reqTargeted := httptest.NewRequest(http.MethodGet, "/api/v1/agent/install-info?server_id="+existing.ID, nil)
	recTargeted := httptest.NewRecorder()
	srv.handleAgentInstallInfo(recTargeted, reqTargeted)
	if recTargeted.Code != http.StatusOK {
		t.Fatalf("expected 200 for targeted server, got %d: %s", recTargeted.Code, recTargeted.Body.String())
	}
	var targetedResp map[string]string
	if err := json.Unmarshal(recTargeted.Body.Bytes(), &targetedResp); err != nil {
		t.Fatalf("decode targeted failed: %v", err)
	}
	if targetedResp["node_id"] != existing.ID {
		t.Fatalf("expected node_id %q, got %q", existing.ID, targetedResp["node_id"])
	}
	if !strings.Contains(targetedResp["install_cmd"], "--id "+existing.ID) {
		t.Fatalf("expected targeted install_cmd to bind --id %s, got %q", existing.ID, targetedResp["install_cmd"])
	}
	if !strings.Contains(targetedResp["docker_cmd"], "--id "+existing.ID) {
		t.Fatalf("expected targeted docker_cmd to bind --id %s, got %q", existing.ID, targetedResp["docker_cmd"])
	}

	// 3. Unknown server_id returns 404
	reqMissing := httptest.NewRequest(http.MethodGet, "/api/v1/agent/install-info?server_id=does-not-exist", nil)
	recMissing := httptest.NewRecorder()
	srv.handleAgentInstallInfo(recMissing, reqMissing)
	if recMissing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown server_id, got %d", recMissing.Code)
	}
}

func TestAgentReportAndAutoRegister(t *testing.T) {
	srv, serverRepo := setupAgentTestServer(t)

	report := model.AgentReport{
		ClientID: "test-node-12345",
		Secret:   "test-agent-secret",
		Name:     "HK-Node-01",
		IPv4:     "103.1.2.3",
		Stats: &model.ProbeStats{
			HostName:      "debian-vps",
			OS:            "Debian 12",
			Kernel:        "6.1.0",
			Arch:          "amd64",
			CPUModel:      "Intel Xeon",
			CPUCores:      2,
			UptimeSeconds: 3600,
			CPUPercent:    15.5,
			MemTotal:      2048 * 1024 * 1024,
			MemUsed:       512 * 1024 * 1024,
			MemPercent:    25.0,
			PingLatencyMs: 12,
		},
	}

	payload, _ := json.Marshal(report)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/report", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	srv.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify server was auto-registered in repository
	s, err := serverRepo.GetByID("test-node-12345")
	if err != nil || s == nil {
		t.Fatalf("node test-node-12345 not found in repository: %v", err)
	}

	if s.Name != "HK-Node-01" {
		t.Errorf("expected name HK-Node-01, got %s", s.Name)
	}
	if s.AuthType != model.AuthTypeAgent {
		t.Errorf("expected AuthTypeAgent, got %s", s.AuthType)
	}
	if s.Status != model.ServerStatusOnline {
		t.Errorf("expected online status, got %s", s.Status)
	}

	// 2. 用户在控制台编辑主机，将名称修改为 HK01-SHLII
	s.Name = "HK01-SHLII"
	s.Provider = "DMIT"
	s.BillingPrice = 28.88
	if err := serverRepo.Update(s); err != nil {
		t.Fatalf("failed to update server name: %v", err)
	}

	// 3. Agent 持续发送周期心跳，带原初始命令行名称 HK-Node-01
	payload2, _ := json.Marshal(report)
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/agent/report", bytes.NewReader(payload2))
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on second report, got %d: %s", rec2.Code, rec2.Body.String())
	}

	// 4. 验证心跳决不能覆盖用户编辑后的别名与商家账单信息
	sAfter, err := serverRepo.GetByID("test-node-12345")
	if err != nil || sAfter == nil {
		t.Fatalf("node not found after heartbeat: %v", err)
	}
	if sAfter.Name != "HK01-SHLII" {
		t.Errorf("expected user-edited name HK01-SHLII to be preserved, but was overwritten with: %s", sAfter.Name)
	}
	if sAfter.Provider != "DMIT" || sAfter.BillingPrice != 28.88 {
		t.Errorf("expected provider and billing price to be preserved, got %s / %f", sAfter.Provider, sAfter.BillingPrice)
	}
}

func TestAgentReportDoesNotPersistDockerBridgeAddress(t *testing.T) {
	srv, serverRepo := setupAgentTestServer(t)
	const nodeID = "docker-bridge-node"

	// 首次心跳通常早于 Agent 的异步公网 IP 探测。Docker 端口转发下，
	// 服务端看到的对端是网桥网关；它不是 VPS 地址，应暂时留空。
	first := &model.AgentReport{
		ClientID: nodeID,
		Secret:   "test-agent-secret",
		Name:     "Bridge Test",
		Stats:    &model.ProbeStats{HostName: "bridge-test"},
	}
	if _, err := srv.processAgentReport(first, "172.19.0.1"); err != nil {
		t.Fatalf("首次上报失败: %v", err)
	}

	stored, err := serverRepo.GetByID(nodeID)
	if err != nil || stored == nil {
		t.Fatalf("读取节点失败: %v", err)
	}
	if stored.Host != "" || stored.DetectedIPv4 != "" {
		t.Fatalf("Docker 网桥地址不应入库: host=%q detected_ipv4=%q", stored.Host, stored.DetectedIPv4)
	}

	// 公网探测完成后的下一次心跳应自动补全正确地址。
	second := &model.AgentReport{
		ClientID: nodeID,
		Secret:   "test-agent-secret",
		Name:     "Bridge Test",
		IPv4:     "8.8.8.8",
		Stats:    &model.ProbeStats{HostName: "bridge-test"},
	}
	if _, err := srv.processAgentReport(second, "172.19.0.1"); err != nil {
		t.Fatalf("第二次上报失败: %v", err)
	}

	stored, err = serverRepo.GetByID(nodeID)
	if err != nil || stored == nil {
		t.Fatalf("读取节点失败: %v", err)
	}
	if stored.Host != "8.8.8.8" || stored.DetectedIPv4 != "8.8.8.8" {
		t.Fatalf("应采用 Agent 自报公网 IP: host=%q detected_ipv4=%q", stored.Host, stored.DetectedIPv4)
	}
	if stored.NetworkType != model.NetworkTypeIPv4Only {
		t.Fatalf("公网探测完成后应推断为 IPv4-only，实际为 %q", stored.NetworkType)
	}
}

func TestAgentHeartbeatRepairsPersistedDockerBridgeAddress(t *testing.T) {
	srv, serverRepo := setupAgentTestServer(t)
	const nodeID = "polluted-bridge-node"

	if err := serverRepo.Create(&model.Server{
		ID:           nodeID,
		Name:         "Polluted Node",
		Host:         "172.19.0.1",
		SSHPort:      22,
		AuthType:     model.AuthTypeAgent,
		SSHUser:      "root",
		NetworkType:  model.NetworkTypeDualStack,
		DetectedIPv4: "172.19.0.1",
		Status:       model.ServerStatusOnline,
	}); err != nil {
		t.Fatalf("预置脏节点失败: %v", err)
	}

	report := &model.AgentReport{
		ClientID: nodeID,
		Secret:   "test-agent-secret",
		Name:     "Polluted Node",
		IPv4:     "1.1.1.1",
		Stats:    &model.ProbeStats{HostName: "polluted-node"},
	}
	if _, err := srv.processAgentReport(report, "172.19.0.1"); err != nil {
		t.Fatalf("修复心跳失败: %v", err)
	}

	stored, err := serverRepo.GetByID(nodeID)
	if err != nil || stored == nil {
		t.Fatalf("读取节点失败: %v", err)
	}
	if stored.Host != "1.1.1.1" || stored.DetectedIPv4 != "1.1.1.1" {
		t.Fatalf("存量 Docker 网桥地址未被纠正: host=%q detected_ipv4=%q", stored.Host, stored.DetectedIPv4)
	}
}

func TestNormalizeAgentIPRejectsNonPublicAddresses(t *testing.T) {
	tests := []struct {
		raw      string
		wantIPv4 bool
		want     string
	}{
		{"8.8.8.8", true, "8.8.8.8"},
		{"2001:4860:4860::8888", false, "2001:4860:4860::8888"},
		{"172.19.0.1", true, ""},
		{"10.0.0.1", true, ""},
		{"192.168.1.1", true, ""},
		{"100.64.0.1", true, ""},
		{"127.0.0.1", true, ""},
		{"169.254.1.1", true, ""},
		{"fd00::1", false, ""},
		{"fe80::1", false, ""},
		{"not-an-ip", true, ""},
		{"8.8.8.8", false, ""},
	}
	for _, tt := range tests {
		if got := normalizeAgentIP(tt.raw, tt.wantIPv4); got != tt.want {
			t.Errorf("normalizeAgentIP(%q, %v) = %q, want %q", tt.raw, tt.wantIPv4, got, tt.want)
		}
	}
}

func TestAgentHubPassiveTerminal(t *testing.T) {
	srv, _ := setupAgentTestServer(t)

	// Initially offline
	if srv.agentHub.IsAgentOnline("test-client-1") {
		t.Errorf("expected agent to be offline initially")
	}

	// Requesting terminal when offline should fail immediately
	_, _, err := srv.agentHub.CreateTerminalSession("test-client-1", nil, 120, 36)
	if err == nil {
		t.Fatalf("expected error when requesting terminal from offline agent, got nil")
	}
}

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		v1   string
		v2   string
		want int
	}{
		{"2.0.6", "2.0.5", 1},
		{"2.0.6", "2.0.6", 0},
		{"2.0.5", "2.0.6", -1},
		{"v2.0.6", "2.0.5", 1},
		{"2.0.6", "v2.0.6", 0},
		{"2.1.0", "2.0.9", 1},
		{"2.0.6", "2.1.0", -1},
		{"2.0.6", "dev", 0},
		{"dev", "dev", 0},
		{"", "2.0.6", 0},
		// CalVer format tests: YYYYWWNN (Year 4 digits, Week 2 digits, Seq 2 digits)
		{"20264701", "2.2.55", 1},
		{"2.2.55", "20264701", -1},
		{"20264701", "20264701", 0},
		{"v20264701", "20264701", 0},
		{"20264701", "v20264701", 0},
		{"20264702", "20264701", 1},
		{"20264701", "20264702", -1},
		{"20264801", "20264799", 1},
		{"20270101", "20265201", 1},
	}

	for _, tc := range tests {
		got := compareVersions(tc.v1, tc.v2)
		if got != tc.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", tc.v1, tc.v2, got, tc.want)
		}
	}
}

func TestAgentHeartbeatForRegisteredNode(t *testing.T) {
	srv, serverRepo := setupAgentTestServer(t)

	// Pre-register a node in repository (as if registered previously)
	existingNode := &model.Server{
		ID:       "pre-registered-node-01",
		Name:     "Existing Node",
		Host:     "198.51.100.1",
		AuthType: model.AuthTypeAgent,
		Status:   model.ServerStatusOnline,
	}
	_ = serverRepo.Create(existingNode)

	// 1. Unregistered stranger node with wrong secret -> REJECTED (HTTP 401)
	//密钥错误属于鉴权失败，必须是 401 而非 400，否则运维无法与「数据不合法」区分
	unregisteredReport := model.AgentReport{
		ClientID: "stranger-node-999",
		Secret:   "wrong-secret",
		Stats: &model.ProbeStats{
			HostName: "rogue-host",
		},
	}
	p1, _ := json.Marshal(unregisteredReport)
	r1 := httptest.NewRequest(http.MethodPost, "/api/v1/agent/report", bytes.NewReader(p1))
	r1.Header.Set("Content-Type", "application/json")
	w1 := httptest.NewRecorder()
	srv.Router().ServeHTTP(w1, r1)

	if w1.Code != http.StatusUnauthorized {
		t.Fatalf("expected unregistered node with wrong secret to fail with 401, got %d", w1.Code)
	}

	// 2. 已注册节点上报：密钥正确 → 接受 (HTTP 200)
	registeredReport := model.AgentReport{
		ClientID: "pre-registered-node-01",
		Secret:   "test-agent-secret",
		Stats: &model.ProbeStats{
			HostName:   "existing-host",
			CPUPercent: 42.0,
		},
	}
	p2, _ := json.Marshal(registeredReport)
	r2 := httptest.NewRequest(http.MethodPost, "/api/v1/agent/report", bytes.NewReader(p2))
	r2.Header.Set("Content-Type", "application/json")
	w2 := httptest.NewRecorder()
	srv.Router().ServeHTTP(w2, r2)

	if w2.Code != http.StatusOK {
		t.Fatalf("已注册节点携带正确密钥应被接受, got %d: %s", w2.Code, w2.Body.String())
	}

	stats := srv.probeManager.GetStats("pre-registered-node-01")
	if stats == nil || stats.CPUPercent != 42.0 {
		t.Fatalf("expected stats to be updated for registered node, got %+v", stats)
	}

	// 3. 已注册节点上报但密钥错误 → 必须拒绝。
	// 该接口在 auth 白名单中是公开的，若已注册节点免校验，任意人拿到 client_id
	// 即可冒名上报并改写 servers.Host / DetectedIPv4（进而影响 DDNS 与 SSH 目标）。
	// 历史实现曾把「已注册即放行」写成契约，现已收紧为密钥必须匹配。
	spoofedReport := model.AgentReport{
		ClientID: "pre-registered-node-01",
		Secret:   "wrong-secret",
		IPv4:     "6.6.6.6",
		Stats: &model.ProbeStats{
			HostName:   "rogue-host",
			CPUPercent: 99.0,
		},
	}
	p3, _ := json.Marshal(spoofedReport)
	r3 := httptest.NewRequest(http.MethodPost, "/api/v1/agent/report", bytes.NewReader(p3))
	r3.Header.Set("Content-Type", "application/json")
	w3 := httptest.NewRecorder()
	srv.Router().ServeHTTP(w3, r3)

	if w3.Code != http.StatusUnauthorized {
		t.Fatalf("已注册节点使用错误密钥应返回 401，却返回了 %d", w3.Code)
	}

	// 拒绝后不得污染原有状态
	afterSpoof, err := serverRepo.GetByID("pre-registered-node-01")
	if err != nil || afterSpoof == nil {
		t.Fatalf("读取节点失败: %v", err)
	}
	if afterSpoof.Host == "6.6.6.6" || afterSpoof.DetectedIPv4 == "6.6.6.6" {
		t.Fatalf("伪造上报污染了节点数据: host=%q ipv4=%q", afterSpoof.Host, afterSpoof.DetectedIPv4)
	}
	if afterSpoof.Name != "Existing Node" {
		t.Fatalf("伪造上报改写了节点名称: %q", afterSpoof.Name)
	}
}

func TestProcessAgentReportRejectsConcurrentDuplicateClientID(t *testing.T) {
	srv, serverRepo := setupAgentTestServer(t)
	const sharedID = "shared-node-id-01"

	// 1. 主机 A 首次注册上线
	reportA := model.AgentReport{
		ClientID: sharedID,
		Secret:   "test-agent-secret",
		Name:     "Host-A",
		IPv4:     "1.1.1.1",
		Stats:    &model.ProbeStats{HostName: "vps-a"},
	}
	pA, _ := json.Marshal(reportA)
	rA := httptest.NewRequest(http.MethodPost, "/api/v1/agent/report", bytes.NewReader(pA))
	rA.Header.Set("Content-Type", "application/json")
	wA := httptest.NewRecorder()
	srv.Router().ServeHTTP(wA, rA)
	if wA.Code != http.StatusOK {
		t.Fatalf("主机 A 首次注册应返回 200，got %d: %s", wA.Code, wA.Body.String())
	}

	// 2. 主机 B 在 30 秒内使用同一 client_id 上报：应被 409 拦截，且不得覆盖主机 A 的 IP
	reportB := model.AgentReport{
		ClientID: sharedID,
		Secret:   "test-agent-secret",
		Name:     "Host-B",
		IPv4:     "2.2.2.2",
		Stats:    &model.ProbeStats{HostName: "vps-b"},
	}
	pB, _ := json.Marshal(reportB)
	rB := httptest.NewRequest(http.MethodPost, "/api/v1/agent/report", bytes.NewReader(pB))
	rB.Header.Set("Content-Type", "application/json")
	wB := httptest.NewRecorder()
	srv.Router().ServeHTTP(wB, rB)
	if wB.Code != http.StatusConflict {
		t.Fatalf("重复编码的并发主机 B 应返回 409 Conflict，got %d: %s", wB.Code, wB.Body.String())
	}

	stored, err := serverRepo.GetByID(sharedID)
	if err != nil || stored == nil {
		t.Fatalf("读取节点失败: %v", err)
	}
	if stored.Host != "1.1.1.1" || stored.DetectedIPv4 != "1.1.1.1" {
		t.Fatalf("主机 B 的上报不应覆盖主机 A: host=%q detected_ipv4=%q", stored.Host, stored.DetectedIPv4)
	}

	// 3. 安装预检接口 /api/v1/agent/check-id 验证：
	//    - 错误密钥返回 401
	//    - 已被占用的编码从不同主机请求返回 409
	//    - 未被占用的新编码返回 200
	checkReq := func(clientID, secret, hostname, remoteAddr string) int {
		body, _ := json.Marshal(map[string]string{
			"client_id": clientID,
			"secret":    secret,
			"hostname":  hostname,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/check-id", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = remoteAddr
		rec := httptest.NewRecorder()
		srv.Router().ServeHTTP(rec, req)
		return rec.Code
	}

	if code := checkReq(sharedID, "wrong-secret", "vps-b", "2.2.2.2:12345"); code != http.StatusUnauthorized {
		t.Fatalf("check-id 错误密钥应返回 401，got %d", code)
	}
	if code := checkReq(sharedID, "test-agent-secret", "vps-b", "2.2.2.2:12345"); code != http.StatusConflict {
		t.Fatalf("check-id 已被在线主机占用的编码应返回 409，got %d", code)
	}
	if code := checkReq("brand-new-node-99", "test-agent-secret", "vps-b", "2.2.2.2:12345"); code != http.StatusOK {
		t.Fatalf("check-id 新编码应返回 200，got %d", code)
	}
}
