package subscriber

import (
	"testing"

	"qy-xray/internal/model"
)

// ============================================================
// 未知协议节点去重回归测试
//
// 缺陷：未知协议以 RawLink 透传，不解析 host/port，Host="" Port=0。
// 而 host_port 策略的键是 "hp:"+host+":"+port，所有这类节点键完全相同，
// 于是互相误删——4 个不同的未知协议节点塌缩成 2 个。
// dedupByName 早已有"空名则跳过去重"的守卫，host_port 却漏了同类判断。
// ============================================================

// unknownProtoLinks 覆盖解析器不认识的协议（注意 hy2 是 hysteria2 的别名，
// 不在解析器的协议列表中，因此也走透传路径）。
var unknownProtoLinks = []string{
	"hy2://pw@a.example.com:443#A",
	"naive+https://pw@b.example.com:443#B",
	"juicity://pw@c.example.com:8443#C",
	"ssh://pw@d.example.com:22#D",
}

// TestUnknownProtoNodesDoNotCollapse 确认不同未知协议节点不会被 host_port 误删。
func TestUnknownProtoNodesDoNotCollapse(t *testing.T) {
	nodes, err := ParsePlainLines(joinWithNewline(unknownProtoLinks))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(nodes) != len(unknownProtoLinks) {
		t.Fatalf("应解析出 %d 个节点, got %d", len(unknownProtoLinks), len(nodes))
	}
	// 前置条件：这些节点确实没有 host/port，正是缺陷的触发条件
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
// 订阅里完全重复的同一条目仍会被去掉（host_port 的原始目的不能丢）。
func TestUnknownProtoIdenticalLinksStillDeduped(t *testing.T) {
	dup := []string{
		"hy2://pw@a.example.com:443#A",
		"hy2://pw@a.example.com:443#A", // 完全重复
		"hy2://pw@b.example.com:443#B",
	}
	nodes, err := ParsePlainLines(joinWithNewline(dup))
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
	// 保留的应是首次出现的那个（源优先级靠前者胜出）
	if out[0].Params["uuid"] != "u1" {
		t.Fatalf("应保留首次出现的节点, got %+v", out[0])
	}
	// 主机名大小写不应影响判定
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
	// 两个不同的未知协议节点必须得到不同的键
	a := model.ProxyNode{Protocol: "juicity", RawLink: "juicity://pw@a:443#A"}
	b := model.ProxyNode{Protocol: "juicity", RawLink: "juicity://pw@b:443#B"}
	if dedupKey(a, model.DedupByHostPort) == dedupKey(b, model.DedupByHostPort) {
		t.Fatalf("不同 RawLink 的未知协议节点不应得到相同的去重键")
	}
	// 常规节点仍走 host_port
	normal := model.ProxyNode{Protocol: "vless", Host: "a.com", Port: 443}
	if k := dedupKey(normal, model.DedupByHostPort); k != "hp:a.com:443" {
		t.Fatalf("常规节点应仍使用 hp:host:port 键, got %q", k)
	}
}

// TestMixedKnownAndUnknownProtoDedup 确认已知与未知协议混用时去重正确。
func TestMixedKnownAndUnknownProtoDedup(t *testing.T) {
	content := joinWithNewline([]string{
		"vless://u1@a.example.com:443#已知节点", // 解析出 host
		"hy2://pw@a.example.com:443#透传节点",   // 同一 host:port，但 Host 为空
		"trojan://pw@b.example.com:8443#另一个",
	})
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
	// 已知节点与同 host:port 的透传节点应都保留：后者 Host 为空，本就无法判定同异
	if len(out) != 3 {
		t.Fatalf("混用场景应保留 3 个节点, got %d: %+v", len(out), out)
	}
}

func joinWithNewline(items []string) string {
	out := ""
	for i, s := range items {
		if i > 0 {
			out += "\n"
		}
		out += s
	}
	return out
}
