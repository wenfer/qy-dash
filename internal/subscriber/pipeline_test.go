package subscriber

import (
	"strings"
	"testing"

	"qy-dash/internal/model"
)

func testNodes() []model.ProxyNode {
	return []model.ProxyNode{
		{Protocol: "vless", Name: "🇭🇰 香港 01", Host: "hk01.example.com", Port: 443, SourceName: "机场A", SourceOrder: 0},
		{Protocol: "vmess", Name: "🇯🇵 日本 02", Host: "jp01.example.com", Port: 80, SourceName: "机场A", SourceOrder: 0},
		{Protocol: "trojan", Name: "🇺🇸 美国 03", Host: "us01.example.com", Port: 8443, SourceName: "机场B", SourceOrder: 1},
		{Protocol: "vless", Name: "香港 01 重复", Host: "hk01.example.com", Port: 443, SourceName: "机场B", SourceOrder: 1},
		{Protocol: "ss", Name: "🇸🇬 新加坡 05", Host: "sg01.example.com", Port: 8388, SourceName: "机场B", SourceOrder: 1},
		{Protocol: "hysteria2", Name: "官网 - 到期时间", Host: "expired.example.com", Port: 443, SourceName: "机场B", SourceOrder: 1},
	}
}

func TestFilterProtocolWhitelist(t *testing.T) {
	rule := &model.ConversionRule{Protocols: "vless,trojan", DedupBy: model.DedupByFullLink}
	out := ApplyRules(testNodes(), []*model.ConversionRule{rule}, "")
	// testNodes 含 2 个 vless + 1 个 trojan，其余（vmess/ss/hysteria2）应被淘汰
	if len(out) != 3 {
		t.Fatalf("协议白名单应保留 vless+trojan 共 3 个, got %d: %+v", len(out), out)
	}
	for _, n := range out {
		if n.Protocol != "vless" && n.Protocol != "trojan" {
			t.Fatalf("白名单外协议泄漏: %+v", n)
		}
	}

	// 测试 http 协议白名单
	httpNodes := append(testNodes(), model.ProxyNode{Protocol: "http", Name: "HTTP 节点", Host: "h.com", Port: 8080})
	httpRule := &model.ConversionRule{Protocols: "http", DedupBy: model.DedupByFullLink}
	httpOut := ApplyRules(httpNodes, []*model.ConversionRule{httpRule}, "")
	if len(httpOut) != 1 || httpOut[0].Protocol != "http" {
		t.Fatalf("HTTP 协议白名单应保留 1 个节点, got %+v", httpOut)
	}

	// 测试 shadowsocks 别名筛选 ss
	ssRule := &model.ConversionRule{Protocols: "shadowsocks", DedupBy: model.DedupByFullLink}
	ssOut := ApplyRules(testNodes(), []*model.ConversionRule{ssRule}, "")
	if len(ssOut) != 1 || ssOut[0].Protocol != "ss" {
		t.Fatalf("shadowsocks 别名应命中 ss 节点, got %+v", ssOut)
	}

	// 测试 anytls 筛选
	anyNodes := append(testNodes(), model.ProxyNode{Protocol: "anytls", Name: "AnyTLS 节点", Host: "any.com", Port: 443})
	anyRule := &model.ConversionRule{Protocols: "anytls", DedupBy: model.DedupByFullLink}
	anyOut := ApplyRules(anyNodes, []*model.ConversionRule{anyRule}, "")
	if len(anyOut) != 1 || anyOut[0].Protocol != "anytls" {
		t.Fatalf("anytls 筛选应命中 1 个节点, got %+v", anyOut)
	}
}

func TestFilterExcludeBeatsInclude(t *testing.T) {
	rule := &model.ConversionRule{
		IncludeKeywords: "香港,美国",
		ExcludeKeywords: "重复",
		DedupBy:         model.DedupByFullLink,
	}
	out := ApplyRules(testNodes(), []*model.ConversionRule{rule}, "")
	// 香港 01 / 美国 03 命中 include 保留；香港 01 重复 虽命中 include 但被 exclude 淘汰
	if len(out) != 2 {
		t.Fatalf("exclude 应优先于 include，应剩 2 个, got %d: %+v", len(out), out)
	}
	for _, n := range out {
		if n.Name == "香港 01 重复" {
			t.Fatalf("exclude 节点不应保留: %+v", n)
		}
	}
}

