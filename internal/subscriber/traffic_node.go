package subscriber

import (
	"fmt"
	"strings"
	"time"

	"qy-dash/internal/model"
)

const (
	// TrafficInfoNodeProtocol 流量信息提示节点协议，选用全平台客户端 100% 兼容的 trojan 协议
	TrafficInfoNodeProtocol = "trojan"
)

// formatTrafficBytes 将字节数转换为易读的紧凑格式（例如 "12.34 GB"）
func formatTrafficBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

// buildTrafficInfoNode 构建当前自然月实际计算流量提示节点
func buildTrafficInfoNode(sent, recv uint64) model.ProxyNode {
	total := sent + recv
	name := fmt.Sprintf("📊 本月流量 | %s (↑%s ↓%s)", formatTrafficBytes(total), formatTrafficBytes(sent), formatTrafficBytes(recv))
	return model.ProxyNode{
		Name:          name,
		Protocol:      TrafficInfoNodeProtocol,
		Host:          "127.0.0.1",
		Port:          80,
		Params:        map[string]string{"password": "none"},
		IsAlive:       true,
		IsTrafficInfo: true,
	}
}

// BuildOutputTrafficInfoNode 构建针对特定订阅输出的专属配额与流量提示节点
func BuildOutputTrafficInfoNode(usedBytes, limitBytes int64, expireAt *time.Time) model.ProxyNode {
	var sb strings.Builder
	sb.WriteString("📊 订阅流量 | 已用 ")
	if usedBytes < 0 {
		usedBytes = 0
	}
	sb.WriteString(formatTrafficBytes(uint64(usedBytes)))
	if limitBytes > 0 {
		sb.WriteString(" / 配额 ")
		sb.WriteString(formatTrafficBytes(uint64(limitBytes)))
		if limitBytes > usedBytes {
			sb.WriteString(fmt.Sprintf(" (剩余 %s)", formatTrafficBytes(uint64(limitBytes-usedBytes))))
		} else {
			sb.WriteString(" (已超额)")
		}
	} else {
		sb.WriteString(" / 不限配额")
	}
	if expireAt != nil {
		sb.WriteString(" | 到期: " + expireAt.Local().Format("2006-01-02"))
	} else {
		sb.WriteString(" | 长期有效")
	}
	return model.ProxyNode{
		Name:          sb.String(),
		Protocol:      TrafficInfoNodeProtocol,
		Host:          "127.0.0.1",
		Port:          80,
		Params:        map[string]string{"password": "none"},
		IsAlive:       true,
		IsTrafficInfo: true,
	}
}

// BuildExhaustedNoticeNode 构建订阅超额或到期提示虚拟节点
func BuildExhaustedNoticeNode(reason string) model.ProxyNode {
	return model.ProxyNode{
		Name:          "⚠️ " + reason,
		Protocol:      TrafficInfoNodeProtocol,
		Host:          "127.0.0.1",
		Port:          80,
		Params:        map[string]string{"password": "none"},
		IsAlive:       true,
		IsTrafficInfo: true,
	}
}

// isTrafficInfoNode 判断是否为流量提示虚拟节点
func isTrafficInfoNode(name, host string) bool {
	if strings.Contains(name, "本月流量") || strings.Contains(name, "订阅流量") {
		return true
	}
	if (host == "127.0.0.1" || host == "localhost") && (strings.HasPrefix(name, "📊") || strings.HasPrefix(name, "⚠️")) {
		return true
	}
	return false
}
