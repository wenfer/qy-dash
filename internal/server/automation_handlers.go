package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/automation"
	"qy-dash/internal/model"
	"qy-dash/internal/ssh"
)

// ============================================================
// automation.Executor 适配器实现
// ============================================================

func (s *Server) ListServers() ([]*model.Server, error) {
	if s.serverRepo == nil {
		return nil, fmt.Errorf("serverRepo 未初始化")
	}
	return s.serverRepo.List()
}

func (s *Server) GetServer(serverID string) (*model.Server, error) {
	if s.serverRepo == nil {
		return nil, fmt.Errorf("serverRepo 未初始化")
	}
	return s.serverRepo.GetByID(serverID)
}

func (s *Server) IsServerOnline(serverID string) bool {
	if s.agentHub != nil && s.agentHub.IsAgentOnline(serverID) {
		return true
	}
	if s.serverRepo != nil {
		if srv, err := s.serverRepo.GetByID(serverID); err == nil && srv != nil && srv.Status == model.ServerStatusOnline {
			return true
		}
	}
	return false
}

func (s *Server) GetServerNodes(serverID string) ([]*model.XrayNode, error) {
	if s.nodeRepo == nil {
		return nil, nil
	}
	return s.nodeRepo.ListByServerID(serverID)
}

func (s *Server) GetScriptName(scriptID string) string {
	if s.scriptRepo == nil || strings.TrimSpace(scriptID) == "" {
		return ""
	}
	sc, err := s.scriptRepo.GetScriptByID(strings.TrimSpace(scriptID))
	if err != nil || sc == nil {
		return ""
	}
	return sc.Name
}

func (s *Server) SendNotification(ctx context.Context, payload model.NotificationPayload) {
	if s.notifyManager == nil {
		return
	}
	cfg, err := s.notifyManager.GetConfig()
	if err != nil || cfg == nil {
		return
	}
	if !cfg.TelegramEnabled && !cfg.WebhookEnabled {
		return
	}
	s.notifyManager.Dispatch(ctx, cfg, payload)
}

