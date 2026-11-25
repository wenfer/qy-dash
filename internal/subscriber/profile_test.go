package subscriber

import (
	"strings"
	"testing"

	"qy-dash/internal/model"
)

// ============================================================
// 输出整形方案测试
//
// golden_test.go 证明「默认方案与历史输出逐字节一致」；本文件证明
// 「自定义方案确实生效」，以及选择器的语义边界。
// ============================================================

func profileTestProxies() []clashProxy {
	return []clashProxy{
		{Name: "🇭🇰香港 01", Type: "vless"},
		{Name: "🇭🇰香港 02", Type: "trojan"},
		{Name: "🇯🇵日本 01", Type: "vless"},
		{Name: "🇺🇸美国 01", Type: "ss"},
		{Name: "过期提醒-请续费", Type: "vless"},
	}
}

func profileTestNodes() []model.ProxyNode {
	return []model.ProxyNode{
		{Protocol: "vless", Name: "香港 01", Host: "hk01.example.com", Port: 443,
			Params: map[string]string{"uuid": "11111111-2222-3333-4444-555555555555"}},
		{Protocol: "trojan", Name: "日本 02", Host: "jp02.example.com", Port: 443,
			Params: map[string]string{"password": "pw"}},
	}
}

// TestDefaultRenderProfileMatchesLegacyShape 锁住默认方案的结构。
//
// 与 golden 互补：golden 比的是最终字节，这里比的是方案本身的形状，
// 便于在改坏时直接看出「是主组的选择器丢了」这类具体原因。
func TestDefaultRenderProfileMatchesLegacyShape(t *testing.T) {
	p := defaultRenderProfile()

	if len(p.Groups) != 2 {
		t.Fatalf("默认应有 2 个策略组，实际 %d", len(p.Groups))
	}
	main, auto := p.Groups[0], p.Groups[1]

	if main.Name != clashGroupMain || main.Type != "select" {
		t.Errorf("主组应为 select 且名为 %q，实际 %q/%q", clashGroupMain, main.Name, main.Type)
	}
	// 自动组必须是主组的第一项：Clash 默认选中策略组首项，首位决定默认出口
	if len(main.Members) != 1 || main.Members[0] != clashGroupAuto {
		t.Errorf("主组首项应为自动组，实际 %v", main.Members)
	}
	// 两组都必须「全选节点」——空条件的选择器即全选
	for _, g := range []ProxyGroupSpec{main, auto} {
		if g.Selector == nil {
			t.Fatalf("组 %q 的选择器不应为 nil（会变成不含任何节点的空组）", g.Name)
		}
		for _, p := range profileTestProxies() {
			if !g.Selector.matches(p) {
				t.Errorf("组 %q 的选择器应全选，却漏掉了 %q", g.Name, p.Name)
			}
		}
	}

	if auto.Name != clashGroupAuto || auto.Type != "url-test" {
		t.Errorf("自动组应为 url-test 且名为 %q，实际 %q/%q", clashGroupAuto, auto.Name, auto.Type)
	}
	if len(auto.Members) != 0 {
		t.Errorf("自动组不应有显式成员，实际 %v", auto.Members)
	}
	if auto.URL != clashSpeedTestURL || auto.Interval != 300 || auto.Tolerance != 50 {
		t.Errorf("自动组测速参数被改动: url=%q interval=%d tolerance=%d", auto.URL, auto.Interval, auto.Tolerance)
	}

	if len(p.Rules) != 1 || p.Rules[0] != "MATCH,"+clashGroupMain {
		t.Errorf("默认规则应只有一条 MATCH 指向主组，实际 %v", p.Rules)
	}
}

func TestExpandClashGroups(t *testing.T) {
	proxies := []clashProxy{{Name: "节点A", Type: "vless"}, {Name: "节点B", Type: "trojan"}}
	specs := []ProxyGroupSpec{
		{Name: "纯组合", Type: "select", Members: []string{"DIRECT"}, Selector: nil},
		{Name: "组合加全量", Type: "select", Members: []string{"纯组合"}, Selector: allNodesSelector()},
		{Name: "纯全量", Type: "url-test", Selector: allNodesSelector()},
	}
	groups := expandClashGroups(specs, proxies)

	if len(groups) != 3 {
		t.Fatalf("组数不符: %d", len(groups))
	}
	// nil 选择器不得纳入任何节点
	if strings.Join(groups[0].Proxies, "|") != "DIRECT" {
		t.Errorf("纯组合组不应包含节点，实际 %v", groups[0].Proxies)
	}
	// 显式成员在前、选中的节点在后——顺序决定客户端里的默认选中项
	if strings.Join(groups[1].Proxies, "|") != "纯组合|节点A|节点B" {
		t.Errorf("成员顺序错误，实际 %v", groups[1].Proxies)
	}
	if strings.Join(groups[2].Proxies, "|") != "节点A|节点B" {
		t.Errorf("纯全量组成员错误，实际 %v", groups[2].Proxies)
	}
}

func TestRelayGroupSupport(t *testing.T) {
	proxies := []clashProxy{
		{Name: "节点A", Type: "vless", Server: "1.1.1.1", Port: 443},
		{Name: "节点B", Type: "trojan", Server: "2.2.2.2", Port: 443},
	}
	specs := []ProxyGroupSpec{
		{Name: "中继链", Type: "relay", Members: []string{"节点A", "节点B"}, Selector: nil},
	}
	groups := expandClashGroups(specs, proxies)
	if len(groups) != 1 {
		t.Fatalf("组数不符: %d", len(groups))
	}
	if groups[0].Type != "relay" {
		t.Errorf("组类型应为 relay，实际 %s", groups[0].Type)
	}

	// 转换为现代内核支持的 dialer-proxy 链式节点
	newProxies, newGroups, _ := applyDialerProxies(proxies, groups, specs)
	if newGroups[0].Type != "select" {
		t.Errorf("转换后策略组类型应为 select，实际 %s", newGroups[0].Type)
	}
	if len(newProxies) != 3 {
		t.Fatalf("应增加一个链式 proxy，实际总数: %d", len(newProxies))
	}
	if newProxies[2].DialerProxy != "节点A" {
		t.Errorf("链式代理 dialer-proxy 应为 节点A，实际 %s", newProxies[2].DialerProxy)
	}

	yaml := writeClashYAML(newProxies, newGroups, nil, []string{"MATCH,中继链"})
	if strings.Contains(yaml, "type: relay") {
		t.Errorf("YAML 绝不应包含废弃的 type: relay（会导致 Mihomo 启动报错），实际: %s", yaml)
	}
	if !strings.Contains(yaml, "dialer-proxy: 节点A") {
		t.Errorf("YAML 必须包含 dialer-proxy: 节点A，实际: %s", yaml)
	}
	if strings.Contains(yaml, "url:") {
		t.Errorf("relay 组不应包含 url 测速字段，实际: %s", yaml)
	}

	p := &model.SubProfile{
		Name: "中继方案",
		Groups: []model.ProxyGroupDef{
			{Name: "前置组", Type: model.GroupTypeSelect, Includes: []string{"DIRECT"}},
			{Name: "中继链", Type: model.GroupTypeRelay, Includes: []string{"前置组"}},
		},
		Rules: []string{"MATCH,中继链"},
	}
	_, err := ValidateProfile(p)
	if err != nil {
		t.Fatalf("验证带有 relay 的方案失败: %v", err)
	}

	// 验证 relay 组直接包含 DIRECT 时必须被拒绝
	pBad := &model.SubProfile{
		Name: "非法中继方案",
		Groups: []model.ProxyGroupDef{
			{Name: "中继链", Type: model.GroupTypeRelay, Includes: []string{"DIRECT"}},
		},
		Rules: []string{"MATCH,中继链"},
	}
	if _, err := ValidateProfile(pBad); err == nil {
		t.Errorf("relay 策略组直接包含 DIRECT 必须被拦截")
	}
}

