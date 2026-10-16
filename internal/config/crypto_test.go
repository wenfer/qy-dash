package config

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCryptoService(t *testing.T) {
	// 隔离 HOME：新逻辑下 SECRET 派生的密钥会落盘到 ~/.qy-xray/master.key，
	// 不隔离会污染开发机真实家目录，并让用例结果依赖本机是否已有密钥。
	t.Setenv("HOME", t.TempDir())

	crypto, err := NewCryptoService("test-secret-password-123")
	if err != nil {
		t.Fatalf("failed to create crypto service: %v", err)
	}

	testCases := []string{
		"root_password_123456",
		"-----BEGIN OPENSSH PRIVATE KEY-----\ntest\n-----END OPENSSH PRIVATE KEY-----",
		"cf_api_token_abc_xyz_7890",
		"",
	}

	for _, tc := range testCases {
		encrypted, err := crypto.EncryptString(tc)
		if err != nil {
			t.Fatalf("failed to encrypt %q: %v", tc, err)
		}

		if tc != "" && bytes.Equal(encrypted, []byte(tc)) {
			t.Fatalf("ciphertext must not match plaintext")
		}

		decrypted, err := crypto.DecryptString(encrypted)
		if err != nil {
			t.Fatalf("failed to decrypt %q: %v", tc, err)
		}

		if decrypted != tc {
			t.Fatalf("expected decrypted %q, got %q", tc, decrypted)
		}
	}

	// Tampered ciphertext should fail
	encrypted, err := crypto.EncryptString("secure data")
	if err != nil {
		t.Fatalf("failed to encrypt: %v", err)
	}
	encrypted[len(encrypted)-1] ^= 0xFF
	if _, err := crypto.DecryptString(encrypted); err == nil {
		t.Fatalf("expected error on tampered ciphertext, but got nil")
	}
}

func TestCryptoServiceCustomDir(t *testing.T) {
	// 隔离 HOME：防止候选路径读到主机 ~/.qy-xray/master.key 而跳过 tempDir 内生成
	t.Setenv("HOME", t.TempDir())
	tempDir := t.TempDir()

	// 1. First init: should generate master.key in tempDir
	c1, err := NewCryptoService("", tempDir)
	if err != nil {
		t.Fatalf("failed to create c1: %v", err)
	}

	keyPath := filepath.Join(tempDir, "master.key")
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("master.key 未在 tempDir 中生成: %v", err)
	}
	if info.Size() != 32 {
		t.Fatalf("master.key 大小应为 32 字节，实际 %d", info.Size())
	}

	enc, err := c1.EncryptString("my-secret-token")
	if err != nil {
		t.Fatalf("failed to encrypt: %v", err)
	}

	// 2. Second init: should reload the same master.key from tempDir
	c2, err := NewCryptoService("", tempDir)
	if err != nil {
		t.Fatalf("failed to create c2: %v", err)
	}

	dec, err := c2.DecryptString(enc)
	if err != nil {
		t.Fatalf("failed to decrypt with c2: %v", err)
	}
	if dec != "my-secret-token" {
		t.Fatalf("expected my-secret-token, got %s", dec)
	}
}
