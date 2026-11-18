package subscriber

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ============================================================
// 配置引用完整性
//
// Clash / mihomo 对以下任一情况都拒绝加载**整份配置**，而且不给有效报错——
// 用户看到的是「订阅导入成功但节点全空」，极难排查：
//
//   - proxies 里出现重名
//   - rules 的策略目标指向不存在的策略组
//   - 策略组成员指向不存在的 proxy 或组
//   - 策略组的 proxies 为空
//
// 本文件把这些不变式收敛成渲染路径上的一道硬断言。宁可返回错误走降级
// （服务旧缓存 / 502），也不能发出一份客户端必然静默拒绝的配置。
//
// 写成不依赖 model.ProxyNode 的形态，是为了后续 sing-box 能复用同一套
// 判定——它的完整性模型不同（route.final + outbounds tag），但「目标必须
// 可解析、成员不能为空」这两条是共通的。
// ============================================================

// clashReservedPolicies 是 Clash 内置策略，可直接作规则目标或组成员，无需定义。
//
// GLOBAL 由内核自动生成；PASS / REJECT-DROP 仅 mihomo 支持，此处一并放行，
// 非 Meta 格式下的降级由渲染层决定，不在完整性判定里管。
var clashReservedPolicies = map[string]struct{}{
	"DIRECT": {}, "REJECT": {}, "REJECT-DROP": {},
	"PASS": {}, "COMPATIBLE": {}, "GLOBAL": {},
	"直连": {}, "拒绝": {}, "拦截": {},
}

// clashRuleModifiers 规则串末尾可能出现的修饰符，取策略目标时需跳过。
var clashRuleModifiers = map[string]struct{}{
	"no-resolve": {}, "src": {},
}

// uniquifyProxyNames 原地把代理名称改写为全局唯一，返回被改名的条数。
//
// 为什么必须做：上游**不保证**名称唯一，而重名会让 mihomo 以
// 「duplicate name」拒绝整份配置。两条现成路径就能产出重名：
//
//   - rename_template 用 {region}：同地区的不同节点全部塌缩成同一个名字
//     （实测两个香港节点都变成「🇭🇰香港」）
//   - dedup_by=host_port：不同 host 上的同名节点会被双双保留
//
// 改名而非丢弃：节点本身是好的，丢掉等于让用户凭空少节点；加序号后
// 用户仍能认出是哪一批。序号从 2 起，与「第 2 个同名的」直觉一致。
//
// 生成候选名时必须避开**所有原始名称**以及**预留名称**（如策略组名），
// 不仅避免抢走别的节点的合法名字，也防止节点名与策略组同名导致引用歧义。
func uniquifyProxyNames(proxies []clashProxy, usedNames ...string) int {
	reserved := make(map[string]struct{}, len(proxies)+len(usedNames))
	for i := range proxies {
		reserved[proxies[i].Name] = struct{}{}
	}
	seen := make(map[string]struct{}, len(proxies)+len(usedNames))
	for _, name := range usedNames {
		if name != "" {
			reserved[name] = struct{}{}
			seen[name] = struct{}{}
		}
	}

	nextIndex := make(map[string]int, len(proxies))
	renamed := 0
	for i := range proxies {
		name := proxies[i].Name
		if _, dup := seen[name]; !dup {
			seen[name] = struct{}{}
			continue
		}
		n := nextIndex[name]
		if n < 2 {
			n = 2
		}
		for ; ; n++ {
			candidate := name + " " + strconv.Itoa(n)
			if _, taken := seen[candidate]; taken {
				continue
			}
			if _, owned := reserved[candidate]; owned {
				continue
			}
			proxies[i].Name = candidate
			seen[candidate] = struct{}{}
			nextIndex[name] = n + 1
			renamed++
			break
		}
	}
	return renamed
}

// clashRuleTarget 取规则串的策略目标，取不到返回空串。
//
// 实现委托给 parseClashRule，而不是另写一遍切分逻辑：两处各自解析规则格式，
// 迟早会在修饰符或载荷含逗号这类边角上产生分歧，而分歧的后果是「校验看到的
// 目标」与「调和改写的目标」不是同一个。
func clashRuleTarget(rule string) string {
	r, err := parseClashRule(rule)
	if err != nil {
		return ""
	}
	return r.Target
}

