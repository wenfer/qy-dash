package subscriber

import (
	"strings"
	"testing"

	"qy-dash/internal/model"
)

// buildSourcedNodes 构造带来源标注的节点，用于验证按来源自动分组。
func buildSourcedNodes() []model.ProxyNode {
	return []model.ProxyNode{
		{Protocol: "vless", Name: "源A-香港", Host: "a1.example.com", Port: 443,
			SourceID: "src-a", SourceName: "机场 A", SourceOrder: 1,
			Params: map[string]string{"uuid": "11111111-1111-1111-1111-111111111111", "security": "tls", "sni": "a1.example.com"}},
		{Protocol: "vless", Name: "源A-日本", Host: "a2.example.com", Port: 443,
			SourceID: "src-a", SourceName: "机场 A", SourceOrder: 1,
			Params: map[string]string{"uuid": "22222222-2222-2222-2222-222222222222", "security": "tls", "sni": "a2.example.com"}},
		{Protocol: "trojan", Name: "源B-美国", Host: "b1.example.com", Port: 443,
			SourceID: "src-b", SourceName: "机场 B", SourceOrder: 2,
			Params: map[string]string{"password": "pw-b", "sni": "b1.example.com"}},
		{Protocol: "vless", Name: "自建-香港", Host: "self.example.com", Port: 443,
			SourceID: builtinSourceID, SourceName: "本系统自建节点", SourceOrder: 3, IsBuiltin: true,
			Params: map[string]string{"uuid": "33333333-3333-3333-3333-333333333333", "security": "tls", "sni": "self.example.com"}},
	}
}

// TestInjectSourceGroups 验证核心注入逻辑：每个来源各成一组、自建独立组、
// 并按订阅源顺序挂到主组下；主组全选时转为纯组合组。
func TestInjectSourceGroups(t *testing.T) {
	nodes := buildSourcedNodes()
	profile := defaultRenderProfile()
	rendered := clashSourceIDs(mustClashProxies(t, nodes))

	got := injectSourceGroups(profile, nodes, rendered)

	if len(got.Groups) != len(profile.Groups)+3 {
		t.Fatalf("应有 默认2组 + 3来源组 = 5 组，实际 %d：%+v", len(got.Groups), got.Groups)
	}
	// 主组（🚀 节点选择）的 Members 应包含三个来源组，且全选 selector 被清空。
	main := got.Groups[0]
	if main.Name != clashGroupMain {
		t.Fatalf("主组应保持在首位且名为 %q，实际 %q", clashGroupMain, main.Name)
	}
	if main.Selector != nil {
		t.Errorf("全选主组应转为纯组合组（Selector=nil），实际 %+v", main.Selector)
	}
	wantMembers := []string{clashGroupAuto, "机场 A", "机场 B", builtinGroupName}
	if len(main.Members) != len(wantMembers) {
		t.Fatalf("主组 Members 数量应为 %d，实际 %d: %v", len(wantMembers), len(main.Members), main.Members)
	}
	for i, want := range wantMembers {
		if main.Members[i] != want {
			t.Errorf("主组 Members[%d] 应为 %q，实际 %q", i, want, main.Members[i])
		}
	}

	// 三个来源组的 Selector 只认各自的 SourceID。
	wantSourceGroups := []struct {
		name string
		sid  string
	}{
		{"机场 A", "src-a"},
		{"机场 B", "src-b"},
		{builtinGroupName, builtinSourceID},
	}
	for i, w := range wantSourceGroups {
		g := got.Groups[len(profile.Groups)+i]
		if g.Name != w.name {
			t.Errorf("来源组 %d 名称应为 %q，实际 %q", i, w.name, g.Name)
		}
		if g.Type != "select" {
			t.Errorf("来源组 %q 应为 select，实际 %q", w.name, g.Type)
		}
		if g.Selector == nil {
			t.Fatalf("来源组 %q 不应有 nil Selector", w.name)
		}
		if _, ok := g.Selector.SourceIDs[w.sid]; !ok {
			t.Errorf("来源组 %q 的 Selector 应包含 SourceID %q，实际 %v", w.name, w.sid, g.Selector.SourceIDs)
		}
	}
}

// TestInjectSourceGroupsNoSource 验证无来源标注的节点不触发注入（保护 golden 基线）。
func TestInjectSourceGroupsNoSource(t *testing.T) {
	nodes := goldenNodes()
	profile := defaultRenderProfile()
	rendered := clashSourceIDs(mustClashProxies(t, nodes))

	got := injectSourceGroups(profile, nodes, rendered)
	if len(got.Groups) != len(profile.Groups) {
		t.Fatalf("无来源标注时不应注入来源组，实际组数 %d", len(got.Groups))
	}
	if got.Groups[0].Selector == nil {
		t.Error("无来源标注时主组全选选择器应保持不变")
	}
}

