package subscriber

import (
	"strings"
	"testing"

	"qy-xray/internal/model"
)

// ============================================================
// Clash 策略组名与 MATCH 规则的一致性守卫
//
// 组名此前在 renderer.go 与 clash_yaml.go 两处硬编码。Clash 遇到
// 指向不存在策略组的规则会拒绝加载**整份配置**，症状是
// 「订阅导入后节点全部消失」且不报错——极难排查。
// 现在组名收敛为常量，rules 直接引用 clashGroupMain。
// ============================================================

// TestClashMatchRuleReferencesExistingGroup 是核心守卫：
// MATCH 规则指向的组必须真实存在于 proxy-groups 中。
func TestClashMatchRuleReferencesExistingGroup(t *testing.T) {
	out, err := renderClash([]model.ProxyNode{
		{Protocol: "vless", Name: "香港 01", Host: "hk.example.com", Port: 443,
			Params: map[string]string{"uuid": "11111111-2222-3333-4444-555555555555"}},
	}, true, defaultRenderProfile())
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if out.Content == "" {
		t.Fatal("渲染结果为空")
	}

	content := out.Content
	matchIdx := strings.Index(content, "- MATCH,")
	if matchIdx < 0 {
		t.Fatalf("输出中缺少 MATCH 规则:\n%s", content)
	}
	matchLine := content[matchIdx:]
	if idx := strings.IndexByte(matchLine, '\n'); idx >= 0 {
		matchLine = matchLine[:idx]
	}
	target := strings.TrimPrefix(strings.TrimSpace(matchLine), "- MATCH,")

	// 目标组必须在 proxy-groups 中被定义
	if !strings.Contains(content, "name: "+target+"\n") {
		t.Fatalf("MATCH 规则指向的策略组 %q 不存在于 proxy-groups —— Clash 会拒绝加载整份配置:\n%s", target, content)
	}
}

// TestClashGroupsUseSharedConstants 确认两个组名都走常量而非字面量。
func TestClashGroupsUseSharedConstants(t *testing.T) {
	out, err := renderClash([]model.ProxyNode{
		{Protocol: "vless", Name: "香港 01", Host: "hk.example.com", Port: 443,
			Params: map[string]string{"uuid": "11111111-2222-3333-4444-555555555555"}},
		{Protocol: "trojan", Name: "日本 02", Host: "jp.example.com", Port: 443,
			Params: map[string]string{"password": "trojan-pw"}},
	}, true, defaultRenderProfile())
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	for _, want := range []string{clashGroupMain, clashGroupAuto} {
		if !strings.Contains(out.Content, "name: "+want+"\n") {
			t.Fatalf("策略组 %q 未出现在 proxy-groups 中:\n%s", want, out.Content)
		}
	}

	// 主组必须把自动组放在首位（Clash 的默认选中项）
	if !strings.Contains(out.Content, "proxies:\n      - "+clashGroupAuto+"\n") {
		t.Fatalf("主组未把自动组放在首位:\n%s", out.Content)
	}
}

// TestClashNoEmojiEscaping 确认手写 YAML 输出器没退化：
// yaml.v3 会把 4 字节 emoji 转义成 \U0001F1ED，订阅可读性极差。
func TestClashNoEmojiEscaping(t *testing.T) {
	out, err := renderClash([]model.ProxyNode{
		{Protocol: "vless", Name: "🇭🇰 香港 01", Host: "hk.example.com", Port: 443,
			Params: map[string]string{"uuid": "11111111-2222-3333-4444-555555555555"}},
	}, true, defaultRenderProfile())
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if strings.Contains(out.Content, `\U000`) {
		t.Fatalf("输出中出现 YAML 形式的 emoji 转义:\n%s", out.Content)
	}
	if !strings.Contains(out.Content, "🇭🇰") {
		t.Fatalf("国旗 emoji 应原样输出:\n%s", out.Content)
	}
}
