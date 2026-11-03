package config

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// CryptoService provides AES-256-GCM encryption and decryption for sensitive data.
type CryptoService struct {
	key     [32]byte
	keyPath string // 实际读取或写入的 master.key 路径（内存模式为空）
	// primaryPath 本实例专属的 master.key 位置（候选列表首项）。纠正密钥时只写这里，
	// 不写家目录兜底的那份——理由见 adoptKey。
	primaryPath string
	secret      string // 初始化时传入的原始 secret
	hasConflict bool   // master.key 已存在且内容与 sha256(secret) 不一致
}

// NewCryptoService creates a new CryptoService. 密钥来源按以下优先级决定：
//
//  1. master.key（自定义目录优先，其次 ~/.qy-dash/master.key，兼容老版本 ~/.qy-xray/master.key）—— 唯一权威来源
//  2. SECRET 派生密钥 —— 仅当 master.key 尚不存在时使用，并立即落盘为 master.key
//
// 为什么是这个优先级（而非历史上的「SECRET 非空则用 SECRET、完全不读 master.key」）：
//
//	原逻辑下，SECRET 从空变为非空会让密钥来源静默切换。由于 authKey 读取失败会走
//	「重新生成并覆盖」分支（见 internal/server/server.go），一次误操作会同时导致：
//	全板 Agent 掉线 + Cloudflare Token 失效 + 节点 Reality 私钥读不出（进而静默
//	轮换密钥对使订阅链接全失效）。全程无任何报错，是典型的静默数据损坏。
//
//	改为「master.key 一旦存在即为唯一权威来源」后，SECRET 无论怎么改都不会影响
//	已加密数据；SECRET 的作用退化为「首次部署时指定一把确定性密钥」，避免多副本
//	部署时各自随机生成不同的 master.key 而互相解不开对方写入的数据。
//
// 注意：SECRET 变更在 master.key 已存在时会被忽略，仅输出告警（见 warnSecretIgnored）。
func NewCryptoService(secret string, customDir ...string) (*CryptoService, error) {
	var key [32]byte

	candidatePaths := masterKeyCandidates(customDir)

	// 1. 已存在的 master.key 优先 —— 这是唯一权威来源。
	for _, p := range candidatePaths {
		if data, err := os.ReadFile(p); err == nil && len(data) == 32 {
			copy(key[:], data)
			hasConflict := false
			if secret != "" {
				expected := sha256.Sum256([]byte(secret))
				if !bytes.Equal(key[:], expected[:]) {
					hasConflict = true
					// 不在此处盲目打印忽略告警，留待 ReconcileWithAuthKey
					// 判定数据库真实归属：若为旧部署升上来，此 master.key 可能是过期残留。
				}
			}
			return &CryptoService{
				key:         key,
				keyPath:     p,
				primaryPath: candidatePaths[0],
				secret:      secret,
				hasConflict: hasConflict,
			}, nil
		}
	}

	// 2. master.key 尚不存在：优先用 SECRET 派生一把确定性密钥。
	//
	//    这一步让 SECRET 从「随时可切换的开关」变成「仅首次生效的种子」，
	//    只要落盘为 master.key，此后 SECRET 再怎么变都不会影响到已加密数据。
	if secret != "" {
		key = sha256.Sum256([]byte(secret))
	} else if _, err := io.ReadFull(rand.Reader, key[:]); err != nil {
		return nil, fmt.Errorf("生成随机加密密钥失败: %w", err)
	}

	// 3. 持久化。
	//    - 若 secret 为空（随机密钥），持久化失败必须硬失败；否则重启即换钥匙导致数据永久不可解。
	//    - 若 secret 非空（确定性密钥），写入失败仅记录告警并退回内存运行，不会造成重启换钥匙。
	if len(candidatePaths) == 0 {
		if secret != "" {
			log.Printf("[加密] 警告: 未能确定 master.key 存放路径，将仅以环境变量 SECRET 派生的确定性密钥在内存中运行")
			return &CryptoService{key: key, keyPath: "", secret: secret, hasConflict: false}, nil
		}
		return nil, fmt.Errorf(
			"未指定加密主密钥（SECRET），且未能确定 master.key 的存放目录；" +
				"请设置 SECRET 环境变量，或确保 HOME 可写")
	}

	var writeErrs []string
	for _, p := range candidatePaths {
		dir := filepath.Dir(p)
		if err := os.MkdirAll(dir, 0700); err != nil {
			writeErrs = append(writeErrs, fmt.Sprintf("%s（创建目录失败: %v）", p, err))
			continue
		}
		if err := os.WriteFile(p, key[:], 0600); err != nil {
			writeErrs = append(writeErrs, fmt.Sprintf("%s（写入失败: %v）", p, err))
			continue
		}
		if secret != "" {
			log.Printf("[加密] SECRET 已用于派生初始主密钥，并固化到 %s；此后 SECRET 变更不再生效", p)
		}
		return &CryptoService{key: key, keyPath: p, secret: secret, hasConflict: false}, nil
	}

	if secret != "" {
		log.Printf("[加密] 警告: 无法持久化 master.key 到磁盘（%s），将仅以环境变量 SECRET 派生的确定性密钥在内存中运行", strings.Join(writeErrs, "; "))
		return &CryptoService{key: key, keyPath: "", secret: secret, hasConflict: false}, nil
	}

	return nil, fmt.Errorf(
		"生成并持久化加密主密钥失败，已尝试: %s。"+
			"若继续以内存密钥运行，重启后所有已加密数据将永久无法解密；"+
			"请修复上述目录的写权限，或改用 SECRET 环境变量指定固定主密钥",
		strings.Join(writeErrs, "; "))
}

