package store

import (
	"strings"
	"testing"

	"qy-dash/internal/model"
)

// ============================================================
// 上游 URL 凭据脱敏安全测试
//
// 修复前：https://user:pass@host/path 的密码原样返回给前端；
//         https://host?token=xxx 这类无路径形式把 query 拼回明文。
//         两者都使「URL 已加密存储」的意义被绕过。
// ============================================================

func TestMaskURLDoesNotLeakCredentials(t *testing.T) {
	cases := []struct {
		name       string
		in         string
		want       string
		mustAbsent []string
	}{
		{
			name: "常规路径",
			in:   "https://sub.example.com/link/abc123",
			want: "https://sub.example.com/****",
		},
		{
			name:       "路径 + query 凭据",
			in:         "https://sub.example.com/link/abc?token=t",
			want:       "https://sub.example.com/****",
			mustAbsent: []string{"token", "abc"},
		},
		{
			name: "内嵌 Basic Auth",
			in:   "https://user:sup3rs3cret@sub.example.com/link/abc",
			want: "https://sub.example.com/****",
			// 修复前会输出 https://user:sup3rs3cret@sub.example.com/****
			mustAbsent: []string{"sup3rs3cret", "user:"},
		},
		{
			name:       "无路径 + query（修复前会整段拼回明文）",
			in:         "https://sub.example.com?token=secret123",
			want:       "https://sub.example.com/****",
			mustAbsent: []string{"secret123", "token"},
		},
		{
			name: "含端口",
			in:   "https://sub.example.com:8443/link/abc",
			want: "https://sub.example.com:8443/****",
		},
		{
			name: "http 协议",
			in:   "http://sub.example.com/link/abc",
			want: "http://sub.example.com/****",
		},
		{
			name: "无 scheme（非法 URL）",
			in:   "sub.example.com/link/abc",
			want: "****",
		},
		{
			name: "空串",
			in:   "",
			want: "",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := maskURL(c.in)
			if got != c.want {
				t.Fatalf("maskURL(%q)\n  got  %q\n  want %q", c.in, got, c.want)
			}
			for _, secret := range c.mustAbsent {
				if strings.Contains(got, secret) {
					t.Fatalf("脱敏结果泄露机密 %q: %q", secret, got)
				}
			}
		})
	}
}

// TestMaskURLEndToEnd 确认 API 返回的脱敏值不含明文凭据。
func TestMaskURLEndToEnd(t *testing.T) {
	db, crypto := newSubTestDB(t)
	repo := NewSubscriptionSourceRepo(db, crypto)

	const rawURL = "https://user:sup3rs3cret@sub.example.com/link/abc123?token=tok_secret"
	src := &model.SubscriptionSource{
		Name:       "带凭据的源",
		SourceType: model.SubSourceRemote,
		URLPlain:   rawURL,
		Format:     model.SubFormatAuto,
		Enabled:    true,
		TimeoutSec: 15,
	}
	if err := repo.Create(src); err != nil {
		t.Fatalf("创建失败: %v", err)
	}

	fetched, err := repo.GetByID(src.ID)
	if err != nil || fetched == nil {
		t.Fatalf("查询失败: %v", err)
	}
	// 服务内部仍需能取到完整 URL（否则无法拉取）
	if fetched.URLPlain != rawURL {
		t.Fatalf("内部解密值应完整可用")
	}
	// 但对外展示的必须是脱敏值
	if strings.Contains(fetched.URLMasked, "sup3rs3cret") ||
		strings.Contains(fetched.URLMasked, "tok_secret") ||
		strings.Contains(fetched.URLMasked, "user:") {
		t.Fatalf("对外脱敏值泄露凭据: %q", fetched.URLMasked)
	}
	if fetched.URLMasked != "https://sub.example.com/****" {
		t.Fatalf("脱敏值格式错误: %q", fetched.URLMasked)
	}
	// URLPlain 标记为 json:"-"，序列化时不外泄（由 types 层保证）
}
