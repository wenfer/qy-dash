package config

import (
	"bytes"
	"crypto/sha256"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// ============================================================
// master.key 持久化失败的回归测试
//
// 修复前：所有候选目录都写失败时，函数静默返回一个「只在内存里」的密钥——
// 服务本次运行一切正常，但重启后会生成新密钥，此后所有已加密内容
// （Cloudflare Token、节点私钥、authKey、订阅 URL）永久无法解密，
// 且用户拿不到任何提示。静默的数据丢失比启动失败危险得多。
// ============================================================

// TestKeyMustBePersistedOrFail 确认无法持久化时必须报错，而不是静默降级。
func TestKeyMustBePersistedOrFail(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		// root 会绕过目录权限，chmod 拦不住
		t.Skip("需要非 root 环境才能验证目录写权限")
	}

	// 造一个真实存在的只读目录
	readOnly := filepath.Join(t.TempDir(), "readonly")
	if err := os.Mkdir(readOnly, 0500); err != nil {
		t.Fatalf("创建只读目录失败: %v", err)
	}
	// 清理阶段恢复权限，否则临时目录无法删除
	t.Cleanup(func() { _ = os.Chmod(readOnly, 0700) })

	// 把 HOME 也指到只读目录，确保没有任何候选路径可写
	t.Setenv("HOME", readOnly)

	svc, err := NewCryptoService("", readOnly)
	if err == nil {
		t.Fatalf("无法持久化 master.key 时应返回错误，却静默成功（重启即数据永久丢失）")
	}
	if svc != nil {
		t.Fatal("失败时不应返回可用的 CryptoService")
	}

	// 错误信息必须可操作：说明后果 + 给出解决方案
	msg := err.Error()
	mustContain := []string{"master.key", "重启", "SECRET"}
	for _, want := range mustContain {
		if !strings.Contains(msg, want) {
			t.Fatalf("错误信息缺少 %q，实际: %s", want, msg)
		}
	}
	// 应列出尝试过的路径，便于定位权限问题
	if !strings.Contains(msg, readOnly) {
		t.Fatalf("错误信息未包含尝试过的路径: %s", msg)
	}
}

// TestKeyReusedWithinSameDir 确认同一目录重建时复用既有密钥。
//
// 已知限制（不在本次修复范围）：密钥写入 customDir/master.key，
// 而 HOME 回退候选是 ~/.qy-xray/master.key——两者是不同路径。
// 因此**移动数据库目录**后新 customDir 里没有密钥、HOME 回退也找不到，
// 会生成新密钥导致旧数据不可解。规避方式：显式设置 SECRET 环境变量
// （派生固定密钥，与目录无关），或迁移时一并复制 master.key。
func TestKeyReusedWithinSameDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())

	first, err := NewCryptoService("", dir)
	if err != nil {
		t.Fatalf("首次创建失败: %v", err)
	}
	enc, err := first.EncryptString("同一目录复用")
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewCryptoService("", dir)
	if err != nil {
		t.Fatalf("二次创建失败: %v", err)
	}
	plain, err := second.DecryptString(enc)
	if err != nil || plain != "同一目录复用" {
		t.Fatalf("同目录未复用密钥: %v %q", err, plain)
	}
}

// TestKeyPersistedSuccessfully 确认正常路径下密钥确实落盘且可复用。
func TestKeyPersistedSuccessfully(t *testing.T) {
	dir := t.TempDir()
	// 隔离 HOME：否则开发机上的 ~/.qy-xray/master.key 会让用例依赖本机状态。
	// 注意这不是测试缺陷而是真实语义——任一候选路径已有密钥就会被复用，
	// 因为别处加密的数据必须用同一把钥匙解开。
	t.Setenv("HOME", t.TempDir())

	c1, err := NewCryptoService("", dir)
	if err != nil {
		t.Fatalf("正常路径不应报错: %v", err)
	}
	keyPath := filepath.Join(dir, "master.key")
	if _, err := os.Stat(keyPath); err != nil {
		t.Fatalf("master.key 未落盘: %v", err)
	}
	// 权限必须是 0600
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("master.key 权限应为 0600，实际 %o", perm)
	}

	// 重启后应读到同一把密钥 → 之前加密的数据仍可解密
	ciphertext, err := c1.EncryptString("机密数据")
	if err != nil {
		t.Fatal(err)
	}
	c2, err := NewCryptoService("", dir)
	if err != nil {
		t.Fatalf("重启读取密钥失败: %v", err)
	}
	plain, err := c2.DecryptString(ciphertext)
	if err != nil {
		t.Fatalf("重启后无法解密旧数据: %v", err)
	}
	if plain != "机密数据" {
		t.Fatalf("解密结果错误: %q", plain)
	}
}

// TestMasterKeyAlwaysWins 是风险 1 的核心回归测试：
//
// master.key 一旦存在，SECRET 的任何变更都不得影响密钥。
// 修复前 SECRET 非空即硬切换且完全不读 master.key——中途给 SECRET 赋值
// 等于换钥匙，此前用它加密的全部数据（authKey / Cloudflare Token /
// 节点私钥 / 订阅 URL）永久无法解密，且全程无报错。
func TestMasterKeyAlwaysWins(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())

	// 首次部署：SECRET=A 派生初始密钥并落盘
	c1, err := NewCryptoService("A", dir)
	if err != nil {
		t.Fatalf("首次创建失败: %v", err)
	}
	enc, err := c1.EncryptString("云端 Token")
	if err != nil {
		t.Fatal(err)
	}

	// 运维中途把 SECRET 改成了 B（真实事故场景）
	c2, err := NewCryptoService("B", dir)
	if err != nil {
		t.Fatalf("SECRET 变更后创建失败: %v", err)
	}
	if c1.key != c2.key {
		t.Fatal("master.key 存在时 SECRET 变更不得影响密钥（否则已加密数据全部解不开）")
	}

	// 旧数据必须仍可解密
	plain, err := c2.DecryptString(enc)
	if err != nil || plain != "云端 Token" {
		t.Fatalf("SECRET 变更后旧密文必须仍可解密: %v %q", err, plain)
	}

	// master.key 内容不得被改写
	data, err := os.ReadFile(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 32 {
		t.Fatalf("master.key 应保持 32 字节，实际 %d", len(data))
	}
}

