package store

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// legacyBuiltinXrayDB 构造一个「builtin_xray 伪源仍在使用」的旧库，
// 直接写SQL 绕过仓储层，以便复现历史数据结构。
//
// extra 是额外的历史数据写入语句（时间戳请直接写字面量），在基础数据之后、
// 迁移之前执行——因此 extra 写入的数据同样会被真实启动路径的迁移处理到。
func legacyBuiltinXrayDB(t *testing.T, sourceIDs, ruleIDs string, extra ...string) *sql.DB {
	t.Helper()
	dir, err := os.MkdirTemp("", "qy-xray-builtin-migrate-*")
	if err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })

	dbPath := filepath.Join(dir, "legacy.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("初始化数据库失败: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	db.Close()

	// 重开一个裸连接来写入历史数据（写入后再交给迁移处理）
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("打开裸连接失败: %v", err)
	}
	defer raw.Close()

	now := time.Now().UTC().Format(time.RFC3339)
	stmts := []struct {
		sql string
		arg []any
	}{
		{`INSERT INTO sub_sources (id,name,source_type,url_encrypted,format,enabled,sort_order,timeout_sec,created_at,updated_at)
		  VALUES ('src-builtin','本系统自建节点','builtin_xray',NULL,'auto',1,99,15,?,?)`, []any{now, now}},
		{`INSERT INTO sub_sources (id,name,source_type,url_encrypted,format,enabled,sort_order,timeout_sec,created_at,updated_at)
		  VALUES ('src-remote','机场 A','remote','x','auto',1,1,15,?,?)`, []any{now, now}},
		{`INSERT INTO conversion_rules (id,name,protocols,filter_expired,dedup_by,sort_by,max_nodes,sort_order,embed_local_nodes,created_at,updated_at)
		  VALUES ('rule-1','香港专线','',1,'host_port','source',0,0,0,?,?)`, []any{now, now}},
		{`INSERT INTO sub_outputs (id,name,token,format,source_ids,rule_ids,cache_ttl_sec,enabled,created_at,updated_at)
		  VALUES ('out-1','主订阅','tok-1','v2ray',?,?,300,1,?,?)`,
			[]any{sourceIDs, ruleIDs, now, now}},
	}
	for _, st := range stmts {
		if _, err := raw.Exec(st.sql, st.arg...); err != nil {
			t.Fatalf("写入历史数据失败: %v", err)
		}
	}
	for _, sqlText := range extra {
		if _, err := raw.Exec(sqlText); err != nil {
			t.Fatalf("写入额外历史数据失败: %v", err)
		}
	}

	// 重新走一遍InitDB（实际启动路径），触发迁移
	db2, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("迁移阶段 InitDB 失败: %v", err)
	}
	t.Cleanup(func() { db2.Close() })
	return db2
}

