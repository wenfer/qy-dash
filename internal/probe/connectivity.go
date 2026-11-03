package probe

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
)

// PortChecker performs inbound TCP connectivity and remote listening diagnostics
type PortChecker struct {
	DialContext func(ctx context.Context, network, address string) (net.Conn, error)
}

func NewPortChecker() *PortChecker {
	return &PortChecker{}
}

// CheckPort performs a single TCP connection check to host:port with timeout
func (c *PortChecker) CheckPort(ctx context.Context, host string, port int, timeout time.Duration) *model.PortCheckResult {
	result := &model.PortCheckResult{
		Port:     port,
		Protocol: "tcp",
	}

	address := net.JoinHostPort(host, strconv.Itoa(port))
	dialFunc := c.DialContext
	if dialFunc == nil {
		dialer := net.Dialer{Timeout: timeout}
		dialFunc = dialer.DialContext
	}

	start := time.Now()
	conn, err := dialFunc(ctx, "tcp", address)
	latency := time.Since(start)

	if err == nil {
		_ = conn.Close()
		result.Status = "open"
		result.LatencyMs = float64(latency.Microseconds()) / 1000.0
		return result
	}

	result.LatencyMs = float64(latency.Microseconds()) / 1000.0
	errStr := strings.ToLower(err.Error())

	if strings.Contains(errStr, "refused") || strings.Contains(errStr, "reset") {
		result.Status = "closed"
		result.Error = "连接被对端主机重置或拒绝 (Connection Refused)"
	} else if strings.Contains(errStr, "timeout") || strings.Contains(errStr, "deadline exceeded") {
		result.Status = "timeout"
		result.Error = "连接握手超时，数据包无响应 (Timed Out / Filtered)"
	} else {
		result.Status = "error"
		result.Error = err.Error()
	}

	return result
}

// CheckUDPPort requests QUIC version negotiation. A UDP Dial alone never proves reachability.
// Hysteria2 uses QUIC; an authenticated proxy test is still a separate operation.
func (c *PortChecker) CheckUDPPort(ctx context.Context, host string, port int, timeout time.Duration) *model.PortCheckResult {
	result := &model.PortCheckResult{Port: port, Protocol: "udp"}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	dial := c.DialContext
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	conn, err := dial(ctx, "udp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err == nil {
		defer conn.Close()
		deadline, _ := ctx.Deadline()
		_ = conn.SetDeadline(deadline)
		stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
		defer stop()
		packet := make([]byte, 1200)
		packet[0] = 0xc0
		binary.BigEndian.PutUint32(packet[1:5], 0x0a0a0a0a) // RFC 9000 reserved version
		packet[5], packet[22] = 16, 16
		if _, err = rand.Read(packet[6:22]); err == nil {
			_, err = rand.Read(packet[23:39])
		}
		if err == nil {
			_, err = conn.Write(packet)
		}
		if err == nil {
			buf := make([]byte, 2048)
			for err == nil {
				var n int
				n, err = conn.Read(buf)
				// A VN packet swaps connection IDs and contains a nonempty version list.
				if err == nil && n >= 43 && buf[0]&0x80 != 0 && binary.BigEndian.Uint32(buf[1:5]) == 0 &&
					buf[5] == 16 && buf[22] == 16 && bytes.Equal(buf[6:22], packet[23:39]) &&
					bytes.Equal(buf[23:39], packet[6:22]) && (n-39)%4 == 0 {
					result.Status = "open"
					result.LatencyMs = float64(time.Since(start).Microseconds()) / 1000
					return result
				}
			}
		}
	}
	result.LatencyMs = float64(time.Since(start).Microseconds()) / 1000
	result.Status = "error"
	if err != nil {
		result.Error = err.Error()
		var netErr net.Error
		switch {
		case strings.Contains(strings.ToLower(err.Error()), "refused"):
			result.Status = "closed"
		case errors.As(err, &netErr) && netErr.Timeout(), errors.Is(ctx.Err(), context.DeadlineExceeded):
			result.Status = "unconfirmed"
		}
	}
	return result
}

