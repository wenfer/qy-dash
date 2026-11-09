package xray

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"qy-dash/internal/model"
)

// ParseInbounds parses raw Xray JSON configuration and extracts inbound connection details
func ParseInbounds(rawJSON string, host string, nodeName string) ([]model.XrayInboundDetail, error) {
	if strings.TrimSpace(rawJSON) == "" {
		return nil, fmt.Errorf("配置文件内容为空")
	}

	var root map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &root); err != nil {
		return nil, fmt.Errorf("解析 JSON 失败: %w", err)
	}

	rawInbounds, ok := root["inbounds"].([]any)
	if !ok || len(rawInbounds) == 0 {
		return nil, nil
	}

	if nodeName == "" {
		nodeName = host
	}

	var inbounds []model.XrayInboundDetail

	for i, item := range rawInbounds {
		ibMap, ok := item.(map[string]any)
		if !ok {
			continue
		}

		protocol, _ := ibMap["protocol"].(string)
		protocol = strings.ToLower(strings.TrimSpace(protocol))
		if protocol == "" {
			continue
		}

		tag, _ := ibMap["tag"].(string)
		if tag == "" {
			tag = fmt.Sprintf("inbound-%d", i+1)
		}

		// Skip internal routing & stats API protocols (like dokodemo-door or api-in)
		if protocol == "dokodemo-door" || protocol == "api" || tag == "api-in" || strings.HasPrefix(tag, "api") {
			continue
		}

		port := parsePort(ibMap["port"])

		// StreamSettings
		network := "tcp"
		security := "none"
		sni := ""
		publicKey := ""
		shortID := ""
		flow := ""
		wsPath := ""
		grpcService := ""

		if streamMap, ok := ibMap["streamSettings"].(map[string]any); ok {
			if netStr, ok := streamMap["network"].(string); ok && netStr != "" {
				network = strings.ToLower(netStr)
			}
			if secStr, ok := streamMap["security"].(string); ok && secStr != "" {
				security = strings.ToLower(secStr)
			}

			// Reality settings
			if realityMap, ok := streamMap["realitySettings"].(map[string]any); ok {
				if names, ok := realityMap["serverNames"].([]any); ok && len(names) > 0 {
					sni, _ = names[0].(string)
				}
				if sni == "" {
					if dest, ok := realityMap["dest"].(string); ok {
						parts := strings.Split(dest, ":")
						sni = parts[0]
					}
				}
				if pbk, ok := realityMap["publicKey"].(string); ok && pbk != "" {
					publicKey = pbk
				} else if pvk, ok := realityMap["privateKey"].(string); ok && pvk != "" {
					// Derive public key from private key if not explicitly in config!
					if derived, err := DerivePublicKeyFromPrivate(pvk); err == nil {
						publicKey = derived
					}
				}
				if sids, ok := realityMap["shortIds"].([]any); ok && len(sids) > 0 {
					shortID, _ = sids[0].(string)
				}
			}

			// TLS settings
			if tlsMap, ok := streamMap["tlsSettings"].(map[string]any); ok {
				if serverName, ok := tlsMap["serverName"].(string); ok && serverName != "" {
					sni = serverName
				}
			}

			// WS settings
			if wsMap, ok := streamMap["wsSettings"].(map[string]any); ok {
				if path, ok := wsMap["path"].(string); ok {
					wsPath = path
				}
			}

			// gRPC settings
			if grpcMap, ok := streamMap["grpcSettings"].(map[string]any); ok {
				if svc, ok := grpcMap["serviceName"].(string); ok {
					grpcService = svc
				}
			}
		}

		// Settings
		uuid := ""
		var shareLink string

		if settingsMap, ok := ibMap["settings"].(map[string]any); ok {
			switch protocol {
			case "vless":
				if clients, ok := settingsMap["clients"].([]any); ok && len(clients) > 0 {
					if cMap, ok := clients[0].(map[string]any); ok {
						uuid, _ = cMap["id"].(string)
						flow, _ = cMap["flow"].(string)
					}
				}
				shareLink = buildVLESSLink(uuid, host, port, protocol, network, security, sni, flow, publicKey, shortID, wsPath, grpcService, nodeName)

			case "vmess":
				if clients, ok := settingsMap["clients"].([]any); ok && len(clients) > 0 {
					if cMap, ok := clients[0].(map[string]any); ok {
						uuid, _ = cMap["id"].(string)
					}
				}
				shareLink = buildVMessLink(uuid, host, port, network, security, sni, wsPath, grpcService, nodeName)

			case "trojan":
				password := ""
				if clients, ok := settingsMap["clients"].([]any); ok && len(clients) > 0 {
					if cMap, ok := clients[0].(map[string]any); ok {
						password, _ = cMap["password"].(string)
					}
				}
				uuid = password
				shareLink = buildTrojanLink(password, host, port, network, security, sni, wsPath, grpcService, nodeName)

			case "shadowsocks":
				method, _ := settingsMap["method"].(string)
				password, _ := settingsMap["password"].(string)
				uuid = password
				shareLink = buildShadowsocksLink(method, password, host, port, nodeName)

			case "http":
				username := ""
				password := ""
				if accounts, ok := settingsMap["accounts"].([]any); ok && len(accounts) > 0 {
					if accMap, ok := accounts[0].(map[string]any); ok {
						username, _ = accMap["user"].(string)
						password, _ = accMap["pass"].(string)
					}
				}
				if username != "" || password != "" {
					uuid = username
				}
				shareLink = buildHTTPLink(username, password, host, port, security, nodeName)

			case "socks":
				username := ""
				password := ""
				if accounts, ok := settingsMap["accounts"].([]any); ok && len(accounts) > 0 {
					if accMap, ok := accounts[0].(map[string]any); ok {
						username, _ = accMap["user"].(string)
						password, _ = accMap["pass"].(string)
					}
				}
				if username != "" || password != "" {
					uuid = username
				}
				shareLink = buildSocksLink(username, password, host, port, nodeName)
			}
		}

		inbounds = append(inbounds, model.XrayInboundDetail{
			Tag:       tag,
			Protocol:  protocol,
			Port:      port,
			Network:   network,
			Security:  security,
			SNI:       sni,
			UUID:      uuid,
			Flow:      flow,
			PublicKey: publicKey,
			ShortID:   shortID,
			ShareLink: shareLink,
		})
	}

	return inbounds, nil
}