func TestFilterExpiredKeywords(t *testing.T) {
	rule := &model.ConversionRule{FilterExpired: true, DedupBy: model.DedupByFullLink}
	out := ApplyRules(testNodes(), []*model.ConversionRule{rule}, "")
	for _, n := range out {
		if n.Name == "官网 - 到期时间" {
			t.Fatalf("引流节点应被剔除: %+v", n)
		}
	}
	if len(out) != 5 {
		t.Fatalf("应剔除 1 个引流节点, got %d", len(out))
	}

	// 关闭开关不过滤
	rule.FilterExpired = false
	out2 := ApplyRules(testNodes(), []*model.ConversionRule{rule}, "")
	if len(out2) != 6 {
		t.Fatalf("关闭 filter_expired 应保留全部, got %d", len(out2))
	}
}

// TestFilterExpiredProtectsClustersAndDiscounts 保护集群与折扣倍率节点不被误杀
func TestFilterExpiredProtectsClustersAndDiscounts(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "🇭🇰 香港 01 | 专线集群", Host: "hk1.com", Port: 443},
		{Protocol: "vless", Name: "🇯🇵 日本 01 - BGP集群", Host: "jp1.com", Port: 443},
		{Protocol: "vless", Name: "深港专线集群", Host: "sz1.com", Port: 443},
		{Protocol: "vless", Name: "🇺🇸 美国 01 [0.5x 优惠]", Host: "us1.com", Port: 443},
		{Protocol: "vless", Name: "🇸🇬 新加坡 01 [0.2x 折扣]", Host: "sg1.com", Port: 443},
		{Protocol: "vless", Name: "加入交流群获取节点", Host: "ad1.com", Port: 443},
		{Protocol: "vless", Name: "剩余流量：100GB", Host: "ad2.com", Port: 443},
		{Protocol: "vless", Name: "套餐已过期请续费", Host: "ad3.com", Port: 443},
	}
	rule := &model.ConversionRule{FilterExpired: true, DedupBy: model.DedupByFullLink}
	out := ApplyRules(nodes, []*model.ConversionRule{rule}, "")

	// 5 个正常节点（含「集群」和倍率优惠）必须全部保留，3 个引流节点必须剔除
	if len(out) != 5 {
		t.Fatalf("正常节点被误杀或引流节点泄漏，want 5, got %d: %+v", len(out), out)
	}
	for _, n := range out {
		if strings.Contains(n.Name, "交流群") || strings.Contains(n.Name, "剩余流量") || strings.Contains(n.Name, "已过期") {
			t.Errorf("引流节点未被剔除: %s", n.Name)
		}
	}
}

func TestSplitKeywordsChineseComma(t *testing.T) {
	kws := splitKeywords("香港，日本；美国, 新加坡\n台湾")
	expected := []string{"香港", "日本", "美国", "新加坡", "台湾"}
	if len(kws) != len(expected) {
		t.Fatalf("splitKeywords 解析数量不匹配, want %d, got %d: %v", len(expected), len(kws), kws)
	}
	for i, exp := range expected {
		if kws[i] != exp {
			t.Errorf("kw[%d] = %q, want %q", i, kws[i], exp)
		}
	}
}

func TestDedupHostPortKeepsFirst(t *testing.T) {
	rule := &model.ConversionRule{DedupBy: model.DedupByHostPort}
	out := ApplyRules(testNodes(), []*model.ConversionRule{rule}, "")
	// hk01.example.com:443 出现两次，保留首次（机场A）
	count := 0
	for _, n := range out {
		if n.Host == "hk01.example.com" {
			count++
			if n.SourceName != "机场A" {
				t.Fatalf("去重应保留首次出现（源优先级靠前者胜出）: %+v", n)
			}
		}
	}
	if count != 1 {
		t.Fatalf("host_port 去重后应只剩 1 个 hk01, got %d", count)
	}
	if len(out) != 5 {
		t.Fatalf("6 个节点去重后应剩 5 个, got %d", len(out))
	}
}

