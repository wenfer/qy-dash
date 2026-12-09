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

	"github.com/gorilla/websocket"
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
	for _, want := range []string{
		"SUDO_USER", "DOAS_USER", "PKEXEC_UID", "logname", "/proc/self/loginuid",
		"/etc/qy-agent/term.user", "--term-user", `Environment=\"TERM_USER=`, "export TERM_USER=",
		`ARGS="${ARGS} --term-user ${TERM_USER}"`,
		"--stealth", "--stealth-no-tunnel", "--stealth-interval", "--stealth-conn-limit", "--service-name",
		`STEALTH_REPORT=1`, `STEALTH_NO_TUNNEL=1`, "CPUQuota=20%", "MemoryMax=128M",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("script missing token %q", want)
		}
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
	origBridgeCheck := isDockerBridgePeer
	isDockerBridgePeer = func(ip string) bool { return ip == "172.19.0.1" }
	defer func() { isDockerBridgePeer = origBridgeCheck }()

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
	origBridgeCheck := isDockerBridgePeer
	isDockerBridgePeer = func(ip string) bool { return ip == "172.19.0.1" }
	defer func() { isDockerBridgePeer = origBridgeCheck }()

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

func TestNormalizePeerIP(t *testing.T) {
	tests := []struct {
		raw       string
		wantIP    string
		wantIsV4  bool
		wantPriv  bool
	}{
		{"192.168.1.50", "192.168.1.50", true, true},
		{"10.0.0.8", "10.0.0.8", true, true},
		{"172.16.10.20", "172.16.10.20", true, true},
		{"100.64.0.5", "100.64.0.5", true, true},
		{"127.0.0.1", "127.0.0.1", true, true},
		{"::ffff:192.168.1.50", "192.168.1.50", true, true},
		{"fd00::12%eth0", "fd00::12", false, true},
		{"203.0.113.10", "203.0.113.10", true, false},
		{"2001:db8::1", "2001:db8::1", false, false},
		{"0.0.0.0", "", false, false},
		{"169.254.1.1", "", false, false},
		{"fe80::1", "", false, false},
		{"not-an-ip", "", false, false},
	}
	for _, tt := range tests {
		ip, isV4, priv := normalizePeerIP(tt.raw)
		if ip != tt.wantIP || isV4 != tt.wantIsV4 || priv != tt.wantPriv {
			t.Errorf("normalizePeerIP(%q) = (%q, %v, %v), want (%q, %v, %v)",
				tt.raw, ip, isV4, priv, tt.wantIP, tt.wantIsV4, tt.wantPriv)
		}
	}
}

