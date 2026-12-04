package model

// NotificationConfig holds Telegram and Webhook connection & alert parameters
type NotificationConfig struct {
	// Telegram configuration
	TelegramEnabled  bool   `json:"telegram_enabled"`
	TelegramBotToken string `json:"telegram_bot_token"`
	TelegramChatID   string `json:"telegram_chat_id"`
	TelegramAPIHost  string `json:"telegram_api_host,omitempty"` // Default: https://api.telegram.org

	// Webhook configuration
	WebhookEnabled bool   `json:"webhook_enabled"`
	WebhookURL     string `json:"webhook_url"`
	WebhookSecret  string `json:"webhook_secret,omitempty"` // X-Webhook-Secret header

	// Event triggers
	NotifyOnServerOffline bool `json:"notify_on_server_offline"` // Triggered when server heartbeat times out
	NotifyOnServerOnline  bool `json:"notify_on_server_online"`  // Triggered when an offline server recovers
	NotifyOnServerExpiry  bool `json:"notify_on_server_expiry"`  // Triggered when VPS is expiring within 7/3/1 days

	// Resource threshold alerts
	NotifyOnResourceAlert    bool    `json:"notify_on_resource_alert"`
	CPUAlertThreshold        float64 `json:"cpu_alert_threshold"`         // 0 = disabled, e.g. 90 (%)
	MemAlertThreshold        float64 `json:"mem_alert_threshold"`         // 0 = disabled, e.g. 90 (%)
	DiskAlertThreshold       float64 `json:"disk_alert_threshold"`        // 0 = disabled, e.g. 90 (%)
	LoadAlertThreshold       float64 `json:"load_alert_threshold"`        // 0 = disabled, Load1 threshold
	ResourceAlertDurationSec int     `json:"resource_alert_duration_sec"` // Sustained breach duration in seconds
	ResourceAlertCooldownMin int     `json:"resource_alert_cooldown_min"` // Cooldown minutes between repeat alerts

	// Monthly traffic quota alerts
	NotifyOnTrafficQuota     bool    `json:"notify_on_traffic_quota"`
	TrafficQuotaThresholdPct float64 `json:"traffic_quota_threshold_pct"` // Warning threshold % (e.g. 80), plus 100% exceeded
}

// DefaultNotificationConfig returns default configuration with safe event presets
func DefaultNotificationConfig() *NotificationConfig {
	return &NotificationConfig{
		TelegramEnabled:          false,
		TelegramAPIHost:          "https://api.telegram.org",
		WebhookEnabled:           false,
		NotifyOnServerOffline:    true,
		NotifyOnServerOnline:     true,
		NotifyOnServerExpiry:     true,
		NotifyOnResourceAlert:    false,
		CPUAlertThreshold:        90,
		MemAlertThreshold:        90,
		DiskAlertThreshold:       90,
		LoadAlertThreshold:       0,
		ResourceAlertDurationSec: 60,
		ResourceAlertCooldownMin: 30,
		NotifyOnTrafficQuota:     true,
		TrafficQuotaThresholdPct: 80,
	}
}

// NotificationEvent represents the kind of alert
type NotificationEvent string

const (
	EventServerOffline   NotificationEvent = "server_offline"
	EventServerOnline    NotificationEvent = "server_online"
	EventServerExpiry    NotificationEvent = "server_expiry"
	EventResourceAlert   NotificationEvent = "resource_alert"
	EventResourceRecover NotificationEvent = "resource_recover"
	EventTrafficQuota    NotificationEvent = "traffic_quota"
	EventHealTriggered   NotificationEvent = "heal_triggered"
	EventHealExecuted    NotificationEvent = "heal_executed"
	EventHealPending     NotificationEvent = "heal_pending"
	EventCronFailed      NotificationEvent = "cron_failed"
	EventCronSuccess     NotificationEvent = "cron_success"
	EventTest            NotificationEvent = "test"
)

// NotificationPayload is the payload passed to notify channels
type NotificationPayload struct {
	Event      NotificationEvent `json:"event"`
	Title      string            `json:"title"`
	Message    string            `json:"message"`
	ServerID   string            `json:"server_id,omitempty"`
	ServerName string            `json:"server_name,omitempty"`
	ServerHost string            `json:"server_host,omitempty"`
	Details    map[string]any    `json:"details,omitempty"`
	Timestamp  int64             `json:"timestamp"`
}

// NotificationTestRequest represents a test trigger request
type NotificationTestRequest struct {
	Channel string              `json:"channel"` // "telegram", "webhook", or "all"
	Config  *NotificationConfig `json:"config,omitempty"`
}

// NotificationChannelResult reports single channel outcome
type NotificationChannelResult struct {
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

// NotificationTestResult returns test response for all tested channels
type NotificationTestResult struct {
	Success  bool                       `json:"success"`
	Telegram *NotificationChannelResult `json:"telegram,omitempty"`
	Webhook  *NotificationChannelResult `json:"webhook,omitempty"`
}
