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
