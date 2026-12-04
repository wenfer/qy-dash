package automation

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

// ActionRequest 描述执行单个运维动作的入参。
type ActionRequest struct {
	Action     string
	ScriptID   string
	Args       string
	TimeoutSec int
	Reason     string
}

// ActionResult 描述单个运维动作的执行结果。
type ActionResult struct {
	Channel  string
	ExitCode int
	Output   string
	Error    string
}

// FleetStreamEvent 表示批量编排任务的 SSE 流式事件。
type FleetStreamEvent struct {
	Type       string              `json:"type"` // job_start | item_start | item_output | item_done | job_done
	Job        *model.FleetJob     `json:"job,omitempty"`
	Item       *model.FleetJobItem `json:"item,omitempty"`
	ServerID   string              `json:"server_id,omitempty"`
	ServerName string              `json:"server_name,omitempty"`
	Chunk      string              `json:"chunk,omitempty"`
}

// Executor 解耦自动化引擎与底层 Server/Agent/Xray/Notification 实现。
type Executor interface {
	ListServers() ([]*model.Server, error)
	GetServer(serverID string) (*model.Server, error)
	IsServerOnline(serverID string) bool
	GetServerNodes(serverID string) ([]*model.XrayNode, error)
	GetScriptName(scriptID string) string
	ExecuteAction(ctx context.Context, srv *model.Server, req ActionRequest, onChunk func([]byte)) (*ActionResult, error)
	SendNotification(ctx context.Context, payload model.NotificationPayload)
}

// Engine 负责批量编排、Cron 定时任务调度以及事件驱动分级自愈。
type Engine struct {
	repo     *store.AutomationRepository
	executor Executor

	stopOnce sync.Once
	stopChan chan struct{}

	// Cron 防重复与任务状态锁
	cronMu         sync.Mutex
	lastCronMinute map[string]string // taskID -> "2006-01-02T15:04"
	lastPruneAt    time.Time

	// 自愈状态锁与内存状态
	healMu        sync.Mutex
	cachedRules   []*model.HealRule
	rulesCachedAt time.Time
	breachStart   map[string]time.Time // ruleID:serverID -> first breach time
	inFlight      map[string]struct{}  // ruleID:serverID
	lastTriggered map[string]time.Time // ruleID:serverID -> last fired time
}

func NewEngine(repo *store.AutomationRepository, executor Executor) *Engine {
	return &Engine{
		repo:           repo,
		executor:       executor,
		stopChan:       make(chan struct{}),
		lastCronMinute: make(map[string]string),
		breachStart:    make(map[string]time.Time),
		inFlight:       make(map[string]struct{}),
		lastTriggered:  make(map[string]time.Time),
	}
}

// Start 启动定时任务调度与定期历史清理循环。
func (e *Engine) Start(ctx context.Context) {
	if e.repo == nil || e.executor == nil {
		return
	}
	e.refreshCronNextRunTimes()
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-e.stopChan:
				return
			case now := <-ticker.C:
				e.tickCron(ctx, now)
				e.maybePruneHistory(now)
			}
		}
	}()
}

// Stop 优雅停止后台协程。
func (e *Engine) Stop() {
	e.stopOnce.Do(func() {
		close(e.stopChan)
	})
}

// InvalidateRulesCache 规则增删改后立即清除内存缓存。
func (e *Engine) InvalidateRulesCache() {
	e.healMu.Lock()
	e.rulesCachedAt = time.Time{}
	e.cachedRules = nil
	e.healMu.Unlock()
}

func (e *Engine) getRulesCached() ([]*model.HealRule, error) {
	if e.repo == nil {
		return nil, nil
	}
	now := time.Now()
	e.healMu.Lock()
	if e.cachedRules != nil && now.Sub(e.rulesCachedAt) < 10*time.Second {
		out := append([]*model.HealRule(nil), e.cachedRules...)
		e.healMu.Unlock()
		return out, nil
	}
	e.healMu.Unlock()

	rules, err := e.repo.ListHealRules()
	if err != nil {
		return nil, err
	}
	e.healMu.Lock()
	e.cachedRules = rules
	e.rulesCachedAt = now
	out := append([]*model.HealRule(nil), rules...)
	e.healMu.Unlock()
	return out, nil
}

func (e *Engine) maybePruneHistory(now time.Time) {
	e.cronMu.Lock()
	due := e.lastPruneAt.IsZero() || now.Sub(e.lastPruneAt) >= 6*time.Hour
	if due {
		e.lastPruneAt = now
	}
	e.cronMu.Unlock()

	if due && e.repo != nil {
		_ = e.repo.PruneFleetJobs(200)
		_ = e.repo.PruneHealRuns(500)
	}
}

