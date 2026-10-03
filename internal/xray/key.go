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
