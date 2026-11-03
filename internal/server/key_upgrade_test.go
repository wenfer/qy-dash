package server

import (
	"bytes"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/probe"
	"qy-dash/internal/store"
)

// ============================================================
// 主密钥升级回归测试（端到端）
//
// 缺陷：旧版本「SECRET 非空即用 sha256(SECRET)、完全不读 master.key」。
// 一个早期未设 SECRET 部署过、之后才补上 SECRET 的实例，磁盘上会残留一份
// 过期 master.key，而全部数据都是用 sha256(SECRET) 加密的。升级到
// 「master.key 唯一权威」后：
//
//  1. 新逻辑选中过期 master.key，所有密文解不开
//  2. NewServer 把解不开的 authKey 当成「不存在」，重新生成并覆盖——
//     原密文永久丢失，删掉 master.key 换回正确密钥也找不回来
//
// 爆炸半径：全部登录 Token 失效、Cloudflare Token 读出为空（GetCloudflare
// 对解密失败静默返回空串）、节点私钥读不出，全程无报错。
//
// 这里按 cmd/qy-core/main.go 的真实启动顺序走一遍：
// NewCryptoService → InitDB → ReconcileWithAuthKey → NewServer。
// main 本身无法单测，bootLikeMain 与它的顺序必须保持一致。
// ============================================================

// bootLikeMain 按 cmd/qy-core/main.go 的顺序完成一次启动，返回 Server、本次使用的
// 加密服务与关闭数据库的函数——模拟重启前必须先关掉上一次的连接。
func bootLikeMain(t *testing.T, secret, dataDir string) (*Server, *config.CryptoService, func()) {
	t.Helper()

	crypto, err := config.NewCryptoService(secret, dataDir)
	if err != nil {
		t.Fatalf("初始化加密模块失败: %v", err)
	}
	db, err := store.InitDB(filepath.Join(dataDir, "qy-xray.db"))
	if err != nil {
		t.Fatalf("初始化数据库失败: %v", err)
	}
	shutdown := func() { db.Close() }

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)

	rawAuthKey, err := settingsRepo.Get(model.SettingKeyAuthKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := crypto.ReconcileWithAuthKey(rawAuthKey); err != nil {
		t.Fatalf("密钥调和拒绝启动: %v", err)
	}

	probeMgr := probe.NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)
	srv := NewServer(Config{ListenAddr: ":0"}, db, serverRepo, nodeRepo, settingsRepo, crypto, probeMgr)
	return srv, crypto, shutdown
}

// TestUpgradeWithStaleMasterKeyPreservesData 锁定升级路径：过期 master.key 不得
// 让旧版本以 SECRET 加密的数据失效，authKey 不得被重新生成。
func TestUpgradeWithStaleMasterKeyPreservesData(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dataDir := t.TempDir()
	const secret = "prod-secret"

	// 1. 早期未设 SECRET 时生成的 master.key，此后再没被读过
	stale := make([]byte, 32)
	if _, err := rand.Read(stale); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "master.key"), stale, 0600); err != nil {
		t.Fatal(err)
	}

	// 2. 旧版本以 SECRET 运行期间写入的数据。
	//    旧逻辑的密钥就是 sha256(SECRET)；在一个没有 master.key 的目录里用同一
	//    SECRET 初始化，新逻辑派生出的正是这把钥匙，借此模拟旧版本的写入。
	oldCrypto, err := config.NewCryptoService(secret, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.InitDB(filepath.Join(dataDir, "qy-xray.db"))
	if err != nil {
		t.Fatal(err)
	}
	settingsRepo := store.NewSettingsRepository(db)
	origAuthKey := bytes.Repeat([]byte{0xAB}, 32)
	if err := settingsRepo.SetString(oldCrypto, model.SettingKeyAuthKey, string(origAuthKey)); err != nil {
		t.Fatal(err)
	}
	if err := settingsRepo.SaveCloudflare(&model.CloudflareConfig{
		APIToken: "cf-token-xyz", ZoneID: "zone-1", ZoneName: "example.com", Domain: "a.example.com",
	}, oldCrypto); err != nil {
		t.Fatal(err)
	}
	authEncBefore, err := settingsRepo.Get(model.SettingKeyAuthKey)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	// 3. 升级后首次启动
	srv, crypto, shutdown := bootLikeMain(t, secret, dataDir)

	if !bytes.Equal(srv.authKey, origAuthKey) {
		t.Fatal("升级后 authKey 被重新生成：所有登录 Token 失效，且原值永久丢失")
	}
	authEncAfter, err := srv.settingsRepo.Get(model.SettingKeyAuthKey)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(authEncBefore, authEncAfter) {
		t.Fatal("升级后 authKey 密文被覆写，换回正确密钥也无法恢复")
	}
	cf, err := srv.settingsRepo.GetCloudflare(crypto)
	if err != nil {
		t.Fatal(err)
	}
	// GetCloudflare 对解密失败静默返回空串，所以必须比对具体值
	if cf.APIToken != "cf-token-xyz" {
		t.Fatalf("升级后 Cloudflare Token 读不出（实际 %q）——用户只会看到 Token 被清空", cf.APIToken)
	}

	// 4. 再次重启：master.key 已被纠正，必须稳定沿用同一把钥匙
	shutdown()
	srv2, _, shutdown2 := bootLikeMain(t, secret, dataDir)
	defer shutdown2()
	if !bytes.Equal(srv2.authKey, origAuthKey) {
		t.Fatal("纠正后再次重启 authKey 发生变化")
	}
}
