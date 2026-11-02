package subscriber

import "strings"

// ============================================================
// 渲染期调和
//
// 保存方案时能查的只有「配置自身是否自洽」。节点集合要到渲染期才确定，
// 而它随时会把一个保存时完全合法的组变成空组：
//
//   - 规则链的 filter / limit 把成员筛干或截断掉
//   - meta=false 跳过 REALITY 与 Meta 独有协议（hysteria2/tuic/anytls）
//   - nodeToClashProxy 返回 false（缺 uuid/password、Host 空、协议不支持）
//   - 单个上游源拉取失败，该源的节点整批缺席（只有全部源失败才会降级）
//   - 后序规则重命名，使用户按旧名写的正则失配
//
// 而 Clash 对空策略组、悬空引用都是拒绝加载**整份配置**，症状是「导入成功
// 但节点全空」。所以渲染期必须有一道调和：把这些动态缺口补成合法配置，
// 并把补了什么如实回显给用户。
// ============================================================

// clashFallbackPolicy 空组的兜底成员。
//
// 选 DIRECT 而不是 REJECT：组空了是「没有节点符合条件」，直连虽然不走代理
// 但至少通；REJECT 会让命中该组的流量全部断掉，比配置失效更难排查。
const clashFallbackPolicy = "DIRECT"

// reconcileGroups 把展开后的策略组调和成一份 Clash 必定能加载的配置。
//
// 核心不变式：**被 rules 引用的组永不删除**——成员为空时注入 DIRECT 兜底。
// 其余空组一律删除（包括只被别的组引用的），因为一个名叫「日本」却只含
// DIRECT 的组会骗到用户，而剪枝会同步摘掉悬空的成员引用，删除是安全的。
//
// 为什么不是「把孤立规则改指到别的组」：那等于悄悄改写用户的分流意图。
// 对规则目标注入 DIRECT 是唯一既保持配置有效、又不伪造用户意图的做法。
//
// 返回调和后的组、以及给用户看的告警文案。
func reconcileGroups(groups []clashGroup, rules []string) ([]clashGroup, []string) {
	var warnings []string

	// 只有「规则目标」才保护一个空组，**组成员引用不保护**。
	//
	// 理由有两层。第一层是安全性：假设主组的成员是 [香港组, 日本组, 美国组]，
	// 而今天上游一个日本节点都没有。若保留日本组并填入 DIRECT，用户在客户端
	// 里选中「日本组」会以为自己走了日本节点，实际是直连——这比组消失危险得多。
	// 组为空就该从候选里消失。
	//
	// 第二层是必要性：删掉一个被别的组引用的组是**安全**的，因为下面的剪枝
	// 会同步摘掉悬空的成员引用，引用方只是少一个成员。而规则目标悬空无法这样
	// 修补（只能改指，等于偷偷改写用户的分流意图），所以只有规则值得保护。
	referenced := make(map[string]struct{}, len(groups))
	for _, r := range rules {
		if t := clashRuleTarget(r); t != "" {
			referenced[t] = struct{}{}
		}
	}
	groupNames := make(map[string]struct{}, len(groups))
	for _, g := range groups {
		groupNames[g.Name] = struct{}{}
	}

	// 剪枝必须迭代到不动点：删掉一个空组会让引用它的组少一个成员，
	// 那个组可能因此也变空。一轮扫描只能发现第一层。
	kept := groups
	for {
		alive := make(map[string]struct{}, len(kept))
		for _, g := range kept {
			alive[g.Name] = struct{}{}
		}

		next := make([]clashGroup, 0, len(kept))
		changed := false
		for _, g := range kept {
			// 摘掉指向已被删除的组的成员引用
			members := make([]string, 0, len(g.Proxies))
			for _, m := range g.Proxies {
				normM := m
				if normM == "直连" {
					normM = "DIRECT"
					changed = true
				} else if normM == "拒绝" || normM == "拦截" {
					normM = "REJECT"
					changed = true
				}
				if _, wasGroup := groupNames[normM]; wasGroup {
					if _, stillAlive := alive[normM]; !stillAlive {
						changed = true
						continue
					}
				}
				members = append(members, normM)
			}
			g.Proxies = members

			if len(g.Proxies) > 0 {
				next = append(next, g)
				continue
			}
			// 空组：被引用的留下等兜底，没人引用的直接丢
			if _, isReferenced := referenced[g.Name]; isReferenced {
				next = append(next, g)
				continue
			}
			warnings = append(warnings,
				"策略组「"+g.Name+"」没有匹配到任何节点，且无规则引用，已移除")
			changed = true
		}

		kept = next
		if !changed {
			break
		}
	}

	// 剩下的空组都是被引用的，注入兜底成员让配置保持可加载
	for i := range kept {
		if len(kept[i].Proxies) == 0 {
			kept[i].Proxies = []string{clashFallbackPolicy}
			if kept[i].Type == "relay" {
				kept[i].Type = "select"
				warnings = append(warnings,
					"策略组「"+kept[i].Name+"」为 relay 类型但未匹配到任何节点，已降级为 select 并填入 "+
						clashFallbackPolicy+" 兜底（relay 组不可包含 DIRECT）")
			} else {
				warnings = append(warnings,
					"策略组「"+kept[i].Name+"」没有匹配到任何节点，已填入 "+
						clashFallbackPolicy+" 兜底（否则客户端会拒绝整份配置）")
			}
		}
	}

	// 防退化：若方案中定义了策略组但全部因未匹配到节点被剔除，
	// 保留首个策略组并注入 DIRECT 兜底，防止产出无任何策略组的退化配置
	if len(kept) == 0 && len(groups) > 0 {
		g := groups[0]
		g.Proxies = []string{clashFallbackPolicy}
		if g.Type == "relay" {
			g.Type = "select"
		}
		kept = []clashGroup{g}
		warnings = append(warnings,
			"所有策略组均未匹配到节点，保留首个策略组「"+g.Name+"」并填入 "+
				clashFallbackPolicy+" 兜底（否则配置无任何策略组，客户端会拒绝加载）")
	}

	return kept, warnings
}

