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

func TestNodeNameSyncDualProtocol(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "sync_dual_test.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	serverRepo := NewServerRepository(db)
	nodeRepo := NewNodeRepository(db)

	srv := &model.Server{
		ID:          "srv-dual-01",
		Name:        "racknerd",
		Host:        "5.6.7.8",
		CountryCode: "US",
		CountryName: "美国",
	}
	if err := serverRepo.Create(srv); err != nil {
		t.Fatalf("Create server failed: %v", err)
	}

	// 两个节点部署在同一服务器上（TCP Reality + UDP Hysteria2）
	nodeReality := &model.XrayNode{
		ID:         "node-reality-01",
		ServerID:   srv.ID,
		Protocol:   model.ProtocolVLESSReality,
		ListenPort: 443,
		ShareLink:  "vless://uuid1@5.6.7.8:443?security=reality#US-racknerd+%5BVLESS-REALITY%5D",
		IsRunning:  true,
	}
	nodeHy := &model.XrayNode{
		ID:         "node-hy-01",
		ServerID:   srv.ID,
		Protocol:   model.ProtocolHysteria2,
		ListenPort: 8443,
		ShareLink:  "hysteria2://pw1@5.6.7.8:8443?insecure=1#US-racknerd+%5BHYSTERIA2%5D",
		IsRunning:  true,
	}
	if err := nodeRepo.Create(nodeReality); err != nil {
		t.Fatalf("Create nodeReality failed: %v", err)
	}
	if err := nodeRepo.Create(nodeHy); err != nil {
		t.Fatalf("Create nodeHy failed: %v", err)
	}

	// 1. 改名时两个节点的协议后缀均完整保留
	srv.Name = "super-box"
	if err := serverRepo.Update(srv); err != nil {
		t.Fatalf("serverRepo.Update failed: %v", err)
	}

	nodes, err := nodeRepo.ListByServerID(srv.ID)
	if err != nil {
		t.Fatalf("ListByServerID failed: %v", err)
	}
	if len(nodes) != 2 {
		t.Fatalf("期望 2 个节点，实际 %d", len(nodes))
	}
	for _, n := range nodes {
		if n.Protocol == model.ProtocolVLESSReality {
			want := "vless://uuid1@5.6.7.8:443?security=reality#US-super-box+%5BVLESS-REALITY%5D"
			if n.ShareLink != want {
				t.Errorf("Reality node shareLink = %q, want %q", n.ShareLink, want)
			}
		} else if n.Protocol == model.ProtocolHysteria2 {
			want := "hysteria2://pw1@5.6.7.8:8443?insecure=1#US-super-box+%5BHYSTERIA2%5D"
			if n.ShareLink != want {
				t.Errorf("Hysteria2 node shareLink = %q, want %q", n.ShareLink, want)
			}
		}
	}

	// 2. 即使历史原因两个节点的链接后缀丢失（重名为 US-super-box），migrateNodeCountryPrefix 能自动恢复各自的协议后缀
	_, _ = db.Exec(`UPDATE xray_nodes SET share_link = 'vless://uuid1@5.6.7.8:443?security=reality#US-super-box' WHERE id = 'node-reality-01'`)
	_, _ = db.Exec(`UPDATE xray_nodes SET share_link = 'hysteria2://pw1@5.6.7.8:8443?insecure=1#US-super-box' WHERE id = 'node-hy-01'`)

	if err := migrateNodeCountryPrefix(db); err != nil {
		t.Fatalf("migrateNodeCountryPrefix failed: %v", err)
	}

	nodesRestored, _ := nodeRepo.ListByServerID(srv.ID)
	for _, n := range nodesRestored {
		if n.Protocol == model.ProtocolVLESSReality {
			want := "vless://uuid1@5.6.7.8:443?security=reality#US-super-box+%5BVLESS-REALITY%5D"
			if n.ShareLink != want {
				t.Errorf("Restored Reality node shareLink = %q, want %q", n.ShareLink, want)
			}
		} else if n.Protocol == model.ProtocolHysteria2 {
			want := "hysteria2://pw1@5.6.7.8:8443?insecure=1#US-super-box+%5BHYSTERIA2%5D"
			if n.ShareLink != want {
				t.Errorf("Restored Hysteria2 node shareLink = %q, want %q", n.ShareLink, want)
			}
		}
	}
}