func TestRenderClashRelayDialerProxy(t *testing.T) {
	nodes := []model.ProxyNode{
		{Name: "香港前置", Protocol: "vless", Host: "1.1.1.1", Port: 443, Params: map[string]string{"uuid": "abc-123"}},
		{Name: "美国落地", Protocol: "vless", Host: "2.2.2.2", Port: 443, Params: map[string]string{"uuid": "def-456"}},
	}
	p := &model.SubProfile{
		Name: "链式代理方案",
		Groups: []model.ProxyGroupDef{
			{Name: "链式代理", Type: model.GroupTypeRelay, Includes: []string{"香港前置", "美国落地"}},
		},
		Rules: []string{"MATCH,链式代理"},
	}
	rp, err := buildRenderProfile(p)
	if err != nil {
		t.Fatalf("编译方案失败: %v", err)
	}
	out, err := renderClash(nodes, true, rp)
	if err != nil {
		t.Fatalf("renderClash 失败: %v", err)
	}

	// 核心断言：绝对不能包含废弃的 type: relay（会导致 Mihomo: relay type was removed, please using dialer-proxy instead 报错）
	if strings.Contains(out.Content, "type: relay") {
		t.Fatalf("输出包含废弃的 type: relay:\n%s", out.Content)
	}

	// 必须包含 dialer-proxy
	if !strings.Contains(out.Content, "dialer-proxy: 香港前置") {
		t.Errorf("输出缺少 dialer-proxy: 香港前置:\n%s", out.Content)
	}

	// 策略组必须为 select 类型，且包含链式节点
	if !strings.Contains(out.Content, "- name: 链式代理\n    type: select\n    proxies:\n      - 香港前置 ➔ 美国落地") {
		t.Errorf("策略组缺少预期的链式 select 结构:\n%s", out.Content)
	}
}

func TestRenderModernGroupDialerProxy(t *testing.T) {
	nodes := []model.ProxyNode{
		{Name: "香港前置", Protocol: "vless", Host: "1.1.1.1", Port: 443, Params: map[string]string{"uuid": "abc-123"}},
		{Name: "美国落地", Protocol: "vless", Host: "2.2.2.2", Port: 443, Params: map[string]string{"uuid": "def-456"}},
	}
	p := &model.SubProfile{
		Name: "现代链式方案",
		Groups: []model.ProxyGroupDef{
			{
				Name:        "中继落地组",
				Type:        model.GroupTypeSelect,
				Includes:    []string{"美国落地"},
				DialerProxy: "香港前置",
			},
		},
		Rules: []string{"MATCH,中继落地组"},
	}
	rp, err := buildRenderProfile(p)
	if err != nil {
		t.Fatalf("编译方案失败: %v", err)
	}
	out, err := renderClash(nodes, true, rp)
	if err != nil {
		t.Fatalf("renderClash 失败: %v", err)
	}

	// 必须包含 dialer-proxy
	if !strings.Contains(out.Content, "dialer-proxy: 香港前置") {
		t.Errorf("输出缺少 dialer-proxy: 香港前置:\n%s", out.Content)
	}

	// 策略组必须为 select 类型，且包含链式节点
	if !strings.Contains(out.Content, "- name: 中继落地组\n    type: select\n    proxies:\n      - 香港前置 ➔ 美国落地") {
		t.Errorf("策略组缺少预期的链式 select 结构:\n%s", out.Content)
	}

	// 测试 sing-box 渲染：必须包含 detour: "香港前置"
	sbOut, err := renderSingboxWithProfile(nodes, &rp)
	if err != nil {
		t.Fatalf("renderSingboxWithProfile 失败: %v", err)
	}
	if !strings.Contains(sbOut.Content, `"detour":"香港前置"`) && !strings.Contains(sbOut.Content, `"detour": "香港前置"`) {
		t.Errorf("sing-box 输出必须包含 detour 前置代理:\n%s", sbOut.Content)
	}
}

func TestReconcileOrphanDialerProxyAndDetour(t *testing.T) {
	// 场景：节点带有 dialer_proxy: "前置-机场"（来自清洗规则附加或上游订阅），
	// 但当前订阅方案中不存在名为 "前置-机场" 的节点或策略组。
	// 修复前：Clash 会直接输出 dialer-proxy: 前置-机场，导致 Mihomo 报 proxy [...] dialer-proxy [...] not found 并拒绝启动；
	// 修复后：系统在渲染期自动调和并移除悬空的 dialer-proxy/detour，记录告警，并通过完整性校验。
	nodes := []model.ProxyNode{
		{
			Name:        "US-静态151「洛杉矶」",
			Protocol:    "http",
			Host:        "brd.superproxy.io",
			Port:        44445,
			DialerProxy: "前置-机场",
			Params:      map[string]string{"username": "u", "password": "p"},
		},
		{
			Name:     "正常直连节点",
			Protocol: "vless",
			Host:     "1.1.1.1",
			Port:     443,
			Params:   map[string]string{"uuid": "abc-123"},
		},
	}
	p := &model.SubProfile{
		Name: "调和悬空前置测试方案",
		Groups: []model.ProxyGroupDef{
			{
				Name:     "节点选择",
				Type:     model.GroupTypeSelect,
				Includes: []string{"US-静态151「洛杉矶」", "正常直连节点"},
			},
		},
		Rules: []string{"MATCH,节点选择"},
	}
	rp, err := buildRenderProfile(p)
	if err != nil {
		t.Fatalf("编译方案失败: %v", err)
	}

	// 1. Clash 渲染验证
	out, err := renderClash(nodes, true, rp)
	if err != nil {
		t.Fatalf("renderClash 不应报错: %v", err)
	}
	if strings.Contains(out.Content, "dialer-proxy: 前置-机场") {
		t.Errorf("悬空的 dialer-proxy 应被清除，实际仍包含:\n%s", out.Content)
	}
	foundWarning := false
	for _, w := range out.Warnings {
		if (strings.Contains(w, "前置节点") || strings.Contains(w, "前置-机场")) && strings.Contains(w, "不存在") {
			foundWarning = true
			break
		}
	}
	if !foundWarning {
		t.Errorf("Clash 输出应记录前置代理不存在的警告，实际警告: %v", out.Warnings)
	}

	// 2. sing-box 渲染验证
	sbOut, err := renderSingboxWithProfile(nodes, &rp)
	if err != nil {
		t.Fatalf("renderSingboxWithProfile 不应报错: %v", err)
	}
	if strings.Contains(sbOut.Content, "前置-机场") {
		t.Errorf("sing-box 输出悬空的 detour 应被清除，实际仍包含:\n%s", sbOut.Content)
	}
	foundSbWarning := false
	for _, w := range sbOut.Warnings {
		if (strings.Contains(w, "前置节点") || strings.Contains(w, "前置-机场")) && strings.Contains(w, "不存在") {
			foundSbWarning = true
			break
		}
	}
	if !foundSbWarning {
		t.Errorf("sing-box 输出应记录 detour 不存在的警告，实际警告: %v", sbOut.Warnings)
	}
}

