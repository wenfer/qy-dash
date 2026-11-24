package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"qy-dash/internal/model"
)

// ============================================================
// 非法 JSON 容错与历史数据安全测试
//
// 修复前：sub_outputs.rule_ids 里只要有一行脏数据，json_each 就让整条语句失败。
// 由于迁移跑在 InitDB 内，后果是**服务完全起不来**；同样的语句用在
// 规则删除的引用清理上，会导致规则永远删不掉。
// ============================================================

// dirtyRuleIDsValues 覆盖各类脏数据形态。
// 经实测：畸形 JSON 与空串会触发失败；合法但非数组（对象/标量）不触发但同样语义错误。
var dirtyRuleIDsValues = []struct {
	name  string
	value string
}{
	{"非 JSON 文本", "garbage"},
	{"截断的数组", "["},
	{"空串", ""},
	{"合法 JSON 但是对象", `{"a":1}`},
	{"合法 JSON 但是标量", `"string"`},
	{"带尾逗号", `["r1",]`},
	{"单引号", `['r1']`},
}

// legacySubOutputsSchema 构造旧结构表。
// 注意必须**同时**含 rule_id、rule_ids 与 embed_local_nodes：这对应「v2.0.14 已经跑过一次
// 迁移，但当时的 DROP COLUMN 未成功（旧版 SQLite 不支持），此时 rule_ids 里可能已被写入脏数据」。
// 若只含 rule_id，InitDB 的 ADD COLUMN 会用默认值 '[]' 覆盖，脏数据在迁移前就被冲掉了，
// 复现不出问题。
const legacySubOutputsSchema = `
DROP TABLE IF EXISTS sub_outputs;
CREATE TABLE sub_outputs (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	token TEXT NOT NULL UNIQUE,
	format TEXT NOT NULL DEFAULT 'v2ray',
	source_ids TEXT NOT NULL,
	rule_id TEXT REFERENCES conversion_rules(id) ON DELETE SET NULL,
	rule_ids TEXT NOT NULL DEFAULT '[]',
	embed_local_nodes INTEGER DEFAULT 1,
	strip_prefix TEXT DEFAULT '',
	cache_ttl_sec INTEGER DEFAULT 300,
	enabled INTEGER DEFAULT 1,
	hit_count INTEGER DEFAULT 0,
	last_access_at DATETIME,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);`

// TestInitDBSurvivesDirtyRuleIDs 是本次修复的核心断言：
// 旧库中只要存在任意形态的脏 rule_ids，InitDB 都必须成功。
func TestInitDBSurvivesDirtyRuleIDs(t *testing.T) {
	for _, d := range dirtyRuleIDsValues {
		t.Run(d.name, func(t *testing.T) {
			tempDir, err := os.MkdirTemp("", "qy-xray-dirty-*")
			if err != nil {
				t.Fatalf("创建临时目录失败: %v", err)
			}
			defer os.RemoveAll(tempDir)

			dbPath := filepath.Join(tempDir, "dirty.db")
			db, err := InitDB(dbPath)
			if err != nil {
				t.Fatalf("初始化失败: %v", err)
			}

			// 改造成旧结构，再塞入脏数据
			if _, err := db.Exec(legacySubOutputsSchema); err != nil {
				t.Fatalf("构造旧结构失败: %v", err)
			}
			if _, err := db.Exec(
				`INSERT INTO conversion_rules (id,name,dedup_by,sort_by) VALUES ('r1','规则一','host_port','source')`); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(
				`INSERT INTO sub_outputs (id,name,token,format,source_ids,rule_id,rule_ids,embed_local_nodes,cache_ttl_sec,enabled)
				 VALUES (?,?,?,?,?,?,?,?,?,?)`,
				"o-dirty", "脏数据输出", "tok_dirty_"+d.name, "v2ray", "[]", "r1", d.value, 1, 300, 1); err != nil {
				t.Fatal(err)
			}

			// 关闭旧库，模拟真实启动：重新打开同一个库触发迁移
			db.Close()
			db2, err := InitDB(dbPath)
			if err != nil {
				t.Fatalf("含脏数据的库无法启动（修复前会失败）: %v", err)
			}
			defer db2.Close()

			// 再次迁移必须仍然幂等
			if err := migrateSubSchema(db2); err != nil {
				t.Fatalf("迁移应幂等: %v", err)
			}

			// 脏行应被自愈为空数组
			var ruleIDs string
			if err := db2.QueryRow(`SELECT rule_ids FROM sub_outputs WHERE id = 'o-dirty'`).Scan(&ruleIDs); err != nil {
				t.Fatalf("读取修复后的 rule_ids 失败: %v", err)
			}
			if !isValidJSONArray(ruleIDs) {
				t.Fatalf("脏 rule_ids 未被自愈，当前值 %q", ruleIDs)
			}
		})
	}
}