func sourceExists(t *testing.T, db *sql.DB, id string) bool {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(1) FROM sub_sources WHERE id = ?`, id).Scan(&n); err != nil {
		t.Fatalf("查询源失败: %v", err)
	}
	return n > 0
}

func ruleEmbedsLocal(t *testing.T, db *sql.DB, id string) bool {
	t.Helper()
	var v int
	if err := db.QueryRow(`SELECT embed_local_nodes FROM conversion_rules WHERE id = ?`, id).Scan(&v); err != nil {
		t.Fatalf("查询规则失败: %v", err)
	}
	return v == 1
}

func outputSourceIDs(t *testing.T, db *sql.DB, id string) []string {
	t.Helper()
	var raw string
	if err := db.QueryRow(`SELECT source_ids FROM sub_outputs WHERE id = ?`, id).Scan(&raw); err != nil {
		t.Fatalf("查询输出失败: %v", err)
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("source_ids 解析失败(%s): %v", raw, err)
	}
	return out
}

// TestAbsorbBuiltinXray_MigratesToRuleLevel 验证核心语义保真：
// 依赖 builtin_xray 伪源提供自建节点的输出，迁移后必须改由规则并入，
// 否则该订阅会静默丢失全部自建节点。
func TestAbsorbBuiltinXray_MigratesToRuleLevel(t *testing.T) {
	db := legacyBuiltinXrayDB(t, `["src-remote","src-builtin"]`, `["rule-1"]`)

	if sourceExists(t, db, "src-builtin") {
		t.Errorf("builtin_xray 伪源应被迁移删除")
	}
	if !ruleEmbedsLocal(t, db, "rule-1") {
		t.Errorf("规则 rule-1 应继承 embed_local_nodes=1，否则输出会丢失自建节点")
	}
	// 远端源不受影响，悬空引用已清理
	if !sourceExists(t, db, "src-remote") {
		t.Errorf("远端源不应被删除")
	}
	ids := outputSourceIDs(t, db, "out-1")
	for _, id := range ids {
		if id == "src-builtin" {
			t.Errorf("source_ids 应清理掉已删源的悬空引用，实际=%v", ids)
		}
	}
	if len(ids) != 1 || ids[0] != "src-remote" {
		t.Errorf("source_ids 应仅剩远端源，实际=%v", ids)
	}
}

// TestAbsorbBuiltinXray_NoRuleKeepsSource 验证无语义落点时的保守策略：
// 输出没有挂任何规则时无处转移语义，此时必须保留源本体，
// 宁可入口冗余也不能让订阅静默变空。
func TestAbsorbBuiltinXray_NoRuleKeepsSource(t *testing.T) {
	db := legacyBuiltinXrayDB(t, `["src-builtin"]`, `[]`)

	if !sourceExists(t, db, "src-builtin") {
		t.Fatalf("输出未挂规则时，builtin_xray 源应保留以免静默丢失自建节点")
	}
	if got := outputSourceIDs(t, db, "out-1"); len(got) != 1 || got[0] != "src-builtin" {
		t.Errorf("保留源时 source_ids 不应被改动，实际=%v", got)
	}
}

// TestAbsorbBuiltinXray_UnreferencedSource 验证未被任何输出引用的伪源会被清理。
func TestAbsorbBuiltinXray_UnreferencedSource(t *testing.T) {
	db := legacyBuiltinXrayDB(t, `["src-remote"]`, `["rule-1"]`)

	if sourceExists(t, db, "src-builtin") {
		t.Errorf("未被引用的 builtin_xray 源应被清理")
	}
	// 远端源未被引用伪源，其规则不应被无端置位
	if ruleEmbedsLocal(t, db, "rule-1") {
		t.Errorf("未引用伪源的输出不应触发规则置位")
	}
}

// TestAbsorbBuiltinXray_MixedOutputsKeepsSource 验证判定以**输出**为单位。
//
// 两个输出共享同一伪源，其中 out-2 没挂任何规则。若按「任一引用它的输出挂了规则」
// 就删源（早期实现），out-2 会静默丢光自建节点——正是本迁移要避免的故障。
func TestAbsorbBuiltinXray_MixedOutputsKeepsSource(t *testing.T) {
	db := legacyBuiltinXrayDB(t, `["src-builtin"]`, `["rule-1"]`,
		`INSERT INTO sub_outputs (id,name,token,format,source_ids,rule_ids,cache_ttl_sec,enabled,created_at,updated_at)
		 VALUES ('out-2','无规则订阅','tok-2','v2ray','["src-builtin"]','[]',300,1,
		         '2024-01-01T00:00:00Z','2024-01-01T00:00:00Z')`)

	if !sourceExists(t, db, "src-builtin") {
		t.Fatalf("存在无规则可落点的输出(out-2)时，伪源必须保留")
	}
	for _, id := range []string{"out-1", "out-2"} {
		if got := outputSourceIDs(t, db, id); len(got) != 1 || got[0] != "src-builtin" {
			t.Errorf("保留源时 %s.source_ids 不应被改动，实际=%v", id, got)
		}
	}
	// 源还在就没有节点缺口，置位规则只会让共享该规则的其它输出凭空多出自建节点
	if ruleEmbedsLocal(t, db, "rule-1") {
		t.Errorf("保留源时不应置位规则")
	}
}

// TestAbsorbBuiltinXray_DanglingRuleRefKeepsSource 验证悬空规则引用不算落点。
//
// rule_ids 指向一条不存在的规则时，置位 UPDATE 一条都不命中，若仍把它当作落点
// 而删源，结果同样是静默丢失自建节点。运行时 loadRules 也会跳过悬空引用。
func TestAbsorbBuiltinXray_DanglingRuleRefKeepsSource(t *testing.T) {
	db := legacyBuiltinXrayDB(t, `["src-builtin"]`, `["ghost-rule"]`)

	if !sourceExists(t, db, "src-builtin") {
		t.Fatalf("rule_ids 为悬空引用时无处承载语义，伪源必须保留")
	}
	if got := outputSourceIDs(t, db, "out-1"); len(got) != 1 || got[0] != "src-builtin" {
		t.Errorf("保留源时 source_ids 不应被改动，实际=%v", got)
	}
}

// TestAbsorbBuiltinXray_DisabledSourceSkipsFlagging 验证禁用源的语义尊重：
//
// mergeNodes 对 !Enabled 的源直接跳过——禁用的伪源**当前不提供任何节点**。
// 若迁移仍按启用源的路径置位规则，用户「显式关掉」的自建节点会在升级后凭空
// 恢复。禁用是用户意图：正确做法是跳过置位、把源当垃圾行清理（删除是行为
// 等价的，输出在迁移前后都拿不到自建节点）。
func TestAbsorbBuiltinXray_DisabledSourceSkipsFlagging(t *testing.T) {
	db := legacyBuiltinXrayDB(t, `["src-remote","src-builtin"]`, `["rule-1"]`,
		`UPDATE sub_sources SET enabled = 0 WHERE id = 'src-builtin'`)

	if sourceExists(t, db, "src-builtin") {
		t.Errorf("禁用的伪源应被清理（它不提供节点，留着只会让入口收敛不彻底）")
	}
	if ruleEmbedsLocal(t, db, "rule-1") {
		t.Errorf("禁用源不应触发规则置位——用户明确关掉的自建节点不能凭空恢复")
	}
	ids := outputSourceIDs(t, db, "out-1")
	for _, id := range ids {
		if id == "src-builtin" {
			t.Errorf("已删源的悬空引用应被清理, 实际=%v", ids)
		}
	}
	if len(ids) != 1 || ids[0] != "src-remote" {
		t.Errorf("source_ids 应仅剩远端源, 实际=%v", ids)
	}
}

// TestAbsorbBuiltinXray_Idempotent 验证迁移可重复执行（每次启动都会跑）。
func TestAbsorbBuiltinXray_Idempotent(t *testing.T) {
	dir, err := os.MkdirTemp("", "qy-xray-builtin-idem-*")
	if err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	defer os.RemoveAll(dir)
	dbPath := filepath.Join(dir, "idem.db")

	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("初始化失败: %v", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := db.Exec(`INSERT INTO sub_sources (id,name,source_type,url_encrypted,format,enabled,sort_order,timeout_sec,created_at,updated_at)
	                     VALUES ('sb','自建','builtin_xray',NULL,'auto',1,1,15,?,?)`, now, now); err != nil {
		t.Fatalf("写入伪源失败: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO sub_outputs (id,name,token,format,source_ids,rule_ids,cache_ttl_sec,enabled,created_at,updated_at)
	                     VALUES ('o','o','t','v2ray','["sb"]','[]',300,1,?,?)`, now, now); err != nil {
		t.Fatalf("写入输出失败: %v", err)
	}
	db.Close()

	// 连续三次启动，迁移不得报错，也不得改变结果
	for i := 0; i < 3; i++ {
		d, err := InitDB(dbPath)
		if err != nil {
			t.Fatalf("第 %d 次 InitDB 失败: %v", i+1, err)
		}
		if !sourceExists(t, d, "sb") {
			t.Errorf("第 %d 次迁移后源应保留（输出无规则可落点）", i+1)
		}
		if got := outputSourceIDs(t, d, "o"); len(got) != 1 {
			t.Errorf("第 %d 次迁移后 source_ids 不应变化，实际=%v", i+1, got)
		}
		d.Close()
	}
}

