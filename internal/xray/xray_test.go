package xray

import (
	"encoding/json"
	"strings"
	"testing"

	"qy-dash/internal/model"
)

func TestGenerateRealityKeyPair(t *testing.T) {
	kp, err := GenerateRealityKeyPair()
	if err != nil {
		t.Fatalf("failed to generate reality keypair: %v", err)
	}

	if kp.PrivateKey == "" || kp.PublicKey == "" {
		t.Fatalf("keys must not be empty")
	}

	if len(kp.PrivateKey) < 40 || len(kp.PublicKey) < 40 {
		t.Fatalf("unexpected key length: priv=%d pub=%d", len(kp.PrivateKey), len(kp.PublicKey))
	}

	derivedPub, err := DerivePublicKeyFromPrivate(kp.PrivateKey)
	if err != nil {
		t.Fatalf("failed to derive public key: %v", err)
	}
	if derivedPub != kp.PublicKey {
		t.Fatalf("derived public key %s does not match generated public key %s", derivedPub, kp.PublicKey)
	}
}

func TestGenerateRealityConfig(t *testing.T) {
	cfgJSON, err := GenerateRealityConfig(443, "test-uuid-1234", "itunes.apple.com", "privkey", "shortid")
	if err != nil {
		t.Fatalf("failed to generate reality config: %v", err)
	}

	var parsed ServerConfig
	if err := json.Unmarshal([]byte(cfgJSON), &parsed); err != nil {
		t.Fatalf("generated invalid json: %v", err)
	}

	if parsed.Stats == nil || parsed.Api == nil {
		t.Fatalf("expected Stats and Api configs to be configured")
	}

	if len(parsed.Inbounds) != 2 {
		t.Fatalf("expected 2 inbounds (proxy + internal api), got %d", len(parsed.Inbounds))
	}

	inbound := parsed.Inbounds[0]
	if inbound.Port != 443 || inbound.Protocol != "vless" {
		t.Fatalf("unexpected inbound settings: %+v", inbound)
	}
	if inbound.StreamSettings.RealitySettings.Dest != "itunes.apple.com:443" {
		t.Fatalf("unexpected dest: %s", inbound.StreamSettings.RealitySettings.Dest)
	}

	apiInbound := parsed.Inbounds[1]
	if apiInbound.Port != 10085 || apiInbound.Protocol != "dokodemo-door" {
		t.Fatalf("unexpected api inbound: %+v", apiInbound)
	}
}

