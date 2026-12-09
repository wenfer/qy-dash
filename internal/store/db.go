package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"qy-dash/internal/model"

	_ "modernc.org/sqlite"
)

// InitDB initializes the SQLite database at dbPath and creates required tables.
// If dbPath is empty, it defaults to ~/.qy-dash/qy-dash.db (with ~/.qy-xray/qy-xray.db backward compatibility).
func InitDB(dbPath string) (*sql.DB, error) {
	if dbPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("无法获取用户根目录: %w", err)
		}
		newDir := filepath.Join(home, ".qy-dash")
		oldDir := filepath.Join(home, ".qy-xray")
		oldDB := filepath.Join(oldDir, "qy-xray.db")
		newDB := filepath.Join(newDir, "qy-dash.db")

		if _, err := os.Stat(newDB); err == nil {
			dbPath = newDB
		} else if _, err := os.Stat(oldDB); err == nil {
			dbPath = oldDB
		} else {
			if err := os.MkdirAll(newDir, 0700); err != nil {
				return nil, fmt.Errorf("创建存储目录失败: %w", err)
			}
			dbPath = newDB
		}
	} else {
		dir := filepath.Dir(dbPath)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, fmt.Errorf("创建存储目录失败: %w", err)
		}
	}

	isMemory := dbPath == ":memory:" || strings.HasPrefix(dbPath, "file::memory:")
	dsn := dbPath
	if !isMemory {
		sep := "?"
		if strings.Contains(dbPath, "?") {
			sep = "&"
		}
		// Attach connection-scoped PRAGMAs via DSN so every connection in the pool
		// inherits WAL, foreign_keys, busy_timeout, and synchronous=NORMAL.
		dsn = dbPath + sep + "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)"
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite 数据库失败: %w", err)
	}

	if isMemory {
		db.SetMaxOpenConns(1)
		for _, p := range []string{"PRAGMA foreign_keys=ON;", "PRAGMA busy_timeout=5000;"} {
			if _, err := db.Exec(p); err != nil {
				db.Close()
				return nil, fmt.Errorf("配置 PRAGMA 失败: %w", err)
			}
		}
	} else {
		// WAL allows concurrent readers alongside writers when connection PRAGMAs are DSN-bound.
		db.SetMaxOpenConns(4)
		db.SetMaxIdleConns(4)
	}

	if err := migrateSchema(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("执行数据库迁移失败: %w", err)
	}

	return db, nil
}

func migrateSchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS servers (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		host TEXT NOT NULL,
		ssh_port INTEGER NOT NULL DEFAULT 22,
		auth_type TEXT NOT NULL,
		ssh_user TEXT NOT NULL DEFAULT 'root',
		ssh_credential_encrypted BLOB,
		network_type TEXT NOT NULL,
		nat_port_range TEXT,
		detected_ipv4 TEXT,
		detected_ipv6 TEXT,
		provider TEXT DEFAULT '',
		provider_url TEXT DEFAULT '',
		billing_price REAL DEFAULT 0,
		billing_currency TEXT DEFAULT 'USD',
		billing_cycle TEXT DEFAULT '',
		billing_start_at DATETIME,
		expires_at DATETIME,
		gfw_status_v4 TEXT DEFAULT 'unknown',
		gfw_status_v6 TEXT DEFAULT 'unknown',
		gfw_checked_at DATETIME,
		status TEXT NOT NULL DEFAULT 'unknown',
		ping_latency_ms INTEGER DEFAULT -1,
		sort_order INTEGER DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS xray_nodes (
		id TEXT PRIMARY KEY,
		server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
		protocol TEXT NOT NULL DEFAULT 'vless_reality',
		core TEXT NOT NULL DEFAULT 'xray',
		transport TEXT NOT NULL DEFAULT 'tcp',
		listen_port INTEGER NOT NULL,
		uuid TEXT NOT NULL,
		flow TEXT DEFAULT 'xtls-rprx-vision',
		server_name TEXT NOT NULL,
		public_key TEXT NOT NULL,
		private_key_encrypted BLOB NOT NULL,
		credential_encrypted BLOB,
		tls_mode TEXT NOT NULL DEFAULT 'reality',
		short_id TEXT NOT NULL,
		domain TEXT,
		cf_record_id_v4 TEXT,
		cf_record_id_v6 TEXT,
		ddns_enabled INTEGER NOT NULL DEFAULT 0,
		share_link TEXT,
		is_running INTEGER DEFAULT 0,
		installed_version TEXT,
		last_deployed_at DATETIME,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value_encrypted BLOB NOT NULL,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	-- 订阅转换模块
	CREATE TABLE IF NOT EXISTS sub_sources (
		id                  TEXT PRIMARY KEY,
		name                TEXT NOT NULL,
		prefix              TEXT NOT NULL DEFAULT '',
		source_type         TEXT NOT NULL DEFAULT 'remote',
		url_encrypted       BLOB,
		format              TEXT NOT NULL DEFAULT 'auto',
		enabled             INTEGER DEFAULT 1,
		sort_order          INTEGER DEFAULT 0,
		request_headers     TEXT,
		timeout_sec         INTEGER DEFAULT 15,
		proxy_mode          TEXT NOT NULL DEFAULT 'direct',
		probe_mode          TEXT NOT NULL DEFAULT 'direct',
		last_fetch_at       DATETIME,
		last_success_at     DATETIME,
		last_status         TEXT DEFAULT 'never',
		last_error          TEXT,
		last_etag           TEXT,
		last_userinfo       TEXT,
		node_count          INTEGER DEFAULT 0,
		content_hash        TEXT,
		created_at          DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at          DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS conversion_rules (
		id                TEXT PRIMARY KEY,
		name              TEXT NOT NULL,
		description       TEXT,
		include_keywords  TEXT DEFAULT '',
		exclude_keywords  TEXT DEFAULT '',
		protocols         TEXT DEFAULT '',
		filter_expired    INTEGER DEFAULT 1,
		filter_invalid    INTEGER DEFAULT 1,
		filter_emoji      INTEGER DEFAULT 1,
		dedup_by          TEXT DEFAULT 'host_port',
		rename_template   TEXT,
		keep_original_name INTEGER DEFAULT 0,
		sort_by           TEXT DEFAULT 'source',
		max_nodes         INTEGER DEFAULT 0,
		sort_order        INTEGER DEFAULT 0,
		script            TEXT,
		embed_local_nodes INTEGER DEFAULT 0,
		dialer_proxy      TEXT DEFAULT '',
		created_at        DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at        DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS sub_outputs (
		id                    TEXT PRIMARY KEY,
		name                  TEXT NOT NULL,
		token                 TEXT NOT NULL UNIQUE,
		format                TEXT NOT NULL DEFAULT 'v2ray',
		source_ids            TEXT NOT NULL,
		rule_ids              TEXT NOT NULL DEFAULT '[]',
		profile_id            TEXT DEFAULT '',
		strip_prefix          TEXT DEFAULT '',
		strip_emoji           INTEGER DEFAULT 1,
		cache_ttl_sec         INTEGER DEFAULT 300,
		enabled               INTEGER DEFAULT 1,
		traffic_limit_bytes   INTEGER DEFAULT 0,
		traffic_used_bytes    INTEGER DEFAULT 0,
		traffic_expire_at     DATETIME,
		over_quota_action     TEXT DEFAULT 'block',
		traffic_reset_day     INTEGER DEFAULT 0,
		traffic_last_reset_at DATETIME,
		hit_count             INTEGER DEFAULT 0,
		last_access_at        DATETIME,
		created_at            DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at            DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	-- 索引：xray_nodes.server_id 是外键列，SQLite **不会**为外键自动建索引，
	-- 而它恰好在热点路径上——探针每节点每 3 秒调一次 GetByServerID。
	-- 无索引时每次都是全表扫，节点数越多心跳越慢。
	CREATE INDEX IF NOT EXISTS idx_xray_nodes_server_id ON xray_nodes(server_id);

	CREATE TABLE IF NOT EXISTS sub_cache (
		cache_key    TEXT PRIMARY KEY,
		payload      BLOB NOT NULL,
		content_type TEXT NOT NULL,
		etag         TEXT,
		node_count   INTEGER DEFAULT 0,
		expires_at   DATETIME NOT NULL,
		updated_at   DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	-- 输出整形方案：策略组 + 分流规则。
	--
	-- groups / rules 是 JSON，但**只在 Go 侧 json.Unmarshal**，不经 json_each。
	-- 因此不需要 rule_ids / source_ids 那套 safeXxx() SQL 片段与启动自愈：
	-- 脏数据在扫描时归一为空切片即可，不会阻塞启动迁移。
	CREATE TABLE IF NOT EXISTS sub_profiles (
		id             TEXT PRIMARY KEY,
		name           TEXT NOT NULL,
		description    TEXT,
		groups         TEXT NOT NULL DEFAULT '[]',
		rules          TEXT NOT NULL DEFAULT '[]',
		rule_providers TEXT NOT NULL DEFAULT '[]',
		node_pipeline  TEXT NOT NULL DEFAULT '',
		created_at     DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at     DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	-- 订阅源节点缓存（包含外部机场与自建节点，定时异步更新，请求直接命中）
	CREATE TABLE IF NOT EXISTS sub_source_nodes (
		source_id   TEXT PRIMARY KEY,
		nodes_json  TEXT NOT NULL,
		updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	-- 节点送中与存活检测结果缓存（后台异步探测打标，订阅构建 O(1) 过滤）
	CREATE TABLE IF NOT EXISTS sub_songzhong_status (
		node_key     TEXT PRIMARY KEY,
		is_songzhong INTEGER NOT NULL DEFAULT 0,
		reason       TEXT DEFAULT '',
		is_alive     INTEGER NOT NULL DEFAULT 1,
		latency_ms   REAL NOT NULL DEFAULT 0,
		check_error  TEXT DEFAULT '',
		weight       REAL NOT NULL DEFAULT 0,
		checked_at   DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	`
	_, err := db.Exec(schema)
	if err != nil {
		return err
	}
	if err := migrateSubSchema(db); err != nil {
		return err
	}
	if err := migrateGeoSchema(db); err != nil {
		return err
	}
	if err := migrateBillingSchema(db); err != nil {
		return err
	}
	if err := migrateGFWSchema(db); err != nil {
		return err
	}
	if err := migrateSortOrderSchema(db); err != nil {
		return err
	}
	if err := migrateProxyNodeSchema(db); err != nil {
		return err
	}
	if err := migrateTrafficSchema(db); err != nil {
		return err
	}
	if err := migrateAIAgentSchema(db); err != nil {
		return err
	}
	if err := migrateScriptSchema(db); err != nil {
		return err
	}
	if err := migrateServerQuotaAndPublicSchema(db); err != nil {
		return err
	}
	if err := migrateMetricsHistorySchema(db); err != nil {
		return err
	}
	if err := migratePingTasksSchema(db); err != nil {
		return err
	}
	if err := migrateAutomationSchema(db); err != nil {
		return err
	}
	if err := migrateProtocolEnhancementsSchema(db); err != nil {
		return err
	}

	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS revoked_tokens (
			token_hash TEXT PRIMARY KEY,
			expires_at DATETIME NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_revoked_tokens_expires_at ON revoked_tokens(expires_at);

		CREATE TABLE IF NOT EXISTS nq_test_results (
			id           TEXT PRIMARY KEY,
			server_id    TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
			server_name  TEXT NOT NULL DEFAULT '',
			status       TEXT NOT NULL DEFAULT 'running',
			stage        TEXT NOT NULL DEFAULT '',
			options_json TEXT NOT NULL DEFAULT '{}',
			report_url   TEXT NOT NULL DEFAULT '',
			raw_output   TEXT NOT NULL DEFAULT '',
			error        TEXT NOT NULL DEFAULT '',
			started_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			finished_at  DATETIME,
			duration_ms  INTEGER NOT NULL DEFAULT 0
		);
		CREATE INDEX IF NOT EXISTS idx_nq_test_results_server_started ON nq_test_results(server_id, started_at DESC);
	`); err != nil {
		return fmt.Errorf("初始化安全与 NQ 扩展表失败: %w", err)
	}
	return migrateNodeCountryPrefix(db)
}

func migrateTrafficSchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS server_traffic_daily (
		server_id   TEXT NOT NULL,
		date        TEXT NOT NULL,
		bytes_sent  INTEGER NOT NULL DEFAULT 0,
		bytes_recv  INTEGER NOT NULL DEFAULT 0,
		updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (server_id, date)
	);
	CREATE INDEX IF NOT EXISTS idx_traffic_daily_date ON server_traffic_daily(date);
	`
	_, err := db.Exec(schema)
	return err
}

var proxyNodeColumns = []struct{ name, ddl string }{
	{"core", "ALTER TABLE xray_nodes ADD COLUMN core TEXT NOT NULL DEFAULT 'xray'"},
	{"transport", "ALTER TABLE xray_nodes ADD COLUMN transport TEXT NOT NULL DEFAULT 'tcp'"},
	{"credential_encrypted", "ALTER TABLE xray_nodes ADD COLUMN credential_encrypted BLOB"},
	{"tls_mode", "ALTER TABLE xray_nodes ADD COLUMN tls_mode TEXT NOT NULL DEFAULT 'reality'"},
}

// migrateProxyNodeSchema 将历史上的单 Xray 节点表平滑扩展为多核心、多协议节点表。
// 表名暂不重命名，避免破坏存量订阅与第三方只读集成。
func migrateProxyNodeSchema(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("开启代理节点字段迁移事务失败: %w", err)
	}
	defer tx.Rollback()
	for _, col := range proxyNodeColumns {
		if hasColumn(tx, "xray_nodes", col.name) {
			continue
		}
		if _, err := tx.Exec(col.ddl); err != nil {
			return fmt.Errorf("迁移 xray_nodes.%s 失败: %w", col.name, err)
		}
	}
	// 纠正存量表中因 DEFAULT 'xray' 导致的 Hysteria2 核心归属错误
	if _, err := tx.Exec("UPDATE xray_nodes SET core = 'sing-box' WHERE protocol = 'hysteria2' AND (core != 'sing-box' OR core IS NULL OR core = '')"); err != nil {
		return fmt.Errorf("修正 Hysteria2 节点 core 归属失败: %w", err)
	}
	return tx.Commit()
}

// migrateNodeCountryPrefix 自动扫描存量 xray_nodes 记录，
// 为已有国家代码的服务器自动补全或规范化节点的国家前缀与协议类型后缀（双协议时补全后缀，单节点保留简洁前缀）。
func migrateNodeCountryPrefix(db *sql.DB) error {
	rows, err := db.Query(`
		SELECT n.id, n.server_id, n.share_link, n.protocol, s.country_code, s.name
		FROM xray_nodes n
		JOIN servers s ON n.server_id = s.id
		WHERE s.country_code IS NOT NULL AND s.country_code != '' AND n.share_link IS NOT NULL AND n.share_link != ''
	`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	type nodeRow struct {
		id       string
		serverID string
		link     string
		proto    string
		cc       string
		name     string
	}
	var nodeRows []nodeRow
	serverCounts := make(map[string]int)

	for rows.Next() {
		var r nodeRow
		if err := rows.Scan(&r.id, &r.serverID, &r.link, &r.proto, &r.cc, &r.name); err != nil {
			continue
		}
		nodeRows = append(nodeRows, r)
		serverCounts[r.serverID]++
	}

	type pendingUpdate struct {
		id   string
		link string
	}
	var updates []pendingUpdate

	for _, r := range nodeRows {
		multiNode := serverCounts[r.serverID] > 1
		expectedName := model.FormatNodeNameForNode(r.cc, r.name, model.ProtocolType(r.proto), r.link, multiNode)
		updatedLink := model.UpdateShareLinkNodeName(r.link, expectedName)
		if updatedLink != r.link {
			updates = append(updates, pendingUpdate{id: r.id, link: updatedLink})
		}
	}

	for _, u := range updates {
		_, _ = db.Exec(`UPDATE xray_nodes SET share_link = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, u.link, u.id)
	}

	return nil
}

// ============================================================
// 地理归属字段迁移
//
// servers 是已存在的表，CREATE TABLE IF NOT EXISTS 不会改结构，
// 新增列必须写显式 ALTER TABLE ADD COLUMN。
//
// 挂在 servers 而非 xray_nodes：出口公网 IP 是服务器级属性，
// 一台机器部署多个 Xray 节点时共享同一个 IP（见 model.Server 注释）。
// ============================================================

// geoColumns 是需要新增到 servers 的列。
//
// 一律可为空且无默认值约束：存量行升级后country_code 为空，
// 由后台解析任务按需填充，不阻塞启动。
var geoColumns = []struct{ name, ddl string }{
	{"country_code", "ALTER TABLE servers ADD COLUMN country_code TEXT"},
	{"country_name", "ALTER TABLE servers ADD COLUMN country_name TEXT"},
	{"geo_resolved_at", "ALTER TABLE servers ADD COLUMN geo_resolved_at DATETIME"},
	{"geo_resolved_ip", "ALTER TABLE servers ADD COLUMN geo_resolved_ip TEXT"},
}

// migrateGeoSchema 为 servers 表补充地理归属列。
//
// 整段包在事务里，且对已存在的列跳过，因此可重复执行（启动时每次都会跑）。
func migrateGeoSchema(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("开启地理字段迁移事务失败: %w", err)
	}
	defer tx.Rollback()

	for _, col := range geoColumns {
		if hasColumn(tx, "servers", col.name) {
			continue
		}
		if _, err := tx.Exec(col.ddl); err != nil {
			return fmt.Errorf("迁移 servers.%s 失败: %w", col.name, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交地理字段迁移事务失败: %w", err)
	}
	return nil
}

// ============================================================
// VPS 商家与账单续费字段迁移
// ============================================================

var billingColumns = []struct{ name, ddl string }{
	{"provider", "ALTER TABLE servers ADD COLUMN provider TEXT DEFAULT ''"},
	{"provider_url", "ALTER TABLE servers ADD COLUMN provider_url TEXT DEFAULT ''"},
	{"billing_price", "ALTER TABLE servers ADD COLUMN billing_price REAL DEFAULT 0"},
	{"billing_currency", "ALTER TABLE servers ADD COLUMN billing_currency TEXT DEFAULT 'USD'"},
	{"billing_cycle", "ALTER TABLE servers ADD COLUMN billing_cycle TEXT DEFAULT ''"},
	{"billing_start_at", "ALTER TABLE servers ADD COLUMN billing_start_at DATETIME"},
	{"expires_at", "ALTER TABLE servers ADD COLUMN expires_at DATETIME"},
}

// migrateBillingSchema 为 servers 表补充商家与账单续费列。
func migrateBillingSchema(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("开启账单字段迁移事务失败: %w", err)
	}
	defer tx.Rollback()

	for _, col := range billingColumns {
		if hasColumn(tx, "servers", col.name) {
			continue
		}
		if _, err := tx.Exec(col.ddl); err != nil {
			return fmt.Errorf("迁移 servers.%s 失败: %w", col.name, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交账单字段迁移事务失败: %w", err)
	}
	return nil
}

// ============================================================
// GFW 阻断检测状态字段迁移
// ============================================================

var gfwColumns = []struct{ name, ddl string }{
	{"gfw_status_v4", "ALTER TABLE servers ADD COLUMN gfw_status_v4 TEXT DEFAULT 'unknown'"},
	{"gfw_status_v6", "ALTER TABLE servers ADD COLUMN gfw_status_v6 TEXT DEFAULT 'unknown'"},
	{"gfw_checked_at", "ALTER TABLE servers ADD COLUMN gfw_checked_at DATETIME"},
}

// migrateGFWSchema 为 servers 表补充 GFW 阻断检测状态列。
func migrateGFWSchema(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("开启 GFW 状态字段迁移事务失败: %w", err)
	}
	defer tx.Rollback()

	for _, col := range gfwColumns {
		if hasColumn(tx, "servers", col.name) {
			continue
		}
		if _, err := tx.Exec(col.ddl); err != nil {
			return fmt.Errorf("迁移 servers.%s 失败: %w", col.name, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交 GFW 状态字段迁移事务失败: %w", err)
	}
	return nil
}

// ============================================================
// VPS 排序字段迁移
// ============================================================

var sortOrderColumns = []struct{ name, ddl string }{
	{"sort_order", "ALTER TABLE servers ADD COLUMN sort_order INTEGER DEFAULT 0"},
}

// migrateSortOrderSchema 为 servers 表补充手动排序列。
func migrateSortOrderSchema(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("开启排序字段迁移事务失败: %w", err)
	}
	defer tx.Rollback()

	for _, col := range sortOrderColumns {
		if hasColumn(tx, "servers", col.name) {
			continue
		}
		if _, err := tx.Exec(col.ddl); err != nil {
			return fmt.Errorf("迁移 servers.%s 失败: %w", col.name, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交排序字段迁移事务失败: %w", err)
	}
	return nil
}

// querier 抽象 *sql.DB 与 *sql.Tx 的共同能力。
//
// 迁移必须跑在事务里（见 migrateSubSchema），而本项目 SetMaxOpenConns(1)，
// 事务持有唯一连接时若混入 *sql.DB 调用会直接死锁——因此事务内一律通过
// 本接口访问，确保不会误用外层连接。
type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	Exec(query string, args ...any) (sql.Result, error)
}

// migrateSubSchema 迁移订阅转换模块的列结构。
//
// CREATE TABLE IF NOT EXISTS 不会改动已存在的表，因此 v2.0.14 的三处结构演进
// 需要显式迁移：
//   - sub_sources.include_local_nodes  → 移除（自建节点纳入权收敛到规则级）
//   - conversion_rules.embed_local_nodes → 新增
//   - sub_outputs.rule_id / embed_local_nodes → rule_ids（JSON 数组）
//
// 整段包在单个事务中：此前 ADD COLUMN 与数据回填是两条独立语句，若前者成功、
// 后者失败，下次启动时"rule_ids 已存在"会让整个分支跳过，回填永不重试，
// 旧 rule_id 的值永久丢失。事务保证要么全成、要么全不成。
//
// 迁移对不存在的旧列一律跳过，可重复执行。
func migrateSubSchema(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("开启订阅迁移事务失败: %w", err)
	}
	// Commit 成功后 Rollback 返回 ErrTxDone，忽略即可
	defer tx.Rollback()

	if err := migrateSubSchemaTx(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交订阅迁移事务失败: %w", err)
	}
	return nil
}

func migrateSubSchemaTx(q querier) error {
	// mutated 记录本次迁移是否真的改动了「会影响渲染产物」的数据。
	// 只有改动过才清缓存——见步骤 7。
	mutated := false

	// 0. 自愈 source_ids 脏数据：与 rule_ids 同理，非法 JSON 会让后续
	//    删除源时的 json_each 清理整条语句失败。
	if err := RepairSourceIDsColumn(q); err != nil {
		return fmt.Errorf("修复 sub_outputs.source_ids 失败: %w", err)
	}

	// 1. 规则新增 embed_local_nodes 列
	//
	//    只加列不改语义（默认 0），节点集合不变，因此不计入 mutated；
	//    真正的语义转移在步骤 3。
	//
	// 1b. 规则新增 script 列（自定义转换脚本）。
	//     同样只加列不改语义：NULL/空串表示不启用，与加列前行为一致。
	if !hasColumn(q, "conversion_rules", "script") {
		if _, err := q.Exec("ALTER TABLE conversion_rules ADD COLUMN script TEXT"); err != nil {
			return fmt.Errorf("迁移 conversion_rules.script 失败: %w", err)
		}
	}
	if !hasColumn(q, "conversion_rules", "embed_local_nodes") {
		if _, err := q.Exec("ALTER TABLE conversion_rules ADD COLUMN embed_local_nodes INTEGER DEFAULT 0"); err != nil {
			return fmt.Errorf("迁移 conversion_rules.embed_local_nodes 失败: %w", err)
		}
	}
	if !hasColumn(q, "conversion_rules", "filter_emoji") {
		if _, err := q.Exec("ALTER TABLE conversion_rules ADD COLUMN filter_emoji INTEGER DEFAULT 1"); err != nil {
			return fmt.Errorf("迁移 conversion_rules.filter_emoji 失败: %w", err)
		}
	}
	if !hasColumn(q, "conversion_rules", "dialer_proxy") {
		if _, err := q.Exec("ALTER TABLE conversion_rules ADD COLUMN dialer_proxy TEXT DEFAULT ''"); err != nil {
			return fmt.Errorf("迁移 conversion_rules.dialer_proxy 失败: %w", err)
		}
	}
	if !hasColumn(q, "sub_sources", "proxy_mode") {
		if _, err := q.Exec("ALTER TABLE sub_sources ADD COLUMN proxy_mode TEXT NOT NULL DEFAULT 'direct'"); err != nil {
			return fmt.Errorf("迁移 sub_sources.proxy_mode 失败: %w", err)
		}
	}
	if !hasColumn(q, "sub_sources", "probe_mode") {
		if _, err := q.Exec("ALTER TABLE sub_sources ADD COLUMN probe_mode TEXT NOT NULL DEFAULT 'direct'"); err != nil {
			return fmt.Errorf("迁移 sub_sources.probe_mode 失败: %w", err)
		}
	}
	if !hasColumn(q, "sub_outputs", "strip_emoji") {
		if _, err := q.Exec("ALTER TABLE sub_outputs ADD COLUMN strip_emoji INTEGER DEFAULT 1"); err != nil {
			return fmt.Errorf("迁移 sub_outputs.strip_emoji 失败: %w", err)
		}
	}
	// Emoji 过滤已改为全局默认行为：仅在首次升级时一次性刷默认值，避免重启覆盖用户显式关闭的选项
	if !hasTable(q, "settings") || !hasMigrationMarker(q, "_mig_sub_emoji_v1") {
		if _, err := q.Exec("UPDATE conversion_rules SET filter_emoji = 1 WHERE filter_emoji = 0"); err != nil {
			return fmt.Errorf("更新 conversion_rules.filter_emoji 默认值失败: %w", err)
		}
		if _, err := q.Exec("UPDATE sub_outputs SET strip_emoji = 1 WHERE strip_emoji = 0"); err != nil {
			return fmt.Errorf("更新 sub_outputs.strip_emoji 默认值失败: %w", err)
		}
		if hasTable(q, "settings") {
			_ = setMigrationMarker(q, "_mig_sub_emoji_v1")
		}
	}

	// 2. 输出：rule_id → rule_ids（多规则数组）
	if hasColumn(q, "sub_outputs", "rule_id") && !hasColumn(q, "sub_outputs", "rule_ids") {
		if _, err := q.Exec(`ALTER TABLE sub_outputs ADD COLUMN rule_ids TEXT NOT NULL DEFAULT '[]'`); err != nil {
			return fmt.Errorf("迁移 sub_outputs.rule_ids 失败: %w", err)
		}
		// 单规则值包成单元素数组
		res, err := q.Exec(
			`UPDATE sub_outputs SET rule_ids = json_array(rule_id) WHERE rule_id IS NOT NULL AND TRIM(rule_id) != ''`)
		if err != nil {
			return fmt.Errorf("迁移 sub_outputs.rule_ids 数据失败: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil && n > 0 {
			mutated = true
		}
	}

	// 3. 把输出级 embed_local_nodes 的语义下放到规则：输出原先开启并入的，
	//    其引用的规则同样置为开启，避免升级后自建节点被静默丢弃。
	//
	//    json_each 遇到非法 JSON 会让整条语句失败，而本函数在 InitDB 内调用，
	//    失败即意味着服务起不来。因此先修复脏数据，并对 json_each 的入参做
	//    CASE 兜底：json_valid 对任意文本都不会报错，可安全用作前置判断。
	if hasColumn(q, "sub_outputs", "embed_local_nodes") && hasColumn(q, "sub_outputs", "rule_ids") {
		if err := repairRuleIDsColumn(q); err != nil {
			return fmt.Errorf("修复 sub_outputs.rule_ids 失败: %w", err)
		}
		res, err := q.Exec(`
			UPDATE conversion_rules SET embed_local_nodes = 1
			WHERE embed_local_nodes = 0 AND id IN (
				SELECT value FROM sub_outputs,
				  json_each(` + safeRuleIDs("sub_outputs.rule_ids") + `)
				WHERE sub_outputs.embed_local_nodes = 1
			)`)
		if err != nil {
			return fmt.Errorf("迁移 embed_local_nodes 语义失败: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil && n > 0 {
			mutated = true
		}
	}

	// 4. 收敛 builtin_xray 伪源：自建节点的纳入权统一由规则级 embed_local_nodes
	//    承担（与 3 同源的收敛方向）。删除这类源前必须先把语义转移到规则上，
	//    否则「仅靠 builtin_xray 源提供自建节点」的输出会静默变空。
	//
	//    顺序很重要：先判定语义有无落点，再置位规则，最后删源并清悬空引用。
	absorbed, err := absorbBuiltinXraySources(q)
	if err != nil {
		return fmt.Errorf("迁移 builtin_xray 源失败: %w", err)
	}
	if absorbed {
		mutated = true
	}

	// 5. 清理已废弃的列（尽力而为：SQLite 版本不支持 DROP COLUMN 时保留无害残留）
	_, _ = q.Exec("ALTER TABLE sub_outputs DROP COLUMN embed_local_nodes")
	_, _ = q.Exec("ALTER TABLE sub_outputs DROP COLUMN rule_id")
	_, _ = q.Exec("ALTER TABLE sub_sources DROP COLUMN include_local_nodes")

	// 6. 输出新增 profile_id：空串表示沿用内置默认整形方案。
	//    默认方案与历史输出逐字节一致，所以加列本身不改变任何产物，不计入 mutated。
	if !hasColumn(q, "sub_outputs", "profile_id") {
		if _, err := q.Exec(`ALTER TABLE sub_outputs ADD COLUMN profile_id TEXT DEFAULT ''`); err != nil {
			return fmt.Errorf("迁移 sub_outputs.profile_id 失败: %w", err)
		}
	}
	// 仅在首次迁移时将未指定 profile_id 的存量输出关联到首选方案，避免重启覆盖用户刻意解绑的空值
	if !hasTable(q, "settings") || !hasMigrationMarker(q, "_mig_sub_profile_backfill_v1") {
		_, _ = q.Exec(`
			UPDATE sub_outputs 
			SET profile_id = (SELECT id FROM sub_profiles ORDER BY created_at ASC LIMIT 1)
			WHERE (profile_id = '' OR profile_id IS NULL)
			  AND EXISTS (SELECT 1 FROM sub_profiles)
		`)
		if hasTable(q, "settings") {
			_ = setMigrationMarker(q, "_mig_sub_profile_backfill_v1")
		}
	}

	// 6.0 订阅链接新增流量控制与配额统计列
	if !hasColumn(q, "sub_outputs", "traffic_limit_bytes") {
		if _, err := q.Exec(`ALTER TABLE sub_outputs ADD COLUMN traffic_limit_bytes INTEGER DEFAULT 0`); err != nil {
			return fmt.Errorf("迁移 sub_outputs.traffic_limit_bytes 失败: %w", err)
		}
	}
	if !hasColumn(q, "sub_outputs", "traffic_used_bytes") {
		if _, err := q.Exec(`ALTER TABLE sub_outputs ADD COLUMN traffic_used_bytes INTEGER DEFAULT 0`); err != nil {
			return fmt.Errorf("迁移 sub_outputs.traffic_used_bytes 失败: %w", err)
		}
	}
	if !hasColumn(q, "sub_outputs", "traffic_expire_at") {
		if _, err := q.Exec(`ALTER TABLE sub_outputs ADD COLUMN traffic_expire_at DATETIME`); err != nil {
			return fmt.Errorf("迁移 sub_outputs.traffic_expire_at 失败: %w", err)
		}
	}
	if !hasColumn(q, "sub_outputs", "over_quota_action") {
		if _, err := q.Exec(`ALTER TABLE sub_outputs ADD COLUMN over_quota_action TEXT DEFAULT 'block'`); err != nil {
			return fmt.Errorf("迁移 sub_outputs.over_quota_action 失败: %w", err)
		}
	}
	if !hasColumn(q, "sub_outputs", "traffic_reset_day") {
		if _, err := q.Exec(`ALTER TABLE sub_outputs ADD COLUMN traffic_reset_day INTEGER DEFAULT 0`); err != nil {
			return fmt.Errorf("迁移 sub_outputs.traffic_reset_day 失败: %w", err)
		}
	}
	if !hasColumn(q, "sub_outputs", "traffic_last_reset_at") {
		if _, err := q.Exec(`ALTER TABLE sub_outputs ADD COLUMN traffic_last_reset_at DATETIME`); err != nil {
			return fmt.Errorf("迁移 sub_outputs.traffic_last_reset_at 失败: %w", err)
		}
	}

	// 6.1 整形方案新增 rule_providers。
	//     空数组表示没有远端规则集，不改变任何已有方案的产物。
	//
	//     DEFAULT '[]' 而非 NULL：扫描端虽然对空串与 NULL 都做了归一，但让
	//     列本身永远是合法 JSON，省掉一类「以后有人直接写 SQL 查它」的坑。
	//     注意：migrateSchema 的 CREATE TABLE 已包含此列，这里作为补丁保证幂等，
	//     且必须先确认 sub_profiles 表存在，避免在未建表时误调 ALTER TABLE 导致启动失败。
	if hasTable(q, "sub_profiles") && !hasColumn(q, "sub_profiles", "rule_providers") {
		if _, err := q.Exec(
			`ALTER TABLE sub_profiles ADD COLUMN rule_providers TEXT NOT NULL DEFAULT '[]'`); err != nil {
			return fmt.Errorf("迁移 sub_profiles.rule_providers 失败: %w", err)
		}
	}

	// 6.2 转换规则补充 filter_invalid
	if hasTable(q, "conversion_rules") && !hasColumn(q, "conversion_rules", "filter_invalid") {
		if _, err := q.Exec(`ALTER TABLE conversion_rules ADD COLUMN filter_invalid INTEGER NOT NULL DEFAULT 1`); err != nil {
			return fmt.Errorf("迁移 conversion_rules.filter_invalid 失败: %w", err)
		}
	}

	// 6.3 节点状态补充存活与延迟字段
	if hasTable(q, "sub_songzhong_status") {
		if !hasColumn(q, "sub_songzhong_status", "is_alive") {
			if _, err := q.Exec(`ALTER TABLE sub_songzhong_status ADD COLUMN is_alive INTEGER NOT NULL DEFAULT 1`); err != nil {
				return fmt.Errorf("迁移 sub_songzhong_status.is_alive 失败: %w", err)
			}
		}
		if !hasColumn(q, "sub_songzhong_status", "latency_ms") {
			if _, err := q.Exec(`ALTER TABLE sub_songzhong_status ADD COLUMN latency_ms REAL NOT NULL DEFAULT 0`); err != nil {
				return fmt.Errorf("迁移 sub_songzhong_status.latency_ms 失败: %w", err)
			}
		}
		if !hasColumn(q, "sub_songzhong_status", "check_error") {
			if _, err := q.Exec(`ALTER TABLE sub_songzhong_status ADD COLUMN check_error TEXT NOT NULL DEFAULT ''`); err != nil {
				return fmt.Errorf("迁移 sub_songzhong_status.check_error 失败: %w", err)
			}
		}
		if !hasColumn(q, "sub_songzhong_status", "weight") {
			if _, err := q.Exec(`ALTER TABLE sub_songzhong_status ADD COLUMN weight REAL NOT NULL DEFAULT 0`); err != nil {
				return fmt.Errorf("迁移 sub_songzhong_status.weight 失败: %w", err)
			}
		}
	}

	// 6.4 订阅源新增节点名称前缀列
	if hasTable(q, "sub_sources") && !hasColumn(q, "sub_sources", "prefix") {
		if _, err := q.Exec(`ALTER TABLE sub_sources ADD COLUMN prefix TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("迁移 sub_sources.prefix 失败: %w", err)
		}
	}

	// 6.5 节点表补充单节点 DDNS 开关
	if hasTable(q, "xray_nodes") && !hasColumn(q, "xray_nodes", "ddns_enabled") {
		if _, err := q.Exec(`ALTER TABLE xray_nodes ADD COLUMN ddns_enabled INTEGER NOT NULL DEFAULT 0`); err != nil {
			return fmt.Errorf("迁移 xray_nodes.ddns_enabled 失败: %w", err)
		}
	}

	// 6.6 整形方案收敛原 ConversionRule 的节点过滤/去重/重命名/排序与自建节点开关
	if hasTable(q, "sub_profiles") && !hasColumn(q, "sub_profiles", "node_pipeline") {
		if _, err := q.Exec(`ALTER TABLE sub_profiles ADD COLUMN node_pipeline TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("迁移 sub_profiles.node_pipeline 失败: %w", err)
		}
	}
	if backfilled, err := migrateConversionRulesToProfiles(q); err != nil {
		return err
	} else if backfilled {
		mutated = true
	}

	// 7. 改动过数据才清渲染缓存。
	//
	//    为什么必须清：步骤 2/3/4 会改 rule_ids 与 embed_local_nodes，它们直接
	//    改变节点集合，但按本仓纪律迁移不碰 updated_at（见步骤 4 内注释）——
	//    而缓存键正是由 updated_at 等配置维度派生的。于是迁移前写入的缓存行
	//    键不变、继续被服务到 TTL 到期（最长 24h），用户看到的是「升级了但
	//    订阅没变」。清缓存比撞 updated_at 更合适：后者会让用户以为自己的
	//    配置被系统改过。
	//
	//    为什么要带条件：迁移每次启动都跑，而这些步骤在已迁移过的库上全是
	//    空操作。无条件清缓存等于每次重启都让所有输出回源重拉一遍全部上游，
	//    既慢又容易触发机场风控——缓存落库本就是为了避免这件事。
	if mutated {
		if _, err := q.Exec("DELETE FROM sub_cache"); err != nil {
			return fmt.Errorf("清理渲染缓存失败: %w", err)
		}
	}
	return nil
}

// absorbBuiltinXraySources 把 builtin_xray 类型订阅源的语义并入规则级开关后删除该源。
//
// 背景：早期版本用「建一条 builtin_xray 伪源 + 在输出里勾选它」来并入自建节点，
// 后来改为规则级 embed_local_nodes 开关（唯一入口）。两条路径最终都读
// xray_nodes.share_link，功能完全等价，因此伪源属于冗余入口。
//
// 但不能直接删源：若某输出的 source_ids 里含 builtin_xray 源而其规则未开启
// embed_local_nodes，删源后该订阅会**静默丢失全部自建节点**——用户看到的是
// 订阅突然变空，而不是任何报错。故先把「引用了伪源的输出所挂的规则」统一置位，
// 保证迁移前后该输出的节点集合一致，再删源。
//
// 判定必须以**输出**为单位：只要有一个引用该源的输出无处承载语义，就整源保留。
// 曾按源为单位判定（「任一引用它的输出挂了规则」即删源），当两个输出共享同一
// 伪源、而其中一个没挂规则时，后者会静默丢光自建节点。
//
// 注意：safeSourceIDs() 内部写死了 `sub_outputs.` 限定，因此下方查询一律不
// 给 sub_outputs 起别名，否则 SQLite 无法解析该限定名。
//
// 返回值的 bool 表示「是否真的改动了数据」，供调用方决定要不要清渲染缓存。
func absorbBuiltinXraySources(q querier) (bool, error) {
	// 4.1 收集待收敛的 builtin_xray 源 ID 及其启用状态。
	//
	// 刻意不在此直接 DELETE：一条 SQL 里并列表两个 json_each 会撞 value 列名，
	// 且「删源 + 清 source_ids」与 SubscriptionSourceRepo.Delete 的既有逻辑
	// 完全重复。改为先取 ID 再逐个处理，避免两处实现漂移。
	//
	// 这里取的是**全部** builtin_xray 源，而非仅被引用的那些：无人引用的伪源
	// 是纯粹的垃圾行，若只处理被引用的部分会永远残留。
	rows, err := q.Query(`SELECT id, enabled FROM sub_sources WHERE source_type = 'builtin_xray'`)
	if err != nil {
		return false, err
	}
	type builtinSource struct {
		id      string
		enabled bool
	}
	var builtinSources []builtinSource
	for rows.Next() {
		var src builtinSource
		if err := rows.Scan(&src.id, &src.enabled); err != nil {
			rows.Close()
			return false, err
		}
		builtinSources = append(builtinSources, src)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, err
	}
	rows.Close()
	if len(builtinSources) == 0 {
		return false, nil
	}

	mutated := false

	// 4.2 逐个处理。每个源分四种情况处理：
	//
	//   a) 无人引用                 → 纯垃圾行，直接删
	//   b) 被引用但有输出无处落点   → 语义无处转移，删源等于静默丢节点，保留
	//   c) 被引用且每个输出都有落点 → 先把规则置位，再删源（行为等价迁移）
	//   d) 禁用（enabled=0）        → 运行时本就不提供节点，无语义可转移，
	//                                跳过置位直接删
	for _, src := range builtinSources {
		id := src.id

		// 4.2.0 禁用的伪源：mergeNodes 对 !Enabled 的源直接跳过，它当前
		//       不向任何输出提供节点，因此删除是行为等价的。反之若按启用
		//       源的路径置位规则，用户「显式关掉」的自建节点会在升级后
		//       凭空恢复——禁用是用户意图，必须尊重。无人引用时它同样
		//       是垃圾行，一并走删除。
		if !src.enabled {
			if err := detachBuiltinSource(q, id); err != nil {
				return mutated, err
			}
			mutated = true
			continue
		}

		// 4.2.1 保留源的唯一理由：存在引用它的输出，却没有任何可落点规则。
		//       无人引用的伪源天然没有这种输出，会走下面的删除分支被清掉，
		//       因此情况 a 与 c 共用同一条路径。
		orphaned, err := hasOutputWithoutRuleLanding(q, id)
		if err != nil {
			return mutated, err
		}
		if orphaned {
			// 保留源本体，交由 mergeNodes 的 builtin_xray 分支继续服务
			// （该分支本次保留，功能正确性优先于入口收敛）。
			//
			// 同时**不动任何规则**：源还在就没有需要补偿的节点缺口，置位只会
			// 让共享该规则的其它输出凭空多出自建节点。
			continue
		}

		// 4.2.2 语义转移：把引用该源的输出所挂的规则统一置位，与步骤 3 同构。
		//
		//       这里不区分「规则是否被其它输出共享」：规则是共享对象而原语义是
		//       输出级的，无法无损下放，共享该规则的其它输出会因此多出自建节点。
		//       这是步骤 3 既有的取舍——宁可多并入，也不静默丢。
		if _, err := q.Exec(`
			UPDATE conversion_rules SET embed_local_nodes = 1
			WHERE embed_local_nodes = 0 AND id IN (
				SELECT r.value
				FROM sub_outputs,
				     json_each(`+safeSourceIDs()+`) AS s,
				     json_each(`+safeRuleIDs("sub_outputs.rule_ids")+`) AS r
				WHERE s.value = ?
			)`, id); err != nil {
			return mutated, err
		}

		// 4.2.3 语义已转移（或本就无人引用），删除源并清理 sub_outputs 中的
		//       悬空引用。
		if err := detachBuiltinSource(q, id); err != nil {
			return mutated, err
		}
		mutated = true
	}

	return mutated, nil
}

// detachBuiltinSource 删除 builtin_xray 源并清理 sub_outputs 中的悬空引用。
//
// 与 SubscriptionSourceRepo.Delete 同构，差别是不碰 updated_at：迁移是系统
// 行为，不该让用户看到「我没改过的订阅被改动了」。
func detachBuiltinSource(q querier, id string) error {
	if _, err := q.Exec(`
		UPDATE sub_outputs
		 SET source_ids = (SELECT COALESCE(json_group_array(value), '[]')
		                   FROM json_each(`+safeSourceIDs()+`) WHERE value != ?)
		 WHERE EXISTS (SELECT 1 FROM json_each(`+safeSourceIDs()+`) WHERE value = ?)`,
		id, id); err != nil {
		return err
	}
	if _, err := q.Exec("DELETE FROM sub_sources WHERE id = ?", id); err != nil {
		return err
	}
	return nil
}

// hasOutputWithoutRuleLanding 判断是否存在「引用了 sourceID、却没有任何可落点规则」
// 的输出——即该源的语义无处转移，只能保留源本体。
//
// 「可落点」要求 rule_ids 里的 ID 在 conversion_rules 中真实存在。悬空引用承载不了
// embed_local_nodes：置位 UPDATE 会一条都不命中，而源照样被删，结果同样是静默丢
// 节点。运行时 loadRules 也会跳过悬空引用，此处判定与之保持一致。
func hasOutputWithoutRuleLanding(q querier, sourceID string) (bool, error) {
	// 用 Query 而非 QueryRow——querier 接口只暴露 Query/Exec，不为单一判定扩展
	// 公共接口。代价是必须自己区分「无结果」与「迭代出错」：rows.Next() 对两者
	// 都返回 false，若把出错当成「没有孤儿输出」，源会被误删。
	// SELECT EXISTS 恒返回一行，故取不到行即可判定为异常。
	rows, err := q.Query(`
		SELECT EXISTS (
		    SELECT 1 FROM sub_outputs
		     WHERE EXISTS (SELECT 1 FROM json_each(`+safeSourceIDs()+`) WHERE value = ?)
		       AND NOT EXISTS (
		           SELECT 1
		             FROM json_each(`+safeRuleIDs("sub_outputs.rule_ids")+`) AS r
		             JOIN conversion_rules AS c ON c.id = r.value)
		)`, sourceID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return false, err
		}
		return false, fmt.Errorf("判定 builtin_xray 源 %s 的规则落点失败: 查询无结果行", sourceID)
	}
	var orphaned bool
	if err := rows.Scan(&orphaned); err != nil {
		return false, err
	}
	return orphaned, rows.Err()
}

// safeRuleIDs 是 SQL 片段表达式：把 rule_ids 规整为可安全交给 json_each 的数组文本。
//
// json_each 遇到非法 JSON 会直接让整条语句失败。json_valid 对任意文本都只返回
// 0/1 而不报错，可安全用作前置判断。脏数据在此被降级为空数组——宁可少处理一行，
// 也不能让一条坏数据把启动迁移或规则删除整体卡死。
func safeRuleIDs(column string) string {
	return `(CASE WHEN json_valid(` + column + `) AND json_type(` + column + `) = 'array'
	             THEN ` + column + ` ELSE '[]' END)`
}

// repairRuleIDsColumn 把 sub_outputs.rule_ids 中的脏数据自愈为空数组。
//
// 触发场景：外部工具改库、手工改库、或历史版本写入异常。脏数据会让
// scanOutput 解析出空引用列表（该订阅丢失全部规则），属于静默故障，
// 因此在启动迁移阶段一次性修复，而不是等到用户报障。
func repairRuleIDsColumn(q querier) error {
	// 分两步：先按 json_valid 收敛非法文本；此时剩余行均为合法 JSON，
	// 再用 json_type 收敛「合法但不是数组」的情况。
	if _, err := q.Exec(
		`UPDATE sub_outputs SET rule_ids = '[]' WHERE rule_ids IS NULL OR NOT json_valid(rule_ids)`); err != nil {
		return err
	}
	if _, err := q.Exec(
		`UPDATE sub_outputs SET rule_ids = '[]' WHERE json_type(rule_ids) <> 'array'`); err != nil {
		return err
	}
	return nil
}

// migrateConversionRulesToProfiles 将存量 conversion_rules 中的节点过滤/去重/重命名/排序/并入自建节点配置
// 自动回填到尚无 node_pipeline 的 sub_profiles 中，保障从双轨模型无缝收敛到声明式 Profile 单一真实源。
//
// 严格先关闭每个 rows 再发起后续查询或写入，避免 SetMaxOpenConns(1) 单连接死锁；且不修改 updated_at。
func migrateConversionRulesToProfiles(q querier) (bool, error) {
	if !hasTable(q, "sub_profiles") || !hasColumn(q, "sub_profiles", "node_pipeline") || !hasTable(q, "conversion_rules") {
		return false, nil
	}

	pRows, err := q.Query(`SELECT id FROM sub_profiles WHERE TRIM(COALESCE(node_pipeline, '')) = ''`)
	if err != nil {
		return false, err
	}
	var emptyProfileIDs []string
	for pRows.Next() {
		var id string
		if scanErr := pRows.Scan(&id); scanErr != nil {
			pRows.Close()
			return false, scanErr
		}
		emptyProfileIDs = append(emptyProfileIDs, id)
	}
	if err := pRows.Err(); err != nil {
		pRows.Close()
		return false, err
	}
	pRows.Close()
	if len(emptyProfileIDs) == 0 {
		return false, nil
	}

	rRows, err := q.Query(`SELECT ` + ruleColumns + ` FROM conversion_rules ORDER BY sort_order ASC, created_at ASC`)
	if err != nil {
		return false, err
	}
	var rules []*model.ConversionRule
	rulesByID := make(map[string]*model.ConversionRule)
	for rRows.Next() {
		rule, scanErr := scanRule(rRows.Scan)
		if scanErr != nil {
			rRows.Close()
			return false, scanErr
		}
		rules = append(rules, rule)
		rulesByID[rule.ID] = rule
	}
	if err := rRows.Err(); err != nil {
		rRows.Close()
		return false, err
	}
	rRows.Close()
	if len(rules) == 0 {
		return false, nil
	}

	profileBoundRule := make(map[string]*model.ConversionRule)
	if hasTable(q, "sub_outputs") {
		oRows, err := q.Query(`SELECT profile_id, rule_ids FROM sub_outputs WHERE TRIM(COALESCE(profile_id, '')) != ''`)
		if err != nil {
			return false, err
		}
		type outBinding struct {
			profileID string
			ruleIDs   []string
		}
		var bindings []outBinding
		for oRows.Next() {
			var pid, rawRuleIDs string
			if scanErr := oRows.Scan(&pid, &rawRuleIDs); scanErr != nil {
				oRows.Close()
				return false, scanErr
			}
			var rids []string
			if rawRuleIDs != "" {
				_ = json.Unmarshal([]byte(rawRuleIDs), &rids)
			}
			bindings = append(bindings, outBinding{profileID: pid, ruleIDs: rids})
		}
		if err := oRows.Err(); err != nil {
			oRows.Close()
			return false, err
		}
		oRows.Close()
		for _, b := range bindings {
			if _, already := profileBoundRule[b.profileID]; already {
				continue
			}
			for _, rid := range b.ruleIDs {
				if r, ok := rulesByID[rid]; ok {
					profileBoundRule[b.profileID] = r
					break
				}
			}
		}
	}

	mutated := false
	for _, pid := range emptyProfileIDs {
		chosen := profileBoundRule[pid]
		if chosen == nil {
			chosen = rules[0]
		}
		np := model.NodePipelineFromRule(chosen)
		rawJSON, merr := json.Marshal(np)
		if merr != nil {
			return mutated, merr
		}
		if _, err := q.Exec(`UPDATE sub_profiles SET node_pipeline = ? WHERE id = ?`, string(rawJSON), pid); err != nil {
			return mutated, fmt.Errorf("回填 sub_profiles(%s).node_pipeline 失败: %w", pid, err)
		}
		mutated = true
	}
	return mutated, nil
}

func hasMigrationMarker(q querier, key string) bool {
	rows, err := q.Query("SELECT 1 FROM settings WHERE key = ? LIMIT 1", key)
	if err != nil {
		return false
	}
	defer rows.Close()
	return rows.Next()
}

func setMigrationMarker(q querier, key string) error {
	_, err := q.Exec("INSERT OR IGNORE INTO settings (key, value_encrypted) VALUES (?, X'31')", key)
	return err
}

// hasColumn 报告表中是否存在指定列（基于 PRAGMA table_info）。
func hasColumn(q querier, table, column string) bool {
	rows, err := q.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid        int
			name       string
			ctype      sql.NullString
			notNull    sql.NullInt64
			dflt       sql.NullString
			primaryKey sql.NullInt64
		)
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &primaryKey); err != nil {
			return false
		}
		if name == column {
			return true
		}
	}
	return false
}

// hasTable 报告数据库中是否存在指定表。
func hasTable(q querier, table string) bool {
	rows, err := q.Query("SELECT 1 FROM sqlite_master WHERE type='table' AND name=?", table)
	if err != nil {
		return false
	}
	defer rows.Close()
	return rows.Next()
}

// migrateAIAgentSchema creates the AI agent and MCP support tables.
func migrateAIAgentSchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS agent_feedback (
		id                 TEXT PRIMARY KEY,
		trace_id           TEXT NOT NULL,
		session_id         TEXT NOT NULL,
		plan_id            TEXT NOT NULL,
		step_seq           INTEGER NOT NULL DEFAULT 0,
		verdict            TEXT NOT NULL,
		reason             TEXT NOT NULL DEFAULT '',
		model              TEXT NOT NULL DEFAULT '',
		prompt_version     TEXT NOT NULL DEFAULT '',
		skill_set_version  TEXT NOT NULL DEFAULT '',
		created_at         DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_agent_feedback_trace_id ON agent_feedback(trace_id);
	CREATE INDEX IF NOT EXISTS idx_agent_feedback_session_id ON agent_feedback(session_id);

	CREATE TABLE IF NOT EXISTS agent_trace (
		trace_id        TEXT PRIMARY KEY,
		session_id      TEXT NOT NULL,
		request_tokens  INTEGER NOT NULL DEFAULT 0,
		response_tokens INTEGER NOT NULL DEFAULT 0,
		skills          TEXT NOT NULL DEFAULT '[]',
		duration_ms     INTEGER NOT NULL DEFAULT 0,
		error           TEXT NOT NULL DEFAULT '',
		created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_agent_trace_session_id ON agent_trace(session_id);

	CREATE TABLE IF NOT EXISTS agent_mcp_token (
		id           TEXT PRIMARY KEY,
		user_id      TEXT NOT NULL DEFAULT 'admin',
		token_prefix TEXT NOT NULL,
		token_hash   TEXT NOT NULL UNIQUE,
		scope        TEXT NOT NULL DEFAULT 'readonly',
		ttl_sec      INTEGER NOT NULL DEFAULT 3600,
		expires_at   DATETIME NOT NULL,
		note         TEXT NOT NULL DEFAULT '',
		last_used_at DATETIME,
		revoked_at   DATETIME,
		created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_agent_mcp_token_hash ON agent_mcp_token(token_hash);
	CREATE INDEX IF NOT EXISTS idx_agent_mcp_token_expires_at ON agent_mcp_token(expires_at);

	CREATE TABLE IF NOT EXISTS agent_confirmation (
		confirm_id  TEXT PRIMARY KEY,
		token_id    TEXT NOT NULL,
		tool_name   TEXT NOT NULL DEFAULT '',
		plan_digest TEXT NOT NULL,
		plan_data   TEXT NOT NULL DEFAULT '',
		status      TEXT NOT NULL DEFAULT 'pending',
		expires_at  DATETIME NOT NULL,
		created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_agent_confirmation_token_id ON agent_confirmation(token_id);
	CREATE INDEX IF NOT EXISTS idx_agent_confirmation_status ON agent_confirmation(status);
	`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("创建 AI Agent 相关表结构失败: %w", err)
	}
	if !hasColumn(db, "agent_confirmation", "tool_name") {
		if _, err := db.Exec("ALTER TABLE agent_confirmation ADD COLUMN tool_name TEXT NOT NULL DEFAULT ''"); err != nil {
			return fmt.Errorf("迁移 agent_confirmation.tool_name 列失败: %w", err)
		}
	}
	return nil
}

func migrateScriptSchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS shell_scripts (
		id              TEXT PRIMARY KEY,
		name            TEXT NOT NULL,
		description     TEXT NOT NULL DEFAULT '',
		content         TEXT NOT NULL DEFAULT '',
		tags            TEXT NOT NULL DEFAULT '',
		source_type     TEXT NOT NULL DEFAULT 'manual',
		subscription_id TEXT NOT NULL DEFAULT '',
		source_url      TEXT NOT NULL DEFAULT '',
		remote_key      TEXT NOT NULL DEFAULT '',
		content_hash    TEXT NOT NULL DEFAULT '',
		created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_shell_scripts_sub_id ON shell_scripts(subscription_id);

	CREATE TABLE IF NOT EXISTS script_subscriptions (
		id                  TEXT PRIMARY KEY,
		name                TEXT NOT NULL,
		url_encrypted       BLOB,
		url_plain           TEXT NOT NULL DEFAULT '',
		enabled             INTEGER NOT NULL DEFAULT 1,
		auto_update         INTEGER NOT NULL DEFAULT 1,
		update_interval_min INTEGER NOT NULL DEFAULT 360,
		last_sync_at        DATETIME,
		last_success_at     DATETIME,
		last_status         TEXT NOT NULL DEFAULT 'never',
		last_error          TEXT NOT NULL DEFAULT '',
		last_etag           TEXT NOT NULL DEFAULT '',
		script_count        INTEGER NOT NULL DEFAULT 0,
		created_at          DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at          DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS script_executions (
		id          TEXT PRIMARY KEY,
		script_id   TEXT NOT NULL,
		script_name TEXT NOT NULL,
		server_id   TEXT NOT NULL,
		server_name TEXT NOT NULL,
		channel     TEXT NOT NULL DEFAULT 'agent',
		args        TEXT NOT NULL DEFAULT '',
		exit_code   INTEGER NOT NULL DEFAULT 0,
		output      TEXT NOT NULL DEFAULT '',
		status      TEXT NOT NULL DEFAULT 'success',
		error       TEXT NOT NULL DEFAULT '',
		duration_ms INTEGER NOT NULL DEFAULT 0,
		created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_script_executions_created ON script_executions(created_at DESC);
	`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("创建脚本库相关表结构失败: %w", err)
	}
	return nil
}

var serverQuotaAndPublicColumns = []struct{ name, ddl string }{
	{"traffic_limit_bytes", "ALTER TABLE servers ADD COLUMN traffic_limit_bytes INTEGER NOT NULL DEFAULT 0"},
	{"traffic_reset_day", "ALTER TABLE servers ADD COLUMN traffic_reset_day INTEGER NOT NULL DEFAULT 0"},
	{"traffic_calc_mode", "ALTER TABLE servers ADD COLUMN traffic_calc_mode TEXT NOT NULL DEFAULT 'both'"},
	{"public_visible", "ALTER TABLE servers ADD COLUMN public_visible INTEGER NOT NULL DEFAULT 1"},
}

func migrateServerQuotaAndPublicSchema(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("开启服务器配额与公开状态迁移事务失败: %w", err)
	}
	defer tx.Rollback()
	for _, col := range serverQuotaAndPublicColumns {
		if hasColumn(tx, "servers", col.name) {
			continue
		}
		if _, err := tx.Exec(col.ddl); err != nil {
			return fmt.Errorf("迁移 servers.%s 失败: %w", col.name, err)
		}
	}
	return tx.Commit()
}

func migrateMetricsHistorySchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS server_metrics_history (
		server_id       TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
		ts              INTEGER NOT NULL,
		cpu_percent     REAL NOT NULL DEFAULT 0,
		mem_percent     REAL NOT NULL DEFAULT 0,
		disk_percent    REAL NOT NULL DEFAULT 0,
		load_1          REAL NOT NULL DEFAULT 0,
		net_up_speed    INTEGER NOT NULL DEFAULT 0,
		net_down_speed  INTEGER NOT NULL DEFAULT 0,
		tcp_conn_count  INTEGER NOT NULL DEFAULT 0,
		ping_latency_ms INTEGER NOT NULL DEFAULT -1,
		gpu_usage       REAL NOT NULL DEFAULT 0,
		gpu_mem_percent REAL NOT NULL DEFAULT 0,
		cpu_temp        REAL NOT NULL DEFAULT 0,
		PRIMARY KEY (server_id, ts)
	);
	CREATE INDEX IF NOT EXISTS idx_metrics_history_ts ON server_metrics_history(ts);
	`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("创建历史时序指标表失败: %w", err)
	}
	return nil
}

func migratePingTasksSchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS ping_tasks (
		id           TEXT PRIMARY KEY,
		name         TEXT NOT NULL,
		type         TEXT NOT NULL DEFAULT 'tcp',
		target       TEXT NOT NULL,
		interval_sec INTEGER NOT NULL DEFAULT 60,
		timeout_ms   INTEGER NOT NULL DEFAULT 3000,
		server_ids   TEXT NOT NULL DEFAULT '[]',
		enabled      INTEGER NOT NULL DEFAULT 1,
		created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS ping_records (
		task_id    TEXT NOT NULL REFERENCES ping_tasks(id) ON DELETE CASCADE,
		server_id  TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
		ts         INTEGER NOT NULL,
		latency_ms REAL NOT NULL DEFAULT -1,
		success    INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (task_id, server_id, ts)
	);
	CREATE INDEX IF NOT EXISTS idx_ping_records_task_ts ON ping_records(task_id, ts);
	CREATE INDEX IF NOT EXISTS idx_ping_records_server_ts ON ping_records(server_id, ts);
	`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("创建定时 Ping 表结构失败: %w", err)
	}
	return nil
}

func migrateAutomationSchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS fleet_jobs (
		id             TEXT PRIMARY KEY,
		trigger_source TEXT NOT NULL DEFAULT 'manual',
		cron_task_id   TEXT NOT NULL DEFAULT '',
		action         TEXT NOT NULL,
		script_id      TEXT NOT NULL DEFAULT '',
		script_name    TEXT NOT NULL DEFAULT '',
		args           TEXT NOT NULL DEFAULT '',
		total_count    INTEGER NOT NULL DEFAULT 0,
		success_count  INTEGER NOT NULL DEFAULT 0,
		failed_count   INTEGER NOT NULL DEFAULT 0,
		skipped_count  INTEGER NOT NULL DEFAULT 0,
		concurrency    INTEGER NOT NULL DEFAULT 5,
		timeout_sec    INTEGER NOT NULL DEFAULT 120,
		status         TEXT NOT NULL DEFAULT 'running',
		started_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		finished_at    DATETIME
	);
	CREATE INDEX IF NOT EXISTS idx_fleet_jobs_started ON fleet_jobs(started_at DESC);

	CREATE TABLE IF NOT EXISTS fleet_job_items (
		id          TEXT PRIMARY KEY,
		job_id      TEXT NOT NULL REFERENCES fleet_jobs(id) ON DELETE CASCADE,
		server_id   TEXT NOT NULL,
		server_name TEXT NOT NULL,
		server_host TEXT NOT NULL DEFAULT '',
		channel     TEXT NOT NULL DEFAULT '',
		status      TEXT NOT NULL DEFAULT 'pending',
		exit_code   INTEGER NOT NULL DEFAULT 0,
		output      TEXT NOT NULL DEFAULT '',
		error       TEXT NOT NULL DEFAULT '',
		duration_ms INTEGER NOT NULL DEFAULT 0,
		started_at  DATETIME,
		finished_at DATETIME
	);
	CREATE INDEX IF NOT EXISTS idx_fleet_job_items_job_id ON fleet_job_items(job_id);

	CREATE TABLE IF NOT EXISTS ops_cron_tasks (
		id                TEXT PRIMARY KEY,
		name              TEXT NOT NULL,
		description       TEXT NOT NULL DEFAULT '',
		cron_expr         TEXT NOT NULL,
		action            TEXT NOT NULL,
		script_id         TEXT NOT NULL DEFAULT '',
		args              TEXT NOT NULL DEFAULT '',
		server_ids        TEXT NOT NULL DEFAULT '[]',
		country_codes     TEXT NOT NULL DEFAULT '[]',
		online_only       INTEGER NOT NULL DEFAULT 1,
		timeout_sec       INTEGER NOT NULL DEFAULT 120,
		concurrency       INTEGER NOT NULL DEFAULT 5,
		enabled           INTEGER NOT NULL DEFAULT 1,
		notify_on_failure INTEGER NOT NULL DEFAULT 1,
		notify_on_success INTEGER NOT NULL DEFAULT 0,
		last_run_at       DATETIME,
		next_run_at       DATETIME,
		last_status       TEXT NOT NULL DEFAULT 'never',
		last_summary      TEXT NOT NULL DEFAULT '',
		last_job_id       TEXT NOT NULL DEFAULT '',
		created_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS heal_rules (
		id             TEXT PRIMARY KEY,
		name           TEXT NOT NULL,
		description    TEXT NOT NULL DEFAULT '',
		enabled        INTEGER NOT NULL DEFAULT 1,
		trigger_type   TEXT NOT NULL,
		threshold      REAL NOT NULL DEFAULT 0,
		duration_sec   INTEGER NOT NULL DEFAULT 0,
		server_ids     TEXT NOT NULL DEFAULT '[]',
		country_codes  TEXT NOT NULL DEFAULT '[]',
		action         TEXT NOT NULL,
		script_id      TEXT NOT NULL DEFAULT '',
		args           TEXT NOT NULL DEFAULT '',
		risk_level     TEXT NOT NULL DEFAULT 'safe',
		exec_mode      TEXT NOT NULL DEFAULT 'auto',
		cooldown_min   INTEGER NOT NULL DEFAULT 30,
		max_daily_runs INTEGER NOT NULL DEFAULT 3,
		notify         INTEGER NOT NULL DEFAULT 1,
		last_fired_at  DATETIME,
		created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS heal_runs (
		id             TEXT PRIMARY KEY,
		rule_id        TEXT NOT NULL,
		rule_name      TEXT NOT NULL,
		server_id      TEXT NOT NULL,
		server_name    TEXT NOT NULL,
		trigger_type   TEXT NOT NULL,
		trigger_reason TEXT NOT NULL DEFAULT '',
		action         TEXT NOT NULL,
		risk_level     TEXT NOT NULL DEFAULT 'safe',
		exec_mode      TEXT NOT NULL DEFAULT 'auto',
		status         TEXT NOT NULL DEFAULT 'running',
		output         TEXT NOT NULL DEFAULT '',
		error          TEXT NOT NULL DEFAULT '',
		duration_ms    INTEGER NOT NULL DEFAULT 0,
		approved_by    TEXT NOT NULL DEFAULT '',
		approved_at    DATETIME,
		created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		finished_at    DATETIME
	);
	CREATE INDEX IF NOT EXISTS idx_heal_runs_created ON heal_runs(created_at DESC);
	CREATE INDEX IF NOT EXISTS idx_heal_runs_status ON heal_runs(status);
	CREATE INDEX IF NOT EXISTS idx_heal_runs_rule_server_created ON heal_runs(rule_id, server_id, created_at DESC);
	`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("创建运维自动化表结构失败: %w", err)
	}

	if !hasTable(db, "settings") || !hasMigrationMarker(db, "_mig_automation_defaults_v1") {
		defaults := `
		INSERT OR IGNORE INTO heal_rules (
			id, name, description, enabled, trigger_type, threshold, duration_sec,
			server_ids, country_codes, action, script_id, args, risk_level, exec_mode,
			cooldown_min, max_daily_runs, notify
		) VALUES
		(
			'builtin_disk_clean',
			'磁盘高水位自动瘦身',
			'磁盘占用持续超过 85% 时自动执行安全日志与缓存清理，防止小盘/NAT VPS 写满宕机',
			1, 'disk_high', 85, 60, '[]', '[]', 'clean_disk', '', '', 'safe', 'auto', 720, 2, 1
		),
		(
			'builtin_high_load_diag',
			'高负载自动采集诊断快照',
			'CPU 占用持续超过 95% 达 2 分钟时自动采集系统负载与核心状态并推送通知',
			0, 'cpu_high', 95, 120, '[]', '[]', 'collect_diag_notify', '', '', 'safe', 'auto', 30, 3, 1
		),
		(
			'builtin_gfw_disable_sub',
			'端口阻断自动下线订阅节点',
			'检测到节点 IP/端口被 GFW 阻断时生成待审批任务，批准后将该主机自建节点从活跃订阅池临时摘除',
			0, 'gfw_blocked', 0, 0, '[]', '[]', 'disable_sub_node', '', '', 'mutating', 'confirm', 60, 2, 1
		);
		`
		if _, err := db.Exec(defaults); err != nil {
			return fmt.Errorf("初始化默认自愈规则失败: %w", err)
		}
		if hasTable(db, "settings") {
			_ = setMigrationMarker(db, "_mig_automation_defaults_v1")
		}
	}

	return nil
}

func migrateProtocolEnhancementsSchema(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("开启协议增强字段迁移事务失败: %w", err)
	}
	defer tx.Rollback()

	if !hasColumn(tx, "xray_nodes", "port_hopping") {
		if _, err := tx.Exec("ALTER TABLE xray_nodes ADD COLUMN port_hopping TEXT NOT NULL DEFAULT ''"); err != nil {
			return fmt.Errorf("迁移 xray_nodes.port_hopping 失败: %w", err)
		}
	}
	if !hasColumn(tx, "servers", "warp_enabled") {
		if _, err := tx.Exec("ALTER TABLE servers ADD COLUMN warp_enabled INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("迁移 servers.warp_enabled 失败: %w", err)
		}
	}
	if !hasColumn(tx, "servers", "warp_config_encrypted") {
		if _, err := tx.Exec("ALTER TABLE servers ADD COLUMN warp_config_encrypted BLOB"); err != nil {
			return fmt.Errorf("迁移 servers.warp_config_encrypted 失败: %w", err)
		}
	}
	if !hasColumn(tx, "servers", "stealth_report") {
		if _, err := tx.Exec("ALTER TABLE servers ADD COLUMN stealth_report INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("迁移 servers.stealth_report 失败: %w", err)
		}
	}
	if !hasColumn(tx, "servers", "stealth_interval_sec") {
		if _, err := tx.Exec("ALTER TABLE servers ADD COLUMN stealth_interval_sec INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("迁移 servers.stealth_interval_sec 失败: %w", err)
		}
	}
	if !hasColumn(tx, "servers", "stealth_conn_threshold") {
		if _, err := tx.Exec("ALTER TABLE servers ADD COLUMN stealth_conn_threshold INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("迁移 servers.stealth_conn_threshold 失败: %w", err)
		}
	}
	if !hasColumn(tx, "servers", "stealth_no_tunnel") {
		if _, err := tx.Exec("ALTER TABLE servers ADD COLUMN stealth_no_tunnel INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("迁移 servers.stealth_no_tunnel 失败: %w", err)
		}
	}
	if _, err := tx.Exec("UPDATE xray_nodes SET core = 'sing-box' WHERE protocol = 'anytls' AND (core != 'sing-box' OR core IS NULL OR core = '')"); err != nil {
		return fmt.Errorf("修正 AnyTLS 节点 core 归属失败: %w", err)
	}
	return tx.Commit()
}
