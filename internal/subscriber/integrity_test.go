package subscriber

import (
	"context"
	"strings"
	"testing"

	"qy-dash/internal/model"
)

// ============================================================
// 配置引用完整性回归测试
//
// 修复前：renderClash 直接用 p.Name 堆出策略组成员，全程没有唯一性检查，
// 而上游**不保证**名称唯一——`rename_template: {region}` 这个现成功能
// 就会把同地区的不同节点塌缩成同一个名字。mihomo 对重名 proxy 报
// duplicate name 并拒绝加载**整份配置**，用户看到的是「订阅导入成功但
// 节点全空」，没有任何报错可循。
//
// 本文件守住两条线：重名必须被自动消解；任何引用不完整的配置必须在
// 渲染期就报错，而不是发给客户端让它静默拒绝。
// ============================================================

// TestRenameTemplateRegionNoLongerProducesDuplicates 是核心回归：
// 走完整的「规则链 → 渲染」路径复现原始故障场景。
func TestRenameTemplateRegionNoLongerProducesDuplicates(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "香港 01", Host: "hk01.example.com", Port: 443,
			Params: map[string]string{"uuid": "11111111-2222-3333-4444-555555555555"}},
		{Protocol: "vless", Name: "香港 02", Host: "hk02.example.com", Port: 443,
			Params: map[string]string{"uuid": "22222222-3333-4444-5555-666666666666"}},
		{Protocol: "vless", Name: "香港 03", Host: "hk03.example.com", Port: 443,
			Params: map[string]string{"uuid": "33333333-4444-5555-6666-777777777777"}},
	}
	// {region} 把三个香港节点全部重命名为「🇭🇰香港」
	rule := &model.ConversionRule{RenameTemplate: "{region}", DedupBy: "host_port", SortBy: "source"}
	shaped := ApplyRules(nodes, []*model.ConversionRule{rule}, "")

	collapsed := map[string]int{}
	for _, n := range shaped {
		collapsed[n.Name]++
	}
	if collapsed["🇭🇰香港"] != 3 {
		t.Fatalf("前置条件不成立：{region} 应把 3 个节点塌缩为同名，实际分布 %v", collapsed)
	}

	out, err := renderClash(shaped, true, defaultRenderProfile())
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if out.NodeCount != 3 {
		t.Fatalf("节点不应丢失: got %d want 3", out.NodeCount)
	}
	if out.Renamed != 2 {
		t.Errorf("应有 2 个节点因重名被加序号，实际 %d", out.Renamed)
	}
	// 三个节点在 proxies 里必须各自有唯一名字
	for _, want := range []string{"🇭🇰香港", "🇭🇰香港 2", "🇭🇰香港 3"} {
		if !strings.Contains(out.Content, "- name: "+want+"\n") {
			t.Errorf("缺少唯一化后的名称 %q:\n%s", want, out.Content)
		}
	}
}

// TestUniquifyProxyNames 覆盖唯一化本身，重点是「生成名与后续原始名撞车」。
func TestUniquifyProxyNames(t *testing.T) {
	cases := []struct {
		name    string
		in      []string
		want    []string
		renamed int
	}{
		{"无重名则原样", []string{"a", "b"}, []string{"a", "b"}, 0},
		{"两个同名", []string{"a", "a"}, []string{"a", "a 2"}, 1},
		{"三个同名", []string{"a", "a", "a"}, []string{"a", "a 2", "a 3"}, 2},
		{
			// 关键用例：第三个节点原本就叫「a 2」，那是它合法拥有的名字。
			// 第二个节点不能抢走它，否则会把第三个挤成「a 2 2」——
			// 一次重名引发一串连锁改名。只有真正重名的那一个该被改。
			"不得抢走后续节点合法拥有的名字",
			[]string{"a", "a", "a 2"},
			[]string{"a", "a 3", "a 2"},
			1,
		},
		{"多组同名互不干扰", []string{"a", "b", "a", "b"}, []string{"a", "b", "a 2", "b 2"}, 2},
	}
	for _, c := range cases {
		proxies := make([]clashProxy, 0, len(c.in))
		for _, n := range c.in {
			proxies = append(proxies, clashProxy{Name: n})
		}
		renamed := uniquifyProxyNames(proxies)

		var got []string
		for _, p := range proxies {
			got = append(got, p.Name)
		}
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
		if renamed != c.renamed {
			t.Errorf("%s: 改名计数 got %d want %d", c.name, renamed, c.renamed)
		}
		// 无论如何，结果里不能有重名
		seen := map[string]bool{}
		for _, n := range got {
			if seen[n] {
				t.Errorf("%s: 唯一化后仍有重名 %q", c.name, n)
			}
			seen[n] = true
		}
	}
}

