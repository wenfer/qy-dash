package model

import "time"

// 批量编排操作类型常量
const (
	FleetActionRunScript    = "run_script"
	FleetActionCleanDisk    = "clean_disk"
	FleetActionUpgradeAgent = "upgrade_agent"
	FleetActionRestartProxy = "restart_proxy"
	FleetActionGFWCheck     = "gfw_check"
)

// 批量任务执行状态
const (
	FleetStatusRunning = "running"
	FleetStatusSuccess = "success"
	FleetStatusPartial = "partial"
	FleetStatusFailed  = "failed"

	FleetItemPending = "pending"
	FleetItemRunning = "running"
	FleetItemSuccess = "success"
	FleetItemFailed  = "failed"
	FleetItemSkipped = "skipped"
)

// 自愈规则触发器类型
const (
	HealTriggerDiskHigh      = "disk_high"
	HealTriggerCPUHigh       = "cpu_high"
	HealTriggerMemHigh       = "mem_high"
	HealTriggerLoadHigh      = "load_high"
	HealTriggerProxyDown     = "proxy_down"
	HealTriggerServerOffline = "server_offline"
	HealTriggerServerOnline  = "server_online"
	HealTriggerGFWBlocked    = "gfw_blocked"
	HealTriggerPingLossHigh  = "ping_loss_high"
)

// 自愈动作与风险等级常量
const (
	HealActionCleanDisk         = "clean_disk"
	HealActionRestartProxy      = "restart_proxy"
	HealActionRunScript         = "run_script"
	HealActionCollectDiagNotify = "collect_diag_notify"
	HealActionDisableSubNode    = "disable_sub_node"
	HealActionStopProxy         = "stop_proxy"

	RiskLevelSafe     = "safe"
	RiskLevelMutating = "mutating"

	HealExecAuto    = "auto"
	HealExecConfirm = "confirm"
	HealExecDryRun  = "dry_run"

	HealRunPendingApproval = "pending_approval"
	HealRunRunning         = "running"
	HealRunSuccess         = "success"
	HealRunFailed          = "failed"
	HealRunDryRun          = "dry_run"
	HealRunRejected        = "rejected"
	HealRunSkipped         = "skipped"
)

// RiskLevelForAction 根据动作类型强制判定风险等级，防止前端伪造绕过分级控制。
func RiskLevelForAction(action string) string {
	switch action {
	case HealActionDisableSubNode, HealActionStopProxy:
		return RiskLevelMutating
	default:
		return RiskLevelSafe
	}
}

// IsValidFleetAction 检查批量操作类型是否合法。
func IsValidFleetAction(action string) bool {
	switch action {
	case FleetActionRunScript, FleetActionCleanDisk, FleetActionUpgradeAgent, FleetActionRestartProxy, FleetActionGFWCheck:
		return true
	default:
		return false
	}
}

// IsValidHealTrigger 检查自愈触发器类型是否合法。
func IsValidHealTrigger(trigger string) bool {
	switch trigger {
	case HealTriggerDiskHigh, HealTriggerCPUHigh, HealTriggerMemHigh, HealTriggerLoadHigh,
		HealTriggerProxyDown, HealTriggerServerOffline, HealTriggerServerOnline,
		HealTriggerGFWBlocked, HealTriggerPingLossHigh:
		return true
	default:
		return false
	}
}

// IsValidHealAction 检查自愈动作类型是否合法。
func IsValidHealAction(action string) bool {
	switch action {
	case HealActionCleanDisk, HealActionRestartProxy, HealActionRunScript,
		HealActionCollectDiagNotify, HealActionDisableSubNode, HealActionStopProxy:
		return true
	default:
		return false
	}
}

// FleetRunRequest 发起一次批量编排任务的请求参数。
type FleetRunRequest struct {
	Action       string   `json:"action"`
	ScriptID     string   `json:"script_id,omitempty"`
	Args         string   `json:"args,omitempty"`
	ServerIDs    []string `json:"server_ids,omitempty"`
	CountryCodes []string `json:"country_codes,omitempty"`
	OnlineOnly   bool     `json:"online_only"`
	Concurrency  int      `json:"concurrency"`
	TimeoutSec   int      `json:"timeout_sec"`
}

