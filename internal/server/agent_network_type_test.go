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
	"qy-dash/internal/store"
)

// TestAgentHeartbeatDoesNotOverwriteIPv6OnlyNetworkType 确保用户显式指定的 IPv6-Only 网络类型
// 绝不会在 Agent 心跳上报时被强行改写回 dual_stack。
func TestAgentHeartbeatDoesNotOverwriteIPv6OnlyNetworkType(t *testing.T) {
	dir := t.TempDir()
	db, err := store.InitDB(dir + "/test_nettype.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	probeMgr := probe.NewManager(repo, nodeRepo, nil, 10*time.Second)

	srv := &model.Server{
		ID:           "test-ipv6-server",
		Name:         "IPv6-Machine",
		Host:         "2001:db8::1",
		SSHPort:      22,
		AuthType:     model.AuthTypeAgent,
		SSHUser:      "root",
		NetworkType:  model.NetworkTypeIPv6Only,
		DetectedIPv6: "2001:db8::1",
		DetectedIPv4: "",
		Status:       model.ServerStatusOnline,
	}
	if err := repo.Create(srv); err != nil {
		t.Fatal(err)
	}

	s := &Server{
		serverRepo:   repo,
		probeManager: probeMgr,
	}

	// 模拟该 IPv6-only 机器的 Agent 发送心跳报告，由于 NAT64 / 代理探针返回了某个 IPv4 (如 198.51.100.99)
	report := &model.AgentReport{
		ClientID: srv.ID,
		Secret:   s.getAgentSecret(),
		Name:     srv.Name,
		IPv4:     "198.51.100.99", // 探针测出的不可用/共享出口 IPv4
		IPv6:     "2001:db8::1",
		Stats: &model.ProbeStats{
			SSHReachable: true,
		},
	}

	_, err = s.processAgentReport(report, "198.51.100.99")
	if err != nil {
		t.Fatalf("processAgentReport 失败: %v", err)
	}

	// 再次从数据库获取服务器状态
	after, err := repo.GetByID(srv.ID)
	if err != nil {
		t.Fatal(err)
	}

	if after.NetworkType != model.NetworkTypeIPv6Only {
		t.Fatalf("网络类型应保持为 ipv6_only，实际被篡改为: %s", after.NetworkType)
	}
	if after.DetectedIPv4 != "" {
		t.Fatalf("ipv6_only 机器的 DetectedIPv4 应保持为空，实际为: %s", after.DetectedIPv4)
	}
	if after.Host != "2001:db8::1" {
		t.Fatalf("ipv6_only 机器的 Host 应保持为 IPv6 地址，实际为: %s", after.Host)
	}
	if after.ResolvedIPv4() != "" {
		t.Fatalf("ipv6_only 机器的 ResolvedIPv4() 必须返回空，实际为: %s", after.ResolvedIPv4())
	}
	if after.ResolvedIPv6() != "2001:db8::1" {
		t.Fatalf("ipv6_only 机器的 ResolvedIPv6() 必须返回 2001:db8::1，实际为: %s", after.ResolvedIPv6())
	}
}

// TestUpdateServerToIPv6OnlyCleansDetectedIPv4 确保在管理后台手动修改服务器为 ipv6_only 时，
// 会自动清除不可用的 DetectedIPv4 并将 Host 指向可用 IPv6。
func TestUpdateServerToIPv6OnlyCleansDetectedIPv4(t *testing.T) {
	dir := t.TempDir()
	db, err := store.InitDB(dir + "/test_update_nettype.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := store.NewServerRepository(db)
	srv := &model.Server{
		ID:           "test-node-to-ipv6",
		Name:         "Dual-Node",
		Host:         "198.51.100.5",
		SSHPort:      22,
		AuthType:     model.AuthTypeAgent,
		SSHUser:      "root",
		NetworkType:  model.NetworkTypeDualStack,
		DetectedIPv4: "198.51.100.5",
		DetectedIPv6: "2001:db8::88",
		Status:       model.ServerStatusOnline,
	}
	if err := repo.Create(srv); err != nil {
		t.Fatal(err)
	}

	s := &Server{
		serverRepo: repo,
	}

	body, _ := json.Marshal(map[string]any{
		"name":         "Dual-Node",
		"network_type": "ipv6_only",
	})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/servers/"+srv.ID, bytes.NewReader(body))
	w := httptest.NewRecorder()

	s.handleServerByID(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("修改服务器失败: %d %s", w.Code, w.Body.String())
	}

	after, err := repo.GetByID(srv.ID)
	if err != nil {
		t.Fatal(err)
	}

	if after.NetworkType != model.NetworkTypeIPv6Only {
		t.Fatalf("NetworkType 应为 ipv6_only, got %s", after.NetworkType)
	}
	if after.DetectedIPv4 != "" {
		t.Fatalf("DetectedIPv4 应被清空, got %s", after.DetectedIPv4)
	}
	if after.Host != "2001:db8::88" {
		t.Fatalf("Host 应自动同步为可用 IPv6 2001:db8::88, got %s", after.Host)
	}
}

// TestUpdateNATServerManualIPv4 确保 NAT 机器最初仅识别到 IPv6 时，
// 用户可在控制台手动指定公网/NAT入口 IPv4，且后续 Agent 心跳不会用出口网关 IP 覆盖手动指定的入口 IPv4。
func TestUpdateNATServerManualIPv4(t *testing.T) {
	dir := t.TempDir()
	db, err := store.InitDB(dir + "/test_nat_manual_ipv4.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	probeMgr := probe.NewManager(repo, nodeRepo, nil, 10*time.Second)

	// 初始状态：NAT 机器仅识别到 IPv6，未能识别到 IPv4
	srv := &model.Server{
		ID:           "test-nat-node-1",
		Name:         "NAT-Node",
		Host:         "2400:8902::55",
		SSHPort:      22,
		AuthType:     model.AuthTypeAgent,
		SSHUser:      "root",
		NetworkType:  model.NetworkTypeIPv6Only,
		DetectedIPv6: "2400:8902::55",
		DetectedIPv4: "",
		Status:       model.ServerStatusOnline,
	}
	if err := repo.Create(srv); err != nil {
		t.Fatal(err)
	}

	s := &Server{
		serverRepo:   repo,
		probeManager: probeMgr,
	}

	// 1. 用户在管理后台编辑服务器：配置为 ipv4_nat，填入端口段 10000-10020，并手动指定公网入口 IPv4 103.150.214.50
	manualV4 := "103.150.214.50"
	body, _ := json.Marshal(map[string]any{
		"name":           "NAT-Node",
		"network_type":   "ipv4_nat",
		"nat_port_range": "10000-10020",
		"ipv4":           manualV4,
	})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/servers/"+srv.ID, bytes.NewReader(body))
	w := httptest.NewRecorder()

	s.handleServerByID(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("更新服务器为 IPv4 NAT 失败: %d %s", w.Code, w.Body.String())
	}

	after, err := repo.GetByID(srv.ID)
	if err != nil {
		t.Fatal(err)
	}

	if after.NetworkType != model.NetworkTypeIPv4NAT {
		t.Fatalf("NetworkType 应为 ipv4_nat, got %s", after.NetworkType)
	}
	if after.DetectedIPv4 != manualV4 {
		t.Fatalf("DetectedIPv4 应为手动指定的 %s, got %s", manualV4, after.DetectedIPv4)
	}
	if after.Host != manualV4 {
		t.Fatalf("Host 应自动同步为手动指定的 IPv4 %s, got %s", manualV4, after.Host)
	}
	if after.ResolvedIPv4() != manualV4 {
		t.Fatalf("ResolvedIPv4() 应返回 %s, got %s", manualV4, after.ResolvedIPv4())
	}

	// 2. 模拟随后 Agent 发送心跳，由于 NAT 出口探测拿到了出口网关 IP 198.51.100.1
	// 验证：对于 NAT 机器，严禁用出口网关 IP 覆盖用户手动填写的公网入口映射 IP
	report := &model.AgentReport{
		ClientID: srv.ID,
		Secret:   s.getAgentSecret(),
		Name:     srv.Name,
		IPv4:     "198.51.100.1", // 出口网关 IP
		IPv6:     "2400:8902::55",
		Stats: &model.ProbeStats{
			SSHReachable: true,
		},
	}

	_, err = s.processAgentReport(report, "2400:8902::55")
	if err != nil {
		t.Fatalf("processAgentReport 失败: %v", err)
	}

	after2, err := repo.GetByID(srv.ID)
	if err != nil {
		t.Fatal(err)
	}

	if after2.DetectedIPv4 != manualV4 {
		t.Fatalf("Agent 心跳绝不能覆盖 NAT 机器手动配置的入口 IPv4: got %s, want %s", after2.DetectedIPv4, manualV4)
	}
	if after2.Host != manualV4 {
		t.Fatalf("Host 绝不能被覆盖: got %s, want %s", after2.Host, manualV4)
	}
}

// TestUpdateServerInvalidIPv4Rejected 验证输入不合法的 IPv4 地址时返回 400
func TestUpdateServerInvalidIPv4Rejected(t *testing.T) {
	dir := t.TempDir()
	db, err := store.InitDB(dir + "/test_invalid_ipv4.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := store.NewServerRepository(db)
	srv := &model.Server{
		ID:          "test-node-invalid-ip",
		Name:        "Test-Node",
		Host:        "1.1.1.1",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	if err := repo.Create(srv); err != nil {
		t.Fatal(err)
	}

	s := &Server{serverRepo: repo}

	body, _ := json.Marshal(map[string]any{
		"name": "Test-Node",
		"ipv4": "999.888.777.666",
	})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/servers/"+srv.ID, bytes.NewReader(body))
	w := httptest.NewRecorder()

	s.handleServerByID(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("不合法的 IPv4 应返回 400 Bad Request, got %d", w.Code)
	}
}

// TestAutoRegisteredIPv6NodeCanReportIPv4Later 验证刚上报时因异步延时只有 IPv6 的节点，
// 后续心跳探测出公网 IPv4 后能正常写入 DetectedIPv4 并变为双栈，不会被锁死为仅 IPv6。
func TestAutoRegisteredIPv6NodeCanReportIPv4Later(t *testing.T) {
	dir := t.TempDir()
	db, err := store.InitDB(dir + "/test_async_v4.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	probeMgr := probe.NewManager(repo, nodeRepo, nil, 10*time.Second)
	s := &Server{
		serverRepo:   repo,
		probeManager: probeMgr,
	}

	clientID := "node-async-v4-test"

	// 1. 首次心跳包（注册）：因为异步探测时间差，IPv4 暂时为空，只有 IPv6
	firstReport := &model.AgentReport{
		ClientID: clientID,
		Secret:   s.getAgentSecret(),
		Name:     "Async-Node",
		IPv4:     "",
		IPv6:     "2401:b60:d:9a::1",
		Stats: &model.ProbeStats{
			SSHReachable: true,
		},
	}
	_, err = s.processAgentReport(firstReport, "2401:b60:d:9a::1")
	if err != nil {
		t.Fatalf("first report failed: %v", err)
	}

	after1, err := repo.GetByID(clientID)
	if err != nil {
		t.Fatal(err)
	}
	if after1.DetectedIPv6 != "2401:b60:d:9a::1" {
		t.Fatalf("first report should store IPv6, got %s", after1.DetectedIPv6)
	}

	// 2. 第二次心跳包：Agent 异步探测到了 IPv4 (如 89.185.24.30)
	secondReport := &model.AgentReport{
		ClientID: clientID,
		Secret:   s.getAgentSecret(),
		IPv4:     "89.185.24.30",
		IPv6:     "2401:b60:d:9a::1",
		Stats: &model.ProbeStats{
			SSHReachable: true,
		},
	}
	_, err = s.processAgentReport(secondReport, "2401:b60:d:9a::1")
	if err != nil {
		t.Fatalf("second report failed: %v", err)
	}

	after2, err := repo.GetByID(clientID)
	if err != nil {
		t.Fatal(err)
	}
	if after2.DetectedIPv4 != "89.185.24.30" {
		t.Fatalf("second report should update DetectedIPv4 to 89.185.24.30, got %s", after2.DetectedIPv4)
	}
	if after2.DetectedIPv6 != "2401:b60:d:9a::1" {
		t.Fatalf("DetectedIPv6 should be preserved, got %s", after2.DetectedIPv6)
	}
	if after2.ResolvedIPv4() != "89.185.24.30" {
		t.Fatalf("ResolvedIPv4() should return 89.185.24.30, got %s", after2.ResolvedIPv4())
	}
}

// TestAutoRegisteredIPv4NodeCanReportIPv6LaterAndAutoUpgradeToDualStack 验证机器创建时仅有 IPv4，
// 后续 VPS 配置了 IPv6 后，探针上报公网 IPv6 能自动存入 DetectedIPv6 并自动升级为双栈节点。
func TestAutoRegisteredIPv4NodeCanReportIPv6LaterAndAutoUpgradeToDualStack(t *testing.T) {
	dir := t.TempDir()
	db, err := store.InitDB(dir + "/test_v4_to_v6.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	probeMgr := probe.NewManager(repo, nodeRepo, nil, 10*time.Second)
	s := &Server{
		serverRepo:   repo,
		probeManager: probeMgr,
	}

	clientID := "node-v4-to-v6-test"

	// 1. 首次上报注册：仅有 IPv4，初始识别为 ipv4_only
	firstReport := &model.AgentReport{
		ClientID: clientID,
		Secret:   s.getAgentSecret(),
		Name:     "V4-Init-Node",
		IPv4:     "154.21.34.56",
		IPv6:     "",
		Stats: &model.ProbeStats{
			SSHReachable: true,
		},
	}
	_, err = s.processAgentReport(firstReport, "154.21.34.56")
	if err != nil {
		t.Fatalf("first report failed: %v", err)
	}

	after1, err := repo.GetByID(clientID)
	if err != nil {
		t.Fatal(err)
	}
	if after1.NetworkType != model.NetworkTypeIPv4Only {
		t.Fatalf("首次上报仅有 IPv4 应为 ipv4_only, got %s", after1.NetworkType)
	}
	if after1.DetectedIPv4 != "154.21.34.56" {
		t.Fatalf("DetectedIPv4 应为 154.21.34.56, got %s", after1.DetectedIPv4)
	}
	if after1.DetectedIPv6 != "" {
		t.Fatalf("初始 DetectedIPv6 应为空, got %s", after1.DetectedIPv6)
	}

	// 2. 后续机器配置了 IPv6，Agent 探测到 IPv6 并上报
	secondReport := &model.AgentReport{
		ClientID: clientID,
		Secret:   s.getAgentSecret(),
		IPv4:     "154.21.34.56",
		IPv6:     "2400:8902::55",
		Stats: &model.ProbeStats{
			SSHReachable: true,
		},
	}
	_, err = s.processAgentReport(secondReport, "154.21.34.56")
	if err != nil {
		t.Fatalf("second report failed: %v", err)
	}

	after2, err := repo.GetByID(clientID)
	if err != nil {
		t.Fatal(err)
	}
	if after2.DetectedIPv6 != "2400:8902::55" {
		t.Fatalf("配置 IPv6 后 DetectedIPv6 应被自动更新为 2400:8902::55, got %s", after2.DetectedIPv6)
	}
	if after2.NetworkType != model.NetworkTypeDualStack {
		t.Fatalf("上报 IPv6 后网络类型应自动升级为 dual_stack, got %s", after2.NetworkType)
	}
	if after2.DetectedIPv4 != "154.21.34.56" {
		t.Fatalf("DetectedIPv4 必须保持保留, got %s", after2.DetectedIPv4)
	}
	if after2.ResolvedIPv6() != "2400:8902::55" {
		t.Fatalf("ResolvedIPv6() 应返回 2400:8902::55, got %s", after2.ResolvedIPv6())
	}
	if after2.ResolvedIPv4() != "154.21.34.56" {
		t.Fatalf("ResolvedIPv4() 应返回 154.21.34.56, got %s", after2.ResolvedIPv4())
	}
}

// TestManualDualStackServerCanReceiveIPv6FromAgent 验证用户手动将服务器修改为双栈后，
// Agent 后续心跳上报 IPv6 地址能顺利写入 DetectedIPv6，不会被丢弃。
func TestManualDualStackServerCanReceiveIPv6FromAgent(t *testing.T) {
	dir := t.TempDir()
	db, err := store.InitDB(dir + "/test_manual_dualstack.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	probeMgr := probe.NewManager(repo, nodeRepo, nil, 10*time.Second)
	s := &Server{
		serverRepo:   repo,
		probeManager: probeMgr,
	}

	clientID := "node-manual-dualstack"
	srv := &model.Server{
		ID:           clientID,
		Name:         "Manual-Dual-Node",
		Host:         "198.51.100.22",
		SSHPort:      22,
		AuthType:     model.AuthTypeAgent,
		SSHUser:      "root",
		NetworkType:  model.NetworkTypeDualStack,
		DetectedIPv4: "198.51.100.22",
		DetectedIPv6: "",
		Status:       model.ServerStatusOnline,
	}
	if err := repo.Create(srv); err != nil {
		t.Fatal(err)
	}

	// 模拟 Agent 发送带有 IPv6 的心跳上报
	report := &model.AgentReport{
		ClientID: clientID,
		Secret:   s.getAgentSecret(),
		IPv4:     "198.51.100.22",
		IPv6:     "2600:1f18::99",
		Stats: &model.ProbeStats{
			SSHReachable: true,
		},
	}
	_, err = s.processAgentReport(report, "198.51.100.22")
	if err != nil {
		t.Fatalf("processAgentReport failed: %v", err)
	}

	after, err := repo.GetByID(clientID)
	if err != nil {
		t.Fatal(err)
	}
	if after.DetectedIPv6 != "2600:1f18::99" {
		t.Fatalf("双栈模式下心跳上报的 IPv6 应写入 DetectedIPv6, got %s", after.DetectedIPv6)
	}
	if after.NetworkType != model.NetworkTypeDualStack {
		t.Fatalf("网络类型应为 dual_stack, got %s", after.NetworkType)
	}
}

// TestUpdateServerWithManualIPv6 验证通过管理后台手动指定 IPv6 并设为双栈时能成功保存
func TestUpdateServerWithManualIPv6(t *testing.T) {
	dir := t.TempDir()
	db, err := store.InitDB(dir + "/test_manual_v6_api.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := store.NewServerRepository(db)
	s := &Server{serverRepo: repo}

	srv := &model.Server{
		ID:           "test-node-manual-v6",
		Name:         "Test-Node-V6",
		Host:         "198.51.100.33",
		SSHPort:      22,
		AuthType:     model.AuthTypeAgent,
		NetworkType:  model.NetworkTypeIPv4Only,
		DetectedIPv4: "198.51.100.33",
		DetectedIPv6: "",
		Status:       model.ServerStatusOnline,
	}
	if err := repo.Create(srv); err != nil {
		t.Fatal(err)
	}

	body, _ := json.Marshal(map[string]any{
		"name":         "Test-Node-V6",
		"network_type": "dual_stack",
		"ipv6":         "2400:8902::88",
	})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/servers/"+srv.ID, bytes.NewReader(body))
	w := httptest.NewRecorder()

	s.handleServerByID(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("更新服务器失败: %d %s", w.Code, w.Body.String())
	}

	after, err := repo.GetByID(srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.DetectedIPv6 != "2400:8902::88" {
		t.Fatalf("手动指定的 IPv6 应保存至 DetectedIPv6, got %s", after.DetectedIPv6)
	}
	if after.NetworkType != model.NetworkTypeDualStack {
		t.Fatalf("网络类型应为 dual_stack, got %s", after.NetworkType)
	}
}
