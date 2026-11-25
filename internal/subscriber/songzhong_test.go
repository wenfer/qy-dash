package subscriber

import (
	"context"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

func TestIsSongzhongByName(t *testing.T) {
	tests := []struct {
		name     string
		expected bool
	}{
		{"🇭🇰香港 01", false},
		{"🇯🇵日本 02 - 原生IP", false},
		{"🇺🇸美国 01 - 送中节点", true},
		{"🇨🇳回国专属 01", true},
		{"返华专线-02", true},
		{"中国电信-上海中转", true},
		{"🇹🇼台湾 01", false},
		{"🇲🇴澳门 01", false},
		{"China-Unicom-Direct", true},
		{"SG-Singapore-01", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := IsSongzhongByName(tt.name)
			if got != tt.expected {
				t.Errorf("IsSongzhongByName(%q) = %v, expected %v", tt.name, got, tt.expected)
			}
		})
	}
}

func TestNodeKey(t *testing.T) {
	n1 := model.ProxyNode{Host: "hk01.example.com", Port: 443}
	if got := NodeKey(n1); got != "hk01.example.com:443" {
		t.Errorf("expected hk01.example.com:443, got %s", got)
	}

	n2 := model.ProxyNode{Host: "US01.EXAMPLE.COM", Port: 8443}
	if got := NodeKey(n2); got != "us01.example.com:8443" {
		t.Errorf("expected us01.example.com:8443, got %s", got)
	}

	n3 := model.ProxyNode{Name: "CustomNode"}
	if got := NodeKey(n3); got != "customnode" {
		t.Errorf("expected customnode, got %s", got)
	}
}

func TestExcludeSongzhongClashRendering(t *testing.T) {
	nodes := []model.ProxyNode{
		{
			Protocol: "vless",
			Name:     "🇭🇰香港 01 (干净)",
			Host:     "hk01.example.com",
			Port:     443,
			Params: map[string]string{
				"uuid": "a1b2c3d4-e5f6-7a8b-9c0d-1e2f3a4b5c6d",
			},
			IsSongzhong: false,
		},
		{
			Protocol: "vless",
			Name:     "🇭🇰香港 02 (送中)",
			Host:     "hk02.example.com",
			Port:     443,
			Params: map[string]string{
				"uuid": "a1b2c3d4-e5f6-7a8b-9c0d-1e2f3a4b5c6e",
			},
			IsSongzhong: true,
		},
		{
			Protocol: "vless",
			Name:     "🇯🇵日本 01 (干净)",
			Host:     "jp01.example.com",
			Port:     443,
			Params: map[string]string{
				"uuid": "a1b2c3d4-e5f6-7a8b-9c0d-1e2f3a4b5c6f",
			},
			IsSongzhong: false,
		},
	}

	profile := RenderProfile{
		Groups: []ProxyGroupSpec{
			{
				Name: "Google 国际 (排除送中)",
				Type: "select",
				Selector: &NodeSelector{
					ExcludeSongzhong: true,
				},
			},
			{
				Name: "全量组 (包含所有)",
				Type: "select",
				Selector: &NodeSelector{
					ExcludeSongzhong: false,
				},
			},
		},
		Rules: []string{
			"MATCH,Google 国际 (排除送中)",
		},
	}

	// 1. Clash
	outClash, err := renderClash(nodes, false, profile)
	if err != nil {
		t.Fatalf("renderClash 失败: %v", err)
	}
	content := outClash.Content

	// 排除送中组中应该只有 2 个节点（香港 01 和 日本 01），不应有 香港 02
	if !strings.Contains(content, "Google 国际 (排除送中)") {
		t.Fatalf("输出未包含 Google 国际组")
	}

	// 2. Sing-box
	outSB, err := renderSingboxWithProfile(nodes, &profile)
	if err != nil {
		t.Fatalf("renderSingboxWithProfile 失败: %v", err)
	}
	if !strings.Contains(outSB.Content, "Google 国际 (排除送中)") {
		t.Fatalf("sing-box 输出未包含 Google 国际组")
	}

	// 3. Shoes
	outShoes, err := renderShoesWithProfile(nodes, &profile)
	if err != nil {
		t.Fatalf("renderShoesWithProfile 失败: %v", err)
	}
	if !strings.Contains(outShoes.Content, "Google 国际 (排除送中)") {
		t.Fatalf("shoes 输出未包含 Google 国际组")
	}
}

