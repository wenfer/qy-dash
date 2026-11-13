package subscriber

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// DeriveSubClientUUID 根据 outputID 与 nodeID 确定性派生符合 RFC 4122 v4 格式的专有 UUID。
// 算法保证相同输入永远产出全局唯一且恒定不变的 UUID，零额外数据库读写开销。
func DeriveSubClientUUID(outputID, nodeID string) string {
	h := sha256.Sum256([]byte("qy-xray:sub:uuid:" + outputID + ":" + nodeID))
	// 设置 RFC 4122 v4 标记：第 7 字节高 4 位为 0100 (4)，第 9 字节高 2 位为 10
	h[6] = (h[6] & 0x0f) | 0x40
	h[8] = (h[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

// DeriveSubClientPassword 根据 outputID、nodeID 与节点基础密码确定性派生专有密码 (Hysteria2/Trojan)。
func DeriveSubClientPassword(outputID, nodeID, baseSecret string) string {
	h := sha256.Sum256([]byte("qy-xray:sub:pass:" + outputID + ":" + nodeID + ":" + baseSecret))
	return hex.EncodeToString(h[:12]) // 24 字符高强度字符
}

// SubClientUserTag 返回 Xray / Sing-box 统计层所使用的用户 tag 格式。
func SubClientUserTag(outputID string) string {
	return "sub_" + outputID
}