func TestAgentReportUsesPeerIPInIntranet(t *testing.T) {
	srv, serverRepo := setupAgentTestServer(t)

	// 1. 内网节点连接对端为 192.168.1.50，即使节点自身出网探到了宽带公网 IP，也必须保留内网对端 IP。
	report := &model.AgentReport{
		ClientID: "lan-node-01",
		Secret:   "test-agent-secret",
		Name:     "LAN-Server",
		IPv4:     "114.80.12.34",
		IPv6:     "240e::1",
		Stats:    &model.ProbeStats{HostName: "lan-server"},
	}
	if _, err := srv.processAgentReport(report, "192.168.1.50"); err != nil {
		t.Fatalf("内网上报失败: %v", err)
	}
	stored, err := serverRepo.GetByID("lan-node-01")
	if err != nil || stored == nil {
		t.Fatalf("读取内网节点失败: %v", err)
	}
	if stored.Host != "192.168.1.50" || stored.DetectedIPv4 != "192.168.1.50" {
		t.Fatalf("内网节点应取对端内网 IPv4: host=%q detected_ipv4=%q", stored.Host, stored.DetectedIPv4)
	}
	if stored.DetectedIPv6 != "" {
		t.Fatalf("内网 IPv4 连接不应混入宽带 IPv6: %q", stored.DetectedIPv6)
	}

	// 2. 覆盖其它内网网段（10.x / 100.64.x / IPv6 ULA）。
	for _, tc := range []struct {
		id     string
		peer   string
		wantV4 string
		wantV6 string
	}{
		{"lan-10", "10.0.0.8", "10.0.0.8", ""},
		{"lan-cgnat", "100.64.0.5", "100.64.0.5", ""},
		{"lan-ula", "fd00::12", "", "fd00::12"},
	} {
		rep := &model.AgentReport{
			ClientID: tc.id,
			Secret:   "test-agent-secret",
			Name:     tc.id,
			IPv4:     "1.1.1.1",
			Stats:    &model.ProbeStats{HostName: tc.id},
		}
		if _, err := srv.processAgentReport(rep, tc.peer); err != nil {
			t.Fatalf("%s 上报失败: %v", tc.id, err)
		}
		got, _ := serverRepo.GetByID(tc.id)
		if got.Host != tc.peer || got.DetectedIPv4 != tc.wantV4 || got.DetectedIPv6 != tc.wantV6 {
			t.Fatalf("%s IP 不匹配: host=%q v4=%q v6=%q", tc.id, got.Host, got.DetectedIPv4, got.DetectedIPv6)
		}
	}

	// 3. 存量曾误存为公网地址的节点在内网重新心跳后应被纠偏回内网对端 IP。
	if err := serverRepo.Create(&model.Server{
		ID:           "lan-legacy-node",
		Name:         "Legacy LAN",
		Host:         "114.80.12.34",
		SSHPort:      22,
		AuthType:     model.AuthTypeAgent,
		NetworkType:  model.NetworkTypeDualStack,
		DetectedIPv4: "114.80.12.34",
		DetectedIPv6: "240e::1",
		Status:       model.ServerStatusOnline,
	}); err != nil {
		t.Fatalf("预置节点失败: %v", err)
	}
	if _, err := srv.processAgentReport(&model.AgentReport{
		ClientID: "lan-legacy-node",
		Secret:   "test-agent-secret",
		IPv4:     "114.80.12.34",
		IPv6:     "240e::1",
		Stats:    &model.ProbeStats{HostName: "legacy-lan"},
	}, "192.168.1.88"); err != nil {
		t.Fatalf("存量内网节点心跳失败: %v", err)
	}
	fixed, _ := serverRepo.GetByID("lan-legacy-node")
	if fixed.Host != "192.168.1.88" || fixed.DetectedIPv4 != "192.168.1.88" || fixed.DetectedIPv6 != "" {
		t.Fatalf("存量节点未纠偏回内网对端 IP: host=%q v4=%q v6=%q", fixed.Host, fixed.DetectedIPv4, fixed.DetectedIPv6)
	}
}

func TestAgentReportPublicPeerIPPriorityAndDualStack(t *testing.T) {
	srv, serverRepo := setupAgentTestServer(t)

	// 公网连接对端 IPv4 优先于 Agent 自报 IPv4（例如节点出口挂代理时），同时允许补齐双栈 IPv6。
	rep := &model.AgentReport{
		ClientID: "wan-dual-node",
		Secret:   "test-agent-secret",
		Name:     "WAN Dual",
		IPv4:     "198.51.100.99",
		IPv6:     "2001:db8::1",
		Stats:    &model.ProbeStats{HostName: "wan-dual"},
	}
	if _, err := srv.processAgentReport(rep, "203.0.113.10"); err != nil {
		t.Fatalf("公网节点上报失败: %v", err)
	}
	stored, _ := serverRepo.GetByID("wan-dual-node")
	if stored.Host != "203.0.113.10" || stored.DetectedIPv4 != "203.0.113.10" || stored.DetectedIPv6 != "2001:db8::1" {
		t.Fatalf("公网对端/双栈解析异常: host=%q v4=%q v6=%q", stored.Host, stored.DetectedIPv4, stored.DetectedIPv6)
	}
}