func TestDedupByFullLink(t *testing.T) {
	// 同 host:port 不同 RawLink 时 full_link 策略不去重
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "A", Host: "a.com", Port: 443, RawLink: "vless://x@a.com:443#A"},
		{Protocol: "vless", Name: "B", Host: "a.com", Port: 443, RawLink: "vless://y@a.com:443#B"},
	}
	out := ApplyRules(nodes, []*model.ConversionRule{&model.ConversionRule{DedupBy: model.DedupByFullLink}}, "")
	if len(out) != 2 {
		t.Fatalf("full_link 策略不同链接不应去重, got %d", len(out))
	}
	// host_port 策略下去重为 1
	out2 := ApplyRules(nodes, []*model.ConversionRule{&model.ConversionRule{DedupBy: model.DedupByHostPort}}, "")
	if len(out2) != 1 {
		t.Fatalf("host_port 策略应去重为 1, got %d", len(out2))
	}
}

func TestDedupByName(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "同名节点", Host: "a.com", Port: 443},
		{Protocol: "vless", Name: "同名节点", Host: "b.com", Port: 443},
	}
	out := ApplyRules(nodes, []*model.ConversionRule{&model.ConversionRule{DedupBy: model.DedupByName}}, "")
	if len(out) != 1 || out[0].Host != "a.com" {
		t.Fatalf("name 去重应保留首个: %+v", out)
	}
}

func TestRenameTemplate(t *testing.T) {
	rule := &model.ConversionRule{
		DedupBy:        model.DedupByFullLink,
		RenameTemplate: "{region} | {protocol} | {index}",
	}
	out := ApplyRules(testNodes(), []*model.ConversionRule{rule}, "")
	if out[0].Name != "🇭🇰香港 | VLESS | 1" {
		t.Fatalf("模板渲染错误: %q", out[0].Name)
	}
	if out[1].Name != "🇯🇵日本 | VMESS | 2" {
		t.Fatalf("模板渲染错误: %q", out[1].Name)
	}
}

func TestRenameKeepOriginal(t *testing.T) {
	rule := &model.ConversionRule{
		DedupBy:          model.DedupByFullLink,
		RenameTemplate:   "{index}",
		KeepOriginalName: true,
	}
	out := ApplyRules(testNodes(), []*model.ConversionRule{rule}, "")
	if out[0].Name != "🇭🇰 香港 01" {
		t.Fatalf("keep_original_name 应保留原名称: %q", out[0].Name)
	}
}

func TestRenameStripPrefix(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "【精品】香港 01", Host: "a.com", Port: 443},
	}
	out := ApplyRules(nodes, []*model.ConversionRule{{DedupBy: model.DedupByFullLink}}, "【精品】")
	if out[0].Name != "香港 01" {
		t.Fatalf("前缀剔除失败: %q", out[0].Name)
	}
	// 规则集为空时仅做前缀剔除
	out2 := ApplyRules(nodes, nil, "【精品】")
	if out2[0].Name != "香港 01" {
		t.Fatalf("无规则时前缀剔除应生效: %q", out2[0].Name)
	}
}

func TestFilterEmojiInPipeline(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "🇭🇰 香港 01 🚀", Host: "a.com", Port: 443},
		{Protocol: "trojan", Name: "🇯🇵 Tokyo 02 ⚡ [高速]", Host: "b.com", Port: 443},
	}

	// 1. 规则级 FilterEmoji
	rule := &model.ConversionRule{
		DedupBy:     model.DedupByFullLink,
		FilterEmoji: true,
	}
	out1 := ApplyRules(nodes, []*model.ConversionRule{rule}, "")
	if out1[0].Name != "香港 01" {
		t.Fatalf("out1[0] 期望 %q，实际 %q", "香港 01", out1[0].Name)
	}
	if out1[1].Name != "Tokyo 02 [高速]" {
		t.Fatalf("out1[1] 期望 %q，实际 %q", "Tokyo 02 [高速]", out1[1].Name)
	}

	// 2. 输出级 StripEmoji（即使无规则）
	out2 := ApplyRules(nodes, nil, "", true)
	if out2[0].Name != "香港 01" {
		t.Fatalf("out2[0] 期望 %q，实际 %q", "香港 01", out2[0].Name)
	}
	if out2[1].Name != "Tokyo 02 [高速]" {
		t.Fatalf("out2[1] 期望 %q，实际 %q", "Tokyo 02 [高速]", out2[1].Name)
	}

	// 3. 结合前缀剔除与重命名模板
	prefixedNodes := []model.ProxyNode{
		{Protocol: "vless", Name: "【精品】🇭🇰 香港 01 🚀", Host: "a.com", Port: 443},
	}
	out3 := ApplyRules(prefixedNodes, []*model.ConversionRule{rule}, "【精品】")
	if out3[0].Name != "香港 01" {
		t.Fatalf("out3[0] 期望 %q，实际 %q", "香港 01", out3[0].Name)
	}
}

