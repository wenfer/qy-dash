package subscriber

import (
	"context"
	"testing"
	"time"

	"qy-dash/internal/model"
)

func TestRegionDisplayForCountry(t *testing.T) {
	cases := []struct {
		cc   string
		want string
	}{
		{"US", "🇺🇸美国"},
		{"HK", "🇭🇰香港"},
		{"JP", "🇯🇵日本"},
		{"TW", "台湾"}, // 与地区词表一致，不附旗帜
		{"SG", "🇸🇬新加坡"},
		{"IS", ""}, // 冰岛不在地区词表中，不作为可分区展示名
		{"", ""},
	}
	for _, tc := range cases {
		if got := RegionDisplayForCountry(tc.cc); got != tc.want {
			t.Errorf("RegionDisplayForCountry(%q) = %q, want %q", tc.cc, got, tc.want)
		}
	}
}

func TestBuildGeoNodeName(t *testing.T) {
	cases := []struct {
		cc       string
		name     string
		want     string
		wantCode string
	}{
		{"US", "45.87.166.251", "🇺🇸美国 45.87.166.251", "US"},
		{"HK", "raw-node-01", "🇭🇰香港 raw-node-01", "HK"},
		{"JP", "", "🇯🇵日本", "JP"},
		{"TW", "43.1.2.3", "台湾 43.1.2.3", "TW"},
		{"IS", "unknown", "", ""}, // 词表未收录，不生成无法分区的名称
		{"XX", "unknown", "", ""},
	}
	for _, tc := range cases {
		got := BuildGeoNodeName(tc.cc, tc.name)
		if got != tc.want {
			t.Errorf("BuildGeoNodeName(%q,%q) = %q, want %q", tc.cc, tc.name, got, tc.want)
		}
		if got != "" && DetectRegionCode(got) != tc.wantCode {
			t.Errorf("DetectRegionCode(%q) = %q, want %q", got, DetectRegionCode(got), tc.wantCode)
		}
	}
}

func TestAnnotateAppliesNameOverride(t *testing.T) {
	m := &Manager{}
	m.nameOverrideMap.Store("45.87.166.251:443", "🇺🇸美国 45.87.166.251")

	nodes := []model.ProxyNode{
		{Protocol: "trojan", Name: "45.87.166.251", Host: "45.87.166.251", Port: 443},
		{Protocol: "vless", Name: "🇭🇰香港 01", Host: "1.2.3.4", Port: 443},
	}
	annotated := m.annotate(nodes, "src-1", "测试源", 1, "[专线] ")
	if annotated[0].Name != "[专线] 🇺🇸美国 45.87.166.251" {
		t.Errorf("覆盖名未生效: %q", annotated[0].Name)
	}
	if annotated[1].Name != "[专线] 🇭🇰香港 01" {
		t.Errorf("未覆盖节点名异常: %q", annotated[1].Name)
	}
	if DetectRegionCode(annotated[0].Name) != "US" {
		t.Errorf("覆盖后应可按国家分区: %q", annotated[0].Name)
	}

	// 上游后续补全地区名时，应优先采用上游新名而非历史覆盖
	m.nameOverrideMap.Store("45.87.166.251:443", "🇺🇸美国 45.87.166.251")
	nodes = []model.ProxyNode{
		{Protocol: "trojan", Name: "🇯🇵日本 45.87.166.251", Host: "45.87.166.251", Port: 443},
		{Protocol: "trojan", Name: "流量信息", Host: "45.87.166.251", Port: 443, IsTrafficInfo: true},
	}
	annotated = m.annotate(nodes, "src-1", "测试源", 1, "[专线] ")
	if annotated[0].Name != "[专线] 🇯🇵日本 45.87.166.251" {
		t.Errorf("上游已补全地区名时不应被历史覆盖压过: %q", annotated[0].Name)
	}
	if annotated[1].Name != "[专线] 流量信息" {
		t.Errorf("流量信息节点不应应用名称覆盖: %q", annotated[1].Name)
	}

	// 重置后恢复原名
	m.nameOverrideMap.Range(func(k, _ any) bool { m.nameOverrideMap.Delete(k); return true })
	nodes = []model.ProxyNode{
		{Protocol: "trojan", Name: "45.87.166.251", Host: "45.87.166.251", Port: 443},
	}
	annotated = m.annotate(nodes, "src-1", "测试源", 1, "[专线] ")
	if annotated[0].Name != "[专线] 45.87.166.251" {
		t.Errorf("清空覆盖后应恢复原名: %q", annotated[0].Name)
	}
}

