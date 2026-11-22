package ssh

import (
	"fmt"
	"net"
	"strings"
	"time"
)

// SystemInfo represents inspected hardware & OS specs
type SystemInfo struct {
	OS         string // e.g. "debian", "ubuntu", "centos", "alpine"
	OSVersion  string // e.g. "12", "22.04"
	Arch       string // e.g. "amd64", "arm64"
	XrayArch   string // Corresponding Xray release arch: "64", "arm64-v8a", etc.
	PublicIPv4 string
	PublicIPv6 string
	HasIPv4    bool
	HasIPv6    bool
	IsSystemd  bool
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
	osOut, _, _ := ins.client.Run("cat /etc/os-release 2>/dev/null || cat /etc/redhat-release 2>/dev/null || true")
	osLower := strings.ToLower(osOut)
	if strings.Contains(osLower, "ubuntu") {
		info.OS = "ubuntu"
	} else if strings.Contains(osLower, "debian") {
		info.OS = "debian"
	} else if strings.Contains(osLower, "centos") ||
		strings.Contains(osLower, "red hat") ||
		strings.Contains(osLower, "rhel") ||
		strings.Contains(osLower, "oracle") ||
		strings.Contains(osLower, `id="ol"`) ||
		strings.Contains(osLower, "rocky") ||
		strings.Contains(osLower, "almalinux") ||
		strings.Contains(osLower, "fedora") ||
		strings.Contains(osLower, "amzn") ||
		strings.Contains(osLower, "amazon linux") {
		info.OS = "rhel"
	} else if strings.Contains(osLower, "suse") || strings.Contains(osLower, "sles") {
		info.OS = "suse"
	} else if strings.Contains(osLower, "arch") {
		info.OS = "arch"
	} else if strings.Contains(osLower, "alpine") {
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

// NAT64DNSScript 向 /etc/resolv.conf **追加**公共 NAT64 DNS 并去重。
//
// 必须是追加而非覆盖：/etc/resolv.conf 里通常还有 VPS 自配的 nameserver、
// search 域与 options，用 ">" 覆盖会把它们全部摧毁，导致节点既解析不了
// 自己的内网域名、也丢掉原有外网 DNS。
//
// 早期 SSH 路径（SetupNAT64IfNeeded）用的正是 ">" 覆盖，而部署路径
// （xray.DeployOrchestrator）用的是追加去重——同一件事两套实现导致行为分裂。
// 现统一到本常量，两个调用方共用，杜绝再次漂移。
const NAT64DNSScript = `
for ns in "2a01:4f9:c010:3f02::1" "2a00:1098:2b::1" "2a00:1098:2c::1"; do
    grep -q "$ns" /etc/resolv.conf 2>/dev/null || echo "nameserver $ns" >> /etc/resolv.conf 2>/dev/null || true
done
`

// NAT64DNSScriptRevert 删除上述三个条目中「本次注入新增」的行。
// 只删新增行：原本就存在的 DNS 属于机器自身配置，不应被动到。
//
// 实现上刻意避开 sed -i：BSD sed（macOS）的 -i 必须跟一个后缀参数，
// GNU sed 则是原地编辑，两者行为不同；而 "\\|...|d" 在 GNU sed 中反斜杠+竖线
// 表示「或」，末尾空分支会匹配**所有行**，等于删光 resolv.conf。
// 这里用 grep -v + 重定向，两种 sed 语义都不依赖，且保留原文件权限与 inode。
const NAT64DNSScriptRevert = `
for ns in "2a01:4f9:c010:3f02::1" "2a00:1098:2b::1" "2a00:1098:2c::1"; do
    grep -q "^nameserver $ns$" /etc/resolv.conf 2>/dev/null || continue
    tmp="/etc/resolv.conf.qy-tmp.$$"
    if grep -v "^nameserver $ns$" /etc/resolv.conf > "$tmp" 2>/dev/null; then
        cat "$tmp" > /etc/resolv.conf 2>/dev/null || true
    fi
    rm -f "$tmp" 2>/dev/null || true
done
`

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
	if _, _, err = ins.client.Run(NAT64DNSScript); err != nil {
		return false, fmt.Errorf("注入 NAT64 DNS 失败: %w", err)
	}

	// Verify if GitHub is now reachable
	_, _, err = ins.client.Run("curl -I -s -m 6 https://github.com")
	if err != nil {
		// 注入无效：还原本次追加的内容，避免留下无用且可能干扰的 DNS 条目。
		// 追加方式无法靠备份文件还原（备份是注入前状态，但期间可能有其他变更），
		// 故只删除本次写入的、原本不存在的那些行。
		if _, _, rerr := ins.client.Run(NAT64DNSScriptRevert); rerr != nil {
			return false, fmt.Errorf("注入 NAT64 后仍无法访问 GitHub，且回滚 DNS 失败（请手工检查 /etc/resolv.conf）: %w", err)
		}
		return false, fmt.Errorf("注入 NAT64 后仍无法访问 GitHub，请检查 VPS IPv6 网络: %w", err)
	}

	return true, nil
}

// 说明：端口占用检测请使用 probe.PortChecker.InspectLocalListeningPorts，
// 它做了 ss → netstat → /proc/net/tcp 三级回退。此前本文件还有一个
// IsPortAvailable，仅执行 `ss` 并丢弃 error：Alpine 等无 ss 的环境下
// stdout 恒为空，会把「已占用」误报为「可用」。该函数无调用方，已移除。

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
