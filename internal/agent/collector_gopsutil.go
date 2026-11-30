package agent

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"qy-dash/internal/model"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
	"github.com/shirou/gopsutil/v4/sensors"
)

// collectCrossPlatform gathers system telemetry via gopsutil on non-Linux hosts (macOS / Windows).
func (c *Collector) collectCrossPlatform(stats *model.ProbeStats, now time.Time) {
	c.staticOnce.Do(func() {
		hostName, _ := os.Hostname()
		osName := runtime.GOOS
		kernel := runtime.Version()
		if hi, err := host.Info(); err == nil && hi != nil {
			if hi.Hostname != "" {
				hostName = hi.Hostname
			}
			if hi.Platform != "" {
				osName = strings.TrimSpace(hi.Platform + " " + hi.PlatformVersion)
			} else if hi.OS != "" {
				osName = hi.OS
			}
			if hi.KernelVersion != "" {
				kernel = hi.KernelVersion
			}
		}
		cpuModel := fmt.Sprintf("%d Cores", runtime.NumCPU())
		if ci, err := cpu.Info(); err == nil && len(ci) > 0 && ci[0].ModelName != "" {
			cpuModel = strings.TrimSpace(ci[0].ModelName)
		}
		c.static = staticInfo{
			hostName: hostName,
			os:       osName,
			kernel:   kernel,
			cpuModel: cpuModel,
		}
	})

	stats.HostName = c.static.hostName
	stats.OS = c.static.os
	stats.Kernel = c.static.kernel
	stats.Arch = runtime.GOARCH
	stats.CPUModel = c.static.cpuModel
	stats.CPUCores = runtime.NumCPU()

	if up, err := host.Uptime(); err == nil {
		stats.UptimeSeconds = up
	}

	if avg, err := load.Avg(); err == nil && avg != nil {
		stats.Load1 = avg.Load1
		stats.Load5 = avg.Load5
		stats.Load15 = avg.Load15
	}

	if pcts, err := cpu.Percent(0, false); err == nil && len(pcts) > 0 {
		stats.CPUPercent = pcts[0]
	}

	if vm, err := mem.VirtualMemory(); err == nil && vm != nil {
		stats.MemTotal = vm.Total
		stats.MemUsed = vm.Used
		stats.MemPercent = vm.UsedPercent
	}
	if sm, err := mem.SwapMemory(); err == nil && sm != nil {
		stats.SwapTotal = sm.Total
		stats.SwapUsed = sm.Used
	}

	// Disk & Partitions
	if parts, err := disk.Partitions(false); err == nil {
		var list []model.DiskPartitionInfo
		var primaryTotal, primaryUsed uint64
		var sumTotal, sumUsed uint64
		seen := make(map[string]bool)
		for _, p := range parts {
			if isVirtualFSType(p.Fstype) || seen[p.Mountpoint] {
				continue
			}
			u, err := disk.Usage(p.Mountpoint)
			if err != nil || u == nil || u.Total == 0 {
				continue
			}
			seen[p.Mountpoint] = true
			list = append(list, model.DiskPartitionInfo{
				MountPoint: p.Mountpoint,
				Device:     p.Device,
				FSType:     p.Fstype,
				Total:      u.Total,
				Used:       u.Used,
				Percent:    u.UsedPercent,
			})
			sumTotal += u.Total
			sumUsed += u.Used
			if p.Mountpoint == "/" || strings.EqualFold(p.Mountpoint, `C:\`) {
				primaryTotal = u.Total
				primaryUsed = u.Used
			}
		}
		if primaryTotal > 0 {
			stats.DiskTotal = primaryTotal
			stats.DiskUsed = primaryUsed
			stats.DiskPercent = float64(primaryUsed) / float64(primaryTotal) * 100.0
		} else if sumTotal > 0 {
			stats.DiskTotal = sumTotal
			stats.DiskUsed = sumUsed
			stats.DiskPercent = float64(sumUsed) / float64(sumTotal) * 100.0
		}
		stats.DiskPartitions = list
	} else {
		c.collectDisk(stats)
	}

	// Network I/O
	if ios, err := net.IOCounters(true); err == nil {
		var rxTotal, txTotal uint64
		for _, ioStat := range ios {
			if model.IsVirtualNetInterface(ioStat.Name) {
				continue
			}
			rxTotal += ioStat.BytesRecv
			txTotal += ioStat.BytesSent
		}
		stats.NetTotalRecv = rxTotal
		stats.NetTotalSent = txTotal

		c.mu.Lock()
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
		c.mu.Unlock()
	}

	if conns, err := net.Connections("tcp"); err == nil {
		stats.TCPConnCount = len(conns)
	}

	if pids, err := process.Pids(); err == nil {
		stats.ProcessCount = len(pids)
	}

	if temps, err := sensors.SensorsTemperatures(); err == nil && len(temps) > 0 {
		var list []model.TemperatureSensor
		for _, t := range temps {
			if t.Temperature > 0 && t.Temperature < 150 {
				list = append(list, model.TemperatureSensor{
					Name:        t.SensorKey,
					Temperature: t.Temperature,
				})
			}
		}
		stats.Temperatures = list
	}

	c.collectGPU(stats)
}
