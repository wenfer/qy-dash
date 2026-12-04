package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/netutil"
)

// GFWPortResult holds per-port overseas and domestic reachability details.
type GFWPortResult struct {
	Port         int             `json:"port"`
	OverseasOpen bool            `json:"overseas_open"`
	ChinaOpen    *bool           `json:"china_open,omitempty"`
	Status       model.GFWStatus `json:"status"`
	LatencyMs    float64         `json:"latency_ms,omitempty"`
}

// GFWCheckTargetResult holds check details for a single IP address
type GFWCheckTargetResult struct {
	IP           string          `json:"ip"`
	IPVersion    string          `json:"ip_version"` // "v4" or "v6"
	OverseasOpen bool            `json:"overseas_open"`
	ChinaOpen    *bool           `json:"china_open,omitempty"` // nil if no domestic probe available
	Status       model.GFWStatus `json:"status"`               // "normal", "blocked", "unknown"
	LatencyMs    float64         `json:"latency_ms,omitempty"`
	Diagnosis    string          `json:"diagnosis"`
	PortResults  []GFWPortResult `json:"port_results,omitempty"`
}

// GFWCheckResponse is returned to caller / API
type GFWCheckResponse struct {
	ServerID        string                `json:"server_id"`
	CheckedAt       time.Time             `json:"checked_at"`
	PortsChecked    []int                 `json:"ports_checked"`
	UDPPortsSkipped []int                 `json:"udp_ports_skipped,omitempty"`
	ClientIP        string                `json:"client_ip,omitempty"`
	ClientCountry   string                `json:"client_country,omitempty"`
	V4Result        *GFWCheckTargetResult `json:"v4_result,omitempty"`
	V6Result        *GFWCheckTargetResult `json:"v6_result,omitempty"`
	Summary         string                `json:"summary"`
}

// DomesticProbeResponse represents standard response from a domestic probe service
type DomesticProbeResponse struct {
	Open      bool    `json:"open"`
	Status    string  `json:"status,omitempty"` // "open", "blocked", "timeout", "closed"
	LatencyMs float64 `json:"latency_ms,omitempty"`
	Error     string  `json:"error,omitempty"`
}

// GFWChecker coordinates overseas and domestic probing to detect GFW block
type GFWChecker struct {
	PortChecker *PortChecker
	HTTPClient  *http.Client
}

// NewGFWChecker creates a new GFWChecker instance
func NewGFWChecker(portChecker *PortChecker) *GFWChecker {
	if portChecker == nil {
		portChecker = NewPortChecker()
	}
	return &GFWChecker{
		PortChecker: portChecker,
		HTTPClient:  netutil.NewSafeHTTPClient(6*time.Second, nil),
	}
}

// isUDPOnlyNode returns true for protocols/transports that only listen on UDP
// and therefore cannot be meaningfully probed with a TCP handshake.
func isUDPOnlyNode(n *model.XrayNode) bool {
	if n == nil {
		return false
	}
	if n.Protocol == model.ProtocolHysteria2 {
		return true
	}
	proto := strings.ToLower(strings.TrimSpace(string(n.Protocol)))
	if strings.Contains(proto, "hysteria") || strings.Contains(proto, "tuic") {
		return true
	}
	transport := strings.ToLower(strings.TrimSpace(n.Transport))
	return strings.HasPrefix(transport, "udp") || transport == "quic"
}

func formatPortList(ports []int) string {
	parts := make([]string, len(ports))
	for i, p := range ports {
		parts[i] = strconv.Itoa(p)
	}
	return strings.Join(parts, ", ")
}