// FleetJob 表示一次批量运维编排任务汇总记录。
type FleetJob struct {
	ID            string         `json:"id"`
	TriggerSource string         `json:"trigger_source"` // manual | cron
	CronTaskID    string         `json:"cron_task_id,omitempty"`
	Action        string         `json:"action"`
	ScriptID      string         `json:"script_id,omitempty"`
	ScriptName    string         `json:"script_name,omitempty"`
	Args          string         `json:"args,omitempty"`
	TotalCount    int            `json:"total_count"`
	SuccessCount  int            `json:"success_count"`
	FailedCount   int            `json:"failed_count"`
	SkippedCount  int            `json:"skipped_count"`
	Concurrency   int            `json:"concurrency"`
	TimeoutSec    int            `json:"timeout_sec"`
	Status        string         `json:"status"`
	StartedAt     time.Time      `json:"started_at"`
	FinishedAt    *time.Time     `json:"finished_at,omitempty"`
	Items         []FleetJobItem `json:"items,omitempty"`
}

// FleetJobItem 表示批量任务中单台目标主机的执行明细。
type FleetJobItem struct {
	ID         string     `json:"id"`
	JobID      string     `json:"job_id"`
	ServerID   string     `json:"server_id"`
	ServerName string     `json:"server_name"`
	ServerHost string     `json:"server_host"`
	Channel    string     `json:"channel"`
	Status     string     `json:"status"`
	ExitCode   int        `json:"exit_code"`
	Output     string     `json:"output"`
	Error      string     `json:"error,omitempty"`
	DurationMs int64      `json:"duration_ms"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// OpsCronTask 表示一条周期性自动运维任务（Cron）。
type OpsCronTask struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Description     string     `json:"description"`
	CronExpr        string     `json:"cron_expr"`
	Action          string     `json:"action"`
	ScriptID        string     `json:"script_id,omitempty"`
	Args            string     `json:"args,omitempty"`
	ServerIDs       []string   `json:"server_ids"`
	CountryCodes    []string   `json:"country_codes"`
	OnlineOnly      bool       `json:"online_only"`
	TimeoutSec      int        `json:"timeout_sec"`
	Concurrency     int        `json:"concurrency"`
	Enabled         bool       `json:"enabled"`
	NotifyOnFailure bool       `json:"notify_on_failure"`
	NotifyOnSuccess bool       `json:"notify_on_success"`
	LastRunAt       *time.Time `json:"last_run_at,omitempty"`
	NextRunAt       *time.Time `json:"next_run_at,omitempty"`
	LastStatus      string     `json:"last_status"`
	LastSummary     string     `json:"last_summary,omitempty"`
	LastJobID       string     `json:"last_job_id,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// HealRule 表示一条事件驱动自愈联动规则（Playbook）。
type HealRule struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Description  string     `json:"description"`
	Enabled      bool       `json:"enabled"`
	TriggerType  string     `json:"trigger_type"`
	Threshold    float64    `json:"threshold"`
	DurationSec  int        `json:"duration_sec"`
	ServerIDs    []string   `json:"server_ids"`
	CountryCodes []string   `json:"country_codes"`
	Action       string     `json:"action"`
	ScriptID     string     `json:"script_id,omitempty"`
	Args         string     `json:"args,omitempty"`
	RiskLevel    string     `json:"risk_level"`
	ExecMode     string     `json:"exec_mode"` // auto | confirm | dry_run
	CooldownMin  int        `json:"cooldown_min"`
	MaxDailyRuns int        `json:"max_daily_runs"`
	Notify       bool       `json:"notify"`
	LastFiredAt  *time.Time `json:"last_fired_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// HealRun 表示一次自愈规则的触发、审批或执行记录。
type HealRun struct {
	ID            string     `json:"id"`
	RuleID        string     `json:"rule_id"`
	RuleName      string     `json:"rule_name"`
	ServerID      string     `json:"server_id"`
	ServerName    string     `json:"server_name"`
	TriggerType   string     `json:"trigger_type"`
	TriggerReason string     `json:"trigger_reason"`
	Action        string     `json:"action"`
	RiskLevel     string     `json:"risk_level"`
	ExecMode      string     `json:"exec_mode"`
	Status        string     `json:"status"`
	Output        string     `json:"output"`
	Error         string     `json:"error,omitempty"`
	DurationMs    int64      `json:"duration_ms"`
	ApprovedBy    string     `json:"approved_by,omitempty"`
	ApprovedAt    *time.Time `json:"approved_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
}

// AutomationSummary 汇总当前运维自动化与自愈引擎状态。
type AutomationSummary struct {
	PendingApprovals int `json:"pending_approvals"`
	EnabledRules     int `json:"enabled_rules"`
	TotalRules       int `json:"total_rules"`
	EnabledCronTasks int `json:"enabled_cron_tasks"`
	TotalCronTasks   int `json:"total_cron_tasks"`
	TodayHealRuns    int `json:"today_heal_runs"`
	TodayHealSuccess int `json:"today_heal_success"`
	TodayHealFailed  int `json:"today_heal_failed"`
}
