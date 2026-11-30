package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

// Manager coordinates sending alert notifications via Telegram and Webhook
type Manager struct {
	settingsRepo *store.SettingsRepository
	serverRepo   *store.ServerRepository
	crypto       *config.CryptoService
	httpClient   *http.Client

	mu               sync.RWMutex
	cachedConfig     *model.NotificationConfig
	lastStateAlert   map[string]time.Time // key: serverID + ":" + status -> timestamp
	lastExpiryAlerts map[string]string    // key: serverID -> "YYYY-MM-DD"
	resBreachStart   map[string]time.Time // key: serverID + ":" + metric -> first breach time
	resAlertActive   map[string]bool      // key: serverID + ":" + metric -> whether alert fired
	resLastAlert     map[string]time.Time // key: serverID + ":" + metric -> last alert time
	quotaAlertSent   map[string]string    // key: serverID + ":" + level -> cycleKey

	stopChan chan struct{}
}

// NewManager creates a notification manager
func NewManager(
	settingsRepo *store.SettingsRepository,
	serverRepo *store.ServerRepository,
	crypto *config.CryptoService,
) *Manager {
	return &Manager{
		settingsRepo:     settingsRepo,
		serverRepo:       serverRepo,
		crypto:           crypto,
		httpClient:       &http.Client{Timeout: 10 * time.Second},
		lastStateAlert:   make(map[string]time.Time),
		lastExpiryAlerts: make(map[string]string),
		resBreachStart:   make(map[string]time.Time),
		resAlertActive:   make(map[string]bool),
		resLastAlert:     make(map[string]time.Time),
		quotaAlertSent:   make(map[string]string),
		stopChan:         make(chan struct{}),
	}
}

// Start initiates background routines such as the daily VPS renewal checker
func (m *Manager) Start(ctx context.Context) {
	// Initial sweep after 30 seconds, then every 2 hours
	go func() {
		select {
		case <-time.After(30 * time.Second):
			m.checkExpiringServers(ctx)
		case <-m.stopChan:
			return
		case <-ctx.Done():
			return
		}

		ticker := time.NewTicker(2 * time.Hour)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				m.checkExpiringServers(ctx)
			case <-m.stopChan:
				return
			case <-ctx.Done():
				return
			}
		}
	}()
}

// Stop terminates background sweeps
func (m *Manager) Stop() {
	select {
	case <-m.stopChan:
	default:
		close(m.stopChan)
	}
}

// GetConfig reads decrypted notification settings from store
func (m *Manager) GetConfig() (*model.NotificationConfig, error) {
	m.mu.RLock()
	if m.cachedConfig != nil {
		cfg := *m.cachedConfig
		m.mu.RUnlock()
		return &cfg, nil
	}
	m.mu.RUnlock()

	cfg, err := m.settingsRepo.GetNotificationConfig(m.crypto)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.cachedConfig = cfg
	m.mu.Unlock()
	return cfg, nil
}

// SaveConfig validates, encrypts and persists notification settings
func (m *Manager) SaveConfig(cfg *model.NotificationConfig) error {
	if cfg == nil {
		return errors.New("通知配置不能为空")
	}

	// Normalize Telegram API host
	cfg.TelegramAPIHost = strings.TrimRight(strings.TrimSpace(cfg.TelegramAPIHost), "/")
	if cfg.TelegramAPIHost == "" {
		cfg.TelegramAPIHost = "https://api.telegram.org"
	}

	// Basic validation
	if cfg.TelegramEnabled {
		if strings.TrimSpace(cfg.TelegramBotToken) == "" {
			return errors.New("启用 Telegram 通知时，Bot Token 不能为空")
		}
		if strings.TrimSpace(cfg.TelegramChatID) == "" {
			return errors.New("启用 Telegram 通知时，Chat ID 不能为空")
		}
	}

	if cfg.WebhookEnabled {
		u := strings.TrimSpace(cfg.WebhookURL)
		if u == "" {
			return errors.New("启用 Webhook 通知时，Webhook URL 不能为空")
		}
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			return errors.New("Webhook URL 必须以 http:// 或 https:// 开头")
		}
	}

	if err := m.settingsRepo.SaveNotificationConfig(cfg, m.crypto); err != nil {
		return err
	}

	m.mu.Lock()
	m.cachedConfig = cfg
	m.mu.Unlock()
	return nil
}

