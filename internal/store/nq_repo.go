package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"qy-dash/internal/model"
)

const maxNQRawOutputPersistBytes = 512 * 1024

// NQRepository manages persistent NodeQuality benchmark runs in SQLite.
type NQRepository struct {
	db *sql.DB
}

// NewNQRepository creates a new NQRepository.
func NewNQRepository(db *sql.DB) *NQRepository {
	return &NQRepository{db: db}
}

func truncateTailBytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	trimmed := s[len(s)-maxBytes:]
	if idx := strings.IndexByte(trimmed, '\n'); idx > 0 && idx < 4096 {
		trimmed = trimmed[idx+1:]
	}
	return "[... 已截断过长前置日志，保留末尾 512KB ...]\n" + trimmed
}

// Create inserts a newly started NodeQuality run.
func (r *NQRepository) Create(rec *model.NQTestResult) error {
	if r == nil || r.db == nil || rec == nil {
		return nil
	}
	optsJSON, err := json.Marshal(rec.Options)
	if err != nil {
		return fmt.Errorf("序列化 NQ 参数失败: %w", err)
	}
	if rec.StartedAt.IsZero() {
		rec.StartedAt = time.Now().UTC()
	}
	rawOut := truncateTailBytes(rec.RawOutput, maxNQRawOutputPersistBytes)
	_, err = r.db.Exec(`
		INSERT INTO nq_test_results (
			id, server_id, server_name, status, stage, options_json,
			report_url, raw_output, error, started_at, finished_at, duration_ms
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		rec.ID, rec.ServerID, rec.ServerName, rec.Status, rec.Stage, string(optsJSON),
		rec.ReportURL, rawOut, rec.Error, rec.StartedAt.UTC(), rec.FinishedAt, rec.DurationMs,
	)
	return err
}

// Update saves status, stage, report_url, raw_output, and timing fields of an NQ run.
func (r *NQRepository) Update(rec *model.NQTestResult) error {
	if r == nil || r.db == nil || rec == nil {
		return nil
	}
	rawOut := truncateTailBytes(rec.RawOutput, maxNQRawOutputPersistBytes)
	_, err := r.db.Exec(`
		UPDATE nq_test_results
		SET status = ?, stage = ?, report_url = ?, raw_output = ?, error = ?, finished_at = ?, duration_ms = ?
		WHERE id = ?
	`,
		rec.Status, rec.Stage, rec.ReportURL, rawOut, rec.Error, rec.FinishedAt, rec.DurationMs, rec.ID,
	)
	return err
}

// GetLatestByServerID returns the most recent NQ run for serverID, or nil if none exists.
func (r *NQRepository) GetLatestByServerID(serverID string) (*model.NQTestResult, error) {
	list, err := r.ListByServerID(serverID, 1)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// ListByServerID lists up to limit most recent NQ runs for a server.
func (r *NQRepository) ListByServerID(serverID string, limit int) ([]*model.NQTestResult, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	rows, err := r.db.Query(`
		SELECT id, server_id, server_name, status, stage, options_json,
		       report_url, raw_output, error, started_at, finished_at, duration_ms
		FROM nq_test_results
		WHERE server_id = ?
		ORDER BY started_at DESC
		LIMIT ?
	`, serverID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]*model.NQTestResult, 0)
	for rows.Next() {
		var (
			rec        model.NQTestResult
			optsRaw    string
			finishedAt sql.NullTime
		)
		if err := rows.Scan(
			&rec.ID, &rec.ServerID, &rec.ServerName, &rec.Status, &rec.Stage, &optsRaw,
			&rec.ReportURL, &rec.RawOutput, &rec.Error, &rec.StartedAt, &finishedAt, &rec.DurationMs,
		); err != nil {
			return nil, err
		}
		if finishedAt.Valid {
			t := finishedAt.Time
			rec.FinishedAt = &t
		}
		_ = json.Unmarshal([]byte(optsRaw), &rec.Options)
		rec.Options.Normalize()
		out = append(out, &rec)
	}
	return out, rows.Err()
}

// PruneOldByServerID retains at most keep newest NQ runs per server.
func (r *NQRepository) PruneOldByServerID(serverID string, keep int) error {
	if r == nil || r.db == nil || keep <= 0 {
		return nil
	}
	_, err := r.db.Exec(`
		DELETE FROM nq_test_results
		WHERE server_id = ? AND id NOT IN (
			SELECT id FROM nq_test_results
			WHERE server_id = ?
			ORDER BY started_at DESC
			LIMIT ?
		)
	`, serverID, serverID, keep)
	return err
}

// MarkOrphanedRunningFailed marks any running NQ records left behind by a prior server shutdown as failed.
func (r *NQRepository) MarkOrphanedRunningFailed() error {
	if r == nil || r.db == nil {
		return nil
	}
	now := time.Now().UTC()
	_, err := r.db.Exec(`
		UPDATE nq_test_results
		SET status = 'failed', stage = '服务重启中断', error = '面板服务重启导致任务中断', finished_at = ?
		WHERE status = 'running'
	`, now)
	return err
}
