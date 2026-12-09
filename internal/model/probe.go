package model

import (
	"strconv"
	"strings"
	"time"
)

// GPUInfo represents real-time telemetry for a single GPU device (benchmarked against Komari Monitor).
type GPUInfo struct {
	Index       int     `json:"index"`
	Name        string  `json:"name"`
	Vendor      string  `json:"vendor,omitempty"`
	Usage       float64 `json:"usage"`                 // 0.0 - 100.0%
	MemTotal    uint64  `json:"mem_total"`             // bytes
	MemUsed     uint64  `json:"mem_used"`              // bytes
	MemPercent  float64 `json:"mem_percent"`           // 0.0 - 100.0%
	Temperature float64 `json:"temperature,omitempty"` // Celsius
	PowerDraw   float64 `json:"power_draw,omitempty"`  // Watts
}

// ParseNvidiaSMICSV parses output from:
// nvidia-smi --query-gpu=index,name,utilization.gpu,memory.total,memory.used,temperature.gpu,power.draw --format=csv,noheader,nounits
func ParseNvidiaSMICSV(raw string) []GPUInfo {
	var gpus []GPUInfo
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		cols := strings.Split(line, ",")
		if len(cols) < 5 {
			continue
		}
		idx, err := strconv.Atoi(strings.TrimSpace(cols[0]))
		if err != nil {
			idx = len(gpus)
		}
		name := strings.TrimSpace(cols[1])
		if name == "" {
			name = "NVIDIA GPU"
		}
		usage := parseGPUFloat(cols[2])
		if usage < 0 {
			usage = 0
		} else if usage > 100 {
			usage = 100
		}
		memTotalMiB := parseGPUFloat(cols[3])
		memUsedMiB := parseGPUFloat(cols[4])
		memTotal := uint64(memTotalMiB * 1024 * 1024)
		memUsed := uint64(memUsedMiB * 1024 * 1024)
		var memPct float64
		if memTotal > 0 {
			memPct = float64(memUsed) / float64(memTotal) * 100.0
		}
		var temp, power float64
		if len(cols) > 5 {
			temp = parseGPUFloat(cols[5])
		}
		if len(cols) > 6 {
			power = parseGPUFloat(cols[6])
		}
		gpus = append(gpus, GPUInfo{
			Index:       idx,
			Name:        name,
			Vendor:      "NVIDIA",
			Usage:       usage,
			MemTotal:    memTotal,
			MemUsed:     memUsed,
			MemPercent:  memPct,
			Temperature: temp,
			PowerDraw:   power,
		})
	}
	return gpus
}

func parseGPUFloat(raw string) float64 {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "[") || strings.EqualFold(s, "N/A") {
		return 0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

// DiskPartitionInfo represents storage telemetry for a single mounted partition.
type DiskPartitionInfo struct {
	MountPoint string  `json:"mount_point"`
	Device     string  `json:"device,omitempty"`
	FSType     string  `json:"fs_type,omitempty"`
	Total      uint64  `json:"total"`
	Used       uint64  `json:"used"`
	Percent    float64 `json:"percent"`
}

// NetInterfaceInfo represents a host network interface and its assigned IP addresses.
type NetInterfaceInfo struct {
	Name     string   `json:"name"`
	MAC      string   `json:"mac,omitempty"`
	Up       bool     `json:"up"`
	Loopback bool     `json:"loopback,omitempty"`
	Virtual  bool     `json:"virtual,omitempty"`
	IPv4     []string `json:"ipv4,omitempty"`
	IPv6     []string `json:"ipv6,omitempty"`
}

// TemperatureSensor represents a hardware temperature sensor reading in Celsius.
type TemperatureSensor struct {
	Name        string  `json:"name"`
	Temperature float64 `json:"temperature"`
}

// MetricSample represents a persisted time-series data point for a server.
type MetricSample struct {
	ServerID         string  `json:"server_id,omitempty"`
	Timestamp        int64   `json:"ts"`
	CPUPercent       float64 `json:"cpu_percent"`
	MemPercent       float64 `json:"mem_percent"`
	DiskPercent      float64 `json:"disk_percent"`
	Load1            float64 `json:"load_1"`
	NetUploadSpeed   uint64  `json:"net_upload_speed"`
	NetDownloadSpeed uint64  `json:"net_download_speed"`
	TCPConnCount     int     `json:"tcp_conn_count"`
	PingLatencyMs    int64   `json:"ping_latency_ms"`
	GPUUsage         float64 `json:"gpu_usage"`
	GPUMemPercent    float64 `json:"gpu_mem_percent"`
	CPUTemp          float64 `json:"cpu_temp"`
}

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
	DiskTotal      uint64              `json:"disk_total"`   // bytes
	DiskUsed       uint64              `json:"disk_used"`    // bytes
	DiskPercent    float64             `json:"disk_percent"` // 0.0 - 100.0%
	DiskPartitions []DiskPartitionInfo `json:"disk_partitions,omitempty"`
	NetInterfaces  []NetInterfaceInfo  `json:"net_interfaces,omitempty"`
	Load1          float64             `json:"load_1"`
	Load5          float64             `json:"load_5"`
	Load15         float64             `json:"load_15"`
	ProcessCount   int                 `json:"process_count,omitempty"`
	Temperatures   []TemperatureSensor `json:"temperatures,omitempty"`
	GPUs           []GPUInfo           `json:"gpus,omitempty"`

	// Network Bandwidth & Cumulative Transfer (Komari metrics)
	NetUploadSpeed   uint64 `json:"net_upload_speed"`   // Bytes/sec
	NetDownloadSpeed uint64 `json:"net_download_speed"` // Bytes/sec
	NetTotalSent     uint64 `json:"net_total_sent"`     // Cumulative Bytes out (from boot)
	NetTotalRecv     uint64 `json:"net_total_recv"`     // Cumulative Bytes in (from boot)
	MonthTotalSent   uint64 `json:"month_total_sent"`   // 当前周期累计出站
	MonthTotalRecv   uint64 `json:"month_total_recv"`   // 当前周期累计入站
	TrafficUsedBytes uint64 `json:"traffic_used_bytes,omitempty"` // 按节点计费口径折算的周期已用流量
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
