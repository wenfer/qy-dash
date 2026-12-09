//go:build !windows

package agent

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"qy-dash/internal/model"
)

type linuxMountEntry struct {
	Device       string
	CanonicalKey string
	MountPoint   string
	FSType       string
}

func parseLinuxRealMounts(mountsData []byte, resolveDev func(string) string) []linuxMountEntry {
	var candidates []linuxMountEntry
	for _, line := range splitLines(string(mountsData)) {
		fields := splitFields(line)
		if len(fields) < 3 {
			continue
		}
		dev := fields[0]
		mount := unescapeMountPath(fields[1])
		fsType := fields[2]
		if isVirtualFSType(fsType) || !isRealBlockDevice(dev, fsType) || isIgnoredMountPath(mount) {
			continue
		}

		canonical := dev
		if strings.EqualFold(fsType, "zfs") {
			pool := strings.SplitN(dev, "/", 2)[0]
			canonical = "zfs:" + pool
		} else if resolveDev != nil {
			if resolved := resolveDev(dev); resolved != "" {
				canonical = resolved
			}
		}

		candidates = append(candidates, linuxMountEntry{
			Device:       dev,
			CanonicalKey: canonical,
			MountPoint:   mount,
			FSType:       fsType,
		})
	}

	// Process "/" first so bind mounts of the root device never shadow "/".
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].MountPoint == "/" && candidates[j].MountPoint != "/" {
			return true
		}
		return false
	})

	seenDev := make(map[string]bool, len(candidates))
	seenMount := make(map[string]bool, len(candidates))
	res := make([]linuxMountEntry, 0, len(candidates))
	for _, item := range candidates {
		if seenMount[item.MountPoint] || seenDev[item.CanonicalKey] {
			continue
		}
		seenMount[item.MountPoint] = true
		seenDev[item.CanonicalKey] = true
		res = append(res, item)
	}
	return res
}

func (c *Collector) collectDisk(stats *model.ProbeStats) {
	var parts []model.DiskPartitionInfo
	seenDevID := make(map[uint64]bool)
	hasRoot := false

	if data, err := os.ReadFile(c.procPath("mounts")); err == nil {
		resolveDev := func(dev string) string {
			if resolved, err := filepath.EvalSymlinks(dev); err == nil && resolved != "" {
				return resolved
			}
			return dev
		}
		for _, m := range parseLinuxRealMounts(data, resolveDev) {
			total, used, ok := statfsUsage(m.MountPoint)
			if !ok || total == 0 {
				continue
			}
			if fi, err := os.Stat(m.MountPoint); err == nil {
				if st, ok := fi.Sys().(*syscall.Stat_t); ok {
					devID := uint64(st.Dev)
					if seenDevID[devID] {
						continue
					}
					seenDevID[devID] = true
				}
			}
			if m.MountPoint == "/" {
				hasRoot = true
			}
			parts = append(parts, model.DiskPartitionInfo{
				MountPoint: m.MountPoint,
				Device:     m.Device,
				FSType:     m.FSType,
				Total:      total,
				Used:       used,
				Percent:    float64(used) / float64(total) * 100.0,
			})
		}
	}

	if !hasRoot {
		if total, used, ok := statfsUsage("/"); ok && total > 0 {
			dup := false
			if fi, err := os.Stat("/"); err == nil {
				if st, ok := fi.Sys().(*syscall.Stat_t); ok {
					devID := uint64(st.Dev)
					if seenDevID[devID] {
						dup = true
					} else {
						seenDevID[devID] = true
					}
				}
			}
			if !dup {
				rootPart := model.DiskPartitionInfo{
					MountPoint: "/",
					Total:      total,
					Used:       used,
					Percent:    float64(used) / float64(total) * 100.0,
				}
				parts = append([]model.DiskPartitionInfo{rootPart}, parts...)
			}
		}
	}

	if len(parts) > 0 {
		stats.DiskPartitions = parts
		total, used, pct := aggregateDiskUsage(parts)
		stats.DiskTotal = total
		stats.DiskUsed = used
		stats.DiskPercent = pct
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
