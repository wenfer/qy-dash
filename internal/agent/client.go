package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/netutil"

	"github.com/gorilla/websocket"
)

const neutralUserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// Config represents client configuration for qy-agent
type Config struct {
	ServerURL            string        // e.g. "http://panel.example.com:2026"
	Secret               string        // Agent Secret
	ClientID             string        // Optional explicit client ID (overrides generated ID)
	NodeName             string        // Optional custom node name
	Interval             time.Duration // Sampling and report interval
	Version              string        // Agent version, e.g. "2.0.0"
	StealthReport        bool          // Stealth mode: longer jittered interval & high-conn suppression
	StealthIntervalSec   int           // Stealth interval seconds (15-600, default 60)
	StealthConnThreshold int           // Pause reporting when TCP/conntrack active connections >= threshold (default 300)
	StealthNoTunnel      bool          // Disable persistent WS tunnel under stealth mode (0 persistent conns)
}

type agentTerminalSession struct {
	sessionID uint32
	pty       PTY
	closed    bool
	closeMu   sync.Mutex
}

// Client represents the active background agent daemon
type Client struct {
	cfg       Config
	clientID  string
	collector *Collector
	// geo 探测本机出口归属地（带24 小时缓存）
	geo        *geoFetcher
	cleaner       *DiskCleaner
	httpClient    *http.Client
	extHTTPClient *http.Client
	targetAddr    string
	serverHost    string
	// ipMu 保护下面四个字段：探测在独立 goroutine 中进行，
	// 与主循环（reportOnce）的读取并发发生，无同步即为数据竞争。
	ipMu         sync.RWMutex
	detectedIPv4 string
	detectedIPv6 string
	panelLocalIP string
	lastIPCheck  time.Time
	// ipCheckBusy 保证同一时刻最多只有一个公网 IP 探测在途
	ipCheckBusy bool

	// Multiplexed Tunnel State
	wsConn      *websocket.Conn
	wsWriter    *model.PrioritizedTunnelWriter
	wsSendMu    sync.Mutex
	wsReadyCh   chan struct{}
	wsReadyOnce sync.Once
	sessMu      sync.RWMutex
	sessions    map[uint32]*agentTerminalSession
	fileMgr     *agentFileManager
	tunnelMgr   *agentTunnelManager

	// Runtime Reporting & Stealth Policy State
	policyMu             sync.RWMutex
	stealthReport        bool
	stealthInterval      time.Duration
	stealthConnThreshold int
	stealthNoTunnel      bool
	policyCh             chan struct{}
	tunnelPolicyCh       chan struct{}
	lastSkipLogAt        time.Time

	// In-tunnel RTT measurement (reuses WS tunnel instead of extra TCP handshakes)
	rttMu         sync.RWMutex
	pingSentAt    time.Time
	tunnelRTTMs   int64
	hasTunnelRTT  bool
	lastTCPPingAt time.Time
	upgrading     atomic.Bool

	// Registration State: 仅首次注册汇报主机名及全量静态字段，心跳仅汇报动态指标
	regMu        sync.RWMutex
	registered   bool
	lastSentIPv4 string
	lastSentIPv6 string
	lastSentCC   string
}

// NewClient initializes a new agent client
func NewClient(cfg Config) (*Client, error) {
	if cfg.ServerURL == "" {
		return nil, fmt.Errorf("server URL 不能为空")
	}
	cfg.ServerURL = strings.TrimRight(cfg.ServerURL, "/")

	if cfg.Interval <= 0 {
		cfg.Interval = 3 * time.Second
	}

	u, err := url.Parse(cfg.ServerURL)
	if err != nil {
		return nil, fmt.Errorf("无效的 server URL: %w", err)
	}

	targetAddr := u.Host
	if !strings.Contains(targetAddr, ":") {
		if u.Scheme == "https" {
			targetAddr += ":443"
		} else {
			targetAddr += ":80"
		}
	}

	clientID := resolveClientID(cfg.ClientID)
	stealthInterval := time.Duration(model.NormalizeStealthIntervalSec(cfg.StealthIntervalSec)) * time.Second
	stealthConnThreshold := model.NormalizeStealthConnThreshold(cfg.StealthConnThreshold)

	baseDialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	c := &Client{
		cfg:        cfg,
		clientID:   clientID,
		collector:  NewCollector(),
		geo:        newGeoFetcher(),
		cleaner:    NewDiskCleaner(),
		targetAddr: targetAddr,
		serverHost: u.Hostname(),
		extHTTPClient: &http.Client{
			Timeout: 4 * time.Second,
			Transport: &http.Transport{
				Proxy: http.ProxyFromEnvironment,
				DialContext: (&net.Dialer{
					Timeout:   3 * time.Second,
					KeepAlive: 15 * time.Second,
				}).DialContext,
				MaxIdleConns:        2,
				MaxIdleConnsPerHost: 1,
				MaxConnsPerHost:     2,
				IdleConnTimeout:     30 * time.Second,
				TLSHandshakeTimeout: 4 * time.Second,
			},
		},
		wsReadyCh:            make(chan struct{}),
		sessions:             make(map[uint32]*agentTerminalSession),
		stealthReport:        cfg.StealthReport || cfg.StealthNoTunnel,
		stealthInterval:      stealthInterval,
		stealthConnThreshold: stealthConnThreshold,
		stealthNoTunnel:      cfg.StealthNoTunnel && (cfg.StealthReport || cfg.StealthNoTunnel),
		policyCh:             make(chan struct{}, 1),
		tunnelPolicyCh:       make(chan struct{}, 1),
	}
	c.fileMgr = newAgentFileManager(c.sendTunnelFrameCtx)
	c.tunnelMgr = newAgentTunnelManager(c.sendTunnelFrameCtx)
	c.httpClient = &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				conn, dialErr := baseDialer.DialContext(ctx, network, addr)
				if dialErr == nil && conn != nil {
					c.recordPanelConnAddrs(conn.LocalAddr(), conn.RemoteAddr())
				}
				return conn, dialErr
			},
			ForceAttemptHTTP2:   true,
			MaxIdleConns:        4,
			MaxIdleConnsPerHost: 1,
			MaxConnsPerHost:     2,
			IdleConnTimeout:     120 * time.Second,
			TLSHandshakeTimeout: 5 * time.Second,
		},
	}
	return c, nil
}

