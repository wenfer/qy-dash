package subscriber

import (
	"fmt"
	"regexp"
	"strings"

	"qy-dash/internal/model"
)

// ============================================================
// 输出整形方案（profile）
//
// 「有哪些策略组、分流规则怎么写」此前是 renderClash 里的字面量。抽成显式
// 的数据结构后，用户才能自定义，而默认行为仍由 defaultRenderProfile() 承担，
// 与历史输出逐字节等价（由 golden_test.go 锁住）。
// ============================================================

// NodeSelector 节点筛选器。
//
// 语义约定（与 nil 的区别很重要）：
//   - Selector == nil        → 该组不从节点里选人，只有 Members
//   - Selector == &{}（全空）→ 选中**全部**节点
//
// 用「空条件即全选」而不是另设一个 AllNodes 开关：两套机制表达同一件事，
// 迟早会出现「两个都设了该听谁的」的歧义。
//
// 正则在构造期就编译好，而不是每个节点现编：一来编译错误能在保存方案时
// 就回显给用户，二来几百个节点逐个编译同一条正则纯属浪费。
type NodeSelector struct {
	Filter  *regexp.Regexp
	Exclude *regexp.Regexp
	// Protocols / Regions 为空表示不限；键一律小写 / 大写归一后比较
	Protocols map[string]struct{}
	Regions   map[string]struct{}
	// SourceIDs 非空时仅纳入这些来源的节点（自建节点来源 ID 为 "builtin_xray"）。
	// 用于「每个订阅源、自建节点各自成组」：来源组靠它选中本源节点，
	// 与 Filter/Regions 是 AND 关系，为空表示不限来源。
	SourceIDs map[string]struct{}
	// ExcludeSongzhong 是否排除送中节点
	ExcludeSongzhong bool
	// ExcludeInvalid 是否排除未存活或无效节点
	ExcludeInvalid bool
	// OnlySelfBuilt 仅纳入本系统自建节点
	OnlySelfBuilt bool
}

// isGoogleGroup 判断一个策略组是否为 Google 专属组（如 Google, Google 国际, Google 搜索等）。
// Google 规则面向防送中与真实落地访问场景，根据规范强制单选物理节点，不得包含任何中间节点组。
func isGoogleGroup(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return strings.Contains(lower, "google")
}

// matches 判断一个已渲染的代理项是否入选。
//
// 刻意对「渲染后的代理项」求值，而不是对 model.ProxyNode：节点要经过
// 「目标格式不支持而跳过」与「重名唯一化」两道处理，名字和存活与否都会变。
// 对 ProxyNode 求值会选出 proxies 段里并不存在的名字，让 Clash 拒绝整份配置。
func (s *NodeSelector) matches(p clashProxy) bool {
	if s == nil {
		return false
	}
	if len(s.SourceIDs) > 0 {
		if _, ok := s.SourceIDs[p.SourceID]; !ok {
			return false
		}
	}
	if p.IsTrafficInfo && len(s.Regions) > 0 {
		return false
	}
	if s.OnlySelfBuilt && !p.IsBuiltin {
		return false
	}
	if s.ExcludeSongzhong && p.IsSongzhong {
		return false
	}
	if s.ExcludeInvalid && (!p.IsAlive || p.Server == "" || p.Port <= 0) {
		return false
	}
	if s.Exclude != nil && s.Exclude.MatchString(p.Name) {
		return false // 排除优先级高于纳入
	}
	if s.Filter != nil {
		matched := s.Filter.MatchString(p.Name)
		if !matched {
			// 智能中文与地区别名补全匹配：
			// 若节点名带有专线、城市或国旗（如「广港/深港/沪日/深美/东京/大阪/首尔/台北/🇭🇰/🇯🇵」），
			// 自动将其推断地区标记（如 🇭🇰香港、日本、美国、台湾 等）及国家代码（HK、JP、US、TW 等）纳入 Filter 测试，
			// 确保「香港/HK」、「日本/JP」等常用分流规则能准确匹配到该地区的全部中文变体节点。
			region := detectRegion(p.Name)
			code := regionCodes[region]
			if (region != "" && s.Filter.MatchString(region)) || (code != "" && s.Filter.MatchString(code)) {
				matched = true
			}
		}
		if !matched {
			return false
		}
	}
	if len(s.Protocols) > 0 && !matchProtocol(s.Protocols, p.Type) {
		return false
	}
	if len(s.Regions) > 0 {
		code := detectRegionCode(p.Name)
		if code == "" {
			return false
		}
		if _, ok := s.Regions[code]; !ok {
			return false
		}
	}
	return true
}

