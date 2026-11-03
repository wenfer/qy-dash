package subscriber

import (
	"strings"
	"testing"

	"qy-xray/internal/model"
)

// ============================================================
// 分流规则与规则集测试
//
// 校验的分寸是重点：结构性错误必须硬拒（否则客户端拒绝加载整份配置，
// 用户只看到节点全空），未识别的规则类型只能告警（mihomo 持续新增类型，
// 当白名单用会在内核升级后误判合法配置）。
// ============================================================

func TestParseClashRule(t *testing.T) {
	cases := []struct {
		raw                   string
		wantType, wantPayload string
		wantTarget            string
		wantModifiers         string
		wantErr               bool
	}{
		{raw: "MATCH,主组", wantType: "MATCH", wantTarget: "主组"},
		{raw: "DOMAIN-SUFFIX,google.com,主组", wantType: "DOMAIN-SUFFIX", wantPayload: "google.com", wantTarget: "主组"},
		{raw: "GEOIP,CN,DIRECT,no-resolve", wantType: "GEOIP", wantPayload: "CN", wantTarget: "DIRECT", wantModifiers: "no-resolve"},
		{raw: "IP-CIDR,10.0.0.0/8,DIRECT,no-resolve,src", wantType: "IP-CIDR", wantPayload: "10.0.0.0/8", wantTarget: "DIRECT", wantModifiers: "no-resolve,src"},
		// 小写类型应被归一
		{raw: "domain-suffix,a.com,X", wantType: "DOMAIN-SUFFIX", wantPayload: "a.com", wantTarget: "X"},
		// 两侧空白应被裁掉
		{raw: " MATCH , 主组 ", wantType: "MATCH", wantTarget: "主组"},
		{raw: "MATCH", wantErr: true},
		{raw: "", wantErr: true},
		{raw: "   ", wantErr: true},
		{raw: "MATCH,", wantErr: true},
		// 只有修饰符、没有真正的目标
		{raw: "GEOIP,no-resolve", wantErr: true},
	}

	for _, c := range cases {
		got, err := parseClashRule(c.raw)
		if c.wantErr {
			if err == nil {
				t.Errorf("parseClashRule(%q) 应报错，实际得到 %+v", c.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseClashRule(%q) 不该报错: %v", c.raw, err)
			continue
		}
		if got.Type != c.wantType || got.Payload != c.wantPayload || got.Target != c.wantTarget {
			t.Errorf("parseClashRule(%q) = {%s|%s|%s}, want {%s|%s|%s}",
				c.raw, got.Type, got.Payload, got.Target, c.wantType, c.wantPayload, c.wantTarget)
		}
		if strings.Join(got.Modifiers, ",") != c.wantModifiers {
			t.Errorf("parseClashRule(%q) 修饰符 = %v, want %q", c.raw, got.Modifiers, c.wantModifiers)
		}
	}
}

// TestClashRuleTargetSharesParser clashRuleTarget 必须与解析器同源。
// 两处各自切分规则格式，迟早会在修饰符或含逗号载荷上产生分歧。
func TestClashRuleTargetSharesParser(t *testing.T) {
	cases := []string{
		"MATCH,主组",
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
		"GEOIP,CN,DIRECT",
	}
	for _, raw := range cases {
		parsed, err := parseClashRule(raw)
		if err != nil {
			t.Fatalf("解析失败: %v", err)
		}
		if got := clashRuleTarget(raw); got != parsed.Target {
			t.Errorf("clashRuleTarget(%q)=%q 与解析器的 %q 不一致", raw, got, parsed.Target)
		}
	}
}

func TestValidateProfileRulesRejectsStructuralErrors(t *testing.T) {
	providers := map[string]struct{}{"geosite-cn": {}}

	cases := []struct {
		name     string
		rules    []string
		wantHint string
	}{
		{"MATCH 带了载荷", []string{"MATCH,google.com,主组"}, "不接受载荷"},
		{"缺载荷", []string{"DOMAIN-SUFFIX,主组"}, "缺少载荷"},
		{"CIDR 非法", []string{"IP-CIDR,10.0.0.0,主组"}, "CIDR"},
		{"端口非法", []string{"DST-PORT,99999,主组"}, "端口"},
		{"端口不是数字", []string{"SRC-PORT,abc,主组"}, "端口"},
		{"ASN 不是整数", []string{"IP-ASN,abc,主组"}, "整数"},
		{"正则非法", []string{"DOMAIN-REGEX,([,主组"}, "正则"},
		{"RULE-SET 引用未定义的规则集", []string{"RULE-SET,不存在的集,主组"}, "未定义的规则集"},
		{"规则结构残缺", []string{"MATCH"}, "两段"},
		{"完全重复的规则", []string{"DOMAIN-SUFFIX,google.com,主组", "DOMAIN-SUFFIX,google.com,主组"}, "完全重复"},
		{"别名导致的重复规则", []string{"DOMAIN-SUFFIX,google.com,DIRECT", "DOMAIN-SUFFIX,google.com,直连"}, "完全重复"},
	}

	for _, c := range cases {
		_, err := validateProfileRules(c.rules, providers)
		if err == nil {
			t.Errorf("%s: 应被拒绝", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.wantHint) {
			t.Errorf("%s: 错误信息应含 %q，实际 %q", c.name, c.wantHint, err.Error())
		}
	}
}

func TestValidateProfileRulesAcceptsValid(t *testing.T) {
	providers := map[string]struct{}{"geosite-cn": {}}
	rules := []string{
		"DOMAIN-SUFFIX,google.com,主组",
		"DOMAIN-KEYWORD,ads,REJECT",
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
		"IP-CIDR6,::1/128,DIRECT",
		"DST-PORT,443,主组",
		"SRC-PORT,1000-2000,DIRECT",
		"IP-ASN,13335,主组",
		"RULE-SET,geosite-cn,DIRECT",
		"PROCESS-NAME,chrome.exe,主组",
		"MATCH,主组",
	}
	warnings, err := validateProfileRules(rules, providers)
	if err != nil {
		t.Fatalf("合法规则被拒: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("合法规则不该有告警: %v", warnings)
	}
}

// TestValidateProfileRulesWarnsNotRejects 未识别类型与 MATCH 位置只告警。
//
// mihomo 在持续新增规则类型，把类型表当白名单会在内核升级后把用户的合法
// 配置判成错误。但拼错 DOMAIN-SUFIX 也走这条路，所以文案必须提示两种可能。
func TestValidateProfileRulesWarnsNotRejects(t *testing.T) {
	t.Run("未识别的类型只告警", func(t *testing.T) {
		warnings, err := validateProfileRules([]string{"SOME-FUTURE-TYPE,x,主组"}, nil)
		if err != nil {
			t.Fatalf("不该硬拒未识别类型（可能是新版内核特性）: %v", err)
		}
		if len(warnings) == 0 {
			t.Error("必须告警，否则拼写错误会静默不生效")
		}
		if !strings.Contains(warnings[0], "拼写") {
			t.Errorf("告警文案应提示可能是拼写错误: %q", warnings[0])
		}
	})

	t.Run("MATCH 不在末尾只告警", func(t *testing.T) {
		warnings, err := validateProfileRules([]string{
			"MATCH,主组",
			"DOMAIN-SUFFIX,google.com,主组",
		}, nil)
		if err != nil {
			t.Fatalf("不该硬拒: %v", err)
		}
		if len(warnings) == 0 {
			t.Error("MATCH 之后的规则永不生效，必须告警")
		}
	})

	t.Run("匹配条件相同但目标不同只告警", func(t *testing.T) {
		warnings, err := validateProfileRules([]string{
			"DOMAIN-SUFFIX,google.com,主组",
			"DOMAIN-SUFFIX,google.com,DIRECT",
		}, nil)
		if err != nil {
			t.Fatalf("不该硬拒: %v", err)
		}
		if len(warnings) == 0 || !strings.Contains(warnings[0], "匹配条件相同") {
			t.Errorf("应该对相同前置条件的规则产生告警: %v", warnings)
		}
	})
}

func TestDowngradeRulesForStandardClash(t *testing.T) {
	in := []string{
		"DOMAIN-SUFFIX,google.com,主组", // 标准类型，保留
		"GEOSITE,google,主组",           // Meta 专有类型，丢弃
		"DOMAIN-REGEX,^ads\\.,REJECT", // Meta 专有类型，丢弃
		"IP-ASN,13335,主组",             // Meta 专有类型，丢弃
		"DOMAIN,a.com,PASS",           // Meta 专有目标，降级为 DIRECT
		"DOMAIN,b.com,REJECT-DROP",    // Meta 专有目标，降级为 REJECT
		"MATCH,主组",
	}
	out, warnings := downgradeRulesForStandardClash(in)

	joined := strings.Join(out, "\n")
	for _, gone := range []string{"GEOSITE", "DOMAIN-REGEX", "IP-ASN"} {
		if strings.Contains(joined, gone) {
			t.Errorf("Meta 专有类型 %s 应被丢弃:\n%s", gone, joined)
		}
	}
	if !strings.Contains(joined, "DOMAIN,a.com,DIRECT") {
		t.Errorf("PASS 应降级为 DIRECT:\n%s", joined)
	}
	if !strings.Contains(joined, "DOMAIN,b.com,REJECT") || strings.Contains(joined, "REJECT-DROP") {
		t.Errorf("REJECT-DROP 应降级为 REJECT:\n%s", joined)
	}
	if !strings.Contains(joined, "DOMAIN-SUFFIX,google.com,主组") {
		t.Errorf("标准类型不该被动:\n%s", joined)
	}
	// 每一条改动都必须有告警——降级改变了分流结果
	if len(warnings) != 5 {
		t.Errorf("应有 5 条告警（3 丢弃 + 2 降级），实际 %d: %v", len(warnings), warnings)
	}

	t.Run("降级时保留修饰符", func(t *testing.T) {
		r, _ := downgradeRulesForStandardClash([]string{"IP-CIDR,10.0.0.0/8,PASS,no-resolve"})
		if len(r) != 1 || r[0] != "IP-CIDR,10.0.0.0/8,DIRECT,no-resolve" {
			t.Errorf("降级后修饰符丢失: %v", r)
		}
	})
}

func TestCompileRuleProviderDefaults(t *testing.T) {
	spec := compileRuleProvider(model.RuleProviderDef{Name: "GeoSite CN", URL: "https://x/cn.yaml"})

	// lazy 必须默认开启：非 lazy 且 URL 不可达会让整个客户端起不来
	if !spec.Lazy {
		t.Error("lazy 必须默认为 true")
	}
	if spec.Type != "http" || spec.Behavior != "classical" || spec.Format != "yaml" {
		t.Errorf("默认值不对: %+v", spec)
	}
	if spec.Interval != 86400 {
		t.Errorf("默认刷新间隔应为一天，实际 %d", spec.Interval)
	}
	// path 必填（mihomo 要求），且名字要被收敛成安全文件名
	if spec.Path != "./ruleset/geosite-cn.yaml" {
		t.Errorf("自动生成的 path 不对: %q", spec.Path)
	}

	// 显式关闭 lazy 要被尊重
	off := false
	if compileRuleProvider(model.RuleProviderDef{Name: "x", Lazy: &off}).Lazy {
		t.Error("显式设为 false 应被尊重")
	}
}

// TestSanitizeProviderFileName 名字会被写进客户端配置的 path，由客户端在
// 本机创建文件——放过 ../ 就等于让一份订阅决定在用户磁盘上哪里写文件。
func TestSanitizeProviderFileName(t *testing.T) {
	cases := []struct{ in, want string }{
		{"geosite-cn", "geosite-cn"},
		{"GeoSite CN", "geosite-cn"},
		{"中文规则集", "ruleset"},
		{"../../etc/passwd", "etc-passwd"},
		{"a/b/c", "a-b-c"},
		{"", "ruleset"},
		{"...", "ruleset"},
	}
	for _, c := range cases {
		if got := sanitizeProviderFileName(c.in); got != c.want {
			t.Errorf("sanitizeProviderFileName(%q) = %q want %q", c.in, got, c.want)
		}
		// 无论输入什么，结果都不能含路径分隔符或上跳
		got := sanitizeProviderFileName(c.in)
		if strings.ContainsAny(got, "/\\") || strings.Contains(got, "..") {
			t.Errorf("sanitizeProviderFileName(%q) = %q 仍含路径穿越字符", c.in, got)
		}
	}
}

func TestPruneUnusedProviders(t *testing.T) {
	providers := []RuleProviderSpec{
		{Name: "用到的"}, {Name: "没用到的"},
	}
	rules := []string{"RULE-SET,用到的,主组", "MATCH,主组"}

	t.Run("meta 下剔除无人引用的", func(t *testing.T) {
		out, warnings := pruneUnusedProviders(providers, rules, true)
		if len(out) != 1 || out[0].Name != "用到的" {
			t.Errorf("应只保留被引用的，实际 %+v", out)
		}
		if len(warnings) != 1 {
			t.Errorf("剔除应告警，实际 %v", warnings)
		}
	})

	t.Run("标准 clash 下整批剔除", func(t *testing.T) {
		out, warnings := pruneUnusedProviders(providers, rules, false)
		if len(out) != 0 {
			t.Errorf("标准 Clash 不支持 rule-providers，应整批剔除，实际 %+v", out)
		}
		if len(warnings) != 1 {
			t.Errorf("应有一条总体告警，实际 %v", warnings)
		}
	})

	t.Run("没有规则集时不产生告警", func(t *testing.T) {
		out, warnings := pruneUnusedProviders(nil, rules, true)
		if len(out) != 0 || len(warnings) != 0 {
			t.Errorf("无规则集时应静默，实际 out=%v warnings=%v", out, warnings)
		}
	})
}

// TestRenderEmitsRuleProviders 规则集要真的出现在产出里，且整份配置仍可解析。
func TestRenderEmitsRuleProviders(t *testing.T) {
	profile := &model.SubProfile{
		Name: "带规则集",
		Groups: []model.ProxyGroupDef{
			{Name: "主组", Type: model.GroupTypeSelect},
		},
		Rules: []string{"RULE-SET,geosite-cn,DIRECT", "MATCH,主组"},
		RuleProviders: []model.RuleProviderDef{
			{Name: "geosite-cn", Type: "http", Behavior: "domain",
				URL: "https://example.com/cn.yaml", Interval: 3600},
		},
	}
	rp, err := buildRenderProfile(profile)
	if err != nil {
		t.Fatalf("编译方案失败: %v", err)
	}

	out, err := RenderWithProfile(profileTestNodes(), model.OutputFormatClashMeta, &rp)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}

	for _, want := range []string{
		"rule-providers:",
		"geosite-cn:",
		"behavior: domain",
		"url: https://example.com/cn.yaml",
		"path: ./ruleset/geosite-cn.yaml",
		"lazy: true",
		"- RULE-SET,geosite-cn,DIRECT",
	} {
		if !strings.Contains(out.Content, want) {
			t.Errorf("产出缺少 %q:\n%s", want, out.Content)
		}
	}
	if err := assertParseableYAML(out.Content); err != nil {
		t.Errorf("带规则集的产出结构非法: %v", err)
	}

	// 标准 Clash 不支持 rule-providers，整段及引用它的规则都该消失
	plain, err := RenderWithProfile(profileTestNodes(), model.OutputFormatClash, &rp)
	if err != nil {
		t.Fatalf("标准 clash 渲染失败: %v", err)
	}
	if strings.Contains(plain.Content, "rule-providers") {
		t.Errorf("标准 Clash 不该输出 rule-providers:\n%s", plain.Content)
	}
	if strings.Contains(plain.Content, "RULE-SET") {
		t.Errorf("标准 Clash 下引用规则集的规则应被移除:\n%s", plain.Content)
	}
	if err := assertParseableYAML(plain.Content); err != nil {
		t.Errorf("标准 clash 产出结构非法: %v", err)
	}
}
