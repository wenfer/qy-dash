package subscriber

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
	"qy-dash/internal/model"
)

// ============================================================
// shoes 对等渲染：策略组 + 分流规则
//
// shoes 是一款基于 Rust 开发的高性能多协议代理内核。
// 规则系统与配置模型与 Clash 完全不同构：
//
//   - 顶层配置为 YAML 数组。每个项通过判别字段（discriminant）区分：
//     client_group（上游代理与策略组）、rule_group（规则集/规则源）、
//     server/TUN（入站监听与路由规则）。
//   - 策略组：Clash 的 select 对应 shoes 的 selector，url-test 对应 url-test，
//     load-balance 对应 round-robin。fallback 降级为 url-test 并告警。
//   - 节点复用：每个节点以独立 client_group 声明，上游策略组通过名字直接引用，
//     避免多组引用同一节点时节点配置重复膨胀。
//   - 分流规则：Clash 规则为 TYPE,PAYLOAD,TARGET，shoes 的规则为对象结构：
//     masks（谓词条件：domain、domain_suffix、domain_keyword、domain_regex、
//     ip_cidr、destination_port、destination_port_range、rule_group、0.0.0.0/0）、
//     action（allow / block）、client_chain（目标代理组或 direct）。
//     不支持的规则类型（GEOIP/GEOSITE 若未挂载规则集、SRC-IP、PROCESS 等）跳过并告警。
// ============================================================

type shoesNode struct {
	Name          string
	BaseProtocol  string
	Address       string
	Protocol      map[string]any
	IsSongzhong   bool
	IsAlive       bool
	IsBuiltin     bool
	IsTrafficInfo bool
	SourceID      string
}

type shoesGroup struct {
	Name          string
	Type          string // "selector", "url-test", "round-robin"
	Default       string
	URL           string
	Interval      int
	Tolerance     int
	ClientProxies []string
}

type shoesRule struct {
	Masks       any    // string e.g. "0.0.0.0/0", or map[string]any
	Action      string // "allow" or "block"
	ClientChain string // target group name or "direct"
	NoResolve   bool
	Raw         string
}

type shoesRuleGroup struct {
	Name     string
	Path     string
	Behavior string
	Format   string
}

// shoesDefaultProfile 返回 shoes 的默认整形方案。
func shoesDefaultProfile() RenderProfile {
	return RenderProfile{
		Groups: []ProxyGroupSpec{
			{
				Name:     "proxy",
				Type:     "select",
				Members:  []string{"auto"},
				Selector: allNodesSelector(),
			},
			{
				Name:      "auto",
				Type:      "url-test",
				Selector:  allNodesSelector(),
				URL:       clashSpeedTestURL,
				Interval:  300,
				Tolerance: 50,
			},
		},
		Rules: []string{"MATCH,proxy"},
	}
}

