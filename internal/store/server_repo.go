package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"

	"github.com/google/uuid"
)

// ServerRepository handles persistence operations for servers
type ServerRepository struct {
	db *sql.DB
}

func NewServerRepository(db *sql.DB) *ServerRepository {
	return &ServerRepository{db: db}
}

// serverSelectColumns 是 servers 表的公共查询列。
//
// 抽出常量而非在 GetByID/List 各写一遍：新增列时若只改一处，
// 另一个函数会因 Scan 的参数个数与列数不匹配而报错——
// 或者更糟，若列数恰好相同则静默错位读入其他字段。
const serverSelectColumns = `id, name, host, ssh_port, auth_type, ssh_user,
	ssh_credential_encrypted, network_type, nat_port_range,
	detected_ipv4, detected_ipv6,
	country_code, country_name, geo_resolved_at, geo_resolved_ip,
	provider, provider_url, billing_price, billing_currency, billing_cycle, billing_start_at, expires_at,
	gfw_status_v4, gfw_status_v6, gfw_checked_at,
	traffic_limit_bytes, traffic_reset_day, traffic_calc_mode, public_visible, warp_enabled,
	stealth_report, stealth_interval_sec, stealth_conn_threshold, stealth_no_tunnel,
	status, ping_latency_ms, sort_order, created_at, updated_at`

// scanServer 扫描一行服务器记录。
// 入参必须与 serverSelectColumns 的列顺序严格一致。
func scanServer(rows interface{ Scan(...any) error }) (*model.Server, error) {
	var s model.Server
	var authType, netType, status string
	var natPortRange, detIPv4, detIPv6 sql.NullString
	var countryCode, countryName, geoResolvedIP sql.NullString
	var geoResolvedAt sql.NullTime
	var provider, providerURL, billingCurrency, billingCycle sql.NullString
	var billingPrice sql.NullFloat64
	var billingStartAt, expiresAt sql.NullTime
	var gfwStatusV4, gfwStatusV6 sql.NullString
	var gfwCheckedAt sql.NullTime
	var trafficLimitBytes, trafficResetDay, publicVisibleInt, warpEnabledInt sql.NullInt64
	var stealthReportInt, stealthIntervalInt, stealthThresholdInt, stealthNoTunnelInt sql.NullInt64
	var trafficCalcMode sql.NullString

	if err := rows.Scan(&s.ID, &s.Name, &s.Host, &s.SSHPort, &authType, &s.SSHUser,
		&s.SSHCredentialEncrypted, &netType, &natPortRange,
		&detIPv4, &detIPv6,
		&countryCode, &countryName, &geoResolvedAt, &geoResolvedIP,
		&provider, &providerURL, &billingPrice, &billingCurrency, &billingCycle, &billingStartAt, &expiresAt,
		&gfwStatusV4, &gfwStatusV6, &gfwCheckedAt,
		&trafficLimitBytes, &trafficResetDay, &trafficCalcMode, &publicVisibleInt, &warpEnabledInt,
		&stealthReportInt, &stealthIntervalInt, &stealthThresholdInt, &stealthNoTunnelInt,
		&status, &s.PingLatencyMs, &s.SortOrder, &s.CreatedAt, &s.UpdatedAt,
	); err != nil {
		return nil, err
	}

	s.AuthType = model.AuthType(authType)
	s.NetworkType = model.NetworkType(netType)
	s.Status = model.ServerStatus(status)
	if natPortRange.Valid {
		s.NATPortRange = natPortRange.String
	}
	if detIPv4.Valid {
		s.DetectedIPv4 = detIPv4.String
	}
	if detIPv6.Valid {
		s.DetectedIPv6 = detIPv6.String
	}
	if countryCode.Valid {
		s.CountryCode = countryCode.String
	}
	if countryName.Valid {
		s.CountryName = countryName.String
	}
	if geoResolvedAt.Valid {
		t := geoResolvedAt.Time
		s.GeoResolvedAt = &t
	}
	if geoResolvedIP.Valid {
		s.GeoResolvedIP = geoResolvedIP.String
	}
	if provider.Valid {
		s.Provider = provider.String
	}
	if providerURL.Valid {
		s.ProviderURL = providerURL.String
	}
	if billingPrice.Valid {
		s.BillingPrice = billingPrice.Float64
	}
	if billingCurrency.Valid {
		s.BillingCurrency = billingCurrency.String
	}
	if billingCycle.Valid {
		s.BillingCycle = billingCycle.String
	}
	if billingStartAt.Valid {
		t := billingStartAt.Time
		s.BillingStartAt = &t
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		s.ExpiresAt = &t
	}
	s.GFWStatusV4 = model.GFWStatusUnknown
	if gfwStatusV4.Valid && gfwStatusV4.String != "" {
		s.GFWStatusV4 = model.GFWStatus(gfwStatusV4.String)
	}
	s.GFWStatusV6 = model.GFWStatusUnknown
	if gfwStatusV6.Valid && gfwStatusV6.String != "" {
		s.GFWStatusV6 = model.GFWStatus(gfwStatusV6.String)
	}
	if gfwCheckedAt.Valid {
		t := gfwCheckedAt.Time
		s.GFWCheckedAt = &t
	}
	if trafficLimitBytes.Valid {
		s.TrafficLimitBytes = trafficLimitBytes.Int64
	}
	if trafficResetDay.Valid {
		s.TrafficResetDay = int(trafficResetDay.Int64)
	}
	s.TrafficCalcMode = model.NormalizeTrafficCalcMode(trafficCalcMode.String)
	s.PublicVisible = !publicVisibleInt.Valid || publicVisibleInt.Int64 != 0
	s.WARPEnabled = warpEnabledInt.Valid && warpEnabledInt.Int64 != 0
	s.StealthReport = stealthReportInt.Valid && stealthReportInt.Int64 != 0
	if stealthIntervalInt.Valid && stealthIntervalInt.Int64 > 0 {
		s.StealthIntervalSec = int(stealthIntervalInt.Int64)
	}
	if stealthThresholdInt.Valid && stealthThresholdInt.Int64 > 0 {
		s.StealthConnThreshold = int(stealthThresholdInt.Int64)
	}
	s.StealthNoTunnel = stealthNoTunnelInt.Valid && stealthNoTunnelInt.Int64 != 0
	s.HasCredential = len(s.SSHCredentialEncrypted) > 0
	return &s, nil
}

