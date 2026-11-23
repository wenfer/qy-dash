package subscriber

import (
	"encoding/json"
	"fmt"
	"strings"

	"qy-dash/internal/model"
)

// ============================================================
// sing-box 对等渲染：策略组 + 分流规则
//
// Clash 与 sing-box 的表达能力不对等，这个文件的全部复杂度都来自「怎么把
// 一份方案翻译成 sing-box 认的形式，且不静默改变用户意图」：
//
//   - 策略组：Clash 的 select/url-test/fallback/load-balance 里，sing-box
//     只有 selector 与 urltest 两种。后两种降级为 urltest 并**逐条告警**——
//     降级会改变选路行为（故障转移变成选最快），不说出来用户无从察觉。
//   - 分流规则：两类内核的规则类型表不完全重合。有对应的照翻，
//     没有的（IP-ASN / IP-SUFFIX）跳过并告警。
//   - RULE-SET → route.rule_set：规则集必须与引用它的规则同去同留，
//     只丢一边会留下指向不存在规则集的规则，sing-box 拒绝加载整份配置。
//
// 默认路径（无自定义方案）走 singboxDefaultProfile，输出与 golden 文件
// 逐字节一致——默认行为不许因本次接入而变。
// ============================================================

// singboxGroupTags 是默认方案的组 tag。
//
// 刻意与 Clash 的默认组名不同：singbox.golden 在引入 profile 之前就固定为
// proxy / auto，改名字会让存量用户的 sing-box 订阅里的组名突变。
const (
	sbGroupProxy = "proxy"
	sbGroupAuto  = "auto"
)

// sbDirectTag 兜底直连 tag。
//
// sing-box 内置 direct outbound 可以按 tag 引用，但「内置可用」这件事各版本
// 行为不完全一致；订阅配置要的是确定性，所以显式声明一个。
const sbDirectTag = "DIRECT"

// singboxDefaultProfile 返回 sing-box 的默认整形方案。
//
// 与 defaultRenderProfile 的区别只有组名（proxy / auto 而非中文组名），
// 为的是与 singbox.golden 逐字节一致。
func singboxDefaultProfile() RenderProfile {
	return RenderProfile{
		Groups: []ProxyGroupSpec{
			{
				Name:     sbGroupProxy,
				Type:     "select",
				Members:  []string{sbGroupAuto},
				Selector: allNodesSelector(),
			},
			{
				Name:     sbGroupAuto,
				Type:     "url-test",
				Selector: allNodesSelector(),
				URL:      clashSpeedTestURL,
				Interval: 300,
				// Tolerance 刻意留 0：sing-box 的 urltest 到 1.9 才支持
				// tolerance 字段，往存量订阅里加它会让旧版客户端拒绝加载。
				// 用户在方案里显式设置时才输出。
			},
		},
		// 无 rules：默认只有 route.final，与历史输出一致
		Rules: nil,
	}
}

