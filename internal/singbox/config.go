package singbox

import (
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"strings"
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

type ConfigOptions struct {
	Reality  *RealityInboundOptions
	Hysteria *Hysteria2InboundOptions
}

func GenerateConfig(opts ConfigOptions) (string, error) {
	inbounds := make([]any, 0, 2)
	if r := opts.Reality; r != nil {
		if r.Port < 1 || r.Port > 65535 || r.UUID == "" || r.PrivateKey == "" || r.ShortID == "" {
			return "", fmt.Errorf("VLESS Reality 配置参数不完整")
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
			"tag":         "vless-reality-in",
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

	if h := opts.Hysteria; h != nil {
		if h.Port < 1 || h.Port > 65535 || h.Password == "" {
			return "", fmt.Errorf("Hysteria2 配置参数不完整")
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
			"tag":         "hysteria2-in",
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

	if len(inbounds) == 0 {
		return "", fmt.Errorf("至少需要启用一种入站协议")
	}

	statsUsers := []string{"admin"}
	if r := opts.Reality; r != nil {
		for _, u := range r.ExtraUsers {
			if u.Name != "" {
				statsUsers = append(statsUsers, u.Name)
			}
		}
	}
	if h := opts.Hysteria; h != nil {
		for _, u := range h.ExtraUsers {
			if u.Name != "" {
				statsUsers = append(statsUsers, u.Name)
			}
		}
	}

	cfg := map[string]any{
		"log":      map[string]any{"level": "warn", "timestamp": true},
		"inbounds": inbounds,
		"outbounds": []any{
			map[string]any{"type": "direct", "tag": "direct"},
			map[string]any{"type": "block", "tag": "block"},
		},
		"route": map[string]any{"final": "direct"},
		"experimental": map[string]any{
			"v2ray_api": map[string]any{
				"listen": "127.0.0.1:10085",
				"stats": map[string]any{
					"enabled":  true,
					"inbounds": []string{"vless-reality-in", "hysteria2-in"},
					"users":    statsUsers,
				},
			},
			"clash_api": map[string]any{
				"external_controller": "127.0.0.1:9090",
			},
		},
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", fmt.Errorf("生成 sing-box 配置失败: %w", err)
	}
	return string(b), nil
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