// TestNormalizeDialerProxyToBuiltinGroup 验证：
// 1. 节点自带 dialer-proxy: "前置-机场" 被自动转为 "前置节点"；
// 2. 当配置中包含内置的 "前置节点" 策略组时，dialer-proxy / detour 完整保留且不触发悬空移除告警。
func TestNormalizeDialerProxyToBuiltinGroup(t *testing.T) {
	nodes := []model.ProxyNode{
		{
			Name:        "US-静态151「洛杉矶」",
			Protocol:    "http",
			Host:        "brd.superproxy.io",
			Port:        44445,
			DialerProxy: "前置-机场",
			Params:      map[string]string{"username": "u", "password": "p"},
		},
		{
			Name:     "正常直连节点",
			Protocol: "vless",
			Host:     "1.1.1.1",
			Port:     443,
			Params:   map[string]string{"uuid": "abc-123"},
		},
	}
	p := &model.SubProfile{
		Name: "内置前置节点方案",
		Groups: []model.ProxyGroupDef{
			{
				Name:     "节点选择",
				Type:     model.GroupTypeSelect,
				Includes: []string{"自动测速", "前置节点", "DIRECT"},
			},
			{
				Name:     "前置节点",
				Type:     model.GroupTypeSelect,
				Includes: []string{"DIRECT"},
			},
			{
				Name: "自动测速",
				Type: model.GroupTypeURLTest,
				URL:  "http://www.gstatic.com/generate_204",
			},
		},
		Rules: []string{"MATCH,节点选择"},
	}
	rp, err := buildRenderProfile(p)
	if err != nil {
		t.Fatalf("编译方案失败: %v", err)
	}

	// 1. Clash 渲染验证：前置-机场 自动转为 前置节点，且 dialer-proxy 被成功保留
	out, err := renderClash(nodes, true, rp)
	if err != nil {
		t.Fatalf("renderClash 不应报错: %v", err)
	}
	if !strings.Contains(out.Content, "dialer-proxy: 前置节点") {
		t.Errorf("Clash 输出必须包含转换后的 dialer-proxy: 前置节点，实际输出:\n%s", out.Content)
	}
	if strings.Contains(out.Content, "dialer-proxy: 前置-机场") {
		t.Errorf("Clash 输出不应再包含旧的前置-机场:\n%s", out.Content)
	}
	for _, w := range out.Warnings {
		if strings.Contains(w, "前置") && strings.Contains(w, "不存在") {
			t.Errorf("不应产生前置代理不存在的警告: %s", w)
		}
	}

	// 2. sing-box 渲染验证：detour 被成功保留为 前置节点
	sbOut, err := renderSingboxWithProfile(nodes, &rp)
	if err != nil {
		t.Fatalf("renderSingboxWithProfile 不应报错: %v", err)
	}
	if !strings.Contains(sbOut.Content, `"detour":"前置节点"`) && !strings.Contains(sbOut.Content, `"detour": "前置节点"`) {
		t.Errorf("sing-box 输出必须包含保留的 detour: 前置节点:\n%s", sbOut.Content)
	}
	for _, w := range sbOut.Warnings {
		if strings.Contains(w, "前置") && strings.Contains(w, "不存在") {
			t.Errorf("不应产生前置代理不存在的警告: %s", w)
		}
	}
}

// TestCompileSelectorSemantics 覆盖「什么时候算全选、什么时候完全不选」。
//
// 这两个边界最容易写错，且错了都是静默的：要么组里凭空多出全部节点，
// 要么组空掉被兜底成 DIRECT。
func TestCompileSelectorSemantics(t *testing.T) {
	t.Run("无条件无显式成员视为全选", func(t *testing.T) {
		sel, err := compileSelector(model.ProxyGroupDef{Name: "g"})
		if err != nil {
			t.Fatalf("不该报错: %v", err)
		}
		if sel == nil {
			t.Fatal("应返回全选选择器，否则该组必然为空、毫无意义")
		}
		if !sel.matches(clashProxy{Name: "任意", Type: "vless"}) {
			t.Error("全选选择器应匹配任意节点")
		}
	})

	t.Run("无条件但有显式成员视为纯组合组", func(t *testing.T) {
		sel, err := compileSelector(model.ProxyGroupDef{
			Name: "总开关", Includes: []string{"DIRECT", "别的组"},
		})
		if err != nil {
			t.Fatalf("不该报错: %v", err)
		}
		if sel != nil {
			t.Error("纯组合组不应纳入节点，选择器应为 nil")
		}
	})

	t.Run("策略组勾选排除送中且展示全部节点手动选择", func(t *testing.T) {
		sel, err := compileSelector(model.ProxyGroupDef{
			Name: "免送中组", Type: "select", ExcludeSongzhong: true, ExcludeInvalid: true,
		})
		if err != nil {
			t.Fatalf("不该报错: %v", err)
		}
		if sel == nil {
			t.Fatal("免送中策略组应生成选择器以纳入全部干净节点")
		}
		if !sel.ExcludeSongzhong || !sel.ExcludeInvalid {
			t.Errorf("策略组选择器应开启送中与离线过滤，got %+v", sel)
		}
		if sel.matches(clashProxy{Name: "香港 02 [送中]", Server: "1.1.1.1", Port: 443, IsSongzhong: true, IsAlive: true}) {
			t.Error("不应匹配送中节点")
		}
		if !sel.matches(clashProxy{Name: "香港 01", Server: "1.1.1.1", Port: 443, IsSongzhong: false, IsAlive: true}) {
			t.Error("应匹配正常干净节点")
		}
	})

	t.Run("包含裸写ROC正则自动添加边界避免误伤DEDIROCK", func(t *testing.T) {
		sel, err := compileSelector(model.ProxyGroupDef{
			Name:   "台湾节点",
			Filter: `(?i)台|新北|彰化|Taiwan|ROC|🇹🇼|🇼🇸|(^|[^A-Za-z])(TW|TWN|TPE)([^A-Za-z]|$)`,
		})
		if err != nil {
			t.Fatalf("编译失败: %v", err)
		}
		if sel == nil || sel.Filter == nil {
			t.Fatal("选择器正则不应为空")
		}
		// 验证不误伤包含 rock 的节点
		if sel.Filter.MatchString("US-DEDIROCK") {
			t.Error("不应将 US-DEDIROCK 误判为台湾节点")
		}
		if sel.Filter.MatchString("BLACKROCK-01") {
			t.Error("不应将 BLACKROCK 误判为台湾节点")
		}
		if sel.Filter.MatchString("Rocket-US") {
			t.Error("不应将 Rocket 误判为台湾节点")
		}
		// 验证正常台湾 ROC 命名正常匹配
		if !sel.Filter.MatchString("TW-ROC-01") {
			t.Error("应正常匹配 TW-ROC-01")
		}
		if !sel.Filter.MatchString("ROC-01") {
			t.Error("应正常匹配 ROC-01")
		}
		if !sel.Filter.MatchString("🇹🇼 台湾 01") {
			t.Error("应正常匹配 🇹🇼 台湾 01")
		}
	})

	t.Run("正则非法应报错而非静默忽略", func(t *testing.T) {
		if _, err := compileSelector(model.ProxyGroupDef{Name: "g", Filter: "("}); err == nil {
			t.Error("非法 Filter 正则应报错，让用户看到能照着改的提示")
		}
		if _, err := compileSelector(model.ProxyGroupDef{Name: "g", Exclude: "[z-a]"}); err == nil {
			t.Error("非法 Exclude 正则应报错")
		}
	})
}