// expandSingboxGroups 把方案里的策略组翻译成 sing-box outbounds。
//
// proxies 必须是**唯一化之后**的最终列表：组里引用 proxies 段不存在的 tag，
// sing-box 会拒绝加载整份配置（症状同样是「导入成功但节点全空」）。
//
// 返回 (组 outbounds, 是否需要显式 direct outbound, 告警)。
// **按需**而非无条件补 direct：默认方案没有任何组会空、也没有规则引用
// DIRECT，无条件补会往每一份订阅里塞一个没人引用的 outbound——白白改变
// 存量输出（singbox.golden 锁着字节）。
func expandSingboxGroups(specs []ProxyGroupSpec, nodeOutbounds []sbOutbound) ([]sbOutbound, []sbOutbound, bool, bool, []string) {
	var warnings []string
	var extraNodes []sbOutbound
	needsDirect := false
	needsReject := false
	groups := make([]sbOutbound, 0, len(specs))

	// 已定义的组名集合，用于把 Members 里的组名与内置策略区分开
	defined := make(map[string]struct{}, len(specs))
	for _, s := range specs {
		defined[s.Name] = struct{}{}
	}

	nodeMap := make(map[string]sbOutbound, len(nodeOutbounds))
	for _, ob := range nodeOutbounds {
		nodeMap[ob.Tag] = ob
	}

	for _, s := range specs {
		// 成员 = 显式 Members + 选择器选中的节点 tag。
		// Members 里的内置策略（DIRECT / REJECT）必须翻译成 sing-box 的
		// tag：原样留下会变成「引用不存在的 outbound」，客户端拒绝加载。
		members := make([]string, 0, len(s.Members)+len(nodeOutbounds))
		if !isGoogleGroup(s.Name) {
			for _, m := range s.Members {
				if _, isGroup := defined[m]; isGroup {
					members = append(members, m)
					continue
				}
				if _, isNode := nodeMap[m]; isNode {
					members = append(members, m)
					continue
				}
				tag, ok := singboxTarget(m, defined)
				if !ok {
					warnings = append(warnings, fmt.Sprintf(
						"策略组「%s」纳入了「%s」，但它既不是已定义的策略组也不是内置策略或已知节点，已忽略该成员",
						s.Name, m))
					continue
				}
				if tag == "reject" {
					needsReject = true
				}
				if tag == sbDirectTag {
					needsDirect = true
				}
				members = append(members, tag)
			}
		}
		for _, ob := range nodeOutbounds {
			if ob.IsTrafficInfo {
				// 流量信息提示节点绝不能加入自动测速组 (urltest)
				if s.Type == "url-test" || s.Type == "urltest" {
					continue
				}
			}
			if s.Selector.matchesSingbox(ob) {
				members = append(members, ob.Tag)
			}
		}

		// 若策略组指定了 DialerProxy，自动为其成员建立带有 detour 的链式 outbound
		if strings.TrimSpace(s.DialerProxy) != "" {
			entryName := NormalizeDialerProxy(s.DialerProxy)
			if entryName == s.Name {
				warnings = append(warnings, fmt.Sprintf(
					"策略组「%s」的前置代理不能指向自身，已跳过链式代理注入", s.Name))
			} else {
				_, isNode := nodeMap[entryName]
				_, isGroup := defined[entryName]
				_, isBuiltin := singboxBuiltinTags[entryName]
				if !isNode && !isGroup && !isBuiltin {
					warnings = append(warnings, fmt.Sprintf(
						"策略组「%s」指定的前置代理「%s」既不是已知节点也不是已知策略组，无法建立链式代理，已跳过链式注入",
						s.Name, entryName))
				} else {
					var chainedMembers []string
					for _, m := range members {
						if m == entryName || m == "reject" || m == sbDirectTag {
							chainedMembers = append(chainedMembers, m)
							continue
						}
						if node, isNode := nodeMap[m]; isNode {
							chainedTag := fmt.Sprintf("%s ➔ %s", entryName, m)
							if _, exists := nodeMap[chainedTag]; !exists {
								chained := node
								chained.Tag = chainedTag
								chained.Detour = entryName
								extraNodes = append(extraNodes, chained)
								nodeMap[chainedTag] = chained
							}
							chainedMembers = append(chainedMembers, chainedTag)
						} else {
							chainedMembers = append(chainedMembers, m)
						}
					}
					if len(chainedMembers) > 0 {
						members = chainedMembers
					}
				}
			}
		}

		// 类型名规范化到 sing-box 的取值：Clash 叫 select / url-test，
		// sing-box 叫 selector / urltest。不映射的话客户端会因未知 type
		// 拒绝加载整份配置。
		typ := strings.ToLower(s.Type)
		if isGoogleGroup(s.Name) {
			typ = "selector"
		} else {
			switch typ {
			case "select":
				typ = "selector"
			case "url-test":
				typ = "urltest"
			case "fallback", "load-balance":
				warnings = append(warnings, fmt.Sprintf(
					"策略组「%s」的 %s 类型在 sing-box 中没有对应物，已降级为 urltest（自动选最快）——"+
						"故障转移与负载均衡的语义会变化，如需原有效果请改用 Clash 格式输出",
					s.Name, s.Type))
				typ = "urltest"
			case "relay":
				warnings = append(warnings, fmt.Sprintf(
					"策略组「%s」的 relay 链式代理类型在 sing-box 中没有对应群组类型，已降级为 selector",
					s.Name))
				typ = "selector"
			default:
				warnings = append(warnings, fmt.Sprintf(
					"策略组「%s」的类型「%s」在 sing-box 中不受支持，已降级为 selector", s.Name, s.Type))
				typ = "selector"
			}
		}

		ob := sbOutbound{
			Type:      typ,
			Tag:       s.Name,
			Outbounds: members,
		}

		// 空组兜底：sing-box 对空 outbounds 的 selector/urltest 直接拒绝加载。
		// 选 DIRECT 而不是丢弃该组：组名可能被规则引用，丢了就是悬空目标。
		if len(members) == 0 {
			ob.Outbounds = []string{sbDirectTag}
			needsDirect = true
			warnings = append(warnings, fmt.Sprintf(
				"策略组「%s」没有匹配到任何节点，已填入 %s 兜底（否则 sing-box 会拒绝整份配置）",
				s.Name, sbDirectTag))
		}

		if typ == "urltest" {
			ob.URL = defaultStr(s.URL, clashSpeedTestURL)
			if s.Interval > 0 {
				ob.Interval = formatSingboxInterval(s.Interval)
			} else {
				ob.Interval = "5m"
			}
			if s.Tolerance > 0 {
				ob.Tolerance = s.Tolerance
			}
		}

		groups = append(groups, ob)
	}

	return groups, extraNodes, needsDirect, needsReject, warnings
}

