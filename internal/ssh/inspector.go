package ssh

import (
	"fmt"
	"net"
	"strings"
	"time"

	"qy-xray/internal/model"
)

// SystemInfo represents inspected hardware & OS specs
type SystemInfo struct {
	OS          string // e.g. "debian", "ubuntu", "centos", "alpine"
	OSVersion   string // e.g. "12", "22.04"
	Arch        string // e.g. "amd64", "arm64"
	XrayArch    string // Corresponding Xray release arch: "64", "arm64-v8a", etc.
	PublicIPv4  string
	PublicIPv6  string
	HasIPv4     bool
	HasIPv6     bool
	IsSystemd   bool
}

// Inspector provides remote host inspection functions
type Inspector struct {
	client *Client
}

func NewInspector(client *Client) *Inspector {
	return &Inspector{client: client}
}

// Inspect gathers detailed system and network status from the remote VPS
func (ins *Inspector) Inspect() (*SystemInfo, error) {
	info := &SystemInfo{}

	// 1. Detect Architecture
	archOut, _, err := ins.client.Run("uname -m")
	if err != nil {
		return nil, fmt.Errorf("检测 CPU 架构失败: %w", err)
	}
	rawArch := strings.TrimSpace(archOut)
	switch rawArch {
	case "x86_64", "amd64":
		info.Arch = "amd64"
		info.XrayArch = "64"
	case "aarch64", "arm64":
		info.Arch = "arm64"
		info.XrayArch = "arm64-v8a"
	case "armv7l", "arm":
		info.Arch = "armv7"
		info.XrayArch = "arm32-v7a"
	default:
		return nil, fmt.Errorf("不支持的 CPU 架构: %s", rawArch)
	}

	// 2. Detect OS Distribution
	osOut, _, _ := ins.client.Run("cat /etc/os-release")
	if strings.Contains(strings.ToLower(osOut), "ubuntu") {
		info.OS = "ubuntu"
	} else if strings.Contains(strings.ToLower(osOut), "debian") {
		info.OS = "debian"
	} else if strings.Contains(strings.ToLower(osOut), "centos") || strings.Contains(strings.ToLower(osOut), "rocky") || strings.Contains(strings.ToLower(osOut), "almalinux") {
		info.OS = "rhel"
	} else if strings.Contains(strings.ToLower(osOut), "alpine") {
		info.OS = "alpine"
	} else {
		info.OS = "linux"
	}

	// 3. Detect Systemd
	initOut, _, _ := ins.client.Run("ps -p 1 -o comm=")
	info.IsSystemd = strings.Contains(strings.TrimSpace(initOut), "systemd")

	// 4. Detect Public IPv4
	ipv4Out, _, _ := ins.client.Run("curl -4 -s -m 4 https://ip.sb || curl -4 -s -m 4 https://api.ipify.org")
	ipv4 := strings.TrimSpace(ipv4Out)
	if net.ParseIP(ipv4) != nil && strings.Count(ipv4, ".") == 3 {
		info.PublicIPv4 = ipv4
		info.HasIPv4 = true
	}

	// 5. Detect Public IPv6
	ipv6Out, _, _ := ins.client.Run("curl -6 -s -m 4 https://ip.sb || curl -6 -s -m 4 https://api64.ipify.org")
	ipv6 := strings.TrimSpace(ipv6Out)
	if parsed := net.ParseIP(ipv6); parsed != nil && parsed.To4() == nil {
		info.PublicIPv6 = ipv6
		info.HasIPv6 = true
	}

	return info, nil
}

// SetupNAT64IfNeeded checks if IPv4 is unreachable. If unreachable and IPv6 works,
// it injects well-known public NAT64 DNS entries to enable GitHub access.
func (ins *Inspector) SetupNAT64IfNeeded() (bool, error) {
	// Test if github.com is reachable
	_, _, err := ins.client.Run("curl -I -s -m 4 https://github.com")
	if err == nil {
		// Reachable directly
		return false, nil
	}

	// Inject NAT64 DNS (Trezor / Kaspa / Cloudflare public NAT64 DNS)
	injectCmd := `
	cp /etc/resolv.conf /etc/resolv.conf.bak 2>/dev/null
	echo "nameserver 2a01:4f9:c010:3f02::1" > /etc/resolv.conf
	echo "nameserver 2a00:1098:2b::1" >> /etc/resolv.conf
	echo "nameserver 2a00:1098:2c::1" >> /etc/resolv.conf
	`
	_, _, err = ins.client.Run(injectCmd)
	if err != nil {
		return false, fmt.Errorf("注入 NAT64 DNS 失败: %w", err)
	}

	// Verify if GitHub is now reachable
	_, _, err = ins.client.Run("curl -I -s -m 6 https://github.com")
	if err != nil {
		return false, fmt.Errorf("注入 NAT64 后仍无法访问 GitHub，请检查 VPS IPv6 网络: %w", err)
	}

	return true, nil
}

// IsPortAvailable checks if a specific port is currently NOT in use on the remote host
func (ins *Inspector) IsPortAvailable(port int) (bool, error) {
	checkCmd := fmt.Sprintf("ss -tulpn | grep -E ':%d\\b'", port)
	stdout, _, _ := ins.client.Run(checkCmd)
	// If grep output is empty, port is available
	return strings.TrimSpace(stdout) == "", nil
}

// PingLatency performs a fast TCP latency check from the local machine to the server's SSH port
func PingLatency(host string, port int, timeout time.Duration) (int64, error) {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	start := time.Now()
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", host, port), timeout)
	if err != nil {
		return -1, err
	}
	defer conn.Close()
	return time.Since(start).Milliseconds(), nil
}

// InferNetworkType automatically recommends a NetworkType based on system inspection
func InferNetworkType(info *SystemInfo) model.NetworkType {
	if info.HasIPv4 && info.HasIPv6 {
		return model.NetworkTypeDualStack
	}
	if info.HasIPv6 && !info.HasIPv4 {
		return model.NetworkTypeIPv6Only
	}
	return model.NetworkTypeIPv4Only
}