// nodeToShoesClient 将 ProxyNode 转换为 shoesNode 配置。
// 若协议不受 shoes 客户端支持（如 hysteria2、tuic），返回 nil, false。
func nodeToShoesClient(n model.ProxyNode) (*shoesNode, bool) {
	if n.Host == "" || n.Port <= 0 {
		return nil, false
	}
	name := n.Name
	if name == "" {
		name = fmt.Sprintf("%s %s:%d", n.Protocol, n.Host, n.Port)
	}

	proto := CanonicalProtocol(n.Protocol)
	network := strings.ToLower(n.Params["type"])
	security := strings.ToLower(n.Params["security"])
	addr := hostPortStr(n.Host, n.Port)

	switch proto {
	case "vless":
		uuid := n.Params["uuid"]
		if uuid == "" {
			return nil, false
		}
		isVision := strings.EqualFold(n.Params["flow"], "xtls-rprx-vision")
		inner := map[string]any{
			"type":    "vless",
			"user_id": uuid,
		}
		if isVision {
			inner["vision"] = true
		}

		// 传输协议：WebSocket
		if network == "ws" {
			ws := map[string]any{
				"type":          "websocket",
				"matching_path": defaultStr(n.Params["path"], "/"),
				"protocol":      inner,
			}
			if h := n.Params["host"]; h != "" {
				ws["matching_headers"] = map[string]string{"Host": h}
			}
			inner = ws
		}

		// 安全层：Reality / TLS
		if security == "reality" {
			pbk := n.Params["pbk"]
			if pbk == "" {
				return nil, false
			}
			reality := map[string]any{
				"type":       "reality",
				"public_key": pbk,
				"protocol":   inner,
			}
			if sid := n.Params["sid"]; sid != "" {
				reality["short_id"] = sid
			}
			if sni := n.Params["sni"]; sni != "" {
				reality["sni_hostname"] = sni
			}
			if isVision {
				reality["vision"] = true
			}
			return &shoesNode{Name: name, BaseProtocol: "vless", Address: addr, Protocol: reality}, true
		} else if security == "tls" {
			tls := map[string]any{
				"type":     "tls",
				"protocol": inner,
			}
			if sni := n.Params["sni"]; sni != "" {
				tls["sni_hostname"] = sni
			}
			if v := n.Params["allow_insecure"]; v == "1" || v == "true" {
				tls["verify"] = false
			}
			if isVision {
				tls["vision"] = true
			}
			return &shoesNode{Name: name, BaseProtocol: "vless", Address: addr, Protocol: tls}, true
		}
		return &shoesNode{Name: name, BaseProtocol: "vless", Address: addr, Protocol: inner}, true

	case "vmess":
		uuid := n.Params["uuid"]
		if uuid == "" {
			return nil, false
		}
		cipher := defaultStr(n.Params["scy"], "auto")
		inner := map[string]any{
			"type":    "vmess",
			"user_id": uuid,
			"cipher":  cipher,
		}
		if network == "ws" {
			ws := map[string]any{
				"type":          "websocket",
				"matching_path": defaultStr(n.Params["path"], "/"),
				"protocol":      inner,
			}
			if h := n.Params["host"]; h != "" {
				ws["matching_headers"] = map[string]string{"Host": h}
			}
			inner = ws
		}
		if security == "tls" {
			tls := map[string]any{
				"type":     "tls",
				"protocol": inner,
			}
			if sni := n.Params["sni"]; sni != "" {
				tls["sni_hostname"] = sni
			}
			if v := n.Params["allow_insecure"]; v == "1" || v == "true" {
				tls["verify"] = false
			}
			return &shoesNode{Name: name, BaseProtocol: "vmess", Address: addr, Protocol: tls}, true
		}
		return &shoesNode{Name: name, BaseProtocol: "vmess", Address: addr, Protocol: inner}, true

	case "trojan":
		password := n.Params["password"]
		if password == "" {
			return nil, false
		}
		inner := map[string]any{
			"type":     "trojan",
			"password": password,
		}
		if network == "ws" {
			ws := map[string]any{
				"type":          "websocket",
				"matching_path": defaultStr(n.Params["path"], "/"),
				"protocol":      inner,
			}
			if h := n.Params["host"]; h != "" {
				ws["matching_headers"] = map[string]string{"Host": h}
			}
			inner = ws
		}
		if security == "reality" {
			pbk := n.Params["pbk"]
			if pbk == "" {
				return nil, false
			}
			reality := map[string]any{
				"type":       "reality",
				"public_key": pbk,
				"protocol":   inner,
			}
			if sid := n.Params["sid"]; sid != "" {
				reality["short_id"] = sid
			}
			if sni := n.Params["sni"]; sni != "" {
				reality["sni_hostname"] = sni
			}
			return &shoesNode{Name: name, BaseProtocol: "trojan", Address: addr, Protocol: reality}, true
		}
		// Trojan 默认启用 TLS
		tls := map[string]any{
			"type":     "tls",
			"protocol": inner,
		}
		if sni := n.Params["sni"]; sni != "" {
			tls["sni_hostname"] = sni
		}
		if v := n.Params["allow_insecure"]; v == "1" || v == "true" {
			tls["verify"] = false
		}
		return &shoesNode{Name: name, BaseProtocol: "trojan", Address: addr, Protocol: tls}, true

	case "ss":
		cipher := n.Params["method"]
		password := n.Params["password"]
		if cipher == "" || password == "" {
			return nil, false
		}
		ssProto := map[string]any{
			"type":     "shadowsocks",
			"cipher":   cipher,
			"password": password,
		}
		return &shoesNode{Name: name, BaseProtocol: "ss", Address: addr, Protocol: ssProto}, true

	case "http":
		httpProto := map[string]any{
			"type": "http",
		}
		if u := n.Params["username"]; u != "" {
			httpProto["username"] = u
		}
		if p := n.Params["password"]; p != "" {
			httpProto["password"] = p
		}
		if n.Params["security"] == "tls" {
			tls := map[string]any{
				"type":     "tls",
				"protocol": httpProto,
			}
			if sni := n.Params["sni"]; sni != "" {
				tls["sni_hostname"] = sni
			}
			if v := n.Params["allow_insecure"]; v == "1" || v == "true" {
				tls["verify"] = false
			}
			return &shoesNode{Name: name, BaseProtocol: "http", Address: addr, Protocol: tls}, true
		}
		return &shoesNode{Name: name, BaseProtocol: "http", Address: addr, Protocol: httpProto}, true

	case "socks":
		socksProto := map[string]any{
			"type": "socks5",
		}
		if u := n.Params["username"]; u != "" {
			socksProto["username"] = u
		}
		if p := n.Params["password"]; p != "" {
			socksProto["password"] = p
		}
		return &shoesNode{Name: name, BaseProtocol: "socks", Address: addr, Protocol: socksProto}, true

	default:
		// hysteria2、tuic 等暂未受 shoes 客户端 outbound 支持，跳过
		return nil, false
	}
}

