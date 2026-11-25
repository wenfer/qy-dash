package subscriber

import (
	"fmt"
	"sort"
	"strings"

	"qy-dash/internal/model"
)

// ============================================================
// 按订阅源自动分组
//
// 需求：每个订阅源、以及系统自建节点，各自成为一个独立的策略组，
// 并统一挂在「主选择组」（🚀 节点选择 / proxy）下面，客户端里进入主组
// 下拉即可看到「订阅源 A / 订阅源 B / 自建节点」等来源组，进组再选具体节点。
//
// 设计约束：
//   - 只对**带来源标注**的节点生效。测试里手工构造的节点没有 SourceID，
//     注入器直接返回原 profile——golden 字节基线不受影响。
//   - 只对**本次渲染实际存在**的来源生成组，避免生成永远为空的组。
//   - 不碰用户自定义组的筛选条件；只在主组的 Members 末尾追加来源组名。
//   - 主组若是「全选」且所有节点都有来源，转成纯组合组（Selector=nil），
//     否则节点会在主组和来源组里各出现一次，下拉又长又乱。
// ============================================================

const (
	// builtinSourceID 是系统自建节点在 FetchBuiltinNodes 里被打上的来源 ID。
	builtinSourceID = "builtin_xray"
	// builtinGroupName 是自建节点在来源组里的显示名（比原始 SourceName 更短）。
	builtinGroupName = "自建节点"
)

// sourceIDOf 返回节点的来源 ID，用于按来源聚类。
// 自建节点无论通过哪种途径被标记（IsBuiltin / SourceName / SourceID），
// 都归一到 builtinSourceID，避免同一批自建节点被拆成多个组。
func sourceIDOf(n model.ProxyNode) string {
	if n.IsBuiltin || n.SourceName == "本系统自建节点" {
		return builtinSourceID
	}
	if n.SourceID != "" {
		return n.SourceID
	}
	return ""
}

// sourceMeta 是生成一个来源组所需的最小信息。
type sourceMeta struct {
	id    string
	name  string
	order int
}

// injectSourceGroups 根据本次渲染实际包含的节点，按来源自动生成策略组并挂到主组下。
//
// nodes：原始节点列表（带 SourceName / SourceOrder / IsBuiltin），用于确定组名与顺序。
// renderedSourceIDs：本格式实际渲染出的节点来源 ID 集合（由渲染后的结构收集），
//
//	用于跳过被格式过滤掉的来源（如标准 Clash 跳过 REALITY），避免生成空组。
//	集合里含空字符串表示存在无来源标注的节点，此时不清空主组的全选选择器。
//
// 返回注入后的 profile；任何不满足注入条件的情形都原样返回。
func injectSourceGroups(profile RenderProfile, nodes []model.ProxyNode, renderedSourceIDs map[string]struct{}) RenderProfile {
	if len(renderedSourceIDs) == 0 {
		return profile
	}

	// 建立来源 ID → 显示信息 的映射。
	metas := make(map[string]sourceMeta, len(nodes))
	for _, n := range nodes {
		sid := sourceIDOf(n)
		if sid == "" {
			continue
		}
		if _, exists := metas[sid]; exists {
			continue
		}
		name := strings.TrimSpace(n.SourceName)
		if sid == builtinSourceID {
			name = builtinGroupName
		} else if name == "" {
			name = sid
		}
		metas[sid] = sourceMeta{id: sid, name: name, order: n.SourceOrder}
	}
	if len(metas) == 0 {
		return profile
	}

	// 只保留本次渲染里真的有节点的来源。
	clusters := make([]sourceMeta, 0, len(metas))
	for sid := range renderedSourceIDs {
		if m, ok := metas[sid]; ok {
			clusters = append(clusters, m)
		}
	}
	if len(clusters) == 0 {
		return profile
	}

	// 按订阅源顺序（SortOrder）排列，保证来源组顺序与用户配置一致。
	sort.SliceStable(clusters, func(i, j int) bool {
		if clusters[i].order != clusters[j].order {
			return clusters[i].order < clusters[j].order
		}
		return clusters[i].id < clusters[j].id
	})

	// 组名唯一化：既要避开已有组名，也要避开来源之间的重名。
	used := make(map[string]struct{}, len(profile.Groups)+len(clusters))
	for _, g := range profile.Groups {
		used[g.Name] = struct{}{}
	}
	groupNames := make([]string, 0, len(clusters))
	for _, c := range clusters {
		name := c.name
		for suffix := 2; ; suffix++ {
			if _, dup := used[name]; !dup {
				break
			}
			name = fmt.Sprintf("%s (%d)", c.name, suffix)
		}
		used[name] = struct{}{}
		groupNames = append(groupNames, name)
	}

	// 构造来源组：select 类型，Selector 仅按 SourceID 选人。
	// 刻意不设 ExcludeInvalid/ExcludeSongzhong：来源组的职责只是「按来源归类」，
	// 与默认主组的 allNodesSelector 行为保持一致。若在这里过滤存活/送中，
	// 未经巡检的节点会让整个来源组变空、被调和逻辑删除，表现为「订阅源消失了」。
	sourceSpecs := make([]ProxyGroupSpec, 0, len(clusters))
	for i, c := range clusters {
		sourceSpecs = append(sourceSpecs, ProxyGroupSpec{
			Name: groupNames[i],
			Type: "select",
			Selector: &NodeSelector{
				SourceIDs:       map[string]struct{}{c.id: {}},
				IncludeFronting: true,
			},
		})
	}

	result := profile
	result.Groups = append([]ProxyGroupSpec(nil), profile.Groups...)

	// 挂到主组下。
	mainIdx := findMainGroupIndex(profile)
	if mainIdx >= 0 {
		g := result.Groups[mainIdx]
		seen := make(map[string]struct{}, len(g.Members)+len(groupNames))
		members := make([]string, 0, len(g.Members)+len(groupNames))
		for _, m := range g.Members {
			if _, dup := seen[m]; dup {
				continue
			}
			seen[m] = struct{}{}
			members = append(members, m)
		}
		for _, name := range groupNames {
			if _, dup := seen[name]; dup {
				continue
			}
			seen[name] = struct{}{}
			members = append(members, name)
		}
		g.Members = members

		// 全选主组转成纯组合组，避免节点在主组与来源组里各出现一次。
		// 仅当所有渲染节点都有来源时才转——否则无来源节点会从主组消失。
		if _, hasUnsourced := renderedSourceIDs[""]; !hasUnsourced && isAllNodesSelector(g.Selector) {
			g.Selector = nil
		}
		result.Groups[mainIdx] = g
	}

	result.Groups = append(result.Groups, sourceSpecs...)
	return result
}

