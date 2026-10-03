package model

import "time"

// ProtocolType represents the proxy protocol configured on the server
type ProtocolType string

const (
	ProtocolVLESSReality ProtocolType = "vless_reality"
)

// XrayNode represents a deployed Xray inbound configuration and client node
type XrayNode struct {
	ID                  string       `json:"id"`
	ServerID            string       `json:"server_id"`
	Protocol            ProtocolType `json:"protocol"`
	ListenPort          int          `json:"listen_port"`
	UUID                string       `json:"uuid"`
	Flow                string       `json:"flow"`                  // "xtls-rprx-vision"
	ServerName          string       `json:"server_name"`           // Reality SNI, e.g. "itunes.apple.com"
	PublicKey           string       `json:"public_key"`            // Reality x25519 public key
	PrivateKeyEncrypted []byte       `json:"-"`                     // Reality x25519 private key
	ShortID             string       `json:"short_id"`              // Reality short ID
	Domain              string       `json:"domain"`                // Cloudflare bound domain
	CFRecordIDV4        string       `json:"cf_record_id_v4"`       // Cloudflare DNS A Record ID
	CFRecordIDV6        string       `json:"cf_record_id_v6"`       // Cloudflare DNS AAAA Record ID
	ShareLink           string       `json:"share_link"`            // Client link: vless://...
	IsRunning           bool         `json:"is_running"`            // Systemd service active status
	InstalledVersion    string       `json:"installed_version"`     // Xray-core version, e.g. "v1.8.24"
	LastDeployedAt      *time.Time   `json:"last_deployed_at,omitempty"`
	CreatedAt           time.Time    `json:"created_at"`
	UpdatedAt           time.Time    `json:"updated_at"`
}