// uniquifyShoesNodeNames 对节点名称去重，避免与组名或其他节点同名导致 shoes 解析歧义。
func uniquifyShoesNodeNames(nodes []shoesNode, usedNames ...string) int {
	reserved := make(map[string]struct{}, len(nodes)+len(usedNames))
	for i := range nodes {
		reserved[nodes[i].Name] = struct{}{}
	}
	seen := make(map[string]struct{}, len(nodes)+len(usedNames))
	for _, name := range usedNames {
		if name != "" {
			reserved[name] = struct{}{}
			seen[name] = struct{}{}
		}
	}

	nextIndex := make(map[string]int, len(nodes))
	renamed := 0
	for i := range nodes {
		name := nodes[i].Name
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
			if _, exists := reserved[candidate]; !exists {
				reserved[candidate] = struct{}{}
				seen[candidate] = struct{}{}
				nodes[i].Name = candidate
				nextIndex[name] = n + 1
				renamed++
				break
			}
		}
	}
	return renamed
}

// expandShoesGroups 把方案中的 ProxyGroupSpec 展开为 shoesGroup 列表。
func expandShoesGroups(specs []ProxyGroupSpec, nodes []shoesNode) ([]shoesGroup, []string) {
	var warnings []string
	groups := make([]shoesGroup, 0, len(specs))

	defined := make(map[string]struct{}, len(specs))
	for _, s := range specs {
		defined[s.Name] = struct{}{}
	}

	for _, s := range specs {
		members := make([]string, 0, len(s.Members)+len(nodes))

		if !isGoogleGroup(s.Name) {
			// 显式声明的成员（其他策略组或内置策略）
			for _, m := range s.Members {
				if _, isGroup := defined[m]; isGroup {
					members = append(members, m)
					continue
				}
				upper := strings.ToUpper(m)
				if upper == "DIRECT" {
					members = append(members, "direct")
					continue
				}
				if upper == "REJECT" || upper == "REJECT-DROP" {
					warnings = append(warnings, fmt.Sprintf(
						"策略组「%s」包含了 %s 策略，shoes 上游代理池不支持直接将 REJECT 作为代理出口，已忽略", s.Name, m))
					continue
				}
				// 允许引用具体节点名
				members = append(members, m)
			}
		}

		// 筛选器匹配节点
		for _, n := range nodes {
			if n.IsTrafficInfo {
				// 流量信息提示节点绝不能加入自动测速、故障转移或负载均衡组
				if s.Type == "url-test" || s.Type == "fallback" || s.Type == "load-balance" {
					continue
				}
			}
			if s.Selector.matchesShoes(n) {
				members = append(members, n.Name)
			}
		}

		// 类型映射
		typ := strings.ToLower(s.Type)
		var shoesType string
		if isGoogleGroup(s.Name) {
			shoesType = "selector"
		} else {
			switch typ {
			case "select":
				shoesType = "selector"
			case "url-test":
				shoesType = "url-test"
			case "load-balance":
				shoesType = "round-robin"
			case "fallback":
				warnings = append(warnings, fmt.Sprintf(
					"策略组「%s」的 fallback 类型在 shoes 中没有对应物，已降级为 url-test（自动选最快）", s.Name))
				shoesType = "url-test"
			case "relay":
				warnings = append(warnings, fmt.Sprintf(
					"策略组「%s」的 relay 链式代理类型在 shoes 中没有对应物，已降级为 selector", s.Name))
				shoesType = "selector"
			default:
				warnings = append(warnings, fmt.Sprintf(
					"策略组「%s」的类型「%s」在 shoes 中不受支持，已降级为 selector", s.Name, s.Type))
				shoesType = "selector"
			}
		}

		// 空组兜底：shoes 对空 client_proxies 直接报错拒绝加载，填入 direct 兜底
		if len(members) == 0 {
			members = []string{"direct"}
			warnings = append(warnings, fmt.Sprintf(
				"策略组「%s」没有匹配到任何节点，已填入 direct 兜底（否则 shoes 会拒绝整份配置）", s.Name))
		}

		g := shoesGroup{
			Name:          s.Name,
			Type:          shoesType,
			ClientProxies: members,
		}

		if shoesType == "selector" && len(members) > 0 {
			g.Default = members[0]
		}
		if shoesType == "url-test" {
			g.URL = defaultStr(s.URL, clashSpeedTestURL)
			if s.Interval > 0 {
				g.Interval = s.Interval
			} else {
				g.Interval = 300
			}
			if s.Tolerance > 0 {
				g.Tolerance = s.Tolerance
			} else {
				g.Tolerance = 50
			}
		}

		groups = append(groups, g)
	}

	return groups, warnings
}

