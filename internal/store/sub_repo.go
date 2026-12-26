package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"

	"github.com/google/uuid"
)

// ============================================================
// 订阅转换模块 Repository
// ============================================================

// SubscriptionSourceRepo 订阅源持久化。
// URL 为敏感字段（内嵌凭据），加密封存于 url_encrypted。
type SubscriptionSourceRepo struct {
	db     *sql.DB
	crypto *config.CryptoService
}

func NewSubscriptionSourceRepo(db *sql.DB, crypto *config.CryptoService) *SubscriptionSourceRepo {
	return &SubscriptionSourceRepo{db: db, crypto: crypto}
}

func (r *SubscriptionSourceRepo) Create(s *model.SubscriptionSource) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	s.CreatedAt = now
	s.UpdatedAt = now
	if s.LastStatus == "" {
		s.LastStatus = model.SubStatusNever
	}

	var urlEnc []byte
	if s.SourceType == model.SubSourceRemote && r.crypto != nil && s.URLPlain != "" {
		enc, err := r.crypto.EncryptString(s.URLPlain)
		if err != nil {
			return fmt.Errorf("加密订阅源 URL 失败: %w", err)
		}
		urlEnc = enc
		s.URLEncrypted = urlEnc
		s.URLMasked = maskURL(s.URLPlain)
	}

	if s.ProxyMode == "" {
		s.ProxyMode = model.SubProxyModeDirect
	}
	if s.ProbeMode == "" {
		s.ProbeMode = model.SubProbeModeDirect
	}

	query := `
	INSERT INTO sub_sources (
		id, name, prefix, source_type, url_encrypted, format, enabled, sort_order,
		request_headers, timeout_sec, proxy_mode, probe_mode,
		last_fetch_at, last_success_at, last_status, last_error, last_etag, last_userinfo,
		node_count, content_hash, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := r.db.Exec(query,
		s.ID, s.Name, s.Prefix, string(s.SourceType), urlEnc, string(s.Format), boolInt(s.Enabled), s.SortOrder,
		nullStr(s.RequestHeaders), s.TimeoutSec, s.ProxyMode, s.ProbeMode,
		nullTime(s.LastFetchAt), nullTime(s.LastSuccessAt), string(s.LastStatus), nullStr(s.LastError),
		nullStr(s.LastETag), nullStr(s.LastUserInfo),
		s.NodeCount, nullStr(s.ContentHash), s.CreatedAt, s.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("插入订阅源记录失败: %w", err)
	}
	return nil
}

func (r *SubscriptionSourceRepo) Update(s *model.SubscriptionSource) error {
	s.UpdatedAt = time.Now().UTC()

	// URL 仅在提供了新明文时更新（URLPlain 为空表示保持原密文）
	var urlEnc []byte
	updateURL := false
	if s.SourceType == model.SubSourceRemote && r.crypto != nil && s.URLPlain != "" {
		enc, err := r.crypto.EncryptString(s.URLPlain)
		if err != nil {
			return fmt.Errorf("加密订阅源 URL 失败: %w", err)
		}
		urlEnc = enc
		updateURL = true
		s.URLEncrypted = urlEnc
		s.URLMasked = maskURL(s.URLPlain)
	}

	if s.ProxyMode == "" {
		s.ProxyMode = model.SubProxyModeDirect
	}
	if s.ProbeMode == "" {
		s.ProbeMode = model.SubProbeModeDirect
	}

	query := `
	UPDATE sub_sources SET
		name = ?, prefix = ?, source_type = ?, format = ?, enabled = ?, sort_order = ?,
		request_headers = ?, timeout_sec = ?, proxy_mode = ?, probe_mode = ?,
		last_fetch_at = ?, last_success_at = ?, last_status = ?, last_error = ?,
		last_etag = ?, last_userinfo = ?, node_count = ?, content_hash = ?, updated_at = ?
	`
	args := []any{
		s.Name, s.Prefix, string(s.SourceType), string(s.Format), boolInt(s.Enabled), s.SortOrder,
		nullStr(s.RequestHeaders), s.TimeoutSec, s.ProxyMode, s.ProbeMode,
		nullTime(s.LastFetchAt), nullTime(s.LastSuccessAt), string(s.LastStatus), nullStr(s.LastError),
		nullStr(s.LastETag), nullStr(s.LastUserInfo),
		s.NodeCount, nullStr(s.ContentHash), s.UpdatedAt,
	}
	if updateURL {
		query += ", url_encrypted = ?"
		args = append(args, urlEnc)
	}
	query += " WHERE id = ?"
	args = append(args, s.ID)

	_, err := r.db.Exec(query, args...)
	if err != nil {
		return fmt.Errorf("更新订阅源记录失败: %w", err)
	}
	return nil
}

// UpdateFetchStatus 回写运行时状态（Manager 每次拉取后调用）。
func (r *SubscriptionSourceRepo) UpdateFetchStatus(s *model.SubscriptionSource) error {
	s.UpdatedAt = time.Now().UTC()
	query := `
	UPDATE sub_sources SET
		last_fetch_at = ?, last_success_at = ?, last_status = ?, last_error = ?,
		last_etag = ?, last_userinfo = ?, node_count = ?, content_hash = ?, updated_at = ?
	WHERE id = ?`
	_, err := r.db.Exec(query,
		nullTime(s.LastFetchAt), nullTime(s.LastSuccessAt), string(s.LastStatus), nullStr(s.LastError),
		nullStr(s.LastETag), nullStr(s.LastUserInfo),
		s.NodeCount, nullStr(s.ContentHash), s.UpdatedAt, s.ID,
	)
	if err != nil {
		return fmt.Errorf("更新订阅源拉取状态失败: %w", err)
	}
	return nil
}

// GetByID 查询订阅源；URL 解密后填充 URLPlain，同时生成脱敏 URLMasked。
func (r *SubscriptionSourceRepo) GetByID(id string) (*model.SubscriptionSource, error) {
	query := `SELECT ` + subSourceColumns + ` FROM sub_sources WHERE id = ?`
	s, err := scanSubSource(r.db.QueryRow(query, id).Scan)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询订阅源记录失败: %w", err)
	}
	r.decorateURL(s)
	return s, nil
}

func (r *SubscriptionSourceRepo) List() ([]*model.SubscriptionSource, error) {
	query := `SELECT ` + subSourceColumns + ` FROM sub_sources ORDER BY sort_order ASC, created_at ASC`
	rows, err := r.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("查询订阅源列表失败: %w", err)
	}
	defer rows.Close()

	// 预置为空切片：nil slice 会被 JSON 序列化成 null，
	// 前端拿到 null 后遍历即崩（空列表是「新用户还没配置」的常态）。
	out := []*model.SubscriptionSource{}
	for rows.Next() {
		s, err := scanSubSource(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("读取订阅源记录失败: %w", err)
		}
		r.decorateURL(s)
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListEnabled 仅返回启用中的源（Merge 阶段使用）。
func (r *SubscriptionSourceRepo) ListEnabled() ([]*model.SubscriptionSource, error) {
	query := `SELECT ` + subSourceColumns + ` FROM sub_sources WHERE enabled = 1 ORDER BY sort_order ASC, created_at ASC`
	rows, err := r.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("查询启用中的订阅源失败: %w", err)
	}
	defer rows.Close()

	// 预置为空切片：nil slice 会被 JSON 序列化成 null，
	// 前端拿到 null 后遍历即崩（空列表是「新用户还没配置」的常态）。
	out := []*model.SubscriptionSource{}
	for rows.Next() {
		s, err := scanSubSource(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("读取订阅源记录失败: %w", err)
		}
		r.decorateURL(s)
		out = append(out, s)
	}
	return out, rows.Err()
}

// Delete 删除订阅源，并在同一事务内清理所有输出对它的引用。
//
// 与删除规则的处理保持对称：source_ids 同为 JSON 数组、无法依赖外键级联，
// 若不清理则留下悬空引用，运行时会静默跳过（用户看到「订阅少了节点」却无从排查）。
func (r *SubscriptionSourceRepo) Delete(id string) error {
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("删除订阅源失败: %w", err)
	}
	// Commit 成功后 Rollback 返回 ErrTxDone，忽略即可
	defer tx.Rollback()

	if _, err := tx.Exec(`
		UPDATE sub_outputs
		 SET source_ids = (SELECT COALESCE(json_group_array(value), '[]')
		                   FROM json_each(`+safeSourceIDs()+`) WHERE value != ?),
		     updated_at = ?
		 WHERE EXISTS (SELECT 1 FROM json_each(`+safeSourceIDs()+`) WHERE value = ?)`,
		id, time.Now().UTC(), id); err != nil {
		return fmt.Errorf("清理订阅源引用失败: %w", err)
	}

	if _, err := tx.Exec("DELETE FROM sub_sources WHERE id = ?", id); err != nil {
		return fmt.Errorf("删除订阅源失败: %w", err)
	}

	_, _ = tx.Exec("DELETE FROM sub_source_nodes WHERE source_id = ?", id)

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交删除订阅源事务失败: %w", err)
	}
	return nil
}

// safeSourceIDs 是 SQL 片段表达式：把 source_ids 规整为可安全交给 json_each 的数组文本。
// 语义与 safeRuleIDs 相同：脏数据降级为空数组而非让语句失败。
func safeSourceIDs() string {
	return `(CASE WHEN json_valid(sub_outputs.source_ids)
	              AND json_type(sub_outputs.source_ids) = 'array'
	             THEN sub_outputs.source_ids ELSE '[]' END)`
}

// RepairSourceIDsColumn 自愈 sub_outputs.source_ids 中的脏数据。
// 与 repairRuleIDsColumn 对称：非法 JSON 或非数组一律收敛为 []。
func RepairSourceIDsColumn(q querier) error {
	if _, err := q.Exec(
		`UPDATE sub_outputs SET source_ids = '[]' WHERE source_ids IS NULL OR NOT json_valid(source_ids)`); err != nil {
		return err
	}
	if _, err := q.Exec(
		`UPDATE sub_outputs SET source_ids = '[]' WHERE json_type(source_ids) <> 'array'`); err != nil {
		return err
	}
	return nil
}

// decorateURL 解密 URL 填充 URLPlain，并生成脱敏展示串。
func (r *SubscriptionSourceRepo) decorateURL(s *model.SubscriptionSource) {
	if len(s.URLEncrypted) == 0 {
		return
	}
	if r.crypto != nil {
		if plain, err := r.crypto.DecryptString(s.URLEncrypted); err == nil {
			s.URLPlain = plain
		}
	}
	s.URLMasked = maskURL(s.URLPlain)
}

// SaveSourceNodes 缓存某个订阅源解析出的节点列表（包含外部机场与自建节点）
func (r *SubscriptionSourceRepo) SaveSourceNodes(sourceID string, nodes []model.ProxyNode) error {
	if r == nil || r.db == nil {
		return nil
	}
	data, err := json.Marshal(nodes)
	if err != nil {
		return fmt.Errorf("序列化节点列表失败: %w", err)
	}
	query := `
	INSERT INTO sub_source_nodes (source_id, nodes_json, updated_at)
	VALUES (?, ?, ?)
	ON CONFLICT(source_id) DO UPDATE SET
		nodes_json = excluded.nodes_json,
		updated_at = excluded.updated_at
	`
	_, err = r.db.Exec(query, sourceID, string(data), time.Now().UTC())
	if err != nil {
		return fmt.Errorf("写入订阅源节点缓存失败: %w", err)
	}
	return nil
}

// GetSourceNodes 读取某个订阅源缓存的节点列表
func (r *SubscriptionSourceRepo) GetSourceNodes(sourceID string) ([]model.ProxyNode, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var raw string
	err := r.db.QueryRow("SELECT nodes_json FROM sub_source_nodes WHERE source_id = ?", sourceID).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取订阅源节点缓存失败: %w", err)
	}
	var nodes []model.ProxyNode
	if err := json.Unmarshal([]byte(raw), &nodes); err != nil {
		return nil, fmt.Errorf("反序列化缓存节点失败: %w", err)
	}
	return nodes, nil
}

// DeleteSourceNodes 删除某个源的节点缓存
func (r *SubscriptionSourceRepo) DeleteSourceNodes(sourceID string) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.Exec("DELETE FROM sub_source_nodes WHERE source_id = ?", sourceID)
	return err
}

// GetNodeNameOverrides 读取全部节点名称覆盖（nodeKey -> 覆盖记录）。
func (r *SubscriptionSourceRepo) GetNodeNameOverrides() (map[string]model.NodeNameOverride, error) {
	if r == nil || r.db == nil {
		return map[string]model.NodeNameOverride{}, nil
	}
	rows, err := r.db.Query("SELECT node_key, original_name, custom_name, country_code, updated_at FROM sub_node_name_overrides")
	if err != nil {
		return nil, fmt.Errorf("读取节点名称覆盖失败: %w", err)
	}
	defer rows.Close()

	out := make(map[string]model.NodeNameOverride)
	for rows.Next() {
		var ov model.NodeNameOverride
		if err := rows.Scan(&ov.NodeKey, &ov.OriginalName, &ov.CustomName, &ov.CountryCode, &ov.UpdatedAt); err != nil {
			return nil, fmt.Errorf("扫描节点名称覆盖失败: %w", err)
		}
		out[ov.NodeKey] = ov
	}
	return out, rows.Err()
}

// SaveNodeNameOverrides 批量写入节点名称覆盖（单事务）。
func (r *SubscriptionSourceRepo) SaveNodeNameOverrides(overrides []model.NodeNameOverride) error {
	if r == nil || r.db == nil || len(overrides) == 0 {
		return nil
	}
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("开启名称覆盖写入事务失败: %w", err)
	}
	defer tx.Rollback()

	query := `
	INSERT INTO sub_node_name_overrides (node_key, original_name, custom_name, country_code, updated_at)
	VALUES (?, ?, ?, ?, ?)
	ON CONFLICT(node_key) DO UPDATE SET
		original_name = excluded.original_name,
		custom_name = excluded.custom_name,
		country_code = excluded.country_code,
		updated_at = excluded.updated_at
	`
	now := time.Now().UTC()
	for _, ov := range overrides {
		if _, err := tx.Exec(query, ov.NodeKey, ov.OriginalName, ov.CustomName, ov.CountryCode, now); err != nil {
			return fmt.Errorf("写入节点名称覆盖失败 (%s): %w", ov.NodeKey, err)
		}
	}
	return tx.Commit()
}

// DeleteNodeNameOverrides 清空全部节点名称覆盖，恢复上游原始名称。
func (r *SubscriptionSourceRepo) DeleteNodeNameOverrides() error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.Exec("DELETE FROM sub_node_name_overrides")
	return err
}

// SaveSongzhongStatusBatch 批量在单个事务中保存节点的检测结果
func (r *SubscriptionSourceRepo) SaveSongzhongStatusBatch(statuses []*model.SubSongzhongStatus) error {
	if r == nil || r.db == nil || len(statuses) == 0 {
		return nil
	}
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("开启批量写入事务失败: %w", err)
	}
	defer tx.Rollback()

	query := `
	INSERT INTO sub_songzhong_status (node_key, is_songzhong, reason, is_alive, latency_ms, check_error, weight, checked_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(node_key) DO UPDATE SET
		is_songzhong = excluded.is_songzhong,
		reason = excluded.reason,
		is_alive = excluded.is_alive,
		latency_ms = excluded.latency_ms,
		check_error = excluded.check_error,
		weight = excluded.weight,
		checked_at = excluded.checked_at
	`
	stmt, err := tx.Prepare(query)
	if err != nil {
		return fmt.Errorf("准备批量插入语句失败: %w", err)
	}
	defer stmt.Close()

	now := time.Now().UTC()
	for _, status := range statuses {
		if status == nil || status.NodeKey == "" {
			continue
		}
		isSongzhongInt := 0
		if status.IsSongzhong {
			isSongzhongInt = 1
		}
		isAliveInt := 1
		if !status.IsAlive {
			isAliveInt = 0
		}
		checkedAt := status.CheckedAt
		if checkedAt.IsZero() {
			checkedAt = now
		}
		if _, err := stmt.Exec(status.NodeKey, isSongzhongInt, status.Reason, isAliveInt, status.LatencyMs, status.CheckError, status.Weight, checkedAt); err != nil {
			return fmt.Errorf("执行批量写入失败 (node_key=%s): %w", status.NodeKey, err)
		}
	}
	return tx.Commit()
}

// SaveSongzhongStatus 保存单节点的检测结果（送中与存活状态）
func (r *SubscriptionSourceRepo) SaveSongzhongStatus(status *model.SubSongzhongStatus) error {
	if status == nil || status.NodeKey == "" {
		return nil
	}
	return r.SaveSongzhongStatusBatch([]*model.SubSongzhongStatus{status})
}

// GetSongzhongStatus 获取单节点的检测状态
func (r *SubscriptionSourceRepo) GetSongzhongStatus(nodeKey string) (*model.SubSongzhongStatus, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var s model.SubSongzhongStatus
	var isSongzhongInt, isAliveInt int
	err := r.db.QueryRow("SELECT node_key, is_songzhong, reason, is_alive, latency_ms, check_error, weight, checked_at FROM sub_songzhong_status WHERE node_key = ?", nodeKey).
		Scan(&s.NodeKey, &isSongzhongInt, &s.Reason, &isAliveInt, &s.LatencyMs, &s.CheckError, &s.Weight, &s.CheckedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.IsSongzhong = (isSongzhongInt == 1)
	s.IsAlive = (isAliveInt == 1)
	return &s, nil
}

// GetAllSongzhongStatus 读取所有已缓存的检测结果
func (r *SubscriptionSourceRepo) GetAllSongzhongStatus() (map[string]*model.SubSongzhongStatus, error) {
	if r == nil || r.db == nil {
		return make(map[string]*model.SubSongzhongStatus), nil
	}
	rows, err := r.db.Query("SELECT node_key, is_songzhong, reason, is_alive, latency_ms, check_error, weight, checked_at FROM sub_songzhong_status")
	if err != nil {
		return nil, fmt.Errorf("查询所有节点检测状态失败: %w", err)
	}
	defer rows.Close()

	res := make(map[string]*model.SubSongzhongStatus)
	for rows.Next() {
		var s model.SubSongzhongStatus
		var isSongzhongInt, isAliveInt int
		if err := rows.Scan(&s.NodeKey, &isSongzhongInt, &s.Reason, &isAliveInt, &s.LatencyMs, &s.CheckError, &s.Weight, &s.CheckedAt); err != nil {
			return nil, err
		}
		s.IsSongzhong = (isSongzhongInt == 1)
		s.IsAlive = (isAliveInt == 1)
		res[s.NodeKey] = &s
	}
	return res, rows.Err()
}

// maskURL 将 URL 脱敏为 https://sub.example.com/**** 形式。
//
// 必须用 url.Parse 而非字符串切分：订阅 URL 常内嵌 Basic Auth（user:pass@）
// 且把凭据放在 query（?token=xxx），二者都属于机密，不能出现在 API 响应里。
// u.Host 不含 userinfo，u.RawQuery/u.Fragment 整体丢弃。
func maskURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		// 解析失败时不做任何猜测，全部打码，避免误泄
		if idx := strings.Index(raw, "://"); idx >= 0 {
			return raw[:idx+3] + "****"
		}
		return "****"
	}
	return u.Scheme + "://" + u.Host + "/****"
}

// ---- ConversionRuleRepo ----

type ConversionRuleRepo struct {
	db *sql.DB
}

func NewConversionRuleRepo(db *sql.DB) *ConversionRuleRepo {
	return &ConversionRuleRepo{db: db}
}

func (r *ConversionRuleRepo) Create(rule *model.ConversionRule) error {
	if rule.ID == "" {
		rule.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	rule.CreatedAt = now
	rule.UpdatedAt = now

	query := `
	INSERT INTO conversion_rules (
		id, name, description, include_keywords, exclude_keywords, protocols, filter_expired, filter_invalid, filter_emoji,
		dedup_by, rename_template, keep_original_name, sort_by, max_nodes, sort_order,
		script, embed_local_nodes, dialer_proxy, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := r.db.Exec(query,
		rule.ID, rule.Name, nullStr(rule.Description), rule.IncludeKeywords, rule.ExcludeKeywords,
		rule.Protocols, boolInt(rule.FilterExpired), boolInt(rule.FilterInvalid), boolInt(rule.FilterEmoji),
		string(rule.DedupBy), nullStr(rule.RenameTemplate), boolInt(rule.KeepOriginalName),
		string(rule.SortBy), rule.MaxNodes, rule.SortOrder, nullStr(rule.Script),
		boolInt(rule.EmbedLocalNodes), rule.DialerProxy,
		rule.CreatedAt, rule.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("插入转换规则失败: %w", err)
	}
	return nil
}

func (r *ConversionRuleRepo) Update(rule *model.ConversionRule) error {
	rule.UpdatedAt = time.Now().UTC()
	query := `
	UPDATE conversion_rules SET
		name = ?, description = ?, include_keywords = ?, exclude_keywords = ?, protocols = ?,
		filter_expired = ?, filter_invalid = ?, filter_emoji = ?, dedup_by = ?, rename_template = ?, keep_original_name = ?,
		sort_by = ?, max_nodes = ?, sort_order = ?, script = ?, embed_local_nodes = ?, dialer_proxy = ?, updated_at = ?
	WHERE id = ?`
	_, err := r.db.Exec(query,
		rule.Name, nullStr(rule.Description), rule.IncludeKeywords, rule.ExcludeKeywords, rule.Protocols,
		boolInt(rule.FilterExpired), boolInt(rule.FilterInvalid), boolInt(rule.FilterEmoji), string(rule.DedupBy), nullStr(rule.RenameTemplate), boolInt(rule.KeepOriginalName),
		string(rule.SortBy), rule.MaxNodes, rule.SortOrder, nullStr(rule.Script),
		boolInt(rule.EmbedLocalNodes), rule.DialerProxy, rule.UpdatedAt,
		rule.ID,
	)
	if err != nil {
		return fmt.Errorf("更新转换规则失败: %w", err)
	}
	return nil
}

func (r *ConversionRuleRepo) GetByID(id string) (*model.ConversionRule, error) {
	query := `SELECT ` + ruleColumns + ` FROM conversion_rules WHERE id = ?`
	rule, err := scanRule(r.db.QueryRow(query, id).Scan)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询转换规则失败: %w", err)
	}
	return rule, nil
}