func (s *Server) ExecuteAction(ctx context.Context, srv *model.Server, req automation.ActionRequest, onChunk func([]byte)) (*automation.ActionResult, error) {
	if srv == nil {
		return nil, fmt.Errorf("目标主机不存在")
	}
	emit := func(text string) {
		if onChunk != nil && text != "" {
			onChunk([]byte(text))
		}
	}

	switch req.Action {
	case model.FleetActionRunScript:
		if s.scriptRepo == nil {
			return &automation.ActionResult{ExitCode: 1, Error: "脚本库未初始化"}, fmt.Errorf("脚本库未初始化")
		}
		sc, err := s.scriptRepo.GetScriptByID(strings.TrimSpace(req.ScriptID))
		if err != nil || sc == nil {
			return &automation.ActionResult{ExitCode: 1, Error: "指定脚本不存在"}, fmt.Errorf("指定脚本不存在")
		}
		rec, _, err := s.runScriptDirect(ctx, srv, sc, req.Args, onChunk != nil, func(msg string) {
			emit(msg + "\n")
		}, onChunk)
		if err != nil {
			return &automation.ActionResult{ExitCode: 1, Error: err.Error()}, err
		}
		return &automation.ActionResult{
			Channel:  rec.Channel,
			ExitCode: rec.ExitCode,
			Output:   rec.Output,
			Error:    rec.Error,
		}, nil

	case model.FleetActionCleanDisk:
		res, err := s.PerformDiskClean(ctx, srv.ID)
		if err != nil {
			return &automation.ActionResult{Channel: s.detectChannelLabel(srv.ID), ExitCode: 1, Error: err.Error()}, err
		}
		msg := fmt.Sprintf("磁盘瘦身完成：释放 %s 空间（清理前 %.1f%% -> 当前 %.1f%%）",
			res.FreedHuman,
			percentOf(res.BeforeUsedBytes, res.BeforeTotalBytes),
			res.DiskPercent,
		)
		emit(msg + "\n")
		return &automation.ActionResult{
			Channel:  s.detectChannelLabel(srv.ID),
			ExitCode: 0,
			Output:   msg,
		}, nil

	case model.FleetActionUpgradeAgent:
		if s.agentHub == nil {
			return &automation.ActionResult{Channel: "agent", ExitCode: 1, Error: "AgentHub 未初始化"}, fmt.Errorf("AgentHub 未初始化")
		}
		agentConn := s.agentHub.GetAgent(srv.ID)
		if agentConn == nil {
			errMsg := "目标主机 Agent 当前离线，无法下发热更新指令"
			emit(errMsg + "\n")
			return &automation.ActionResult{Channel: "agent", ExitCode: 1, Error: errMsg}, fmt.Errorf("%s", errMsg)
		}
		if err := agentConn.SendFrame(model.FrameUpgrade, 0, nil); err != nil {
			return &automation.ActionResult{Channel: "agent", ExitCode: 1, Error: err.Error()}, err
		}
		msg := fmt.Sprintf("已向节点「%s」下发 Agent 热更新指令（目标版本 v%s）", srv.Name, s.version)
		emit(msg + "\n")
		return &automation.ActionResult{Channel: "agent", ExitCode: 0, Output: msg}, nil

	case model.FleetActionRestartProxy, model.HealActionStopProxy:
		ctrlAction := "restart"
		if req.Action == model.HealActionStopProxy {
			ctrlAction = "stop"
		}
		unlock, ok := s.tryProxyOperation(srv.ID)
		if !ok {
			errMsg := "该主机正在执行其他代理核心操作，本次跳过以防止状态冲突"
			return &automation.ActionResult{ExitCode: 1, Error: errMsg}, fmt.Errorf("%s", errMsg)
		}
		defer unlock()

		nodes, err := s.nodeRepo.ListByServerID(srv.ID)
		if err != nil || len(nodes) == 0 {
			errMsg := "该主机尚未部署任何代理节点"
			return &automation.ActionResult{ExitCode: 1, Error: errMsg}, fmt.Errorf("%s", errMsg)
		}

		agentRunner, rawCred, err := s.getRunnerAndCred(ctx, srv)
		if err != nil {
			return &automation.ActionResult{ExitCode: 1, Error: err.Error()}, err
		}

		var hasXray, hasSingBox bool
		for _, n := range nodes {
			if n.Core == model.ProxyCoreSingBox {
				hasSingBox = true
			} else {
				hasXray = true
			}
		}

		var logs []string
		anyActive := false
		if hasXray && s.deployer != nil {
			active, ctrlErr := s.deployer.ControlService(ctx, srv, rawCred, ctrlAction, agentRunner)
			if ctrlErr != nil {
				return &automation.ActionResult{Channel: s.detectChannelLabel(srv.ID), ExitCode: 1, Error: "Xray 控制失败: " + ctrlErr.Error()}, ctrlErr
			}
			if active {
				anyActive = true
			}
			logs = append(logs, fmt.Sprintf("xray %s 完成 (active=%v)", ctrlAction, active))
		}
		if hasSingBox && s.singboxDeployer != nil {
			active, ctrlErr := s.singboxDeployer.ControlService(ctrlAction, singBoxScriptRunner(ctx, srv, rawCred, agentRunner))
			if ctrlErr != nil {
				return &automation.ActionResult{Channel: s.detectChannelLabel(srv.ID), ExitCode: 1, Error: "Sing-box 控制失败: " + ctrlErr.Error()}, ctrlErr
			}
			if active {
				anyActive = true
			}
			logs = append(logs, fmt.Sprintf("sing-box %s 完成 (active=%v)", ctrlAction, active))
		}
		_ = s.nodeRepo.SetRunningByServerID(srv.ID, anyActive)
		out := strings.Join(logs, "；")
		emit(out + "\n")
		return &automation.ActionResult{Channel: s.detectChannelLabel(srv.ID), ExitCode: 0, Output: out}, nil

	case model.FleetActionGFWCheck:
		if s.gfwChecker == nil {
			return &automation.ActionResult{ExitCode: 1, Error: "GFW 检测器未初始化"}, fmt.Errorf("GFW 检测器未初始化")
		}
		nodes, _ := s.nodeRepo.ListByServerID(srv.ID)
		resp := s.gfwChecker.CheckServer(ctx, srv, nodes, "")
		var parts []string
		if resp.V4Result != nil {
			parts = append(parts, fmt.Sprintf("IPv4(%s): %s - %s", resp.V4Result.IP, resp.V4Result.Status, resp.V4Result.Diagnosis))
		}
		if resp.V6Result != nil {
			parts = append(parts, fmt.Sprintf("IPv6(%s): %s - %s", resp.V6Result.IP, resp.V6Result.Status, resp.V6Result.Diagnosis))
		}
		if len(parts) == 0 {
			if resp.Summary != "" {
				parts = append(parts, resp.Summary)
			} else {
				parts = append(parts, "未检测到可用公网 IP")
			}
		}
		out := strings.Join(parts, "\n")
		emit(out + "\n")
		return &automation.ActionResult{Channel: "server", ExitCode: 0, Output: out}, nil

	case model.HealActionCollectDiagNotify:
		var lines []string
		if stats := s.probeManager.GetStats(srv.ID); stats != nil {
			lines = append(lines, fmt.Sprintf("实时指标: CPU %.1f%% | 内存 %.1f%% | 磁盘 %.1f%% | Load1 %.2f | TCP连接 %d",
				stats.CPUPercent, stats.MemPercent, stats.DiskPercent, stats.Load1, stats.TCPConnCount))
		}
		if agentRunner, rawCred, err := s.getRunnerAndCred(ctx, srv); err == nil {
			diagCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			cmd := "uptime && free -m | head -n 2 && df -h / | tail -n 1 && (systemctl is-active xray sing-box 2>/dev/null || true)"
			if agentRunner != nil {
				if out, runErr := agentRunner(cmd); runErr == nil && strings.TrimSpace(out) != "" {
					lines = append(lines, "主机快照:\n"+strings.TrimSpace(out))
				}
			} else if rawCred != "" {
				if client, dialErr := ssh.DialContext(diagCtx, srv, rawCred, 8*time.Second); dialErr == nil {
					defer client.Close()
					if stdout, _, runErr := client.RunContext(diagCtx, cmd); runErr == nil && strings.TrimSpace(stdout) != "" {
						lines = append(lines, "主机快照:\n"+strings.TrimSpace(stdout))
					}
				}
			}
		}
		out := strings.Join(lines, "\n")
		if out == "" {
			out = "已采集基础状态（主机当前无远程命令通道）"
		}
		emit(out + "\n")
		return &automation.ActionResult{Channel: s.detectChannelLabel(srv.ID), ExitCode: 0, Output: out}, nil

	case model.HealActionDisableSubNode:
		if s.subManager == nil {
			return &automation.ActionResult{ExitCode: 1, Error: "订阅管理器未初始化"}, fmt.Errorf("订阅管理器未初始化")
		}
		reason := req.Reason
		if reason == "" {
			reason = "自愈联动自动摘除故障节点"
		}
		cnt, err := s.subManager.MarkServerNodesUnavailable(srv.ID, reason)
		if err != nil {
			return &automation.ActionResult{Channel: "server", ExitCode: 1, Error: err.Error()}, err
		}
		msg := fmt.Sprintf("已将该主机 %d 个自建节点标记为不可用并刷新订阅缓存（原因: %s）", cnt, reason)
		if cnt == 0 {
			msg = "该主机没有处于订阅池中的自建节点，无需摘除"
		}
		emit(msg + "\n")
		return &automation.ActionResult{Channel: "server", ExitCode: 0, Output: msg}, nil

	default:
		return &automation.ActionResult{ExitCode: 1, Error: "未知动作: " + req.Action}, fmt.Errorf("未知动作: %s", req.Action)
	}
}

