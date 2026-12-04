package subscriber

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"qy-dash/internal/model"
)

// ============================================================
// 渲染：ProxyNode[] → 客户端格式
// ============================================================

// RenderedOutput 渲染结果。
type RenderedOutput struct {
	Content     string
	ContentType string
	NodeCount   int
	// Skipped 因目标格式不支持而跳过的节点数（如非 Meta 的 Clash 遇 REALITY 节点）。
	Skipped int
	// Renamed 因重名被自动加序号的节点数。
	//
	// 重名不是用户的错：rename_template 用 {region} 必然让同地区节点同名。
	// 但 Clash 对重名 proxy 拒绝加载整份配置，所以必须改名。改了就要让用户
	// 知道，否则他会疑惑「我明明写的是统一名字，为什么出来带序号」。
	Renamed int
	// Warnings 渲染期调和所做的改动，面向用户的中文文案。
	//
	// 必须回显：空组被填了 DIRECT、规则被改指、组被移除，这些都在**悄悄
	// 改变用户配置的实际效果**。不说出来，用户就只能靠猜。
	Warnings []string
}

// Render 按目标格式渲染节点列表，使用内置的默认整形方案。
//
// 保留这个两参数形态是刻意的：绝大多数调用点（以及大量测试）并不关心整形
// 方案，让它们继续用默认值，重构就不必波及它们。
func Render(nodes []model.ProxyNode, format model.SubOutputFormat) (*RenderedOutput, error) {
	return RenderWithProfile(nodes, format, nil)
}

// RenderWithProfile 按目标格式与指定整形方案渲染节点列表。
//
// profile 为 nil 时的默认方案**按格式分流**：Clash 系用 defaultRenderProfile
// （中文组名），sing-box 用 singboxDefaultProfile（proxy / auto）——两者的
// 默认组名不同是为了与各自的 golden 输出逐字节一致，在顶层统一替换会让
// sing-box 拿到 Clash 的组名。
func RenderWithProfile(nodes []model.ProxyNode, format model.SubOutputFormat, profile *RenderProfile) (*RenderedOutput, error) {
	switch format {
	case model.OutputFormatV2ray:
		// v2ray 是平铺的链接列表，没有策略组与分流的概念，profile 不适用
		return renderV2ray(nodes)
	case model.OutputFormatClash:
		if profile == nil {
			p := defaultRenderProfile()
			profile = &p
		}
		return renderClash(nodes, false, *profile)
	case model.OutputFormatClashMeta:
		if profile == nil {
			p := defaultRenderProfile()
			profile = &p
		}
		return renderClash(nodes, true, *profile)
	case model.OutputFormatSingbox:
		// sing-box 的策略组是 outbounds[].outbounds tag，与 Clash 的
		// proxy-groups 不同构，翻译逻辑在 singbox.go；
		// nil 时用它自己的默认方案（组名 proxy / auto）
		return renderSingboxWithProfile(nodes, profile)
	case model.OutputFormatShoes:
		// shoes 基于 Rust 开发，配置由 client_group、rule_group 与 inbound rules 组成，
		// 规则与 Clash 不兼容，翻译逻辑在 shoes.go；
		// nil 时用它自己的默认方案（组名 proxy / auto）
		return renderShoesWithProfile(nodes, profile)
	default:
		return nil, fmt.Errorf("不支持的输出格式 %q", format)
	}
}

// FormatContentType 返回格式对应的 MIME 类型。
// 对齐主流机场与订阅转换服务（Sub-Store / Subconverter / V2Board 等）：
// 统一返回 text/plain; charset=utf-8，防止浏览器将其误识别为下载文件强制弹出保存提示，
// 同时各代理客户端（Clash Verge、Mihomo、Shadowrocket、Shoes 等）均完美兼容解析。
func FormatContentType(format model.SubOutputFormat) string {
	switch format {
	case model.OutputFormatSingbox:
		return "application/json"
	default:
		return "text/plain; charset=utf-8"
	}
}

// FormatExtension 返回格式对应的文件扩展名（Content-Disposition 用）。
func FormatExtension(format model.SubOutputFormat) string {
	switch format {
	case model.OutputFormatClash, model.OutputFormatClashMeta, model.OutputFormatShoes:
		return "yaml"
	case model.OutputFormatSingbox:
		return "json"
	default:
		return "txt"
	}
}

// ---- v2ray ----