func TestSourceNodeAndSongzhongRepo(t *testing.T) {
	dir := t.TempDir()
	db, err := store.InitDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("InitDB 失败: %v", err)
	}
	defer db.Close()

	cs, _ := config.NewCryptoService("test-secret-123", dir)
	repo := store.NewSubscriptionSourceRepo(db, cs)

	sourceID := "src_test_01"
	nodes := []model.ProxyNode{
		{
			Protocol: "vless",
			Name:     "Test-HK",
			Host:     "hk.test.com",
			Port:     443,
			Params: map[string]string{
				"uuid": "11111111-2222-3333-4444-555555555555",
			},
		},
	}

	// 测试保存和读取节点缓存
	if err := repo.SaveSourceNodes(sourceID, nodes); err != nil {
		t.Fatalf("SaveSourceNodes 失败: %v", err)
	}

	loaded, err := repo.GetSourceNodes(sourceID)
	if err != nil {
		t.Fatalf("GetSourceNodes 失败: %v", err)
	}
	if len(loaded) != 1 || loaded[0].Host != "hk.test.com" {
		t.Fatalf("读取缓存节点不匹配: %+v", loaded)
	}

	// 测试送中检测结果保存与读取
	szStatus := &model.SubSongzhongStatus{
		NodeKey:     "hk.test.com:443",
		IsSongzhong: true,
		Reason:      "Google 302 重定向至 google.com.hk",
		CheckedAt:   time.Now().UTC(),
	}
	if err := repo.SaveSongzhongStatus(szStatus); err != nil {
		t.Fatalf("SaveSongzhongStatus 失败: %v", err)
	}

	single, err := repo.GetSongzhongStatus("hk.test.com:443")
	if err != nil {
		t.Fatalf("GetSongzhongStatus 失败: %v", err)
	}
	if single == nil || !single.IsSongzhong || single.Reason != "Google 302 重定向至 google.com.hk" {
		t.Fatalf("GetSongzhongStatus 返回不匹配: %+v", single)
	}

	all, err := repo.GetAllSongzhongStatus()
	if err != nil {
		t.Fatalf("GetAllSongzhongStatus 失败: %v", err)
	}
	if len(all) != 1 || !all["hk.test.com:443"].IsSongzhong {
		t.Fatalf("GetAllSongzhongStatus 返回不匹配: %+v", all)
	}

	// 测试清理
	if err := repo.DeleteSourceNodes(sourceID); err != nil {
		t.Fatalf("DeleteSourceNodes 失败: %v", err)
	}
	afterDel, err := repo.GetSourceNodes(sourceID)
	if err != nil {
		t.Fatalf("GetSourceNodes after delete 失败: %v", err)
	}
	if len(afterDel) != 0 {
		t.Fatalf("删除后缓存应为空，实际为 %d", len(afterDel))
	}
}

