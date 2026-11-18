package server

import (
	"strings"
	"testing"

	"qy-dash/internal/model"
	"qy-dash/internal/xray"
)

// TestValidateRealityIdentity 覆盖导致 "REALITY: processed invalid connection" 的三类错配：
// 私钥与公钥不成对、short-id 分叉、SNI 分叉。任何一项不一致都必须在覆盖线上配置前拦截。
func TestValidateRealityIdentity(t *testing.T) {
	kp, err := xray.GenerateRealityKeyPair()
	if err != nil {
		t.Fatalf("生成密钥对失败: %v", err)
	}
	node := &model.XrayNode{
		ID:         "node-01-nosla-reality",
		PublicKey:  kp.PublicKey,
		ShortID:    "73ac83c1",
		ServerName: "cdn.jsdelivr.net",
	}
	good := map[string]string{"pbk": kp.PublicKey, "sid": "73ac83c1", "sni": "cdn.jsdelivr.net"}

	if err := validateRealityIdentity(node, kp.PrivateKey, good); err != nil {
		t.Fatalf("一致的凭据应通过校验，实际: %v", err)
	}

	t.Run("keypair mismatch", func(t *testing.T) {
		other, _ := xray.GenerateRealityKeyPair()
		if err := validateRealityIdentity(node, other.PrivateKey, good); err == nil {
			t.Fatal("私钥与订阅公钥不成对时必须拒绝")
		} else if !strings.Contains(err.Error(), "不匹配") {
			t.Errorf("错误信息应说明不匹配，实际: %v", err)
		}
	})

	t.Run("recorded public key mismatch", func(t *testing.T) {
		badNode := *node
		other, _ := xray.GenerateRealityKeyPair()
		badNode.PublicKey = other.PublicKey
		if err := validateRealityIdentity(&badNode, kp.PrivateKey, good); err == nil {
			t.Fatal("私钥与数据库记录公钥不成对时必须拒绝")
		}
	})

	t.Run("short id mismatch", func(t *testing.T) {
		bad := map[string]string{"pbk": kp.PublicKey, "sid": "deadbeef", "sni": "cdn.jsdelivr.net"}
		if err := validateRealityIdentity(node, kp.PrivateKey, bad); err == nil {
			t.Fatal("short-id 分叉必须拒绝")
		}
	})

	t.Run("sni mismatch", func(t *testing.T) {
		bad := map[string]string{"pbk": kp.PublicKey, "sid": "73ac83c1", "sni": "www.nvidia.com"}
		if err := validateRealityIdentity(node, kp.PrivateKey, bad); err == nil {
			t.Fatal("SNI 分叉必须拒绝")
		}
	})

	t.Run("legacy node without public key skips keypair check", func(t *testing.T) {
		legacy := &model.XrayNode{ID: "legacy", ShortID: "73ac83c1", ServerName: "cdn.jsdelivr.net"}
		if err := validateRealityIdentity(legacy, "not-a-real-key", map[string]string{}); err != nil {
			t.Errorf("老节点无公钥记录时应跳过密钥对校验，实际: %v", err)
		}
	})
}
