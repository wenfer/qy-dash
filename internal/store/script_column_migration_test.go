package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"qy-xray/internal/model"
)

// ============================================================
// conversion_rules.script 列迁移
//
// 关注点只有两个：存量库升级后**不丢数据**，以及迁移可重复执行
// （InitDB 每次启动都会跑一遍）。加列本身很简单，难的是别在升级路上
// 把用户已经配好的规则弄坏。
// ============================================================

// legacyRuleDBWithoutScript 造一个「升级前」的库：conversion_rules 表
// 没有 script 列，且已存在一条历史规则。
func legacyRuleDBWithoutScript(t *testing.T) (string, string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "qy-xray-script-migrate-*")
	if err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })

	dbPath := filepath.Join(dir, "legacy.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("初始化数据库失败: %v", err)
	}
	db.Close()

	// 裸连接回退结构并写入历史数据
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("打开裸连接失败: %v", err)
	}
	defer raw.Close()

	// SQLite 3.35+ 支持 DROP COLUMN；modernc 驱动远高于此版本
	if _, err := raw.Exec("ALTER TABLE conversion_rules DROP COLUMN script"); err != nil {
		t.Fatalf("回退 script 列失败: %v", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := raw.Exec(`INSERT INTO conversion_rules
		(id,name,protocols,filter_expired,dedup_by,sort_by,max_nodes,sort_order,embed_local_nodes,created_at,updated_at)
		VALUES ('rule-old','存量规则','vless',1,'host_port','name',0,0,0,?,?)`, now, now); err != nil {
		t.Fatalf("插入历史规则失败: %v", err)
	}
	return dbPath, "rule-old"
}

func hasRuleColumn(t *testing.T, db *sql.DB, col string) bool {
	t.Helper()
	rows, err := db.Query("PRAGMA table_info(conversion_rules)")
	if err != nil {
		t.Fatalf("读取表结构失败: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			t.Fatalf("扫描表结构失败: %v", err)
		}
		if name == col {
			return true
		}
	}
	return false
}

// TestScriptColumnMigration_PreservesLegacyRules 验证升级后：
// 1. script 列被补上
// 2. 存量规则的其他字段一个不少（尤其是 name/dedup_by 这些影响渲染的）
// 3. 存量规则的 script 读出来是空串（NULL 归一），不影响转换行为
func TestScriptColumnMigration_PreservesLegacyRules(t *testing.T) {
	dbPath, ruleID := legacyRuleDBWithoutScript(t)

	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("升级迁移失败: %v", err)
	}
	defer db.Close()

	if !hasRuleColumn(t, db, "script") {
		t.Fatal("迁移应补上 conversion_rules.script 列")
	}

	repo := NewConversionRuleRepo(db)
	rule, err := repo.GetByID(ruleID)
	if err != nil {
		t.Fatalf("读取存量规则失败: %v", err)
	}
	if rule == nil {
		t.Fatal("存量规则在升级后丢失了")
	}
	if rule.Name != "存量规则" {
		t.Errorf("name 应保全，实际 %q", rule.Name)
	}
	if string(rule.DedupBy) != "host_port" || string(rule.SortBy) != "name" {
		t.Errorf("枚举字段应保全，实际 dedup=%q sort=%q", rule.DedupBy, rule.SortBy)
	}
	if rule.Protocols != "vless" {
		t.Errorf("protocols 应保全，实际 %q", rule.Protocols)
	}
	if rule.Script != "" {
		t.Errorf("存量规则的 script 应为空串（未启用脚本），实际 %q", rule.Script)
	}
}

// TestScriptColumnMigration_Idempotent 迁移必须可重复执行：
// InitDB 每次启动都会跑，第二次跑不该报错，也不该改动数据。
func TestScriptColumnMigration_Idempotent(t *testing.T) {
	dbPath, ruleID := legacyRuleDBWithoutScript(t)

	// 连续两次 InitDB
	db1, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("第一次 InitDB 失败: %v", err)
	}
	if _, err := db1.Exec(
		"UPDATE conversion_rules SET script = 'function convert(nodes){return nodes;}' WHERE id = ?",
		ruleID); err != nil {
		t.Fatalf("写入脚本失败: %v", err)
	}
	db1.Close()

	db2, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("第二次 InitDB 应幂等成功: %v", err)
	}
	defer db2.Close()

	rule, err := NewConversionRuleRepo(db2).GetByID(ruleID)
	if err != nil || rule == nil {
		t.Fatalf("第二次迁移后规则应仍在: %v", err)
	}
	if rule.Script != "function convert(nodes){return nodes;}" {
		t.Errorf("重复迁移不应改动已写入的脚本，实际 %q", rule.Script)
	}
}

// TestRuleScriptRoundTrip 验证 script 作为大段文本的存取一致性。
// 脚本动辄几百字节且含引号、反斜杠、换行，任何一层转义出错都会让
// 用户下次编辑时面对另一段代码。
func TestRuleScriptRoundTrip(t *testing.T) {
	dir, err := os.MkdirTemp("", "qy-xray-script-roundtrip-*")
	if err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })

	db, err := InitDB(filepath.Join(dir, "rt.db"))
	if err != nil {
		t.Fatalf("初始化数据库失败: %v", err)
	}
	defer db.Close()

	script := "// 注释带\"引号\"和\\反斜杠\n" +
		"function convert(nodes) {\n" +
		"  const s = 'it\\'s';\n" +
		"  return nodes.filter(n => n.name.indexOf(s) >= 0);\n" +
		"}\n"

	repo := NewConversionRuleRepo(db)
	rule := &model.ConversionRule{Name: "往返规则", Script: script}
	if err := repo.Create(rule); err != nil {
		t.Fatalf("创建规则失败: %v", err)
	}

	got, err := repo.GetByID(rule.ID)
	if err != nil || got == nil {
		t.Fatalf("读取规则失败: %v", err)
	}
	if got.Script != script {
		t.Fatalf("script 往返不一致:\n got: %q\nwant: %q", got.Script, script)
	}

	// 更新路径同样要一致
	updated := script + "// 追加一行\n"
	got.Script = updated
	if err := repo.Update(got); err != nil {
		t.Fatalf("更新规则失败: %v", err)
	}
	again, _ := repo.GetByID(rule.ID)
	if again.Script != updated {
		t.Fatalf("更新后 script 不一致: %q", again.Script)
	}
}