func (c *PortChecker) InspectLocalListeningPorts(runner func(string) (string, error)) (map[int]bool, error) {
	all, err := c.inspectListening(runner)
	if err != nil {
		return nil, err
	}
	result := make(map[int]bool)
	for target := range all {
		if target.Protocol == "tcp" {
			result[target.Port] = true
		}
	}
	return result, nil
}

func (c *PortChecker) inspectListening(runner func(string) (string, error)) (map[model.PortTarget]bool, error) {
	if runner == nil {
		return nil, fmt.Errorf("no runner available")
	}
	out, err := runner(`
set -e
echo QY_TCP
if command -v ss >/dev/null 2>&1; then ss -lnt
elif command -v netstat >/dev/null 2>&1; then netstat -lnt
else cat /proc/net/tcp /proc/net/tcp6; fi
echo QY_UDP
if command -v ss >/dev/null 2>&1; then ss -lnu
elif command -v netstat >/dev/null 2>&1; then netstat -lnu
else cat /proc/net/udp /proc/net/udp6; fi
`)
	if err != nil {
		return nil, err
	}
	result := make(map[model.PortTarget]bool)
	protocol := "tcp"
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "QY_TCP" {
			protocol = "tcp"
			continue
		}
		if strings.TrimSpace(line) == "QY_UDP" {
			protocol = "udp"
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		address, base := "", 10
		switch {
		case fields[0] == "LISTEN" || fields[0] == "UNCONN":
			address = fields[3]
		case strings.HasPrefix(fields[0], "tcp") && strings.Contains(line, "LISTEN"), strings.HasPrefix(fields[0], "udp"):
			address = fields[3]
		case strings.HasSuffix(fields[0], ":") && (fields[3] == "0A" && protocol == "tcp" || fields[3] == "07" && protocol == "udp"):
			address, base = fields[1], 16
		}
		i := strings.LastIndexByte(address, ':')
		if i < 0 {
			continue
		}
		if port, err := strconv.ParseInt(address[i+1:], base, 32); err == nil && port > 0 && port <= 65535 {
			result[model.PortTarget{Port: int(port), Protocol: protocol}] = true
		}
	}
	return result, nil
}

func (c *PortChecker) CheckHostPorts(ctx context.Context, host string, ports []int, timeout time.Duration, runner func(string) (string, error)) *model.ConnectivityCheckResponse {
	targets := make([]model.PortTarget, 0, len(ports))
	for _, port := range ports {
		targets = append(targets, model.PortTarget{Port: port, Protocol: "tcp"})
	}
	return c.CheckHostTargets(ctx, host, targets, timeout, runner)
}

