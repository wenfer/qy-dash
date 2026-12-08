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

func TestServerRepository_ListOrder(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "qy-xray-server-order-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	serverRepo := NewServerRepository(db)

	// Insert 3 servers in sequence
	srv1 := &model.Server{
		Name:        "Server-First",
		Host:        "1.1.1.1",
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
	}
	srv2 := &model.Server{
		Name:        "Server-Second",
		Host:        "2.2.2.2",
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
	}
	srv3 := &model.Server{
		Name:        "Server-Third",
		Host:        "3.3.3.3",
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
	}

	if err := serverRepo.Create(srv1); err != nil {
		t.Fatalf("failed to create srv1: %v", err)
	}
	if err := serverRepo.Create(srv2); err != nil {
		t.Fatalf("failed to create srv2: %v", err)
	}
	if err := serverRepo.Create(srv3); err != nil {
		t.Fatalf("failed to create srv3: %v", err)
	}

	list, err := serverRepo.List()
	if err != nil {
		t.Fatalf("failed to list servers: %v", err)
	}

	if len(list) != 3 {
		t.Fatalf("expected 3 servers, got %d", len(list))
	}

	if list[0].Name != "Server-First" || list[1].Name != "Server-Second" || list[2].Name != "Server-Third" {
		t.Fatalf("servers not returned in addition order: got [%s, %s, %s]", list[0].Name, list[1].Name, list[2].Name)
	}

	// Test UpdateSortOrders: reorder to Third, First, Second
	if err := serverRepo.UpdateSortOrders([]string{srv3.ID, srv1.ID, srv2.ID}); err != nil {
		t.Fatalf("failed to update sort orders: %v", err)
	}

	reordered, err := serverRepo.List()
	if err != nil {
		t.Fatalf("failed to list reordered servers: %v", err)
	}
	if reordered[0].Name != "Server-Third" || reordered[1].Name != "Server-First" || reordered[2].Name != "Server-Second" {
		t.Fatalf("servers not returned in manual sort order: got [%s, %s, %s]", reordered[0].Name, reordered[1].Name, reordered[2].Name)
	}

	// Test new server created after manual ordering: should be appended to the end
	srv4 := &model.Server{
		Name:        "Server-Fourth",
		Host:        "4.4.4.4",
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
	}
	if err := serverRepo.Create(srv4); err != nil {
		t.Fatalf("failed to create srv4: %v", err)
	}
	afterAppend, err := serverRepo.List()
	if err != nil {
		t.Fatalf("failed to list servers after append: %v", err)
	}
	if len(afterAppend) != 4 {
		t.Fatalf("expected 4 servers, got %d", len(afterAppend))
	}
	if afterAppend[3].Name != "Server-Fourth" {
		t.Fatalf("expected newly created server at end, got %s", afterAppend[3].Name)
	}
}

func TestTrafficRepoMonthRangeAndWALForeignKeys(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "wal-fk-test.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	srvRepo := NewServerRepository(db)
	nodeRepo := NewNodeRepository(db)
	trafficRepo := NewTrafficRepository(db)

	srv1 := &model.Server{Name: "S1", Host: "1.1.1.1", AuthType: model.AuthTypeAgent, NetworkType: model.NetworkTypeIPv4Only}
	srv2 := &model.Server{Name: "S2", Host: "2.2.2.2", AuthType: model.AuthTypeAgent, NetworkType: model.NetworkTypeIPv4Only}
	if err := srvRepo.Create(srv1); err != nil {
		t.Fatal(err)
	}
	if err := srvRepo.Create(srv2); err != nil {
		t.Fatal(err)
	}

	if err := trafficRepo.RecordDeltas([]*model.DailyTrafficDelta{
		{ServerID: srv1.ID, Date: "2026-11-30", Sent: 100, Recv: 200},
		{ServerID: srv1.ID, Date: "2026-12-01", Sent: 300, Recv: 400},
		{ServerID: srv2.ID, Date: "2026-12-15", Sent: 500, Recv: 600},
		{ServerID: srv1.ID, Date: "2027-01-01", Sent: 700, Recv: 800},
	}); err != nil {
		t.Fatalf("AddBatch failed: %v", err)
	}

	sent, recv, err := trafficRepo.GetMonthTraffic("2026-12")
	if err != nil || sent != 800 || recv != 1000 {
		t.Fatalf("GetMonthTraffic(2026-12) mismatch: sent=%d recv=%d err=%v", sent, recv, err)
	}
	sSent, sRecv, err := trafficRepo.GetServerMonthTraffic(srv1.ID, "2026-12")
	if err != nil || sSent != 300 || sRecv != 400 {
		t.Fatalf("GetServerMonthTraffic(srv1, 2026-12) mismatch: sent=%d recv=%d err=%v", sSent, sRecv, err)
	}

	// Verify foreign_keys=ON works across pooled connections after concurrent reads
	if err := nodeRepo.Create(&model.XrayNode{
		ServerID:            srv1.ID,
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		PrivateKeyEncrypted: []byte("k"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := srvRepo.Delete(srv1.ID); err != nil {
		t.Fatalf("Delete server failed: %v", err)
	}
	nodes, err := nodeRepo.ListByServerID(srv1.ID)
	if err != nil || len(nodes) != 0 {
		t.Fatalf("expected ON DELETE CASCADE to remove xray_nodes on pooled WAL db, got len=%d err=%v", len(nodes), err)
	}
}
