package subscriber

import (
	"encoding/json"
	"strings"
	"testing"

	"qy-dash/internal/model"
)

// ============================================================
// sing-box 对等渲染测试
//
// 核心验收项是「输出可被 sing-box 加载」。sing-box 拒绝加载的两种典型原因：
//   1. outbounds 里出现重复 tag，或引用不存在的 tag
//   2. route 规则指向不存在的 outbound / rule_set
// 所以除了逐字段断言，还必须有 TestSingboxOutputReferencesResolvable
// 这类「把自己输出的 JSON 解析回来做引用完整性检查」的用例——它模拟的
// 正是客户端加载时做的事。
// ============================================================

func singboxTestNodes() []model.ProxyNode {
	return []model.ProxyNode{
		{Protocol: "vless", Name: "🇭🇰 香港 01", Host: "hk01.example.com", Port: 443,
			Params: map[string]string{"uuid": "uuid-hk-01", "security": "reality", "pbk": "pubkey", "sid": "ab12", "sni": "itunes.apple.com"}},
		{Protocol: "vless", Name: "🇭🇰 香港 02", Host: "hk02.example.com", Port: 443,
			Params: map[string]string{"uuid": "uuid-hk-02", "security": "reality", "pbk": "pubkey", "sid": "cd34", "sni": "itunes.apple.com"}},
		{Protocol: "vmess", Name: "🇯🇵 日本 03", Host: "jp03.example.com", Port: 443,
			Params: map[string]string{"uuid": "uuid-jp-03"}},
		{Protocol: "trojan", Name: "🇺🇸 美国 04", Host: "us04.example.com", Port: 443,
			Params: map[string]string{"password": "pw-us"}},
	}
}

// singboxOutput 把渲染结果按 sing-box 的结构解析回来。
type singboxOutput struct {
	Outbounds []struct {
		Type      string   `json:"type"`
		Tag       string   `json:"tag"`
		Outbounds []string `json:"outbounds"`
		URL       string   `json:"url"`
		Interval  string   `json:"interval"`
	} `json:"outbounds"`
	Route struct {
		RuleSet []struct {
			Tag string `json:"tag"`
		} `json:"rule_set"`
		Rules []map[string]any `json:"rules"`
		Final string           `json:"final"`
	} `json:"route"`
}

func renderSingboxForTest(t *testing.T, profile *RenderProfile) (*RenderedOutput, singboxOutput) {
	t.Helper()
	out, err := renderSingboxWithProfile(singboxTestNodes(), profile)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if out.Content == "" {
		t.Fatalf("输出为空（节点应全部可转换）")
	}
	var parsed singboxOutput
	if err := json.Unmarshal([]byte(out.Content), &parsed); err != nil {
		t.Fatalf("输出不是合法 JSON（sing-box 会拒绝加载）: %v", err)
	}
	return out, parsed
}

// TestSingboxDefaultMatchesGolden 默认方案输出与 golden 逐字节一致。
// （golden_test 已覆盖，这里从结构角度再确认一次：无 rules、无 rule_set、
// 没有多余的兜底 outbound。）
func TestSingboxDefaultShape(t *testing.T) {
	out, parsed := renderSingboxForTest(t, nil)

	// 4 个节点 + 2 个组，没有 direct/reject 兜底
	if len(parsed.Outbounds) != 6 {
		t.Fatalf("默认应有 4 节点 + 2 组，实际 %d 个 outbound", len(parsed.Outbounds))
	}
	if len(parsed.Route.Rules) != 0 || len(parsed.Route.RuleSet) != 0 {
		t.Fatalf("默认不应有 rules/rule_set，实际 rules=%d rule_set=%d",
			len(parsed.Route.Rules), len(parsed.Route.RuleSet))
	}
	if parsed.Route.Final != sbGroupProxy {
		t.Fatalf("默认 final 应为 %q，实际 %q", sbGroupProxy, parsed.Route.Final)
	}
	for _, ob := range parsed.Outbounds {
		if ob.Type == "direct" || ob.Type == "block" {
			t.Fatalf("默认输出不应包含无人引用的兜底 outbound: %+v", ob)
		}
	}
	_ = out
}