func TestSortByName(t *testing.T) {
	rule := &model.ConversionRule{DedupBy: model.DedupByFullLink, SortBy: model.SortByName}
	out := ApplyRules(testNodes(), []*model.ConversionRule{rule}, "")
	for i := 1; i < len(out); i++ {
		if out[i-1].Name > out[i].Name {
			t.Fatalf("名称排序错误: %q > %q", out[i-1].Name, out[i].Name)
		}
	}
}

func TestSortByRegion(t *testing.T) {
	rule := &model.ConversionRule{DedupBy: model.DedupByFullLink, SortBy: model.SortByRegion}
	out := ApplyRules(testNodes(), []*model.ConversionRule{rule}, "")
	// 香港(rank 0) 应排在未知地区之前
	if detectRegion(out[0].Name) != "🇭🇰香港" {
		t.Fatalf("region 排序首个应为香港: %q", out[0].Name)
	}
}

func TestSortByRegionAndWeight(t *testing.T) {
	rule := &model.ConversionRule{DedupBy: model.DedupByFullLink, SortBy: model.SortByRegion}
	nodes := []model.ProxyNode{
		{Name: "🇭🇰 香港 01 [慢速/送中]", Protocol: "vmess", Host: "hk1.com", Port: 443, Weight: 45.0},
		{Name: "🇭🇰 香港 02 [极速自建]", Protocol: "vless", Host: "hk2.com", Port: 443, Weight: 95.0},
		{Name: "🇭🇰 香港 03 [普通存活]", Protocol: "trojan", Host: "hk3.com", Port: 443, Weight: 72.0},
		{Name: "🇭🇰 香港 04 [离线宕机]", Protocol: "ss", Host: "hk4.com", Port: 8388, Weight: 0.0},
		{Name: "🇯🇵 日本 01 [高权重]", Protocol: "vless", Host: "jp1.com", Port: 443, Weight: 88.0},
	}

	out := ApplyRules(nodes, []*model.ConversionRule{rule}, "")

	// 1. 香港排在日本之前
	// 2. 香港组内按权重由高到低：95 -> 72 -> 45 -> 0
	expectedHK := []string{
		"🇭🇰 香港 02 [极速自建]",
		"🇭🇰 香港 03 [普通存活]",
		"🇭🇰 香港 01 [慢速/送中]",
		"🇭🇰 香港 04 [离线宕机]",
	}
	for i, exp := range expectedHK {
		if out[i].Name != exp {
			t.Errorf("香港组内排名第 %d 个不符: want %q, got %q (weight=%.1f)", i+1, exp, out[i].Name, out[i].Weight)
		}
	}
	if out[4].Name != "🇯🇵 日本 01 [高权重]" {
		t.Errorf("日本节点应排在香港组之后，实际为: %q", out[4].Name)
	}
}

func TestLimitMaxNodes(t *testing.T) {
	rule := &model.ConversionRule{DedupBy: model.DedupByFullLink, MaxNodes: 2}
	out := ApplyRules(testNodes(), []*model.ConversionRule{rule}, "")
	if len(out) != 2 {
		t.Fatalf("max_nodes=2 应截断为 2, got %d", len(out))
	}
	// max_nodes=0 不限
	rule.MaxNodes = 0
	out2 := ApplyRules(testNodes(), []*model.ConversionRule{rule}, "")
	if len(out2) != 6 {
		t.Fatalf("max_nodes=0 应不限, got %d", len(out2))
	}
}

func TestApplyRulesWithNilRule(t *testing.T) {
	out := ApplyRules(testNodes(), []*model.ConversionRule{nil}, "")
	if len(out) != 6 {
		t.Fatalf("规则集含 nil 应跳过并原样返回, got %d", len(out))
	}
}

