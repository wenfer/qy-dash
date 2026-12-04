package netutil

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultMaxRedirects = 3

var privateCIDRs = func() []*net.IPNet {
	cidrs := []string{
		"0.0.0.0/8",
		"10.0.0.0/8",
		"100.64.0.0/10",
		"127.0.0.0/8",
		"169.254.0.0/16",
		"172.16.0.0/12",
		"192.0.0.0/24",
		"192.168.0.0/16",
		"224.0.0.0/4",
		"240.0.0.0/4",
		"::1/128",
		"::/128",
		"fc00::/7",
		"fe80::/10",
		"2001:db8::/32",
		"64:ff9b::/96",
	}
	var nets []*net.IPNet
	for _, c := range cidrs {
		if _, n, err := net.ParseCIDR(c); err == nil {
			nets = append(nets, n)
		}
	}
	return nets
}()

// DefaultIPGuard rejects private, loopback, CGNAT, link-local, metadata, and reserved IP ranges.
func DefaultIPGuard(ip net.IP) error {
	if ip == nil {
		return fmt.Errorf("目标 IP 为空")
	}
	target := ip
	if v4 := ip.To4(); v4 != nil {
		target = v4
	}
	for _, n := range privateCIDRs {
		if n.Contains(target) {
			return fmt.Errorf("目标 %s 命中内网/保留网段 %s，已拒绝（SSRF 防护）", target, n.String())
		}
	}
	return nil
}

// ValidateHTTPURL parses rawURL, enforces http/https scheme, and validates resolved IPs against guard.
func ValidateHTTPURL(ctx context.Context, rawURL string, guard func(net.IP) error) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("解析 URL 失败: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("仅支持 http/https 协议，拒绝 %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("URL 缺少主机名")
	}
	return validateHost(ctx, host, guard)
}

func validateHost(ctx context.Context, host string, guard func(net.IP) error) error {
	if guard == nil {
		guard = DefaultIPGuard
	}
	if ip := net.ParseIP(host); ip != nil {
		return guard(ip)
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return fmt.Errorf("解析目标主机 %s 失败: %w", host, err)
	}
	if len(addrs) == 0 {
		return fmt.Errorf("目标主机 %s 未解析到任何地址", host)
	}
	for _, a := range addrs {
		if err := guard(a.IP); err != nil {
			return fmt.Errorf("目标主机 %s 解析到 %s: %w", host, a.IP, err)
		}
	}
	return nil
}

// NewSafeHTTPClient builds an *http.Client that enforces SSRF guards at DialContext and redirect time.
func NewSafeHTTPClient(timeout time.Duration, guard func(net.IP) error) *http.Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if guard == nil {
		guard = DefaultIPGuard
	}
	dialer := &net.Dialer{Timeout: timeout}

	dialCtx := func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("拆分拨号地址失败: %w", err)
		}
		if ip := net.ParseIP(host); ip != nil {
			if err := guard(ip); err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, network, addr)
		}
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("解析目标主机 %s 失败: %w", host, err)
		}
		if len(addrs) == 0 {
			return nil, fmt.Errorf("目标主机 %s 未解析到任何地址", host)
		}
		var lastErr error
		for _, a := range addrs {
			if err := guard(a.IP); err != nil {
				lastErr = err
				continue
			}
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(a.IP.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("目标主机 %s 无可用地址", host)
		}
		return nil, lastErr
	}

	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext:           dialCtx,
			TLSHandshakeTimeout:   timeout,
			ResponseHeaderTimeout: timeout,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= defaultMaxRedirects {
				return fmt.Errorf("重定向次数超过 %d 跳，拒绝跟随", defaultMaxRedirects)
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("重定向目标使用不允许的 scheme %q", req.URL.Scheme)
			}
			origin := via[0].URL
			if origin.Scheme == "https" && req.URL.Scheme == "http" {
				return fmt.Errorf("拒绝 https→http 降级重定向（目标 %s）", req.URL.Host)
			}
			if !strings.EqualFold(origin.Host, req.URL.Host) {
				req.Header.Del("Authorization")
			}
			return validateHost(req.Context(), req.URL.Hostname(), guard)
		},
	}
}
