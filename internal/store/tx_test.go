package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"qy-dash/internal/model"
)

// ============================================================
// 数据库事务原子性与单连接死锁防护测试
//
// 两处修复：
//  1. migrateSubSchema 整段包进事务。此前 ADD COLUMN 与数据回填是两条独立语句，
//     若前者成功、后者失败，下次启动时"rule_ids 已存在"会让整个分支跳过，
//     回填永不重试，旧 rule_id 的值永久丢失。
//  2. 规则删除把「清理引用」与「删除规则」合并进单个事务，避免只成功一半。
//
// 关键约束：本项目 SetMaxOpenConns(1)，事务持有唯一连接时若混入 *sql.DB
// 调用会直接死锁——因此事务内一律通过 querier 接口访问。
// ============================================================

// newLegacyDB 造一个只含 rule_id（无 rule_ids）的旧库。
func newLegacyDB(t *testing.T) (*sql.DB, string) { //nolint:unparam // dbPath 供调试打印
	t.Helper()
	tempDir, err := os.MkdirTemp("", "qy-xray-tx-*")
	if err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(tempDir) })

	dbPath := filepath.Join(tempDir, "legacy.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("初始化失败: %v", err)
	}
	if _, err := db.Exec(`
		DROP TABLE IF EXISTS sub_outputs;
		CREATE TABLE sub_outputs (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, token TEXT NOT NULL UNIQUE,
			format TEXT NOT NULL DEFAULT 'v2ray', source_ids TEXT NOT NULL,
			rule_id TEXT, embed_local_nodes INTEGER DEFAULT 1, strip_prefix TEXT DEFAULT '',
			cache_ttl_sec INTEGER DEFAULT 300, enabled INTEGER DEFAULT 1, hit_count INTEGER DEFAULT 0,
			last_access_at DATETIME, created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
		t.Fatalf("构造旧结构失败: %v", err)
	}
	return db, dbPath
}

// TestMigrationRollsBackOnFailure 确认迁移中途失败时整体回滚，不留半成品。
//
// 构造方式：用 BEFORE UPDATE 触发器强制回填语句失败。迁移的第 2 步是
// 「ADD COLUMN rule_ids」后紧跟「UPDATE 回填」——这正是审查指出的风险窗口：
// 若两条语句不在事务内，ADD COLUMN 已提交而回填失败，下次启动时
// "rule_ids 已存在" 会让整个分支跳过，回填永不重试，旧 rule_id 永久丢失。
func TestMigrationRollsBackOnFailure(t *testing.T) {
	db, _ := newLegacyDB(t)
	defer db.Close()

	if _, err := db.Exec(
		`INSERT INTO conversion_rules (id,name,dedup_by,sort_by) VALUES ('r1','规则','host_port','source')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO sub_outputs (id,name,token,format,source_ids,rule_id,embed_local_nodes,cache_ttl_sec,enabled)
		 VALUES ('o1','旧输出','tok1','v2ray','[]','r1',1,300,1)`); err != nil {
		t.Fatal(err)
	}
	// 让任何 UPDATE 都失败，从而在「列已加、数据未回填」的窗口抛错
	if _, err := db.Exec(`
		CREATE TRIGGER boom BEFORE UPDATE ON sub_outputs
		BEGIN SELECT RAISE(ABORT, 'boom'); END`); err != nil {
		t.Fatalf("安装触发器失败: %v", err)
	}

	if err := migrateSubSchema(db); err == nil {
		t.Fatalf("预期的迁移失败没有发生（触发器未生效）")
	}

	// 关键断言：rule_ids 列不应存在——ADD COLUMN 必须随事务一起回滚
	if hasColumn(db, "sub_outputs", "rule_ids") {
		t.Fatalf("迁移失败后 rule_ids 列残留，说明 ALTER 未随事务回滚；下次启动会跳过回填分支并永久丢失 rule_id")
	}
	// 旧数据完好，可被下次启动重试
	var ruleID sql.NullString
	if err := db.QueryRow(`SELECT rule_id FROM sub_outputs WHERE id='o1'`).Scan(&ruleID); err != nil {
		t.Fatalf("回滚后读取旧数据失败: %v", err)
	}
	if ruleID.String != "r1" {
		t.Fatalf("回滚后旧数据损坏: rule_id=%q", ruleID.String)
	}
}

// TestMigrationSucceedsAndIsIdempotent 确认正常路径下迁移成功且可重复执行。
func TestMigrationSucceedsAndIsIdempotent(t *testing.T) {
	db, _ := newLegacyDB(t)
	defer db.Close()

	if _, err := db.Exec(
		`INSERT INTO conversion_rules (id,name,dedup_by,sort_by) VALUES ('r1','规则','host_port','source')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO sub_outputs (id,name,token,format,source_ids,rule_id,embed_local_nodes,cache_ttl_sec,enabled)
		 VALUES ('o1','旧输出','tok1','v2ray','[]','r1',1,300,1)`); err != nil {
		t.Fatal(err)
	}

	if err := migrateSubSchema(db); err != nil {
		t.Fatalf("迁移应成功: %v", err)
	}
	// 幂等：重复执行不报错且不改变结果
	if err := migrateSubSchema(db); err != nil {
		t.Fatalf("迁移应幂等: %v", err)
	}

	var ruleIDs string
	if err := db.QueryRow(`SELECT rule_ids FROM sub_outputs WHERE id='o1'`).Scan(&ruleIDs); err != nil {
		t.Fatal(err)
	}
	if !isValidJSONArray(ruleIDs) {
		t.Fatalf("回填结果不是合法数组: %q", ruleIDs)
	}
}

// TestMigrationDoesNotDeadlockUnderSingleConnection 是本组测试的关键护栏：
// 本项目 SetMaxOpenConns(1)，若迁移在事务内混入 *sql.DB 调用必然死锁。
// 用 -timeout 约束确保测试不会永久挂起。
func TestMigrationDoesNotDeadlockUnderSingleConnection(t *testing.T) {
	db, _ := newLegacyDB(t)
	defer db.Close()

	done := make(chan error, 1)
	go func() {
		done <- migrateSubSchema(db)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("迁移失败: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("迁移在单连接约束下死锁——事务内混用了 *sql.DB 而非事务连接")
	}
}

// TestRuleDeleteIsAtomic 确认删除规则时，引用清理与删除要么都成功要么都不做。
func TestRuleDeleteIsAtomic(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()

	ruleRepo := NewConversionRuleRepo(db)
	outputRepo := NewSubscriptionOutputRepo(db)

	rule := &model.ConversionRule{Name: "待删除", DedupBy: model.DedupByHostPort, SortBy: model.SortBySource}
	if err := ruleRepo.Create(rule); err != nil {
		t.Fatal(err)
	}
	out := &model.SubscriptionOutput{
		Name: "输出", Token: "tok_atomic", Format: model.OutputFormatV2ray,
		SourceIDs: []string{}, RuleIDs: []string{rule.ID, "other"},
		CacheTTLSec: 300, Enabled: true,
	}
	if err := outputRepo.Create(out); err != nil {
		t.Fatal(err)
	}

	if err := ruleRepo.Delete(rule.ID); err != nil {
		t.Fatalf("删除规则失败: %v", err)
	}

	// 规则已删除
	if _, err := ruleRepo.GetByID(rule.ID); err != nil {
		t.Fatal(err)
	} else if r, _ := ruleRepo.GetByID(rule.ID); r != nil {
		t.Fatalf("规则未被删除")
	}
	// 引用已清理，其余引用保留
	got, err := outputRepo.GetByID(out.ID)
	if err != nil || got == nil {
		t.Fatalf("读取输出失败: %v", err)
	}
	if len(got.RuleIDs) != 1 || got.RuleIDs[0] != "other" {
		t.Fatalf("引用未正确清理: %+v", got.RuleIDs)
	}
}

// TestRuleDeleteWithDirtyDataStillAtomic 确认脏数据存在时删除仍成功，
// 且不会因清理失败而留下"引用清了但规则还在"的半成品。
func TestRuleDeleteWithDirtyDataStillAtomic(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()

	ruleRepo := NewConversionRuleRepo(db)
	rule := &model.ConversionRule{Name: "规则", DedupBy: model.DedupByHostPort, SortBy: model.SortBySource}
	if err := ruleRepo.Create(rule); err != nil {
		t.Fatal(err)
	}
	// 混入一行脏数据
	if _, err := db.Exec(
		`INSERT INTO sub_outputs (id,name,token,format,source_ids,rule_ids,cache_ttl_sec,enabled)
		 VALUES ('o-dirty','脏','tok_d','v2ray','[]','garbage',300,1)`); err != nil {
		t.Fatal(err)
	}

	if err := ruleRepo.Delete(rule.ID); err != nil {
		t.Fatalf("脏数据存在时删除规则仍应成功: %v", err)
	}
	if r, _ := ruleRepo.GetByID(rule.ID); r != nil {
		t.Fatalf("规则未被删除")
	}
}