func (s *Server) detectChannelLabel(serverID string) string {
	if s.agentHub != nil && s.agentHub.IsAgentOnline(serverID) {
		return "agent"
	}
	return "ssh"
}

func percentOf(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(used) / float64(total) * 100.0
}

// ============================================================
// HTTP / SSE Handlers
// ============================================================

// GET /api/v1/automation/summary
func (s *Server) handleAutomationSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.automationRepo == nil {
		s.writeJSON(w, http.StatusOK, model.AutomationSummary{})
		return
	}

	var sum model.AutomationSummary
	sum.PendingApprovals, _ = s.automationRepo.CountPendingHealRuns()
	if rules, err := s.automationRepo.ListHealRules(); err == nil {
		sum.TotalRules = len(rules)
		for _, rule := range rules {
			if rule.Enabled {
				sum.EnabledRules++
			}
		}
	}
	if tasks, err := s.automationRepo.ListCronTasks(); err == nil {
		sum.TotalCronTasks = len(tasks)
		for _, t := range tasks {
			if t.Enabled {
				sum.EnabledCronTasks++
			}
		}
	}
	dayStart := time.Now().UTC().Truncate(24 * time.Hour)
	sum.TodayHealRuns, sum.TodayHealSuccess, sum.TodayHealFailed, _ = s.automationRepo.CountTodayHealStats(dayStart)
	s.writeJSON(w, http.StatusOK, sum)
}