func (e *Engine) refreshCronNextRunTimes() {
	if e.repo == nil {
		return
	}
	tasks, err := e.repo.ListCronTasks()
	if err != nil {
		return
	}
	now := time.Now()
	for _, t := range tasks {
		if !t.Enabled {
			continue
		}
		sched, err := ParseCron(t.CronExpr)
		if err != nil {
			continue
		}
		next := sched.NextAfter(now)
		if !next.IsZero() {
			nextUTC := next.UTC()
			t.NextRunAt = &nextUTC
			_ = e.repo.UpdateCronTask(t)
		}
	}
}

// ============================================================
// 批量运维编排 (Fleet Ops)
// ============================================================

// RunFleetJob 解析目标主机列表并在受控并发池中执行批量任务。
func (e *Engine) RunFleetJob(ctx context.Context, req model.FleetRunRequest, onEvent func(FleetStreamEvent)) (*model.FleetJob, error) {
	return e.runFleetJobWithSource(ctx, req, "manual", "", onEvent)
}

func (e *Engine) runFleetJobWithSource(
	ctx context.Context,
	req model.FleetRunRequest,
	triggerSource, cronTaskID string,
	onEvent func(FleetStreamEvent),
) (*model.FleetJob, error) {
	if e.repo == nil || e.executor == nil {
		return nil, fmt.Errorf("自动化引擎未初始化")
	}
	if !model.IsValidFleetAction(req.Action) {
		return nil, fmt.Errorf("不支持的批量操作类型: %s", req.Action)
	}
	if req.Action == model.FleetActionRunScript && strings.TrimSpace(req.ScriptID) == "" {
		return nil, fmt.Errorf("执行脚本操作必须指定 script_id")
	}

	targets, err := e.resolveTargetServers(req.ServerIDs, req.CountryCodes, req.OnlineOnly)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("没有符合条件的目标主机")
	}

	concurrency := req.Concurrency
	if concurrency <= 0 {
		concurrency = 5
	}
	if concurrency > 20 {
		concurrency = 20
	}
	if concurrency > len(targets) {
		concurrency = len(targets)
	}

	timeoutSec := req.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	if timeoutSec < 5 {
		timeoutSec = 5
	}
	if timeoutSec > 300 {
		timeoutSec = 300
	}

	scriptName := ""
	if req.Action == model.FleetActionRunScript {
		scriptName = e.executor.GetScriptName(strings.TrimSpace(req.ScriptID))
		if scriptName == "" {
			return nil, fmt.Errorf("指定的脚本不存在: %s", req.ScriptID)
		}
	}

	job := &model.FleetJob{
		TriggerSource: triggerSource,
		CronTaskID:    cronTaskID,
		Action:        req.Action,
		ScriptID:      strings.TrimSpace(req.ScriptID),
		ScriptName:    scriptName,
		Args:          strings.TrimSpace(req.Args),
		TotalCount:    len(targets),
		Concurrency:   concurrency,
		TimeoutSec:    timeoutSec,
		Status:        model.FleetStatusRunning,
		StartedAt:     time.Now().UTC(),
	}
	if err := e.repo.CreateFleetJob(job); err != nil {
		return nil, err
	}

	items := make([]model.FleetJobItem, len(targets))
	for i, srv := range targets {
		item := model.FleetJobItem{
			JobID:      job.ID,
			ServerID:   srv.ID,
			ServerName: srv.Name,
			ServerHost: srv.Host,
			Status:     model.FleetItemPending,
		}
		if err := e.repo.CreateFleetJobItem(&item); err != nil {
			return nil, err
		}
		items[i] = item
	}
	job.Items = items

	emit := func(ev FleetStreamEvent) {
		if onEvent != nil {
			onEvent(ev)
		}
	}
	emit(FleetStreamEvent{Type: "job_start", Job: cloneFleetJob(job)})

	type taskSlot struct {
		idx int
		srv *model.Server
	}
	ch := make(chan taskSlot, len(targets))
	for i, srv := range targets {
		ch <- taskSlot{idx: i, srv: srv}
	}
	close(ch)

	var itemsMu sync.Mutex
	var wg sync.WaitGroup
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for slot := range ch {
				srv := slot.srv
				idx := slot.idx

				startTime := time.Now().UTC()
				itemsMu.Lock()
				items[idx].Status = model.FleetItemRunning
				items[idx].StartedAt = &startTime
				itemCopy := items[idx]
				itemsMu.Unlock()
				_ = e.repo.UpdateFleetJobItem(&itemCopy)
				emit(FleetStreamEvent{
					Type:       "item_start",
					ServerID:   srv.ID,
					ServerName: srv.Name,
					Item:       &itemCopy,
				})

				execCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
				res, runErr := e.executor.ExecuteAction(execCtx, srv, ActionRequest{
					Action:     req.Action,
					ScriptID:   job.ScriptID,
					Args:       job.Args,
					TimeoutSec: timeoutSec,
				}, func(chunk []byte) {
					if len(chunk) == 0 {
						return
					}
					emit(FleetStreamEvent{
						Type:       "item_output",
						ServerID:   srv.ID,
						ServerName: srv.Name,
						Chunk:      string(chunk),
					})
				})
				cancel()

				finishTime := time.Now().UTC()
				durationMs := finishTime.Sub(startTime).Milliseconds()
				itemsMu.Lock()
				items[idx].FinishedAt = &finishTime
				items[idx].DurationMs = durationMs
				if res != nil {
					items[idx].Channel = res.Channel
					items[idx].ExitCode = res.ExitCode
					items[idx].Output = res.Output
					items[idx].Error = res.Error
				}
				if runErr != nil || (res != nil && res.ExitCode != 0) || (res != nil && res.Error != "") {
					items[idx].Status = model.FleetItemFailed
					if runErr != nil && items[idx].Error == "" {
						items[idx].Error = runErr.Error()
					}
					if items[idx].ExitCode == 0 {
						items[idx].ExitCode = 1
					}
				} else {
					items[idx].Status = model.FleetItemSuccess
				}
				doneCopy := items[idx]
				itemsMu.Unlock()

				_ = e.repo.UpdateFleetJobItem(&doneCopy)
				emit(FleetStreamEvent{
					Type:       "item_done",
					ServerID:   srv.ID,
					ServerName: srv.Name,
					Item:       &doneCopy,
				})
			}
		}()
	}
	wg.Wait()

	var okCnt, failCnt, skipCnt int
	for _, it := range items {
		switch it.Status {
		case model.FleetItemSuccess:
			okCnt++
		case model.FleetItemSkipped:
			skipCnt++
		default:
			failCnt++
		}
	}
	finishedAt := time.Now().UTC()
	job.SuccessCount = okCnt
	job.FailedCount = failCnt
	job.SkippedCount = skipCnt
	job.FinishedAt = &finishedAt
	job.Items = items
	switch {
	case failCnt == 0:
		job.Status = model.FleetStatusSuccess
	case okCnt > 0:
		job.Status = model.FleetStatusPartial
	default:
		job.Status = model.FleetStatusFailed
	}
	_ = e.repo.UpdateFleetJobSummary(job)
	emit(FleetStreamEvent{Type: "job_done", Job: cloneFleetJob(job)})

	return job, nil
}

