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
	for _, p := range candidatePaths {
		dir := filepath.Dir(p)
		if err := os.MkdirAll(dir, 0700); err == nil {
			if err := os.WriteFile(p, key[:], 0600); err == nil {
				return &CryptoService{key: key}, nil
			}
		}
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
