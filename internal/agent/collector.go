package agent

import (
	"bufio"
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"qy-xray/internal/model"
)

type prevSample struct {
	timestamp time.Time
	cpuIdle   uint64
	cpuTotal  uint64
	rxBytes   uint64
	txBytes   uint64
}

// Collector collects system resources natively on the VPS
type Collector struct {
	mu         sync.Mutex
	prevSample *prevSample
}

func NewCollector() *Collector {
	return &Collector{}
}

// Collect gathers real-time system metrics
func (c *Collector) Collect(serverID string) *model.ProbeStats {
	now := time.Now().UTC()
	stats := &model.ProbeStats{
		ServerID:     serverID,
		Timestamp:    now,
		SSHReachable: true, // Agent is running locally on the VPS
	}

	// 1. Basic System & Hardware Info
	stats.HostName, _ = os.Hostname()
	stats.Arch = runtime.GOARCH
	stats.CPUCores = runtime.NumCPU()

	c.collectOSInfo(stats)
	c.collectUptime(stats)
	c.collectLoadAvg(stats)
	c.collectCPUInfo(stats)
	c.collectMemory(stats)
	c.collectDisk(stats)
	c.collectNetwork(stats, now)
	c.collectTCPConns(stats)
	c.collectXrayStatus(stats)

	return stats
}

func (c *Collector) collectOSInfo(stats *model.ProbeStats) {
	// Try /etc/os-release
	if data, err := os.ReadFile("/etc/os-release"); err == nil {
		scanner := bufio.NewScanner(bytes.NewReader(data))
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "PRETTY_NAME=") {
				stats.OS = strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"`)
				break
			}
			if stats.OS == "" && strings.HasPrefix(line, "NAME=") {
				stats.OS = strings.Trim(strings.TrimPrefix(line, "NAME="), `"`)
			}
		}
	}
	if stats.OS == "" {
		stats.OS = runtime.GOOS
	}

	// Kernel version
	if data, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		stats.Kernel = strings.TrimSpace(string(data))
	} else {
		stats.Kernel = runtime.Version()
	}
}

func (c *Collector) collectUptime(stats *model.ProbeStats) {
	if data, err := os.ReadFile("/proc/uptime"); err == nil {
		parts := strings.Fields(string(data))
		if len(parts) > 0 {
			if secs, err := strconv.ParseFloat(parts[0], 64); err == nil {
				stats.UptimeSeconds = uint64(secs)
			}
		}
	}
}

func (c *Collector) collectLoadAvg(stats *model.ProbeStats) {
	if data, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) >= 3 {
			stats.Load1, _ = strconv.ParseFloat(fields[0], 64)
			stats.Load5, _ = strconv.ParseFloat(fields[1], 64)
			stats.Load15, _ = strconv.ParseFloat(fields[2], 64)
		}
	}
}

func (c *Collector) collectCPUInfo(stats *model.ProbeStats) {
	// CPU Model Name
	if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		scanner := bufio.NewScanner(bytes.NewReader(data))
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "model name") || strings.HasPrefix(line, "Hardware") {
				parts := strings.SplitN(line, ":", 2)
				if len(parts) == 2 {
					stats.CPUModel = strings.TrimSpace(parts[1])
					break
				}
			}
		}
	}
	if stats.CPUModel == "" {
		stats.CPUModel = fmt.Sprintf("%d Cores", stats.CPUCores)
	}

	// CPU Utilization from /proc/stat
	if data, err := os.ReadFile("/proc/stat"); err == nil {
		scanner := bufio.NewScanner(bytes.NewReader(data))
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "cpu ") {
				fields := strings.Fields(line)[1:]
				if len(fields) >= 4 {
					var total uint64
					var idle uint64
					for i, f := range fields {
						val, _ := strconv.ParseUint(f, 10, 64)
						total += val
						if i == 3 { // idle field
							idle = val
						}
					}

					c.mu.Lock()
					if c.prevSample != nil && c.prevSample.cpuTotal > 0 && total > c.prevSample.cpuTotal {
						deltaTotal := total - c.prevSample.cpuTotal
						deltaIdle := idle - c.prevSample.cpuIdle
						if deltaTotal > 0 && deltaTotal >= deltaIdle {
							stats.CPUPercent = float64(deltaTotal-deltaIdle) / float64(deltaTotal) * 100.0
						}
					}
					if c.prevSample == nil {
						c.prevSample = &prevSample{}
					}
					c.prevSample.cpuIdle = idle
					c.prevSample.cpuTotal = total
					c.mu.Unlock()
				}
				break
			}
		}
	}
}