func TestNodeSelectorMatches(t *testing.T) {
	proxies := profileTestProxies()

	selected := func(g model.ProxyGroupDef) []string {
		t.Helper()
		sel, err := compileSelector(g)
		if err != nil {
			t.Fatalf("编译选择器失败: %v", err)
		}
		var out []string
		for _, p := range proxies {
			if sel.matches(p) {
				out = append(out, p.Name)
			}
		}
		return out
	}

	cases := []struct {
		name string
		def  model.ProxyGroupDef
		want string
	}{
		{"按名称正则", model.ProxyGroupDef{Filter: "香港"}, "🇭🇰香港 01|🇭🇰香港 02"},
		{"排除优先于纳入", model.ProxyGroupDef{Filter: "香港|日本", Exclude: "02"}, "🇭🇰香港 01|🇯🇵日本 01"},
		{"按协议", model.ProxyGroupDef{Protocols: []string{"vless"}}, "🇭🇰香港 01|🇯🇵日本 01|过期提醒-请续费"},
		{"协议大小写不敏感", model.ProxyGroupDef{Protocols: []string{"VLESS"}}, "🇭🇰香港 01|🇯🇵日本 01|过期提醒-请续费"},
		{"按地区码", model.ProxyGroupDef{Regions: []string{"HK"}}, "🇭🇰香港 01|🇭🇰香港 02"},
		{"地区码小写也认", model.ProxyGroupDef{Regions: []string{"jp"}}, "🇯🇵日本 01"},
		{"多条件取交集", model.ProxyGroupDef{Regions: []string{"HK"}, Protocols: []string{"vless"}}, "🇭🇰香港 01"},
		{"无法识别地区的节点不入地区组", model.ProxyGroupDef{Regions: []string{"HK", "JP", "US"}},
			"🇭🇰香港 01|🇭🇰香港 02|🇯🇵日本 01|🇺🇸美国 01"},
	}

	for _, c := range cases {
		if got := strings.Join(selected(c.def), "|"); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestDetectRegionCode(t *testing.T) {
	cases := []struct{ name, want string }{
		{"🇭🇰 香港 01", "HK"},
		{"HK-01", "HK"},
		// 不带分隔符的编号是机场最常见的命名，必须认出
		{"🇭🇰HK01", "HK"},
		{"JP02", "JP"},
		{"US003", "US"},
		{"usa01", "US"}, // usa 比 us 更长，不能被 us 抢先后判成不匹配
		{"日本东京 IEPL", "JP"},
		{"US-Los Angeles", "US"},
		{"台湾 彰化", "TW"},
		// 放宽不能误伤英文单词
		{"user-node", ""},
		{"information", ""},
		{"must-have", ""},
		{"火星基地", ""}, // 识别不出就是空，不能瞎猜
		{"", ""},
	}
	for _, c := range cases {
		if got := detectRegionCode(c.name); got != c.want {
			t.Errorf("detectRegionCode(%q) = %q want %q", c.name, got, c.want)
		}
	}
}

func TestBuildRenderProfile(t *testing.T) {
	t.Run("nil 退回默认方案", func(t *testing.T) {
		p, err := buildRenderProfile(nil)
		if err != nil {
			t.Fatalf("不该报错: %v", err)
		}
		if len(p.Groups) != 2 || p.Groups[0].Name != clashGroupMain {
			t.Errorf("应退回默认方案，实际 %+v", p.Groups)
		}
	})

	t.Run("有方案但没定义任何组也退回默认", func(t *testing.T) {
		// 「挂了方案但一个组都没配」与「没挂方案」对渲染端是同一件事，
		// 都不该产出一份没有策略组的配置
		p, err := buildRenderProfile(&model.SubProfile{Name: "空方案"})
		if err != nil {
			t.Fatalf("不该报错: %v", err)
		}
		if len(p.Groups) != 2 {
			t.Errorf("应退回默认方案，实际 %d 个组", len(p.Groups))
		}
	})

	t.Run("正则非法整体报错", func(t *testing.T) {
		_, err := buildRenderProfile(&model.SubProfile{
			Groups: []model.ProxyGroupDef{{Name: "坏组", Filter: "(["}},
		})
		if err == nil {
			t.Error("非法正则应整体报错，而不是悄悄少一个组")
		}
	})

	t.Run("字段完整映射", func(t *testing.T) {
		p, err := buildRenderProfile(&model.SubProfile{
			Groups: []model.ProxyGroupDef{{
				Name: "港区", Type: model.GroupTypeURLTest, Filter: "香港",
				Includes: []string{"DIRECT"}, URL: "http://x/generate_204",
				Interval: 120, Tolerance: 20,
			}},
			Rules: []string{"MATCH,港区"},
		})
		if err != nil {
			t.Fatalf("不该报错: %v", err)
		}
		g := p.Groups[0]
		if g.Name != "港区" || g.Type != "url-test" || g.Interval != 120 || g.Tolerance != 20 {
			t.Errorf("字段映射不完整: %+v", g)
		}
		if len(g.Members) != 1 || g.Members[0] != "DIRECT" {
			t.Errorf("Includes 未映射到 Members: %v", g.Members)
		}
		if len(p.Rules) != 1 {
			t.Errorf("规则未映射: %v", p.Rules)
		}
	})

	t.Run("纯调度组合组智能联动传递排除送中与离线", func(t *testing.T) {
		p, err := buildRenderProfile(&model.SubProfile{
			Groups: []model.ProxyGroupDef{
				{
					Name:             "调度组",
					Type:             model.GroupTypeSelect,
					Includes:         []string{"延迟优先", "香港节点", "日本节点"},
					ExcludeSongzhong: true,
					ExcludeInvalid:   true,
				},
				{
					Name:     "香港节点",
					Type:     model.GroupTypeURLTest,
					Filter:   "香港",
					Includes: []string{},
				},
				{
					Name:     "日本节点",
					Type:     model.GroupTypeURLTest,
					Filter:   "日本",
					Includes: []string{},
				},
				{
					Name:     "台湾节点",
					Type:     model.GroupTypeURLTest,
					Filter:   "台湾",
					Includes: []string{},
				},
				{
					Name:     "延迟优先",
					Type:     model.GroupTypeURLTest,
					Includes: []string{},
				},
			},
		})
		if err != nil {
			t.Fatalf("buildRenderProfile 失败: %v", err)
		}

		specMap := make(map[string]ProxyGroupSpec, len(p.Groups))
		for _, g := range p.Groups {
			specMap[g.Name] = g
		}

		// 验证直接引用的香港节点和日本节点联动继承了 ExcludeSongzhong 与 ExcludeInvalid
		hkSpec := specMap["香港节点"]
		if hkSpec.Selector == nil || !hkSpec.Selector.ExcludeSongzhong || !hkSpec.Selector.ExcludeInvalid {
			t.Errorf("香港节点未能正确继承联动送中与存活过滤: %+v", hkSpec.Selector)
		}

		jpSpec := specMap["日本节点"]
		if jpSpec.Selector == nil || !jpSpec.Selector.ExcludeSongzhong || !jpSpec.Selector.ExcludeInvalid {
			t.Errorf("日本节点未能正确继承联动送中与存活过滤: %+v", jpSpec.Selector)
		}

		latencySpec := specMap["延迟优先"]
		if latencySpec.Selector == nil || !latencySpec.Selector.ExcludeSongzhong || !latencySpec.Selector.ExcludeInvalid {
			t.Errorf("延迟优先组未能正确继承联动送中与存活过滤: %+v", latencySpec.Selector)
		}

		// 验证未被引用的台湾节点保持原始设置，不被误传播送中与离线过滤设置
		twSpec := specMap["台湾节点"]
		if twSpec.Selector == nil || twSpec.Selector.ExcludeSongzhong || twSpec.Selector.ExcludeInvalid {
			t.Errorf("未被引用的台湾节点不应被误染送中或离线过滤设置: %+v", twSpec.Selector)
		}
	})

	t.Run("用户场景端到端验证：Google过滤送中且全节点手动选择与DEDIROCK精准归位", func(t *testing.T) {
		vlessParams := map[string]string{"uuid": "11111111-2222-3333-4444-555555555555"}
		nodes := []model.ProxyNode{
			{Protocol: "vless", Name: "US-DEDIROCK", Host: "us.dedirock.com", Port: 443, Params: vlessParams, IsAlive: true, IsSongzhong: false},
			{Protocol: "vless", Name: "🇭🇰香港 01", Host: "hk01.com", Port: 443, Params: vlessParams, IsAlive: true, IsSongzhong: false},
			{Protocol: "vless", Name: "🇭🇰香港 02 [送中]", Host: "hk02.com", Port: 443, Params: vlessParams, IsAlive: true, IsSongzhong: true},
			{Protocol: "vless", Name: "🇹🇼台湾 01", Host: "tw01.com", Port: 443, Params: vlessParams, IsAlive: true, IsSongzhong: false},
			{Protocol: "vless", Name: "本系统自建节点", Host: "local.com", Port: 443, Params: vlessParams, IsAlive: true, IsSongzhong: false},
		}

		profile := &model.SubProfile{
			Groups: []model.ProxyGroupDef{
				{
					Name:     "节点选择",
					Type:     model.GroupTypeSelect,
					Includes: []string{"Google", "香港节点", "DIRECT"},
				},
				{
					Name:             "Google",
					Type:             model.GroupTypeSelect,
					Filter:           "",
					ExcludeSongzhong: true,
					ExcludeInvalid:   true,
				},
				{
					Name:             "香港节点",
					Type:             model.GroupTypeURLTest,
					Filter:           "(?i)香港|HK",
					ExcludeSongzhong: true,
				},
				{
					Name:   "台湾节点",
					Type:   model.GroupTypeURLTest,
					Filter: `(?i)台|新北|彰化|Taiwan|ROC|🇹🇼|🇼🇸|(^|[^A-Za-z])(TW|TWN|TPE)([^A-Za-z]|$)`,
				},
				{
					Name:   "美国节点",
					Type:   model.GroupTypeURLTest,
					Filter: `(?i)美国|US|America`,
				},
			},
			Rules: []string{"DOMAIN-SUFFIX,google.com,Google", "MATCH,节点选择"},
		}

		rp, err := buildRenderProfile(profile)
		if err != nil {
			t.Fatalf("buildRenderProfile 失败: %v", err)
		}

		res, err := RenderWithProfile(nodes, model.OutputFormatClashMeta, &rp)
		if err != nil {
			t.Fatalf("RenderWithProfile 失败: %v", err)
		}

		content := res.Content

		// 1. Google 组：配置了 select 手动选择模式并开启送中过滤，平铺展示全量干净非送中节点，绝不能包含 香港 02 [送中]
		googleIdx := strings.Index(content, "- name: Google")
		hkIdx := strings.Index(content, "- name: 香港节点")
		if googleIdx == -1 || hkIdx == -1 || googleIdx >= hkIdx {
			t.Fatalf("Google 策略组未正确渲染: %s", content)
		}
		googleSection := content[googleIdx:hkIdx]
		if !strings.Contains(googleSection, "type: select") {
			t.Errorf("Google 组必须为 select 手动选择模式:\n%s", googleSection)
		}
		if !strings.Contains(googleSection, "- US-DEDIROCK") ||
			!strings.Contains(googleSection, "- 🇭🇰香港 01") ||
			!strings.Contains(googleSection, "- 🇹🇼台湾 01") ||
			!strings.Contains(googleSection, "- 本系统自建节点") {
			t.Errorf("Google 组必须展示全量干净节点供手动选择:\n%s", googleSection)
		}
		if strings.Contains(googleSection, "香港 02 [送中]") {
			t.Errorf("Google 组绝不能包含送中节点:\n%s", googleSection)
		}

		// 2. 节点选择纯组合组：只包含显式成员，不直接平铺全订阅节点
		mainIdx := strings.Index(content, "- name: 节点选择")
		mainSection := content[mainIdx:googleIdx]
		if !strings.Contains(mainSection, "- Google") || !strings.Contains(mainSection, "- 香港节点") || !strings.Contains(mainSection, "- DIRECT") {
			t.Errorf("节点选择组未包含显式成员:\n%s", mainSection)
		}
		if strings.Contains(mainSection, "US-DEDIROCK") || strings.Contains(mainSection, "香港 01") {
			t.Errorf("节点选择组为纯组合调度组，不应灌入底层节点:\n%s", mainSection)
		}

		// 3. 香港节点组：包含干净的 香港 01，且排除了 香港 02 [送中]
		twIdx := strings.Index(content, "- name: 台湾节点")
		if twIdx == -1 {
			t.Fatalf("缺少台湾节点组")
		}
		hkSection := content[hkIdx:twIdx]
		if !strings.Contains(hkSection, "- 🇭🇰香港 01") {
			t.Errorf("香港节点组未包含干净节点:\n%s", hkSection)
		}
		if strings.Contains(hkSection, "香港 02 [送中]") {
			t.Errorf("香港节点组未排除送中节点:\n%s", hkSection)
		}

		// 4. 台湾节点组：包含 台湾 01，但绝不能包含 US-DEDIROCK（解决 Bare ROC 误杀）
		if !strings.Contains(content, "- 🇹🇼台湾 01") {
			t.Errorf("台湾节点组未包含正常台湾节点:\n%s", content)
		}
		// 检查台湾节点段是否含有 US-DEDIROCK
		usIdx := strings.Index(content, "- name: 美国节点")
		if hkIdx != -1 && twIdx != -1 && usIdx != -1 && twIdx < usIdx {
			twSection := content[twIdx:usIdx]
			if strings.Contains(twSection, "US-DEDIROCK") {
				t.Errorf("台湾节点组误包含了 US-DEDIROCK:\n%s", twSection)
			}
		}

		// 5. 美国节点组：包含 US-DEDIROCK
		if usIdx != -1 {
			usSection := content[usIdx:]
			if !strings.Contains(usSection, "US-DEDIROCK") {
				t.Errorf("美国节点组未包含 US-DEDIROCK:\n%s", usSection)
			}
		}
	})
}

// TestRenderWithCustomProfile 证明自定义方案真的被用上了，而不是被忽略。
func TestRenderWithCustomProfile(t *testing.T) {
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "我的出口", Type: "select", Members: []string{"DIRECT"}, Selector: allNodesSelector()},
			{Name: "仅广告拦截", Type: "select", Members: []string{"REJECT"}},
		},
		Rules: []string{
			"DOMAIN-SUFFIX,ads.example.com,仅广告拦截",
			"GEOIP,CN,DIRECT",
			"MATCH,我的出口",
		},
	}

	out, err := RenderWithProfile(profileTestNodes(), model.OutputFormatClashMeta, profile)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}

	for _, want := range []string{"name: 我的出口", "name: 仅广告拦截"} {
		if !strings.Contains(out.Content, want) {
			t.Errorf("缺少自定义策略组 %q:\n%s", want, out.Content)
		}
	}
	// 默认组名必须消失——还在就说明 profile 被忽略了
	if strings.Contains(out.Content, clashGroupMain) {
		t.Errorf("自定义方案下不应再出现默认组 %q:\n%s", clashGroupMain, out.Content)
	}
	for _, want := range profile.Rules {
		if !strings.Contains(out.Content, "- "+want) {
			t.Errorf("缺少自定义规则 %q:\n%s", want, out.Content)
		}
	}
	if err := assertParseableYAML(out.Content); err != nil {
		t.Errorf("自定义方案产出的内容结构非法: %v", err)
	}
}