func (c *PortChecker) CheckHostTargets(ctx context.Context, host string, targets []model.PortTarget, timeout time.Duration, runner func(string) (string, error)) *model.ConnectivityCheckResponse {
	start := time.Now()
	if timeout <= 0 {
		timeout = 2500 * time.Millisecond
	}
	resp := &model.ConnectivityCheckResponse{TargetHost: host, TestedAt: start, Results: []*model.PortCheckResult{}}
	var listening map[model.PortTarget]bool
	if runner != nil {
		listening, _ = c.inspectListening(runner)
	}
	jobs := make(chan model.PortTarget, len(targets))
	results := make(chan *model.PortCheckResult, len(targets))
	seen := make(map[model.PortTarget]bool)
	for _, target := range targets {
		if !seen[target] {
			seen[target] = true
			jobs <- target
		}
	}
	close(jobs)
	var wg sync.WaitGroup
	for i := 0; i < 8 && i < len(seen); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for target := range jobs {
				var result *model.PortCheckResult
				switch {
				case ctx.Err() != nil:
					result = &model.PortCheckResult{Port: target.Port, Protocol: target.Protocol, Status: "error", Error: "探测已取消"}
				case target.Protocol == "udp":
					result = c.CheckUDPPort(ctx, host, target.Port, timeout)
				default:
					portCtx, cancel := context.WithTimeout(ctx, timeout)
					result = c.CheckPort(portCtx, host, target.Port, timeout)
					cancel()
				}
				results <- result
			}
		}()
	}
	wg.Wait()
	close(results)
	counts := make(map[string]int)
	for result := range results {
		if listening != nil {
			value := listening[model.PortTarget{Port: result.Port, Protocol: result.Protocol}]
			result.LocalListen = &value
		}
		result.Diagnosis = c.synthesizeDiagnosis(result)
		counts[result.Status]++
		resp.Results = append(resp.Results, result)
	}
	sort.Slice(resp.Results, func(i, j int) bool {
		if resp.Results[i].Protocol != resp.Results[j].Protocol {
			return resp.Results[i].Protocol < resp.Results[j].Protocol
		}
		return resp.Results[i].Port < resp.Results[j].Port
	})
	resp.DurationMs = time.Since(start).Milliseconds()
	resp.Summary = fmt.Sprintf("检测 %d 个协议端口：可达 %d，拒绝 %d，TCP 超时 %d，UDP 未确认 %d，异常 %d", len(resp.Results), counts["open"], counts["closed"], counts["timeout"], counts["unconfirmed"], counts["error"])
	return resp
}

func (c *PortChecker) synthesizeDiagnosis(res *model.PortCheckResult) string {
	if res.Protocol == "udp" {
		switch res.Status {
		case "open":
			return "收到匹配的 QUIC 版本协商响应，公网 UDP 往返可达；尚未验证 Hysteria2 身份或代理出网。"
		case "closed":
			return "收到 UDP 端口拒绝，目标端口未监听或被防火墙主动拒绝。"
		case "unconfirmed":
			if res.LocalListen != nil && *res.LocalListen {
				return "VPS 已监听 UDP，但公网未收到 QUIC 响应。请检查 UDP 安全组与防火墙；无响应不能直接判定端口关闭。"
			}
			if res.LocalListen != nil {
				return "VPS 未监听该 UDP 端口，公网也未收到 QUIC 响应。请先检查 Hysteria2 服务。"
			}
			return "未收到 QUIC 响应，UDP 可达性未确认；可能为过滤、丢包或目标不支持 QUIC。"
		default:
			return "UDP 探测异常: " + res.Error
		}
	}
	switch res.Status {
	case "open":
		if res.LocalListen != nil && *res.LocalListen {
			return fmt.Sprintf("服务在远端正常监听，外部公网 TCP 握手通畅 (延迟 %.1f ms)", res.LatencyMs)
		}
		return fmt.Sprintf("外部公网 TCP 握手连接通畅 (延迟 %.1f ms)", res.LatencyMs)

	case "closed":
		if res.LocalListen != nil && *res.LocalListen {
			return "远端存在本地监听，但外部收到 RST 重置。可能受到网络中间节点或反向代理阻断"
		} else if res.LocalListen != nil && !*res.LocalListen {
			return "远端主机在线，但系统本地未运行该端口的服务（服务未启动或已停止）"
		}
		return "外部连接被对端拒绝 (Connection Refused)，目标主机在线但没有服务监听此端口"

	case "timeout":
		if res.LocalListen != nil && *res.LocalListen {
			return "⚠️ 关键发现：远端本地服务正在监听，但外部完全握手超时！通常为云厂商安全组（如 AWS/阿里云/腾讯云）或系统防火墙（ufw/iptables）未放行端口，或者该端口已被 GFW/运营商阻断"
		} else if res.LocalListen != nil && !*res.LocalListen {
			return "外部握手超时，且远端本地系统亦未监听此端口"
		}
		return "外部握手无响应 (Timed Out)，数据包被防火墙丢弃或在途网络受到阻断"

	default:
		return "探测发生未知网络错误: " + res.Error
	}
}
