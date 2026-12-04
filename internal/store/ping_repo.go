package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"qy-dash/internal/model"

	"github.com/google/uuid"
)

// PingRepository manages scheduled ping probe tasks and historical latency/loss records.
type PingRepository struct {
	db *sql.DB
}

func NewPingRepository(db *sql.DB) *PingRepository {
	return &PingRepository{db: db}
}

func (r *PingRepository) CreateTask(t *model.PingTask) error {
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	if t.IntervalSec < 10 {
		t.IntervalSec = 60
	}
	if t.TimeoutMs < 200 {
		t.TimeoutMs = 3000
	}
	if t.Type == "" {
		t.Type = model.PingTaskTCP
	}
	now := time.Now().UTC()
	t.CreatedAt = now
	t.UpdatedAt = now

	idsJSON, _ := json.Marshal(nonNilSlice(t.ServerIDs))
	enabledInt := 0
	if t.Enabled {
		enabledInt = 1
	}
	_, err := r.db.Exec(`
		INSERT INTO ping_tasks (id, name, type, target, interval_sec, timeout_ms, server_ids, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.Name, string(t.Type), t.Target, t.IntervalSec, t.TimeoutMs, string(idsJSON), enabledInt, t.CreatedAt, t.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("创建 Ping 任务失败: %w", err)
	}
	return nil
}

func (r *PingRepository) UpdateTask(t *model.PingTask) error {
	if t.IntervalSec < 10 {
		t.IntervalSec = 60
	}
	if t.TimeoutMs < 200 {
		t.TimeoutMs = 3000
	}
	if t.Type == "" {
		t.Type = model.PingTaskTCP
	}
	t.UpdatedAt = time.Now().UTC()
	idsJSON, _ := json.Marshal(nonNilSlice(t.ServerIDs))
	enabledInt := 0
	if t.Enabled {
		enabledInt = 1
	}
	_, err := r.db.Exec(`
		UPDATE ping_tasks
		SET name = ?, type = ?, target = ?, interval_sec = ?, timeout_ms = ?, server_ids = ?, enabled = ?, updated_at = ?
		WHERE id = ?`,
		t.Name, string(t.Type), t.Target, t.IntervalSec, t.TimeoutMs, string(idsJSON), enabledInt, t.UpdatedAt, t.ID,
	)
	if err != nil {
		return fmt.Errorf("更新 Ping 任务失败: %w", err)
	}
	return nil
}

func (r *PingRepository) DeleteTask(id string) error {
	_, err := r.db.Exec("DELETE FROM ping_tasks WHERE id = ?", id)
	return err
}

func (r *PingRepository) GetTask(id string) (*model.PingTask, error) {
	row := r.db.QueryRow(`
		SELECT id, name, type, target, interval_sec, timeout_ms, server_ids, enabled, created_at, updated_at
		FROM ping_tasks WHERE id = ?`, id)
	t, err := scanPingTask(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return t, err
}

func (r *PingRepository) ListTasks() ([]*model.PingTask, error) {
	rows, err := r.db.Query(`
		SELECT id, name, type, target, interval_sec, timeout_ms, server_ids, enabled, created_at, updated_at
		FROM ping_tasks ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("查询 Ping 任务列表失败: %w", err)
	}
	defer rows.Close()

	list := []*model.PingTask{}
	for rows.Next() {
		t, err := scanPingTask(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, nil
}

func scanPingTask(s interface{ Scan(...any) error }) (*model.PingTask, error) {
	var t model.PingTask
	var typ, idsJSON string
	var enabledInt int
	if err := s.Scan(&t.ID, &t.Name, &typ, &t.Target, &t.IntervalSec, &t.TimeoutMs, &idsJSON, &enabledInt, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, err
	}
	t.Type = model.PingTaskType(typ)
	t.Enabled = enabledInt != 0
	if idsJSON != "" {
		_ = json.Unmarshal([]byte(idsJSON), &t.ServerIDs)
	}
	if t.ServerIDs == nil {
		t.ServerIDs = []string{}
	}
	return &t, nil
}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// InsertRecords persists ping results in a single transaction.
func (r *PingRepository) InsertRecords(records []model.PingRecord) error {
	if len(records) == 0 {
		return nil
	}
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("开启 Ping 记录事务失败: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
		INSERT INTO ping_records (task_id, server_id, ts, latency_ms, success)
		SELECT ?, ?, ?, ?, ?
		WHERE EXISTS (SELECT 1 FROM ping_tasks WHERE id = ?)
		  AND EXISTS (SELECT 1 FROM servers WHERE id = ?)
		ON CONFLICT(task_id, server_id, ts) DO UPDATE SET
			latency_ms = excluded.latency_ms,
			success = excluded.success
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, rec := range records {
		if rec.TaskID == "" || rec.ServerID == "" || rec.Timestamp <= 0 {
			continue
		}
		succ := 0
		if rec.Success {
			succ = 1
		}
		if _, err := stmt.Exec(rec.TaskID, rec.ServerID, rec.Timestamp, rec.LatencyMs, succ, rec.TaskID, rec.ServerID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// QueryRecords retrieves ping records for a task (and optional serverID) within rangeStr, returning a summary.
// Wider ranges (bucket > 1) are downsampled into time buckets while computing exact summary stats from raw rows.
func (r *PingRepository) QueryRecords(task *model.PingTask, serverID, rangeStr string, now time.Time) (*model.PingTaskSummary, error) {
	dur, bucket := ParseHistoryRange(rangeStr)
	since := now.Add(-dur).Unix()

	sum := &model.PingTaskSummary{
		TaskID:   task.ID,
		TaskName: task.Name,
		Type:     task.Type,
		Target:   task.Target,
		LatestMs: -1,
		Records:  []model.PingRecord{},
	}

	if bucket <= 1 {
		var rows *sql.Rows
		var err error
		if serverID != "" {
			rows, err = r.db.Query(`
				SELECT task_id, server_id, ts, latency_ms, success
				FROM ping_records
				WHERE task_id = ? AND server_id = ? AND ts >= ?
				ORDER BY ts ASC`, task.ID, serverID, since)
		} else {
			rows, err = r.db.Query(`
				SELECT task_id, server_id, ts, latency_ms, success
				FROM ping_records
				WHERE task_id = ? AND ts >= ?
				ORDER BY ts ASC`, task.ID, since)
		}
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		var latencySum float64
		var okCount int
		for rows.Next() {
			var rec model.PingRecord
			var succInt int
			if err := rows.Scan(&rec.TaskID, &rec.ServerID, &rec.Timestamp, &rec.LatencyMs, &succInt); err != nil {
				return nil, err
			}
			rec.Success = succInt != 0
			sum.Records = append(sum.Records, rec)
			sum.TotalCount++
			if rec.Success && rec.LatencyMs >= 0 {
				okCount++
				latencySum += rec.LatencyMs
				if sum.MinLatencyMs == 0 || rec.LatencyMs < sum.MinLatencyMs {
					sum.MinLatencyMs = rec.LatencyMs
				}
				if rec.LatencyMs > sum.MaxLatencyMs {
					sum.MaxLatencyMs = rec.LatencyMs
				}
			} else {
				sum.FailCount++
			}
			sum.LatestMs = rec.LatencyMs
		}
		if okCount > 0 {
			sum.AvgLatencyMs = latencySum / float64(okCount)
		}
		if sum.TotalCount > 0 {
			sum.LossRate = float64(sum.FailCount) / float64(sum.TotalCount) * 100.0
		}
		return sum, rows.Err()
	}

	// Exact summary aggregation over raw rows for wide ranges
	whereClause := "WHERE task_id = ? AND ts >= ?"
	aggArgs := []any{task.ID, since}
	if serverID != "" {
		whereClause = "WHERE task_id = ? AND server_id = ? AND ts >= ?"
		aggArgs = []any{task.ID, serverID, since}
	}

	var totalCount, okCount int
	var avgMs, minMs, maxMs sql.NullFloat64
	err := r.db.QueryRow(`
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN success != 0 AND latency_ms >= 0 THEN 1 ELSE 0 END), 0),
		       AVG(CASE WHEN success != 0 AND latency_ms >= 0 THEN latency_ms END),
		       MIN(CASE WHEN success != 0 AND latency_ms >= 0 THEN latency_ms END),
		       MAX(CASE WHEN success != 0 AND latency_ms >= 0 THEN latency_ms END)
		FROM ping_records `+whereClause, aggArgs...).Scan(&totalCount, &okCount, &avgMs, &minMs, &maxMs)
	if err != nil {
		return nil, err
	}
	sum.TotalCount = totalCount
	sum.FailCount = totalCount - okCount
	if avgMs.Valid {
		sum.AvgLatencyMs = avgMs.Float64
	}
	if minMs.Valid {
		sum.MinLatencyMs = minMs.Float64
	}
	if maxMs.Valid {
		sum.MaxLatencyMs = maxMs.Float64
	}
	if sum.TotalCount > 0 {
		sum.LossRate = float64(sum.FailCount) / float64(sum.TotalCount) * 100.0
	}

	var latestMs float64
	if err := r.db.QueryRow(`
		SELECT latency_ms FROM ping_records `+whereClause+` ORDER BY ts DESC, id DESC LIMIT 1`, aggArgs...).Scan(&latestMs); err == nil {
		sum.LatestMs = latestMs
	}

	// Downsampled bucketed series for chart rendering
	bucketQuery := `
		SELECT (ts / ?) * ? AS bucket_ts,
		       COALESCE(AVG(CASE WHEN success != 0 AND latency_ms >= 0 THEN latency_ms END), -1),
		       MAX(CASE WHEN success != 0 THEN 1 ELSE 0 END)
		FROM ping_records ` + whereClause + `
		GROUP BY (ts / ?)
		ORDER BY bucket_ts ASC`
	bucketArgs := append([]any{bucket, bucket}, aggArgs...)
	bucketArgs = append(bucketArgs, bucket)

	bRows, err := r.db.Query(bucketQuery, bucketArgs...)
	if err != nil {
		return nil, err
	}
	defer bRows.Close()

	for bRows.Next() {
		var rec model.PingRecord
		var succInt int
		rec.TaskID = task.ID
		rec.ServerID = serverID
		if err := bRows.Scan(&rec.Timestamp, &rec.LatencyMs, &succInt); err != nil {
			return nil, err
		}
		rec.Success = succInt != 0
		sum.Records = append(sum.Records, rec)
	}
	return sum, bRows.Err()
}

// QueryServerSummaries returns ping task summaries for a given server across all tasks that have records or target this server.
func (r *PingRepository) QueryServerSummaries(serverID, rangeStr string, now time.Time) ([]*model.PingTaskSummary, error) {
	tasks, err := r.ListTasks()
	if err != nil {
		return nil, err
	}
	summaries := []*model.PingTaskSummary{}
	for _, t := range tasks {
		if !taskAppliesToServer(t, serverID) {
			continue
		}
		sum, err := r.QueryRecords(t, serverID, rangeStr, now)
		if err != nil {
			return nil, err
		}
		summaries = append(summaries, sum)
	}
	return summaries, nil
}

func taskAppliesToServer(t *model.PingTask, serverID string) bool {
	if len(t.ServerIDs) == 0 {
		return true
	}
	for _, id := range t.ServerIDs {
		if id == serverID {
			return true
		}
	}
	return false
}

func (r *PingRepository) PruneRecordsOlderThan(cutoffUnix int64) error {
	_, err := r.db.Exec("DELETE FROM ping_records WHERE ts < ?", cutoffUnix)
	return err
}

// RecentLossStats 返回指定任务和主机自 sinceUnix 以来的总 Ping 次数与失败次数。
func (r *PingRepository) RecentLossStats(taskID, serverID string, sinceUnix int64) (total int, failed int, err error) {
	err = r.db.QueryRow(`
		SELECT COUNT(*), COALESCE(SUM(CASE WHEN success = 0 THEN 1 ELSE 0 END), 0)
		FROM ping_records
		WHERE task_id = ? AND server_id = ? AND ts >= ?`,
		taskID, serverID, sinceUnix,
	).Scan(&total, &failed)
	return total, failed, err
}
