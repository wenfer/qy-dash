package config

import (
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

// TestExplicitSecretSkipsPersistence 确认指定 SECRET 时不依赖磁盘。
func TestExplicitSecretSkipsPersistence(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	c, err := NewCryptoService("fixed-secret", dir)
	if err != nil {
		t.Fatalf("指定 SECRET 时不应依赖磁盘: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "master.key")); err == nil {
		t.Fatal("指定 SECRET 时不应生成 master.key")
	}
	// 同一 SECRET 必须派生出同一把密钥
	enc, _ := c.EncryptString("x")
	c2, _ := NewCryptoService("fixed-secret", dir)
	plain, err := c2.DecryptString(enc)
	if err != nil || plain != "x" {
		t.Fatalf("相同 SECRET 应派生出相同密钥: %v %q", err, plain)
	}
}