func TestAgentReportLocalDeploymentBehindDockerBridgeUsesLocalIP(t *testing.T) {
	origBridgeCheck := isDockerBridgePeer
	origContainerCheck := isInContainer
	isDockerBridgePeer = func(ip string) bool { return ip == "172.19.0.1" }
	isInContainer = func() bool { return true }
	defer func() {
		isDockerBridgePeer = origBridgeCheck
		isInContainer = origContainerCheck
	}()

	srv, serverRepo := setupAgentTestServer(t)

	// 1. 本机部署 + Docker bridge (对端被网关 SNAT 为 172.19.0.1)：应采纳 LocalIP=127.0.0.1，而非出口公网 IP。
	if _, err := srv.processAgentReport(&model.AgentReport{
		ClientID: "local-docker-loopback",
		Secret:   "test-agent-secret",
		Name:     "Local Panel Host",
		IPv4:     "114.80.12.34",
		IPv6:     "240e::1",
		LocalIP:  "127.0.0.1",
		Stats:    &model.ProbeStats{HostName: "local-host"},
	}, "172.19.0.1"); err != nil {
		t.Fatalf("本机回环上报失败: %v", err)
	}
	s1, _ := serverRepo.GetByID("local-docker-loopback")
	if s1.Host != "127.0.0.1" || s1.DetectedIPv4 != "127.0.0.1" || s1.DetectedIPv6 != "" {
		t.Fatalf("本机部署应显示 127.0.0.1 且不混入公网地址: host=%q v4=%q v6=%q", s1.Host, s1.DetectedIPv4, s1.DetectedIPv6)
	}

	// 2. 局域网部署 + Docker bridge：应采纳局域网 LocalIP=192.168.1.50。
	if _, err := srv.processAgentReport(&model.AgentReport{
		ClientID: "local-docker-lan",
		Secret:   "test-agent-secret",
		Name:     "LAN Host",
		IPv4:     "114.80.12.34",
		LocalIP:  "192.168.1.50",
		Stats:    &model.ProbeStats{HostName: "lan-host"},
	}, "172.19.0.1"); err != nil {
		t.Fatalf("局域网上报失败: %v", err)
	}
	s2, _ := serverRepo.GetByID("local-docker-lan")
	if s2.Host != "192.168.1.50" || s2.DetectedIPv4 != "192.168.1.50" || s2.DetectedIPv6 != "" {
		t.Fatalf("局域网部署应显示 192.168.1.50: host=%q v4=%q v6=%q", s2.Host, s2.DetectedIPv4, s2.DetectedIPv6)
	}

	// 3. 存量曾误存为出口公网 IP 的本机节点，带 LocalIP 重新上报后应自动纠偏回 127.0.0.1。
	if err := serverRepo.Create(&model.Server{
		ID:           "local-polluted-legacy",
		Name:         "Polluted Local",
		Host:         "114.80.12.34",
		SSHPort:      22,
		AuthType:     model.AuthTypeAgent,
		NetworkType:  model.NetworkTypeDualStack,
		DetectedIPv4: "114.80.12.34",
		DetectedIPv6: "240e::1",
		Status:       model.ServerStatusOnline,
	}); err != nil {
		t.Fatalf("预置污染节点失败: %v", err)
	}
	if _, err := srv.processAgentReport(&model.AgentReport{
		ClientID: "local-polluted-legacy",
		Secret:   "test-agent-secret",
		IPv4:     "114.80.12.34",
		IPv6:     "240e::1",
		LocalIP:  "127.0.0.1",
		Stats:    &model.ProbeStats{HostName: "polluted-local"},
	}, "172.19.0.1"); err != nil {
		t.Fatalf("存量本机节点纠偏失败: %v", err)
	}
	s3, _ := serverRepo.GetByID("local-polluted-legacy")
	if s3.Host != "127.0.0.1" || s3.DetectedIPv4 != "127.0.0.1" || s3.DetectedIPv6 != "" {
		t.Fatalf("存量本机节点未纠偏回 127.0.0.1: host=%q v4=%q v6=%q", s3.Host, s3.DetectedIPv4, s3.DetectedIPv6)
	}

	// 4. 容器 NAT 网关对端（如 Docker Desktop host.docker.internal 192.168.65.1）+ LocalIP -> 采用 LocalIP。
	if _, err := srv.processAgentReport(&model.AgentReport{
		ClientID: "local-container-nat",
		Secret:   "test-agent-secret",
		Name:     "Container NAT Local",
		IPv4:     "114.80.12.34",
		LocalIP:  "127.0.0.1",
		Stats:    &model.ProbeStats{HostName: "container-nat"},
	}, "192.168.65.1"); err != nil {
		t.Fatalf("容器 NAT 上报失败: %v", err)
	}
	s4, _ := serverRepo.GetByID("local-container-nat")
	if s4.Host != "127.0.0.1" || s4.DetectedIPv4 != "127.0.0.1" {
		t.Fatalf("容器 NAT 下本机节点应显示 127.0.0.1: host=%q v4=%q", s4.Host, s4.DetectedIPv4)
	}

	// 5. 公网对端即使附带伪造 LocalIP=127.0.0.1 也必须被忽略，仍以公网对端 203.0.113.10 为准。
	if _, err := srv.processAgentReport(&model.AgentReport{
		ClientID: "wan-spoofed-local",
		Secret:   "test-agent-secret",
		Name:     "WAN Spoofed",
		IPv4:     "198.51.100.2",
		LocalIP:  "127.0.0.1",
		Stats:    &model.ProbeStats{HostName: "wan-spoof"},
	}, "203.0.113.10"); err != nil {
		t.Fatalf("公网节点上报失败: %v", err)
	}
	s5, _ := serverRepo.GetByID("wan-spoofed-local")
	if s5.Host != "203.0.113.10" || s5.DetectedIPv4 != "203.0.113.10" {
		t.Fatalf("公网对端不应被伪造 LocalIP 覆盖: host=%q v4=%q", s5.Host, s5.DetectedIPv4)
	}

	// 6. 非私网的 LocalIP=8.8.8.8 必须被忽略。
	if _, err := srv.processAgentReport(&model.AgentReport{
		ClientID: "local-invalid-public-localip",
		Secret:   "test-agent-secret",
		Name:     "Invalid LocalIP",
		IPv4:     "198.51.100.3",
		LocalIP:  "8.8.8.8",
		Stats:    &model.ProbeStats{HostName: "invalid-local"},
	}, "172.19.0.1"); err != nil {
		t.Fatalf("非法 LocalIP 测试上报失败: %v", err)
	}
	s6, _ := serverRepo.GetByID("local-invalid-public-localip")
	if s6.Host != "198.51.100.3" || s6.DetectedIPv4 != "198.51.100.3" {
		t.Fatalf("非私网 LocalIP 不应生效: host=%q v4=%q", s6.Host, s6.DetectedIPv4)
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
	rA.RemoteAddr = "1.1.1.1:1234"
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
	rB.RemoteAddr = "2.2.2.2:1234"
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

func TestAgentStealthConfigPersistenceAndLivePush(t *testing.T) {
	srv, serverRepo := setupAgentTestServer(t)

	// 1. Agent registers with --stealth defaults enabled
	report := model.AgentReport{
		ClientID:             "stealth-node-1",
		Secret:               "test-agent-secret",
		Name:                 "Stealth-Host",
		IPv4:                 "203.0.113.77",
		StealthReport:        true,
		StealthIntervalSec:   75,
		StealthConnThreshold: 420,
		Stats:                &model.ProbeStats{HostName: "stealth-vps", TCPConnCount: 12},
	}
	payload, _ := json.Marshal(report)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/report", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on stealth registration, got %d: %s", rec.Code, rec.Body.String())
	}

	var reportResp struct {
		Status      string                    `json:"status"`
		AgentConfig *model.AgentRuntimeConfig `json:"agent_config"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reportResp); err != nil {
		t.Fatal(err)
	}
	if reportResp.AgentConfig == nil || !reportResp.AgentConfig.StealthReport || reportResp.AgentConfig.StealthIntervalSec != 75 || reportResp.AgentConfig.StealthConnThreshold != 420 {
		t.Fatalf("unexpected agent_config in report response: %+v", reportResp.AgentConfig)
	}

	persisted, err := serverRepo.GetByID("stealth-node-1")
	if err != nil || persisted == nil || !persisted.StealthReport || persisted.StealthIntervalSec != 75 || persisted.StealthConnThreshold != 420 {
		t.Fatalf("unexpected persisted stealth fields: %+v (err=%v)", persisted, err)
	}

	// 2. Connect WS tunnel using X-Agent-* headers and verify server pushes FrameConfigPush immediately
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/agent/ws"
	hdr := http.Header{}
	hdr.Set("X-Agent-Client-ID", "stealth-node-1")
	hdr.Set("X-Agent-Secret", "test-agent-secret")
	wsConn, _, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err != nil {
		t.Fatalf("dial agent ws via headers failed: %v", err)
	}
	defer wsConn.Close()

	readConfigPush := func() model.AgentRuntimeConfig {
		t.Helper()
		_ = wsConn.SetReadDeadline(time.Now().Add(3 * time.Second))
		for {
			mt, data, readErr := wsConn.ReadMessage()
			if readErr != nil {
				t.Fatalf("ws ReadMessage failed waiting for FrameConfigPush: %v", readErr)
			}
			if mt != websocket.BinaryMessage {
				continue
			}
			ft, _, p, ok := model.DecodeFrame(data)
			if !ok || ft != model.FrameConfigPush {
				continue
			}
			var cfg model.AgentRuntimeConfig
			if unmErr := json.Unmarshal(p, &cfg); unmErr != nil {
				t.Fatalf("unmarshal FrameConfigPush failed: %v", unmErr)
			}
			return cfg
		}
	}

	initialPush := readConfigPush()
	if !initialPush.StealthReport || initialPush.StealthIntervalSec != 75 || initialPush.StealthConnThreshold != 420 {
		t.Fatalf("unexpected initial WS config push: %+v", initialPush)
	}

	// 3. Update server config via PUT /api/v1/servers/:id (including stealth_no_tunnel) and expect live FrameConfigPush
	tok := srv.GenerateAuthToken("admin", time.Hour)
	updateBody, _ := json.Marshal(map[string]any{
		"name":                   "Stealth-Host",
		"network_type":           "ipv4_only",
		"stealth_report":         true,
		"stealth_interval_sec":   120,
		"stealth_conn_threshold": 550,
		"stealth_no_tunnel":      true,
	})
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/servers/stealth-node-1", bytes.NewReader(updateBody))
	putReq.Header.Set("Authorization", "Bearer "+tok)
	putReq.Header.Set("Content-Type", "application/json")
	putRec := httptest.NewRecorder()
	srv.Router().ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT server update failed: %d: %s", putRec.Code, putRec.Body.String())
	}

	livePush := readConfigPush()
	if !livePush.StealthReport || livePush.StealthIntervalSec != 120 || livePush.StealthConnThreshold != 550 || !livePush.StealthNoTunnel {
		t.Fatalf("expected live FrameConfigPush with 120s/550 conns/no_tunnel=true, got %+v", livePush)
	}

	// 4. Verify stealth nodes are excluded from remote proxy fetch candidates and PingScheduler dispatch
	avail, err := srv.ListAvailableNodes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range avail {
		if n.ID == "stealth-node-1" {
			t.Fatalf("stealth node must not appear in ListAvailableNodes remote fetch pool")
		}
	}

	if srv.pingScheduler != nil {
		srv.pingScheduler.dispatchTasks([]*model.PingTask{{
			ID:        "task-skip-stealth",
			Name:      "Ping Check",
			Enabled:   true,
			Type:      model.PingTaskTCP,
			Target:    "1.1.1.1:443",
			TimeoutMs: 2000,
		}})
		_ = wsConn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		for {
			mt, data, rErr := wsConn.ReadMessage()
			if rErr != nil {
				break
			}
			if mt == websocket.BinaryMessage {
				if ft, _, _, ok := model.DecodeFrame(data); ok && ft == model.FramePingTask {
					t.Fatalf("PingScheduler must not dispatch ping tasks to stealth node")
				}
			}
		}
	}
}
