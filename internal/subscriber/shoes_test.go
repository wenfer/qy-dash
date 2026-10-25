package subscriber

import (
	"strings"
	"testing"

	"qy-xray/internal/model"
	"gopkg.in/yaml.v3"
)

// ============================================================
// shoes 对等渲染测试
//
// 核心验收项：
//   1. 输出为合法的 YAML 数组，各段结构自洽。
//   2. 策略组类型正确映射（select → selector，url-test → url-test，
//      load-balance → round-robin，fallback → url-test 降级并告警）。
//   3. 分流规则正确翻译为 shoes 的 masks 谓词与 action/client_chain。
//   4. 空组能自动填入 direct 兜底，不合法或未声明目标能被调和或拦截。
// ============================================================

func shoesTestNodes() []model.ProxyNode {
	return []model.ProxyNode{
		{
			Protocol: "vless",
			Name:     "🇭🇰 香港 01",
			Host:     "hk01.example.com",
			Port:     443,
			Params: map[string]string{
				"uuid":     "uuid-hk-01",
				"security": "reality",
				"pbk":      "pubkey-reality",
				"sid":      "ab12",
				"sni":      "itunes.apple.com",
				"flow":     "xtls-rprx-vision",
			},
		},
		{
			Protocol: "vless",
			Name:     "🇭🇰 香港 02",
			Host:     "hk02.example.com",
			Port:     443,
			Params: map[string]string{
				"uuid":     "uuid-hk-02",
				"security": "tls",
				"sni":      "hk02.example.com",
				"type":     "ws",
				"path":     "/vless-ws",
				"host":     "hk02.example.com",
			},
		},
		{
			Protocol: "vmess",
			Name:     "🇯🇵 日本 03",
			Host:     "jp03.example.com",
			Port:     443,
			Params: map[string]string{
				"uuid":     "uuid-jp-03",
				"security": "tls",
				"sni":      "jp03.example.com",
				"scy":      "auto",
			},
		},
		{
			Protocol: "trojan",
			Name:     "🇺🇸 美国 04",
			Host:     "us04.example.com",
			Port:     443,
			Params: map[string]string{
				"password": "pw-us",
				"sni":      "us04.example.com",
			},
		},
		{
			Protocol: "ss",
			Name:     "🇸🇬 新加坡 05",
			Host:     "sg05.example.com",
			Port:     8388,
			Params: map[string]string{
				"method":   "2022-blake3-aes-128-gcm",
				"password": "secret-password",
			},
		},
		{
			Protocol: "hysteria2",
			Name:     "🇩🇪 德国 06",
			Host:     "de06.example.com",
			Port:     8443,
			Params: map[string]string{
				"password": "hy2-password",
			},
		},
	}
}

func renderShoesForTest(t *testing.T, profile *RenderProfile) (*RenderedOutput, []map[string]any) {
	t.Helper()
	out, err := RenderWithProfile(shoesTestNodes(), model.OutputFormatShoes, profile)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if out.Content == "" {
		t.Fatalf("输出为空（应有 5 个节点可转换）")
	}
	if err := assertParseableShoesYAML(out.Content); err != nil {
		t.Fatalf("输出不是合法 YAML: %v\n---\n%s", err, out.Content)
	}

	var parsed []map[string]any
	if err := yaml.Unmarshal([]byte(out.Content), &parsed); err != nil {
		t.Fatalf("YAML 反序列化失败: %v", err)
	}
	return out, parsed
}

func TestShoesDefaultShape(t *testing.T) {
	out, parsed := renderShoesForTest(t, nil)

	// 5 个可支持节点 + 2 个策略组 (proxy / auto) + 1 个本地入站 server = 8 个项
	// (hysteria2 应跳过)
	if out.Skipped != 1 {
		t.Errorf("hysteria2 应跳过，实际 skipped=%d", out.Skipped)
	}
	if out.NodeCount != 5 {
		t.Errorf("可用节点数应为 5，实际 %d", out.NodeCount)
	}

	var clientGroups []string
	var hasServer bool
	for _, item := range parsed {
		if cg, ok := item["client_group"].(string); ok {
			clientGroups = append(clientGroups, cg)
		}
		if addr, ok := item["address"].(string); ok && addr == "127.0.0.1:1080" {
			hasServer = true
			rules, ok := item["rules"].([]any)
			if !ok || len(rules) != 1 {
				t.Fatalf("入站应有一条 MATCH 兜底规则，实际 rules=%v", item["rules"])
			}
			rule0, ok := rules[0].(map[string]any)
			if !ok {
				t.Fatalf("规则格式非法: %v", rules[0])
			}
			if rule0["masks"] != "0.0.0.0/0" {
				t.Errorf("MATCH masks 应为 0.0.0.0/0，实际 %v", rule0["masks"])
			}
			if rule0["action"] != "allow" || rule0["client_chain"] != "proxy" {
				t.Errorf("MATCH 动作应为 allow 走 proxy，实际 action=%v, client_chain=%v", rule0["action"], rule0["client_chain"])
			}
		}
	}

	if !hasServer {
		t.Errorf("未找到本地 127.0.0.1:1080 入站监听器配置")
	}

	// 确认包含 proxy 与 auto 组，以及 5 个节点
	expectedGroups := map[string]bool{
		"proxy": false,
		"auto":  false,
		"🇭🇰 香港 01": false,
		"🇭🇰 香港 02": false,
		"🇯🇵 日本 03": false,
		"🇺🇸 美国 04": false,
		"🇸🇬 新加坡 05": false,
	}
	for _, cg := range clientGroups {
		if _, ok := expectedGroups[cg]; ok {
			expectedGroups[cg] = true
		}
	}
	for name, found := range expectedGroups {
		if !found {
			t.Errorf("未找到预期的 client_group %q", name)
		}
	}
}

