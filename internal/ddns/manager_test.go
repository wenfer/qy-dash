package ddns

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

// newTestManager builds a Manager wired to a throwaway SQLite database.
func newTestManager(t *testing.T) (*Manager, *store.ServerRepository, *store.NodeRepository, *store.SettingsRepository) {
	t.Helper()

	tempDir, err := os.MkdirTemp("", "qy-ddns-test-*")
	if err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(tempDir) })
	t.Setenv("HOME", tempDir)

	db, err := store.InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatalf("初始化数据库失败: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	crypto, err := config.NewCryptoService("test-passphrase-abc", tempDir)
	if err != nil {
		t.Fatalf("初始化加密模块失败: %v", err)
	}

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)

	return NewManager(serverRepo, nodeRepo, settingsRepo, crypto), serverRepo, nodeRepo, settingsRepo
}

func TestDescribeChange(t *testing.T) {
	tests := []struct {
		name   string
		old    ipPair
		cur    ipPair
		expect string
	}{
		{
			name:   "IPv4 漂移",
			old:    ipPair{V4: "1.1.1.1"},
			cur:    ipPair{V4: "2.2.2.2"},
			expect: "IPv4 1.1.1.1 → 2.2.2.2",
		},
		{
			name:   "IPv6 漂移",
			old:    ipPair{V6: "2001:db8::1"},
			cur:    ipPair{V6: "2001:db8::2"},
			expect: "IPv6 2001:db8::1 → 2001:db8::2",
		},
		{
			name:   "新增 IPv4",
			old:    ipPair{},
			cur:    ipPair{V4: "3.3.3.3"},
			expect: "新增 IPv4 3.3.3.3",
		},
		{
			name:   "新增 IPv6",
			old:    ipPair{},
			cur:    ipPair{V6: "2001:db8::5"},
			expect: "新增 IPv6 2001:db8::5",
		},
		{
			name:   "缺失后修正为 IPv4",
			old:    ipPair{},
			cur:    ipPair{V4: "4.4.4.4"},
			expect: "新增 IPv4 4.4.4.4",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := describeChange(tt.old, tt.cur); got != tt.expect {
				t.Fatalf("describeChange() = %q, 期望 %q", got, tt.expect)
			}
		})
	}
}