// formatSingboxInterval 秒 → sing-box 的时长串（5m / 30s）。
func formatSingboxInterval(sec int) string {
	if sec <= 0 {
		return "5m"
	}
	if sec < 60 {
		return fmt.Sprintf("%ds", sec)
	}
	if sec%60 == 0 {
		return fmt.Sprintf("%dm", sec/60)
	}
	return fmt.Sprintf("%dm%ds", sec/60, sec%60)
}

// sbRouteRule 是 sing-box 的一条路由规则。
//
// 用 map 而非结构体：sing-box 的规则字段随类型差异极大（domain /
// ip_cidr / port / network / rule_set / action…），结构体会退化成几十个
// omitempty 字段，读与写都更累。
type sbRouteRule map[string]any

// sbRuleSet 对应 sing-box route.rule_set 段的一项。
type sbRuleSet struct {
	Type           string `json:"type"`
	Tag            string `json:"tag"`
	Format         string `json:"format,omitempty"`
	URL            string `json:"url,omitempty"`
	Path           string `json:"path,omitempty"`
	DownloadDetour string `json:"download_detour,omitempty"`
	UpdateInterval string `json:"update_interval,omitempty"`
}

// translateClashRules 把 Clash 规则串翻译成 sing-box route rules。
//
// 返回 (rules, final, 告警)。final 为空表示没有 MATCH 兜底——此时调用方
// 应补一个指向主组的 final，否则 sing-box 对未命中流量默认走 direct，
// 与 Clash 的 MATCH 语义相反（Clash 没有 MATCH 时报配置错误）。
func translateClashRules(rules []string, groupNames map[string]struct{}) ([]sbRouteRule, string, []string) {
	var warnings []string
	var out []sbRouteRule
	final := ""

	for i, raw := range rules {
		r, err := parseClashRule(raw)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("第 %d 条规则「%s」无法解析，已忽略", i+1, raw))
			continue
		}

		// 目标映射：组名原样；内置策略翻译；未知目标跳过（悬空引用会让
		// sing-box 拒绝整份配置，而保存期校验已拦过一轮，这里防的是
		// 渲染期组被删导致的动态悬空）
		target, ok := singboxTarget(r.Target, groupNames)
		if !ok {
			warnings = append(warnings, fmt.Sprintf(
				"第 %d 条规则的目标「%s」不是已定义的策略组，已忽略该规则", i+1, r.Target))
			continue
		}

		if r.Type == "MATCH" {
			// MATCH 只能作为 final。Clash 自上而下首次命中即生效，多条 MATCH 时
			// **首条**决定兜底——这里必须与 Clash 的生效语义一致，否则同一份
			// 方案在两种格式下的默认出口不同。保存期已对「MATCH 不在末位」
			// 告警（rules.go），多条 MATCH 会被提示是可疑结构。
			if final == "" {
				final = target
			} else {
				warnings = append(warnings, fmt.Sprintf(
					"第 %d 条 MATCH 的目标是「%s」，但已有更靠前的 MATCH 生效（与 Clash 一致取首条），本条不生效",
					i+1, target))
			}
			continue
		}

		// 若已有更靠前的 MATCH 生效，在 Clash 语义下 MATCH 之后的规则均属不可达死规则。
		// sing-box 会优先匹配 rules 再走 final，若将 MATCH 之后的规则发射进 route.rules，
		// 会导致分流行为与 Clash 产生严重分歧（如 MATCH,A 之后写 DOMAIN,x.com,B）。
		// 故此处严格对齐 Clash 首次命中语义，丢弃 MATCH 之后的死规则并告警。
		if final != "" {
			warnings = append(warnings, fmt.Sprintf(
				"第 %d 条规则「%s」位于 MATCH 之后，在 Clash 中为不可达死规则，已忽略以保持两端分流一致",
				i+1, raw))
			continue
		}

		rule, skip := clashRuleToSingbox(r)
		if skip != "" {
			warnings = append(warnings, fmt.Sprintf("第 %d 条规则「%s」：%s，已忽略", i+1, raw, skip))
			continue
		}
		rule["outbound"] = target
		out = append(out, rule)
	}

	return out, final, warnings
}