func TestRenameNodesByIP_MockedCountry(t *testing.T) {
	// 预置 IP 归属缓存，避免单测依赖外部地理库
	ipCountryCache.Store("45.87.166.251", "US")
	ipCountryCache.Store("9.9.9.9", "JP")
	ipCountryCache.Store("1.1.1.1", "IS")

	f := newMgrFixture(t)
	repo := f.sourceRepo
	m := f.mgr
	src := &model.SubscriptionSource{
		Name:       "测试源",
		SourceType: model.SubSourceRemote,
		Format:     model.SubFormatClash,
		Enabled:    true,
	}
	if err := repo.Create(src); err != nil {
		t.Fatal(err)
	}
	nodes := []model.ProxyNode{
		{Protocol: "trojan", Name: "45.87.166.251", Host: "45.87.166.251", Port: 443},
		{Protocol: "vless", Name: "9.9.9.9", Host: "9.9.9.9", Port: 443},
		{Protocol: "vless", Name: "🇭🇰香港 01", Host: "8.8.8.8", Port: 443},
		{Protocol: "trojan", Name: "10.0.0.9", Host: "10.0.0.9", Port: 443}, // 私网地址，归属未解析
		{Protocol: "trojan", Name: "1.1.1.1", Host: "1.1.1.1", Port: 443},   // 归属 IS，地区词表未收录
	}
	if err := repo.SaveSourceNodes(src.ID, nodes); err != nil {
		t.Fatal(err)
	}

	res, err := m.RenameNodesByIP(context.Background())
	if err != nil {
		t.Fatalf("RenameNodesByIP 失败: %v", err)
	}
	if res.Renamed != 2 || res.Skipped != 1 || res.Unresolved != 1 || res.Unlisted != 1 {
		t.Errorf("统计不符: %+v", res)
	}

	overrides, err := repo.GetNodeNameOverrides()
	if err != nil || len(overrides) != 2 {
		t.Fatalf("覆盖表不符: %v, err=%v", overrides, err)
	}
	if overrides["45.87.166.251:443"].CustomName != "🇺🇸美国 45.87.166.251" {
		t.Errorf("US 节点覆盖名不符: %+v", overrides["45.87.166.251:443"])
	}
	if overrides["9.9.9.9:443"].CustomName != "🇯🇵日本 9.9.9.9" {
		t.Errorf("JP 节点覆盖名不符: %+v", overrides["9.9.9.9:443"])
	}

	// 通过 GetAllNodes 验证最终展示名已按国家分区
	all, err := m.GetAllNodes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]string{}
	for _, n := range all {
		byKey[n.Host] = n.Name
	}
	if DetectRegionCode(byKey["45.87.166.251"]) != "US" {
		t.Errorf("GetAllNodes 中 US 节点未按国家分区: %q", byKey["45.87.166.251"])
	}
	if byKey["8.8.8.8"] != "🇭🇰香港 01" {
		t.Errorf("已有地区标记的节点不应改动: %q", byKey["8.8.8.8"])
	}

	// 恢复原名
	if err := m.ResetNodeNameOverrides(); err != nil {
		t.Fatal(err)
	}
	all, err = m.GetAllNodes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range all {
		if n.Host == "45.87.166.251" && n.Name != "45.87.166.251" {
			t.Errorf("恢复原名失败: %q", n.Name)
		}
	}
}

// 长任务持有 run 锁期间，GET 状态轮询与并发 POST 必须瞬时返回，不得阻塞
func TestGeoRenameStatusNotBlockedByRunLock(t *testing.T) {
	m := &Manager{}
	m.geoRenameRunMu.Lock()
	defer m.geoRenameRunMu.Unlock()

	done := make(chan struct{}, 1)
	go func() {
		_ = m.GetGeoRenameStatus()
		done <- struct{}{}
	}()
	select {
	case <-done:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("长任务执行期间 GetGeoRenameStatus 被阻塞")
	}
}