// OnServerStatusChange handles online/offline transitions with anti-flapping guard
func (m *Manager) OnServerStatusChange(server *model.Server, oldStatus, newStatus model.ServerStatus) {
	if server == nil || oldStatus == newStatus {
		return
	}

	cfg, err := m.GetConfig()
	if err != nil || cfg == nil {
		return
	}
	if !cfg.TelegramEnabled && !cfg.WebhookEnabled {
		return
	}

	now := time.Now()
	key := fmt.Sprintf("%s:%s", server.ID, newStatus)

	m.mu.Lock()
	lastTime, exists := m.lastStateAlert[key]
	// Cooldown: 60 seconds minimum between identical state alerts for the same host
	if exists && now.Sub(lastTime) < 60*time.Second {
		m.mu.Unlock()
		return
	}
	m.lastStateAlert[key] = now
	m.mu.Unlock()

	var payload model.NotificationPayload

	switch newStatus {
	case model.ServerStatusOffline:
		if !cfg.NotifyOnServerOffline {
			return
		}
		payload = model.NotificationPayload{
			Event:      model.EventServerOffline,
			Title:      "🚨【QY-DASH 告警】服务器离线",
			Message:    fmt.Sprintf("服务器「%s」心跳超时，已脱机离线。", server.Name),
			ServerID:   server.ID,
			ServerName: server.Name,
			ServerHost: server.Host,
			Details: map[string]any{
				"status":       "offline",
				"host":         server.Host,
				"network_type": server.NetworkType,
				"country":      server.CountryCode,
			},
			Timestamp: now.Unix(),
		}

	case model.ServerStatusOnline:
		// Only alert on recovery if the node previously transitioned from offline
		if oldStatus != model.ServerStatusOffline || !cfg.NotifyOnServerOnline {
			return
		}
		payload = model.NotificationPayload{
			Event:      model.EventServerOnline,
			Title:      "✅【QY-DASH 恢复】服务器已恢复上线",
			Message:    fmt.Sprintf("服务器「%s」已成功恢复连接并上报心跳。", server.Name),
			ServerID:   server.ID,
			ServerName: server.Name,
			ServerHost: server.Host,
			Details: map[string]any{
				"status":       "online",
				"host":         server.Host,
				"network_type": server.NetworkType,
				"country":      server.CountryCode,
			},
			Timestamp: now.Unix(),
		}

	default:
		return
	}

	// Dispatch asynchronously
	go m.Dispatch(context.Background(), cfg, payload)
}

// Dispatch sends payload across all enabled channels
func (m *Manager) Dispatch(ctx context.Context, cfg *model.NotificationConfig, payload model.NotificationPayload) {
	if cfg.TelegramEnabled {
		go func() {
			if err := m.sendTelegram(ctx, cfg, payload); err != nil {
				log.Printf("[Notify] Telegram 发送告警失败 [%s]: %v", payload.Event, err)
			}
		}()
	}

	if cfg.WebhookEnabled {
		go func() {
			if err := m.sendWebhook(ctx, cfg, payload); err != nil {
				log.Printf("[Notify] Webhook 发送告警失败 [%s]: %v", payload.Event, err)
			}
		}()
	}
}

// SendTest sends an immediate test message across requested channel(s) and reports detailed results
func (m *Manager) SendTest(ctx context.Context, req model.NotificationTestRequest) (*model.NotificationTestResult, error) {
	cfg := req.Config
	if cfg == nil {
		var err error
		cfg, err = m.GetConfig()
		if err != nil {
			return nil, fmt.Errorf("读取通知配置失败: %w", err)
		}
	}

	// Normalize host
	cfg.TelegramAPIHost = strings.TrimRight(strings.TrimSpace(cfg.TelegramAPIHost), "/")
	if cfg.TelegramAPIHost == "" {
		cfg.TelegramAPIHost = "https://api.telegram.org"
	}

	testPayload := model.NotificationPayload{
		Event:      model.EventTest,
		Title:      "🔔【QY-DASH 测试】通知渠道测试",
		Message:    "这是一条来自 QY-DASH 控制台的测试通知。如果您看到此消息，说明通知通道配置正确并已成功联通！",
		ServerName: "QY-DASH-Control-Panel",
		ServerHost: "127.0.0.1",
		Details: map[string]any{
			"test":      true,
			"timestamp": time.Now().Unix(),
		},
		Timestamp: time.Now().Unix(),
	}

	res := &model.NotificationTestResult{
		Success: true,
	}

	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	if channel == "" {
		channel = "all"
	}

	if channel == "telegram" || channel == "all" {
		if strings.TrimSpace(cfg.TelegramBotToken) == "" || strings.TrimSpace(cfg.TelegramChatID) == "" {
			res.Telegram = &model.NotificationChannelResult{
				Success: false,
				Error:   "Telegram Bot Token 或 Chat ID 尚未填写",
			}
			res.Success = false
		} else {
			err := m.sendTelegram(ctx, cfg, testPayload)
			if err != nil {
				res.Telegram = &model.NotificationChannelResult{
					Success: false,
					Error:   err.Error(),
				}
				res.Success = false
			} else {
				res.Telegram = &model.NotificationChannelResult{
					Success: true,
				}
			}
		}
	}

	if channel == "webhook" || channel == "all" {
		if strings.TrimSpace(cfg.WebhookURL) == "" {
			res.Webhook = &model.NotificationChannelResult{
				Success: false,
				Error:   "Webhook URL 尚未填写",
			}
			res.Success = false
		} else {
			err := m.sendWebhook(ctx, cfg, testPayload)
			if err != nil {
				res.Webhook = &model.NotificationChannelResult{
					Success: false,
					Error:   err.Error(),
				}
				res.Success = false
			} else {
				res.Webhook = &model.NotificationChannelResult{
					Success: true,
				}
			}
		}
	}

	return res, nil
}