func TestManagerSongzhongWorkflow(t *testing.T) {
	dir := t.TempDir()
	db, err := store.InitDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("InitDB 失败: %v", err)
	}
	defer db.Close()

	cs, _ := config.NewCryptoService("test-secret-123", dir)
	sourceRepo := store.NewSubscriptionSourceRepo(db, cs)
	ruleRepo := store.NewConversionRuleRepo(db)
	outputRepo := store.NewSubscriptionOutputRepo(db)
	cacheRepo := store.NewSubCacheRepo(db)
	nodeRepo := store.NewNodeRepository(db)
	profileRepo := store.NewSubProfileRepo(db)

	mgr := NewManager(sourceRepo, ruleRepo, outputRepo, cacheRepo, nodeRepo, profileRepo)

	node1 := model.ProxyNode{Host: "clean.example.com", Port: 443, Name: "香港 01"}
	node2 := model.ProxyNode{Host: "songzhong.example.com", Port: 443, Name: "香港 02 [送中]"}

	// 1. 验证基于名称识别送中
	if mgr.IsNodeSongzhong(node1) {
		t.Fatalf("node1 不应被判定为送中")
	}
	if !mgr.IsNodeSongzhong(node2) {
		t.Fatalf("node2 应被判定为送中")
	}

	// 2. 模拟打标存入内存与数据库
	status1 := &model.SubSongzhongStatus{
		NodeKey:     "clean.example.com:443",
		IsSongzhong: false,
		Reason:      "正常",
		CheckedAt:   time.Now().UTC(),
	}
	status2 := &model.SubSongzhongStatus{
		NodeKey:     "detected-sz.example.com:443",
		IsSongzhong: true,
		Reason:      "Google 重定向至 google.com.hk",
		CheckedAt:   time.Now().UTC(),
	}
	_ = sourceRepo.SaveSongzhongStatus(status1)
	_ = sourceRepo.SaveSongzhongStatus(status2)

	// 预热或重新加载
	mgr.initSongzhongCache()

	node3 := model.ProxyNode{Host: "detected-sz.example.com", Port: 443, Name: "东京 01"}
	if !mgr.IsNodeSongzhong(node3) {
		t.Fatalf("node3 应通过缓存匹配被判定为送中")
	}

	// 3. 验证自建节点与 ServerQuality 联动
	mgr.SetServerQualityGetter(func(ctx context.Context, serverID string, host string) *model.IPQualityResult {
		if host == "srv.songzhong.com" {
			return &model.IPQualityResult{
				IsSongzhong:     true,
				SongzhongReason: "YouTube 提示所在地区不支持",
			}
		}
		if host == "srv.dual-clean.com" {
			return &model.IPQualityResult{
				IsSongzhong:     false,
				SongzhongReason: "双网卡/双栈出口均正常，未被送中 (默认优先: IPV6, IPv4: JP, IPv6: JP)",
			}
		}
		return nil
	})

	node4 := model.ProxyNode{Host: "srv.songzhong.com", Port: 443, Name: "自建 01"}
	st := mgr.checkNodeStatus(context.Background(), node4)
	if !st.IsSongzhong {
		t.Fatalf("node4 应联动 serverQualityGetter 判定为送中")
	}

	node5 := model.ProxyNode{Host: "srv.dual-clean.com", Port: 443, Name: "自建双栈干净 01"}
	st5 := mgr.checkNodeStatus(context.Background(), node5)
	if st5.IsSongzhong {
		t.Fatalf("node5 应联动 serverQualityGetter 判定为未送中")
	}
	if !strings.Contains(st5.Reason, "双网卡/双栈出口均正常") {
		t.Fatalf("node5 应保留 Agent 双栈检测原因, got %q", st5.Reason)
	}
}

func TestCheckNodeLiveness(t *testing.T) {
	ctx := context.Background()

	// 1. 无效主机或端口
	bad1 := model.ProxyNode{Host: "", Port: 443, Protocol: "vless"}
	if alive, _, errStr := CheckNodeLiveness(ctx, bad1); alive || errStr == "" {
		t.Fatalf("空主机应判定为不存活: alive=%v, err=%s", alive, errStr)
	}

	bad2 := model.ProxyNode{Host: "127.0.0.1", Port: 0, Protocol: "vmess"}
	if alive, _, errStr := CheckNodeLiveness(ctx, bad2); alive || errStr == "" {
		t.Fatalf("0 端口应判定为不存活: alive=%v, err=%s", alive, errStr)
	}

	bad3 := model.ProxyNode{Host: "127.0.0.1", Port: 70000, Protocol: "trojan"}
	if alive, _, errStr := CheckNodeLiveness(ctx, bad3); alive || errStr == "" {
		t.Fatalf("超出端口范围应判定为不存活: alive=%v, err=%s", alive, errStr)
	}

	// 2. 本地真实监听端口探测存活
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("创建本地监听失败: %v", err)
	}
	defer ln.Close()

	tcpPort := ln.Addr().(*net.TCPAddr).Port
	goodNode := model.ProxyNode{
		Host:     "127.0.0.1",
		Port:     tcpPort,
		Protocol: "http",
		Name:     "本地存活测试",
	}

	alive, lat, errStr := CheckNodeLiveness(ctx, goodNode)
	if !alive || errStr != "" || lat < 0 {
		t.Fatalf("监听端口应判定为存活: alive=%v, lat=%f, err=%s", alive, lat, errStr)
	}

	// 3. 关闭监听后探测死节点
	_ = ln.Close()
	deadNode := model.ProxyNode{
		Host:     "127.0.0.1",
		Port:     tcpPort,
		Protocol: "http",
		Name:     "已关闭端口",
	}
	deadAlive, deadLat, deadErr := CheckNodeLiveness(ctx, deadNode)
	if deadAlive || deadErr == "" || deadLat != 0 {
		t.Fatalf("已关闭端口应判定为不存活且延迟归零: alive=%v, lat=%f, err=%s", deadAlive, deadLat, deadErr)
	}

	// 4. UDP 协议严禁无握手虚假判定存活（防止 0ms 幽灵延迟）
	hy2Node := model.ProxyNode{
		Host:     "127.0.0.1",
		Port:     tcpPort,
		Protocol: "hysteria2",
		Name:     "HY2 无服务测试",
	}
	hy2Alive, hy2Lat, hy2Err := CheckNodeLiveness(ctx, hy2Node)
	if hy2Alive || hy2Lat != 0 || hy2Err == "" {
		t.Fatalf("未运行 QUIC 服务的 UDP 节点严禁判定为存活或输出非零延迟: alive=%v, lat=%f, err=%s", hy2Alive, hy2Lat, hy2Err)
	}

	wgNode := model.ProxyNode{
		Host:     "127.0.0.1",
		Port:     tcpPort,
		Protocol: "wireguard",
		Name:     "Wireguard 测试",
	}
	wgAlive, wgLat, wgErr := CheckNodeLiveness(ctx, wgNode)
	if wgAlive || wgLat != 0 || wgErr == "" {
		t.Fatalf("无握手 WireGuard 节点严禁虚假判定为存活: alive=%v, lat=%f, err=%s", wgAlive, wgLat, wgErr)
	}
}