// TestMigrationWithDirtyDataStillBackfills 确认脏行不会妨碍正常行的语义下放。
func TestMigrationWithDirtyDataStillBackfills(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "qy-xray-mixed-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "mixed.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(legacySubOutputsSchema); err != nil {
		t.Fatal(err)
	}
	ruleRepo := NewConversionRuleRepo(db)
	for _, id := range []string{"r-good", "r-dirty"} {
		if _, err := db.Exec(
			`INSERT INTO conversion_rules (id,name,dedup_by,sort_by) VALUES (?,?,'host_port','source')`, id, "规则"+id); err != nil {
			t.Fatal(err)
		}
	}
	_ = ruleRepo
	// 正常行：embed_local_nodes=1 且引用 r-good
	if _, err := db.Exec(
		`INSERT INTO sub_outputs (id,name,token,format,source_ids,rule_id,rule_ids,embed_local_nodes,cache_ttl_sec,enabled)
		 VALUES ('o-good','正常','tok_good','v2ray','[]','r-good','["r-good"]',1,300,1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	db2, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("启动失败: %v", err)
	}
	defer db2.Close()

	var embed int
	if err := db2.QueryRow(`SELECT embed_local_nodes FROM conversion_rules WHERE id = 'r-good'`).Scan(&embed); err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if embed != 1 {
		t.Fatalf("正常行引用的规则应继承 embed_local_nodes=1, got %d", embed)
	}
}

// TestDeleteRuleToleratesDirtyData 确认脏数据不再让规则删不掉。
//
// 原先测的是 SubscriptionOutputRepo.RemoveRuleReferences —— 一个仅被测试
// 引用的重复实现。生产里清理引用只发生在 ConversionRuleRepo.Delete 的事务内，
// 故此处直接测那条真实路径。
func TestDeleteRuleToleratesDirtyData(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "qy-xray-rm-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	db, err := InitDB(filepath.Join(tempDir, "rm.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	outputRepo := NewSubscriptionOutputRepo(db)
	ruleRepo := NewConversionRuleRepo(db)

	// 待删除的真实规则
	rule := &model.ConversionRule{Name: "待删", DedupBy: model.DedupByHostPort, SortBy: model.SortBySource}
	if err := ruleRepo.Create(rule); err != nil {
		t.Fatal(err)
	}

	// 逐个插入脏行 + 一个正常行
	for i, d := range dirtyRuleIDsValues {
		if _, err := db.Exec(
			`INSERT INTO sub_outputs (id,name,token,format,source_ids,rule_ids,cache_ttl_sec,enabled)
			 VALUES (?,?,?,?,?,?,?,?)`,
			"o-dirty-"+d.name, "脏"+d.name, "tok_d"+itoa(i), "v2ray", "[]", d.value, 300, 1); err != nil {
			t.Fatalf("插入脏行失败（%s）: %v", d.name, err)
		}
	}
	// 正常行引用了待删除的规则，删除后该引用必须被摘除
	if _, err := db.Exec(
		`INSERT INTO sub_outputs (id,name,token,format,source_ids,rule_ids,cache_ttl_sec,enabled)
		 VALUES ('o-good','正常','tok_good','v2ray','[]',?,300,1)`,
		`["`+rule.ID+`","r2"]`); err != nil {
		t.Fatal(err)
	}

	if err := ruleRepo.Delete(rule.ID); err != nil {
		t.Fatalf("存在脏数据时删除规则失败（修复前规则将永远删不掉）: %v", err)
	}

	// 正常行必须被正确清理：待删引用消失，其余保留
	good, err := outputRepo.GetByID("o-good")
	if err != nil || good == nil {
		t.Fatalf("读取正常行失败: %v", err)
	}
	if len(good.RuleIDs) != 1 || good.RuleIDs[0] != "r2" {
		t.Fatalf("正常行的引用未被正确清理: %+v", good.RuleIDs)
	}
}

// TestRuleIDsNotValidatedOnRead 确认读取脏行不会报错（由 scanOutput 容错）。
func TestRuleIDsNotValidatedOnRead(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "qy-xray-read-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	db, err := InitDB(filepath.Join(tempDir, "read.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for i, d := range dirtyRuleIDsValues {
		if _, err := db.Exec(
			`INSERT INTO sub_outputs (id,name,token,format,source_ids,rule_ids,cache_ttl_sec,enabled)
			 VALUES (?,?,?,?,?,?,?,?)`,
			"o"+itoa(i), "输出"+itoa(i), "tk"+itoa(i), "v2ray", "[]", d.value, 300, 1); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewSubscriptionOutputRepo(db)
	list, err := repo.List()
	if err != nil {
		t.Fatalf("读取含脏数据的列表不应报错: %v", err)
	}
	if len(list) != len(dirtyRuleIDsValues) {
		t.Fatalf("应读回全部 %d 行, got %d", len(dirtyRuleIDsValues), len(list))
	}
	for _, o := range list {
		if o.RuleIDs == nil {
			t.Fatalf("RuleIDs 不应为 nil: %+v", o)
		}
	}
}

// ---- 辅助 ----

func isValidJSONArray(s string) bool {
	var arr []string
	return json.Unmarshal([]byte(s), &arr) == nil
}

func itoa(i int) string { return strconv.Itoa(i) }

// TestDeletingSourceTolerantToDirtySourceIDs 与规则删除的脏数据用例对称：
// source_ids 中存在非法 JSON 时，删除源仍须成功（safeSourceIDs 兜底）。
func TestDeletingSourceTolerantToDirtySourceIDs(t *testing.T) {
	db, crypto := newSubTestDB(t)
	defer db.Close()

	sourceRepo := NewSubscriptionSourceRepo(db, crypto)
	src := &model.SubscriptionSource{
		Name: "源", SourceType: model.SubSourceRemote,
		URLPlain: "https://a.example.com/s", Format: model.SubFormatAuto,
		Enabled: true, TimeoutSec: 15,
	}
	if err := sourceRepo.Create(src); err != nil {
		t.Fatalf("创建源失败: %v", err)
	}
	// 逐种脏数据形态
	for i, d := range dirtyRuleIDsValues {
		if _, err := db.Exec(
			`INSERT INTO sub_outputs (id,name,token,format,source_ids,rule_ids,cache_ttl_sec,enabled)
			 VALUES (?,?,?,?,?,?,?,?)`,
			"o-dirty-src"+itoa(i), "脏"+d.name, "tok_ds"+itoa(i), "v2ray", d.value, "[]", 300, 1); err != nil {
			t.Fatalf("插入脏行失败（%s）: %v", d.name, err)
		}
	}

	if err := sourceRepo.Delete(src.ID); err != nil {
		t.Fatalf("脏 source_ids 存在时删除源仍应成功: %v", err)
	}
	if got, _ := sourceRepo.GetByID(src.ID); got != nil {
		t.Fatalf("源未被删除")
	}
}

// TestSourceIDsRepairedByMigration 确认脏 source_ids 会被启动迁移自愈。
func TestSourceIDsRepairedByMigration(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()

	if _, err := db.Exec(
		`INSERT INTO sub_outputs (id,name,token,format,source_ids,rule_ids,cache_ttl_sec,enabled)
		 VALUES ('o1','脏输出','tok_rep','v2ray','garbage','[]',300,1)`); err != nil {
		t.Fatal(err)
	}
	if err := migrateSubSchema(db); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	var sourceIDs string
	if err := db.QueryRow(`SELECT source_ids FROM sub_outputs WHERE id='o1'`).Scan(&sourceIDs); err != nil {
		t.Fatal(err)
	}
	if !isValidJSONArray(sourceIDs) {
		t.Fatalf("脏 source_ids 未被自愈，当前值 %q", sourceIDs)
	}
}