func TestShoesCustomGroupsAndTypes(t *testing.T) {
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "🚀 主选", Type: "select", Members: []string{"♻️ 自动", "⚖️ 负载"}},
			{Name: "♻️ 自动", Type: "url-test", Selector: allNodesSelector(), Interval: 300, Tolerance: 60},
			{Name: "⚖️ 负载", Type: "load-balance", Selector: allNodesSelector()},
			{Name: "🛡️ 备用", Type: "fallback", Selector: allNodesSelector()},
		},
		Rules: []string{"MATCH,🚀 主选"},
	}

	out, parsed := renderShoesForTest(t, profile)

	groupMap := map[string]map[string]any{}
	for _, item := range parsed {
		if cg, ok := item["client_group"].(string); ok {
			groupMap[cg] = item
		}
	}

	// 1. select 映射为 selector，且设置 default 为首个成员
	mainGroup := groupMap["🚀 主选"]
	if mainGroup == nil || mainGroup["type"] != "selector" {
		t.Fatalf("🚀 主选 组类型应为 selector，实际 %v", mainGroup)
	}
	if mainGroup["default"] != "♻️ 自动" {
		t.Errorf("selector default 应为 '♻️ 自动'，实际 %v", mainGroup["default"])
	}

	// 2. url-test 保留 url-test 且带 interval 与 tolerance
	autoGroup := groupMap["♻️ 自动"]
	if autoGroup == nil || autoGroup["type"] != "url-test" {
		t.Fatalf("♻️ 自动 组类型应为 url-test，实际 %v", autoGroup)
	}
	if autoGroup["interval"] != 300 || autoGroup["tolerance"] != 60 {
		t.Errorf("url-test 参数错误: interval=%v, tolerance=%v", autoGroup["interval"], autoGroup["tolerance"])
	}

	// 3. load-balance 映射为 round-robin
	lbGroup := groupMap["⚖️ 负载"]
	if lbGroup == nil || lbGroup["type"] != "round-robin" {
		t.Fatalf("⚖️ 负载 组类型应为 round-robin，实际 %v", lbGroup)
	}

	// 4. fallback 降级为 url-test 且发出告警
	fbGroup := groupMap["🛡️ 备用"]
	if fbGroup == nil || fbGroup["type"] != "url-test" {
		t.Fatalf("🛡️ 备用 组类型应降级为 url-test，实际 %v", fbGroup)
	}
	hasFallbackWarning := false
	for _, w := range out.Warnings {
		if strings.Contains(w, "fallback") && strings.Contains(w, "降级") {
			hasFallbackWarning = true
			break
		}
	}
	if !hasFallbackWarning {
		t.Errorf("fallback 降级未发出告警")
	}
}

func TestShoesEmptyGroupDirectFallback(t *testing.T) {
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "空组", Type: "select", Selector: regionSelector("NONE")},
		},
		Rules: []string{"MATCH,空组"},
	}

	out, parsed := renderShoesForTest(t, profile)

	var emptyGroup map[string]any
	for _, item := range parsed {
		if item["client_group"] == "空组" {
			emptyGroup = item
			break
		}
	}
	if emptyGroup == nil {
		t.Fatalf("未找到空组")
	}
	proxies, ok := emptyGroup["client_proxies"].([]any)
	if !ok || len(proxies) != 1 || proxies[0] != "direct" {
		t.Errorf("空组应自动填入 direct 兜底，实际 %v", emptyGroup["client_proxies"])
	}

	hasWarning := false
	for _, w := range out.Warnings {
		if strings.Contains(w, "空组") && strings.Contains(w, "direct 兜底") {
			hasWarning = true
			break
		}
	}
	if !hasWarning {
		t.Errorf("空组兜底未发出告警，warnings=%v", out.Warnings)
	}
}

