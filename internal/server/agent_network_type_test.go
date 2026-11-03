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