func hasModifier(modifiers []string, target string) bool {
	for _, m := range modifiers {
		if strings.EqualFold(m, target) {
			return true
		}
	}
	return false
}

// translateClashRulesToShoes 将 Clash 分流规则翻译成 shoes 的 rules 结构。
func translateClashRulesToShoes(
	rules []string,
	groupNames map[string]struct{},
	providers map[string]RuleProviderSpec,
) ([]shoesRule, string, []string) {
	var warnings []string
	var out []shoesRule
	final := ""

	for i, raw := range rules {
		r, err := parseClashRule(raw)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("第 %d 条规则「%s」无法解析，已忽略", i+1, raw))
			continue
		}

		// 目标映射
		action := "allow"
		clientChain := ""
		upperTarget := strings.ToUpper(r.Target)

		if upperTarget == "DIRECT" {
			clientChain = "direct"
		} else if upperTarget == "REJECT" || upperTarget == "REJECT-DROP" {
			action = "block"
		} else if _, ok := groupNames[r.Target]; ok {
			clientChain = r.Target
		} else {
			warnings = append(warnings, fmt.Sprintf(
				"第 %d 条规则的目标「%s」不是已定义的策略组，已忽略该规则", i+1, r.Target))
			continue
		}

		if r.Type == "MATCH" {
			if final == "" {
				final = clientChain
				if action == "block" {
					final = "REJECT"
				}
				out = append(out, shoesRule{
					Masks:       "0.0.0.0/0",
					Action:      action,
					ClientChain: clientChain,
					Raw:         raw,
				})
			} else {
				warnings = append(warnings, fmt.Sprintf(
					"第 %d 条 MATCH 的目标是「%s」，但已有更靠前的 MATCH 生效，本条不生效", i+1, r.Target))
			}
			continue
		}

		// 若已有 MATCH 生效，之后的规则在 Clash 语义下为死规则
		if final != "" {
			warnings = append(warnings, fmt.Sprintf(
				"第 %d 条规则「%s」位于 MATCH 之后，已忽略以保持两端分流一致", i+1, raw))
			continue
		}

		noResolve := hasModifier(r.Modifiers, "no-resolve")
		rule, skip := clashRuleToShoesPredicate(r, providers)
		if skip != "" {
			warnings = append(warnings, fmt.Sprintf("第 %d 条规则「%s」：%s", i+1, raw, skip))
			continue
		}

		rule.Action = action
		rule.ClientChain = clientChain
		rule.NoResolve = noResolve
		rule.Raw = raw
		out = append(out, rule)
	}

	return out, final, warnings
}

