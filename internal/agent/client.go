package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"qy-xray/internal/model"
)

// Config represents client configuration for qy-agent
type Config struct {
	ServerURL string        // e.g. "http://panel.example.com:2026"
	Secret    string        // Agent Secret
	NodeName  string        // Optional custom node name
	Interval  time.Duration // Sampling and report interval
}

// Client represents the active background agent daemon
type Client struct {
	cfg        Config
	clientID   string
	collector  *Collector
	httpClient *http.Client
	targetAddr string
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

func (c *Client) reportOnce() {
	stats := c.collector.Collect(c.clientID)

	// Measure round-trip ping latency to Master
	latency := MeasurePingLatency(c.targetAddr, 2*time.Second)
	stats.PingLatencyMs = latency

	report := &model.AgentReport{
		ClientID: c.clientID,
		Secret:   c.cfg.Secret,
		Name:     c.cfg.NodeName,
		Stats:    stats,
	}

	payload, err := json.Marshal(report)
	if err != nil {
		return
	}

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
