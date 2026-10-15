package model

import (
	"net"
	"strings"
	"time"
)

// AuthType represents the VPS connection / authentication method
type AuthType string

const (
	AuthTypePassword   AuthType = "password"
	AuthTypePrivateKey AuthType = "private_key"
	AuthTypeAgent      AuthType = "agent"
)

// ServerStatus represents the runtime / ping status of the VPS
type ServerStatus string

const (
	ServerStatusUnknown     ServerStatus = "unknown"
	ServerStatusOnline      ServerStatus = "online"
	ServerStatusOffline     ServerStatus = "offline"
	ServerStatusUnreachable ServerStatus = "unreachable"
)

// Server represents a VPS machine asset
type Server struct {
	ID                     string       `json:"id"`
	Name                   string       `json:"name"`                   // e.g. "HK-BGP-01"
	Host                   string       `json:"host"`                   // IP or hostname
	SSHPort                int          `json:"ssh_port"`               // Default 22
	AuthType               AuthType     `json:"auth_type"`              // password, private_key, or agent
	SSHUser                string       `json:"ssh_user"`               // Default "root"
	SSHCredentialEncrypted []byte       `json:"-"`                      // AES-GCM encrypted password or key
	HasCredential          bool         `json:"has_credential"`         // True if server has pre-stored credentials
	NetworkType            NetworkType  `json:"network_type"`           // ipv4_only, dual_stack, ipv4_nat, ipv6_only
	NATPortRange           string       `json:"nat_port_range"`         // e.g. "10000-10020" for ipv4_nat
	DetectedIPv4           string       `json:"detected_ipv4"`          // Public IPv4 detected
	DetectedIPv6           string       `json:"detected_ipv6"`          // Public IPv6 detected
	// ---- 地理归属 ----
	// 挂在 Server 而非 XrayNode：出口公网 IP 是**服务器级**属性，
	// 一台机器部署 N 个 Xray 节点时它们共享同一个 IP，存 N 份既冗余
	// 又会让 GeoIP 查询次数翻 N 倍（ip-api 免费额度仅 45 次/分钟）。
	CountryCode    string     `json:"country_code"`              // ISO 3166-1 alpha-2，如 JP、SG、HK
	CountryName    string     `json:"country_name"`              // 中文名，如 日本、新加坡
	GeoResolvedAt  *time.Time `json:"geo_resolved_at,omitempty"` // 上次成功解析时间（调度依据）
	GeoResolvedIP  string     `json:"geo_resolved_ip,omitempty"` // 上次解析所用的 IP；IP 变了才需重查

	Status                 ServerStatus `json:"status"`                 // online / offline / unknown
	PingLatencyMs          int64        `json:"ping_latency_ms"`        // Latency in ms (-1 if unreachable)
	CreatedAt              time.Time    `json:"created_at"`
	UpdatedAt              time.Time    `json:"updated_at"`
}

// AgentReport represents the heartbeat payload sent by the qy-agent to the server
type AgentReport struct {
	ClientID string `json:"client_id"`
	Secret   string `json:"secret"`
	Name     string `json:"name,omitempty"`
	IPv4     string `json:"ipv4,omitempty"`
	IPv6     string `json:"ipv6,omitempty"`
	Version  string `json:"version,omitempty"`
	// CountryCode 是 Agent **在本机**探测到的出口归属（Cloudflare trace 的 loc）。
	//
	// 为什么由 Agent 报而不是服务端查：Cloudflare 的 cdn-cgi/trace 只能反映
	//「发起请求方」的归属地，没有查询指定 IP 的接口。服务端自己请求得到的是
	// 面板服务器的归属地，对节点而言是错的。
	//
	// 旧 Agent 不带此字段，服务端必须照常处理（不得报错），
	// 否则一次服务端升级会让所有存量节点掉线。
	CountryCode string      `json:"country_code,omitempty"`
	Stats       *ProbeStats `json:"stats"`
}

// ResolvedIPv4 returns the validated IPv4 address for the server, or empty string if none.
func (s *Server) ResolvedIPv4() string {
	if s == nil {
		return ""
	}
	if s.DetectedIPv4 != "" {
		if ip := net.ParseIP(strings.TrimSpace(s.DetectedIPv4)); ip != nil && ip.To4() != nil {
			return ip.String()
		}
	}
	if s.Host != "" {
		if ip := net.ParseIP(strings.TrimSpace(s.Host)); ip != nil && ip.To4() != nil {
			return ip.String()
		}
	}
	return ""
}

// ResolvedIPv6 returns the validated IPv6 address for the server, or empty string if none.
func (s *Server) ResolvedIPv6() string {
	if s == nil {
		return ""
	}
	if s.DetectedIPv6 != "" {
		if ip := net.ParseIP(strings.TrimSpace(s.DetectedIPv6)); ip != nil && ip.To4() == nil {
			return ip.String()
		}
	}
	if s.Host != "" {
		if ip := net.ParseIP(strings.TrimSpace(s.Host)); ip != nil && ip.To4() == nil {
			return ip.String()
		}
	}
	return ""
}