// clashRuleToShoesPredicate 转换单个规则的匹配谓词。
func clashRuleToShoesPredicate(r clashRule, providers map[string]RuleProviderSpec) (shoesRule, string) {
	rule := shoesRule{}
	switch r.Type {
	case "DOMAIN":
		rule.Masks = map[string]any{"domain": splitPayload(r.Payload)}
	case "DOMAIN-SUFFIX":
		rule.Masks = map[string]any{"domain_suffix": splitPayload(r.Payload)}
	case "DOMAIN-KEYWORD":
		rule.Masks = map[string]any{"domain_keyword": splitPayload(r.Payload)}
	case "DOMAIN-REGEX":
		rule.Masks = map[string]any{"domain_regex": splitPayload(r.Payload)}
	case "IP-CIDR", "IP-CIDR6":
		rule.Masks = map[string]any{"ip_cidr": splitPayload(r.Payload)}
	case "DST-PORT":
		payload := firstPayload(r.Payload)
		if strings.Contains(payload, "-") {
			// shoes 的端口区间格式为 "8000:9000"
			rangeStr := strings.ReplaceAll(payload, "-", ":")
			rule.Masks = map[string]any{"destination_port_range": []string{rangeStr}}
		} else {
			var ports []int
			for _, pStr := range splitPayload(r.Payload) {
				if p, err := strconv.Atoi(strings.TrimSpace(pStr)); err == nil && p > 0 && p <= 65535 {
					ports = append(ports, p)
				}
			}
			if len(ports) == 0 {
				return rule, "端口格式非法，已忽略"
			}
			rule.Masks = map[string]any{"destination_port": ports}
		}
	case "RULE-SET":
		setName := firstPayload(r.Payload)
		if _, ok := providers[setName]; !ok {
			return rule, fmt.Sprintf("引用的规则集「%s」未在方案中声明，已忽略", setName)
		}
		rule.Masks = map[string]any{"rule_group": setName}
	case "GEOSITE", "GEOIP":
		return rule, fmt.Sprintf("%s 规则在 shoes 中需要通过 rule_group 或外部规则源文件引用，已忽略", r.Type)
	case "SRC-IP-CIDR", "SRC-PORT":
		return rule, fmt.Sprintf("shoes 路由不支持基于源地址（%s）的条件匹配，已忽略", r.Type)
	case "PROCESS-NAME", "PROCESS-PATH":
		return rule, fmt.Sprintf("shoes 核心不支持进程嗅探规则（%s），已忽略", r.Type)
	case "NETWORK":
		return rule, "shoes 规则谓词不支持单独指定网络协议类型（NETWORK），已忽略"
	case "IP-ASN", "IP-SUFFIX":
		return rule, fmt.Sprintf("规则类型 %s 在 shoes 中不受支持，已忽略", r.Type)
	default:
		return rule, fmt.Sprintf("规则类型 %s 在 shoes 中不受支持，已忽略", r.Type)
	}
	return rule, ""
}

