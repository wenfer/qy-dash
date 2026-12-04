package xray

import (
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"

	"qy-dash/internal/model"
)

// ServerConfig represents the Xray JSON configuration structure
type ServerConfig struct {
	Log       LogConfig        `json:"log"`
	Api       *APIConfig       `json:"api,omitempty"`
	Stats     map[string]any   `json:"stats"`
	Policy    *PolicyConfig    `json:"policy,omitempty"`
	Inbounds  []InboundConfig  `json:"inbounds"`
	Outbounds []OutboundConfig `json:"outbounds"`
	Routing   *RoutingConfig   `json:"routing,omitempty"`
}

type APIConfig struct {
	Tag      string   `json:"tag"`
	Services []string `json:"services"`
}

type PolicyConfig struct {
	Levels map[string]PolicyLevel `json:"levels,omitempty"`
	System PolicySystem           `json:"system"`
}

type PolicyLevel struct {
	Handshake         int  `json:"handshake,omitempty"`
	ConnIdle          int  `json:"connIdle,omitempty"`
	UplinkOnly        int  `json:"uplinkOnly,omitempty"`
	DownlinkOnly      int  `json:"downlinkOnly,omitempty"`
	StatsUserUplink   bool `json:"statsUserUplink"`
	StatsUserDownlink bool `json:"statsUserDownlink"`
}

type PolicySystem struct {
	StatsInboundUplink   bool `json:"statsInboundUplink"`
	StatsInboundDownlink bool `json:"statsInboundDownlink"`
}

type RoutingConfig struct {
	DomainStrategy string        `json:"domainStrategy,omitempty"`
	Rules          []RoutingRule `json:"rules"`
}

type RoutingRule struct {
	Type        string   `json:"type"`
	InboundTag  []string `json:"inboundTag,omitempty"`
	OutboundTag string   `json:"outboundTag"`
	IP          []string `json:"ip,omitempty"`
	Domain      []string `json:"domain,omitempty"`
	Protocol    []string `json:"protocol,omitempty"`
}

type LogConfig struct {
	LogLevel string `json:"loglevel"`
}

type InboundConfig struct {
	Tag            string          `json:"tag,omitempty"`
	Listen         string          `json:"listen,omitempty"`
	Port           int             `json:"port"`
	Protocol       string          `json:"protocol"`
	Settings       any             `json:"settings,omitempty"`
	StreamSettings *StreamSettings `json:"streamSettings,omitempty"`
	Sniffing       *Sniffing       `json:"sniffing,omitempty"`
}

type VLESSSettings struct {
	Clients    []VLESSClient `json:"clients"`
	Decryption string        `json:"decryption"`
}

type VLESSClient struct {
	ID    string `json:"id"`
	Flow  string `json:"flow,omitempty"`
	Email string `json:"email,omitempty"`
}

type StreamSettings struct {
	Network         string           `json:"network"`
	Security        string           `json:"security"`
	RealitySettings *RealitySettings `json:"realitySettings,omitempty"`
}

type RealitySettings struct {
	Show        bool     `json:"show"`
	Dest        string   `json:"dest"`
	Xver        int      `json:"xver"`
	ServerNames []string `json:"serverNames"`
	PrivateKey  string   `json:"privateKey"`
	ShortIDs    []string `json:"shortIds"`
}

type Sniffing struct {
	Enabled      bool     `json:"enabled"`
	DestOverride []string `json:"destOverride"`
}

type OutboundConfig struct {
	Protocol string `json:"protocol"`
	Tag      string `json:"tag"`
	Settings any    `json:"settings,omitempty"`
}

// DefaultDestSNI is the fallback SNI used when none is specified.
// Use jsDelivr CDN as the compatibility fallback. The web deployment flow can
// measure and replace it with a destination closer to the actual VPS.
const DefaultDestSNI = "cdn.jsdelivr.net"

