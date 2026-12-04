package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"qy-dash/internal/model"

	"github.com/google/uuid"
)

// AutomationRepository 管理批量运维任务、定时运维任务与自愈规则/审计记录。
type AutomationRepository struct {
	db *sql.DB
}

func NewAutomationRepository(db *sql.DB) *AutomationRepository {
	return &AutomationRepository{db: db}
}

func encodeStringSliceJSON(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeStringSliceJSON(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

// ============================================================
// Fleet Jobs & Items
// ============================================================

func (r *AutomationRepository) CreateFleetJob(job *model.FleetJob) error {
	if job.ID == "" {
		job.ID = uuid.NewString()
	}
	if job.StartedAt.IsZero() {
		job.StartedAt = time.Now().UTC()
	}
	if job.Status == "" {
		job.Status = model.FleetStatusRunning
	}
	if job.TriggerSource == "" {
		job.TriggerSource = "manual"
	}
	_, err := r.db.Exec(`
		INSERT INTO fleet_jobs (
			id, trigger_source, cron_task_id, action, script_id, script_name, args,
			total_count, success_count, failed_count, skipped_count,
			concurrency, timeout_sec, status, started_at, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		job.ID, job.TriggerSource, job.CronTaskID, job.Action, job.ScriptID, job.ScriptName, job.Args,
		job.TotalCount, job.SuccessCount, job.FailedCount, job.SkippedCount,
		job.Concurrency, job.TimeoutSec, job.Status, job.StartedAt, job.FinishedAt,
	)
	if err != nil {
		return fmt.Errorf("创建批量编排任务失败: %w", err)
	}
	return nil
}

func (r *AutomationRepository) UpdateFleetJobSummary(job *model.FleetJob) error {
	_, err := r.db.Exec(`
		UPDATE fleet_jobs
		SET total_count = ?, success_count = ?, failed_count = ?, skipped_count = ?, status = ?, finished_at = ?
		WHERE id = ?`,
		job.TotalCount, job.SuccessCount, job.FailedCount, job.SkippedCount, job.Status, job.FinishedAt, job.ID,
	)
	if err != nil {
		return fmt.Errorf("更新批量编排任务汇总失败: %w", err)
	}
	return nil
}

func (r *AutomationRepository) CreateFleetJobItem(item *model.FleetJobItem) error {
	if item.ID == "" {
		item.ID = uuid.NewString()
	}
	if item.Status == "" {
		item.Status = model.FleetItemPending
	}
	_, err := r.db.Exec(`
		INSERT INTO fleet_job_items (
			id, job_id, server_id, server_name, server_host, channel,
			status, exit_code, output, error, duration_ms, started_at, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.JobID, item.ServerID, item.ServerName, item.ServerHost, item.Channel,
		item.Status, item.ExitCode, item.Output, item.Error, item.DurationMs, item.StartedAt, item.FinishedAt,
	)
	if err != nil {
		return fmt.Errorf("创建批量任务节点明细失败: %w", err)
	}
	return nil
}

func (r *AutomationRepository) UpdateFleetJobItem(item *model.FleetJobItem) error {
	_, err := r.db.Exec(`
		UPDATE fleet_job_items
		SET channel = ?, status = ?, exit_code = ?, output = ?, error = ?,
		    duration_ms = ?, started_at = ?, finished_at = ?
		WHERE id = ?`,
		item.Channel, item.Status, item.ExitCode, item.Output, item.Error,
		item.DurationMs, item.StartedAt, item.FinishedAt, item.ID,
	)
	if err != nil {
		return fmt.Errorf("更新批量任务节点明细失败: %w", err)
	}
	return nil
}

func (r *AutomationRepository) ListFleetJobs(limit int) ([]*model.FleetJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.Query(`
		SELECT id, trigger_source, cron_task_id, action, script_id, script_name, args,
		       total_count, success_count, failed_count, skipped_count,
		       concurrency, timeout_sec, status, started_at, finished_at
		FROM fleet_jobs
		ORDER BY started_at DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("查询批量编排任务失败: %w", err)
	}
	defer rows.Close()

	list := []*model.FleetJob{}
	for rows.Next() {
		job, err := scanFleetJob(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, job)
	}
	return list, nil
}

func (r *AutomationRepository) GetFleetJobWithItems(jobID string) (*model.FleetJob, error) {
	row := r.db.QueryRow(`
		SELECT id, trigger_source, cron_task_id, action, script_id, script_name, args,
		       total_count, success_count, failed_count, skipped_count,
		       concurrency, timeout_sec, status, started_at, finished_at
		FROM fleet_jobs WHERE id = ?`, jobID)
	job, err := scanFleetJob(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询批量任务详情失败: %w", err)
	}

	rows, err := r.db.Query(`
		SELECT id, job_id, server_id, server_name, server_host, channel,
		       status, exit_code, output, error, duration_ms, started_at, finished_at
		FROM fleet_job_items
		WHERE job_id = ?
		ORDER BY server_name ASC, id ASC`, jobID)
	if err != nil {
		return nil, fmt.Errorf("查询批量任务明细失败: %w", err)
	}
	defer rows.Close()

	job.Items = []model.FleetJobItem{}
	for rows.Next() {
		var item model.FleetJobItem
		var startedAt, finishedAt sql.NullTime
		if err := rows.Scan(
			&item.ID, &item.JobID, &item.ServerID, &item.ServerName, &item.ServerHost, &item.Channel,
			&item.Status, &item.ExitCode, &item.Output, &item.Error, &item.DurationMs, &startedAt, &finishedAt,
		); err != nil {
			return nil, err
		}
		if startedAt.Valid {
			t := startedAt.Time
			item.StartedAt = &t
		}
		if finishedAt.Valid {
			t := finishedAt.Time
			item.FinishedAt = &t
		}
		job.Items = append(job.Items, item)
	}
	return job, nil
}

func (r *AutomationRepository) PruneFleetJobs(keep int) error {
	if keep <= 0 {
		keep = 200
	}
	_, err := r.db.Exec(`
		DELETE FROM fleet_jobs
		WHERE id NOT IN (SELECT id FROM fleet_jobs ORDER BY started_at DESC LIMIT ?)`, keep)
	return err
}

func scanFleetJob(s interface{ Scan(...any) error }) (*model.FleetJob, error) {
	var job model.FleetJob
	var finishedAt sql.NullTime
	if err := s.Scan(
		&job.ID, &job.TriggerSource, &job.CronTaskID, &job.Action, &job.ScriptID, &job.ScriptName, &job.Args,
		&job.TotalCount, &job.SuccessCount, &job.FailedCount, &job.SkippedCount,
		&job.Concurrency, &job.TimeoutSec, &job.Status, &job.StartedAt, &finishedAt,
	); err != nil {
		return nil, err
	}
	if finishedAt.Valid {
		t := finishedAt.Time
		job.FinishedAt = &t
	}
	return &job, nil
}

// ============================================================
// Ops Cron Tasks
// ============================================================

func (r *AutomationRepository) ListCronTasks() ([]*model.OpsCronTask, error) {
	rows, err := r.db.Query(`
		SELECT id, name, description, cron_expr, action, script_id, args,
		       server_ids, country_codes, online_only, timeout_sec, concurrency,
		       enabled, notify_on_failure, notify_on_success,
		       last_run_at, next_run_at, last_status, last_summary, last_job_id,
		       created_at, updated_at
		FROM ops_cron_tasks
		ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("查询定时任务列表失败: %w", err)
	}
	defer rows.Close()

	list := []*model.OpsCronTask{}
	for rows.Next() {
		t, err := scanCronTask(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, nil
}

func (r *AutomationRepository) GetCronTask(id string) (*model.OpsCronTask, error) {
	row := r.db.QueryRow(`
		SELECT id, name, description, cron_expr, action, script_id, args,
		       server_ids, country_codes, online_only, timeout_sec, concurrency,
		       enabled, notify_on_failure, notify_on_success,
		       last_run_at, next_run_at, last_status, last_summary, last_job_id,
		       created_at, updated_at
		FROM ops_cron_tasks WHERE id = ?`, id)
	t, err := scanCronTask(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return t, err
}

func (r *AutomationRepository) CreateCronTask(t *model.OpsCronTask) error {
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	t.CreatedAt = now
	t.UpdatedAt = now
	if t.TimeoutSec <= 0 {
		t.TimeoutSec = 120
	}
	if t.Concurrency <= 0 {
		t.Concurrency = 5
	}
	if t.LastStatus == "" {
		t.LastStatus = "never"
	}
	_, err := r.db.Exec(`
		INSERT INTO ops_cron_tasks (
			id, name, description, cron_expr, action, script_id, args,
			server_ids, country_codes, online_only, timeout_sec, concurrency,
			enabled, notify_on_failure, notify_on_success,
			last_run_at, next_run_at, last_status, last_summary, last_job_id,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.Name, t.Description, t.CronExpr, t.Action, t.ScriptID, t.Args,
		encodeStringSliceJSON(t.ServerIDs), encodeStringSliceJSON(t.CountryCodes),
		boolToInt(t.OnlineOnly), t.TimeoutSec, t.Concurrency,
		boolToInt(t.Enabled), boolToInt(t.NotifyOnFailure), boolToInt(t.NotifyOnSuccess),
		t.LastRunAt, t.NextRunAt, t.LastStatus, t.LastSummary, t.LastJobID,
		t.CreatedAt, t.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("创建定时任务失败: %w", err)
	}
	return nil
}

func (r *AutomationRepository) UpdateCronTask(t *model.OpsCronTask) error {
	t.UpdatedAt = time.Now().UTC()
	if t.TimeoutSec <= 0 {
		t.TimeoutSec = 120
	}
	if t.Concurrency <= 0 {
		t.Concurrency = 5
	}
	_, err := r.db.Exec(`
		UPDATE ops_cron_tasks
		SET name = ?, description = ?, cron_expr = ?, action = ?, script_id = ?, args = ?,
		    server_ids = ?, country_codes = ?, online_only = ?, timeout_sec = ?, concurrency = ?,
		    enabled = ?, notify_on_failure = ?, notify_on_success = ?, next_run_at = ?, updated_at = ?
		WHERE id = ?`,
		t.Name, t.Description, t.CronExpr, t.Action, t.ScriptID, t.Args,
		encodeStringSliceJSON(t.ServerIDs), encodeStringSliceJSON(t.CountryCodes),
		boolToInt(t.OnlineOnly), t.TimeoutSec, t.Concurrency,
		boolToInt(t.Enabled), boolToInt(t.NotifyOnFailure), boolToInt(t.NotifyOnSuccess),
		t.NextRunAt, t.UpdatedAt, t.ID,
	)
	if err != nil {
		return fmt.Errorf("更新定时任务失败: %w", err)
	}
	return nil
}

func (r *AutomationRepository) UpdateCronTaskRunState(id string, lastRunAt time.Time, nextRunAt *time.Time, lastStatus, lastSummary, lastJobID string) error {
	_, err := r.db.Exec(`
		UPDATE ops_cron_tasks
		SET last_run_at = ?, next_run_at = ?, last_status = ?, last_summary = ?, last_job_id = ?, updated_at = ?
		WHERE id = ?`,
		lastRunAt, nextRunAt, lastStatus, lastSummary, lastJobID, time.Now().UTC(), id,
	)
	return err
}

func (r *AutomationRepository) DeleteCronTask(id string) error {
	_, err := r.db.Exec("DELETE FROM ops_cron_tasks WHERE id = ?", id)
	return err
}

func scanCronTask(s interface{ Scan(...any) error }) (*model.OpsCronTask, error) {
	var t model.OpsCronTask
	var serverIDsJSON, countryCodesJSON string
	var onlineOnly, enabled, notifyFailure, notifySuccess int
	var lastRunAt, nextRunAt sql.NullTime
	if err := s.Scan(
		&t.ID, &t.Name, &t.Description, &t.CronExpr, &t.Action, &t.ScriptID, &t.Args,
		&serverIDsJSON, &countryCodesJSON, &onlineOnly, &t.TimeoutSec, &t.Concurrency,
		&enabled, &notifyFailure, &notifySuccess,
		&lastRunAt, &nextRunAt, &t.LastStatus, &t.LastSummary, &t.LastJobID,
		&t.CreatedAt, &t.UpdatedAt,
	); err != nil {
		return nil, err
	}
	t.ServerIDs = decodeStringSliceJSON(serverIDsJSON)
	t.CountryCodes = decodeStringSliceJSON(countryCodesJSON)
	t.OnlineOnly = onlineOnly != 0
	t.Enabled = enabled != 0
	t.NotifyOnFailure = notifyFailure != 0
	t.NotifyOnSuccess = notifySuccess != 0
	if lastRunAt.Valid {
		v := lastRunAt.Time
		t.LastRunAt = &v
	}
	if nextRunAt.Valid {
		v := nextRunAt.Time
		t.NextRunAt = &v
	}
	return &t, nil
}

// ============================================================
// Heal Rules & Runs
// ============================================================

func (r *AutomationRepository) ListHealRules() ([]*model.HealRule, error) {
	rows, err := r.db.Query(`
		SELECT id, name, description, enabled, trigger_type, threshold, duration_sec,
		       server_ids, country_codes, action, script_id, args, risk_level, exec_mode,
		       cooldown_min, max_daily_runs, notify, last_fired_at, created_at, updated_at
		FROM heal_rules
		ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("查询自愈规则失败: %w", err)
	}
	defer rows.Close()

	list := []*model.HealRule{}
	for rows.Next() {
		rule, err := scanHealRule(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, rule)
	}
	return list, nil
}

func (r *AutomationRepository) GetHealRule(id string) (*model.HealRule, error) {
	row := r.db.QueryRow(`
		SELECT id, name, description, enabled, trigger_type, threshold, duration_sec,
		       server_ids, country_codes, action, script_id, args, risk_level, exec_mode,
		       cooldown_min, max_daily_runs, notify, last_fired_at, created_at, updated_at
		FROM heal_rules WHERE id = ?`, id)
	rule, err := scanHealRule(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return rule, err
}

func (r *AutomationRepository) CreateHealRule(rule *model.HealRule) error {
	if rule.ID == "" {
		rule.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	rule.CreatedAt = now
	rule.UpdatedAt = now
	rule.RiskLevel = model.RiskLevelForAction(rule.Action)
	if rule.ExecMode == "" {
		if rule.RiskLevel == model.RiskLevelMutating {
			rule.ExecMode = model.HealExecConfirm
		} else {
			rule.ExecMode = model.HealExecAuto
		}
	}
	if rule.CooldownMin <= 0 {
		rule.CooldownMin = 30
	}
	if rule.MaxDailyRuns <= 0 {
		rule.MaxDailyRuns = 3
	}
	_, err := r.db.Exec(`
		INSERT INTO heal_rules (
			id, name, description, enabled, trigger_type, threshold, duration_sec,
			server_ids, country_codes, action, script_id, args, risk_level, exec_mode,
			cooldown_min, max_daily_runs, notify, last_fired_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rule.ID, rule.Name, rule.Description, boolToInt(rule.Enabled), rule.TriggerType, rule.Threshold, rule.DurationSec,
		encodeStringSliceJSON(rule.ServerIDs), encodeStringSliceJSON(rule.CountryCodes),
		rule.Action, rule.ScriptID, rule.Args, rule.RiskLevel, rule.ExecMode,
		rule.CooldownMin, rule.MaxDailyRuns, boolToInt(rule.Notify), rule.LastFiredAt, rule.CreatedAt, rule.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("创建自愈规则失败: %w", err)
	}
	return nil
}

func (r *AutomationRepository) UpdateHealRule(rule *model.HealRule) error {
	rule.UpdatedAt = time.Now().UTC()
	rule.RiskLevel = model.RiskLevelForAction(rule.Action)
	if rule.CooldownMin <= 0 {
		rule.CooldownMin = 30
	}
	if rule.MaxDailyRuns <= 0 {
		rule.MaxDailyRuns = 3
	}
	_, err := r.db.Exec(`
		UPDATE heal_rules
		SET name = ?, description = ?, enabled = ?, trigger_type = ?, threshold = ?, duration_sec = ?,
		    server_ids = ?, country_codes = ?, action = ?, script_id = ?, args = ?, risk_level = ?, exec_mode = ?,
		    cooldown_min = ?, max_daily_runs = ?, notify = ?, updated_at = ?
		WHERE id = ?`,
		rule.Name, rule.Description, boolToInt(rule.Enabled), rule.TriggerType, rule.Threshold, rule.DurationSec,
		encodeStringSliceJSON(rule.ServerIDs), encodeStringSliceJSON(rule.CountryCodes),
		rule.Action, rule.ScriptID, rule.Args, rule.RiskLevel, rule.ExecMode,
		rule.CooldownMin, rule.MaxDailyRuns, boolToInt(rule.Notify), rule.UpdatedAt, rule.ID,
	)
	if err != nil {
		return fmt.Errorf("更新自愈规则失败: %w", err)
	}
	return nil
}

func (r *AutomationRepository) UpdateHealRuleLastFired(id string, firedAt time.Time) error {
	_, err := r.db.Exec(`UPDATE heal_rules SET last_fired_at = ?, updated_at = ? WHERE id = ?`, firedAt, firedAt, id)
	return err
}

func (r *AutomationRepository) DeleteHealRule(id string) error {
	_, err := r.db.Exec("DELETE FROM heal_rules WHERE id = ?", id)
	return err
}

func scanHealRule(s interface{ Scan(...any) error }) (*model.HealRule, error) {
	var rule model.HealRule
	var serverIDsJSON, countryCodesJSON string
	var enabledInt, notifyInt int
	var lastFired sql.NullTime
	if err := s.Scan(
		&rule.ID, &rule.Name, &rule.Description, &enabledInt, &rule.TriggerType, &rule.Threshold, &rule.DurationSec,
		&serverIDsJSON, &countryCodesJSON, &rule.Action, &rule.ScriptID, &rule.Args, &rule.RiskLevel, &rule.ExecMode,
		&rule.CooldownMin, &rule.MaxDailyRuns, &notifyInt, &lastFired, &rule.CreatedAt, &rule.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rule.Enabled = enabledInt != 0
	rule.Notify = notifyInt != 0
	rule.ServerIDs = decodeStringSliceJSON(serverIDsJSON)
	rule.CountryCodes = decodeStringSliceJSON(countryCodesJSON)
	if lastFired.Valid {
		v := lastFired.Time
		rule.LastFiredAt = &v
	}
	return &rule, nil
}

func (r *AutomationRepository) CreateHealRun(run *model.HealRun) error {
	if run.ID == "" {
		run.ID = uuid.NewString()
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = time.Now().UTC()
	}
	_, err := r.db.Exec(`
		INSERT INTO heal_runs (
			id, rule_id, rule_name, server_id, server_name, trigger_type, trigger_reason,
			action, risk_level, exec_mode, status, output, error, duration_ms,
			approved_by, approved_at, created_at, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.RuleID, run.RuleName, run.ServerID, run.ServerName, run.TriggerType, run.TriggerReason,
		run.Action, run.RiskLevel, run.ExecMode, run.Status, run.Output, run.Error, run.DurationMs,
		run.ApprovedBy, run.ApprovedAt, run.CreatedAt, run.FinishedAt,
	)
	if err != nil {
		return fmt.Errorf("记录自愈执行日志失败: %w", err)
	}
	return nil
}

func (r *AutomationRepository) UpdateHealRun(run *model.HealRun) error {
	_, err := r.db.Exec(`
		UPDATE heal_runs
		SET status = ?, output = ?, error = ?, duration_ms = ?,
		    approved_by = ?, approved_at = ?, finished_at = ?
		WHERE id = ?`,
		run.Status, run.Output, run.Error, run.DurationMs,
		run.ApprovedBy, run.ApprovedAt, run.FinishedAt, run.ID,
	)
	if err != nil {
		return fmt.Errorf("更新自愈执行日志失败: %w", err)
	}
	return nil
}

func (r *AutomationRepository) GetHealRun(id string) (*model.HealRun, error) {
	row := r.db.QueryRow(`
		SELECT id, rule_id, rule_name, server_id, server_name, trigger_type, trigger_reason,
		       action, risk_level, exec_mode, status, output, error, duration_ms,
		       approved_by, approved_at, created_at, finished_at
		FROM heal_runs WHERE id = ?`, id)
	run, err := scanHealRun(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return run, err
}

func (r *AutomationRepository) ListHealRuns(status, ruleID, serverID string, limit int) ([]*model.HealRun, error) {
	if limit <= 0 || limit > 300 {
		limit = 100
	}
	var conds []string
	var args []any
	if strings.TrimSpace(status) != "" {
		conds = append(conds, "status = ?")
		args = append(args, strings.TrimSpace(status))
	}
	if strings.TrimSpace(ruleID) != "" {
		conds = append(conds, "rule_id = ?")
		args = append(args, strings.TrimSpace(ruleID))
	}
	if strings.TrimSpace(serverID) != "" {
		conds = append(conds, "server_id = ?")
		args = append(args, strings.TrimSpace(serverID))
	}
	query := `
		SELECT id, rule_id, rule_name, server_id, server_name, trigger_type, trigger_reason,
		       action, risk_level, exec_mode, status, output, error, duration_ms,
		       approved_by, approved_at, created_at, finished_at
		FROM heal_runs`
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += " ORDER BY created_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询自愈审计记录失败: %w", err)
	}
	defer rows.Close()

	list := []*model.HealRun{}
	for rows.Next() {
		run, err := scanHealRun(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, run)
	}
	return list, nil
}

func (r *AutomationRepository) CountPendingHealRuns() (int, error) {
	var cnt int
	err := r.db.QueryRow(`SELECT COUNT(*) FROM heal_runs WHERE status = ?`, model.HealRunPendingApproval).Scan(&cnt)
	return cnt, err
}

func (r *AutomationRepository) HasPendingHealRun(ruleID, serverID string) (bool, error) {
	var cnt int
	err := r.db.QueryRow(`
		SELECT COUNT(*) FROM heal_runs
		WHERE rule_id = ? AND server_id = ? AND status = ?`,
		ruleID, serverID, model.HealRunPendingApproval,
	).Scan(&cnt)
	return cnt > 0, err
}

func (r *AutomationRepository) CountTodayRunsForRuleServer(ruleID, serverID string, since time.Time) (int, error) {
	var cnt int
	err := r.db.QueryRow(`
		SELECT COUNT(*) FROM heal_runs
		WHERE rule_id = ? AND server_id = ? AND created_at >= ?
		  AND status IN (?, ?, ?, ?)`,
		ruleID, serverID, since,
		model.HealRunRunning, model.HealRunSuccess, model.HealRunFailed, model.HealRunPendingApproval,
	).Scan(&cnt)
	return cnt, err
}

func (r *AutomationRepository) GetLatestRunForRuleServer(ruleID, serverID string) (*model.HealRun, error) {
	row := r.db.QueryRow(`
		SELECT id, rule_id, rule_name, server_id, server_name, trigger_type, trigger_reason,
		       action, risk_level, exec_mode, status, output, error, duration_ms,
		       approved_by, approved_at, created_at, finished_at
		FROM heal_runs
		WHERE rule_id = ? AND server_id = ? AND status != ?
		ORDER BY created_at DESC
		LIMIT 1`,
		ruleID, serverID, model.HealRunSkipped,
	)
	run, err := scanHealRun(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return run, err
}

func (r *AutomationRepository) CountTodayHealStats(since time.Time) (total int, success int, failed int, err error) {
	err = r.db.QueryRow(`
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0)
		FROM heal_runs
		WHERE created_at >= ?`,
		model.HealRunSuccess, model.HealRunFailed, since,
	).Scan(&total, &success, &failed)
	return total, success, failed, err
}

func (r *AutomationRepository) PruneHealRuns(keep int) error {
	if keep <= 0 {
		keep = 500
	}
	_, err := r.db.Exec(`
		DELETE FROM heal_runs
		WHERE id NOT IN (SELECT id FROM heal_runs ORDER BY created_at DESC LIMIT ?)`, keep)
	return err
}

func scanHealRun(s interface{ Scan(...any) error }) (*model.HealRun, error) {
	var run model.HealRun
	var approvedAt, finishedAt sql.NullTime
	if err := s.Scan(
		&run.ID, &run.RuleID, &run.RuleName, &run.ServerID, &run.ServerName, &run.TriggerType, &run.TriggerReason,
		&run.Action, &run.RiskLevel, &run.ExecMode, &run.Status, &run.Output, &run.Error, &run.DurationMs,
		&run.ApprovedBy, &approvedAt, &run.CreatedAt, &finishedAt,
	); err != nil {
		return nil, err
	}
	if approvedAt.Valid {
		v := approvedAt.Time
		run.ApprovedAt = &v
	}
	if finishedAt.Valid {
		v := finishedAt.Time
		run.FinishedAt = &v
	}
	return &run, nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
