package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/cloudflare"
	"qy-dash/internal/model"
	"qy-dash/internal/proxycore"
	"qy-dash/internal/singbox"
	"qy-dash/internal/ssh"
	"qy-dash/internal/xray"
)

// GET /api/v1/overview
func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	ov, err := s.probeManager.GetGlobalOverview()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, ov)
}

// GET & POST /api/v1/servers
func (s *Server) handleServers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		sws, err := s.probeManager.GetAllServersWithStats()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if sws == nil {
			sws = []*model.ServerWithStats{}
		}
		s.writeJSON(w, http.StatusOK, sws)

	case http.MethodPost:
		s.writeError(w, http.StatusBadRequest, "已移除 SSH 账号密码连接方式，请在目标 VPS 执行命令行一键安装 Agent 自动注册节点")
		return

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// POST /api/v1/servers/reorder
func (s *Server) handleServersReorder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req struct {
		ServerIDs []string `json:"server_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if len(req.ServerIDs) == 0 {
		s.writeError(w, http.StatusBadRequest, "server_ids cannot be empty")
		return
	}

	if err := s.serverRepo.UpdateSortOrders(req.ServerIDs); err != nil {
		s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to update sort orders: %v", err))
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// /api/v1/servers/:id and /api/v1/servers/:id/deploy
func (s *Server) handleServerByID(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/servers/")
	parts := strings.Split(path, "/")
	serverID := parts[0]
	if serverID == "" {
		s.writeError(w, http.StatusBadRequest, "Missing server ID")
		return
	}
	if serverID == "reorder" {
		s.handleServersReorder(w, r)
		return
	}

	// Route: POST /api/v1/servers/:id/deploy
	if len(parts) >= 2 && parts[1] == "deploy" {
		s.handleDeploy(w, r, serverID)
		return
	}

	// Route: /api/v1/servers/:id/terminal-share
	if len(parts) >= 2 && parts[1] == "terminal-share" {
		s.handleServerTerminalShare(w, r, serverID, parts[2:])
		return
	}

	// Route: POST /api/v1/servers/:id/reality-sni
	if len(parts) >= 2 && parts[1] == "reality-sni" {
		s.handleRealitySNIRecommendation(w, r, serverID)
		return
	}

	// Route: POST /api/v1/servers/:id/upgrade-agent
	if len(parts) >= 2 && parts[1] == "upgrade-agent" {
		s.handleUpgradeAgent(w, r, serverID)
		return
	}

	// Route: GET & POST /api/v1/servers/:id/quality-test
	if len(parts) >= 2 && parts[1] == "quality-test" {
		s.handleQualityTest(w, r, serverID)
		return
	}

	// Route: GET & POST /api/v1/servers/:id/route-test
	if len(parts) >= 2 && parts[1] == "route-test" {
		s.handleRouteTest(w, r, serverID)
		return
	}

	// Route: GET / POST / DELETE /api/v1/servers/:id/nq-test
	if len(parts) >= 2 && parts[1] == "nq-test" {
		s.handleServerNQTest(w, r, serverID)
		return
	}

	// Route: POST /api/v1/servers/:id/connectivity-check
	if len(parts) >= 2 && parts[1] == "connectivity-check" {
		s.handleServerConnectivityCheck(w, r, serverID)
		return
	}

	// Route: POST /api/v1/servers/:id/block-check or /api/v1/servers/:id/gfw-check
	if len(parts) >= 2 && (parts[1] == "block-check" || parts[1] == "gfw-check") {
		s.handleServerGFWCheck(w, r, serverID)
		return
	}

	// Route: POST /api/v1/servers/:id/block-status or /api/v1/servers/:id/gfw-status
	if len(parts) >= 2 && (parts[1] == "block-status" || parts[1] == "gfw-status") {
		s.handleServerGFWStatus(w, r, serverID)
		return
	}

	// Route: GET /api/v1/servers/:id/logs
	if len(parts) >= 2 && parts[1] == "logs" {
		s.handleServerLogs(w, r, serverID)
		return
	}

	// Route: POST /api/v1/servers/:id/clean-disk
	if len(parts) >= 2 && parts[1] == "clean-disk" {
		s.handleServerCleanDisk(w, r, serverID)
		return
	}

	// Route: POST /api/v1/servers/:id/power
	if len(parts) >= 2 && parts[1] == "power" {
		s.handleServerPower(w, r, serverID)
		return
	}

	// Route: GET & POST /api/v1/servers/:id/location-shield
	if len(parts) >= 2 && parts[1] == "location-shield" {
		s.handleLocationShield(w, r, serverID)
		return
	}

	// Route: POST /api/v1/servers/:id/songzhong-inject
	if len(parts) >= 2 && parts[1] == "songzhong-inject" {
		s.handleSongzhongInject(w, r, serverID)
		return
	}

	// Route: GET & POST /api/v1/servers/:id/ip-stack
	if len(parts) >= 2 && parts[1] == "ip-stack" {
		s.handleIPStack(w, r, serverID)
		return
	}

	// Route: GET & PUT /api/v1/servers/:id/warp
	if len(parts) >= 2 && parts[1] == "warp" {
		s.handleServerWARP(w, r, serverID)
		return
	}

	// Route: POST /api/v1/servers/:id/scripts/run
	if len(parts) >= 3 && parts[1] == "scripts" && parts[2] == "run" {
		s.handleServerRunScript(w, r, serverID)
		return
	}

	// Route: GET /api/v1/servers/:id/metrics
	if len(parts) >= 2 && parts[1] == "metrics" {
		s.handleServerMetricsHistory(w, r, serverID)
		return
	}

	// Route: GET /api/v1/servers/:id/ping-records
	if len(parts) >= 2 && parts[1] == "ping-records" {
		s.handleServerPingRecords(w, r, serverID)
		return
	}

	// Route: /api/v1/servers/:id/xray/*
	if len(parts) >= 2 && parts[1] == "xray" {
		if len(parts) >= 3 {
			switch parts[2] {
			case "deploy":
				s.handleDeploy(w, r, serverID)
				return
			case "modify", "update":
				s.handleXrayModifyNode(w, r, serverID)
				return
			case "action":
				s.handleXrayAction(w, r, serverID)
				return
			case "probe":
				s.handleXrayProbe(w, r, serverID)
				return
			case "config":
				if r.Method == http.MethodGet {
					s.handleXrayInspect(w, r, serverID)
					return
				} else if r.Method == http.MethodPut || r.Method == http.MethodPost {
					s.handleXrayUpdateConfig(w, r, serverID)
					return
				}
				s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
				return
			case "inspect":
				s.handleXrayInspect(w, r, serverID)
				return
			}
			s.writeError(w, http.StatusNotFound, "Not found")
			return
		} else {
			if r.Method == http.MethodDelete {
				s.handleXrayUninstall(w, r, serverID)
				return
			}
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
	}

	if len(parts) > 1 && parts[1] != "" {
		s.writeError(w, http.StatusNotFound, "Not found")
		return
	}

	switch r.Method {
	case http.MethodGet:
		srv, err := s.serverRepo.GetByID(serverID)
		if err != nil || srv == nil {
			s.writeError(w, http.StatusNotFound, "Server not found")
			return
		}
		stats := s.probeManager.GetStats(serverID)
		nodes, _ := s.nodeRepo.ListByServerID(serverID)
		var node *model.XrayNode
		if len(nodes) > 0 {
			node = nodes[0]
		}
		s.writeJSON(w, http.StatusOK, model.ServerWithStats{Server: *srv, Stats: stats, Node: node, Nodes: nodes})

	case http.MethodPut, http.MethodPost:
		var req struct {
			Name            string            `json:"name"`
			NetworkType     model.NetworkType `json:"network_type"`
			NATPortRange    string            `json:"nat_port_range"`
			IPv4            *string           `json:"ipv4"`
			DetectedIPv4    *string           `json:"detected_ipv4"`
			IPv6            *string           `json:"ipv6"`
			DetectedIPv6    *string           `json:"detected_ipv6"`
			Provider        string            `json:"provider"`
			ProviderURL     string            `json:"provider_url"`
			BillingPrice    float64           `json:"billing_price"`
			BillingCurrency string            `json:"billing_currency"`
			BillingCycle      string            `json:"billing_cycle"`
			BillingStartAt    *time.Time        `json:"billing_start_at"`
			ExpiresAt         *time.Time        `json:"expires_at"`
			AutoCalcExpires   bool              `json:"auto_calc_expires"`
			TrafficLimitBytes *int64            `json:"traffic_limit_bytes"`
			TrafficResetDay   *int              `json:"traffic_reset_day"`
			TrafficCalcMode      *string           `json:"traffic_calc_mode"`
			PublicVisible        *bool             `json:"public_visible"`
			StealthReport        *bool             `json:"stealth_report"`
			StealthIntervalSec   *int              `json:"stealth_interval_sec"`
			StealthConnThreshold *int              `json:"stealth_conn_threshold"`
			StealthNoTunnel      *bool             `json:"stealth_no_tunnel"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
			return
		}

		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			s.writeError(w, http.StatusBadRequest, "服务器别名不能为空")
			return
		}

		srv, err := s.serverRepo.GetByID(serverID)
		if err != nil || srv == nil {
			s.writeError(w, http.StatusNotFound, "服务器不存在")
			return
		}

		prevV4 := srv.ResolvedIPv4()
		prevV6 := srv.ResolvedIPv6()

		var manualIPv4 *string
		if req.IPv4 != nil {
			manualIPv4 = req.IPv4
		} else if req.DetectedIPv4 != nil {
			manualIPv4 = req.DetectedIPv4
		}

		if manualIPv4 != nil {
			rawV4 := strings.TrimSpace(*manualIPv4)
			if rawV4 != "" {
				ip := net.ParseIP(rawV4)
				if ip == nil || ip.To4() == nil {
					s.writeError(w, http.StatusBadRequest, "无效的 IPv4 地址: "+rawV4)
					return
				}
				srv.DetectedIPv4 = ip.To4().String()
			} else {
				srv.DetectedIPv4 = ""
			}
		}

		var manualIPv6 *string
		if req.IPv6 != nil {
			manualIPv6 = req.IPv6
		} else if req.DetectedIPv6 != nil {
			manualIPv6 = req.DetectedIPv6
		}

		if manualIPv6 != nil {
			rawV6 := strings.TrimSpace(*manualIPv6)
			if rawV6 != "" {
				ip := net.ParseIP(rawV6)
				if ip == nil || ip.To4() != nil {
					s.writeError(w, http.StatusBadRequest, "无效的 IPv6 地址: "+rawV6)
					return
				}
				srv.DetectedIPv6 = ip.String()
			} else {
				srv.DetectedIPv6 = ""
			}
		}

		srv.Name = req.Name
		if req.NetworkType != "" {
			srv.NetworkType = req.NetworkType
			// 用户明确指定单栈网络类型时，清理不可用单栈并同步主机地址
			if srv.NetworkType == model.NetworkTypeIPv6Only {
				srv.DetectedIPv4 = ""
				if srv.DetectedIPv6 != "" {
					srv.Host = srv.DetectedIPv6
				}
			} else if srv.NetworkType == model.NetworkTypeIPv4Only || srv.NetworkType == model.NetworkTypeIPv4NAT {
				if manualIPv6 != nil && strings.TrimSpace(*manualIPv6) == "" {
					srv.DetectedIPv6 = ""
				} else if srv.NetworkType == model.NetworkTypeIPv4Only && manualIPv6 == nil {
					srv.DetectedIPv6 = ""
				}
				if srv.DetectedIPv4 != "" {
					srv.Host = srv.DetectedIPv4
				}
			} else if srv.NetworkType == model.NetworkTypeDualStack {
				if srv.DetectedIPv4 != "" && (srv.Host == "" || net.ParseIP(srv.Host) == nil || net.ParseIP(srv.Host).To4() == nil) {
					srv.Host = srv.DetectedIPv4
				} else if srv.Host == "" && srv.DetectedIPv6 != "" {
					srv.Host = srv.DetectedIPv6
				}
			}
		} else {
			// 未修改网络类型，但更新了 IPv4 且当前为 IPv4/NAT 机器时，同步 Host
			if srv.DetectedIPv4 != "" && (srv.NetworkType == model.NetworkTypeIPv4NAT || srv.NetworkType == model.NetworkTypeIPv4Only || srv.Host == "") {
				srv.Host = srv.DetectedIPv4
			}
			if srv.DetectedIPv6 != "" && (srv.NetworkType == model.NetworkTypeIPv6Only || srv.Host == "") {
				srv.Host = srv.DetectedIPv6
			}
		}
		srv.NATPortRange = strings.TrimSpace(req.NATPortRange)

		if srv.NetworkType == model.NetworkTypeIPv4NAT && srv.NATPortRange != "" {
			if _, err := model.ParseNATPortRange(srv.NATPortRange); err != nil {
				s.writeError(w, http.StatusBadRequest, "NAT 端口范围格式无效: "+err.Error())
				return
			}
		}

		// 商家与账单字段
		srv.Provider = strings.TrimSpace(req.Provider)
		srv.ProviderURL = strings.TrimSpace(req.ProviderURL)
		srv.BillingPrice = req.BillingPrice
		if strings.TrimSpace(req.BillingCurrency) != "" {
			srv.BillingCurrency = strings.ToUpper(strings.TrimSpace(req.BillingCurrency))
		}
		srv.BillingCycle = strings.TrimSpace(req.BillingCycle)
		if req.BillingStartAt != nil {
			srv.BillingStartAt = req.BillingStartAt
		}

		if req.AutoCalcExpires || (req.ExpiresAt == nil && req.BillingStartAt != nil && req.BillingCycle != "") {
			if calculated := model.CalculateNextDueDate(*req.BillingStartAt, req.BillingCycle, time.Now()); calculated != nil {
				srv.ExpiresAt = calculated
			} else {
				srv.ExpiresAt = req.ExpiresAt
			}
		} else {
			srv.ExpiresAt = req.ExpiresAt
		}

		if req.TrafficLimitBytes != nil {
			if *req.TrafficLimitBytes < 0 {
				srv.TrafficLimitBytes = 0
			} else {
				srv.TrafficLimitBytes = *req.TrafficLimitBytes
			}
		}
		if req.TrafficResetDay != nil {
			day := *req.TrafficResetDay
			if day < 0 {
				day = 0
			} else if day > 31 {
				day = 31
			}
			srv.TrafficResetDay = day
		}
		if req.TrafficCalcMode != nil {
			srv.TrafficCalcMode = model.NormalizeTrafficCalcMode(*req.TrafficCalcMode)
		}
		if req.PublicVisible != nil {
			srv.PublicVisible = *req.PublicVisible
		}
		if req.StealthReport != nil {
			srv.StealthReport = *req.StealthReport
		}
		if req.StealthIntervalSec != nil {
			srv.StealthIntervalSec = model.NormalizeStealthIntervalSec(*req.StealthIntervalSec)
		} else if srv.StealthReport {
			srv.StealthIntervalSec = model.NormalizeStealthIntervalSec(srv.StealthIntervalSec)
		}
		if req.StealthConnThreshold != nil {
			srv.StealthConnThreshold = model.NormalizeStealthConnThreshold(*req.StealthConnThreshold)
		} else if srv.StealthReport {
			srv.StealthConnThreshold = model.NormalizeStealthConnThreshold(srv.StealthConnThreshold)
		}
		if req.StealthNoTunnel != nil {
			srv.StealthNoTunnel = *req.StealthNoTunnel
		}
		if !srv.StealthReport {
			srv.StealthNoTunnel = false
		}

		if err := s.serverRepo.Update(srv); err != nil {
			s.writeError(w, http.StatusInternalServerError, "更新服务器记录失败: "+err.Error())
			return
		}

		// Hot-push stealth/report policy over the active tunnel with zero agent restart.
		s.pushAgentRuntimeConfig(srv.ID, srv)

		// 及时向所有 WebSocket 监控监听端广播已更新的主机对象，保证各端界面同步
		if s.probeManager != nil {
			s.probeManager.InvalidateTrafficCache(srv.ID)
			s.probeManager.BroadcastServer(srv)
		}

		// 若 IP 发生变化且启用了 DDNS，触发通知
		if s.ddnsManager != nil && (srv.ResolvedIPv4() != prevV4 || srv.ResolvedIPv6() != prevV6) {
			s.ddnsManager.NotifyServerIP(srv.ID)
		}

		s.writeJSON(w, http.StatusOK, srv)

	case http.MethodDelete:
		unlock, ok := s.acquireProxyOperation(w, serverID)
		if !ok {
			return
		}
		defer unlock()
		result := s.purgeServer(r, serverID)
		if result.Fatal != "" {
			s.writeError(w, http.StatusInternalServerError, result.Fatal)
			return
		}
		s.writeJSON(w, http.StatusOK, result)

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// PurgeStep records the outcome of a single teardown stage so the caller can
// report precisely what was cleaned and what may still linger on the host.
type PurgeStep struct {
	Stage  string `json:"stage"`
	Status string `json:"status"` // "done" | "skipped" | "failed"
	Detail string `json:"detail,omitempty"`
}