// RecommendedSNIList is the static compatibility list used by non-web clients.
// The web deployment flow should prefer RecommendRealitySNI, which measures
// the path from the actual VPS instead of assuming one global destination.
//
// Every entry here was verified by probing *each* resolved edge IP: all of them
// complete a TLS 1.3 handshake and negotiate ALPN "h2". That consistency matters
// because REALITY dials the destination by hostname, so a single edge node that
// drops h2 will break the handshake for clients routed through it. Domains whose
// CDN serves a mix of h2/no-h2 edges (learn.microsoft.com, www.microsoft.com,
// www.docker.com, addons.mozilla.org, www.amazon.com, www.nintendo.com,
// www.intel.com, www.dell.com, www.adobe.com, www.blizzard.com,
// www.lovelive-anime.jp) are deliberately excluded.
//
// The list also avoids domains that are unreachable or DNS-polluted from
// mainland China, so a node stays diagnosable even if a client resolves it.
var RecommendedSNIList = []string{
	// 2025-2026 优先推荐：高信誉科技/开发/CDN 站点（全边缘稳定支持 TLS 1.3 + h2，且低特征）
	"cdn.jsdelivr.net",
	"www.nvidia.com",
	"www.amd.com",
	"www.lenovo.com",
	"www.samsung.com",
	"www.asus.com",
	"www.sony.com",
	"www.python.org",
	"pypi.org",
	"aws.amazon.com",
	"azure.microsoft.com",
	"download.microsoft.com",
	"www.oracle.com",
	"www.cisco.com",
	"www.redhat.com",
	"www.hashicorp.com",
	"www.fastly.com",
	"www.gstatic.com",
	"www.cloudflare.com",
	"cp.cloudflare.com",

	// Legacy Apple fallbacks. They remain selectable but are no longer default
	// or part of random selection in the web deployment flow.
	"www.apple.com",
	"itunes.apple.com",
	"appldnld.apple.com",
	"updates.cdn-apple.com",
	"swdist.apple.com",
	"gateway.icloud.com",
	"www.icloud.com",
	"xp.apple.com",
}

// RealityConfigOptions 封装生成 Xray Reality 配置的全部选项。
type RealityConfigOptions struct {
	Port         int
	UUID         string
	DestSNI      string
	PrivateKey   string
	ShortID      string
	ExtraClients []VLESSClient
	WARP         *model.ServerWARPConfig
}

// GenerateRealityConfig creates an Xray server JSON configuration for VLESS-Reality
func GenerateRealityConfig(port int, uuid string, destSNI string, privateKey string, shortID string) (string, error) {
	return GenerateRealityConfigWithOptions(RealityConfigOptions{
		Port:       port,
		UUID:       uuid,
		DestSNI:    destSNI,
		PrivateKey: privateKey,
		ShortID:    shortID,
	})
}

// GenerateRealityConfigWithClients creates an Xray server JSON configuration with multi-user client credentials support
func GenerateRealityConfigWithClients(port int, uuid string, destSNI string, privateKey string, shortID string, extraClients []VLESSClient) (string, error) {
	return GenerateRealityConfigWithOptions(RealityConfigOptions{
		Port:         port,
		UUID:         uuid,
		DestSNI:      destSNI,
		PrivateKey:   privateKey,
		ShortID:      shortID,
		ExtraClients: extraClients,
	})
}

