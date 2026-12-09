package subscriber

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"qy-dash/internal/model"
)

// ============================================================
// 转换管道：Filter → Dedup → Rename → Sort → Limit
// （Fetch/Decode 在 fetcher.go / parser.go，Merge/Render 在 manager.go / renderer.go）
// ============================================================

// ApplyRules 按规则集串行执行转换：多对多场景下每条规则依次作用于上一条的产出。
//
// 顺序即 pipeline 顺序（过滤 → 去重 → 重命名 → 排序 → 截断 → 脚本），因此：
//   - 后一条规则的关键词过滤看到的是前一条重命名后的名称
//   - 多条规则的 max_nodes 逐级收窄，最终以最后一条为上限
//   - 脚本在每条规则的末尾执行，对前面所有阶段的产出做最终整形
//
// stripPrefix（机场广告位前缀）在规则链**之前**统一剥离一次，理由：
// 若放在链后，规则的重命名模板已把名称改写成 "[VLESS] 【精品】香港 01"，
// 字符串已不以 "【精品】" 开头，HasPrefix 必然失配——广告位永远清不掉。
// 前置剥离同时让关键词过滤与模板都作用在干净名称上，行为才可预期。
//
// rules 为空时仅执行 stripPrefix 与 stripEmoji。
//
// 本函数丢弃脚本阶段的告警。需要回显（管理端预览、订阅响应头）的调用方
// 应使用 ApplyRulesWithWarnings。
func ApplyRules(nodes []model.ProxyNode, rules []*model.ConversionRule, stripPrefix string, stripEmoji ...bool) []model.ProxyNode {
	out, _ := ApplyRulesWithWarnings(nodes, rules, stripPrefix, stripEmoji...)
	return out
}

// ApplyRulesWithWarnings 是 ApplyRules 的完整版本，额外收集脚本阶段的告警。
//
// 告警必须回显：脚本超时、抛错、返回垃圾都会让**用户的配置没有按预期生效**，
// 不说出来他就只能靠猜。而 reconcile / 渲染期降级走的都是同一条原则——
// 悄悄改变效果是比报错更糟的处理方式。
func ApplyRulesWithWarnings(nodes []model.ProxyNode, rules []*model.ConversionRule, stripPrefix string, stripEmoji ...bool) ([]model.ProxyNode, []string) {
	var warnings []string
	doStripEmoji := len(stripEmoji) > 0 && stripEmoji[0]
	if stripPrefix != "" || doStripEmoji || len(rules) == 0 {
		nodes = renameNodes(nodes, nil, stripPrefix, doStripEmoji)
	}
	if len(rules) == 0 {
		return nodes, nil
	}
	out := nodes
	for _, rule := range rules {
		if rule == nil {
			continue
		}
		out = filterNodes(out, rule)
		out = dedupNodes(out, rule.DedupBy)
		out = renameNodes(out, rule, "", false)
		out = sortNodes(out, rule.SortBy)
		out = limitNodes(out, rule.MaxNodes)
	}
	return out, warnings
}

// ---- Filter ----

// expiredKeywords 引流/过期特征词：机场订阅里的占位节点通常占 5%~15%。
// 匹配时采用复合词以防误伤正常节点（例如「集群」是常见的服务器集群，严禁单字匹配「群」）。
var expiredKeywords = []string{
	"过期", "失效", "到期", "官网", "网址", "网站", "续费", "充值",
	"交流群", "官方群", "电报群", "tg群", "qq群", "加群", "通知群", "客服群", "技术支持群",
	"t.me/", "telegram.me/",
	"客服", "工单",
	"剩余流量", "剩余天数", "流量重置", "重置日", "重置时间",
	"优惠券", "优惠码", "最新优惠", "限时特惠", "活动折扣",
}

// isExpiredOrAd 判断节点名称是否命中引流、占位或过期特征。
func isExpiredOrAd(name string) bool {
	// 关键保护：包含「集群」的节点（如「香港01 | 专线集群」）是真实的服务器集群，包含「本月流量」为流量提示节点，绝非引流广告，严禁误杀
	if strings.Contains(name, "集群") || strings.Contains(name, "本月流量") {
		return false
	}
	lower := strings.ToLower(name)
	for _, kw := range expiredKeywords {
		if strings.Contains(lower, strings.ToLower(kw)) {
			return true
		}
	}
	return false
}

// isBogusCredential 检测节点是否包含明显由劣质爬虫序列化生成的虚假凭据（例如 "null"、"undefined"、"none"）
func isBogusCredential(n model.ProxyNode) bool {
	bogusValues := []string{"null", "undefined", "none", "nil"}
	for _, k := range []string{"uuid", "password", "username", "token", "auth-str", "auth_str"} {
		if val, ok := n.Params[k]; ok {
			lower := strings.ToLower(strings.TrimSpace(val))
			for _, b := range bogusValues {
				if lower == b {
					return true
				}
			}
		}
	}
	return false
}