// Start begins periodic metric reporting to the master server
func (c *Client) Start(ctx context.Context) error {
	stealth, interval, threshold := c.currentPolicy()
	noTunnel := c.isNoTunnelActive()
	fmt.Printf("🚀 QY-Agent 启动成功!\n")
	fmt.Printf("📍 Client ID: %s\n", c.clientID)
	fmt.Printf("📡 服务端地址: %s\n", c.cfg.ServerURL)
	if stealth {
		if noTunnel {
			fmt.Printf("🕶️  静默上报模式: 已启用 [无常驻连接] (间隔 ~%v ±15%%, 活跃连接 >= %d 时暂停上报)\n\n", interval, threshold)
		} else {
			fmt.Printf("🕶️  静默上报模式: 已启用 (间隔 ~%v ±15%%, 活跃连接 >= %d 时暂停上报)\n\n", interval, threshold)
		}
	} else {
		fmt.Printf("⏱️ 上报间隔: %v\n\n", c.baseInterval())
	}

	// Start control loop first and briefly wait for tunnel readiness (unless no-tunnel stealth mode).
	go c.runControlLoop(ctx)
	if !noTunnel && c.wsReadyCh != nil {
		readyTimer := time.NewTimer(1200 * time.Millisecond)
		select {
		case <-c.wsReadyCh:
		case <-readyTimer.C:
		case <-ctx.Done():
			readyTimer.Stop()
			return nil
		}
		readyTimer.Stop()
	}

	if stealth {
		// In stealth mode, avoid third-party external HTTP IP lookups at startup; scan local IPv6 only.
		c.scanLocalIPv6()
	} else {
		c.initPublicIPs(ctx, 1500*time.Millisecond)
	}

	// Initial report
	c.reportOnce(ctx)

	timer := time.NewTimer(c.nextReportDelay())
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			fmt.Println("🛑 QY-Agent 收到退出信号，已停止运行")
			return nil
		case <-c.policyCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(c.nextReportDelay())
		case <-timer.C:
			c.reportOnce(ctx)
			timer.Reset(c.nextReportDelay())
		}
	}
}

func (c *Client) currentPolicy() (stealth bool, interval time.Duration, threshold int) {
	c.policyMu.RLock()
	stealth = c.stealthReport
	interval = c.stealthInterval
	threshold = c.stealthConnThreshold
	c.policyMu.RUnlock()
	if interval <= 0 {
		interval = time.Duration(model.DefaultStealthIntervalSec) * time.Second
	}
	if threshold <= 0 {
		threshold = model.DefaultStealthConnThreshold
	}
	return stealth, interval, threshold
}

func (c *Client) baseInterval() time.Duration {
	if c.cfg.Interval > 0 {
		return c.cfg.Interval
	}
	return 3 * time.Second
}

func (c *Client) nextReportDelay() time.Duration {
	stealth, interval, _ := c.currentPolicy()
	if !stealth {
		return c.baseInterval()
	}
	return jitterDuration(interval, 0.15)
}

func (c *Client) wsKeepaliveDelay() time.Duration {
	stealth, _, _ := c.currentPolicy()
	if !stealth {
		return 20 * time.Second
	}
	return jitterDuration(50*time.Second, 0.10)
}

func (c *Client) wsReadTimeout() time.Duration {
	stealth, _, _ := c.currentPolicy()
	if stealth {
		return 180 * time.Second
	}
	return 60 * time.Second
}

func (c *Client) isNoTunnelActive() bool {
	c.policyMu.RLock()
	active := c.stealthReport && c.stealthNoTunnel
	c.policyMu.RUnlock()
	return active
}

func (c *Client) applyRuntimeConfig(cfg model.AgentRuntimeConfig) {
	interval := time.Duration(model.NormalizeStealthIntervalSec(cfg.StealthIntervalSec)) * time.Second
	threshold := model.NormalizeStealthConnThreshold(cfg.StealthConnThreshold)
	noTunnel := cfg.StealthReport && cfg.StealthNoTunnel

	c.policyMu.Lock()
	prevNoTunnel := c.stealthReport && c.stealthNoTunnel
	changed := c.stealthReport != cfg.StealthReport ||
		c.stealthInterval != interval ||
		c.stealthConnThreshold != threshold ||
		c.stealthNoTunnel != noTunnel
	c.stealthReport = cfg.StealthReport
	c.stealthInterval = interval
	c.stealthConnThreshold = threshold
	c.stealthNoTunnel = noTunnel
	c.policyMu.Unlock()

	if !changed {
		return
	}
	if cfg.StealthReport {
		if noTunnel {
			fmt.Printf("[%s] 🕶️ 服务端已切换为静默上报策略 [无常驻连接] (间隔 ~%v, 活跃连接 >= %d 暂停上报)\n",
				time.Now().Format("15:04:05"), interval, threshold)
		} else {
			fmt.Printf("[%s] 🕶️ 服务端已切换为静默上报策略 (间隔 ~%v, 活跃连接 >= %d 暂停上报)\n",
				time.Now().Format("15:04:05"), interval, threshold)
		}
	} else {
		fmt.Printf("[%s] ⏱️ 服务端已恢复常规上报策略 (间隔 %v)\n",
			time.Now().Format("15:04:05"), c.baseInterval())
	}

	if noTunnel {
		// Drop any persistent WS socket immediately when switching into zero-tunnel mode.
		c.dropTunnelConn(nil)
		c.closeAllSessions()
		if c.httpClient != nil {
			c.httpClient.CloseIdleConnections()
		}
	}

	if noTunnel != prevNoTunnel && c.tunnelPolicyCh != nil {
		select {
		case c.tunnelPolicyCh <- struct{}{}:
		default:
		}
	}
	if c.policyCh != nil {
		select {
		case c.policyCh <- struct{}{}:
		default:
		}
	}
}

func jitterDuration(base time.Duration, ratio float64) time.Duration {
	if base <= 0 {
		return time.Second
	}
	if ratio <= 0 {
		return base
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return base
	}
	v := binary.LittleEndian.Uint64(b[:])
	// Map uint64 uniformly to [-ratio, +ratio]
	unit := (float64(v) / float64(^uint64(0)))*2.0 - 1.0
	d := time.Duration(float64(base) * (1.0 + unit*ratio))
	if d < time.Second {
		return time.Second
	}
	return d
}

func (c *Client) isTunnelConnected() bool {
	c.wsSendMu.Lock()
	connected := c.wsConn != nil
	c.wsSendMu.Unlock()
	return connected
}

func (c *Client) externalClient() *http.Client {
	if c.extHTTPClient != nil {
		return c.extHTTPClient
	}
	return &http.Client{Timeout: 4 * time.Second}
}

// 公网 IP 探测的节流参数。
const (
	// ipCheckInterval 探测成功后到下次探测的间隔（拉长至 30 分钟以降低所有节点的外部短连接频率）。
	ipCheckInterval   = 30 * time.Minute
	ipCheckRetryDelay = time.Minute
)

func (c *Client) scanLocalIPv6() {
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet.IP.IsLoopback() {
				continue
			}
			ip := ipNet.IP
			if ip.To4() == nil && ip.IsGlobalUnicast() && !isPrivateIPv6(ip) {
				c.setDetectedIP("", ip.String())
				break
			}
		}
	}
}

func (c *Client) updatePublicIPs(ctx context.Context) {
	// 1. 扫描本机网卡取全局单播 IPv6（纯本地系统调用，耗时 < 0.1ms，轻量同步执行）
	c.scanLocalIPv6()

	if !c.beginIPCheck() {
		return
	}

	// 2. 外部公网 IP 需要走网络，放到后台，避免阻塞心跳
	go c.discoverPublicIPs(ctx)
}

