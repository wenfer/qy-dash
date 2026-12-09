package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"qy-dash/internal/model"
)

// ---- SubProfileRepo ----
//
// 输出整形方案（策略组 + 分流规则）的仓储。
//
// groups / rules 以 JSON 存 TEXT，但与 sub_outputs.source_ids 不同：**没有任何
// SQL 用 json_each 碰它们**，解析只发生在 Go 侧。因此不需要 safeXxx() SQL 片段
// 与启动自愈——脏数据在扫描时归一为空切片，不会把启动迁移拖死。

type SubProfileRepo struct {
	db *sql.DB
}

func NewSubProfileRepo(db *sql.DB) *SubProfileRepo {
	return &SubProfileRepo{db: db}
}

func (r *SubProfileRepo) Create(p *model.SubProfile) error {
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	p.CreatedAt = now
	p.UpdatedAt = now

	groupsJSON, rulesJSON, providersJSON, pipelineJSON, err := marshalProfileBody(p)
	if err != nil {
		return err
	}

	_, err = r.db.Exec(`
		INSERT INTO sub_profiles (id, name, description, groups, rules, rule_providers, node_pipeline, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Name, nullStr(p.Description), groupsJSON, rulesJSON, providersJSON, pipelineJSON,
		p.CreatedAt, p.UpdatedAt)
	if err != nil {
		return fmt.Errorf("插入整形方案失败: %w", err)
	}
	return nil
}

func (r *SubProfileRepo) Update(p *model.SubProfile) error {
	p.UpdatedAt = time.Now().UTC()

	groupsJSON, rulesJSON, providersJSON, pipelineJSON, err := marshalProfileBody(p)
	if err != nil {
		return err
	}

	_, err = r.db.Exec(`
		UPDATE sub_profiles SET name = ?, description = ?, groups = ?, rules = ?,
		       rule_providers = ?, node_pipeline = ?, updated_at = ?
		WHERE id = ?`,
		p.Name, nullStr(p.Description), groupsJSON, rulesJSON, providersJSON, pipelineJSON, p.UpdatedAt, p.ID)
	if err != nil {
		return fmt.Errorf("更新整形方案失败: %w", err)
	}
	return nil
}

// GetByID 查不到时返回 (nil, nil)，与本包其它仓储一致。
func (r *SubProfileRepo) GetByID(id string) (*model.SubProfile, error) {
	row := r.db.QueryRow(`SELECT `+profileColumns+` FROM sub_profiles WHERE id = ?`, id)
	p, err := scanProfile(row.Scan)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询整形方案失败: %w", err)
	}
	return p, nil
}

func (r *SubProfileRepo) List() ([]*model.SubProfile, error) {
	rows, err := r.db.Query(`SELECT ` + profileColumns + ` FROM sub_profiles ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("查询整形方案列表失败: %w", err)
	}
	defer rows.Close()

	// 预置为空切片：nil slice 会被 JSON 序列化成 null，
	// 前端拿到 null 后遍历即崩（空列表是「新用户还没配置」的常态）。
	out := []*model.SubProfile{}
	for rows.Next() {
		p, err := scanProfile(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("扫描整形方案失败: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Delete 删除方案，并在同一事务内摘除所有输出对它的引用。
//
// 与 ConversionRuleRepo.Delete 同构、理由相同：两者必须原子，否则要么
// 输出的绑定被抹掉而方案仍在，要么留下悬空引用。
//
// 区别在于 profile_id 是单列而非 JSON 数组，所以清理是一条普通 UPDATE，
// 不需要 json_each，也就不存在脏 JSON 阻塞删除的问题。
// 置为空串而非 NULL：空串在模型层就等于「用内置默认方案」，渲染端无需区分两种空。
func (r *SubProfileRepo) Delete(id string) error {
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("删除整形方案失败: %w", err)
	}
	// Commit 成功后 Rollback 返回 ErrTxDone，忽略即可
	defer tx.Rollback()

	if _, err := tx.Exec(
		`UPDATE sub_outputs SET profile_id = '', updated_at = ? WHERE profile_id = ?`,
		time.Now().UTC(), id); err != nil {
		return fmt.Errorf("清理整形方案引用失败: %w", err)
	}

	if _, err := tx.Exec("DELETE FROM sub_profiles WHERE id = ?", id); err != nil {
		return fmt.Errorf("删除整形方案失败: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交删除整形方案事务失败: %w", err)
	}
	return nil
}

const profileColumns = `id, name, description, groups, rules, rule_providers, node_pipeline, created_at, updated_at`

// marshalProfileBody 序列化 groups / rules / rule_providers / node_pipeline，保证落库永不是 null。
func marshalProfileBody(p *model.SubProfile) (string, string, string, string, error) {
	groups := p.Groups
	if groups == nil {
		groups = []model.ProxyGroupDef{}
	}
	groupsJSON, err := json.Marshal(groups)
	if err != nil {
		return "", "", "", "", fmt.Errorf("序列化策略组失败: %w", err)
	}
	rulesJSON, err := json.Marshal(nonNilStrings(p.Rules))
	if err != nil {
		return "", "", "", "", fmt.Errorf("序列化分流规则失败: %w", err)
	}
	providers := p.RuleProviders
	if providers == nil {
		providers = []model.RuleProviderDef{}
	}
	providersJSON, err := json.Marshal(providers)
	if err != nil {
		return "", "", "", "", fmt.Errorf("序列化规则集失败: %w", err)
	}
	pipelineJSON := ""
	if p.NodePipeline != nil {
		b, merr := json.Marshal(p.NodePipeline)
		if merr != nil {
			return "", "", "", "", fmt.Errorf("序列化节点转换规则失败: %w", merr)
		}
		pipelineJSON = string(b)
	}
	return string(groupsJSON), string(rulesJSON), string(providersJSON), pipelineJSON, nil
}

func scanProfile(scan func(dest ...any) error) (*model.SubProfile, error) {
	var p model.SubProfile
	var description sql.NullString
	var groupsJSON, rulesJSON string
	// rule_providers / node_pipeline 是 ALTER 加的列，老行可能为 NULL
	var providersJSON, pipelineJSON sql.NullString

	if err := scan(&p.ID, &p.Name, &description, &groupsJSON, &rulesJSON, &providersJSON, &pipelineJSON,
		&p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}

	if description.Valid {
		p.Description = description.String
	}
	// 反序列化失败时吞掉并归一为空切片，与 scanOutput 对 source_ids 的处理一致：
	// 一行脏数据不该让整个列表接口 500。
	if groupsJSON != "" {
		_ = json.Unmarshal([]byte(groupsJSON), &p.Groups)
	}
	if p.Groups == nil {
		p.Groups = []model.ProxyGroupDef{}
	}
	if rulesJSON != "" {
		_ = json.Unmarshal([]byte(rulesJSON), &p.Rules)
	}
	p.Rules = nonNilStrings(p.Rules)
	if providersJSON.Valid && providersJSON.String != "" {
		_ = json.Unmarshal([]byte(providersJSON.String), &p.RuleProviders)
	}
	if p.RuleProviders == nil {
		p.RuleProviders = []model.RuleProviderDef{}
	}
	if pipelineJSON.Valid && pipelineJSON.String != "" {
		var np model.NodePipelineConfig
		if err := json.Unmarshal([]byte(pipelineJSON.String), &np); err == nil {
			p.NodePipeline = &np
		}
	}
	return &p, nil
}
