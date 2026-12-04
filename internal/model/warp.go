package model

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

const (
	DefaultWARPWGEndpoint = "engage.cloudflareclient.com:2408"
	DefaultWARPWGPublic   = "bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo="
	DefaultWARPSocksAddr  = "127.0.0.1:40000"
	DefaultWARPMTU        = 1280
	WARPRedactedMask      = "********"
)

// WARPDomainPresets 预置常用流媒体、AI 服务与 Google 送中拉回域名后缀。
var WARPDomainPresets = map[string][]string{
	"openai": {
		"openai.com",
		"chatgpt.com",
		"oaistatic.com",
		"oaiusercontent.com",
		"auth0.com",
	},
	"claude": {
		"anthropic.com",
		"claude.ai",
		"claudeusercontent.com",
	},
	"gemini": {
		"gemini.google.com",
		"ai.google.dev",
		"makersuite.google.com",
		"generativelanguage.googleapis.com",
		"aistudio.google.com",
	},
	"google": {
		"google.com",
		"googleapis.com",
		"gstatic.com",
		"youtube.com",
		"googlevideo.com",
		"ytimg.com",
	},
	"netflix": {
		"netflix.com",
		"netflix.net",
		"nflxvideo.net",
		"nflximg.net",
		"nflxso.net",
		"nflxext.com",
	},
	"disney": {
		"disney.com",
		"disneyplus.com",
		"dssott.com",
		"bamgrid.com",
	},
	"tiktok": {
		"tiktok.com",
		"tiktokv.com",
		"tiktokcdn.com",
		"byteoversea.com",
	},
}

// ServerWARPConfig 描述单台 VPS 的节点级 Cloudflare WARP 分流出站配置。
type ServerWARPConfig struct {
	Enabled       bool     `json:"enabled"`
	Mode          string   `json:"mode"`           // wireguard | socks5
	RouteMode     string   `json:"route_mode"`     // domains | global
	Presets       []string `json:"presets"`        // e.g. ["openai", "netflix"]
	CustomDomains []string `json:"custom_domains"` // 自定义分流域名后缀

	// SOCKS5 模式（例如本机部署的 warp-svc / wgcf-socks）
	SocksAddr    string `json:"socks_addr,omitempty"`
	SocksUser    string `json:"socks_user,omitempty"`
	SocksPass    string `json:"socks_pass,omitempty"`
	HasSocksPass bool   `json:"has_socks_pass,omitempty"`

	// 原生 WireGuard 模式（由代理核心直连 Cloudflare WARP 端点）
	WGEndpoint      string `json:"wg_endpoint,omitempty"`
	WGPrivateKey    string `json:"wg_private_key,omitempty"`
	HasWGPrivateKey bool   `json:"has_wg_private_key,omitempty"`
	WGPublicKey     string `json:"wg_public_key,omitempty"`
	WGAddressV4     string `json:"wg_address_v4,omitempty"`
	WGAddressV6     string `json:"wg_address_v6,omitempty"`
	WGReserved      []int  `json:"wg_reserved,omitempty"`
	WGMTU           int    `json:"wg_mtu,omitempty"`
}

// DefaultServerWARPConfig 返回默认 WARP 配置。
func DefaultServerWARPConfig() *ServerWARPConfig {
	return &ServerWARPConfig{
		Enabled:       false,
		Mode:          "wireguard",
		RouteMode:     "domains",
		Presets:       []string{"openai", "claude", "gemini"},
		CustomDomains: []string{},
		SocksAddr:     DefaultWARPSocksAddr,
		WGEndpoint:    DefaultWARPWGEndpoint,
		WGPublicKey:   DefaultWARPWGPublic,
		WGMTU:         DefaultWARPMTU,
	}
}

// Normalize 规范化默认值与切片字段。
func (c *ServerWARPConfig) Normalize() {
	if c == nil {
		return
	}
	c.Mode = strings.ToLower(strings.TrimSpace(c.Mode))
	if c.Mode != "socks5" {
		c.Mode = "wireguard"
	}
	c.RouteMode = strings.ToLower(strings.TrimSpace(c.RouteMode))
	if c.RouteMode != "global" {
		c.RouteMode = "domains"
	}
	c.SocksAddr = strings.TrimSpace(c.SocksAddr)
	if c.SocksAddr == "" {
		c.SocksAddr = DefaultWARPSocksAddr
	}
	c.WGEndpoint = strings.TrimSpace(c.WGEndpoint)
	if c.WGEndpoint == "" {
		c.WGEndpoint = DefaultWARPWGEndpoint
	}
	c.WGPublicKey = strings.TrimSpace(c.WGPublicKey)
	if c.WGPublicKey == "" {
		c.WGPublicKey = DefaultWARPWGPublic
	}
	c.WGPrivateKey = strings.TrimSpace(c.WGPrivateKey)
	c.WGAddressV4 = strings.TrimSpace(c.WGAddressV4)
	c.WGAddressV6 = strings.TrimSpace(c.WGAddressV6)
	if c.WGMTU <= 0 {
		c.WGMTU = DefaultWARPMTU
	}
	if c.Presets == nil {
		c.Presets = []string{}
	}
	if c.CustomDomains == nil {
		c.CustomDomains = []string{}
	}
}