func TestDetectRegion(t *testing.T) {
	cases := []struct{ name, want string }{
		{"🇭🇰 香港 01", "🇭🇰香港"},
		{"日本 | JP 01", "🇯🇵日本"},
		{"US - Los Angeles", "🇺🇸美国"},
		{"SG-01", "🇸🇬新加坡"},
		{"印度尼西亚 01", "🇮🇩印尼"},
		{"未知地区 XYZ", ""},
		{"must not match", ""}, // 整词匹配，must 中的 us 不应命中
	}
	for _, c := range cases {
		if got := detectRegion(c.name); got != c.want {
			t.Fatalf("detectRegion(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestValidateRenameTemplate(t *testing.T) {
	cases := []struct {
		name     string
		template string
		wantErr  bool
	}{
		{"合法模板全占位符", "{region} | {protocol} | {index}", false},
		{"单个合法占位符", "{name}", false},
		{"空模板表示不重命名", "", false},
		{"纯文本无占位符", "固定名字", false},
		{"拼写错误被拒", "{protocl} {name}", true},
		{"大小写不符被拒", "{Name}", true},
		{"空占位符被拒", "{} 前缀", true},
		{"含花括号的非占位符文本", "价格 {100} 元", true},
	}
	for _, c := range cases {
		err := ValidateRenameTemplate(c.template)
		if c.wantErr && err == nil {
			t.Errorf("%s：模板 %q 应被拒绝但通过了", c.name, c.template)
		}
		if !c.wantErr && err != nil {
			t.Errorf("%s：模板 %q 应放行但报错: %v", c.name, c.template, err)
		}
	}
}

func TestValidateRenameTemplateNestedBraces(t *testing.T) {
	// {{name}}：内层是合法占位符，外层花括号是普通字符，应当放行
	if err := ValidateRenameTemplate("{{{name}}}"); err != nil {
		t.Fatalf("嵌套花括号中的合法占位符被误拒: %v", err)
	}
}

func TestValidateRenameTemplateErrorMessage(t *testing.T) {
	err := ValidateRenameTemplate("{typo}")
	if err == nil {
		t.Fatal("应拒绝未知占位符")
	}
	msg := err.Error()
	// 错误信息必须同时指出问题与可用清单，否则用户只能靠猜
	if !strings.Contains(msg, "{typo}") {
		t.Errorf("错误信息未指出问题占位符: %q", msg)
	}
	for _, p := range templatePlaceholders {
		if !strings.Contains(msg, p) {
			t.Errorf("错误信息未列出可用占位符 %s: %q", p, msg)
		}
	}
}

// TestTemplatePlaceholdersMatchRenderer 守住「名单与渲染器同源」这条不变式。
//
// 只断言一个方向：名单里的每一项都必须能被 renderTemplate 真正替换掉。
// 漏掉的方向（渲染器支持但名单没有）会表现为合法模板被误拒，那是相反的问题，
// 由 TestValidateRenameTemplate 的放行用例间接覆盖。
func TestTemplatePlaceholdersMatchRenderer(t *testing.T) {
	n := model.ProxyNode{
		Protocol: "vless", Name: "🇭🇰 香港 01",
		Host: "hk01.example.com", Port: 443, SourceName: "机场A",
	}
	for _, p := range templatePlaceholders {
		out := renderTemplate(p, n, n.Name, 1)
		if strings.ContainsAny(out, "{}") {
			t.Errorf("占位符 %s 未被 renderTemplate 替换，渲染结果仍是 %q——"+
				"templatePlaceholders 与 renderTemplate 已漂移", p, out)
		}
	}
}

// ============================================================
// 剥离广告前缀 (stripPrefix) 综合测试
// ============================================================

// TestStripPrefixSurvivesRenameTemplate 确保配置重命名模板时广告位前缀先行剥离。
func TestStripPrefixSurvivesRenameTemplate(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "【精品】香港 01", Host: "a.com", Port: 443},
	}
	rule := &model.ConversionRule{
		DedupBy:        model.DedupByFullLink,
		RenameTemplate: "[{protocol}] {name}",
	}

	out := ApplyRules(nodes, []*model.ConversionRule{rule}, "【精品】")
	if len(out) != 1 {
		t.Fatalf("应产出 1 个节点, got %d", len(out))
	}
	if strings.Contains(out[0].Name, "【精品】") {
		t.Fatalf("配置重命名模板后广告位前缀未被剥离, got %q", out[0].Name)
	}
	if out[0].Name != "[VLESS] 香港 01" {
		t.Fatalf("剥离前缀后模板应作用于干净名称, got %q", out[0].Name)
	}
}

// TestStripPrefixWorksWithoutRenameTemplate 确认无模板时行为不变。
func TestStripPrefixWorksWithoutRenameTemplate(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "【精品】香港 01", Host: "a.com", Port: 443},
	}
	rule := &model.ConversionRule{DedupBy: model.DedupByFullLink}

	out := ApplyRules(nodes, []*model.ConversionRule{rule}, "【精品】")
	if out[0].Name != "香港 01" {
		t.Fatalf("无模板时前缀剥离失败, got %q", out[0].Name)
	}
}

