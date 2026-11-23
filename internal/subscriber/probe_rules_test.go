package subscriber

import (
	"strings"
	"testing"

	"qy-dash/internal/model"
)

func TestInjectProbeDirectRules(t *testing.T) {
	t.Run("无有效来源标注时不触发注入 (保护纯静态 golden 测试)", func(t *testing.T) {
		profile := defaultRenderProfile()
		nodes := []model.ProxyNode{
			{Protocol: "vless", Name: "无来源节点", Host: "1.2.3.4", Port: 443},
		}
		injected := injectProbeDirectRules(profile, nodes)
		if len(injected.Rules) != len(profile.Rules) {
			t.Errorf("expected %d rules, got %d", len(profile.Rules), len(injected.Rules))
		}
	})

	t.Run("有效自建节点注入直连规则且排在顶部", func(t *testing.T) {
		profile := defaultRenderProfile()
		nodes := []model.ProxyNode{
			{
				Protocol: "vless", Name: "自建-IPv4", Host: "198.51.100.25", Port: 56493,
				SourceID: "builtin_xray", SourceName: "本系统自建节点", IsBuiltin: true,
			},
			{
				Protocol: "hysteria2", Name: "自建-IPv6", Host: "2001:db8::1", Port: 60142,
				SourceID: "builtin_xray", SourceName: "本系统自建节点", IsBuiltin: true,
			},
			{
				Protocol: "trojan", Name: "自建-域名", Host: "us01.example.com", Port: 443,
				SourceID: "builtin_xray", SourceName: "本系统自建节点", IsBuiltin: true,
			},
		}

		injected := injectProbeDirectRules(profile, nodes)

		// 检查 GFW 测活域名直连规则
		for _, want := range GFWProbeDirectRules {
			found := false
			for _, r := range injected.Rules {
				if r == want {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("缺少 GFW 探测直连规则 %s", want)
			}
		}

		// 检查 IPv4 /32 直连
		foundV4 := false
		for _, r := range injected.Rules {
			if r == "IP-CIDR,198.51.100.25/32,DIRECT,no-resolve" {
				foundV4 = true
				break
			}
		}
		if !foundV4 {
			t.Errorf("缺少 IPv4 节点直连规则")
		}

		// 检查 IPv6 /128 直连
		foundV6 := false
		for _, r := range injected.Rules {
			if r == "IP-CIDR6,2001:db8::1/128,DIRECT" {
				foundV6 = true
				break
			}
		}
		if !foundV6 {
			t.Errorf("缺少 IPv6 节点直连规则")
		}

		// 检查域名直连
		foundDomain := false
		for _, r := range injected.Rules {
			if r == "DOMAIN,us01.example.com,DIRECT" {
				foundDomain = true
				break
			}
		}
		if !foundDomain {
			t.Errorf("缺少域名节点直连规则")
		}

		// 确认原有的 MATCH 规则保留在末尾
		lastRule := injected.Rules[len(injected.Rules)-1]
		if !strings.HasPrefix(lastRule, "MATCH,") {
			t.Errorf("MATCH 规则应在最后，实际最后一条为: %s", lastRule)
		}
	})

	t.Run("智能去重避免重复注入", func(t *testing.T) {
		profile := RenderProfile{
			Rules: []string{
				"DOMAIN,api.ip.sb,DIRECT",
				"IP-CIDR,198.51.100.25/32,DIRECT,no-resolve",
				"MATCH,主代理组",
			},
		}
		nodes := []model.ProxyNode{
			{
				Protocol: "vless", Name: "自建-1", Host: "198.51.100.25", Port: 56493,
				SourceID: "builtin_xray", IsBuiltin: true,
			},
		}

		injected := injectProbeDirectRules(profile, nodes)
		countIPSB := 0
		countV4 := 0
		for _, r := range injected.Rules {
			if strings.Contains(r, "api.ip.sb") {
				countIPSB++
			}
			if strings.Contains(r, "198.51.100.25/32") {
				countV4++
			}
		}
		if countIPSB != 1 {
			t.Errorf("api.ip.sb 重复注入: count=%d", countIPSB)
		}
		if countV4 != 1 {
			t.Errorf("198.51.100.25/32 重复注入: count=%d", countV4)
		}
	})

	t.Run("端到端测试 Clash 与 Singbox 包含注入的直连规则", func(t *testing.T) {
		nodes := []model.ProxyNode{
			{
				Protocol: "vless", Name: "自建 Reality", Host: "198.51.100.88", Port: 443,
				SourceID: "builtin_xray", SourceName: "本系统自建节点", IsBuiltin: true,
				Params: map[string]string{"uuid": "11111111-2222-3333-4444-555555555555", "security": "reality"},
			},
		}

		// 1. Clash Meta 端到端
		clashOut, err := RenderWithProfile(nodes, model.OutputFormatClashMeta, nil)
		if err != nil {
			t.Fatalf("Clash Meta 渲染失败: %v", err)
		}
		if !strings.Contains(clashOut.Content, "DOMAIN,api.ip.sb,DIRECT") {
			t.Errorf("Clash 输出缺少 api.ip.sb 直连规则:\n%s", clashOut.Content)
		}
		if !strings.Contains(clashOut.Content, "IP-CIDR,198.51.100.88/32,DIRECT,no-resolve") {
			t.Errorf("Clash 输出缺少节点 IP 直连规则:\n%s", clashOut.Content)
		}

		// 2. Sing-box 端到端
		singboxOut, err := RenderWithProfile(nodes, model.OutputFormatSingbox, nil)
		if err != nil {
			t.Fatalf("Sing-box 渲染失败: %v", err)
		}
		if !strings.Contains(singboxOut.Content, `"api.ip.sb"`) {
			t.Errorf("Sing-box 输出缺少 api.ip.sb 直连规则:\n%s", singboxOut.Content)
		}
		if !strings.Contains(singboxOut.Content, `"198.51.100.88/32"`) {
			t.Errorf("Sing-box 输出缺少节点 IP 直连规则:\n%s", singboxOut.Content)
		}
	})
}
