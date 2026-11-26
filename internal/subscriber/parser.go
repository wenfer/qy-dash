// Package subscriber implements the subscription conversion pipeline:
// Fetch → Decode → Merge → Filter → Dedup → Rename → Sort → Limit → Render.
//
// 上游订阅解析：v2ray / Clash / sing-box → 统一中间表示
package subscriber

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"qy-dash/internal/model"
)

// ---- 格式常量 ----

const (
	FormatV2ray   = "v2ray"
	FormatClash   = "clash"
	FormatSingbox = "singbox"
	FormatPlain   = "plain" // 嗅探失败时的兜底：逐行 URI 解析
)

// ---- 格式嗅探 ----

// NormalizeDialerProxy 统一规范化前置代理名称。
// 许多外部机场或规则节点会自带 dialer-proxy: "前置-机场"（或 "前置_机场" 等），
// 系统将其统一映射为内置的 "前置节点" 策略组名称。
func NormalizeDialerProxy(dp string) string {
	trimmed := strings.Trim(strings.TrimSpace(dp), `"'`)
	if trimmed == "前置-机场" || trimmed == "前置_机场" || trimmed == "前置 机场" || strings.EqualFold(trimmed, "前置-机场") {
		return "前置节点"
	}
	return trimmed
}

// nodeRequiresFronting 判断节点是否在订阅源或规则中标记了需要前置代理（dialer-proxy / detour）。
func nodeRequiresFronting(n model.ProxyNode) bool {
	if n.RequiresFronting || strings.TrimSpace(n.DialerProxy) != "" {
		return true
	}
	if n.Params != nil {
		if dp := paramAny(n.Params, "dialer_proxy", "dialer-proxy", "detour"); strings.TrimSpace(dp) != "" {
			return true
		}
	}
	return false
}

// DetectFormat 按文档 §3.2 顺序嗅探输入格式：
//  1. 以 "proxies:" 开头        → Clash YAML
//  2. 以 "{" 开头且含 "outbounds" → sing-box JSON
//  1. 含 Clash YAML 的 proxies: 键 → Clash（不能要求以 proxies: 开头：
//     真实 Clash 配置通常以 mixed-port: / allow-lan: 等端口与模式键打头）
//  2. 以 "{" 开头且含 "outbounds" → sing-box JSON
//  3. Base64 解码成功且含 "://" → v2ray base64
//  4. 否则按纯文本逐行 URI 解析
func DetectFormat(content string) string {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return FormatPlain
	}
	if hasClashProxiesKey(trimmed) {
		return FormatClash
	}
	if strings.HasPrefix(trimmed, "{") && strings.Contains(trimmed, "outbounds") {
		return FormatSingbox
	}
	if _, ok := decodeBase64Tolerant(trimmed); ok && strings.Contains(trimmedDecoded(trimmed), "://") {
		return FormatV2ray
	}
	return FormatPlain
}

// hasClashProxiesKey 判断 YAML 中是否出现顶层的 proxies: 键。
//
// 必须逐行且去掉行首缩进后精确匹配，否则 `proxy-groups:` 之类会被误判，
// 也要避免在任意子串位置命中——纯文本 URI 与 base64 串都不含 ": "，
// 误判风险因此被限制在真正的 YAML 里。
func hasClashProxiesKey(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "proxies:" || strings.HasPrefix(trimmed, "proxies: ") {
			return true
		}
	}
	return false
}

// trimmedDecoded 返回 Base64 解码后的去空白内容（解码失败返回空串）。
func trimmedDecoded(s string) string {
	dec, _ := decodeBase64Tolerant(s)
	return dec
}

// ParseContent 自动嗅探格式并解析为统一中间表示。
func ParseContent(content string) ([]model.ProxyNode, error) {
	switch DetectFormat(content) {
	case FormatClash:
		return ParseClashYAML(content)
	case FormatSingbox:
		return ParseSingboxJSON(content)
	case FormatV2ray:
		return ParseV2rayBase64(content)
	default:
		return ParsePlainLines(content)
	}
}

// ---- Base64 容错解码 ----

// base64Encodings 覆盖标准/URL-safe 两种字符集 × 有/无 padding 两种形态。
// 第三方订阅这三种畸形（缺 padding、URL-safe、解码后首尾空白）都常见。
var base64Encodings = []*base64.Encoding{
	base64.StdEncoding,
	base64.URLEncoding,
	base64.RawStdEncoding,
	base64.RawURLEncoding,
}

// decodeBase64Tolerant 尝试容错 Base64 解码，返回解码后的去空白内容。
// 覆盖标准/URL-safe 两种字符集 × 有/无 padding 两种形态。
func decodeBase64Tolerant(s string) (string, bool) {
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	if compact == "" {
		return "", false
	}
	for _, enc := range base64Encodings {
		raw, err := enc.DecodeString(compact)
		if err != nil {
			continue
		}
		decoded := strings.TrimSpace(string(raw))
		if decoded != "" {
			return decoded, true
		}
	}
	return "", false
}

// ---- v2ray base64 ----

// ParseV2rayBase64 解析 Base64 编码的多行 URI 订阅（v2rayN/Shadowrocket 常见格式）。
func ParseV2rayBase64(content string) ([]model.ProxyNode, error) {
	decoded, ok := decodeBase64Tolerant(content)
	if !ok {
		return nil, fmt.Errorf("内容不是有效的 Base64 订阅")
	}
	return ParsePlainLines(decoded)
}

