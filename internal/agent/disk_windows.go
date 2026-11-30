//go:build windows

package agent

import (
	"qy-dash/internal/model"

	"github.com/shirou/gopsutil/v4/disk"
)

func (c *Collector) collectDisk(stats *model.ProbeStats) {
	parts, err := disk.Partitions(false)
	if err != nil {
		return
	}
	var totalAll, usedAll uint64
	var list []model.DiskPartitionInfo
	for _, p := range parts {
		u, err := disk.Usage(p.Mountpoint)
		if err != nil || u == nil || u.Total == 0 {
			continue
		}
		totalAll += u.Total
		usedAll += u.Used
		list = append(list, model.DiskPartitionInfo{
			MountPoint: p.Mountpoint,
			Device:     p.Device,
			FSType:     p.Fstype,
			Total:      u.Total,
			Used:       u.Used,
			Percent:    u.UsedPercent,
		})
	}
	if totalAll > 0 {
		stats.DiskTotal = totalAll
		stats.DiskUsed = usedAll
		stats.DiskPercent = float64(usedAll) / float64(totalAll) * 100.0
	}
	stats.DiskPartitions = list
}

func (c *Collector) collectLinuxDiskPartitions(_ *model.ProbeStats, _ []byte) {}
