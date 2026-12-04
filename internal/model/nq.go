package model

import (
	"fmt"
	"strings"
	"time"
)

// NQTestOptions defines validated non-interactive options for LloydAsp/NodeQuality.
type NQTestOptions struct {
	// HardwareMode: "y" (standard), "f" (fast), "v" (verbose/deep), "n" (skip)
	HardwareMode string `json:"hardware_mode"`
	// IPQualityMode: "y" (run), "n" (skip)
	IPQualityMode string `json:"ip_quality_mode"`
	// NetQualityMode: "y" (standard), "l" (low-data), "n" (skip)
	NetQualityMode string `json:"net_quality_mode"`
	// BackrouteMode: "y" (run), "n" (skip)
	BackrouteMode string `json:"backroute_mode"`
	// IPVersion: "" (dual/auto), "4" (-4 IPv4 only), "6" (-6 IPv6 only)
	IPVersion string `json:"ip_version"`
	// Language: "cn" (default Chinese), "en" (-E English)
	Language string `json:"language"`
}

// DefaultNQTestOptions returns the standard full NodeQuality check preset.
func DefaultNQTestOptions() NQTestOptions {
	return NQTestOptions{
		HardwareMode:   "y",
		IPQualityMode:  "y",
		NetQualityMode: "y",
		BackrouteMode:  "y",
		IPVersion:      "",
		Language:       "cn",
	}
}

// Normalize fills empty option fields with defaults and lowercases inputs.
func (o *NQTestOptions) Normalize() {
	o.HardwareMode = strings.ToLower(strings.TrimSpace(o.HardwareMode))
	if o.HardwareMode == "" {
		o.HardwareMode = "y"
	}
	o.IPQualityMode = strings.ToLower(strings.TrimSpace(o.IPQualityMode))
	if o.IPQualityMode == "" {
		o.IPQualityMode = "y"
	}
	o.NetQualityMode = strings.ToLower(strings.TrimSpace(o.NetQualityMode))
	if o.NetQualityMode == "" {
		o.NetQualityMode = "y"
	}
	o.BackrouteMode = strings.ToLower(strings.TrimSpace(o.BackrouteMode))
	if o.BackrouteMode == "" {
		o.BackrouteMode = "y"
	}
	o.IPVersion = strings.TrimSpace(o.IPVersion)
	o.Language = strings.ToLower(strings.TrimSpace(o.Language))
	if o.Language == "" {
		o.Language = "cn"
	}
}

// Validate strictly validates every NodeQuality option against allowlists.
func (o *NQTestOptions) Validate() error {
	o.Normalize()
	switch o.HardwareMode {
	case "y", "f", "v", "n":
	default:
		return fmt.Errorf("非法的硬件测试模式 %q (仅支持 y/f/v/n)", o.HardwareMode)
	}
	switch o.IPQualityMode {
	case "y", "n":
	default:
		return fmt.Errorf("非法的 IP 质量测试选项 %q (仅支持 y/n)", o.IPQualityMode)
	}
	switch o.NetQualityMode {
	case "y", "l", "n":
	default:
		return fmt.Errorf("非法的网络质量测试模式 %q (仅支持 y/l/n)", o.NetQualityMode)
	}
	switch o.BackrouteMode {
	case "y", "n":
	default:
		return fmt.Errorf("非法的回程路由测试选项 %q (仅支持 y/n)", o.BackrouteMode)
	}
	switch o.IPVersion {
	case "", "4", "6":
	default:
		return fmt.Errorf("非法的 IP 协议版本选项 %q (仅支持空/4/6)", o.IPVersion)
	}
	switch o.Language {
	case "cn", "en":
	default:
		return fmt.Errorf("非法的报告语言选项 %q (仅支持 cn/en)", o.Language)
	}
	if o.HardwareMode == "n" && o.IPQualityMode == "n" && o.NetQualityMode == "n" && o.BackrouteMode == "n" {
		return fmt.Errorf("至少需要开启一项 NodeQuality 测试模块")
	}
	return nil
}

// NQTestResult represents one NodeQuality execution record stored per server.
type NQTestResult struct {
	ID         string        `json:"id"`
	ServerID   string        `json:"server_id"`
	ServerName string        `json:"server_name"`
	Status     string        `json:"status"` // "running" | "completed" | "failed" | "cancelled"
	Stage      string        `json:"stage"`
	Options    NQTestOptions `json:"options"`
	ReportURL  string        `json:"report_url,omitempty"`
	RawOutput  string        `json:"raw_output,omitempty"`
	Error      string        `json:"error,omitempty"`
	StartedAt  time.Time     `json:"started_at"`
	FinishedAt *time.Time    `json:"finished_at,omitempty"`
	DurationMs int64         `json:"duration_ms"`
}
