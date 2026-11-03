package store

import (
	"testing"

	"qy-dash/internal/model"
)

func TestMultipleProtocolNodesAndPrimaryCompatibility(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()
	repo := NewNodeRepository(db)
	serverID := "multi-protocol-server"
	if err := NewServerRepository(db).Create(newTestServer(serverID, "multi")); err != nil {
		t.Fatal(err)
	}
	nodes := []*model.XrayNode{
		{ServerID: serverID, Protocol: model.ProtocolHysteria2, Core: model.ProxyCoreSingBox, Transport: "udp-quic", ListenPort: 34443, ShareLink: "hysteria2://example"},
		{ServerID: serverID, Protocol: model.ProtocolVLESSReality, Core: model.ProxyCoreSingBox, Transport: "tcp", ListenPort: 24443, ShareLink: "vless://example"},
	}
	if err := repo.ReplaceServerNodes(serverID, nodes); err != nil {
		t.Fatal(err)
	}
	all, err := repo.ListByServerID(serverID)
	if err != nil || len(all) != 2 {
		t.Fatalf("期望两个协议节点，实际 %d, err=%v", len(all), err)
	}
	primary, err := repo.GetByServerID(serverID)
	if err != nil {
		t.Fatal(err)
	}
	if primary == nil || primary.Protocol != model.ProtocolVLESSReality {
		t.Fatalf("兼容主节点应优先选择 Reality，实际 %#v", primary)
	}
	lists, err := repo.NodeListsByServerID()
	if err != nil || len(lists[serverID]) != 2 {
		t.Fatalf("批量协议节点结果错误: %#v, err=%v", lists, err)
	}
}

func TestReplaceServerNodesRollsBackAtomically(t *testing.T) {
	db, _ := newSubTestDB(t)
	defer db.Close()
	repo := NewNodeRepository(db)
	serverID := "rollback-server"
	if err := NewServerRepository(db).Create(newTestServer(serverID, "rollback")); err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceServerNodes(serverID, []*model.XrayNode{{ServerID: serverID, Protocol: model.ProtocolVLESSReality, ListenPort: 443}}); err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceServerNodes(serverID, []*model.XrayNode{{ServerID: "wrong-server", Protocol: model.ProtocolHysteria2, ListenPort: 8443}}); err == nil {
		t.Fatal("期望错误 server_id 触发事务回滚")
	}
	remaining, err := repo.ListByServerID(serverID)
	if err != nil || len(remaining) != 1 || remaining[0].Protocol != model.ProtocolVLESSReality {
		t.Fatalf("事务失败后旧节点应完整保留: %#v, err=%v", remaining, err)
	}
}
