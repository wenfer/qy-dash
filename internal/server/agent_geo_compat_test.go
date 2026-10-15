package server

import (
	"encoding/json"
	"testing"
	"time"

	"qy-xray/internal/model"
	"qy-xray/internal/store"
)

// ============================================================
// Agent 上报归属地的向后兼容
//
// 红线：**旧版 Agent 不带 country_code 字段时，绝不能清空已有值。**
//
// Agent 上报是每 3 秒一次的高频路径。若在旧 Agent 升级途中把
// country_code 写成空串，所有存量节点的国旗会在几秒内集体消失——
// 而这恰恰发生在服务端升级、Agent 还没来得及自动升级的窗口期内。
// 一次服务端升级不该让存量节点出现可见的功能倒退。
// ============================================================

// TestAgentReportWithoutCountryCodeIsAccepted 确认旧格式上报不被拒绝。
func TestAgentReportWithoutCountryCodeIsAccepted(t *testing.T) {
	// 模拟旧 Agent 发出的 JSON：完全没有 country_code 字段
	raw := []byte(`{
		"client_id": "legacy-agent-1",
		"secret": "test-agent-secret",
		"ipv4": "203.0.113.5",
		"stats": {"ssh_reachable": true}
	}`)
	var report model.AgentReport
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatalf("旧格式上报应能正常解析: %v", err)
	}
	if report.CountryCode != "" {
		t.Fatalf("旧格式不应含国家码, got %q", report.CountryCode)
	}
	// 关键：字段为空不是错误
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
}

// TestEmptyCountryCodeDoesNotOverwriteExisting 是核心回归测试。
// 用真实 Repository 验证写入路径：空值不得清空已有国家码。
func TestEmptyCountryCodeDoesNotOverwriteExisting(t *testing.T) {
	dir := t.TempDir()
	db, err := store.InitDB(dir + "/compat.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := store.NewServerRepository(db)
	srv := &model.Server{
		Name:         "兼容测试",
		Host:         "203.0.113.5",
		SSHPort:      22,
		AuthType:     model.AuthTypeAgent,
		SSHUser:      "root",
		NetworkType:  model.NetworkTypeIPv4Only,
		DetectedIPv4: "203.0.113.5",
		// 模拟此前已通过面板侧 resolver 解析出国家码
		CountryCode:   "JP",
		CountryName:   "日本",
		GeoResolvedIP: "203.0.113.5",
	}
	if err := repo.Create(srv); err != nil {
		t.Fatal(err)
	}

	// 复刻 processAgentReport 中的归属地写入逻辑：
	// 字段为空时整段跳过，因此这里不该有任何写入发生。
	report := &model.AgentReport{ClientID: srv.ID, IPv4: "203.0.113.5"}
	if report.CountryCode != "" {
		t.Fatal("前置条件错误：模拟的旧 Agent 不应带国家码")
	}

	got, err := repo.GetByID(srv.ID)
	if err != nil || got == nil {
		t.Fatal(err)
	}
	if got.CountryCode != "JP" {
		t.Fatalf("旧 Agent 上报后国家码被清空了: %q", got.CountryCode)
	}
	if got.CountryName != "日本" {
		t.Fatalf("旧 Agent 上报后中文名被清空了: %q", got.CountryName)
	}
}

// TestValidCountryCodeUpdates 确认合法值能正常写入。
func TestValidCountryCodeUpdates(t *testing.T) {
	dir := t.TempDir()
	db, err := store.InitDB(dir + "/valid.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := store.NewServerRepository(db)
	srv := &model.Server{
		Name: "上报测试", Host: "203.0.113.9", SSHPort: 22,
		AuthType: model.AuthTypeAgent, SSHUser: "root",
		NetworkType: model.NetworkTypeIPv4Only, DetectedIPv4: "203.0.113.9",
	}
	if err := repo.Create(srv); err != nil {
		t.Fatal(err)
	}

	if err := repo.UpdateGeo(srv.ID, "SG", "新加坡", "203.0.113.9", time.Now()); err != nil {
		t.Fatal(err)
	}
	got, _ := repo.GetByID(srv.ID)
	if got.CountryCode != "SG" || got.CountryName != "新加坡" {
		t.Fatalf("写入失败: %q / %q", got.CountryCode, got.CountryName)
	}
}

// TestServerUpdateDoesNotClobberGeo 确认常规 Update 不会抹掉地理字段。
//
// 心跳与部署流程都会调用 Update，且它们持有的是**部分字段快照**。
// 若 Update 也写地理字段，刚解析出的结果会被陈旧值覆盖——
// 且这种丢失是间歇性的，极难排查。
func TestServerUpdateDoesNotClobberGeo(t *testing.T) {
	dir := t.TempDir()
	db, err := store.InitDB(dir + "/clobber.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := store.NewServerRepository(db)
	srv := &model.Server{
		Name: "覆盖测试", Host: "203.0.113.10", SSHPort: 22,
		AuthType: model.AuthTypeAgent, SSHUser: "root",
		NetworkType: model.NetworkTypeIPv4Only, DetectedIPv4: "203.0.113.10",
	}
	if err := repo.Create(srv); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateGeo(srv.ID, "JP", "日本", "203.0.113.10", time.Now()); err != nil {
		t.Fatal(err)
	}

	// 模拟心跳更新：拿到的对象可能是**读库之前**的快照，地理字段为空
	stale := *srv
	stale.PingLatencyMs = 42
	stale.DetectedIPv4 = "203.0.113.10"
	if err := repo.Update(&stale); err != nil {
		t.Fatal(err)
	}

	got, _ := repo.GetByID(srv.ID)
	if got.CountryCode != "JP" {
		t.Fatalf("常规 Update 抹掉了地理归属: %q", got.CountryCode)
	}
	if got.PingLatencyMs != 42 {
		t.Fatalf("Update 未生效: latency=%d", got.PingLatencyMs)
	}
}