// TestStripPrefixWithNoRules 确认无规则时仍能剥离。
func TestStripPrefixWithNoRules(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "【精品】香港 01", Host: "a.com", Port: 443},
	}
	out := ApplyRules(nodes, nil, "【精品】")
	if out[0].Name != "香港 01" {
		t.Fatalf("无规则时前缀剥离失败, got %q", out[0].Name)
	}
}

// TestStripPrefixAppliedOnceInRuleChain 确认多规则链不会重复剥离：
// 前置剥离后，后续规则的模板看到的是已净化的名称。
func TestStripPrefixAppliedOnceInRuleChain(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "【广告】香港 01", Host: "a.com", Port: 443},
	}
	rules := []*model.ConversionRule{
		{DedupBy: model.DedupByFullLink, RenameTemplate: "{name}"},
		{DedupBy: model.DedupByFullLink, RenameTemplate: "{name} ({protocol})"},
	}

	out := ApplyRules(nodes, rules, "【广告】")
	if out[0].Name != "香港 01 (VLESS)" {
		t.Fatalf("多规则链下前缀剥离或模板展开异常, got %q", out[0].Name)
	}
}

// TestStripPrefixHelpsKeywordFilter 说明前置剥离的附带收益：
// 用户配置的关键词（如「香港」）匹配的是干净名称，无需包含广告位前缀。
func TestStripPrefixHelpsKeywordFilter(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "【精品】香港 01", Host: "a.com", Port: 443},
		{Protocol: "vless", Name: "日本 02", Host: "b.com", Port: 443},
	}
	rule := &model.ConversionRule{
		DedupBy:         model.DedupByFullLink,
		IncludeKeywords: "香港",
	}

	out := ApplyRules(nodes, []*model.ConversionRule{rule}, "【精品】")
	if len(out) != 1 {
		t.Fatalf("关键词过滤应保留 1 个节点, got %d", len(out))
	}
	if out[0].Name != "香港 01" {
		t.Fatalf("过滤后名称应已剥离前缀, got %q", out[0].Name)
	}
}

// ============================================================
// 未知协议节点与 HostPort 去重综合测试
// ============================================================

var unknownProtoLinks = []string{
	"hy2://pw@a.example.com:443#A",
	"naive+https://pw@b.example.com:443#B",
	"juicity://pw@c.example.com:8443#C",
	"ssh://pw@d.example.com:22#D",
}

// TestUnknownProtoNodesDoNotCollapse 确认不同未知协议节点不会被 host_port 误删。
func TestUnknownProtoNodesDoNotCollapse(t *testing.T) {
	nodes, err := ParsePlainLines(strings.Join(unknownProtoLinks, "\n"))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(nodes) != len(unknownProtoLinks) {
		t.Fatalf("应解析出 %d 个节点, got %d", len(unknownProtoLinks), len(nodes))
	}
	for _, n := range nodes {
		if n.Host != "" || n.Port != 0 {
			t.Fatalf("前置条件不成立：%s 解析出了 host=%q port=%d", n.Protocol, n.Host, n.Port)
		}
	}

	for _, by := range []model.SubDedupBy{model.DedupByHostPort, model.DedupByFullLink} {
		t.Run(string(by), func(t *testing.T) {
			rule := &model.ConversionRule{DedupBy: by, SortBy: model.SortBySource}
			out := ApplyRules(nodes, []*model.ConversionRule{rule}, "")
			if len(out) != len(nodes) {
				t.Fatalf("%s 去重后应保留全部 %d 个节点, got %d: %+v",
					by, len(nodes), len(out), out)
			}
		})
	}
}

