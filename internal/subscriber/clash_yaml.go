package subscriber

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ============================================================
// Clash YAML 手写输出器
//
// 为什么不用 yaml.Marshal：yaml.v3 的 is_printable 只接受 ≤3 字节 UTF-8，
// 4 字节的 emoji（国旗、🚀）会被转义成 \U0001F1ED 形式，订阅文件可读性极差。
// Clash 输出的结构完全固定（标量 + 两层嵌套 map），手写输出更可控。
// ============================================================

type yamlWriter struct {
	sb strings.Builder
}

func (w *yamlWriter) line(indent int, text string) {
	w.sb.WriteString(strings.Repeat(" ", indent))
	w.sb.WriteString(text)
	w.sb.WriteString("\n")
}

// kv 输出 "key: value"，value 已是字面量文本。
func (w *yamlWriter) kv(indent int, key, value string) {
	w.line(indent, key+": "+value)
}

func (w *yamlWriter) kvString(indent int, key, value string) {
	w.kv(indent, key, yamlScalar(value))
}

func (w *yamlWriter) kvBool(indent int, key string, value bool) {
	w.kv(indent, key, strconv.FormatBool(value))
}

func (w *yamlWriter) kvInt(indent int, key string, value int) {
	w.kv(indent, key, strconv.Itoa(value))
}

func (w *yamlWriter) key(indent int, key string) {
	w.line(indent, key+":")
}

// writeClashYAML 输出完整的 Clash 订阅内容
// （基础网络与 DNS 配置 + proxies + proxy-groups + rule-providers + rules）。
//
// rules 由调用方传入而非在此构造：MATCH 目标必须与 proxy-groups 中的某个组
// 同名，Clash 遇到指向不存在策略组的规则会整份配置加载失败（症状是节点全空
// 且不报错）。让调用方同时把同一份 rules 交给 validateClashConfig 断言，
// 就不会出现「断言的」与「发射的」各自漂移。
//
// providers 为空时整段省略——空的 rule-providers: 映射在部分内核版本上会被
// 当成语法错误，而「没有规则集」本来就不需要这个键。
func writeClashYAML(proxies []clashProxy, groups []clashGroup, providers []RuleProviderSpec, rules []string) string {
	w := &yamlWriter{}

	// 基础网络与端口配置（对齐主流客户端与内核标准）
	w.kvInt(0, "port", 7890)
	w.kvInt(0, "socks-port", 7891)
	w.kvInt(0, "mixed-port", 7890)
	w.kvString(0, "mode", "rule")
	w.kvString(0, "log-level", "info")
	w.kvBool(0, "allow-lan", true)
	w.kvBool(0, "unified-delay", true)
	w.kvBool(0, "ipv6", false)

	// DNS 配置：OpenClash、Clash Verge 与各类内核的核心校验要求
	// 缺失 nameserver 会导致 OpenClash 提示「未配置nameserver」或内核拒绝启动。
	// 在 enhanced-mode: fake-ip 模式下，切忌配置国内直连不通的境外 fallback（如 1.1.1.1、dns.google），
	// 否则 fallback-filter 遇到非 CN IP（如 cloudflare.com）时会强制等待境外 fallback 响应，
	// 因 GFW 阻断 1.1.1.1:443 导致解析超时崩溃（报错 DNS query error）。
	// 在 Fake-IP 架构下，代理流量全部交由远端 VPS 节点解析，本地仅需高速稳定的国内 DNS，并配置 fake-ip-filter。
	w.key(0, "dns")
	w.kvBool(2, "enable", true)
	w.kvBool(2, "ipv6", false)
	w.kvString(2, "enhanced-mode", "fake-ip")
	w.kvString(2, "fake-ip-range", "198.18.0.1/16")
	w.key(2, "fake-ip-filter")
	w.line(4, "- \"*.lan\"")
	w.line(4, "- \"*.local\"")
	w.line(4, "- \"*.msftncsi.com\"")
	w.line(4, "- \"msftconnecttest.com\"")
	w.line(4, "- \"*.msftconnecttest.com\"")
	w.line(4, "- \"*.ipv6.microsoft.com\"")
	w.line(4, "- \"*.stun.*.*\"")
	w.line(4, "- \"*.stun.*.*.*\"")
	w.line(4, "- \"*.srv.nintendo.net\"")
	w.line(4, "- \"*.pool.ntp.org\"")
	w.line(4, "- \"time.*.com\"")
	w.line(4, "- \"time.*.apple.com\"")
	w.line(4, "- \"time1.cloud.tencent.com\"")
	w.line(4, "- \"*.ntp.org.cn\"")
	w.key(2, "default-nameserver")
	w.line(4, "- 223.5.5.5")
	w.line(4, "- 119.29.29.29")
	w.key(2, "nameserver")
	w.line(4, "- 223.5.5.5")
	w.line(4, "- 119.29.29.29")
	w.line(4, "- https://doh.pub/dns-query")
	w.line(4, "- https://dns.alidns.com/dns-query")

	w.key(0, "proxies")
	for _, p := range proxies {
		writeClashProxy(w, p)
	}

	if len(groups) > 0 {
		w.key(0, "proxy-groups")
		for _, g := range groups {
			w.line(2, "- name: "+yamlScalar(g.Name))
			groupType := g.Type
			if groupType == "relay" {
				groupType = "select"
			}
			w.kvString(4, "type", groupType)
			w.key(4, "proxies")
			for _, name := range g.Proxies {
				w.line(6, "- "+yamlScalar(name))
			}
			if groupType != "select" {
				if g.URL != "" {
					w.kvString(4, "url", g.URL)
				}
				if g.Interval > 0 {
					w.kvInt(4, "interval", g.Interval)
				}
				if g.Tolerance > 0 {
					w.kvInt(4, "tolerance", g.Tolerance)
				}
			}
		}
	}

	if len(providers) > 0 {
		w.key(0, "rule-providers")
		for _, p := range providers {
			// 规则集名是 YAML 映射的**键**，必须走标量转义：用户可能起个
			// 带冒号或引号的名字，裸写会破坏整份文件的结构
			w.line(2, yamlScalar(p.Name)+":")
			w.kvString(4, "type", p.Type)
			w.kvString(4, "behavior", p.Behavior)
			w.kvString(4, "format", p.Format)
			if p.URL != "" {
				w.kvString(4, "url", p.URL)
			}
			w.kvString(4, "path", p.Path)
			if p.Interval > 0 {
				w.kvInt(4, "interval", p.Interval)
			}
			w.kvBool(4, "lazy", p.Lazy)
		}
	}

	if len(rules) > 0 {
		w.key(0, "rules")
		for _, rule := range rules {
			w.line(2, "- "+yamlScalar(rule))
		}
	}

	return w.sb.String()
}