func (c *Client) beginIPCheck() bool {
	stealth, _, _ := c.currentPolicy()
	if stealth {
		// In stealth mode, never initiate third-party IP discovery requests; rely on local NIC + panel peer IP.
		return false
	}
	if c.collector != nil {
		_, ctCount, ctMax := c.collector.QuickActiveConnStats()
		if ctMax > 0 && ctCount*100 >= ctMax*70 {
			return false
		}
	}

	c.ipMu.Lock()
	defer c.ipMu.Unlock()

	if c.ipCheckBusy {
		return false
	}
	interval := ipCheckRetryDelay
	if c.detectedIPv4 != "" || c.detectedIPv6 != "" {
		interval = ipCheckInterval
	}
	if !c.lastIPCheck.IsZero() && time.Since(c.lastIPCheck) < interval {
		return false
	}
	c.lastIPCheck = time.Now()
	c.ipCheckBusy = true
	return true
}

func (c *Client) endIPCheck() {
	c.ipMu.Lock()
	c.ipCheckBusy = false
	c.ipMu.Unlock()
}

// setDetectedIP 写入探测结果；空值表示「本次没探到」，不清除已有结果。
func (c *Client) setDetectedIP(ipv4, ipv6 string) {
	c.ipMu.Lock()
	defer c.ipMu.Unlock()
	if ipv4 != "" {
		c.detectedIPv4 = ipv4
	}
	if ipv6 != "" {
		c.detectedIPv6 = ipv6
	}
}

// publicIPs 返回当前已探测到的公网 IP。
func (c *Client) publicIPs() (string, string) {
	c.ipMu.RLock()
	defer c.ipMu.RUnlock()
	return c.detectedIPv4, c.detectedIPv6
}

// initPublicIPs 在 Agent 首次启动时同步扫描网卡并进行一次带超时的公网 IP 探测，
// 避免因首包异步时间差导致首次注册漏报 IPv4。
func (c *Client) initPublicIPs(ctx context.Context, timeout time.Duration) {
	// 1. 本地网卡扫描全局 IPv6
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet.IP.IsLoopback() {
				continue
			}
			ip := ipNet.IP
			if ip.To4() == nil && ip.IsGlobalUnicast() && !isPrivateIPv6(ip) {
				c.setDetectedIP("", ip.String())
				break
			}
		}
	}

	// 2. 若未拿到 IPv4，快速同步探测专用纯 IPv4 端点
	if v4, _ := c.publicIPs(); v4 == "" {
		probeCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		done := make(chan struct{})

		go func() {
			defer close(done)
			client := c.externalClient()
			for _, ep := range []string{"https://api4.ipify.org", "https://checkip.amazonaws.com", "https://4.ident.me"} {
				req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, ep, nil)
				if err != nil {
					continue
				}
				resp, err := client.Do(req)
				if err != nil {
					continue
				}
				body, err := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if err == nil && resp.StatusCode == http.StatusOK {
					str := strings.TrimSpace(string(body))
					if parsed := net.ParseIP(str); parsed != nil && parsed.To4() != nil {
						c.setDetectedIP(str, "")
						return
					}
				}
			}
		}()

		select {
		case <-done:
		case <-probeCtx.Done():
		}
	}
}

// discoverPublicIPs 通过公共 IP 查询服务补齐 IPv4 / IPv6。
func (c *Client) discoverPublicIPs(ctx context.Context) {
	defer c.endIPCheck()

	client := c.externalClient()
	get := func(endpoint string) string {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return ""
		}
		resp, err := client.Do(req)
		if err != nil {
			return ""
		}
		defer func() {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}()
		if resp.StatusCode != http.StatusOK {
			return ""
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(body))
	}

	// 优先查询仅提供 DNS A 记录（强制 IPv4）的纯 IPv4 端点，彻底避免双栈域名被系统的 IPv6 偏好抢占
	for _, ep := range []string{"https://api4.ipify.org", "https://checkip.amazonaws.com", "https://4.ident.me", "https://api.ipify.org", "https://ip.sb"} {
		if str := get(ep); str != "" {
			if parsed := net.ParseIP(str); parsed != nil && parsed.To4() != nil {
				c.setDetectedIP(str, "")
				break
			}
		}
	}

	if _, ipv6 := c.publicIPs(); ipv6 == "" {
		for _, ep := range []string{"https://api6.ipify.org", "https://ipv6.icanhazip.com", "https://6.ident.me", "https://v6.ident.me"} {
			if str := get(ep); str != "" {
				if parsed := net.ParseIP(str); parsed != nil && parsed.To4() == nil {
					c.setDetectedIP("", str)
					break
				}
			}
		}
	}
}

func isPrivateOrLoopbackIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.IsLoopback() || v4.IsPrivate() || (v4[0] == 100 && v4[1]&0xc0 == 0x40)
	}
	return ip.IsLoopback() || ip.IsPrivate()
}

func isLocalDomainName(host string) bool {
	lower := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if lower == "localhost" {
		return true
	}
	for _, suffix := range []string{".local", ".lan", ".internal", ".home.arpa"} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}

var panelProxyFromEnv = http.ProxyFromEnvironment

func isPanelTargetPrivate(serverURL string, remoteIP net.IP) bool {
	u, err := url.Parse(strings.TrimSpace(serverURL))
	if err != nil {
		return false
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return isPrivateOrLoopbackIP(ip)
	}
	if proxyURL, pErr := panelProxyFromEnv(&http.Request{URL: u}); pErr == nil && proxyURL != nil {
		return isLocalDomainName(host)
	}
	return isPrivateOrLoopbackIP(remoteIP)
}

func normalizePanelLocalIP(serverHost string, localIP net.IP) string {
	if localIP == nil || localIP.IsUnspecified() || localIP.IsMulticast() || localIP.IsLinkLocalUnicast() || localIP.IsLinkLocalMulticast() {
		return ""
	}
	if !isPrivateOrLoopbackIP(localIP) {
		return ""
	}
	if v4 := localIP.To4(); v4 != nil {
		return v4.String()
	}
	if localIP.IsLoopback() && strings.EqualFold(strings.TrimSpace(serverHost), "localhost") {
		return "127.0.0.1"
	}
	return localIP.String()
}

func extractIPFromNetAddr(addr net.Addr) net.IP {
	if addr == nil {
		return nil
	}
	switch v := addr.(type) {
	case *net.TCPAddr:
		return v.IP
	case *net.UDPAddr:
		return v.IP
	default:
		host := addr.String()
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if idx := strings.IndexByte(host, '%'); idx != -1 {
			host = host[:idx]
		}
		return net.ParseIP(strings.TrimSpace(host))
	}
}

func (c *Client) recordPanelConnAddrs(localAddr, remoteAddr net.Addr) {
	localIP := extractIPFromNetAddr(localAddr)
	remoteIP := extractIPFromNetAddr(remoteAddr)

	val := ""
	if isPanelTargetPrivate(c.cfg.ServerURL, remoteIP) {
		val = normalizePanelLocalIP(c.serverHost, localIP)
	}

	c.ipMu.Lock()
	c.panelLocalIP = val
	c.ipMu.Unlock()
}

