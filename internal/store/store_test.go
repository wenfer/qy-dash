package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
)

func TestStoreFullFlow(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "qy-xray-store-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)
	t.Setenv("HOME", tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	crypto, err := config.NewCryptoService("test-passphrase-abc", tempDir)
	if err != nil {
		t.Fatalf("failed to create crypto: %v", err)
	}

	serverRepo := NewServerRepository(db)
	nodeRepo := NewNodeRepository(db)
	settingsRepo := NewSettingsRepository(db)

	// 1. Create Server
	rawPass := "SuperSecretRootPassword999!"
	encryptedPass, err := crypto.EncryptString(rawPass)
	if err != nil {
		t.Fatalf("failed to encrypt password: %v", err)
	}

	srv := &model.Server{
		Name:                   "HK-BGP-Test",
		Host:                   "1.2.3.4",
		SSHPort:                22,
		AuthType:               model.AuthTypePassword,
		SSHUser:                "root",
		SSHCredentialEncrypted: encryptedPass,
		NetworkType:            model.NetworkTypeDualStack,
		NATPortRange:           "",
		DetectedIPv4:           "1.2.3.4",
		DetectedIPv6:           "2400:cb00::1",
		Status:                 model.ServerStatusOnline,
		PingLatencyMs:          42,
	}

	if err := serverRepo.Create(srv); err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	if srv.ID == "" {
		t.Fatalf("expected server ID to be generated")
	}

	// 2. Read Server back
	fetched, err := serverRepo.GetByID(srv.ID)
	if err != nil {
		t.Fatalf("failed to get server: %v", err)
	}
	if fetched == nil {
		t.Fatalf("server not found")
	}
	if fetched.Name != srv.Name || fetched.Host != srv.Host || fetched.NetworkType != model.NetworkTypeDualStack {
		t.Fatalf("mismatched server fields: %+v", fetched)
	}

	decryptedPass, err := crypto.DecryptString(fetched.SSHCredentialEncrypted)
	if err != nil {
		t.Fatalf("failed to decrypt password: %v", err)
	}
	if decryptedPass != rawPass {
		t.Fatalf("expected password %q, got %q", rawPass, decryptedPass)
	}

	// 3. Create Xray Node associated with Server
	privKeyEnc, _ := crypto.EncryptString("test_private_key_xyz")
	now := time.Now()
	node := &model.XrayNode{
		ServerID:            srv.ID,
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		UUID:                "a8098c1a-f86e-11da-bd1a-00112444be1e",
		Flow:                "xtls-rprx-vision",
		ServerName:          "itunes.apple.com",
		PublicKey:           "test_public_key_123",
		PrivateKeyEncrypted: privKeyEnc,
		ShortID:             "1234abcd",
		Domain:              "hk.example.com",
		CFRecordIDV4:        "rec_v4_123",
		CFRecordIDV6:        "rec_v6_456",
		ShareLink:           "vless://...#HK-BGP-Test",
		IsRunning:           true,
		InstalledVersion:    "v1.8.24",
		LastDeployedAt:      &now,
	}

	if err := nodeRepo.Create(node); err != nil {
		t.Fatalf("failed to create node: %v", err)
	}

	fetchedNode, err := nodeRepo.GetByServerID(srv.ID)
	if err != nil || fetchedNode == nil {
		t.Fatalf("failed to fetch node by server id: %v", err)
	}
	if fetchedNode.ListenPort != 443 || fetchedNode.ServerName != "itunes.apple.com" {
		t.Fatalf("mismatched node data: %+v", fetchedNode)
	}

	// 4. Save & Get Cloudflare settings
	cfConfig := &model.CloudflareConfig{
		APIToken: "cf_token_1234567890",
		ZoneID:   "zone_id_abcdef",
		ZoneName: "example.com",
		Domain:   "example.com",
	}

	if err := settingsRepo.SaveCloudflare(cfConfig, crypto); err != nil {
		t.Fatalf("failed to save cf config: %v", err)
	}

	fetchedCF, err := settingsRepo.GetCloudflare(crypto)
	if err != nil {
		t.Fatalf("failed to get cf config: %v", err)
	}
	if fetchedCF.APIToken != cfConfig.APIToken || fetchedCF.ZoneID != cfConfig.ZoneID {
		t.Fatalf("mismatched cf config: %+v", fetchedCF)
	}

	// 5. Delete Server (cascades to node)
	if err := serverRepo.Delete(srv.ID); err != nil {
		t.Fatalf("failed to delete server: %v", err)
	}

	deletedNode, err := nodeRepo.GetByServerID(srv.ID)
	if err != nil {
		t.Fatalf("unexpected error after delete: %v", err)
	}
	if deletedNode != nil {
		t.Fatalf("expected node to be deleted via cascade")
	}
}