// matchesSingbox 判断一个已渲染的 sing-box outbound 是否入选。
func (s *NodeSelector) matchesSingbox(ob sbOutbound) bool {
	if s == nil {
		return false
	}
	if len(s.SourceIDs) > 0 {
		if _, ok := s.SourceIDs[ob.SourceID]; !ok {
			return false
		}
	}
	if ob.IsTrafficInfo && len(s.Regions) > 0 {
		return false
	}
	if s.OnlySelfBuilt && !ob.IsBuiltin {
		return false
	}
	if s.ExcludeSongzhong && ob.IsSongzhong {
		return false
	}
	if s.ExcludeInvalid && (!ob.IsAlive || ob.Server == "" || ob.ServerPort <= 0) {
		return false
	}
	if s.Exclude != nil && s.Exclude.MatchString(ob.Tag) {
		return false
	}
	if s.Filter != nil {
		matched := s.Filter.MatchString(ob.Tag)
		if !matched {
			region := detectRegion(ob.Tag)
			code := regionCodes[region]
			if (region != "" && s.Filter.MatchString(region)) || (code != "" && s.Filter.MatchString(code)) {
				matched = true
			}
		}
		if !matched {
			return false
		}
	}
	if len(s.Protocols) > 0 && !matchProtocol(s.Protocols, ob.Type) {
		return false
	}
	if len(s.Regions) > 0 {
		code := detectRegionCode(ob.Tag)
		if code == "" {
			return false
		}
		if _, ok := s.Regions[code]; !ok {
			return false
		}
	}
	return true
}

// matchesShoes 判断一个已渲染的 shoes 节点是否入选。
func (s *NodeSelector) matchesShoes(n shoesNode) bool {
	if s == nil {
		return false
	}
	if len(s.SourceIDs) > 0 {
		if _, ok := s.SourceIDs[n.SourceID]; !ok {
			return false
		}
	}
	if n.IsTrafficInfo && len(s.Regions) > 0 {
		return false
	}
	if s.OnlySelfBuilt && !n.IsBuiltin {
		return false
	}
	if s.ExcludeSongzhong && n.IsSongzhong {
		return false
	}
	if s.ExcludeInvalid && (!n.IsAlive || n.Address == "") {
		return false
	}
	if s.Exclude != nil && s.Exclude.MatchString(n.Name) {
		return false
	}
	if s.Filter != nil {
		matched := s.Filter.MatchString(n.Name)
		if !matched {
			region := detectRegion(n.Name)
			code := regionCodes[region]
			if (region != "" && s.Filter.MatchString(region)) || (code != "" && s.Filter.MatchString(code)) {
				matched = true
			}
		}
		if !matched {
			return false
		}
	}
	if len(s.Protocols) > 0 && !matchProtocol(s.Protocols, n.BaseProtocol) {
		return false
	}
	if len(s.Regions) > 0 {
		code := detectRegionCode(n.Name)
		if code == "" {
			return false
		}
		if _, ok := s.Regions[code]; !ok {
			return false
		}
	}
	return true
}

// ProxyGroupSpec 是与输出格式无关的策略组描述。
//
// 刻意不直接复用 clashGroup：后者带着 Clash 的字段名与语义，而 sing-box 的
// 策略组是 outbounds[].outbounds 加 selector/urltest，字段完全不同。各渲染器
// 把 spec 翻译成自己的结构，引用完整性校验则可以共用同一套判定。
type ProxyGroupSpec struct {
	Name string
	// Type 组类型：select / url-test / fallback / load-balance / relay
	Type string
	// Members 显式成员：别的组名，或内置策略（DIRECT / REJECT）。
	// 排在选择器选出的节点**之前**——Clash 默认选中策略组首项，顺序即默认出口。
	Members []string
	// Selector 节点筛选器，语义见 NodeSelector 的注释
	Selector *NodeSelector

	URL         string
	Interval    int
	Tolerance   int
	DialerProxy string
}

// RuleProviderSpec 渲染期的规则集描述，字段已补齐默认值。
type RuleProviderSpec struct {
	Name     string
	Type     string
	Behavior string
	Format   string
	URL      string
	Path     string
	Interval int
	Lazy     bool
}

