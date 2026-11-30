package probe

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/ssh"
)

type prevSample struct {
	timestamp time.Time
	cpuIdle   uint64
	cpuTotal  uint64
	rxBytes   uint64
	txBytes   uint64
}

// Collector collects Komari-benchmark metrics from a single server
type Collector struct {
	mu          sync.Mutex
	prevSamples map[string]*prevSample // serverID -> prevSample
}

func NewCollector() *Collector {
	return &Collector{
		prevSamples: make(map[string]*prevSample),
	}
}

const probeScript = `
echo "===UPTIME==="
cat /proc/uptime 2>/dev/null || echo "0 0"
echo "===LOAD==="
cat /proc/loadavg 2>/dev/null || echo "0 0 0"
echo "===MEM==="
cat /proc/meminfo 2>/dev/null || true
echo "===STAT==="
grep '^cpu ' /proc/stat 2>/dev/null || true
echo "===NET==="
cat /proc/net/dev 2>/dev/null || true
echo "===DISK==="
df -B1 / 2>/dev/null | tail -n 1 || true
echo "===UNAME==="
uname -srm 2>/dev/null || true
echo "===XRAY==="
systemctl is-active xray 2>/dev/null || (rc-service xray status >/dev/null 2>&1 && echo "active") || (pgrep -x xray >/dev/null 2>&1 && echo "active") || echo "inactive"
echo "===SINGBOX==="
if systemctl is-active --quiet sing-box 2>/dev/null || rc-service sing-box status >/dev/null 2>&1 || pgrep -x sing-box >/dev/null 2>&1; then echo active; else echo inactive; fi
echo "===TCP==="
cat /proc/net/tcp /proc/net/tcp6 2>/dev/null | wc -l || echo "0"
echo "===CPUINFO==="
grep -m1 'model name' /proc/cpuinfo 2>/dev/null || echo "model name : CPU"
grep -c '^processor' /proc/cpuinfo 2>/dev/null || echo "1"
echo "===OS==="
cat /etc/os-release 2>/dev/null | grep -E '^(PRETTY_NAME|NAME)=' | head -n 1 || echo 'NAME="Linux"'
echo "===GPU==="
if command -v nvidia-smi >/dev/null 2>&1; then nvidia-smi --query-gpu=index,name,utilization.gpu,memory.total,memory.used,temperature.gpu,power.draw --format=csv,noheader,nounits 2>/dev/null || true; fi
`