func (c *Client) resolveInitialPanelLocalIP() string {
	host := strings.TrimSpace(c.serverHost)
	if host == "" && c.cfg.ServerURL != "" {
		if u, err := url.Parse(c.cfg.ServerURL); err == nil {
			host = strings.TrimSpace(u.Hostname())
		}
	}
	if host == "" {
		return ""
	}
	if strings.EqualFold(host, "localhost") {
		return "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip == nil || !isPrivateOrLoopbackIP(ip) {
		return ""
	}
	if ip.IsLoopback() {
		if v4 := ip.To4(); v4 != nil {
			return "127.0.0.1"
		}
		return ip.String()
	}
	if c.targetAddr == "" {
		return ""
	}
	conn, err := net.DialTimeout("udp", c.targetAddr, 200*time.Millisecond)
	if err != nil {
		return ""
	}
	localAddr := conn.LocalAddr()
	_ = conn.Close()
	return normalizePanelLocalIP(host, extractIPFromNetAddr(localAddr))
}

func (c *Client) panelLocalAddress() string {
	c.ipMu.RLock()
	val := c.panelLocalIP
	c.ipMu.RUnlock()
	if val != "" {
		return val
	}
	if initIP := c.resolveInitialPanelLocalIP(); initIP != "" {
		c.ipMu.Lock()
		if c.panelLocalIP == "" {
			c.panelLocalIP = initIP
		}
		val = c.panelLocalIP
		c.ipMu.Unlock()
	}
	return val
}

func isPrivateIPv6(ip net.IP) bool {
	return len(ip) >= 2 && (ip[0]&0xfe == 0xfc || (ip[0] == 0xfe && (ip[1]&0xc0) == 0x80))
}

func (c *Client) reportOnce(ctx context.Context) {
	stealth, stealthInterval, connThreshold := c.currentPolicy()
	noTunnel := c.isNoTunnelActive()

	c.regMu.RLock()
	isRegistered := c.registered
	lastCC := c.lastSentCC
	c.regMu.RUnlock()

	activeConns, ctCount, ctMax := 0, 0, 0
	if c.collector != nil {
		activeConns, ctCount, ctMax = c.collector.QuickActiveConnStats()
	}
	stealthCTHigh := ctMax > 0 && ctCount*100 >= ctMax*60
	normalCTHigh := ctMax > 0 && ctCount*100 >= ctMax*70

	if stealth && isRegistered && (activeConns >= connThreshold || stealthCTHigh) {
		c.policyMu.Lock()
		shouldLog := c.lastSkipLogAt.IsZero() || time.Since(c.lastSkipLogAt) >= 5*time.Minute
		if shouldLog {
			c.lastSkipLogAt = time.Now()
		}
		c.policyMu.Unlock()
		if shouldLog {
			fmt.Printf("[%s] 🕶️ 当前活跃连接数 (%d, conntrack=%d/%d) 已触达静默保护阈值 (%d)，本次跳过上报\n",
				time.Now().Format("15:04:05"), activeConns, ctCount, ctMax, connThreshold)
		}
		return
	}

	if stealth {
		c.scanLocalIPv6()
	} else {
		c.updatePublicIPs(ctx)
	}
	stats := c.collector.Collect(c.clientID)
	if activeConns > stats.TCPConnCount {
		// Ensure panel reflects max(tcp+udp, conntrack) when conntrack is larger
		stats.TCPConnCount = activeConns
	}

	// Re-check full active connection count right after collection under stealth mode.
	if stealth && isRegistered && stats != nil && stats.TCPConnCount >= connThreshold {
		return
	}

	// Autonomous disk auto-cleaning guard for small disks & NAT VPS (focus on root filesystem "/")
	if stats != nil && stats.DiskTotal > 0 {
		cleanTotal, cleanUsed, cleanPct := stats.DiskTotal, stats.DiskUsed, stats.DiskPercent
		for _, p := range stats.DiskPartitions {
			if p.MountPoint == "/" && p.Total > 0 {
				cleanTotal, cleanUsed, cleanPct = p.Total, p.Used, p.Percent
				break
			}
		}
		c.cleaner.CheckAndClean(ctx, cleanTotal, cleanUsed, cleanPct)
	}

	// Prefer in-tunnel Ping/Pong RTT to avoid opening extra TCP handshake sockets toward the panel.
	var latency int64
	if c.isTunnelConnected() {
		c.rttMu.RLock()
		if c.hasTunnelRTT {
			latency = c.tunnelRTTMs
		}
		c.rttMu.RUnlock()
	} else if !stealth && !normalCTHigh {
		c.rttMu.Lock()
		canTCPPing := c.lastTCPPingAt.IsZero() || time.Since(c.lastTCPPingAt) >= 30*time.Second
		if canTCPPing {
			c.lastTCPPingAt = time.Now()
		}
		cached := c.tunnelRTTMs
		c.rttMu.Unlock()
		if canTCPPing {
			latency = MeasurePingLatency(c.targetAddr, 2*time.Second)
		} else {
			latency = cached
		}
	}
	stats.PingLatencyMs = latency

	ver := c.cfg.Version
	if ver == "" {
		ver = "dev"
	}
	stats.AgentVersion = ver

	ipv4, ipv6 := c.publicIPs()
	localIP := c.panelLocalAddress()
	countryCode := ""
	if !stealth {
		countryCode = c.geo.CountryCode(ctx, ipv4)
	}

	report := &model.AgentReport{
		ClientID: c.clientID,
		Secret:   c.cfg.Secret,
		LocalIP:  localIP,
		Stats:    stats,
	}

	if !isRegistered {
		// 首次注册上报：携带节点自定义名称、全量地址及归属地
		report.Name = c.cfg.NodeName
		report.IPv4 = ipv4
		report.IPv6 = ipv6
		report.CountryCode = countryCode
		if stealth {
			report.StealthReport = true
			report.StealthIntervalSec = int(stealthInterval.Seconds())
			report.StealthConnThreshold = connThreshold
			report.StealthNoTunnel = noTunnel
		}
	} else {
		// 常规心跳：决不上报节点名称，避免污染或覆盖服务端用户自定义的命名；
		// 主机名等系统静态信息仅初次注册时传递；
		// 探针版本号统一由 stats.agent_version 携带，无需在根对象中重复传递；
		if stats != nil {
			stats.HostName = ""
		}
		// 始终携带最新已探测到的公网 IP，确保服务端网络类型切换（如切为双栈）或重启后能即刻同步最新地址
		report.IPv4 = ipv4
		report.IPv6 = ipv6
		if countryCode != "" && countryCode != lastCC {
			report.CountryCode = countryCode
		}
	}

	payload, err := json.Marshal(report)
	if err != nil {
		return
	}

	onReportSuccess := func() {
		c.regMu.Lock()
		c.registered = true
		c.lastSentIPv4 = ipv4
		c.lastSentIPv6 = ipv6
		if countryCode != "" {
			c.lastSentCC = countryCode
		}
		c.regMu.Unlock()
	}

	// 1. Prioritize sending report over multiplexed single tunnel if connected (and allowed)
	if !noTunnel {
		if err := c.sendTunnelFrame(model.FrameReport, 0, payload); err == nil {
			onReportSuccess()
			return
		}
	}

	// Under stealth mode once registered, avoid opening extra fallback HTTP connections during high connection loads.
	if stealth && isRegistered && (stealthCTHigh || (stats != nil && stats.TCPConnCount >= connThreshold)) {
		return
	}

	// 2. Fallback to HTTP POST (or primary transport when stealth_no_tunnel is active)
	reqURL := fmt.Sprintf("%s/api/v1/agent/report", c.cfg.ServerURL)
	req, err := http.NewRequest(http.MethodPost, reqURL, bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", neutralUserAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		fmt.Printf("[%s] ❌ 上报失败: %v\n", time.Now().Format("15:04:05"), err)
		return
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if c.isNoTunnelActive() && c.httpClient != nil {
			c.httpClient.CloseIdleConnections()
		}
	}()

	if resp.StatusCode == http.StatusOK {
		onReportSuccess()
		var ack struct {
			AgentConfig *model.AgentRuntimeConfig `json:"agent_config"`
		}
		if body, readErr := io.ReadAll(io.LimitReader(resp.Body, 16*1024)); readErr == nil && len(body) > 0 {
			if json.Unmarshal(body, &ack) == nil && ack.AgentConfig != nil {
				c.applyRuntimeConfig(*ack.AgentConfig)
			}
		}
	} else {
		body, _ := io.ReadAll(resp.Body)
		fmt.Printf("[%s] ⚠️ 服务端返回错误 (HTTP %d): %s\n", time.Now().Format("15:04:05"), resp.StatusCode, strings.TrimSpace(string(body)))
	}
}

