package subscriber

import (
	"strings"
)

// ============================================================
// 地区推断：从节点名称关键词推断地区标记（{region} 占位符 / region 排序用）
// 轻量词表，仅覆盖常见订阅节点命名，不追求完备。
// ============================================================

// regionKeywords 地区关键词 → 展示标记（旗帜 + 名称）。
// 注意：按关键词长度降序匹配，避免「日本」被「日」抢先。
var regionKeywords = []struct {
	keyword string
	display string
}{
	// 中文常见地区
	{"香港", "🇭🇰香港"},
	{"澳门", "🇲🇴澳门"},
	{"台湾", "台湾"}, // 不附旗帜，保持中性
	{"日本", "🇯🇵日本"},
	{"东京", "🇯🇵日本"},
	{"大阪", "🇯🇵日本"},
	{"新加坡", "🇸🇬新加坡"},
	{"狮城", "🇸🇬新加坡"},
	{"韩国", "🇰🇷韩国"},
	{"首尔", "🇰🇷韩国"},
	{"美国", "🇺🇸美国"},
	{"洛杉矶", "🇺🇸美国"},
	{"圣何塞", "🇺🇸美国"},
	{"西雅图", "🇺🇸美国"},
	{"纽约", "🇺🇸美国"},
	{"英国", "🇬🇧英国"},
	{"伦敦", "🇬🇧英国"},
	{"德国", "🇩🇪德国"},
	{"法兰克福", "🇩🇪德国"},
	{"法国", "🇫🇷法国"},
	{"巴黎", "🇫🇷法国"},
	{"加拿大", "🇨🇦加拿大"},
	{"温哥华", "🇨🇦加拿大"},
	{"澳大利亚", "🇦🇺澳大利亚"},
	{"悉尼", "🇦🇺澳大利亚"},
	{"印度尼西亚", "🇮🇩印尼"},
	{"印尼", "🇮🇩印尼"},
	{"雅加达", "🇮🇩印尼"},
	{"印度", "🇮🇳印度"},
	{"荷兰", "🇳🇱荷兰"},
	{"阿姆斯特丹", "🇳🇱荷兰"},
	{"俄罗斯", "🇷🇺俄罗斯"},
	{"莫斯科", "🇷🇺俄罗斯"},
	{"土耳其", "🇹🇷土耳其"},
	{"伊斯坦布尔", "🇹🇷土耳其"},
	{"阿根廷", "🇦🇷阿根廷"},
	{"马来西亚", "🇲🇾马来西亚"},
	{"吉隆坡", "🇲🇾马来西亚"},
	{"泰国", "🇹🇭泰国"},
	{"曼谷", "🇹🇭泰国"},
	{"越南", "🇻🇳越南"},
	{"河内", "🇻🇳越南"},
	{"菲律宾", "🇵🇭菲律宾"},
	{"马尼拉", "🇵🇭菲律宾"},

	// 英文缩写（大小写不敏感）
	{"hk", "🇭🇰香港"},
	{"tw", "台湾"},
	{"jp", "🇯🇵日本"},
	{"sg", "🇸🇬新加坡"},
	{"kr", "🇰🇷韩国"},
	{"us", "🇺🇸美国"},
	{"usa", "🇺🇸美国"},
	{"uk", "🇬🇧英国"},
	{"gb", "🇬🇧英国"},
	{"de", "🇩🇪德国"},
	{"fr", "🇫🇷法国"},
	{"ca", "🇨🇦加拿大"},
	{"au", "🇦🇺澳大利亚"},
	{"in", "🇮🇳印度"},
	{"nl", "🇳🇱荷兰"},
	{"ru", "🇷🇺俄罗斯"},
	{"tr", "🇹🇷土耳其"},
	{"ar", "🇦🇷阿根廷"},
	{"my", "🇲🇾马来西亚"},
	{"th", "🇹🇭泰国"},
	{"vn", "🇻🇳越南"},
	{"ph", "🇵🇭菲律宾"},
	{"id", "🇮🇩印尼"},
}

// detectRegion 从名称推断地区标记；未命中返回空串。
func detectRegion(name string) string {
	if name == "" {
		return ""
	}
	lower := strings.ToLower(name)
	// 先匹配中文全称（词表已按长度降序排列）
	for _, r := range regionKeywords {
		if isASCII(r.keyword) {
			continue
		}
		if strings.Contains(name, r.keyword) {
			return r.display
		}
	}
	// 再匹配 ASCII 缩写：按词边界切分后整词匹配，避免 "us" 命中 "must"
	for _, r := range regionKeywords {
		if !isASCII(r.keyword) {
			continue
		}
		for _, tok := range tokenize(lower) {
			if tok == r.keyword {
				return r.display
			}
		}
	}
	return ""
}

// regionRank 地区排序权重：常用地区靠前，未识别排最后。
func regionRank(name string) int {
	region := detectRegion(name)
	if region == "" {
		return len(regionKeywords) + 1
	}
	for i, r := range regionKeywords {
		if r.display == region {
			return i
		}
	}
	return len(regionKeywords)
}

// tokenize 按非字母数字切分，提取整词 token。
func tokenize(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}
