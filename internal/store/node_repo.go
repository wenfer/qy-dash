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
	query := `SELECT ` + nodeColumns + ` FROM xray_nodes WHERE server_id = ?`

	n, err := scanNode(r.db.QueryRow(query, serverID).Scan)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询 Xray 节点记录失败: %w", err)
	}
	return n, nil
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

// scanNode 从一行结果集中组装 XrayNode，处理可空字段
func scanNode(scan func(dest ...any) error) (*model.XrayNode, error) {
	var n model.XrayNode
	var protocol string
	var isRunningInt int
	var domain, cfV4, cfV6, shareLink, version sql.NullString
	var lastDeployed sql.NullTime

	if err := scan(&n.ID, &n.ServerID, &protocol, &n.ListenPort, &n.UUID, &n.Flow,
		&n.ServerName, &n.PublicKey, &n.PrivateKeyEncrypted, &n.ShortID,
		&domain, &cfV4, &cfV6, &shareLink,
		&isRunningInt, &version, &lastDeployed, &n.CreatedAt, &n.UpdatedAt); err != nil {
		return nil, err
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

const nodeColumns = `id, server_id, protocol, listen_port, uuid, flow,
	       server_name, public_key, private_key_encrypted, short_id,
	       domain, cf_record_id_v4, cf_record_id_v6, share_link,
	       is_running, installed_version, last_deployed_at, created_at, updated_at`

// ListWithDomain returns every node that has a Cloudflare-bound domain.
// These are exactly the nodes that DDNS must keep in sync.
func (r *NodeRepository) ListWithDomain() ([]*model.XrayNode, error) {
	query := `SELECT ` + nodeColumns + `
	FROM xray_nodes
	WHERE domain IS NOT NULL AND TRIM(domain) != ''`

	rows, err := r.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("查询已绑定域名的节点失败: %w", err)
	}
	defer rows.Close()

	out := []*model.XrayNode{}
	for rows.Next() {
		n, err := scanNode(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("读取节点记录失败: %w", err)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// NodesByServerID 一次性取出全部节点并按 server_id 建索引。
//
// 用于替代「遍历 server 逐个 GetByServerID」的 N+1 写法：
// 面板列表、全局概览、TUI 刷新都是每轮遍历全部 server，
// 节点数一多就是 N 次全表扫（server_id 虽已加索引，逐次往返的代价仍在）。
func (r *NodeRepository) NodesByServerID() (map[string]*model.XrayNode, error) {
	rows, err := r.db.Query(`SELECT ` + nodeColumns + ` FROM xray_nodes ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("批量查询节点失败: %w", err)
	}
	defer rows.Close()

	out := make(map[string]*model.XrayNode)
	for rows.Next() {
		n, err := scanNode(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("读取节点记录失败: %w", err)
		}
		// 理论上 server_id 一对一（Upsert 保证）；若出现重复，保留首条，
		// 与 GetByServerID 的「取任一条」行为一致且结果确定。
		if _, exists := out[n.ServerID]; !exists {
			out[n.ServerID] = n
		}
	}
	return out, rows.Err()
}

// ListWithShareLink returns every node that has a client share link.
// These are exactly the nodes the subscription builtin source aggregates.
func (r *NodeRepository) ListWithShareLink() ([]*model.XrayNode, error) {
	query := `SELECT ` + nodeColumns + `
	FROM xray_nodes
	WHERE share_link IS NOT NULL AND TRIM(share_link) != ''`

	rows, err := r.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("查询带分享链接的节点失败: %w", err)
	}
	defer rows.Close()

	out := []*model.XrayNode{}
	for rows.Next() {
		n, err := scanNode(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("读取节点记录失败: %w", err)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// UpdateCFPointer stores the DNS record IDs returned by Cloudflare after a sync.
func (r *NodeRepository) UpdateCFPointer(nodeID, recordIDV4, recordIDV6 string) error {
	_, err := r.db.Exec(
		"UPDATE xray_nodes SET cf_record_id_v4 = ?, cf_record_id_v6 = ?, updated_at = ? WHERE id = ?",
		recordIDV4, recordIDV6, time.Now().UTC(), nodeID)
	if err != nil {
		return fmt.Errorf("更新节点 DNS 记录指针失败: %w", err)
	}
	return nil
}

// UpdateRuntimeState 局部更新节点的「运行期状态」字段。
//
// 与 Update 的区别是本方法**不触碰** private_key_encrypted、domain、
// cf_record_id_v4/v6、last_deployed_at —— 这些是部署期一次性写入的资产，
// 由控制面维护。探测/热更新路径只需要同步远端实际在跑的配置，
// 若用全字段 Update 会把这些字段的零值覆盖回去，后果是：
//   - Reality 私钥被清空 → 下次热修改判定私钥为空而静默轮换密钥对，
//     所有已分发的订阅链接立即失效且用户无感知
//   - domain 被清空 → 节点退出 DDNS 管理（ListWithDomain 按 domain 非空过滤），
//     IP 漂移不再修复
//   - cf_record_id 被清空 → 卸载时只能退化为按记录名扫描兜底
func (r *NodeRepository) UpdateRuntimeState(id string, port int, uuid, flow, serverName,
	publicKey, shortID, shareLink string, running bool, version string) error {
	isRunningInt := 0
	if running {
		isRunningInt = 1
	}
	query := `
	UPDATE xray_nodes SET
		listen_port = ?, uuid = ?, flow = ?, server_name = ?,
		public_key = ?, short_id = ?, share_link = ?,
		is_running = ?, installed_version = ?, updated_at = ?
	WHERE id = ?
	`
	if _, err := r.db.Exec(query, port, uuid, flow, serverName,
		publicKey, shortID, nullStr(shareLink), isRunningInt, version,
		time.Now().UTC(), id); err != nil {
		return fmt.Errorf("更新节点运行期状态失败: %w", err)
	}
	return nil
}

// UpsertIfAbsent 仅在节点不存在时创建；已存在则不做任何写入。
// 供只读探测路径使用——探测不应产生写副作用。
func (r *NodeRepository) UpsertIfAbsent(n *model.XrayNode) error {
	existing, err := r.GetByServerID(n.ServerID)
	if err != nil {
		return err
	}
	if existing != nil {
		return nil
	}
	return r.Create(n)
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