func TestSingboxCustomGroups(t *testing.T) {
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "🚀 主组", Type: "select", Members: []string{"♻️ 香港", "♻️ 日本"}},
			{Name: "♻️ 香港", Type: "url-test", Selector: regionSelector("HK"), Interval: 300},
			{Name: "♻️ 日本", Type: "url-test", Selector: regionSelector("JP"), Interval: 300},
		},
		Rules: []string{"MATCH,🚀 主组"},
	}
	_, parsed := renderSingboxForTest(t, profile)

	byTag := map[string][]string{}
	types := map[string]string{}
	for _, ob := range parsed.Outbounds {
		byTag[ob.Tag] = ob.Outbounds
		types[ob.Tag] = ob.Type
	}

	// 类型名必须规范化为 sing-box 的取值
	if types["🚀 主组"] != "selector" {
		t.Errorf("select 应翻译为 selector，实际 %q", types["🚀 主组"])
	}
	if types["♻️ 香港"] != "urltest" {
		t.Errorf("url-test 应翻译为 urltest，实际 %q", types["♻️ 香港"])
	}
	// 主组成员是两个子组
	if len(byTag["🚀 主组"]) != 2 || byTag["🚀 主组"][0] != "♻️ 香港" {
		t.Errorf("主组成员错误: %v", byTag["🚀 主组"])
	}
	// 地区组按 regionCode 选人
	if len(byTag["♻️ 香港"]) != 2 {
		t.Errorf("香港组应有 2 个节点，实际 %v", byTag["♻️ 香港"])
	}
	if len(byTag["♻️ 日本"]) != 1 {
		t.Errorf("日本组应有 1 个节点，实际 %v", byTag["♻️ 日本"])
	}
}

// regionSelector 构造只选指定地区的筛选器（测试辅助）。
func regionSelector(codes ...string) *NodeSelector {
	regions := make(map[string]struct{}, len(codes))
	for _, c := range codes {
		regions[c] = struct{}{}
	}
	return &NodeSelector{Regions: regions}
}

func TestSingboxFallbackDowngraded(t *testing.T) {
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "主组", Type: "select", Members: []string{"备用组"}},
			{Name: "备用组", Type: "fallback", Selector: allNodesSelector(), Interval: 300},
		},
		Rules: []string{"MATCH,主组"},
	}
	out, parsed := renderSingboxForTest(t, profile)

	// 降级为 urltest 且必须告警——降级改变了故障转移语义
	found := false
	for _, ob := range parsed.Outbounds {
		if ob.Tag == "备用组" {
			if ob.Type != "urltest" {
				t.Errorf("fallback 应降级为 urltest，实际 %q", ob.Type)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("备用组不存在")
	}
	warned := false
	for _, w := range out.Warnings {
		if strings.Contains(w, "fallback") && strings.Contains(w, "降级") {
			warned = true
		}
	}
	if !warned {
		t.Errorf("降级必须告警，实际 warnings=%v", out.Warnings)
	}
}

func TestSingboxRuleTranslation(t *testing.T) {
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "🚀 代理", Type: "select", Selector: allNodesSelector()},
		},
		Rules: []string{
			"DOMAIN-SUFFIX,google.com,🚀 代理",
			"DOMAIN,exact.com,🚀 代理",
			"DOMAIN-KEYWORD,ads,🚀 代理",
			"IP-CIDR,10.0.0.0/8,🚀 代理",
			"GEOIP,CN,DIRECT", // sing-box 1.12 移除了该字段，应被跳过
			"DST-PORT,443,🚀 代理",
			"MATCH,🚀 代理",
		},
	}
	out, parsed := renderSingboxForTest(t, profile)

	if len(parsed.Route.Rules) != 5 {
		t.Fatalf("应有 5 条路由规则（GEOIP 被跳过、MATCH 转 final），实际 %d", len(parsed.Route.Rules))
	}
	// GEOIP 被跳过必须告警——它是最常用的国内分流规则，静默丢弃会让
	// 用户的分流效果悄悄缺一块
	geoWarned := false
	for _, w := range out.Warnings {
		if strings.Contains(w, "GEOIP") && strings.Contains(w, "RULE-SET") {
			geoWarned = true
		}
	}
	if !geoWarned {
		t.Errorf("GEOIP 跳过应告警并指路 RULE-SET，实际 %v", out.Warnings)
	}
	// 逐条核对字段映射
	first := parsed.Route.Rules[0]
	if _, ok := first["domain_suffix"]; !ok {
		t.Errorf("DOMAIN-SUFFIX 应映射为 domain_suffix: %v", first)
	}
	if first["outbound"] != "🚀 代理" {
		t.Errorf("规则目标错误: %v", first)
	}
	if parsed.Route.Final != "🚀 代理" {
		t.Errorf("MATCH 应转为 final: %q", parsed.Route.Final)
	}
}

