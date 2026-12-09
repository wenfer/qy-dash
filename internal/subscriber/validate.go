package subscriber

import (
	"fmt"
	"net/url"
	"strings"

	"qy-dash/internal/model"
)

// ============================================================
// 整形方案的保存期校验
//
// 分工：这里只查「配置自身是否自洽」——组名是否重复、规则是否引用了不存在
// 的组或规则集、载荷格式对不对。节点集合相关的动态缺口（组选不中任何节点）
// 查不了，那是渲染期 reconcileGroups 的职责。
//
// 返回 (warnings, error) 而不是只返回 error：有些问题能确定是错的（引用不
// 存在的组 → 客户端拒绝加载整份配置），有些只是可疑（用了未识别的规则类型，
// 可能是新版内核的新特性）。把后者当错误会挡住合法配置，当没事又会让用户
// 带着一个不生效的规则上线。
// ============================================================

// validGroupTypes 受支持的策略组类型。
var validGroupTypes = map[model.SubProxyGroupType]struct{}{
	model.GroupTypeSelect:      {},
	model.GroupTypeURLTest:     {},
	model.GroupTypeFallback:    {},
	model.GroupTypeLoadBalance: {},
	model.GroupTypeRelay:       {},
}

// latencyGroupTypes 需要测速参数的组类型。
var latencyGroupTypes = map[model.SubProxyGroupType]struct{}{
	model.GroupTypeURLTest:     {},
	model.GroupTypeFallback:    {},
	model.GroupTypeLoadBalance: {},
}

var validProviderBehaviors = map[string]struct{}{
	"domain": {}, "ipcidr": {}, "classical": {},
}

var validProviderTypes = map[string]struct{}{
	"http": {}, "file": {}, "inline": {},
}

// ValidateProfile 校验一份整形方案，供创建/更新接口调用。
func ValidateProfile(p *model.SubProfile) ([]string, error) {
	if p == nil {
		return nil, fmt.Errorf("方案为空")
	}
	if strings.TrimSpace(p.Name) == "" {
		return nil, fmt.Errorf("方案名称不能为空")
	}

	var warnings []string

	if p.NodePipeline != nil {
		if err := validateNodePipeline(p.NodePipeline); err != nil {
			return warnings, err
		}
	}

	groupNames, groupWarnings, err := validateProfileGroups(p.Groups)
	if err != nil {
		return warnings, err
	}
	warnings = append(warnings, groupWarnings...)

	providerNames, providerWarnings, err := validateProfileProviders(p.RuleProviders)
	if err != nil {
		return warnings, err
	}
	warnings = append(warnings, providerWarnings...)

	ruleWarnings, err := validateProfileRules(p.Rules, providerNames)
	if err != nil {
		return warnings, err
	}
	warnings = append(warnings, ruleWarnings...)

	// 规则目标必须是已定义的组或内置策略。
	// 这是整套校验里最关键的一条：目标不存在时客户端拒绝加载**整份配置**，
	// 且不报错，用户只看到节点全空。
	for i, raw := range p.Rules {
		r, perr := parseClashRule(raw)
		if perr != nil {
			continue // 结构性错误上面已拦下
		}
		target := strings.TrimSpace(r.Target)
		if _, ok := groupNames[target]; ok {
			continue
		}
		normTarget := target
		if normTarget == "直连" {
			normTarget = "DIRECT"
		} else if normTarget == "拒绝" || normTarget == "拦截" {
			normTarget = "REJECT"
		}
		if _, ok := clashReservedPolicies[strings.ToUpper(normTarget)]; ok {
			continue
		}
		return warnings, fmt.Errorf(
			"第 %d 条规则的目标「%s」既不是已定义的策略组，也不是内置策略——客户端会拒绝加载整份配置",
			i+1, r.Target)
	}

	// 有组但没有任何规则：组定义了却没人用得上，流量不会按预期分流。
	// 不是错误（用户可能正在分步配置），但必须提醒。
	if len(p.Groups) > 0 && len(p.Rules) == 0 {
		warnings = append(warnings,
			"定义了策略组但没有任何分流规则，流量不会按组分流——通常至少需要一条 MATCH")
	}

	return warnings, nil
}