func TestShoesRuleTranslation(t *testing.T) {
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "🚀 代理", Type: "select", Selector: allNodesSelector()},
		},
		Providers: []RuleProviderSpec{
			{Name: "reject-list", Path: "./rules/reject.yaml", Behavior: "domain"},
		},
		Rules: []string{
			"DOMAIN,exact.com,🚀 代理",
			"DOMAIN-SUFFIX,google.com,🚀 代理",
			"DOMAIN-KEYWORD,keyword,🚀 代理",
			"DOMAIN-REGEX,^.*\\.google\\.com$,🚀 代理",
			"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
			"IP-CIDR6,2001:db8::/32,DIRECT",
			"DST-PORT,443,🚀 代理",
			"DST-PORT,8000-9000,🚀 代理",
			"RULE-SET,reject-list,REJECT",
			"RULE-SET,unknown-provider,REJECT", // 未声明，应被忽略
			"GEOIP,CN,DIRECT",                 // 无规则集，应被忽略并告警
			"GEOSITE,category-ads-all,REJECT",  // 无规则集，应被忽略并告警
			"SRC-IP-CIDR,10.0.0.0/8,DIRECT",   // 不支持，应被忽略并告警
			"MATCH,🚀 代理",
			"DOMAIN,dead.com,🚀 代理",           // MATCH 之后，应被忽略并告警
		},
	}

	out, parsed := renderShoesForTest(t, profile)

	var server map[string]any
	for _, item := range parsed {
		if item["address"] == "127.0.0.1:1080" {
			server = item
			break
		}
	}
	if server == nil {
		t.Fatalf("未找到 server 段")
	}

	rules, ok := server["rules"].([]any)
	if !ok {
		t.Fatalf("server.rules 格式错误")
	}

	// 验证规则数量：
	// 有效：DOMAIN(1) + DOMAIN-SUFFIX(1) + DOMAIN-KEYWORD(1) + DOMAIN-REGEX(1) +
	// IP-CIDR(1) + IP-CIDR6(1) + DST-PORT(443)(1) + DST-PORT(8000-9000)(1) +
	// RULE-SET(reject-list)(1) + MATCH(1) = 10 条
	if len(rules) != 10 {
		t.Fatalf("应保留 10 条规则，实际 %d 条:\n%v", len(rules), rules)
	}

	// 逐条断言关键属性
	r0 := rules[0].(map[string]any) // DOMAIN
	masks0 := r0["masks"].(map[string]any)
	if domain, ok := masks0["domain"].([]any); !ok || domain[0] != "exact.com" {
		t.Errorf("DOMAIN 翻译错误: %v", masks0)
	}
	if r0["client_chain"] != "🚀 代理" || r0["action"] != "allow" {
		t.Errorf("DOMAIN 动作错误: %v", r0)
	}

	r1 := rules[1].(map[string]any) // DOMAIN-SUFFIX
	masks1 := r1["masks"].(map[string]any)
	if suffix, ok := masks1["domain_suffix"].([]any); !ok || suffix[0] != "google.com" {
		t.Errorf("DOMAIN-SUFFIX 翻译错误: %v", masks1)
	}

	r4 := rules[4].(map[string]any) // IP-CIDR with no-resolve
	masks4 := r4["masks"].(map[string]any)
	if cidr, ok := masks4["ip_cidr"].([]any); !ok || cidr[0] != "192.168.0.0/16" {
		t.Errorf("IP-CIDR 翻译错误: %v", masks4)
	}
	if r4["no_resolve"] != true {
		t.Errorf("no-resolve 修饰符未生效: %v", r4)
	}
	if r4["client_chain"] != "direct" {
		t.Errorf("DIRECT 目标应映射为 client_chain: direct，实际 %v", r4["client_chain"])
	}

	r7 := rules[7].(map[string]any) // DST-PORT 8000-9000
	masks7 := r7["masks"].(map[string]any)
	if portRange, ok := masks7["destination_port_range"].([]any); !ok || portRange[0] != "8000:9000" {
		t.Errorf("DST-PORT 区间翻译错误（应为 8000:9000）: %v", masks7)
	}

	r8 := rules[8].(map[string]any) // RULE-SET reject-list -> REJECT (block)
	masks8 := r8["masks"].(map[string]any)
	if rg, ok := masks8["rule_group"].(string); !ok || rg != "reject-list" {
		t.Errorf("RULE-SET 翻译错误: %v", masks8)
	}
	if r8["action"] != "block" {
		t.Errorf("REJECT 目标应映射为 action: block，实际 %v", r8["action"])
	}

	r9 := rules[9].(map[string]any) // MATCH
	if r9["masks"] != "0.0.0.0/0" || r9["client_chain"] != "🚀 代理" {
		t.Errorf("MATCH 翻译错误: %v", r9)
	}

	// 告警检查：GEOIP/GEOSITE/SRC-IP/死规则等必须有警告
	warnText := strings.Join(out.Warnings, " | ")
	for _, expected := range []string{"GEOIP", "GEOSITE", "SRC-IP-CIDR", "unknown-provider", "MATCH 之后"} {
		if !strings.Contains(warnText, expected) {
			t.Errorf("缺少针对 %q 的告警，实际告警: %s", expected, warnText)
		}
	}
}

