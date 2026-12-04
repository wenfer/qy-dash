package cleaner

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// CleanResult represents the execution outcome of a disk cleanup
type CleanResult struct {
	BeforeUsedBytes  uint64  `json:"before_used_bytes"`
	BeforeTotalBytes uint64  `json:"before_total_bytes"`
	AfterUsedBytes   uint64  `json:"after_used_bytes"`
	AfterTotalBytes  uint64  `json:"after_total_bytes"`
	FreedBytes       uint64  `json:"freed_bytes"`
	FreedHuman       string  `json:"freed_human"`
	DiskPercent      float64 `json:"disk_percent"`
	RawLog           string  `json:"raw_log,omitempty"`
}

// DiskCleanupScript is a cross-distribution, safe, non-destructive cleanup script.
// It targets transient caches, rotated logs, systemd journals, and brute-force auth logs
// that commonly exhaust disk space on small NAT VPS boxes.
const DiskCleanupScript = `#!/bin/sh
export PATH="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

# 1. Measure disk usage before cleanup
if df -B1 / >/dev/null 2>&1; then
    BEFORE_USED=$(df -B1 / 2>/dev/null | awk 'NR==2 {print $3}')
    BEFORE_TOTAL=$(df -B1 / 2>/dev/null | awk 'NR==2 {print $2}')
else
    BEFORE_USED=$(df -k / 2>/dev/null | awk 'NR==2 {print $3 * 1024}')
    BEFORE_TOTAL=$(df -k / 2>/dev/null | awk 'NR==2 {print $2 * 1024}')
fi
[ -z "$BEFORE_USED" ] && BEFORE_USED=0
[ -z "$BEFORE_TOTAL" ] && BEFORE_TOTAL=0

# 2. Vacuum systemd journal logs (retain at most 20MB and 2 days)
if command -v journalctl >/dev/null 2>&1; then
    journalctl --vacuum-size=20M --vacuum-time=2d >/dev/null 2>&1 || true
fi

# 3. Clean package manager caches
# Debian / Ubuntu (APT)
if command -v apt-get >/dev/null 2>&1; then
    apt-get clean >/dev/null 2>&1 || true
    apt-get autoclean -y >/dev/null 2>&1 || true
    rm -rf /var/lib/apt/lists/*-Packages* 2>/dev/null || true
fi

# Alpine Linux (APK)
if command -v apk >/dev/null 2>&1; then
    apk cache clean >/dev/null 2>&1 || true
    rm -rf /var/cache/apk/* 2>/dev/null || true
fi

# RHEL / CentOS / Alma / Rocky / Fedora (DNF / YUM)
if command -v dnf >/dev/null 2>&1; then
    dnf clean all >/dev/null 2>&1 || true
    rm -rf /var/cache/dnf/* 2>/dev/null || true
elif command -v yum >/dev/null 2>&1; then
    yum clean all >/dev/null 2>&1 || true
    rm -rf /var/cache/yum/* 2>/dev/null || true
fi

# Arch Linux (Pacman)
if command -v pacman >/dev/null 2>&1; then
    pacman -Sc --noconfirm >/dev/null 2>&1 || true
fi

# 4. Clean compressed and rotated log archives in /var/log
find /var/log -type f \( -name "*.gz" -o -name "*.[0-9]" -o -name "*.old" -o -name "*.xz" -o -name "*.1" \) -delete 2>/dev/null || true

# 5. Truncate oversized active logs (all top-level and one-level-deep files in /var/log
#    larger than 10MB: syslog, auth.log, secure, kern.log, maillog, btmp, nginx, audit, etc.)
#    systemd journal binaries are excluded -- they are managed by journalctl vacuum above,
#    truncating them corrupts the journal store.
for f in /var/log/* /var/log/*/*; do
    case "$f" in
        /var/log/journal/*) continue ;;
        /var/log/journal) continue ;;
    esac
    [ -f "$f" ] || continue
    sz=$(wc -c < "$f" 2>/dev/null || echo 0)
    if [ "$sz" -gt 10485760 ] 2>/dev/null; then
        if command -v truncate >/dev/null 2>&1; then
            truncate -s 1M "$f" 2>/dev/null || true
        else
            tail -n 2000 "$f" > "${f}.tmp" 2>/dev/null && mv "${f}.tmp" "$f" 2>/dev/null || true
        fi
    fi
done

# 5b. Docker: truncate oversized container json logs (grow unbounded without a log driver)
#     and drop dangling images. Never touches running containers or tagged images.
for f in /var/lib/docker/containers/*/*-json.log; do
    [ -f "$f" ] || continue
    sz=$(wc -c < "$f" 2>/dev/null || echo 0)
    if [ "$sz" -gt 10485760 ] 2>/dev/null; then
        if command -v truncate >/dev/null 2>&1; then
            truncate -s 1M "$f" 2>/dev/null || true
        else
            : > "$f" 2>/dev/null || true
        fi
    fi
done
if command -v docker >/dev/null 2>&1; then
    docker image prune -f >/dev/null 2>&1 || true
fi

# 6. Clean temporary files older than 2 days in /tmp and /var/tmp
find /tmp -type f -mtime +2 -delete 2>/dev/null || true
find /var/tmp -type f -mtime +2 -delete 2>/dev/null || true

# 7. Clean crash and core dumps
rm -rf /var/crash/* 2>/dev/null || true
rm -rf /var/lib/systemd/coredump/* 2>/dev/null || true

# 8. Clean build caches in /root
rm -rf /root/.cache/pip 2>/dev/null || true
rm -rf /root/.cache/yarn 2>/dev/null || true
rm -rf /root/.cache/npm 2>/dev/null || true

# Flush filesystem buffers
sync 2>/dev/null || true

# 9. Measure disk usage after cleanup
if df -B1 / >/dev/null 2>&1; then
    AFTER_USED=$(df -B1 / 2>/dev/null | awk 'NR==2 {print $3}')
    AFTER_TOTAL=$(df -B1 / 2>/dev/null | awk 'NR==2 {print $2}')
else
    AFTER_USED=$(df -k / 2>/dev/null | awk 'NR==2 {print $3 * 1024}')
    AFTER_TOTAL=$(df -k / 2>/dev/null | awk 'NR==2 {print $2 * 1024}')
fi
[ -z "$AFTER_USED" ] && AFTER_USED=0
[ -z "$AFTER_TOTAL" ] && AFTER_TOTAL=0

echo "__CLEAN_RESULT__:$BEFORE_USED:$BEFORE_TOTAL:$AFTER_USED:$AFTER_TOTAL"
`