// TestInjectSourceGroupsSingleSource 验证只有一个来源时仍成组，主组不再重复列节点。
func TestInjectSourceGroupsSingleSource(t *testing.T) {
	nodes := buildSourcedNodes()[:2] // 只有 src-a
	profile := defaultRenderProfile()
	rendered := clashSourceIDs(mustClashProxies(t, nodes))

	got := injectSourceGroups(profile, nodes, rendered)
	if len(got.Groups) != len(profile.Groups)+1 {
		t.Fatalf("单来源应注入 1 组，实际 %d", len(got.Groups))
	}
	if got.Groups[0].Selector != nil {
		t.Error("单来源全选主组也应转为纯组合组")
	}
	if len(got.Groups[0].Members) != 2 || got.Groups[0].Members[1] != "机场 A" {
		t.Errorf("主组应含 auto + 机场 A，实际 %v", got.Groups[0].Members)
	}
}

// TestInjectSourceGroupsEmptySource 验证某来源的节点全被格式过滤时不生成空组。
func TestInjectSourceGroupsEmptySource(t *testing.T) {
	// 源 src-b 的节点是 trojan，这里用只含 src-a 的 rendered 集合模拟它被过滤。
	nodes := buildSourcedNodes()
	profile := defaultRenderProfile()
	rendered := map[string]struct{}{"src-a": {}}

	got := injectSourceGroups(profile, nodes, rendered)
	if len(got.Groups) != len(profile.Groups)+1 {
		t.Fatalf("只应为实际存在的 src-a 生成 1 组，实际 %d", len(got.Groups))
	}
	for _, g := range got.Groups[len(profile.Groups):] {
		if g.Name == "机场 B" || g.Name == builtinGroupName {
			t.Errorf("不应为无渲染节点的来源生成组：%s", g.Name)
		}
	}
}

// TestInjectSourceGroupsUnsourcedKeepsSelector 验证存在无来源节点时不清空主组全选选择器。
func TestInjectSourceGroupsUnsourcedKeepsSelector(t *testing.T) {
	nodes := buildSourcedNodes()[:3] // 两个 src-a + 一个 src-b，都有来源
	profile := defaultRenderProfile()
	rendered := clashSourceIDs(mustClashProxies(t, nodes))
	rendered[""] = struct{}{} // 模拟存在一个无来源节点

	got := injectSourceGroups(profile, nodes, rendered)
	if got.Groups[0].Selector == nil {
		t.Error("存在无来源节点时主组必须保留全选选择器，否则该节点不可达")
	}
}

// mustClashProxies 把节点转成 Clash 代理项，失败即终止测试。
func mustClashProxies(t *testing.T, nodes []model.ProxyNode) []clashProxy {
	t.Helper()
	var proxies []clashProxy
	for _, n := range nodes {
		p, ok := nodeToClashProxy(n)
		if !ok {
			t.Fatalf("节点 %q 无法转为 Clash 代理项", n.Name)
		}
		proxies = append(proxies, p)
	}
	return proxies
}

// TestRenderClashWithSourceGroups 端到端验证 Clash 输出含来源组且主组引用它们。
func TestRenderClashWithSourceGroups(t *testing.T) {
	out, err := RenderWithProfile(buildSourcedNodes(), model.OutputFormatClashMeta, nil)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	for _, name := range []string{clashGroupMain, "机场 A", "机场 B", builtinGroupName} {
		if !strings.Contains(out.Content, "- name: "+name) {
			t.Errorf("Clash 输出缺少策略组 %q:\n%s", name, out.Content)
		}
	}
}

// TestRenderSingboxWithSourceGroups 端到端验证 Sing-box 输出含来源组，
// 且来源组是 selector、成员指向本源节点 tag。
func TestRenderSingboxWithSourceGroups(t *testing.T) {
	out, err := RenderWithProfile(buildSourcedNodes(), model.OutputFormatSingbox, nil)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if !strings.Contains(out.Content, `"tag": "机场 A"`) {
		t.Errorf("Sing-box 输出缺少来源组「机场 A」:\n%s", out.Content)
	}
	if !strings.Contains(out.Content, `"tag": "自建节点"`) {
		t.Errorf("Sing-box 输出缺少自建组:\n%s", out.Content)
	}
	if !strings.Contains(out.Content, `"type": "selector"`) {
		t.Errorf("来源组应为 selector 类型:\n%s", out.Content)
	}
}