func (r *ConversionRuleRepo) List() ([]*model.ConversionRule, error) {
	query := `SELECT ` + ruleColumns + ` FROM conversion_rules ORDER BY sort_order ASC, created_at ASC`
	rows, err := r.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("查询转换规则列表失败: %w", err)
	}
	defer rows.Close()

	out := []*model.ConversionRule{}
	for rows.Next() {
		rule, err := scanRule(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("读取转换规则失败: %w", err)
		}
		out = append(out, rule)
	}
	return out, rows.Err()
}

// Delete 删除规则，并在同一事务内清理所有输出对它的引用。
//
// 两者必须原子：若清理成功而删除失败，输出的规则绑定已被抹掉但规则仍在，
// 用户会莫名丢失配置；若删除成功而清理失败，则留下悬空引用。
// rule_ids 是 JSON 数组、无法依赖外键级联，所以清理只能在此显式完成。
func (r *ConversionRuleRepo) Delete(id string) error {
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("删除转换规则失败: %w", err)
	}
	// Commit 成功后 Rollback 返回 ErrTxDone，忽略即可
	defer tx.Rollback()

	safe := safeRuleIDs("sub_outputs.rule_ids")
	if _, err := tx.Exec(`
		UPDATE sub_outputs
		SET rule_ids = (SELECT COALESCE(json_group_array(value), '[]')
		                FROM json_each(`+safe+`) WHERE value != ?),
		    updated_at = ?
		WHERE EXISTS (SELECT 1 FROM json_each(`+safe+`) WHERE value = ?)`,
		id, time.Now().UTC(), id); err != nil {
		return fmt.Errorf("清理规则引用失败: %w", err)
	}

	if _, err := tx.Exec("DELETE FROM conversion_rules WHERE id = ?", id); err != nil {
		return fmt.Errorf("删除转换规则失败: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交删除转换规则事务失败: %w", err)
	}
	return nil
}