// singboxTarget 把 Clash 规则目标翻译成 sing-box outbound tag。
func singboxTarget(target string, groupNames map[string]struct{}) (string, bool) {
	if _, ok := groupNames[target]; ok {
		return target, true
	}
	switch strings.ToUpper(target) {
	case "DIRECT":
		return sbDirectTag, true
	case "REJECT", "REJECT-DROP", "PASS":
		// PASS 在 Clash.Meta 里表示「跳过后续规则交给 final」，
		// sing-box 的 reject 语义不同，但都指向「不放行」
		return "reject", true
	}
	return "", false
}

// clashRuleToSingbox 翻译单条规则的匹配条件。
// 返回 (rule, skipReason)；skipReason 非空表示该类型无对应物，调用方应忽略并告警。
func clashRuleToSingbox(r clashRule) (sbRouteRule, string) {
	rule := sbRouteRule{}
	switch r.Type {
	case "DOMAIN":
		rule["domain"] = splitPayload(r.Payload)
	case "DOMAIN-SUFFIX":
		rule["domain_suffix"] = splitPayload(r.Payload)
	case "DOMAIN-KEYWORD":
		rule["domain_keyword"] = splitPayload(r.Payload)
	case "DOMAIN-REGEX":
		rule["domain_regex"] = splitPayload(r.Payload)
	case "GEOSITE", "GEOIP":
		// sing-box 1.12 起移除了 geosite / geoip 规则字段（1.8 弃用），
		// 原样发射会让客户端拒绝加载**整份配置**。而它的继任者 rule_set
		// 需要用户自己提供可达的规则集地址——硬编码 GitHub 地址对最需要
		// geoip-cn 的国内用户反而不可达。权衡之下选择跳过并指路：
		// 配置保底可加载，用户改用 RULE-SET 后效果不减。
		return nil, fmt.Sprintf("%s 规则需要 sing-box 1.12 以下的字段支持（新版已移除），已忽略——"+
			"可改用 RULE-SET 引用规则集（支持内网或自建地址）", r.Type)
	case "IP-CIDR", "IP-CIDR6", "SRC-IP-CIDR":
		rule["ip_cidr"] = splitPayload(r.Payload)
	case "DST-PORT":
		rule["port"] = splitPayload(r.Payload)
	case "SRC-PORT":
		rule["source_port"] = splitPayload(r.Payload)
	case "NETWORK":
		rule["network"] = strings.ToLower(firstPayload(r.Payload))
	case "PROCESS-NAME":
		rule["process_name"] = splitPayload(r.Payload)
	case "PROCESS-PATH":
		rule["process_path"] = splitPayload(r.Payload)
	case "RULE-SET":
		rule["rule_set"] = splitPayload(r.Payload)
	case "IP-ASN":
		return nil, "IP-ASN 在 sing-box 中没有对应规则类型"
	case "IP-SUFFIX":
		return nil, "IP-SUFFIX 在 sing-box 中没有对应规则类型"
	default:
		return nil, fmt.Sprintf("规则类型 %s 在 sing-box 中不受支持", r.Type)
	}
	return rule, ""
}

