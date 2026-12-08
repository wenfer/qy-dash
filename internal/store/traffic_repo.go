package store

import (
	"database/sql"
	"fmt"

	"qy-dash/internal/model"
)

// TrafficRepository 负责服务器自然日粒度网络流量持久化与统计
type TrafficRepository struct {
	db *sql.DB
}

// NewTrafficRepository 创建 TrafficRepository 实例
func NewTrafficRepository(db *sql.DB) *TrafficRepository {
	return &TrafficRepository{db: db}
}

// RecordDelta 为指定服务器累加对应自然日 (YYYY-MM-DD) 的流量增量
func (r *TrafficRepository) RecordDelta(serverID, date string, deltaSent, deltaRecv uint64) error {
	if deltaSent == 0 && deltaRecv == 0 {
		return nil
	}
	query := `
	INSERT INTO server_traffic_daily (server_id, date, bytes_sent, bytes_recv, updated_at)
	VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
	ON CONFLICT(server_id, date) DO UPDATE SET
		bytes_sent = bytes_sent + excluded.bytes_sent,
		bytes_recv = bytes_recv + excluded.bytes_recv,
		updated_at = CURRENT_TIMESTAMP;
	`
	_, err := r.db.Exec(query, serverID, date, deltaSent, deltaRecv)
	if err != nil {
		return fmt.Errorf("记录自然日流量增量失败: %w", err)
	}
	return nil
}

// RecordDeltas 在单次事务中批量写入多个自然日流量增量，极大降低磁盘 I/O
func (r *TrafficRepository) RecordDeltas(deltas []*model.DailyTrafficDelta) error {
	if len(deltas) == 0 {
		return nil
	}
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("开启流量写入事务失败: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
	INSERT INTO server_traffic_daily (server_id, date, bytes_sent, bytes_recv, updated_at)
	VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
	ON CONFLICT(server_id, date) DO UPDATE SET
		bytes_sent = bytes_sent + excluded.bytes_sent,
		bytes_recv = bytes_recv + excluded.bytes_recv,
		updated_at = CURRENT_TIMESTAMP;
	`)
	if err != nil {
		return fmt.Errorf("准备流量写入语句失败: %w", err)
	}
	defer stmt.Close()

	for _, d := range deltas {
		if d == nil || (d.Sent == 0 && d.Recv == 0) {
			continue
		}
		if _, err := stmt.Exec(d.ServerID, d.Date, d.Sent, d.Recv); err != nil {
			return fmt.Errorf("批量写入流量记录失败: %w", err)
		}
	}

	return tx.Commit()
}

// GetMonthTraffic 汇总指定自然月份 (yearMonth: "YYYY-MM") 全集群所有服务器的出站与入站流量
func (r *TrafficRepository) GetMonthTraffic(yearMonth string) (sent, recv uint64, err error) {
	query := `
	SELECT COALESCE(SUM(bytes_sent), 0), COALESCE(SUM(bytes_recv), 0)
	FROM server_traffic_daily
	WHERE date >= ? AND date <= ?
	`
	row := r.db.QueryRow(query, yearMonth+"-01", yearMonth+"-31")
	if err := row.Scan(&sent, &recv); err != nil {
		return 0, 0, fmt.Errorf("查询本月流量统计失败: %w", err)
	}
	return sent, recv, nil
}

// GetServerMonthTraffic 汇总指定服务器在指定自然月份的出站与入站流量
func (r *TrafficRepository) GetServerMonthTraffic(serverID, yearMonth string) (sent, recv uint64, err error) {
	query := `
	SELECT COALESCE(SUM(bytes_sent), 0), COALESCE(SUM(bytes_recv), 0)
	FROM server_traffic_daily
	WHERE server_id = ? AND date >= ? AND date <= ?
	`
	row := r.db.QueryRow(query, serverID, yearMonth+"-01", yearMonth+"-31")
	if err := row.Scan(&sent, &recv); err != nil {
		return 0, 0, fmt.Errorf("查询服务器本月流量统计失败: %w", err)
	}
	return sent, recv, nil
}

// GetDayTraffic 汇总指定自然日 (date: "YYYY-MM-DD") 全集群的出站与入站流量
func (r *TrafficRepository) GetDayTraffic(date string) (sent, recv uint64, err error) {
	query := `
	SELECT COALESCE(SUM(bytes_sent), 0), COALESCE(SUM(bytes_recv), 0)
	FROM server_traffic_daily
	WHERE date = ?
	`
	row := r.db.QueryRow(query, date)
	if err := row.Scan(&sent, &recv); err != nil {
		return 0, 0, fmt.Errorf("查询单日流量统计失败: %w", err)
	}
	return sent, recv, nil
}

// GetServerTrafficBetween 汇总指定服务器在 [startDate, endDate]（含边界，YYYY-MM-DD）区间内的出站与入站流量
func (r *TrafficRepository) GetServerTrafficBetween(serverID, startDate, endDate string) (sent, recv uint64, err error) {
	query := `
	SELECT COALESCE(SUM(bytes_sent), 0), COALESCE(SUM(bytes_recv), 0)
	FROM server_traffic_daily
	WHERE server_id = ? AND date >= ? AND date <= ?
	`
	row := r.db.QueryRow(query, serverID, startDate, endDate)
	if err := row.Scan(&sent, &recv); err != nil {
		return 0, 0, fmt.Errorf("查询周期流量统计失败: %w", err)
	}
	return sent, recv, nil
}
