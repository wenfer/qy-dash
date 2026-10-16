package config

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
)

// ============================================================
// 主密钥调和（ReconcileWithAuthKey）回归测试
//
// 缺陷：「master.key 唯一权威」上线后，旧版本以 SECRET 运行的部署升级时，
// 若磁盘上残留一份过期 master.key（早期未设 SECRET 时生成——旧逻辑下
// SECRET 非空即用 sha256(SECRET)、完全不读 master.key，它就一直躺在那里），
// 新逻辑会选中这份过期密钥。结果是全部已加密数据解不开，而 NewServer
// 会把解不开的 authKey 当成「不存在」重新生成并覆盖——原密文永久丢失，
// 全程无报错。
//
// 修复：master.key 与 sha256(SECRET) 不一致时，以数据库里 authKey 密文的
// 实际解密结果裁决真正的密钥归属；裁决不出来就拒绝启动。
// ============================================================

// randomKey 生成一把随机 32 字节密钥，用来模拟「早期未设 SECRET 时生成的 master.key」。
func randomKey(t *testing.T) [32]byte {
	t.Helper()
	var k [32]byte
	if _, err := rand.Read(k[:]); err != nil {
		t.Fatal(err)
	}
	return k
}

func writeMasterKey(t *testing.T, dir string, key [32]byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "master.key"), key[:], 0600); err != nil {
		t.Fatal(err)
	}
}

func readMasterKey(t *testing.T, dir string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// sealAuthKey 用指定密钥加密一个 32 字节 authKey，返回落库的密文形态。
func sealAuthKey(t *testing.T, key [32]byte) []byte {
	t.Helper()
	authKey := make([]byte, 32)
	if _, err := rand.Read(authKey); err != nil {
		t.Fatal(err)
	}
	enc, err := (&CryptoService{key: key}).Encrypt(authKey)
	if err != nil {
		t.Fatal(err)
	}
	return enc
}

// TestReconcileRecoversFromStaleMasterKey 是本缺陷的核心回归：
// 过期 master.key + 旧版本以 SECRET 加密的数据 → 必须自动改用 SECRET 派生
// 密钥，并把正确的密钥固化回 master.key，下次启动不再冲突。
func TestReconcileRecoversFromStaleMasterKey(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()

	writeMasterKey(t, dir, randomKey(t))
	secretKey := sha256.Sum256([]byte("S"))
	authEnc := sealAuthKey(t, secretKey) // 旧版本写入的 authKey

	c, err := NewCryptoService("S", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !c.HasConflict() {
		t.Fatal("过期 master.key 与 sha256(SECRET) 不一致，应识别为冲突")
	}

	if err := c.ReconcileWithAuthKey(authEnc); err != nil {
		t.Fatalf("数据库可由 SECRET 解开时应自动纠正，而不是拒绝启动: %v", err)
	}
	if _, err := c.Decrypt(authEnc); err != nil {
		t.Fatalf("调和后旧版本写入的数据必须可解密，否则 authKey 会被覆盖: %v", err)
	}
	if !bytes.Equal(readMasterKey(t, dir), secretKey[:]) {
		t.Fatal("调和后 master.key 应被改写为 sha256(SECRET)，否则下次启动会重复冲突")
	}

	// 重启：master.key 已固化为正确密钥，不应再有冲突
	c2, err := NewCryptoService("S", dir)
	if err != nil {
		t.Fatal(err)
	}
	if c2.HasConflict() {
		t.Fatal("纠正后再次启动不应仍报冲突")
	}
	if err := c2.ReconcileWithAuthKey(authEnc); err != nil {
		t.Fatalf("纠正后再次启动应直接通过: %v", err)
	}
}

// TestReconcileKeepsMasterKeyThatOwnsTheData 是对照用例：master.key 由新版本
// 从 SECRET=A 固化而来、数据也由它加密，之后运维把 SECRET 改成 B。
// 此时 master.key 才是正确的那把，调和不得把它换掉。
func TestReconcileKeepsMasterKeyThatOwnsTheData(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()

	first, err := NewCryptoService("A", dir)
	if err != nil {
		t.Fatal(err)
	}
	authEnc := sealAuthKey(t, first.key)
	before := readMasterKey(t, dir)

	c, err := NewCryptoService("B", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !c.HasConflict() {
		t.Fatal("SECRET 改为 B 后应识别为冲突")
	}
	if err := c.ReconcileWithAuthKey(authEnc); err != nil {
		t.Fatalf("master.key 能解开数据时应保留它并启动: %v", err)
	}
	if c.key != first.key {
		t.Fatal("master.key 才是数据的真实密钥，调和不得切换到 SECRET=B")
	}
	if !bytes.Equal(readMasterKey(t, dir), before) {
		t.Fatal("master.key 不得被改写")
	}
}

// TestReconcileRefusesWhenNeitherKeyDecrypts 两把钥匙都解不开时必须拒绝启动，
// 且失败路径不得改动磁盘上的 master.key——留给人工排查的现场不能被破坏。
func TestReconcileRefusesWhenNeitherKeyDecrypts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()

	writeMasterKey(t, dir, randomKey(t))
	before := readMasterKey(t, dir)
	authEnc := sealAuthKey(t, randomKey(t)) // 第三把未知密钥加密

	c, err := NewCryptoService("S", dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ReconcileWithAuthKey(authEnc); err == nil {
		t.Fatal("master.key 与 SECRET 都解不开 authKey 时必须拒绝启动")
	}
	if !bytes.Equal(readMasterKey(t, dir), before) {
		t.Fatal("拒绝启动时不得改写 master.key")
	}
}

// TestReconcileRefusesUndecryptableWithoutConflict 没有冲突（未设 SECRET）但
// master.key 解不开现有密文时同样必须拒绝启动——否则 NewServer 会走进覆盖分支。
func TestReconcileRefusesUndecryptableWithoutConflict(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()

	writeMasterKey(t, dir, randomKey(t))
	authEnc := sealAuthKey(t, randomKey(t))

	c, err := NewCryptoService("", dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.HasConflict() {
		t.Fatal("未设 SECRET 时不存在冲突")
	}
	if err := c.ReconcileWithAuthKey(authEnc); err == nil {
		t.Fatal("当前密钥解不开现有 authKey 时必须拒绝启动")
	}
}

// TestReconcileWithoutCiphertextKeepsMasterKey 数据库里没有可供裁决的密文
// （全新库、或 v2.0.13 及更早的 32 字节明文 authKey）时，无从判断谁对，
// 只能保留 master.key 并放行——此时也没有会被破坏的加密数据。
func TestReconcileWithoutCiphertextKeepsMasterKey(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
	}{
		{"全新库无 authKey", nil},
		{"旧版本明文 authKey", bytes.Repeat([]byte{0x42}, 32)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			dir := t.TempDir()

			stale := randomKey(t)
			writeMasterKey(t, dir, stale)

			c, err := NewCryptoService("S", dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.ReconcileWithAuthKey(tc.raw); err != nil {
				t.Fatalf("没有密文可裁决时应放行: %v", err)
			}
			if c.key != stale {
				t.Fatal("没有裁决依据时应保留 master.key")
			}
			if !bytes.Equal(readMasterKey(t, dir), stale[:]) {
				t.Fatal("没有裁决依据时不得改写 master.key")
			}
		})
	}
}