func defaultClientIDPaths() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	if runtime.GOOS == "windows" {
		progData := os.Getenv("ProgramData")
		paths := []string{}
		if progData != "" {
			paths = append(paths, filepath.Join(progData, "qy-agent", "client.id"))
		}
		if home != "" {
			paths = append(paths, filepath.Join(home, ".qy-agent", "client.id"))
		}
		return append(paths, "client.id")
	}
	paths := []string{"/etc/qy-agent/client.id"}
	if home != "" {
		paths = append(paths, filepath.Join(home, ".qy-agent", "client.id"))
	}
	return append(paths, "client.id")
}

func resolveClientID(explicitID string) string {
	id := strings.TrimSpace(explicitID)
	if len(id) >= 4 && !strings.ContainsAny(id, " \t\r\n/\\") {
		for _, p := range defaultClientIDPaths() {
			if saveClientID(p, id) {
				break
			}
		}
		return id
	}
	return loadOrGenerateClientID()
}

func loadOrGenerateClientID() string {
	paths := defaultClientIDPaths()

	for _, p := range paths {
		if data, err := os.ReadFile(p); err == nil {
			id := strings.TrimSpace(string(data))
			if len(id) >= 8 {
				return id
			}
		}
	}

	// 生成高熵高随机 16 字符 Client ID（杜绝云厂商模板中 /etc/machine-id 相同导致的多机冲突互踢）
	bytes := make([]byte, 8)
	_, _ = rand.Read(bytes)
	newID := hex.EncodeToString(bytes)

	for _, p := range paths {
		if saveClientID(p, newID) {
			break
		}
	}

	return newID
}

func saveClientID(path string, id string) bool {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0755)
	}
	err := os.WriteFile(path, []byte(id), 0644)
	return err == nil
}

func (c *Client) getControlWSURL() (string, error) {
	u, err := url.Parse(c.cfg.ServerURL)
	if err != nil {
		return "", err
	}
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	u.Path = "/api/v1/agent/ws"
	u.RawQuery = ""
	return u.String(), nil
}

func (c *Client) dropTunnelConn(expected *websocket.Conn) {
	c.wsSendMu.Lock()
	if expected != nil && c.wsConn != expected {
		c.wsSendMu.Unlock()
		return
	}
	w := c.wsWriter
	conn := c.wsConn
	c.wsWriter = nil
	c.wsConn = nil
	c.wsSendMu.Unlock()

	if w != nil {
		w.Close()
	} else if conn != nil {
		_ = conn.Close()
	}
}

func (c *Client) sendTunnelFrame(frameType byte, sessionID uint32, payload []byte) error {
	return c.sendTunnelFrameCtx(context.Background(), frameType, sessionID, payload)
}

func (c *Client) sendTunnelFrameCtx(ctx context.Context, frameType byte, sessionID uint32, payload []byte) error {
	c.wsSendMu.Lock()
	w := c.wsWriter
	conn := c.wsConn
	c.wsSendMu.Unlock()

	if w != nil {
		return w.SendFrameCtx(ctx, frameType, sessionID, payload)
	}
	if conn == nil {
		return fmt.Errorf("tunnel not connected")
	}

	c.wsSendMu.Lock()
	defer c.wsSendMu.Unlock()
	if c.wsConn == nil {
		return fmt.Errorf("tunnel not connected")
	}
	_ = c.wsConn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	frame := model.EncodeFrame(frameType, sessionID, payload)
	err := c.wsConn.WriteMessage(websocket.BinaryMessage, frame)
	if err != nil {
		_ = c.wsConn.Close()
		c.wsConn = nil
	}
	return err
}

