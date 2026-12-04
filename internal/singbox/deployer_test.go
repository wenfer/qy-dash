package singbox

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
)

func TestDeployPreservesExistingRealityAndHysteriaCredentials(t *testing.T) {
	cryptoService, err := config.NewCryptoService("singbox-preserve-test", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	privateEncrypted, _ := cryptoService.EncryptString("existing-private-key")
	passwordEncrypted, _ := cryptoService.EncryptString("existing-hy-password")
	reality := &model.XrayNode{
		ID: "reality-id", ServerID: "server-1", Protocol: model.ProtocolVLESSReality,
		Core: model.ProxyCoreXray, ListenPort: 24443, UUID: "existing-uuid",
		PublicKey: "existing-public-key", PrivateKeyEncrypted: privateEncrypted,
		ShortID: "abcd1234", ServerName: "www.yahoo.com", Domain: "node.example.com",
		CFRecordIDV4: "cf-v4", CFRecordIDV6: "cf-v6",
	}
	hysteria := &model.XrayNode{
		ID: "hysteria-id", ServerID: "server-1", Protocol: model.ProtocolHysteria2,
		Core: model.ProxyCoreSingBox, ListenPort: 34443, CredentialEncrypted: passwordEncrypted,
	}

	var scripts []string
	runner := func(script string) (string, error) {
		scripts = append(scripts, script)
		if strings.TrimSpace(script) == "uname -m" {
			return "x86_64", nil
		}
		if strings.Contains(script, "systemctl is-active sing-box") {
			return "active", nil
		}
		return "ok", nil
	}

	result, err := NewDeployOrchestrator().Deploy(context.Background(), DeployOptions{
		Server:         &model.Server{ID: "server-1", Name: "Tokyo", Host: "203.0.113.8"},
		RealityEnabled: true, HysteriaEnabled: true,
		RealityPort: 24443, HysteriaPort: 34443, DestSNI: "www.yahoo.com",
		Subdomain: "node.example.com", CryptoService: cryptoService, Runner: runner,
		ExistingReality: reality, ExistingHysteria: hysteria,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Nodes) != 2 {
		t.Fatalf("expected two nodes, got %d", len(result.Nodes))
	}
	gotReality, gotHysteria := result.Nodes[0], result.Nodes[1]
	if gotReality.ID != reality.ID || gotReality.UUID != reality.UUID || gotReality.PublicKey != reality.PublicKey || gotReality.ShortID != reality.ShortID {
		t.Fatalf("Reality identity changed during migration: %#v", gotReality)
	}
	if gotReality.CFRecordIDV4 != "cf-v4" || gotReality.CFRecordIDV6 != "cf-v6" {
		t.Fatalf("Cloudflare pointers were not preserved: %#v", gotReality)
	}
	if gotHysteria.ID != hysteria.ID {
		t.Fatalf("Hysteria identity changed during edit: %#v", gotHysteria)
	}
	password, err := cryptoService.DecryptString(gotHysteria.CredentialEncrypted)
	if err != nil || password != "existing-hy-password" {
		t.Fatalf("Hysteria password changed: %q, %v", password, err)
	}
	joined := strings.Join(scripts, "\n")
	if strings.Contains(joined, "systemctl start xray") {
		t.Fatal("clean installation must not restore a removed core")
	}
	for _, domain := range []string{"manual.example.net", ""} {
		t.Run("connection-domain-"+domain, func(t *testing.T) {
			result, err := NewDeployOrchestrator().Deploy(context.Background(), DeployOptions{
				Server:         &model.Server{ID: "server-1", Name: "Tokyo", Host: "203.0.113.8"},
				RealityEnabled: true, HysteriaEnabled: true, RealityPort: 24443, HysteriaPort: 34443,
				DestSNI: "www.yahoo.com", Subdomain: domain, CryptoService: cryptoService, Runner: runner,
				ExistingReality: reality, ExistingHysteria: hysteria,
			})
			if err != nil {
				t.Fatal(err)
			}
			wantHost := domain
			if wantHost == "" {
				wantHost = "203.0.113.8"
			}
			for _, link := range result.Links {
				u, err := url.Parse(link)
				if err != nil || u.Hostname() != wantHost {
					t.Fatalf("wrong connection host in %q: %v", link, err)
				}
			}
			if node := result.Nodes[0]; node.Domain != domain || node.CFRecordIDV4 != "" || node.CFRecordIDV6 != "" || node.ServerName != "www.yahoo.com" {
				t.Fatalf("connection domain must be independent from old DNS records and Reality SNI: %+v", node)
			}
		})
	}
}

func TestDeployRejectsSilentRealityCredentialRotation(t *testing.T) {
	cryptoService, err := config.NewCryptoService("singbox-invalid-existing", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewDeployOrchestrator().Deploy(context.Background(), DeployOptions{
		Server:         &model.Server{ID: "server-1", Host: "203.0.113.8"},
		RealityEnabled: true, RealityPort: 24443, DestSNI: "www.yahoo.com",
		CryptoService: cryptoService, Runner: func(string) (string, error) { return "", nil },
		ExistingReality: &model.XrayNode{UUID: "uuid-without-private-key"},
	})
	if err == nil || !strings.Contains(err.Error(), "拒绝静默轮换") {
		t.Fatalf("expected credential preservation failure, got %v", err)
	}
}

func TestCleanInstallFailureDoesNotRestoreRemovedXray(t *testing.T) {
	cryptoService, err := config.NewCryptoService("singbox-rollback-test", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	privateEncrypted, _ := cryptoService.EncryptString("existing-private-key")
	existing := &model.XrayNode{
		ServerID: "server-1", Protocol: model.ProtocolVLESSReality, Core: model.ProxyCoreXray,
		UUID: "existing-uuid", PublicKey: "existing-public-key", PrivateKeyEncrypted: privateEncrypted,
		ShortID: "abcd1234", ServerName: "www.yahoo.com",
	}
	var recoveryCalled bool
	runner := func(script string) (string, error) {
		if strings.TrimSpace(script) == "uname -m" {
			return "x86_64", nil
		}
		if strings.Contains(script, "QY_SYSTEMD") {
			return "simulated switch failure", errors.New("switch failed")
		}
		if strings.Contains(script, "systemctl enable xray") && strings.Contains(script, "systemctl start xray") {
			recoveryCalled = true
		}
		return "ok", nil
	}
	_, err = NewDeployOrchestrator().Deploy(context.Background(), DeployOptions{
		Server:         &model.Server{ID: "server-1", Host: "203.0.113.8"},
		RealityEnabled: true, HysteriaEnabled: true, RealityPort: 24443, HysteriaPort: 34443,
		DestSNI: "www.yahoo.com", CryptoService: cryptoService, Runner: runner, ExistingReality: existing,
	})
	if err == nil {
		t.Fatal("expected migration failure")
	}
	if recoveryCalled {
		t.Fatal("failed clean installation must not restart the removed Xray core")
	}
}

func TestDeployAnyTLSAndHysteriaPortHopping(t *testing.T) {
	cryptoService, err := config.NewCryptoService("singbox-tri-test", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var scripts []string
	runner := func(script string) (string, error) {
		scripts = append(scripts, script)
		if strings.TrimSpace(script) == "uname -m" {
			return "x86_64", nil
		}
		if strings.Contains(script, "systemctl is-active sing-box") {
			return "active", nil
		}
		return "ok", nil
	}
	res, err := NewDeployOrchestrator().Deploy(context.Background(), DeployOptions{
		Server:              &model.Server{ID: "srv-1", Name: "US-1", Host: "198.51.100.1"},
		RealityEnabled:      true,
		HysteriaEnabled:     true,
		AnyTLSEnabled:       true,
		RealityPort:         24443,
		HysteriaPort:        34443,
		AnyTLSPort:          44443,
		HysteriaPortHopping: "20000-20100",
		DestSNI:             "cdn.jsdelivr.net",
		CryptoService:       cryptoService,
		Runner:              runner,
	})
	if err != nil {
		t.Fatalf("tri-protocol deploy failed: %v", err)
	}
	if len(res.Nodes) != 3 {
		t.Fatalf("expected 3 nodes, got %d", len(res.Nodes))
	}
	hyNode := res.Nodes[1]
	anyNode := res.Nodes[2]
	if hyNode.PortHopping != "20000-20100" || !strings.Contains(hyNode.ShareLink, "mport=20000-20100") {
		t.Fatalf("unexpected hysteria2 port hopping node: %+v", hyNode)
	}
	if anyNode.Protocol != model.ProtocolAnyTLS || !strings.HasPrefix(anyNode.ShareLink, "anytls://") {
		t.Fatalf("unexpected anytls node: %+v", anyNode)
	}
	joined := strings.Join(scripts, "\n")
	if !strings.Contains(joined, "port-hop.sh") || !strings.Contains(joined, "ExecStartPre=/bin/sh /usr/local/etc/sing-box/port-hop.sh") {
		t.Fatalf("expected port-hop.sh setup and systemd ExecStartPre")
	}
}
