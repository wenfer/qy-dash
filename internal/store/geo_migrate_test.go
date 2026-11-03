package store

import (
	"path/filepath"
	"testing"
	"time"

	"qy-dash/internal/model"
)

// newGeoTestServer 造一台最小可用的服务器记录。
func newGeoTestServer(t *testing.T) *model.Server {
	t.Helper()
	return &model.Server{
		Name:         "地理迁移测试",
		Host:         "10.0.0.1",
		SSHPort:      22,
		AuthType:     model.AuthTypePassword,
		SSHUser:      "root",
		NetworkType:  model.NetworkTypeDualStack,
		DetectedIPv4: "203.0.113.1",
	}
}

// ============================================================
// 地理字段迁移的幂等性
//
// servers 是已存在的表，新增列必须靠 ALTER TABLE ADD COLUMN。
// InitDB 每次启动都会跑迁移，因此**幂等是硬要求**：
// 第二次执行既不能报错，也不能破坏已有数据。
//
// 此前踩过的坑（见 migrateSubSchema 注释）：ADD COLUMN 与数据回填
// 若拆成两条独立语句，前者成功、后者失败时，下次启动会因为
// 「列已存在」跳过整个分支，回填永不重试。
// ============================================================

// TestMigrateGeoSchemaIdempotent 确认迁移可重复执行。
func TestMigrateGeoSchemaIdempotent(t *testing.T) {
	dir := t.TempDir()
	db, err := InitDB(filepath.Join(dir, "geo-migrate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// InitDB 已经跑过一次；再显式跑三次模拟多次重启
	for i := 1; i <= 3; i++ {
		if err := migrateGeoSchema(db); err != nil {
			t.Fatalf("第 %d 次执行迁移失败（迁移必须幂等）: %v", i+1, err)
		}
	}

	for _, col := range []string{"country_code", "country_name", "geo_resolved_at", "geo_resolved_ip"} {
		if !hasColumn(db, "servers", col) {
			t.Errorf("迁移后仍缺少列 %s", col)
		}
	}
}

// TestMigrateGeoSchemaPreservesData 确认重复迁移不破坏既有数据。
func TestMigrateGeoSchemaPreservesData(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "geo-preserve.db")

	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := NewServerRepository(db)
	srv := newGeoTestServer(t)
	if err := repo.Create(srv); err != nil {
		t.Fatal(err)
	}

	// 写入地理字段
	if err := repo.UpdateGeo(srv.ID, "JP", "日本", "203.0.113.1", time.Now()); err != nil {
		t.Fatal(err)
	}

	// 多次迁移
	for i := 0; i < 3; i++ {
		if err := migrateGeoSchema(db); err != nil {
			t.Fatal(err)
		}
	}

	got, err := repo.GetByID(srv.ID)
	if err != nil || got == nil {
		t.Fatalf("读取失败: %v", err)
	}
	if got.CountryCode != "JP" || got.CountryName != "日本" {
		t.Errorf("地理字段被迁移破坏: %q / %q", got.CountryCode, got.CountryName)
	}
	if got.GeoResolvedIP != "203.0.113.1" {
		t.Errorf("geo_resolved_ip 被破坏: %q", got.GeoResolvedIP)
	}
	if got.GeoResolvedAt == nil {
		t.Error("geo_resolved_at 丢失")
	}
}

// TestMigrateGeoSchemaOnLegacyTable 模拟存量库升级：
// 表已存在但没有地理列，迁移后应能正常读写。
func TestMigrateGeoSchemaOnLegacyTable(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "legacy.db")

	// 用「旧版 DDL」建库：不含地理列
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	// 手工删掉地理列，模拟旧库
	for _, col := range []string{"country_code", "country_name", "geo_resolved_at", "geo_resolved_ip"} {
		if _, err := db.Exec("ALTER TABLE servers DROP COLUMN " + col); err != nil {
			t.Logf("drop %s: %v", col, err)
		}
	}
	// 用**旧版列集**插入存量数据。
	// 注意不能走 repo.Create：它的 INSERT 已含地理列，在未迁移的库上必然失败——
	// 这正是「迁移必须先于任何写操作」的体现。
	res, err := db.Exec(
		`INSERT INTO servers (id, name, host, ssh_port, auth_type, ssh_user,
			network_type, detected_ipv4, status, created_at, updated_at)
		 VALUES ('srv-legacy', '存量节点', '10.0.0.1', 22, 'password', 'root',
		         'dual_stack', '203.0.113.1', 'online', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := res.LastInsertId(); id == 0 {
		_ = id // 显式 INSERT 无自增，仅确认执行成功
	}
	db.Close()

	// 重新打开（等价于升级后重启）
	db2, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("存量库升级后启动失败: %v", err)
	}
	defer db2.Close()

	for _, col := range []string{"country_code", "country_name", "geo_resolved_at", "geo_resolved_ip"} {
		if !hasColumn(db2, "servers", col) {
			t.Errorf("旧库升级后缺少列 %s", col)
		}
	}

	repo2 := NewServerRepository(db2)
	got, err := repo2.GetByID("srv-legacy")
	if err != nil || got == nil {
		t.Fatalf("旧库升级后读取存量服务器失败: %v", err)
	}
	// 存量服务器升级后地理字段应为空（未解析），而不是读取报错
	if got.CountryCode != "" {
		t.Errorf("存量服务器升级后不应有国家码, got %q", got.CountryCode)
	}
	if err := repo2.UpdateGeo("srv-legacy", "SG", "新加坡", "198.51.100.1", time.Now()); err != nil {
		t.Fatalf("旧库升级后写入地理字段失败: %v", err)
	}
	after, err := repo2.GetByID("srv-legacy")
	if err != nil || after == nil {
		t.Fatal(err)
	}
	if after.CountryCode != "SG" {
		t.Errorf("写入后未读到国家码, got %q", after.CountryCode)
	}
	// 存量数据本身不能被迁移破坏
	if after.Name != "存量节点" || after.DetectedIPv4 != "203.0.113.1" {
		t.Errorf("存量数据被迁移破坏: name=%q ip=%q", after.Name, after.DetectedIPv4)
	}
}