func (c *Client) runControlLoop(ctx context.Context) {
	wsURL, err := c.getControlWSURL()
	if err != nil {
		fmt.Printf("[%s] ❌ 隧道 URL 解析失败: %v\n", time.Now().Format("15:04:05"), err)
		return
	}

	backoff := 1 * time.Second

	for {
		for c.isNoTunnelActive() {
			if c.tunnelPolicyCh == nil {
				<-ctx.Done()
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-c.tunnelPolicyCh:
			}
		}

		select {
		case <-ctx.Done():
			return
		default:
		}

		dialer := websocket.Dialer{
			HandshakeTimeout: 5 * time.Second,
			Proxy:            http.ProxyFromEnvironment,
		}
		header := http.Header{}
		header.Set("User-Agent", neutralUserAgent)
		header.Set("X-Agent-Client-ID", c.clientID)
		header.Set("X-Agent-Secret", c.cfg.Secret)
		header.Set("X-Agent-Capabilities", model.AgentCapFile+","+model.AgentCapFileOps+","+model.AgentCapTunnel)

		conn, _, err := dialer.DialContext(ctx, wsURL, header)
		if err != nil {
			stealth, _, _ := c.currentPolicy()
			waitDur := backoff
			if stealth && waitDur < 5*time.Second {
				waitDur = 5 * time.Second
			}
			maxBackoff := 10 * time.Second
			if stealth {
				maxBackoff = 60 * time.Second
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(waitDur):
				if backoff < maxBackoff {
					backoff *= 2
					if backoff > maxBackoff {
						backoff = maxBackoff
					}
				}
				continue
			}
		}

		c.recordPanelConnAddrs(conn.LocalAddr(), conn.RemoteAddr())

		writer := model.NewPrioritizedTunnelWriter(conn, 10*time.Second, func(error) {
			c.dropTunnelConn(conn)
		})
		c.wsSendMu.Lock()
		c.wsConn = conn
		c.wsWriter = writer
		c.wsSendMu.Unlock()
		c.wsReadyOnce.Do(func() {
			if c.wsReadyCh != nil {
				close(c.wsReadyCh)
			}
		})

		connectedAt := time.Now()
		backoff = 1 * time.Second
		fmt.Printf("[%s] 🔗 单一多路复用隧道已就绪 (0-RTT 终端支持)\n", time.Now().Format("15:04:05"))

		// Record ping timestamp so the Pong response populates tunnelRTTMs without extra TCP dials
		c.rttMu.Lock()
		c.pingSentAt = time.Now()
		c.rttMu.Unlock()
		_ = c.sendTunnelFrame(model.FramePing, 0, nil)

		// Heartbeat ping in background (dynamic interval based on stealth policy)
		pingDone := make(chan struct{})
		go func() {
			pingTimer := time.NewTimer(c.wsKeepaliveDelay())
			defer pingTimer.Stop()
			for {
				select {
				case <-pingDone:
					return
				case <-pingTimer.C:
					c.rttMu.Lock()
					c.pingSentAt = time.Now()
					c.rttMu.Unlock()
					if err := c.sendTunnelFrame(model.FramePing, 0, nil); err != nil {
						return
					}
					pingTimer.Reset(c.wsKeepaliveDelay())
				}
			}
		}()

		// Read multiplexed frames from server
		readErr := c.handleTunnelFrames(ctx, conn)

		close(pingDone)
		c.dropTunnelConn(conn)

		c.closeAllSessions()

		// 若连接寿命极短（如两秒内被服务端顶掉或重置），说明存在进程互踢或网络抖动，应用退避防止高频死循环
		if time.Since(connectedAt) < 2*time.Second {
			if backoff < 15*time.Second {
				backoff *= 2
			}
		}

		if c.isNoTunnelActive() {
			continue
		}

		if readErr != nil && !errors.Is(readErr, context.Canceled) {
			fmt.Printf("[%s] ⚠️ 隧道断开 (原因: %v)，准备重连...\n", time.Now().Format("15:04:05"), readErr)
		} else {
			fmt.Printf("[%s] ⚠️ 隧道断开，准备重连...\n", time.Now().Format("15:04:05"))
		}
	}
}

func (c *Client) handleTunnelFrames(ctx context.Context, conn *websocket.Conn) error {
	conn.SetReadLimit(model.AgentMaxWSReadLimit)
	// 设置读超时（常规 60s，静默模式 180s），探测半开死链
	_ = conn.SetReadDeadline(time.Now().Add(c.wsReadTimeout()))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(c.wsReadTimeout()))
		return nil
	})

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		msgType, data, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		_ = conn.SetReadDeadline(time.Now().Add(c.wsReadTimeout()))

		if msgType != websocket.BinaryMessage {
			continue
		}

		frameType, sessionID, payload, ok := model.DecodeFrame(data)
		if !ok {
			continue
		}

		switch frameType {
		case model.FramePing:
			_ = c.sendTunnelFrame(model.FramePong, 0, nil)

		case model.FramePong:
			c.rttMu.Lock()
			if !c.pingSentAt.IsZero() {
				rtt := time.Since(c.pingSentAt).Milliseconds()
				if rtt >= 0 {
					c.tunnelRTTMs = rtt
					c.hasTunnelRTT = true
				}
			}
			c.rttMu.Unlock()

		case model.FrameConfigPush:
			var cfg model.AgentRuntimeConfig
			if err := json.Unmarshal(payload, &cfg); err == nil {
				c.applyRuntimeConfig(cfg)
				_ = conn.SetReadDeadline(time.Now().Add(c.wsReadTimeout()))
			}

		case model.FrameTermOpen:
			cols, rows, _ := model.DecodeWindowSize(payload)
			go c.openTerminalSession(sessionID, cols, rows)

		case model.FrameTermData:
			if sess := c.getSession(sessionID); sess != nil {
				_, _ = sess.pty.Write(payload)
			}

		case model.FrameTermResize:
			cols, rows, _ := model.DecodeWindowSize(payload)
			if sess := c.getSession(sessionID); sess != nil {
				_ = sess.pty.SetWinsize(cols, rows)
			}

		case model.FrameTermClose:
			c.closeSession(sessionID)

		case model.FrameUpgrade:
			downloadURL := string(payload)
			go c.performSelfUpgrade(downloadURL)

		case model.FrameExecCmd:
			script := string(payload)
			go c.handleExecCommand(sessionID, script)

		case model.FrameFetchReq:
			go c.handleRemoteFetch(sessionID, payload)

		case model.FramePingTask:
			go c.handlePingTasks(ctx, sessionID, payload)

		case model.FrameFileListReq, model.FrameFileStatReq, model.FrameFileOpen, model.FrameFileMutateReq,
			model.FrameFileData, model.FrameFileAck, model.FrameFileEOF, model.FrameFileClose:
			if c.fileMgr != nil {
				c.fileMgr.HandleFrame(frameType, sessionID, payload)
			}

		case model.FrameTunnelOpen, model.FrameTunnelData, model.FrameTunnelWindow,
			model.FrameTunnelClose, model.FrameTunnelCloseWrite:
			if c.tunnelMgr != nil {
				c.tunnelMgr.HandleFrame(frameType, sessionID, payload)
			}
		}
	}
}

func (c *Client) openTerminalSession(sessionID uint32, cols, rows int) {
	ptySession, err := StartPTY(cols, rows)
	if err != nil {
		fmt.Printf("[%s] ❌ 启动 PTY 终端失败: %v\n", time.Now().Format("15:04:05"), err)
		_ = c.sendTunnelFrame(model.FrameTermClose, sessionID, []byte(err.Error()))
		return
	}

	sess := &agentTerminalSession{
		sessionID: sessionID,
		pty:       ptySession,
	}

	c.sessMu.Lock()
	c.sessions[sessionID] = sess
	c.sessMu.Unlock()

	// Read PTY stdout -> Send FrameTermData over the single WebSocket
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ptySession.Read(buf)
			if n > 0 {
				if err := c.sendTunnelFrame(model.FrameTermData, sessionID, buf[:n]); err != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}

		c.closeSession(sessionID)
		_ = c.sendTunnelFrame(model.FrameTermClose, sessionID, nil)
	}()
}

func (c *Client) getSession(sessionID uint32) *agentTerminalSession {
	c.sessMu.RLock()
	defer c.sessMu.RUnlock()
	return c.sessions[sessionID]
}