// renderV2ray 输出每行一条 URI，末尾整体 Base64 编码。
// 目标客户端：v2rayN、Shadowrocket、Nekoray、v2rayNG。
func renderV2ray(nodes []model.ProxyNode) (*RenderedOutput, error) {
	var lines []string
	for _, n := range nodes {
		link, ok := nodeToURI(n)
		if !ok {
			continue
		}
		lines = append(lines, link)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n")))
	return &RenderedOutput{
		Content:     encoded,
		ContentType: FormatContentType(model.OutputFormatV2ray),
		NodeCount:   len(lines),
	}, nil
}

// paramAny 返回首个存在的非空参数值（用于同一语义的多种写法）。
func paramAny(params map[string]string, keys ...string) string {
	for _, k := range keys {
		if v, ok := params[k]; ok && v != "" {
			return v
		}
	}
	return ""
}

// nodeToURI 将 ProxyNode 还原为分享 URI；无法构造时返回 false。
func nodeToURI(n model.ProxyNode) (string, bool) {
	if n.RawLink != "" && n.Protocol == "" {
		return n.RawLink, true
	}
	if n.Host == "" || n.Port <= 0 {
		// 无 host/port 时仅在有 RawLink 的情况下透传
		if n.RawLink != "" {
			return n.RawLink, true
		}
		return "", false
	}

	name := url.QueryEscape(n.Name)
	proto := CanonicalProtocol(n.Protocol)
	switch proto {
	case "vless", "trojan", "hysteria2", "tuic", "anytls":
		secret := n.Params["uuid"]
		if proto != "vless" {
			secret = n.Params["password"]
		}
		if secret == "" {
			secret = n.Params["uuid"] // tuic 的 uuid 语义
		}
		q := url.Values{}
		// 按协议输出常用参数，保持与主流客户端生成格式一致
		for _, k := range []string{"encryption", "flow", "security", "sni", "fp", "pbk", "sid", "spx",
			"type", "host", "path", "serviceName", "alpn", "obfs", "obfs-password",
			"congestion_control", "udp_relay_mode"} {
			if v, ok := n.Params[k]; ok && v != "" {
				q.Set(k, v)
			}
		}
		// serviceName / grpc_service_name 二义性归一
		if v := paramAny(n.Params, "serviceName", "grpc_service_name"); v != "" {
			q.Set("serviceName", v)
		}
		// allowInsecure 的三种写法归一（解析时 query key 已全部小写）
		if v := paramAny(n.Params, "allowInsecure", "allowinsecure", "allow_insecure"); v != "" {
			q.Set("allowInsecure", v)
		}
		// hysteria2 / tuic 链接规范用 insecure 参数名
		if proto == "hysteria2" || proto == "tuic" {
			if v := paramAny(n.Params, "insecure", "allowinsecure", "allow_insecure"); v != "" {
				q.Set("insecure", v)
				q.Del("allowInsecure")
			}
		}
		if dp := defaultStr(n.DialerProxy, n.Params["dialer_proxy"]); dp != "" {
			q.Set("dialer_proxy", dp)
		}
		enc := q.Encode()
		uri := fmt.Sprintf("%s://%s@%s", proto, secret, hostPortStr(n.Host, n.Port))
		if enc != "" {
			uri += "?" + enc
		}
		if name != "" {
			uri += "#" + name
		}
		return uri, true

	case "ss":
		method := n.Params["method"]
		password := n.Params["password"]
		if method == "" || password == "" {
			return "", false
		}
		userInfo := base64.StdEncoding.EncodeToString([]byte(method + ":" + password))
		uri := fmt.Sprintf("ss://%s@%s", userInfo, hostPortStr(n.Host, n.Port))
		if plugin, opts := resolveSingboxSSPlugin(n); plugin != "" {
			pluginStr := plugin
			if opts != "" {
				pluginStr += ";" + opts
			}
			uri += "?plugin=" + url.QueryEscape(pluginStr)
		} else if plugin, ok := n.Params["plugin"]; ok && plugin != "" {
			uri += "?plugin=" + url.QueryEscape(plugin)
		}
		if name != "" {
			uri += "#" + name
		}
		return uri, true

	case "vmess":
		return buildVmessURI(n, name)

	case "http":
		username := n.Params["username"]
		password := n.Params["password"]
		scheme := "http"
		if n.Params["security"] == "tls" {
			scheme = "https"
		}
		var auth string
		if username != "" || password != "" {
			if password != "" {
				auth = fmt.Sprintf("%s:%s@", url.QueryEscape(username), url.QueryEscape(password))
			} else {
				auth = fmt.Sprintf("%s@", url.QueryEscape(username))
			}
		}
		q := url.Values{}
		if sni := n.Params["sni"]; sni != "" {
			q.Set("sni", sni)
		}
		if v := paramAny(n.Params, "allowInsecure", "allowinsecure", "allow_insecure"); v != "" {
			q.Set("allowInsecure", v)
		}
		enc := q.Encode()
		uri := fmt.Sprintf("%s://%s%s", scheme, auth, hostPortStr(n.Host, n.Port))
		if enc != "" {
			uri += "?" + enc
		}
		if name != "" {
			uri += "#" + name
		}
		return uri, true

	case "socks":
		username := n.Params["username"]
		password := n.Params["password"]
		var auth string
		if username != "" || password != "" {
			if password != "" {
				auth = fmt.Sprintf("%s:%s@", url.QueryEscape(username), url.QueryEscape(password))
			} else {
				auth = fmt.Sprintf("%s@", url.QueryEscape(username))
			}
		}
		uri := fmt.Sprintf("socks5://%s%s", auth, hostPortStr(n.Host, n.Port))
		if name != "" {
			uri += "#" + name
		}
		return uri, true

	default:
		// 未知协议：RawLink 透传，不丢节点
		if n.RawLink != "" {
			return n.RawLink, true
		}
		return "", false
	}
}

// buildVmessURI 由 ProxyNode 重建 vmess://base64(JSON) 链接。
func buildVmessURI(n model.ProxyNode, escapedName string) (string, bool) {
	uuid := n.Params["uuid"]
	if uuid == "" {
		return "", false
	}
	vm := map[string]any{
		"v":    "2",
		"ps":   n.Name,
		"add":  n.Host,
		"port": fmt.Sprintf("%d", n.Port),
		"id":   uuid,
		"aid":  "0",
		"scy":  defaultStr(n.Params["scy"], "auto"),
		"net":  defaultStr(n.Params["type"], "tcp"),
	}
	if v, ok := n.Params["alterId"]; ok && v != "" {
		vm["aid"] = v
	}
	if v, ok := n.Params["host"]; ok {
		vm["host"] = v
	}
	if v, ok := n.Params["path"]; ok {
		vm["path"] = v
	}
	if v, ok := n.Params["serviceName"]; ok && v != "" {
		vm["path"] = v
	}
	if v, ok := n.Params["grpc_service_name"]; ok && v != "" {
		vm["path"] = v
	}
	if v, ok := n.Params["type"]; ok {
		vm["type"] = v
	}
	// tls 字段：security=tls/reality → tls
	switch n.Params["security"] {
	case "tls", "reality":
		vm["tls"] = "tls"
	default:
		vm["tls"] = "none"
	}
	if v, ok := n.Params["sni"]; ok && v != "" {
		vm["sni"] = v
	}
	if v, ok := n.Params["alpn"]; ok && v != "" {
		vm["alpn"] = v
	}
	if v, ok := n.Params["fp"]; ok && v != "" {
		vm["fp"] = v
	}
	raw, err := json.Marshal(vm)
	if err != nil {
		return "", false
	}
	encoded := base64.StdEncoding.EncodeToString(raw)
	uri := "vmess://" + encoded
	if escapedName != "" {
		uri += "#" + escapedName
	}
	return uri, true
}

// ---- Clash / Clash.Meta ----
//
// 结构体保留 yaml tag 仅用于回读测试；输出改由 writeClashYAML 手写，
// 因为 yaml.v3 的 is_printable 只接受 ≤3 字节 UTF-8，会把节点名里的 emoji
// 转义成 \U0001F1ED 序列——虽然 Clash 能解析转义，但订阅文件里全是转义符
// 严重影响可读性，且与主流订阅的呈现方式不一致。

type clashProxy struct {
	Name                 string
	Type                 string
	Server               string
	Port                 int
	Ports                string
	HopInterval          int
	DialerProxy          string
	Username             string
	Password             string
	UUID                 string
	AlterId              int
	Cipher               string
	UDP                  bool
	TLS                  bool
	Servername           string
	Flow                 string
	ClientFingerprint    string
	SkipCertVerify       bool
	Network              string
	CongestionController string
	Up                   string
	Down                 string
	HysteriaProtocol     string
	Obfs                 string
	ALPN                 []string
	RealityOpts          *clashReality
	WSOpts               *clashWSOpts
	H2Opts               *clashH2Opts
	HTTPOpts             *clashHTTPOpts
	GRPCOpts             *clashGRPCOpts
	Plugin               string
	PluginOpts           map[string]any
	IsSongzhong          bool
	IsAlive              bool
	IsBuiltin            bool
	IsTrafficInfo        bool
	RequiresFronting     bool
	SourceID             string
}

type clashReality struct {
	PublicKey string
	ShortID   string
}

type clashWSOpts struct {
	Path    string
	Headers map[string]string
}

type clashH2Opts struct {
	Path string
	Host []string
}

type clashHTTPOpts struct {
	Path    []string
	Headers map[string][]string
}

type clashGRPCOpts struct {
	GRPCServiceName string
}

type clashGroup struct {
	Name      string
	Type      string
	Proxies   []string
	URL       string
	Interval  int
	Tolerance int
}

// metaOnlyProtocols 仅 Clash.Meta 内核支持的协议。
var metaOnlyProtocols = map[string]struct{}{
	"hysteria2": {}, "hy2": {}, "hysteria": {}, "hy": {}, "tuic": {}, "anytls": {},
}

// Clash 内置策略组的名称。
//
// 组名与 rules 的 MATCH 目标必须一致：Clash 遇到引用了不存在策略组的规则会
// 拒绝加载整份配置，症状是「订阅导入后节点全空」而非报错。
// 因此这里定义为常量，rules 直接引用 clashGroupMain 而非重复字面量。
const (
	clashGroupMain    = "🚀 节点选择"
	clashGroupAuto    = "♻️ 自动选择"
	clashSpeedTestURL = "http://www.gstatic.com/generate_204"
)

// renderClash 渲染 Clash 配置。
// meta=false（标准 Clash）时 REALITY 节点与 Meta 独有协议节点会被跳过并计数，
// 而非静默丢弃——UI 需显式提示跳过数量。
func renderClash(nodes []model.ProxyNode, meta bool, profile RenderProfile) (*RenderedOutput, error) {
	var proxies []clashProxy
	skipped := 0

	for _, n := range nodes {
		if !meta {
			if n.Params["security"] == "reality" {
				skipped++
				continue
			}
			if _, ok := metaOnlyProtocols[strings.ToLower(n.Protocol)]; ok {
				skipped++
				continue
			}
		}
		p, ok := nodeToClashProxy(n)
		if !ok {
			skipped++
			continue
		}
		proxies = append(proxies, p)
	}

	if len(proxies) == 0 {
		return &RenderedOutput{
			Content:     "",
			ContentType: FormatContentType(model.OutputFormatClash),
			Skipped:     skipped,
		}, nil
	}

	// 按订阅源自动生成来源组（每个订阅源 + 自建节点各一组），挂到主选择组下。
	// 必须在唯一化之前注入，好让组名参与撞名保护；节点已在上面按 meta 过滤，
	// 空来源不会生成空组。无来源标注的节点（测试构造）不触发注入。
	profile = injectSourceGroups(profile, nodes, clashSourceIDs(proxies))
	profile = injectProbeDirectRules(profile, nodes)

	// 名称唯一化必须在展开策略组之前：重名会让 mihomo 拒绝整份配置，
	// 而上游不保证唯一（rename_template 用 {region} 就会塌缩同地区节点）。
	// 选择器也必须对唯一化之后的名字求值，否则组里会出现 proxies 段没有的名字。
	// 把策略组名预置进 used 集合：若节点与策略组同名，节点自动改名为「组名 2」，
	// 防止撞车导致引用歧义与校验失败。
	groupNames := make([]string, 0, len(profile.Groups))
	for _, g := range profile.Groups {
		groupNames = append(groupNames, g.Name)
	}
	renamed := uniquifyProxyNames(proxies, groupNames...)
	proxyNames := make([]string, 0, len(proxies))
	for _, proxy := range proxies {
		proxyNames = append(proxyNames, proxy.Name)
	}
	profile, regionWarnings := pruneEmptyRegionGroups(profile, proxyNames, func(selector *NodeSelector) bool {
		for _, proxy := range proxies {
			if selector.matches(proxy) {
				return true
			}
		}
		return false
	})

	groups := expandClashGroups(profile.Groups, proxies)

	// 将所有策略组的 dialer-proxy 设置与 legacy relay 组转换为基于 dialer-proxy 的链式代理节点与对应策略组
	// （彻底解决 Mihomo: relay type was removed, please using dialer-proxy instead 报错）
	var relayWarnings []string
	proxies, groups, relayWarnings = applyDialerProxies(proxies, groups, profile.Groups)
	warnings := append(regionWarnings, relayWarnings...)

	// 调和：节点集合在渲染期才确定，保存时合法的组可能此刻已是空组。
	// 必须在校验之前做，否则一个「上游临时少了几个节点」就会让整份订阅报错。
	groups, reconcileWarnings := reconcileGroups(groups, profile.Rules)
	warnings = append(warnings, reconcileWarnings...)

	// 调和节点 dialer-proxy：清理悬空或自引用的 dialer-proxy 目标，防止 Mihomo 内核校验报错
	var dialerWarnings []string
	proxies, dialerWarnings = reconcileDialerProxies(proxies, groups)
	warnings = append(warnings, dialerWarnings...)

	// 规则可能指向被整组删掉的组，改指到第一个存活的组。
	// 顺序：先调和组，再修规则——规则要知道最终还剩哪些组。
	fallbackGroup := ""
	if len(groups) > 0 {
		fallbackGroup = groups[0].Name
	}
	rules, ruleWarnings := retargetOrphanRules(profile.Rules, groups, fallbackGroup)
	warnings = append(warnings, ruleWarnings...)
	if len(rules) == 0 && fallbackGroup != "" {
		rules = []string{"MATCH," + fallbackGroup}
		warnings = append(warnings, fmt.Sprintf("方案未定义分流规则或规则均已失效，已自动补充 MATCH,%s 兜底", fallbackGroup))
	}

	// 标准 Clash 不认 mihomo 专有的规则类型与目标，原样发出去会让它拒绝
	// 加载整份配置。方案是可复用实体，同一份可能同时挂在两种格式的输出上，
	// 所以这里降级而不是报错。
	if !meta {
		var downgradeWarnings []string
		rules, downgradeWarnings = downgradeRulesForStandardClash(rules)
		warnings = append(warnings, downgradeWarnings...)
	}

	// 只保留真正被规则引用的规则集：客户端会去**逐个下载**声明的规则集，
	// 留着没人用的纯属让用户多等几次网络请求。
	providers, providerWarnings := pruneUnusedProviders(profile.Providers, rules, meta)
	warnings = append(warnings, providerWarnings...)

	if err := validateClashConfig(proxies, groups, rules); err != nil {
		return nil, fmt.Errorf("Clash 配置引用完整性校验失败: %w", err)
	}

	content := writeClashYAML(proxies, groups, providers, rules)
	if err := assertParseableYAML(content); err != nil {
		return nil, err
	}

	format := model.OutputFormatClash
	if meta {
		format = model.OutputFormatClashMeta
	}
	return &RenderedOutput{
		Content:     content,
		ContentType: FormatContentType(format),
		NodeCount:   len(proxies),
		Skipped:     skipped,
		Renamed:     renamed,
		Warnings:    warnings,
	}, nil
}

// applyDialerProxies 处理策略组的 dialer-proxy 设置及历史 legacy relay 策略组。
// 1. 对于显式指定了 DialerProxy 的策略组（现代内核推荐模式），自动为该组所辖节点建立带有 dialer-proxy 的中继链。
// 2. 对于历史配置中的 relay 策略组，自动将其转换为 select 策略组并生成带有 dialer-proxy 的代理链。
// （彻底解决 Mihomo: relay type was removed, please using dialer-proxy instead 报错）
func applyDialerProxies(proxies []clashProxy, groups []clashGroup, specs []ProxyGroupSpec) ([]clashProxy, []clashGroup, []string) {
	var warnings []string

	hasRelay := false
	hasGroupDialer := false
	specMap := make(map[string]ProxyGroupSpec, len(specs))
	for _, s := range specs {
		specMap[s.Name] = s
		if strings.TrimSpace(s.DialerProxy) != "" {
			hasGroupDialer = true
		}
	}
	for _, g := range groups {
		if g.Type == "relay" {
			hasRelay = true
			break
		}
	}
	if !hasRelay && !hasGroupDialer {
		return proxies, groups, nil
	}

	proxyMap := make(map[string]clashProxy, len(proxies))
	for _, p := range proxies {
		proxyMap[p.Name] = p
	}

	groupMap := make(map[string]clashGroup, len(groups))
	for _, g := range groups {
		groupMap[g.Name] = g
	}

	newGroups := make([]clashGroup, 0, len(groups))
	for _, g := range groups {
		spec, hasSpec := specMap[g.Name]

		// 场景 A: 现代 dialer-proxy 策略组（组内指定了 dialer_proxy: "前置代理名"）
		if hasSpec && strings.TrimSpace(spec.DialerProxy) != "" && g.Type != "relay" {
			entryName := NormalizeDialerProxy(spec.DialerProxy)
			if entryName == g.Name {
				warnings = append(warnings, fmt.Sprintf(
					"策略组「%s」的前置代理不能指向自身，已跳过链式代理注入", g.Name))
				newGroups = append(newGroups, g)
				continue
			}
			_, hasProxy := proxyMap[entryName]
			_, hasGroup := groupMap[entryName]
			if !hasProxy && !hasGroup {
				warnings = append(warnings, fmt.Sprintf(
					"策略组「%s」指定的前置代理「%s」既不是已知节点也不是已知策略组，无法建立链式代理，已跳过链式代理注入",
					g.Name, entryName))
				newGroups = append(newGroups, g)
				continue
			}
			var chainedProxies []string
			for _, targetName := range g.Proxies {
				if targetName == entryName || targetName == "DIRECT" || targetName == "REJECT" {
					chainedProxies = append(chainedProxies, targetName)
					continue
				}
				targetProxy, isProxy := proxyMap[targetName]
				targetGroup, isGroup := groupMap[targetName]
				if isProxy {
					chainedName := fmt.Sprintf("%s ➔ %s", entryName, targetName)
					if _, exists := proxyMap[chainedName]; !exists {
						chained := targetProxy
						chained.Name = chainedName
						chained.DialerProxy = entryName
						proxies = append(proxies, chained)
						proxyMap[chainedName] = chained
					}
					chainedProxies = append(chainedProxies, chainedName)
				} else if isGroup {
					for _, memberName := range targetGroup.Proxies {
						if memberProxy, ok := proxyMap[memberName]; ok {
							chainedName := fmt.Sprintf("%s ➔ %s", entryName, memberName)
							if _, exists := proxyMap[chainedName]; !exists {
								chained := memberProxy
								chained.Name = chainedName
								chained.DialerProxy = entryName
								proxies = append(proxies, chained)
								proxyMap[chainedName] = chained
							}
							chainedProxies = append(chainedProxies, chainedName)
						}
					}
				} else {
					chainedProxies = append(chainedProxies, targetName)
				}
			}
			if len(chainedProxies) > 0 {
				g.Proxies = chainedProxies
			}
			newGroups = append(newGroups, g)
			continue
		}

		// 场景 B: 历史遗留 relay 策略组处理（保留 100% 向后兼容）
		if g.Type != "relay" {
			newGroups = append(newGroups, g)
			continue
		}

		// 强制将策略组类型由 relay 改为 select，防止触发 Mihomo 废弃报错
		g.Type = "select"

		if len(g.Proxies) < 2 {
			newGroups = append(newGroups, g)
			continue
		}

		isMultiExit := hasSpec && len(spec.Members) == 1 && len(g.Proxies) > 2

		if isMultiExit {
			entryName := spec.Members[0]
			var chainedExits []string
			for _, exitName := range g.Proxies {
				if exitName == entryName {
					continue
				}
				targetProxy, ok := proxyMap[exitName]
				if !ok {
					continue
				}
				chainedName := fmt.Sprintf("%s ➔ %s", entryName, exitName)
				if _, exists := proxyMap[chainedName]; !exists {
					chained := targetProxy
					chained.Name = chainedName
					chained.DialerProxy = entryName
					proxies = append(proxies, chained)
					proxyMap[chainedName] = chained
				}
				chainedExits = append(chainedExits, chainedName)
			}
			if len(chainedExits) > 0 {
				g.Proxies = chainedExits
			}
		} else {
			// 线性链式模式（Hop 1 -> Hop 2 -> ... -> Hop N）
			currentDialer := g.Proxies[0]
			var chainedExits []string

			for hopIdx := 1; hopIdx < len(g.Proxies); hopIdx++ {
				targetName := g.Proxies[hopIdx]
				targetProxy, isProxy := proxyMap[targetName]
				targetGroup, isGroup := groupMap[targetName]

				if isProxy {
					chainedName := fmt.Sprintf("%s ➔ %s", currentDialer, targetName)
					if _, exists := proxyMap[chainedName]; !exists {
						chained := targetProxy
						chained.Name = chainedName
						chained.DialerProxy = currentDialer
						proxies = append(proxies, chained)
						proxyMap[chainedName] = chained
					}
					currentDialer = chainedName
					if hopIdx == len(g.Proxies)-1 {
						chainedExits = []string{chainedName}
					}
				} else if isGroup {
					// 目标为一个策略组，展开该组内所有具体 proxy
					var groupExits []string
					for _, memberName := range targetGroup.Proxies {
						if memberProxy, ok := proxyMap[memberName]; ok {
							chainedName := fmt.Sprintf("%s ➔ %s", currentDialer, memberName)
							if _, exists := proxyMap[chainedName]; !exists {
								chained := memberProxy
								chained.Name = chainedName
								chained.DialerProxy = currentDialer
								proxies = append(proxies, chained)
								proxyMap[chainedName] = chained
							}
							groupExits = append(groupExits, chainedName)
						}
					}
					if len(groupExits) > 0 {
						chainedExits = groupExits
					}
				} else {
					warnings = append(warnings, fmt.Sprintf(
						"策略组「%s」的链式成员「%s」无法作为落地节点生成 dialer-proxy", g.Name, targetName))
					currentDialer = targetName
				}
			}

			if len(chainedExits) > 0 {
				g.Proxies = chainedExits
			}
		}

		newGroups = append(newGroups, g)
	}

	return proxies, newGroups, warnings
}

// reconcileDialerProxies 校验并调和所有节点的 dialer-proxy。
// 若节点指定的 dialer-proxy 在最终配置中不存在（既非 proxy 也非策略组），
// 或指向自身成环，则自动移除该节点的 dialer-proxy 并追加警告，
// 彻底杜绝 Mihomo 启动报 "proxy [...] dialer-proxy [...] not found" 导致整份订阅失效。
func reconcileDialerProxies(proxies []clashProxy, groups []clashGroup) ([]clashProxy, []string) {
	validTargets := make(map[string]struct{}, len(proxies)+len(groups))
	for _, p := range proxies {
		validTargets[p.Name] = struct{}{}
	}
	for _, g := range groups {
		validTargets[g.Name] = struct{}{}
	}

	var warnings []string
	for i := range proxies {
		dp := NormalizeDialerProxy(proxies[i].DialerProxy)
		proxies[i].DialerProxy = dp
		if dp == "" {
			continue
		}
		if dp == proxies[i].Name {
			warnings = append(warnings, fmt.Sprintf(
				"节点「%s」的 dialer-proxy 指向自身，已自动清除", proxies[i].Name))
			proxies[i].DialerProxy = ""
			continue
		}
		if _, ok := validTargets[dp]; !ok {
			warnings = append(warnings, fmt.Sprintf(
				"节点「%s」引用的前置代理「%s」不存在，已自动移除 dialer-proxy 避免内核报错",
				proxies[i].Name, dp))
			proxies[i].DialerProxy = ""
			continue
		}
	}
	return proxies, warnings
}

// normalizeHysteriaBandwidth 规范化 Hysteria v1 的上下行速率字段（Clash/Mihomo 要求非空且带单位或为正数）。
func normalizeHysteriaBandwidth(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "0" {
		return fallback
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return s
		}
	}
	return s + " Mbps"
}