// TestRenderRejectsUnreconcilableProfile 这些缺陷无法靠调和补救，必须报错。
//
// 与「空组」「规则目标消失」不同：那两类是节点集合变化导致的动态缺口，
// 调和能给出一个不伪造用户意图的兜底。而下面这些是配置自身自相矛盾，
// 任何兜底都等于替用户猜，只能报错。
func TestRenderRejectsUnreconcilableProfile(t *testing.T) {
	cases := []struct {
		name    string
		profile *RenderProfile
	}{
		{
			"组成员指向不存在的组",
			&RenderProfile{
				Groups: []ProxyGroupSpec{{Name: "甲", Type: "select", Members: []string{"幽灵组"}}},
				Rules:  []string{"MATCH,甲"},
			},
		},
		{
			"组引用成环",
			&RenderProfile{
				Groups: []ProxyGroupSpec{
					{Name: "甲", Type: "select", Members: []string{"乙"}},
					{Name: "乙", Type: "select", Members: []string{"甲"}},
				},
				Rules: []string{"MATCH,甲"},
			},
		},
		{
			"组名重复",
			&RenderProfile{
				Groups: []ProxyGroupSpec{
					{Name: "重名", Type: "select", Selector: allNodesSelector()},
					{Name: "重名", Type: "select", Members: []string{"DIRECT"}},
				},
				Rules: []string{"MATCH,重名"},
			},
		},
		{
			"组名撞上内置策略",
			&RenderProfile{
				Groups: []ProxyGroupSpec{{Name: "DIRECT", Type: "select", Selector: allNodesSelector()}},
				Rules:  []string{"MATCH,DIRECT"},
			},
		},
	}

	for _, c := range cases {
		if _, err := RenderWithProfile(profileTestNodes(), model.OutputFormatClashMeta, c.profile); err == nil {
			t.Errorf("%s: 应在渲染期被拒绝，否则会发出一份客户端静默拒绝的配置", c.name)
		}
	}
}

