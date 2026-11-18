package xray

import (
	"encoding/json"
	"strings"
	"testing"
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
		}
	}
	if !hasGeoIPBlock {
		t.Errorf("expected geoip:cn block rule in Xray config: %s", cfgJSON)
	}
	if !hasGeoSiteBlock {
		t.Errorf("expected geosite:cn block rule in Xray config: %s", cfgJSON)
	}
}
