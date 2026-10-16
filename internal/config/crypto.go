package config

import (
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
	key [32]byte
}

// NewCryptoService creates a new CryptoService. 密钥来源按以下优先级决定：
//
//  1. master.key（自定义目录优先，其次 ~/.qy-xray/master.key）—— 唯一权威来源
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
			if secret != "" {
				warnSecretIgnored(p)
			}
			return &CryptoService{key: key}, nil
		}
	}

	// 2. master.key 尚不存在：优先用 SECRET 派生一把确定性密钥。
	//
	//    这一步让 SECRET 从「随时可切换的开关」变成「仅首次生效的种子」，
	//    正是消除风险 1 根本原因的关键：只要落盘为 master.key，
	//    此后 SECRET 再怎么变都不会影响到已加密数据。
	//
	//    对存量环境这是无损的：此前用 SECRET 运行的部署本就没有 master.key，
	//    升级后由同一个 SECRET 派生出同一把钥匙并落盘，数据照常可解。
	if secret != "" {
		key = sha256.Sum256([]byte(secret))
	} else if _, err := io.ReadFull(rand.Reader, key[:]); err != nil {
		return nil, fmt.Errorf("生成随机加密密钥失败: %w", err)
	}

	// 3. 持久化。失败必须显式报错，绝不能「返回只在内存里的密钥」那样静默降级：
	//    那样服务本次运行一切正常，但重启后会生成一把新密钥，
	//    此后所有已加密内容（Cloudflare Token、节点私钥、authKey、订阅 URL）
	//    永久无法解密，而用户拿不到任何提示 —— 静默的数据丢失比启动失败危险得多。
	if len(candidatePaths) == 0 {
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
		return &CryptoService{key: key}, nil
	}

	return nil, fmt.Errorf(
		"生成并持久化加密主密钥失败，已尝试: %s。"+
			"若继续以内存密钥运行，重启后所有已加密数据将永久无法解密；"+
			"请修复上述目录的写权限，或改用 SECRET 环境变量指定固定主密钥",
		strings.Join(writeErrs, "; "))
}

// masterKeyCandidates 返回 master.key 的候选路径，自定义目录优先。
func masterKeyCandidates(customDir []string) []string {
	var paths []string
	if len(customDir) > 0 && strings.TrimSpace(customDir[0]) != "" && customDir[0] != "." {
		paths = append(paths, filepath.Join(customDir[0], "master.key"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".qy-xray", "master.key"))
	}
	return paths
}

// warnSecretIgnored 在 master.key 已存在、但 SECRET 也非空时输出醒目告警。
//
// 不拒绝启动 —— 新逻辑下 master.key 已是唯一权威来源，忽略 SECRET 是预期行为。
// 但用户很可能以为「刚改的 SECRET 已生效」，这个预期落差必须显式告知，
// 否则会排查很久为什么改了 SECRET 却毫无变化。
func warnSecretIgnored(masterKeyPath string) {
	log.Printf(`
⚠️  ⚠️  ⚠️  SECURE KEY NOTICE  ⚠️  ⚠️  ⚠️

    SECRET 环境变量已被忽略 —— master.key 已存在且为唯一权威来源。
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
