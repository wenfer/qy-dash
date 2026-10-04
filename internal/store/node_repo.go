package store

import (
	"database/sql"
	"fmt"
	"time"

	"qy-xray/internal/model"

	"github.com/google/uuid"
)

// NodeRepository handles persistence operations for deployed Xray nodes
type NodeRepository struct {
	db *sql.DB
}

func NewNodeRepository(db *sql.DB) *NodeRepository {
	return &NodeRepository{db: db}
}

func (r *NodeRepository) Create(n *model.XrayNode) error {
	if n.ID == "" {
		n.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	n.CreatedAt = now
	n.UpdatedAt = now

	query := `
	INSERT INTO xray_nodes (
		id, server_id, protocol, listen_port, uuid, flow,
		server_name, public_key, private_key_encrypted, short_id,
		domain, cf_record_id_v4, cf_record_id_v6, share_link,
		is_running, installed_version, last_deployed_at, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	isRunningInt := 0
	if n.IsRunning {
		isRunningInt = 1
	}

	_, err := r.db.Exec(query,
		n.ID, n.ServerID, string(n.Protocol), n.ListenPort, n.UUID, n.Flow,
		n.ServerName, n.PublicKey, n.PrivateKeyEncrypted, n.ShortID,
		n.Domain, n.CFRecordIDV4, n.CFRecordIDV6, n.ShareLink,
		isRunningInt, n.InstalledVersion, n.LastDeployedAt, n.CreatedAt, n.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("插入 Xray 节点记录失败: %w", err)
	}
	return nil
}

func (r *NodeRepository) GetByServerID(serverID string) (*model.XrayNode, error) {
	query := `
	SELECT id, server_id, protocol, listen_port, uuid, flow,
	       server_name, public_key, private_key_encrypted, short_id,
	       domain, cf_record_id_v4, cf_record_id_v6, share_link,
	       is_running, installed_version, last_deployed_at, created_at, updated_at
	FROM xray_nodes WHERE server_id = ?
	`
	var n model.XrayNode
	var protocol string
	var isRunningInt int
	var domain, cfV4, cfV6, shareLink, version sql.NullString
	var lastDeployed sql.NullTime

	err := r.db.QueryRow(query, serverID).Scan(
		&n.ID, &n.ServerID, &protocol, &n.ListenPort, &n.UUID, &n.Flow,
		&n.ServerName, &n.PublicKey, &n.PrivateKeyEncrypted, &n.ShortID,
		&domain, &cfV4, &cfV6, &shareLink,
		&isRunningInt, &version, &lastDeployed, &n.CreatedAt, &n.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询 Xray 节点记录失败: %w", err)
	}

	n.Protocol = model.ProtocolType(protocol)
	n.IsRunning = isRunningInt == 1
	if domain.Valid {
		n.Domain = domain.String
	}
	if cfV4.Valid {
		n.CFRecordIDV4 = cfV4.String
	}
	if cfV6.Valid {
		n.CFRecordIDV6 = cfV6.String
	}
	if shareLink.Valid {
		n.ShareLink = shareLink.String
	}
	if version.Valid {
		n.InstalledVersion = version.String
	}
	if lastDeployed.Valid {
		n.LastDeployedAt = &lastDeployed.Time
	}

	return &n, nil
}

func (r *NodeRepository) Update(n *model.XrayNode) error {
	n.UpdatedAt = time.Now().UTC()
	query := `
	UPDATE xray_nodes SET
		protocol = ?, listen_port = ?, uuid = ?, flow = ?,
		server_name = ?, public_key = ?, private_key_encrypted = ?, short_id = ?,
		domain = ?, cf_record_id_v4 = ?, cf_record_id_v6 = ?, share_link = ?,
		is_running = ?, installed_version = ?, last_deployed_at = ?, updated_at = ?
	WHERE id = ?
	`
	isRunningInt := 0
	if n.IsRunning {
		isRunningInt = 1
	}

	_, err := r.db.Exec(query,
		string(n.Protocol), n.ListenPort, n.UUID, n.Flow,
		n.ServerName, n.PublicKey, n.PrivateKeyEncrypted, n.ShortID,
		n.Domain, n.CFRecordIDV4, n.CFRecordIDV6, n.ShareLink,
		isRunningInt, n.InstalledVersion, n.LastDeployedAt, n.UpdatedAt,
		n.ID,
	)
	if err != nil {
		return fmt.Errorf("更新 Xray 节点记录失败: %w", err)
	}
	return nil
}

func (r *NodeRepository) DeleteByServerID(serverID string) error {
	_, err := r.db.Exec("DELETE FROM xray_nodes WHERE server_id = ?", serverID)
	return err
}

func (r *NodeRepository) Upsert(n *model.XrayNode) error {
	existing, err := r.GetByServerID(n.ServerID)
	if err != nil {
		return err
	}
	if existing != nil {
		n.ID = existing.ID
		return r.Update(n)
	}
	return r.Create(n)
}