// validateClashConfig 断言一份 Clash 配置的引用完整性。
//
// 调用点在渲染路径上，每次渲染都会跑。目前 proxy-groups 与 rules 都由
// 本包生成，断言失败即意味着**本包有 bug**；等用户可自定义分组与分流后，
// 同一道断言会变成拦住用户配置错误的最后一关。
func validateClashConfig(proxies []clashProxy, groups []clashGroup, rules []string) error {
	proxyNames := make(map[string]struct{}, len(proxies))
	for _, p := range proxies {
		if p.Name == "" {
			return fmt.Errorf("存在未命名的 proxy（server=%s:%d）", p.Server, p.Port)
		}
		if _, dup := proxyNames[p.Name]; dup {
			return fmt.Errorf("proxy 重名 %q —— Clash 会以 duplicate name 拒绝整份配置", p.Name)
		}
		proxyNames[p.Name] = struct{}{}
	}

	if len(groups) == 0 {
		return fmt.Errorf("配置缺少策略组 —— Clash 拒绝加载无策略组的配置")
	}
	if len(rules) == 0 {
		return fmt.Errorf("配置缺少分流规则 —— Clash 拒绝加载无规则的配置")
	}

	groupNames := make(map[string]struct{}, len(groups))
	for _, g := range groups {
		if g.Name == "" {
			return fmt.Errorf("存在未命名的策略组")
		}
		if _, dup := groupNames[g.Name]; dup {
			return fmt.Errorf("策略组重名 %q", g.Name)
		}
		if _, reserved := clashReservedPolicies[strings.ToUpper(g.Name)]; reserved {
			return fmt.Errorf("策略组名 %q 与 Clash 内置策略冲突", g.Name)
		}
		// 组名与节点名撞车时，组成员与规则目标都无法确定指向哪一个
		if _, clash := proxyNames[g.Name]; clash {
			return fmt.Errorf("策略组名 %q 与某个 proxy 同名，引用会产生歧义", g.Name)
		}
		groupNames[g.Name] = struct{}{}
	}

	// 校验 dialer-proxy 引用完整性：目标必须存在且不能指向自身，否则 Mihomo 会拒绝加载
	for _, p := range proxies {
		if dp := strings.TrimSpace(p.DialerProxy); dp != "" {
			if dp == p.Name {
				return fmt.Errorf("节点 %q 的 dialer-proxy 不能指向自身", p.Name)
			}
			_, inProxies := proxyNames[dp]
			_, inGroups := groupNames[dp]
			if !inProxies && !inGroups {
				return fmt.Errorf("节点 %q 引用的 dialer-proxy %q 既不是已声明的 proxy 也不是策略组", p.Name, dp)
			}
		}
	}

	// 成员解析：组成员只能是 proxy、别的组、或内置策略
	for _, g := range groups {
		if len(g.Proxies) == 0 {
			return fmt.Errorf("策略组 %q 的 proxies 为空 —— Clash 拒绝加载空策略组", g.Name)
		}
		for _, member := range g.Proxies {
			if g.Type == "relay" && (member == "DIRECT" || member == "REJECT") {
				return fmt.Errorf("策略组 %q 为 relay 类型，不能包含内置策略 %q —— Clash/Mihomo 拒绝加载含 DIRECT/REJECT 的 relay 组", g.Name, member)
			}
			if _, ok := proxyNames[member]; ok {
				continue
			}
			if _, ok := groupNames[member]; ok {
				continue
			}
			if _, ok := clashReservedPolicies[strings.ToUpper(member)]; ok {
				continue
			}
			return fmt.Errorf("策略组 %q 的成员 %q 既不是 proxy 也不是已定义的策略组", g.Name, member)
		}
	}

	if err := assertNoGroupCycle(groups, groupNames); err != nil {
		return err
	}

	for _, rule := range rules {
		target := clashRuleTarget(rule)
		if target == "" {
			return fmt.Errorf("规则 %q 解析不出策略目标", rule)
		}
		if _, ok := groupNames[target]; ok {
			continue
		}
		if _, ok := clashReservedPolicies[strings.ToUpper(target)]; ok {
			continue
		}
		if _, ok := proxyNames[target]; ok {
			continue
		}
		return fmt.Errorf("规则 %q 的目标 %q 不存在 —— Clash 会拒绝加载整份配置", rule, target)
	}

	return nil
}

