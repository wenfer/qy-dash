package store

import (
	"testing"
	"time"

	"qy-dash/internal/model"
)

// ============================================================
// 整形方案仓储与迁移测试
//
// 重点守两件事：
//  1. 删除方案时必须摘除输出对它的引用——否则输出指着一个不存在的方案，
//     渲染端只能静默退回默认方案，用户以为自己的分组还在生效。
//  2. 迁移清缓存必须**有条件**。无条件清等于每次重启都让所有输出回源重拉
//     全部上游，既慢又容易触发机场风控（缓存落库本就是为了避免这件事）。
// ============================================================

func seedProfile(t *testing.T, repo *SubProfileRepo, name string) *model.SubProfile {
	t.Helper()
	p := &model.SubProfile{
		Name: name,
		Groups: []model.ProxyGroupDef{
			{Name: "香港节点", Type: model.GroupTypeURLTest, Filter: "香港|HK", Interval: 300},
			{Name: "主出口", Type: model.GroupTypeSelect, Includes: []string{"香港节点", "DIRECT"}},
		},
		Rules: []string{"GEOIP,CN,DIRECT", "MATCH,主出口"},
	}
	if err := repo.Create(p); err != nil {
		t.Fatalf("创建整形方案失败: %v", err)
	}
	return p
}

func TestSubProfileCRUD(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()
	repo := NewSubProfileRepo(db)

	p := seedProfile(t, repo, "我的方案")
	if p.ID == "" {
		t.Fatal("Create 应生成 ID")
	}
	if p.CreatedAt.IsZero() || p.UpdatedAt.IsZero() {
		t.Error("Create 应回写时间戳")
	}

	got, err := repo.GetByID(p.ID)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if got == nil {
		t.Fatal("应能查到刚创建的方案")
	}
	// 嵌套结构必须完整往返，这是 JSON 列最容易悄悄丢字段的地方
	if len(got.Groups) != 2 {
		t.Fatalf("策略组数不符: got %d want 2", len(got.Groups))
	}
	if got.Groups[0].Filter != "香港|HK" || got.Groups[0].Type != model.GroupTypeURLTest {
		t.Errorf("策略组字段往返不一致: %+v", got.Groups[0])
	}
	if got.Groups[0].Interval != 300 {
		t.Errorf("测速间隔丢失: %+v", got.Groups[0])
	}
	if len(got.Groups[1].Includes) != 2 || got.Groups[1].Includes[0] != "香港节点" {
		t.Errorf("Includes 往返不一致: %+v", got.Groups[1])
	}
	if len(got.Rules) != 2 || got.Rules[1] != "MATCH,主出口" {
		t.Errorf("分流规则往返不一致: %v", got.Rules)
	}

	got.Name = "改名后"
	got.Rules = append(got.Rules, "DOMAIN-SUFFIX,example.com,DIRECT")
	if err := repo.Update(got); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	again, _ := repo.GetByID(p.ID)
	if again.Name != "改名后" || len(again.Rules) != 3 {
		t.Errorf("更新未生效: %+v", again)
	}

	list, err := repo.List()
	if err != nil {
		t.Fatalf("列表失败: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("列表数量不符: %d", len(list))
	}

	if err := repo.Delete(p.ID); err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	gone, err := repo.GetByID(p.ID)
	if err != nil {
		t.Fatalf("删除后查询出错: %v", err)
	}
	if gone != nil {
		t.Errorf("删除后仍能查到: %+v", gone)
	}
}

// TestSubProfileListEmptyIsNotNil 空列表必须是 []，不能是 null。
// 前端拿到 null 后遍历即崩，而「还没配置任何方案」是新用户的常态。
func TestSubProfileListEmptyIsNotNil(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()

	list, err := NewSubProfileRepo(db).List()
	if err != nil {
		t.Fatalf("列表失败: %v", err)
	}
	if list == nil {
		t.Error("空列表应为空切片而非 nil")
	}
}

// TestSubProfileDeleteClearsOutputReference 删除方案必须摘除输出的引用。
//
// 留着悬空引用的后果是静默的：渲染端查不到方案就退回默认方案，
// 用户看到的是「我配的分组突然没了」，而界面上那个输出仍显示绑定着方案。
func TestSubProfileDeleteClearsOutputReference(t *testing.T) {
	db, crypto := newSubTestDB(t)
	defer db.Close()

	profileRepo := NewSubProfileRepo(db)
	outputRepo := NewSubscriptionOutputRepo(db)
	sourceRepo := NewSubscriptionSourceRepo(db, crypto)

	src := &model.SubscriptionSource{
		Name: "源", SourceType: model.SubSourceRemote,
		URLPlain: "https://a.example.com/s", Format: model.SubFormatAuto,
		Enabled: true, TimeoutSec: 15,
	}
	if err := sourceRepo.Create(src); err != nil {
		t.Fatalf("创建源失败: %v", err)
	}

	p := seedProfile(t, profileRepo, "待删方案")
	out := &model.SubscriptionOutput{
		Name: "订阅", Token: "tok_profile_ref", Format: model.OutputFormatClashMeta,
		SourceIDs: []string{src.ID}, ProfileID: p.ID,
		CacheTTLSec: 300, Enabled: true,
	}
	if err := outputRepo.Create(out); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}

	// 前置确认：profile_id 确实落库并能读回
	reread, _ := outputRepo.GetByID(out.ID)
	if reread.ProfileID != p.ID {
		t.Fatalf("前置条件不成立：profile_id 未落库，实际 %q", reread.ProfileID)
	}

	if err := profileRepo.Delete(p.ID); err != nil {
		t.Fatalf("删除方案失败: %v", err)
	}

	after, err := outputRepo.GetByID(out.ID)
	if err != nil {
		t.Fatalf("查询输出失败: %v", err)
	}
	if after.ProfileID != "" {
		t.Errorf("删除方案后输出应不再引用它，实际 %q", after.ProfileID)
	}
	// 输出本体与其它绑定不能被连带破坏
	if len(after.SourceIDs) != 1 || after.SourceIDs[0] != src.ID {
		t.Errorf("清理引用不应影响源绑定，实际 %v", after.SourceIDs)
	}
}

