package agent

import (
	"context"
	"fmt"
	"sync"
	"time"

	"qy-dash/internal/cleaner"
)

// DiskCleaner coordinates autonomous disk space optimization on the VPS
type DiskCleaner struct {
	mu         sync.Mutex
	lastClean  time.Time
	isCleaning bool
}

func NewDiskCleaner() *DiskCleaner {
	return &DiskCleaner{}
}

// CheckAndClean examines disk usage and triggers an autonomous cleanup routine if:
// 1. Disk usage is high (>= 80%, or >= 75% for small disks <= 10GB common on NAT VPS)
// 2. Periodic hygiene interval elapsed (every 24 hours)
func (c *DiskCleaner) CheckAndClean(ctx context.Context, diskTotal, diskUsed uint64, diskPercent float64) {
	c.mu.Lock()
	if c.isCleaning {
		c.mu.Unlock()
		return
	}

	now := time.Now()
	shouldClean := false
	cooldown := 24 * time.Hour

	// NAT VPS or small disk (<= 10GB)
	isSmallDisk := diskTotal > 0 && diskTotal <= 10*1024*1024*1024
	if isSmallDisk && diskPercent >= 75.0 {
		shouldClean = true
		cooldown = 6 * time.Hour
	} else if diskPercent >= 80.0 {
		shouldClean = true
		cooldown = 6 * time.Hour
		if diskPercent >= 90.0 {
			cooldown = 1 * time.Hour
		}
	} else if !c.lastClean.IsZero() && now.Sub(c.lastClean) >= 24*time.Hour {
		shouldClean = true
		cooldown = 24 * time.Hour
	} else if c.lastClean.IsZero() && diskPercent >= 70.0 {
		shouldClean = true
		cooldown = 6 * time.Hour
	}

	if !shouldClean || (!c.lastClean.IsZero() && now.Sub(c.lastClean) < cooldown) {
		c.mu.Unlock()
		return
	}

	c.isCleaning = true
	c.mu.Unlock()

	go func() {
		defer func() {
			c.mu.Lock()
			c.isCleaning = false
			c.mu.Unlock()
		}()

		cleanCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()

		res, err := cleaner.LocalCleanup(cleanCtx)
		c.mu.Lock()
		c.lastClean = time.Now()
		c.mu.Unlock()

		if err != nil {
			fmt.Printf("[%s] ⚠️ 自动磁盘瘦身执行异常: %v\n", time.Now().Format("15:04:05"), err)
			return
		}
		if res != nil && res.FreedBytes > 0 {
			fmt.Printf("[%s] 🧹 自动磁盘瘦身完成: 成功释放 %s 空间，当前磁盘占用: %.1f%%\n",
				time.Now().Format("15:04:05"), res.FreedHuman, res.DiskPercent)
		}
	}()
}
