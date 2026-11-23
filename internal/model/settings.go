package model

import "time"

// Predefined configuration keys
const (
	SettingKeyCFAPIToken  = "cf_api_token"
	SettingKeyCFZoneID    = "cf_zone_id"
	SettingKeyCFZoneName  = "cf_zone_name"
	SettingKeyCFDomain    = "cf_domain"
	SettingKeyAuthKey     = "server_auth_key"
	SettingKeyDDNSEnabled = "ddns_enabled"
	SettingKeyNotificationConfig = "notification_config"

	// AI Agent 接口配置项
	SettingKeyAIBaseURL         = "ai_base_url"
	SettingKeyAIAPIKey          = "ai_api_key"
	SettingKeyAIModel           = "ai_model"
	SettingKeyAIContextWindow   = "ai_context_window"
	SettingKeyAIMaxOutputTokens = "ai_max_output_tokens"
	SettingKeyAITemperature     = "ai_temperature"
	SettingKeyAIHeaders         = "ai_headers"
	SettingKeyPromptVersion     = "prompt_version"
)

// DDNSInterval bounds accepted by the IP auto-maintenance loop.
const (
	MinDDNSInterval     = 10 * time.Second
	MaxDDNSInterval     = 24 * time.Hour
	DefaultDDNSInterval = 30 * time.Second
)

// Setting represents a key-value setting stored in the database
type Setting struct {
	Key            string    `json:"key"`
	ValueEncrypted []byte    `json:"-"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// CloudflareConfig holds the decrypted Cloudflare connection parameters
type CloudflareConfig struct {
	APIToken string `json:"api_token"`
	ZoneID   string `json:"zone_id"`
	ZoneName string `json:"zone_name"`
	Domain   string `json:"domain"`
}

// DDNSConfig holds the IP auto-maintenance settings.
// A node whose bound domain resolves to a different public IP gets its
// Cloudflare A/AAAA record rewritten automatically.
type DDNSConfig struct {
	Enabled  bool          `json:"enabled"`
	Interval time.Duration `json:"interval"`
	// LastSyncAt is the timestamp of the most recent successful sweep.
	LastSyncAt time.Time `json:"last_sync_at"`
	// LastResult summarizes the most recent sweep outcome.
	LastResult string `json:"last_result"`
}

// NormalizeInterval clamps a user-supplied interval into the supported range,
// applying the default when the value is not positive.
func (c *DDNSConfig) NormalizeInterval() {
	switch {
	case c.Interval <= 0:
		c.Interval = DefaultDDNSInterval
	case c.Interval < MinDDNSInterval:
		c.Interval = MinDDNSInterval
	case c.Interval > MaxDDNSInterval:
		c.Interval = MaxDDNSInterval
	}
}

// AIAgentConfig holds configuration for the OpenAI-compatible AI Agent interface.
type AIAgentConfig struct {
	BaseURL         string  `json:"base_url"`
	APIKey          string  `json:"api_key,omitempty"` // Masked on read, plaintext on save
	Model           string  `json:"model"`
	ContextWindow   int     `json:"context_window"`
	MaxOutputTokens int     `json:"max_output_tokens"`
	Temperature     float64 `json:"temperature"`
	Headers         string  `json:"headers,omitempty"` // Custom HTTP headers JSON
	PromptVersion   string  `json:"prompt_version,omitempty"`
}

// Normalize sets sensible defaults for AIAgentConfig
func (c *AIAgentConfig) Normalize() {
	if c.ContextWindow <= 0 {
		c.ContextWindow = 128000
	}
	if c.MaxOutputTokens <= 0 {
		c.MaxOutputTokens = 4096
	}
	if c.Temperature <= 0 {
		c.Temperature = 0.2
	}
	if c.PromptVersion == "" {
		c.PromptVersion = "v0.2"
	}
}
