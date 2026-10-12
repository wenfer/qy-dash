package xray

import (
	"context"
	"testing"
	"time"
)

func TestDecodeBase64Flexible(t *testing.T) {
	keyPair, err := GenerateRealityKeyPair()
	if err != nil {
		t.Fatalf("GenerateRealityKeyPair failed: %v", err)
	}

	decoded, err := decodeBase64Flexible(keyPair.PublicKey)
	if err != nil {
		t.Fatalf("decodeBase64Flexible failed: %v", err)
	}
	if len(decoded) != 32 {
		t.Fatalf("expected 32 bytes, got %d", len(decoded))
	}
}

func TestProbeVLESSReality_ValidationFailures(t *testing.T) {
	ctx := context.Background()

	// 1. Invalid UUID
	res1 := ProbeVLESSReality(ctx, VLESSRealityProbeParams{
		Host: "127.0.0.1",
		Port: 443,
		UUID: "invalid-uuid",
	})
	if res1.Success {
		t.Fatal("expected failure on invalid UUID")
	}

	// 2. Invalid PublicKey
	res2 := ProbeVLESSReality(ctx, VLESSRealityProbeParams{
		Host:      "127.0.0.1",
		Port:      443,
		UUID:      GenerateUUID(),
		PublicKey: "too-short",
	})
	if res2.Success {
		t.Fatal("expected failure on invalid PublicKey")
	}

	// 3. Port connection refused
	keyPair, _ := GenerateRealityKeyPair()
	res3 := ProbeVLESSReality(ctx, VLESSRealityProbeParams{
		Host:       "127.0.0.1",
		Port:       59999, // unopened local port
		UUID:       GenerateUUID(),
		PublicKey:  keyPair.PublicKey,
		ShortID:    "1234abcd",
		ServerName: "www.apple.com",
		Timeout:    500 * time.Millisecond,
	})
	if res3.Success {
		t.Fatal("expected connection refused failure on closed port")
	}
	if res3.Diagnosis == "" {
		t.Fatal("expected diagnostic message on connection failure")
	}
}
