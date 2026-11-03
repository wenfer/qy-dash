package subscriber

import (
	"strings"
	"testing"

	"qy-dash/internal/model"
)

// ============================================================
// 渲染期调和测试
//
// 调和处理的是「保存时合法、渲染时却塌掉」的动态缺口。这类故障在单元测试
// 之外极难发现：Clash 拒绝加载整份配置时不报错，用户只看到节点全空。
//
// 两条不变式：
//   1. 被规则引用的组永不删除——空了就填 DIRECT 兜底
//   2. 剪枝迭代到不动点——删掉一个组会让引用它的组也可能变空
// ============================================================

func reconcileGroup(name string, members ...string) clashGroup {
	return clashGroup{Name: name, Type: "select", Proxies: members}
}

func warningsContain(warnings []string, substr string) bool {
	for _, w := range warnings {
		if strings.Contains(w, substr) {
			return true
		}
	}
	return false
}

func TestReconcileKeepsReferencedEmptyGroupWithFallback(t *testing.T) {
	groups := []clashGroup{reconcileGroup("主组")} // 没有任何成员
	rules := []string{"MATCH,主组"}

	got, warnings := reconcileGroups(groups, rules)

	if len(got) != 1 {
		t.Fatalf("被规则引用的组不得删除，实际剩 %d 个", len(got))
	}
	if len(got[0].Proxies) != 1 || got[0].Proxies[0] != clashFallbackPolicy {
		t.Errorf("空组应填入 %s 兜底，实际 %v", clashFallbackPolicy, got[0].Proxies)
	}
	if !warningsContain(warnings, "兜底") {
		t.Errorf("填兜底必须回显告警，否则用户不知道分流已失效，实际 %v", warnings)
	}
}

func TestReconcileEmptyRelayGroupDowngradesToSelect(t *testing.T) {
	groups := []clashGroup{{Name: "中继", Type: "relay", Proxies: []string{}}}
	rules := []string{"MATCH,中继"}
	got, warnings := reconcileGroups(groups, rules)
	if len(got) != 1 {
		t.Fatalf("组未保留")
	}
	if got[0].Type != "select" {
		t.Errorf("空的 relay 组填入 DIRECT 兜底时必须降级为 select，实际类型为 %s", got[0].Type)
	}
	if len(got[0].Proxies) != 1 || got[0].Proxies[0] != clashFallbackPolicy {
		t.Errorf("兜底成员应为 DIRECT，实际 %v", got[0].Proxies)
	}
	if !warningsContain(warnings, "降级为 select") {
		t.Errorf("告警应提及降级为 select，实际: %v", warnings)
	}
}

func TestReconcileDropsUnreferencedEmptyGroup(t *testing.T) {
	groups := []clashGroup{
		reconcileGroup("主组", "节点A"),
		reconcileGroup("没人用的空组"),
	}
	rules := []string{"MATCH,主组"}

	got, warnings := reconcileGroups(groups, rules)

	if len(got) != 1 || got[0].Name != "主组" {
		t.Fatalf("无人引用的空组应被移除，实际 %+v", got)
	}
	if !warningsContain(warnings, "已移除") {
		t.Errorf("移除组必须回显告警，实际 %v", warnings)
	}
}

// TestReconcilePrunesToFixedPoint 剪枝必须迭代到不动点。
//
// 一轮扫描只能发现第一层：删掉「空的底层组」之后，唯一引用它的中间组
// 才变成空组。只扫一轮会留下一个空的中间组，Clash 照样拒绝加载。
func TestReconcilePrunesToFixedPoint(t *testing.T) {
	groups := []clashGroup{
		reconcileGroup("主组", "中间组"),
		reconcileGroup("中间组", "底层组"),
		reconcileGroup("底层组"), // 空，且只被中间组引用
	}
	rules := []string{"MATCH,主组"}

	got, warnings := reconcileGroups(groups, rules)

	byName := map[string]clashGroup{}
	for _, g := range got {
		byName[g.Name] = g
	}
	if _, still := byName["底层组"]; still {
		t.Error("空的底层组应被移除")
	}
	if _, still := byName["中间组"]; still {
		t.Error("中间组失去唯一成员后也该被移除——这正是需要迭代到不动点的原因")
	}
	main, ok := byName["主组"]
	if !ok {
		t.Fatal("被规则引用的主组必须保留")
	}
	// 主组的唯一成员（中间组）也没了，于是它自己需要兜底
	if len(main.Proxies) != 1 || main.Proxies[0] != clashFallbackPolicy {
		t.Errorf("主组应被填入兜底，实际 %v", main.Proxies)
	}
	if len(warnings) == 0 {
		t.Error("连锁移除必须有告警")
	}
}

// TestReconcileKeepsNonEmptyIntermediateGroup 有成员的中间组不该被误删。
func TestReconcileKeepsNonEmptyIntermediateGroup(t *testing.T) {
	groups := []clashGroup{
		reconcileGroup("主组", "中间组"),
		reconcileGroup("中间组", "节点A"),
	}
	rules := []string{"MATCH,主组"}

	got, _ := reconcileGroups(groups, rules)
	if len(got) != 2 {
		t.Fatalf("两个组都该保留，实际 %+v", got)
	}
}