// nodeToClashProxy 将 ProxyNode 映射为 Clash proxy 项。
func nodeToClashProxy(n model.ProxyNode) (clashProxy, bool) {
	if n.Host == "" || n.Port <= 0 {
		return clashProxy{}, false
	}
	name := n.Name
	if name == "" {
		name = fmt.Sprintf("%s %s:%d", n.Protocol, n.Host, n.Port)
	}
	dp := NormalizeDialerProxy(n.DialerProxy)
	if dp == "" {
		dp = NormalizeDialerProxy(paramAny(n.Params, "dialer_proxy", "dialer-proxy"))
	}
	p := clashProxy{
		Name:          name,
		Server:        n.Host,
		Port:          n.Port,
		DialerProxy:   dp,
		UDP:           true,
		IsSongzhong:      n.IsSongzhong,
		IsAlive:          n.IsAlive,
		IsBuiltin:        n.IsBuiltin || n.SourceID == "builtin_xray" || n.SourceName == "本系统自建节点",
		IsTrafficInfo:    n.IsTrafficInfo || isTrafficInfoNode(n.Name, n.Host),
		RequiresFronting: nodeRequiresFronting(n) || dp != "",
		SourceID:         sourceIDOf(n),
	}

	proto := CanonicalProtocol(n.Protocol)
	switch proto {
	case "vless":
		p.Type = "vless"
		p.UUID = n.Params["uuid"]
		if p.UUID == "" {
			return clashProxy{}, false
		}
	case "vmess":
		p.Type = "vmess"
		p.UUID = n.Params["uuid"]
		if p.UUID == "" {
			return clashProxy{}, false
		}
		p.Cipher = defaultStr(n.Params["scy"], "auto")
		if aidStr := defaultStr(n.Params["alterId"], n.Params["aid"]); aidStr != "" {
			if aid, err := strconv.Atoi(aidStr); err == nil {
				p.AlterId = aid
			}
		}
	case "trojan":
		p.Type = "trojan"
		p.Password = n.Params["password"]
		if p.Password == "" {
			return clashProxy{}, false
		}
	case "ss":
		p.Type = "ss"
		p.Cipher = n.Params["method"]
		p.Password = n.Params["password"]
		if p.Cipher == "" || p.Password == "" {
			return clashProxy{}, false
		}
		if pluginName, pluginOpts := resolveClashSSPlugin(n); pluginName != "" {
			p.Plugin = pluginName
			p.PluginOpts = pluginOpts
		}
	case "http":
		p.Type = "http"
		p.Username = n.Params["username"]
		p.Password = n.Params["password"]
		p.UDP = false
	case "socks":
		p.Type = "socks5"
		p.Username = n.Params["username"]
		p.Password = n.Params["password"]
		p.UDP = true
	case "hysteria2":
		p.Type = "hysteria2"
		p.Password = n.Params["password"]
		if p.Password == "" {
			return clashProxy{}, false
		}
		if ports := paramAny(n.Params, "mport", "ports"); ports != "" {
			p.Ports = ports
			p.HopInterval = 30
		}
	case "hysteria":
		p.Type = "hysteria"
		p.Password = n.Params["password"]
		if p.Password == "" {
			p.Password = n.Params["auth_str"]
		}
		if p.Password == "" {
			return clashProxy{}, false
		}
		p.Up = normalizeHysteriaBandwidth(paramAny(n.Params, "up", "upmbps"), "100 Mbps")
		p.Down = normalizeHysteriaBandwidth(paramAny(n.Params, "down", "downmbps"), "100 Mbps")
		p.HysteriaProtocol = n.Params["protocol"]
		p.Obfs = n.Params["obfs"]
		if alpn := n.Params["alpn"]; alpn != "" {
			p.ALPN = strings.Split(alpn, ",")
		}
		if n.Params["sni"] == "" && n.Params["peer"] != "" {
			p.Servername = n.Params["peer"]
		}
	case "tuic":
		p.Type = "tuic"
		p.UUID = n.Params["uuid"]
		p.Password = n.Params["password"]
		if p.UUID == "" && p.Password == "" {
			return clashProxy{}, false
		}
		if p.UUID == "" {
			p.UUID = p.Password
		}
		if alpn := n.Params["alpn"]; alpn != "" {
			p.ALPN = strings.Split(alpn, ",")
		}
		if cc := n.Params["congestion_control"]; cc != "" {
			p.CongestionController = cc
		}
	case "anytls":
		p.Type = "anytls"
		p.Password = n.Params["password"]
		if p.Password == "" {
			return clashProxy{}, false
		}
	default:
		return clashProxy{}, false
	}

	// 传输层
	network := strings.ToLower(n.Params["type"])
	if network != "" && network != "tcp" {
		p.Network = network
	}

	// TLS / REALITY
	switch n.Params["security"] {
	case "reality":
		p.TLS = true
		p.RealityOpts = &clashReality{
			PublicKey: n.Params["pbk"],
			ShortID:   n.Params["sid"],
		}
	case "tls":
		p.TLS = true
	}
	if sni := n.Params["sni"]; sni != "" {
		p.Servername = sni
	}
	if fp := n.Params["fp"]; fp != "" {
		p.ClientFingerprint = fp
	}
	if v := n.Params["allow_insecure"]; v == "1" || v == "true" {
		p.SkipCertVerify = true
	}
	if v := n.Params["insecure"]; v == "1" || v == "true" {
		p.SkipCertVerify = true
	}
	if flow := n.Params["flow"]; flow != "" {
		p.Flow = flow
	}

	// 传输细节
	switch network {
	case "ws":
		opts := &clashWSOpts{Path: defaultStr(n.Params["path"], "/")}
		if h := n.Params["host"]; h != "" {
			opts.Headers = map[string]string{"Host": h}
		}
		p.WSOpts = opts
	case "h2":
		opts := &clashH2Opts{Path: defaultStr(n.Params["path"], "/")}
		if h := n.Params["host"]; h != "" {
			opts.Host = []string{h}
		}
		p.H2Opts = opts
	case "http":
		opts := &clashHTTPOpts{Path: []string{defaultStr(n.Params["path"], "/")}}
		if h := n.Params["host"]; h != "" {
			opts.Headers = map[string][]string{"Host": {h}}
		}
		p.HTTPOpts = opts
	case "grpc":
		if svc := firstNonEmpty(n.Params["grpc_service_name"], n.Params["serviceName"]); svc != "" {
			p.GRPCOpts = &clashGRPCOpts{GRPCServiceName: svc}
		}
	}

	return p, true
}