// retargetOrphanRules 把指向已不存在的组的规则改指到兜底目标。
//
// 走到这一步说明用户的规则引用了一个被整组删掉的组。保留原目标会让 Clash
// 拒绝整份配置；丢弃规则则会静默改变分流结果（该走代理的流量变成直连）。
// 两害相权取「改指 + 明确告警」：配置仍然可用，且用户知道哪条规则被动了。
//
// fallback 必须是一个**确定存在且非空**的组名，由调用方保证。
func retargetOrphanRules(rules []string, groups []clashGroup, fallback string) ([]string, []string) {
	if len(rules) == 0 {
		return rules, nil
	}
	groupNames := make(map[string]struct{}, len(groups))
	for _, g := range groups {
		groupNames[g.Name] = struct{}{}
	}

	var warnings []string
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		target := clashRuleTarget(r)
		if target == "" {
			warnings = append(warnings, "规则「"+r+"」解析不出策略目标，已忽略")
			continue
		}
		normTarget := target
		if normTarget == "直连" {
			normTarget = "DIRECT"
		} else if normTarget == "拒绝" || normTarget == "拦截" {
			normTarget = "REJECT"
		}
		if normTarget != target {
			cr, err := parseClashRule(r)
			if err == nil {
				cr.Target = normTarget
				out = append(out, cr.String())
				continue
			}
		}

		_, isGroup := groupNames[target]
		_, isReserved := clashReservedPolicies[strings.ToUpper(target)]
		if isGroup || isReserved {
			out = append(out, r)
			continue
		}
		if fallback == "" {
			warnings = append(warnings, "规则「"+r+"」的目标「"+target+"」不存在，已忽略")
			continue
		}
		cr, err := parseClashRule(r)
		if err != nil {
			warnings = append(warnings, "规则「"+r+"」解析不出策略目标，已忽略")
			continue
		}
		cr.Target = fallback
		out = append(out, cr.String())
		warnings = append(warnings,
			"规则「"+r+"」的目标「"+target+"」已不存在，改指到「"+fallback+"」")
	}
	return out, warnings
}