// TestSubProfileDirtyJSONDoesNotBreakList 脏 JSON 不得让列表接口整体失败。
//
// 与 source_ids / rule_ids 的处理对齐：宁可这一行降级为空分组，
// 也不能让一条坏数据把整个列表接口打成 500。
func TestSubProfileDirtyJSONDoesNotBreakList(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()
	repo := NewSubProfileRepo(db)

	seedProfile(t, repo, "正常方案")
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := db.Exec(`INSERT INTO sub_profiles (id,name,description,groups,rules,created_at,updated_at)
	                      VALUES ('dirty','脏方案',NULL,'{not-json','also-bad',?,?)`, now, now); err != nil {
		t.Fatalf("写入脏数据失败: %v", err)
	}

	list, err := repo.List()
	if err != nil {
		t.Fatalf("脏数据导致列表失败: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("两行都应返回: %d", len(list))
	}
	for _, p := range list {
		// 脏行降级为空切片而非 nil——nil 会被序列化成 null
		if p.Groups == nil {
			t.Errorf("%s: Groups 不应为 nil", p.Name)
		}
		if p.Rules == nil {
			t.Errorf("%s: Rules 不应为 nil", p.Name)
		}
	}
}

// TestSubProfileRuleProvidersRoundTrip 规则集字段必须完整往返。
//
// Lazy 是指针类型（要区分「显式 false」与「没填」），JSON 往返最容易在
// 这种字段上丢语义——丢了的后果是客户端启动时同步拉取规则集，URL 不可达
// 就整个起不来。
func TestSubProfileRuleProvidersRoundTrip(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()
	repo := NewSubProfileRepo(db)

	off := false
	p := &model.SubProfile{
		Name: "带规则集",
		RuleProviders: []model.RuleProviderDef{
			{Name: "geosite-cn", Type: "http", Behavior: "domain", Format: "yaml",
				URL: "https://example.com/cn.yaml", Interval: 3600},
			{Name: "显式非lazy", Type: "http", Behavior: "ipcidr",
				URL: "https://example.com/ip.yaml", Lazy: &off},
		},
	}
	if err := repo.Create(p); err != nil {
		t.Fatalf("创建失败: %v", err)
	}

	got, err := repo.GetByID(p.ID)
	if err != nil || got == nil {
		t.Fatalf("查询失败: err=%v", err)
	}
	if len(got.RuleProviders) != 2 {
		t.Fatalf("规则集数不符: %d", len(got.RuleProviders))
	}
	first := got.RuleProviders[0]
	if first.Name != "geosite-cn" || first.Behavior != "domain" ||
		first.URL != "https://example.com/cn.yaml" || first.Interval != 3600 {
		t.Errorf("字段往返不一致: %+v", first)
	}
	// 没填 Lazy 的必须仍是 nil，不能被序列化成 false
	if first.Lazy != nil {
		t.Errorf("未设置的 Lazy 应保持 nil（由渲染层补默认 true），实际 %v", *first.Lazy)
	}
	// 显式 false 必须被保住
	second := got.RuleProviders[1]
	if second.Lazy == nil || *second.Lazy {
		t.Errorf("显式设为 false 的 Lazy 丢失了: %+v", second)
	}
}

// TestSubProfileRuleProvidersMigration 验证 rule_providers 列的补列迁移。
//
// 构造一个「只有 P2 那几列」的旧 sub_profiles 表，跑迁移后既有行必须读得出来，
// 且规则集为空切片而非 nil（nil 会被序列化成 null，前端遍历即崩）。
func TestSubProfileRuleProvidersMigration(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()

	// 重建成不含 rule_providers 的旧结构
	if _, err := db.Exec(`DROP TABLE sub_profiles`); err != nil {
		t.Fatalf("删表失败: %v", err)
	}
	if _, err := db.Exec(`
		CREATE TABLE sub_profiles (
			id          TEXT PRIMARY KEY,
			name        TEXT NOT NULL,
			description TEXT,
			groups      TEXT NOT NULL DEFAULT '[]',
			rules       TEXT NOT NULL DEFAULT '[]',
			created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
		t.Fatalf("建旧表失败: %v", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := db.Exec(`INSERT INTO sub_profiles (id,name,groups,rules,created_at,updated_at)
	                      VALUES ('old','旧方案','[{"name":"主组","type":"select"}]','["MATCH,主组"]',?,?)`,
		now, now); err != nil {
		t.Fatalf("写入旧数据失败: %v", err)
	}

	// 连跑三次，补列必须幂等
	for i := 0; i < 3; i++ {
		if err := migrateSubSchemaTx(db); err != nil {
			t.Fatalf("第 %d 次迁移失败: %v", i+1, err)
		}
	}

	got, err := NewSubProfileRepo(db).GetByID("old")
	if err != nil {
		t.Fatalf("迁移后查询失败: %v", err)
	}
	if got == nil {
		t.Fatal("迁移后旧行丢失")
	}
	// 数据保全
	if got.Name != "旧方案" || len(got.Groups) != 1 || got.Groups[0].Name != "主组" {
		t.Errorf("迁移改动了既有数据: %+v", got)
	}
	if len(got.Rules) != 1 || got.Rules[0] != "MATCH,主组" {
		t.Errorf("规则被改动: %v", got.Rules)
	}
	// 新列必须是空切片而非 nil
	if got.RuleProviders == nil {
		t.Error("RuleProviders 不应为 nil —— 会被序列化成 null，前端遍历即崩")
	}
	if len(got.RuleProviders) != 0 {
		t.Errorf("旧行不该凭空多出规则集: %+v", got.RuleProviders)
	}
}

// TestMigrationPurgesCacheOnlyWhenDataChanged 迁移清缓存必须有条件。
//
// 已迁移过的库上，那些步骤全是空操作。若无条件 DELETE FROM sub_cache，
// 每次重启都会让所有输出回源重拉全部上游——既慢又容易触发机场风控。
func TestMigrationPurgesCacheOnlyWhenDataChanged(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()

	cacheRepo := NewSubCacheRepo(db)
	entry := &model.SubCache{
		CacheKey: "key-should-survive", Payload: []byte("cached-body"),
		ContentType: "application/yaml", ETag: `"etag"`,
		NodeCount: 3, ExpiresAt: time.Now().UTC().Add(time.Hour),
	}
	if err := cacheRepo.Put(entry); err != nil {
		t.Fatalf("写入缓存失败: %v", err)
	}

	// 库已是最新结构，再跑一遍迁移应当什么都不改，因此缓存必须存活
	if err := migrateSubSchemaTx(db); err != nil {
		t.Fatalf("重跑迁移失败: %v", err)
	}

	got, err := cacheRepo.Get("key-should-survive")
	if err != nil {
		t.Fatalf("查询缓存失败: %v", err)
	}
	if got == nil {
		t.Fatal("无数据变更的迁移不应清缓存——否则每次重启都会回源重拉全部上游")
	}
	if string(got.Payload) != "cached-body" {
		t.Errorf("缓存内容被改动: %q", got.Payload)
	}
}

// TestSubProfileMigrationIdempotent 迁移每次启动都跑，必须可重复执行。
func TestSubProfileMigrationIdempotent(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()
	repo := NewSubProfileRepo(db)

	p := seedProfile(t, repo, "迁移前就存在")

	for i := 0; i < 3; i++ {
		if err := migrateSubSchemaTx(db); err != nil {
			t.Fatalf("第 %d 次迁移失败: %v", i+1, err)
		}
	}

	// 数据保全：方案本体与嵌套结构都不能被迁移改动
	got, err := repo.GetByID(p.ID)
	if err != nil || got == nil {
		t.Fatalf("迁移后方案丢失: err=%v", err)
	}
	if got.Name != "迁移前就存在" || len(got.Groups) != 2 || len(got.Rules) != 2 {
		t.Errorf("迁移改动了方案内容: %+v", got)
	}
}

// TestSubProfileMigrationWhenTableNotExists 当 sub_profiles 表尚未创建时迁移不得抛错。
func TestSubProfileMigrationWhenTableNotExists(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()

	if _, err := db.Exec(`DROP TABLE sub_profiles`); err != nil {
		t.Fatalf("删表失败: %v", err)
	}

	if err := migrateSubSchemaTx(db); err != nil {
		t.Fatalf("sub_profiles 表不存在时执行迁移失败: %v", err)
	}
}

func TestSubProfileNodePipelineRoundTrip(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()
	repo := NewSubProfileRepo(db)

	p := &model.SubProfile{
		Name: "统一声明方案",
		NodePipeline: &model.NodePipelineConfig{
			IncludeKeywords:  "HK,JP",
			ExcludeKeywords:  "到期,官网",
			Protocols:        "vless,trojan",
			FilterExpired:    true,
			FilterInvalid:    true,
			FilterEmoji:      true,
			DedupBy:          model.DedupByFullLink,
			RenameTemplate:   "[{protocol}] {name}",
			KeepOriginalName: false,
			SortBy:           model.SortByRegion,
			MaxNodes:         30,
			EmbedLocalNodes:  true,
			DialerProxy:      "前置中转",
		},
		Groups: []model.ProxyGroupDef{
			{Name: "主出口", Type: model.GroupTypeSelect, Includes: []string{"DIRECT"}},
		},
		Rules: []string{"MATCH,主出口"},
	}
	if err := repo.Create(p); err != nil {
		t.Fatalf("创建带 NodePipeline 方案失败: %v", err)
	}

	got, err := repo.GetByID(p.ID)
	if err != nil || got == nil || got.NodePipeline == nil {
		t.Fatalf("读取 NodePipeline 失败: err=%v got=%+v", err, got)
	}
	np := got.NodePipeline
	if np.IncludeKeywords != "HK,JP" || np.ExcludeKeywords != "到期,官网" || np.Protocols != "vless,trojan" ||
		!np.FilterExpired || !np.FilterInvalid || !np.FilterEmoji || !np.EmbedLocalNodes ||
		np.DedupBy != model.DedupByFullLink || np.SortBy != model.SortByRegion ||
		np.MaxNodes != 30 || np.RenameTemplate != "[{protocol}] {name}" || np.DialerProxy != "前置中转" {
		t.Fatalf("NodePipeline 字段往返不一致: %+v", np)
	}
}

func TestMigrateConversionRulesToProfilesBackfill(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()

	// 1. 构造一个旧库：含 conversion_rules、不带 node_pipeline 的 sub_profiles，以及绑定输出
	if _, err := db.Exec(`DROP TABLE sub_profiles`); err != nil {
		t.Fatalf("删表失败: %v", err)
	}
	if _, err := db.Exec(`
		CREATE TABLE sub_profiles (
			id             TEXT PRIMARY KEY,
			name           TEXT NOT NULL,
			description    TEXT,
			groups         TEXT NOT NULL DEFAULT '[]',
			rules          TEXT NOT NULL DEFAULT '[]',
			rule_providers TEXT NOT NULL DEFAULT '[]',
			created_at     DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at     DATETIME DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
		t.Fatalf("建旧 sub_profiles 表失败: %v", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := db.Exec(`INSERT INTO conversion_rules (id, name, include_keywords, exclude_keywords, protocols, filter_expired, filter_invalid, filter_emoji, dedup_by, sort_by, max_nodes, embed_local_nodes, sort_order, created_at, updated_at)
	                      VALUES ('r1', 'Bound Rule', 'HK', 'AD', 'vless', 1, 1, 1, 'full_link', 'region', 20, 1, 0, ?, ?)`, now, now); err != nil {
		t.Fatalf("插入 conversion_rules 失败: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO sub_profiles (id, name, groups, rules, created_at, updated_at)
	                      VALUES ('p1', '全局分流规则', '[{"name":"主组","type":"select"}]', '["MATCH,主组"]', ?, ?)`, now, now); err != nil {
		t.Fatalf("插入 sub_profiles 失败: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO sub_outputs (id, name, token, format, source_ids, rule_ids, profile_id, created_at, updated_at)
	                      VALUES ('o1', 'Out', 'tok_backfill', 'clash_meta', '[]', '["r1"]', 'p1', ?, ?)`, now, now); err != nil {
		t.Fatalf("插入 sub_outputs 失败: %v", err)
	}

	if err := migrateSubSchema(db); err != nil {
		t.Fatalf("首次迁移回填失败: %v", err)
	}

	got, err := NewSubProfileRepo(db).GetByID("p1")
	if err != nil || got == nil || got.NodePipeline == nil {
		t.Fatalf("回填后读取 p1.NodePipeline 失败: err=%v got=%+v", err, got)
	}
	if got.NodePipeline.IncludeKeywords != "HK" || got.NodePipeline.ExcludeKeywords != "AD" ||
		got.NodePipeline.Protocols != "vless" || !got.NodePipeline.EmbedLocalNodes || got.NodePipeline.MaxNodes != 20 {
		t.Fatalf("回填字段不符: %+v", got.NodePipeline)
	}

	// 二次运行应幂等，且不会清空新写入的缓存
	cacheRepo := NewSubCacheRepo(db)
	if err := cacheRepo.Put(&model.SubCache{
		CacheKey: "survive-after-backfill", Payload: []byte("ok"), ContentType: "text/plain",
		ETag: `"e"`, NodeCount: 1, ExpiresAt: time.Now().UTC().Add(time.Hour),
	}); err != nil {
		t.Fatalf("写缓存失败: %v", err)
	}
	if err := migrateSubSchema(db); err != nil {
		t.Fatalf("二次迁移失败: %v", err)
	}
	if c, _ := cacheRepo.Get("survive-after-backfill"); c == nil {
		t.Fatalf("幂等重跑迁移不应清空缓存")
	}
}
