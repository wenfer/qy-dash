package xray

import (
	"strings"
	"testing"
)

func TestParseInbounds_Reality(t *testing.T) {
	kp, err := GenerateRealityKeyPair()
	if err != nil {
		t.Fatalf("failed to generate key pair: %v", err)
	}

	cfgJSON, err := GenerateRealityConfig(443, "11111111-2222-3333-4444-555555555555", "apple.com", kp.PrivateKey, "1234abcd")
	if err != nil {
		t.Fatalf("failed to generate reality config: %v", err)
	}

	inbounds, err := ParseInbounds(cfgJSON, "1.2.3.4", "Test-Node")
	if err != nil {
		t.Fatalf("failed to parse inbounds: %v", err)
	}

	if len(inbounds) != 1 {
		t.Fatalf("expected 1 inbound, got %d", len(inbounds))
	}

	ib := inbounds[0]
	if ib.Protocol != "vless" {
		t.Errorf("expected protocol vless, got %s", ib.Protocol)
	}
	if ib.Port != 443 {
		t.Errorf("expected port 443, got %d", ib.Port)
	}
	if ib.Security != "reality" {
		t.Errorf("expected security reality, got %s", ib.Security)
	}
	if ib.PublicKey != kp.PublicKey {
		t.Errorf("expected derived public key %s, got %s", kp.PublicKey, ib.PublicKey)
	}
	if !strings.HasPrefix(ib.ShareLink, "vless://11111111-2222-3333-4444-555555555555@1.2.3.4:443?") {
		t.Errorf("unexpected share link: %s", ib.ShareLink)
	}
	if !strings.Contains(ib.ShareLink, "pbk="+kp.PublicKey) {
		t.Errorf("share link missing public key: %s", ib.ShareLink)
	}
}

func TestParseInbounds_MultiProtocols(t *testing.T) {
	multiConfig := `{
		"inbounds": [
			{
				"tag": "vless-in",
				"port": 443,
				"protocol": "vless",
				"settings": {
					"clients": [{"id": "uuid-1", "flow": "xtls-rprx-vision"}]
				},
				"streamSettings": {
					"network": "tcp",
					"security": "tls",
					"tlsSettings": {"serverName": "vless.example.com"}
				}
			},
			{
				"tag": "vmess-in",
				"port": 8443,
				"protocol": "vmess",
				"settings": {
					"clients": [{"id": "uuid-2"}]
				},
				"streamSettings": {
					"network": "ws",
					"security": "none",
					"wsSettings": {"path": "/vmessws"}
				}
			},
			{
				"tag": "trojan-in",
				"port": 9443,
				"protocol": "trojan",
				"settings": {
					"clients": [{"password": "secret-pass"}]
				},
				"streamSettings": {
					"network": "tcp",
					"security": "tls",
					"tlsSettings": {"serverName": "trojan.example.com"}
				}
			},
			{
				"tag": "http-in",
				"port": 8080,
				"protocol": "http",
				"settings": {
					"accounts": [{"user": "httpuser", "pass": "httppass"}]
				}
			}
		]
	}`

	inbounds, err := ParseInbounds(multiConfig, "node.example.com", "MyMultiNode")
	if err != nil {
		t.Fatalf("failed to parse multi inbounds: %v", err)
	}

	if len(inbounds) != 4 {
		t.Fatalf("expected 4 inbounds, got %d", len(inbounds))
	}

	// 1. VLESS
	if inbounds[0].Protocol != "vless" || inbounds[0].Port != 443 {
		t.Errorf("inbound 0 unexpected: %+v", inbounds[0])
	}
	if !strings.HasPrefix(inbounds[0].ShareLink, "vless://uuid-1@node.example.com:443") {
		t.Errorf("inbound 0 link unexpected: %s", inbounds[0].ShareLink)
	}

	// 2. VMess
	if inbounds[1].Protocol != "vmess" || inbounds[1].Port != 8443 {
		t.Errorf("inbound 1 unexpected: %+v", inbounds[1])
	}
	if !strings.HasPrefix(inbounds[1].ShareLink, "vmess://") {
		t.Errorf("inbound 1 link unexpected: %s", inbounds[1].ShareLink)
	}

	// 3. Trojan
	if inbounds[2].Protocol != "trojan" || inbounds[2].Port != 9443 {
		t.Errorf("inbound 2 unexpected: %+v", inbounds[2])
	}
	if !strings.HasPrefix(inbounds[2].ShareLink, "trojan://secret-pass@node.example.com:9443") {
		t.Errorf("inbound 2 link unexpected: %s", inbounds[2].ShareLink)
	}

	// 4. HTTP
	if inbounds[3].Protocol != "http" || inbounds[3].Port != 8080 {
		t.Errorf("inbound 3 unexpected: %+v", inbounds[3])
	}
	if !strings.HasPrefix(inbounds[3].ShareLink, "http://httpuser:httppass@node.example.com:8080") {
		t.Errorf("inbound 3 link unexpected: %s", inbounds[3].ShareLink)
	}
}
