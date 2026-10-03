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
)

// CryptoService provides AES-256-GCM encryption and decryption for sensitive data.
type CryptoService struct {
	key [32]byte
}

// NewCryptoService creates a new CryptoService.
// If secret is non-empty, a 32-byte key is derived via SHA-256.
// If secret is empty, it loads or generates a 32-byte random key stored in ~/.qy-xray/master.key.
func NewCryptoService(secret string) (*CryptoService, error) {
	var key [32]byte
	if secret != "" {
		key = sha256.Sum256([]byte(secret))
		return &CryptoService{key: key}, nil
	}

	// Load or create local master key
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("无法获取用户根目录: %w", err)
	}

	dir := filepath.Join(home, ".qy-xray")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("创建配置目录失败: %w", err)
	}

	keyPath := filepath.Join(dir, "master.key")
	if data, err := os.ReadFile(keyPath); err == nil && len(data) == 32 {
		copy(key[:], data)
		return &CryptoService{key: key}, nil
	}

	// Generate a new 32-byte random key
	if _, err := io.ReadFull(rand.Reader, key[:]); err != nil {
		return nil, fmt.Errorf("生成随机加密密钥失败: %w", err)
	}

	// Save with strict 0600 file permissions
	if err := os.WriteFile(keyPath, key[:], 0600); err != nil {
		return nil, fmt.Errorf("写入主密钥失败: %w", err)
	}

	return &CryptoService{key: key}, nil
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