// RenderProfile 描述一次渲染的输出整形：策略组 + 分流规则 + 规则集。
type RenderProfile struct {
	Groups    []ProxyGroupSpec
	Rules     []string
	Providers []RuleProviderSpec
}

// allNodesSelector 返回「选中全部节点」的筛选器。
func allNodesSelector() *NodeSelector { return &NodeSelector{} }

// defaultRenderProfile 返回内置的默认整形方案。
//
// 必须与历史硬编码行为**逐字节等价**：一个 select 主组（自动组置顶、其后
// 是全部节点）+ 一个 url-test 自动组；规则只有一条 MATCH 指向主组。
//
// 主组把自动组放在首位是有意的——Clash 默认选中策略组的第一项，所以首位
// 决定了用户导入后的默认出口。
func defaultRenderProfile() RenderProfile {
	return RenderProfile{
		Groups: []ProxyGroupSpec{
			{
				Name:     clashGroupMain,
				Type:     "select",
				Members:  []string{clashGroupAuto},
				Selector: allNodesSelector(),
			},
			{
				Name:      clashGroupAuto,
				Type:      "url-test",
				Selector:  allNodesSelector(),
				URL:       clashSpeedTestURL,
				Interval:  300,
				Tolerance: 50,
			},
		},
		Rules: []string{"MATCH," + clashGroupMain},
	}
}

// buildRenderProfile 把持久化的方案编译成渲染期可用的形态。
//
// 返回错误而不是跳过坏组：正则编译失败说明用户写错了，静默忽略会让他看到
// 一个莫名少了成员的组，而不是一条能照着改的报错。
//
// profile 为 nil 或没有任何策略组时退回默认方案——「有方案但一个组都没定义」
// 跟「没挂方案」对渲染端是同一件事，都不该产出一份没有策略组的配置。
func buildRenderProfile(profile *model.SubProfile) (RenderProfile, error) {
	if profile == nil || len(profile.Groups) == 0 {
		return defaultRenderProfile(), nil
	}

	// 复制组列表，用于执行智能联动修饰（不污染上层持久化数据）
	groups := make([]model.ProxyGroupDef, len(profile.Groups))
	copy(groups, profile.Groups)

	// 针对策略组规范化：所有策略组默认开启存活与有效性过滤，无效与离线节点不参与任何策略计算
	for i := range groups {
		groups[i].ExcludeInvalid = true
		if isGoogleGroup(groups[i].Name) {
			groups[i].Type = model.GroupTypeSelect
			groups[i].Includes = nil
			groups[i].ExcludeSongzhong = true
		}
	}

	groupIndexByName := make(map[string]int, len(groups))
	for i, g := range groups {
		groupIndexByName[g.Name] = i
	}

	// 方案 B：纯组合组联动传递送中与离线过滤
	// 若一个组合策略组（如 Google）开启了 ExcludeSongzhong 或 ExcludeInvalid，
	// 且自身没有正向节点筛选条件（纯靠 Includes 组合调度下级组），
	// 自动将其送中/离线过滤约束联动传递给其 Includes 中引用的下级策略组（如 香港节点、日本节点、延迟优先等）。
	for _, g := range groups {
		hasNodeMatchCriteria := g.Filter != "" || g.Exclude != "" ||
			len(g.Protocols) > 0 || len(g.Regions) > 0

		if len(g.Includes) > 0 && !hasNodeMatchCriteria {
			if g.ExcludeSongzhong || g.ExcludeInvalid {
				for _, memberName := range g.Includes {
					if idx, ok := groupIndexByName[memberName]; ok {
						if g.ExcludeSongzhong {
							groups[idx].ExcludeSongzhong = true
						}
						if g.ExcludeInvalid {
							groups[idx].ExcludeInvalid = true
						}
					}
				}
			}
		}
	}

	specs := make([]ProxyGroupSpec, 0, len(groups))
	for _, g := range groups {
		sel, err := compileSelector(g)
		if err != nil {
			return RenderProfile{}, err
		}
		specs = append(specs, ProxyGroupSpec{
			Name:        g.Name,
			Type:        string(g.Type),
			Members:     g.Includes,
			Selector:    sel,
			URL:         g.URL,
			Interval:    g.Interval,
			Tolerance:   g.Tolerance,
			DialerProxy: NormalizeDialerProxy(g.DialerProxy),
		})
	}

	providers := make([]RuleProviderSpec, 0, len(profile.RuleProviders))
	for _, p := range profile.RuleProviders {
		providers = append(providers, compileRuleProvider(p))
	}

	return RenderProfile{Groups: specs, Rules: profile.Rules, Providers: providers}, nil
}