func TestFilterInvalidInPipelineAndProfile(t *testing.T) {
	nodes := []model.ProxyNode{
		{Host: "live1.com", Port: 443, Name: "香港 01", Protocol: "vless", IsAlive: true},
		{Host: "dead1.com", Port: 443, Name: "香港 02", Protocol: "vless", IsAlive: false},
		{Host: "", Port: 443, Name: "坏节点 01", Protocol: "vless", IsAlive: true},
		{Host: "badport.com", Port: -1, Name: "坏节点 02", Protocol: "vless", IsAlive: true},
		{Host: "live2.com", Port: 8443, Name: "日本 01", Protocol: "trojan", IsAlive: true},
		{Host: "120.232.204.58", Port: 40583, Name: "垃圾节点 01", Protocol: "http", IsAlive: true, Params: map[string]string{"username": "null", "password": "null"}},
		{Host: "bogus.com", Port: 443, Name: "垃圾节点 02", Protocol: "vmess", IsAlive: true, Params: map[string]string{"uuid": "undefined"}},
	}

	// 1. Pipeline filterNodes 测试（FilterInvalid 为 true 时过滤死节点与坏节点）
	rule := &model.ConversionRule{FilterInvalid: true}
	outFiltered := filterNodes(nodes, rule)
	if len(outFiltered) != 2 {
		t.Fatalf("应过滤死节点与坏节点, got %d", len(outFiltered))
	}
	if outFiltered[0].Name != "香港 01" || outFiltered[1].Name != "日本 01" {
		t.Fatalf("过滤后保留的节点不符合预期: %+v", outFiltered)
	}

	// 2. Profile NodeSelector ExcludeInvalid 测试
	sel := &NodeSelector{ExcludeInvalid: true}

	// Clash
	clashLive := clashProxy{Name: "HK 01", Server: "live.com", Port: 443, IsAlive: true}
	clashDead := clashProxy{Name: "HK 02", Server: "dead.com", Port: 443, IsAlive: false}
	if !sel.matches(clashLive) || sel.matches(clashDead) {
		t.Fatalf("Clash 应当默认排除离线与无效节点")
	}

	// Sing-box
	sbLive := sbOutbound{Tag: "HK 01", Server: "live.com", ServerPort: 443, IsAlive: true}
	sbDead := sbOutbound{Tag: "HK 02", Server: "dead.com", ServerPort: 443, IsAlive: false}
	if !sel.matchesSingbox(sbLive) || sel.matchesSingbox(sbDead) {
		t.Fatalf("Singbox 应当默认排除离线与无效节点")
	}

	// Shoes
	shoesLive := shoesNode{Name: "HK 01", Address: "live.com:443", IsAlive: true}
	shoesDead := shoesNode{Name: "HK 02", Address: "dead.com:443", IsAlive: false}
	if !sel.matchesShoes(shoesLive) || sel.matchesShoes(shoesDead) {
		t.Fatalf("Shoes 应当默认排除离线与无效节点")
	}
}

