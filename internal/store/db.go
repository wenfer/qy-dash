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

	// Enable WAL mode & foreign keys
	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=5000;",
	}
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
		ssh_credential_encrypted BLOB NOT NULL,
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
	`
	_, err := db.Exec(schema)
	return err
}