// CanonicalProtocol 将协议名称或别名规约到标准内部标识：
//   - "shadowsocks" → "ss"
//   - "socks5" → "socks"
//   - "hy2" → "hysteria2"
//   - "hy" → "hysteria"
//   - "https" → "http"
//   - "wg" → "wireguard"
func CanonicalProtocol(p string) string {
	p = strings.ToLower(strings.TrimSpace(p))
	switch p {
	case "shadowsocks":
		return "ss"
	case "socks5":
		return "socks"
	case "hy2":
		return "hysteria2"
	case "hy":
		return "hysteria"
	case "https":
		return "http"
	case "wg":
		return "wireguard"
	default:
		return p
	}
}

// matchProtocol 判断目标协议 proto 是否匹配白名单 whitelist（支持所有主流协议别名双向互通）。
func matchProtocol(whitelist map[string]struct{}, proto string) bool {
	if len(whitelist) == 0 {
		return true
	}
	p := strings.ToLower(strings.TrimSpace(proto))
	if _, ok := whitelist[p]; ok {
		return true
	}
	canon := CanonicalProtocol(p)
	if _, ok := whitelist[canon]; ok {
		return true
	}
	switch canon {
	case "ss":
		if _, ok := whitelist["shadowsocks"]; ok {
			return true
		}
		if _, ok := whitelist["ss"]; ok {
			return true
		}
	case "socks":
		if _, ok := whitelist["socks5"]; ok {
			return true
		}
		if _, ok := whitelist["socks"]; ok {
			return true
		}
	case "http":
		if _, ok := whitelist["https"]; ok {
			return true
		}
		if _, ok := whitelist["http"]; ok {
			return true
		}
	case "hysteria2":
		if _, ok := whitelist["hy2"]; ok {
			return true
		}
		if _, ok := whitelist["hysteria2"]; ok {
			return true
		}
	case "hysteria":
		if _, ok := whitelist["hy"]; ok {
			return true
		}
		if _, ok := whitelist["hysteria"]; ok {
			return true
		}
	}
	return false
}

func filterNodes(nodes []model.ProxyNode, rule *model.ConversionRule) []model.ProxyNode {
	var protocols map[string]struct{}
	if strings.TrimSpace(rule.Protocols) != "" {
		protocols = make(map[string]struct{})
		for _, p := range strings.Split(rule.Protocols, ",") {
			if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
				protocols[p] = struct{}{}
			}
		}
	}
	include := splitKeywords(rule.IncludeKeywords)
	exclude := splitKeywords(rule.ExcludeKeywords)

	var out []model.ProxyNode
	for _, n := range nodes {
		// 1. 协议白名单
		if protocols != nil && !matchProtocol(protocols, n.Protocol) {
			continue
		}
		nameLower := strings.ToLower(n.Name)
		// 2. Include 关键词：任一命中才保留
		if len(include) > 0 && !anyContains(nameLower, include) {
			continue
		}
		// 3. Exclude 关键词：任一命中即淘汰（优先级高于 include）
		if len(exclude) > 0 && anyContains(nameLower, exclude) {
			continue
		}
		// 4. 引流/过期特征
		if rule.FilterExpired && isExpiredOrAd(n.Name) {
			continue
		}
		// 5. 存活与有效性过滤（排除离线、关键连接字段缺失或虚假占位凭据的节点）
		if rule.FilterInvalid && (!n.IsAlive || strings.TrimSpace(n.Host) == "" || n.Port <= 0 || n.Port > 65535 || isBogusCredential(n)) {
			continue
		}
		// 6. 附加前置代理 (dialer-proxy)
		if dp := strings.TrimSpace(rule.DialerProxy); dp != "" {
			norm := NormalizeDialerProxy(dp)
			n.DialerProxy = norm
			n.RequiresFronting = true
			if n.Params == nil {
				n.Params = make(map[string]string)
			}
			n.Params["dialer_proxy"] = norm
			n.Params["dialer-proxy"] = norm
		} else if n.DialerProxy != "" {
			n.DialerProxy = NormalizeDialerProxy(n.DialerProxy)
			n.RequiresFronting = true
			if n.Params != nil {
				n.Params["dialer_proxy"] = n.DialerProxy
				n.Params["dialer-proxy"] = n.DialerProxy
			}
		} else if nodeRequiresFronting(n) {
			n.RequiresFronting = true
		}
		out = append(out, n)
	}
	return out
}

func splitKeywords(s string) []string {
	var out []string
	for _, k := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == '\n' || r == '\r'
	}) {
		if k = strings.ToLower(strings.TrimSpace(k)); k != "" {
			out = append(out, k)
		}
	}
	return out
}