func cloneFleetJob(j *model.FleetJob) *model.FleetJob {
	if j == nil {
		return nil
	}
	cp := *j
	if j.Items != nil {
		cp.Items = append([]model.FleetJobItem(nil), j.Items...)
	}
	return &cp
}

func (e *Engine) resolveTargetServers(serverIDs, countryCodes []string, onlineOnly bool) ([]*model.Server, error) {
	all, err := e.executor.ListServers()
	if err != nil {
		return nil, err
	}
	idFilter := make(map[string]struct{}, len(serverIDs))
	for _, id := range serverIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			idFilter[id] = struct{}{}
		}
	}
	ccFilter := make(map[string]struct{}, len(countryCodes))
	for _, cc := range countryCodes {
		cc = strings.ToUpper(strings.TrimSpace(cc))
		if cc != "" {
			ccFilter[cc] = struct{}{}
		}
	}

	seen := make(map[string]struct{})
	var out []*model.Server
	for _, srv := range all {
		if srv == nil {
			continue
		}
		if _, dup := seen[srv.ID]; dup {
			continue
		}
		if len(idFilter) > 0 {
			if _, ok := idFilter[srv.ID]; !ok {
				continue
			}
		}
		if len(ccFilter) > 0 {
			if _, ok := ccFilter[strings.ToUpper(strings.TrimSpace(srv.CountryCode))]; !ok {
				continue
			}
		}
		if onlineOnly && !e.executor.IsServerOnline(srv.ID) {
			continue
		}
		seen[srv.ID] = struct{}{}
		out = append(out, srv)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SortOrder != out[j].SortOrder {
			return out[i].SortOrder < out[j].SortOrder
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// ============================================================
// 定时运维任务 (Cron)
// ============================================================

func (e *Engine) tickCron(ctx context.Context, now time.Time) {
	tasks, err := e.repo.ListCronTasks()
	if err != nil || len(tasks) == 0 {
		return
	}
	minuteKey := now.Format("2006-01-02T15:04")

	for _, t := range tasks {
		if !t.Enabled {
			continue
		}
		sched, err := ParseCron(t.CronExpr)
		if err != nil || !sched.Matches(now) {
			continue
		}
		e.cronMu.Lock()
		if e.lastCronMinute[t.ID] == minuteKey {
			e.cronMu.Unlock()
			continue
		}
		e.lastCronMinute[t.ID] = minuteKey
		e.cronMu.Unlock()

		taskCopy := *t
		go e.executeCronTask(ctx, &taskCopy, sched, now)
	}
}

// RunCronTaskNow 立即手动触发一次指定定时任务。
func (e *Engine) RunCronTaskNow(ctx context.Context, taskID string) (*model.FleetJob, error) {
	if e.repo == nil {
		return nil, fmt.Errorf("自动化引擎未初始化")
	}
	t, err := e.repo.GetCronTask(taskID)
	if err != nil || t == nil {
		return nil, fmt.Errorf("定时任务不存在")
	}
	sched, _ := ParseCron(t.CronExpr)
	return e.executeCronTask(ctx, t, sched, time.Now()), nil
}

func (e *Engine) executeCronTask(ctx context.Context, t *model.OpsCronTask, sched *CronSchedule, now time.Time) *model.FleetJob {
	req := model.FleetRunRequest{
		Action:       t.Action,
		ScriptID:     t.ScriptID,
		Args:         t.Args,
		ServerIDs:    t.ServerIDs,
		CountryCodes: t.CountryCodes,
		OnlineOnly:   t.OnlineOnly,
		Concurrency:  t.Concurrency,
		TimeoutSec:   t.TimeoutSec,
	}

	var nextPtr *time.Time
	if sched != nil {
		next := sched.NextAfter(now)
		if !next.IsZero() {
			nextUTC := next.UTC()
			nextPtr = &nextUTC
		}
	}

	job, err := e.runFleetJobWithSource(ctx, req, "cron", t.ID, nil)
	if err != nil {
		summary := fmt.Sprintf("调度失败: %v", err)
		_ = e.repo.UpdateCronTaskRunState(t.ID, now.UTC(), nextPtr, model.FleetStatusFailed, summary, "")
		if t.NotifyOnFailure {
			e.executor.SendNotification(context.Background(), model.NotificationPayload{
				Event:   model.EventCronFailed,
				Title:   "❌【定时运维失败】" + t.Name,
				Message: summary,
				Details: map[string]any{"cron_task_id": t.ID, "action": t.Action},
				Timestamp: time.Now().Unix(),
			})
		}
		return nil
	}

	summary := fmt.Sprintf("共 %d 台，成功 %d，失败 %d", job.TotalCount, job.SuccessCount, job.FailedCount)
	_ = e.repo.UpdateCronTaskRunState(t.ID, now.UTC(), nextPtr, job.Status, summary, job.ID)

	if job.FailedCount > 0 && t.NotifyOnFailure {
		e.executor.SendNotification(context.Background(), model.NotificationPayload{
			Event:   model.EventCronFailed,
			Title:   "⚠️【定时运维异常】" + t.Name,
			Message: fmt.Sprintf("任务「%s」执行完成（%s），请检查失败主机明细。", t.Name, summary),
			Details: map[string]any{"cron_task_id": t.ID, "job_id": job.ID, "status": job.Status},
			Timestamp: time.Now().Unix(),
		})
	} else if job.FailedCount == 0 && t.NotifyOnSuccess {
		e.executor.SendNotification(context.Background(), model.NotificationPayload{
			Event:   model.EventCronSuccess,
			Title:   "✅【定时运维完成】" + t.Name,
			Message: fmt.Sprintf("任务「%s」执行成功（%s）。", t.Name, summary),
			Details: map[string]any{"cron_task_id": t.ID, "job_id": job.ID},
			Timestamp: time.Now().Unix(),
		})
	}
	return job
}

// ============================================================
// 事件驱动分级自愈引擎 (Playbook)
// ============================================================

// EvaluateMetrics 在每次探针指标上报时评估资源阈值与代理核心存活规则。
// 必须保持轻量，绝不在同步心跳路径中阻塞执行远程动作。
func (e *Engine) EvaluateMetrics(srv *model.Server, stats *model.ProbeStats) {
	if e.repo == nil || e.executor == nil || srv == nil || stats == nil {
		return
	}
	rules, err := e.getRulesCached()
	if err != nil || len(rules) == 0 {
		return
	}

	var nodes []*model.XrayNode
	var nodesLoaded bool
	getNodes := func() []*model.XrayNode {
		if !nodesLoaded {
			nodes, _ = e.executor.GetServerNodes(srv.ID)
			nodesLoaded = true
		}
		return nodes
	}

	now := time.Now()
	for _, rule := range rules {
		if !rule.Enabled || !ruleMatchesServer(rule, srv) {
			continue
		}

		var breached bool
		var reason string
		switch rule.TriggerType {
		case model.HealTriggerDiskHigh:
			if rule.Threshold > 0 && stats.DiskTotal > 0 && stats.DiskPercent >= rule.Threshold {
				breached = true
				reason = fmt.Sprintf("磁盘占用 %.1f%% >= 阈值 %.1f%%", stats.DiskPercent, rule.Threshold)
			}
		case model.HealTriggerCPUHigh:
			if rule.Threshold > 0 && stats.CPUPercent >= rule.Threshold {
				breached = true
				reason = fmt.Sprintf("CPU 占用 %.1f%% >= 阈值 %.1f%%", stats.CPUPercent, rule.Threshold)
			}
		case model.HealTriggerMemHigh:
			if rule.Threshold > 0 && stats.MemTotal > 0 && stats.MemPercent >= rule.Threshold {
				breached = true
				reason = fmt.Sprintf("内存占用 %.1f%% >= 阈值 %.1f%%", stats.MemPercent, rule.Threshold)
			}
		case model.HealTriggerLoadHigh:
			if rule.Threshold > 0 && stats.Load1 >= rule.Threshold {
				breached = true
				reason = fmt.Sprintf("1分钟负载 %.2f >= 阈值 %.2f", stats.Load1, rule.Threshold)
			}
		case model.HealTriggerProxyDown:
			srvNodes := getNodes()
			if len(srvNodes) > 0 && isProxyCoreDown(srvNodes, stats) {
				breached = true
				reason = "已部署代理核心运行状态异常（Xray/Sing-box 未处于 active）"
			}
		default:
			continue
		}

		key := rule.ID + ":" + srv.ID
		if !breached {
			e.healMu.Lock()
			delete(e.breachStart, key)
			e.healMu.Unlock()
			continue
		}

		e.healMu.Lock()
		firstAt, exists := e.breachStart[key]
		if !exists {
			firstAt = now
			e.breachStart[key] = firstAt
		}
		sustained := now.Sub(firstAt) >= time.Duration(maxInt(rule.DurationSec, 0))*time.Second
		e.healMu.Unlock()

		if !sustained {
			continue
		}
		e.triggerRule(rule, srv, reason, false)
	}
}

func isProxyCoreDown(nodes []*model.XrayNode, stats *model.ProbeStats) bool {
	if stats == nil || len(nodes) == 0 {
		return false
	}
	var hasXray, hasSingBox bool
	for _, n := range nodes {
		if n == nil {
			continue
		}
		if n.Core == model.ProxyCoreSingBox {
			hasSingBox = true
		} else {
			hasXray = true
		}
	}
	if hasXray && !stats.XrayActive {
		return true
	}
	if hasSingBox && stats.SingBoxActive != nil && !*stats.SingBoxActive {
		return true
	}
	return false
}

// OnServerStatusChange 在主机在线/离线状态变化时评估对应自愈规则。
func (e *Engine) OnServerStatusChange(srv *model.Server, oldStatus, newStatus model.ServerStatus) {
	if e.repo == nil || e.executor == nil || srv == nil || oldStatus == newStatus {
		return
	}
	var triggerType, reason string
	switch {
	case newStatus == model.ServerStatusOffline:
		triggerType = model.HealTriggerServerOffline
		reason = fmt.Sprintf("主机「%s」心跳超时离线 (%s -> %s)", srv.Name, oldStatus, newStatus)
	case oldStatus == model.ServerStatusOffline && newStatus == model.ServerStatusOnline:
		triggerType = model.HealTriggerServerOnline
		reason = fmt.Sprintf("主机「%s」从离线恢复上线", srv.Name)
	default:
		return
	}

	rules, err := e.getRulesCached()
	if err != nil {
		return
	}
	for _, rule := range rules {
		if !rule.Enabled || rule.TriggerType != triggerType || !ruleMatchesServer(rule, srv) {
			continue
		}
		e.triggerRule(rule, srv, reason, false)
	}
}

// OnGFWStatusChange 在服务器 GFW 阻断状态转为 blocked 时评估阻断自愈规则。
func (e *Engine) OnGFWStatusChange(srv *model.Server, prevV4, prevV6, newV4, newV6 model.GFWStatus) {
	if e.repo == nil || e.executor == nil || srv == nil {
		return
	}
	v4BlockedNow := prevV4 != model.GFWStatusBlocked && newV4 == model.GFWStatusBlocked
	v6BlockedNow := prevV6 != model.GFWStatusBlocked && newV6 == model.GFWStatusBlocked
	if !v4BlockedNow && !v6BlockedNow {
		return
	}

	var parts []string
	if v4BlockedNow {
		parts = append(parts, "IPv4")
	}
	if v6BlockedNow {
		parts = append(parts, "IPv6")
	}
	reason := fmt.Sprintf("检测到 %s 链路处于 GFW 阻断状态", strings.Join(parts, "/"))

	rules, err := e.getRulesCached()
	if err != nil {
		return
	}
	for _, rule := range rules {
		if !rule.Enabled || rule.TriggerType != model.HealTriggerGFWBlocked || !ruleMatchesServer(rule, srv) {
			continue
		}
		e.triggerRule(rule, srv, reason, false)
	}
}

// EvaluatePingLoss 在定时 Ping 发现丢包率高于阈值时评估自愈规则。
func (e *Engine) EvaluatePingLoss(srv *model.Server, taskName string, lossPct float64) {
	if e.repo == nil || e.executor == nil || srv == nil {
		return
	}
	rules, err := e.getRulesCached()
	if err != nil {
		return
	}
	for _, rule := range rules {
		if !rule.Enabled || rule.TriggerType != model.HealTriggerPingLossHigh || !ruleMatchesServer(rule, srv) {
			continue
		}
		if rule.Threshold > 0 && lossPct < rule.Threshold {
			continue
		}
		reason := fmt.Sprintf("Ping 任务「%s」近 10 分钟丢包率 %.1f%% >= 阈值 %.1f%%", taskName, lossPct, rule.Threshold)
		e.triggerRule(rule, srv, reason, false)
	}
}

// TestRule 允许用户手动触发一次规则演练或测试。
func (e *Engine) TestRule(ctx context.Context, ruleID, serverID string, forceDryRun bool) (*model.HealRun, error) {
	if e.repo == nil || e.executor == nil {
		return nil, fmt.Errorf("自动化引擎未初始化")
	}
	rule, err := e.repo.GetHealRule(ruleID)
	if err != nil || rule == nil {
		return nil, fmt.Errorf("自愈规则不存在")
	}
	srv, err := e.executor.GetServer(serverID)
	if err != nil || srv == nil {
		return nil, fmt.Errorf("目标主机不存在")
	}

	reason := "管理员手动触发规则演练测试"
	execMode := rule.ExecMode
	if forceDryRun {
		execMode = model.HealExecDryRun
	}
	ruleCopy := *rule
	ruleCopy.ExecMode = execMode
	ruleCopy.RiskLevel = model.RiskLevelForAction(ruleCopy.Action)

	if execMode == model.HealExecDryRun {
		run := e.recordDryRun(&ruleCopy, srv, reason)
		return run, nil
	}
	if execMode == model.HealExecConfirm {
		run, err := e.createPendingRun(&ruleCopy, srv, reason)
		return run, err
	}

	now := time.Now().UTC()
	run := &model.HealRun{
		RuleID:        ruleCopy.ID,
		RuleName:      ruleCopy.Name,
		ServerID:      srv.ID,
		ServerName:    srv.Name,
		TriggerType:   ruleCopy.TriggerType,
		TriggerReason: reason,
		Action:        ruleCopy.Action,
		RiskLevel:     ruleCopy.RiskLevel,
		ExecMode:      model.HealExecAuto,
		Status:        model.HealRunRunning,
		CreatedAt:     now,
	}
	if err := e.repo.CreateHealRun(run); err != nil {
		return nil, err
	}
	e.executeHealRunSync(ctx, &ruleCopy, srv, run)
	return run, nil
}

// ApproveHealRun 管理员批准待审批的自愈任务后执行。
func (e *Engine) ApproveHealRun(ctx context.Context, runID, operator string) (*model.HealRun, error) {
	if e.repo == nil || e.executor == nil {
		return nil, fmt.Errorf("自动化引擎未初始化")
	}
	run, err := e.repo.GetHealRun(runID)
	if err != nil || run == nil {
		return nil, fmt.Errorf("自愈记录不存在")
	}
	if run.Status != model.HealRunPendingApproval {
		return nil, fmt.Errorf("该自愈记录当前状态为 %s，无法审批执行", run.Status)
	}
	srv, err := e.executor.GetServer(run.ServerID)
	if err != nil || srv == nil {
		return nil, fmt.Errorf("目标主机已不存在")
	}
	rule, _ := e.repo.GetHealRule(run.RuleID)
	if rule == nil {
		rule = &model.HealRule{
			ID:        run.RuleID,
			Name:      run.RuleName,
			Action:    run.Action,
			RiskLevel: model.RiskLevelForAction(run.Action),
			Notify:    true,
		}
	}

	now := time.Now().UTC()
	if operator == "" {
		operator = "admin"
	}
	run.ApprovedBy = operator
	run.ApprovedAt = &now
	run.Status = model.HealRunRunning
	if err := e.repo.UpdateHealRun(run); err != nil {
		return nil, err
	}

	e.executeHealRunSync(ctx, rule, srv, run)
	return run, nil
}

// RejectHealRun 管理员拒绝待审批的自愈任务。
func (e *Engine) RejectHealRun(runID, operator string) (*model.HealRun, error) {
	if e.repo == nil {
		return nil, fmt.Errorf("自动化引擎未初始化")
	}
	run, err := e.repo.GetHealRun(runID)
	if err != nil || run == nil {
		return nil, fmt.Errorf("自愈记录不存在")
	}
	if run.Status != model.HealRunPendingApproval {
		return nil, fmt.Errorf("该自愈记录当前状态为 %s，无法拒绝", run.Status)
	}
	now := time.Now().UTC()
	if operator == "" {
		operator = "admin"
	}
	run.ApprovedBy = operator
	run.ApprovedAt = &now
	run.Status = model.HealRunRejected
	run.FinishedAt = &now
	run.Output = "管理员已拒绝此次自愈变更动作"
	if err := e.repo.UpdateHealRun(run); err != nil {
		return nil, err
	}
	return run, nil
}

func (e *Engine) triggerRule(rule *model.HealRule, srv *model.Server, reason string, bypassGuards bool) {
	key := rule.ID + ":" + srv.ID

	e.healMu.Lock()
	if _, busy := e.inFlight[key]; busy {
		e.healMu.Unlock()
		return
	}
	if !bypassGuards {
		cooldown := time.Duration(maxInt(rule.CooldownMin, 1)) * time.Minute
		if last, ok := e.lastTriggered[key]; ok && time.Since(last) < cooldown {
			e.healMu.Unlock()
			return
		}
	}
	e.inFlight[key] = struct{}{}
	e.healMu.Unlock()

	ruleCopy := *rule
	ruleCopy.RiskLevel = model.RiskLevelForAction(ruleCopy.Action)
	srvCopy := *srv

	go func() {
		defer func() {
			e.healMu.Lock()
			delete(e.inFlight, key)
			e.healMu.Unlock()
		}()

		if !bypassGuards {
			// 重启后通过数据库再次核对冷却期与每日执行上限熔断
			if latest, err := e.repo.GetLatestRunForRuleServer(ruleCopy.ID, srvCopy.ID); err == nil && latest != nil {
				cooldown := time.Duration(maxInt(ruleCopy.CooldownMin, 1)) * time.Minute
				if time.Since(latest.CreatedAt) < cooldown {
					e.healMu.Lock()
					e.lastTriggered[key] = latest.CreatedAt
					e.healMu.Unlock()
					return
				}
			}
			if ruleCopy.MaxDailyRuns > 0 {
				dayStart := time.Now().UTC().Truncate(24 * time.Hour)
				cnt, err := e.repo.CountTodayRunsForRuleServer(ruleCopy.ID, srvCopy.ID, dayStart)
				if err == nil && cnt >= ruleCopy.MaxDailyRuns {
					return
				}
			}
		}

		e.healMu.Lock()
		e.lastTriggered[key] = time.Now()
		e.healMu.Unlock()

		// 强制安全边界：变更级动作除非管理员明确配置 auto，否则一律走审批/演练
		execMode := ruleCopy.ExecMode
		if execMode == "" {
			if ruleCopy.RiskLevel == model.RiskLevelMutating {
				execMode = model.HealExecConfirm
			} else {
				execMode = model.HealExecAuto
			}
		}

		switch execMode {
		case model.HealExecDryRun:
			e.recordDryRun(&ruleCopy, &srvCopy, reason)
		case model.HealExecConfirm:
			_, _ = e.createPendingRun(&ruleCopy, &srvCopy, reason)
		default:
			now := time.Now().UTC()
			run := &model.HealRun{
				RuleID:        ruleCopy.ID,
				RuleName:      ruleCopy.Name,
				ServerID:      srvCopy.ID,
				ServerName:    srvCopy.Name,
				TriggerType:   ruleCopy.TriggerType,
				TriggerReason: reason,
				Action:        ruleCopy.Action,
				RiskLevel:     ruleCopy.RiskLevel,
				ExecMode:      model.HealExecAuto,
				Status:        model.HealRunRunning,
				CreatedAt:     now,
			}
			if err := e.repo.CreateHealRun(run); err != nil {
				log.Printf("[AutoHeal] 创建自愈审计记录失败: %v", err)
				return
			}
			_ = e.repo.UpdateHealRuleLastFired(ruleCopy.ID, now)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			e.executeHealRunSync(ctx, &ruleCopy, &srvCopy, run)
		}
	}()
}

func (e *Engine) recordDryRun(rule *model.HealRule, srv *model.Server, reason string) *model.HealRun {
	now := time.Now().UTC()
	run := &model.HealRun{
		RuleID:        rule.ID,
		RuleName:      rule.Name,
		ServerID:      srv.ID,
		ServerName:    srv.Name,
		TriggerType:   rule.TriggerType,
		TriggerReason: reason,
		Action:        rule.Action,
		RiskLevel:     rule.RiskLevel,
		ExecMode:      model.HealExecDryRun,
		Status:        model.HealRunDryRun,
		Output:        fmt.Sprintf("[Dry-Run 演练] 命中规则「%s」，计划执行动作 %s（未实际改动目标主机）", rule.Name, rule.Action),
		CreatedAt:     now,
		FinishedAt:    &now,
	}
	_ = e.repo.CreateHealRun(run)
	_ = e.repo.UpdateHealRuleLastFired(rule.ID, now)
	if rule.Notify {
		e.executor.SendNotification(context.Background(), model.NotificationPayload{
			Event:      model.EventHealTriggered,
			Title:      "🧪【自愈演练】" + rule.Name,
			Message:    fmt.Sprintf("节点「%s」触发条件：%s\n演练动作：%s（未实际执行）", srv.Name, reason, rule.Action),
			ServerID:   srv.ID,
			ServerName: srv.Name,
			ServerHost: srv.Host,
			Timestamp:  now.Unix(),
		})
	}
	return run
}

func (e *Engine) createPendingRun(rule *model.HealRule, srv *model.Server, reason string) (*model.HealRun, error) {
	hasPending, err := e.repo.HasPendingHealRun(rule.ID, srv.ID)
	if err == nil && hasPending {
		return nil, fmt.Errorf("该主机已存在同一规则的待审批自愈任务")
	}
	now := time.Now().UTC()
	run := &model.HealRun{
		RuleID:        rule.ID,
		RuleName:      rule.Name,
		ServerID:      srv.ID,
		ServerName:    srv.Name,
		TriggerType:   rule.TriggerType,
		TriggerReason: reason,
		Action:        rule.Action,
		RiskLevel:     rule.RiskLevel,
		ExecMode:      model.HealExecConfirm,
		Status:        model.HealRunPendingApproval,
		Output:        "已生成待审批任务，请管理员在「运维自动化 -> 自愈规则」中一键批准执行",
		CreatedAt:     now,
	}
	if err := e.repo.CreateHealRun(run); err != nil {
		return nil, err
	}
	_ = e.repo.UpdateHealRuleLastFired(rule.ID, now)
	if rule.Notify {
		e.executor.SendNotification(context.Background(), model.NotificationPayload{
			Event:      model.EventHealPending,
			Title:      "🛡️【自愈待审批】" + rule.Name,
			Message:    fmt.Sprintf("节点「%s」触发高危/变更自愈规则：%s\n待批准动作：%s\n请前往面板确认执行。", srv.Name, reason, rule.Action),
			ServerID:   srv.ID,
			ServerName: srv.Name,
			ServerHost: srv.Host,
			Details:    map[string]any{"heal_run_id": run.ID, "action": rule.Action},
			Timestamp:  now.Unix(),
		})
	}
	return run, nil
}

func (e *Engine) executeHealRunSync(ctx context.Context, rule *model.HealRule, srv *model.Server, run *model.HealRun) {
	start := time.Now()
	res, err := e.executor.ExecuteAction(ctx, srv, ActionRequest{
		Action:     rule.Action,
		ScriptID:   rule.ScriptID,
		Args:       rule.Args,
		TimeoutSec: 120,
		Reason:     run.TriggerReason,
	}, nil)

	finished := time.Now().UTC()
	run.DurationMs = time.Since(start).Milliseconds()
	run.FinishedAt = &finished
	if res != nil {
		run.Output = res.Output
		run.Error = res.Error
	}
	if err != nil || (res != nil && (res.ExitCode != 0 || res.Error != "")) {
		run.Status = model.HealRunFailed
		if err != nil && run.Error == "" {
			run.Error = err.Error()
		}
	} else {
		run.Status = model.HealRunSuccess
	}
	_ = e.repo.UpdateHealRun(run)

	if rule.Notify {
		icon := "✅"
		statusLabel := "自愈成功"
		if run.Status == model.HealRunFailed {
			icon = "❌"
			statusLabel = "自愈失败"
		}
		summary := run.Output
		if len([]rune(summary)) > 400 {
			summary = string([]rune(summary)[:400]) + "..."
		}
		if run.Error != "" {
			summary = strings.TrimSpace(summary + "\n错误: " + run.Error)
		}
		e.executor.SendNotification(context.Background(), model.NotificationPayload{
			Event:      model.EventHealExecuted,
			Title:      fmt.Sprintf("%s【%s】%s", icon, statusLabel, rule.Name),
			Message:    fmt.Sprintf("节点「%s」\n触发原因：%s\n执行动作：%s\n结果：%s", srv.Name, run.TriggerReason, rule.Action, summary),
			ServerID:   srv.ID,
			ServerName: srv.Name,
			ServerHost: srv.Host,
			Details:    map[string]any{"heal_run_id": run.ID, "status": run.Status, "duration_ms": run.DurationMs},
			Timestamp:  finished.Unix(),
		})
	}
}

func ruleMatchesServer(rule *model.HealRule, srv *model.Server) bool {
	if len(rule.ServerIDs) > 0 {
		matched := false
		for _, id := range rule.ServerIDs {
			if strings.TrimSpace(id) == srv.ID {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if len(rule.CountryCodes) > 0 {
		cc := strings.ToUpper(strings.TrimSpace(srv.CountryCode))
		matched := false
		for _, c := range rule.CountryCodes {
			if strings.ToUpper(strings.TrimSpace(c)) == cc && cc != "" {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
