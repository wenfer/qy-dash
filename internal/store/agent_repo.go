package store

import (
	"database/sql"
	"fmt"
	"time"

	"qy-dash/internal/model"
)

type AgentRepository struct {
	db *sql.DB
}

func NewAgentRepository(db *sql.DB, _ *SettingsRepository) *AgentRepository {
	return &AgentRepository{
		db: db,
	}
}

// CreateMCPToken creates a new temporary MCP token ensuring max 5 active tokens per user.
func (r *AgentRepository) CreateMCPToken(token *model.AgentMCPToken) error {
	var activeCount int
	countQuery := `
	SELECT COUNT(*) FROM agent_mcp_token
	WHERE user_id = ? AND revoked_at IS NULL AND expires_at > CURRENT_TIMESTAMP
	`
	if err := r.db.QueryRow(countQuery, token.UserID).Scan(&activeCount); err != nil {
		return fmt.Errorf("检查有效 MCP 链接数量失败: %w", err)
	}
	if activeCount >= 5 {
		return fmt.Errorf("当前最多同时存在 5 个有效 MCP 临时地址，请先撤销已失效或不需要的地址")
	}

	query := `
	INSERT INTO agent_mcp_token (id, user_id, token_prefix, token_hash, scope, ttl_sec, expires_at, note, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	if token.CreatedAt.IsZero() {
		token.CreatedAt = time.Now().UTC()
	}
	_, err := r.db.Exec(query,
		token.ID, token.UserID, token.TokenPrefix, token.TokenHash,
		token.Scope, token.TTLSec, token.ExpiresAt, token.Note, token.CreatedAt,
	)
	return err
}

// ListMCPTokens lists all tokens for a user, ordered by creation time desc.
func (r *AgentRepository) ListMCPTokens(userID string) ([]model.AgentMCPToken, error) {
	query := `
	SELECT id, user_id, token_prefix, scope, ttl_sec, expires_at, note, last_used_at, revoked_at, created_at
	FROM agent_mcp_token
	WHERE user_id = ?
	ORDER BY created_at DESC
	`
	rows, err := r.db.Query(query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tokens := make([]model.AgentMCPToken, 0)
	for rows.Next() {
		var t model.AgentMCPToken
		var lastUsed, revoked sql.NullTime
		if err := rows.Scan(
			&t.ID, &t.UserID, &t.TokenPrefix, &t.Scope, &t.TTLSec,
			&t.ExpiresAt, &t.Note, &lastUsed, &revoked, &t.CreatedAt,
		); err != nil {
			return nil, err
		}
		if lastUsed.Valid {
			t.LastUsedAt = &lastUsed.Time
		}
		if revoked.Valid {
			t.RevokedAt = &revoked.Time
		}
		tokens = append(tokens, t)
	}
	return tokens, rows.Err()
}

// GetMCPTokenByHash retrieves token record by token_hash.
func (r *AgentRepository) GetMCPTokenByHash(tokenHash string) (*model.AgentMCPToken, error) {
	query := `
	SELECT id, user_id, token_prefix, token_hash, scope, ttl_sec, expires_at, note, last_used_at, revoked_at, created_at
	FROM agent_mcp_token
	WHERE token_hash = ?
	`
	var t model.AgentMCPToken
	var lastUsed, revoked sql.NullTime
	err := r.db.QueryRow(query, tokenHash).Scan(
		&t.ID, &t.UserID, &t.TokenPrefix, &t.TokenHash, &t.Scope, &t.TTLSec,
		&t.ExpiresAt, &t.Note, &lastUsed, &revoked, &t.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if lastUsed.Valid {
		t.LastUsedAt = &lastUsed.Time
	}
	if revoked.Valid {
		t.RevokedAt = &revoked.Time
	}
	return &t, nil
}

// RevokeMCPToken marks a token as revoked immediately.
func (r *AgentRepository) RevokeMCPToken(id string) error {
	query := `UPDATE agent_mcp_token SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`
	res, err := r.db.Exec(query, time.Now().UTC(), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("该 MCP 临时地址不存在或已被撤销")
	}
	return nil
}

// UpdateMCPTokenLastUsed updates the last_used_at timestamp.
func (r *AgentRepository) UpdateMCPTokenLastUsed(id string) error {
	query := `UPDATE agent_mcp_token SET last_used_at = ? WHERE id = ?`
	_, err := r.db.Exec(query, time.Now().UTC(), id)
	return err
}

// CreateConfirmation creates a pending double-confirmation request for MCP write operations.
func (r *AgentRepository) CreateConfirmation(c *model.AgentConfirmation) error {
	query := `
	INSERT INTO agent_confirmation (confirm_id, token_id, tool_name, plan_digest, plan_data, status, expires_at, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	if c.Status == "" {
		c.Status = "pending"
	}
	_, err := r.db.Exec(query,
		c.ConfirmID, c.TokenID, c.ToolName, c.PlanDigest, c.PlanData,
		c.Status, c.ExpiresAt, c.CreatedAt,
	)
	return err
}

// GetConfirmation retrieves confirmation by confirm_id.
func (r *AgentRepository) GetConfirmation(confirmID string) (*model.AgentConfirmation, error) {
	query := `
	SELECT confirm_id, token_id, tool_name, plan_digest, plan_data, status, expires_at, created_at
	FROM agent_confirmation
	WHERE confirm_id = ?
	`
	var c model.AgentConfirmation
	err := r.db.QueryRow(query, confirmID).Scan(
		&c.ConfirmID, &c.TokenID, &c.ToolName, &c.PlanDigest, &c.PlanData,
		&c.Status, &c.ExpiresAt, &c.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// ListPendingConfirmations returns all active pending confirmation requests.
func (r *AgentRepository) ListPendingConfirmations() ([]model.AgentConfirmation, error) {
	query := `
	SELECT confirm_id, token_id, tool_name, plan_digest, plan_data, status, expires_at, created_at
	FROM agent_confirmation
	WHERE status = 'pending' AND expires_at > CURRENT_TIMESTAMP
	ORDER BY created_at DESC
	`
	rows, err := r.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]model.AgentConfirmation, 0)
	for rows.Next() {
		var c model.AgentConfirmation
		if err := rows.Scan(
			&c.ConfirmID, &c.TokenID, &c.ToolName, &c.PlanDigest, &c.PlanData,
			&c.Status, &c.ExpiresAt, &c.CreatedAt,
		); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// ApproveConfirmation marks a confirmation request as approved.
func (r *AgentRepository) ApproveConfirmation(confirmID string) error {
	query := `
	UPDATE agent_confirmation
	SET status = 'approved'
	WHERE confirm_id = ? AND status = 'pending' AND expires_at > CURRENT_TIMESTAMP
	`
	res, err := r.db.Exec(query, confirmID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("确认请求已过期、已处理或不存在")
	}
	return nil
}

// RejectConfirmation marks a confirmation request as rejected.
func (r *AgentRepository) RejectConfirmation(confirmID string) error {
	query := `
	UPDATE agent_confirmation
	SET status = 'rejected'
	WHERE confirm_id = ? AND status = 'pending'
	`
	_, err := r.db.Exec(query, confirmID)
	return err
}

// ConsumeConfirmation atomically marks an approved confirmation as consumed so it cannot be replayed.
func (r *AgentRepository) ConsumeConfirmation(confirmID string) error {
	query := `
	UPDATE agent_confirmation
	SET status = 'consumed'
	WHERE confirm_id = ? AND status = 'approved' AND expires_at > CURRENT_TIMESTAMP
	`
	res, err := r.db.Exec(query, confirmID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("确认请求未批准、已失效或已被消费")
	}
	return nil
}
