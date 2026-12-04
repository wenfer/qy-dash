package server

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"qy-dash/internal/cleaner"
	"qy-dash/internal/model"
	"qy-dash/internal/ssh"
)

// handleServerCleanDisk handles POST /api/v1/servers/:id/clean-disk
func (s *Server) handleServerCleanDisk(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "目标服务器不存在")
		return
	}

	s.extendWriteDeadline(w, 2*time.Minute)
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()

	res, err := s.PerformDiskClean(ctx, serverID)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "执行磁盘清理失败: "+err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"success":            true,
		"server_id":          serverID,
		"before_used_bytes":  res.BeforeUsedBytes,
		"before_total_bytes": res.BeforeTotalBytes,
		"after_used_bytes":   res.AfterUsedBytes,
		"after_total_bytes":  res.AfterTotalBytes,
		"freed_bytes":        res.FreedBytes,
		"freed_human":        res.FreedHuman,
		"disk_percent":       res.DiskPercent,
		"message":            fmt.Sprintf("磁盘清理完成，成功释放 %s 空间", res.FreedHuman),
	})
}

// PerformDiskClean executes disk cleanup on the target server via agentRunner or SSH
func (s *Server) PerformDiskClean(ctx context.Context, serverID string) (*cleaner.CleanResult, error) {
	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		return nil, fmt.Errorf("服务器不存在")
	}

	agentRunner, rawCred, err := s.getRunnerAndCred(ctx, srv)
	if err != nil {
		return nil, fmt.Errorf("无法建立与主机的执行通道: %w", err)
	}

	var runner func(cmd string) (string, error)
	if agentRunner != nil {
		runner = agentRunner
	} else if rawCred != "" {
		client, dialErr := ssh.DialContext(ctx, srv, rawCred, 10*time.Second)
		if dialErr != nil {
			return nil, fmt.Errorf("SSH 连接失败: %w", dialErr)
		}
		defer client.Close()
		runner = func(cmd string) (string, error) {
			out, _, err := client.RunContext(ctx, cmd)
			return out, err
		}
	} else {
		return nil, fmt.Errorf("目标主机未在线且未配置 SSH 登录凭证")
	}

	res, err := cleaner.ExecCleanup(ctx, runner)
	if err != nil {
		return nil, err
	}

	// Update cached stats in probe manager if available
	if stats := s.probeManager.GetStats(serverID); stats != nil && res.AfterTotalBytes > 0 {
		stats.DiskUsed = res.AfterUsedBytes
		stats.DiskTotal = res.AfterTotalBytes
		stats.DiskPercent = res.DiskPercent
	}

	s.lastAutoDiskClean.Store(serverID, time.Now())
	return res, nil
}

// checkAutoCleanDisk evaluates if a server's disk usage warrants automated disk cleanup.
// 当 automationEngine 启用时，由内置自愈规则 builtin_disk_clean 统一接管，确保遵守冷却/熔断与审计日志；
// 仅在 automationEngine 未初始化时保留兜底清理逻辑。
func (s *Server) checkAutoCleanDisk(srv *model.Server, stats *model.ProbeStats) {
	if s.automationEngine != nil {
		return
	}
	if srv == nil || stats == nil || stats.DiskTotal == 0 || stats.DiskPercent <= 0 {
		return
	}
	if s.agentHub != nil && s.agentHub.IsAgentOnline(srv.ID) {
		return
	}

	now := time.Now()
	val, ok := s.lastAutoDiskClean.Load(srv.ID)
	if ok && now.Sub(val.(time.Time)) < 12*time.Hour {
		return
	}

	// Trigger automated cleanup if:
	// - Server is NAT type (NetworkTypeIPv4NAT) and disk usage >= 75%
	// - Total disk is small (<= 10GB) and disk usage >= 75%
	// - Or any server disk usage >= 85%
	isNAT := srv.NetworkType == model.NetworkTypeIPv4NAT
	isSmallDisk := stats.DiskTotal <= 10*1024*1024*1024
	shouldClean := false
	if (isNAT || isSmallDisk) && stats.DiskPercent >= 75.0 {
		shouldClean = true
	} else if stats.DiskPercent >= 85.0 {
		shouldClean = true
	}

	if shouldClean {
		s.lastAutoDiskClean.Store(srv.ID, now)
		go func(serverID, serverName string, pct float64) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			log.Printf("🧹 [AutoClean] 节点 %s 磁盘使用率达到 %.1f%%，服务端自动下发磁盘瘦身...", serverName, pct)
			res, err := s.PerformDiskClean(ctx, serverID)
			if err != nil {
				log.Printf("⚠ [AutoClean] 节点 %s 自动磁盘清理失败: %v", serverName, err)
				return
			}
			if res != nil {
				log.Printf("✔ [AutoClean] 节点 %s 自动磁盘清理完成: 释放 %s 空间，当前磁盘占用 %.1f%%",
					serverName, res.FreedHuman, res.DiskPercent)
			}
		}(srv.ID, srv.Name, stats.DiskPercent)
	}
}
