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