// Validate 校验启用状态的 WARP 配置完整性。
func (c *ServerWARPConfig) Validate() error {
	if c == nil || !c.Enabled {
		return nil
	}
	c.Normalize()
	if c.Mode == "socks5" {
		host, portStr, err := net.SplitHostPort(c.SocksAddr)
		if err != nil || strings.TrimSpace(host) == "" {
			return fmt.Errorf("WARP SOCKS5 地址格式无效（应为 host:port）: %q", c.SocksAddr)
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return fmt.Errorf("WARP SOCKS5 端口无效: %q", portStr)
		}
	} else {
		if _, _, err := net.SplitHostPort(c.WGEndpoint); err != nil {
			return fmt.Errorf("WARP WireGuard Endpoint 格式无效（应为 host:port）: %q", c.WGEndpoint)
		}
		if strings.TrimSpace(c.WGPrivateKey) == "" || c.WGPrivateKey == WARPRedactedMask {
			return fmt.Errorf("启用 WireGuard 模式时必须填写私钥（可点击自动注册免费 WARP 密钥）")
		}
		if strings.TrimSpace(c.WGAddressV4) == "" && strings.TrimSpace(c.WGAddressV6) == "" {
			return fmt.Errorf("启用 WireGuard 模式时至少需要填写 IPv4 或 IPv6 内网地址")
		}
	}
	if c.RouteMode == "domains" && len(c.ResolveDomains()) == 0 {
		return fmt.Errorf("分流模式下请至少选择一个预设或填写自定义域名")
	}
	return nil
}

// ResolveDomains 合并预设与自定义域名后缀并去重。
func (c *ServerWARPConfig) ResolveDomains() []string {
	if c == nil {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	add := func(d string) {
		d = strings.ToLower(strings.TrimSpace(d))
		d = strings.TrimPrefix(d, "*.")
		d = strings.TrimPrefix(d, ".")
		if d == "" {
			return
		}
		if _, ok := seen[d]; ok {
			return
		}
		seen[d] = struct{}{}
		out = append(out, d)
	}
	for _, p := range c.Presets {
		key := strings.ToLower(strings.TrimSpace(p))
		for _, d := range WARPDomainPresets[key] {
			add(d)
		}
	}
	for _, d := range c.CustomDomains {
		add(d)
	}
	return out
}

// RedactedCopy 返回用于接口回显的脱敏副本，避免明文私钥或密码直接暴露给前端。
func (c *ServerWARPConfig) RedactedCopy() *ServerWARPConfig {
	if c == nil {
		return DefaultServerWARPConfig()
	}
	cp := *c
	cp.Presets = append([]string(nil), c.Presets...)
	cp.CustomDomains = append([]string(nil), c.CustomDomains...)
	cp.WGReserved = append([]int(nil), c.WGReserved...)
	cp.HasWGPrivateKey = strings.TrimSpace(c.WGPrivateKey) != ""
	cp.HasSocksPass = strings.TrimSpace(c.SocksPass) != ""
	if cp.HasWGPrivateKey {
		cp.WGPrivateKey = ""
	}
	if cp.HasSocksPass {
		cp.SocksPass = ""
	}
	return &cp
}

// ParsePortHoppingRange 校验并规范化 Hysteria2 端口跳跃范围 ("start-end")。
// 空字符串表示未启用端口跳跃。
func ParsePortHoppingRange(spec string) (start, end int, normalized string, err error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return 0, 0, "", nil
	}
	parts := strings.Split(spec, "-")
	if len(parts) != 2 {
		return 0, 0, "", fmt.Errorf("端口跳跃范围格式无效（应为 起始端口-结束端口，如 20000-30000）: %q", spec)
	}
	s, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	e, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil {
		return 0, 0, "", fmt.Errorf("端口跳跃范围必须为数字: %q", spec)
	}
	if s < 1 || e > 65535 || s >= e {
		return 0, 0, "", fmt.Errorf("端口跳跃范围必须在 1-65535 之间且起始端口小于结束端口: %q", spec)
	}
	if e-s > 30000 {
		return 0, 0, "", fmt.Errorf("端口跳跃跨度不能超过 30000 个端口: %q", spec)
	}
	return s, e, fmt.Sprintf("%d-%d", s, e), nil
}

// ValidatePortHoppingAgainstNAT 校验端口跳跃范围内的所有端口是否全部落在 NAT 允许端口段内。
func ValidatePortHoppingAgainstNAT(spec, natRange string) error {
	start, end, _, err := ParsePortHoppingRange(spec)
	if err != nil {
		return err
	}
	if start == 0 {
		return nil
	}
	for p := start; p <= end; p++ {
		if !IsPortAllowed(p, natRange) {
			return fmt.Errorf("端口跳跃范围 %d-%d 包含不在 NAT 允许段 [%s] 内的端口 (%d)", start, end, natRange, p)
		}
	}
	return nil
}
