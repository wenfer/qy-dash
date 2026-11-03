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
}

// DefaultNotificationConfig returns default configuration with safe event presets
func DefaultNotificationConfig() *NotificationConfig {
	return &NotificationConfig{
		TelegramEnabled:       false,
		TelegramAPIHost:       "https://api.telegram.org",
		WebhookEnabled:        false,
		NotifyOnServerOffline: true,
		NotifyOnServerOnline:  true,
		NotifyOnServerExpiry:  true,
	}
}

// NotificationEvent represents the kind of alert
type NotificationEvent string

const (
	EventServerOffline NotificationEvent = "server_offline"
	EventServerOnline  NotificationEvent = "server_online"
	EventServerExpiry  NotificationEvent = "server_expiry"
	EventTest          NotificationEvent = "test"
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