// TestAbsorbBuiltinXray_DirtyJSON 验证脏数据不会让启动迁移失败
// （json_each 遇非法 JSON 会整条语句报错，进而导致服务起不来）。
//
// 脏行必须与一个尚未收敛的 builtin_xray 源共存：伪源不存在时迁移会提前返回，
// 根本走不到那几条 json_each 查询。此处 out-1 无规则可落点 → 源被保留，
// 从而证明迁移确实跑完了判定逻辑而非中途失败。
func TestAbsorbBuiltinXray_DirtyJSON(t *testing.T) {
	// 脏行在迁移前写入，因此 legacyBuiltinXrayDB 内的 InitDB 就是真实启动路径：
	// 若脏数据会炸，那里的 InitDB 会直接失败。
	db := legacyBuiltinXrayDB(t, `["src-builtin"]`, `[]`,
		`INSERT INTO sub_outputs (id,name,token,format,source_ids,rule_ids,cache_ttl_sec,enabled,created_at,updated_at)
		 VALUES ('out-dirty','脏','t2','v2ray','{not-json','also-bad',300,1,
		         '2024-01-01T00:00:00Z','2024-01-01T00:00:00Z')`)

	// 非法 source_ids 被自愈为空数组，而不是让整条迁移失败
	if got := outputSourceIDs(t, db, "out-dirty"); len(got) != 0 {
		t.Errorf("脏 source_ids 应自愈为空数组，实际=%v", got)
	}
	if !sourceExists(t, db, "src-builtin") {
		t.Errorf("out-1 无规则可落点，伪源应保留")
	}
}