// TestUnknownProtoIdenticalLinksStillDeduped 确认回退到完整链接语义后，
// 订阅里完全重复的同一条目仍会被去掉。
func TestUnknownProtoIdenticalLinksStillDeduped(t *testing.T) {
	dup := []string{
		"hy2://pw@a.example.com:443#A",
		"hy2://pw@a.example.com:443#A",
		"hy2://pw@b.example.com:443#B",
	}
	nodes, err := ParsePlainLines(strings.Join(dup, "\n"))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(nodes) != 3 {
		t.Fatalf("应解析出 3 个节点, got %d", len(nodes))
	}
	for _, by := range []model.SubDedupBy{model.DedupByHostPort, model.DedupByFullLink} {
		out := ApplyRules(nodes, []*model.ConversionRule{
			{DedupBy: by, SortBy: model.SortBySource},
		}, "")
		if len(out) != 2 {
			t.Fatalf("%s 应把完全相同的链接去重为 2 个, got %d: %+v", by, len(out), out)
		}
	}
}

// TestHostPortDedupStillNormalBehaviour 确认常规节点的去重行为未被改变。
func TestHostPortDedupStillNormalBehaviour(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "节点A", Host: "a.example.com", Port: 443, Params: map[string]string{"uuid": "u1"}},
		{Protocol: "vless", Name: "节点A重复", Host: "A.example.com", Port: 443, Params: map[string]string{"uuid": "u2"}},
		{Protocol: "trojan", Name: "节点B", Host: "b.example.com", Port: 443},
	}
	out := ApplyRules(nodes, []*model.ConversionRule{
		{DedupBy: model.DedupByHostPort, SortBy: model.SortBySource},
	}, "")
	if len(out) != 2 {
		t.Fatalf("同 host:port 的 vless 应塌缩为 1, got %d: %+v", len(out), out)
	}
	if out[0].Params["uuid"] != "u1" {
		t.Fatalf("应保留首次出现的节点, got %+v", out[0])
	}
	if len(out) != 2 || out[1].Host != "b.example.com" {
		t.Fatalf("结果异常: %+v", out)
	}
}

// TestDedupKeyFallbackDetails 直接检查去重键的生成。
func TestDedupKeyFallbackDetails(t *testing.T) {
	unknown := model.ProxyNode{Protocol: "juicity", Name: "X", RawLink: "juicity://pw@a:443#X"}
	if k := dedupKey(unknown, model.DedupByHostPort); k == "hp::0" {
		t.Fatalf("空 Host 的未知协议节点不得再使用 hp::0 作为键（会导致塌缩）")
	}
	if k := dedupKey(unknown, model.DedupByHostPort); k != fullLinkKey(unknown) {
		t.Fatalf("空 Host 时应回退到完整链接键, got %q", k)
	}
	a := model.ProxyNode{Protocol: "juicity", RawLink: "juicity://pw@a:443#A"}
	b := model.ProxyNode{Protocol: "juicity", RawLink: "juicity://pw@b:443#B"}
	if dedupKey(a, model.DedupByHostPort) == dedupKey(b, model.DedupByHostPort) {
		t.Fatalf("不同 RawLink 的未知协议节点不应得到相同的去重键")
	}
	normal := model.ProxyNode{Protocol: "vless", Host: "a.com", Port: 443}
	if k := dedupKey(normal, model.DedupByHostPort); k != "hp:a.com:443" {
		t.Fatalf("常规节点应仍使用 hp:host:port 键, got %q", k)
	}
}

// TestMixedKnownAndUnknownProtoDedup 确认已知与未知协议混用时去重正确。
func TestMixedKnownAndUnknownProtoDedup(t *testing.T) {
	content := strings.Join([]string{
		"vless://u1@a.example.com:443#已知节点",
		"hy2://pw@a.example.com:443#透传节点",
		"trojan://pw@b.example.com:8443#另一个",
	}, "\n")
	nodes, err := ParsePlainLines(content)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(nodes) != 3 {
		t.Fatalf("应解析出 3 个, got %d", len(nodes))
	}
	out := ApplyRules(nodes, []*model.ConversionRule{
		{DedupBy: model.DedupByHostPort, SortBy: model.SortBySource},
	}, "")
	if len(out) != 3 {
		t.Fatalf("混用场景应保留 3 个节点, got %d: %+v", len(out), out)
	}
}

