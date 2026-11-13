package subscriber

import (
	"regexp"
	"testing"
)

var uuidRegex = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestDeriveSubClientUUID(t *testing.T) {
	out1 := "out-100"
	out2 := "out-200"
	node1 := "node-abc"
	node2 := "node-xyz"

	u1 := DeriveSubClientUUID(out1, node1)
	u1Repeat := DeriveSubClientUUID(out1, node1)
	if u1 != u1Repeat {
		t.Fatalf("确定性派生算法应产出恒定相同的 UUID: %s vs %s", u1, u1Repeat)
	}

	if !uuidRegex.MatchString(u1) {
		t.Fatalf("派生的 UUID 不符合 RFC 4122 v4 标准: %s", u1)
	}

	u2 := DeriveSubClientUUID(out2, node1)
	if u1 == u2 {
		t.Fatalf("不同 outputID 派生的 UUID 严禁相同: %s vs %s", u1, u2)
	}

	u3 := DeriveSubClientUUID(out1, node2)
	if u1 == u3 {
		t.Fatalf("不同 nodeID 派生的 UUID 严禁相同: %s vs %s", u1, u3)
	}
}

func TestDeriveSubClientPassword(t *testing.T) {
	p1 := DeriveSubClientPassword("out-100", "node-abc", "base-pass-123")
	p1Repeat := DeriveSubClientPassword("out-100", "node-abc", "base-pass-123")
	if p1 != p1Repeat {
		t.Fatalf("确定性密码派生应产出恒定密码: %s vs %s", p1, p1Repeat)
	}
	if len(p1) != 24 {
		t.Fatalf("派生密码长度应为 24 字符, got %d (%s)", len(p1), p1)
	}

	p2 := DeriveSubClientPassword("out-200", "node-abc", "base-pass-123")
	if p1 == p2 {
		t.Fatalf("不同 outputID 应派生不同密码")
	}
}

func TestSubClientUserTag(t *testing.T) {
	if tag := SubClientUserTag("out-abc"); tag != "sub_out-abc" {
		t.Fatalf("SubClientUserTag 格式不符: %s", tag)
	}
}