// TestReconcileRemovesEmptyGroupEvenIfReferencedByAnotherGroup 是一条安全性断言。
//
// 空组绝不能因为「被别的组引用」而保留下来并填入 DIRECT：一个名叫「日本」
// 却实际直连的组会让用户误以为自己走了日本节点。组为空就该从候选里消失，
// 引用方少一个成员即可——剪枝会同步摘掉悬空引用，所以删除是安全的。
func TestReconcileRemovesEmptyGroupEvenIfReferencedByAnotherGroup(t *testing.T) {
	groups := []clashGroup{
		reconcileGroup("主组", "香港组", "日本组", "节点A"),
		reconcileGroup("香港组", "节点A"),
		reconcileGroup("日本组"), // 今天一个日本节点都没有
	}
	rules := []string{"MATCH,主组"}

	got, warnings := reconcileGroups(groups, rules)

	byName := map[string]clashGroup{}
	for _, g := range got {
		byName[g.Name] = g
	}
	if _, still := byName["日本组"]; still {
		t.Error("空的日本组必须删除，不能填 DIRECT 冒充日本节点")
	}
	main, ok := byName["主组"]
	if !ok {
		t.Fatal("主组必须保留")
	}
	for _, m := range main.Proxies {
		if m == "日本组" {
			t.Errorf("主组仍引用已删除的日本组，配置会被 Clash 拒绝: %v", main.Proxies)
		}
	}
	// 主组还有别的成员，不该被兜底
	if strings.Join(main.Proxies, "|") != "香港组|节点A" {
		t.Errorf("主组成员应只摘掉空组，实际 %v", main.Proxies)
	}
	if !warningsContain(warnings, "日本组") {
		t.Errorf("删除组必须告警并指明是哪个组，实际 %v", warnings)
	}
}

// TestReconcileAllGroupsPrunedRetainsFirstWithFallback 当所有策略组均未匹配到节点且无规则引用时，
// 必须保底保留首个组并注入 DIRECT，防止整份配置退化为无任何策略组的非法配置。
func TestReconcileAllGroupsPrunedRetainsFirstWithFallback(t *testing.T) {
	groups := []clashGroup{
		reconcileGroup("日本组"), // 没有任何节点匹配
	}
	rules := []string{} // 无规则引用

	got, warnings := reconcileGroups(groups, rules)
	if len(got) != 1 {
		t.Fatalf("应保留 1 个策略组兜底，实际得到 %d 个", len(got))
	}
	if got[0].Name != "日本组" {
		t.Errorf("保留的组应为首个策略组，实际为 %q", got[0].Name)
	}
	if len(got[0].Proxies) != 1 || got[0].Proxies[0] != clashFallbackPolicy {
		t.Errorf("保留的组应填入 DIRECT 兜底，实际为 %v", got[0].Proxies)
	}
	if !warningsContain(warnings, "所有策略组均未匹配到节点") {
		t.Errorf("缺少防退化告警: %v", warnings)
	}
}

func TestReconcileNoWarningsWhenHealthy(t *testing.T) {
	groups := []clashGroup{
		reconcileGroup("主组", "自动", "节点A"),
		reconcileGroup("自动", "节点A"),
	}
	_, warnings := reconcileGroups(groups, []string{"MATCH,主组"})
	if len(warnings) != 0 {
		t.Errorf("健康配置不该有告警，实际 %v", warnings)
	}
}