// resolveClashSSPlugin 解析并归一化 Shadowsocks 插件配置，确保生成的 Clash 配置符合内核严格校验规范：
// 1. plugin 归一为 "obfs" 或 "v2ray-plugin" 等内核标准名称；
// 2. 对 obfs 插件，严格保证 plugin-opts.mode 为非空的 "tls" 或 "http"，绝不输出空值或非法值导致 OpenClash 启动崩溃；
// 3. 对 v2ray-plugin 等插件，正确映射 mode、host、path、tls 等参数。
func resolveClashSSPlugin(n model.ProxyNode) (string, map[string]any) {
	rawPlugin := strings.TrimSpace(n.Params["plugin"])
	pluginName := strings.TrimSpace(n.Params["plugin_name"])

	if rawPlugin == "" && pluginName == "" {
		return "", nil
	}

	optsMap := make(map[string]string)

	// 1. 如果 rawPlugin 包含分号，解析分号参数（SIP003 形式）
	if rawPlugin != "" {
		parts := strings.Split(rawPlugin, ";")
		if pluginName == "" {
			pluginName = strings.TrimSpace(parts[0])
		}
		for _, part := range parts[1:] {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if eq := strings.Index(part, "="); eq >= 0 {
				k := strings.ToLower(strings.TrimSpace(part[:eq]))
				v := strings.TrimSpace(part[eq+1:])
				optsMap[k] = v
			} else {
				optsMap[strings.ToLower(part)] = "true"
			}
		}
	}

	// 2. 从 Params 中的显式字段覆盖补充
	if m := n.Params["plugin_mode"]; m != "" {
		optsMap["mode"] = m
	}
	if h := n.Params["plugin_host"]; h != "" {
		optsMap["host"] = h
	}
	if p := n.Params["plugin_path"]; p != "" {
		optsMap["path"] = p
	}
	if t := n.Params["plugin_tls"]; t != "" {
		optsMap["tls"] = t
	}
	if mux := n.Params["plugin_mux"]; mux != "" {
		optsMap["mux"] = mux
	}
	if skip := n.Params["plugin_skip_cert_verify"]; skip != "" {
		optsMap["skip-cert-verify"] = skip
	}

	canonicalName := strings.ToLower(pluginName)
	switch canonicalName {
	case "obfs", "obfs-local", "simple-obfs":
		// Clash 标准插件名为 "obfs"
		mode := optsMap["mode"]
		if mode == "" {
			mode = optsMap["obfs"]
		}
		mode = strings.ToLower(strings.TrimSpace(mode))
		// 关键防护：Clash 内核要求 mode 必须是 "tls" 或 "http"
		// 任何其他值或空值都会导致 OpenClash 致命错误：Parse config error: proxy ... obfs mode error:
		if mode != "tls" && mode != "http" {
			if n.Port == 80 {
				mode = "http"
			} else {
				mode = "tls"
			}
		}

		host := optsMap["host"]
		if host == "" {
			host = optsMap["obfs-host"]
		}
		if host == "" {
			host = n.Params["sni"]
		}

		opts := map[string]any{
			"mode": mode,
		}
		if host != "" {
			opts["host"] = host
		}
		return "obfs", opts

	case "v2ray-plugin":
		mode := optsMap["mode"]
		if mode == "" {
			mode = "websocket"
		}
		opts := map[string]any{
			"mode": mode,
		}
		host := optsMap["host"]
		if host == "" {
			host = n.Params["sni"]
		}
		if host == "" {
			host = n.Params["host"]
		}
		if host != "" {
			opts["host"] = host
		}
		path := optsMap["path"]
		if path == "" {
			path = n.Params["path"]
		}
		if path != "" {
			opts["path"] = path
		}
		if optsMap["tls"] == "true" || optsMap["tls"] == "1" || n.Params["security"] == "tls" {
			opts["tls"] = true
		}
		if optsMap["skip-cert-verify"] == "true" || optsMap["skip-cert-verify"] == "1" || n.Params["allow_insecure"] == "1" {
			opts["skip-cert-verify"] = true
		}
		if optsMap["mux"] == "true" || optsMap["mux"] == "1" {
			opts["mux"] = true
		}
		return "v2ray-plugin", opts

	case "shadow-tls":
		opts := make(map[string]any)
		if host := optsMap["host"]; host != "" {
			opts["host"] = host
		} else if sni := n.Params["sni"]; sni != "" {
			opts["host"] = sni
		}
		if pwd := optsMap["password"]; pwd != "" {
			opts["password"] = pwd
		}
		return "shadow-tls", opts

	case "restls":
		opts := make(map[string]any)
		for k, v := range optsMap {
			opts[k] = v
		}
		return "restls", opts

	default:
		if pluginName == "" {
			return "", nil
		}
		var opts map[string]any
		if len(optsMap) > 0 {
			opts = make(map[string]any, len(optsMap))
			for k, v := range optsMap {
				opts[k] = v
			}
		}
		return pluginName, opts
	}
}