// PurgeResult is the full teardown report returned to the client.
type PurgeResult struct {
	Message  string      `json:"message"`
	Steps    []PurgeStep `json:"steps"`
	Warnings []string    `json:"warnings,omitempty"`
	Fatal    string      `json:"-"`
}

// purgeServer performs a full dual-sided teardown for a host: remote Xray
// service, remote qy-agent probe, Cloudflare DNS records, then local records.
//
// Ordering matters. Xray must go first because removing the agent tears down
// the very channel used to reach the host. A failing stage never aborts the
// remaining ones — a host that cannot be reached must still lose its DNS
// records and database entries, otherwise it lingers as a dead entry forever.
func (s *Server) purgeServer(r *http.Request, serverID string) *PurgeResult {
	result := &PurgeResult{}

	// Honour the legacy opt-out, but default to a full cleanup.
	cleanDNS := true
	if raw := r.URL.Query().Get("clean_dns"); raw != "" {
		cleanDNS = raw == "true"
	}
	uninstallAgent := r.URL.Query().Get("uninstall_agent") != "false"

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		result.Fatal = "服务器不存在"
		return result
	}
	node, _ := s.nodeRepo.GetByServerID(serverID)

	// --- Remote teardown -----------------------------------------------------
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()

	reachable := false
	runner, rawCred, credErr := s.getRunnerAndCred(ctx, srv)
	if credErr == nil && (runner != nil || rawCred != "") {
		reachable = true
	}

	if node != nil {
		if reachable {
			nodes, _ := s.nodeRepo.ListByServerID(serverID)
			uninstallErr := proxycore.Clean(singBoxScriptRunner(ctx, srv, rawCred, runner), nodes)
			if uninstallErr != nil {
				result.Steps = append(result.Steps, PurgeStep{"xray", "failed", uninstallErr.Error()})
				result.Warnings = append(result.Warnings, "代理核心远端卸载失败: "+uninstallErr.Error())
			} else {
				result.Steps = append(result.Steps, PurgeStep{"xray", "done", "服务、配置与二进制已清理"})
			}
		} else {
			result.Steps = append(result.Steps, PurgeStep{"xray", "skipped", "主机失联，无法远程卸载"})
			result.Warnings = append(result.Warnings,
				"主机当前失联，代理核心服务与配置可能仍残留在远端，恢复连接后需手动清理")
		}
	} else {
		result.Steps = append(result.Steps, PurgeStep{"xray", "skipped", "该主机未部署代理核心"})
	}

	if uninstallAgent {
		if rawCred != "" {
			if err := s.deployer.UninstallAgent(ctx, srv, rawCred, nil); err != nil {
				// 若 SSH 卸载失败但 Agent 仍然在线，平滑降级走 Agent 隧道自卸载
				if runner != nil {
					if runErr := s.deployer.UninstallAgent(ctx, srv, "", runner); runErr != nil {
						errStr := runErr.Error()
						if strings.Contains(errStr, "连接已断开") || strings.Contains(errStr, "离线") || strings.Contains(errStr, "closed") || strings.Contains(errStr, "EOF") {
							result.Steps = append(result.Steps, PurgeStep{"agent", "done", "探针自卸载指令已下发，通信隧道已断开（主机已脱离纳管）"})
						} else {
							result.Steps = append(result.Steps, PurgeStep{"agent", "failed", runErr.Error()})
							result.Warnings = append(result.Warnings, "Agent 卸载失败 (SSH 与 Agent 通道均失败): "+runErr.Error())
						}
					} else {
						result.Steps = append(result.Steps, PurgeStep{"agent", "done", "探针自卸载指令已下发（主机将脱离纳管）"})
					}
				} else {
					result.Steps = append(result.Steps, PurgeStep{"agent", "failed", err.Error()})
					result.Warnings = append(result.Warnings, "Agent 远端卸载失败: "+err.Error())
				}
			} else {
				result.Steps = append(result.Steps, PurgeStep{"agent", "done", "探针服务、二进制与配置目录已清理"})
			}
		} else if runner != nil {
			// 通过 Agent 自身通道下发脱机自卸载
			if err := s.deployer.UninstallAgent(ctx, srv, "", runner); err != nil {
				errStr := err.Error()
				// 若在下发过程中连接立即断开，属于探针自毁生效导致的通信中断，正常视为卸载下发成功
				if strings.Contains(errStr, "连接已断开") || strings.Contains(errStr, "离线") || strings.Contains(errStr, "closed") || strings.Contains(errStr, "EOF") {
					result.Steps = append(result.Steps, PurgeStep{"agent", "done", "探针自卸载指令已下发，通信隧道已断开（主机已脱离纳管）"})
				} else {
					result.Steps = append(result.Steps, PurgeStep{"agent", "failed", err.Error()})
					result.Warnings = append(result.Warnings, "Agent 卸载指令下发失败: "+err.Error())
				}
			} else {
				result.Steps = append(result.Steps, PurgeStep{"agent", "done", "探针自卸载指令已下发（主机将脱离纳管）"})
			}
		} else {
			result.Steps = append(result.Steps, PurgeStep{"agent", "skipped", "主机失联且无 SSH 凭据，无法卸载探针"})
			result.Warnings = append(result.Warnings,
				"主机失联且未配置 SSH 凭据，qy-agent 探针仍可能运行，需登录主机手动卸载")
		}
	} else {
		result.Steps = append(result.Steps, PurgeStep{"agent", "skipped", "调用方选择保留探针"})
	}

	// --- Cloudflare DNS ------------------------------------------------------
	switch {
	case !cleanDNS:
		result.Steps = append(result.Steps, PurgeStep{"dns", "skipped", "调用方选择保留解析记录"})
	case !node.IsCloudflareManaged():
		result.Steps = append(result.Steps, PurgeStep{"dns", "skipped", "未由面板管理 DNS，保留用户解析记录"})
	default:
		detail, err := s.deleteNodeDNSRecords(node)
		if err != nil {
			result.Steps = append(result.Steps, PurgeStep{"dns", "failed", err.Error()})
			result.Warnings = append(result.Warnings,
				"Cloudflare 解析记录清理失败，请手动核对: "+node.Domain)
		} else {
			result.Steps = append(result.Steps, PurgeStep{"dns", "done", "已删除 " + detail})
		}
	}

	// --- Local records & in-memory state -------------------------------------
	// Delete the node explicitly rather than leaning on ON DELETE CASCADE: the
	// cascade depends on a per-connection SQLite pragma, so an explicit delete
	// guarantees no orphaned node (and its share link) survives.
	if err := s.nodeRepo.DeleteByServerID(serverID); err != nil {
		result.Fatal = "删除本地节点记录失败: " + err.Error()
		return result
	}
	if err := s.serverRepo.Delete(serverID); err != nil {
		result.Fatal = "删除本地主机记录失败: " + err.Error()
		return result
	}
	result.Steps = append(result.Steps, PurgeStep{"database", "done", "主机与节点记录已删除"})

	// Release runtime state so a deleted host leaves no residue behind.
	s.probeManager.ForgetServer(serverID)
	s.qualityCache.Delete(serverID)
	s.lastUpgradeAttempt.Delete(serverID)
	s.agentHub.CloseAllAgentSessions(serverID, "主机已被系统移除")

	result.Message = "主机已删除，远端服务与关联解析已清理"
	if len(result.Warnings) > 0 {
		result.Message = "主机已从控制台移除，但存在未完全清理的残留，请查看警告"
	}
	return result
}