func TestRetargetOrphanRules(t *testing.T) {
	groups := []clashGroup{reconcileGroup("存活组", "节点A")}

	t.Run("目标存在则原样保留", func(t *testing.T) {
		rules, warnings := retargetOrphanRules([]string{"MATCH,存活组"}, groups, "存活组")
		if len(rules) != 1 || rules[0] != "MATCH,存活组" {
			t.Errorf("不该改动，实际 %v", rules)
		}
		if len(warnings) != 0 {
			t.Errorf("不该有告警，实际 %v", warnings)
		}
	})

	t.Run("内置策略目标原样保留", func(t *testing.T) {
		in := []string{"GEOIP,CN,DIRECT", "DOMAIN-SUFFIX,ads.com,REJECT"}
		rules, warnings := retargetOrphanRules(in, groups, "存活组")
		if strings.Join(rules, "|") != strings.Join(in, "|") {
			t.Errorf("内置策略不该被改指，实际 %v", rules)
		}
		if len(warnings) != 0 {
			t.Errorf("不该有告警，实际 %v", warnings)
		}
	})

	t.Run("目标消失则改指并告警", func(t *testing.T) {
		rules, warnings := retargetOrphanRules(
			[]string{"DOMAIN-SUFFIX,google.com,已删除的组"}, groups, "存活组")
		if len(rules) != 1 {
			t.Fatalf("规则不该被丢弃，实际 %v", rules)
		}
		// payload 必须原样保留，只换目标段
		if rules[0] != "DOMAIN-SUFFIX,google.com,存活组" {
			t.Errorf("改指结果不对，实际 %q", rules[0])
		}
		if !warningsContain(warnings, "改指") {
			t.Errorf("改指必须告警——它改变了用户的分流意图，实际 %v", warnings)
		}
	})

	t.Run("改指时完整保留规则末尾修饰符", func(t *testing.T) {
		rules, _ := retargetOrphanRules(
			[]string{"IP-CIDR,10.0.0.0/8,已删除的组,no-resolve"}, groups, "存活组")
		if len(rules) != 1 || rules[0] != "IP-CIDR,10.0.0.0/8,存活组,no-resolve" {
			t.Errorf("修饰符被丢弃或改指错误: %v", rules)
		}
	})

	t.Run("无兜底可用时丢弃规则并告警", func(t *testing.T) {
		rules, warnings := retargetOrphanRules([]string{"MATCH,已删除的组"}, nil, "")
		if len(rules) != 0 {
			t.Errorf("无处改指时应丢弃，实际 %v", rules)
		}
		if len(warnings) == 0 {
			t.Error("丢弃规则必须告警")
		}
	})

	t.Run("解析不出目标的规则被丢弃", func(t *testing.T) {
		rules, warnings := retargetOrphanRules([]string{"MATCH"}, groups, "存活组")
		if len(rules) != 0 {
			t.Errorf("畸形规则应被丢弃，实际 %v", rules)
		}
		if len(warnings) == 0 {
			t.Error("丢弃畸形规则必须告警")
		}
	})
}

// TestFormatSkipEmptiesGroupButConfigStaysValid 是本阶段最重要的场景。
//
// 同一份方案、同一批节点，渲染成 clash_meta 正常，渲染成标准 clash 时
// hysteria2 被跳过 → 「Hysteria 专用」组变空 → 若不调和，Clash 拒绝加载
// 整份配置。用户的症状是「换了个客户端就全空了」，而方案本身毫无问题。
func TestFormatSkipEmptiesGroupButConfigStaysValid(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "香港 01", Host: "hk01.example.com", Port: 443,
			Params: map[string]string{"uuid": "11111111-2222-3333-4444-555555555555"}},
		{Protocol: "hysteria2", Name: "韩国 Hy2", Host: "kr.example.com", Port: 443,
			Params: map[string]string{"password": "pw"}},
	}
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "总出口", Type: "select", Members: []string{"Hysteria 专用"}, Selector: allNodesSelector()},
			{Name: "Hysteria 专用", Type: "select", Selector: &NodeSelector{
				Protocols: map[string]struct{}{"hysteria2": {}},
			}},
		},
		Rules: []string{"MATCH,总出口"},
	}

	// Meta 内核支持 hysteria2：专用组有成员
	metaOut, err := RenderWithProfile(nodes, model.OutputFormatClashMeta, profile)
	if err != nil {
		t.Fatalf("clash_meta 渲染失败: %v", err)
	}
	if !strings.Contains(metaOut.Content, "韩国 Hy2") {
		t.Errorf("Meta 下 hysteria2 节点应存在:\n%s", metaOut.Content)
	}
	if len(metaOut.Warnings) != 0 {
		t.Errorf("Meta 下无需调和，不该有告警: %v", metaOut.Warnings)
	}

	// 标准 Clash 跳过 hysteria2：专用组变空，但整份配置必须仍然可加载
	plainOut, err := RenderWithProfile(nodes, model.OutputFormatClash, profile)
	if err != nil {
		t.Fatalf("标准 clash 渲染失败（调和没兜住）: %v", err)
	}
	if plainOut.Skipped != 1 {
		t.Errorf("应跳过 1 个 hysteria2 节点，实际 %d", plainOut.Skipped)
	}
	if err := assertParseableYAML(plainOut.Content); err != nil {
		t.Errorf("标准 clash 产出结构非法: %v", err)
	}
	// 空的专用组被删除而非填 DIRECT：一个名叫「Hysteria 专用」却实际直连的
	// 组会让用户误以为在走 hysteria 节点
	if strings.Contains(plainOut.Content, "Hysteria 专用") {
		t.Errorf("空的专用组应被删除，而不是留下来冒充可用:\n%s", plainOut.Content)
	}
	// 总出口失去这个成员后仍有节点，不该被兜底，更不该整组消失
	if !strings.Contains(plainOut.Content, "name: 总出口") {
		t.Errorf("总出口仍有节点，必须保留:\n%s", plainOut.Content)
	}
	if !strings.Contains(plainOut.Content, "香港 01") {
		t.Errorf("存活节点应仍在总出口里:\n%s", plainOut.Content)
	}
	if len(plainOut.Warnings) == 0 {
		t.Error("调和改动了配置效果，必须回显告警")
	}
}
