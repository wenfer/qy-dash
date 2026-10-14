// Package geo 提供 IP 地理归属查询与国旗/中文名映射。
//
// 为什么独立成包：subscriber 包的 region.go 是按**节点名关键词**推断地区，
// 用于「节点叫『🇯🇵 日本 01』就归类到日本」；而本包是按**IP → 国家码**查询，
// 拿到的是数据库给出的客观归属。两者语义不同，不能共用函数。
package geo

import "strings"

// countryNamesCN 常见地区的中文名。
//
// 只收录常见地区，未命中时 FlagOf 回退到国家码本身（如 ZA），
// 不必追求 200 国完备——词表的价值是「可读」，不是「穷尽」。
//
// 表述说明：香港/澳门/台湾显示为「香港」「澳门」「台湾」，
// 这是 IP 归属数据库给出的**地理归属事实**，不涉及主权表述。
var countryNamesCN = map[string]string{
	// 亚太
	"CN": "中国", "HK": "香港", "MO": "澳门", "TW": "台湾",
	"JP": "日本", "KR": "韩国", "SG": "新加坡", "MY": "马来西亚",
	"TH": "泰国", "VN": "越南", "PH": "菲律宾", "ID": "印度尼西亚",
	"IN": "印度", "PK": "巴基斯坦", "BD": "孟加拉国",
	"AU": "澳大利亚", "NZ": "新西兰",
	"MM": "缅甸", "KH": "柬埔寨", "LA": "老挝", "BN": "文莱",
	// 美洲
	"US": "美国", "CA": "加拿大", "MX": "墨西哥",
	"BR": "巴西", "AR": "阿根廷", "CL": "智利", "CO": "哥伦比亚",
	"PE": "秘鲁", "VE": "委内瑞拉", "UY": "乌拉圭", "EC": "厄瓜多尔",
	// 欧洲
	"GB": "英国", "DE": "德国", "FR": "法国", "NL": "荷兰",
	"RU": "俄罗斯", "UA": "乌克兰", "PL": "波兰", "SE": "瑞典",
	"NO": "挪威", "FI": "芬兰", "DK": "丹麦", "IE": "爱尔兰",
	"CH": "瑞士", "AT": "奥地利", "BE": "比利时", "CZ": "捷克",
	"RO": "罗马尼亚", "HU": "匈牙利", "GR": "希腊", "PT": "葡萄牙",
	"ES": "西班牙", "IT": "意大利", "SK": "斯洛伐克", "SI": "斯洛文尼亚",
	"HR": "克罗地亚", "RS": "塞尔维亚", "BG": "保加利亚", "LT": "立陶宛",
	"LV": "拉脱维亚", "EE": "爱沙尼亚", "IS": "冰岛", "LU": "卢森堡",
	"AL": "阿尔巴尼亚", "MK": "北马其顿", "BA": "波黑", "MD": "摩尔多瓦",
	"GE": "格鲁吉亚", "AM": "亚美尼亚", "AZ": "阿塞拜疆", "CY": "塞浦路斯",
	"MT": "马耳他", "BY": "白俄罗斯", "TR": "土耳其",
	// 中东与非洲
	"IL": "以色列", "AE": "阿联酋", "SA": "沙特阿拉伯", "QA": "卡塔尔",
	"KW": "科威特", "BH": "巴林", "OM": "阿曼", "JO": "约旦",
	"LB": "黎巴嫩", "IQ": "伊拉克", "IR": "伊朗", "EG": "埃及",
	"ZA": "南非", "NG": "尼日利亚", "KE": "肯尼亚", "MA": "摩洛哥",
	"TN": "突尼斯", "DZ": "阿尔及利亚", "ET": "埃塞俄比亚",
	"GH": "加纳", "TZ": "坦桑尼亚", "UG": "乌干达", "ZW": "津巴布韦",
}

// FlagOf 返回 ISO 3166-1 alpha-2 国家码对应的国旗 emoji 与中文名。
//
// 实现原理：国旗 emoji 由两个「区域指示符号」(U+1F1E6..U+1F1FF) 组成，
// 每个符号对应字母 A..Z 的码位偏移 + 0x1F1E6。因此无需维护 200+ 条字面量表，
// 直接由国家码的两个字母计算即可 —— 天然覆盖全部国家，不会遗漏。
//
// 例：'H' = 'H'-'A'+0x1F1E6 = U+1F1E8 (🇭)，'K' = 'K'-'A'+0x1F1E6 = U+1F1EF (🇰)
//     组合得 U+1F1E8 U+1F1EF = 🇭🇰
//
// 中文名无法计算，只能查表；未收录时回退到国家码本身，
// 保证 UI 上不会出现空白（空白会被误读为「尚未加载」）。
func FlagOf(countryCode string) (flag string, nameCN string) {
	code := strings.ToUpper(strings.TrimSpace(countryCode))
	if len(code) != 2 {
		return "", ""
	}
	r0, r1 := flagRune(code[0]), flagRune(code[1])
	if r0 == 0 || r1 == 0 {
		return "", ""
	}
	var b strings.Builder
	b.WriteRune(r0)
	b.WriteRune(r1)
	flag = b.String()

	if name, ok := countryNamesCN[code]; ok && name != "" {
		return flag, name
	}
	// 未收录中文名 → 回退国码而非空串
	return flag, code
}

// flagRune 把 ASCII 大写字母转为对应的「区域指示符号」；非字母返回 0。
func flagRune(c byte) rune {
	if c < 'A' || c > 'Z' {
		return 0
	}
	return rune(c-'A') + 0x1F1E6
}

// IsValidCountryCode 判断是否为格式合法的 ISO alpha-2 国家码。
// 校验存在性由数据库字段填充决定，这里只做格式判断，不查「该码是否存在」。
func IsValidCountryCode(countryCode string) bool {
	code := strings.ToUpper(strings.TrimSpace(countryCode))
	if len(code) != 2 {
		return false
	}
	return flagRune(code[0]) != 0 && flagRune(code[1]) != 0
}