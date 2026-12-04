package agent

import (
	"context"
	"io"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
)

var (
	icmpTimeRegex  = regexp.MustCompile(`(?:time|时间)[=<]\s*([0-9]+(?:\.[0-9]+)?)\s*ms`)
	pingHTTPClient = &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			MaxIdleConns:        4,
			MaxIdleConnsPerHost: 1,
			MaxConnsPerHost:     2,
			IdleConnTimeout:     15 * time.Second,
		},
	}
)

// ExecutePingBatch executes a batch of ICMP / TCP / HTTP probe tasks concurrently on the agent.
func ExecutePingBatch(ctx context.Context, batch model.PingTaskDispatchBatch) model.PingTaskResultBatch {
	out := model.PingTaskResultBatch{
		Results: make([]model.PingTaskResultItem, len(batch.Tasks)),
	}
	if len(batch.Tasks) == 0 {
		return out
	}

	// Keep concurrent outbound probes low (3) to avoid connection bursts on strict hosts.
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	now := time.Now().Unix()

	for i, task := range batch.Tasks {
		wg.Add(1)
		go func(idx int, t model.PingTaskDispatchItem) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			timeout := time.Duration(t.TimeoutMs) * time.Millisecond
			if timeout <= 0 {
				timeout = 3 * time.Second
			}
			latency, ok := executeSinglePing(ctx, t.Type, t.Target, timeout)
			out.Results[idx] = model.PingTaskResultItem{
				TaskID:    t.TaskID,
				LatencyMs: latency,
				Success:   ok,
				Timestamp: now,
			}
		}(i, task)
	}
	wg.Wait()
	return out
}

func executeSinglePing(ctx context.Context, typ model.PingTaskType, target string, timeout time.Duration) (float64, bool) {
	target = strings.TrimSpace(target)
	if target == "" {
		return -1, false
	}

	switch typ {
	case model.PingTaskHTTP:
		if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
			target = "https://" + target
		}
		tCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		req, err := http.NewRequestWithContext(tCtx, http.MethodGet, target, nil)
		if err != nil {
			return -1, false
		}
		req.Header.Set("User-Agent", neutralUserAgent)
		start := time.Now()
		resp, err := pingHTTPClient.Do(req)
		if err != nil {
			return -1, false
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if resp.StatusCode >= 500 {
			return -1, false
		}
		return float64(time.Since(start).Microseconds()) / 1000.0, true

	case model.PingTaskICMP:
		host := strings.TrimPrefix(strings.TrimPrefix(target, "https://"), "http://")
		if idx := strings.IndexByte(host, '/'); idx >= 0 {
			host = host[:idx]
		}
		if h, _, err := net.SplitHostPort(host); err == nil && h != "" {
			host = h
		}
		host = strings.Trim(host, "[]")
		tCtx, cancel := context.WithTimeout(ctx, timeout+time.Second)
		defer cancel()

		sec := int(timeout.Seconds())
		if sec < 1 {
			sec = 1
		}
		pingBin := "ping"
		var args []string
		isV6 := strings.Contains(host, ":")
		switch runtime.GOOS {
		case "windows":
			ms := int(timeout.Milliseconds())
			if ms < 500 {
				ms = 1000
			}
			if isV6 {
				args = []string{"-6", "-n", "1", "-w", strconv.Itoa(ms), host}
			} else {
				args = []string{"-n", "1", "-w", strconv.Itoa(ms), host}
			}
		case "darwin":
			if isV6 {
				pingBin = "ping6"
				args = []string{"-c", "1", host}
			} else {
				args = []string{"-c", "1", "-t", strconv.Itoa(sec), host}
			}
		default:
			args = []string{"-c", "1", "-W", strconv.Itoa(sec), host}
		}
		start := time.Now()
		out, err := exec.CommandContext(tCtx, pingBin, args...).CombinedOutput()
		elapsed := float64(time.Since(start).Microseconds()) / 1000.0
		if err != nil {
			return -1, false
		}
		if m := icmpTimeRegex.FindStringSubmatch(string(out)); len(m) == 2 {
			if parsed, pErr := strconv.ParseFloat(m[1], 64); pErr == nil && parsed >= 0 {
				return parsed, true
			}
		}
		return elapsed, true

	default: // TCP
		addr := target
		if _, _, err := net.SplitHostPort(addr); err != nil {
			addr = net.JoinHostPort(strings.Trim(addr, "[]"), "80")
		}
		d := net.Dialer{Timeout: timeout}
		start := time.Now()
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return -1, false
		}
		_ = conn.Close()
		return float64(time.Since(start).Microseconds()) / 1000.0, true
	}
}