func resolveSingboxSSPlugin(n model.ProxyNode) (string, string) {
	plugin, opts := resolveClashSSPlugin(n)
	if plugin == "" {
		return "", ""
	}
	if plugin == "obfs" {
		plugin = "obfs-local"
		mode, _ := opts["mode"].(string)
		if mode == "" {
			mode = "tls"
		}
		var optParts []string
		optParts = append(optParts, "obfs="+mode)
		if host, _ := opts["host"].(string); host != "" {
			optParts = append(optParts, "obfs-host="+host)
		}
		return plugin, strings.Join(optParts, ";")
	}
	if plugin == "v2ray-plugin" {
		var optParts []string
		if mode, _ := opts["mode"].(string); mode != "" {
			optParts = append(optParts, "mode="+mode)
		}
		if host, _ := opts["host"].(string); host != "" {
			optParts = append(optParts, "host="+host)
		}
		if path, _ := opts["path"].(string); path != "" {
			optParts = append(optParts, "path="+path)
		}
		if tls, _ := opts["tls"].(bool); tls {
			optParts = append(optParts, "tls")
		}
		if mux, _ := opts["mux"].(bool); mux {
			optParts = append(optParts, "mux")
		}
		return plugin, strings.Join(optParts, ";")
	}
	return plugin, ""
}

