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

	// 公开状态页、安全认证 (2FA / OIDC) 与主题包配置
	SettingKeyPublicStatusConfig = "public_status_config"
	SettingKeyTOTPConfig         = "totp_config"
	SettingKeyOIDCConfig         = "oidc_config"
	SettingKeyThemeConfig        = "theme_config"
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

// PublicStatusConfig controls the unauthenticated visitor status page.
type PublicStatusConfig struct {
	Enabled            bool   `json:"enabled"`
	SiteTitle          string `json:"site_title"`
	SiteSubtitle       string `json:"site_subtitle"`
	ShowOfflineServers bool   `json:"show_offline_servers"`
	ShowPingCharts     bool   `json:"show_ping_charts"`
}

func DefaultPublicStatusConfig() *PublicStatusConfig {
	return &PublicStatusConfig{
		Enabled:            false,
		SiteTitle:          "QY-DASH Status",
		SiteSubtitle:       "Real-time Server & Network Telemetry",
		ShowOfflineServers: true,
		ShowPingCharts:     true,
	}
}

// TOTPConfig holds encrypted TOTP 2FA configuration for the admin account.
type TOTPConfig struct {
	Enabled       bool     `json:"enabled"`
	Secret        string   `json:"secret,omitempty"`
	RecoveryCodes []string `json:"recovery_codes,omitempty"` // SHA-256 hashed recovery codes
}

// OIDCConfig holds OpenID Connect / OAuth2 SSO configuration.
type OIDCConfig struct {
	Enabled        bool     `json:"enabled"`
	ProviderName   string   `json:"provider_name"`
	IssuerURL      string   `json:"issuer_url"`
	AuthURL        string   `json:"auth_url,omitempty"`
	TokenURL       string   `json:"token_url,omitempty"`
	UserInfoURL    string   `json:"userinfo_url,omitempty"`
	ClientID       string   `json:"client_id"`
	ClientSecret   string   `json:"client_secret,omitempty"`
	RedirectURL    string   `json:"redirect_url,omitempty"`
	Scopes         string   `json:"scopes,omitempty"` // default: "openid profile email"
	AllowedUsers   []string `json:"allowed_users,omitempty"`
	AllowAllUsers  bool     `json:"allow_all_users"`
}

// ThemePack defines a replaceable community theme pack.
type ThemePack struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Author      string            `json:"author,omitempty"`
	Version     string            `json:"version,omitempty"`
	Description string            `json:"description,omitempty"`
	Light       map[string]string `json:"light,omitempty"`
	Dark        map[string]string `json:"dark,omitempty"`
	CustomCSS   string            `json:"custom_css,omitempty"`
}

// ThemeConfig persists active theme pack & installed community theme packs.
type ThemeConfig struct {
	ActiveThemeID string      `json:"active_theme_id"`
	DefaultMode   string      `json:"default_mode,omitempty"` // light | dark | system
	CustomPacks   []ThemePack `json:"custom_packs,omitempty"`
}
