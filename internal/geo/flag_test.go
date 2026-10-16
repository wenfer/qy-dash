package geo

import "testing"

// TestFlagOf 表驱动覆盖国旗计算与中文名映射，含各类边界。
func TestFlagOf(t *testing.T) {
	cases := []struct {
		name     string
		code     string
		wantFlag string
		wantName string
	}{
		{"日本", "JP", "🇯🇵", "日本"},
		{"香港", "HK", "🇭🇰", "香港"},
		{"澳门", "MO", "🇲🇴", "澳门"},
		{"台湾", "TW", "🇹🇼", "台湾"},
		{"新加坡", "SG", "🇸🇬", "新加坡"},
		{"美国", "US", "🇺🇸", "美国"},
		{"小写输入", "jp", "🇯🇵", "日本"},
		{"带空格", " jp ", "🇯🇵", "日本"},

		// 边界
		{"空串", "", "", ""},
		{"仅空白", "   ", "", ""},
		{"长度不足", "J", "", ""},
		{"长度超长", "JPK", "", ""},
		{"非字母", "1A", "", ""},
		{"符号", "!!", "", ""},
		{"中文", "中国", "", ""},

		// 未收录中文名 → 回退国码，绝不返回空串
		// （空串在 UI 上会被误读为「还没加载」）
		{"未收录回退国码", "ZZ", "🇿🇿", "ZZ"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			flag, name := FlagOf(c.code)
			if flag != c.wantFlag {
				t.Errorf("FlagOf(%q) 国旗 = %q, want %q", c.code, flag, c.wantFlag)
			}
			if name != c.wantName {
				t.Errorf("FlagOf(%q) 中文名 = %q, want %q", c.code, name, c.wantName)
			}
		})
	}
}

// TestFlagOfNeverEmptyName 锁定「未收录时回退国码」这一契约：
// 任何合法国家码都必须拿到非空中文名，否则 UI 上会出现空白国旗位。
func TestFlagOfNeverEmptyName(t *testing.T) {
	const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	count := 0
	for _, a := range letters {
		for _, b := range letters {
			code := string(a) + string(b)
			flag, name := FlagOf(code)
			if flag == "" {
				t.Fatalf("合法国家码 %q 未得到国旗", code)
			}
			if name == "" {
				t.Fatalf("合法国家码 %q 未得到中文名（应回退到国码本身）", code)
			}
			count++
		}
	}
	if count != 26*26 {
		t.Fatalf("覆盖数不对: %d", count)
	}
	t.Logf("全部 %d 个两位字母组合均返回非空国旗与名称", count)
}

// TestFlagRune 单独验证字符到区域指示符号的换算。
func TestFlagRune(t *testing.T) {
	cases := []struct {
		in   byte
		want rune
	}{
		{'A', 0x1F1E6},
		{'Z', 0x1F1FF},
		{'a', 0}, // 小写不是合法区域指示符号前缀
		{'0', 0},
		{'-', 0},
	}
	for _, c := range cases {
		if got := flagRune(c.in); got != c.want {
			t.Errorf("flagRune(%q) = %U, want %U", string(c.in), got, c.want)
		}
	}
}

// TestIsValidCountryCode 校验国家码格式判定。
func TestIsValidCountryCode(t *testing.T) {
	valid := []string{"JP", "jp", "HK", " us ", "ZZ"}
	for _, c := range valid {
		if !IsValidCountryCode(c) {
			t.Errorf("IsValidCountryCode(%q) = false, want true", c)
		}
	}
	invalid := []string{"", "J", "JPK", "1A", "!!", "中国"}
	for _, c := range invalid {
		if IsValidCountryCode(c) {
			t.Errorf("IsValidCountryCode(%q) = true, want false", c)
		}
	}
}
