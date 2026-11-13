package model

import (
	"strings"
	"time"
)

// ProbeStats represents comprehensive server monitoring metrics (benchmarked against Komari Monitor)
type ProbeStats struct {
	ServerID  string    `json:"server_id"`
	Timestamp time.Time `json:"timestamp"`

	// System & Hardware
	HostName      string `json:"hostname,omitempty"`
	OS            string `json:"os"`             // e.g. "Debian 12"
	Kernel        string `json:"kernel"`         // e.g. "6.1.0-18-amd64"
	Arch          string `json:"arch"`           // e.g. "amd64"
	CPUModel      string `json:"cpu_model"`      // e.g. "Intel Xeon / AMD EPYC"
	CPUCores      int    `json:"cpu_cores"`      // e.g. 2
	UptimeSeconds uint64 `json:"uptime_seconds"` // e.g. 86400

	// Real-time Resources
	CPUPercent  float64 `json:"cpu_percent"`  // 0.0 - 100.0%
	MemTotal    uint64  `json:"mem_total"`    // bytes
	MemUsed     uint64  `json:"mem_used"`     // bytes
	MemPercent  float64 `json:"mem_percent"`  // 0.0 - 100.0%
	SwapTotal   uint64  `json:"swap_total"`   // bytes
	SwapUsed    uint64  `json:"swap_used"`    // bytes
	DiskTotal   uint64  `json:"disk_total"`   // bytes
	DiskUsed    uint64  `json:"disk_used"`    // bytes
	DiskPercent float64 `json:"disk_percent"` // 0.0 - 100.0%
	Load1       float64 `json:"load_1"`
	Load5       float64 `json:"load_5"`
	Load15      float64 `json:"load_15"`

	// Network Bandwidth & Cumulative Transfer (Komari metrics)
	NetUploadSpeed   uint64 `json:"net_upload_speed"`   // Bytes/sec
	NetDownloadSpeed uint64 `json:"net_download_speed"` // Bytes/sec
	NetTotalSent     uint64 `json:"net_total_sent"`     // Cumulative Bytes out (from boot)
	NetTotalRecv     uint64 `json:"net_total_recv"`     // Cumulative Bytes in (from boot)
	MonthTotalSent   uint64 `json:"month_total_sent"`   // 当月累计出站 (当前自然月实际计量)
	MonthTotalRecv   uint64 `json:"month_total_recv"`   // 当月累计入站 (当前自然月实际计量)
	TCPConnCount     int    `json:"tcp_conn_count"`

	// Proxy Core Traffic Metrics (from Xray/Sing-box Stats API)
	ProxyTotalSent      uint64            `json:"proxy_total_sent,omitempty"`        // 代理核心累计上行
	ProxyTotalRecv      uint64            `json:"proxy_total_recv,omitempty"`        // 代理核心累计下行
	MonthProxyTotalSent uint64            `json:"month_proxy_total_sent,omitempty"`  // 当月代理累计上行
	MonthProxyTotalRecv uint64            `json:"month_proxy_total_recv,omitempty"`  // 当月代理累计下行
	UserProxyTraffic    map[string]uint64 `json:"user_proxy_traffic,omitempty"`      // 各输出订阅的代理累计流量 (sub_{output_id} 聚合)

	// Health & Service
	PingLatencyMs int64  `json:"ping_latency_ms"`           // TCP latency
	SingBoxActive *bool  `json:"sing_box_active,omitempty"` // nil for agents predating sing-box monitoring
	XrayActive    bool   `json:"xray_active"`               // systemctl is-active xray
	SSHReachable  bool   `json:"ssh_reachable"`
	AgentVersion  string `json:"agent_version,omitempty"` // e.g. "2.0.0"
}

// ServerWithStats embeds Server with its latest real-time ProbeStats and XrayNode info
type ServerWithStats struct {
	Server Server      `json:"server"`
	Stats  *ProbeStats `json:"stats,omitempty"`
	Node   *XrayNode   `json:"node"`
	Nodes  []*XrayNode `json:"nodes"`
}

// GlobalOverview represents the aggregated metrics across all monitored servers
type GlobalOverview struct {
	TotalServers     int    `json:"total_servers"`
	OnlineServers    int    `json:"online_servers"`
	TotalXrayNodes   int    `json:"total_xray_nodes"`
	ActiveXrayNodes  int    `json:"active_xray_nodes"`
	TotalUploadSpeed uint64 `json:"total_upload_speed"`   // Total current upload B/s
	TotalDownSpeed   uint64 `json:"total_download_speed"` // Total current download B/s
	TotalSent        uint64 `json:"total_sent"`           // 当月实际累计出站字节数
	TotalRecv        uint64 `json:"total_recv"`           // 当月实际累计入站字节数
	ExpiringServers  int    `json:"expiring_servers"`     // 7天内即将到期服务器数量
	ExpiredServers   int    `json:"expired_servers"`      // 已过期服务器数量
	Timestamp        int64  `json:"timestamp"`
}

// DailyTrafficDelta represents incremental traffic delta to be accumulated
type DailyTrafficDelta struct {
	ServerID string `json:"server_id"`
	Date     string `json:"date"` // YYYY-MM-DD
	Sent     uint64 `json:"sent"`
	Recv     uint64 `json:"recv"`
}

// DailyTrafficRecord represents recorded traffic for a server on a specific calendar day
type DailyTrafficRecord struct {
	ServerID  string `json:"server_id"`
	Date      string `json:"date"` // YYYY-MM-DD
	BytesSent uint64 `json:"bytes_sent"`
	BytesRecv uint64 `json:"bytes_recv"`
}

// IsVirtualNetInterface 判断给定的网卡接口名是否为虚拟接口、回环、容器网桥或隧道网卡
// 排除这类网卡能彻底避免流量被 Docker/VPN 重复计算翻倍（2~3倍虚高）。
func IsVirtualNetInterface(name string) bool {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" || name == "lo" || strings.HasPrefix(name, "lo:") {
		return true
	}
	// Docker / 容器虚拟网卡与网桥
	if strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "veth") || strings.HasPrefix(name, "br-") || strings.HasPrefix(name, "bridge") {
		return true
	}
	// Kubernetes / CNI 虚拟网络接口
	if strings.HasPrefix(name, "cni") || strings.HasPrefix(name, "flannel") || strings.HasPrefix(name, "calico") || strings.HasPrefix(name, "kube") {
		return true
	}
	// VPN / 代理 / 隧道接口（tun, tap, wg, tailscale, zerotier）
	if strings.HasPrefix(name, "tun") || strings.HasPrefix(name, "tap") || strings.HasPrefix(name, "wg") || strings.HasPrefix(name, "tailscale") || strings.HasPrefix(name, "zt") {
		return true
	}
	// 虚拟 dummy、测试与从属接口
	if strings.HasPrefix(name, "dummy") || strings.HasPrefix(name, "bond_slave") {
		return true
	}
	return false
}