// writeClashProxy 输出单个 proxy 项（首字段带 "- " 前缀）。
func writeClashProxy(w *yamlWriter, p clashProxy) {
	w.line(2, "- name: "+yamlScalar(p.Name))
	w.kvString(4, "type", p.Type)
	w.kvString(4, "server", p.Server)
	w.kvInt(4, "port", p.Port)
	if p.Ports != "" {
		w.kvString(4, "ports", p.Ports)
	}
	if p.HopInterval > 0 {
		w.kvInt(4, "hop-interval", p.HopInterval)
	}
	if p.DialerProxy != "" {
		w.kvString(4, "dialer-proxy", p.DialerProxy)
	}
	if p.Username != "" {
		w.kvString(4, "username", p.Username)
	}
	if p.Password != "" {
		if p.Type == "hysteria" {
			// Mihomo Hysteria v1 使用 auth-str 字段而非 password
			w.kvString(4, "auth-str", p.Password)
		} else {
			w.kvString(4, "password", p.Password)
		}
	}
	if p.Type == "hysteria" {
		// Clash / Mihomo 严格校验：Hysteria v1 的 up / down 为必填字段，
		// 缺失会导致 "proxy X: '' has unset fields: down, up" 致命错误并拒绝加载。
		up := p.Up
		if up == "" {
			up = "100 Mbps"
		}
		down := p.Down
		if down == "" {
			down = "100 Mbps"
		}
		w.kvString(4, "up", up)
		w.kvString(4, "down", down)
		if p.HysteriaProtocol != "" {
			w.kvString(4, "protocol", p.HysteriaProtocol)
		}
		if p.Obfs != "" {
			w.kvString(4, "obfs", p.Obfs)
		}
	}
	if p.UUID != "" {
		w.kvString(4, "uuid", p.UUID)
	}
	if p.Type == "vmess" {
		// Clash / Mihomo 严格校验：VMess 节点的 alterId 字段必须显式声明（即使为 0），
		// 缺失会导致 "proxy X: '' has unset fields: alterId" 致命错误并拒绝加载。
		w.kvInt(4, "alterId", p.AlterId)
		cipher := p.Cipher
		if cipher == "" {
			cipher = "auto"
		}
		w.kvString(4, "cipher", cipher)
	} else {
		if p.AlterId > 0 {
			w.kvInt(4, "alterId", p.AlterId)
		}
		if p.Cipher != "" {
			w.kvString(4, "cipher", p.Cipher)
		}
	}
	if p.UDP {
		w.kvBool(4, "udp", true)
	}
	if p.TLS {
		w.kvBool(4, "tls", true)
	}
	if p.Servername != "" {
		// Hysteria2 / TUIC 在 Clash.Meta(Mihomo) 里的 TLS SNI 字段名是 sni，
		// 而 VLESS/VMess/Trojan 用的是 servername。写错字段会让内核按空 SNI
		// 握手：自签证书 + skip-cert-verify 时可能侥幸可用，一旦要求 SNI 匹配
		// 就整类节点全部失败，且客户端无任何报错提示。
		sniKey := "servername"
		switch p.Type {
		case "hysteria2", "hysteria", "tuic", "anytls":
			sniKey = "sni"
		}
		w.kvString(4, sniKey, p.Servername)
	}
	if p.Flow != "" {
		w.kvString(4, "flow", p.Flow)
	}
	if p.ClientFingerprint != "" {
		w.kvString(4, "client-fingerprint", p.ClientFingerprint)
	}
	if p.SkipCertVerify {
		w.kvBool(4, "skip-cert-verify", true)
	}
	if p.Network != "" {
		w.kvString(4, "network", p.Network)
	}

	if p.RealityOpts != nil {
		w.key(4, "reality-opts")
		w.kvString(6, "public-key", p.RealityOpts.PublicKey)
		w.kvString(6, "short-id", p.RealityOpts.ShortID)
	}
	if p.WSOpts != nil {
		w.key(4, "ws-opts")
		w.kvString(6, "path", p.WSOpts.Path)
		if len(p.WSOpts.Headers) > 0 {
			w.key(6, "headers")
			for _, k := range sortedKeys(p.WSOpts.Headers) {
				w.kvString(8, k, p.WSOpts.Headers[k])
			}
		}
	}
	if p.H2Opts != nil {
		w.key(4, "h2-opts")
		if p.H2Opts.Path != "" {
			w.kvString(6, "path", p.H2Opts.Path)
		}
		if len(p.H2Opts.Host) > 0 {
			writeStringList(w, 6, "host", p.H2Opts.Host)
		}
	}
	if p.HTTPOpts != nil {
		w.key(4, "http-opts")
		if len(p.HTTPOpts.Path) > 0 {
			writeStringList(w, 6, "path", p.HTTPOpts.Path)
		}
		if len(p.HTTPOpts.Headers) > 0 {
			w.key(6, "headers")
			for _, k := range sortedStringSliceMapKeys(p.HTTPOpts.Headers) {
				writeStringList(w, 8, k, p.HTTPOpts.Headers[k])
			}
		}
	}
	if p.GRPCOpts != nil && p.GRPCOpts.GRPCServiceName != "" {
		w.key(4, "grpc-opts")
		w.kvString(6, "grpc-service-name", p.GRPCOpts.GRPCServiceName)
	}
	if p.CongestionController != "" {
		w.kvString(4, "congestion-controller", p.CongestionController)
	}
	if len(p.ALPN) > 0 {
		writeStringList(w, 4, "alpn", p.ALPN)
	}
	if p.Plugin != "" {
		w.kvString(4, "plugin", p.Plugin)
		if len(p.PluginOpts) > 0 {
			w.key(4, "plugin-opts")
			for _, k := range sortedAnyKeys(p.PluginOpts) {
				v := p.PluginOpts[k]
				switch val := v.(type) {
				case bool:
					w.kvBool(6, k, val)
				case int:
					w.kvInt(6, k, val)
				case int64:
					w.kv(6, k, strconv.FormatInt(val, 10))
				case float64:
					w.kv(6, k, strconv.FormatFloat(val, 'f', -1, 64))
				default:
					w.kvString(6, k, fmt.Sprint(val))
				}
			}
		}
	}
}

