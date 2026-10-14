package xray

import (
	"encoding/json"
	"fmt"
)

// ServerConfig represents the Xray JSON configuration structure
type ServerConfig struct {
	Log       LogConfig        `json:"log"`
	Inbounds  []InboundConfig  `json:"inbounds"`
	Outbounds []OutboundConfig `json:"outbounds"`
}

type LogConfig struct {
	LogLevel string `json:"loglevel"`
}

type InboundConfig struct {
	Port           int            `json:"port"`
	Protocol       string         `json:"protocol"`
	Settings       VLESSSettings  `json:"settings"`
	StreamSettings StreamSettings `json:"streamSettings"`
	Sniffing       *Sniffing      `json:"sniffing,omitempty"`
}

type VLESSSettings struct {
	Clients    []VLESSClient `json:"clients"`
	Decryption string        `json:"decryption"`
}

type VLESSClient struct {
	ID   string `json:"id"`
	Flow string `json:"flow,omitempty"`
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
}

// DefaultDestSNI is the fallback SNI used when none is specified.
// itunes.apple.com is served by Akamai with TLS 1.3 + HTTP/2 on every edge node,
// which is exactly what REALITY requires of a destination.
const DefaultDestSNI = "itunes.apple.com"

// RecommendedSNIList lists public TLS 1.3 / HTTP/2 domains suitable for
// VLESS-Reality SNI camouflage.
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
	// Apple (Akamai) — best measured consistency: 6/6 edges TLS1.3 + h2.
	"www.apple.com",
	"itunes.apple.com",
	"appldnld.apple.com",
	"updates.cdn-apple.com",
	"swdist.apple.com",
	"gateway.icloud.com",
	"www.icloud.com",
	"xp.apple.com",

	// Other large CDNs verified TLS1.3 + h2 on every edge tested.
	"cdn.jsdelivr.net",
	"www.gstatic.com",
	"www.cloudflare.com",
	"cp.cloudflare.com",
	"www.nvidia.com",
	"www.lenovo.com",
}

// IsRecommendedSNI reports whether the given domain is in the curated list.
func IsRecommendedSNI(domain string) bool {
	for _, d := range RecommendedSNIList {
		if d == domain {
			return true
		}
	}
	return false
}

// GenerateRealityConfig creates an Xray server JSON configuration for VLESS-Reality
func GenerateRealityConfig(port int, uuid string, destSNI string, privateKey string, shortID string) (string, error) {
	if destSNI == "" {
		destSNI = DefaultDestSNI
	}

	cfg := ServerConfig{
		Log: LogConfig{
			LogLevel: "warning",
		},
		Inbounds: []InboundConfig{
			{
				Port:     port,
				Protocol: "vless",
				Settings: VLESSSettings{
					Clients: []VLESSClient{
						{
							ID:   uuid,
							Flow: "xtls-rprx-vision",
						},
					},
					Decryption: "none",
				},
				StreamSettings: StreamSettings{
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
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", fmt.Errorf("序列化 Xray 配置失败: %w", err)
	}

	return string(data), nil
}