// GenerateRealityConfigWithOptions 支持额外客户端及节点级 WARP 出站分流规则。
func GenerateRealityConfigWithOptions(opts RealityConfigOptions) (string, error) {
	port, uuid, destSNI, privateKey, shortID, extraClients := opts.Port, opts.UUID, opts.DestSNI, opts.PrivateKey, opts.ShortID, opts.ExtraClients
	if destSNI == "" {
		destSNI = DefaultDestSNI
	}

	clients := []VLESSClient{
		{
			ID:    uuid,
			Flow:  "xtls-rprx-vision",
			Email: "admin",
		},
	}
	for _, c := range extraClients {
		if c.ID != "" {
			flow := c.Flow
			if flow == "" {
				flow = "xtls-rprx-vision"
			}
			clients = append(clients, VLESSClient{
				ID:    c.ID,
				Flow:  flow,
				Email: c.Email,
			})
		}
	}

	cfg := ServerConfig{
		Log: LogConfig{
			LogLevel: "warning",
		},
		Stats: map[string]any{},
		Api: &APIConfig{
			Tag:      "api",
			Services: []string{"StatsService", "HandlerService"},
		},
		Policy: &PolicyConfig{
			Levels: map[string]PolicyLevel{
				"0": {
					Handshake:         4,
					ConnIdle:          60,
					UplinkOnly:        2,
					DownlinkOnly:      5,
					StatsUserUplink:   true,
					StatsUserDownlink: true,
				},
			},
			System: PolicySystem{
				StatsInboundUplink:   true,
				StatsInboundDownlink: true,
			},
		},
		Inbounds: []InboundConfig{
			{
				Tag:      "vless-reality-in",
				Port:     port,
				Protocol: "vless",
				Settings: VLESSSettings{
					Clients:    clients,
					Decryption: "none",
				},
				StreamSettings: &StreamSettings{
					Network:  "tcp",
					Security: "reality",
					RealitySettings: &RealitySettings{
						Show:        false,
						Dest:        fmt.Sprintf("%s:443", destSNI),
						Xver:        0,
						ServerNames: []string{destSNI},
						PrivateKey:  privateKey,
						ShortIDs:    []string{shortID},
					},
				},
				Sniffing: &Sniffing{
					Enabled:      true,
					DestOverride: []string{"http", "tls", "quic"},
				},
			},
			{
				Tag:      "api-in",
				Listen:   "127.0.0.1",
				Port:     10085,
				Protocol: "dokodemo-door",
				Settings: map[string]any{
					"address": "127.0.0.1",
				},
			},
		},
		Outbounds: []OutboundConfig{
			{
				Protocol: "freedom",
				Tag:      "direct",
			},
			{
				Protocol: "blackhole",
				Tag:      "block",
			},
		},
		Routing: &RoutingConfig{
			DomainStrategy: "IPIfNonMatch",
			Rules: []RoutingRule{
				{
					Type:        "field",
					InboundTag:  []string{"api-in"},
					OutboundTag: "api",
				},
				{
					Type:        "field",
					OutboundTag: "block",
					Protocol:    []string{"bittorrent"},
				},
				{
					Type:        "field",
					OutboundTag: "block",
					IP:          []string{"geoip:private", "geoip:cn"},
				},
				{
					Type:        "field",
					OutboundTag: "block",
					Domain:      []string{"geosite:cn"},
				},
			},
		},
	}

	if opts.WARP != nil && opts.WARP.Enabled {
		warpCfg := *opts.WARP
		warpCfg.Normalize()
		if err := warpCfg.Validate(); err != nil {
			return "", fmt.Errorf("Xray WARP 配置无效: %w", err)
		}
		if warpCfg.Mode == "socks5" {
			host, portStr, _ := net.SplitHostPort(warpCfg.SocksAddr)
			sPort, _ := strconv.Atoi(portStr)
			srvEntry := map[string]any{
				"address": host,
				"port":    sPort,
			}
			if warpCfg.SocksUser != "" || warpCfg.SocksPass != "" {
				srvEntry["users"] = []map[string]any{{
					"user": warpCfg.SocksUser,
					"pass": warpCfg.SocksPass,
				}}
			}
			cfg.Outbounds = append(cfg.Outbounds, OutboundConfig{
				Protocol: "socks",
				Tag:      "warp-out",
				Settings: map[string]any{
					"servers": []any{srvEntry},
				},
			})
		} else {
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
			wgSettings := map[string]any{
				"secretKey":  warpCfg.WGPrivateKey,
				"address":    addrs,
				"mtu":        warpCfg.WGMTU,
				"kernelMode": false,
				"peers": []any{map[string]any{
					"publicKey":  warpCfg.WGPublicKey,
					"endpoint":   warpCfg.WGEndpoint,
					"allowedIPs": []string{"0.0.0.0/0", "::/0"},
				}},
			}
			if len(warpCfg.WGReserved) == 3 {
				wgSettings["reserved"] = warpCfg.WGReserved
			}
			cfg.Outbounds = append(cfg.Outbounds, OutboundConfig{
				Protocol: "wireguard",
				Tag:      "warp-out",
				Settings: wgSettings,
			})
		}
		if warpCfg.RouteMode == "global" {
			cfg.Routing.Rules = append(cfg.Routing.Rules, RoutingRule{
				Type:        "field",
				InboundTag:  []string{"vless-reality-in"},
				OutboundTag: "warp-out",
			})
		} else if domains := warpCfg.ResolveDomains(); len(domains) > 0 {
			xrayDomains := make([]string, 0, len(domains))
			for _, d := range domains {
				xrayDomains = append(xrayDomains, "domain:"+d)
			}
			cfg.Routing.Rules = append(cfg.Routing.Rules, RoutingRule{
				Type:        "field",
				Domain:      xrayDomains,
				OutboundTag: "warp-out",
			})
		}
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", fmt.Errorf("序列化 Xray 配置失败: %w", err)
	}

	return string(data), nil
}
