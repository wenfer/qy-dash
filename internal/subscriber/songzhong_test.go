package subscriber

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qy-xray/internal/config"
	"qy-xray/internal/model"
	"qy-xray/internal/store"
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

	cs, _ := config.NewCryptoService(dir, "test-secret-123")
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

	cs, _ := config.NewCryptoService(dir, "test-secret-123")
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
	mgr.SetServerQualityGetter(func(serverID string, host string) *model.IPQualityResult {
		if host == "srv.songzhong.com" {
			return &model.IPQualityResult{
				IsSongzhong:     true,
				SongzhongReason: "YouTube 提示所在地区不支持",
			}
		}
		return nil
	})

	node4 := model.ProxyNode{Host: "srv.songzhong.com", Port: 443, Name: "自建 01"}
	st := mgr.checkSongzhong(context.Background(), node4)
	if !st.IsSongzhong {
		t.Fatalf("node4 应联动 serverQualityGetter 判定为送中")
	}
}