func TestShoesNodeDetails(t *testing.T) {
	profile := &RenderProfile{
		Groups: []ProxyGroupSpec{
			{Name: "proxy", Type: "select", Selector: allNodesSelector()},
		},
		Rules: []string{"MATCH,proxy"},
	}

	_, parsed := renderShoesForTest(t, profile)

	nodeMap := map[string]map[string]any{}
	for _, item := range parsed {
		if cg, ok := item["client_group"].(string); ok {
			nodeMap[cg] = item
		}
	}

	// 1. VLESS Reality 节点
	hk01Group := nodeMap["🇭🇰 香港 01"]
	if hk01Group == nil {
		t.Fatalf("未找到 🇭🇰 香港 01 节点")
	}
	proxies := hk01Group["client_proxies"].([]any)
	proxy0 := proxies[0].(map[string]any)
	if proxy0["address"] != "hk01.example.com:443" {
		t.Errorf("地址错误: %v", proxy0["address"])
	}
	proto0 := proxy0["protocol"].(map[string]any)
	if proto0["type"] != "reality" || proto0["public_key"] != "pubkey-reality" || proto0["vision"] != true {
		t.Errorf("Reality 协议配置错误: %v", proto0)
	}
	inner0 := proto0["protocol"].(map[string]any)
	if inner0["type"] != "vless" || inner0["user_id"] != "uuid-hk-01" || inner0["vision"] != true {
		t.Errorf("内层 VLESS 错误: %v", inner0)
	}

	// 2. VLESS WS + TLS 节点
	hk02Group := nodeMap["🇭🇰 香港 02"]
	p02 := hk02Group["client_proxies"].([]any)[0].(map[string]any)
	tls02 := p02["protocol"].(map[string]any)
	if tls02["type"] != "tls" || tls02["sni_hostname"] != "hk02.example.com" {
		t.Errorf("TLS 外层错误: %v", tls02)
	}
	ws02 := tls02["protocol"].(map[string]any)
	if ws02["type"] != "websocket" || ws02["matching_path"] != "/vless-ws" {
		t.Errorf("WS 传输层错误: %v", ws02)
	}
	vless02 := ws02["protocol"].(map[string]any)
	if vless02["type"] != "vless" || vless02["user_id"] != "uuid-hk-02" {
		t.Errorf("VLESS 核心层错误: %v", vless02)
	}

	// 3. VMess 节点
	jp03Group := nodeMap["🇯🇵 日本 03"]
	p03 := jp03Group["client_proxies"].([]any)[0].(map[string]any)
	tls03 := p03["protocol"].(map[string]any)
	vmess03 := tls03["protocol"].(map[string]any)
	if vmess03["type"] != "vmess" || vmess03["user_id"] != "uuid-jp-03" {
		t.Errorf("VMess 节点错误: %v", vmess03)
	}

	// 4. Trojan 节点
	us04Group := nodeMap["🇺🇸 美国 04"]
	p04 := us04Group["client_proxies"].([]any)[0].(map[string]any)
	tls04 := p04["protocol"].(map[string]any)
	trojan04 := tls04["protocol"].(map[string]any)
	if trojan04["type"] != "trojan" || trojan04["password"] != "pw-us" {
		t.Errorf("Trojan 节点错误: %v", trojan04)
	}

	// 5. Shadowsocks 节点
	sg05Group := nodeMap["🇸🇬 新加坡 05"]
	p05 := sg05Group["client_proxies"].([]any)[0].(map[string]any)
	ss05 := p05["protocol"].(map[string]any)
	if ss05["type"] != "shadowsocks" || ss05["cipher"] != "2022-blake3-aes-128-gcm" || ss05["password"] != "secret-password" {
		t.Errorf("Shadowsocks 节点错误: %v", ss05)
	}
}