// ---- sing-box ----

type sbOutbound struct {
	Type              string       `json:"type"`
	Tag               string       `json:"tag"`
	Server            string       `json:"server,omitempty"`
	ServerPort        int          `json:"server_port,omitempty"`
	ServerPorts       []string     `json:"server_ports,omitempty"`
	HopInterval       string       `json:"hop_interval,omitempty"`
	Username          string       `json:"username,omitempty"`
	UUID              string       `json:"uuid,omitempty"`
	Password          string       `json:"password,omitempty"`
	AuthStr           string       `json:"auth_str,omitempty"`
	Method            string       `json:"method,omitempty"`
	Plugin            string       `json:"plugin,omitempty"`
	PluginOpts        string       `json:"plugin_opts,omitempty"`
	Flow              string       `json:"flow,omitempty"`
	CongestionControl string       `json:"congestion_control,omitempty"`
	TLS               *sbTLS       `json:"tls,omitempty"`
	Transport         *sbTransport `json:"transport,omitempty"`
	Outbounds         []string     `json:"outbounds,omitempty"`
	Detour            string       `json:"detour,omitempty"`
	URL               string       `json:"url,omitempty"`
	Interval          string       `json:"interval,omitempty"`
	// urltest 的容差（毫秒）：与 Clash 的 tolerance 同义
	Tolerance int `json:"tolerance,omitempty"`
	// 送中标记（仅内部筛选使用，不序列化）
	IsSongzhong bool `json:"-"`
	// 存活标记（仅内部筛选使用，不序列化）
	IsAlive bool `json:"-"`
	// 自建节点标记（仅内部筛选使用，不序列化）
	IsBuiltin bool `json:"-"`
	// 流量提示节点标记（仅内部筛选使用，不序列化）
	IsTrafficInfo bool `json:"-"`
	// 需前置代理标记（仅内部筛选使用，不序列化）
	RequiresFronting bool `json:"-"`
	// 来源订阅源 ID（仅内部筛选使用，不序列化）
	SourceID string `json:"-"`
}

