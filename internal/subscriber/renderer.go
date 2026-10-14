package subscriber

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"qy-xray/internal/model"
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
}

// Render 按目标格式渲染节点列表。
func Render(nodes []model.ProxyNode, format model.SubOutputFormat) (*RenderedOutput, error) {
	switch format {
	case model.OutputFormatV2ray:
		return renderV2ray(nodes)
	case model.OutputFormatClash:
		return renderClash(nodes, false)
	case model.OutputFormatClashMeta:
		return renderClash(nodes, true)
	case model.OutputFormatSingbox:
		return renderSingbox(nodes)
	default:
		return nil, fmt.Errorf("不支持的输出格式 %q", format)
	}
}

// FormatContentType 返回格式对应的 MIME 类型。
func FormatContentType(format model.SubOutputFormat) string {
	switch format {
	case model.OutputFormatClash, model.OutputFormatClashMeta:
		return "application/yaml"
	case model.OutputFormatSingbox:
		return "application/json"
	default:
		return "text/plain; charset=utf-8"
	}
}

// FormatExtension 返回格式对应的文件扩展名（Content-Disposition 用）。
func FormatExtension(format model.SubOutputFormat) string {
	switch format {
	case model.OutputFormatClash, model.OutputFormatClashMeta:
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
	switch n.Protocol {
	case "vless", "trojan", "hysteria2", "tuic":
		secret := n.Params["uuid"]
		if n.Protocol != "vless" {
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
		if n.Protocol == "hysteria2" || n.Protocol == "tuic" {
			if v := paramAny(n.Params, "insecure", "allowinsecure", "allow_insecure"); v != "" {
				q.Set("insecure", v)
				q.Del("allowInsecure")
			}
		}
		enc := q.Encode()
		uri := fmt.Sprintf("%s://%s@%s", n.Protocol, secret, hostPortStr(n.Host, n.Port))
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
		if plugin, ok := n.Params["plugin"]; ok && plugin != "" {
			uri += "?plugin=" + url.QueryEscape(plugin)
		}
		if name != "" {
			uri += "#" + name
		}
		return uri, true

	case "vmess":
		return buildVmessURI(n, name)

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
	Name              string
	Type              string
	Server            string
	Port              int
	Password          string
	UUID              string
	AlterId           int
	Cipher            string
	UDP               bool
	TLS               bool
	Servername        string
	Flow              string
	ClientFingerprint string
	SkipCertVerify    bool
	Network           string
	RealityOpts       *clashReality
	WSOpts            *clashWSOpts
	H2Opts            *clashH2Opts
	GRPCOpts          *clashGRPCOpts
	Plugin            string
	PluginOpts        map[string]any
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
	Path []string
	Host []string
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
	"hysteria2": {}, "tuic": {}, "anytls": {},
}

// Clash 内置策略组的名称。
//
// 组名与 rules 的 MATCH 目标必须一致：Clash 遇到引用了不存在策略组的规则会
// 拒绝加载整份配置，症状是「订阅导入后节点全空」而非报错。
// 因此这里定义为常量，rules 直接引用 clashGroupMain 而非重复字面量。
const (
	clashGroupMain   = "🚀 节点选择"
	clashGroupAuto   = "♻️ 自动选择"
	clashSpeedTestURL = "http://www.gstatic.com/generate_204"
)

// renderClash 渲染 Clash 配置。
// meta=false（标准 Clash）时 REALITY 节点与 Meta 独有协议节点会被跳过并计数，
// 而非静默丢弃——UI 需显式提示跳过数量。
func renderClash(nodes []model.ProxyNode, meta bool) (*RenderedOutput, error) {
	var proxies []clashProxy
	var names []string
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
		names = append(names, p.Name)
	}

	if len(proxies) == 0 {
		return &RenderedOutput{
			Content:     "",
			ContentType: FormatContentType(model.OutputFormatClash),
			Skipped:     skipped,
		}, nil
	}

	groups := []clashGroup{
		{
			Name:    clashGroupMain,
			Type:    "select",
			Proxies: append([]string{clashGroupAuto}, names...),
		},
		{
			Name:      clashGroupAuto,
			Type:      "url-test",
			Proxies:   names,
			URL:       clashSpeedTestURL,
			Interval:  300,
			Tolerance: 50,
		},
	}

	format := model.OutputFormatClash
	if meta {
		format = model.OutputFormatClashMeta
	}
	return &RenderedOutput{
		Content:     writeClashYAML(proxies, groups),
		ContentType: FormatContentType(format),
		NodeCount:   len(proxies),
		Skipped:     skipped,
	}, nil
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
	p := clashProxy{
		Name:   name,
		Server: n.Host,
		Port:   n.Port,
		UDP:    true,
	}

	switch strings.ToLower(n.Protocol) {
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
		if plugin, ok := n.Params["plugin"]; ok && plugin != "" {
			p.Plugin = plugin
			// plugin 形如 "obfs-local;obfs=tls"，拆出 plugin-opts
			parts := strings.SplitN(plugin, ";", 2)
			if len(parts) == 2 {
				opts := map[string]any{"mode": parts[1]}
				for _, kv := range strings.Split(parts[1], ";") {
					if eq := strings.Index(kv, "="); eq > 0 {
						opts[kv[:eq]] = kv[eq+1:]
					}
				}
				if mode, ok := opts["obfs"]; ok {
					delete(opts, "obfs")
					opts["mode"] = mode
				}
				p.PluginOpts = opts
			}
		}
	case "hysteria2":
		p.Type = "hysteria2"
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
	case "h2", "http":
		opts := &clashH2Opts{Path: []string{defaultStr(n.Params["path"], "/")}}
		if h := n.Params["host"]; h != "" {
			opts.Host = []string{h}
		}
		p.H2Opts = opts
	case "grpc":
		if svc := firstNonEmpty(n.Params["grpc_service_name"], n.Params["serviceName"]); svc != "" {
			p.GRPCOpts = &clashGRPCOpts{GRPCServiceName: svc}
		}
	}

	return p, true
}

// ---- sing-box ----

type sbOutbound struct {
	Type       string       `json:"type"`
	Tag        string       `json:"tag"`
	Server     string       `json:"server,omitempty"`
	ServerPort int          `json:"server_port,omitempty"`
	UUID       string       `json:"uuid,omitempty"`
	Password   string       `json:"password,omitempty"`
	Method     string       `json:"method,omitempty"`
	Flow       string       `json:"flow,omitempty"`
	TLS        *sbTLS       `json:"tls,omitempty"`
	Transport  *sbTransport `json:"transport,omitempty"`
	Outbounds  []string     `json:"outbounds,omitempty"`
	URL        string       `json:"url,omitempty"`
	Interval   string       `json:"interval,omitempty"`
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
	Final string `json:"final"`
}

type sbConfig struct {
	Outbounds []any   `json:"outbounds"`
	Route     sbRoute `json:"route"`
}

// renderSingbox 渲染 sing-box 订阅（outbounds + route 结构）。
func renderSingbox(nodes []model.ProxyNode) (*RenderedOutput, error) {
	var outbounds []any
	var tags []string
	skipped := 0

	for _, n := range nodes {
		ob, ok := nodeToSingboxOutbound(n)
		if !ok {
			skipped++
			continue
		}
		outbounds = append(outbounds, ob)
		tags = append(tags, ob.Tag)
	}

	if len(outbounds) == 0 {
		return &RenderedOutput{
			Content:     "",
			ContentType: FormatContentType(model.OutputFormatSingbox),
			Skipped:     skipped,
		}, nil
	}

	// 附加 selector + urltest 组，route final 指向 selector
	grouped := append([]any{}, outbounds...)
	grouped = append(grouped,
		sbOutbound{Type: "selector", Tag: "proxy", Outbounds: append([]string{"auto"}, tags...)},
		sbOutbound{Type: "urltest", Tag: "auto", Outbounds: tags,
			URL: "http://www.gstatic.com/generate_204", Interval: "5m"},
	)

	cfg := sbConfig{
		Outbounds: grouped,
		Route:     sbRoute{Final: "proxy"},
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("序列化 sing-box 配置失败: %w", err)
	}
	return &RenderedOutput{
		Content:     string(raw),
		ContentType: FormatContentType(model.OutputFormatSingbox),
		NodeCount:   len(outbounds),
		Skipped:     skipped,
	}, nil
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
	ob := sbOutbound{
		Tag:        tag,
		Server:     n.Host,
		ServerPort: n.Port,
	}

	switch strings.ToLower(n.Protocol) {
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
	case "hysteria2":
		ob.Type = "hysteria2"
		ob.Password = n.Params["password"]
		if ob.Password == "" {
			return sbOutbound{}, false
		}
	case "tuic":
		ob.Type = "tuic"
		ob.UUID = n.Params["uuid"]
		ob.Password = n.Params["password"]
		if ob.UUID == "" {
			return sbOutbound{}, false
		}
	default:
		return sbOutbound{}, false
	}

	// TLS / REALITY
	security := n.Params["security"]
	if security == "tls" || security == "reality" {
		tls := &sbTLS{Enabled: true}
		if sni := n.Params["sni"]; sni != "" {
			tls.ServerName = sni
		}
		if v := n.Params["allow_insecure"]; v == "1" || v == "true" {
			tls.Insecure = true
		}
		if alpn := n.Params["alpn"]; alpn != "" {
			tls.ALPN = strings.Split(alpn, ",")
		}
		if fp := n.Params["fp"]; fp != "" {
			tls.UTLS = &sbUTLS{Fingerprint: fp}
		}
		if security == "reality" {
			tls.Reality = &sbReality{
				Enabled:   true,
				PublicKey: n.Params["pbk"],
				ShortID:   n.Params["sid"],
			}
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