func (c *Client) closeSession(sessionID uint32) {
	c.sessMu.Lock()
	sess, ok := c.sessions[sessionID]
	if ok {
		delete(c.sessions, sessionID)
	}
	c.sessMu.Unlock()

	if ok && sess != nil {
		sess.closeMu.Lock()
		if !sess.closed {
			sess.closed = true
			_ = sess.pty.Close()
		}
		sess.closeMu.Unlock()
	}
}

func (c *Client) closeAllSessions() {
	c.sessMu.Lock()
	var list []*agentTerminalSession
	for sid, sess := range c.sessions {
		list = append(list, sess)
		delete(c.sessions, sid)
	}
	c.sessMu.Unlock()

	for _, sess := range list {
		sess.closeMu.Lock()
		if !sess.closed {
			sess.closed = true
			_ = sess.pty.Close()
		}
		sess.closeMu.Unlock()
	}

	if c.fileMgr != nil {
		c.fileMgr.CloseAll()
	}
	if c.tunnelMgr != nil {
		c.tunnelMgr.CloseAll()
	}
}

func (c *Client) performSelfUpgrade(downloadURL string) {
	if !c.upgrading.CompareAndSwap(false, true) {
		fmt.Printf("[%s] ⏳ 已有升级任务在执行中，跳过重复触发\n", time.Now().Format("15:04:05"))
		return
	}
	defer c.upgrading.Store(false)

	fmt.Printf("[%s] 🚀 收到服务端升级指令，开始自动更新 Agent...\n", time.Now().Format("15:04:05"))
	if downloadURL == "" {
		downloadURL = fmt.Sprintf("%s/api/v1/agent/bin/%s-%s", c.cfg.ServerURL, runtime.GOOS, runtime.GOARCH)
	}

	execPath, err := os.Executable()
	if err != nil {
		fmt.Printf("[%s] ❌ 获取自身执行路径失败: %v\n", time.Now().Format("15:04:05"), err)
		return
	}
	if realPath, err := filepath.EvalSymlinks(execPath); err == nil && realPath != "" {
		execPath = realPath
	}

	req, err := http.NewRequest("GET", downloadURL, nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", neutralUserAgent)

	// Use dedicated single-shot HTTP client with keepalives disabled so upgrade leaves no idle socket
	upgradeClient := &http.Client{
		Timeout:   90 * time.Second,
		Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DisableKeepAlives: true},
	}
	resp, err := upgradeClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		fmt.Printf("[%s] ❌ 下载新版 Agent 失败 (URL: %s): %v\n", time.Now().Format("15:04:05"), downloadURL, err)
		return
	}
	defer resp.Body.Close()

	out, err := os.CreateTemp(filepath.Dir(execPath), ".qy-agent-upgrade-*")
	if err != nil {
		fmt.Printf("[%s] ❌ 创建临时升级文件失败: %v\n", time.Now().Format("15:04:05"), err)
		return
	}
	tmpPath := out.Name()

	const maxAgentSize = 100 << 20
	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, maxAgentSize+1)
	written, err := io.Copy(io.MultiWriter(out, hasher), limited)
	_ = out.Close()
	if err != nil || written <= 0 || written > maxAgentSize {
		_ = os.Remove(tmpPath)
		fmt.Printf("[%s] ❌ 写入新版 Agent 失败 (bytes=%d): %v\n", time.Now().Format("15:04:05"), written, err)
		return
	}

	if expectedHash := strings.TrimSpace(resp.Header.Get("X-Agent-SHA256")); expectedHash != "" {
		actualHash := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(expectedHash, actualHash) {
			_ = os.Remove(tmpPath)
			fmt.Printf("[%s] ❌ 新版 Agent SHA-256 校验失败 (want=%s got=%s)，已中止升级\n", time.Now().Format("15:04:05"), expectedHash, actualHash)
			return
		}
	}

	if err := os.Chmod(tmpPath, 0755); err != nil {
		_ = os.Remove(tmpPath)
		fmt.Printf("[%s] ❌ 设置执行权限失败: %v\n", time.Now().Format("15:04:05"), err)
		return
	}

	// Smoke-test the downloaded binary before replacing the live executable
	smokeCtx, smokeCancel := context.WithTimeout(context.Background(), 5*time.Second)
	smokeOut, smokeErr := exec.CommandContext(smokeCtx, tmpPath, "-v").CombinedOutput()
	smokeCancel()
	if smokeErr != nil || !strings.Contains(string(smokeOut), "qy-dash-agent") {
		_ = os.Remove(tmpPath)
		fmt.Printf("[%s] ❌ 新版 Agent 自检失败，已保留原程序: %v\n", time.Now().Format("15:04:05"), smokeErr)
		return
	}

	// On Unix, rename(2) atomically replaces the running binary without leaving a gap where execPath is missing.
	if runtime.GOOS == "windows" {
		backupPath := execPath + ".old"
		_ = os.Remove(backupPath)
		_ = os.Rename(execPath, backupPath)
	}
	if err := os.Rename(tmpPath, execPath); err != nil {
		_ = os.Remove(tmpPath)
		fmt.Printf("[%s] ❌ 替换可执行文件失败: %v\n", time.Now().Format("15:04:05"), err)
		return
	}

	fmt.Printf("[%s] ✔ Agent 二进制已热替换，准备重启进程生效...\n", time.Now().Format("15:04:05"))

	svcName := agentServiceName()
	// 优先使用 systemctl 重启自身服务 (Systemd 环境)
	cmd := exec.Command("systemctl", "restart", svcName)
	if err := cmd.Start(); err == nil {
		time.Sleep(500 * time.Millisecond)
		os.Exit(0)
	}

	// 支持 OpenRC 重启自身服务 (Alpine Linux 等环境)
	cmd = exec.Command("rc-service", svcName, "restart")
	if err := cmd.Start(); err == nil {
		time.Sleep(500 * time.Millisecond)
		os.Exit(0)
	}

	// 非 systemd / OpenRC 环境退出，让外层守护进程自动拉起
	os.Exit(0)
}

func agentServiceName() string {
	raw := strings.TrimSpace(os.Getenv("AGENT_SERVICE_NAME"))
	if raw == "" {
		return "qy-agent"
	}
	var sb strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			sb.WriteRune(r)
		}
	}
	if sb.Len() == 0 {
		return "qy-agent"
	}
	return sb.String()
}

