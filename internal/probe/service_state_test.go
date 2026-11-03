package probe

import (
	"path/filepath"
	"testing"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

func TestEveryProtocolUsesItsCoreState(t *testing.T) {
	db, err := store.InitDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	servers := store.NewServerRepository(db)
	nodes := store.NewNodeRepository(db)
	srv := &model.Server{Name: "dual", Host: "203.0.113.1", NetworkType: model.NetworkTypeDualStack, AuthType: model.AuthTypeAgent}
	if err := servers.Create(srv); err != nil {
		t.Fatal(err)
	}
	if err := nodes.ReplaceServerNodes(srv.ID, []*model.XrayNode{{Core: model.ProxyCoreSingBox, Protocol: model.ProtocolVLESSReality, ListenPort: 443, IsRunning: true}, {Core: model.ProxyCoreSingBox, Protocol: model.ProtocolHysteria2, ListenPort: 8443, IsRunning: true}}); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(servers, nodes, nil, time.Minute)
	stats := &model.ProbeStats{SSHReachable: true, XrayActive: false}
	// Old agent: absence of sing_box_active must not mark a working sing-box dead.
	_, all := manager.nodesWithServiceState(srv.ID, stats)
	if len(all) != 2 || !all[0].IsRunning || !all[1].IsRunning {
		t.Fatal("old agent overwrote sing-box state")
	}
	for _, active := range []bool{false, true} {
		stats.SingBoxActive = &active
		primary, all := manager.nodesWithServiceState(srv.ID, stats)
		if primary == nil || len(all) != 2 {
			t.Fatal("incomplete protocol list")
		}
		for _, node := range all {
			if node.IsRunning != active {
				t.Fatalf("protocol state diverged: %+v", node)
			}
		}
	}
}