// ---- SubscriptionOutputRepo ----

type SubscriptionOutputRepo struct {
	db *sql.DB
}

func NewSubscriptionOutputRepo(db *sql.DB) *SubscriptionOutputRepo {
	return &SubscriptionOutputRepo{db: db}
}

func (r *SubscriptionOutputRepo) Create(o *model.SubscriptionOutput) error {
	if o.ID == "" {
		o.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	o.CreatedAt = now
	o.UpdatedAt = now
	if o.CacheTTLSec <= 0 {
		o.CacheTTLSec = 300
	}

	sourceIDsJSON, err := json.Marshal(nonNilStrings(o.SourceIDs))
	if err != nil {
		return fmt.Errorf("序列化源 ID 列表失败: %w", err)
	}
	ruleIDsJSON, err := json.Marshal(nonNilStrings(o.RuleIDs))
	if err != nil {
		return fmt.Errorf("序列化规则 ID 列表失败: %w", err)
	}

	query := `
	INSERT INTO sub_outputs (
		id, name, token, format, source_ids, rule_ids, profile_id,
		strip_prefix, strip_emoji, cache_ttl_sec, enabled,
		traffic_limit_bytes, traffic_used_bytes, traffic_expire_at,
		over_quota_action, traffic_reset_day, traffic_last_reset_at,
		hit_count, last_access_at, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	overAction := o.OverQuotaAction
	if overAction == "" {
		overAction = "block"
	}
	_, err = r.db.Exec(query,
		o.ID, o.Name, o.Token, string(o.Format), string(sourceIDsJSON), string(ruleIDsJSON), o.ProfileID,
		nullStr(o.StripPrefix), boolInt(o.StripEmoji), o.CacheTTLSec, boolInt(o.Enabled),
		o.TrafficLimitBytes, o.TrafficUsedBytes, nullTime(o.TrafficExpireAt),
		overAction, o.TrafficResetDay, nullTime(o.TrafficLastResetAt),
		o.HitCount, nullTime(o.LastAccessAt),
		o.CreatedAt, o.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("插入输出订阅失败: %w", err)
	}
	return nil
}

func (r *SubscriptionOutputRepo) Update(o *model.SubscriptionOutput) error {
	o.UpdatedAt = time.Now().UTC()

	sourceIDsJSON, err := json.Marshal(nonNilStrings(o.SourceIDs))
	if err != nil {
		return fmt.Errorf("序列化源 ID 列表失败: %w", err)
	}
	ruleIDsJSON, err := json.Marshal(nonNilStrings(o.RuleIDs))
	if err != nil {
		return fmt.Errorf("序列化规则 ID 列表失败: %w", err)
	}

	query := `
	UPDATE sub_outputs SET
		name = ?, format = ?, source_ids = ?, rule_ids = ?, profile_id = ?,
		strip_prefix = ?, strip_emoji = ?, cache_ttl_sec = ?, enabled = ?,
		traffic_limit_bytes = ?, traffic_used_bytes = ?, traffic_expire_at = ?,
		over_quota_action = ?, traffic_reset_day = ?, traffic_last_reset_at = ?,
		hit_count = ?, last_access_at = ?,
		updated_at = ?
	WHERE id = ?`
	overAction := o.OverQuotaAction
	if overAction == "" {
		overAction = "block"
	}
	_, err = r.db.Exec(query,
		o.Name, string(o.Format), string(sourceIDsJSON), string(ruleIDsJSON), o.ProfileID,
		nullStr(o.StripPrefix), boolInt(o.StripEmoji), o.CacheTTLSec, boolInt(o.Enabled),
		o.TrafficLimitBytes, o.TrafficUsedBytes, nullTime(o.TrafficExpireAt),
		overAction, o.TrafficResetDay, nullTime(o.TrafficLastResetAt),
		o.HitCount, nullTime(o.LastAccessAt),
		o.UpdatedAt,
		o.ID,
	)
	if err != nil {
		return fmt.Errorf("更新输出订阅失败: %w", err)
	}
	return nil
}

// RotateToken 重置公开访问 Token（旧链接立即失效）。
func (r *SubscriptionOutputRepo) RotateToken(id, token string) error {
	_, err := r.db.Exec(
		"UPDATE sub_outputs SET token = ?, updated_at = ? WHERE id = ?",
		token, time.Now().UTC(), id)
	if err != nil {
		return fmt.Errorf("重置输出订阅 Token 失败: %w", err)
	}
	return nil
}

// AddHits 批量累加命中数并刷新访问时间。
//
// 公开端点是高频写路径，而本项目 SetMaxOpenConns(1)——每次计数都写库会与
// 缓存读取争抢唯一连接。调用方应在内存中累加后批量调用本方法。
func (r *SubscriptionOutputRepo) AddHits(id string, n int) error {
	if n <= 0 {
		return nil
	}
	if _, err := r.db.Exec(
		"UPDATE sub_outputs SET hit_count = hit_count + ?, last_access_at = ? WHERE id = ?",
		n, time.Now().UTC(), id); err != nil {
		return fmt.Errorf("记录输出订阅命中失败: %w", err)
	}
	return nil
}

// ResetTraffic 重置指定订阅的已用流量为 0，并记录重置时间戳。
func (r *SubscriptionOutputRepo) ResetTraffic(id string) error {
	now := time.Now().UTC()
	_, err := r.db.Exec(
		"UPDATE sub_outputs SET traffic_used_bytes = 0, traffic_last_reset_at = ?, updated_at = ? WHERE id = ?",
		now, now, id)
	if err != nil {
		return fmt.Errorf("重置输出订阅流量失败: %w", err)
	}
	return nil
}

// AddTrafficUsed 累加订阅已用流量（不更新 updated_at，避免每次拉取订阅使缓存失效并产生数据库写抖动）。
func (r *SubscriptionOutputRepo) AddTrafficUsed(id string, bytes int64) error {
	if bytes <= 0 {
		return nil
	}
	_, err := r.db.Exec(
		"UPDATE sub_outputs SET traffic_used_bytes = traffic_used_bytes + ? WHERE id = ?",
		bytes, id)
	return err
}

// CheckAndAutoReset 检查是否到达每月配额自动重置日，若到达则自动归零并刷新记录。
func (r *SubscriptionOutputRepo) CheckAndAutoReset(o *model.SubscriptionOutput) (bool, error) {
	if o.TrafficResetDay <= 0 {
		return false, nil
	}
	resetDay := o.TrafficResetDay
	if resetDay > 28 {
		resetDay = 28
	}
	now := time.Now().UTC()
	currentResetDate := time.Date(now.Year(), now.Month(), resetDay, 0, 0, 0, 0, time.UTC)
	if now.Before(currentResetDate) {
		prevMonth := now.AddDate(0, -1, 0)
		currentResetDate = time.Date(prevMonth.Year(), prevMonth.Month(), resetDay, 0, 0, 0, 0, time.UTC)
	}

	if o.TrafficLastResetAt != nil {
		if o.TrafficLastResetAt.Before(currentResetDate) {
			o.TrafficUsedBytes = 0
			o.TrafficLastResetAt = &now
			return true, r.ResetTraffic(o.ID)
		}
		return false, nil
	}

	// 首次运行或未记录过上次重置时间：
	// 若创建时间就在当前周期内，说明是本周期新建的订阅，无需立即重置，仅固化基准时间；
	// 若创建时间早于当前重置日，说明跨周期了，应触发重置。
	if !o.CreatedAt.IsZero() && !o.CreatedAt.Before(currentResetDate) {
		o.TrafficLastResetAt = &now
		_, _ = r.db.Exec("UPDATE sub_outputs SET traffic_last_reset_at = ? WHERE id = ?", now, o.ID)
		return false, nil
	}

	o.TrafficUsedBytes = 0
	o.TrafficLastResetAt = &now
	return true, r.ResetTraffic(o.ID)
}

func (r *SubscriptionOutputRepo) GetByID(id string) (*model.SubscriptionOutput, error) {
	query := `SELECT ` + outputColumns + ` FROM sub_outputs WHERE id = ?`
	o, err := scanOutput(r.db.QueryRow(query, id).Scan)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询输出订阅失败: %w", err)
	}
	return o, nil
}

// GetByToken 按公开 Token 查询（/sub/:token 端点使用）。
func (r *SubscriptionOutputRepo) GetByToken(token string) (*model.SubscriptionOutput, error) {
	query := `SELECT ` + outputColumns + ` FROM sub_outputs WHERE token = ?`
	o, err := scanOutput(r.db.QueryRow(query, token).Scan)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询输出订阅失败: %w", err)
	}
	return o, nil
}

func (r *SubscriptionOutputRepo) List() ([]*model.SubscriptionOutput, error) {
	query := `SELECT ` + outputColumns + ` FROM sub_outputs ORDER BY created_at ASC`
	rows, err := r.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("查询输出订阅列表失败: %w", err)
	}
	defer rows.Close()

	out := []*model.SubscriptionOutput{}
	for rows.Next() {
		o, err := scanOutput(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("读取输出订阅失败: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (r *SubscriptionOutputRepo) Delete(id string) error {
	_, err := r.db.Exec("DELETE FROM sub_outputs WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("删除输出订阅失败: %w", err)
	}
	return nil
}

// ---- SubCacheRepo ----

type SubCacheRepo struct {
	db *sql.DB
}

func NewSubCacheRepo(db *sql.DB) *SubCacheRepo {
	return &SubCacheRepo{db: db}
}

func (r *SubCacheRepo) Get(key string) (*model.SubCache, error) {
	query := `SELECT cache_key, payload, content_type, etag, node_count, expires_at, updated_at FROM sub_cache WHERE cache_key = ?`
	var c model.SubCache
	var etag sql.NullString
	if err := r.db.QueryRow(query, key).Scan(
		&c.CacheKey, &c.Payload, &c.ContentType, &etag, &c.NodeCount, &c.ExpiresAt, &c.UpdatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("查询订阅缓存失败: %w", err)
	}
	if etag.Valid {
		c.ETag = etag.String
	}
	return &c, nil
}

// Put 写入缓存（内容派生键，冲突时覆盖）。
func (r *SubCacheRepo) Put(c *model.SubCache) error {
	query := `
	INSERT INTO sub_cache (cache_key, payload, content_type, etag, node_count, expires_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(cache_key) DO UPDATE SET
		payload = excluded.payload, content_type = excluded.content_type, etag = excluded.etag,
		node_count = excluded.node_count, expires_at = excluded.expires_at, updated_at = excluded.updated_at`
	_, err := r.db.Exec(query,
		c.CacheKey, c.Payload, c.ContentType, nullStr(c.ETag), c.NodeCount, c.ExpiresAt, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("写入订阅缓存失败: %w", err)
	}
	return nil
}

// PurgeExpired 惰性清理过期缓存行。
func (r *SubCacheRepo) PurgeExpired() error {
	_, err := r.db.Exec("DELETE FROM sub_cache WHERE expires_at < ?", time.Now().UTC())
	if err != nil {
		return fmt.Errorf("清理过期订阅缓存失败: %w", err)
	}
	return nil
}

// PurgeAll 清空全部订阅输出缓存，确保节点状态变更立即生效。
func (r *SubCacheRepo) PurgeAll() error {
	_, err := r.db.Exec("DELETE FROM sub_cache")
	if err != nil {
		return fmt.Errorf("清空订阅缓存失败: %w", err)
	}
	return nil
}

// ---- 共享扫描函数 ----

const subSourceColumns = `id, name, prefix, source_type, url_encrypted, format, enabled, sort_order,
	       request_headers, timeout_sec, proxy_mode, probe_mode,
	       last_fetch_at, last_success_at, last_status, last_error, last_etag, last_userinfo,
	       node_count, content_hash, created_at, updated_at`

func scanSubSource(scan func(dest ...any) error) (*model.SubscriptionSource, error) {
	var s model.SubscriptionSource
	var sourceType, format, status, proxyMode, probeMode string
	var enabled int
	var urlEnc []byte
	var headers, lastError, lastETag, lastUserInfo, contentHash sql.NullString
	var lastFetch, lastSuccess sql.NullTime

	if err := scan(&s.ID, &s.Name, &s.Prefix, &sourceType, &urlEnc, &format, &enabled, &s.SortOrder,
		&headers, &s.TimeoutSec, &proxyMode, &probeMode,
		&lastFetch, &lastSuccess, &status, &lastError, &lastETag, &lastUserInfo,
		&s.NodeCount, &contentHash, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return nil, err
	}

	s.SourceType = model.SubSourceType(sourceType)
	s.Format = model.SubSourceFormat(format)
	s.LastStatus = model.SubSourceStatus(status)
	s.ProxyMode = proxyMode
	if s.ProxyMode == "" {
		s.ProxyMode = model.SubProxyModeDirect
	}
	s.ProbeMode = probeMode
	if s.ProbeMode == "" {
		s.ProbeMode = model.SubProbeModeDirect
	}
	s.Enabled = enabled == 1
	if len(urlEnc) > 0 {
		s.URLEncrypted = urlEnc
	}
	if headers.Valid {
		s.RequestHeaders = headers.String
	}
	if lastError.Valid {
		s.LastError = lastError.String
	}
	if lastETag.Valid {
		s.LastETag = lastETag.String
	}
	if lastUserInfo.Valid {
		s.LastUserInfo = lastUserInfo.String
	}
	if contentHash.Valid {
		s.ContentHash = contentHash.String
	}
	if lastFetch.Valid {
		t := lastFetch.Time
		s.LastFetchAt = &t
	}
	if lastSuccess.Valid {
		t := lastSuccess.Time
		s.LastSuccessAt = &t
	}
	return &s, nil
}

const ruleColumns = `id, name, description, include_keywords, exclude_keywords, protocols, filter_expired, filter_invalid, filter_emoji,
	       dedup_by, rename_template, keep_original_name, sort_by, max_nodes, sort_order,
	       script, embed_local_nodes, dialer_proxy, created_at, updated_at`

func scanRule(scan func(dest ...any) error) (*model.ConversionRule, error) {
	var r model.ConversionRule
	var description, renameTemplate, script sql.NullString
	var filterExpired, filterInvalid, filterEmoji, keepOriginal, embedLocal int
	var dedupBy, sortBy, dialerProxy string

	if err := scan(&r.ID, &r.Name, &description, &r.IncludeKeywords, &r.ExcludeKeywords, &r.Protocols,
		&filterExpired, &filterInvalid, &filterEmoji, &dedupBy, &renameTemplate, &keepOriginal, &sortBy, &r.MaxNodes, &r.SortOrder,
		&script, &embedLocal, &dialerProxy, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return nil, err
	}

	r.FilterExpired = filterExpired == 1
	r.FilterInvalid = filterInvalid == 1
	r.FilterEmoji = filterEmoji == 1
	r.KeepOriginalName = keepOriginal == 1
	r.EmbedLocalNodes = embedLocal == 1
	r.DedupBy = model.SubDedupBy(dedupBy)
	r.SortBy = model.SubSortBy(sortBy)
	r.DialerProxy = dialerProxy
	if description.Valid {
		r.Description = description.String
	}
	if renameTemplate.Valid {
		r.RenameTemplate = renameTemplate.String
	}
	if script.Valid {
		r.Script = script.String
	}
	return &r, nil
}

const outputColumns = `id, name, token, format, source_ids, rule_ids, profile_id,
	       strip_prefix, strip_emoji, cache_ttl_sec, enabled,
	       traffic_limit_bytes, traffic_used_bytes, traffic_expire_at,
	       over_quota_action, traffic_reset_day, traffic_last_reset_at,
	       hit_count, last_access_at, created_at, updated_at`

func scanOutput(scan func(dest ...any) error) (*model.SubscriptionOutput, error) {
	var o model.SubscriptionOutput
	var format string
	var sourceIDsJSON, ruleIDsJSON string
	var profileID, stripPrefix sql.NullString
	var stripEmoji, enabled int
	var trafficLimit, trafficUsed sql.NullInt64
	var trafficExpire, trafficLastReset sql.NullTime
	var overQuotaAction sql.NullString
	var trafficResetDay sql.NullInt64
	var lastAccess sql.NullTime

	if err := scan(&o.ID, &o.Name, &o.Token, &format, &sourceIDsJSON, &ruleIDsJSON, &profileID,
		&stripPrefix, &stripEmoji, &o.CacheTTLSec, &enabled,
		&trafficLimit, &trafficUsed, &trafficExpire,
		&overQuotaAction, &trafficResetDay, &trafficLastReset,
		&o.HitCount, &lastAccess, &o.CreatedAt, &o.UpdatedAt); err != nil {
		return nil, err
	}

	o.Format = model.SubOutputFormat(format)
	o.Enabled = enabled == 1
	o.StripEmoji = stripEmoji == 1
	if trafficLimit.Valid {
		o.TrafficLimitBytes = trafficLimit.Int64
	}
	if trafficUsed.Valid {
		o.TrafficUsedBytes = trafficUsed.Int64
	}
	if trafficExpire.Valid {
		t := trafficExpire.Time
		o.TrafficExpireAt = &t
	}
	if overQuotaAction.Valid && overQuotaAction.String != "" {
		o.OverQuotaAction = overQuotaAction.String
	} else {
		o.OverQuotaAction = "block"
	}
	if trafficResetDay.Valid {
		o.TrafficResetDay = int(trafficResetDay.Int64)
	}
	if trafficLastReset.Valid {
		t := trafficLastReset.Time
		o.TrafficLastResetAt = &t
	}
	// profile_id 是 ALTER 加的列，存量行为 NULL；空串即「用内置默认方案」
	if profileID.Valid {
		o.ProfileID = profileID.String
	}
	if stripPrefix.Valid {
		o.StripPrefix = stripPrefix.String
	}
	if sourceIDsJSON != "" {
		_ = json.Unmarshal([]byte(sourceIDsJSON), &o.SourceIDs)
	}
	o.SourceIDs = nonNilStrings(o.SourceIDs)
	if ruleIDsJSON != "" {
		_ = json.Unmarshal([]byte(ruleIDsJSON), &o.RuleIDs)
	}
	o.RuleIDs = nonNilStrings(o.RuleIDs)
	if lastAccess.Valid {
		t := lastAccess.Time
		o.LastAccessAt = &t
	}
	return &o, nil
}

// ---- 小工具 ----

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// nonNilStrings 保证序列化结果为 [] 而非 null。
func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}