type sbTLS struct {
	Enabled    bool       `json:"enabled"`
	ServerName string     `json:"server_name,omitempty"`
	Insecure   bool       `json:"insecure,omitempty"`
	ALPN       []string   `json:"alpn,omitempty"`
	UTLS       *sbUTLS    `json:"utls,omitempty"`
	Reality    *sbReality `json:"reality,omitempty"`
}

type sbUTLS struct {
	// Enabled 必须显式为 true：sing-box 的 utls 默认关闭，而 REALITY
	// 客户端强制要求 utls 开启——缺这个字段时新版 sing-box 直接拒绝
	// 加载（"uTLS is required by reality client"）。
	Enabled     bool   `json:"enabled"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

type sbReality struct {
	Enabled   bool   `json:"enabled"`
	PublicKey string `json:"public_key,omitempty"`
	ShortID   string `json:"short_id,omitempty"`
}

type sbTransport struct {
	Type        string            `json:"type,omitempty"`
	Path        string            `json:"path,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	ServiceName string            `json:"service_name,omitempty"`
}

type sbRoute struct {
	// RuleSet 规则集声明，供 rules 里的 rule_set 字段引用
	RuleSet []sbRuleSet `json:"rule_set,omitempty"`
	// Rules 分流规则；为空时整个字段省略（默认输出只有 final）
	Rules []sbRouteRule `json:"rules,omitempty"`
	Final string        `json:"final"`
}

type sbConfig struct {
	Outbounds []any   `json:"outbounds"`
	Route     sbRoute `json:"route"`
}

