package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
)

// GFWCheckTargetResult holds check details for a single IP address
type GFWCheckTargetResult struct {
	IP           string          `json:"ip"`
	IPVersion    string          `json:"ip_version"` // "v4" or "v6"
	OverseasOpen bool            `json:"overseas_open"`
	ChinaOpen    *bool           `json:"china_open,omitempty"` // nil if no domestic probe available
	Status       model.GFWStatus `json:"status"`               // "normal", "blocked", "unknown"
	LatencyMs    float64         `json:"latency_ms,omitempty"`
	Diagnosis    string          `json:"diagnosis"`
}

// GFWCheckResponse is returned to caller / API
type GFWCheckResponse struct {
	ServerID     string                `json:"server_id"`
	CheckedAt    time.Time             `json:"checked_at"`
	PortsChecked []int                 `json:"ports_checked"`
	V4Result     *GFWCheckTargetResult `json:"v4_result,omitempty"`
	V6Result     *GFWCheckTargetResult `json:"v6_result,omitempty"`
	Summary      string                `json:"summary"`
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
		HTTPClient: &http.Client{
			Timeout: 6 * time.Second,
		},
	}
}

// CheckServer tests reachability of server's IPv4 and IPv6 ports from overseas and domestic vantage points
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

	// 1. Determine ports to test
	seenPorts := make(map[int]bool)
	for _, n := range nodes {
		if n.ListenPort > 0 && !seenPorts[n.ListenPort] {
			seenPorts[n.ListenPort] = true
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

	primaryPort := resp.PortsChecked[0]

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
			resp.V4Result = c.checkTarget(ctx, v4, "v4", primaryPort, customProbeURL)
		}()
	}

	if v6 != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp.V6Result = c.checkTarget(ctx, v6, "v6", primaryPort, customProbeURL)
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
	port int,
	customProbeURL string,
) *GFWCheckTargetResult {
	res := &GFWCheckTargetResult{
		IP:        ip,
		IPVersion: ipVer,
		Status:    model.GFWStatusUnknown,
	}

	// Step 1: Overseas reachability check
	overseasRes := c.PortChecker.CheckPort(ctx, ip, port, 3*time.Second)
	res.OverseasOpen = overseasRes.Status == "open"
	res.LatencyMs = overseasRes.LatencyMs

	if !res.OverseasOpen {
		res.Status = model.GFWStatusUnknown
		res.Diagnosis = fmt.Sprintf("海外直连端口 %d 不可达 (%s)，服务可能未运行或安全组拦截", port, overseasRes.Status)
		return res
	}

	// Step 2: Domestic reachability check
	if strings.TrimSpace(customProbeURL) != "" {
		probeRes, err := c.probeViaDomesticEndpoint(ctx, customProbeURL, ip, port)
		if err == nil && probeRes != nil {
			open := probeRes.Open || probeRes.Status == "open"
			res.ChinaOpen = &open
			if open {
				res.Status = model.GFWStatusNormal
				res.Diagnosis = fmt.Sprintf("海外与国内测试均通畅 (端口 %d 可达)", port)
			} else {
				res.Status = model.GFWStatusBlocked
				res.Diagnosis = fmt.Sprintf("⚠️ 端口 %d 海外连接正常，但国内探测握手失败，疑似被 GFW 阻断", port)
			}
			return res
		}
	}

	// Step 3: Default behavior when no domestic probe endpoint is configured
	// We report overseas status is open, and flag status as normal or unknown
	res.Status = model.GFWStatusNormal
	res.Diagnosis = fmt.Sprintf("海外端口 %d 通畅；未配置国内探测节点，可通过控制台直连校验", port)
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

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("国内探测接口返回 HTTP %d", resp.StatusCode)
	}

	var res DomesticProbeResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, fmt.Errorf("解析国内探测接口返回失败: %w", err)
	}

	return &res, nil
}