// TestUniquifyProxyNamesLargeDuplicates 验证海量重名节点下的性能与正确性（确保平摊 O(N)）。
func TestUniquifyProxyNamesLargeDuplicates(t *testing.T) {
	count := 2000
	proxies := make([]clashProxy, count)
	for i := range proxies {
		proxies[i] = clashProxy{Name: "香港"}
	}
	renamed := uniquifyProxyNames(proxies)
	if renamed != count-1 {
		t.Errorf("got %d renamed, want %d", renamed, count-1)
	}
	seen := make(map[string]struct{}, count)
	for _, p := range proxies {
		if _, dup := seen[p.Name]; dup {
			t.Fatalf("唯一化后仍有重名: %q", p.Name)
		}
		seen[p.Name] = struct{}{}
	}
}

// TestUniquifyProxyNamesAvoidsGroupNameCollision 验证节点名与预置组名冲突时改名为「组名 2」。
func TestUniquifyProxyNamesAvoidsGroupNameCollision(t *testing.T) {
	proxies := []clashProxy{
		{Name: "港区"},
		{Name: "日本"},
	}
	renamed := uniquifyProxyNames(proxies, "港区")
	if renamed != 1 {
		t.Fatalf("预期 1 个节点改名，实际 %d", renamed)
	}
	if proxies[0].Name != "港区 2" {
		t.Errorf("港区节点未改名为港区 2，实际为: %q", proxies[0].Name)
	}
	if proxies[1].Name != "日本" {
		t.Errorf("日本节点不应被改动，实际为: %q", proxies[1].Name)
	}
}

// okProxies / okGroups 构造一份合法配置，供各否定用例做最小改动。
func okProxies() []clashProxy {
	return []clashProxy{
		{Name: "节点A", Type: "trojan", Server: "a.example.com", Port: 443, Password: "pw"},
		{Name: "节点B", Type: "trojan", Server: "b.example.com", Port: 443, Password: "pw"},
	}
}

func okGroups() []clashGroup {
	return []clashGroup{
		{Name: "主组", Type: "select", Proxies: []string{"自动", "节点A", "节点B"}},
		{Name: "自动", Type: "url-test", Proxies: []string{"节点A", "节点B"}},
	}
}

func TestValidateClashConfigAcceptsValidConfig(t *testing.T) {
	if err := validateClashConfig(okProxies(), okGroups(), []string{"MATCH,主组"}); err != nil {
		t.Fatalf("合法配置被误拒: %v", err)
	}
}

