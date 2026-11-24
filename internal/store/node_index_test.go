package store

import (
	"fmt"
	"testing"

	"qy-dash/internal/model"
)

// newTestServer / modelNodeFor 是测试数据构造助手。
func newTestServer(id, name string) *model.Server {
	return &model.Server{
		ID: id, Name: name, Host: "10.0.0.1", SSHPort: 22,
		SSHUser: "root", AuthType: model.AuthTypeAgent,
		NetworkType: model.NetworkTypeDualStack, Status: model.ServerStatusOnline,
	}
}

func modelNodeFor(serverID string, port int) *model.XrayNode {
	return &model.XrayNode{
		ServerID: serverID, Protocol: model.ProtocolVLESSReality,
		ListenPort: port, UUID: "uuid-" + serverID,
		ServerName: "sni.example.com", PublicKey: "pk",
		PrivateKeyEncrypted: []byte("enc"), ShortID: "ab12",
	}
}

// ============================================================
// XrayNode 索引与 N+1 批量查询单元测试
// ============================================================

// TestServerIDIndexExists 确保 xray_nodes.server_id 索引存在。
//
// 该列是外键列，SQLite 不会自动为外键建索引；而它在热点路径上——
// 探针每节点每 3 秒调一次 GetByServerID，无索引即全表扫。
func TestServerIDIndexExists(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()

	var name string
	err := db.QueryRow(
		`SELECT name FROM sqlite_master WHERE type='index' AND tbl_name='xray_nodes' AND name=?`,
		"idx_xray_nodes_server_id").Scan(&name)
	if err != nil {
		t.Fatalf("缺少 xray_nodes(server_id) 索引，GetByServerID 仍是全表扫: %v", err)
	}
}

// TestServerIDIndexIsUsedByQueryPlan 用查询计划确认索引真的被用上，
// 而不是「建了但优化器不用」。
func TestServerIDIndexIsUsedByQueryPlan(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()

	// 先建父记录：xray_nodes.server_id 有外键，若这里报 FK 错误反而说明
	// foreign_keys=ON 确实在生效（正是 DSN pragma 要保证的事）。
	srvRepo := NewServerRepository(db)
	for i := 0; i < 200; i++ {
		if err := srvRepo.Create(newTestServer(fmt.Sprintf("srv-%03d", i), "节点")); err != nil {
			t.Fatal(err)
		}
	}
	// 造足量数据，避免优化器因规模过小而选择全表扫
	for i := 0; i < 200; i++ {
		if _, err := db.Exec(
			`INSERT INTO xray_nodes (id,server_id,protocol,listen_port,uuid,server_name,public_key,private_key_encrypted,short_id)
			 VALUES (?,?, 'vless_reality', 443, 'uuid', 'sni', 'pk', 'enc', 'ab12')`,
			fmt.Sprintf("node-%03d", i), fmt.Sprintf("srv-%03d", i)); err != nil {
			t.Fatal(err)
		}
	}

	rows, err := db.Query(`EXPLAIN QUERY PLAN SELECT id FROM xray_nodes WHERE server_id = ?`, "srv-100")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var plan string
	found := false
	for rows.Next() {
		var a, b, c int
		var detail string
		if err := rows.Scan(&a, &b, &c, &detail); err != nil {
			t.Fatal(err)
		}
		plan = detail
		if containsStr(detail, "idx_xray_nodes_server_id") {
			found = true
		}
	}
	if !found {
		t.Fatalf("查询计划未使用索引，实际计划: %s", plan)
	}
	t.Logf("查询计划: %s", plan)
}

// TestNodesByServerIDMatchesIndividual 验证批量查询与逐个查询结果一致。
func TestNodesByServerIDMatchesIndividual(t *testing.T) {
	db, crypto := newSubTestDB(t)
	defer db.Close()
	_ = crypto

	nodeRepo := NewNodeRepository(db)
	srvRepo := NewServerRepository(db)

	// 造 5 个 server，其中 3 个有节点
	withNode := []string{"srv-1", "srv-2", "srv-3"}
	for i, sid := range withNode {
		if err := srvRepo.Create(newTestServer(sid, fmt.Sprintf("节点%d", i))); err != nil {
			t.Fatal(err)
		}
		if err := nodeRepo.Create(modelNodeFor(sid, 443+i)); err != nil {
			t.Fatal(err)
		}
	}
	for _, sid := range []string{"srv-4", "srv-5"} {
		if err := srvRepo.Create(newTestServer(sid, "无节点")); err != nil {
			t.Fatal(err)
		}
	}

	batch, err := nodeRepo.NodesByServerID()
	if err != nil {
		t.Fatalf("批量查询失败: %v", err)
	}
	if len(batch) != 3 {
		t.Fatalf("批量结果应有 3 条, got %d", len(batch))
	}

	// 逐个查询的结果必须与批量一致
	for _, sid := range withNode {
		one, err := nodeRepo.GetByServerID(sid)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := batch[sid]
		if !ok {
			t.Fatalf("批量结果缺少 %s", sid)
		}
		if one == nil || got == nil {
			t.Fatalf("%s 查询结果不一致: one=%v batch=%v", sid, one, got)
		}
		if one.ID != got.ID || one.ListenPort != got.ListenPort || one.UUID != got.UUID {
			t.Fatalf("%s 字段不一致: one=%+v batch=%+v", sid, one, got)
		}
	}
	// 无节点的 server 不应出现在结果里
	for _, sid := range []string{"srv-4", "srv-5"} {
		if _, ok := batch[sid]; ok {
			t.Fatalf("%s 无节点却出现在批量结果中", sid)
		}
	}
}

// TestNodesByServerIDEmptyTable 确认空表返回空 map 而非 nil。
func TestNodesByServerIDEmptyTable(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()

	nodeRepo := NewNodeRepository(db)
	batch, err := nodeRepo.NodesByServerID()
	if err != nil {
		t.Fatalf("空表查询不应报错: %v", err)
	}
	if batch == nil {
		t.Fatal("空表应返回空 map 而非 nil（调用方会直接索引它）")
	}
	if len(batch) != 0 {
		t.Fatalf("空表应返回 0 条, got %d", len(batch))
	}
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
