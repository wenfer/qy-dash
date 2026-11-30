//go:build !windows

package agent

import (
	"syscall"

	"qy-dash/internal/model"
)

func (c *Collector) collectDisk(stats *model.ProbeStats) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs("/", &stat); err == nil {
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

func statfsUsage(mountPoint string) (total, used uint64, ok bool) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(mountPoint, &stat); err != nil {
		return 0, 0, false
	}
	total = stat.Blocks * uint64(stat.Bsize)
	free := stat.Bfree * uint64(stat.Bsize)
	if total == 0 || total < free {
		return 0, 0, false
	}
	return total, total - free, true
}

// collectLinuxExtraPartitions appends real mounted partitions when running on Linux.
func (c *Collector) collectLinuxDiskPartitions(stats *model.ProbeStats, mountsData []byte) {
	seenDev := make(map[string]bool)
	seenMount := make(map[string]bool)
	var parts []model.DiskPartitionInfo

	lines := splitLines(string(mountsData))
	for _, line := range lines {
		fields := splitFields(line)
		if len(fields) < 3 {
			continue
		}
		dev, mount, fsType := fields[0], fields[1], fields[2]
		if isVirtualFSType(fsType) {
			continue
		}
		if !hasRealDevicePrefix(dev) {
			continue
		}
		if seenMount[mount] || seenDev[dev] {
			continue
		}
		total, used, ok := statfsUsage(mount)
		if !ok || total == 0 {
			continue
		}
		seenMount[mount] = true
		seenDev[dev] = true
		pct := float64(used) / float64(total) * 100.0
		parts = append(parts, model.DiskPartitionInfo{
			MountPoint: mount,
			Device:     dev,
			FSType:     fsType,
			Total:      total,
			Used:       used,
			Percent:    pct,
		})
	}
	if len(parts) > 0 {
		stats.DiskPartitions = parts
	}
}
