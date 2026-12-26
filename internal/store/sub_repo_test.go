package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
)

func newSubTestDB(t *testing.T) (*sql.DB, *config.CryptoService) {
	t.Helper()
	tempDir, err := os.MkdirTemp("", "qy-xray-sub-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(tempDir) })
	t.Setenv("HOME", tempDir)

	db, err := InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	crypto, err := config.NewCryptoService("test-passphrase-abc", tempDir)
	if err != nil {
		t.Fatalf("failed to create crypto: %v", err)
	}
	return db, crypto
}

func TestNodeNameOverridesCRUD(t *testing.T) {
	db, crypto := newSubTestDB(t)
	repo := NewSubscriptionSourceRepo(db, crypto)

	initial, err := repo.GetNodeNameOverrides()
	if err != nil || len(initial) != 0 {
		t.Fatalf("初始覆盖应为空, got %v, err=%v", initial, err)
	}

	overrides := []model.NodeNameOverride{
		{NodeKey: "45.87.166.251:443", OriginalName: "45.87.166.251", CustomName: "🇺🇸美国 45.87.166.251", CountryCode: "US"},
		{NodeKey: "1.2.3.4:443", OriginalName: "node-raw", CustomName: "🇭🇰香港 node-raw", CountryCode: "HK"},
	}
	if err := repo.SaveNodeNameOverrides(overrides); err != nil {
		t.Fatalf("保存覆盖失败: %v", err)
	}
	got, err := repo.GetNodeNameOverrides()
	if err != nil || len(got) != 2 {
		t.Fatalf("读取覆盖失败: got %v, err=%v", got, err)
	}
	if got["45.87.166.251:443"].CustomName != "🇺🇸美国 45.87.166.251" {
		t.Errorf("覆盖名不符: %+v", got["45.87.166.251:443"])
	}

	// 幂等更新
	overrides[0].CustomName = "🇺🇸美国 US-3"
	if err := repo.SaveNodeNameOverrides(overrides); err != nil {
		t.Fatal(err)
	}
	got, err = repo.GetNodeNameOverrides()
	if err != nil || got["45.87.166.251:443"].CustomName != "🇺🇸美国 US-3" || len(got) != 2 {
		t.Fatalf("覆盖更新失败: got %v, err=%v", got, err)
	}

	if err := repo.DeleteNodeNameOverrides(); err != nil {
		t.Fatal(err)
	}
	got, err = repo.GetNodeNameOverrides()
	if err != nil || len(got) != 0 {
		t.Fatalf("清空覆盖失败: got %v, err=%v", got, err)
	}
}

func TestSubSourceRepoCRUD(t *testing.T) {
	db, crypto := newSubTestDB(t)
	repo := NewSubscriptionSourceRepo(db, crypto)

	rawURL := "https://sub.example.com/link/abc123?token=secret&mu=0"
	src := &model.SubscriptionSource{
		Name:           "机场 A",
		Prefix:         "[香港专线] ",
		SourceType:     model.SubSourceRemote,
		URLPlain:       rawURL,
		Format:         model.SubFormatAuto,
		Enabled:        true,
		SortOrder:      1,
		RequestHeaders: `{"User-Agent":"clash-verge/v1"}`,
		TimeoutSec:     15,
	}
	if err := repo.Create(src); err != nil {
		t.Fatalf("failed to create source: %v", err)
	}
	if src.ID == "" {
		t.Fatalf("expected source ID to be generated")
	}
	if src.LastStatus != model.SubStatusNever {
		t.Fatalf("expected default status never, got %q", src.LastStatus)
	}

	fetched, err := repo.GetByID(src.ID)
	if err != nil || fetched == nil {
		t.Fatalf("failed to get source: %v", err)
	}
	if fetched.Prefix != "[香港专线] " {
		t.Fatalf("Prefix 丢失: got %q want %q", fetched.Prefix, "[香港专线] ")
	}
	// 加密字段往返一致性
	if fetched.URLPlain != rawURL {
		t.Fatalf("URL 解密往返不一致: got %q want %q", fetched.URLPlain, rawURL)
	}
	// 密文不泄露明文
	if string(fetched.URLEncrypted) == rawURL {
		t.Fatalf("URL 应以密文存储")
	}
	// 脱敏展示不含 token
	if fetched.URLMasked != "https://sub.example.com/****" {
		t.Fatalf("脱敏 URL 不符合预期: %q", fetched.URLMasked)
	}
	if !fetched.Enabled || fetched.SortOrder != 1 {
		t.Fatalf("mismatched source fields: %+v", fetched)
	}
	if fetched.RequestHeaders != `{"User-Agent":"clash-verge/v1"}` {
		t.Fatalf("request_headers 丢失: %q", fetched.RequestHeaders)
	}

	// Update：不带 URLPlain 应保持原密文
	fetched.Name = "机场 A 改名"
	fetched.Prefix = "[VIP] "
	fetched.NodeCount = 42
	fetched.LastStatus = model.SubStatusOK
	if err := repo.Update(fetched); err != nil {
		t.Fatalf("failed to update source: %v", err)
	}
	again, err := repo.GetByID(src.ID)
	if err != nil || again == nil {
		t.Fatalf("failed to re-get source: %v", err)
	}
	if again.Name != "机场 A 改名" || again.Prefix != "[VIP] " || again.NodeCount != 42 || again.LastStatus != model.SubStatusOK {
		t.Fatalf("update 未生效: %+v", again)
	}
	if again.URLPlain != rawURL {
		t.Fatalf("update 后 URL 密文应保持: got %q", again.URLPlain)
	}

	// UpdateFetchStatus 回写运行时状态
	now := time.Now().UTC()
	again.LastFetchAt = &now
	again.LastSuccessAt = &now
	again.LastStatus = model.SubStatusOK
	again.LastError = ""
	again.ContentHash = "deadbeef"
	again.LastUserInfo = "total=1024"
	if err := repo.UpdateFetchStatus(again); err != nil {
		t.Fatalf("failed to update fetch status: %v", err)
	}
	status, err := repo.GetByID(src.ID)
	if err != nil || status == nil {
		t.Fatalf("failed to get after status update: %v", err)
	}
	if status.ContentHash != "deadbeef" || status.LastUserInfo != "total=1024" {
		t.Fatalf("fetch status 未回写: %+v", status)
	}
	if status.LastSuccessAt == nil {
		t.Fatalf("last_success_at 应已写入")
	}

	// List 含该源
	list, err := repo.List()
	if err != nil {
		t.Fatalf("failed to list sources: %v", err)
	}
	if len(list) != 1 || list[0].ID != src.ID {
		t.Fatalf("list 结果异常: %+v", list)
	}

	if err := repo.Delete(src.ID); err != nil {
		t.Fatalf("failed to delete source: %v", err)
	}
	gone, err := repo.GetByID(src.ID)
	if err != nil || gone != nil {
		t.Fatalf("delete 后仍能查到源: %+v", gone)
	}
}

func TestConversionRuleRepoCRUD(t *testing.T) {
	db, _ := newSubTestDB(t)
	repo := NewConversionRuleRepo(db)

	rule := &model.ConversionRule{
		Name:             "默认规则",
		Description:      "过滤过期节点",
		IncludeKeywords:  "香港,美国",
		ExcludeKeywords:  "过期,官网",
		Protocols:        "vless,trojan",
		FilterExpired:    true,
		DedupBy:          model.DedupByHostPort,
		RenameTemplate:   "{region} {name}",
		KeepOriginalName: false,
		SortBy:           model.SortBySource,
		MaxNodes:         100,
		EmbedLocalNodes:  true,
	}
	if err := repo.Create(rule); err != nil {
		t.Fatalf("failed to create rule: %v", err)
	}
	if rule.ID == "" {
		t.Fatalf("expected rule ID to be generated")
	}

	fetched, err := repo.GetByID(rule.ID)
	if err != nil || fetched == nil {
		t.Fatalf("failed to get rule: %v", err)
	}
	if fetched.IncludeKeywords != "香港,美国" || !fetched.FilterExpired {
		t.Fatalf("mismatched rule fields: %+v", fetched)
	}
	if fetched.DedupBy != model.DedupByHostPort || fetched.MaxNodes != 100 {
		t.Fatalf("mismatched rule enums: %+v", fetched)
	}
	if !fetched.EmbedLocalNodes {
		t.Fatalf("embed_local_nodes 应往返保持: %+v", fetched)
	}

	fetched.MaxNodes = 0
	fetched.DedupBy = model.DedupByFullLink
	if err := repo.Update(fetched); err != nil {
		t.Fatalf("failed to update rule: %v", err)
	}
	again, err := repo.GetByID(rule.ID)
	if err != nil || again == nil {
		t.Fatalf("failed to re-get rule: %v", err)
	}
	if again.MaxNodes != 0 || again.DedupBy != model.DedupByFullLink {
		t.Fatalf("rule update 未生效: %+v", again)
	}

	list, err := repo.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("rule list 结果异常: %v %+v", err, list)
	}

	if err := repo.Delete(rule.ID); err != nil {
		t.Fatalf("failed to delete rule: %v", err)
	}
	gone, err := repo.GetByID(rule.ID)
	if err != nil || gone != nil {
		t.Fatalf("delete 后仍能查到规则")
	}
}