func parsePort(val any) int {
	switch v := val.(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		p, _ := strconv.Atoi(v)
		return p
	default:
		return 0
	}
}

func buildVLESSLink(uuid, host string, port int, protocol, network, security, sni, flow, pbk, sid, wsPath, grpcService, nodeName string) string {
	if uuid == "" || host == "" || port <= 0 {
		return ""
	}

	values := url.Values{}
	values.Set("encryption", "none")
	values.Set("security", security)
	values.Set("type", network)

	if security == "reality" {
		if flow != "" {
			values.Set("flow", flow)
		}
		if sni != "" {
			values.Set("sni", sni)
		}
		values.Set("fp", "chrome")
		if pbk != "" {
			values.Set("pbk", pbk)
		}
		if sid != "" {
			values.Set("sid", sid)
		}
	} else if security == "tls" {
		if sni != "" {
			values.Set("sni", sni)
		}
		if flow != "" {
			values.Set("flow", flow)
		}
	}

	if network == "ws" && wsPath != "" {
		values.Set("path", wsPath)
		if sni != "" {
			values.Set("host", sni)
		}
	} else if network == "grpc" && grpcService != "" {
		values.Set("serviceName", grpcService)
	}

	return fmt.Sprintf("vless://%s@%s:%d?%s#%s", uuid, host, port, values.Encode(), url.QueryEscape(nodeName))
}

func buildVMessLink(uuid, host string, port int, network, security, sni, wsPath, grpcService, nodeName string) string {
	if uuid == "" || host == "" || port <= 0 {
		return ""
	}

	vMap := map[string]any{
		"v":    "2",
		"ps":   nodeName,
		"add":  host,
		"port": port,
		"id":   uuid,
		"aid":  0,
		"scy":  "auto",
		"net":  network,
		"type": "none",
		"host": sni,
		"tls":  security,
	}
	if network == "ws" && wsPath != "" {
		vMap["path"] = wsPath
	}
	if network == "grpc" && grpcService != "" {
		vMap["path"] = grpcService
	}

	data, err := json.Marshal(vMap)
	if err != nil {
		return ""
	}
	return "vmess://" + base64.StdEncoding.EncodeToString(data)
}

func buildTrojanLink(password, host string, port int, network, security, sni, wsPath, grpcService, nodeName string) string {
	if password == "" || host == "" || port <= 0 {
		return ""
	}

	values := url.Values{}
	values.Set("security", security)
	values.Set("type", network)
	if sni != "" {
		values.Set("sni", sni)
	}
	if network == "ws" && wsPath != "" {
		values.Set("path", wsPath)
	} else if network == "grpc" && grpcService != "" {
		values.Set("serviceName", grpcService)
	}

	return fmt.Sprintf("trojan://%s@%s:%d?%s#%s", password, host, port, values.Encode(), url.QueryEscape(nodeName))
}

func buildShadowsocksLink(method, password, host string, port int, nodeName string) string {
	if method == "" || password == "" || host == "" || port <= 0 {
		return ""
	}
	userInfo := base64.URLEncoding.EncodeToString([]byte(fmt.Sprintf("%s:%s", method, password)))
	return fmt.Sprintf("ss://%s@%s:%d#%s", userInfo, host, port, url.QueryEscape(nodeName))
}

func buildHTTPLink(username, password, host string, port int, security string, nodeName string) string {
	if host == "" || port <= 0 {
		return ""
	}
	scheme := "http"
	if security == "tls" {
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
	return fmt.Sprintf("%s://%s%s:%d#%s", scheme, auth, host, port, url.QueryEscape(nodeName))
}

func buildSocksLink(username, password, host string, port int, nodeName string) string {
	if host == "" || port <= 0 {
		return ""
	}
	var auth string
	if username != "" || password != "" {
		if password != "" {
			auth = fmt.Sprintf("%s:%s@", url.QueryEscape(username), url.QueryEscape(password))
		} else {
			auth = fmt.Sprintf("%s@", url.QueryEscape(username))
		}
	}
	return fmt.Sprintf("socks5://%s%s:%d#%s", auth, host, port, url.QueryEscape(nodeName))
}
