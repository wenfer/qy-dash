package probe

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-xray/internal/model"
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

// InspectLocalListeningPorts executes a command on the remote host to check which TCP ports are in LISTEN state
func (c *PortChecker) InspectLocalListeningPorts(runner func(script string) (string, error)) (map[int]bool, error) {
	if runner == nil {
		return nil, fmt.Errorf("no runner available")
	}

	script := `
if command -v ss >/dev/null 2>&1; then
    ss -lnt 2>/dev/null
elif command -v netstat >/dev/null 2>&1; then
    netstat -lnt 2>/dev/null
else
    cat /proc/net/tcp /proc/net/tcp6 2>/dev/null
fi
`
	out, err := runner(script)
	if err != nil {
		return nil, err
	}

	listening := make(map[int]bool)
	lines := strings.Split(out, "\n")
	for _, line := range lines {
		fields := strings.Fields(line)
		// Match ss or netstat lines: e.g. "LISTEN 0 128 0.0.0.0:22 ..." or "tcp 0 0 0.0.0.0:22 0.0.0.0:* LISTEN"
		for _, field := range fields {
			if strings.Contains(field, ":") {
				parts := strings.Split(field, ":")
				portStr := parts[len(parts)-1]
				if p, parseErr := strconv.Atoi(portStr); parseErr == nil && p > 0 && p <= 65535 {
					if strings.Contains(line, "LISTEN") || strings.Contains(line, "0A") {
						listening[p] = true
					}
				}
			}
		}
	}

	return listening, nil
}

// CheckHostPorts inspects multiple ports on targetHost, optionally correlating with remote listening state
func (c *PortChecker) CheckHostPorts(
	ctx context.Context,
	targetHost string,
	ports []int,
	timeout time.Duration,
	runner func(script string) (string, error),
) *model.ConnectivityCheckResponse {
	startTime := time.Now()

	resp := &model.ConnectivityCheckResponse{
		TargetHost: targetHost,
		TestedAt:   time.Now(),
		Results:    make([]*model.PortCheckResult, 0, len(ports)),
	}

	if timeout <= 0 {
		timeout = 2500 * time.Millisecond
	}

	// 1. Optionally inspect remote local listening state
	var localListenMap map[int]bool
	if runner != nil {
		listenMap, err := c.InspectLocalListeningPorts(runner)
		if err == nil {
			localListenMap = listenMap
		}
	}

	// 2. Perform inbound TCP checks concurrently with a worker pool (up to 8 concurrent)
	type job struct {
		port int
	}
	type resultItem struct {
		res *model.PortCheckResult
	}

	jobs := make(chan job, len(ports))
	resultsChan := make(chan resultItem, len(ports))

	concurrency := 8
	if len(ports) < concurrency {
		concurrency = len(ports)
	}
	if concurrency <= 0 {
		concurrency = 1
	}

	var wg sync.WaitGroup
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				select {
				case <-ctx.Done():
					resultsChan <- resultItem{
						res: &model.PortCheckResult{
							Port:     j.port,
							Protocol: "tcp",
							Status:   "error",
							Error:    "探测已取消",
						},
					}
				default:
					res := c.CheckPort(ctx, targetHost, j.port, timeout)
					resultsChan <- resultItem{res: res}
				}
			}
		}()
	}

	for _, p := range ports {
		jobs <- job{port: p}
	}
	close(jobs)

	wg.Wait()
	close(resultsChan)

	var resultMap = make(map[int]*model.PortCheckResult)
	for item := range resultsChan {
		resultMap[item.res.Port] = item.res
	}

	openCount := 0
	closedCount := 0
	timeoutCount := 0

	// 3. Assemble and correlate results in original sorted order
	sortedPorts := make([]int, len(ports))
	copy(sortedPorts, ports)
	sort.Ints(sortedPorts)

	for _, p := range sortedPorts {
		res := resultMap[p]
		if res == nil {
			continue
		}

		if localListenMap != nil {
			isListening := localListenMap[p]
			res.LocalListen = &isListening
		}

		// Smart Diagnosis
		res.Diagnosis = c.synthesizeDiagnosis(res)

		switch res.Status {
		case "open":
			openCount++
		case "closed":
			closedCount++
		case "timeout":
			timeoutCount++
		}

		resp.Results = append(resp.Results, res)
	}

	resp.DurationMs = time.Since(startTime).Milliseconds()
	resp.Summary = fmt.Sprintf("已检测 %d 个端口：开放 %d 个，关闭/拒绝 %d 个，超时/阻断 %d 个（总耗时 %d ms）",
		len(ports), openCount, closedCount, timeoutCount, resp.DurationMs)

	return resp
}

func (c *PortChecker) synthesizeDiagnosis(res *model.PortCheckResult) string {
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