// TestRenderNilProfileFallsBackToDefault 确认两参数的 Render 与显式传 nil 等价。
func TestRenderNilProfileFallsBackToDefault(t *testing.T) {
	for _, format := range []model.SubOutputFormat{
		model.OutputFormatV2ray, model.OutputFormatClash,
		model.OutputFormatClashMeta, model.OutputFormatSingbox,
	} {
		viaRender, err := Render(profileTestNodes(), format)
		if err != nil {
			t.Fatalf("%s Render 失败: %v", format, err)
		}
		viaNil, err := RenderWithProfile(profileTestNodes(), format, nil)
		if err != nil {
			t.Fatalf("%s RenderWithProfile(nil) 失败: %v", format, err)
		}
		if viaRender.Content != viaNil.Content {
			t.Errorf("%s: Render 与 RenderWithProfile(nil) 输出不一致", format)
		}
	}
}

// TestGoogleGroupNoSpecialHandlingWithSongzhongFilter 验证 Google 组不再有任何特殊死板限制（尊重用户配置的类型与成员），
// 同时保留送中过滤能力（当 ExcludeSongzhong 为 true 时正常剔除送中节点）。
func TestGoogleGroupNoSpecialHandlingWithSongzhongFilter(t *testing.T) {
	vlessParams := map[string]string{"uuid": "11111111-2222-3333-4444-555555555555"}
	nodes := []model.ProxyNode{
		{Name: "HK-01", Protocol: "vless", Host: "hk.com", Port: 443, Params: vlessParams, IsAlive: true, IsSongzhong: false},
		{Name: "US-01", Protocol: "vless", Host: "us.com", Port: 443, Params: vlessParams, IsAlive: true, IsSongzhong: false},
		{Name: "JP-送中", Protocol: "vless", Host: "jp.com", Port: 443, Params: vlessParams, IsAlive: true, IsSongzhong: true},
	}

	profile := &model.SubProfile{
		Groups: []model.ProxyGroupDef{
			{
				Name:     "节点选择",
				Type:     model.GroupTypeSelect,
				Includes: []string{"Google", "香港组", "DIRECT"},
			},
			{
				Name:             "Google",
				Type:             model.GroupTypeURLTest,
				Includes:         []string{"DIRECT"},
				ExcludeSongzhong: true, // 开启送中过滤
				ExcludeInvalid:   false,
			},
			{
				Name:   "香港组",
				Type:   model.GroupTypeURLTest,
				Filter: "(?i)HK",
			},
		},
		Rules: []string{"DOMAIN-SUFFIX,google.com,Google", "MATCH,节点选择"},
	}

	rp, err := buildRenderProfile(profile)
	if err != nil {
		t.Fatalf("buildRenderProfile error: %v", err)
	}

	res, err := RenderWithProfile(nodes, model.OutputFormatClashMeta, &rp)
	if err != nil {
		t.Fatalf("Render error: %v", err)
	}

	content := res.Content
	gIdx := strings.Index(content, "- name: Google")
	hkIdx := strings.Index(content, "- name: 香港组")
	if gIdx == -1 || hkIdx == -1 {
		t.Fatalf("Google group missing: %s", content)
	}
	googleSec := content[gIdx:hkIdx]

	// 1. 类型不应被强制覆盖为 select，尊重用户设定的 url-test
	if !strings.Contains(googleSec, "type: url-test") {
		t.Errorf("Google 组应保留用户配置的 url-test 类型: %s", googleSec)
	}
	// 2. 成员不应被强制清空，尊重用户配置
	if !strings.Contains(googleSec, "- DIRECT") {
		t.Errorf("Google 组应包含配置的成员 DIRECT: %s", googleSec)
	}
	// 3. 开启了 ExcludeSongzhong: true，必须有效剔除送中节点
	if strings.Contains(googleSec, "JP-送中") {
		t.Errorf("Google 组开启 ExcludeSongzhong 后绝不能包含送中节点: %s", googleSec)
	}
	// 4. 包含正常干净节点
	if !strings.Contains(googleSec, "- HK-01") || !strings.Contains(googleSec, "- US-01") {
		t.Errorf("Google 组必须包含所有干净物理节点: %s", googleSec)
	}
}

