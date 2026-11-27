package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"

	"github.com/google/uuid"
)

// ScriptRepository 负责脚本库、脚本订阅与执行记录的持久化操作。
type ScriptRepository struct {
	db     *sql.DB
	crypto *config.CryptoService
}

func NewScriptRepository(db *sql.DB, crypto *config.CryptoService) *ScriptRepository {
	return &ScriptRepository{db: db, crypto: crypto}
}

func computeScriptHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func normalizeLineEndings(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// CreateScript 新增一条 Shell 脚本记录。
func (r *ScriptRepository) CreateScript(s *model.ShellScript) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	s.CreatedAt = now
	s.UpdatedAt = now
	s.Name = strings.TrimSpace(s.Name)
	s.Content = normalizeLineEndings(s.Content)
	if s.SourceType == "" {
		s.SourceType = model.ScriptSourceManual
	}
	s.ContentHash = computeScriptHash(s.Content)

	_, err := r.db.Exec(`
		INSERT INTO shell_scripts (
			id, name, description, content, tags, source_type,
			subscription_id, source_url, remote_key, content_hash, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.Name, s.Description, s.Content, s.Tags, string(s.SourceType),
		s.SubscriptionID, s.SourceURL, s.RemoteKey, s.ContentHash, s.CreatedAt, s.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("创建脚本失败: %w", err)
	}
	return nil
}

// UpdateScript 更新脚本的名称、描述、内容与标签。
func (r *ScriptRepository) UpdateScript(s *model.ShellScript) error {
	s.UpdatedAt = time.Now().UTC()
	s.Name = strings.TrimSpace(s.Name)
	s.Content = normalizeLineEndings(s.Content)
	s.ContentHash = computeScriptHash(s.Content)

	res, err := r.db.Exec(`
		UPDATE shell_scripts SET
			name = ?, description = ?, content = ?, tags = ?,
			source_type = ?, subscription_id = ?, source_url = ?, remote_key = ?,
			content_hash = ?, updated_at = ?
		WHERE id = ?`,
		s.Name, s.Description, s.Content, s.Tags,
		string(s.SourceType), s.SubscriptionID, s.SourceURL, s.RemoteKey,
		s.ContentHash, s.UpdatedAt, s.ID,
	)
	if err != nil {
		return fmt.Errorf("更新脚本失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// RenameScript 重命名脚本。
func (r *ScriptRepository) RenameScript(id, newName string) (*model.ShellScript, error) {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return nil, fmt.Errorf("脚本名称不能为空")
	}
	now := time.Now().UTC()
	res, err := r.db.Exec(`UPDATE shell_scripts SET name = ?, updated_at = ? WHERE id = ?`, newName, now, id)
	if err != nil {
		return nil, fmt.Errorf("重命名脚本失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, sql.ErrNoRows
	}
	return r.GetScriptByID(id)
}

func scanScript(scanner interface{ Scan(...any) error }) (*model.ShellScript, error) {
	var s model.ShellScript
	var srcType string
	if err := scanner.Scan(
		&s.ID, &s.Name, &s.Description, &s.Content, &s.Tags, &srcType,
		&s.SubscriptionID, &s.SourceURL, &s.RemoteKey, &s.ContentHash, &s.CreatedAt, &s.UpdatedAt,
	); err != nil {
		return nil, err
	}
	s.SourceType = model.ScriptSourceType(srcType)
	return &s, nil
}

// GetScriptByID 根据 ID 查询脚本。
func (r *ScriptRepository) GetScriptByID(id string) (*model.ShellScript, error) {
	row := r.db.QueryRow(`
		SELECT id, name, description, content, tags, source_type,
		       subscription_id, source_url, remote_key, content_hash, created_at, updated_at
		FROM shell_scripts WHERE id = ?`, id)
	s, err := scanScript(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询脚本失败: %w", err)
	}
	return s, nil
}

// FindScriptBySubscriptionKey 根据订阅 ID 和远端唯一标识查找脚本，用于在自动更新时保留用户重命名。
func (r *ScriptRepository) FindScriptBySubscriptionKey(subscriptionID, remoteKey string) (*model.ShellScript, error) {
	row := r.db.QueryRow(`
		SELECT id, name, description, content, tags, source_type,
		       subscription_id, source_url, remote_key, content_hash, created_at, updated_at
		FROM shell_scripts WHERE subscription_id = ? AND remote_key = ? LIMIT 1`, subscriptionID, remoteKey)
	s, err := scanScript(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询订阅关联脚本失败: %w", err)
	}
	return s, nil
}

// ListScripts 返回脚本列表，按更新时间倒序排列。
func (r *ScriptRepository) ListScripts(subscriptionID string) ([]*model.ShellScript, error) {
	query := `
		SELECT id, name, description, content, tags, source_type,
		       subscription_id, source_url, remote_key, content_hash, created_at, updated_at
		FROM shell_scripts`
	var args []any
	if subscriptionID != "" {
		query += ` WHERE subscription_id = ?`
		args = append(args, subscriptionID)
	}
	query += ` ORDER BY updated_at DESC, created_at DESC`

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询脚本列表失败: %w", err)
	}
	defer rows.Close()

	list := make([]*model.ShellScript, 0)
	for rows.Next() {
		s, err := scanScript(rows)
		if err != nil {
			return nil, fmt.Errorf("读取脚本记录失败: %w", err)
		}
		list = append(list, s)
	}
	return list, nil
}

// DeleteScript 删除指定脚本。
func (r *ScriptRepository) DeleteScript(id string) error {
	res, err := r.db.Exec(`DELETE FROM shell_scripts WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("删除脚本失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// CountScriptsBySubscription 统计某订阅关联的脚本数量。
func (r *ScriptRepository) CountScriptsBySubscription(subscriptionID string) (int, error) {
	var cnt int
	if err := r.db.QueryRow(`SELECT COUNT(1) FROM shell_scripts WHERE subscription_id = ?`, subscriptionID).Scan(&cnt); err != nil {
		return 0, err
	}
	return cnt, nil
}

// ---- 脚本订阅管理 ----

func (r *ScriptRepository) encryptURL(rawURL string) ([]byte, string, error) {
	if r.crypto != nil && rawURL != "" {
		enc, err := r.crypto.EncryptString(rawURL)
		if err != nil {
			return nil, "", fmt.Errorf("加密订阅链接失败: %w", err)
		}
		return enc, "", nil
	}
	return nil, rawURL, nil
}

func (r *ScriptRepository) decryptURL(enc []byte, plain string) string {
	if len(enc) > 0 && r.crypto != nil {
		if dec, err := r.crypto.DecryptString(enc); err == nil && dec != "" {
			return dec
		}
	}
	return plain
}

// CreateSubscription 创建脚本订阅源。
func (r *ScriptRepository) CreateSubscription(sub *model.ScriptSubscription) error {
	if sub.ID == "" {
		sub.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	sub.CreatedAt = now
	sub.UpdatedAt = now
	sub.Name = strings.TrimSpace(sub.Name)
	sub.URL = strings.TrimSpace(sub.URL)
	if sub.UpdateIntervalMin <= 0 {
		sub.UpdateIntervalMin = 360
	}
	if sub.LastStatus == "" {
		sub.LastStatus = model.ScriptSubStatusNever
	}

	urlEnc, urlPlain, err := r.encryptURL(sub.URL)
	if err != nil {
		return err
	}

	_, err = r.db.Exec(`
		INSERT INTO script_subscriptions (
			id, name, url_encrypted, url_plain, enabled, auto_update, update_interval_min,
			last_sync_at, last_success_at, last_status, last_error, last_etag, script_count,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sub.ID, sub.Name, urlEnc, urlPlain, boolInt(sub.Enabled), boolInt(sub.AutoUpdate), sub.UpdateIntervalMin,
		nullTime(sub.LastSyncAt), nullTime(sub.LastSuccessAt), string(sub.LastStatus), sub.LastError, sub.LastETag,
		sub.ScriptCount, sub.CreatedAt, sub.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("创建脚本订阅失败: %w", err)
	}
	return nil
}

// UpdateSubscription 更新脚本订阅源。
func (r *ScriptRepository) UpdateSubscription(sub *model.ScriptSubscription) error {
	sub.UpdatedAt = time.Now().UTC()
	sub.Name = strings.TrimSpace(sub.Name)
	sub.URL = strings.TrimSpace(sub.URL)
	if sub.UpdateIntervalMin <= 0 {
		sub.UpdateIntervalMin = 360
	}

	query := `
		UPDATE script_subscriptions SET
			name = ?, enabled = ?, auto_update = ?, update_interval_min = ?,
			last_sync_at = ?, last_success_at = ?, last_status = ?, last_error = ?,
			last_etag = ?, script_count = ?, updated_at = ?`
	args := []any{
		sub.Name, boolInt(sub.Enabled), boolInt(sub.AutoUpdate), sub.UpdateIntervalMin,
		nullTime(sub.LastSyncAt), nullTime(sub.LastSuccessAt), string(sub.LastStatus), sub.LastError,
		sub.LastETag, sub.ScriptCount, sub.UpdatedAt,
	}

	if sub.URL != "" {
		urlEnc, urlPlain, err := r.encryptURL(sub.URL)
		if err != nil {
			return err
		}
		query += `, url_encrypted = ?, url_plain = ?`
		args = append(args, urlEnc, urlPlain)
	}

	query += ` WHERE id = ?`
	args = append(args, sub.ID)

	res, err := r.db.Exec(query, args...)
	if err != nil {
		return fmt.Errorf("更新脚本订阅失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (r *ScriptRepository) scanSubscription(scanner interface{ Scan(...any) error }) (*model.ScriptSubscription, error) {
	var sub model.ScriptSubscription
	var urlEnc []byte
	var urlPlain string
	var enabled, autoUpdate int
	var lastSync, lastSuccess sql.NullTime
	var status string

	if err := scanner.Scan(
		&sub.ID, &sub.Name, &urlEnc, &urlPlain, &enabled, &autoUpdate, &sub.UpdateIntervalMin,
		&lastSync, &lastSuccess, &status, &sub.LastError, &sub.LastETag, &sub.ScriptCount,
		&sub.CreatedAt, &sub.UpdatedAt,
	); err != nil {
		return nil, err
	}

	sub.URL = r.decryptURL(urlEnc, urlPlain)
	sub.Enabled = enabled != 0
	sub.AutoUpdate = autoUpdate != 0
	if lastSync.Valid {
		t := lastSync.Time
		sub.LastSyncAt = &t
	}
	if lastSuccess.Valid {
		t := lastSuccess.Time
		sub.LastSuccessAt = &t
	}
	sub.LastStatus = model.ScriptSubStatus(status)
	return &sub, nil
}

// GetSubscriptionByID 查询单个脚本订阅。
func (r *ScriptRepository) GetSubscriptionByID(id string) (*model.ScriptSubscription, error) {
	row := r.db.QueryRow(`
		SELECT id, name, url_encrypted, url_plain, enabled, auto_update, update_interval_min,
		       last_sync_at, last_success_at, last_status, last_error, last_etag, script_count,
		       created_at, updated_at
		FROM script_subscriptions WHERE id = ?`, id)
	sub, err := r.scanSubscription(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询脚本订阅失败: %w", err)
	}
	return sub, nil
}

// ListSubscriptions 列出全部脚本订阅。
func (r *ScriptRepository) ListSubscriptions() ([]*model.ScriptSubscription, error) {
	rows, err := r.db.Query(`
		SELECT id, name, url_encrypted, url_plain, enabled, auto_update, update_interval_min,
		       last_sync_at, last_success_at, last_status, last_error, last_etag, script_count,
		       created_at, updated_at
		FROM script_subscriptions ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("查询脚本订阅列表失败: %w", err)
	}
	defer rows.Close()

	list := make([]*model.ScriptSubscription, 0)
	for rows.Next() {
		sub, err := r.scanSubscription(rows)
		if err != nil {
			return nil, fmt.Errorf("读取脚本订阅记录失败: %w", err)
		}
		list = append(list, sub)
	}
	return list, nil
}

// DeleteSubscription 删除脚本订阅。当 deleteScripts 为 true 时一并删除关联脚本，否则转为普通导入脚本保留。
func (r *ScriptRepository) DeleteSubscription(id string, deleteScripts bool) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.Exec(`DELETE FROM script_subscriptions WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("删除脚本订阅失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}

	if deleteScripts {
		if _, err := tx.Exec(`DELETE FROM shell_scripts WHERE subscription_id = ?`, id); err != nil {
			return fmt.Errorf("删除订阅关联脚本失败: %w", err)
		}
	} else {
		if _, err := tx.Exec(`UPDATE shell_scripts SET subscription_id = '', source_type = 'import' WHERE subscription_id = ?`, id); err != nil {
			return fmt.Errorf("解绑订阅脚本失败: %w", err)
		}
	}

	return tx.Commit()
}

// ---- 执行记录管理 ----

// CreateExecution 保存一条脚本执行记录，并保留最近 200 条。
func (r *ScriptRepository) CreateExecution(exec *model.ScriptExecution) error {
	if exec.ID == "" {
		exec.ID = uuid.NewString()
	}
	if exec.CreatedAt.IsZero() {
		exec.CreatedAt = time.Now().UTC()
	}

	const maxOutputBytes = 128 * 1024
	output := exec.Output
	if len(output) > maxOutputBytes {
		output = output[:maxOutputBytes] + "\n... [输出超过 128KB 已截断]"
	}

	_, err := r.db.Exec(`
		INSERT INTO script_executions (
			id, script_id, script_name, server_id, server_name,
			channel, args, exit_code, output, status, error, duration_ms, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		exec.ID, exec.ScriptID, exec.ScriptName, exec.ServerID, exec.ServerName,
		exec.Channel, exec.Args, exec.ExitCode, output, exec.Status, exec.Error, exec.DurationMs, exec.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("记录脚本执行日志失败: %w", err)
	}

	// 清理超出最近 200 条的历史记录，控制数据库体积
	_, _ = r.db.Exec(`
		DELETE FROM script_executions WHERE id NOT IN (
			SELECT id FROM script_executions ORDER BY created_at DESC LIMIT 200
		)`)
	return nil
}

// ListExecutions 查询最近的脚本执行记录。
func (r *ScriptRepository) ListExecutions(serverID, scriptID string, limit int) ([]*model.ScriptExecution, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	query := `
		SELECT id, script_id, script_name, server_id, server_name,
		       channel, args, exit_code, output, status, error, duration_ms, created_at
		FROM script_executions`
	var conds []string
	var args []any
	if serverID != "" {
		conds = append(conds, `server_id = ?`)
		args = append(args, serverID)
	}
	if scriptID != "" {
		conds = append(conds, `script_id = ?`)
		args = append(args, scriptID)
	}
	if len(conds) > 0 {
		query += ` WHERE ` + strings.Join(conds, ` AND `)
	}
	query += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询脚本执行记录失败: %w", err)
	}
	defer rows.Close()

	list := make([]*model.ScriptExecution, 0)
	for rows.Next() {
		var e model.ScriptExecution
		if err := rows.Scan(
			&e.ID, &e.ScriptID, &e.ScriptName, &e.ServerID, &e.ServerName,
			&e.Channel, &e.Args, &e.ExitCode, &e.Output, &e.Status, &e.Error, &e.DurationMs, &e.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("读取脚本执行记录失败: %w", err)
		}
		list = append(list, &e)
	}
	return list, nil
}
