package singbox

import (
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"

	"qy-dash/internal/model"
)

const DefaultVersion = "1.12.0"

type SingBoxUser struct {
	Name     string `json:"name"`
	UUID     string `json:"uuid,omitempty"`
	Password string `json:"password,omitempty"`
	Flow     string `json:"flow,omitempty"`
}

type RealityInboundOptions struct {
	Port       int
	UUID       string
	Flow       string
	ServerName string
	PrivateKey string
	ShortID    string
	ExtraUsers []SingBoxUser
}

type Hysteria2InboundOptions struct {
	Port            int
	Password        string
	ServerName      string
	CertificatePath string
	KeyPath         string
	ExtraUsers      []SingBoxUser
}

type AnyTLSInboundOptions struct {
	Port            int
	Password        string
	ServerName      string
	CertificatePath string
	KeyPath         string
	ExtraUsers      []SingBoxUser
}

type ConfigOptions struct {
	// Reality / Hysteria / AnyTLS 保留单数入口，供首次部署等场景使用。
	Reality  *RealityInboundOptions
	Hysteria *Hysteria2InboundOptions
	AnyTLS   *AnyTLSInboundOptions

	// Realities / Hysterias / AnyTLSSlice 用于同一台主机托管多个同协议节点。
	Realities   []RealityInboundOptions
	Hysterias   []Hysteria2InboundOptions
	AnyTLSSlice []AnyTLSInboundOptions

	// WARP 节点级分流出站配置（可选）。
	WARP *model.ServerWARPConfig

	// BlockCN 控制是否阻断出站回国流量 (CN IP / CN 域名) 及私有内网 IP，默认启用。
	// nil 时默认取 true。
	BlockCN *bool
}

