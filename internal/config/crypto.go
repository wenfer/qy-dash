package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// CryptoService provides AES-256-GCM encryption and decryption for sensitive data.
type CryptoService struct {
	key [32]byte
}

// NewCryptoService creates a new CryptoService.
// If secret is non-empty, a 32-byte key is derived via SHA-256.
// If secret is empty, it loads or generates a 32-byte random key stored in master.key.
// If customDir is specified, it prioritizes reading and saving master.key in that directory.
func NewCryptoService(secret string, customDir ...string) (*CryptoService, error) {
	var key [32]byte
	if secret != "" {
		key = sha256.Sum256([]byte(secret))
		return &CryptoService{key: key}, nil
	}

	var candidatePaths []string
	if len(customDir) > 0 && strings.TrimSpace(customDir[0]) != "" && customDir[0] != "." {
		candidatePaths = append(candidatePaths, filepath.Join(customDir[0], "master.key"))
	}

	if home, err := os.UserHomeDir(); err == nil {
		candidatePaths = append(candidatePaths, filepath.Join(home, ".qy-xray", "master.key"))
	}

	// 1. Check existing keys
	for _, p := range candidatePaths {
		if data, err := os.ReadFile(p); err == nil && len(data) == 32 {
			copy(key[:], data)
			return &CryptoService{key: key}, nil
		}
	}

	// 2. Generate a new 32-byte random key
	if _, err := io.ReadFull(rand.Reader, key[:]); err != nil {
		return nil, fmt.Errorf("生成随机加密密钥失败: %w", err)
	}

	// 3. Save to first available candidate directory
	//
	// 持久化失败必须显式报错，绝不能「返回只在内存里的密钥」那样静默降级：
	// 那样服务本次运行一切正常，但重启后会生成一把新密钥，
	// 此后所有已加密内容（Cloudflare Token、节点私钥、authKey、订阅 URL）
	// 永久无法解密，而用户拿不到任何提示——静默的数据丢失比启动失败危险得多。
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
		return &CryptoService{key: key}, nil
	}

	return nil, fmt.Errorf(
		"生成并持久化加密主密钥失败，已尝试: %s。"+
			"若继续以内存密钥运行，重启后所有已加密数据将永久无法解密；"+
			"请修复上述目录的写权限，或改用 SECRET 环境变量指定固定主密钥",
		strings.Join(writeErrs, "; "))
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