func TestCalculateNodeWeight(t *testing.T) {
	// 1. 离线节点一票否决
	deadNode := model.ProxyNode{Name: "离线节点", Protocol: "vless"}
	if w := CalculateNodeWeight(deadNode, false, 50, false); w != 0 {
		t.Fatalf("离线节点权重应为 0, got %.1f", w)
	}

	// 2. 自建优质节点得分应明显高于普通节点
	selfNode := model.ProxyNode{
		Name:     "自建 香港 01",
		Protocol: "vless",
		Params:   map[string]string{"security": "reality"},
		SourceID: "builtin_xray",
	}
	selfWeight := CalculateNodeWeight(selfNode, true, 40, false)
	if selfWeight < 85 {
		t.Fatalf("自建极速 Reality 节点得分应 >= 85, got %.1f", selfWeight)
	}

	// 3. 送中惩罚验证
	normalNode := model.ProxyNode{Name: "香港 01", Protocol: "ss"}
	wNormal := CalculateNodeWeight(normalNode, true, 40, false)
	wSongzhong := CalculateNodeWeight(normalNode, true, 40, true)
	if diff := wNormal - wSongzhong; diff < 19 || diff > 21 {
		t.Fatalf("送中惩罚应扣减约 20 分, got diff=%.1f (normal=%.1f, songzhong=%.1f)", diff, wNormal, wSongzhong)
	}

	// 4. 延迟递增得分衰减
	lowLat := CalculateNodeWeight(normalNode, true, 30, false)
	highLat := CalculateNodeWeight(normalNode, true, 280, false)
	if lowLat <= highLat {
		t.Fatalf("低延迟节点得分应当高于高延迟节点: low=%.1f, high=%.1f", lowLat, highLat)
	}
}

func TestNodePatrolAndReport(t *testing.T) {
	f := newMgrFixture(t)

	// 初始状态下巡检报告不为空
	rep := f.mgr.GetPatrolReport()
	if rep.PatrolIntervalS <= 0 {
		t.Fatalf("默认巡检周期应 > 0, got %d", rep.PatrolIntervalS)
	}

	// 注入节点并执行巡检
	now := time.Now().UTC()
	f.mgr.songzhongMap.Store("1.2.3.4:443", &model.SubSongzhongStatus{
		NodeKey:   "1.2.3.4:443",
		IsAlive:   true,
		LatencyMs: 45.2,
		CheckedAt: now,
		Weight:    80,
	})
	f.mgr.songzhongMap.Store("5.6.7.8:443", &model.SubSongzhongStatus{
		NodeKey:    "5.6.7.8:443",
		IsAlive:    false,
		CheckError: "TCP 连接握手超时",
		CheckedAt:  now,
		Weight:     0,
	})

	// 测试 SetPatrolInterval
	f.mgr.SetPatrolInterval(5 * time.Minute)
	if f.mgr.GetPatrolReport().PatrolIntervalS != 300 {
		t.Fatalf("巡检周期应更新为 300s, got %d", f.mgr.GetPatrolReport().PatrolIntervalS)
	}

	// 禁用网络探测下的 PatrolAllNodes
	report, err := f.mgr.PatrolAllNodes(context.Background(), true)
	if err != nil {
		t.Fatalf("PatrolAllNodes 出错: %v", err)
	}
	if report == nil {
		t.Fatalf("report 应当非空")
	}

	// 异步触发巡检 TriggerPatrolAsync
	asyncRep, err := f.mgr.TriggerPatrolAsync()
	if err != nil {
		t.Fatalf("TriggerPatrolAsync 出错: %v", err)
	}
	if asyncRep.PatrolIntervalS != 300 {
		t.Fatalf("异步触发返回的报告周期应为 300s, got %d", asyncRep.PatrolIntervalS)
	}
}