func TestSingboxUnsupportedRuleTypesSkipped(t *testing.T) {
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "🚀 代理", Type: "select", Selector: allNodesSelector()},
		},
		Rules: []string{
			"IP-ASN,13335,🚀 代理",      // sing-box 无对应类型
			"IP-SUFFIX,8.8.8.8,🚀 代理", // sing-box 无对应类型
			"DOMAIN-SUFFIX,ok.com,🚀 代理",
			"MATCH,🚀 代理",
		},
	}
	out, parsed := renderSingboxForTest(t, profile)

	if len(parsed.Route.Rules) != 1 {
		t.Fatalf("不支持的类型应被跳过，剩 1 条，实际 %d: %v", len(parsed.Route.Rules), parsed.Route.Rules)
	}
	// 跳过必须告警
	if len(out.Warnings) < 2 {
		t.Errorf("两条不支持的规则都应告警，实际 %v", out.Warnings)
	}
}

func TestSingboxRuleSets(t *testing.T) {
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "🚀 代理", Type: "select", Selector: allNodesSelector()},
			{Name: "🛑 广告", Type: "select", Members: []string{"REJECT"}},
		},
		Rules: []string{
			"RULE-SET,adblock,🛑 广告",
			"RULE-SET,unused-set,🚀 代理", // 引用存在但下面不声明它 → 悬空，应被忽略
			"MATCH,🚀 代理",
		},
		Providers: []RuleProviderSpec{
			{Name: "adblock", Type: "http", Behavior: "domain", Format: "yaml",
				URL: "https://example.com/adblock.yaml", Interval: 86400, Lazy: true},
		},
	}
	out, parsed := renderSingboxForTest(t, profile)

	// 只有被声明且被引用的规则集才发射
	if len(parsed.Route.RuleSet) != 1 {
		t.Fatalf("应只发射 1 个规则集，实际 %d: %+v", len(parsed.Route.RuleSet), parsed.Route.RuleSet)
	}
	if parsed.Route.RuleSet[0].Tag != "adblock" {
		t.Errorf("规则集 tag 错误: %v", parsed.Route.RuleSet[0])
	}
	// 引用未声明规则集的规则必须被忽略并告警
	for _, w := range out.Warnings {
		if !strings.Contains(w, "unused-set") {
			continue
		}
		return
	}
	t.Errorf("引用未声明规则集的规则应告警，实际 %v", out.Warnings)
}

func TestSingboxNoMatchFallback(t *testing.T) {
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "🚀 代理", Type: "select", Selector: allNodesSelector()},
		},
		Rules: []string{"DOMAIN-SUFFIX,google.com,🚀 代理"}, // 没有 MATCH
	}
	out, parsed := renderSingboxForTest(t, profile)

	// 没有 MATCH 时必须补 final，且告警说明未命中流量的去向
	if parsed.Route.Final != "🚀 代理" {
		t.Errorf("无 MATCH 时 final 应指向第一个组，实际 %q", parsed.Route.Final)
	}
	warned := false
	for _, w := range out.Warnings {
		if strings.Contains(w, "MATCH") {
			warned = true
		}
	}
	if !warned {
		t.Errorf("缺少 MATCH 必须告警，实际 %v", out.Warnings)
	}
}