// POST /api/v1/automation/fleet/run (?stream=1)
func (s *Server) handleAutomationFleetRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.automationEngine == nil {
		s.writeError(w, http.StatusServiceUnavailable, "自动化引擎未初始化")
		return
	}

	var req model.FleetRunRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
		return
	}
	if !model.IsValidFleetAction(req.Action) {
		s.writeError(w, http.StatusBadRequest, "不支持的批量操作类型: "+req.Action)
		return
	}
	if req.Action == model.FleetActionRunScript && strings.TrimSpace(req.ScriptID) == "" {
		s.writeError(w, http.StatusBadRequest, "执行脚本操作必须指定 script_id")
		return
	}

	timeoutSec := req.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	s.extendWriteDeadline(w, time.Duration(timeoutSec+45)*time.Second)

	wantsStream := r.URL.Query().Get("stream") == "1" || strings.Contains(r.Header.Get("Accept"), "text/event-stream")
	if !wantsStream {
		job, err := s.automationEngine.RunFleetJob(r.Context(), req, nil)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, job)
		return
	}

	flusher, _ := w.(http.Flusher)
	var sseMu sync.Mutex
	headersSent := false
	sendEvent := func(ev automation.FleetStreamEvent) {
		data, err := json.Marshal(ev)
		if err != nil {
			return
		}
		sseMu.Lock()
		defer sseMu.Unlock()
		if !headersSent {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Connection", "keep-alive")
			w.Header().Set("X-Accel-Buffering", "no")
			w.WriteHeader(http.StatusOK)
			headersSent = true
		}
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, data)
		if flusher != nil {
			flusher.Flush()
		}
	}

	_, err := s.automationEngine.RunFleetJob(r.Context(), req, sendEvent)
	if err != nil {
		if !headersSent {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		sseMu.Lock()
		errData, _ := json.Marshal(map[string]string{"error": err.Error()})
		_, _ = fmt.Fprintf(w, "event: error\ndata: %s\n\n", errData)
		if flusher != nil {
			flusher.Flush()
		}
		sseMu.Unlock()
	}
}

// GET /api/v1/automation/fleet/jobs
func (s *Server) handleAutomationFleetJobs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.automationRepo == nil {
		s.writeJSON(w, http.StatusOK, []*model.FleetJob{})
		return
	}
	limit := 30
	if l := strings.TrimSpace(r.URL.Query().Get("limit")); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 {
			limit = n
		}
	}
	jobs, err := s.automationRepo.ListFleetJobs(limit)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, jobs)
}

// GET /api/v1/automation/fleet/jobs/:id
func (s *Server) handleAutomationFleetJobByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.automationRepo == nil {
		s.writeError(w, http.StatusServiceUnavailable, "自动化引擎未初始化")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/automation/fleet/jobs/")
	id = strings.Trim(id, "/")
	if id == "" {
		s.writeError(w, http.StatusBadRequest, "缺少任务 ID")
		return
	}
	job, err := s.automationRepo.GetFleetJobWithItems(id)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if job == nil {
		s.writeError(w, http.StatusNotFound, "批量任务不存在")
		return
	}
	s.writeJSON(w, http.StatusOK, job)
}

