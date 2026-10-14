package subscriber

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"qy-xray/internal/model"
)

// ============================================================
// 转换管道：Filter → Dedup → Rename → Sort → Limit
// （Fetch/Decode 在 fetcher.go / parser.go，Merge/Render 在 manager.go / renderer.go）
// ============================================================

// ApplyRules 按规则集串行执行转换：多对多场景下每条规则依次作用于上一条的产出。
//
// 顺序即 pipeline 顺序（过滤 → 去重 → 重命名 → 排序 → 截断），因此：
//   - 后一条规则的关键词过滤看到的是前一条重命名后的名称
//   - 多条规则的 max_nodes 逐级收窄，最终以最后一条为上限
//
// stripPrefix（机场广告位前缀）在规则链**之前**统一剥离一次，理由：
// 若放在链后，规则的重命名模板已把名称改写成 "[VLESS] 【精品】香港 01"，
// 字符串已不以 "【精品】" 开头，HasPrefix 必然失配——广告位永远清不掉。
// 前置剥离同时让关键词过滤与模板都作用在干净名称上，行为才可预期。
//
// rules 为空时仅执行 stripPrefix。
func ApplyRules(nodes []model.ProxyNode, rules []*model.ConversionRule, stripPrefix string) []model.ProxyNode {
	if stripPrefix != "" {
		nodes = renameNodes(nodes, nil, stripPrefix)
	}
	if len(rules) == 0 {
		return nodes
	}
	out := nodes
	for _, rule := range rules {
		if rule == nil {
			continue
		}
		out = filterNodes(out, rule)
		out = dedupNodes(out, rule.DedupBy)
		out = renameNodes(out, rule, "")
		out = sortNodes(out, rule.SortBy)
		out = limitNodes(out, rule.MaxNodes)
	}
	return out
}

// ---- Filter ----

// expiredKeywords 引流/过期特征词：机场订阅里的占位节点通常占 5%~15%。
var expiredKeywords = []string{
	"过期", "失效", "到期", "官网", "网址", "网站", "续费", "充值",
	"群", "TG", "Telegram", "客服", "工单", "优惠", "折扣", "剩余", "重置",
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
		if protocols != nil {
			if _, ok := protocols[strings.ToLower(n.Protocol)]; !ok {
				continue
			}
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
		if rule.FilterExpired && containsAny(nameLower, expiredKeywords) {
			continue
		}
		out = append(out, n)
	}
	return out
}

func splitKeywords(s string) []string {
	var out []string
	for _, k := range strings.Split(s, ",") {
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

func containsAny(s string, keywords []string) bool {
	for _, k := range keywords {
		if strings.Contains(strings.ToLower(s), strings.ToLower(k)) {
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

// renameNodes 执行前缀剔除与模板重命名。
// rule 为 nil 时仅做 stripPrefix。
func renameNodes(nodes []model.ProxyNode, rule *model.ConversionRule, stripPrefix string) []model.ProxyNode {
	template := ""
	keepOriginal := false
	if rule != nil {
		template = rule.RenameTemplate
		keepOriginal = rule.KeepOriginalName
	}

	out := make([]model.ProxyNode, len(nodes))
	for i := range nodes {
		n := nodes[i]
		name := n.Name
		// 前缀剔除（消除机场广告位）
		if stripPrefix != "" && strings.HasPrefix(name, stripPrefix) {
			name = strings.TrimPrefix(name, stripPrefix)
		}
		// 模板重命名
		if !keepOriginal && template != "" {
			name = renderTemplate(template, n, name, i+1)
		}
		n.Name = name
		out[i] = n
	}
	return out
}

// renderTemplate 渲染重命名模板占位符。
func renderTemplate(template string, n model.ProxyNode, name string, index int) string {
	replacer := strings.NewReplacer(
		"{name}", name,
		"{protocol}", strings.ToUpper(n.Protocol),
		"{host}", n.Host,
		"{port}", strconv.Itoa(n.Port),
		"{source}", n.SourceName,
		"{index}", strconv.Itoa(index),
		"{region}", detectRegion(name),
	)
	return replacer.Replace(template)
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
