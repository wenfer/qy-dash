package xray

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"

	"github.com/google/uuid"
)

// RealityKeyPair represents an x25519 keypair for Reality
type RealityKeyPair struct {
	PrivateKey string // Base64 RawURLEncoding
	PublicKey  string // Base64 RawURLEncoding
}

// GenerateRealityKeyPair generates a compatible x25519 keypair
func GenerateRealityKeyPair() (*RealityKeyPair, error) {
	curve := ecdh.X25519()
	privKey, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("生成 x25519 私钥失败: %w", err)
	}

	pubKey := privKey.PublicKey()

	privB64 := base64.RawURLEncoding.EncodeToString(privKey.Bytes())
	pubB64 := base64.RawURLEncoding.EncodeToString(pubKey.Bytes())

	return &RealityKeyPair{
		PrivateKey: privB64,
		PublicKey:  pubB64,
	}, nil
}

// GenerateShortID generates an 8-character hex string for Reality shortId
func GenerateShortID() string {
	bytes := make([]byte, 4)
	if _, err := io.ReadFull(rand.Reader, bytes); err != nil {
		return "1234abcd"
	}
	return hex.EncodeToString(bytes)
}

// GenerateUUID generates a standard RFC4122 UUID v4
func GenerateUUID() string {
	return uuid.NewString()
}

// DerivePublicKeyFromPrivate derives the X25519 public key (Base64 RawURLEncoded) from a private key string
func DerivePublicKeyFromPrivate(privB64 string) (string, error) {
	var raw []byte
	var err error

	// Try common base64 decodings (RawURLEncoding, URLEncoding, StdEncoding, RawStdEncoding)
	encodings := []*base64.Encoding{
		base64.RawURLEncoding,
		base64.URLEncoding,
		base64.StdEncoding,
		base64.RawStdEncoding,
	}

	for _, enc := range encodings {
		raw, err = enc.DecodeString(privB64)
		if err == nil && len(raw) == 32 {
			break
		}
	}

	if len(raw) != 32 {
		return "", fmt.Errorf("私钥长度无效 (期望 32 字节, 解码得到 %d 字节)", len(raw))
	}

	curve := ecdh.X25519()
	privKey, err := curve.NewPrivateKey(raw)
	if err != nil {
		return "", fmt.Errorf("解析 x25519 私钥失败: %w", err)
	}

	return base64.RawURLEncoding.EncodeToString(privKey.PublicKey().Bytes()), nil
}