// 任务运行中再次 POST 应立即返回 running: true，而非等待状态锁
func TestTriggerRenameByIPAsyncReturnsImmediatelyWhenRunning(t *testing.T) {
	m := &Manager{}
	m.geoRenameStateMu.Lock()
	m.geoRenameRunning = true
	m.geoRenameState = geoRenameTaskState{Running: true}
	m.geoRenameStateMu.Unlock()

	type result struct {
		st geoRenameTaskState
	}
	done := make(chan result, 1)
	go func() {
		done <- result{st: m.TriggerRenameByIPAsync()}
	}()
	select {
	case r := <-done:
		if !r.st.Running {
			t.Fatalf("并发 POST 应返回运行中状态: %+v", r.st)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("任务运行中再次触发异步命名被阻塞")
	}
}

func TestResetNodeNameOverridesRejectedWhileRunning(t *testing.T) {
	f := newMgrFixture(t)
	f.mgr.geoRenameRunMu.Lock()
	defer f.mgr.geoRenameRunMu.Unlock()
	if err := f.mgr.ResetNodeNameOverrides(); err == nil {
		t.Fatal("任务运行中应拒绝恢复原名，避免刚清空即被后台任务写回覆盖")
	}
}

// 超时后未处理节点必须计入 TimedOut，保证 Scanned == Skipped + Renamed + Unresolved + Unlisted + TimedOut
func TestRenameNodesByIPCountsTimedOut(t *testing.T) {
	f := newMgrFixture(t)
	repo, m := f.sourceRepo, f.mgr
	src := &model.SubscriptionSource{
		Name:       "测试源",
		SourceType: model.SubSourceRemote,
		Format:     model.SubFormatClash,
		Enabled:    true,
	}
	if err := repo.Create(src); err != nil {
		t.Fatal(err)
	}
	nodes := []model.ProxyNode{
		{Protocol: "trojan", Name: "198.51.100.11", Host: "198.51.100.11", Port: 443},
		{Protocol: "trojan", Name: "198.51.100.12", Host: "198.51.100.12", Port: 443},
		{Protocol: "vless", Name: "🇺🇸美国 01", Host: "198.51.100.13", Port: 443},
	}
	if err := repo.SaveSourceNodes(src.ID, nodes); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 立即过期，模拟超时
	res, err := m.RenameNodesByIP(ctx)
	if err != nil {
		t.Fatalf("RenameNodesByIP 失败: %v", err)
	}
	if res.TimedOut != 2 {
		t.Fatalf("应有 2 个节点计入超时未完成，实际 %+v", res)
	}
	if res.Scanned != res.Skipped+res.Renamed+res.Unresolved+res.Unlisted+res.TimedOut {
		t.Fatalf("统计口径不守恒: %+v", res)
	}
}

func TestClassifyRealitySongzhongRedirect(t *testing.T) {
	cases := []struct {
		name     string
		nodeName string
		loc      string
		diag     string
		country  string
		want     bool
	}{
		{"google.cn 无条件送中", "raw", "https://www.google.cn/", "", "", true},
		{"google.com.hk 且物理 US 送中", "raw", "https://www.google.com.hk/", "", "US", true},
		{"google.com.hk 且物理 HK 不送中", "raw", "https://www.google.com.hk/", "", "HK", false},
		{"google.com.hk 归属未知且节点名含香港不送中", "🇭🇰香港 01", "https://www.google.com.hk/", "", "", false},
		{"google.com.hk 归属未知谨慎不判送中", "raw", "https://www.google.com.hk/", "", "", false},
		{"历史诊断文案 google.com.hk 且物理 US 送中", "raw", "", "redirect to google.com.hk", "US", true},
		{"正常 Google 不送中", "raw", "https://www.google.com/", "", "US", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := classifyRealitySongzhongRedirect(tc.nodeName, tc.loc, tc.diag, tc.country)
			if got != tc.want {
				t.Errorf("classifyRealitySongzhongRedirect() = %v, want %v", got, tc.want)
			}
		})
	}
}
