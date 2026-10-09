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
	Status                 ServerStatus `json:"status"`                 // online / offline / unknown
	PingLatencyMs          int64        `json:"ping_latency_ms"`        // Latency in ms (-1 if unreachable)
	CreatedAt              time.Time    `json:"created_at"`
	UpdatedAt              time.Time    `json:"updated_at"`
}

// AgentReport represents the heartbeat payload sent by the qy-agent to the server
type AgentReport struct {
	ClientID string      `json:"client_id"`
	Secret   string      `json:"secret"`
	Name     string      `json:"name,omitempty"`
	IPv4     string      `json:"ipv4,omitempty"`
	IPv6     string      `json:"ipv6,omitempty"`
	Version  string      `json:"version,omitempty"`
	Stats    *ProbeStats `json:"stats"`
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
