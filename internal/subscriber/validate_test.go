package subscriber

import (
	"strings"
	"testing"

	"qy-xray/internal/model"
)

// ============================================================
// 整形方案保存期校验测试
//
// 这是用户配置错误的第一道关。放过去的后果不是报错，而是客户端拒绝加载
// 整份配置、用户只看到节点全空——所以「该拒的必须拒」比「别误拒」更重要，
// 但未识别的规则类型除外（见 rules_test.go 的说明）。
// ============================================================

func validProfile() *model.SubProfile {
	return &model.SubProfile{
		Name: "正常方案",
		Groups: []model.ProxyGroupDef{
			{Name: "港区", Type: model.GroupTypeURLTest, Regions: []string{"HK"},
				URL: clashSpeedTestURL, Interval: 300},
			{Name: "主出口", Type: model.GroupTypeSelect, Includes: []string{"港区", "DIRECT"}},
		},
		Rules: []string{"GEOIP,CN,DIRECT", "MATCH,主出口"},
	}
}

func TestValidateProfileAcceptsValid(t *testing.T) {
	warnings, err := ValidateProfile(validProfile())
	if err != nil {
		t.Fatalf("合法方案被拒: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("合法方案不该有告警: %v", warnings)
	}
}

func TestValidateProfileAcceptsZhiLianAlias(t *testing.T) {
	p := &model.SubProfile{
		Name: "Apple直连方案",
		Groups: []model.ProxyGroupDef{
			{Name: "Apple", Type: model.GroupTypeSelect, Includes: []string{"直连"}},
		},
		Rules: []string{"DOMAIN-SUFFIX,apple.com,直连", "MATCH,DIRECT"},
	}
	warnings, err := ValidateProfile(p)
	if err != nil {
		t.Fatalf("直连作为 DIRECT 别名应被合法接受，实际报错: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("合法别名不应产生告警: %v", warnings)
	}
}

func TestValidateProfileRejectsBadConfig(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(*model.SubProfile)
		wantHint string
	}{
		{"方案名为空", func(p *model.SubProfile) { p.Name = "  " }, "名称不能为空"},
		{"组名为空", func(p *model.SubProfile) { p.Groups[0].Name = "" }, "名称不能为空"},
		{"组名重复", func(p *model.SubProfile) { p.Groups[1].Name = "港区" }, "重复"},
		{"组名用内置策略", func(p *model.SubProfile) {
			p.Groups[0].Name = "DIRECT"
			p.Groups[1].Includes = []string{"DIRECT"}
		}, "内置策略冲突"},
		{"组名含逗号", func(p *model.SubProfile) {
			p.Groups[0].Name = "港区,备用"
			p.Groups[1].Includes = []string{"港区,备用"}
		}, "逗号"},
		{"组类型不支持", func(p *model.SubProfile) {
			p.Groups[0].Type = model.SubProxyGroupType("relay-x")
		}, "不受支持"},
		{"选择器正则非法", func(p *model.SubProfile) { p.Groups[0].Filter = "([" }, "正则"},
		{"Includes 指向不存在的组", func(p *model.SubProfile) {
			p.Groups[1].Includes = []string{"幽灵组"}
		}, "既不是已定义的策略组"},
		{"组引用成环", func(p *model.SubProfile) {
			p.Groups[0].Includes = []string{"主出口"}
			p.Groups[1].Includes = []string{"港区"}
		}, "成环"},
		{"规则目标不存在", func(p *model.SubProfile) {
			p.Rules = []string{"MATCH,不存在的组"}
		}, "既不是已定义的策略组"},
		{"规则结构错误", func(p *model.SubProfile) {
			p.Rules = []string{"DOMAIN-SUFFIX,主出口"}
		}, "缺少载荷"},
		{"规则集名为空", func(p *model.SubProfile) {
			p.RuleProviders = []model.RuleProviderDef{{Name: "", URL: "https://x/a.yaml"}}
		}, "名称不能为空"},
		{"规则集名重复", func(p *model.SubProfile) {
			p.RuleProviders = []model.RuleProviderDef{
				{Name: "a", Behavior: "domain", URL: "https://x/a.yaml"},
				{Name: "a", Behavior: "domain", URL: "https://x/b.yaml"},
			}
		}, "重复"},
		{"规则集类型不支持", func(p *model.SubProfile) {
			p.RuleProviders = []model.RuleProviderDef{
				{Name: "a", Type: "ftp", Behavior: "domain", URL: "https://x/a.yaml"}}
		}, "不受支持"},
		{"规则集 behavior 不支持", func(p *model.SubProfile) {
			p.RuleProviders = []model.RuleProviderDef{
				{Name: "a", Behavior: "whatever", URL: "https://x/a.yaml"}}
		}, "behavior"},
		{"http 规则集缺 URL", func(p *model.SubProfile) {
			p.RuleProviders = []model.RuleProviderDef{{Name: "a", Type: "http", Behavior: "domain"}}
		}, "必须填写 URL"},
		{"规则集 URL 非 http", func(p *model.SubProfile) {
			p.RuleProviders = []model.RuleProviderDef{
				{Name: "a", Behavior: "domain", URL: "file:///etc/passwd"}}
		}, "http/https"},
		{"RULE-SET 引用未定义的规则集", func(p *model.SubProfile) {
			p.Rules = []string{"RULE-SET,没定义过,主出口", "MATCH,主出口"}
		}, "未定义的规则集"},
	}

	for _, c := range cases {
		p := validProfile()
		c.mutate(p)
		_, err := ValidateProfile(p)
		if err == nil {
			t.Errorf("%s: 应被拒绝", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.wantHint) {
			t.Errorf("%s: 错误信息应含 %q，实际 %q", c.name, c.wantHint, err.Error())
		}
	}
}

func TestValidateProfileWarnings(t *testing.T) {
	t.Run("测速组未填地址", func(t *testing.T) {
		p := validProfile()
		p.Groups[0].URL = ""
		warnings, err := ValidateProfile(p)
		if err != nil {
			t.Fatalf("不该报错: %v", err)
		}
		if !containsSubstr(warnings, "测速地址") {
			t.Errorf("应提示将使用默认测速地址: %v", warnings)
		}
	})

	t.Run("有组但无规则", func(t *testing.T) {
		p := validProfile()
		p.Rules = nil
		warnings, err := ValidateProfile(p)
		if err != nil {
			t.Fatalf("不该报错（用户可能在分步配置）: %v", err)
		}
		if !containsSubstr(warnings, "MATCH") {
			t.Errorf("应提示缺少分流规则: %v", warnings)
		}
	})

	t.Run("规则集未填 behavior", func(t *testing.T) {
		p := validProfile()
		p.RuleProviders = []model.RuleProviderDef{{Name: "a", URL: "https://x/a.yaml"}}
		p.Rules = []string{"RULE-SET,a,主出口", "MATCH,主出口"}
		warnings, err := ValidateProfile(p)
		if err != nil {
			t.Fatalf("不该报错: %v", err)
		}
		if !containsSubstr(warnings, "behavior") {
			t.Errorf("应提示 behavior 影响解析: %v", warnings)
		}
	})

	t.Run("关闭 lazy 要明确警告", func(t *testing.T) {
		p := validProfile()
		off := false
		p.RuleProviders = []model.RuleProviderDef{
			{Name: "a", Behavior: "domain", URL: "https://x/a.yaml", Lazy: &off}}
		p.Rules = []string{"RULE-SET,a,主出口", "MATCH,主出口"}
		warnings, err := ValidateProfile(p)
		if err != nil {
			t.Fatalf("不该报错（用户可能确有必要）: %v", err)
		}
		// 这是个容易踩的坑：客户端会起不来，而原因藏在一个不起眼的开关里
		if !containsSubstr(warnings, "起不来") {
			t.Errorf("应明确警告客户端可能无法启动: %v", warnings)
		}
	})
}

// TestValidateProfileAllowsEmptyProfile 空方案合法——用户可能刚建好还没配。
func TestValidateProfileAllowsEmptyProfile(t *testing.T) {
	if _, err := ValidateProfile(&model.SubProfile{Name: "空方案"}); err != nil {
		t.Errorf("空方案应合法（渲染期会退回默认方案）: %v", err)
	}
}

func containsSubstr(list []string, substr string) bool {
	for _, s := range list {
		if strings.Contains(s, substr) {
			return true
		}
	}
	return false
}
