package store

import (
	"database/sql"
	"fmt"
	"time"

	"qy-dash/internal/model"
)

// MetricsRepository manages persisted historical time-series server metrics.
type MetricsRepository struct {
	db *sql.DB
}

func NewMetricsRepository(db *sql.DB) *MetricsRepository {
	return &MetricsRepository{db: db}
}

// InsertBatch persists multiple time-series samples inside a single transaction.
func (r *MetricsRepository) InsertBatch(samples []*model.MetricSample) error {
	if len(samples) == 0 {
		return nil
	}
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("开启历史指标写入事务失败: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
		INSERT INTO server_metrics_history (
			server_id, ts, cpu_percent, mem_percent, disk_percent, load_1,
			net_up_speed, net_down_speed, tcp_conn_count, ping_latency_ms,
			gpu_usage, gpu_mem_percent, cpu_temp
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(server_id, ts) DO UPDATE SET
			cpu_percent = excluded.cpu_percent,
			mem_percent = excluded.mem_percent,
			disk_percent = excluded.disk_percent,
			load_1 = excluded.load_1,
			net_up_speed = excluded.net_up_speed,
			net_down_speed = excluded.net_down_speed,
			tcp_conn_count = excluded.tcp_conn_count,
			ping_latency_ms = excluded.ping_latency_ms,
			gpu_usage = excluded.gpu_usage,
			gpu_mem_percent = excluded.gpu_mem_percent,
			cpu_temp = excluded.cpu_temp
	`)
	if err != nil {
		return fmt.Errorf("预编译历史指标插入语句失败: %w", err)
	}
	defer stmt.Close()

	for _, s := range samples {
		if s == nil || s.ServerID == "" || s.Timestamp <= 0 {
			continue
		}
		if _, err := stmt.Exec(
			s.ServerID, s.Timestamp, s.CPUPercent, s.MemPercent, s.DiskPercent, s.Load1,
			s.NetUploadSpeed, s.NetDownloadSpeed, s.TCPConnCount, s.PingLatencyMs,
			s.GPUUsage, s.GPUMemPercent, s.CPUTemp,
		); err != nil {
			return fmt.Errorf("写入历史指标样本失败: %w", err)
		}
	}
	return tx.Commit()
}

// ParseHistoryRange maps range string ("1h", "24h", "7d", "30d") to duration and bucket seconds.
func ParseHistoryRange(rangeStr string) (duration time.Duration, bucketSec int64) {
	switch rangeStr {
	case "1h", "":
		return time.Hour, 0 // raw points (30s-60s)
	case "6h":
		return 6 * time.Hour, 120
	case "24h", "1d":
		return 24 * time.Hour, 300
	case "7d":
		return 7 * 24 * time.Hour, 3600
	case "30d":
		return 30 * 24 * time.Hour, 14400
	default:
		return time.Hour, 0
	}
}

// QueryHistory retrieves time-series metrics for a server over the requested range,
// downsampling with time buckets for wider ranges.
func (r *MetricsRepository) QueryHistory(serverID, rangeStr string, now time.Time) ([]*model.MetricSample, error) {
	dur, bucket := ParseHistoryRange(rangeStr)
	since := now.Add(-dur).Unix()

	var query string
	var args []any
	if bucket <= 1 {
		query = `
			SELECT ts, cpu_percent, mem_percent, disk_percent, load_1,
			       net_up_speed, net_down_speed, tcp_conn_count, ping_latency_ms,
			       gpu_usage, gpu_mem_percent, cpu_temp
			FROM server_metrics_history
			WHERE server_id = ? AND ts >= ?
			ORDER BY ts ASC
		`
		args = []any{serverID, since}
	} else {
		query = `
			SELECT (ts / ?) * ? AS bucket_ts,
			       AVG(cpu_percent), AVG(mem_percent), AVG(disk_percent), AVG(load_1),
			       CAST(AVG(net_up_speed) AS INTEGER), CAST(AVG(net_down_speed) AS INTEGER),
			       CAST(AVG(tcp_conn_count) AS INTEGER),
			       COALESCE(CAST(AVG(CASE WHEN ping_latency_ms >= 0 THEN ping_latency_ms END) AS INTEGER), -1),
			       AVG(gpu_usage), AVG(gpu_mem_percent), AVG(cpu_temp)
			FROM server_metrics_history
			WHERE server_id = ? AND ts >= ?
			GROUP BY (ts / ?)
			ORDER BY bucket_ts ASC
		`
		args = []any{bucket, bucket, serverID, since, bucket}
	}

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询历史指标失败: %w", err)
	}
	defer rows.Close()

	list := []*model.MetricSample{}
	for rows.Next() {
		var m model.MetricSample
		m.ServerID = serverID
		if err := rows.Scan(
			&m.Timestamp, &m.CPUPercent, &m.MemPercent, &m.DiskPercent, &m.Load1,
			&m.NetUploadSpeed, &m.NetDownloadSpeed, &m.TCPConnCount, &m.PingLatencyMs,
			&m.GPUUsage, &m.GPUMemPercent, &m.CPUTemp,
		); err != nil {
			return nil, fmt.Errorf("解析历史指标行失败: %w", err)
		}
		list = append(list, &m)
	}
	return list, nil
}

// PruneOlderThan deletes samples older than cutoffUnix.
func (r *MetricsRepository) PruneOlderThan(cutoffUnix int64) error {
	_, err := r.db.Exec("DELETE FROM server_metrics_history WHERE ts < ?", cutoffUnix)
	return err
}