func (c *Client) handleExecCommand(sessionID uint32, script string) {
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	shell := "sh"
	if _, err := exec.LookPath("bash"); err == nil {
		shell = "bash"
	}
	cmd := exec.CommandContext(ctx, shell, "-c", script)

	// 注入面板连接上下文（用于策略路由豁免等场景，避免管理隧道被误断）
	env := os.Environ()
	c.wsSendMu.Lock()
	wsConn := c.wsConn
	c.wsSendMu.Unlock()
	if wsConn != nil {
		if rAddr := wsConn.RemoteAddr(); rAddr != nil {
			if rHost, _, err := net.SplitHostPort(rAddr.String()); err == nil && rHost != "" {
				env = append(env, "QY_PANEL_IP="+rHost)
			}
		}
	}
	cmd.Env = env

	pr, pw, pipeErr := os.Pipe()
	if pipeErr != nil {
		out, err := cmd.CombinedOutput()
		exitCode := execExitCode(err)
		respPayload := make([]byte, 1+len(out))
		respPayload[0] = exitCode
		copy(respPayload[1:], out)
		_ = c.sendTunnelFrame(model.FrameExecResp, sessionID, respPayload)
		return
	}
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		errMsg := err.Error()
		respPayload := make([]byte, 1+len(errMsg))
		respPayload[0] = 1
		copy(respPayload[1:], errMsg)
		_ = c.sendTunnelFrame(model.FrameExecResp, sessionID, respPayload)
		return
	}
	// 父进程关闭写端，确保子进程退出后 Read 能收到 EOF
	_ = pw.Close()

	streamDone := make(chan struct{})
	go func() {
		defer close(streamDone)
		buf := make([]byte, 4096)
		for {
			n, readErr := pr.Read(buf)
			if n > 0 {
				_ = c.sendTunnelFrame(model.FrameExecOutput, sessionID, buf[:n])
			}
			if readErr != nil {
				break
			}
		}
		_ = pr.Close()
	}()

	err := cmd.Wait()
	<-streamDone

	exitCode := execExitCode(err)
	_ = c.sendTunnelFrame(model.FrameExecResp, sessionID, []byte{exitCode})
}

func execExitCode(err error) byte {
	if err == nil {
		return 0
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		return byte(exitErr.ExitCode())
	}
	return 1
}

func redactURLError(err error) string {
	if err == nil {
		return ""
	}
	var ue *url.Error
	if errors.As(err, &ue) && ue != nil {
		sanitizedURL := "<redacted>"
		if parsed, parseErr := url.Parse(ue.URL); parseErr == nil && parsed.Host != "" {
			sanitizedURL = parsed.Scheme + "://" + parsed.Host + "/..."
		}
		return fmt.Sprintf("%s %s: %v", ue.Op, sanitizedURL, ue.Err)
	}
	return err.Error()
}

func (c *Client) handleRemoteFetch(sessionID uint32, payload []byte) {
	var req model.RemoteFetchReq
	if err := json.Unmarshal(payload, &req); err != nil {
		resp := model.RemoteFetchResp{Error: fmt.Sprintf("反序列化代拉请求失败: %v", err)}
		respBytes, _ := json.Marshal(resp)
		_ = c.sendTunnelFrame(model.FrameFetchResp, sessionID, respBytes)
		return
	}

	timeout := 30 * time.Second
	if req.TimeoutSec > 0 {
		timeout = time.Duration(req.TimeoutSec) * time.Second
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	if err := netutil.ValidateHTTPURL(ctx, req.URL, nil); err != nil {
		resp := model.RemoteFetchResp{Error: fmt.Sprintf("代拉 URL 安全校验未通过: %s", redactURLError(err))}
		respBytes, _ := json.Marshal(resp)
		_ = c.sendTunnelFrame(model.FrameFetchResp, sessionID, respBytes)
		return
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		resp := model.RemoteFetchResp{Error: fmt.Sprintf("构造请求失败: %s", redactURLError(err))}
		respBytes, _ := json.Marshal(resp)
		_ = c.sendTunnelFrame(model.FrameFetchResp, sessionID, respBytes)
		return
	}

	for k, v := range req.Headers {
		if k != "" && v != "" {
			httpReq.Header.Set(k, v)
		}
	}
	if httpReq.Header.Get("User-Agent") == "" {
		httpReq.Header.Set("User-Agent", "clash-verge/2.0.14")
	}
	if req.ETag != "" {
		httpReq.Header.Set("If-None-Match", req.ETag)
	}

	client := netutil.NewSafeHTTPClient(timeout, nil)
	if tr, ok := client.Transport.(*http.Transport); ok {
		tr.DisableKeepAlives = true
	}

	httpResp, err := client.Do(httpReq)
	if err != nil {
		resp := model.RemoteFetchResp{Error: fmt.Sprintf("代拉网络请求失败: %s", redactURLError(err))}
		respBytes, _ := json.Marshal(resp)
		_ = c.sendTunnelFrame(model.FrameFetchResp, sessionID, respBytes)
		return
	}
	defer httpResp.Body.Close()

	respHeaders := make(map[string]string)
	for k, v := range httpResp.Header {
		if len(v) > 0 {
			respHeaders[k] = v[0]
		}
	}

	// 限制读取上限 10MB，与服务端 fetcher 规格对齐
	bodyBytes, err := io.ReadAll(io.LimitReader(httpResp.Body, 10<<20+1))
	if err != nil {
		resp := model.RemoteFetchResp{Error: fmt.Sprintf("读取响应体失败: %v", err)}
		respBytes, _ := json.Marshal(resp)
		_ = c.sendTunnelFrame(model.FrameFetchResp, sessionID, respBytes)
		return
	}
	if len(bodyBytes) > 10<<20 {
		resp := model.RemoteFetchResp{Error: "上游响应体超过 10MB 上限"}
		respBytes, _ := json.Marshal(resp)
		_ = c.sendTunnelFrame(model.FrameFetchResp, sessionID, respBytes)
		return
	}

	resp := model.RemoteFetchResp{
		StatusCode: httpResp.StatusCode,
		Headers:    respHeaders,
		Body:       string(bodyBytes),
	}
	respBytes, _ := json.Marshal(resp)
	_ = c.sendTunnelFrame(model.FrameFetchResp, sessionID, respBytes)
}

func (c *Client) handlePingTasks(parentCtx context.Context, sessionID uint32, payload []byte) {
	var batch model.PingTaskDispatchBatch
	if err := json.Unmarshal(payload, &batch); err != nil {
		return
	}
	stealth, _, threshold := c.currentPolicy()
	if c.collector != nil {
		activeConns, ctCount, ctMax := c.collector.QuickActiveConnStats()
		stealthSkip := stealth && (activeConns >= threshold || (ctMax > 0 && ctCount*100 >= ctMax*60))
		normalSkip := ctMax > 0 && ctCount*100 >= ctMax*80
		if stealthSkip || normalSkip {
			emptyRes := model.PingTaskResultBatch{Results: []model.PingTaskResultItem{}}
			if resBytes, err := json.Marshal(emptyRes); err == nil {
				_ = c.sendTunnelFrame(model.FramePingResult, sessionID, resBytes)
			}
			return
		}
	}
	ctx, cancel := context.WithTimeout(parentCtx, 25*time.Second)
	defer cancel()

	res := ExecutePingBatch(ctx, batch)
	resBytes, err := json.Marshal(res)
	if err != nil {
		return
	}
	_ = c.sendTunnelFrame(model.FramePingResult, sessionID, resBytes)
}