func TestRenderTemplateEmptyRegionCleanup(t *testing.T) {
	node := model.ProxyNode{Protocol: "ss", Host: "1.2.3.4", Port: 443}
	if got := renderTemplate("{region}-{index}-{protocol}", node, "UnrecognizedNode", 66); got != "66-SS" {
		t.Fatalf("空地区模板应清理前导分隔符, got %q want %q", got, "66-SS")
	}
	if got := renderTemplate("{region}", node, "UnrecognizedNode", 1); got != "UnrecognizedNode" {
		t.Fatalf("仅 {region} 且空地区时应回退原名, got %q", got)
	}
}

func TestResidentialNodeTagging(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "🇭🇰 🏠Mid香港_1_NF_D+", Host: "1.1.1.1", Port: 443},
		{Protocol: "vless", Name: "🇺🇸 Mid美国_15_ISP", Host: "2.2.2.2", Port: 443},
		{Protocol: "trojan", Name: "美国家宽直连", Host: "3.3.3.3", Port: 443},
		{Protocol: "ss", Name: "US-Residential-01", Host: "4.4.4.4", Port: 443},
		{Protocol: "vless", Name: "🇯🇵 日本普通节点 [家宽]", Host: "5.5.5.5", Port: 443},
		{Protocol: "vless", Name: "🇸🇬 Whisper-SG-01", Host: "6.6.6.6", Port: 443},
	}
	rule := &model.ConversionRule{
		RenameTemplate: "{region}-{index}-{protocol}",
		DedupBy:        model.DedupByFullLink,
	}
	out := ApplyRules(nodes, []*model.ConversionRule{rule}, "", true)
	if len(out) != 6 {
		t.Fatalf("节点数量不符: got %d", len(out))
	}
	wants := []string{
		"🇭🇰香港-1-VLESS [家宽]",
		"🇺🇸美国-2-VLESS [家宽]",
		"🇺🇸美国-3-TROJAN [家宽]",
		"🇺🇸美国-4-SS [家宽]",
		"🇯🇵日本-5-VLESS [家宽]",
		"🇸🇬新加坡-6-VLESS",
	}
	wantResidential := []bool{true, true, true, true, true, false}
	for i, want := range wants {
		if out[i].Name != want {
			t.Errorf("节点 %d 名称不符: got %q want %q", i, out[i].Name, want)
		}
		if out[i].IsResidential != wantResidential[i] {
			t.Errorf("节点 %d IsResidential 不符: got %v want %v", i, out[i].IsResidential, wantResidential[i])
		}
	}
}

func TestAnnotateResidentialFlag(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "🇭🇰 🏠Mid香港_1", Host: "1.1.1.1", Port: 443},
		{Protocol: "vless", Name: "🇺🇸 US-ISP-01", Host: "2.2.2.2", Port: 443},
		{Protocol: "trojan", Name: "🇯🇵 普通节点", Host: "3.3.3.3", Port: 443},
		{Protocol: "vless", Name: "剩余流量：100GB 家宽套餐", Host: "4.4.4.4", Port: 443, IsTrafficInfo: true},
	}
	annotated := annotate(nodes, "src-1", "测试源", 1, "[家宽]")
	wants := []bool{true, true, true, false}
	for i, want := range wants {
		if annotated[i].IsResidential != want {
			t.Errorf("annotate 节点 %d (%q) IsResidential = %v, want %v", i, annotated[i].Name, annotated[i].IsResidential, want)
		}
	}

	plain := annotate([]model.ProxyNode{
		{Protocol: "vless", Name: "🇸🇬 Whisper-SG-01", Host: "5.5.5.5", Port: 443},
	}, "src-2", "普通源", 2, "[普通]")
	if plain[0].IsResidential {
		t.Errorf("普通节点不应被标记为 IsResidential, got true for %q", plain[0].Name)
	}
}