// deleteNodeDNSRecords only removes records for Cloudflare-managed nodes.
func (s *Server) deleteNodeDNSRecords(node *model.XrayNode) (string, error) {
	if !node.IsCloudflareManaged() {
		return "用户自行管理的解析记录，未作修改", nil
	}
	cf, err := s.settingsRepo.GetCloudflare(s.crypto)
	if err != nil {
		return "", fmt.Errorf("读取 Cloudflare 配置失败: %w", err)
	}
	if cf == nil || cf.APIToken == "" || cf.ZoneID == "" {
		return "", fmt.Errorf("系统未配置有效的 Cloudflare API Token 或 Zone ID")
	}

	cfClient, err := cloudflare.NewClient(cf.APIToken)
	if err != nil {
		return "", fmt.Errorf("初始化 Cloudflare API 客户端失败: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	deleted := 0
	var lastErr error

	remove := func(recordID string) {
		if recordID == "" {
			return
		}
		if err := cfClient.DeleteRecord(ctx, cf.ZoneID, recordID); err != nil {
			lastErr = err
			return
		}
		deleted++
	}
	remove(node.CFRecordIDV4)
	remove(node.CFRecordIDV6)

	// Stored IDs may be empty or stale (e.g. records created outside the panel),
	// so sweep by name to guarantee no orphaned DNS entry survives.
	if records, err := cfClient.ListDNSRecords(ctx, cf.ZoneID, node.Domain); err == nil {
		for _, rec := range records {
			if rec.Type != "A" && rec.Type != "AAAA" {
				continue
			}
			if rec.ID == node.CFRecordIDV4 || rec.ID == node.CFRecordIDV6 {
				continue // already removed above
			}
			if err := cfClient.DeleteRecord(ctx, cf.ZoneID, rec.ID); err != nil {
				lastErr = err
				continue
			}
			deleted++
		}
	}

	if deleted == 0 && lastErr != nil {
		return "", lastErr
	}
	if deleted == 0 {
		return "未找到关联解析记录（可能已被手动清理）", nil
	}
	return fmt.Sprintf("%s 的 %d 条解析记录", node.Domain, deleted), nil
}

func (s *Server) syncCloudflareDNS(ctx context.Context, srv *model.Server, subdomain string, logFunc func(string)) (string, string, error) {
	if logFunc == nil {
		logFunc = func(string) {}
	}
	logFunc(fmt.Sprintf("[DNS] 准备为子域名 %s 同步 Cloudflare 解析记录...", subdomain))
	cf, err := s.settingsRepo.GetCloudflare(s.crypto)
	if err != nil || cf == nil || strings.TrimSpace(cf.APIToken) == "" {
		return "", "", fmt.Errorf("系统尚未配置有效的 Cloudflare API Token，无法为该节点自动绑定域名。请前往系统右上角完成 Cloudflare 绑定，或取消勾选自动同步")
	}

	cfClient, err := cloudflare.NewClient(cf.APIToken)
	if err != nil {
		return "", "", fmt.Errorf("初始化 Cloudflare API 客户端失败: %w", err)
	}

	targetZoneID := cf.ZoneID
	resolvedZoneID, zoneName, err := cfClient.ResolveZoneID(ctx, subdomain, targetZoneID)
	if err != nil && cf.Domain != "" {
		resolvedZoneID, zoneName, err = cfClient.ResolveZoneID(ctx, cf.Domain, targetZoneID)
	}
	if err != nil {
		return "", "", fmt.Errorf("未能定位子域名 %s 对应的 Cloudflare Zone: %w", subdomain, err)
	}
	targetZoneID = resolvedZoneID
	logFunc(fmt.Sprintf("  [DNS] 成功匹配 Cloudflare Zone: %s (Zone ID: %s)", zoneName, targetZoneID))

	v4 := srv.ResolvedIPv4()
	v6 := srv.ResolvedIPv6()
	if v4 == "" && v6 == "" && srv.Host != "" {
		if ips, err := net.LookupIP(srv.Host); err == nil && len(ips) > 0 {
			for _, ip := range ips {
				if ip.To4() != nil && v4 == "" {
					v4 = ip.String()
				} else if ip.To4() == nil && v6 == "" {
					v6 = ip.String()
				}
			}
		}
	}

	logFunc(fmt.Sprintf("  [DNS] 节点网络类型: %s (IPv4: %s, IPv6: %s)", srv.NetworkType, v4, v6))
	res, err := cfClient.SyncDualStackRecord(ctx, targetZoneID, subdomain, v4, v6, srv.NetworkType)
	if err != nil {
		return "", "", fmt.Errorf("Cloudflare DNS 同步失败: %w", err)
	}
	if res.RecordIDV4 != "" {
		logFunc(fmt.Sprintf("  [DNS] ✔ 成功同步 A 记录 (IPv4: %s, Record ID: %s)", v4, res.RecordIDV4))
	}
	if res.RecordIDV6 != "" {
		logFunc(fmt.Sprintf("  [DNS] ✔ 成功同步 AAAA 记录 (IPv6: %s, Record ID: %s)", v6, res.RecordIDV6))
	}
	return res.RecordIDV4, res.RecordIDV6, nil
}

func (s *Server) handleDeploy(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	unlock, ok := s.acquireProxyOperation(w, serverID)
	if !ok {
		return
	}
	defer unlock()

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "Server not found")
		return
	}

	var req struct {
		Core                  model.ProxyCore         `json:"core"`
		Port                  int                     `json:"port"`
		RealityPort           int                     `json:"reality_port"`
		Hysteria2Port         int                     `json:"hysteria2_port"`
		AnyTLSPort            int                     `json:"anytls_port"`
		Hysteria2PortHopping  string                  `json:"hysteria2_port_hopping"`
		EnableReality         *bool                   `json:"enable_reality"`
		EnableHysteria2       *bool                   `json:"enable_hysteria2"`
		EnableAnyTLS          *bool                   `json:"enable_anytls"`
		EnableBBR             *bool                   `json:"enable_bbr"`
		DestSNI               string                  `json:"dest_sni"`
		Subdomain             *string                 `json:"subdomain"`
		AutoBindCF            bool                    `json:"auto_bind_cf"`
		EnableDDNS            bool                    `json:"enable_ddns"`
		WARP                  *model.ServerWARPConfig `json:"warp"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "Invalid body: "+err.Error())
		return
	}
	if req.Core == "" {
		req.Core = model.ProxyCoreXray
	}
	if req.Core != model.ProxyCoreXray && req.Core != model.ProxyCoreSingBox {
		s.writeError(w, http.StatusBadRequest, "不支持的代理核心: "+string(req.Core))
		return
	}
	if req.Port == 0 {
		req.Port = 443
	}
	if req.RealityPort == 0 {
		req.RealityPort = req.Port
	}
	if req.Hysteria2Port == 0 {
		req.Hysteria2Port = req.RealityPort + 1
		if req.Hysteria2Port > 65535 {
			req.Hysteria2Port = req.RealityPort - 1
		}
	}
	if req.AnyTLSPort == 0 {
		req.AnyTLSPort = req.Hysteria2Port + 1
		if req.AnyTLSPort > 65535 || req.AnyTLSPort == req.RealityPort {
			req.AnyTLSPort = req.Hysteria2Port + 2
		}
		if req.AnyTLSPort > 65535 {
			req.AnyTLSPort = 9443
		}
	}

	existingNodes, err := s.nodeRepo.ListByServerID(serverID)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var existingReality, existingHysteria, existingAnyTLS *model.XrayNode
	for _, existing := range existingNodes {
		switch existing.Protocol {
		case model.ProtocolVLESSReality:
			existingReality = existing
		case model.ProtocolHysteria2:
			existingHysteria = existing
		case model.ProtocolAnyTLS:
			existingAnyTLS = existing
		}
	}
	if req.Core == model.ProxyCoreSingBox && existingReality != nil {
		if strings.TrimSpace(req.DestSNI) == "" {
			req.DestSNI = existingReality.ServerName
		}
	}
	domain, err := resolveDeploymentDomain(req.Subdomain, existingReality, existingHysteria, existingAnyTLS)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.EnableDDNS {
		req.AutoBindCF = true
	}
	if req.AutoBindCF {
		if domain == "" {
			s.writeError(w, http.StatusBadRequest, "Cloudflare 自动配置 DNS 需要填写节点连接域名")
			return
		}
		cf, err := s.settingsRepo.GetCloudflare(s.crypto)
		if err != nil || cf == nil || strings.TrimSpace(cf.APIToken) == "" {
			s.writeError(w, http.StatusBadRequest, "请先配置 Cloudflare，或关闭自动配置 DNS 后使用自定义域名")
			return
		}
	}
	wasXray := existingReality != nil && existingReality.Core != model.ProxyCoreSingBox

	s.extendWriteDeadline(w, 6*time.Minute)
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	agentRunner, rawCred, err := s.getRunnerAndCred(ctx, srv)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var deployLogs []string
	var logMu sync.Mutex
	logFunc := func(msg string) {
		logMu.Lock()
		deployLogs = append(deployLogs, msg)
		logMu.Unlock()
	}

	remoteRunner := singBoxScriptRunner(ctx, srv, rawCred, agentRunner)
	cleaned := false
	beforeInstall := func() error {
		logFunc("[清理] 停止并卸载旧 Xray / sing-box 核心、配置与端口规则（保留既有凭据至新核心确认就绪）...")
		if err := proxycore.Clean(remoteRunner, existingNodes); err != nil {
			return err
		}
		cleaned = true
		_ = s.nodeRepo.SetRunningByServerID(serverID, false)
		logFunc("[清理] 旧核心已卸载，开始安装并启动新核心")
		return nil
	}

	cleanupInstallation := func(nodes []*model.XrayNode) error {
		// Cleanup must still work after a deployment timeout or disconnected browser.
		cleanupCtx, cancelCleanup := context.WithTimeout(context.WithoutCancel(r.Context()), 45*time.Second)
		defer cancelCleanup()
		cleanupAgent, cleanupCred, runnerErr := s.getRunnerAndCred(cleanupCtx, srv)
		if runnerErr != nil {
			return runnerErr
		}
		return proxycore.Clean(singBoxScriptRunner(cleanupCtx, srv, cleanupCred, cleanupAgent), nodes)
	}

	attemptedNodes := []*model.XrayNode{}
	if req.Core == model.ProxyCoreXray || req.EnableReality == nil || *req.EnableReality {
		port := req.RealityPort
		if req.Core == model.ProxyCoreXray {
			port = req.Port
		}
		attemptedNodes = append(attemptedNodes, &model.XrayNode{Protocol: model.ProtocolVLESSReality, ListenPort: port})
	}
	if req.Core == model.ProxyCoreSingBox && (req.EnableHysteria2 == nil || *req.EnableHysteria2) {
		attemptedNodes = append(attemptedNodes, &model.XrayNode{Protocol: model.ProtocolHysteria2, ListenPort: req.Hysteria2Port, PortHopping: req.Hysteria2PortHopping})
	}
	if req.Core == model.ProxyCoreSingBox && req.EnableAnyTLS != nil && *req.EnableAnyTLS {
		attemptedNodes = append(attemptedNodes, &model.XrayNode{Protocol: model.ProtocolAnyTLS, ListenPort: req.AnyTLSPort})
	}

	effectiveWARP := req.WARP
	if effectiveWARP == nil && s.serverRepo != nil {
		effectiveWARP, _ = s.serverRepo.GetWARPConfig(serverID, s.crypto)
	}

	var nodes []*model.XrayNode
	var links []string
	enableBBR := true
	if req.EnableBBR != nil {
		enableBBR = *req.EnableBBR
	}
	if req.Core == model.ProxyCoreSingBox {
		reality, hysteria, anytls := true, true, false
		if req.EnableReality != nil {
			reality = *req.EnableReality
		}
		if req.EnableHysteria2 != nil {
			hysteria = *req.EnableHysteria2
		}
		if req.EnableAnyTLS != nil {
			anytls = *req.EnableAnyTLS
		}
		extraReality, extraHy, extraAnyTLS := s.getActiveSingBoxUsersForServer(srv.ID)
		result, deployErr := s.singboxDeployer.Deploy(ctx, singbox.DeployOptions{
			Server: srv, RealityEnabled: reality, HysteriaEnabled: hysteria, AnyTLSEnabled: anytls, EnableBBR: enableBBR,
			RealityPort: req.RealityPort, HysteriaPort: req.Hysteria2Port, AnyTLSPort: req.AnyTLSPort,
			HysteriaPortHopping: req.Hysteria2PortHopping,
			DestSNI: req.DestSNI, Subdomain: domain,
			CryptoService: s.crypto, Runner: remoteRunner, LogFunc: logFunc, BeforeInstall: beforeInstall,
			ExistingReality: existingReality, ExistingHysteria: existingHysteria, ExistingAnyTLS: existingAnyTLS,
			ExtraRealityUsers: extraReality, ExtraHysteriaUsers: extraHy, ExtraAnyTLSUsers: extraAnyTLS,
			WARP: effectiveWARP,
		})
		err = deployErr
		if result != nil {
			nodes, links = result.Nodes, result.Links
		}
	} else {
		extraClients := s.getActiveSubClientsForServer(srv.ID)
		deployRes, deployErr := s.deployer.Deploy(ctx, xray.DeployOptions{
			Server:        srv,
			RawCredential: rawCred,
			Port:          req.Port,
			Subdomain:     domain,
			DestSNI:       req.DestSNI,
			EnableBBR:     enableBBR,
			CryptoService: s.crypto,
			AgentRunner:   agentRunner,
			BeforeInstall: beforeInstall,
			ExtraClients:  extraClients,
			WARP:          effectiveWARP,
			LogFunc:       logFunc,
		})
		err = deployErr
		if deployRes != nil && deployRes.Node != nil {
			nodes = []*model.XrayNode{deployRes.Node}
			links = []string{deployRes.ShareLink}
		}
	}

	if err != nil {
		if cleaned {
			if cleanupErr := cleanupInstallation(attemptedNodes); cleanupErr != nil {
				logFunc("[清理失败] " + cleanupErr.Error())
			}
			if len(existingNodes) == 0 {
				_ = s.nodeRepo.DeleteByServerID(serverID)
				logFunc("[失败] 安装未完成；半成品核心已清理")
			} else {
				logFunc("[失败] 新核心安装未完成；已保留原有节点凭据与 DNS 记录以便重试恢复")
			}
		} else {
			logFunc("[失败] 预检或下载未通过，原线上代理核心与凭据未受影响")
		}
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{
			"error": "部署失败: " + err.Error(),
			"logs":  deployLogs,
		})
		return
	}

	var cfV4, cfV6 string
	dnsOK := true
	var dnsErr string
	if req.AutoBindCF && domain != "" {
		v4, v6, err := s.syncCloudflareDNS(ctx, srv, domain, logFunc)
		if err != nil {
			dnsOK = false
			dnsErr = err.Error()
			logFunc("[DNS] ✖ 部署已成功，但域名绑定失败: " + err.Error())
		} else {
			cfV4 = v4
			cfV6 = v6
		}
	}

	if len(nodes) > 0 {
		if !req.AutoBindCF {
			// Manual DNS must remain outside DDNS and DNS cleanup, even when
			// an existing Cloudflare-managed node is being reinstalled.
			for _, node := range nodes {
				node.CFRecordIDV4, node.CFRecordIDV6 = "", ""
				node.DDNSEnabled = false
			}
		}
		// DNS belongs to the primary node only; this prevents duplicate DDNS jobs.
		if req.AutoBindCF {
			// DNS belongs to the host, even when the former primary protocol is removed.
			for _, node := range nodes {
				node.CFRecordIDV4, node.CFRecordIDV6 = "", ""
				node.DDNSEnabled = false
			}
			for _, old := range existingNodes {
				if strings.EqualFold(old.Domain, domain) && old.IsCloudflareManaged() {
					nodes[0].CFRecordIDV4, nodes[0].CFRecordIDV6 = old.CFRecordIDV4, old.CFRecordIDV6
					break
				}
			}
			if cfV4 != "" || cfV6 != "" {
				nodes[0].CFRecordIDV4, nodes[0].CFRecordIDV6 = cfV4, cfV6
			}
			nodes[0].DDNSEnabled = req.EnableDDNS
			if req.EnableDDNS {
				logFunc("[DDNS] ✔ 已开启节点 DDNS：公网 IP 变化时将自动更新 Cloudflare 解析")
			}
		}
		if err := s.nodeRepo.ReplaceServerNodes(serverID, nodes); err != nil {
			if cleanupErr := cleanupInstallation(nodes); cleanupErr != nil {
				logFunc(cleanupErr.Error())
			}

			s.writeError(w, http.StatusInternalServerError, "保存节点数据失败，已尝试清理新安装核心，请重新安装: "+err.Error())
			return
		}
	}

	if req.WARP != nil && s.serverRepo != nil {
		_ = s.serverRepo.SaveWARPConfig(serverID, req.WARP, s.crypto)
	}

	var primary *model.XrayNode
	var primaryLink string
	if len(nodes) > 0 {
		primary = nodes[0]
	}
	if len(links) > 0 {
		primaryLink = links[0]
	}
	resp := map[string]any{
		"message":            "代理核心部署成功！",
		"core":               req.Core,
		"node":               primary,
		"nodes":              nodes,
		"share_link":         primaryLink,
		"share_links":        links,
		"logs":               deployLogs,
		"migrated":           wasXray && req.Core == model.ProxyCoreSingBox,
		"identity_preserved": existingReality != nil && req.Core == model.ProxyCoreSingBox,
	}
	if !dnsOK {
		resp["message"] = "代理核心部署成功，但域名绑定失败，请检查 Cloudflare 配置后重试绑定"
		resp["dns_error"] = dnsErr
		resp["deployed"] = true
	}
	s.writeJSON(w, http.StatusOK, resp)
}

// GET /api/v1/servers/:id/logs
func (s *Server) handleServerLogs(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "Server not found")
		return
	}

	serviceType := r.URL.Query().Get("service")
	if serviceType == "" {
		serviceType = "xray"
	}

	lines := 100
	if lStr := r.URL.Query().Get("lines"); lStr != "" {
		if n, err := strconv.Atoi(lStr); err == nil && n > 0 && n <= 1000 {
			lines = n
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	agentRunner, rawCred, err := s.getRunnerAndCred(ctx, srv)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "无法建立与目标主机的执行通道: "+err.Error())
		return
	}

	var cmd string
	switch serviceType {
	case "xray":
		node, _ := s.nodeRepo.GetByServerID(serverID)
		if node != nil && node.Core == model.ProxyCoreSingBox {
			cmd = fmt.Sprintf("(journalctl -u sing-box -n %d --no-pager 2>/dev/null || tail -n %d /var/log/sing-box.log 2>/dev/null) 2>&1", lines, lines)
		} else {
			cmd = fmt.Sprintf("(journalctl -u xray -n %d --no-pager 2>/dev/null || tail -n %d /var/log/xray.log 2>/dev/null || cat /var/log/xray/error.log 2>/dev/null || cat /var/log/xray/access.log 2>/dev/null) 2>&1", lines, lines)
		}
	case "agent":
		cmd = fmt.Sprintf("(journalctl -u qy-agent -n %d --no-pager 2>/dev/null || tail -n %d /var/log/qy-agent.log 2>/dev/null) 2>&1", lines, lines)
	case "system":
		cmd = fmt.Sprintf("(journalctl -n %d --no-pager 2>/dev/null || tail -n %d /var/log/messages 2>/dev/null || dmesg | tail -n %d) 2>&1", lines, lines, lines)
	default:
		s.writeError(w, http.StatusBadRequest, "不支持的日志类型: "+serviceType)
		return
	}

	var logContent string
	if agentRunner != nil {
		logContent, err = agentRunner(cmd)
	} else if rawCred != "" {
		client, dialErr := ssh.DialContext(ctx, srv, rawCred, 8*time.Second)
		if dialErr != nil {
			s.writeError(w, http.StatusBadGateway, "SSH 连接失败: "+dialErr.Error())
			return
		}
		defer client.Close()
		logContent, _, err = client.RunContext(ctx, cmd)
	}

	if err != nil && strings.TrimSpace(logContent) == "" {
		s.writeError(w, http.StatusInternalServerError, "获取日志失败: "+err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"service":   serviceType,
		"server_id": serverID,
		"content":   logContent,
	})
}

// handleServerPower handles POST /api/v1/servers/:id/power
func (s *Server) handleServerPower(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req struct {
		Action string `json:"action"` // "reboot" or "shutdown"
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析参数失败: "+err.Error())
		return
	}

	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "poweroff" {
		action = "shutdown"
	}
	if action != "reboot" && action != "shutdown" {
		s.writeError(w, http.StatusBadRequest, "不支持的电源操作指令，仅支持: reboot, shutdown")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "目标服务器不存在")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	agentRunner, rawCred, err := s.getRunnerAndCred(ctx, srv)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "无法建立与目标主机的执行通道: "+err.Error())
		return
	}

	actionName := "重启"
	var cmd string
	if action == "reboot" {
		actionName = "重启"
		cmd = "sync; sh -c '(sleep 1 && ((command -v systemctl >/dev/null 2>&1 && systemctl reboot) || shutdown -r now || reboot)) >/dev/null 2>&1 &' 2>&1"
	} else {
		actionName = "关机"
		cmd = "sync; sh -c '(sleep 1 && ((command -v systemctl >/dev/null 2>&1 && systemctl poweroff) || shutdown -h now || poweroff)) >/dev/null 2>&1 &' 2>&1"
	}

	var execErr error
	if agentRunner != nil {
		_, execErr = agentRunner(cmd)
	} else if rawCred != "" {
		client, dialErr := ssh.DialContext(ctx, srv, rawCred, 8*time.Second)
		if dialErr != nil {
			s.writeError(w, http.StatusBadGateway, "SSH 连接失败: "+dialErr.Error())
			return
		}
		defer client.Close()
		_, _, execErr = client.RunContext(ctx, cmd)
	}

	if execErr != nil {
		errStr := strings.ToLower(execErr.Error())
		if strings.Contains(errStr, "eof") || strings.Contains(errStr, "connection reset") || strings.Contains(errStr, "closed") {
			log.Printf("[Power] Server %s (%s) connection disconnected during %s (expected): %v", srv.Name, srv.Host, action, execErr)
		} else {
			s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("执行服务器%s失败: %v", actionName, execErr))
			return
		}
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"success":   true,
		"action":    action,
		"server_id": serverID,
		"message":   fmt.Sprintf("服务器%s指令已成功发送，主机正在%s...", actionName, actionName),
	})
}

// POST /api/v1/servers/:id/gfw-check
func (s *Server) handleServerGFWCheck(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}

	nodes, err := s.nodeRepo.ListByServerID(serverID)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "获取节点配置失败: "+err.Error())
		return
	}

	var req struct {
		CustomProbeURL string `json:"custom_probe_url"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	resp := s.gfwChecker.CheckServer(ctx, srv, nodes, req.CustomProbeURL)
	resp.ClientIP = s.getClientIP(r)
	resp.ClientCountry = detectRequestCountryCode(r)

	// 若提供了国内探测接口 (custom_probe_url)，说明服务端已完成双向完整测试，直接更新 DB 并广播
	if strings.TrimSpace(req.CustomProbeURL) != "" {
		v4Status := srv.GFWStatusV4
		v6Status := srv.GFWStatusV6
		if resp.V4Result != nil {
			v4Status = resp.V4Result.Status
		}
		if resp.V6Result != nil {
			v6Status = resp.V6Result.Status
		}

		if err := s.serverRepo.UpdateGFWStatus(serverID, v4Status, v6Status, resp.CheckedAt); err != nil {
			log.Printf("更新服务器 %s GFW 状态失败: %v", serverID, err)
		} else if updated, err := s.serverRepo.GetByID(serverID); err == nil && updated != nil {
			s.probeManager.BroadcastServer(updated)
			if s.automationEngine != nil {
				s.automationEngine.OnGFWStatusChange(updated, srv.GFWStatusV4, srv.GFWStatusV6, v4Status, v6Status)
			}
		}
	}

	s.writeJSON(w, http.StatusOK, resp)
}

// POST /api/v1/servers/:id/gfw-status
func (s *Server) handleServerGFWStatus(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}

	var req struct {
		IPv4Status model.GFWStatus `json:"ipv4_status"`
		IPv6Status model.GFWStatus `json:"ipv6_status"`
		Reason     string          `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
		return
	}

	v4Status := req.IPv4Status
	if v4Status == "" {
		v4Status = srv.GFWStatusV4
	}
	v6Status := req.IPv6Status
	if v6Status == "" {
		v6Status = srv.GFWStatusV6
	}

	now := time.Now().UTC()
	if err := s.serverRepo.UpdateGFWStatus(serverID, v4Status, v6Status, now); err != nil {
		s.writeError(w, http.StatusInternalServerError, "更新 GFW 状态失败: "+err.Error())
		return
	}

	updated, err := s.serverRepo.GetByID(serverID)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "读取更新后服务器失败: "+err.Error())
		return
	}

	// 实时广播给所有 WebSocket 连接，消除延迟与状态闪动
	s.probeManager.BroadcastServer(updated)
	if s.automationEngine != nil {
		s.automationEngine.OnGFWStatusChange(updated, srv.GFWStatusV4, srv.GFWStatusV6, v4Status, v6Status)
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"server":  updated,
	})
}

// detectRequestCountryCode extracts an ISO 3166-1 alpha-2 country code from CDN/reverse-proxy headers
// (e.g. Cloudflare CF-IPCountry). Returns empty string for unknown/Tor/unrecognized values.
func detectRequestCountryCode(r *http.Request) string {
	for _, header := range []string{"CF-IPCountry", "X-Country-Code", "X-Vercel-IP-Country"} {
		code := strings.ToUpper(strings.TrimSpace(r.Header.Get(header)))
		if len(code) == 2 && code[0] >= 'A' && code[0] <= 'Z' && code[1] >= 'A' && code[1] <= 'Z' && code != "XX" && code != "T1" {
			return code
		}
	}
	return ""
}
