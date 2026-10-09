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

// RecommendedSNIList lists robust TLS 1.3 / HTTP/2 public domains suitable for VLESS-Reality SNI camouflage
var RecommendedSNIList = []string{
	"itunes.apple.com",
	"download.apple.com",
	"swdist.apple.com",
	"gateway.icloud.com",
	"learn.microsoft.com",
	"azure.microsoft.com",
	"teams.microsoft.com",
	"www.microsoft.com",
	"addons.mozilla.org",
	"www.samsung.com",
	"www.nvidia.com",
	"www.docker.com",
	"www.amazon.com",
	"www.lovelive-anime.jp",
}

// GenerateRealityConfig creates an Xray server JSON configuration for VLESS-Reality
func GenerateRealityConfig(port int, uuid string, destSNI string, privateKey string, shortID string) (string, error) {
	if destSNI == "" {
		destSNI = "itunes.apple.com"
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