// assertNoGroupCycle 检测策略组之间的引用成环。
//
// mihomo 对组引用做拓扑排序，成环直接报错。用三色标记法做 DFS：
// 灰色（在当前递归栈上）被再次访问即为环。
func assertNoGroupCycle(groups []clashGroup, groupNames map[string]struct{}) error {
	byName := make(map[string]clashGroup, len(groups))
	for _, g := range groups {
		byName[g.Name] = g
	}

	const (
		white = 0 // 未访问
		gray  = 1 // 在当前递归栈上
		black = 2 // 已完成
	)
	color := make(map[string]int, len(groups))

	var visit func(name string, path []string) error
	visit = func(name string, path []string) error {
		switch color[name] {
		case gray:
			return fmt.Errorf("策略组引用成环：%s", strings.Join(append(path, name), " → "))
		case black:
			return nil
		}
		color[name] = gray
		for _, member := range byName[name].Proxies {
			if _, isGroup := groupNames[member]; !isGroup {
				continue
			}
			if err := visit(member, append(path, name)); err != nil {
				return err
			}
		}
		color[name] = black
		return nil
	}

	for _, g := range groups {
		if err := visit(g.Name, nil); err != nil {
			return err
		}
	}
	return nil
}

// assertParseableYAML 把渲染成品用 yaml.Unmarshal 回读一遍，纯做结构自检。
//
// 为什么这不与「手写 YAML 输出器」的决定冲突：emoji 被转义成 \U0001F1ED
// 是 yaml.v3 **emitter** 的行为（is_printable 只接受 ≤3 字节 UTF-8），
// Unmarshal 不转义任何东西。所以发射仍然手写，回读只用来验证结构。
//
// 这道守卫的价值在于：手写输出器 + 未来的用户模板能引入的结构错误，
// 在发布前完全无法被发现——只会表现为客户端静默显示零节点。回读把这类
// 问题变成可报错的。
func assertParseableYAML(content string) error {
	if content == "" {
		return nil
	}
	var probe map[string]any
	if err := yaml.Unmarshal([]byte(content), &probe); err != nil {
		return fmt.Errorf("渲染结果不是合法 YAML（客户端会静默拒绝）: %w", err)
	}
	if _, ok := probe["proxies"]; !ok {
		return fmt.Errorf("渲染结果缺少 proxies 段")
	}
	return nil
}

// uniquifyOutboundTags 原地把 sing-box 节点 outbound 的 tag 改写为全局唯一，并避开预留组名。
func uniquifyOutboundTags(outbounds []sbOutbound, usedNames ...string) int {
	reserved := make(map[string]struct{}, len(outbounds)+len(usedNames))
	for i := range outbounds {
		reserved[outbounds[i].Tag] = struct{}{}
	}
	seen := make(map[string]struct{}, len(outbounds)+len(usedNames))
	for _, name := range usedNames {
		if name != "" {
			reserved[name] = struct{}{}
			seen[name] = struct{}{}
		}
	}

	nextIndex := make(map[string]int, len(outbounds))
	renamed := 0
	for i := range outbounds {
		tag := outbounds[i].Tag
		if _, dup := seen[tag]; !dup {
			seen[tag] = struct{}{}
			continue
		}
		n := nextIndex[tag]
		if n < 2 {
			n = 2
		}
		for ; ; n++ {
			candidate := tag + " " + strconv.Itoa(n)
			if _, taken := seen[candidate]; taken {
				continue
			}
			if _, owned := reserved[candidate]; owned {
				continue
			}
			outbounds[i].Tag = candidate
			seen[candidate] = struct{}{}
			nextIndex[tag] = n + 1
			renamed++
			break
		}
	}
	return renamed
}

// singboxBuiltinTags 声明 sing-box 内核所有合法的内置 outbound tag。
var singboxBuiltinTags = map[string]struct{}{
	"direct":  {},
	"DIRECT":  {},
	"bypass":  {},
	"block":   {},
	"reject":  {},
	"dns-out": {},
}

