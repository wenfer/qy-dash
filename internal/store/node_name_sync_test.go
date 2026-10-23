package store

import (
	"path/filepath"
	"testing"
	"time"

	"qy-xray/internal/model"
)

func TestNodeNameCountryPrefixSync(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "sync_test.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	serverRepo := NewServerRepository(db)
	nodeRepo := NewNodeRepository(db)

	// 1. 创建一台美国的 VPS
	srv := &model.Server{
		ID:          "srv-us-01",
		Name:        "dedirock",
		Host:        "1.2.3.4",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
		CountryCode: "US",
		CountryName: "美国",
	}
	if err := serverRepo.Create(srv); err != nil {
		t.Fatalf("Create server failed: %v", err)
	}

	// 2. 创建一个原先未带国家前缀的 Xray 节点
	oldShareLink := "vless://11111111-2222-3333-4444-555555555555@1.2.3.4:443?security=reality#dedirock"
	node := &model.XrayNode{
		ID:                  "node-us-01",
		ServerID:            srv.ID,
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		UUID:                "11111111-2222-3333-4444-555555555555",
		ServerName:          "itunes.apple.com",
		PublicKey:           "pubKey123",
		PrivateKeyEncrypted: []byte("privEnc"),
		ShortID:             "short1",
		ShareLink:           oldShareLink,
		IsRunning:           true,
	}
	if err := nodeRepo.Create(node); err != nil {
		t.Fatalf("Create node failed: %v", err)
	}

	// 3. 测试自动补全迁移逻辑 migrateNodeCountryPrefix
	if err := migrateNodeCountryPrefix(db); err != nil {
		t.Fatalf("migrateNodeCountryPrefix failed: %v", err)
	}

	gotNode, err := nodeRepo.GetByServerID(srv.ID)
	if err != nil {
		t.Fatalf("GetByServerID failed: %v", err)
	}
	wantShareLink := "vless://11111111-2222-3333-4444-555555555555@1.2.3.4:443?security=reality#US-dedirock"
	if gotNode.ShareLink != wantShareLink {
		t.Fatalf("migrateNodeCountryPrefix got %q, want %q", gotNode.ShareLink, wantShareLink)
	}

	// 4. 测试服务器改名时，节点 ShareLink 自动同步
	srv.Name = "super-vps"
	if err := serverRepo.Update(srv); err != nil {
		t.Fatalf("serverRepo.Update failed: %v", err)
	}

	gotNodeAfterRename, err := nodeRepo.GetByServerID(srv.ID)
	if err != nil {
		t.Fatalf("GetByServerID failed: %v", err)
	}
	wantRenameLink := "vless://11111111-2222-3333-4444-555555555555@1.2.3.4:443?security=reality#US-super-vps"
	if gotNodeAfterRename.ShareLink != wantRenameLink {
		t.Fatalf("rename got %q, want %q", gotNodeAfterRename.ShareLink, wantRenameLink)
	}

	// 5. 测试国家码更新（如 GeoIP 解析完成）时，节点 ShareLink 自动同步国家代码
	if err := serverRepo.UpdateGeo(srv.ID, "JP", "日本", "1.2.3.4", time.Now()); err != nil {
		t.Fatalf("UpdateGeo failed: %v", err)
	}

	gotNodeAfterGeo, err := nodeRepo.GetByServerID(srv.ID)
	if err != nil {
		t.Fatalf("GetByServerID failed: %v", err)
	}
	wantGeoLink := "vless://11111111-2222-3333-4444-555555555555@1.2.3.4:443?security=reality#JP-super-vps"
	if gotNodeAfterGeo.ShareLink != wantGeoLink {
		t.Fatalf("update geo got %q, want %q", gotNodeAfterGeo.ShareLink, wantGeoLink)
	}
}
