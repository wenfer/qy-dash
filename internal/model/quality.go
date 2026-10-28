package model

import "time"

// IPQualityResult represents the diagnostic result of a server node's IP quality,
// geolocation identity, Google "Songzhong" status, and media/AI unlock capabilities.
type IPQualityResult struct {
	ServerID   string    `json:"server_id"`
	ServerName string    `json:"server_name"`
	TestedAt   time.Time `json:"tested_at"`
	PublicIP   string    `json:"public_ip"`

	// 双网卡 / 双栈出口信息 (Dual-Stack & Dual-Interface)
	DefaultStack        string `json:"default_stack"`                   // 默认出口倾向 ("ipv4" | "ipv6")
	NetworkInterfaces   string `json:"network_interfaces,omitempty"`    // 本机物理/虚拟网卡列表 (如 "eth0,eth1")
	HasIPv4             bool   `json:"has_ipv4"`                        // 是否具备公网 IPv4 出口
	IPv4                string `json:"ipv4,omitempty"`                  // IPv4 地址
	IPv4IsSongzhong     bool   `json:"ipv4_is_songzhong"`               // IPv4 是否送中
	IPv4SongzhongReason string `json:"ipv4_songzhong_reason,omitempty"` // IPv4 送中判定原因
	IPv4GoogleRegion    string `json:"ipv4_google_region,omitempty"`    // IPv4 Google 判定国家/地区代码
	IPv4YouTubeRegion   string `json:"ipv4_youtube_region,omitempty"`   // IPv4 YouTube 判定国家/地区代码
	IPv4YouTubePremium  bool   `json:"ipv4_youtube_premium"`            // IPv4 YouTube Premium 是否可用

	HasIPv6             bool   `json:"has_ipv6"`                        // 是否具备公网 IPv6 出口
	IPv6                string `json:"ipv6,omitempty"`                  // IPv6 地址
	IPv6IsSongzhong     bool   `json:"ipv6_is_songzhong"`               // IPv6 是否送中
	IPv6SongzhongReason string `json:"ipv6_songzhong_reason,omitempty"` // IPv6 送中判定原因
	IPv6GoogleRegion    string `json:"ipv6_google_region,omitempty"`    // IPv6 Google 判定国家/地区代码
	IPv6YouTubeRegion   string `json:"ipv6_youtube_region,omitempty"`   // IPv6 YouTube 判定国家/地区代码
	IPv6YouTubePremium  bool   `json:"ipv6_youtube_premium"`            // IPv6 YouTube Premium 是否可用

	// Google & 送中综合检测 (SongZhong check)
	IsSongzhong     bool   `json:"is_songzhong"`     // 是否被判定为 "送中" (Google 标记为中国大陆)
	SongzhongReason string `json:"songzhong_reason"` // 判定分析说明
	GoogleRegion    string `json:"google_region"`    // Google 判定国家/地区代码 (如 US, HK, JP, SG, CN)
	YouTubePremium  bool   `json:"youtube_premium"`  // YouTube Premium 是否可用
	YouTubeRegion   string `json:"youtube_region"`   // YouTube 服务识别地区代码

	// IP 归属与网络特征
	Country     string `json:"country"`      // 国家名称
	CountryCode string `json:"country_code"` // 国家代码 (如 US, JP, SG)
	RegionName  string `json:"region_name"`  // 省份/州
	City        string `json:"city"`         // 城市
	ISP         string `json:"isp"`          // 运营商 / ISP
	ASN         string `json:"asn"`          // 自治系统编号 (如 AS13335)
	IPType      string `json:"ip_type"`      // 数据中心 (Datacenter) / 住宅宽带 (Residential)
	CFColo      string `json:"cf_colo"`      // Cloudflare CDN 边缘节点机房三字码 (如 HKG, NRT, SJC)
	CFWarp      string `json:"cf_warp"`      // Cloudflare WARP 状态 (off, on, plus)

	// AI 与主流流媒体解锁检测
	OpenAIStatus  string `json:"openai_status"`  // 支持 (Unlocked) / 区域不支持 (Unsupported Region) / 阻断 (Blocked)
	NetflixStatus string `json:"netflix_status"` // 支持全部片库 (Full Native) / 仅自制剧 (Originals Only) / 不支持 (Banned)
	DisneyStatus  string `json:"disney_status"`  // 支持 (Unlocked) / 不支持 (Blocked)

	DurationMs int64 `json:"duration_ms"` // 测试耗时毫秒
}
