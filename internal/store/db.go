package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// InitDB initializes the SQLite database at dbPath and creates required tables.
// If dbPath is empty, it defaults to ~/.qy-xray/qy-xray.db.
func InitDB(dbPath string) (*sql.DB, error) {
	if dbPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("无法获取用户根目录: %w", err)
		}
		dir := filepath.Join(home, ".qy-xray")
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, fmt.Errorf("创建存储目录失败: %w", err)
		}
		dbPath = filepath.Join(dir, "qy-xray.db")
	} else {
		dir := filepath.Dir(dbPath)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, fmt.Errorf("创建存储目录失败: %w", err)
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite 数据库失败: %w", err)
	}

	// Enable WAL mode & foreign keys.
	//
	// SQLite treats PRAGMA settings as per-connection, but database/sql hands
	// out a pool of connections. Running the PRAGMAs once via db.Exec only
	// configures whichever connection happened to serve that call, so any other
	// connection the pool opens later silently runs with foreign_keys=OFF and
	// ON DELETE CASCADE stops firing. Constraining the pool to a single
	// connection keeps the settings attached to every statement.
	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=5000;",
	}
	db.SetMaxOpenConns(1)
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			db.Close()
			return nil, fmt.Errorf("配置 PRAGMA 失败: %w", err)
		}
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
		status TEXT NOT NULL DEFAULT 'unknown',
		ping_latency_ms INTEGER DEFAULT -1,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS xray_nodes (
		id TEXT PRIMARY KEY,
		server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
		protocol TEXT NOT NULL DEFAULT 'vless_reality',
		listen_port INTEGER NOT NULL,
		uuid TEXT NOT NULL,
		flow TEXT DEFAULT 'xtls-rprx-vision',
		server_name TEXT NOT NULL,
		public_key TEXT NOT NULL,
		private_key_encrypted BLOB NOT NULL,
		short_id TEXT NOT NULL,
		domain TEXT,
		cf_record_id_v4 TEXT,
		cf_record_id_v6 TEXT,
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
		source_type         TEXT NOT NULL DEFAULT 'remote',
		url_encrypted       BLOB,
		format              TEXT NOT NULL DEFAULT 'auto',
		enabled             INTEGER DEFAULT 1,
		sort_order          INTEGER DEFAULT 0,
		request_headers     TEXT,
		timeout_sec         INTEGER DEFAULT 15,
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
		dedup_by          TEXT DEFAULT 'host_port',
		rename_template   TEXT,
		keep_original_name INTEGER DEFAULT 0,
		sort_by           TEXT DEFAULT 'source',
		max_nodes         INTEGER DEFAULT 0,
		sort_order        INTEGER DEFAULT 0,
		embed_local_nodes INTEGER DEFAULT 0,
		created_at        DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at        DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS sub_outputs (
		id                TEXT PRIMARY KEY,
		name              TEXT NOT NULL,
		token             TEXT NOT NULL UNIQUE,
		format            TEXT NOT NULL DEFAULT 'v2ray',
		source_ids        TEXT NOT NULL,
		rule_ids          TEXT NOT NULL DEFAULT '[]',
		strip_prefix      TEXT DEFAULT '',
		cache_ttl_sec     INTEGER DEFAULT 300,
		enabled           INTEGER DEFAULT 1,
		hit_count         INTEGER DEFAULT 0,
		last_access_at    DATETIME,
		created_at        DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at        DATETIME DEFAULT CURRENT_TIMESTAMP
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
	`
	_, err := db.Exec(schema)
	if err != nil {
		return err
	}
	if err := migrateSubSchema(db); err != nil {
		return err
	}
	return migrateGeoSchema(db)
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
	// 0. 自愈 source_ids 脏数据：与 rule_ids 同理，非法 JSON 会让后续
	//    删除源时的 json_each 清理整条语句失败。
	if err := RepairSourceIDsColumn(q); err != nil {
		return fmt.Errorf("修复 sub_outputs.source_ids 失败: %w", err)
	}

	// 1. 规则新增 embed_local_nodes 列
	if !hasColumn(q, "conversion_rules", "embed_local_nodes") {
		if _, err := q.Exec("ALTER TABLE conversion_rules ADD COLUMN embed_local_nodes INTEGER DEFAULT 0"); err != nil {
			return fmt.Errorf("迁移 conversion_rules.embed_local_nodes 失败: %w", err)
		}
	}

	// 2. 输出：rule_id → rule_ids（多规则数组）
	if hasColumn(q, "sub_outputs", "rule_id") && !hasColumn(q, "sub_outputs", "rule_ids") {
		if _, err := q.Exec(`ALTER TABLE sub_outputs ADD COLUMN rule_ids TEXT NOT NULL DEFAULT '[]'`); err != nil {
			return fmt.Errorf("迁移 sub_outputs.rule_ids 失败: %w", err)
		}
		// 单规则值包成单元素数组
		if _, err := q.Exec(
			`UPDATE sub_outputs SET rule_ids = json_array(rule_id) WHERE rule_id IS NOT NULL AND TRIM(rule_id) != ''`); err != nil {
			return fmt.Errorf("迁移 sub_outputs.rule_ids 数据失败: %w", err)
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
		if _, err := q.Exec(`
			UPDATE conversion_rules SET embed_local_nodes = 1
			WHERE embed_local_nodes = 0 AND id IN (
				SELECT value FROM sub_outputs,
				  json_each(` + safeRuleIDs("sub_outputs.rule_ids") + `)
				WHERE sub_outputs.embed_local_nodes = 1
			)`); err != nil {
			return fmt.Errorf("迁移 embed_local_nodes 语义失败: %w", err)
		}
	}

	// 4. 清理已废弃的列（尽力而为：SQLite 版本不支持 DROP COLUMN 时保留无害残留）
	_, _ = q.Exec("ALTER TABLE sub_outputs DROP COLUMN embed_local_nodes")
	_, _ = q.Exec("ALTER TABLE sub_outputs DROP COLUMN rule_id")
	_, _ = q.Exec("ALTER TABLE sub_sources DROP COLUMN include_local_nodes")
	return nil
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