func TestSingboxEmptyRegionGroupIsOmitted(t *testing.T) {
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "主组", Type: "select", Members: []string{"空洞组"}, Selector: allNodesSelector()},
			{Name: "空洞组", Type: "select", Selector: regionSelector("ZZ")},
		}, Rules: []string{"DOMAIN-SUFFIX,missing.example,空洞组", "MATCH,主组"},
	}
	out, parsed := renderSingboxForTest(t, profile)
	for _, ob := range parsed.Outbounds {
		if ob.Tag == "空洞组" {
			t.Fatal("empty region group must be omitted")
		}
		for _, member := range ob.Outbounds {
			if member == "空洞组" {
				t.Fatal("dangling region member")
			}
		}
	}
	if strings.Contains(out.Content, "missing.example") || !warningsContain(out.Warnings, "已省略") {
		t.Fatalf("empty region rule was not omitted: %s, %v", out.Content, out.Warnings)
	}
}

func warningsContain(warnings []string, substr string) bool {
	for _, w := range warnings {
		if strings.Contains(w, substr) {
			return true
		}
	}
	return false
}

func TestSingboxDuplicateNamesUniquified(t *testing.T) {
	// 两个同名节点：重名 tag 会让 sing-box 拒绝加载
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "相同名", Host: "a.example.com", Port: 443, Params: map[string]string{"uuid": "u1"}},
		{Protocol: "vless", Name: "相同名", Host: "b.example.com", Port: 443, Params: map[string]string{"uuid": "u2"}},
	}
	out, err := renderSingboxWithProfile(nodes, nil)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	var parsed singboxOutput
	if err := json.Unmarshal([]byte(out.Content), &parsed); err != nil {
		t.Fatalf("输出不是合法 JSON: %v", err)
	}
	seen := map[string]bool{}
	for _, ob := range parsed.Outbounds {
		if seen[ob.Tag] {
			t.Fatalf("出现重复 tag %q——sing-box 会拒绝加载", ob.Tag)
		}
		seen[ob.Tag] = true
	}
}

// TestSingboxOutputReferencesResolvable 引用完整性：模拟客户端加载时做的事。
//
// sing-box 拒绝加载的头号原因是引用不存在——组引用了不存在的节点 tag、
// 规则指向不存在的 outbound、rule_set 指向不存在的规则集。这个用例把渲染
// 输出解析回来，把每一处引用都对照一遍。字段级断言抓不到这类问题，
// 而它的后果是「导入成功但整个订阅不可用」。
func TestSingboxOutputReferencesResolvable(t *testing.T) {
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "🚀 主组", Type: "select", Members: []string{"♻️ 香港", "DIRECT"}},
			{Name: "♻️ 香港", Type: "url-test", Selector: regionSelector("HK"), Interval: 300},
			{Name: "🛑 拒绝", Type: "select", Members: []string{"REJECT"}},
		},
		Rules: []string{
			"RULE-SET,adblock,🛑 拒绝",
			"IP-CIDR,10.0.0.0/8,DIRECT",
			"DOMAIN-SUFFIX,google.com,🚀 主组",
			"MATCH,♻️ 香港",
		},
		Providers: []RuleProviderSpec{
			{Name: "adblock", Type: "http", Format: "yaml", URL: "https://example.com/a.yaml", Interval: 86400},
		},
	}
	_, parsed := renderSingboxForTest(t, profile)

	// 收集所有已声明的 tag
	declared := map[string]bool{}
	for _, ob := range parsed.Outbounds {
		if declared[ob.Tag] {
			t.Fatalf("重复 tag: %q", ob.Tag)
		}
		declared[ob.Tag] = true
	}

	// 组的成员引用
	for _, ob := range parsed.Outbounds {
		if ob.Type != "selector" && ob.Type != "urltest" {
			continue
		}
		for _, member := range ob.Outbounds {
			if !declared[member] {
				t.Errorf("组 %q 引用了不存在的 outbound %q", ob.Tag, member)
			}
		}
	}

	// 规则的 outbound 引用
	declaredSets := map[string]bool{}
	for _, rs := range parsed.Route.RuleSet {
		declaredSets[rs.Tag] = true
	}
	for i, r := range parsed.Route.Rules {
		if target, ok := r["outbound"].(string); ok && !declared[target] {
			t.Errorf("第 %d 条规则指向不存在的 outbound %q", i+1, target)
		}
		if sets, ok := r["rule_set"].([]any); ok {
			for _, s := range sets {
				name, _ := s.(string)
				if !declaredSets[name] {
					t.Errorf("第 %d 条规则引用了未声明的规则集 %q", i+1, name)
				}
			}
		}
	}

	// final 引用
	if !declared[parsed.Route.Final] {
		t.Errorf("final 指向不存在的 outbound %q", parsed.Route.Final)
	}
}