func GenerateConfig(opts ConfigOptions) (string, error) {
	inbounds := make([]any, 0, 2)

	realities := append([]RealityInboundOptions(nil), opts.Realities...)
	if opts.Reality != nil {
		realities = append([]RealityInboundOptions{*opts.Reality}, realities...)
	}
	realityTags := inboundTags(len(realities), "vless-reality-in")
	hysterias := append([]Hysteria2InboundOptions(nil), opts.Hysterias...)
	if opts.Hysteria != nil {
		hysterias = append([]Hysteria2InboundOptions{*opts.Hysteria}, hysterias...)
	}
	hyTags := inboundTags(len(hysterias), "hysteria2-in")
	anytlsList := append([]AnyTLSInboundOptions(nil), opts.AnyTLSSlice...)
	if opts.AnyTLS != nil {
		anytlsList = append([]AnyTLSInboundOptions{*opts.AnyTLS}, anytlsList...)
	}
	anytlsTags := inboundTags(len(anytlsList), "anytls-in")

	for idx, r := range realities {
		if r.Port < 1 || r.Port > 65535 || r.UUID == "" || r.PrivateKey == "" || r.ShortID == "" {
			return "", fmt.Errorf("VLESS Reality 配置参数不完整 (端口 %d)", r.Port)
		}
		if !validServerName(r.ServerName) {
			return "", fmt.Errorf("Reality SNI 不是有效的域名或 IP: %q", r.ServerName)
		}
		flow := r.Flow
		if flow == "" {
			flow = "xtls-rprx-vision"
		}
		realityUsers := []any{map[string]any{
			"name": "admin",
			"uuid": r.UUID,
			"flow": flow,
		}}
		for _, u := range r.ExtraUsers {
			if u.UUID != "" {
				uFlow := u.Flow
				if uFlow == "" {
					uFlow = flow
				}
				name := u.Name
				if name == "" {
					name = u.UUID
				}
				realityUsers = append(realityUsers, map[string]any{
					"name": name,
					"uuid": u.UUID,
					"flow": uFlow,
				})
			}
		}
		inbounds = append(inbounds, map[string]any{
			"type":        "vless",
			"tag":         realityTags[idx],
			"listen":      "::",
			"listen_port": r.Port,
			"users":       realityUsers,
			"tls": map[string]any{
				"enabled":     true,
				"server_name": r.ServerName,
				"reality": map[string]any{
					"enabled": true,
					"handshake": map[string]any{
						"server":      r.ServerName,
						"server_port": 443,
					},
					"private_key": r.PrivateKey,
					"short_id":    []string{r.ShortID},
				},
			},
		})
	}

	for idx, h := range hysterias {
		if h.Port < 1 || h.Port > 65535 || h.Password == "" {
			return "", fmt.Errorf("Hysteria2 配置参数不完整 (端口 %d)", h.Port)
		}
		if !validServerName(h.ServerName) {
			return "", fmt.Errorf("Hysteria2 TLS 名称不是有效的域名或 IP: %q", h.ServerName)
		}
		if h.CertificatePath == "" || h.KeyPath == "" {
			return "", fmt.Errorf("Hysteria2 证书路径不能为空")
		}
		hyUsers := []any{map[string]any{
			"name":     "admin",
			"password": h.Password,
		}}
		for _, u := range h.ExtraUsers {
			if u.Password != "" {
				name := u.Name
				if name == "" {
					name = "sub-hy2"
				}
				hyUsers = append(hyUsers, map[string]any{
					"name":     name,
					"password": u.Password,
				})
			}
		}
		inbounds = append(inbounds, map[string]any{
			"type":        "hysteria2",
			"tag":         hyTags[idx],
			"listen":      "::",
			"listen_port": h.Port,
			"users":       hyUsers,
			"masquerade":  "https://www.apple.com",
			"tls": map[string]any{
				"enabled":          true,
				"server_name":      h.ServerName,
				"alpn":             []string{"h3"},
				"certificate_path": h.CertificatePath,
				"key_path":         h.KeyPath,
			},
		})
	}

	for idx, a := range anytlsList {
		if a.Port < 1 || a.Port > 65535 || a.Password == "" {
			return "", fmt.Errorf("AnyTLS 配置参数不完整 (端口 %d)", a.Port)
		}
		if !validServerName(a.ServerName) {
			return "", fmt.Errorf("AnyTLS TLS 名称不是有效的域名或 IP: %q", a.ServerName)
		}
		if a.CertificatePath == "" || a.KeyPath == "" {
			return "", fmt.Errorf("AnyTLS 证书路径不能为空")
		}
		anytlsUsers := []any{map[string]any{
			"name":     "admin",
			"password": a.Password,
		}}
		for _, u := range a.ExtraUsers {
			if u.Password != "" {
				name := u.Name
				if name == "" {
					name = "sub-anytls"
				}
				anytlsUsers = append(anytlsUsers, map[string]any{
					"name":     name,
					"password": u.Password,
				})
			}
		}
		inbounds = append(inbounds, map[string]any{
			"type":        "anytls",
			"tag":         anytlsTags[idx],
			"listen":      "::",
			"listen_port": a.Port,
			"users":       anytlsUsers,
			"padding_scheme": []string{
				"stop=8",
				"0=30-30",
				"1=100-400",
				"2=400-500,c,500-1000,c,500-1000,c,500-1000,c,500-1000",
				"3=9-9,500-1000",
				"4=500-1000",
				"5=500-1000",
				"6=500-1000",
				"7=500-1000",
			},
			"tls": map[string]any{
				"enabled":          true,
				"server_name":      a.ServerName,
				"certificate_path": a.CertificatePath,
				"key_path":         a.KeyPath,
			},
		})
	}

	if len(inbounds) == 0 {
		return "", fmt.Errorf("至少需要启用一种入站协议")
	}

	rules := make([]any, 0, 4)
	rules = append(rules,
		map[string]any{
			"action": "sniff",
		},
		map[string]any{
			"protocol": "bittorrent",
			"outbound": "block",
		},
	)
	ruleSets := make([]any, 0, 2)
	blockCN := opts.BlockCN == nil || *opts.BlockCN
	if blockCN {
		rules = append(rules,
			map[string]any{
				"ip_is_private": true,
				"outbound":      "block",
			},
			map[string]any{
				"rule_set": []string{"geoip-cn", "geosite-cn"},
				"outbound": "block",
			},
		)
		ruleSets = append(ruleSets,
			map[string]any{
				"tag":             "geoip-cn",
				"type":            "remote",
				"format":          "binary",
				"url":             "https://raw.githubusercontent.com/SagerNet/sing-geoip/rule-set/geoip-cn.srs",
				"download_detour": "direct",
			},
			map[string]any{
				"tag":             "geosite-cn",
				"type":            "remote",
				"format":          "binary",
				"url":             "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-cn.srs",
				"download_detour": "direct",
			},
		)
	}

	outbounds := []any{
		map[string]any{"type": "direct", "tag": "direct"},
		map[string]any{"type": "block", "tag": "block"},
	}
	var endpoints []any
	routeFinal := "direct"

	if opts.WARP != nil && opts.WARP.Enabled {
		warpCfg := *opts.WARP
		warpCfg.Normalize()
		if err := warpCfg.Validate(); err != nil {
			return "", fmt.Errorf("WARP 配置无效: %w", err)
		}
		if warpCfg.Mode == "socks5" {
			host, portStr, _ := net.SplitHostPort(warpCfg.SocksAddr)
			port, _ := strconv.Atoi(portStr)
			socksOut := map[string]any{
				"type":        "socks",
				"tag":         "warp-out",
				"server":      host,
				"server_port": port,
			}
			if warpCfg.SocksUser != "" {
				socksOut["username"] = warpCfg.SocksUser
			}
			if warpCfg.SocksPass != "" {
				socksOut["password"] = warpCfg.SocksPass
			}
			outbounds = append(outbounds, socksOut)
		} else {
			epHost, epPortStr, _ := net.SplitHostPort(warpCfg.WGEndpoint)
			epPort, _ := strconv.Atoi(epPortStr)
			var addrs []string
			if warpCfg.WGAddressV4 != "" {
				a4 := warpCfg.WGAddressV4
				if !strings.Contains(a4, "/") {
					a4 += "/32"
				}
				addrs = append(addrs, a4)
			}
			if warpCfg.WGAddressV6 != "" {
				a6 := warpCfg.WGAddressV6
				if !strings.Contains(a6, "/") {
					a6 += "/128"
				}
				addrs = append(addrs, a6)
			}
			peer := map[string]any{
				"address":     epHost,
				"port":        epPort,
				"public_key":  warpCfg.WGPublicKey,
				"allowed_ips": []string{"0.0.0.0/0", "::/0"},
			}
			if len(warpCfg.WGReserved) == 3 {
				peer["reserved"] = warpCfg.WGReserved
			}
			endpoints = append(endpoints, map[string]any{
				"type":        "wireguard",
				"tag":         "warp-out",
				"address":     addrs,
				"private_key": warpCfg.WGPrivateKey,
				"mtu":         warpCfg.WGMTU,
				"peers":       []any{peer},
			})
		}
		if warpCfg.RouteMode == "global" {
			routeFinal = "warp-out"
		} else if domains := warpCfg.ResolveDomains(); len(domains) > 0 {
			rules = append(rules, map[string]any{
				"domain_suffix": domains,
				"outbound":      "warp-out",
			})
		}
	}

	routeCfg := map[string]any{
		"final": routeFinal,
	}
	if len(rules) > 0 {
		routeCfg["rules"] = rules
	}
	if len(ruleSets) > 0 {
		routeCfg["rule_set"] = ruleSets
	}

	experimentalCfg := map[string]any{
		"clash_api": map[string]any{
			"external_controller": "127.0.0.1:9090",
		},
	}
	if blockCN {
		experimentalCfg["cache_file"] = map[string]any{
			"enabled": true,
		}
	}

	cfg := map[string]any{
		"log":          map[string]any{"level": "warn", "timestamp": true},
		"inbounds":     inbounds,
		"outbounds":    outbounds,
		"route":        routeCfg,
		"experimental": experimentalCfg,
	}
	if len(endpoints) > 0 {
		cfg["endpoints"] = endpoints
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", fmt.Errorf("生成 sing-box 配置失败: %w", err)
	}
	return string(b), nil
}

// inboundTags 返回 n 个唯一 tag。单个节点时必须保留基础 tag，
// 否则 agent 的流量采集与历史监控断点；多个节点才追加序号后缀。
func inboundTags(n int, base string) []string {
	if n <= 0 {
		return nil
	}
	tags := make([]string, n)
	for i := range tags {
		if n == 1 {
			tags[i] = base
		} else {
			tags[i] = fmt.Sprintf("%s-%d", base, i+1)
		}
	}
	return tags
}

var hostnamePattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)

func validServerName(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	if net.ParseIP(value) != nil {
		return true
	}
	return len(value) <= 253 && hostnamePattern.MatchString(value) && !strings.Contains(value, "..")
}
