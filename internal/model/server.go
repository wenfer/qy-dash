package model

import (
	"net"
	"net/url"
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

// GFWStatus represents the reachability of a VPS IP/port from mainland China
type GFWStatus string

const (
	GFWStatusUnknown GFWStatus = "unknown"
	GFWStatusNormal  GFWStatus = "normal"
	GFWStatusBlocked GFWStatus = "blocked"
)

// Server represents a VPS machine asset
type Server struct {
	ID                     string      `json:"id"`
	Name                   string      `json:"name"`           // e.g. "HK-BGP-01"
	Host                   string      `json:"host"`           // IP or hostname
	SSHPort                int         `json:"ssh_port"`       // Default 22
	AuthType               AuthType    `json:"auth_type"`      // password, private_key, or agent
	SSHUser                string      `json:"ssh_user"`       // Default "root"
	SSHCredentialEncrypted []byte      `json:"-"`              // AES-GCM encrypted password or key
	HasCredential          bool        `json:"has_credential"` // True if server has pre-stored credentials
	NetworkType            NetworkType `json:"network_type"`   // ipv4_only, dual_stack, ipv4_nat, ipv6_only
	NATPortRange           string      `json:"nat_port_range"` // e.g. "10000-10020" for ipv4_nat
	DetectedIPv4           string      `json:"detected_ipv4"`  // Public IPv4 detected
	DetectedIPv6           string      `json:"detected_ipv6"`  // Public IPv6 detected
	// ---- 地理归属 ----
	// 挂在 Server 而非 XrayNode：出口公网 IP 是**服务器级**属性，
	// 一台机器部署 N 个 Xray 节点时它们共享同一个 IP，存 N 份既冗余
	// 又会让 GeoIP 查询次数翻 N 倍（ip-api 免费额度仅 45 次/分钟）。
	CountryCode   string     `json:"country_code"`              // ISO 3166-1 alpha-2，如 JP、SG、HK
	CountryName   string     `json:"country_name"`              // 中文名，如 日本、新加坡
	GeoResolvedAt *time.Time `json:"geo_resolved_at,omitempty"` // 上次成功解析时间（调度依据）
	GeoResolvedIP string     `json:"geo_resolved_ip,omitempty"` // 上次解析所用的 IP；IP 变了才需重查

	// ---- VPS 商家与账单续费 ----
	Provider        string     `json:"provider"`                   // 商家/服务商（如 搬瓦工, RackNerd, Cloudflare 等）
	ProviderURL     string     `json:"provider_url"`               // 商家官网/控制台地址
	BillingPrice    float64    `json:"billing_price"`              // 续费价格
	BillingCurrency string     `json:"billing_currency"`           // 货币代码（如 USD, CNY, EUR 等，默认 USD）
	BillingCycle    string     `json:"billing_cycle"`              // 账单周期（monthly, quarterly, semi_annually, annually, biennially, triennially, once）
	BillingStartAt  *time.Time `json:"billing_start_at,omitempty"` // 计费起算日期/上次续费日
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`       // 到期时间

	// ---- GFW 阻断检测状态（区分 IPv4 与 IPv6） ----
	GFWStatusV4  GFWStatus  `json:"gfw_status_v4"`             // unknown / normal / blocked
	GFWStatusV6  GFWStatus  `json:"gfw_status_v6"`             // unknown / normal / blocked
	GFWCheckedAt *time.Time `json:"gfw_checked_at,omitempty"`  // 上次被墙检测时间

	// ---- 月流量配额与访客状态页可见性 ----
	TrafficLimitBytes int64  `json:"traffic_limit_bytes"` // 月流量上限（字节），0 表示不限
	TrafficResetDay   int    `json:"traffic_reset_day"`   // 账单重置日（1-31），0 表示自然月 1 日
	TrafficCalcMode   string `json:"traffic_calc_mode"`   // both(双向合计) | out(仅出站) | in(仅入站) | max(取大值)
	PublicVisible     bool   `json:"public_visible"`      // 是否在公开只读状态页展示
	WARPEnabled       bool   `json:"warp_enabled"`        // 是否开启节点级 WARP 出站分流

	// ---- 静默上报与连接特征防护 ----
	StealthReport        bool `json:"stealth_report"`         // 是否启用静默上报（拉长间隔 + 高连接数静默）
	StealthIntervalSec   int  `json:"stealth_interval_sec"`   // 静默上报间隔（秒，默认 60）
	StealthConnThreshold int  `json:"stealth_conn_threshold"` // 高连接数静默阈值（TCP 连接数 >= 此值时暂停上报，默认 300）
	StealthNoTunnel      bool `json:"stealth_no_tunnel"`      // 静默无长连接子模式（平时 0 常驻 WS 连接）

	Status        ServerStatus `json:"status"`          // online / offline / unknown
	PingLatencyMs int64        `json:"ping_latency_ms"` // Latency in ms (-1 if unreachable)
	SortOrder     int          `json:"sort_order"`      // 手动排序权重（升序）
	LastReportedAt *time.Time  `json:"last_reported_at,omitempty"` // 最后上报/心跳时间
	CreatedAt     time.Time    `json:"created_at"`
	UpdatedAt     time.Time    `json:"updated_at"`
}

// AgentReport represents the heartbeat payload sent by the qy-agent to the server
type AgentReport struct {
	ClientID string `json:"client_id"`
	Secret   string `json:"secret"`
	Name     string `json:"name,omitempty"`
	IPv4     string `json:"ipv4,omitempty"`
	IPv6     string `json:"ipv6,omitempty"`
	LocalIP  string `json:"local_ip,omitempty"`
	Version  string `json:"version,omitempty"`
	// CountryCode 是 Agent **在本机**探测到的出口归属（Cloudflare trace 的 loc）。
	//
	// 为什么由 Agent 报而不是服务端查：Cloudflare 的 cdn-cgi/trace 只能反映
	//「发起请求方」的归属地，没有查询指定 IP 的接口。服务端自己请求得到的是
	// 面板服务器的归属地，对节点而言是错的。
	//
	// 旧 Agent 不带此字段，服务端必须照常处理（不得报错），
	// 否则一次服务端升级会让所有存量节点掉线。
	CountryCode          string      `json:"country_code,omitempty"`
	Stats                *ProbeStats `json:"stats"`
	StealthReport        bool        `json:"stealth_report,omitempty"`
	StealthIntervalSec   int         `json:"stealth_interval_sec,omitempty"`
	StealthConnThreshold int         `json:"stealth_conn_threshold,omitempty"`
	StealthNoTunnel      bool        `json:"stealth_no_tunnel,omitempty"`
}

const (
	DefaultStealthIntervalSec   = 60
	MinStealthIntervalSec       = 15
	MaxStealthIntervalSec       = 600
	DefaultStealthConnThreshold = 300
	MinStealthConnThreshold     = 20
	MaxStealthConnThreshold     = 100000
)

// NormalizeStealthIntervalSec clamps the stealth report interval to safe bounds [15, 600], defaulting to 60s.
func NormalizeStealthIntervalSec(sec int) int {
	if sec <= 0 {
		return DefaultStealthIntervalSec
	}
	if sec < MinStealthIntervalSec {
		return MinStealthIntervalSec
	}
	if sec > MaxStealthIntervalSec {
		return MaxStealthIntervalSec
	}
	return sec
}

// NormalizeStealthConnThreshold clamps the high-connection suppression threshold to [20, 100000], defaulting to 300.
func NormalizeStealthConnThreshold(threshold int) int {
	if threshold <= 0 {
		return DefaultStealthConnThreshold
	}
	if threshold < MinStealthConnThreshold {
		return MinStealthConnThreshold
	}
	if threshold > MaxStealthConnThreshold {
		return MaxStealthConnThreshold
	}
	return threshold
}

// ResolvedIPv4 returns the validated IPv4 address for the server, or empty string if none.
func (s *Server) ResolvedIPv4() string {
	if s == nil || s.NetworkType == NetworkTypeIPv6Only {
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
	if s == nil || s.NetworkType == NetworkTypeIPv4Only || s.NetworkType == NetworkTypeIPv4NAT {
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

// FormattedNodeName returns the Xray node name formatted with uppercase country code, e.g. "US-dedirock".
func (s *Server) FormattedNodeName() string {
	if s == nil {
		return ""
	}
	return FormatNodeName(s.CountryCode, s.Name)
}

// FormatNodeName joins the country code and server name into a standard node name,
// e.g. "US" + "dedirock" -> "US-dedirock".
//
// Rules:
// 1. If countryCode is empty/whitespace, it returns trimmed serverName.
// 2. If serverName is empty/whitespace, it returns trimmed and uppercased countryCode.
// 3. countryCode is always normalized to uppercase.
// 4. If serverName already starts with countryCode (case-insensitive) followed by
//    a separator ('-', '_', '.', ' ') or a digit, or is exactly equal to countryCode,
//    it avoids duplicate prefixing and normalizes the separator to '-'.
// 5. If serverName begins with countryCode letters but as part of a word (e.g. "user-01" with "US"),
//    it does NOT treat it as a country prefix and properly prepends "US-" ("US-user-01").
func FormatNodeName(countryCode, serverName string) string {
	cc := strings.ToUpper(strings.TrimSpace(countryCode))
	name := strings.TrimSpace(serverName)

	if cc == "" {
		return name
	}
	if name == "" {
		return cc
	}

	// Check if name is already the country code
	if strings.EqualFold(name, cc) {
		return cc
	}

	// Check if name already starts with countryCode
	if len(name) > len(cc) && strings.EqualFold(name[:len(cc)], cc) {
		nextChar := name[len(cc)]
		// If followed by a separator ('-', '_', '.', ' ')
		if nextChar == '-' || nextChar == '_' || nextChar == '.' || nextChar == ' ' {
			rest := strings.TrimLeft(name[len(cc)+1:], "-_. ")
			if rest == "" {
				return cc
			}
			return cc + "-" + rest
		}
		// If followed by a digit (e.g. "US01", "HK1")
		if nextChar >= '0' && nextChar <= '9' {
			return cc + "-" + name[len(cc):]
		}
	}

	return cc + "-" + name
}

// UpdateShareLinkNodeName updates or appends the node name (#fragment) in a proxy share link.
// For standard VLESS, Trojan, Shadowsocks, etc., the fragment after '#' represents the node name.
func UpdateShareLinkNodeName(shareLink, newNodeName string) string {
	if shareLink == "" || newNodeName == "" {
		return shareLink
	}
	escapedName := url.QueryEscape(newNodeName)
	idx := strings.Index(shareLink, "#")
	if idx >= 0 {
		return shareLink[:idx+1] + escapedName
	}
	return shareLink + "#" + escapedName
}

// CalculateNextDueDate 根据起始时间与账单周期，计算出下一个到期时间。
// 若起始时间在过去，会自动按账单周期步进至大于或等于当前参考时间（now）。
func CalculateNextDueDate(startAt time.Time, cycle string, now time.Time) *time.Time {
	if startAt.IsZero() {
		return nil
	}
	cycle = strings.ToLower(strings.TrimSpace(cycle))
	if cycle == "" || cycle == "once" || cycle == "permanent" {
		return nil
	}

	due := startAt
	// 步进函数
	step := func(t time.Time) time.Time {
		switch cycle {
		case "monthly":
			return t.AddDate(0, 1, 0)
		case "quarterly":
			return t.AddDate(0, 3, 0)
		case "semi_annually", "semiannually", "half_year":
			return t.AddDate(0, 6, 0)
		case "annually", "yearly":
			return t.AddDate(1, 0, 0)
		case "biennially", "2year", "two_years":
			return t.AddDate(2, 0, 0)
		case "triennially", "3year", "three_years":
			return t.AddDate(3, 0, 0)
		default:
			return t.AddDate(1, 0, 0)
		}
	}

	// 至少前进一个周期
	due = step(due)

	// 若前进一个周期后仍旧在过去，则持续步进至未来（下一次到期时间）
	// 为防止恶意输入过于久远的日期导致死循环，设置最大步进上限
	if !now.IsZero() && due.Before(now) {
		for i := 0; i < 1000 && due.Before(now); i++ {
			due = step(due)
		}
	}

	return &due
}

// DaysUntilExpiry 计算距到期时间的剩余天数。
// 返回值：
// > 0: 剩余天数
// == 0: 今日到期
// < 0: 已逾期天数
func DaysUntilExpiry(expiresAt *time.Time, now time.Time) (days int, hasExpiry bool) {
	if expiresAt == nil || expiresAt.IsZero() {
		return 0, false
	}
	loc := expiresAt.Location()
	expDate := time.Date(expiresAt.Year(), expiresAt.Month(), expiresAt.Day(), 0, 0, 0, 0, loc)
	nowDate := time.Date(now.In(loc).Year(), now.In(loc).Month(), now.In(loc).Day(), 0, 0, 0, 0, loc)

	diffDays := int(expDate.Sub(nowDate).Hours() / 24)
	return diffDays, true
}

// NormalizeTrafficCalcMode normalizes traffic accounting mode to one of:
// "both" (default), "out", "in", or "max".
func NormalizeTrafficCalcMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "out", "upload", "egress":
		return "out"
	case "in", "download", "ingress":
		return "in"
	case "max":
		return "max"
	default:
		return "both"
	}
}

// ComputeEffectiveTraffic computes billed traffic bytes from sent/recv counters
// according to the configured calculation mode ("both", "out", "in", "max").
func ComputeEffectiveTraffic(sent, recv uint64, mode string) uint64 {
	switch NormalizeTrafficCalcMode(mode) {
	case "out":
		return sent
	case "in":
		return recv
	case "max":
		if sent >= recv {
			return sent
		}
		return recv
	default:
		return sent + recv
	}
}

// TrafficCycleWindow returns the inclusive [startDate, endDate] ("YYYY-MM-DD") and cycleKey
// for the server's active billing cycle containing now.
// When resetDay <= 0, it uses the natural calendar month.
// When resetDay is 1..31, it starts on that day of the current or previous month (clamped to month length).
func TrafficCycleWindow(resetDay int, now time.Time) (startDate, endDate, cycleKey string) {
	if resetDay <= 0 {
		y, m, _ := now.Date()
		first := time.Date(y, m, 1, 0, 0, 0, 0, now.Location())
		last := first.AddDate(0, 1, -1)
		return first.Format("2006-01-02"), last.Format("2006-01-02"), first.Format("2006-01")
	}
	if resetDay > 31 {
		resetDay = 31
	}

	clampDay := func(year int, month time.Month, day int, loc *time.Location) time.Time {
		lastOfMonth := time.Date(year, month+1, 0, 0, 0, 0, 0, loc).Day()
		if day > lastOfMonth {
			day = lastOfMonth
		}
		return time.Date(year, month, day, 0, 0, 0, 0, loc)
	}

	y, m, d := now.Date()
	loc := now.Location()
	curReset := clampDay(y, m, resetDay, loc)
	var start time.Time
	if d >= curReset.Day() {
		start = curReset
	} else {
		prev := time.Date(y, m, 1, 0, 0, 0, 0, loc).AddDate(0, -1, 0)
		start = clampDay(prev.Year(), prev.Month(), resetDay, loc)
	}
	nextReset := start.AddDate(0, 1, 0)
	nextReset = clampDay(nextReset.Year(), nextReset.Month(), resetDay, loc)
	end := nextReset.AddDate(0, 0, -1)
	sStr := start.Format("2006-01-02")
	return sStr, end.Format("2006-01-02"), sStr
}
