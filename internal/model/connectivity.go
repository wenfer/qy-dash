package model

import "time"

// PortCheckResult represents the connectivity status of a single port
type PortCheckResult struct {
	Port        int      `json:"port"`
	Protocol    string   `json:"protocol"`     // "tcp"
	Status      string   `json:"status"`       // "open", "closed", "timeout", "error"
	LatencyMs   float64  `json:"latency_ms"`   // RTT in milliseconds
	LocalListen *bool    `json:"local_listen"` // true: local process is listening; false: not listening; nil: unknown/not checked
	Diagnosis   string   `json:"diagnosis"`    // Smart human-readable diagnostic analysis
	Error       string   `json:"error,omitempty"`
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
	Success     bool    `json:"success"`
	LatencyMs   float64 `json:"latency_ms"`            // total roundtrip latency in ms
	HandshakeMs float64 `json:"handshake_ms"`          // Reality TLS handshake latency in ms
	HTTPStatus  int     `json:"http_status,omitempty"` // response status code from test target
	TargetHost  string  `json:"target_host"`
	TargetPort  int     `json:"target_port"`
	Protocol    string  `json:"protocol"` // "vless_reality"
	Diagnosis   string  `json:"diagnosis"`
	Error       string  `json:"error,omitempty"`
}