func TestFormatSingboxInterval(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{0, "5m"},
		{-1, "5m"},
		{30, "30s"},
		{60, "1m"},
		{300, "5m"},
		{90, "1m30s"},
		{86400, "1440m"},
	}
	for _, c := range cases {
		if got := formatSingboxInterval(c.in); got != c.want {
			t.Errorf("formatSingboxInterval(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestSingboxTUICNodeIncludedInSelectorAndUniquified 回归 P1.1：
// tuic 节点必须被纳入 selector 策略组，且重名时必须经过名称唯一化。
func TestSingboxTUICNodeIncludedInSelectorAndUniquified(t *testing.T) {
	nodes := []model.ProxyNode{
		{
			Protocol: "vless", Name: "HK01", Host: "vless.example.com", Port: 443,
			Params: map[string]string{"uuid": "u1"},
		},
		{
			Protocol: "tuic", Name: "HK01", Host: "tuic.example.com", Port: 8443,
			Params: map[string]string{"uuid": "u2", "password": "p2"},
		},
	}

	p := singboxDefaultProfile()
	out, err := renderSingboxWithProfile(nodes, &p)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}

	var parsed singboxOutput
	if err := json.Unmarshal([]byte(out.Content), &parsed); err != nil {
		t.Fatalf("解析失败: %v", err)
	}

	tags := make(map[string]int)
	for _, ob := range parsed.Outbounds {
		tags[ob.Tag]++
	}
	for tag, cnt := range tags {
		if cnt > 1 {
			t.Errorf("存在重名 tag %q (出现 %d 次)", tag, cnt)
		}
	}

	// 验证 tuic 节点改名为 HK01 2
	if tags["HK01 2"] != 1 {
		t.Errorf("tuic 节点未被唯一化命名为 HK01 2，实际 tags: %v", tags)
	}

	// 验证 selector (tag: proxy) 包含了 tuic 节点
	var proxyGroupMembers []string
	for _, ob := range parsed.Outbounds {
		if ob.Tag == "proxy" {
			proxyGroupMembers = ob.Outbounds
			break
		}
	}
	hasTUIC := false
	for _, m := range proxyGroupMembers {
		if m == "HK01 2" {
			hasTUIC = true
			break
		}
	}
	if !hasTUIC {
		t.Errorf("selector 策略组未包含 tuic 节点 HK01 2: %v", proxyGroupMembers)
	}
}

// TestSingboxMatchDirectDeclaresDirectOutbound 回归 P1.2：
// 当规则仅有 MATCH,DIRECT 时，route.final 为 DIRECT，outbounds 必须显式补全 direct outbound。
func TestSingboxMatchDirectDeclaresDirectOutbound(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "HK01", Host: "vless.example.com", Port: 443, Params: map[string]string{"uuid": "u1"}},
	}
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "主组", Type: "select", Selector: allNodesSelector()},
		},
		Rules: []string{"MATCH,DIRECT"},
	}

	out, err := renderSingboxWithProfile(nodes, profile)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}

	var parsed singboxOutput
	if err := json.Unmarshal([]byte(out.Content), &parsed); err != nil {
		t.Fatalf("解析失败: %v", err)
	}

	if parsed.Route.Final != "DIRECT" {
		t.Fatalf("final 目标应为 DIRECT，实际为 %q", parsed.Route.Final)
	}

	hasDirectOutbound := false
	for _, ob := range parsed.Outbounds {
		if ob.Tag == "DIRECT" && ob.Type == "direct" {
			hasDirectOutbound = true
			break
		}
	}
	if !hasDirectOutbound {
		t.Fatalf("outbounds 中缺少声明 direct outbound，客户端将拒绝加载整份配置")
	}
}