func writeStringList(w *yamlWriter, indent int, key string, values []string) {
	if len(values) == 0 {
		return
	}
	w.key(indent, key)
	for _, v := range values {
		w.line(indent+2, "- "+yamlScalar(v))
	}
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedStringSliceMapKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedAnyKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// yamlScalar 按 YAML 规范输出标量：安全的裸字符串直接输出，其余双引号包裹。
func yamlScalar(s string) string {
	if s == "" {
		return `""`
	}
	if yamlPlainSafe(s) {
		return s
	}
	return yamlQuoted(s)
}

// yamlPlainSafe 判断能否作为裸标量输出。
func yamlPlainSafe(s string) bool {
	// 空串无首字符可判断，直接交给引号分支
	if s == "" {
		return false
	}
	// 换行、制表符、首尾空格必须引号化
	if strings.ContainsAny(s, "\n\r\t") {
		return false
	}
	if strings.TrimSpace(s) != s {
		return false
	}
	// C0 控制字符（0x00-0x1f）以及 0x7f (DEL) 必须引号化
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return false
		}
	}
	// 首字符为 YAML 指示符时需引号化
	switch s[0] {
	case '-', '?', ':', ',', '[', ']', '{', '}', '#', '&', '*', '!', '|', '>', '\'', '"', '%', '@', '`':
		return false
	}
	// 裸标量内不能出现 ": " 与 " #"
	if strings.Contains(s, ": ") || strings.Contains(s, " #") {
		return false
	}
	// 以冒号结尾同样是 YAML 语法错误（mapping values are not allowed），
	// 且属于**文件级**错误 —— 一个节点名出问题的后果是整份订阅所有节点全部丢失。
	if strings.HasSuffix(s, ":") {
		return false
	}
	// 会被 YAML 隐式解析为非字符串的标量必须加引号：机场节点名里
	// 纯数字、"true"、"null" 都不罕见，一旦类型被改写，Clash 按名字匹配
	// proxy-groups 就会失配，表现为「节点存在但组里选不到」。
	if yamlImplicitNonString.MatchString(s) {
		return false
	}
	return true
}

// yamlImplicitNonString 匹配会被 YAML 隐式解析为非字符串类型的标量
// （null / bool / int / float / inf / nan / 时间戳），覆盖 YAML 1.1 的常见写法。
var yamlImplicitNonString = regexp.MustCompile(`^(?:` +
	`~|null|Null|NULL|` +
	`true|True|TRUE|false|False|FALSE|yes|Yes|YES|no|No|NO|on|On|ON|off|Off|OFF|` +
	`[-+]?(?:0[bB][01_]+|0[oO]?[0-7_]+|0[xX][0-9a-fA-F_]+|[0-9][0-9_]*)|` +
	`[-+]?(?:[0-9][0-9_]*)?\.[0-9_]*(?:[eE][-+]?[0-9]+)?|` +
	`[-+]?[0-9][0-9_]*[eE][-+]?[0-9]+|` +
	`[-+]?\.(?:inf|Inf|INF|nan|NaN|NAN)|` +
	`\d{4}-\d{1,2}-\d{1,2}(?:[Tt ].*)?` +
	`)$`)

// yamlQuoted 双引号包裹并转义（emoji 等 4 字节 UTF-8 原样保留，C0 控制字符十六进制转义）。
func yamlQuoted(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\x%02x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