// CheckServer tests reachability of server's IPv4 and IPv6 TCP ports from overseas and domestic vantage points
func (c *GFWChecker) CheckServer(
	ctx context.Context,
	srv *model.Server,
	nodes []*model.XrayNode,
	customProbeURL string,
) *GFWCheckResponse {
	now := time.Now().UTC()
	resp := &GFWCheckResponse{
		ServerID:     srv.ID,
		CheckedAt:    now,
		PortsChecked: []int{},
	}

	// 1. Determine TCP ports to test (filter out pure UDP protocols such as Hysteria2)
	seenTCPPorts := make(map[int]bool)
	seenUDPPorts := make(map[int]bool)
	for _, n := range nodes {
		if n == nil || n.ListenPort <= 0 {
			continue
		}
		if isUDPOnlyNode(n) {
			if !seenUDPPorts[n.ListenPort] {
				seenUDPPorts[n.ListenPort] = true
				resp.UDPPortsSkipped = append(resp.UDPPortsSkipped, n.ListenPort)
			}
			continue
		}
		if !seenTCPPorts[n.ListenPort] {
			seenTCPPorts[n.ListenPort] = true
			resp.PortsChecked = append(resp.PortsChecked, n.ListenPort)
		}
	}
	if len(resp.PortsChecked) == 0 {
		sshPort := srv.SSHPort
		if sshPort <= 0 {
			sshPort = 22
		}
		resp.PortsChecked = append(resp.PortsChecked, sshPort)
	}

	v4 := srv.ResolvedIPv4()
	v6 := srv.ResolvedIPv6()

	// 若未解析出独立 IPv4/IPv6，但存在 host（如域名或未标定网络类型的主机），进行域名解析或回退探测
	if v4 == "" && v6 == "" && strings.TrimSpace(srv.Host) != "" {
		host := strings.TrimSpace(srv.Host)
		if parsed := net.ParseIP(host); parsed != nil {
			if parsed.To4() != nil {
				v4 = parsed.String()
			} else {
				v6 = parsed.String()
			}
		} else {
			lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			ips, err := net.DefaultResolver.LookupIP(lookupCtx, "ip", host)
			cancel()
			if err == nil {
				for _, ip := range ips {
					if v4 == "" && ip.To4() != nil {
						v4 = ip.String()
					} else if v6 == "" && ip.To4() == nil {
						v6 = ip.String()
					}
				}
			}
			if v4 == "" && v6 == "" {
				v4 = host
			}
		}
	}

	var wg sync.WaitGroup

	if v4 != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp.V4Result = c.checkTarget(ctx, v4, "v4", resp.PortsChecked, customProbeURL)
		}()
	}

	if v6 != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp.V6Result = c.checkTarget(ctx, v6, "v6", resp.PortsChecked, customProbeURL)
		}()
	}

	wg.Wait()

	// Generate summary
	var summaries []string
	if resp.V4Result != nil {
		summaries = append(summaries, fmt.Sprintf("IPv4: %s (%s)", resp.V4Result.Status, resp.V4Result.Diagnosis))
	}
	if resp.V6Result != nil {
		summaries = append(summaries, fmt.Sprintf("IPv6: %s (%s)", resp.V6Result.Status, resp.V6Result.Diagnosis))
	}
	resp.Summary = strings.Join(summaries, "；")

	return resp
}