func TestSubscriptionOutputRepoCRUD(t *testing.T) {
	db, _ := newSubTestDB(t)
	ruleRepo := NewConversionRuleRepo(db)
	repo := NewSubscriptionOutputRepo(db)

	rule := &model.ConversionRule{Name: "r1"}
	if err := ruleRepo.Create(rule); err != nil {
		t.Fatalf("failed to create rule: %v", err)
	}

	out := &model.SubscriptionOutput{
		Name:        "我的全量订阅",
		Token:       "tok_abcdef0123456789",
		Format:      model.OutputFormatClashMeta,
		SourceIDs:   []string{"src_a", "src_b"},
		RuleIDs:     []string{rule.ID, "rule_b"},
		StripPrefix: "【精品】",
		CacheTTLSec: 300,
		Enabled:     true,
	}
	if err := repo.Create(out); err != nil {
		t.Fatalf("failed to create output: %v", err)
	}
	if out.ID == "" {
		t.Fatalf("expected output ID to be generated")
	}

	fetched, err := repo.GetByID(out.ID)
	if err != nil || fetched == nil {
		t.Fatalf("failed to get output: %v", err)
	}
	if fetched.Token != "tok_abcdef0123456789" {
		t.Fatalf("token 应直接返回: %q", fetched.Token)
	}
	if len(fetched.SourceIDs) != 2 || fetched.SourceIDs[0] != "src_a" {
		t.Fatalf("source_ids JSON 往返失败: %+v", fetched.SourceIDs)
	}
	if len(fetched.RuleIDs) != 2 || fetched.RuleIDs[0] != rule.ID || fetched.RuleIDs[1] != "rule_b" {
		t.Fatalf("rule_ids JSON 往返失败: %+v", fetched.RuleIDs)
	}

	// GetByToken
	byTok, err := repo.GetByToken("tok_abcdef0123456789")
	if err != nil || byTok == nil || byTok.ID != out.ID {
		t.Fatalf("GetByToken 查询失败: %v", err)
	}
	if _, err := repo.GetByToken("not_exist_token"); err != nil {
		t.Fatalf("GetByToken 不存在时应返回 nil, nil: %v", err)
	}

	// AddHits：公开端点走内存累加后批量落库
	if err := repo.AddHits(out.ID, 1); err != nil {
		t.Fatalf("failed to record access: %v", err)
	}
	if err := repo.AddHits(out.ID, 1); err != nil {
		t.Fatalf("failed to record access 2: %v", err)
	}
	acc, err := repo.GetByID(out.ID)
	if err != nil || acc == nil {
		t.Fatalf("failed to get after access: %v", err)
	}
	if acc.HitCount != 2 {
		t.Fatalf("hit_count 应为 2, got %d", acc.HitCount)
	}
	if acc.LastAccessAt == nil {
		t.Fatalf("last_access_at 应已写入")
	}

	// RotateToken
	if err := repo.RotateToken(out.ID, "tok_new_9876543210"); err != nil {
		t.Fatalf("failed to rotate token: %v", err)
	}
	rotated, err := repo.GetByToken("tok_new_9876543210")
	if err != nil || rotated == nil {
		t.Fatalf("rotate 后新 token 查不到: %v", err)
	}
	old, err := repo.GetByToken("tok_abcdef0123456789")
	if err != nil || old != nil {
		t.Fatalf("rotate 后旧 token 应失效")
	}

	// 删除规则后输出中的悬空引用应被清理。
	// 走 RuleRepo.Delete —— 这是生产里唯一会清理引用的路径
	// （引用清理与规则删除在同一事务内完成）。
	if err := NewConversionRuleRepo(repo.db).Delete(rule.ID); err != nil {
		t.Fatalf("删除规则失败: %v", err)
	}
	afterRuleDel, err := repo.GetByID(out.ID)
	if err != nil || afterRuleDel == nil {
		t.Fatalf("failed to get output after rule removal: %v", err)
	}
	for _, rid := range afterRuleDel.RuleIDs {
		if rid == rule.ID {
			t.Fatalf("清理后仍引用已删除规则: %+v", afterRuleDel.RuleIDs)
		}
	}
	if len(afterRuleDel.RuleIDs) != 1 || afterRuleDel.RuleIDs[0] != "rule_b" {
		t.Fatalf("其余引用应保留: %+v", afterRuleDel.RuleIDs)
	}

	list, err := repo.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("output list 结果异常: %v", err)
	}

	if err := repo.Delete(out.ID); err != nil {
		t.Fatalf("failed to delete output: %v", err)
	}
}

