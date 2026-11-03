package store

import (
	"database/sql"
	"testing"

	"qy-dash/internal/model"
)

// seedServer 创建一台主机（xray_nodes 外键依赖 servers）。
func seedServer(t *testing.T, db *sql.DB, id string) {
	t.Helper()
	srvRepo := NewServerRepository(db)
	if err := srvRepo.Create(&model.Server{
		ID: id, Name: "主机-" + id, Host: "1.2.3.4", SSHPort: 22,
		AuthType: model.AuthTypePassword, SSHUser: "root",
		NetworkType: model.NetworkTypeDualStack, Status: model.ServerStatusOnline,
	}); err != nil {
		t.Fatalf("创建主机失败: %v", err)
	}
}

// TestInspectPathPreservesDeploymentAssets 复现 S-1 的触发路径并确认已修复：
//
//	旧实现：探测到远端配置 → 构造不完整 XrayNode → Upsert（全字段 UPDATE）
//	        → 私钥 / domain / cf_record_id 被零值覆盖
//	新实现：GetByServerID + UpdateRuntimeState（局部更新）→ 部署期资产原样保留
func TestInspectPathPreservesDeploymentAssets(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()
	nodeRepo := NewNodeRepository(db)
	seedServer(t, db, "srv-1")

	full := &model.XrayNode{
		ServerID:            "srv-1",
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		UUID:                "uuid-1",
		Flow:                "xtls-rprx-vision",
		ServerName:          "itunes.apple.com",
		PublicKey:           "pubkey",
		PrivateKeyEncrypted: []byte("ENCRYPTED-PRIVATE-KEY"),
		ShortID:             "ab12",
		Domain:              "hk.example.com",
		CFRecordIDV4:        "rec-v4",
		CFRecordIDV6:        "rec-v6",
		ShareLink:           "vless://uuid-1@hk.example.com:443#HK",
		IsRunning:           true,
		InstalledVersion:    "v1.8.24",
	}
	if err := nodeRepo.Create(full); err != nil {
		t.Fatalf("创建节点失败: %v", err)
	}

	// 模拟 handleXrayInspect 的修复后逻辑：先查后局部更新
	existing, err := nodeRepo.GetByServerID("srv-1")
	if err != nil || existing == nil {
		t.Fatalf("查询节点失败: %v", err)
	}
	if err := nodeRepo.UpdateRuntimeState(existing.ID, 443, "uuid-1", "xtls-rprx-vision",
		"itunes.apple.com", "pubkey", "ab12", "vless://uuid-1@hk.example.com:443#HK",
		true, "v1.8.24"); err != nil {
		t.Fatalf("局部更新失败: %v", err)
	}

	got, err := nodeRepo.GetByServerID("srv-1")
	if err != nil || got == nil {
		t.Fatalf("读取节点失败: %v", err)
	}
	if len(got.PrivateKeyEncrypted) == 0 {
		t.Fatalf("Reality 私钥被清空 —— 下次热修改会静默轮换密钥对，所有已分发的订阅链接失效")
	}
	if got.Domain == "" {
		t.Fatalf("domain 被清空 —— 节点退出 DDNS 管理，IP 漂移不再修复")
	}
	if got.CFRecordIDV4 == "" || got.CFRecordIDV6 == "" {
		t.Fatalf("cf_record_id 被清空: v4=%q v6=%q", got.CFRecordIDV4, got.CFRecordIDV6)
	}
}

// TestUpsertIfAbsentDoesNotOverwrite 确认只读探测路径在节点已存在时不做任何写入。
func TestUpsertIfAbsentDoesNotOverwrite(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()
	nodeRepo := NewNodeRepository(db)
	seedServer(t, db, "srv-3")

	existing := &model.XrayNode{
		ServerID: "srv-3", Protocol: model.ProtocolVLESSReality, ListenPort: 443,
		UUID: "uuid-3", ServerName: "itunes.apple.com", PublicKey: "pk",
		PrivateKeyEncrypted: []byte("KEY"), ShortID: "ab12",
		Domain: "hk.example.com", CFRecordIDV4: "v4", CFRecordIDV6: "v6",
	}
	if err := nodeRepo.Create(existing); err != nil {
		t.Fatal(err)
	}

	// 不完整结构体走 UpsertIfAbsent：节点已存在，应完全不写
	if err := nodeRepo.UpsertIfAbsent(&model.XrayNode{
		ServerID: "srv-3", Protocol: model.ProtocolVLESSReality, ListenPort: 9999,
	}); err != nil {
		t.Fatalf("UpsertIfAbsent 失败: %v", err)
	}

	got, _ := nodeRepo.GetByServerID("srv-3")
	if got.ListenPort != 443 {
		t.Fatalf("UpsertIfAbsent 覆盖了既有节点: port=%d", got.ListenPort)
	}
	if len(got.PrivateKeyEncrypted) == 0 || got.Domain != "hk.example.com" {
		t.Fatalf("UpsertIfAbsent 破坏了部署期资产")
	}
}

// TestUpdateRuntimeStatePreservesSecrets 验证局部更新方法不触碰敏感字段。
func TestUpdateRuntimeStatePreservesSecrets(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()

	nodeRepo := NewNodeRepository(db)
	seedServer(t, db, "srv-2")
	full := &model.XrayNode{
		ServerID:            "srv-2",
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          443,
		UUID:                "uuid-2",
		ServerName:          "itunes.apple.com",
		PublicKey:           "pubkey",
		PrivateKeyEncrypted: []byte("ENCRYPTED-PRIVATE-KEY"),
		ShortID:             "ab12",
		Domain:              "hk.example.com",
		CFRecordIDV4:        "rec-v4",
		CFRecordIDV6:        "rec-v6",
		ShareLink:           "vless://uuid-2@hk.example.com:443#HK",
	}
	if err := nodeRepo.Create(full); err != nil {
		t.Fatalf("创建节点失败: %v", err)
	}

	// 只更新运行期状态
	if err := nodeRepo.UpdateRuntimeState(full.ID, 8443, "uuid-2", "xtls-rprx-vision",
		"itunes.apple.com", "pubkey", "ab12", "vless://new@hk.example.com:8443#HK", true, "v1.8.25"); err != nil {
		t.Fatalf("局部更新失败: %v", err)
	}

	got, err := nodeRepo.GetByServerID("srv-2")
	if err != nil || got == nil {
		t.Fatalf("读取节点失败: %v", err)
	}
	// 运行期字段已更新
	if got.ListenPort != 8443 {
		t.Fatalf("端口未更新: %d", got.ListenPort)
	}
	if got.ShareLink == full.ShareLink {
		t.Fatalf("share_link 未更新")
	}
	if got.InstalledVersion != "v1.8.25" {
		t.Fatalf("installed_version 未更新: %q", got.InstalledVersion)
	}
	// 敏感字段必须原样保留
	if len(got.PrivateKeyEncrypted) == 0 {
		t.Fatalf("局部更新清空了私钥")
	}
	if got.Domain != "hk.example.com" {
		t.Fatalf("局部更新改动了 domain: %q", got.Domain)
	}
	if got.CFRecordIDV4 != "rec-v4" || got.CFRecordIDV6 != "rec-v6" {
		t.Fatalf("局部更新改动了 cf_record_id")
	}
}