// nodeToSingboxOutbound 将 ProxyNode 映射为 sing-box outbound。
func nodeToSingboxOutbound(n model.ProxyNode) (sbOutbound, bool) {
	if n.Host == "" || n.Port <= 0 {
		return sbOutbound{}, false
	}
	tag := n.Name
	if tag == "" {
		tag = fmt.Sprintf("%s %s:%d", n.Protocol, n.Host, n.Port)
	}
	dt := NormalizeDialerProxy(n.DialerProxy)
	if dt == "" {
		dt = NormalizeDialerProxy(paramAny(n.Params, "dialer_proxy", "dialer-proxy", "detour"))
	}
	ob := sbOutbound{
		Tag:              tag,
		Server:           n.Host,
		ServerPort:       n.Port,
		Detour:           dt,
		IsSongzhong:      n.IsSongzhong,
		IsAlive:          n.IsAlive,
		IsBuiltin:        n.IsBuiltin || n.SourceID == "builtin_xray" || n.SourceName == "本系统自建节点",
		IsTrafficInfo:    n.IsTrafficInfo || isTrafficInfoNode(n.Name, n.Host),
		RequiresFronting: nodeRequiresFronting(n) || dt != "",
		SourceID:         sourceIDOf(n),
	}

	proto := CanonicalProtocol(n.Protocol)
	switch proto {
	case "vless":
		ob.Type = "vless"
		ob.UUID = n.Params["uuid"]
		if ob.UUID == "" {
			return sbOutbound{}, false
		}
		ob.Flow = n.Params["flow"]
	case "vmess":
		ob.Type = "vmess"
		ob.UUID = n.Params["uuid"]
		if ob.UUID == "" {
			return sbOutbound{}, false
		}
		// sing-box vmess 用 method 字段承载加密方式；auto 之外的显式值才写出
		if scy := n.Params["scy"]; scy != "" && scy != "auto" {
			ob.Method = scy
		}
	case "trojan":
		ob.Type = "trojan"
		ob.Password = n.Params["password"]
		if ob.Password == "" {
			return sbOutbound{}, false
		}
	case "ss":
		ob.Type = "shadowsocks"
		ob.Method = n.Params["method"]
		ob.Password = n.Params["password"]
		if ob.Method == "" || ob.Password == "" {
			return sbOutbound{}, false
		}
		if plugin, opts := resolveSingboxSSPlugin(n); plugin != "" {
			ob.Plugin = plugin
			ob.PluginOpts = opts
		}
	case "http":
		ob.Type = "http"
		ob.Username = n.Params["username"]
		ob.Password = n.Params["password"]
	case "socks":
		ob.Type = "socks"
		ob.Username = n.Params["username"]
		ob.Password = n.Params["password"]
	case "hysteria2":
		ob.Type = "hysteria2"
		ob.Password = n.Params["password"]
		if ob.Password == "" {
			return sbOutbound{}, false
		}
		if ports := formatSingboxServerPorts(paramAny(n.Params, "mport", "ports")); len(ports) > 0 {
			ob.ServerPorts = ports
			ob.ServerPort = 0
			ob.HopInterval = "30s"
		}
	case "hysteria":
		ob.Type = "hysteria"
		ob.AuthStr = n.Params["password"]
		if ob.AuthStr == "" {
			ob.AuthStr = n.Params["auth_str"]
		}
	case "tuic":
		ob.Type = "tuic"
		ob.UUID = n.Params["uuid"]
		ob.Password = n.Params["password"]
		if ob.UUID == "" {
			ob.UUID = n.Params["password"]
		}
		if cc := n.Params["congestion_control"]; cc != "" {
			ob.CongestionControl = cc
		}
	case "anytls":
		ob.Type = "anytls"
		ob.Password = n.Params["password"]
		if ob.Password == "" {
			return sbOutbound{}, false
		}
	default:
		return sbOutbound{}, false
	}

	// TLS / REALITY
	//
	// quic 系协议（hysteria2 / tuic / hysteria）与 anytls 跑在 TLS/QUIC 上
	security := n.Params["security"]
	quicBased := proto == "hysteria2" || proto == "tuic" || proto == "hysteria" || proto == "anytls"
	if security == "tls" || security == "reality" || quicBased {
		tls := &sbTLS{Enabled: true}
		if sni := n.Params["sni"]; sni != "" {
			tls.ServerName = sni
		} else if quicBased {
			// QUIC 系没有 sni 时用服务器地址兜底：TLS 握手里 server_name
			// 为空会让部分实现拒绝
			tls.ServerName = n.Host
		}
		if v := n.Params["allow_insecure"]; v == "1" || v == "true" {
			tls.Insecure = true
		}
		if alpn := n.Params["alpn"]; alpn != "" {
			tls.ALPN = strings.Split(alpn, ",")
		}
		if fp := n.Params["fp"]; fp != "" {
			tls.UTLS = &sbUTLS{Enabled: true, Fingerprint: fp}
		}
		if security == "reality" {
			tls.Reality = &sbReality{
				Enabled:   true,
				PublicKey: n.Params["pbk"],
				ShortID:   n.Params["sid"],
			}
			// REALITY 客户端强制要求 utls 开启（缺了 sing-box 直接拒绝
			// 加载："uTLS is required by reality client"）。节点没带 fp
			// 时补 chrome——机场订阅里最普遍的指纹，比留空让整份配置
			// 加载失败要好。
			fp := n.Params["fp"]
			if fp == "" {
				fp = "chrome"
			}
			tls.UTLS = &sbUTLS{Enabled: true, Fingerprint: fp}
		}
		ob.TLS = tls
	}

	// 传输层
	network := strings.ToLower(n.Params["type"])
	switch network {
	case "ws":
		transport := &sbTransport{Type: "ws", Path: defaultStr(n.Params["path"], "/")}
		if h := n.Params["host"]; h != "" {
			transport.Headers = map[string]string{"Host": h}
		}
		ob.Transport = transport
	case "h2", "http":
		transport := &sbTransport{Type: "http", Path: defaultStr(n.Params["path"], "/")}
		if h := n.Params["host"]; h != "" {
			transport.Headers = map[string]string{"Host": h}
		}
		ob.Transport = transport
	case "grpc":
		if svc := firstNonEmpty(n.Params["grpc_service_name"], n.Params["serviceName"]); svc != "" {
			ob.Transport = &sbTransport{Type: "grpc", ServiceName: svc}
		}
	}

	return ob, true
}

func formatSingboxServerPorts(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		part = strings.ReplaceAll(part, "-", ":")
		out = append(out, part)
	}
	return out
}
