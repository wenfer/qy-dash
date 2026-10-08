package model

import "time"

// Predefined configuration keys
const (
	SettingKeyCFAPIToken   = "cf_api_token"
	SettingKeyCFZoneID     = "cf_zone_id"
	SettingKeyCFZoneName   = "cf_zone_name"
	SettingKeyCFDomain     = "cf_domain"
	SettingKeyAgentSecret  = "agent_secret_key"
	SettingKeyAuthKey      = "server_auth_key"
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