// findMainGroupIndex 找到「主选择组」的下标。
// 优先取 MATCH 规则指向的组（用户自定义方案的主出口），
// 否则退回第一个 select 组，再退回第一个组。
func findMainGroupIndex(profile RenderProfile) int {
	for _, r := range profile.Rules {
		parts := strings.SplitN(r, ",", 2)
		if len(parts) < 2 || !strings.EqualFold(strings.TrimSpace(parts[0]), "MATCH") {
			continue
		}
		target := strings.TrimSpace(parts[1])
		for i, g := range profile.Groups {
			if g.Name == target {
				return i
			}
		}
	}
	for i, g := range profile.Groups {
		if g.Type == "select" {
			return i
		}
	}
	if len(profile.Groups) > 0 {
		return 0
	}
	return -1
}

// isAllNodesSelector 判断选择器是否为「全选空条件」（defaultRenderProfile 的主组形态）。
func isAllNodesSelector(s *NodeSelector) bool {
	return s != nil &&
		s.Filter == nil && s.Exclude == nil &&
		len(s.Protocols) == 0 && len(s.Regions) == 0 && len(s.SourceIDs) == 0 &&
		!s.ExcludeSongzhong && !s.ExcludeInvalid && !s.IncludeFronting && !s.OnlySelfBuilt
}

// clashSourceIDs 从渲染后的 Clash 代理项收集来源 ID 集合。
func clashSourceIDs(proxies []clashProxy) map[string]struct{} {
	ids := make(map[string]struct{}, len(proxies))
	for _, p := range proxies {
		ids[p.SourceID] = struct{}{}
	}
	return ids
}

// singboxSourceIDs 从渲染后的 sing-box outbound 收集来源 ID 集合。
func singboxSourceIDs(outbounds []sbOutbound) map[string]struct{} {
	ids := make(map[string]struct{}, len(outbounds))
	for _, ob := range outbounds {
		ids[ob.SourceID] = struct{}{}
	}
	return ids
}

// shoesSourceIDs 从渲染后的 shoes 节点收集来源 ID 集合。
func shoesSourceIDs(nodes []shoesNode) map[string]struct{} {
	ids := make(map[string]struct{}, len(nodes))
	for _, n := range nodes {
		ids[n.SourceID] = struct{}{}
	}
	return ids
}