// TestExplicitSecretSkipsPersistence 确认指定 SECRET 时若无任何可写目录（如只读文件系统），
// 系统优雅降级为在内存中使用确定性密钥运行（跳过持久化而不硬失败），
// 区别于无 SECRET（随机密钥）时的硬失败阻断。
func TestExplicitSecretSkipsPersistence(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("需要非 root 环境才能验证目录写权限")
	}

	readOnly := filepath.Join(t.TempDir(), "readonly")
	if err := os.Mkdir(readOnly, 0500); err != nil {
		t.Fatalf("创建只读目录失败: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(readOnly, 0700) })
	t.Setenv("HOME", readOnly)

	// 关键断言：有 SECRET 时，写失败不阻断启动，跳过 master.key 持久化在内存中正常工作
	svc, err := NewCryptoService("readonly-fallback-secret", readOnly)
	if err != nil {
		t.Fatalf("指定 SECRET 时即使目录只读也不应硬失败: %v", err)
	}
	if svc == nil {
		t.Fatal("应返回内存中可用的 CryptoService")
	}
	if svc.KeyPath() != "" {
		t.Fatalf("跳过落盘时 KeyPath 应为空，实际: %s", svc.KeyPath())
	}

	// 密文加解密功能完备
	enc, err := svc.EncryptString("test-payload")
	if err != nil {
		t.Fatal(err)
	}
	dec, err := svc.DecryptString(enc)
	if err != nil || dec != "test-payload" {
		t.Fatalf("内存密钥解密失败: %v, got %q", err, dec)
	}
}

// TestSecretSeedsMasterKey 确认指定 SECRET 在可写目录下的持久化与权威一致性：
// 1. 首次部署：由 SECRET 派生密钥并固化为 master.key；
// 2. 写入的 master.key 内容严格等于 sha256(SECRET)；
// 3. master.key 建立后成为唯一权威来源。
func TestSecretSeedsMasterKey(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())

	// 首次部署：指定 SECRET 派生密钥并落盘
	c, err := NewCryptoService("fixed-secret", dir)
	if err != nil {
		t.Fatalf("指定 SECRET 时不应报错: %v", err)
	}

	keyPath := filepath.Join(dir, "master.key")
	data, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("新语义下 SECRET 派生的初始密钥必须持久化为 master.key: %v", err)
	}
	if len(data) != 32 {
		t.Fatalf("master.key 长度应为 32 字节，实际 %d", len(data))
	}
	expected := sha256.Sum256([]byte("fixed-secret"))
	if !bytes.Equal(data, expected[:]) {
		t.Fatalf("master.key 内容应为 sha256(SECRET)，实际不匹配")
	}

	enc, err := c.EncryptString("secret-payload")
	if err != nil {
		t.Fatal(err)
	}

	// 二次启动：即使传入不同 SECRET，也必须复用已有 master.key
	c2, err := NewCryptoService("different-secret", dir)
	if err != nil {
		t.Fatalf("二次启动失败: %v", err)
	}
	plain, err := c2.DecryptString(enc)
	if err != nil || plain != "secret-payload" {
		t.Fatalf("master.key 存在时应忽略新 SECRET 并保持旧密钥有效: %v %q", err, plain)
	}
}

// TestSecretMatchingMasterKeyProducesNoConflict 验证推荐部署方式（docker-compose 稳态部署）：
// 当 master.key 内容恰等于 sha256(SECRET) 时，二者一致，不得标记冲突（避免产生告警疲劳）。
func TestSecretMatchingMasterKeyProducesNoConflict(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())

	// 首次创建
	c1, err := NewCryptoService("matching-secret", dir)
	if err != nil {
		t.Fatal(err)
	}
	if c1.HasConflict() {
		t.Fatal("初次创建不应有冲突")
	}

	// 二次启动，带相同 SECRET
	c2, err := NewCryptoService("matching-secret", dir)
	if err != nil {
		t.Fatal(err)
	}
	if c2.HasConflict() {
		t.Fatal("SECRET 与 master.key 一致时不应标记冲突（避免每次启动都报警）")
	}
}

// TestSecretDeterministicAcrossDirs 确认 SECRET 是确定性种子：
// 相同 SECRET 在不同数据目录应派生出相同密钥——多副本/多节点部署时，
// 各副本必须固化出相同的 master.key，否则互相解不开对方写入的数据。
func TestSecretDeterministicAcrossDirs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir1, dir2 := t.TempDir(), t.TempDir()

	c1, err := NewCryptoService("same-seed", dir1)
	if err != nil {
		t.Fatalf("dir1 创建失败: %v", err)
	}
	c2, err := NewCryptoService("same-seed", dir2)
	if err != nil {
		t.Fatalf("dir2 创建失败: %v", err)
	}
	if c1.key != c2.key {
		t.Fatal("相同 SECRET 在不同目录应派生出相同密钥（多副本部署的前提）")
	}

	// 落盘的两份 master.key 内容也应一致
	d1, err := os.ReadFile(filepath.Join(dir1, "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	d2, err := os.ReadFile(filepath.Join(dir2, "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	if string(d1) != string(d2) {
		t.Fatal("相同 SECRET 派生并落盘的 master.key 应逐字节一致")
	}
}
