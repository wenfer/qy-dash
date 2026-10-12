package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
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

	"qy-xray/internal/model"

	"github.com/gorilla/websocket"
)

// Config represents client configuration for qy-agent
type Config struct {
	ServerURL string        // e.g. "http://panel.example.com:2026"
	Secret    string        // Agent Secret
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
	cfg          Config
	clientID     string
	collector    *Collector
	httpClient   *http.Client
	targetAddr   string
	detectedIPv4 string
	detectedIPv6 string
	lastIPCheck  time.Time

	// Multiplexed Tunnel State
	wsConn       *websocket.Conn
	wsSendMu     sync.Mutex
	sessMu       sync.RWMutex
	sessions     map[uint32]*agentTerminalSession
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

	clientID := loadOrGenerateClientID()

	return &Client{
		cfg:        cfg,
		clientID:   clientID,
		collector:  NewCollector(),
		httpClient: &http.Client{Timeout: 8 * time.Second},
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

	// Initial report
	c.reportOnce()

	// Maintain persistent control channel for passive reverse connections
	go c.runControlLoop(ctx)

	for {
		select {
		case <-ctx.Done():
			fmt.Println("🛑 QY-Agent 收到退出信号，已停止运行")
			return nil
		case <-ticker.C:
			c.reportOnce()
		}
	}
}

func (c *Client) updatePublicIPs() {
	if time.Since(c.lastIPCheck) < 5*time.Minute && (c.detectedIPv4 != "" || c.detectedIPv6 != "") {
		return
	}
	c.lastIPCheck = time.Now()

	// 1. Check local network interfaces for global unicast IPv6
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, addr := range addrs {
			if ipNet, ok := addr.(*net.IPNet); ok && !ipNet.IP.IsLoopback() {
				ip := ipNet.IP
				if ip.To4() == nil && ip.IsGlobalUnicast() && !isPrivateIPv6(ip) {
					c.detectedIPv6 = ip.String()
					break
				}
			}
		}
	}

	// 2. Query public IPv4 via fast HTTP in background
	go func() {
		client := &http.Client{Timeout: 3 * time.Second}
		for _, ep := range []string{"https://api.ipify.org", "https://ip.sb", "https://checkip.amazonaws.com"} {
			if resp, err := client.Get(ep); err == nil && resp.StatusCode == http.StatusOK {
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				str := strings.TrimSpace(string(body))
				if parsed := net.ParseIP(str); parsed != nil && parsed.To4() != nil {
					c.detectedIPv4 = str
					break
				}
			}
		}

		if c.detectedIPv6 == "" {
			for _, ep := range []string{"https://api6.ipify.org", "https://ipv6.icanhazip.com"} {
				if resp, err := client.Get(ep); err == nil && resp.StatusCode == http.StatusOK {
					body, _ := io.ReadAll(resp.Body)
					resp.Body.Close()
					str := strings.TrimSpace(string(body))
					if parsed := net.ParseIP(str); parsed != nil && parsed.To4() == nil {
						c.detectedIPv6 = str
						break
					}
				}
			}
		}
	}()
}

func isPrivateIPv6(ip net.IP) bool {
	return len(ip) >= 2 && (ip[0]&0xfe == 0xfc || (ip[0] == 0xfe && (ip[1]&0xc0) == 0x80))
}

func (c *Client) reportOnce() {
	c.updatePublicIPs()
	stats := c.collector.Collect(c.clientID)

	// Measure round-trip ping latency to Master
	latency := MeasurePingLatency(c.targetAddr, 2*time.Second)
	stats.PingLatencyMs = latency

	ver := c.cfg.Version
	if ver == "" {
		ver = "dev"
	}
	stats.AgentVersion = ver

	report := &model.AgentReport{
		ClientID: c.clientID,
		Secret:   c.cfg.Secret,
		Name:     c.cfg.NodeName,
		IPv4:     c.detectedIPv4,
		IPv6:     c.detectedIPv6,
		Version:  ver,
		Stats:    stats,
	}

	payload, err := json.Marshal(report)
	if err != nil {
		return
	}

	// 1. Prioritize sending report over multiplexed single tunnel if connected
	if err := c.sendTunnelFrame(model.FrameReport, 0, payload); err == nil {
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
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		fmt.Printf("[%s] ⚠️ 服务端返回错误 (HTTP %d): %s\n", time.Now().Format("15:04:05"), resp.StatusCode, strings.TrimSpace(string(body)))
	}
}

func loadOrGenerateClientID() string {
	paths := []string{
		"/etc/qy-agent/client.id",
		filepath.Join(os.Getenv("HOME"), ".qy-agent", "client.id"),
		"client.id",
	}

	for _, p := range paths {
		if data, err := os.ReadFile(p); err == nil {
			id := strings.TrimSpace(string(data))
			if len(id) >= 8 {
				return id
			}
		}
	}

	// Read machine-id if available
	if data, err := os.ReadFile("/etc/machine-id"); err == nil {
		id := strings.TrimSpace(string(data))
		if len(id) >= 16 {
			saveClientID(paths[0], id[:16])
			return id[:16]
		}
	}

	// Generate random 16-hex client ID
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
	frame := model.EncodeFrame(frameType, sessionID, payload)
	return c.wsConn.WriteMessage(websocket.BinaryMessage, frame)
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

		backoff = 1 * time.Second
		fmt.Printf("[%s] 🔗 单一多路复用隧道已就绪 (0-RTT 终端支持)\n", time.Now().Format("15:04:05"))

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
		c.handleTunnelFrames(ctx, conn)

		close(pingDone)
		_ = conn.Close()

		c.wsSendMu.Lock()
		c.wsConn = nil
		c.wsSendMu.Unlock()

		c.closeAllSessions()
		fmt.Printf("[%s] ⚠️ 隧道断开，准备重连...\n", time.Now().Format("15:04:05"))
	}
}

func (c *Client) handleTunnelFrames(ctx context.Context, conn *websocket.Conn) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		msgType, data, err := conn.ReadMessage()
		if err != nil {
			return
		}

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
			// keepalive ack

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
		arch := runtime.GOARCH
		downloadURL = fmt.Sprintf("%s/api/v1/agent/bin/%s", c.cfg.ServerURL, arch)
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
		return
	}

	// 支持 OpenRC 重启自身服务 (Alpine Linux 等环境)
	cmd = exec.Command("rc-service", "qy-agent", "restart")
	if err := cmd.Start(); err == nil {
		return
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
	out, err := cmd.CombinedOutput()

	var exitCode byte = 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = byte(exitErr.ExitCode())
		} else {
			exitCode = 1
		}
	}

	respPayload := make([]byte, 1+len(out))
	respPayload[0] = exitCode
	copy(respPayload[1:], out)

	_ = c.sendTunnelFrame(model.FrameExecResp, sessionID, respPayload)
}

