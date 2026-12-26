package model

import (
	"fmt"
	"strings"
	"time"
)

// PortCheckResult represents the connectivity status of a single port
type PortCheckResult struct {
	Port        int     `json:"port"`
	Protocol    string  `json:"protocol"`     // "tcp" or "udp"
	Status      string  `json:"status"`       // "open", "closed", "timeout", "unconfirmed", "error"
	LatencyMs   float64 `json:"latency_ms"`   // RTT in milliseconds
	LocalListen *bool   `json:"local_listen"` // true: local process is listening; false: not listening; nil: unknown/not checked
	Diagnosis   string  `json:"diagnosis"`    // Smart human-readable diagnostic analysis
	Error       string  `json:"error,omitempty"`
}

// PortTarget identifies a transport and port; TCP and UDP may share a port.
type PortTarget struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

// ParseConnectivityPorts keeps bare ports backward compatible with TCP.
// Mixed examples: "22, tcp:443, udp:8443", "udp:10000-10005".
func ParseConnectivityPorts(input string) ([]PortTarget, error) {
	var result []PortTarget
	seen := make(map[PortTarget]bool)
	for _, segment := range strings.Split(input, ",") {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			return nil, fmt.Errorf("端口列表不能为空")
		}
		protocol, ports := "tcp", segment
		if before, after, ok := strings.Cut(segment, ":"); ok {
			protocol, ports = strings.ToLower(strings.TrimSpace(before)), strings.TrimSpace(after)
		}
		if protocol != "tcp" && protocol != "udp" {
			return nil, fmt.Errorf("不支持的传输协议 %q，只支持 tcp 或 udp", protocol)
		}
		parsed, err := ParseNATPortRange(ports)
		if err != nil {
			return nil, err
		}
		for _, port := range parsed {
			target := PortTarget{Port: port, Protocol: protocol}
			if !seen[target] {
				seen[target] = true
				result = append(result, target)
			}
			if len(result) > 128 {
				return nil, fmt.Errorf("单次最多检测 128 个协议端口")
			}
		}
	}
	return result, nil
}

// ConnectivityCheckRequest specifies target and ports to inspect
type ConnectivityCheckRequest struct {
	TargetHost string `json:"target_host"` // IP or domain (defaults to server Host if empty)
	Ports      string `json:"ports"`       // e.g. "22,80,443" or "8080-8085"
	TimeoutMs  int    `json:"timeout_ms"`  // per-port timeout in ms, default 2500ms
	CheckLocal bool   `json:"check_local"` // whether to check local listening state on target
}

// ConnectivityCheckResponse contains all port inspection results
type ConnectivityCheckResponse struct {
	TargetHost string             `json:"target_host"`
	TestedAt   time.Time          `json:"tested_at"`
	Results    []*PortCheckResult `json:"results"`
	Summary    string             `json:"summary"`
	DurationMs int64              `json:"duration_ms"`
}

// XrayProbeResult represents the outcome of an end-to-end VLESS-Reality proxy probe
type XrayProbeResult struct {
	Success          bool    `json:"success"`
	LatencyMs        float64 `json:"latency_ms"`                  // total roundtrip latency in ms
	HandshakeMs      float64 `json:"handshake_ms"`                // Reality TLS handshake latency in ms
	HTTPStatus       int     `json:"http_status,omitempty"`       // response status code from test target
	RedirectLocation string  `json:"redirect_location,omitempty"` // Location header from HTTP response (Google Songzhong detection)
	TargetHost       string  `json:"target_host"`
	TargetPort       int     `json:"target_port"`
	Protocol         string  `json:"protocol"` // "vless_reality"
	Diagnosis        string  `json:"diagnosis"`
	Error            string  `json:"error,omitempty"`
}