// compileRuleProvider 补齐规则集的默认值。
//
// 两个默认值都不是随便选的：
//
//   - Lazy 默认 true。非 lazy 的规则集在客户端启动时同步拉取，URL 不可达且
//     本地无缓存时**整个客户端起不来**；而用户看到的只是「导入订阅后客户端
//     启动失败」，很难联想到某个规则集的开关。
//   - Path 留空时按名字生成。mihomo 要求 http 类型必须有 path，缺了会拒绝
//     加载；而让用户手填本地路径既无意义又容易撞车。
func compileRuleProvider(p model.RuleProviderDef) RuleProviderSpec {
	spec := RuleProviderSpec{
		Name:     p.Name,
		Type:     strings.TrimSpace(p.Type),
		Behavior: strings.TrimSpace(p.Behavior),
		Format:   strings.TrimSpace(p.Format),
		URL:      strings.TrimSpace(p.URL),
		Path:     strings.TrimSpace(p.Path),
		Interval: p.Interval,
		Lazy:     true,
	}
	if p.Lazy != nil {
		spec.Lazy = *p.Lazy
	}
	if spec.Type == "" {
		spec.Type = "http"
	}
	if spec.Behavior == "" {
		spec.Behavior = "classical"
	}
	if spec.Format == "" {
		spec.Format = "yaml"
	}
	if spec.Interval <= 0 {
		spec.Interval = 86400 // 一天；规则集变动极慢，拉太频繁纯属浪费
	}
	if spec.Path == "" {
		spec.Path = "./ruleset/" + sanitizeProviderFileName(p.Name) + "." + providerFileExt(spec.Format)
	}
	return spec
}

// providerFileExt 按格式给缓存文件选扩展名。
func providerFileExt(format string) string {
	switch format {
	case "text":
		return "txt"
	case "mrs":
		return "mrs"
	default:
		return "yaml"
	}
}

// sanitizeProviderFileName 把规则集名字收敛成安全的文件名。
//
// 名字是用户输入的，可能含中文、空格、斜杠甚至 `..`。它会被写进客户端配置的
// path 字段，由客户端在本机创建文件——放过 `../` 就等于让一份订阅决定在用户
// 磁盘上哪里写文件。只保留字母数字、下划线、短横。
func sanitizeProviderFileName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "ruleset"
	}
	return out
}

var reBareROC = regexp.MustCompile(`(^|\|)ROC(\||\$)`)

// sanitizeFilterRegex 纠正第三方规则中常见的无边界缩写误匹配（如裸写 ROC 误伤 dedirock, rocket 等）
func sanitizeFilterRegex(pattern string) string {
	if pattern == "" {
		return ""
	}
	if reBareROC.MatchString(pattern) {
		pattern = reBareROC.ReplaceAllString(pattern, `$1(?:^|[^A-Za-z])ROC(?:[^A-Za-z]|$)$2`)
	}
	return pattern
}

