package subscriber

import (
	"testing"

	"qy-xray/internal/model"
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