func (c *GFWChecker) checkTarget(
	ctx context.Context,
	ip string,
	ipVer string,
	ports []int,
	customProbeURL string,
) *GFWCheckTargetResult {
	res := &GFWCheckTargetResult{
		IP:          ip,
		IPVersion:   ipVer,
		Status:      model.GFWStatusUnknown,
		PortResults: make([]GFWPortResult, len(ports)),
	}

	trimmedProbeURL := strings.TrimSpace(customProbeURL)

	var wg sync.WaitGroup
	for idx, port := range ports {
		wg.Add(1)
		go func(i, p int) {
			defer wg.Done()
			pr := GFWPortResult{
				Port:   p,
				Status: model.GFWStatusUnknown,
			}

			// Step 1: Overseas reachability check
			overseasRes := c.PortChecker.CheckPort(ctx, ip, p, 3*time.Second)
			pr.OverseasOpen = overseasRes.Status == "open"
			pr.LatencyMs = overseasRes.LatencyMs

			if !pr.OverseasOpen {
				res.PortResults[i] = pr
				return
			}

			// Step 2: Domestic reachability check (only when a domestic probe endpoint is configured)
			if trimmedProbeURL != "" {
				probeRes, err := c.probeViaDomesticEndpoint(ctx, trimmedProbeURL, ip, p)
				if err == nil && probeRes != nil {
					open := probeRes.Open || probeRes.Status == "open"
					pr.ChinaOpen = &open
					if open {
						pr.Status = model.GFWStatusNormal
					} else {
						pr.Status = model.GFWStatusBlocked
					}
				}
			}

			res.PortResults[i] = pr
		}(idx, port)
	}
	wg.Wait()

	var (
		openPorts    []int
		blockedPorts []int
		normalPorts  []int
		bestLatency  float64
	)

	for _, pr := range res.PortResults {
		if pr.OverseasOpen {
			openPorts = append(openPorts, pr.Port)
			if bestLatency == 0 || (pr.LatencyMs > 0 && pr.LatencyMs < bestLatency) {
				bestLatency = pr.LatencyMs
			}
		}
		switch pr.Status {
		case model.GFWStatusBlocked:
			blockedPorts = append(blockedPorts, pr.Port)
		case model.GFWStatusNormal:
			normalPorts = append(normalPorts, pr.Port)
		}
	}

	res.OverseasOpen = len(openPorts) > 0
	res.LatencyMs = bestLatency

	if !res.OverseasOpen {
		res.Status = model.GFWStatusUnknown
		res.Diagnosis = fmt.Sprintf("海外直连端口 %s 均不可达，服务可能未运行或安全组拦截", formatPortList(ports))
		return res
	}

	if len(blockedPorts) > 0 {
		chinaOpen := false
		res.ChinaOpen = &chinaOpen
		res.Status = model.GFWStatusBlocked
		res.Diagnosis = fmt.Sprintf("⚠️ 端口 %s 海外连接正常，但国内探测握手失败，疑似被 GFW 阻断", formatPortList(blockedPorts))
		return res
	}

	if len(normalPorts) > 0 {
		chinaOpen := true
		res.ChinaOpen = &chinaOpen
		res.Status = model.GFWStatusNormal
		res.Diagnosis = fmt.Sprintf("海外与国内探测均通畅 (端口 %s 可达)", formatPortList(normalPorts))
		return res
	}

	// Step 3: Overseas is open, but no domestic verification result is available.
	// Never falsely mark as "normal" without domestic reachability evidence.
	res.Status = model.GFWStatusUnknown
	if trimmedProbeURL != "" {
		res.Diagnosis = fmt.Sprintf("海外端口 %s 通畅，但国内探测接口调用失败，无法确认 GFW 状态", formatPortList(openPorts))
	} else {
		res.Diagnosis = fmt.Sprintf("海外端口 %s 通畅；未配置国内探测节点，需由国内直连客户端进一步校验", formatPortList(openPorts))
	}
	return res
}

func (c *GFWChecker) probeViaDomesticEndpoint(
	ctx context.Context,
	endpoint string,
	host string,
	port int,
) (*DomesticProbeResponse, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("解析国内探测接口 URL 失败: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("国内探测接口仅支持 http/https 协议，拒绝 %q", u.Scheme)
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("国内探测接口缺少主机名")
	}

	q := u.Query()
	q.Set("host", host)
	q.Set("port", strconv.Itoa(port))
	q.Set("type", "tcp")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; qy-dash-checker/2.0)")

	client := c.HTTPClient
	if client == nil {
		client = netutil.NewSafeHTTPClient(6*time.Second, nil)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("国内探测接口返回 HTTP %d", resp.StatusCode)
	}

	var res DomesticProbeResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&res); err != nil {
		return nil, fmt.Errorf("解析国内探测接口返回失败: %w", err)
	}

	return &res, nil
}