func (c *Collector) collectMemory(stats *model.ProbeStats) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return
	}

	var memTotal, memFree, memAvail, buffers, cached uint64
	var swapTotal, swapFree uint64

	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		val, _ := strconv.ParseUint(parts[1], 10, 64)
		valBytes := val * 1024 // convert kB to bytes

		switch parts[0] {
		case "MemTotal:":
			memTotal = valBytes
		case "MemFree:":
			memFree = valBytes
		case "MemAvailable:":
			memAvail = valBytes
		case "Buffers:":
			buffers = valBytes
		case "Cached:":
			cached = valBytes
		case "SwapTotal:":
			swapTotal = valBytes
		case "SwapFree:":
			swapFree = valBytes
		}
	}

	stats.MemTotal = memTotal
	if memAvail > 0 {
		stats.MemUsed = memTotal - memAvail
	} else if memTotal >= (memFree + buffers + cached) {
		stats.MemUsed = memTotal - memFree - buffers - cached
	}

	if stats.MemTotal > 0 {
		stats.MemPercent = float64(stats.MemUsed) / float64(stats.MemTotal) * 100.0
	}

	stats.SwapTotal = swapTotal
	if swapTotal >= swapFree {
		stats.SwapUsed = swapTotal - swapFree
	}
}

func (c *Collector) collectDisk(stats *model.ProbeStats) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs("/", &stat); err == nil {
		// Calculate in bytes
		total := stat.Blocks * uint64(stat.Bsize)
		free := stat.Bfree * uint64(stat.Bsize)
		if total > 0 && total >= free {
			used := total - free
			stats.DiskTotal = total
			stats.DiskUsed = used
			stats.DiskPercent = float64(used) / float64(total) * 100.0
		}
	}
}

func (c *Collector) collectNetwork(stats *model.ProbeStats, now time.Time) {
	data, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return
	}

	var rxTotal, txTotal uint64
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.Contains(line, ":") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		iface := strings.TrimSpace(parts[0])
		if iface == "lo" || strings.HasPrefix(iface, "docker") || strings.HasPrefix(iface, "veth") {
			continue
		}

		fields := strings.Fields(parts[1])
		if len(fields) >= 9 {
			rx, _ := strconv.ParseUint(fields[0], 10, 64)
			tx, _ := strconv.ParseUint(fields[8], 10, 64)
			rxTotal += rx
			txTotal += tx
		}
	}

	stats.NetTotalRecv = rxTotal
	stats.NetTotalSent = txTotal

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.prevSample != nil && !c.prevSample.timestamp.IsZero() {
		duration := now.Sub(c.prevSample.timestamp).Seconds()
		if duration > 0.1 {
			if rxTotal >= c.prevSample.rxBytes {
				stats.NetDownloadSpeed = uint64(float64(rxTotal-c.prevSample.rxBytes) / duration)
			}
			if txTotal >= c.prevSample.txBytes {
				stats.NetUploadSpeed = uint64(float64(txTotal-c.prevSample.txBytes) / duration)
			}
		}
	}

	if c.prevSample == nil {
		c.prevSample = &prevSample{}
	}
	c.prevSample.rxBytes = rxTotal
	c.prevSample.txBytes = txTotal
	c.prevSample.timestamp = now
}

func (c *Collector) collectTCPConns(stats *model.ProbeStats) {
	count := 0
	for _, path := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		if data, err := os.ReadFile(path); err == nil {
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			if len(lines) > 1 {
				count += len(lines) - 1 // minus header line
			}
		}
	}
	stats.TCPConnCount = count
}

func (c *Collector) collectXrayStatus(stats *model.ProbeStats) {
	// 1. Check systemctl is-active xray (Systemd)
	if out, err := exec.Command("systemctl", "is-active", "xray").Output(); err == nil {
		if strings.TrimSpace(string(out)) == "active" {
			stats.XrayActive = true
			return
		}
	}

	// 2. Check rc-service xray status (OpenRC on Alpine Linux)
	if err := exec.Command("rc-service", "xray", "status").Run(); err == nil {
		stats.XrayActive = true
		return
	}

	// 3. Fallback: check /proc cmdline or comm
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if len(name) > 0 && name[0] >= '0' && name[0] <= '9' {
			comm, err := os.ReadFile(filepath.Join("/proc", name, "comm"))
			if err == nil && strings.TrimSpace(string(comm)) == "xray" {
				stats.XrayActive = true
				return
			}
		}
	}
}

// MeasurePingLatency performs a fast TCP handshake to target server to measure latency
func MeasurePingLatency(targetHostPort string, timeout time.Duration) int64 {
	start := time.Now()
	conn, err := net.DialTimeout("tcp", targetHostPort, timeout)
	if err != nil {
		return -1
	}
	_ = conn.Close()
	return time.Since(start).Milliseconds()
}