// ParsePlainLines 按行解析 URI 列表；未知协议（未纳入解析器）以 RawLink 透传，不丢节点。
// 已知协议解析失败说明是坏链接，直接丢弃，避免把垃圾透传给客户端。
func ParsePlainLines(content string) ([]model.ProxyNode, error) {
	var nodes []model.ProxyNode
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		node, err := ParseURI(line)
		if err != nil {
			if !isKnownScheme(line) && strings.Contains(line, "://") {
				nodes = append(nodes, rawNode(line))
			}
			continue
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

// knownSchemes 已支持解析的协议 scheme 集合。
var knownSchemes = map[string]struct{}{
	"vless": {}, "vmess": {}, "trojan": {}, "ss": {}, "shadowsocks": {},
	"socks": {}, "socks5": {}, "http": {}, "https": {},
	"hysteria2": {}, "hysteria": {}, "tuic": {}, "anytls": {},
	"wireguard": {},
}

func isKnownScheme(raw string) bool {
	idx := strings.Index(raw, "://")
	if idx <= 0 {
		return false
	}
	_, ok := knownSchemes[strings.ToLower(raw[:idx])]
	return ok
}

// ParseURI 解析单条节点 URI，返回统一中间表示。
func ParseURI(raw string) (model.ProxyNode, error) {
	idx := strings.Index(raw, "://")
	if idx <= 0 {
		return model.ProxyNode{}, fmt.Errorf("不是有效的节点 URI: %q", raw)
	}
	scheme := strings.ToLower(raw[:idx])
	rest := raw[idx+3:]

	var node model.ProxyNode
	var err error
	switch scheme {
	case "vless", "trojan", "hysteria2", "tuic", "anytls":
		node, err = parseUserinfoURI(scheme, rest, raw)
	case "ss", "shadowsocks":
		node, err = parseSSURI("ss", rest, raw)
	case "vmess":
		node, err = parseVmessURI(rest, raw)
	case "http", "https":
		node, err = parseHTTPURI(scheme, rest, raw)
	case "socks", "socks5":
		node, err = parseSocksURI(scheme, rest, raw)
	case "hysteria":
		node, err = parseHysteria1URI(scheme, rest, raw)
	default:
		return model.ProxyNode{}, fmt.Errorf("不支持的协议 %q", scheme)
	}
	if err != nil {
		return node, err
	}
	if node.DialerProxy != "" {
		node.DialerProxy = NormalizeDialerProxy(node.DialerProxy)
		node.RequiresFronting = true
		if node.Params != nil {
			node.Params["dialer_proxy"] = node.DialerProxy
			node.Params["dialer-proxy"] = node.DialerProxy
		}
	} else if node.Params != nil {
		if dp := paramAny(node.Params, "dialer_proxy", "dialer-proxy"); dp != "" {
			node.DialerProxy = NormalizeDialerProxy(dp)
			node.RequiresFronting = true
			node.Params["dialer_proxy"] = node.DialerProxy
			node.Params["dialer-proxy"] = node.DialerProxy
		}
	}
	return node, nil
}

// rawNode 为无法解析的 URI 构造透传节点。
func rawNode(raw string) model.ProxyNode {
	name := ""
	if i := strings.Index(raw, "#"); i >= 0 && i+1 < len(raw) {
		rawFrag := raw[i+1:]
		if unescaped, err := url.QueryUnescape(rawFrag); err == nil && strings.TrimSpace(unescaped) != "" {
			name = unescaped
		} else {
			name = rawFrag
		}
	}
	scheme := raw
	if idx := strings.Index(raw, "://"); idx > 0 {
		scheme = strings.ToLower(raw[:idx])
	}
	return model.ProxyNode{
		Protocol: scheme,
		Name:     name,
		RawLink:  raw,
	}
}

// splitFragment 拆分 URI 主体与 #name 片段。
func splitFragment(rest string) (main, name string) {
	if i := strings.Index(rest, "#"); i >= 0 {
		main = rest[:i]
		rawFrag := rest[i+1:]
		if unescaped, err := url.QueryUnescape(rawFrag); err == nil && strings.TrimSpace(unescaped) != "" {
			name = unescaped
		} else {
			name = rawFrag
		}
		return main, name
	}
	return rest, ""
}

// parseUserinfoURI 解析 vless/trojan/hysteria2/tuic/anytls 形态：
// scheme://userinfo@host:port?query#name
func parseUserinfoURI(scheme, rest, raw string) (model.ProxyNode, error) {
	main, name := splitFragment(rest)

	var queryStr string
	if i := strings.Index(main, "?"); i >= 0 {
		queryStr = main[i+1:]
		main = main[:i]
	}
	query, _ := url.ParseQuery(queryStr)

	at := strings.LastIndex(main, "@")
	if at < 0 {
		return model.ProxyNode{}, fmt.Errorf("URI 缺少 userinfo@host 结构: %q", raw)
	}
	userinfo := main[:at]
	hostPort := main[at+1:]

	host, port, err := splitHostPort(hostPort)
	if err != nil {
		return model.ProxyNode{}, fmt.Errorf("解析 host:port 失败 (%q): %w", raw, err)
	}

	node := model.ProxyNode{
		Protocol: scheme,
		Name:     name,
		Host:     host,
		Port:     port,
		Params:   map[string]string{},
		RawLink:  raw,
	}

	switch scheme {
	case "vless":
		node.Params["uuid"] = userinfo
	case "trojan":
		node.Params["password"] = userinfo
	case "hysteria2":
		node.Params["password"] = userinfo
		node.Params["uuid"] = userinfo
	case "tuic":
		node.Params["password"] = userinfo
		node.Params["uuid"] = userinfo
		if colon := strings.Index(userinfo, ":"); colon >= 0 {
			node.Params["uuid"] = userinfo[:colon]
			node.Params["password"] = userinfo[colon+1:]
		}
	case "anytls":
		node.Params["password"] = userinfo
	}
	for k, vs := range query {
		if len(vs) > 0 {
			node.Params[strings.ToLower(k)] = vs[0]
		}
	}
	if dp := paramAny(node.Params, "dialer_proxy", "dialer-proxy"); dp != "" {
		node.DialerProxy = NormalizeDialerProxy(dp)
		node.Params["dialer_proxy"] = node.DialerProxy
		node.Params["dialer-proxy"] = node.DialerProxy
	}
	return node, nil
}

// parseSSURI 解析 ss URI：
//   - SIP002:  ss://base64(method:password)@host:port?plugin=...#name
//   - legacy: ss://base64(method:password@host:port)#name
func parseSSURI(scheme, rest, raw string) (model.ProxyNode, error) {
	main, name := splitFragment(rest)
	var queryStr string
	if i := strings.Index(main, "?"); i >= 0 {
		queryStr = main[i+1:]
		main = main[:i]
	}

	var method, password, host string
	var port int

	if at := strings.LastIndex(main, "@"); at >= 0 {
		// SIP002
		userinfo := main[:at]
		hostPort := main[at+1:]
		if dec, ok := decodeBase64Tolerant(userinfo); ok && strings.Contains(dec, ":") {
			parts := strings.SplitN(dec, ":", 2)
			method, password = parts[0], parts[1]
		} else {
			// 少数服务端不编码 userinfo，直接 method:password
			parts := strings.SplitN(userinfo, ":", 2)
			if len(parts) != 2 {
				return model.ProxyNode{}, fmt.Errorf("解析 ss userinfo 失败: %q", raw)
			}
			method, password = parts[0], parts[1]
		}
		h, p, err := splitHostPort(hostPort)
		if err != nil {
			return model.ProxyNode{}, fmt.Errorf("解析 ss host:port 失败 (%q): %w", raw, err)
		}
		host, port = h, p
	} else {
		// legacy：整体 Base64
		dec, ok := decodeBase64Tolerant(main)
		if !ok {
			return model.ProxyNode{}, fmt.Errorf("解析 ss legacy 失败: %q", raw)
		}
		dec = strings.TrimSpace(dec)
		at := strings.LastIndex(dec, "@")
		if at < 0 {
			return model.ProxyNode{}, fmt.Errorf("ss legacy 缺少 @host:port: %q", raw)
		}
		userinfo := dec[:at]
		parts := strings.SplitN(userinfo, ":", 2)
		if len(parts) != 2 {
			return model.ProxyNode{}, fmt.Errorf("ss legacy userinfo 格式错误: %q", raw)
		}
		method, password = parts[0], parts[1]
		h, p, err := splitHostPort(dec[at+1:])
		if err != nil {
			return model.ProxyNode{}, fmt.Errorf("解析 ss legacy host:port 失败 (%q): %w", raw, err)
		}
		host, port = h, p
	}

	node := model.ProxyNode{
		Protocol: scheme,
		Name:     name,
		Host:     host,
		Port:     port,
		Params: map[string]string{
			"method":   method,
			"password": password,
		},
		RawLink: raw,
	}
	if queryStr != "" {
		if query, err := url.ParseQuery(queryStr); err == nil {
			for k, vs := range query {
				if len(vs) > 0 {
					node.Params[strings.ToLower(k)] = vs[0]
				}
			}
		}
	}
	if plugin, ok := node.Params["plugin"]; ok && plugin != "" {
		parseClashSSPlugin(map[string]any{"plugin": plugin}, &node)
	}
	return node, nil
}

// parseHTTPURI 解析 http/https URI：
//   - http://[user[:pass]@]host:port[?query][#name]
//   - https://[user[:pass]@]host:port[?query][#name]
func parseHTTPURI(scheme, rest, raw string) (model.ProxyNode, error) {
	main, name := splitFragment(rest)

	var queryStr string
	if i := strings.Index(main, "?"); i >= 0 {
		queryStr = main[i+1:]
		main = main[:i]
	}
	query, _ := url.ParseQuery(queryStr)

	// 去除可能携带的路径前缀（如 http://host:port/）
	if i := strings.Index(main, "/"); i >= 0 {
		main = main[:i]
	}

	var user, pass string
	var hostPort string
	if at := strings.LastIndex(main, "@"); at >= 0 {
		userinfo := main[:at]
		hostPort = main[at+1:]
		if colon := strings.Index(userinfo, ":"); colon >= 0 {
			user, _ = url.QueryUnescape(userinfo[:colon])
			pass, _ = url.QueryUnescape(userinfo[colon+1:])
		} else {
			user, _ = url.QueryUnescape(userinfo)
		}
	} else {
		hostPort = main
	}

	host, port, err := splitHostPort(hostPort)
	if err != nil {
		if !strings.Contains(hostPort, ":") && hostPort != "" {
			host = normalizeHost(hostPort)
			if scheme == "https" {
				port = 443
			} else {
				port = 80
			}
		} else {
			return model.ProxyNode{}, fmt.Errorf("解析 host:port 失败 (%q): %w", raw, err)
		}
	}

	node := model.ProxyNode{
		Protocol: "http",
		Name:     name,
		Host:     host,
		Port:     port,
		Params:   map[string]string{},
		RawLink:  raw,
	}

	if user != "" {
		node.Params["username"] = user
	}
	if pass != "" {
		node.Params["password"] = pass
	}
	if scheme == "https" {
		node.Params["security"] = "tls"
	}

	for k, vs := range query {
		if len(vs) > 0 {
			node.Params[strings.ToLower(k)] = vs[0]
		}
	}
	if dp := paramAny(node.Params, "dialer_proxy", "dialer-proxy"); dp != "" {
		node.DialerProxy = NormalizeDialerProxy(dp)
		node.Params["dialer_proxy"] = node.DialerProxy
		node.Params["dialer-proxy"] = node.DialerProxy
	}
	return node, nil
}

// parseSocksURI 解析 socks/socks5 URI：
//   - socks5://[user:pass@]host:port#name
//   - socks://[user:pass@]host:port#name
func parseSocksURI(scheme, rest, raw string) (model.ProxyNode, error) {
	main, name := splitFragment(rest)

	var queryStr string
	if i := strings.Index(main, "?"); i >= 0 {
		queryStr = main[i+1:]
		main = main[:i]
	}
	query, _ := url.ParseQuery(queryStr)

	if i := strings.Index(main, "/"); i >= 0 {
		main = main[:i]
	}

	var user, pass string
	var hostPort string
	if at := strings.LastIndex(main, "@"); at >= 0 {
		userinfo := main[:at]
		hostPort = main[at+1:]
		if colon := strings.Index(userinfo, ":"); colon >= 0 {
			user, _ = url.QueryUnescape(userinfo[:colon])
			pass, _ = url.QueryUnescape(userinfo[colon+1:])
		} else {
			user, _ = url.QueryUnescape(userinfo)
		}
	} else {
		hostPort = main
	}

	host, port, err := splitHostPort(hostPort)
	if err != nil {
		if !strings.Contains(hostPort, ":") && hostPort != "" {
			host = normalizeHost(hostPort)
			port = 1080
		} else {
			return model.ProxyNode{}, fmt.Errorf("解析 host:port 失败 (%q): %w", raw, err)
		}
	}

	node := model.ProxyNode{
		Protocol: "socks5",
		Name:     name,
		Host:     host,
		Port:     port,
		Params:   map[string]string{},
		RawLink:  raw,
	}

	if user != "" {
		node.Params["username"] = user
	}
	if pass != "" {
		node.Params["password"] = pass
	}

	for k, vs := range query {
		if len(vs) > 0 {
			node.Params[strings.ToLower(k)] = vs[0]
		}
	}
	if dp := paramAny(node.Params, "dialer_proxy", "dialer-proxy"); dp != "" {
		node.DialerProxy = NormalizeDialerProxy(dp)
		node.Params["dialer_proxy"] = node.DialerProxy
		node.Params["dialer-proxy"] = node.DialerProxy
	}
	return node, nil
}

// parseHysteria1URI 解析 hysteria://host:port?auth=...&protocol=udp#name
func parseHysteria1URI(scheme, rest, raw string) (model.ProxyNode, error) {
	main, name := splitFragment(rest)

	var queryStr string
	if i := strings.Index(main, "?"); i >= 0 {
		queryStr = main[i+1:]
		main = main[:i]
	}
	query, _ := url.ParseQuery(queryStr)

	if i := strings.Index(main, "/"); i >= 0 {
		main = main[:i]
	}

	var userinfo, hostPort string
	if at := strings.LastIndex(main, "@"); at >= 0 {
		userinfo = main[:at]
		hostPort = main[at+1:]
	} else {
		hostPort = main
	}

	host, port, err := splitHostPort(hostPort)
	if err != nil {
		return model.ProxyNode{}, fmt.Errorf("解析 host:port 失败 (%q): %w", raw, err)
	}

	node := model.ProxyNode{
		Protocol: "hysteria",
		Name:     name,
		Host:     host,
		Port:     port,
		Params:   map[string]string{},
		RawLink:  raw,
	}

	if userinfo != "" {
		node.Params["password"] = userinfo
	}
	for k, vs := range query {
		if len(vs) > 0 {
			node.Params[strings.ToLower(k)] = vs[0]
		}
	}
	if pw, ok := node.Params["auth"]; ok && node.Params["password"] == "" {
		node.Params["password"] = pw
	}
	if pw, ok := node.Params["auth_str"]; ok && node.Params["password"] == "" {
		node.Params["password"] = pw
	}
	return node, nil
}

// parseVmessURI 解析 vmess://base64(JSON) 格式。
func parseVmessURI(rest, raw string) (model.ProxyNode, error) {
	// 部分客户端会在 base64 负载后附加 #name 片段，先剥离再解码
	main, _ := splitFragment(rest)
	dec, ok := decodeBase64Tolerant(main)
	if !ok {
		return model.ProxyNode{}, fmt.Errorf("vmess Base64 解码失败: %q", raw)
	}

	var v struct {
		V    string `json:"v"`
		PS   string `json:"ps"`
		Add  string `json:"add"`
		Port any    `json:"port"` // 兼容字符串/数字两种形态
		ID   string `json:"id"`
		Aid  any    `json:"aid"`
		Scy  string `json:"scy"`
		Net  string `json:"net"`
		Type string `json:"type"`
		Host string `json:"host"`
		Path string `json:"path"`
		TLS  string `json:"tls"`
		SNI  string `json:"sni"`
		ALPN string `json:"alpn"`
		FP   string `json:"fp"`
	}
	if err := json.Unmarshal([]byte(dec), &v); err != nil {
		return model.ProxyNode{}, fmt.Errorf("vmess JSON 解析失败: %w", err)
	}
	if v.Add == "" || v.ID == "" {
		return model.ProxyNode{}, fmt.Errorf("vmess 缺少 add/id 字段: %q", raw)
	}

	port, err := anyToInt(v.Port)
	if err != nil {
		return model.ProxyNode{}, fmt.Errorf("vmess port 解析失败: %w", err)
	}

	node := model.ProxyNode{
		Protocol: "vmess",
		Name:     v.PS,
		Host:     normalizeHost(v.Add),
		Port:     port,
		Params: map[string]string{
			"uuid": v.ID,
			// scy 是 vmess 的加密方式（auto / aes-128-gcm / chacha20-poly1305），
			// 与表示 TLS 状态的 security 属于两个独立维度，不能共用同一个键，
			// 否则 tls 会覆盖 scy，渲染出 `cipher: tls` 这种非法配置
			"scy": defaultStr(v.Scy, "auto"),
		},
		RawLink: raw,
	}
	if net := firstNonEmpty(v.Net, v.Type); net != "" {
		node.Params["type"] = strings.ToLower(net)
	}
	if v.Host != "" {
		node.Params["host"] = v.Host
	}
	if v.Path != "" {
		node.Params["path"] = v.Path
	}
	if v.TLS != "" && v.TLS != "none" {
		// security 只表示 TLS 状态；vmess 的加密方式独立放在 scy，二者不可复用同一键
		node.Params["security"] = strings.ToLower(v.TLS)
	}
	if v.SNI != "" {
		node.Params["sni"] = v.SNI
	}
	if v.ALPN != "" {
		node.Params["alpn"] = v.ALPN
	}
	if v.FP != "" {
		node.Params["fp"] = v.FP
	}
	if aid, err := anyToInt(v.Aid); err == nil && aid > 0 {
		node.Params["alterId"] = strconv.Itoa(aid)
	}
	return node, nil
}

// ---- Clash YAML 解析 ----

// ParseClashYAML 解析 Clash 配置的 proxies 段（兼容 Clash.Meta）。
func ParseClashYAML(content string) ([]model.ProxyNode, error) {
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		return nil, fmt.Errorf("Clash YAML 解析失败: %w", err)
	}

	var nodes []model.ProxyNode
	for _, p := range doc.Proxies {
		node, err := clashProxyToNode(p)
		if err != nil {
			continue // 跳过无法识别的单条，不影响其他节点
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

// clashProxyToNode 将 Clash proxy 映射项转换为 ProxyNode。
func clashProxyToNode(p map[string]any) (model.ProxyNode, error) {
	name, _ := p["name"].(string)
	typ, _ := p["type"].(string)
	server, _ := p["server"].(string)
	port, err := anyToInt(p["port"])
	if typ == "" || server == "" || err != nil {
		return model.ProxyNode{}, fmt.Errorf("clash proxy 缺少必要字段")
	}

	proto := CanonicalProtocol(typ)
	node := model.ProxyNode{
		Protocol: proto,
		Name:     name,
		Host:     normalizeHost(server),
		Port:     port,
		Params:   map[string]string{},
	}
	setStr(p, "uuid", &node, "uuid")
	setStr(p, "password", &node, "password")
	setStr(p, "username", &node, "username")
	if node.Params["username"] == "" {
		setStr(p, "user", &node, "username")
	}
	if node.Params["password"] == "" {
		setStr(p, "auth-str", &node, "password")
		setStr(p, "auth_str", &node, "password")
		setStr(p, "token", &node, "password")
	}
	// Clash 的 cipher 字段在两种协议下语义不同：
	//   ss    → method（加密算法，aes-256-gcm 等）
	//   vmess → scy   （vmess 专用加密方式，auto / aes-128-gcm 等）
	switch node.Protocol {
	case "ss", "shadowsocks":
		setStr(p, "cipher", &node, "method")
	case "vmess":
		setStr(p, "cipher", &node, "scy")
	}
	setStr(p, "flow", &node, "flow")
	setStr(p, "servername", &node, "sni")
	if node.Params["sni"] == "" {
		setStr(p, "sni", &node, "sni")
	}
	setStr(p, "client-fingerprint", &node, "fp")
	setStr(p, "skip-cert-verify", &node, "allow_insecure")
	setStr(p, "congestion-controller", &node, "congestion_control")
	setStr(p, "up", &node, "up")
	setStr(p, "down", &node, "down")
	setStr(p, "obfs", &node, "obfs")
	setStr(p, "protocol", &node, "protocol")
	if alpn, ok := p["alpn"].([]any); ok && len(alpn) > 0 {
		var alpnList []string
		for _, a := range alpn {
			if s, ok := a.(string); ok && s != "" {
				alpnList = append(alpnList, s)
			}
		}
		if len(alpnList) > 0 {
			node.Params["alpn"] = strings.Join(alpnList, ",")
		}
	}

	if network, ok := p["network"].(string); ok && network != "" {
		node.Params["type"] = strings.ToLower(network)
	}
	if tls, ok := p["tls"].(bool); ok && tls {
		node.Params["security"] = "tls"
	}
	// REALITY
	if opts, ok := p["reality-opts"].(map[string]any); ok {
		node.Params["security"] = "reality"
		setStr(opts, "public-key", &node, "pbk")
		setStr(opts, "short-id", &node, "sid")
	}
	// ws-opts
	if opts, ok := p["ws-opts"].(map[string]any); ok {
		setStr(opts, "path", &node, "path")
		if headers, ok := opts["headers"].(map[string]any); ok {
			if h, ok := headers["Host"].(string); ok && h != "" {
				node.Params["host"] = h
			}
		}
	}
	// h2-opts
	if opts, ok := p["h2-opts"].(map[string]any); ok {
		if pathStr, ok := opts["path"].(string); ok && pathStr != "" {
			node.Params["path"] = pathStr
		} else if pathList, ok := opts["path"].([]any); ok && len(pathList) > 0 {
			if s, ok := pathList[0].(string); ok {
				node.Params["path"] = s
			}
		}
		if host, ok := opts["host"].([]any); ok && len(host) > 0 {
			if h, ok := host[0].(string); ok {
				node.Params["host"] = h
			}
		} else if hStr, ok := opts["host"].(string); ok && hStr != "" {
			node.Params["host"] = hStr
		}
	}
	// http-opts
	if opts, ok := p["http-opts"].(map[string]any); ok {
		if pathList, ok := opts["path"].([]any); ok && len(pathList) > 0 {
			if s, ok := pathList[0].(string); ok {
				node.Params["path"] = s
			}
		} else if pathStr, ok := opts["path"].(string); ok && pathStr != "" {
			node.Params["path"] = pathStr
		}
		if headers, ok := opts["headers"].(map[string]any); ok {
			if h, ok := headers["Host"].(string); ok && h != "" {
				node.Params["host"] = h
			} else if hList, ok := headers["Host"].([]any); ok && len(hList) > 0 {
				if h, ok := hList[0].(string); ok {
					node.Params["host"] = h
				}
			}
		}
	}
	// grpc-opts
	if opts, ok := p["grpc-opts"].(map[string]any); ok {
		setStr(opts, "grpc-service-name", &node, "grpc_service_name")
	}
	// ss plugin
	parseClashSSPlugin(p, &node)
	// dialer-proxy
	setStr(p, "dialer-proxy", &node, "dialer_proxy")
	if node.Params["dialer_proxy"] == "" {
		setStr(p, "dialer_proxy", &node, "dialer_proxy")
	}
	if node.Params["dialer_proxy"] != "" {
		node.DialerProxy = NormalizeDialerProxy(node.Params["dialer_proxy"])
		node.RequiresFronting = true
		node.Params["dialer_proxy"] = node.DialerProxy
		node.Params["dialer-proxy"] = node.DialerProxy
	}
	return node, nil
}

// parseClashSSPlugin 从 Clash proxy map 中提取并保留 Shadowsocks 插件及参数。
func parseClashSSPlugin(p map[string]any, node *model.ProxyNode) {
	rawPlugin, _ := p["plugin"].(string)
	rawPlugin = strings.TrimSpace(rawPlugin)
	if rawPlugin == "" {
		return
	}

	var pluginOpts map[string]any
	if opts, ok := p["plugin-opts"].(map[string]any); ok {
		pluginOpts = opts
	} else if opts, ok := p["plugin_opts"].(map[string]any); ok {
		pluginOpts = opts
	} else if opts, ok := p["plugin-opts"].(map[any]any); ok {
		pluginOpts = make(map[string]any, len(opts))
		for k, v := range opts {
			pluginOpts[fmt.Sprint(k)] = v
		}
	} else if opts, ok := p["plugin_opts"].(map[any]any); ok {
		pluginOpts = make(map[string]any, len(opts))
		for k, v := range opts {
			pluginOpts[fmt.Sprint(k)] = v
		}
	}

	parts := strings.Split(rawPlugin, ";")
	pluginName := strings.TrimSpace(parts[0])

	optsMap := make(map[string]string)
	// 1. 若 rawPlugin 包含内嵌 SIP003 参数（如 "obfs-local;obfs=tls;obfs-host=..."）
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

	// 2. 从 plugin-opts map 提取
	for k, v := range pluginOpts {
		kLower := strings.ToLower(strings.TrimSpace(k))
		optsMap[kLower] = fmt.Sprint(v)
	}

	node.Params["plugin_name"] = pluginName

	canonicalPluginName := strings.ToLower(pluginName)
	switch canonicalPluginName {
	case "obfs", "obfs-local", "simple-obfs":
		node.Params["plugin_name"] = "obfs"
		mode := optsMap["mode"]
		if mode == "" {
			mode = optsMap["obfs"]
		}
		mode = strings.ToLower(strings.TrimSpace(mode))
		if mode != "tls" && mode != "http" {
			if node.Port == 80 {
				mode = "http"
			} else {
				mode = "tls"
			}
		}
		node.Params["plugin_mode"] = mode

		host := optsMap["host"]
		if host == "" {
			host = optsMap["obfs-host"]
		}
		if host == "" {
			host = node.Params["sni"]
		}
		if host != "" {
			node.Params["plugin_host"] = host
		}

		// 存入符合 SIP003 规范的标准字符串，确保导出到 URI 或 sing-box 时无损
		sip003 := fmt.Sprintf("obfs-local;obfs=%s", mode)
		if host != "" {
			sip003 += ";obfs-host=" + host
		}
		node.Params["plugin"] = sip003

	case "v2ray-plugin":
		node.Params["plugin_name"] = "v2ray-plugin"
		mode := optsMap["mode"]
		if mode == "" {
			mode = "websocket"
		}
		node.Params["plugin_mode"] = mode
		host := optsMap["host"]
		if host == "" {
			host = node.Params["sni"]
		}
		if host == "" {
			host = node.Params["host"]
		}
		if host != "" {
			node.Params["plugin_host"] = host
		}
		path := optsMap["path"]
		if path == "" {
			path = node.Params["path"]
		}
		if path != "" {
			node.Params["plugin_path"] = path
		}
		if tlsVal := optsMap["tls"]; tlsVal == "true" || tlsVal == "1" || node.Params["security"] == "tls" {
			node.Params["plugin_tls"] = "true"
		}
		if muxVal := optsMap["mux"]; muxVal == "true" || muxVal == "1" {
			node.Params["plugin_mux"] = "true"
		}
		if skipCert := optsMap["skip-cert-verify"]; skipCert == "true" || skipCert == "1" || node.Params["allow_insecure"] == "1" {
			node.Params["plugin_skip_cert_verify"] = "true"
		}

		sip003 := "v2ray-plugin"
		if mode != "" {
			sip003 += ";mode=" + mode
		}
		if node.Params["plugin_tls"] == "true" {
			sip003 += ";tls"
		}
		if host != "" {
			sip003 += ";host=" + host
		}
		if path != "" {
			sip003 += ";path=" + path
		}
		if node.Params["plugin_mux"] == "true" {
			sip003 += ";mux"
		}
		node.Params["plugin"] = sip003

	default:
		node.Params["plugin"] = rawPlugin
	}
}

// ---- sing-box JSON 解析 ----

// ParseSingboxJSON 解析 sing-box 配置的 outbounds 段。
func ParseSingboxJSON(content string) ([]model.ProxyNode, error) {
	var doc struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		return nil, fmt.Errorf("sing-box JSON 解析失败: %w", err)
	}

	var nodes []model.ProxyNode
	for _, ob := range doc.Outbounds {
		node, err := singboxOutboundToNode(ob)
		if err != nil {
			continue
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

func singboxOutboundToNode(ob map[string]any) (model.ProxyNode, error) {
	typ, _ := ob["type"].(string)
	server, _ := ob["server"].(string)
	port, err := anyToInt(ob["server_port"])
	if typ == "" || server == "" || err != nil {
		return model.ProxyNode{}, fmt.Errorf("sing-box outbound 缺少必要字段")
	}

	proto := CanonicalProtocol(typ)
	node := model.ProxyNode{
		Protocol: proto,
		Host:     normalizeHost(server),
		Port:     port,
		Params:   map[string]string{},
	}
	if tag, ok := ob["tag"].(string); ok {
		node.Name = tag
	}

	// 用户/密码字段：优先平铺形态（sing-box 1.5+），回退 settings 嵌套（旧格式）
	if u, ok := ob["username"].(string); ok && u != "" {
		node.Params["username"] = u
	} else if u, ok := ob["user"].(string); ok && u != "" {
		node.Params["username"] = u
	}
	if uuid, ok := ob["uuid"].(string); ok && uuid != "" {
		node.Params["uuid"] = uuid
	}
	if flow, ok := ob["flow"].(string); ok && flow != "" {
		node.Params["flow"] = flow
	}
	if pw, ok := ob["password"].(string); ok && pw != "" {
		node.Params["password"] = pw
	} else if authStr, ok := ob["auth_str"].(string); ok && authStr != "" {
		node.Params["password"] = authStr
	}
	if method, ok := ob["method"].(string); ok && method != "" {
		// sing-box 的 method 字段同样因协议而异：shadowsocks 用 method，
		// vmess 用它表示加密方式，须落到 scy 而非 method
		if node.Protocol == "vmess" {
			node.Params["scy"] = method
		} else {
			node.Params["method"] = method
		}
	}
	if cc, ok := ob["congestion_control"].(string); ok && cc != "" {
		node.Params["congestion_control"] = cc
	}

	if settings, ok := ob["settings"].(map[string]any); ok {
		// vless/vmess: vnext[0].users[0]
		if vnext, ok := settings["vnext"].([]any); ok && len(vnext) > 0 {
			if v0, ok := vnext[0].(map[string]any); ok {
				if users, ok := v0["users"].([]any); ok && len(users) > 0 {
					if u, ok := users[0].(map[string]any); ok {
						if id, ok := u["id"].(string); ok && node.Params["uuid"] == "" {
							node.Params["uuid"] = id
						}
						if flow, ok := u["flow"].(string); ok && flow != "" && node.Params["flow"] == "" {
							node.Params["flow"] = flow
						}
					}
				}
			}
		}
		// trojan/ss/hysteria2/http 等平铺字段（平铺形态未提供时才用 settings 值）
		if u, ok := settings["username"].(string); ok && u != "" && node.Params["username"] == "" {
			node.Params["username"] = u
		} else if u, ok := settings["user"].(string); ok && u != "" && node.Params["username"] == "" {
			node.Params["username"] = u
		}
		if pw, ok := settings["password"].(string); ok && pw != "" && node.Params["password"] == "" {
			node.Params["password"] = pw
		}
		if method, ok := settings["method"].(string); ok && method != "" && node.Params["method"] == "" {
			node.Params["method"] = method
		}
		if uuid, ok := settings["uuid"].(string); ok && uuid != "" && node.Params["uuid"] == "" {
			node.Params["uuid"] = uuid
		}
	}

	// tls
	if tls, ok := ob["tls"].(map[string]any); ok {
		if enabled, _ := tls["enabled"].(bool); enabled {
			node.Params["security"] = "tls"
		}
		if sni, ok := tls["server_name"].(string); ok && sni != "" {
			node.Params["sni"] = sni
		}
		if reality, ok := tls["reality"].(map[string]any); ok {
			node.Params["security"] = "reality"
			if pbk, ok := reality["public_key"].(string); ok && pbk != "" {
				node.Params["pbk"] = pbk
			}
			if sid, ok := reality["short_id"].(string); ok && sid != "" {
				node.Params["sid"] = sid
			}
		}
		if utls, ok := tls["utls"].(map[string]any); ok {
			if fp, ok := utls["fingerprint"].(string); ok && fp != "" {
				node.Params["fp"] = fp
			}
		}
		if insecure, ok := tls["insecure"].(bool); ok && insecure {
			node.Params["allow_insecure"] = "1"
		}
		if alpn, ok := tls["alpn"].([]any); ok && len(alpn) > 0 {
			var protos []string
			for _, a := range alpn {
				if s, ok := a.(string); ok {
					protos = append(protos, s)
				}
			}
			if len(protos) > 0 {
				node.Params["alpn"] = strings.Join(protos, ",")
			}
		}
	}

	// transport
	if transport, ok := ob["transport"].(map[string]any); ok {
		if t, ok := transport["type"].(string); ok && t != "" {
			node.Params["type"] = strings.ToLower(t)
		}
		if path, ok := transport["path"].(string); ok && path != "" {
			node.Params["path"] = path
		}
		if headers, ok := transport["headers"].(map[string]any); ok {
			if h, ok := headers["Host"].(string); ok && h != "" {
				node.Params["host"] = h
			}
		}
		if svc, ok := transport["service_name"].(string); ok && svc != "" {
			node.Params["grpc_service_name"] = svc
		}
	}

	// detour (sing-box) / dialer-proxy
	var rawDP string
	if dt, ok := ob["detour"].(string); ok && dt != "" {
		rawDP = dt
	} else if dp, ok := ob["dialer-proxy"].(string); ok && dp != "" {
		rawDP = dp
	} else if dp, ok := ob["dialer_proxy"].(string); ok && dp != "" {
		rawDP = dp
	}
	if rawDP != "" {
		node.DialerProxy = NormalizeDialerProxy(rawDP)
		node.RequiresFronting = true
		node.Params["dialer_proxy"] = node.DialerProxy
		node.Params["dialer-proxy"] = node.DialerProxy
	}

	// ss plugin (sing-box)
	if plugin, ok := ob["plugin"].(string); ok && plugin != "" {
		raw := plugin
		if opts, ok := ob["plugin_opts"].(string); ok && opts != "" {
			raw = plugin + ";" + opts
		}
		parseClashSSPlugin(map[string]any{"plugin": raw}, &node)
	}

	return node, nil
}

// ---- 通用辅助 ----

// splitHostPort 拆分 host:port，兼容 IPv6 方括号与省略端口两种形态。
func splitHostPort(hostPort string) (host string, port int, err error) {
	hostPort = strings.TrimSpace(hostPort)
	if slash := strings.Index(hostPort, "/"); slash >= 0 {
		hostPort = hostPort[:slash]
	}
	if host, portStr, splitErr := net.SplitHostPort(hostPort); splitErr == nil {
		p, convErr := strconv.Atoi(portStr)
		if convErr != nil {
			return "", 0, fmt.Errorf("端口不是数字: %q", portStr)
		}
		return normalizeHost(host), p, nil
	}
	// 无端口（部分 hysteria2/tuic 链接省略）——仅在整体是合法 IPv6 时接受
	if ip := net.ParseIP(hostPort); ip != nil {
		return normalizeHost(hostPort), 443, nil
	}
	return "", 0, fmt.Errorf("无法拆分 host:port: %q", hostPort)
}

// normalizeHost 去除 IPv6 方括号，内部统一存储无括号形态；渲染时再按需包裹。
func normalizeHost(host string) string {
	host = strings.TrimSpace(host)
	if len(host) >= 2 && strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		return host[1 : len(host)-1]
	}
	return host
}

// bracketHost IPv6 主机加方括号归一化（对齐 xray/share_link.go 的处理方式）。
func bracketHost(host string) string {
	if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		if !strings.HasPrefix(host, "[") && !strings.HasSuffix(host, "]") {
			return "[" + host + "]"
		}
	}
	return host
}

// hostPortStr 渲染 host:port，IPv6 自动加方括号。
func hostPortStr(host string, port int) string {
	return fmt.Sprintf("%s:%d", bracketHost(host), port)
}

func setStr(m map[string]any, key string, node *model.ProxyNode, paramKey string) {
	if v, ok := m[key]; ok {
		switch val := v.(type) {
		case string:
			if val != "" {
				node.Params[paramKey] = val
			}
		case bool:
			if val {
				node.Params[paramKey] = "1"
			}
		case int:
			node.Params[paramKey] = strconv.Itoa(val)
		}
	}
}

func anyToInt(v any) (int, error) {
	switch val := v.(type) {
	case int:
		return val, nil
	case int64:
		return int(val), nil
	case float64:
		return int(val), nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(val))
		if err != nil {
			return 0, fmt.Errorf("不是数字: %q", val)
		}
		return n, nil
	default:
		return 0, fmt.Errorf("无法转换为数字: %v", v)
	}
}

func defaultStr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
