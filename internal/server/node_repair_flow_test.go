package server

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/probe"
	"qy-dash/internal/singbox"
	"qy-dash/internal/store"
	"qy-dash/internal/subscriber"
	"qy-dash/internal/xray"
)

func testBoolPtr(v bool) *bool { return &v }

func findRepairNode(t *testing.T, s *Server, want *model.XrayNode) *model.XrayNode {
	t.Helper()
	nodes, err := s.nodeRepo.ListByServerID(want.ServerID)
	if err != nil {
		t.Fatalf("ListByServerID: %v", err)
	}
	for _, n := range nodes {
		if n.ID == want.ID {
			return n
		}
	}
	t.Fatalf("找不到节点 %s", want.ID)
	return nil
}

// TestRepairServerApplyBeforePersist 验证修复的核心安全约束：
// 配置下发失败时数据库与订阅保持原样；下发成功后数据库才写入新凭据。
func TestRepairServerApplyBeforePersist(t *testing.T) {
	newFixture := func(t *testing.T, failApply bool) (*Server, *model.XrayNode, *[]string) {
		t.Helper()
		tmpDir := t.TempDir()
		db, err := store.InitDB(filepath.Join(tmpDir, "test.db"))
		if err != nil {
			t.Fatalf("InitDB: %v", err)
		}
		t.Cleanup(func() { _ = db.Close() })

		crypto, err := config.NewCryptoService("test-secret-32-chars-long-123456", tmpDir)
		if err != nil {
			t.Fatalf("NewCryptoService: %v", err)
		}
		serverRepo := store.NewServerRepository(db)
		nodeRepo := store.NewNodeRepository(db)
		settingsRepo := store.NewSettingsRepository(db)
		probeManager := probe.NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)
		srv := NewServer(Config{Secret: "test-secret"}, db, serverRepo, nodeRepo, settingsRepo, crypto, probeManager)

		host := &model.Server{ID: "srv-repair-test", Name: "US-01", Host: "us01-nosla.yijie.de"}
		if err := serverRepo.Create(host); err != nil {
			t.Fatalf("serverRepo.Create: %v", err)
		}

		n := realityTestNode(t, &Server{crypto: crypto}, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
		n.ServerID = host.ID
		if err := nodeRepo.Create(n); err != nil {
			t.Fatalf("nodeRepo.Create: %v", err)
		}

		scripts := &[]string{}
		srv.runnerProvider = func(ctx context.Context, s *model.Server) (func(string) (string, error), string, error) {
			return func(script string) (string, error) {
				*scripts = append(*scripts, script)
				if failApply && strings.Contains(script, "sing-box") {
					return "QY_CHECK_FAILED: simulated failure", errors.New("simulated apply failure")
				}
				return "QY_OK", nil
			}, "", nil
		}
		return srv, n, scripts
	}

	// --- 下发失败：数据库不得被改动 ---
	failSrv, failNode, failScripts := newFixture(t, true)
	failReport, err := failSrv.RepairServer(context.Background(), failNode.ServerID, RepairOptions{RotateCredentials: testBoolPtr(true)})
	if err != nil {
		t.Fatalf("RepairServer 失败: %v", err)
	}
	if failReport.Success || failReport.SyncError == "" {
		t.Fatalf("下发失败应返回同步错误，实际 report=%+v", failReport)
	}
	stored := findRepairNode(t, failSrv, failNode)
	if stored.ShareLink != failNode.ShareLink {
		t.Error("下发失败时数据库分享链接不应被改动")
	}
	if len(*failScripts) == 0 {
		t.Error("下发失败路径未执行任何脚本")
	}

	// --- 下发成功：数据库写入新凭据，且配置脚本包含新私钥 ---
	okSrv, okNode, okScripts := newFixture(t, false)
	okReport, err := okSrv.RepairServer(context.Background(), okNode.ServerID, RepairOptions{
		RotateCredentials: testBoolPtr(true),
		RestartCore:       testBoolPtr(false),
	})
	if err != nil {
		t.Fatalf("RepairServer 失败: %v", err)
	}
	if !okReport.Success {
		t.Fatalf("修复应成功，实际 report=%+v", okReport)
	}
	updated := findRepairNode(t, okSrv, okNode)
	if updated.ShareLink == okNode.ShareLink {
		t.Error("修复成功后数据库分享链接应被更新")
	}
	newPriv, err := okSrv.crypto.DecryptString(updated.PrivateKeyEncrypted)
	if err != nil {
		t.Fatalf("解密新私钥失败: %v", err)
	}
	derived, err := xray.DerivePublicKeyFromPrivate(newPriv)
	if err != nil {
		t.Fatalf("推导新公钥失败: %v", err)
	}
	if derived != updated.PublicKey {
		t.Errorf("落库公钥=%s 与新私钥推导值=%s 不一致", updated.PublicKey, derived)
	}
	parsed, err := subscriber.ParseURI(updated.ShareLink)
	if err != nil {
		t.Fatalf("解析新分享链接失败: %v", err)
	}
	if parsed.Params["pbk"] != derived {
		t.Errorf("订阅 pbk=%s 与新公钥=%s 不一致", parsed.Params["pbk"], derived)
	}
	joinedScripts := strings.Join(*okScripts, "\n")
	if !strings.Contains(joinedScripts, newPriv) {
		t.Error("下发的配置脚本未包含新私钥，说明仍在使用旧凭据")
	}
}