func (r *ServerRepository) Create(s *model.Server) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	s.CreatedAt = now
	s.UpdatedAt = now
	if s.Status == "" {
		s.Status = model.ServerStatusUnknown
	}
	if s.SSHCredentialEncrypted == nil {
		s.SSHCredentialEncrypted = []byte{}
	}

	if s.BillingCurrency == "" {
		s.BillingCurrency = "USD"
	}

	if s.GFWStatusV4 == "" {
		s.GFWStatusV4 = model.GFWStatusUnknown
	}
	if s.GFWStatusV6 == "" {
		s.GFWStatusV6 = model.GFWStatusUnknown
	}

	if s.SortOrder <= 0 {
		var maxOrder sql.NullInt64
		_ = r.db.QueryRow("SELECT MAX(sort_order) FROM servers").Scan(&maxOrder)
		if maxOrder.Valid {
			s.SortOrder = int(maxOrder.Int64) + 1
		} else {
			s.SortOrder = 0
		}
	}

	s.TrafficCalcMode = model.NormalizeTrafficCalcMode(s.TrafficCalcMode)
	publicInt := 0
	if s.PublicVisible {
		publicInt = 1
	}
	stealthInt := 0
	stealthNoTunnelInt := 0
	if s.StealthReport {
		stealthInt = 1
		s.StealthIntervalSec = model.NormalizeStealthIntervalSec(s.StealthIntervalSec)
		s.StealthConnThreshold = model.NormalizeStealthConnThreshold(s.StealthConnThreshold)
		if s.StealthNoTunnel {
			stealthNoTunnelInt = 1
		}
	}

	query := `
	INSERT INTO servers (
		id, name, host, ssh_port, auth_type, ssh_user,
		ssh_credential_encrypted, network_type, nat_port_range,
		detected_ipv4, detected_ipv6,
		country_code, country_name, geo_resolved_at, geo_resolved_ip,
		provider, provider_url, billing_price, billing_currency, billing_cycle, billing_start_at, expires_at,
		gfw_status_v4, gfw_status_v6, gfw_checked_at,
		traffic_limit_bytes, traffic_reset_day, traffic_calc_mode, public_visible,
		stealth_report, stealth_interval_sec, stealth_conn_threshold, stealth_no_tunnel,
		status, ping_latency_ms, sort_order, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := r.db.Exec(query,
		s.ID, s.Name, s.Host, s.SSHPort, string(s.AuthType), s.SSHUser,
		s.SSHCredentialEncrypted, string(s.NetworkType), s.NATPortRange,
		s.DetectedIPv4, s.DetectedIPv6,
		nullStr(s.CountryCode), nullStr(s.CountryName), nullTime(s.GeoResolvedAt), nullStr(s.GeoResolvedIP),
		s.Provider, s.ProviderURL, s.BillingPrice, s.BillingCurrency, s.BillingCycle, nullTime(s.BillingStartAt), nullTime(s.ExpiresAt),
		string(s.GFWStatusV4), string(s.GFWStatusV6), nullTime(s.GFWCheckedAt),
		s.TrafficLimitBytes, s.TrafficResetDay, s.TrafficCalcMode, publicInt,
		stealthInt, s.StealthIntervalSec, s.StealthConnThreshold, stealthNoTunnelInt,
		string(s.Status), s.PingLatencyMs, s.SortOrder, s.CreatedAt, s.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("插入服务器记录失败: %w", err)
	}
	return nil
}

func (r *ServerRepository) GetByID(id string) (*model.Server, error) {
	query := `SELECT ` + serverSelectColumns + ` FROM servers WHERE id = ?`
	s, err := scanServer(r.db.QueryRow(query, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询服务器记录失败: %w", err)
	}
	return s, nil
}

func (r *ServerRepository) List() ([]*model.Server, error) {
	query := `SELECT ` + serverSelectColumns + ` FROM servers ORDER BY sort_order ASC, created_at ASC, rowid ASC`
	rows, err := r.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("查询服务器列表失败: %w", err)
	}
	defer rows.Close()

	list := []*model.Server{}
	for rows.Next() {
		s, err := scanServer(rows)
		if err != nil {
			return nil, fmt.Errorf("解析服务器记录失败: %w", err)
		}
		list = append(list, s)
	}
	return list, nil
}

func (r *ServerRepository) Update(s *model.Server) error {
	s.UpdatedAt = time.Now().UTC()
	if s.SSHCredentialEncrypted == nil {
		s.SSHCredentialEncrypted = []byte{}
	}
	// 注意：地理字段刻意**不**在此更新。它们由独立的解析任务维护，
	// 若被这里用内存中的旧值覆盖，会把刚解析出的结果抹掉
	// （典型场景：Agent 心跳更新 detected_ipv4 时顺手调Update）。
	if s.BillingCurrency == "" {
		s.BillingCurrency = "USD"
	}
	s.TrafficCalcMode = model.NormalizeTrafficCalcMode(s.TrafficCalcMode)
	publicInt := 0
	if s.PublicVisible {
		publicInt = 1
	}
	stealthInt := 0
	stealthNoTunnelInt := 0
	if s.StealthReport {
		stealthInt = 1
		s.StealthIntervalSec = model.NormalizeStealthIntervalSec(s.StealthIntervalSec)
		s.StealthConnThreshold = model.NormalizeStealthConnThreshold(s.StealthConnThreshold)
		if s.StealthNoTunnel {
			stealthNoTunnelInt = 1
		}
	}
	query := `
	UPDATE servers SET
		name = ?, host = ?, ssh_port = ?, auth_type = ?, ssh_user = ?,
		ssh_credential_encrypted = ?, network_type = ?, nat_port_range = ?,
		detected_ipv4 = ?, detected_ipv6 = ?,
		provider = ?, provider_url = ?, billing_price = ?, billing_currency = ?, billing_cycle = ?,
		billing_start_at = ?, expires_at = ?,
		traffic_limit_bytes = ?, traffic_reset_day = ?, traffic_calc_mode = ?, public_visible = ?,
		stealth_report = ?, stealth_interval_sec = ?, stealth_conn_threshold = ?, stealth_no_tunnel = ?,
		status = ?, ping_latency_ms = ?, sort_order = ?, updated_at = ?
	WHERE id = ?
	`
	_, err := r.db.Exec(query,
		s.Name, s.Host, s.SSHPort, string(s.AuthType), s.SSHUser,
		s.SSHCredentialEncrypted, string(s.NetworkType), s.NATPortRange,
		s.DetectedIPv4, s.DetectedIPv6,
		s.Provider, s.ProviderURL, s.BillingPrice, s.BillingCurrency, s.BillingCycle,
		nullTime(s.BillingStartAt), nullTime(s.ExpiresAt),
		s.TrafficLimitBytes, s.TrafficResetDay, s.TrafficCalcMode, publicInt,
		stealthInt, s.StealthIntervalSec, s.StealthConnThreshold, stealthNoTunnelInt,
		string(s.Status), s.PingLatencyMs, s.SortOrder, s.UpdatedAt,
		s.ID,
	)
	if err != nil {
		return fmt.Errorf("更新服务器记录失败: %w", err)
	}

	// 若服务器改名，同步刷新该机器上所有节点（支持多协议）的 ShareLink
	_ = r.syncNodeShareLinks(s.ID, "", s.Name)
	return nil
}

// UpdateSortOrders 批量更新服务器的手动排序权重。
// 按照传入的 serverIDs 切片顺序依次赋予递增的 sort_order (0, 1, 2, ...)。
func (r *ServerRepository) UpdateSortOrders(serverIDs []string) error {
	if len(serverIDs) == 0 {
		return nil
	}
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("开启排序事务失败: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare("UPDATE servers SET sort_order = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?")
	if err != nil {
		return fmt.Errorf("预编译排序语句失败: %w", err)
	}
	defer stmt.Close()

	for i, id := range serverIDs {
		if _, err := stmt.Exec(i, id); err != nil {
			return fmt.Errorf("更新服务器 %s 排序失败: %w", id, err)
		}
	}
	return tx.Commit()
}

// UpdateGeo 单独更新地理归属字段。
//
// 独立于 Update 是必需的：Update 会被心跳/部署流程高频调用，
// 那里拿到的 Server 对象通常是**部分字段**的快照。让它顺带写地理字段，
// 会用陈旧值覆盖刚解析出的结果。
//
// 只写成功解析的字段；调用方解析失败时不应调用本方法，
// 这样旧国旗得以保留（不清空）。
func (r *ServerRepository) UpdateGeo(id, countryCode, countryName, resolvedIP string, at time.Time) error {
	query := `
	UPDATE servers SET
		country_code = ?, country_name = ?, geo_resolved_ip = ?,
		geo_resolved_at = ?, updated_at = ?
	WHERE id = ?`
	if _, err := r.db.Exec(query,
		countryCode, countryName, resolvedIP, at.UTC(), time.Now().UTC(), id,
	); err != nil {
		return fmt.Errorf("更新服务器地理归属失败: %w", err)
	}

	// 同步刷新该机器上所有节点（支持多协议）的 ShareLink
	_ = r.syncNodeShareLinks(id, countryCode, "")
	return nil
}

// syncNodeShareLinks 同步更新指定服务器下各节点的 ShareLink 标题命名
func (r *ServerRepository) syncNodeShareLinks(serverID, countryCode, serverName string) error {
	rows, err := r.db.Query(`
		SELECT n.id, n.share_link, n.protocol, s.country_code, s.name
		FROM xray_nodes n
		JOIN servers s ON n.server_id = s.id
		WHERE s.id = ?`, serverID)
	if err != nil {
		return err
	}
	defer rows.Close()

	type nodeRow struct {
		id         string
		link       string
		proto      string
		cc         string
		serverName string
	}
	var nodeRows []nodeRow
	for rows.Next() {
		var nr nodeRow
		if err := rows.Scan(&nr.id, &nr.link, &nr.proto, &nr.cc, &nr.serverName); err == nil && nr.link != "" {
			nodeRows = append(nodeRows, nr)
		}
	}

	multiNode := len(nodeRows) > 1
	for _, nr := range nodeRows {
		cc := nr.cc
		if countryCode != "" {
			cc = countryCode
		}
		name := nr.serverName
		if serverName != "" {
			name = serverName
		}
		expectedName := model.FormatNodeNameForNode(cc, name, model.ProtocolType(nr.proto), nr.link, multiNode)
		updatedLink := model.UpdateShareLinkNodeName(nr.link, expectedName)
		if updatedLink != nr.link {
			_, _ = r.db.Exec(`UPDATE xray_nodes SET share_link = ?, updated_at = ? WHERE id = ?`, updatedLink, time.Now().UTC(), nr.id)
		}
	}
	return nil
}

func (r *ServerRepository) UpdateStatus(id string, status model.ServerStatus, latencyMs int64) error {
	query := `UPDATE servers SET status = ?, ping_latency_ms = ?, updated_at = ? WHERE id = ?`
	_, err := r.db.Exec(query, string(status), latencyMs, time.Now().UTC(), id)
	return err
}

// UpdateGFWStatus 单独更新 GFW 阻断检测状态及检测时间
func (r *ServerRepository) UpdateGFWStatus(id string, v4Status, v6Status model.GFWStatus, at time.Time) error {
	if v4Status == "" {
		v4Status = model.GFWStatusUnknown
	}
	if v6Status == "" {
		v6Status = model.GFWStatusUnknown
	}
	query := `
	UPDATE servers SET
		gfw_status_v4 = ?, gfw_status_v6 = ?, gfw_checked_at = ?, updated_at = ?
	WHERE id = ?`
	_, err := r.db.Exec(query, string(v4Status), string(v6Status), at.UTC(), time.Now().UTC(), id)
	if err != nil {
		return fmt.Errorf("更新 GFW 阻断状态失败: %w", err)
	}
	return nil
}

func (r *ServerRepository) Delete(id string) error {
	_, err := r.db.Exec("DELETE FROM servers WHERE id = ?", id)
	return err
}

// GetWARPConfig 解密并读取指定服务器的节点级 WARP 分流配置。
func (r *ServerRepository) GetWARPConfig(serverID string, crypto *config.CryptoService) (*model.ServerWARPConfig, error) {
	var enc []byte
	var enabledInt int
	err := r.db.QueryRow(`SELECT warp_enabled, warp_config_encrypted FROM servers WHERE id = ?`, serverID).Scan(&enabledInt, &enc)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("服务器不存在")
	}
	if err != nil {
		return nil, fmt.Errorf("读取服务器 WARP 配置失败: %w", err)
	}
	if len(enc) == 0 {
		cfg := model.DefaultServerWARPConfig()
		cfg.Enabled = enabledInt != 0
		return cfg, nil
	}
	if crypto == nil {
		return nil, fmt.Errorf("缺少加密服务，无法解密 WARP 配置")
	}
	raw, err := crypto.DecryptString(enc)
	if err != nil {
		return nil, fmt.Errorf("解密 WARP 配置失败: %w", err)
	}
	var cfg model.ServerWARPConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, fmt.Errorf("解析 WARP 配置失败: %w", err)
	}
	cfg.Enabled = enabledInt != 0
	cfg.Normalize()
	return &cfg, nil
}

// SaveWARPConfig 加密持久化指定服务器的 WARP 分流配置并同步 warp_enabled 状态。
func (r *ServerRepository) SaveWARPConfig(serverID string, cfg *model.ServerWARPConfig, crypto *config.CryptoService) error {
	if cfg == nil {
		cfg = model.DefaultServerWARPConfig()
	}
	cfg.Normalize()
	if crypto == nil {
		return fmt.Errorf("缺少加密服务，拒绝以明文保存 WARP 配置")
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	enc, err := crypto.EncryptString(string(raw))
	if err != nil {
		return fmt.Errorf("加密 WARP 配置失败: %w", err)
	}
	enabledInt := 0
	if cfg.Enabled {
		enabledInt = 1
	}
	res, err := r.db.Exec(
		`UPDATE servers SET warp_enabled = ?, warp_config_encrypted = ?, updated_at = ? WHERE id = ?`,
		enabledInt, enc, time.Now().UTC(), serverID,
	)
	if err != nil {
		return fmt.Errorf("保存 WARP 配置失败: %w", err)
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return fmt.Errorf("目标服务器不存在")
	}
	return nil
}
