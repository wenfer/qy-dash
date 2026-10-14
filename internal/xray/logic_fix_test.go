package xray

import (
	"strings"
	"testing"
)

// TestIsServiceActiveRejectsInactive 锁定修复：strings.Contains("inactive","active")
// 为 true，会把已停止的服务误判为运行中。
func TestIsServiceActiveRejectsInactive(t *testing.T) {
	cases := []struct {
		out  string
		want bool
	}{
		{"active", true},
		{"active\n", true},
		{"  active  \n", true},
		{"inactive", false},   // ← 修复前会返回 true
		{"inactive\n", false}, //
		{"some prefix inactive suffix", false},
		{"", false},
		{"failed", false},
		{"unknown", false},
		{"\n\n", false},
		{"line1\nactive\nline2", true}, // 多行时仍能识别
		{"active\ninactive", true},     // 以 active 行存在为准
	}
	for _, c := range cases {
		if got := isServiceActive(c.out); got != c.want {
			t.Fatalf("isServiceActive(%q) = %v, want %v", c.out, got, c.want)
		}
	}
	// 显式记录旧实现的错误行为，防止回归
	if !strings.Contains("inactive", "active") {
		t.Fatalf("前提不成立：Contains(\"inactive\",\"active\") 应为 true")
	}
}

// TestGenerateShortIDIsRandom 确认短 ID 随机且格式正确。
// 修复前熵源失败会回退到固定常量 "1234abcd"，导致所有节点共用同一 shortId。
func TestGenerateShortIDFormat(t *testing.T) {
	seen := make(map[string]struct{}, 50)
	for i := 0; i < 50; i++ {
		id, err := GenerateShortID()
		if err != nil {
			t.Fatalf("生成 shortId 不应出错: %v", err)
		}
		if len(id) != 8 {
			t.Fatalf("shortId 应为 8 位十六进制, got %q (%d)", id, len(id))
		}
		for _, c := range id {
			if !strings.ContainsRune("0123456789abcdef", c) {
				t.Fatalf("shortId 含非十六进制字符: %q", id)
			}
		}
		if id == "1234abcd" {
			t.Fatalf("shortId 不可能是固定常量")
		}
		seen[id] = struct{}{}
	}
	// 50 次 32 位随机，出现碰撞的概率可忽略
	if len(seen) < 45 {
		t.Fatalf("shortId 随机性不足，50 次仅 %d 个不同值", len(seen))
	}
}