// TestChineseNodeAliasMatchingInOtherRules 验证专线前缀、城市及国旗等各种中文命名节点在分流策略组中能被精准匹配。
func TestChineseNodeAliasMatchingInOtherRules(t *testing.T) {
	vlessParams := map[string]string{"uuid": "11111111-2222-3333-4444-555555555555"}
	nodes := []model.ProxyNode{
		{Name: "广港专线 01", Protocol: "vless", Host: "1.1.1.1", Port: 443, Params: vlessParams, IsAlive: true},
		{Name: "深港 IEPL 02", Protocol: "vless", Host: "1.1.1.2", Port: 443, Params: vlessParams, IsAlive: true},
		{Name: "🇭🇰 03", Protocol: "vless", Host: "1.1.1.3", Port: 443, Params: vlessParams, IsAlive: true},
		{Name: "沪日专线 01", Protocol: "vless", Host: "2.1.1.1", Port: 443, Params: vlessParams, IsAlive: true},
		{Name: "东京 02", Protocol: "vless", Host: "2.1.1.2", Port: 443, Params: vlessParams, IsAlive: true},
		{Name: "🇯🇵 03", Protocol: "vless", Host: "2.1.1.3", Port: 443, Params: vlessParams, IsAlive: true},
		{Name: "深美专线 01", Protocol: "vless", Host: "3.1.1.1", Port: 443, Params: vlessParams, IsAlive: true},
		{Name: "硅谷 02", Protocol: "vless", Host: "3.1.1.2", Port: 443, Params: vlessParams, IsAlive: true},
		{Name: "🇺🇸 03", Protocol: "vless", Host: "3.1.1.3", Port: 443, Params: vlessParams, IsAlive: true},
		{Name: "广新专线 01", Protocol: "vless", Host: "4.1.1.1", Port: 443, Params: vlessParams, IsAlive: true},
		{Name: "狮城 02", Protocol: "vless", Host: "4.1.1.2", Port: 443, Params: vlessParams, IsAlive: true},
		{Name: "🇸🇬 03", Protocol: "vless", Host: "4.1.1.3", Port: 443, Params: vlessParams, IsAlive: true},
		{Name: "沪台 01", Protocol: "vless", Host: "5.1.1.1", Port: 443, Params: vlessParams, IsAlive: true},
		{Name: "台北 02", Protocol: "vless", Host: "5.1.1.2", Port: 443, Params: vlessParams, IsAlive: true},
		{Name: "🇹🇼 03", Protocol: "vless", Host: "5.1.1.3", Port: 443, Params: vlessParams, IsAlive: true},
	}

	profile := &model.SubProfile{
		Groups: []model.ProxyGroupDef{
			{
				Name:   "香港节点",
				Type:   model.GroupTypeURLTest,
				Filter: "(?i)香港|HK",
			},
			{
				Name:   "日本节点",
				Type:   model.GroupTypeURLTest,
				Filter: "(?i)日本|JP",
			},
			{
				Name:   "美国节点",
				Type:   model.GroupTypeURLTest,
				Filter: "(?i)美国|US",
			},
			{
				Name:   "新加坡节点",
				Type:   model.GroupTypeURLTest,
				Filter: "(?i)新加坡|SG",
			},
			{
				Name:   "台湾节点",
				Type:   model.GroupTypeURLTest,
				Filter: "(?i)台湾|TW",
			},
			{
				Name:   "OpenAI/AI",
				Type:   model.GroupTypeURLTest,
				Filter: "(?i)美|US|日本|JP|Singapore|SG|狮城",
			},
		},
		Rules: []string{"MATCH,香港节点"},
	}

	rp, err := buildRenderProfile(profile)
	if err != nil {
		t.Fatalf("buildRenderProfile error: %v", err)
	}

	res, err := RenderWithProfile(nodes, model.OutputFormatClashMeta, &rp)
	if err != nil {
		t.Fatalf("Render error: %v", err)
	}

	content := res.Content

	// 1. 香港组
	hkIdx := strings.Index(content, "- name: 香港节点")
	jpIdx := strings.Index(content, "- name: 日本节点")
	if hkIdx == -1 || jpIdx == -1 {
		t.Fatalf("香港或日本节点组未找到: %s", content)
	}
	hkSec := content[hkIdx:jpIdx]
	for _, expected := range []string{"广港专线 01", "深港 IEPL 02", "🇭🇰 03"} {
		if !strings.Contains(hkSec, expected) {
			t.Errorf("香港节点组应包含中文节点 %s:\n%s", expected, hkSec)
		}
	}

	// 2. 日本组
	usIdx := strings.Index(content, "- name: 美国节点")
	if usIdx == -1 {
		t.Fatalf("美国节点组未找到: %s", content)
	}
	jpSec := content[jpIdx:usIdx]
	for _, expected := range []string{"沪日专线 01", "东京 02", "🇯🇵 03"} {
		if !strings.Contains(jpSec, expected) {
			t.Errorf("日本节点组应包含中文节点 %s:\n%s", expected, jpSec)
		}
	}

	// 3. 美国组
	sgIdx := strings.Index(content, "- name: 新加坡节点")
	if sgIdx == -1 {
		t.Fatalf("新加坡节点组未找到: %s", content)
	}
	usSec := content[usIdx:sgIdx]
	for _, expected := range []string{"深美专线 01", "硅谷 02", "🇺🇸 03"} {
		if !strings.Contains(usSec, expected) {
			t.Errorf("美国节点组应包含中文节点 %s:\n%s", expected, usSec)
		}
	}

	// 4. 新加坡组
	twIdx := strings.Index(content, "- name: 台湾节点")
	if twIdx == -1 {
		t.Fatalf("台湾节点组未找到: %s", content)
	}
	sgSec := content[sgIdx:twIdx]
	for _, expected := range []string{"广新专线 01", "狮城 02", "🇸🇬 03"} {
		if !strings.Contains(sgSec, expected) {
			t.Errorf("新加坡节点组应包含中文节点 %s:\n%s", expected, sgSec)
		}
	}

	// 5. 台湾组
	aiIdx := strings.Index(content, "- name: OpenAI/AI")
	if aiIdx == -1 {
		t.Fatalf("OpenAI/AI 组未找到: %s", content)
	}
	twSec := content[twIdx:aiIdx]
	for _, expected := range []string{"沪台 01", "台北 02", "🇹🇼 03"} {
		if !strings.Contains(twSec, expected) {
			t.Errorf("台湾节点组应包含中文节点 %s:\n%s", expected, twSec)
		}
	}

	// 6. OpenAI/AI 组（应同时包含美、日、新等中文落地）
	aiSec := content[aiIdx:]
	for _, expected := range []string{"沪日专线 01", "东京 02", "深美专线 01", "硅谷 02", "广新专线 01", "狮城 02"} {
		if !strings.Contains(aiSec, expected) {
			t.Errorf("OpenAI/AI 组应包含中文落地节点 %s:\n%s", expected, aiSec)
		}
	}
}

func TestSelfBuiltGroupSelector(t *testing.T) {
	proxies := []clashProxy{
		{Name: "香港机场 01", Type: "vless", IsAlive: true, IsBuiltin: false},
		{Name: "日本机场 02", Type: "trojan", IsAlive: true, IsBuiltin: false},
		{Name: "US-racknerd [VLESS-REALITY]", Type: "vless", IsAlive: true, IsBuiltin: true},
		{Name: "JP-sakura [HYSTERIA2]", Type: "hysteria2", IsAlive: true, IsBuiltin: true},
	}

	// 1. 显式设置 OnlySelfBuilt
	sel1, err := compileSelector(model.ProxyGroupDef{Name: "任意自定义名称", OnlySelfBuilt: true})
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	var matched1 []string
	for _, p := range proxies {
		if sel1.matches(p) {
			matched1 = append(matched1, p.Name)
		}
	}
	if len(matched1) != 2 || matched1[0] != "US-racknerd [VLESS-REALITY]" || matched1[1] != "JP-sakura [HYSTERIA2]" {
		t.Errorf("OnlySelfBuilt 应只匹配自建节点，实际匹配: %v", matched1)
	}

	// 2. 组名命名为「自建节点」或「自建专属组」自动识别
	for _, groupName := range []string{"自建节点", "自建专属组", "🏠 自建节点", "自建"} {
		sel2, err := compileSelector(model.ProxyGroupDef{Name: groupName})
		if err != nil {
			t.Fatalf("compile failed for %s: %v", groupName, err)
		}
		var matched2 []string
		for _, p := range proxies {
			if sel2.matches(p) {
				matched2 = append(matched2, p.Name)
			}
		}
		if len(matched2) != 2 || matched2[0] != "US-racknerd [VLESS-REALITY]" || matched2[1] != "JP-sakura [HYSTERIA2]" {
			t.Errorf("组名 %s 应自动匹配所有自建节点，实际匹配: %v", groupName, matched2)
		}
	}
}