// TestValidateClashConfigRejectsBrokenReferences 逐一验证每类引用缺陷都被拦住。
// 每一类都会让 Clash 拒绝加载整份配置。
func TestValidateClashConfigRejectsBrokenReferences(t *testing.T) {
	cases := []struct {
		name     string
		proxies  []clashProxy
		groups   []clashGroup
		rules    []string
		wantHint string
	}{
		{
			name:     "proxy 重名",
			proxies:  []clashProxy{{Name: "同名"}, {Name: "同名"}},
			groups:   []clashGroup{{Name: "主组", Type: "select", Proxies: []string{"同名"}}},
			rules:    []string{"MATCH,主组"},
			wantHint: "重名",
		},
		{
			name:     "proxy 未命名",
			proxies:  []clashProxy{{Name: "", Server: "a.example.com", Port: 443}},
			groups:   []clashGroup{{Name: "主组", Type: "select", Proxies: []string{"DIRECT"}}},
			rules:    []string{"MATCH,主组"},
			wantHint: "未命名",
		},
		{
			name:    "策略组重名",
			proxies: okProxies(),
			groups: []clashGroup{
				{Name: "主组", Type: "select", Proxies: []string{"节点A"}},
				{Name: "主组", Type: "select", Proxies: []string{"节点B"}},
			},
			rules:    []string{"MATCH,主组"},
			wantHint: "策略组重名",
		},
		{
			name:     "组名用了内置策略",
			proxies:  okProxies(),
			groups:   []clashGroup{{Name: "DIRECT", Type: "select", Proxies: []string{"节点A"}}},
			rules:    []string{"MATCH,DIRECT"},
			wantHint: "内置策略冲突",
		},
		{
			name:     "组名与 proxy 同名",
			proxies:  okProxies(),
			groups:   []clashGroup{{Name: "节点A", Type: "select", Proxies: []string{"节点B"}}},
			rules:    []string{"MATCH,节点A"},
			wantHint: "歧义",
		},
		{
			name:     "策略组为空",
			proxies:  okProxies(),
			groups:   []clashGroup{{Name: "主组", Type: "select", Proxies: []string{}}},
			rules:    []string{"MATCH,主组"},
			wantHint: "为空",
		},
		{
			name:     "组成员不存在",
			proxies:  okProxies(),
			groups:   []clashGroup{{Name: "主组", Type: "select", Proxies: []string{"幽灵节点"}}},
			rules:    []string{"MATCH,主组"},
			wantHint: "既不是 proxy",
		},
		{
			name:    "组引用成环",
			proxies: okProxies(),
			groups: []clashGroup{
				{Name: "甲", Type: "select", Proxies: []string{"乙"}},
				{Name: "乙", Type: "select", Proxies: []string{"甲"}},
			},
			rules:    []string{"MATCH,甲"},
			wantHint: "成环",
		},
		{
			name:     "规则目标不存在",
			proxies:  okProxies(),
			groups:   okGroups(),
			rules:    []string{"MATCH,不存在的组"},
			wantHint: "不存在",
		},
		{
			name:     "规则解析不出目标",
			proxies:  okProxies(),
			groups:   okGroups(),
			rules:    []string{"MATCH"},
			wantHint: "解析不出",
		},
		{
			name: "dialer-proxy 指向自身",
			proxies: []clashProxy{
				{Name: "节点A", Server: "1.1.1.1", Port: 443, DialerProxy: "节点A"},
				{Name: "节点B", Server: "2.2.2.2", Port: 443},
			},
			groups:   okGroups(),
			rules:    []string{"MATCH,主组"},
			wantHint: "不能指向自身",
		},
		{
			name: "dialer-proxy 目标不存在",
			proxies: []clashProxy{
				{Name: "节点A", Server: "1.1.1.1", Port: 443, DialerProxy: "前置-机场"},
				{Name: "节点B", Server: "2.2.2.2", Port: 443},
			},
			groups:   okGroups(),
			rules:    []string{"MATCH,主组"},
			wantHint: "既不是已声明的 proxy 也不是策略组",
		},
	}

	for _, c := range cases {
		err := validateClashConfig(c.proxies, c.groups, c.rules)
		if err == nil {
			t.Errorf("%s: 应被拒绝但通过了校验", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.wantHint) {
			t.Errorf("%s: 错误信息应含 %q，实际为 %q", c.name, c.wantHint, err.Error())
		}
	}
}

// TestValidateClashConfigAcceptsReservedTargets 内置策略无需定义即可被引用。
func TestValidateClashConfigAcceptsReservedTargets(t *testing.T) {
	groups := []clashGroup{{Name: "主组", Type: "select", Proxies: []string{"节点A", "DIRECT", "REJECT"}}}
	rules := []string{"DOMAIN-SUFFIX,ads.example.com,REJECT", "GEOIP,CN,DIRECT", "MATCH,主组"}
	if err := validateClashConfig(okProxies(), groups, rules); err != nil {
		t.Fatalf("内置策略应被放行: %v", err)
	}
}

func TestClashRuleTarget(t *testing.T) {
	cases := []struct{ rule, want string }{
		{"MATCH,主组", "主组"},
		{"DOMAIN-SUFFIX,google.com,主组", "主组"},
		{"RULE-SET,geosite-cn,DIRECT", "DIRECT"},
		// 末尾修饰符必须被跳过，否则目标会被当成 no-resolve
		{"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve", "DIRECT"},
		{"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve,src", "DIRECT"},
		{"MATCH", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := clashRuleTarget(c.rule); got != c.want {
			t.Errorf("clashRuleTarget(%q) = %q, want %q", c.rule, got, c.want)
		}
	}
}

// TestAssertParseableYAML 验证渲染后自检能抓住结构损坏。
//
// 这道守卫存在的理由：手写输出器（以及后续的用户模板）引入的结构错误
// 在发布前完全无法察觉——只会表现为客户端静默显示零节点。
func TestAssertParseableYAML(t *testing.T) {
	if err := assertParseableYAML(""); err != nil {
		t.Errorf("空内容是零节点的既有语义，不应报错: %v", err)
	}

	out, err := renderClash(okNodes(), true, defaultRenderProfile())
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if err := assertParseableYAML(out.Content); err != nil {
		t.Errorf("正常渲染结果应通过自检: %v", err)
	}

	if err := assertParseableYAML("proxies:\n  - name: [未闭合\n"); err == nil {
		t.Error("非法 YAML 应被自检拦住")
	}
	if err := assertParseableYAML("rules:\n  - MATCH,主组\n"); err == nil {
		t.Error("缺少 proxies 段应被自检拦住")
	}
}

func okNodes() []model.ProxyNode {
	return []model.ProxyNode{
		{Protocol: "vless", Name: "🇭🇰 香港 01", Host: "hk01.example.com", Port: 443,
			Params: map[string]string{"uuid": "11111111-2222-3333-4444-555555555555"}},
	}
}

// TestRenderClashValidatesEveryRender 确认断言确实接在渲染路径上，
// 而不是只存在于单元测试里。
func TestRenderClashValidatesEveryRender(t *testing.T) {
	// 构造 100 个同名节点：唯一化若失效，validateClashConfig 会直接报错，
	// 从而把「渲染路径未接断言」也一并暴露出来。
	var nodes []model.ProxyNode
	for i := 0; i < 100; i++ {
		nodes = append(nodes, model.ProxyNode{
			Protocol: "trojan", Name: "统一名字", Host: "h.example.com", Port: 443 + i,
			Params: map[string]string{"password": "pw"},
		})
	}
	out, err := renderClash(nodes, true, defaultRenderProfile())
	if err != nil {
		t.Fatalf("渲染失败（断言未通过说明唯一化有漏）: %v", err)
	}
	if out.NodeCount != 100 {
		t.Errorf("节点不应丢失: got %d want 100", out.NodeCount)
	}
	if out.Renamed != 99 {
		t.Errorf("应有 99 个被改名: got %d", out.Renamed)
	}
}

// TestServeOutputWithCollapsingRenameStaysValid 走**真实服务路径**验证修复：
// 上游 → 取源 → 合并 → 规则链（{region} 塌缩重命名）→ 渲染 → 缓存 → 响应。
//
// 单独测 renderClash 不足以证明修好了：原始故障是用户配了一条
// rename_template 规则后，客户端拿到的订阅整份失效。必须从 ServeOutput
// 这一层断言产物可用。
func TestServeOutputWithCollapsingRenameStaysValid(t *testing.T) {
	f := newMgrFixture(t)
	url := f.newUpstream(t, b64Sub(
		"vless://u1@hk01.example.com:443#%E9%A6%99%E6%B8%AF%2001",
		"vless://u2@hk02.example.com:443#%E9%A6%99%E6%B8%AF%2002",
		"vless://u3@hk03.example.com:443#%E9%A6%99%E6%B8%AF%2003",
	))
	src := f.seedRemoteSource(t, "机场A", url, 0)

	// {region} 会把三个香港节点全部重命名为同一个名字
	rule := &model.ConversionRule{
		Name: "按地区重命名", RenameTemplate: "{region}",
		DedupBy: model.DedupByHostPort, SortBy: model.SortBySource,
	}
	if err := f.ruleRepo.Create(rule); err != nil {
		t.Fatalf("创建规则失败: %v", err)
	}

	out := &model.SubscriptionOutput{
		Name: "订阅", Token: "tok_rename_1", Format: model.OutputFormatClashMeta,
		SourceIDs: []string{src.ID}, RuleIDs: []string{rule.ID},
		CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}

	served, err := f.mgr.ServeOutput(context.Background(), out.ID, "")
	if err != nil {
		t.Fatalf("服务订阅失败: %v", err)
	}
	content := served.Content

	// proxy-groups 的条目同样以 "  - name: " 开头，必须先截出 proxies 段，
	// 否则组名会被当成节点名一起统计。
	proxiesSection := content
	if idx := strings.Index(content, "\nproxy-groups:"); idx >= 0 {
		proxiesSection = content[:idx]
	}

	// 1. 三个节点都在，没有因重名被丢弃
	if n := strings.Count(proxiesSection, "\n  - name: "); n != 3 {
		t.Errorf("proxies 应有 3 个条目，实际 %d:\n%s", n, content)
	}
	// 2. 没有重名——这是 mihomo 拒绝整份配置的直接原因
	names := map[string]int{}
	for _, line := range strings.Split(proxiesSection, "\n") {
		if strings.HasPrefix(line, "  - name: ") {
			names[strings.TrimPrefix(line, "  - name: ")]++
		}
	}
	for name, c := range names {
		if c > 1 {
			t.Errorf("proxies 出现重名 %q × %d —— 客户端会拒绝整份配置", name, c)
		}
	}
	// 3. 三个节点应得到可区分的名字，而不是被塌缩后随意合并
	for _, want := range []string{"🇭🇰香港", "🇭🇰香港 2", "🇭🇰香港 3"} {
		if names[want] != 1 {
			t.Errorf("缺少唯一化后的名称 %q，实际分布 %v", want, names)
		}
	}
	// 4. 整份配置可被 YAML 解析，且规则目标存在
	if err := assertParseableYAML(content); err != nil {
		t.Errorf("服务出去的内容结构非法: %v", err)
	}
	if !strings.Contains(content, "- MATCH,"+clashGroupMain) {
		t.Errorf("缺少 MATCH 规则:\n%s", content)
	}
}