func TestListWithDomainOnlyReturnsBoundNodes(t *testing.T) {
	mgr, serverRepo, nodeRepo, _ := newTestManager(t)

	srv := &model.Server{
		ID:          "srv-1",
		Name:        "Test-Node",
		Host:        "10.0.0.1",
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	if err := serverRepo.Create(srv); err != nil {
		t.Fatalf("创建服务器失败: %v", err)
	}

	// 节点 A：由面板创建了 Cloudflare 记录，应纳入维护
	bound := &model.XrayNode{
		ServerID:            "srv-1",
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		Domain:              "hk-01.example.com",
		CFRecordIDV4:        "managed-a-record",
		PrivateKeyEncrypted: []byte("test-privkey"),
	}
	if err := nodeRepo.Create(bound); err != nil {
		t.Fatalf("创建绑定节点失败: %v", err)
	}

	// 节点 B：未绑定域名（直连 IP），不应纳入维护
	srv2 := &model.Server{
		ID:          "srv-2",
		Name:        "Test-Node-2",
		Host:        "10.0.0.2",
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	if err := serverRepo.Create(srv2); err != nil {
		t.Fatalf("创建第二台服务器失败: %v", err)
	}
	unbound := &model.XrayNode{
		ServerID:            "srv-2",
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          8443,
		Domain:              "",
		PrivateKeyEncrypted: []byte("test-privkey"),
	}
	if err := nodeRepo.Create(unbound); err != nil {
		t.Fatalf("创建未绑定节点失败: %v", err)
	}
	if err := serverRepo.Create(&model.Server{ID: "srv-manual", Name: "Manual DNS", Host: "203.0.113.10"}); err != nil {
		t.Fatal(err)
	}
	if err := nodeRepo.Create(&model.XrayNode{
		ServerID: "srv-manual", Protocol: model.ProtocolVLESSReality,
		Domain: "manual.example.net", PrivateKeyEncrypted: []byte("test-privkey"),
	}); err != nil {
		t.Fatal(err)
	}

	nodes, err := mgr.nodeRepo.ListWithDomain()
	if err != nil {
		t.Fatalf("查询绑定节点失败: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("期望 1 个绑定域名节点，实际得到 %d", len(nodes))
	}
	if nodes[0].Domain != "hk-01.example.com" {
		t.Fatalf("期望域名 hk-01.example.com，实际得到 %q", nodes[0].Domain)
	}
	if outcome, err := mgr.SyncServer(context.Background(), "srv-manual"); err != nil || outcome != nil {
		t.Fatalf("manual DNS must not require Cloudflare credentials or trigger synchronization: %+v, %v", outcome, err)
	}
}

func TestSyncServerSkipsUnboundNode(t *testing.T) {
	mgr, serverRepo, nodeRepo, _ := newTestManager(t)

	srv := &model.Server{
		ID:          "srv-unbound",
		Name:        "Direct-Node",
		Host:        "198.51.100.10",
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	if err := serverRepo.Create(srv); err != nil {
		t.Fatalf("创建服务器失败: %v", err)
	}
	if err := nodeRepo.Create(&model.XrayNode{
		ServerID:            "srv-unbound",
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		PrivateKeyEncrypted: []byte("test-privkey"),
	}); err != nil {
		t.Fatalf("创建节点失败: %v", err)
	}

	// 未绑定域名的节点应直接返回 nil，不报错也不触发任何 Cloudflare 调用
	outcome, err := mgr.SyncServer(context.Background(), "srv-unbound")
	if err != nil {
		t.Fatalf("未绑定节点不应报错: %v", err)
	}
	if outcome != nil {
		t.Fatalf("未绑定节点期望返回 nil outcome，实际得到 %+v", outcome)
	}
}

func TestReconcileNodeWithoutPublicIP(t *testing.T) {
	mgr, serverRepo, nodeRepo, _ := newTestManager(t)

	// 主机名为域名形式但解析不出 IP，ResolvedIPv4/6 都应为空
	srv := &model.Server{
		ID:          "srv-noip",
		Name:        "No-Public-IP",
		Host:        "no-such-host.invalid",
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOffline,
	}
	if err := serverRepo.Create(srv); err != nil {
		t.Fatalf("创建服务器失败: %v", err)
	}
	if err := nodeRepo.Create(&model.XrayNode{
		ServerID:            "srv-noip",
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		Domain:              "noip.example.com",
		PrivateKeyEncrypted: []byte("test-privkey"),
	}); err != nil {
		t.Fatalf("创建节点失败: %v", err)
	}

	// 传入空 token 的 CF 配置：不应触发任何 API 调用，
	// 而是在检测到无有效 IP 后直接给出可读结论
	cfCfg := &model.CloudflareConfig{APIToken: "", ZoneID: "zone-x"}
	outcome := mgr.reconcileNode(context.Background(), &model.XrayNode{
		ID:       "node-noip",
		ServerID: "srv-noip",
		Domain:   "noip.example.com",
	}, cfCfg, false)

	if outcome == nil {
		t.Fatal("期望返回 outcome，实际为 nil")
	}
	if outcome.Changed {
		t.Error("无有效 IP 时不应发生变更")
	}
	if outcome.Error != "" {
		t.Errorf("无有效 IP 属于正常跳过，不应记为错误: %s", outcome.Error)
	}
	if outcome.Reason == "" {
		t.Error("应说明跳过的原因")
	}
}

func TestSweepWithoutCloudflareTokenFails(t *testing.T) {
	mgr, serverRepo, nodeRepo, _ := newTestManager(t)

	srv := &model.Server{
		ID:          "srv-cf",
		Name:        "CF-Node",
		Host:        "203.0.113.5",
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	if err := serverRepo.Create(srv); err != nil {
		t.Fatalf("创建服务器失败: %v", err)
	}
	if err := nodeRepo.Create(&model.XrayNode{
		ServerID:            "srv-cf",
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		Domain:              "cf.example.com",
		CFRecordIDV4:        "managed-a-record",
		PrivateKeyEncrypted: []byte("test-privkey"),
	}); err != nil {
		t.Fatalf("创建节点失败: %v", err)
	}

	// 存在待维护节点但未配置 Token，应明确报错而非静默跳过
	if _, err := mgr.Sweep(context.Background()); err == nil {
		t.Fatal("未配置 Cloudflare Token 时 Sweep 应返回错误")
	}
}

func TestSweepWithNoNodesSucceedsWithoutToken(t *testing.T) {
	mgr, _, _, _ := newTestManager(t)

	// 没有任何绑定域名的节点时，不应因缺少 Token 而报错
	outcomes, err := mgr.Sweep(context.Background())
	if err != nil {
		t.Fatalf("无节点时 Sweep 不应报错: %v", err)
	}
	if len(outcomes) != 0 {
		t.Fatalf("期望 0 条结果，实际得到 %d", len(outcomes))
	}
}

func TestConfigRoundTrip(t *testing.T) {
	mgr, _, _, _ := newTestManager(t)

	// 默认配置
	cfg := mgr.LoadConfig()
	if cfg.Enabled {
		t.Error("默认应为关闭状态")
	}
	if cfg.Interval != model.DefaultDDNSInterval {
		t.Errorf("默认间隔应为 %v，实际得到 %v", model.DefaultDDNSInterval, cfg.Interval)
	}

	// 超出范围的值应被收敛
	cfg.Enabled = true
	cfg.Interval = time.Nanosecond // 小于下限
	cfg.NormalizeInterval()
	if cfg.Interval != model.MinDDNSInterval {
		t.Errorf("过小的间隔应收敛到下限，实际得到 %v", cfg.Interval)
	}

	cfg.Interval = 100 * time.Hour // 大于上限
	cfg.NormalizeInterval()
	if cfg.Interval != model.MaxDDNSInterval {
		t.Errorf("过大的间隔应收敛到上限，实际得到 %v", cfg.Interval)
	}

	// 非正值应回落到默认
	cfg.Interval = 0
	cfg.NormalizeInterval()
	if cfg.Interval != model.DefaultDDNSInterval {
		t.Errorf("零值应回落默认，实际得到 %v", cfg.Interval)
	}
}

func TestSaveConfigPersistsEnabledFlag(t *testing.T) {
	mgr, _, _, _ := newTestManager(t)

	// SaveConfig 在 Enabled=false 时不会触发后台巡检，可安全用于测试
	if err := mgr.SaveConfig(context.Background(), model.DDNSConfig{
		Enabled:  false,
		Interval: 5 * time.Minute,
	}); err != nil {
		t.Fatalf("保存配置失败: %v", err)
	}

	reloaded := mgr.LoadConfig()
	if reloaded.Enabled {
		t.Error("期望保存后仍为关闭状态")
	}
	if reloaded.Interval != 5*time.Minute {
		t.Errorf("期望间隔 5m，实际得到 %v", reloaded.Interval)
	}
}

func TestInflightGuardPreventsConcurrentSync(t *testing.T) {
	mgr, _, _, _ := newTestManager(t)

	if !mgr.acquire("node-x") {
		t.Fatal("首次 acquire 应成功")
	}
	if mgr.acquire("node-x") {
		t.Error("同一节点重复 acquire 应被拒绝")
	}
	mgr.release("node-x")
	if !mgr.acquire("node-x") {
		t.Error("release 后应可再次 acquire")
	}
}

func TestCacheMatch(t *testing.T) {
	mgr, _, _, _ := newTestManager(t)

	cur := ipPair{V4: "1.2.3.4", V6: "2001:db8::1"}

	// 未缓存时不应命中
	if mgr.matchesCache("n1", cur) {
		t.Error("未缓存的节点不应命中缓存")
	}

	mgr.setCache("n1", cur)
	if !mgr.matchesCache("n1", cur) {
		t.Error("IP 一致时期望命中缓存")
	}

	// IPv4 变化应导致缓存失效
	if mgr.matchesCache("n1", ipPair{V4: "5.6.7.8", V6: "2001:db8::1"}) {
		t.Error("IPv4 变化时期望缓存失效")
	}
	// IPv6 变化同样应导致失效
	if mgr.matchesCache("n1", ipPair{V4: "1.2.3.4", V6: "2001:db8::99"}) {
		t.Error("IPv6 变化时期望缓存失效")
	}
}

func TestStopIsIdempotent(t *testing.T) {
	mgr, _, _, _ := newTestManager(t)

	mgr.Stop()
	// Stop 带有 sync.Once，重复调用不应 panic
	mgr.Stop()
}

func TestPerNodeDDNSWhenGlobalDisabled(t *testing.T) {
	mgr, serverRepo, nodeRepo, _ := newTestManager(t)

	// 全局 DDNS 默认关闭
	if mgr.LoadConfig().Enabled {
		t.Fatal("全局 DDNS 默认应关闭")
	}

	// 服务器 1：节点开启单节点 DDNS
	srvEnabled := &model.Server{
		ID:          "srv-ddns-on",
		Name:        "DDNS-On",
		Host:        "203.0.113.10",
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	if err := serverRepo.Create(srvEnabled); err != nil {
		t.Fatal(err)
	}
	if err := nodeRepo.Create(&model.XrayNode{
		ServerID:            srvEnabled.ID,
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		Domain:              "on.example.com",
		CFRecordIDV4:        "rec-on",
		DDNSEnabled:         true,
		PrivateKeyEncrypted: []byte("priv"),
	}); err != nil {
		t.Fatal(err)
	}

	// 服务器 2：已绑定 CF 域名，但未开启单节点 DDNS
	srvDisabled := &model.Server{
		ID:          "srv-ddns-off",
		Name:        "DDNS-Off",
		Host:        "203.0.113.11",
		NetworkType: model.NetworkTypeIPv4Only,
		Status:      model.ServerStatusOnline,
	}
	if err := serverRepo.Create(srvDisabled); err != nil {
		t.Fatal(err)
	}
	if err := nodeRepo.Create(&model.XrayNode{
		ServerID:            srvDisabled.ID,
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		Domain:              "off.example.com",
		CFRecordIDV4:        "rec-off",
		DDNSEnabled:         false,
		PrivateKeyEncrypted: []byte("priv"),
	}); err != nil {
		t.Fatal(err)
	}

	if !mgr.shouldAutoSyncServer(srvEnabled.ID) {
		t.Fatal("开启了单节点 DDNS 的节点在全局开关关闭时也应自动同步")
	}
	if mgr.shouldAutoSyncServer(srvDisabled.ID) {
		t.Fatal("未开启单节点 DDNS 且全局开关关闭时不应自动同步")
	}

	// Status 应只统计正在自动维护的 1 个节点
	_, managed, err := mgr.Status(context.Background())
	if err != nil {
		t.Fatalf("Status() 失败: %v", err)
	}
	if managed != 1 {
		t.Fatalf("期望 managed_nodes=1，实际 %d", managed)
	}

	// SweepDDNSEnabled 应命中 srv-ddns-on 并因缺少 CF Token 报错，而非忽略
	if _, err := mgr.SweepDDNSEnabled(context.Background()); err == nil {
		t.Fatal("存在开启单节点 DDNS 的节点但缺少 CF Token 时应返回错误")
	}

	// 验证 UpdateRuntimeState 不会抹掉 ddns_enabled
	n, err := nodeRepo.GetByServerID(srvEnabled.ID)
	if err != nil || n == nil || !n.DDNSEnabled {
		t.Fatalf("持久化后 DDNSEnabled 应为 true: %+v, %v", n, err)
	}
	if err := nodeRepo.UpdateRuntimeState(n.ID, 8443, n.UUID, n.Flow, n.ServerName, n.PublicKey, n.ShortID, n.ShareLink, true, "v1"); err != nil {
		t.Fatal(err)
	}
	after, err := nodeRepo.GetByServerID(srvEnabled.ID)
	if err != nil || after == nil || !after.DDNSEnabled {
		t.Fatalf("UpdateRuntimeState 不应清零 DDNSEnabled: %+v, %v", after, err)
	}
}

func TestStartAppliesDynamicIntervalUpdateWithoutRace(t *testing.T) {
	mgr, _, _, _ := newTestManager(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Seed a short starting interval so ticker fires during test under -race
	mgr.mu.Lock()
	mgr.interval = 15 * time.Millisecond
	mgr.mu.Unlock()

	mgr.Start(ctx)
	defer mgr.Stop()

	// Simulate an HTTP handler cancelling its request context right after SaveConfig
	reqCtx, cancelReq := context.WithCancel(context.Background())
	err := mgr.SaveConfig(reqCtx, model.DDNSConfig{
		Enabled:  true,
		Interval: 60 * time.Second,
	})
	cancelReq()
	if err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}

	time.Sleep(50 * time.Millisecond)
	if got := mgr.LoadConfig().Interval; got != 60*time.Second {
		t.Fatalf("expected saved interval 60s, got %v", got)
	}
}

func TestDDNSEnabledWithoutCFRecordIDsIsManaged(t *testing.T) {
	mgr, serverRepo, nodeRepo, _ := newTestManager(t)

	srv := &model.Server{
		ID:           "srv-ddns-empty-cf",
		Name:         "Node-DualStack",
		Host:         "198.51.100.96",
		NetworkType:  model.NetworkTypeDualStack,
		DetectedIPv4: "198.51.100.96",
		DetectedIPv6: "2001:db8:7:6b::a",
		Status:       model.ServerStatusOnline,
	}
	if err := serverRepo.Create(srv); err != nil {
		t.Fatal(err)
	}
	if err := nodeRepo.Create(&model.XrayNode{
		ServerID:            srv.ID,
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		Domain:              "jp.example.com",
		DDNSEnabled:         true,
		PrivateKeyEncrypted: []byte("priv"),
	}); err != nil {
		t.Fatal(err)
	}

	nodes, err := nodeRepo.ListWithDomain()
	if err != nil {
		t.Fatalf("ListWithDomain failed: %v", err)
	}
	if len(nodes) != 1 || nodes[0].Domain != "jp.example.com" {
		t.Fatalf("expected ddns_enabled node without CF record IDs in ListWithDomain, got %+v", nodes)
	}

	if !mgr.shouldAutoSyncServer(srv.ID) {
		t.Fatal("expected shouldAutoSyncServer=true for ddns_enabled node without CF record IDs")
	}

	_, managed, err := mgr.Status(context.Background())
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if managed != 1 {
		t.Fatalf("expected managed=1, got %d", managed)
	}

	// Missing CF token should return an explicit error instead of silently skipping (nil, nil)
	if _, err := mgr.SyncServer(context.Background(), srv.ID); err == nil {
		t.Fatal("expected SyncServer to attempt sync and error on missing CF token")
	}
}

func TestCanonicalIPAndDirtyInvalidation(t *testing.T) {
	mgr, _, _, _ := newTestManager(t)

	if got := canonicalIP("2001:db8:0007:006b::a"); got != "2001:db8:7:6b::a" {
		t.Fatalf("canonicalIP IPv6 = %q, want %q", got, "2001:db8:7:6b::a")
	}
	if got := canonicalIP(" 198.51.100.96 "); got != "198.51.100.96" {
		t.Fatalf("canonicalIP IPv4 = %q, want %q", got, "198.51.100.96")
	}

	mgr.setCache("n1", ipPair{V4: "1.1.1.1"})
	mgr.recordFailure("n1")
	if !mgr.matchesCache("n1", ipPair{V4: "1.1.1.1"}) {
		t.Fatal("expected cache hit before invalidateNode")
	}
	if !mgr.shouldSkipDueToBackoff("n1") {
		t.Fatal("expected backoff active before invalidateNode")
	}

	mgr.invalidateNode("n1")
	if mgr.matchesCache("n1", ipPair{V4: "1.1.1.1"}) {
		t.Fatal("expected cache cleared after invalidateNode")
	}
	if mgr.shouldSkipDueToBackoff("n1") {
		t.Fatal("expected backoff cleared after invalidateNode")
	}

	if mgr.consumeDirty("n1") {
		t.Fatal("expected clean state initially")
	}
	mgr.markDirty("n1")
	if !mgr.consumeDirty("n1") {
		t.Fatal("expected dirty=true after markDirty")
	}
	if mgr.consumeDirty("n1") {
		t.Fatal("expected dirty cleared after consumeDirty")
	}
}