func validateProfileGroups(groups []model.ProxyGroupDef) (map[string]struct{}, []string, error) {
	var warnings []string
	names := make(map[string]struct{}, len(groups))

	for i, g := range groups {
		name := strings.TrimSpace(g.Name)
		if name == "" {
			return nil, warnings, fmt.Errorf("第 %d 个策略组的名称不能为空", i+1)
		}
		if _, dup := names[name]; dup {
			return nil, warnings, fmt.Errorf("策略组名「%s」重复", name)
		}
		if _, reserved := clashReservedPolicies[strings.ToUpper(name)]; reserved {
			return nil, warnings, fmt.Errorf("策略组名「%s」与 Clash 内置策略冲突", name)
		}
		// 组名会被拼进 "TYPE,PAYLOAD,TARGET" 这种以逗号分隔的规则串里，
		// 名字里带逗号会把一条规则切成多段，产出语法正确但语义错乱的配置
		if strings.ContainsAny(name, ",\n\r") {
			return nil, warnings, fmt.Errorf("策略组名「%s」不能包含逗号或换行", name)
		}
		if _, ok := validGroupTypes[g.Type]; !ok {
			return nil, warnings, fmt.Errorf("策略组「%s」的类型「%s」不受支持", name, g.Type)
		}
		// 正则必须能编译，否则该组会选不中任何节点
		if _, err := compileSelector(g); err != nil {
			return nil, warnings, err
		}
		if _, needsLatency := latencyGroupTypes[g.Type]; needsLatency && g.URL == "" {
			warnings = append(warnings, fmt.Sprintf(
				"策略组「%s」是 %s 类型但未填测速地址，将使用默认地址 %s",
				name, g.Type, clashSpeedTestURL))
		}
		if g.Type == model.GroupTypeRelay {
			warnings = append(warnings, fmt.Sprintf(
				"策略组「%s」使用了已废弃的 relay 类型（Mihomo/新版 Clash 已移除），系统在输出时已自动兼容转换为 dialer-proxy 链式节点，建议在配置中将该组改为 select",
				name))
		}
		if dp := strings.TrimSpace(g.DialerProxy); dp != "" {
			if dp == name {
				return nil, warnings, fmt.Errorf("策略组「%s」的 dialer-proxy 不能指向自身", name)
			}
		}
		names[name] = struct{}{}
	}

	// Includes 必须指向已定义的组或内置策略
	for _, g := range groups {
		for _, rawInc := range g.Includes {
			inc := strings.TrimSpace(rawInc)
			if _, ok := names[inc]; ok {
				continue
			}
			normInc := inc
			if normInc == "直连" {
				normInc = "DIRECT"
			} else if normInc == "拒绝" || normInc == "拦截" {
				normInc = "REJECT"
			}
			if _, ok := clashReservedPolicies[strings.ToUpper(normInc)]; ok {
				if g.Type == model.GroupTypeRelay {
					return nil, warnings, fmt.Errorf(
						"链式代理组「%s」不能包含内置策略「%s」（Clash/Mihomo 规范要求 relay 组仅能包含节点或代理策略组）",
						g.Name, rawInc)
				}
				continue
			}
			return nil, warnings, fmt.Errorf(
				"策略组「%s」纳入了「%s」，但它既不是已定义的策略组也不是内置策略", g.Name, rawInc)
		}
	}

	// 复用渲染期的成环判定：组之间互相纳入会让内核的拓扑排序失败
	asGroups := make([]clashGroup, 0, len(groups))
	for _, g := range groups {
		asGroups = append(asGroups, clashGroup{Name: g.Name, Proxies: g.Includes})
	}
	if err := assertNoGroupCycle(asGroups, names); err != nil {
		return nil, warnings, err
	}

	return names, warnings, nil
}

func validateProfileProviders(providers []model.RuleProviderDef) (map[string]struct{}, []string, error) {
	var warnings []string
	names := make(map[string]struct{}, len(providers))

	for i, p := range providers {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			return nil, warnings, fmt.Errorf("第 %d 个规则集的名称不能为空", i+1)
		}
		if _, dup := names[name]; dup {
			return nil, warnings, fmt.Errorf("规则集名「%s」重复", name)
		}

		typ := strings.TrimSpace(p.Type)
		if typ == "" {
			typ = "http"
		}
		if _, ok := validProviderTypes[typ]; !ok {
			return nil, warnings, fmt.Errorf("规则集「%s」的类型「%s」不受支持（http/file/inline）", name, typ)
		}

		behavior := strings.TrimSpace(p.Behavior)
		if behavior != "" {
			if _, ok := validProviderBehaviors[behavior]; !ok {
				return nil, warnings, fmt.Errorf(
					"规则集「%s」的 behavior「%s」不受支持（domain/ipcidr/classical）", name, behavior)
			}
		} else {
			warnings = append(warnings, fmt.Sprintf(
				"规则集「%s」未指定 behavior，将按 classical 处理；若规则集内容是纯域名或纯 IP 段，"+
					"填对 behavior 才能被正确解析", name))
		}

		if typ == "http" {
			raw := strings.TrimSpace(p.URL)
			if raw == "" {
				return nil, warnings, fmt.Errorf("规则集「%s」是 http 类型，必须填写 URL", name)
			}
			u, err := url.Parse(raw)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
				return nil, warnings, fmt.Errorf(
					"规则集「%s」的 URL 必须是 http/https 地址", name)
			}
		}

		// 非 lazy 是个容易踩的坑，显式提醒
		if p.Lazy != nil && !*p.Lazy {
			warnings = append(warnings, fmt.Sprintf(
				"规则集「%s」关闭了 lazy：客户端启动时会同步拉取它，URL 不可达且本地无缓存时"+
					"**整个客户端会起不来**。除非确有必要，建议保持开启", name))
		}

		names[name] = struct{}{}
	}
	return names, warnings, nil
}

func validateNodePipeline(np *model.NodePipelineConfig) error {
	if np == nil {
		return nil
	}
	if err := ValidateRenameTemplate(np.RenameTemplate); err != nil {
		return err
	}
	switch np.DedupBy {
	case "", model.DedupByFullLink, model.DedupByHostPort, model.DedupByName:
	default:
		return fmt.Errorf("不支持的去重模式: %q", np.DedupBy)
	}
	switch np.SortBy {
	case "", model.SortByRegion, model.SortBySource, model.SortByName:
	default:
		return fmt.Errorf("不支持的排序模式: %q", np.SortBy)
	}
	if np.MaxNodes < 0 {
		return fmt.Errorf("节点上限 (max_nodes) 不能为负数")
	}
	return nil
}
