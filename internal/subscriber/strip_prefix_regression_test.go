package subscriber

import (
	"strings"
	"testing"

	"qy-dash/internal/model"
)

// ============================================================
// 死代码清理时发现的真实缺陷：stripPrefix 失效
//
// 修复前 ApplyRules 在规则链**之后**才剥离机场广告位前缀：
//
//	renameNodes(out, rule, "")   →  "[VLESS] 【精品】香港 01"
//	renameNodes(out, nil, "【精品】")  →  HasPrefix 失配，原样返回
//
// 模板展开后名称已不以广告位前缀开头，strings.HasPrefix 必然不匹配，
// 结果是 stripPrefix 在「配置了重命名模板」时**完全无效**——
// 而这恰恰是机场订阅最常见的组合。
//
// 死代码 ApplyRule（旧实现）反而是对的：它在模板之前剥离前缀。
// 它的存在掩盖了生产路径的 bug，因为测试全部打在它身上。
// ============================================================

// TestStripPrefixSurvivesRenameTemplate 是本次修复的核心回归测试。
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