// validateSingboxConfig 断言一份 sing-box 配置的引用完整性。
//
// sing-box 在遇到以下任何问题时都会拒绝加载整份配置（表现为节点全空且无报错）：
//   - outbound tag 重名
//   - selector / urltest 成员包含未声明的 tag
//   - selector / urltest 的 outbounds 为空
//   - outbound 的 detour 悬空或指向自身
//   - 策略组循环引用成环
//   - route.final 指向未声明的 outbound tag
//   - route.rules 指向未声明的 outbound 或未声明的 rule_set
func validateSingboxConfig(nodeOutbounds []sbOutbound, groupOutbounds []sbOutbound, route sbRoute) error {
	allTags := make(map[string]struct{}, len(nodeOutbounds)+len(groupOutbounds))

	for _, ob := range nodeOutbounds {
		if ob.Tag == "" {
			return fmt.Errorf("存在未命名的 outbound（server=%s:%d）", ob.Server, ob.ServerPort)
		}
		if _, dup := allTags[ob.Tag]; dup {
			return fmt.Errorf("outbound tag 重名 %q —— sing-box 会拒绝加载整份配置", ob.Tag)
		}
		allTags[ob.Tag] = struct{}{}
	}

	for _, g := range groupOutbounds {
		if g.Tag == "" {
			return fmt.Errorf("存在未命名的策略组 outbound")
		}
		if _, dup := allTags[g.Tag]; dup {
			return fmt.Errorf("策略组 tag 重名 %q —— sing-box 会拒绝加载整份配置", g.Tag)
		}
		allTags[g.Tag] = struct{}{}
	}

	// 校验 detour 引用完整性：目标必须存在且不能指向自身，否则 sing-box 会拒绝加载
	for _, ob := range nodeOutbounds {
		if dt := strings.TrimSpace(ob.Detour); dt != "" {
			if dt == ob.Tag {
				return fmt.Errorf("outbound %q 的 detour 不能指向自身", ob.Tag)
			}
			if _, ok := allTags[dt]; !ok {
				if _, ok := singboxBuiltinTags[dt]; !ok {
					return fmt.Errorf("outbound %q 引用的 detour %q 未在 outbounds 中声明", ob.Tag, dt)
				}
			}
		}
	}

	for _, g := range groupOutbounds {
		if g.Type == "selector" || g.Type == "urltest" {
			if len(g.Outbounds) == 0 {
				return fmt.Errorf("策略组 %q 的 outbounds 为空 —— sing-box 拒绝加载空策略组", g.Tag)
			}
			for _, m := range g.Outbounds {
				if _, ok := allTags[m]; !ok {
					return fmt.Errorf("策略组 %q 的成员 %q 未在 outbounds 中声明 —— sing-box 拒绝加载整份配置", g.Tag, m)
				}
			}
		}
	}

	if err := assertNoSingboxGroupCycle(groupOutbounds); err != nil {
		return err
	}

	if route.Final == "" {
		return fmt.Errorf("route.final 未设置")
	}
	if _, ok := allTags[route.Final]; !ok {
		return fmt.Errorf("route.final 目标 %q 未在 outbounds 中声明 —— sing-box 拒绝加载整份配置", route.Final)
	}

	ruleSets := make(map[string]struct{}, len(route.RuleSet))
	for _, rs := range route.RuleSet {
		ruleSets[rs.Tag] = struct{}{}
	}

	for i, r := range route.Rules {
		if target, ok := r["outbound"].(string); ok && target != "" {
			if _, exists := allTags[target]; !exists {
				return fmt.Errorf("第 %d 条路由规则的目标 %q 未在 outbounds 中声明 —— sing-box 拒绝加载整份配置", i+1, target)
			}
		}
		if sets, ok := r["rule_set"].([]string); ok {
			for _, s := range sets {
				if _, exists := ruleSets[s]; !exists {
					return fmt.Errorf("第 %d 条路由规则引用的 rule_set %q 未在 route.rule_set 中声明", i+1, s)
				}
			}
		}
	}

	return nil
}

// assertNoSingboxGroupCycle 检测 sing-box 策略组之间是否存在引用成环。
func assertNoSingboxGroupCycle(groups []sbOutbound) error {
	byTag := make(map[string]sbOutbound, len(groups))
	for _, g := range groups {
		byTag[g.Tag] = g
	}

	const (
		white = 0
		gray  = 1
		black = 2
	)
	color := make(map[string]int, len(groups))

	var visit func(tag string, path []string) error
	visit = func(tag string, path []string) error {
		switch color[tag] {
		case gray:
			return fmt.Errorf("策略组引用成环：%s", strings.Join(append(path, tag), " → "))
		case black:
			return nil
		}
		color[tag] = gray
		for _, member := range byTag[tag].Outbounds {
			if _, isGroup := byTag[member]; !isGroup {
				continue
			}
			if err := visit(member, append(path, tag)); err != nil {
				return err
			}
		}
		color[tag] = black
		return nil
	}

	for _, g := range groups {
		if err := visit(g.Tag, nil); err != nil {
			return err
		}
	}
	return nil
}

// assertParseableJSON 把渲染成品用 json.Unmarshal 回读自检。
func assertParseableJSON(content string) error {
	if content == "" {
		return nil
	}
	var probe map[string]any
	if err := json.Unmarshal([]byte(content), &probe); err != nil {
		return fmt.Errorf("渲染结果不是合法 JSON（客户端会静默拒绝）: %w", err)
	}
	if _, ok := probe["outbounds"]; !ok {
		return fmt.Errorf("渲染结果缺少 outbounds 段")
	}
	if _, ok := probe["route"]; !ok {
		return fmt.Errorf("渲染结果缺少 route 段")
	}
	return nil
}
