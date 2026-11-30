package agent

import (
	"bytes"
	"context"
	"crypto/rand"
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
	"time"

	"qy-dash/internal/model"

	"github.com/gorilla/websocket"
)

// Config represents client configuration for qy-agent
type Config struct {
	ServerURL string        // e.g. "http://panel.example.com:2026"
	Secret    string        // Agent Secret
	ClientID  string        // Optional explicit client ID (overrides generated ID)
	NodeName  string        // Optional custom node name
	Interval  time.Duration // Sampling and report interval
	Version   string        // Agent version, e.g. "2.0.0"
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
	cleaner    *DiskCleaner
	httpClient *http.Client
	targetAddr string
	// ipMu 保护下面三个字段：探测在独立 goroutine 中进行，
	// 与主循环（reportOnce）的读取并发发生，无同步即为数据竞争。
	ipMu         sync.RWMutex
	detectedIPv4 string
	detectedIPv6 string
	lastIPCheck  time.Time
	// ipCheckBusy 保证同一时刻最多只有一个公网 IP 探测在途
	ipCheckBusy bool

	// Multiplexed Tunnel State
	wsConn   *websocket.Conn
	wsSendMu sync.Mutex
	sessMu   sync.RWMutex
	sessions map[uint32]*agentTerminalSession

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

	return &Client{
		cfg:        cfg,
		clientID:   clientID,
		collector:  NewCollector(),
		geo:        newGeoFetcher(),
		cleaner:    NewDiskCleaner(),
		httpClient: &http.Client{
			Timeout: 8 * time.Second,
			Transport: &http.Transport{
				Proxy: http.ProxyFromEnvironment,
				DialContext: (&net.Dialer{
					Timeout:   5 * time.Second,
					KeepAlive: 30 * time.Second,
				}).DialContext,
				ForceAttemptHTTP2:   true,
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 10,
				IdleConnTimeout:     90 * time.Second,
				TLSHandshakeTimeout: 5 * time.Second,
			},
		},
		targetAddr: targetAddr,
		sessions:   make(map[uint32]*agentTerminalSession),
	}, nil
}

// Start begins periodic metric reporting to the master server
func (c *Client) Start(ctx context.Context) error {
	fmt.Printf("🚀 QY-Agent 启动成功!\n")
	fmt.Printf("📍 Client ID: %s\n", c.clientID)
	fmt.Printf("📡 服务端地址: %s\n", c.cfg.ServerURL)
	fmt.Printf("⏱️ 上报间隔: %v\n\n", c.cfg.Interval)

	ticker := time.NewTicker(c.cfg.Interval)
	defer ticker.Stop()

	// 首次启动时先进行一次快速同步探测（最多等待 1.5 秒），避免首发心跳包因异步并发漏报 IPv4
	c.initPublicIPs(ctx, 1500*time.Millisecond)

	// Initial report
	c.reportOnce(ctx)

	// Maintain persistent control channel for passive reverse connections
	go c.runControlLoop(ctx)

	for {
		select {
		case <-ctx.Done():
			fmt.Println("🛑 QY-Agent 收到退出信号，已停止运行")
			return nil
		case <-ticker.C:
			c.reportOnce(ctx)
		}
	}
}

// 公网 IP 探测的节流参数。
const (
	// ipCheckInterval 探测成功后到下次探测的间隔。
	ipCheckInterval = 5 * time.Minute
	// ipCheckRetryDelay 探测失败后的重试间隔。
	//
	// 原实现的守卫把「距上次检查的时间」与「是否已拿到 IP」用 && 连接：
	// 在无 IPv6 且所有 IPv4 出口均不可达时（有 IPv6 的机器是常态，
	// 出口被封的机器则会走到这里），两个条件永远不同时满足，
	// 于是每 3 秒新建一个探测 goroutine，每天泄漏 2.8 万个，
	// 每个还内含最多 5 次 HTTP 请求。失败重试必须存在，但要**有上界**。
	ipCheckRetryDelay = time.Minute
)

// updatePublicIPs 刷新本机公网 IP。
//
// 修复的两个问题：
//  1. goroutine 泄漏——原守卫在「拿不到任何 IP」时永不成立，
//     导致每次心跳都新建一个探测 goroutine。现改为单飞 + 有上界的节流。
//  2. 数据竞争——探测 goroutine 写 detectedIPv4/6、主循环读，
//     原本无任何同步，go test -race 必然报竞态。现统一由 ipMu 保护。
//
// 探测接受 ctx：进程退出时未完成的 HTTP 请求会被立即取消，不会残留。
func (c *Client) updatePublicIPs(ctx context.Context) {
	// 1. 扫描本机网卡取全局单播 IPv6（纯本地系统调用，耗时 < 0.1ms，轻量同步执行）
	// 当用户在 VPS 上刚配置完 IPv6 时，网卡立即生效，心跳即可秒级感知，无需干等下个 5 分钟外部探测周期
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

	if !c.beginIPCheck() {
		return
	}

	// 2. 外部公网 IP 需要走网络，放到后台，避免阻塞心跳
	go c.discoverPublicIPs(ctx)
}