func anyContains(s string, keywords []string) bool {
	for _, k := range keywords {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

// ---- Dedup ----

// dedupNodes 按策略去重，保留首次出现的节点
// （Merge 按 sort_order 拼接，天然实现「源优先级靠前者胜出」）。
func dedupNodes(nodes []model.ProxyNode, by model.SubDedupBy) []model.ProxyNode {
	if by == "" {
		by = model.DedupByHostPort
	}
	seen := make(map[string]struct{}, len(nodes))
	var out []model.ProxyNode
	for _, n := range nodes {
		key := dedupKey(n, by)
		if key == "" {
			out = append(out, n)
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, n)
	}
	return out
}

func dedupKey(n model.ProxyNode, by model.SubDedupBy) string {
	switch by {
	case model.DedupByFullLink:
		return fullLinkKey(n)
	case model.DedupByName:
		name := strings.TrimSpace(n.Name)
		if name == "" {
			return ""
		}
		return "name:" + strings.ToLower(name)
	default: // host_port
		// 未知协议以 RawLink 透传，不解析 host/port，Host 为空。此时若仍用
		// "hp::0" 作键，所有这类节点会塌缩成同一个键而互相误删。
		// 空 Host 时回退到完整链接语义：既能区分不同节点，
		// 又能去掉订阅里完全重复的同一条目。
		if strings.TrimSpace(n.Host) == "" {
			return fullLinkKey(n)
		}
		return "hp:" + strings.ToLower(n.Host) + ":" + strconv.Itoa(n.Port)
	}
}

// fullLinkKey 生成完整链接语义的去重键。
func fullLinkKey(n model.ProxyNode) string {
	if n.RawLink != "" {
		return "link:" + n.RawLink
	}
	// RawLink 缺失（如手工构造的节点）时用完整指纹近似，
	// 避免把同 host:port 的不同节点误判为重复。
	return fmt.Sprintf("link:%s|%s|%d|%s|%v", n.Protocol, strings.ToLower(n.Host), n.Port, n.Name, n.Params)
}

// ---- Rename ----

// templatePlaceholders 是重命名模板支持的占位符**全量名单**。
//
// 它是渲染（renderTemplate）与校验（ValidateRenameTemplate）的唯一事实来源：
// 两边各写一份名单迟早漂移，而漂移的后果是「校验放行的模板渲染出不认识的值」
// ——正是这个函数要防的事。TestTemplatePlaceholdersMatchRenderer 会守住这条
// 不变式，新增占位符时两边都会被迫同步。
var templatePlaceholders = []string{
	"{name}", "{protocol}", "{host}", "{port}",
	"{source}", "{index}", "{region}",
}

// placeholderPattern 匹配一层花括号占位符。
//
// 用 [^{}]* 而不是 .*：遇到 {{name}} 这类嵌套写法时，.* 会把整串吞成一个
// 匹配导致误判，而字符类只认最内层，内层的 {name} 仍能被正确识别。
var placeholderPattern = regexp.MustCompile(`\{[^{}]*\}`)

// ValidateRenameTemplate 校验重命名模板，拒绝无法识别的占位符。
//
// 为什么是拒绝而不是告警：未知占位符会被 strings.Replacer 原样留在节点名里
// （不匹配就跳过），用户看到 "{protocl} 香港 01" 只会以为是系统故障，而
// 拼写错误在他自己身上。保存期拦下来并列出可用占位符，修改没有猜测成本。
//
// 模板为空是合法的（表示不重命名），放行。已有的历史脏模板不受影响——
// 校验只拦新的写入，渲染期对它们仍按「原样保留」处理，不会让存量配置失效。
func ValidateRenameTemplate(template string) error {
	if strings.TrimSpace(template) == "" {
		return nil
	}
	known := make(map[string]struct{}, len(templatePlaceholders))
	for _, p := range templatePlaceholders {
		known[p] = struct{}{}
	}

	var unknown []string
	seen := make(map[string]struct{})
	for _, m := range placeholderPattern.FindAllString(template, -1) {
		if _, ok := known[m]; ok {
			continue
		}
		if _, dup := seen[m]; dup {
			continue // 同一个错占位符只报一次，别把错误信息刷成一片
		}
		seen[m] = struct{}{}
		unknown = append(unknown, m)
	}
	if len(unknown) == 0 {
		return nil
	}
	return fmt.Errorf("重命名模板含无法识别的占位符 %s；可用占位符：%s",
		strings.Join(unknown, "、"), strings.Join(templatePlaceholders, " "))
}

// renameNodes 执行前缀剔除、Emoji 过滤与模板重命名。
// rule 为 nil 时根据 stripPrefix 与 extraStripEmoji 运作。
func renameNodes(nodes []model.ProxyNode, rule *model.ConversionRule, stripPrefix string, extraStripEmoji ...bool) []model.ProxyNode {
	template := ""
	keepOriginal := false
	filterEmoji := len(extraStripEmoji) > 0 && extraStripEmoji[0]
	if rule != nil {
		template = rule.RenameTemplate
		keepOriginal = rule.KeepOriginalName
		if rule.FilterEmoji {
			filterEmoji = true
		}
	}

	out := make([]model.ProxyNode, len(nodes))
	for i := range nodes {
		n := nodes[i]
		name := n.Name
		// 在 StripEmoji / 模板重命名之前识别家宽特征，避免 🏠 或原名关键词被清洗掉
		residential := isNodeResidential(n)
		// 前缀剔除（消除机场广告位）
		if stripPrefix != "" && strings.HasPrefix(name, stripPrefix) {
			name = strings.TrimPrefix(name, stripPrefix)
		}
		// Emoji 过滤
		if filterEmoji {
			name = StripEmoji(name)
		}
		// 模板重命名
		if !keepOriginal && template != "" {
			name = renderTemplate(template, n, name, i+1)
			if filterEmoji {
				name = StripEmoji(name)
			}
		}
		if residential {
			name = ensureResidentialTag(name)
		}
		n.IsResidential = residential
		n.Name = name
		out[i] = n
	}
	return out
}

// isNodeResidential 判断代理节点是否具备家宽特征（已打标或名称命中且非流量提示节点）。
func isNodeResidential(n model.ProxyNode) bool {
	return n.IsResidential || (!n.IsTrafficInfo && !isTrafficInfoNode(n.Name, n.Host) && isResidentialNode(n.Name))
}

// isResidentialNode 判断节点名称是否包含家宽或家宽特征（🏠 / ISP / 住宅 / Residential 等）。
func isResidentialNode(name string) bool {
	if name == "" {
		return false
	}
	if strings.Contains(name, "🏠") {
		return true
	}
	lower := strings.ToLower(name)
	for _, kw := range []string{
		"家宽", "住宅", "家庭宽带", "双isp", "原生isp",
		"residential", "broadband", "starlink",
	} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	for _, tok := range tokenize(lower) {
		switch tok {
		case "isp", "resi", "home", "comcast", "verizon", "att":
			return true
		}
	}
	return false
}

// ensureResidentialTag 为家宽节点追加统一的 [家宽] 标记（避免重复打标）。
func ensureResidentialTag(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || strings.Contains(trimmed, "[家宽]") {
		return name
	}
	return trimmed + " [家宽]"
}

// renderTemplate 渲染重命名模板占位符。
//
// 替换表必须与 templatePlaceholders 保持一致——新增占位符时两处都要改，
// 漏改会被 TestTemplatePlaceholdersMatchRenderer 抓到（它断言名单里每一项
// 都能被真正替换掉）。
func renderTemplate(template string, n model.ProxyNode, name string, index int) string {
	region := detectRegion(name)
	replacer := strings.NewReplacer(
		"{name}", name,
		"{protocol}", strings.ToUpper(n.Protocol),
		"{host}", n.Host,
		"{port}", strconv.Itoa(n.Port),
		"{source}", n.SourceName,
		"{index}", strconv.Itoa(index),
		"{region}", region,
	)
	out := replacer.Replace(template)
	if region == "" && strings.Contains(template, "{region}") {
		// 地区未识别时清理因 {region} 为空产生的多余前导分隔符（如 "-66-SS" -> "66-SS"）
		out = strings.TrimLeft(out, "-_|·/ ")
		if out == "" {
			out = name
		}
	}
	return out
}

// ---- Sort ----

// sortNodes 按策略排序（稳定排序，保持同组内 Merge 顺序）。
func sortNodes(nodes []model.ProxyNode, by model.SubSortBy) []model.ProxyNode {
	out := make([]model.ProxyNode, len(nodes))
	copy(out, nodes)

	switch by {
	case model.SortByName:
		sort.SliceStable(out, func(i, j int) bool {
			return out[i].Name < out[j].Name
		})
	case model.SortByRegion:
		sort.SliceStable(out, func(i, j int) bool {
			ri, rj := regionRank(out[i].Name), regionRank(out[j].Name)
			if ri != rj {
				return ri < rj
			}
			// 地区相同，按综合质量权重降序（高分优质节点在前）
			if out[i].Weight != out[j].Weight {
				return out[i].Weight > out[j].Weight
			}
			return out[i].Name < out[j].Name
		})
	default: // source：保持 Merge 顺序，不改动物流配置
	}
	return out
}

// ---- Limit ----

func limitNodes(nodes []model.ProxyNode, maxNodes int) []model.ProxyNode {
	if maxNodes > 0 && len(nodes) > maxNodes {
		return nodes[:maxNodes]
	}
	return nodes
}