// Collect gathers a full snapshot of ProbeStats for the given server over SSH
func (c *Collector) Collect(server *model.Server, rawCredential string) (*model.ProbeStats, error) {
	stats := &model.ProbeStats{
		ServerID:     server.ID,
		Timestamp:    time.Now().UTC(),
		SSHReachable: false,
	}

	// 1. Fast TCP Latency Check
	latency, err := ssh.PingLatency(server.Host, server.SSHPort, 3*time.Second)
	stats.PingLatencyMs = latency
	if err != nil {
		return stats, fmt.Errorf("TCP 握手超时: %w", err)
	}

	// 2. Connect via SSH
	client, err := ssh.Dial(server, rawCredential, 5*time.Second)
	if err != nil {
		return stats, fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer client.Close()
	stats.SSHReachable = true

	// 3. Execute atomic probe script
	stdout, _, err := client.Run(probeScript)
	if err != nil {
		return stats, fmt.Errorf("执行探针采样脚本失败: %w", err)
	}

	// 4. Parse the output sections
	c.parseProbeOutput(stdout, stats)

	return stats, nil
}

func (c *Collector) parseProbeOutput(out string, stats *model.ProbeStats) {
	sections := make(map[string]string)
	lines := strings.Split(out, "\n")
	currentSec := ""
	var secLines []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "===") && strings.HasSuffix(trimmed, "===") {
			if currentSec != "" {
				sections[currentSec] = strings.Join(secLines, "\n")
			}
			currentSec = strings.Trim(trimmed, "=")
			secLines = nil
		} else {
			secLines = append(secLines, line)
		}
	}
	if currentSec != "" {
		sections[currentSec] = strings.Join(secLines, "\n")
	}

	// 1. Uptime
	if val, ok := sections["UPTIME"]; ok {
		parts := strings.Fields(val)
		if len(parts) > 0 {
			if sec, err := strconv.ParseFloat(parts[0], 64); err == nil {
				stats.UptimeSeconds = uint64(sec)
			}
		}
	}

	// 2. Load
	if val, ok := sections["LOAD"]; ok {
		parts := strings.Fields(val)
		if len(parts) >= 3 {
			stats.Load1, _ = strconv.ParseFloat(parts[0], 64)
			stats.Load5, _ = strconv.ParseFloat(parts[1], 64)
			stats.Load15, _ = strconv.ParseFloat(parts[2], 64)
		}
	}

	// 3. Memory
	var memTotal, memAvail, memFree, swapTotal, swapFree uint64
	if val, ok := sections["MEM"]; ok {
		for _, l := range strings.Split(val, "\n") {
			fields := strings.Fields(l)
			if len(fields) >= 2 {
				k := strings.TrimSuffix(fields[0], ":")
				kb, _ := strconv.ParseUint(fields[1], 10, 64)
				bytesVal := kb * 1024
				switch k {
				case "MemTotal":
					memTotal = bytesVal
				case "MemAvailable":
					memAvail = bytesVal
				case "MemFree":
					memFree = bytesVal
				case "SwapTotal":
					swapTotal = bytesVal
				case "SwapFree":
					swapFree = bytesVal
				}
			}
		}
		stats.MemTotal = memTotal
		if memAvail > 0 {
			stats.MemUsed = memTotal - memAvail
		} else {
			stats.MemUsed = memTotal - memFree
		}
		if memTotal > 0 {
			stats.MemPercent = float64(stats.MemUsed) / float64(memTotal) * 100.0
		}
		stats.SwapTotal = swapTotal
		stats.SwapUsed = swapTotal - swapFree
	}

	// 4. CPU usage (Stat)
	var curCPUIdle, curCPUTotal uint64
	if val, ok := sections["STAT"]; ok {
		parts := strings.Fields(val)
		if len(parts) >= 5 {
			var vals [8]uint64
			for i := 1; i < len(parts) && i <= 8; i++ {
				vals[i-1], _ = strconv.ParseUint(parts[i], 10, 64)
				curCPUTotal += vals[i-1]
			}
			curCPUIdle = vals[3] + vals[4] // idle + iowait
		}
	}

	// 5. Network (Net)
	var curRx, curTx uint64
	if val, ok := sections["NET"]; ok {
		for _, l := range strings.Split(val, "\n") {
			if !strings.Contains(l, ":") {
				continue
			}
			parts := strings.Split(l, ":")
			if len(parts) == 2 {
				iface := strings.TrimSpace(parts[0])
				if model.IsVirtualNetInterface(iface) {
					continue
				}
				f := strings.Fields(parts[1])
				if len(f) >= 9 {
					rx, _ := strconv.ParseUint(f[0], 10, 64)
					tx, _ := strconv.ParseUint(f[8], 10, 64)
					curRx += rx
					curTx += tx
				}
			}
		}
		stats.NetTotalRecv = curRx
		stats.NetTotalSent = curTx
	}

	// Rate calculations using delta
	c.mu.Lock()
	prev, hasPrev := c.prevSamples[stats.ServerID]
	now := time.Now()
	if hasPrev && prev != nil {
		dt := now.Sub(prev.timestamp).Seconds()
		if dt > 0.1 {
			// CPU Rate
			dTotal := curCPUTotal - prev.cpuTotal
			dIdle := curCPUIdle - prev.cpuIdle
			if dTotal > 0 && dTotal >= dIdle {
				stats.CPUPercent = float64(dTotal-dIdle) / float64(dTotal) * 100.0
			}

			// Network Speed (Bytes/sec)
			if curRx >= prev.rxBytes {
				stats.NetDownloadSpeed = uint64(float64(curRx-prev.rxBytes) / dt)
			}
			if curTx >= prev.txBytes {
				stats.NetUploadSpeed = uint64(float64(curTx-prev.txBytes) / dt)
			}
		}
	}
	c.prevSamples[stats.ServerID] = &prevSample{
		timestamp: now,
		cpuIdle:   curCPUIdle,
		cpuTotal:  curCPUTotal,
		rxBytes:   curRx,
		txBytes:   curTx,
	}
	c.mu.Unlock()

	// 6. Disk
	if val, ok := sections["DISK"]; ok {
		parts := strings.Fields(val)
		if len(parts) >= 6 {
			stats.DiskTotal, _ = strconv.ParseUint(parts[1], 10, 64)
			stats.DiskUsed, _ = strconv.ParseUint(parts[2], 10, 64)
			if stats.DiskTotal > 0 {
				stats.DiskPercent = float64(stats.DiskUsed) / float64(stats.DiskTotal) * 100.0
			}
		}
	}

	// 7. System Uname
	if val, ok := sections["UNAME"]; ok {
		parts := strings.Fields(val)
		if len(parts) >= 3 {
			stats.Kernel = parts[1]
			stats.Arch = parts[2]
		}
	}

	// 8. Xray Status
	if val, ok := sections["XRAY"]; ok {
		stats.XrayActive = strings.TrimSpace(val) == "active"
	}

	if val, ok := sections["SINGBOX"]; ok {
		active := strings.TrimSpace(val) == "active"
		stats.SingBoxActive = &active
	}

	// 9. TCP Count
	if val, ok := sections["TCP"]; ok {
		count, _ := strconv.Atoi(strings.TrimSpace(val))
		if count > 1 {
			stats.TCPConnCount = count - 1 // minus header line
		}
	}

	// 10. CPU Info
	if val, ok := sections["CPUINFO"]; ok {
		lines := strings.Split(val, "\n")
		for _, l := range lines {
			if strings.Contains(l, "model name") {
				parts := strings.Split(l, ":")
				if len(parts) == 2 {
					stats.CPUModel = strings.TrimSpace(parts[1])
				}
			} else if cores, err := strconv.Atoi(strings.TrimSpace(l)); err == nil && cores > 0 {
				stats.CPUCores = cores
			}
		}
	}

	// 11. OS Name
	if val, ok := sections["OS"]; ok {
		parts := strings.Split(val, "=")
		if len(parts) >= 2 {
			stats.OS = strings.Trim(strings.TrimSpace(parts[1]), "\"")
		}
	}
	if stats.OS == "" {
		stats.OS = "Linux"
	}

	// 12. GPU
	if val, ok := sections["GPU"]; ok {
		if gpus := model.ParseNvidiaSMICSV(val); len(gpus) > 0 {
			stats.GPUs = gpus
		}
	}
}