// beginIPCheck 决定是否发起一次公网 IP 探测。
//
// 两个独立闸门：
//   - 单飞：已有探测在途时直接返回，杜绝并发叠加
//   - 节流：距上次检查不足间隔时返回；**与是否拿到 IP 无关**，
//     这是修复泄漏的关键——失败也要有重试上界
func (c *Client) beginIPCheck() bool {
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
			client := &http.Client{Timeout: timeout}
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

	client := &http.Client{Timeout: 3 * time.Second}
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

func isPrivateIPv6(ip net.IP) bool {
	return len(ip) >= 2 && (ip[0]&0xfe == 0xfc || (ip[0] == 0xfe && (ip[1]&0xc0) == 0x80))
}

func (c *Client) reportOnce(ctx context.Context) {
	c.updatePublicIPs(ctx)
	stats := c.collector.Collect(c.clientID)

	// Autonomous disk auto-cleaning guard for small disks & NAT VPS
	if stats != nil && stats.DiskTotal > 0 {
		c.cleaner.CheckAndClean(ctx, stats.DiskTotal, stats.DiskUsed, stats.DiskPercent)
	}

	// Measure round-trip ping latency to Master
	latency := MeasurePingLatency(c.targetAddr, 2*time.Second)
	stats.PingLatencyMs = latency

	ver := c.cfg.Version
	if ver == "" {
		ver = "dev"
	}
	stats.AgentVersion = ver

	ipv4, ipv6 := c.publicIPs()
	// 归属地由 Agent 在**本机**探测：Cloudflare trace 只能反映发起请求方的
	// 国家，服务端代查会得到面板服务器的归属地，对节点是错的。
	// geoFetcher 内部有24 小时缓存，不会每 3 秒打一次外部请求。
	countryCode := c.geo.CountryCode(ctx, ipv4)

	c.regMu.RLock()
	isRegistered := c.registered
	lastCC := c.lastSentCC
	c.regMu.RUnlock()

	report := &model.AgentReport{
		ClientID: c.clientID,
		Secret:   c.cfg.Secret,
		Stats:    stats,
	}

	if !isRegistered {
		// 首次注册上报：携带节点自定义名称、全量地址及归属地
		report.Name = c.cfg.NodeName
		report.IPv4 = ipv4
		report.IPv6 = ipv6
		report.CountryCode = countryCode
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
		if countryCode != lastCC {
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
		c.lastSentCC = countryCode
		c.regMu.Unlock()
	}

	// 1. Prioritize sending report over multiplexed single tunnel if connected
	if err := c.sendTunnelFrame(model.FrameReport, 0, payload); err == nil {
		onReportSuccess()
		return
	}

	// 2. Fallback to HTTP POST if tunnel is not established yet
	reqURL := fmt.Sprintf("%s/api/v1/agent/report", c.cfg.ServerURL)
	req, err := http.NewRequest(http.MethodPost, reqURL, bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "qy-agent/2.0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		fmt.Printf("[%s] ❌ 上报失败: %v\n", time.Now().Format("15:04:05"), err)
		return
	}
	defer func() {
		// 无论何种状态码均读取完响应体，确保 Go 底层 HTTP 连接能够放回空闲池复用（Keep-Alive），
		// 杜绝高频心跳导致成千上万个 TIME_WAIT 短连接堆积耗尽端口与连接数
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	if resp.StatusCode == http.StatusOK {
		onReportSuccess()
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
	q := u.Query()
	q.Set("client_id", c.clientID)
	q.Set("secret", c.cfg.Secret)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (c *Client) sendTunnelFrame(frameType byte, sessionID uint32, payload []byte) error {
	c.wsSendMu.Lock()
	defer c.wsSendMu.Unlock()
	if c.wsConn == nil {
		return fmt.Errorf("tunnel not connected")
	}
	_ = c.wsConn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	frame := model.EncodeFrame(frameType, sessionID, payload)
	err := c.wsConn.WriteMessage(websocket.BinaryMessage, frame)
	if err != nil {
		// 写失败说明底层 TCP 已半开异常或对端已重置，立即关闭并置空连接，
		// 避免主上报循环阻塞在死链上，并让后续心跳能无缝回退至 HTTP POST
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
		header.Set("User-Agent", "qy-agent/2.0")

		conn, _, err := dialer.DialContext(ctx, wsURL, header)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
				if backoff < 10*time.Second {
					backoff *= 2
				}
				continue
			}
		}

		c.wsSendMu.Lock()
		c.wsConn = conn
		c.wsSendMu.Unlock()

		connectedAt := time.Now()
		backoff = 1 * time.Second
		fmt.Printf("[%s] 🔗 单一多路复用隧道已就绪 (0-RTT 终端支持)\n", time.Now().Format("15:04:05"))

		// 发送立即探测帧，预热双向全双工通道并防止反代空闲断连
		_ = c.sendTunnelFrame(model.FramePing, 0, nil)

		// Heartbeat ping in background
		pingDone := make(chan struct{})
		go func() {
			ticker := time.NewTicker(20 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-pingDone:
					return
				case <-ticker.C:
					if err := c.sendTunnelFrame(model.FramePing, 0, nil); err != nil {
						return
					}
				}
			}
		}()

		// Read multiplexed frames from server
		readErr := c.handleTunnelFrames(ctx, conn)

		close(pingDone)
		_ = conn.Close()

		c.wsSendMu.Lock()
		c.wsConn = nil
		c.wsSendMu.Unlock()

		c.closeAllSessions()

		// 若连接寿命极短（如两秒内被服务端顶掉或重置），说明存在进程互踢或网络抖动，应用退避防止高频死循环
		if time.Since(connectedAt) < 2*time.Second {
			if backoff < 15*time.Second {
				backoff *= 2
			}
		}

		if readErr != nil && !errors.Is(readErr, context.Canceled) {
			fmt.Printf("[%s] ⚠️ 隧道断开 (原因: %v)，准备重连...\n", time.Now().Format("15:04:05"), readErr)
		} else {
			fmt.Printf("[%s] ⚠️ 隧道断开，准备重连...\n", time.Now().Format("15:04:05"))
		}
	}
}

func (c *Client) handleTunnelFrames(ctx context.Context, conn *websocket.Conn) error {
	// 设置 60 秒读超时（远大于 20 秒 Ping 周期），探测半开死链
	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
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
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))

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
			// keepalive ack - 已通过上面的 SetReadDeadline 重置健康计时器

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
}

