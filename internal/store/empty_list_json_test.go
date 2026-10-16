package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"qy-xray/internal/config"
	"qy-xray/internal/model"
)

// ============================================================
// 空列表必须序列化为 [] 而非 null
//
// 线上事故：全新部署（还没配置任何订阅源）点击「订阅转换」，
// 页面直接崩溃 —— TypeError: Cannot read properties of null (reading 'length')。
//
// 根因：Go 的 nil slice 被 encoding/json 序列化成 `null` 而非 `[]`。
// 前端 setSources(null) 之后渲染阶段遍历即崩，且崩在 React 渲染里，
// 连错误提示都来不及显示，整个弹窗白屏。
//
// 注意：空列表是**新用户的正常状态**，不是异常路径，
// 因此它必须是最稳健的那条路径。
//
// 判据选「序列化后的 JSON」而非 Go 结构体字段——
// 前端崩溃的直接原因是 JSON 里的 null，测结构体测不出来。
// ============================================================

// assertEmptyListIsJSONArray 断言列表的 JSON 是 [] 而不是 null。
func assertEmptyListIsJSONArray(t *testing.T, label string, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("%s 序列化失败: %v", label, err)
	}
	if strings.TrimSpace(string(raw)) != "[]" {
		t.Errorf("%s 空列表序列化为 %s，应为 []\n前端拿到 null 后遍历即崩", label, raw)
	}
}

// TestEmptySubscriptionListsSerializeAsArray 覆盖订阅模块的四个列表方法。
func TestEmptySubscriptionListsSerializeAsArray(t *testing.T) {
	dir := t.TempDir()
	db, err := InitDB(filepath.Join(dir, "empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cs, err := config.NewCryptoService("t", dir)
	if err != nil {
		t.Fatal(err)
	}

	srcRepo := NewSubscriptionSourceRepo(db, cs)
	ruleRepo := NewConversionRuleRepo(db)
	outRepo := NewSubscriptionOutputRepo(db)

	sources, err := srcRepo.List()
	if err != nil {
		t.Fatal(err)
	}
	assertEmptyListIsJSONArray(t, "SubscriptionSourceRepo.List", sources)

	enabled, err := srcRepo.ListEnabled()
	if err != nil {
		t.Fatal(err)
	}
	assertEmptyListIsJSONArray(t, "SubscriptionSourceRepo.ListEnabled", enabled)

	rules, err := ruleRepo.List()
	if err != nil {
		t.Fatal(err)
	}
	assertEmptyListIsJSONArray(t, "ConversionRuleRepo.List", rules)

	outputs, err := outRepo.List()
	if err != nil {
		t.Fatal(err)
	}
	assertEmptyListIsJSONArray(t, "SubscriptionOutputRepo.List", outputs)
}

// TestEmptyServerAndNodeListsSerializeAsArray 覆盖节点与服务器列表——
// 同样的 nil slice 问题，只是触发条件不同（节点被全部删除后）。
func TestEmptyServerAndNodeListsSerializeAsArray(t *testing.T) {
	dir := t.TempDir()
	db, err := InitDB(filepath.Join(dir, "empty2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	srvRepo := NewServerRepository(db)
	nodeRepo := NewNodeRepository(db)

	servers, err := srvRepo.List()
	if err != nil {
		t.Fatal(err)
	}
	assertEmptyListIsJSONArray(t, "ServerRepository.List", servers)

	nodes, err := nodeRepo.ListWithDomain()
	if err != nil {
		t.Fatal(err)
	}
	assertEmptyListIsJSONArray(t, "NodeRepository.ListWithDomain", nodes)

	links, err := nodeRepo.ListWithShareLink()
	if err != nil {
		t.Fatal(err)
	}
	assertEmptyListIsJSONArray(t, "NodeRepository.ListWithShareLink", links)

	// NodesByServerID 返回 map，空 map 序列化成 {}，本就不会是 null。
	// 仍断言一次，防止将来改成返回切片时引入回归。
	byServer, err := nodeRepo.NodesByServerID()
	if err != nil {
		t.Fatal(err)
	}
	rawMap, _ := json.Marshal(byServer)
	if string(rawMap) == "null" {
		t.Errorf("NodesByServerID 空结果为 null: %s", rawMap)
	}
}

// TestNonEmptyListStillWorks 确认修复没有破坏正常路径。
func TestNonEmptyListStillWorks(t *testing.T) {
	dir := t.TempDir()
	db, err := InitDB(filepath.Join(dir, "nonempty.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cs, _ := config.NewCryptoService("t", dir)
	srcRepo := NewSubscriptionSourceRepo(db, cs)

	for _, name := range []string{"机场A", "机场B"} {
		if err := srcRepo.Create(&model.SubscriptionSource{
			Name:       name,
			SourceType: model.SubSourceRemote,
			URLPlain:   "http://example.com/sub",
			Format:     model.SubFormatAuto,
			Enabled:    true,
		}); err != nil {
			t.Fatal(err)
		}
	}

	sources, err := srcRepo.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 2 {
		t.Fatalf("应有 2 个源, got %d", len(sources))
	}
	raw, _ := json.Marshal(sources)
	if strings.HasPrefix(string(raw), "null") {
		t.Fatalf("非空列表序列化异常: %s", raw[:min(40, len(raw))])
	}
}