// KeyPath 返回实际使用的 master.key 路径；若仅在内存中运行则返回空字符串。
func (c *CryptoService) KeyPath() string {
	return c.keyPath
}

// HasConflict 返回 master.key 是否与启动时传入的 SECRET 存在冲突（二者均存在但哈希不一致）。
func (c *CryptoService) HasConflict() bool {
	return c.hasConflict
}

// adoptKey 切换到调和裁决出的正确密钥，并尽力固化到本实例专属的 master.key。
//
// 两条约束，都是为了「绝不销毁密钥材料」：
//
//   - 只写 primaryPath，不写读到的那份。过期密钥可能来自 ~/.qy-xray/master.key
//     这个家目录兜底位置，而同机其它未设 SECRET 的实例（另一个数据目录的 qy-core、
//     不带 -db 的 qy-tui）可能正靠它解密自己的数据。primaryPath 在候选里排第一，
//     写在那里下次启动就会先被读到，家目录那份无需改动。
//   - 覆盖前先备份。「SECRET 能解开 authKey」只证明 authKey 归 SECRET 所有：
//     先无 SECRET 运行、后补 SECRET 的部署，旧逻辑下 authKey 解不开会被重新
//     生成，而其它字段原样留在库里——旧 master.key 是解开它们的唯一钥匙。
//     备份失败就不覆盖，只在内存中切换：下次启动会再走一遍同样的调和，结果不变。
func (c *CryptoService) adoptKey(newKey [32]byte) {
	c.key = newKey
	c.hasConflict = false
	if c.primaryPath == "" {
		log.Printf("[加密] 未能确定 master.key 存放位置，正确密钥仅在内存中生效；每次启动都会重新调和")
		return
	}
	backup, err := replaceKeyFile(c.primaryPath, newKey)
	if err != nil {
		log.Printf("[加密] 警告: 未能固化正确密钥到 %s（%v），本次仅在内存中生效；"+
			"每次启动都会重新调和，原文件未改动", c.primaryPath, err)
		return
	}
	c.keyPath = c.primaryPath
	if backup != "" {
		log.Printf("[加密] 正确密钥已写入 %s，原 master.key 已备份至 %s", c.primaryPath, backup)
	} else {
		log.Printf("[加密] 正确密钥已写入 %s", c.primaryPath)
	}
}

// replaceKeyFile 把 key 写入 path：已有内容先备份到同目录的 master.key.stale-*，
// 再经临时文件 + rename 原子替换。返回备份路径（原本无文件时为空）。
//
// 原子替换是因为这里覆盖的是唯一一份密钥材料：WriteFile 先截断再写，中途崩溃
// 会留下一个长度不对的 master.key，下次启动它会被当成不存在而跳过。
func replaceKeyFile(path string, key [32]byte) (string, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("创建目录失败: %w", err)
	}

	backup := ""
	old, err := os.ReadFile(path)
	switch {
	case err == nil && bytes.Equal(old, key[:]):
		return "", nil
	case err == nil:
		if backup, err = writeTempFile(dir, "master.key.stale-*", old); err != nil {
			return "", fmt.Errorf("备份原 master.key 失败: %w", err)
		}
	case !errors.Is(err, os.ErrNotExist):
		return "", fmt.Errorf("读取原 master.key 失败: %w", err)
	}

	tmp, err := writeTempFile(dir, ".master.key.tmp-*", key[:])
	if err != nil {
		return backup, err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return backup, err
	}
	return backup, nil
}

