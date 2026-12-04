package proxycore

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"qy-dash/internal/model"
)

const defaultWARPRegEndpoint = "https://api.cloudflareclient.com/v0a2158/reg"

// RegisterFreeWARP 使用标准库 X25519 生成密钥对并向 Cloudflare WARP 注册免费设备凭据。
func RegisterFreeWARP(ctx context.Context, client *http.Client) (*model.ServerWARPConfig, error) {
	return registerFreeWARPAtURL(ctx, client, defaultWARPRegEndpoint)
}

func registerFreeWARPAtURL(ctx context.Context, client *http.Client, regURL string) (*model.ServerWARPConfig, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("生成 WireGuard X25519 密钥失败: %w", err)
	}
	privB64 := base64.StdEncoding.EncodeToString(priv.Bytes())
	pubB64 := base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes())

	reqPayload := map[string]any{
		"key":        pubB64,
		"install_id": "",
		"fcm_token":  "",
		"tos":        time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		"type":       "Android",
		"locale":     "en_US",
	}
	bodyBytes, _ := json.Marshal(reqPayload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, regURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("User-Agent", "okhttp/3.12.1")

	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 Cloudflare WARP 注册接口失败: %w", err)
	}
	defer resp.Body.Close()

	respRaw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("读取 WARP 注册响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("WARP 注册返回异常状态 %d: %s", resp.StatusCode, strings.TrimSpace(string(respRaw)))
	}

	var parsed struct {
		Config struct {
			ClientID  string `json:"client_id"`
			Interface struct {
				Addresses struct {
					V4 string `json:"v4"`
					V6 string `json:"v6"`
				} `json:"addresses"`
			} `json:"interface"`
			Peers []struct {
				PublicKey string `json:"public_key"`
				Endpoint  struct {
					Host string `json:"host"`
					V4   string `json:"v4"`
					V6   string `json:"v6"`
				} `json:"endpoint"`
			} `json:"peers"`
		} `json:"config"`
	}
	if err := json.Unmarshal(respRaw, &parsed); err != nil {
		return nil, fmt.Errorf("解析 WARP 注册结果失败: %w", err)
	}

	cfg := model.DefaultServerWARPConfig()
	cfg.Enabled = true
	cfg.Mode = "wireguard"
	cfg.WGPrivateKey = privB64
	cfg.HasWGPrivateKey = true
	cfg.WGAddressV4 = strings.TrimSpace(parsed.Config.Interface.Addresses.V4)
	cfg.WGAddressV6 = strings.TrimSpace(parsed.Config.Interface.Addresses.V6)
	if cfg.WGAddressV4 != "" && !strings.Contains(cfg.WGAddressV4, "/") {
		cfg.WGAddressV4 += "/32"
	}
	if cfg.WGAddressV6 != "" && !strings.Contains(cfg.WGAddressV6, "/") {
		cfg.WGAddressV6 += "/128"
	}

	if len(parsed.Config.Peers) > 0 {
		peer := parsed.Config.Peers[0]
		if strings.TrimSpace(peer.PublicKey) != "" {
			cfg.WGPublicKey = strings.TrimSpace(peer.PublicKey)
		}
		ep := strings.TrimSpace(peer.Endpoint.Host)
		if ep == "" {
			ep = strings.TrimSpace(peer.Endpoint.V4)
		}
		if ep != "" {
			if strings.HasSuffix(ep, ":0") {
				ep = strings.TrimSuffix(ep, ":0") + ":2408"
			}
			cfg.WGEndpoint = ep
		}
	}

	if reserved, ok := decodeWARPClientIDReserved(parsed.Config.ClientID); ok {
		cfg.WGReserved = reserved
	}
	cfg.Normalize()
	return cfg, nil
}

func decodeWARPClientIDReserved(clientID string) ([]int, bool) {
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(clientID)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(clientID)
		if err != nil {
			return nil, false
		}
	}
	if len(raw) < 3 {
		return nil, false
	}
	return []int{int(raw[0]), int(raw[1]), int(raw[2])}, true
}