// TestRepairServerWithDualProtocolRealityAndHysteria 复现线上故障：
// Hysteria2 节点 PrivateKeyEncrypted 为空时，落库不得因 SQLite NOT NULL 约束失败。
func TestRepairServerWithDualProtocolRealityAndHysteria(t *testing.T) {
	tmpDir := t.TempDir()
	db, err := store.InitDB(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	crypto, err := config.NewCryptoService("test-secret-32-chars-long-123456", tmpDir)
	if err != nil {
		t.Fatalf("NewCryptoService: %v", err)
	}
	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)
	probeManager := probe.NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)
	srv := NewServer(Config{Secret: "test-secret"}, db, serverRepo, nodeRepo, settingsRepo, crypto, probeManager)

	host := &model.Server{ID: "srv-dual-test", Name: "US-01-nosla", Host: "us01-nosla.yijie.de"}
	if err := serverRepo.Create(host); err != nil {
		t.Fatalf("serverRepo.Create: %v", err)
	}

	realityNode := realityTestNode(t, &Server{crypto: crypto}, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
	realityNode.ID = "node-reality-01"
	realityNode.ServerID = host.ID
	if err := nodeRepo.Create(realityNode); err != nil {
		t.Fatalf("nodeRepo.Create reality: %v", err)
	}

	hyOldPwd := "old-hysteria-password"
	hyEnc, _ := crypto.EncryptString(hyOldPwd)
	hyNode := &model.XrayNode{
		ID:                  "node-hy-01",
		ServerID:            host.ID,
		Protocol:            model.ProtocolHysteria2,
		Core:                model.ProxyCoreSingBox,
		Transport:           "udp-quic",
		ListenPort:          60142,
		ServerName:          "us01-nosla.yijie.de",
		PrivateKeyEncrypted: nil, // 模拟从数据库扫出的空私钥
		CredentialEncrypted: hyEnc,
		Domain:              "us01-nosla.yijie.de",
		ShareLink: singbox.BuildHysteria2ShareLink(singbox.Hysteria2LinkOptions{
			Password:   hyOldPwd,
			Host:       "us01-nosla.yijie.de",
			ServerName: "us01-nosla.yijie.de",
			NodeName:   "US-01-nosla [HYSTERIA2]",
			Port:       60142,
		}),
		TLSMode:   "self_signed",
		IsRunning: true,
	}
	if err := nodeRepo.Create(hyNode); err != nil {
		t.Fatalf("nodeRepo.Create hysteria: %v", err)
	}

	srv.runnerProvider = func(ctx context.Context, s *model.Server) (func(string) (string, error), string, error) {
		return func(script string) (string, error) {
			return "QY_OK", nil
		}, "", nil
	}

	report, err := srv.RepairServer(context.Background(), host.ID, RepairOptions{
		RotateCredentials: testBoolPtr(true),
		RestartCore:       testBoolPtr(false),
	})
	if err != nil {
		t.Fatalf("RepairServer 报错: %v", err)
	}
	if !report.Success {
		t.Fatalf("双协议修复应成功，实际失败: message=%q sync_error=%q", report.Message, report.SyncError)
	}

	// 验证两节点均成功落库
	nodes, err := nodeRepo.ListByServerID(host.ID)
	if err != nil {
		t.Fatalf("ListByServerID: %v", err)
	}
	if len(nodes) != 2 {
		t.Fatalf("期望 2 个节点，实际 %d", len(nodes))
	}
	for _, n := range nodes {
		if n.Protocol == model.ProtocolHysteria2 {
			if n.ShareLink == hyNode.ShareLink {
				t.Error("Hysteria2 节点的分享链接未落库更新")
			}
			decPwd, _ := crypto.DecryptString(n.CredentialEncrypted)
			if decPwd == hyOldPwd {
				t.Error("Hysteria2 节点数据库密码未轮换")
			}
		}
	}
}