// FormatBytes converts raw bytes into a human-readable string (e.g. "124.5 MB", "1.2 GB")
func FormatBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

// ParseCleanupResult extracts the standardized __CLEAN_RESULT__ delimiter line
func ParseCleanupResult(output string) (*CleanResult, error) {
	lines := strings.Split(output, "\n")
	var resultLine string
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if strings.HasPrefix(trimmed, "__CLEAN_RESULT__:") {
			resultLine = trimmed
			break
		}
	}

	if resultLine == "" {
		return nil, fmt.Errorf("未能解析到清理结果标记: %s", output)
	}

	parts := strings.Split(strings.TrimPrefix(resultLine, "__CLEAN_RESULT__:"), ":")
	if len(parts) < 4 {
		return nil, fmt.Errorf("清理结果格式异常: %s", resultLine)
	}

	bUsed, _ := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 64)
	bTotal, _ := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 64)
	aUsed, _ := strconv.ParseUint(strings.TrimSpace(parts[2]), 10, 64)
	aTotal, _ := strconv.ParseUint(strings.TrimSpace(parts[3]), 10, 64)

	var freed uint64
	if bUsed > aUsed {
		freed = bUsed - aUsed
	}

	var pct float64
	if aTotal > 0 {
		pct = float64(aUsed) / float64(aTotal) * 100.0
	}

	return &CleanResult{
		BeforeUsedBytes:  bUsed,
		BeforeTotalBytes: bTotal,
		AfterUsedBytes:   aUsed,
		AfterTotalBytes:  aTotal,
		FreedBytes:       freed,
		FreedHuman:       FormatBytes(freed),
		DiskPercent:      pct,
		RawLog:           output,
	}, nil
}

// ExecCleanup runs the cleanup script through a provided runner function (SSH or agentRunner)
func ExecCleanup(ctx context.Context, runner func(string) (string, error)) (*CleanResult, error) {
	out, err := runner(DiskCleanupScript)
	if err != nil {
		return nil, fmt.Errorf("执行磁盘清理脚本失败: %w", err)
	}
	return ParseCleanupResult(out)
}

// LocalCleanup executes the cleanup script locally (used by qy-agent daemon on the VPS)
func LocalCleanup(ctx context.Context) (*CleanResult, error) {
	if runtime.GOOS == "windows" {
		return nil, fmt.Errorf("Windows 探针暂不支持自动磁盘清理")
	}
	cmd := exec.CommandContext(ctx, "sh", "-c", DiskCleanupScript)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("本地执行磁盘清理失败: %w", err)
	}
	return ParseCleanupResult(string(out))
}