func TestGenerateRealityConfigWithClients(t *testing.T) {
	extra := []VLESSClient{
		{ID: "sub-client-uuid-1", Flow: "xtls-rprx-vision", Email: "sub_out-1"},
		{ID: "sub-client-uuid-2", Flow: "xtls-rprx-vision", Email: "sub_out-2"},
	}
	cfgJSON, err := GenerateRealityConfigWithClients(443, "admin-uuid", "itunes.apple.com", "privkey", "shortid", extra)
	if err != nil {
		t.Fatalf("failed to generate reality config with clients: %v", err)
	}

	var parsed struct {
		Policy struct {
			Levels map[string]struct {
				StatsUserUplink   bool `json:"statsUserUplink"`
				StatsUserDownlink bool `json:"statsUserDownlink"`
			} `json:"levels"`
		} `json:"policy"`
		Inbounds []struct {
			Settings struct {
				Clients []VLESSClient `json:"clients"`
			} `json:"settings"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal([]byte(cfgJSON), &parsed); err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}

	if !parsed.Policy.Levels["0"].StatsUserUplink || !parsed.Policy.Levels["0"].StatsUserDownlink {
		t.Fatalf("policy levels.0 must have statsUserUplink and statsUserDownlink enabled")
	}

	clients := parsed.Inbounds[0].Settings.Clients
	if len(clients) != 3 {
		t.Fatalf("expected 3 clients (admin + 2 extra), got %d", len(clients))
	}
	if clients[0].ID != "admin-uuid" || clients[0].Email != "admin" {
		t.Fatalf("clients[0] unexpected: %+v", clients[0])
	}
	if clients[1].ID != "sub-client-uuid-1" || clients[1].Email != "sub_out-1" {
		t.Fatalf("clients[1] unexpected: %+v", clients[1])
	}
	if clients[2].ID != "sub-client-uuid-2" || clients[2].Email != "sub_out-2" {
		t.Fatalf("clients[2] unexpected: %+v", clients[2])
	}
}

func TestBuildRealityShareLink(t *testing.T) {
	link := BuildRealityShareLink(ShareLinkParams{
		UUID:      "a8098c1a-f86e-11da-bd1a-00112444be1e",
		Host:      "hk.example.com",
		Port:      443,
		PublicKey: "pubKey123",
		ShortID:   "abcd1234",
		SNI:       "itunes.apple.com",
		NodeName:  "HK-BGP-01",
	})

	if !strings.HasPrefix(link, "vless://") {
		t.Fatalf("expected vless:// prefix, got: %s", link)
	}
	if !strings.Contains(link, "security=reality") {
		t.Fatalf("expected security=reality in url")
	}
	if !strings.Contains(link, "hk.example.com:443") {
		t.Fatalf("expected host and port in url")
	}

	qr, err := GenerateTerminalQRCode(link)
	if err != nil {
		t.Fatalf("failed to generate terminal qr code: %v", err)
	}
	if len(qr) == 0 {
		t.Fatalf("qr code string should not be empty")
	}

	// Test IPv6 address gets formatted with brackets
	ipv6Link := BuildRealityShareLink(ShareLinkParams{
		UUID:      "a8098c1a-f86e-11da-bd1a-00112444be1e",
		Host:      "2a03:4000:38:925:2815:bdff:fe89:1ebe",
		Port:      41443,
		PublicKey: "pubKey123",
		ShortID:   "abcd1234",
		SNI:       "itunes.apple.com",
		NodeName:  "DE-NC-1O",
	})
	if !strings.Contains(ipv6Link, "@[2a03:4000:38:925:2815:bdff:fe89:1ebe]:41443") {
		t.Fatalf("expected bracketed IPv6 in url, got: %s", ipv6Link)
	}
}

func TestGenerateRealityConfig_BlockCN(t *testing.T) {
	cfgJSON, err := GenerateRealityConfig(443, "test-uuid-1234", "itunes.apple.com", "privkey", "shortid")
	if err != nil {
		t.Fatalf("failed to generate reality config: %v", err)
	}

	var parsed ServerConfig
	if err := json.Unmarshal([]byte(cfgJSON), &parsed); err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}

	if parsed.Routing == nil {
		t.Fatalf("routing config must be present")
	}
	if parsed.Routing.DomainStrategy != "IPIfNonMatch" {
		t.Errorf("domainStrategy expected IPIfNonMatch, got: %s", parsed.Routing.DomainStrategy)
	}

	hasGeoIPBlock := false
	hasGeoSiteBlock := false
	hasBTBlock := false
	for _, rule := range parsed.Routing.Rules {
		if rule.OutboundTag == "block" {
			for _, ip := range rule.IP {
				if ip == "geoip:cn" {
					hasGeoIPBlock = true
				}
			}
			for _, domain := range rule.Domain {
				if domain == "geosite:cn" {
					hasGeoSiteBlock = true
				}
			}
			for _, proto := range rule.Protocol {
				if proto == "bittorrent" {
					hasBTBlock = true
				}
			}
		}
	}
	if !hasGeoIPBlock {
		t.Errorf("expected geoip:cn block rule in Xray config: %s", cfgJSON)
	}
	if !hasGeoSiteBlock {
		t.Errorf("expected geosite:cn block rule in Xray config: %s", cfgJSON)
	}
	if !hasBTBlock {
		t.Errorf("expected bittorrent block rule in Xray config: %s", cfgJSON)
	}
	if parsed.Policy == nil || parsed.Policy.Levels["0"].ConnIdle != 60 || parsed.Policy.Levels["0"].Handshake != 4 {
		t.Errorf("expected tightened policy timeouts (handshake=4, connIdle=60), got: %+v", parsed.Policy)
	}
}

// TestIsServiceActiveRejectsInactive 锁定修复：strings.Contains("inactive","active")
// 为 true，会把已停止的服务误判为运行中。
func TestIsServiceActiveRejectsInactive(t *testing.T) {
	cases := []struct {
		out  string
		want bool
	}{
		{"active", true},
		{"active\n", true},
		{"  active  \n", true},
		{"inactive", false},   // ← 修复前会返回 true
		{"inactive\n", false}, //
		{"some prefix inactive suffix", false},
		{"", false},
		{"failed", false},
		{"unknown", false},
		{"\n\n", false},
		{"line1\nactive\nline2", true}, // 多行时仍能识别
		{"active\ninactive", true},     // 以 active 行存在为准
	}
	for _, c := range cases {
		if got := isServiceActive(c.out); got != c.want {
			t.Fatalf("isServiceActive(%q) = %v, want %v", c.out, got, c.want)
		}
	}
	// 显式记录旧实现的错误行为，防止回归
	if !strings.Contains("inactive", "active") {
		t.Fatalf("前提不成立：Contains(\"inactive\",\"active\") 应为 true")
	}
}

// TestGenerateShortIDFormat 确认短 ID 随机且格式正确。
// 修复前熵源失败会回退到固定常量 "1234abcd"，导致所有节点共用同一 shortId。
func TestGenerateShortIDFormat(t *testing.T) {
	seen := make(map[string]struct{}, 50)
	for i := 0; i < 50; i++ {
		id, err := GenerateShortID()
		if err != nil {
			t.Fatalf("生成 shortId 不应出错: %v", err)
		}
		if len(id) != 8 {
			t.Fatalf("shortId 应为 8 位十六进制, got %q (%d)", id, len(id))
		}
		for _, c := range id {
			if !strings.ContainsRune("0123456789abcdef", c) {
				t.Fatalf("shortId 含非十六进制字符: %q", id)
			}
		}
		if id == "1234abcd" {
			t.Fatalf("shortId 不可能是固定常量")
		}
		seen[id] = struct{}{}
	}
	// 50 次 32 位随机，出现碰撞的概率可忽略
	if len(seen) < 45 {
		t.Fatalf("shortId 随机性不足，50 次仅 %d 个不同值", len(seen))
	}
}

func TestGenerateRealityConfigWithWARP(t *testing.T) {
	cfgJSON, err := GenerateRealityConfigWithOptions(RealityConfigOptions{
		Port:       443,
		UUID:       "test-uuid",
		DestSNI:    "cdn.jsdelivr.net",
		PrivateKey: "privkey",
		ShortID:    "1234abcd",
		WARP: &model.ServerWARPConfig{
			Enabled:      true,
			Mode:         "wireguard",
			RouteMode:    "domains",
			Presets:      []string{"openai"},
			WGPrivateKey: "wg-priv",
			WGAddressV4:  "172.16.0.2/32",
		},
	})
	if err != nil {
		t.Fatalf("GenerateRealityConfigWithOptions failed: %v", err)
	}
	if !strings.Contains(cfgJSON, `"tag": "warp-out"`) || !strings.Contains(cfgJSON, `"domain:openai.com"`) {
		t.Fatalf("expected xray warp-out wireguard outbound and domain rule: %s", cfgJSON)
	}
}