// buildShoesRuleGroups 提取并构建规则集。
func buildShoesRuleGroups(providers []RuleProviderSpec, rules []shoesRule) []shoesRuleGroup {
	used := make(map[string]struct{})
	for _, r := range rules {
		if m, ok := r.Masks.(map[string]any); ok {
			if rg, ok := m["rule_group"].(string); ok {
				used[rg] = struct{}{}
			}
		}
	}

	var out []shoesRuleGroup
	for _, p := range providers {
		if _, ok := used[p.Name]; !ok {
			continue
		}
		path := p.Path
		if path == "" {
			path = fmt.Sprintf("./rules/%s.yaml", p.Name)
		}
		behavior := p.Behavior
		if behavior == "" {
			behavior = "domain"
		}
		out = append(out, shoesRuleGroup{
			Name:     p.Name,
			Path:     path,
			Behavior: behavior,
			Format:   p.Format,
		})
	}
	return out
}

// validateShoesConfig 校验 shoes 配置的引用自洽性。
func validateShoesConfig(nodes []shoesNode, groups []shoesGroup, rules []shoesRule) error {
	allGroups := make(map[string]struct{}, len(nodes)+len(groups)+1)
	allGroups["direct"] = struct{}{}

	for _, n := range nodes {
		if n.Name == "" {
			return fmt.Errorf("存在未命名的节点")
		}
		if _, dup := allGroups[n.Name]; dup {
			return fmt.Errorf("节点名与已存在名称重名 %q", n.Name)
		}
		allGroups[n.Name] = struct{}{}
	}

	for _, g := range groups {
		if g.Name == "" {
			return fmt.Errorf("存在未命名的策略组")
		}
		if _, dup := allGroups[g.Name]; dup {
			return fmt.Errorf("策略组名称重名 %q", g.Name)
		}
		allGroups[g.Name] = struct{}{}
	}

	for _, g := range groups {
		if len(g.ClientProxies) == 0 {
			return fmt.Errorf("策略组 %q 的成员为空 —— shoes 拒绝加载空策略组", g.Name)
		}
		for _, m := range g.ClientProxies {
			if _, ok := allGroups[m]; !ok {
				return fmt.Errorf("策略组 %q 的成员 %q 未定义 —— shoes 拒绝加载整份配置", g.Name, m)
			}
		}
	}

	// 环检测
	if err := assertNoShoesGroupCycle(groups); err != nil {
		return err
	}

	// 规则目标检测
	for i, r := range rules {
		if r.Action == "allow" && r.ClientChain != "" {
			if _, ok := allGroups[r.ClientChain]; !ok {
				return fmt.Errorf("第 %d 条分流规则的目标 %q 未定义 —— shoes 拒绝加载整份配置", i+1, r.ClientChain)
			}
		}
	}

	return nil
}

