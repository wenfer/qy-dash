package model

import (
	"strings"
	"time"
)

// ProtocolType represents the proxy protocol configured on the server
type ProtocolType string

type ProxyCore string

const (
	ProxyCoreXray    ProxyCore = "xray"
	ProxyCoreSingBox ProxyCore = "sing-box"
)

const (
	ProtocolVLESSReality ProtocolType = "vless_reality"
	ProtocolVLESS        ProtocolType = "vless"
	ProtocolVMess        ProtocolType = "vmess"
	ProtocolTrojan       ProtocolType = "trojan"
	ProtocolShadowsocks  ProtocolType = "shadowsocks"
	ProtocolHTTP         ProtocolType = "http"
	ProtocolSocks        ProtocolType = "socks"
	ProtocolHysteria2    ProtocolType = "hysteria2"
	ProtocolTUIC         ProtocolType = "tuic"
	ProtocolAnyTLS       ProtocolType = "anytls"
	ProtocolWireGuard    ProtocolType = "wireguard"
	ProtocolCustom       ProtocolType = "custom"
)

// XrayNode represents a deployed Xray inbound configuration and client node
type XrayNode struct {
	ID                  string       `json:"id"`
	ServerID            string       `json:"server_id"`
	Protocol            ProtocolType `json:"protocol"`
	Core                ProxyCore    `json:"core"`
	Transport           string       `json:"transport"` // tcp / udp-quic
	ListenPort          int          `json:"listen_port"`
	UUID                string       `json:"uuid"`
	Flow                string       `json:"flow"`               // "xtls-rprx-vision"
	ServerName          string       `json:"server_name"`        // Reality SNI, e.g. "itunes.apple.com"
	PublicKey           string       `json:"public_key"`         // Reality x25519 public key
	PrivateKeyEncrypted []byte       `json:"-"`                  // Reality x25519 private key
	CredentialEncrypted []byte       `json:"-"`                  // Hysteria2 password 等协议凭据
	TLSMode             string       `json:"tls_mode,omitempty"` // reality / self_signed / acme
	ShortID             string       `json:"short_id"`           // Reality short ID
	Domain              string       `json:"domain"`             // Client connection domain, manually or Cloudflare managed
	CFRecordIDV4        string       `json:"cf_record_id_v4"`    // Cloudflare DNS A Record ID
	CFRecordIDV6        string       `json:"cf_record_id_v6"`    // Cloudflare DNS AAAA Record ID
	ShareLink           string       `json:"share_link"`         // Client link: vless://...
	IsRunning           bool         `json:"is_running"`         // Systemd service active status
	InstalledVersion    string       `json:"installed_version"`  // Xray-core version, e.g. "v1.8.24"
	LastDeployedAt      *time.Time   `json:"last_deployed_at,omitempty"`
	CreatedAt           time.Time    `json:"created_at"`
	UpdatedAt           time.Time    `json:"updated_at"`
}

// IsCloudflareManaged distinguishes records owned by the panel from user-managed DNS.
func (n *XrayNode) IsCloudflareManaged() bool {
	return n != nil && strings.TrimSpace(n.Domain) != "" &&
		(strings.TrimSpace(n.CFRecordIDV4) != "" || strings.TrimSpace(n.CFRecordIDV6) != "")
}

// XrayInboundDetail represents a parsed inbound connection method from the server
type XrayInboundDetail struct {
	Tag       string `json:"tag"`
	Protocol  string `json:"protocol"`
	Port      int    `json:"port"`
	Network   string `json:"network"`
	Security  string `json:"security"`
	SNI       string `json:"sni,omitempty"`
	UUID      string `json:"uuid,omitempty"`
	Flow      string `json:"flow,omitempty"`
	PublicKey string `json:"public_key,omitempty"`
	ShortID   string `json:"short_id,omitempty"`
	ShareLink string `json:"share_link,omitempty"`
}

// XrayServerInfo represents the full inspection result of a server's Xray installation
type XrayServerInfo struct {
	Installed    bool                `json:"installed"`
	IsRunning    bool                `json:"is_running"`
	Version      string              `json:"version"`
	BinaryPath   string              `json:"binary_path"`
	ConfigPath   string              `json:"config_path"`
	RawConfig    string              `json:"raw_config"`
	Inbounds     []XrayInboundDetail `json:"inbounds"`
	PrimaryLink  string              `json:"primary_link"`
	ActiveAlerts []string            `json:"active_alerts,omitempty"`
	LastError    string              `json:"last_error,omitempty"`
}