// filterDanglingRuleSetRefs 剔除引用了未声明规则集的规则。
func filterDanglingRuleSetRefs(rules []sbRouteRule, declared map[string]struct{}) ([]sbRouteRule, []string) {
	var warnings []string
	out := make([]sbRouteRule, 0, len(rules))
	for _, r := range rules {
		sets, ok := r["rule_set"].([]string)
		if !ok {
			out = append(out, r)
			continue
		}
		var dangling []string
		for _, s := range sets {
			if _, ok := declared[s]; !ok {
				dangling = append(dangling, s)
			}
		}
		if len(dangling) > 0 {
			warnings = append(warnings, fmt.Sprintf(
				"规则引用了未定义的规则集 %s——sing-box 会拒绝加载整份配置，该规则已忽略",
				strings.Join(dangling, "、")))
			continue
		}
		out = append(out, r)
	}
	return out, warnings
}

// buildSingboxRuleSets 把方案里的规则集翻译成 route.rule_set 段。
//
// 只发射**被规则实际引用**的规则集：sing-box 会按声明逐个下载，没人引用的
// 纯属让用户多等一次网络请求，URL 不可达时还可能拖累启动。
// 与 Clash 侧的 pruneUnusedProviders 同一理由。
func buildSingboxRuleSets(providers []RuleProviderSpec, rules []sbRouteRule) []sbRuleSet {
	used := make(map[string]struct{})
	for _, r := range rules {
		if sets, ok := r["rule_set"].([]string); ok {
			for _, s := range sets {
				used[s] = struct{}{}
			}
		}
	}

	var out []sbRuleSet
	for _, p := range providers {
		if _, ok := used[p.Name]; !ok {
			continue
		}
		set := sbRuleSet{
			Type:           "remote",
			Tag:            p.Name,
			DownloadDetour: sbDirectTag,
			UpdateInterval: formatSingboxInterval(p.Interval),
		}
		switch strings.ToLower(p.Format) {
		case "mrs":
			set.Format = "binary"
		default:
			// yaml / text 在 sing-box 里统一按 source（Clash 规则文本）处理
			set.Format = "source"
		}
		if p.URL != "" {
			set.URL = p.URL
		}
		out = append(out, set)
	}
	return out
}

// ---- 辅助 ----