// writeTempFile 在 dir 下按 pattern 新建一个 0600 文件并落盘 data，返回其路径。
func writeTempFile(dir, pattern string, data []byte) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// ReconcileWithAuthKey 根据数据库中存储的 authKey 密文，在 master.key 与 SECRET 不一致时判定真正有效的密钥。
//
// 判定规则：
//  1. 若无冲突（!c.hasConflict）：
//     若 rawAuthKey 为有效密文（>=28 字节）但当前密钥无法解密，则直接报错拒绝启动（防止后续破坏数据）。
//  2. 若存在冲突（c.hasConflict）：
//     - 若当前 master.key 无法解开 rawAuthKey，而 SECRET 派生密钥能成功解开：
//     说明此部署为旧版本存量（曾以 SECRET 运行，磁盘上的 master.key 为过期残留）。
//     自动切换为 SECRET 派生密钥，并固化到本实例的 master.key（原文件先备份，见 adoptKey）。
//     - 若当前 master.key 能成功解开 rawAuthKey：
//     说明数据库确实由 master.key 加密，忽略 SECRET 并输出告警。
//     - 若两者均无法解开 rawAuthKey：
//     致命错误，拒绝启动以防止数据损坏。
func (c *CryptoService) ReconcileWithAuthKey(rawAuthKey []byte) error {
	// 数据库尚无 authKey 记录或为旧版本 32 字节明文时，无法通过密文裁决
	if len(rawAuthKey) == 0 || len(rawAuthKey) == 32 {
		if c.hasConflict {
			warnSecretIgnored(c.keyPath)
		}
		return nil
	}

	decMaster, errMaster := c.Decrypt(rawAuthKey)
	masterValid := (errMaster == nil && len(decMaster) == 32)

	if !c.hasConflict {
		// 无冲突场景：若存在密文却解不开，说明密钥与数据库不匹配，必须阻断
		if !masterValid {
			return fmt.Errorf("数据库中存在已加密的 authKey，但主密钥 (%s) 解密失败: %v；拒绝启动以防破坏数据", c.keyPath, errMaster)
		}
		return nil
	}

	// 存在冲突场景：测试 SECRET 派生密钥
	secretKey := sha256.Sum256([]byte(c.secret))
	secretSvc := &CryptoService{key: secretKey}
	decSecret, errSecret := secretSvc.Decrypt(rawAuthKey)
	secretValid := (errSecret == nil && len(decSecret) == 32)

	switch {
	case !masterValid && secretValid:
		log.Printf("\n"+
			"======================================================================\n"+
			"[加密] 检测到数据库由 SECRET 加密，而 master.key (%s) 已过期且无法解密。\n"+
			"[加密] 已改用 SECRET 派生密钥。\n"+
			"======================================================================\n", c.keyPath)
		c.adoptKey(secretKey)
		return nil

	case masterValid && !secretValid:
		warnSecretIgnored(c.keyPath)
		c.hasConflict = false
		return nil

	case masterValid && secretValid:
		c.hasConflict = false
		return nil

	default: // !masterValid && !secretValid
		return fmt.Errorf("主密钥严重冲突且均无法解密数据库: %s 与 SECRET 均无法解密现有的 authKey；拒绝启动以防止数据损坏", c.keyPath)
	}
}

// masterKeyCandidates 返回 master.key 的候选路径，自定义目录优先。
func masterKeyCandidates(customDir []string) []string {
	var paths []string
	if len(customDir) > 0 && strings.TrimSpace(customDir[0]) != "" && customDir[0] != "." {
		paths = append(paths, filepath.Join(customDir[0], "master.key"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".qy-dash", "master.key"))
		paths = append(paths, filepath.Join(home, ".qy-xray", "master.key"))
	}
	return paths
}

// warnSecretIgnored 在 master.key 已存在、但 SECRET 也非空且不一致时输出醒目告警。
func warnSecretIgnored(masterKeyPath string) {
	log.Printf(`
⚠️  ⚠️  ⚠️  SECURE KEY NOTICE  ⚠️  ⚠️  ⚠️

    SECRET 环境变量已被忽略 —— master.key 已存在且经数据库验证为唯一权威来源。
    主密钥文件: %s

    这是预期行为：master.key 一旦存在，SECRET 的任何变更都不再生效。
    这样设计是为了避免密钥来源被静默切换（会导致 authKey / Cloudflare Token /
    节点私钥 / 订阅 URL 全部永久无法解密）。

    SECRET 的作用现为「首次部署时指定一把确定性密钥」，仅在 master.key
    不存在时使用一次。若确实需要更换主密钥，必须走完整的密钥轮换流程。

`, masterKeyPath)
}

// Encrypt encrypts plain bytes using AES-256-GCM with a random 12-byte nonce.
// The output format is: [12-byte nonce] + [ciphertext] + [16-byte auth tag].
func (c *CryptoService) Encrypt(plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(c.key[:])
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}

	return gcm.Seal(nonce, nonce, plaintext, nil), nil
}

// EncryptString is a helper to encrypt a UTF-8 string.
func (c *CryptoService) EncryptString(plaintext string) ([]byte, error) {
	return c.Encrypt([]byte(plaintext))
}

// Decrypt decrypts AES-256-GCM ciphertext produced by Encrypt.
func (c *CryptoService) Decrypt(ciphertext []byte) ([]byte, error) {
	block, err := aes.NewCipher(c.key[:])
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, errors.New("密文数据长度不足，可能已损坏")
	}

	nonce, actualCiphertext := ciphertext[:nonceSize], ciphertext[nonceSize:]
	return gcm.Open(nil, nonce, actualCiphertext, nil)
}

// DecryptString is a helper to decrypt to a UTF-8 string.
func (c *CryptoService) DecryptString(ciphertext []byte) (string, error) {
	decrypted, err := c.Decrypt(ciphertext)
	if err != nil {
		return "", err
	}
	return string(decrypted), nil
}
