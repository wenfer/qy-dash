package subscriber

import "fmt"

// pruneEmptyRegionGroups runs against the nodes supported by the target client,
// before its renderer can inject DIRECT into an empty group. It returns a copy
// so a shared profile can still be rendered for another format or node set.
func pruneEmptyRegionGroups(profile RenderProfile, nodeNames []string, matches func(*NodeSelector) bool) (RenderProfile, []string) {
	available := make(map[string]bool, len(nodeNames)+len(profile.Groups))
	for _, name := range nodeNames {
		available[name] = true
	}
	for _, group := range profile.Groups {
		if matches(group.Selector) {
			available[group.Name] = true
		}
	}
	// Composite region groups count as usable only if they reach a real node.
	// DIRECT/REJECT and cycles without nodes do not make a region available.
	for changed := true; changed; {
		changed = false
		for _, group := range profile.Groups {
			if available[group.Name] || isGoogleGroup(group.Name) {
				continue
			}
			for _, member := range group.Members {
				if available[member] {
					available[group.Name] = true
					changed = true
					break
				}
			}
		}
	}

	removed := make(map[string]bool)
	var warnings []string
	for _, group := range profile.Groups {
		regional := group.Selector != nil && len(group.Selector.Regions) > 0 || detectRegionCode(group.Name) != ""
		if regional && !available[group.Name] {
			removed[group.Name] = true
			warnings = append(warnings, fmt.Sprintf("地区策略组「%s」没有可用节点，已省略该组及引用它的分流规则", group.Name))
		}
	}
	if len(removed) == 0 {
		return profile, nil
	}

	result := RenderProfile{Providers: profile.Providers}
	for _, group := range profile.Groups {
		if removed[group.Name] {
			continue
		}
		members := make([]string, 0, len(group.Members))
		for _, member := range group.Members {
			if !removed[member] {
				members = append(members, member)
			}
		}
		group.Members = members
		result.Groups = append(result.Groups, group)
	}
	for _, rule := range profile.Rules {
		if !removed[clashRuleTarget(rule)] {
			result.Rules = append(result.Rules, rule)
		}
	}
	// If every configured region is empty, expose the actual remaining nodes
	// through a neutral selector rather than keeping a false regional identity.
	if len(result.Groups) == 0 {
		name := "节点选择"
		for suffix := 2; available[name]; suffix++ {
			name = fmt.Sprintf("节点选择 %d", suffix)
		}
		result.Groups = []ProxyGroupSpec{{Name: name, Type: "select", Selector: allNodesSelector()}}
	}
	return result, warnings
}