// sendTelegram sends formatted message to Telegram Bot API
func (m *Manager) sendTelegram(ctx context.Context, cfg *model.NotificationConfig, payload model.NotificationPayload) error {
	token := strings.TrimSpace(cfg.TelegramBotToken)
	chatID := strings.TrimSpace(cfg.TelegramChatID)
	apiHost := cfg.TelegramAPIHost
	if apiHost == "" {
		apiHost = "https://api.telegram.org"
	}

	if token == "" || chatID == "" {
		return errors.New("缺少 Telegram Bot Token 或 Chat ID")
	}

	url := fmt.Sprintf("%s/bot%s/sendMessage", apiHost, token)

	text := formatTelegramHTML(payload)

	reqBody := map[string]any{
		"chat_id":                  chatID,
		"text":                     text,
		"parse_mode":               "HTML",
		"disable_web_page_preview": true,
	}

	jsonBytes, err := json.Marshal(reqBody)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(jsonBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("请求 Telegram 失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("Telegram API 返回错误 (状态码 %d): %s", resp.StatusCode, string(respBody))
	}

	return nil
}

// sendWebhook dispatches JSON payload to user-configured Webhook endpoint
func (m *Manager) sendWebhook(ctx context.Context, cfg *model.NotificationConfig, payload model.NotificationPayload) error {
	targetURL := strings.TrimSpace(cfg.WebhookURL)
	if targetURL == "" {
		return errors.New("缺少 Webhook URL")
	}

	// Payload with extra fields for universal compatibility (Discord, Slack, etc.)
	fullBody := map[string]any{
		"event":       string(payload.Event),
		"title":       payload.Title,
		"message":     payload.Message,
		"content":     fmt.Sprintf("**%s**\n%s", payload.Title, payload.Message), // For Discord
		"text":        fmt.Sprintf("%s\n%s", payload.Title, payload.Message),      // For Slack
		"server_id":   payload.ServerID,
		"server_name": payload.ServerName,
		"server_host": payload.ServerHost,
		"details":     payload.Details,
		"timestamp":   payload.Timestamp,
	}

	secret := strings.TrimSpace(cfg.WebhookSecret)
	if secret != "" {
		fullBody["secret"] = secret
	}

	jsonBytes, err := json.Marshal(fullBody)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(jsonBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "qy-dash-notifier/2.0")
	if secret != "" {
		req.Header.Set("X-Webhook-Secret", secret)
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("请求 Webhook 失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("Webhook 端点返回 HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	return nil
}

// formatTelegramHTML formats the alert into clean, valid Telegram HTML
func formatTelegramHTML(payload model.NotificationPayload) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("<b>%s</b>\n\n", html.EscapeString(payload.Title)))

	if payload.Message != "" {
		sb.WriteString(fmt.Sprintf("%s\n\n", html.EscapeString(payload.Message)))
	}

	if payload.ServerName != "" {
		sb.WriteString(fmt.Sprintf("<b>🖥️ 主机名称:</b> <code>%s</code>\n", html.EscapeString(payload.ServerName)))
	}
	if payload.ServerHost != "" {
		sb.WriteString(fmt.Sprintf("<b>🌐 主机地址:</b> <code>%s</code>\n", html.EscapeString(payload.ServerHost)))
	}

	t := time.Unix(payload.Timestamp, 0).Local().Format("2006-01-02 15:04:05")
	sb.WriteString(fmt.Sprintf("<b>⏰ 告警时间:</b> %s", t))

	return sb.String()
}

// checkExpiringServers sweeps servers and sends expiration notices
func (m *Manager) checkExpiringServers(ctx context.Context) {
	cfg, err := m.GetConfig()
	if err != nil || cfg == nil || !cfg.NotifyOnServerExpiry {
		return
	}
	if !cfg.TelegramEnabled && !cfg.WebhookEnabled {
		return
	}

	servers, err := m.serverRepo.List()
	if err != nil {
		return
	}

	now := time.Now()
	todayStr := now.Format("2006-01-02")

	for _, srv := range servers {
		if srv.ExpiresAt == nil || srv.ExpiresAt.IsZero() {
			continue
		}

		diff := srv.ExpiresAt.Sub(now)
		days := int(math.Ceil(diff.Hours() / 24))

		// Check if matches alert threshold (7 days, 3 days, 1 day, or expired today)
		shouldAlert := false
		var alertDesc string

		if days == 7 {
			shouldAlert = true
			alertDesc = "将在 7 天后到期"
		} else if days == 3 {
			shouldAlert = true
			alertDesc = "将在 3 天后到期"
		} else if days == 1 {
			shouldAlert = true
			alertDesc = "将在明天到期"
		} else if days == 0 {
			shouldAlert = true
			alertDesc = "将于今天到期"
		}

		if !shouldAlert {
			continue
		}

		// Ensure we don't send multiple alerts on the same day for the same server
		m.mu.Lock()
		lastDate := m.lastExpiryAlerts[srv.ID]
		if lastDate == todayStr {
			m.mu.Unlock()
			continue
		}
		m.lastExpiryAlerts[srv.ID] = todayStr
		m.mu.Unlock()

		expiryDateStr := srv.ExpiresAt.Local().Format("2006-01-02")
		msg := fmt.Sprintf("服务器「%s」%s (%s)，请及时续费避免节点中断。", srv.Name, alertDesc, expiryDateStr)
		if srv.Provider != "" {
			msg += fmt.Sprintf(" 服务商: %s。", srv.Provider)
		}

		payload := model.NotificationPayload{
			Event:      model.EventServerExpiry,
			Title:      "⏳【QY-DASH 续费提醒】服务器即将到期",
			Message:    msg,
			ServerID:   srv.ID,
			ServerName: srv.Name,
			ServerHost: srv.Host,
			Details: map[string]any{
				"expires_at": expiryDateStr,
				"days_left":  days,
				"provider":   srv.Provider,
			},
			Timestamp: now.Unix(),
		}

		m.Dispatch(ctx, cfg, payload)
	}
}

// EvaluateServerStats evaluates resource thresholds (CPU/Mem/Disk/Load) and monthly traffic quota.
func (m *Manager) EvaluateServerStats(server *model.Server, stats *model.ProbeStats) {
	if server == nil || stats == nil {
		return
	}
	cfg, err := m.GetConfig()
	if err != nil || cfg == nil {
		return
	}
	if !cfg.TelegramEnabled && !cfg.WebhookEnabled {
		return
	}

	now := time.Now()

	if cfg.NotifyOnResourceAlert {
		m.evaluateResourceMetric(cfg, server, "cpu", "CPU 使用率", "%", stats.CPUPercent, cfg.CPUAlertThreshold, 5.0, now)
		m.evaluateResourceMetric(cfg, server, "mem", "内存使用率", "%", stats.MemPercent, cfg.MemAlertThreshold, 5.0, now)
		m.evaluateResourceMetric(cfg, server, "disk", "磁盘使用率", "%", stats.DiskPercent, cfg.DiskAlertThreshold, 5.0, now)
		if cfg.LoadAlertThreshold > 0 {
			m.evaluateResourceMetric(cfg, server, "load", "系统负载 (Load1)", "", stats.Load1, cfg.LoadAlertThreshold, cfg.LoadAlertThreshold*0.1, now)
		}
	}

	if cfg.NotifyOnTrafficQuota && server.TrafficLimitBytes > 0 {
		m.evaluateTrafficQuota(cfg, server, stats, now)
	}
}

func (m *Manager) evaluateResourceMetric(
	cfg *model.NotificationConfig,
	server *model.Server,
	metricKey, metricLabel, unit string,
	value, threshold, hysteresis float64,
	now time.Time,
) {
	if threshold <= 0 {
		return
	}
	key := server.ID + ":" + metricKey
	dur := time.Duration(cfg.ResourceAlertDurationSec) * time.Second
	if dur <= 0 {
		dur = 60 * time.Second
	}
	cooldown := time.Duration(cfg.ResourceAlertCooldownMin) * time.Minute
	if cooldown <= 0 {
		cooldown = 30 * time.Minute
	}

	m.mu.Lock()
	if value >= threshold {
		start, breaching := m.resBreachStart[key]
		if !breaching {
			m.resBreachStart[key] = now
			m.mu.Unlock()
			return
		}
		if now.Sub(start) < dur {
			m.mu.Unlock()
			return
		}
		lastAlert := m.resLastAlert[key]
		if !lastAlert.IsZero() && now.Sub(lastAlert) < cooldown {
			m.mu.Unlock()
			return
		}
		m.resAlertActive[key] = true
		m.resLastAlert[key] = now
		m.mu.Unlock()

		payload := model.NotificationPayload{
			Event:      model.EventResourceAlert,
			Title:      fmt.Sprintf("⚠️【QY-DASH 资源告警】%s 过高", metricLabel),
			Message:    fmt.Sprintf("服务器「%s」%s 持续达到 %.1f%s（告警阈值 %.1f%s）。", server.Name, metricLabel, value, unit, threshold, unit),
			ServerID:   server.ID,
			ServerName: server.Name,
			ServerHost: server.Host,
			Details: map[string]any{
				"metric":    metricKey,
				"value":     value,
				"threshold": threshold,
			},
			Timestamp: now.Unix(),
		}
		go m.Dispatch(context.Background(), cfg, payload)
		return
	}

	// Recovery with hysteresis
	wasActive := m.resAlertActive[key]
	if value < threshold-hysteresis {
		delete(m.resBreachStart, key)
		if wasActive {
			delete(m.resAlertActive, key)
			m.mu.Unlock()
			payload := model.NotificationPayload{
				Event:      model.EventResourceRecover,
				Title:      fmt.Sprintf("✅【QY-DASH 恢复】%s 已恢复正常", metricLabel),
				Message:    fmt.Sprintf("服务器「%s」%s 已回落至 %.1f%s（低于阈值 %.1f%s）。", server.Name, metricLabel, value, unit, threshold, unit),
				ServerID:   server.ID,
				ServerName: server.Name,
				ServerHost: server.Host,
				Details: map[string]any{
					"metric":    metricKey,
					"value":     value,
					"threshold": threshold,
				},
				Timestamp: now.Unix(),
			}
			go m.Dispatch(context.Background(), cfg, payload)
			return
		}
	}
	m.mu.Unlock()
}

func (m *Manager) evaluateTrafficQuota(cfg *model.NotificationConfig, server *model.Server, stats *model.ProbeStats, now time.Time) {
	limit := uint64(server.TrafficLimitBytes)
	if limit == 0 {
		return
	}
	used := stats.TrafficUsedBytes
	if used == 0 && (stats.MonthTotalSent > 0 || stats.MonthTotalRecv > 0) {
		used = model.ComputeEffectiveTraffic(stats.MonthTotalSent, stats.MonthTotalRecv, server.TrafficCalcMode)
	}
	pct := float64(used) / float64(limit) * 100.0
	warnPct := cfg.TrafficQuotaThresholdPct
	if warnPct <= 0 {
		warnPct = 80
	}

	var level string
	var title string
	if pct >= 100.0 {
		level = "exceeded"
		title = "🚨【QY-DASH 流量告警】月度流量配额已耗尽"
	} else if pct >= warnPct {
		level = "warning"
		title = "⚠️【QY-DASH 流量预警】月度流量接近上限"
	} else {
		return
	}

	_, _, cycleKey := model.TrafficCycleWindow(server.TrafficResetDay, now)
	alertKey := server.ID + ":" + level

	m.mu.Lock()
	if m.quotaAlertSent[alertKey] == cycleKey {
		m.mu.Unlock()
		return
	}
	m.quotaAlertSent[alertKey] = cycleKey
	m.mu.Unlock()

	usedGB := float64(used) / (1024 * 1024 * 1024)
	limitGB := float64(limit) / (1024 * 1024 * 1024)
	payload := model.NotificationPayload{
		Event:      model.EventTrafficQuota,
		Title:      title,
		Message:    fmt.Sprintf("服务器「%s」本周期已用流量 %.2f GB / %.2f GB (%.1f%%)。", server.Name, usedGB, limitGB, pct),
		ServerID:   server.ID,
		ServerName: server.Name,
		ServerHost: server.Host,
		Details: map[string]any{
			"used_bytes":  used,
			"limit_bytes": limit,
			"percent":     pct,
			"cycle_key":   cycleKey,
			"calc_mode":   model.NormalizeTrafficCalcMode(server.TrafficCalcMode),
			"level":       level,
		},
		Timestamp: now.Unix(),
	}
	go m.Dispatch(context.Background(), cfg, payload)
}