// splitPayload 把逗号分隔的载荷切成字符串切片（sing-box 的数组字段）。
func splitPayload(payload string) []string {
	var out []string
	for _, p := range strings.Split(payload, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// firstPayload 取载荷的首段（geosite / geoip / network 只接受单值）。
func firstPayload(payload string) string {
	parts := splitPayload(payload)
	if len(parts) == 0 {
		return ""
	}
	return parts[0]
}

// ---- 渲染 ----

// renderSingboxWithProfile 按整形方案渲染 sing-box 订阅。
//
// profile 为 nil 时用 singboxDefaultProfile（与历史输出逐字节一致）。
func renderSingboxWithProfile(nodes []model.ProxyNode, profile *RenderProfile) (*RenderedOutput, error) {
	if profile == nil {
		p := singboxDefaultProfile()
		profile = &p
	}

	var nodeOutbounds []sbOutbound
	skipped := 0
	for _, n := range nodes {
		ob, ok := nodeToSingboxOutbound(n)
		if !ok {
			skipped++
			continue
		}
		nodeOutbounds = append(nodeOutbounds, ob)
	}

	if len(nodeOutbounds) == 0 {
		return &RenderedOutput{
			Content:     "",
			ContentType: FormatContentType(model.OutputFormatSingbox),
			Skipped:     skipped,
		}, nil
	}

	// 按订阅源自动生成来源组，挂到主选择组下（与 Clash 行为一致）。
	// 必须在唯一化之前注入，让组名参与撞名保护。
	injected := injectSourceGroups(*profile, nodes, singboxSourceIDs(nodeOutbounds))
	injected = injectProbeDirectRules(injected, nodes)
	profile = &injected

	// 收集预置组名，防止节点 tag 与策略组 tag 撞车
	groupTags := make([]string, 0, len(profile.Groups))
	for _, g := range profile.Groups {
		groupTags = append(groupTags, g.Name)
	}
	renamed := uniquifyOutboundTags(nodeOutbounds, groupTags...)
	nodeTags := make([]string, 0, len(nodeOutbounds))
	for _, outbound := range nodeOutbounds {
		nodeTags = append(nodeTags, outbound.Tag)
	}
	prunedProfile, regionWarnings := pruneEmptyRegionGroups(*profile, nodeTags, func(selector *NodeSelector) bool {
		for _, outbound := range nodeOutbounds {
			if selector.matchesSingbox(outbound) {
				return true
			}
		}
		return false
	})
	profile = &prunedProfile

	warnings := regionWarnings
	groupOutbounds, extraNodes, needsDirect, needsReject, groupWarnings := expandSingboxGroups(profile.Groups, nodeOutbounds)
	warnings = append(warnings, groupWarnings...)
	nodeOutbounds = append(nodeOutbounds, extraNodes...)

	// 规则翻译。组名集合用于判定目标是否存在。
	groupNames := make(map[string]struct{}, len(groupOutbounds))
	for _, g := range groupOutbounds {
		groupNames[g.Tag] = struct{}{}
	}
	routeRules, final, ruleWarnings := translateClashRules(profile.Rules, groupNames)
	warnings = append(warnings, ruleWarnings...)

	// 没有 MATCH 兜底时补一个指向第一个组的 final：
	// sing-box 对未命中流量默认 direct，而 Clash 的 MATCH 语义是「其余全部
	// 走主组」——不补就会让分流规则之外的流量静默直连。
	if final == "" {
		final = sbGroupProxy
		if len(profile.Groups) > 0 {
			final = profile.Groups[0].Name
		}
		warnings = append(warnings, fmt.Sprintf(
			"方案没有 MATCH 兜底规则，未命中流量将走「%s」（sing-box 未命中默认直连，与 Clash 不同）", final))
	}

	// 规则集：只发射被引用的，且与规则同去同留
	ruleSets := buildSingboxRuleSets(profile.Providers, routeRules)

	// 引用未声明规则集的规则必须剔除：sing-box 遇到 rule_set 指向不存在
	// 的规则集会拒绝加载整份配置。保存期校验拦过一轮，这里防的是渲染期
	// 规则集被删导致的动态悬空。
	declaredSets := make(map[string]struct{}, len(ruleSets))
	for _, rs := range ruleSets {
		declaredSets[rs.Tag] = struct{}{}
	}
	routeRules, danglingWarnings := filterDanglingRuleSetRefs(routeRules, declaredSets)
	warnings = append(warnings, danglingWarnings...)

	// 兜底 outbound 按需追加在最后：没人引用就不出现，默认输出的字节
	// 与接入 profile 之前保持一致（singbox.golden 锁着这一点）。
	//
	// 「有人引用」的判定同时覆盖组兜底注入、规则目标以及 route.final：
	// 若 MATCH,DIRECT 或未命中走直连时，必须显式声明 direct outbound。
	if needsDirect || final == sbDirectTag || rulesNeedTarget(routeRules, sbDirectTag) {
		groupOutbounds = append(groupOutbounds, sbOutbound{Type: "direct", Tag: sbDirectTag})
	}
	if needsReject || final == "reject" || rulesNeedTarget(routeRules, "reject") {
		groupOutbounds = append(groupOutbounds, sbOutbound{Type: "block", Tag: "reject"})
	}

	// 调和节点 detour：清理悬空或自引用的 detour 目标，防止 sing-box 内核校验报错
	var detourWarnings []string
	nodeOutbounds, detourWarnings = reconcileDetours(nodeOutbounds, groupOutbounds)
	warnings = append(warnings, detourWarnings...)

	route := sbRoute{Final: final}
	if len(routeRules) > 0 {
		route.Rules = routeRules
	}
	if len(ruleSets) > 0 {
		route.RuleSet = ruleSets
	}

	// 渲染前终检：断言引用完整性，拦住重名 tag、悬空 final/规则/组成员、以及成环
	if err := validateSingboxConfig(nodeOutbounds, groupOutbounds, route); err != nil {
		return nil, fmt.Errorf("sing-box 配置引用完整性校验失败: %w", err)
	}

	// 节点在前、组在后、兜底在最后：顺序即 outbounds 数组顺序，
	// sing-box 不要求特定顺序，但这个排法最易读。
	grouped := append([]any{}, toAnySlice(nodeOutbounds)...)
	grouped = append(grouped, toAnySlice(groupOutbounds)...)

	cfg := sbConfig{
		Outbounds: grouped,
		Route:     route,
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("序列化 sing-box 配置失败: %w", err)
	}
	content := string(raw)
	if err := assertParseableJSON(content); err != nil {
		return nil, err
	}

	return &RenderedOutput{
		Content:     content,
		ContentType: FormatContentType(model.OutputFormatSingbox),
		NodeCount:   len(nodeOutbounds),
		Skipped:     skipped,
		Renamed:     renamed,
		Warnings:    warnings,
	}, nil
}

// rulesNeedTarget 判断是否有规则把流量指给指定 outbound tag。
//
// sing-box 内置 direct / reject outbound 可被引用，但订阅配置追求确定性：
// 用到了才显式声明，与组兜底的处理一致。
func rulesNeedTarget(rules []sbRouteRule, tag string) bool {
	for _, r := range rules {
		if r["outbound"] == tag {
			return true
		}
	}
	return false
}

func toAnySlice[T any](in []T) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}

// reconcileDetours 校验并调和所有 outbound 的 detour。
// 若 outbound 指定的 detour 在最终配置中不存在（既非节点 outbound 也非策略组 outbound 或内置 tag），
// 或指向自身成环，则自动移除该 outbound 的 detour 并追加警告，
// 彻底杜绝 sing-box 启动报 "outbound [...] not found" 导致整份订阅失效。
func reconcileDetours(nodeOutbounds []sbOutbound, groupOutbounds []sbOutbound) ([]sbOutbound, []string) {
	validTags := make(map[string]struct{}, len(nodeOutbounds)+len(groupOutbounds)+len(singboxBuiltinTags))
	for k := range singboxBuiltinTags {
		validTags[k] = struct{}{}
	}
	for _, ob := range nodeOutbounds {
		validTags[ob.Tag] = struct{}{}
	}
	for _, g := range groupOutbounds {
		validTags[g.Tag] = struct{}{}
	}

	var warnings []string
	for i := range nodeOutbounds {
		dt := NormalizeDialerProxy(nodeOutbounds[i].Detour)
		nodeOutbounds[i].Detour = dt
		if dt == "" {
			continue
		}
		if dt == nodeOutbounds[i].Tag {
			warnings = append(warnings, fmt.Sprintf(
				"节点「%s」的 detour 指向自身，已自动清除", nodeOutbounds[i].Tag))
			nodeOutbounds[i].Detour = ""
			continue
		}
		if _, ok := validTags[dt]; !ok {
			warnings = append(warnings, fmt.Sprintf(
				"节点「%s」引用的前置代理 (detour)「%s」不存在，已自动移除避免内核报错",
				nodeOutbounds[i].Tag, dt))
			nodeOutbounds[i].Detour = ""
			continue
		}
	}
	return nodeOutbounds, warnings
}