// GET/POST /api/v1/automation/cron
func (s *Server) handleAutomationCron(w http.ResponseWriter, r *http.Request) {
	if s.automationRepo == nil {
		s.writeError(w, http.StatusServiceUnavailable, "自动化引擎未初始化")
		return
	}
	switch r.Method {
	case http.MethodGet:
		tasks, err := s.automationRepo.ListCronTasks()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, tasks)

	case http.MethodPost:
		var req model.OpsCronTask
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
			return
		}
		if err := validateCronTaskInput(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.automationRepo.CreateCronTask(&req); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusCreated, req)

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// PUT/DELETE /api/v1/automation/cron/:id & POST /api/v1/automation/cron/:id/run
func (s *Server) handleAutomationCronByID(w http.ResponseWriter, r *http.Request) {
	if s.automationRepo == nil || s.automationEngine == nil {
		s.writeError(w, http.StatusServiceUnavailable, "自动化引擎未初始化")
		return
	}
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/v1/automation/cron/")
	trimmed = strings.Trim(trimmed, "/")
	if trimmed == "" {
		s.writeError(w, http.StatusBadRequest, "缺少定时任务 ID")
		return
	}

	if strings.HasSuffix(trimmed, "/run") {
		if r.Method != http.MethodPost {
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
		id := strings.TrimSuffix(trimmed, "/run")
		s.extendWriteDeadline(w, 3*time.Minute)
		job, err := s.automationEngine.RunCronTaskNow(r.Context(), id)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"status": "ok",
			"job":    job,
		})
		return
	}

	id := trimmed
	switch r.Method {
	case http.MethodPut:
		existing, err := s.automationRepo.GetCronTask(id)
		if err != nil || existing == nil {
			s.writeError(w, http.StatusNotFound, "定时任务不存在")
			return
		}
		var req model.OpsCronTask
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
			return
		}
		req.ID = id
		if err := validateCronTaskInput(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.automationRepo.UpdateCronTask(&req); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		updated, _ := s.automationRepo.GetCronTask(id)
		s.writeJSON(w, http.StatusOK, updated)

	case http.MethodDelete:
		if err := s.automationRepo.DeleteCronTask(id); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]bool{"success": true})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func validateCronTaskInput(t *model.OpsCronTask) error {
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		return fmt.Errorf("任务名称不能为空")
	}
	sched, err := automation.ParseCron(t.CronExpr)
	if err != nil {
		return err
	}
	if !model.IsValidFleetAction(t.Action) {
		return fmt.Errorf("不支持的操作类型: %s", t.Action)
	}
	if t.Action == model.FleetActionRunScript && strings.TrimSpace(t.ScriptID) == "" {
		return fmt.Errorf("执行脚本类型必须指定 script_id")
	}
	if t.Enabled {
		next := sched.NextAfter(time.Now())
		if !next.IsZero() {
			nextUTC := next.UTC()
			t.NextRunAt = &nextUTC
		}
	} else {
		t.NextRunAt = nil
	}
	return nil
}