// compileSelector 把一个组定义上的筛选条件编译成 NodeSelector。
//
// 返回 nil 表示该组完全不从节点里选人（只靠 Includes 组合别的组），
// 这是合法配置：典型如一个只含 DIRECT / REJECT / 其它组的「总开关」或「节点选择」组。
func compileSelector(g model.ProxyGroupDef) (*NodeSelector, error) {
	trimmedName := strings.TrimSpace(g.Name)
	isSelfBuilt := g.ScopeMode == "self" || g.OnlySelfBuilt || g.Filter == "__SELF_BUILT__" ||
		trimmedName == "自建节点" || trimmedName == "自建专属组" ||
		trimmedName == "🏠 自建节点" || trimmedName == "自建"

	isAllScope := g.ScopeMode == "all"

	hasCriteria := isSelfBuilt || g.Filter != "" || g.Exclude != "" ||
		len(g.Protocols) > 0 || len(g.Regions) > 0 ||
		g.ExcludeSongzhong

	// 显式设定为全部节点模式
	if isAllScope {
		sel := &NodeSelector{
			ExcludeSongzhong: g.ExcludeSongzhong,
			ExcludeInvalid:   g.ExcludeInvalid,
		}
		if g.Exclude != "" {
			re, err := regexp.Compile(g.Exclude)
			if err != nil {
				return nil, fmt.Errorf("策略组 %q 的排除正则无法编译: %w", g.Name, err)
			}
			sel.Exclude = re
		}
		return sel, nil
	}

	// 显式设定为条件筛选模式，但未配置任何筛选条件且无显式成员：不匹配任何底层节点
	if g.ScopeMode == "rule" && g.Filter == "" && g.Exclude == "" && len(g.Protocols) == 0 && len(g.Regions) == 0 {
		if len(g.Includes) > 0 {
			return nil, nil
		}
		return &NodeSelector{
			Filter: regexp.MustCompile(`$.^`),
		}, nil
	}

	// 既没有筛选条件、又有显式成员（Includes）→
	// 视为「纯组合组」，不直接纳入底层节点（避免组内被全订阅底层节点灌爆）。
	// 两者都没有的话，它就是「全选」——否则这个组必然为空，毫无意义。
	if !hasCriteria {
		if len(g.Includes) > 0 {
			return nil, nil
		}
		return allNodesSelector(), nil
	}

	sel := &NodeSelector{
		ExcludeSongzhong: g.ExcludeSongzhong,
		ExcludeInvalid:   g.ExcludeInvalid,
		OnlySelfBuilt:    isSelfBuilt,
	}

	filterStr := g.Filter
	// 若是自建节点专属组，且 Filter 为模板占位符或默认旧正则，清除 Filter 正则，无遗漏纳入系统内所有自建节点
	if isSelfBuilt && (filterStr == "__SELF_BUILT__" || strings.Contains(filterStr, "自建|vless") || strings.Contains(filterStr, "自建|VLESS")) {
		filterStr = ""
	}

	if filterStr != "" {
		filter := sanitizeFilterRegex(filterStr)
		re, err := regexp.Compile(filter)
		if err != nil {
			return nil, fmt.Errorf("策略组 %q 的筛选正则无法编译: %w", g.Name, err)
		}
		sel.Filter = re
	}
	if g.Exclude != "" {
		re, err := regexp.Compile(g.Exclude)
		if err != nil {
			return nil, fmt.Errorf("策略组 %q 的排除正则无法编译: %w", g.Name, err)
		}
		sel.Exclude = re
	}
	if len(g.Protocols) > 0 {
		sel.Protocols = make(map[string]struct{}, len(g.Protocols))
		for _, p := range g.Protocols {
			if p = strings.TrimSpace(strings.ToLower(p)); p != "" {
				sel.Protocols[p] = struct{}{}
			}
		}
	}
	if len(g.Regions) > 0 {
		sel.Regions = make(map[string]struct{}, len(g.Regions))
		for _, r := range g.Regions {
			if r = strings.TrimSpace(strings.ToUpper(r)); r != "" {
				sel.Regions[r] = struct{}{}
			}
		}
	}
	return sel, nil
}

// expandClashGroups 按实际代理项把 spec 展开为 Clash 策略组。
//
// proxies 必须是**唯一化之后**的最终列表，否则组里会出现 proxies 段中
// 不存在的名字，Clash 会拒绝加载整份配置。
func expandClashGroups(specs []ProxyGroupSpec, proxies []clashProxy) []clashGroup {
	groups := make([]clashGroup, 0, len(specs))
	for _, s := range specs {
		members := make([]string, 0, len(s.Members)+len(proxies))
		// 仅 Google 规则无需选择节点组，强制排除所有下级策略组成员，仅包含底层单选节点
		if !isGoogleGroup(s.Name) {
			for _, m := range s.Members {
				if s.Type == "relay" && (m == "DIRECT" || m == "REJECT") {
					continue
				}
				members = append(members, m)
			}
		}
		for _, p := range proxies {
			if p.IsTrafficInfo {
				// 流量信息提示节点绝不能加入自动测速、故障转移、负载均衡或中继组
				if s.Type == "url-test" || s.Type == "fallback" || s.Type == "load-balance" || s.Type == "relay" {
					continue
				}
			}
			if s.Selector.matches(p) {
				members = append(members, p.Name)
			}
		}
		groupType := s.Type
		if isGoogleGroup(s.Name) {
			groupType = "select"
		}
		groups = append(groups, clashGroup{
			Name:      s.Name,
			Type:      groupType,
			Proxies:   members,
			URL:       s.URL,
			Interval:  s.Interval,
			Tolerance: s.Tolerance,
		})
	}
	return groups
}