// TestSingboxIntegrityValidationRejectsHostileConfigs 回归 P1.3：
// 终检机制必须能拦截重复 tag、悬空引用和策略组成环。
func TestSingboxIntegrityValidationRejectsHostileConfigs(t *testing.T) {
	t.Run("拦截成环策略组", func(t *testing.T) {
		profile := &RenderProfile{
			Groups: []ProxyGroupSpec{
				{Name: "组A", Type: "select", Members: []string{"组B"}},
				{Name: "组B", Type: "select", Members: []string{"组A"}},
			},
			Rules: []string{"MATCH,组A"},
		}
		nodes := []model.ProxyNode{
			{Protocol: "vless", Name: "HK01", Host: "a.com", Port: 443, Params: map[string]string{"uuid": "u1"}},
		}
		_, err := renderSingboxWithProfile(nodes, profile)
		if err == nil || !strings.Contains(err.Error(), "成环") {
			t.Fatalf("应拦截成环策略组，实际 err: %v", err)
		}
	})

	t.Run("拦截悬空 final 目标", func(t *testing.T) {
		nodeObs := []sbOutbound{{Type: "vless", Tag: "HK01"}}
		groupObs := []sbOutbound{{Type: "selector", Tag: "主组", Outbounds: []string{"HK01"}}}
		route := sbRoute{Final: "不存在的组"}
		err := validateSingboxConfig(nodeObs, groupObs, route)
		if err == nil || !strings.Contains(err.Error(), "未在 outbounds 中声明") {
			t.Fatalf("应拦截悬空 final，实际 err: %v", err)
		}
	})

	t.Run("拦截自引用或悬空 detour", func(t *testing.T) {
		groupObs := []sbOutbound{{Type: "selector", Tag: "主组", Outbounds: []string{"HK01"}}}
		route := sbRoute{Final: "主组"}

		nodeSelf := []sbOutbound{{Type: "vless", Tag: "HK01", Detour: "HK01"}}
		if err := validateSingboxConfig(nodeSelf, groupObs, route); err == nil || !strings.Contains(err.Error(), "不能指向自身") {
			t.Fatalf("应拦截自引用 detour，实际 err: %v", err)
		}

		nodeDangling := []sbOutbound{{Type: "vless", Tag: "HK01", Detour: "前置-机场"}}
		if err := validateSingboxConfig(nodeDangling, groupObs, route); err == nil || !strings.Contains(err.Error(), "未在 outbounds 中声明") {
			t.Fatalf("应拦截悬空 detour，实际 err: %v", err)
		}
	})
}

// TestSingboxDeadRulesAfterMatchIgnored 回归 P1.4：
// translateClashRules 必须将 MATCH 之后的规则按死规则丢弃，保证与 Clash 行为一致。
func TestSingboxDeadRulesAfterMatchIgnored(t *testing.T) {
	rules := []string{
		"MATCH,主组",
		"DOMAIN-SUFFIX,x.com,别的组",
	}
	groupNames := map[string]struct{}{
		"主组":  {},
		"别的组": {},
	}
	routeRules, final, warnings := translateClashRules(rules, groupNames)
	if final != "主组" {
		t.Fatalf("final 应为首个 MATCH 目标主组，实际为 %q", final)
	}
	if len(routeRules) != 0 {
		t.Fatalf("MATCH 之后的规则在 Clash 中为死规则，不得加入 route.rules，实际包含 %d 条: %v", len(routeRules), routeRules)
	}
	foundWarning := false
	for _, w := range warnings {
		if strings.Contains(w, "不可达死规则") {
			foundWarning = true
			break
		}
	}
	if !foundWarning {
		t.Errorf("应包含死规则告警，实际告警: %v", warnings)
	}
}