// TestRenderHysteria2SNIField 防止 hysteria2 的 SNI 被写成 servername。
// Mihomo 的 hysteria2 只解析 sni 字段；写错会让客户端以空 SNI 握手，
// 在要求 SNI 匹配的部署上表现为整类节点连不上且无报错。
func TestRenderHysteria2SNIField(t *testing.T) {
	nodes := []model.ProxyNode{
		{
			Name: "US-HY2", Protocol: "hysteria2", Host: "hy.example.com", Port: 8443,
			Params: map[string]string{"password": "pw", "sni": "hy.example.com", "insecure": "1"},
		},
		{
			Name: "US-REALITY", Protocol: "vless", Host: "vless.example.com", Port: 443,
			Params: map[string]string{
				"uuid": "a8098c1a-f86e-11da-bd1a-00112444be1e", "security": "reality",
				"pbk": "pubkey123", "sid": "ab12", "sni": "cdn.example.com", "flow": "xtls-rprx-vision",
			},
		},
	}
	out, err := renderClash(nodes, true, defaultRenderProfile())
	if err != nil {
		t.Fatalf("renderClash 失败: %v", err)
	}

	hyBlock := proxyBlock(t, out.Content, "US-HY2")
	if !strings.Contains(hyBlock, "sni: hy.example.com") {
		t.Errorf("hysteria2 必须输出 sni 字段:\n%s", hyBlock)
	}
	if strings.Contains(hyBlock, "servername:") {
		t.Errorf("hysteria2 严禁输出 servername 字段:\n%s", hyBlock)
	}

	vlessBlock := proxyBlock(t, out.Content, "US-REALITY")
	if !strings.Contains(vlessBlock, "servername: cdn.example.com") {
		t.Errorf("VLESS-REALITY 应继续输出 servername:\n%s", vlessBlock)
	}
	if strings.Contains(vlessBlock, "sni:") {
		t.Errorf("VLESS-REALITY 不应输出 sni 字段:\n%s", vlessBlock)
	}
}

func proxyBlock(t *testing.T, content, name string) string {
	t.Helper()
	marker := "- name: " + name + "\n"
	start := strings.Index(content, marker)
	if start < 0 {
		t.Fatalf("输出中找不到节点 %q:\n%s", name, content)
	}
	rest := content[start+len(marker):]
	if end := strings.Index(rest, "\n  - name: "); end >= 0 {
		return rest[:end]
	}
	if end := strings.Index(rest, "\nproxy-groups:"); end >= 0 {
		return rest[:end]
	}
	return rest
}

func TestIncludeFrontingSelectorAndPatrolSkip(t *testing.T) {
	// 1. 解析阶段：带 dialer-proxy / detour 的节点自动打标 RequiresFronting = true
	clashYAML := `proxies:
  - name: "直连机场"
    type: vless
    server: 1.1.1.1
    port: 443
    uuid: "11111111-1111-1111-1111-111111111111"
  - name: "家宽落地"
    type: socks5
    server: 127.0.0.1
    port: 1080
    dialer-proxy: "前置-机场"
`
	parsed, err := ParseClashYAML(clashYAML)
	if err != nil {
		t.Fatalf("Parse Clash failed: %v", err)
	}
	if len(parsed) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(parsed))
	}
	if parsed[0].RequiresFronting {
		t.Errorf("直连机场不应被标记 RequiresFronting")
	}
	if !parsed[1].RequiresFronting || parsed[1].DialerProxy != "前置节点" {
		t.Errorf("家宽落地应被标记 RequiresFronting=true 且 DialerProxy=前置节点, got %+v", parsed[1])
	}

	// 2. 巡检跳过：evaluateAndSaveNodes 与 IsNodeAlive
	mgr := &Manager{}
	if !mgr.IsNodeAlive(parsed[1]) {
		t.Errorf("RequiresFronting 节点应默认视为存活以便通过后续前置转发")
	}
	saved := mgr.evaluateAndSaveNodes(t.Context(), []model.ProxyNode{parsed[1]})
	if len(saved) != 0 {
		t.Errorf("RequiresFronting 节点应跳过巡检, got %d saved", len(saved))
	}

	// 3. 策略组筛选：默认不包含需前置节点，开启 IncludeFronting 后包含
	for i := range parsed {
		parsed[i].IsAlive = true
	}
	p := &model.SubProfile{
		Name: "包含需前置测试方案",
		Groups: []model.ProxyGroupDef{
			{
				Name:      "常规组",
				Type:      model.GroupTypeSelect,
				ScopeMode: "all",
			},
			{
				Name:            "前置落地组",
				Type:            model.GroupTypeSelect,
				ScopeMode:       "all",
				IncludeFronting: true,
			},
			{
				Name:     "前置节点",
				Type:     model.GroupTypeSelect,
				Includes: []string{"直连机场"},
			},
		},
		Rules: []string{"MATCH,常规组"},
	}
	rp, err := buildRenderProfile(p)
	if err != nil {
		t.Fatalf("buildRenderProfile failed: %v", err)
	}

	clashOut, err := renderClash(parsed, true, rp)
	if err != nil {
		t.Fatalf("renderClash failed: %v", err)
	}
	normalGroup := groupBlock(t, clashOut.Content, "常规组")
	if strings.Contains(normalGroup, "家宽落地") {
		t.Errorf("常规组未开启 IncludeFronting，不应包含家宽落地:\n%s", normalGroup)
	}
	if !strings.Contains(normalGroup, "直连机场") {
		t.Errorf("常规组应包含直连机场:\n%s", normalGroup)
	}

	frontingGroup := groupBlock(t, clashOut.Content, "前置落地组")
	if !strings.Contains(frontingGroup, "家宽落地") {
		t.Errorf("前置落地组开启 IncludeFronting 后必须包含家宽落地:\n%s", frontingGroup)
	}

	// 4. sing-box 渲染同样遵守 IncludeFronting
	sbOut, err := renderSingboxWithProfile(parsed, &rp)
	if err != nil {
		t.Fatalf("renderSingboxWithProfile failed: %v", err)
	}
	if !strings.Contains(sbOut.Content, `"家宽落地"`) {
		t.Errorf("sing-box 前置落地组应包含家宽落地:\n%s", sbOut.Content)
	}
}

func groupBlock(t *testing.T, content, name string) string {
	t.Helper()
	marker := "- name: " + name + "\n"
	idx := strings.Index(content, "proxy-groups:")
	if idx < 0 {
		t.Fatalf("missing proxy-groups")
	}
	sec := content[idx:]
	start := strings.Index(sec, marker)
	if start < 0 {
		t.Fatalf("group %q not found:\n%s", name, sec)
	}
	rest := sec[start+len(marker):]
	if end := strings.Index(rest, "\n  - name: "); end >= 0 {
		return rest[:end]
	}
	if end := strings.Index(rest, "\nrules:"); end >= 0 {
		return rest[:end]
	}
	return rest
}