func (c *Client) performSelfUpgrade(downloadURL string) {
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

	tmpPath := execPath + ".tmp"
	req, err := http.NewRequest("GET", downloadURL, nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", "qy-agent-updater/2.0")

	// Use dedicated HTTP client with generous timeout for downloading binary
	upgradeClient := &http.Client{Timeout: 90 * time.Second}
	resp, err := upgradeClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		fmt.Printf("[%s] ❌ 下载新版 Agent 失败 (URL: %s): %v\n", time.Now().Format("15:04:05"), downloadURL, err)
		return
	}
	defer resp.Body.Close()

	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		fmt.Printf("[%s] ❌ 创建临时升级文件失败: %v\n", time.Now().Format("15:04:05"), err)
		return
	}
	_, err = io.Copy(out, resp.Body)
	_ = out.Close()
	if err != nil {
		_ = os.Remove(tmpPath)
		return
	}

	_ = os.Chmod(tmpPath, 0755)

	// Unlink old binary first to avoid ETXTBSY (text file busy) on Linux
	_ = os.Remove(execPath)
	if err := os.Rename(tmpPath, execPath); err != nil {
		_ = os.Remove(tmpPath)
		fmt.Printf("[%s] ❌ 替换可执行文件失败: %v\n", time.Now().Format("15:04:05"), err)
		return
	}

	fmt.Printf("[%s] ✔ Agent 二进制已热替换，准备重启进程生效...\n", time.Now().Format("15:04:05"))

	// 优先使用 systemctl 重启自身服务 (Systemd 环境)
	cmd := exec.Command("systemctl", "restart", "qy-agent")
	if err := cmd.Start(); err == nil {
		time.Sleep(500 * time.Millisecond)
		os.Exit(0)
	}

	// 支持 OpenRC 重启自身服务 (Alpine Linux 等环境)
	cmd = exec.Command("rc-service", "qy-agent", "restart")
	if err := cmd.Start(); err == nil {
		time.Sleep(500 * time.Millisecond)
		os.Exit(0)
	}

	// 非 systemd / OpenRC 环境退出，让外层守护进程自动拉起
	os.Exit(0)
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

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		resp := model.RemoteFetchResp{Error: fmt.Sprintf("构造请求失败: %v", err)}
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

	client := &http.Client{
		Timeout: timeout,
	}

	httpResp, err := client.Do(httpReq)
	if err != nil {
		resp := model.RemoteFetchResp{Error: fmt.Sprintf("代拉网络请求失败: %v", err)}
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
	ctx, cancel := context.WithTimeout(parentCtx, 25*time.Second)
	defer cancel()

	res := ExecutePingBatch(ctx, batch)
	resBytes, err := json.Marshal(res)
	if err != nil {
		return
	}
	_ = c.sendTunnelFrame(model.FramePingResult, sessionID, resBytes)
}
