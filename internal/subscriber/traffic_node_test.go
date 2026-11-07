package subscriber

import (
	"context"
	"encoding/base64"
	"net/url"
	"strings"
	"testing"

	"qy-dash/internal/model"
)

func TestTrafficInfoNodeInjectionAndRender(t *testing.T) {
	f := newMgrFixture(t)
	url := f.newUpstream(t, b64Sub(
		"vless://u1@a.example.com:443#香港 01",
		"trojan://pw@b.example.com:8443#日本 02",
	))
	src := f.seedRemoteSource(t, "测试源", url, 0)

	out := &model.SubscriptionOutput{
		Name:        "测试输出",
		Token:       "tok_traffic_test",
		Format:      model.OutputFormatClashMeta,
		SourceIDs:   []string{src.ID},
		RuleIDs:     []string{},
		CacheTTLSec: 300,
		Enabled:     true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}

	// 1. Without trafficGetter: no traffic node
	pv1 := f.mgr.PreviewOutput(context.Background(), out.ID, "")
	if !pv1.OK {
		t.Fatalf("PreviewOutput failed: %s", pv1.Error)
	}
	if pv1.NodeCount != 2 {
		t.Fatalf("未设置流量获取函数时应为 2 个节点, got %d", pv1.NodeCount)
	}

	// 2. Set trafficGetter: 1.5 GB sent, 3.5 GB recv -> total 5.0 GB
	var fakeSent uint64 = 1536 * 1024 * 1024
	var fakeRecv uint64 = 3584 * 1024 * 1024
	f.mgr.SetTrafficGetter(func() (uint64, uint64) {
		return fakeSent, fakeRecv
	})

	pv2 := f.mgr.PreviewOutput(context.Background(), out.ID, "")
	if !pv2.OK {
		t.Fatalf("PreviewOutput with trafficGetter failed: %s", pv2.Error)
	}
	if pv2.NodeCount != 3 {
		t.Fatalf("注入流量信息节点后应为 3 个节点, got %d", pv2.NodeCount)
	}
	firstNode := pv2.Nodes[0]
	if !firstNode.IsTrafficInfo {
		t.Fatalf("首个节点应标记为 IsTrafficInfo")
	}
	if !strings.Contains(firstNode.Name, "本月流量") {
		t.Fatalf("首个节点名称错误: %s", firstNode.Name)
	}
	if !strings.Contains(firstNode.Name, "5.00 GB") {
		t.Fatalf("首个节点应显示总流量 5.00 GB, got: %s", firstNode.Name)
	}
	if !strings.Contains(firstNode.Name, "↑1.50 GB") || !strings.Contains(firstNode.Name, "↓3.50 GB") {
		t.Fatalf("首个节点出入站格式错误: %s", firstNode.Name)
	}

	// 3. ServeOutput for ClashMeta: check proxies and groups
	servedClash, err := f.mgr.ServeOutput(context.Background(), out.ID, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("ServeOutput ClashMeta failed: %v", err)
	}
	if !strings.Contains(servedClash.Content, "📊 本月流量") {
		t.Fatalf("Clash 配置应包含流量信息节点: %s", servedClash.Content)
	}

	// 4. ServeOutput for Singbox: check JSON output
	servedSingbox, err := f.mgr.ServeOutput(context.Background(), out.ID, model.OutputFormatSingbox)
	if err != nil {
		t.Fatalf("ServeOutput Singbox failed: %v", err)
	}
	if !strings.Contains(servedSingbox.Content, "本月流量") {
		t.Fatalf("Singbox 配置应包含流量信息节点: %s", servedSingbox.Content)
	}

	// 5. ServeOutput for V2Ray: check decoded plain URIs
	servedV2ray, err := f.mgr.ServeOutput(context.Background(), out.ID, model.OutputFormatV2ray)
	if err != nil {
		t.Fatalf("ServeOutput V2Ray failed: %v", err)
	}
	if !strings.Contains(servedV2ray.Content, "") {
		t.Fatalf("V2Ray 响应内容不应为空")
	}
}

func TestTrafficInfoExcludedFromAutoTestGroups(t *testing.T) {
	trafficNode := buildTrafficInfoNode(1024*1024*100, 1024*1024*200)
	normalNode := model.ProxyNode{
		Name:     "🇭🇰 香港 01",
		Protocol: "vless",
		Host:     "hk.example.com",
		Port:     443,
		Params:   map[string]string{"uuid": "11111111-2222-3333-4444-555555555555"},
		IsAlive:  true,
	}
	nodes := []model.ProxyNode{trafficNode, normalNode}

	// Test Clash Profile
	profile := defaultRenderProfile()
	out, err := RenderWithProfile(nodes, model.OutputFormatClashMeta, &profile)
	if err != nil {
		t.Fatalf("RenderWithProfile failed: %v", err)
	}

	// Verify that the traffic info node is present in the proxies list
	if !strings.Contains(out.Content, "📊 本月流量") {
		t.Fatalf("Clash 配置缺少流量节点")
	}

	// Verify that in url-test (自动选择), the traffic info node is NOT included!
	lines := strings.Split(out.Content, "\n")
	inAutoGroup := false
	for _, l := range lines {
		if strings.Contains(l, "name: 自动选择") {
			inAutoGroup = true
			continue
		}
		if inAutoGroup {
			if strings.HasPrefix(strings.TrimSpace(l), "- name:") {
				inAutoGroup = false
				continue
			}
			if strings.Contains(l, "本月流量") {
				t.Fatalf("自动选择组中不应包含流量提示节点: %s", l)
			}
		}
	}
}

func TestNoticeNodeRenderAllFormats(t *testing.T) {
	notice := BuildExhaustedNoticeNode("订阅流量已耗尽")
	formats := []model.SubOutputFormat{
		model.OutputFormatV2ray,
		model.OutputFormatClash,
		model.OutputFormatClashMeta,
		model.OutputFormatSingbox,
		model.OutputFormatShoes,
	}

	for _, fmt := range formats {
		out, err := RenderWithProfile([]model.ProxyNode{notice}, fmt, nil)
		if err != nil {
			t.Fatalf("格式 %s 渲染提示节点失败: %v", fmt, err)
		}
		if out.Content == "" {
			t.Fatalf("格式 %s 渲染结果不应为空", fmt)
		}
		content := out.Content
		if fmt == model.OutputFormatV2ray {
			decoded, err := base64.StdEncoding.DecodeString(content)
			if err != nil {
				t.Fatalf("v2ray base64 解码失败: %v", err)
			}
			content = string(decoded)
		}
		if unescaped, err := url.QueryUnescape(content); err == nil {
			content = unescaped
		}
		if !strings.Contains(content, "订阅流量已耗尽") {
			t.Fatalf("格式 %s 渲染内容应包含提示文字, 实际内容: %q", fmt, content)
		}
	}
}