// GET/POST /api/v1/automation/heal/rules
func (s *Server) handleAutomationHealRules(w http.ResponseWriter, r *http.Request) {
	if s.automationRepo == nil || s.automationEngine == nil {
		s.writeError(w, http.StatusServiceUnavailable, "自动化引擎未初始化")
		return
	}
	switch r.Method {
	case http.MethodGet:
		rules, err := s.automationRepo.ListHealRules()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, rules)

	case http.MethodPost:
		var req model.HealRule
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
			return
		}
		if err := validateHealRuleInput(&req, true); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.automationRepo.CreateHealRule(&req); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.automationEngine.InvalidateRulesCache()
		s.writeJSON(w, http.StatusCreated, req)

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// PUT/DELETE /api/v1/automation/heal/rules/:id & POST /api/v1/automation/heal/rules/:id/test
func (s *Server) handleAutomationHealRuleByID(w http.ResponseWriter, r *http.Request) {
	if s.automationRepo == nil || s.automationEngine == nil {
		s.writeError(w, http.StatusServiceUnavailable, "自动化引擎未初始化")
		return
	}
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/v1/automation/heal/rules/")
	trimmed = strings.Trim(trimmed, "/")
	if trimmed == "" {
		s.writeError(w, http.StatusBadRequest, "缺少规则 ID")
		return
	}

	if strings.HasSuffix(trimmed, "/test") {
		if r.Method != http.MethodPost {
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
		ruleID := strings.TrimSuffix(trimmed, "/test")
		var req struct {
			ServerID string `json:"server_id"`
			DryRun   *bool  `json:"dry_run"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
			return
		}
		if strings.TrimSpace(req.ServerID) == "" {
			s.writeError(w, http.StatusBadRequest, "请指定要演练测试的目标主机 (server_id)")
			return
		}
		forceDryRun := true
		if req.DryRun != nil {
			forceDryRun = *req.DryRun
		}
		s.extendWriteDeadline(w, 2*time.Minute)
		run, err := s.automationEngine.TestRule(r.Context(), ruleID, strings.TrimSpace(req.ServerID), forceDryRun)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, run)
		return
	}

	id := trimmed
	switch r.Method {
	case http.MethodPut:
		existing, err := s.automationRepo.GetHealRule(id)
		if err != nil || existing == nil {
			s.writeError(w, http.StatusNotFound, "自愈规则不存在")
			return
		}
		var req model.HealRule
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
			return
		}
		req.ID = id
		if err := validateHealRuleInput(&req, false); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.automationRepo.UpdateHealRule(&req); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.automationEngine.InvalidateRulesCache()
		updated, _ := s.automationRepo.GetHealRule(id)
		s.writeJSON(w, http.StatusOK, updated)

	case http.MethodDelete:
		if err := s.automationRepo.DeleteHealRule(id); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.automationEngine.InvalidateRulesCache()
		s.writeJSON(w, http.StatusOK, map[string]bool{"success": true})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func validateHealRuleInput(rule *model.HealRule, isCreate bool) error {
	rule.Name = strings.TrimSpace(rule.Name)
	if rule.Name == "" {
		return fmt.Errorf("规则名称不能为空")
	}
	if !model.IsValidHealTrigger(rule.TriggerType) {
		return fmt.Errorf("不支持的触发条件类型: %s", rule.TriggerType)
	}
	if !model.IsValidHealAction(rule.Action) {
		return fmt.Errorf("不支持的自愈动作类型: %s", rule.Action)
	}
	if rule.Action == model.HealActionRunScript && strings.TrimSpace(rule.ScriptID) == "" {
		return fmt.Errorf("自定义脚本动作必须指定 script_id")
	}
	// 强制由服务端推导风险等级，防止前端伪造
	rule.RiskLevel = model.RiskLevelForAction(rule.Action)

	if rule.ExecMode == "" {
		if rule.RiskLevel == model.RiskLevelMutating {
			rule.ExecMode = model.HealExecConfirm
		} else {
			rule.ExecMode = model.HealExecAuto
		}
	}
	switch rule.ExecMode {
	case model.HealExecAuto, model.HealExecConfirm, model.HealExecDryRun:
	default:
		return fmt.Errorf("无效的执行模式: %s", rule.ExecMode)
	}
	if isCreate && rule.RiskLevel == model.RiskLevelMutating && rule.ExecMode == "" {
		rule.ExecMode = model.HealExecConfirm
	}
	return nil
}

// GET /api/v1/automation/heal/runs
func (s *Server) handleAutomationHealRuns(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.automationRepo == nil {
		s.writeJSON(w, http.StatusOK, []*model.HealRun{})
		return
	}
	q := r.URL.Query()
	limit := 100
	if l := strings.TrimSpace(q.Get("limit")); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 {
			limit = n
		}
	}
	runs, err := s.automationRepo.ListHealRuns(q.Get("status"), q.Get("rule_id"), q.Get("server_id"), limit)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, runs)
}

// POST /api/v1/automation/heal/runs/:id/approve | /reject
func (s *Server) handleAutomationHealRunAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.automationEngine == nil {
		s.writeError(w, http.StatusServiceUnavailable, "自动化引擎未初始化")
		return
	}
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/v1/automation/heal/runs/")
	trimmed = strings.Trim(trimmed, "/")

	operator := s.cfg.WebUser
	if operator == "" {
		operator = "admin"
	}

	switch {
	case strings.HasSuffix(trimmed, "/approve"):
		id := strings.TrimSuffix(trimmed, "/approve")
		s.extendWriteDeadline(w, 2*time.Minute)
		run, err := s.automationEngine.ApproveHealRun(r.Context(), id, operator)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, run)

	case strings.HasSuffix(trimmed, "/reject"):
		id := strings.TrimSuffix(trimmed, "/reject")
		run, err := s.automationEngine.RejectHealRun(id, operator)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, run)

	default:
		s.writeError(w, http.StatusNotFound, "未知的自愈记录操作")
	}
}
