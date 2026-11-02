package subscriber

import (
	"testing"
)

func TestStripEmoji(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"🇭🇰 香港 01 [BGP]", "香港 01 [BGP]"},
		{"🇯🇵 Tokyo 02 ⚡ [高速]", "Tokyo 02 [高速]"},
		{"🇺🇸 US-SiliconValley-01 🚀", "US-SiliconValley-01"},
		{"🇸🇬 SG-DC2-CHEAPHOST [VLESS-REALITY]", "SG-DC2-CHEAPHOST [VLESS-REALITY]"},
		{"👑 台湾 03 | 100M", "台湾 03 | 100M"},
		{"✨ 韩国 04 (原生)", "韩国 04 (原生)"},
		{"✈️ 日本 05 [中转]", "日本 05 [中转]"},
		{"🇬🇧 UK 06", "UK 06"},
		{"⭐ VIP 07 🌟", "VIP 07"},
		{"普通节点-无Emoji-08", "普通节点-无Emoji-08"},
		{"  🚀   双边多空格   ⚡  ", "双边多空格"},
		{"", ""},
		{"🇭🇰", "🇭🇰"}, // 全 emoji 降级返回原串，不产生空名
	}

	for _, c := range cases {
		got := StripEmoji(c.input)
		if got != c.want {
			t.Errorf("StripEmoji(%q) = %q, want %q", c.input, got, c.want)
		}
	}
}