func TestSubCacheRepo(t *testing.T) {
	db, _ := newSubTestDB(t)
	repo := NewSubCacheRepo(db)

	miss, err := repo.Get("missing-key")
	if err != nil || miss != nil {
		t.Fatalf("未命中应返回 nil, nil: %v", err)
	}

	c := &model.SubCache{
		CacheKey:    "key-1",
		Payload:     []byte("dHJvbG8="),
		ContentType: "text/plain; charset=utf-8",
		ETag:        `"abc"`,
		NodeCount:   12,
		ExpiresAt:   time.Now().UTC().Add(5 * time.Minute),
	}
	if err := repo.Put(c); err != nil {
		t.Fatalf("failed to put cache: %v", err)
	}

	got, err := repo.Get("key-1")
	if err != nil || got == nil {
		t.Fatalf("failed to get cache: %v", err)
	}
	if string(got.Payload) != "dHJvbG8=" || got.ETag != `"abc"` || got.NodeCount != 12 {
		t.Fatalf("cache 往返不一致: %+v", got)
	}
	if got.ContentType != "text/plain; charset=utf-8" {
		t.Fatalf("content_type 不一致: %q", got.ContentType)
	}

	// 覆盖写
	c.NodeCount = 20
	if err := repo.Put(c); err != nil {
		t.Fatalf("failed to overwrite cache: %v", err)
	}
	got2, err := repo.Get("key-1")
	if err != nil || got2 == nil || got2.NodeCount != 20 {
		t.Fatalf("覆盖写未生效: %+v", got2)
	}

	// 惰性清理过期行
	expired := &model.SubCache{
		CacheKey:    "key-expired",
		Payload:     []byte("x"),
		ContentType: "text/plain",
		ExpiresAt:   time.Now().UTC().Add(-time.Minute),
	}
	if err := repo.Put(expired); err != nil {
		t.Fatalf("failed to put expired cache: %v", err)
	}
	if err := repo.PurgeExpired(); err != nil {
		t.Fatalf("failed to purge expired: %v", err)
	}
	if _, err := repo.Get("key-expired"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSubMigrateIdempotent(t *testing.T) {
	db, _ := newSubTestDB(t)
	// 重复执行迁移应幂等
	if err := migrateSchema(db); err != nil {
		t.Fatalf("migrateSchema 应幂等: %v", err)
	}
	if err := migrateSchema(db); err != nil {
		t.Fatalf("migrateSchema 二次执行应幂等: %v", err)
	}
}

// TestSubSchemaMigrationFromLegacy 验证 v2.0.14 的列级迁移：
// 旧库（rule_id / 输出级 embed_local_nodes / 源级 include_local_nodes）能平滑升级为新结构。
func TestSubSchemaMigrationFromLegacy(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "qy-xray-sub-migrate-*")
	if err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	defer os.RemoveAll(tempDir)
	t.Setenv("HOME", tempDir)

	dbPath := filepath.Join(tempDir, "legacy.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("初始化数据库失败: %v", err)
	}
	defer db.Close()

	crypto, err := config.NewCryptoService("test-passphrase-abc", tempDir)
	if err != nil {
		t.Fatalf("创建加密服务失败: %v", err)
	}

	// 1. 造一份旧结构的表（模拟 v2.0.14 之前创建的库）
	legacySchema := `
	DROP TABLE IF EXISTS sub_outputs;
	DROP TABLE IF EXISTS conversion_rules;
	DROP TABLE IF EXISTS sub_sources;
	CREATE TABLE sub_sources (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, source_type TEXT NOT NULL DEFAULT 'remote',
		url_encrypted BLOB, format TEXT NOT NULL DEFAULT 'auto', enabled INTEGER DEFAULT 1,
		sort_order INTEGER DEFAULT 0, request_headers TEXT,
		include_local_nodes INTEGER DEFAULT 0, timeout_sec INTEGER DEFAULT 15,
		last_fetch_at DATETIME, last_success_at DATETIME, last_status TEXT DEFAULT 'never',
		last_error TEXT, last_etag TEXT, last_userinfo TEXT, node_count INTEGER DEFAULT 0,
		content_hash TEXT, created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE conversion_rules (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT,
		include_keywords TEXT DEFAULT '', exclude_keywords TEXT DEFAULT '', protocols TEXT DEFAULT '',
		filter_expired INTEGER DEFAULT 1, dedup_by TEXT DEFAULT 'host_port', rename_template TEXT,
		keep_original_name INTEGER DEFAULT 0, sort_by TEXT DEFAULT 'source',
		max_nodes INTEGER DEFAULT 0, sort_order INTEGER DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE sub_outputs (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, token TEXT NOT NULL UNIQUE,
		format TEXT NOT NULL DEFAULT 'v2ray', source_ids TEXT NOT NULL,
		rule_id TEXT REFERENCES conversion_rules(id) ON DELETE SET NULL,
		embed_local_nodes INTEGER DEFAULT 1, strip_prefix TEXT DEFAULT '',
		cache_ttl_sec INTEGER DEFAULT 300, enabled INTEGER DEFAULT 1, hit_count INTEGER DEFAULT 0,
		last_access_at DATETIME, created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);`
	if _, err := db.Exec(legacySchema); err != nil {
		t.Fatalf("构造旧结构失败: %v", err)
	}

	// 2. 用原始 SQL 灌入旧数据（旧表没有新列，不能走新仓库）
	ruleID := "rule-legacy"
	sourceID := "src-legacy"
	if _, err := db.Exec(
		`INSERT INTO conversion_rules (id, name, dedup_by, sort_by) VALUES (?, ?, ?, ?)`,
		ruleID, "旧规则", "host_port", "source"); err != nil {
		t.Fatalf("插入旧规则失败: %v", err)
	}
	encURL, err := crypto.EncryptString("https://a.example.com/s")
	if err != nil {
		t.Fatalf("加密失败: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO sub_sources (id, name, source_type, url_encrypted, format, enabled, include_local_nodes, timeout_sec)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		sourceID, "旧源", "remote", encURL, "auto", 1, 1, 15); err != nil {
		t.Fatalf("插入旧源失败: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO sub_outputs (id, name, token, format, source_ids, rule_id, embed_local_nodes, cache_ttl_sec, enabled)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"out-legacy", "旧输出", "tok_legacy", "v2ray", `["`+sourceID+`"]`, ruleID, 1, 300, 1); err != nil {
		t.Fatalf("插入旧输出失败: %v", err)
	}

	// 3. 执行迁移（生产环境由 InitDB 调用，这里显式再跑一次验证幂等）
	if err := migrateSubSchema(db); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	if err := migrateSubSchema(db); err != nil {
		t.Fatalf("迁移应幂等: %v", err)
	}

	// 4. 校验：rule_id → rule_ids 单元素数组
	outputRepo := NewSubscriptionOutputRepo(db)
	out, err := outputRepo.GetByID("out-legacy")
	if err != nil || out == nil {
		t.Fatalf("迁移后应能查到输出: %v", err)
	}
	if len(out.RuleIDs) != 1 || out.RuleIDs[0] != ruleID {
		t.Fatalf("rule_id 应迁移为单元素 rule_ids: %+v", out.RuleIDs)
	}

	// 5. 校验：输出级 embed_local_nodes=1 的语义下放到规则
	ruleRepo := NewConversionRuleRepo(db)
	migratedRule, err := ruleRepo.GetByID(ruleID)
	if err != nil || migratedRule == nil {
		t.Fatalf("迁移后应能查到规则: %v", err)
	}
	if !migratedRule.EmbedLocalNodes {
		t.Fatalf("输出原先开启并入，规则应继承 embed_local_nodes=1: %+v", migratedRule)
	}

	// 6. 校验：旧列已清理
	if hasColumn(db, "sub_outputs", "rule_id") {
		t.Fatalf("rule_id 列应被清理")
	}
	if hasColumn(db, "sub_outputs", "embed_local_nodes") {
		t.Fatalf("sub_outputs.embed_local_nodes 列应被清理")
	}
	if hasColumn(db, "sub_sources", "include_local_nodes") {
		t.Fatalf("sub_sources.include_local_nodes 列应被清理")
	}
	if !hasColumn(db, "conversion_rules", "embed_local_nodes") {
		t.Fatalf("conversion_rules.embed_local_nodes 应存在")
	}

	// 7. 迁移后仓库仍可正常写入（列数匹配）
	sourceRepo := NewSubscriptionSourceRepo(db, crypto)
	fetchedSrc, err := sourceRepo.GetByID(sourceID)
	if err != nil || fetchedSrc == nil {
		t.Fatalf("迁移后应能查到源: %v", err)
	}
	fetchedSrc.Name = "改名后"
	if err := sourceRepo.Update(fetchedSrc); err != nil {
		t.Fatalf("迁移后更新源失败: %v", err)
	}
	if err := outputRepo.Update(out); err != nil {
		t.Fatalf("迁移后更新输出失败: %v", err)
	}
}

func TestSubRepoNodeLivenessAndRuleFilterInvalid(t *testing.T) {
	db, crypto := newSubTestDB(t)

	sourceRepo := NewSubscriptionSourceRepo(db, crypto)
	ruleRepo := NewConversionRuleRepo(db)

	// 1. 测试节点存活检测状态保存与读取
	status := &model.SubSongzhongStatus{
		NodeKey:     "hk01.test.com:443",
		IsSongzhong: true,
		Reason:      "标记为送中",
		IsAlive:     false,
		LatencyMs:   125.8,
		CheckError:  "TCP 连接握手超时 (Timed Out)",
		CheckedAt:   time.Now().UTC(),
	}
	if err := sourceRepo.SaveSongzhongStatus(status); err != nil {
		t.Fatalf("保存节点检测状态失败: %v", err)
	}

	got, err := sourceRepo.GetSongzhongStatus("hk01.test.com:443")
	if err != nil || got == nil {
		t.Fatalf("查询节点检测状态失败: %v", err)
	}
	if got.IsAlive != false || !got.IsSongzhong || got.LatencyMs != 125.8 || got.CheckError != "TCP 连接握手超时 (Timed Out)" {
		t.Fatalf("读取到的节点状态不符合预期: %+v", got)
	}

	all, err := sourceRepo.GetAllSongzhongStatus()
	if err != nil || len(all) == 0 {
		t.Fatalf("GetAllSongzhongStatus 失败: %v, len=%d", err, len(all))
	}
	if all["hk01.test.com:443"].CheckError != "TCP 连接握手超时 (Timed Out)" {
		t.Fatalf("GetAllSongzhongStatus 映射结果不符合预期: %+v", all["hk01.test.com:443"])
	}

	// 2. 测试转换规则 filter_invalid 保存与读取
	rule := &model.ConversionRule{
		ID:            "rule-filter-invalid",
		Name:          "过滤死节点规则",
		FilterExpired: true,
		FilterInvalid: true,
	}
	if err := ruleRepo.Create(rule); err != nil {
		t.Fatalf("创建带 FilterInvalid 的规则失败: %v", err)
	}

	fetchedRule, err := ruleRepo.GetByID("rule-filter-invalid")
	if err != nil || fetchedRule == nil {
		t.Fatalf("读取规则失败: %v", err)
	}
	if !fetchedRule.FilterInvalid {
		t.Fatalf("FilterInvalid 应为 true")
	}

	fetchedRule.FilterInvalid = false
	if err := ruleRepo.Update(fetchedRule); err != nil {
		t.Fatalf("更新规则失败: %v", err)
	}
	fetchedRule2, _ := ruleRepo.GetByID("rule-filter-invalid")
	if fetchedRule2.FilterInvalid {
		t.Fatalf("更新后 FilterInvalid 应为 false")
	}
}

func TestSubOutputTrafficStoreAndReset(t *testing.T) {
	db, _ := newSubTestDB(t)
	repo := NewSubscriptionOutputRepo(db)

	expireAt := time.Now().Add(30 * 24 * time.Hour).UTC().Truncate(time.Second)
	out := &model.SubscriptionOutput{
		ID:                "out-traffic-1",
		Name:              "流量测试订阅",
		Token:             "token-traffic-1",
		Format:            model.OutputFormatClash,
		TrafficLimitBytes: 50 * 1024 * 1024 * 1024, // 50GB
		TrafficUsedBytes:  10 * 1024 * 1024 * 1024, // 10GB
		TrafficExpireAt:   &expireAt,
		OverQuotaAction:   "block",
		TrafficResetDay:   5,
		Enabled:           true,
	}
	if err := repo.Create(out); err != nil {
		t.Fatalf("创建带流量控制的输出订阅失败: %v", err)
	}

	got, err := repo.GetByID("out-traffic-1")
	if err != nil || got == nil {
		t.Fatalf("读取输出订阅失败: %v", err)
	}
	if got.TrafficLimitBytes != out.TrafficLimitBytes || got.TrafficUsedBytes != out.TrafficUsedBytes {
		t.Fatalf("读取到的流量限制/使用不符: limit=%d, used=%d", got.TrafficLimitBytes, got.TrafficUsedBytes)
	}
	if got.OverQuotaAction != "block" || got.TrafficResetDay != 5 {
		t.Fatalf("读取到的策略不符: action=%s, resetDay=%d", got.OverQuotaAction, got.TrafficResetDay)
	}
	if got.TrafficExpireAt == nil || !got.TrafficExpireAt.Equal(expireAt) {
		t.Fatalf("读取到的过期时间不符: got=%v, want=%v", got.TrafficExpireAt, expireAt)
	}

	origUpdatedAt := got.UpdatedAt

	// 测试累加流量
	if err := repo.AddTrafficUsed("out-traffic-1", 4096); err != nil {
		t.Fatalf("累加流量失败: %v", err)
	}
	got2, _ := repo.GetByID("out-traffic-1")
	if got2.TrafficUsedBytes != out.TrafficUsedBytes+4096 {
		t.Fatalf("累加后流量不符: got=%d", got2.TrafficUsedBytes)
	}
	if !got2.UpdatedAt.Equal(origUpdatedAt) {
		t.Fatalf("AddTrafficUsed 不应修改 updated_at, got=%v, orig=%v", got2.UpdatedAt, origUpdatedAt)
	}

	// 测试重置流量
	if err := repo.ResetTraffic("out-traffic-1"); err != nil {
		t.Fatalf("重置流量失败: %v", err)
	}
	got3, _ := repo.GetByID("out-traffic-1")
	if got3.TrafficUsedBytes != 0 {
		t.Fatalf("重置后 TrafficUsedBytes 应为 0, got %d", got3.TrafficUsedBytes)
	}
	if got3.TrafficLastResetAt == nil {
		t.Fatalf("重置后 TrafficLastResetAt 不应为 nil")
	}

	// 测试 CheckAndAutoReset
	got3.TrafficUsedBytes = 5000
	// 上次重置时间设为上个月
	lastMonth := time.Now().UTC().AddDate(0, -1, -5)
	got3.TrafficLastResetAt = &lastMonth
	reset, err := repo.CheckAndAutoReset(got3)
	if err != nil || !reset {
		t.Fatalf("上月重置的在当前周期应触发重置: reset=%v, err=%v", reset, err)
	}
	if got3.TrafficUsedBytes != 0 {
		t.Fatalf("自动重置后 TrafficUsedBytes 应为 0, got %d", got3.TrafficUsedBytes)
	}
}