// assertNoShoesGroupCycle 检测策略组之间是否存在循环引用。
func assertNoShoesGroupCycle(groups []shoesGroup) error {
	byName := make(map[string]shoesGroup, len(groups))
	for _, g := range groups {
		byName[g.Name] = g
	}

	const (
		white = 0
		gray  = 1
		black = 2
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
		for _, member := range byName[name].ClientProxies {
			if _, isGroup := byName[member]; !isGroup {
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

// writeShoesMap 递归写入键值对映射，保留原始 Unicode/Emoji。
func writeShoesMap(w *yamlWriter, indent int, m map[string]any) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		writeShoesKV(w, indent, k, m[k])
	}
}

// writeShoesKV 递归写入单项 KV。
func writeShoesKV(w *yamlWriter, indent int, key string, val any) {
	switch v := val.(type) {
	case string:
		w.kvString(indent, key, v)
	case bool:
		w.kvBool(indent, key, v)
	case int:
		w.kvInt(indent, key, v)
	case []string:
		if len(v) == 0 {
			w.kv(indent, key, "[]")
			return
		}
		w.key(indent, key)
		for _, item := range v {
			w.line(indent+2, "- "+yamlScalar(item))
		}
	case []int:
		if len(v) == 0 {
			w.kv(indent, key, "[]")
			return
		}
		w.key(indent, key)
		for _, item := range v {
			w.line(indent+2, "- "+strconv.Itoa(item))
		}
	case map[string]string:
		if len(v) == 0 {
			w.kv(indent, key, "{}")
			return
		}
		w.key(indent, key)
		subKeys := make([]string, 0, len(v))
		for sk := range v {
			subKeys = append(subKeys, sk)
		}
		sort.Strings(subKeys)
		for _, sk := range subKeys {
			w.kvString(indent+2, sk, v[sk])
		}
	case map[string]any:
		if len(v) == 0 {
			w.kv(indent, key, "{}")
			return
		}
		w.key(indent, key)
		writeShoesMap(w, indent+2, v)
	default:
		w.kvString(indent, key, fmt.Sprintf("%v", v))
	}
}

// writeShoesYAML 序列化为规范的 shoes YAML 配置文本。
func writeShoesYAML(nodes []shoesNode, groups []shoesGroup, ruleGroups []shoesRuleGroup, rules []shoesRule) string {
	w := &yamlWriter{}

	// 1. 策略组 (ClientConfigGroup)
	for _, g := range groups {
		w.line(0, "- client_group: "+yamlScalar(g.Name))
		w.kvString(2, "type", g.Type)
		if g.Type == "selector" && g.Default != "" {
			w.kvString(2, "default", g.Default)
		}
		if g.Type == "url-test" {
			if g.URL != "" {
				w.kvString(2, "url", g.URL)
			}
			if g.Interval > 0 {
				w.kvInt(2, "interval", g.Interval)
			}
			if g.Tolerance > 0 {
				w.kvInt(2, "tolerance", g.Tolerance)
			}
		}
		w.key(2, "client_proxies")
		for _, member := range g.ClientProxies {
			w.line(4, "- "+yamlScalar(member))
		}
		w.line(0, "")
	}

	// 2. 节点定义 (每个节点独立为一个 client_group)
	for _, n := range nodes {
		w.line(0, "- client_group: "+yamlScalar(n.Name))
		w.line(2, "client_proxies:")
		w.line(4, "- address: "+yamlScalar(n.Address))
		writeShoesKV(w, 6, "protocol", n.Protocol)
		w.line(0, "")
	}

	// 3. 规则集定义 (RuleConfigGroup)
	for _, rg := range ruleGroups {
		w.line(0, "- rule_group: "+yamlScalar(rg.Name))
		w.line(2, "rules:")
		w.line(4, "- path: "+yamlScalar(rg.Path))
		if rg.Behavior != "" {
			w.kvString(6, "behavior", rg.Behavior)
		}
		if rg.Format != "" {
			w.kvString(6, "format", rg.Format)
		}
		w.line(0, "")
	}

	// 4. 本地入站监听器与分流规则 (ServerConfig)
	w.line(0, "- address: "+yamlScalar("127.0.0.1:1080"))
	w.line(2, "protocol:")
	w.kvString(4, "type", "mixed")
	w.kvBool(2, "sniff", true)
	w.key(2, "rules")
	for _, r := range rules {
		switch m := r.Masks.(type) {
		case string:
			w.line(4, "- masks: "+yamlScalar(m))
		case map[string]any:
			w.line(4, "- masks:")
			writeShoesMap(w, 8, m)
		}
		if r.NoResolve {
			w.kvBool(6, "no_resolve", true)
		}
		w.kvString(6, "action", r.Action)
		if r.Action == "allow" && r.ClientChain != "" {
			w.kvString(6, "client_chain", r.ClientChain)
		}
	}

	return strings.TrimRight(w.sb.String(), "\n") + "\n"
}

// assertParseableShoesYAML 把渲染成品用 yaml.Unmarshal 回读自检。
func assertParseableShoesYAML(content string) error {
	if content == "" {
		return nil
	}
	var probe []map[string]any
	if err := yaml.Unmarshal([]byte(content), &probe); err != nil {
		return fmt.Errorf("渲染结果不是合法 shoes YAML（客户端会静默拒绝）: %w", err)
	}
	if len(probe) == 0 {
		return fmt.Errorf("shoes 配置为空数组")
	}
	return nil
}

// renderShoesWithProfile 渲染指定整形方案下的 shoes 配置。
func renderShoesWithProfile(nodes []model.ProxyNode, profile *RenderProfile) (*RenderedOutput, error) {
	if profile == nil {
		p := shoesDefaultProfile()
		profile = &p
	}

	var shoesNodes []shoesNode
	skipped := 0

	for _, n := range nodes {
		sn, ok := nodeToShoesClient(n)
		if !ok {
			skipped++
			continue
		}
		sn.IsSongzhong = n.IsSongzhong
		sn.IsAlive = n.IsAlive
		sn.IsBuiltin = n.IsBuiltin || n.SourceID == "builtin_xray" || n.SourceName == "本系统自建节点"
		sn.IsTrafficInfo = n.IsTrafficInfo || isTrafficInfoNode(n.Name, n.Host)
		sn.SourceID = sourceIDOf(n)
		shoesNodes = append(shoesNodes, *sn)
	}

	if len(shoesNodes) == 0 {
		return &RenderedOutput{
			Content:     "",
			ContentType: FormatContentType(model.OutputFormatShoes),
			Skipped:     skipped,
		}, nil
	}

	// 按订阅源自动生成来源组，挂到主选择组下（与 Clash/Sing-box 行为一致）。
	injected := injectSourceGroups(*profile, nodes, shoesSourceIDs(shoesNodes))
	injected = injectProbeDirectRules(injected, nodes)
	profile = &injected

	// 收集策略组名，防止节点名与策略组同名撞车
	groupNamesList := make([]string, 0, len(profile.Groups))
	for _, g := range profile.Groups {
		groupNamesList = append(groupNamesList, g.Name)
	}
	renamed := uniquifyShoesNodeNames(shoesNodes, groupNamesList...)
	nodeNames := make([]string, 0, len(shoesNodes))
	for _, node := range shoesNodes {
		nodeNames = append(nodeNames, node.Name)
	}
	prunedProfile, regionWarnings := pruneEmptyRegionGroups(*profile, nodeNames, func(selector *NodeSelector) bool {
		for _, node := range shoesNodes {
			if selector.matchesShoes(node) {
				return true
			}
		}
		return false
	})
	profile = &prunedProfile

	warnings := regionWarnings
	groups, groupWarnings := expandShoesGroups(profile.Groups, shoesNodes)
	warnings = append(warnings, groupWarnings...)

	groupNamesMap := make(map[string]struct{}, len(groups))
	for _, g := range groups {
		groupNamesMap[g.Name] = struct{}{}
	}

	providersMap := make(map[string]RuleProviderSpec, len(profile.Providers))
	for _, p := range profile.Providers {
		providersMap[p.Name] = p
	}

	shoesRules, final, ruleWarnings := translateClashRulesToShoes(profile.Rules, groupNamesMap, providersMap)
	warnings = append(warnings, ruleWarnings...)

	// 若未声明 MATCH，自动兜底到首个策略组
	if final == "" && len(groups) > 0 {
		fallback := groups[0].Name
		shoesRules = append(shoesRules, shoesRule{
			Masks:       "0.0.0.0/0",
			Action:      "allow",
			ClientChain: fallback,
		})
		warnings = append(warnings, fmt.Sprintf("方案没有 MATCH 兜底规则，未命中流量将走「%s」", fallback))
	}

	ruleGroups := buildShoesRuleGroups(profile.Providers, shoesRules)

	if err := validateShoesConfig(shoesNodes, groups, shoesRules); err != nil {
		return nil, fmt.Errorf("shoes 配置引用完整性校验失败: %w", err)
	}

	content := writeShoesYAML(shoesNodes, groups, ruleGroups, shoesRules)
	if err := assertParseableShoesYAML(content); err != nil {
		return nil, err
	}

	return &RenderedOutput{
		Content:     content,
		ContentType: FormatContentType(model.OutputFormatShoes),
		NodeCount:   len(shoesNodes),
		Skipped:     skipped,
		Renamed:     renamed,
		Warnings:    warnings,
	}, nil
}
