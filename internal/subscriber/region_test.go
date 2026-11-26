package subscriber

import (
	"testing"
)

// TestRegionKeywordsAllCoveredByRegionCodes 锁定 regionKeywords 与 regionCodes 的双向对应：
//
// regionKeywords 产生展示串（如 🇭🇰香港），regionCodes 把展示串映射为地区码（HK）。
// 若后续有人在 regionKeywords 里新增一个展示串，但忘记在 regionCodes 登记，
// 选择器的 Regions 过滤和脚本的 regionCode 字段会静默永不命中——属于最隐蔽的静默失效。
func TestRegionKeywordsAllCoveredByRegionCodes(t *testing.T) {
	seenDisplays := make(map[string]struct{})
	for _, kw := range regionKeywords {
		seenDisplays[kw.display] = struct{}{}
		code, ok := regionCodes[kw.display]
		if !ok || code == "" {
			t.Errorf("regionKeywords 中的展示标记 %q 没有在 regionCodes 中定义地区代码", kw.display)
		}
		if len(code) != 2 {
			t.Errorf("展示标记 %q 的地区码 %q 长度不为 2", kw.display, code)
		}
	}

	// 反向断言：regionCodes 中的每一个 key 必须能被至少一个关键词命中，防孤立死键
	for display, code := range regionCodes {
		if _, ok := seenDisplays[display]; !ok {
			t.Errorf("regionCodes 中的展示标记 %q (code: %s) 没有任何关键词对应，属于孤立定义", display, code)
		}
	}
}

func TestDetectRegionExtendedCountries(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"🇸🇪 Mid瑞典_2_D+", "🇸🇪瑞典"},
		{"🇫🇮 Mid芬兰_1_NF_D+", "🇫🇮芬兰"},
		{"🇮🇪 Mid爱尔兰_1_D+", "🇮🇪爱尔兰"},
		{"🇧🇪 Mid比利时_1", "🇧🇪比利时"},
		{"🇱🇺 Mid卢森堡_1", "🇱🇺卢森堡"},
		{"🇵🇱 Key波兰_2_NF", "🇵🇱波兰"},
		{"🇷🇴 Go罗马尼亚_1_D+", "🇷🇴罗马尼亚"},
		{"🇧🇦 Mid波黑_1_D+", "🇧🇦波黑"},
		{"🇧🇾 Fast白俄罗斯_1_Lnd_NF", "🇧🇾白俄罗斯"},
		{"🇭🇷 克罗地亚_1_Lnd_NF_D+", "🇭🇷克罗地亚"},
		{"🇨🇳 Go中国_1_ISP", "🇨🇳中国"},
		{"🇭🇰 中港专线 01", "🇭🇰香港"},
	}
	for _, c := range cases {
		if got := detectRegion(c.name); got != c.want {
			t.Errorf("detectRegion(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}
