package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/subscriber"
	"qy-dash/internal/xray"
)

func seedLifecycleServer(t *testing.T, s *Server) *model.Server {
	t.Helper()
	srv := &model.Server{Name: "dual-protocol", Host: "203.0.113.10", NetworkType: model.NetworkTypeDualStack, AuthType: model.AuthTypeAgent, SSHPort: 22}
	if err := s.serverRepo.Create(srv); err != nil {
		t.Fatal(err)
	}
	return srv
}

func deployRequest(s *Server, id, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.handleDeploy(w, httptest.NewRequest(http.MethodPost, "/deploy", strings.NewReader(body)), id)
	return w
}

func TestCoreReinstallMatrixCleansBeforeEveryInstall(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)
	var scripts []string
	cleanSeen, installSeen := false, false
	s.runnerProvider = func(context.Context, *model.Server) (func(string) (string, error), error) {
		return func(script string) (string, error) {
			scripts = append(scripts, script)
			if strings.Contains(script, "QY_PROXY_CORE_CLEANUP") {
				cleanSeen = true
				if strings.Contains(script, "/tmp/qy-sing-box-install") || strings.Contains(script, "/tmp/xray_install") {
					t.Errorf("deploy replacement cleanup must preserve staging dirs, got: %s", script)
				}
			}
			// Binary installation into /usr/local/bin must happen only AFTER cleaning the old core,
			// whereas staging download (VERSION=) runs before cleanup to protect the active core on network failure.
			if strings.Contains(script, "cp -f xray /usr/local/bin/xray") || strings.Contains(script, `install -m 755 "$BIN" /usr/local/bin/sing-box`) {
				if !cleanSeen {
					t.Error("binary installation started before removing old cores")
				}
				for _, n := range func() []*model.XrayNode { r, _ := s.nodeRepo.ListByServerID(srv.ID); return r }() {
					if n.IsRunning {
						t.Error("old protocol records remained marked running after cleanup")
					}
				}
				installSeen = true
			}
			if strings.TrimSpace(script) == "uname -m" {
				return "x86_64", nil
			}
			return "active", nil
		}, nil
	}
	// Exercise fresh install, both cross-core directions and every sing-box protocol subset.
	for _, step := range []struct {
		body  string
		count int
		core  model.ProxyCore
	}{
		{`{"core":"xray","port":24443}`, 1, model.ProxyCoreXray},
		{`{"core":"sing-box","reality_port":25443,"hysteria2_port":35443}`, 2, model.ProxyCoreSingBox},
		{`{"core":"sing-box","reality_port":25444,"hysteria2_port":35444}`, 2, model.ProxyCoreSingBox},
		{`{"core":"sing-box","enable_reality":false,"hysteria2_port":36443}`, 1, model.ProxyCoreSingBox},
		{`{"core":"sing-box","enable_hysteria2":false,"reality_port":26443}`, 1, model.ProxyCoreSingBox},
		{`{"core":"sing-box","reality_port":27443,"hysteria2_port":37443}`, 2, model.ProxyCoreSingBox},
		{`{"core":"xray","port":28443}`, 1, model.ProxyCoreXray},
	} {
		cleanSeen, installSeen = false, false
		w := deployRequest(s, srv.ID, step.body)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d: %s", step.body, w.Code, w.Body.String())
		}
		nodes, err := s.nodeRepo.ListByServerID(srv.ID)
		if err != nil || len(nodes) != step.count || !cleanSeen || !installSeen {
			t.Fatalf("wrong replacement: %+v, %v, clean=%v install=%v", nodes, err, cleanSeen, installSeen)
		}
		builtin := subscriber.FetchBuiltinNodes(nodes)
		if len(builtin) != step.count {
			t.Fatalf("subscription lost a protocol: %+v", builtin)
		}
		for _, format := range []model.SubOutputFormat{model.OutputFormatClashMeta, model.OutputFormatSingbox, model.OutputFormatShoes} {
			output, err := subscriber.Render(builtin, format)
			want := step.count
			if format == model.OutputFormatShoes {
				for _, node := range builtin {
					if node.Protocol == "hysteria2" {
						want--
					}
				}
			}
			if err != nil || output.NodeCount != want {
				t.Fatalf("%s failed after core replacement: %+v %v", format, output, err)
			}
		}
		for _, node := range nodes {
			if node.Core != step.core || !node.IsRunning {
				t.Fatalf("wrong node: %+v", node)
			}
		}
	}
	if !strings.Contains(strings.Join(scripts, "\n"), "34443/udp") && !strings.Contains(strings.Join(scripts, "\n"), "35443/udp") {
		t.Fatal("old UDP firewall rules were not cleaned")
	}
}

func TestReinstallValidationDoesNotRemoveWorkingCore(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)
	old := &model.XrayNode{ServerID: srv.ID, Protocol: model.ProtocolHysteria2, Core: model.ProxyCoreSingBox, ListenPort: 8443, PrivateKeyEncrypted: []byte{}, IsRunning: true}
	if err := s.nodeRepo.Create(old); err != nil {
		t.Fatal(err)
	}
	called := false
	s.runnerProvider = func(context.Context, *model.Server) (func(string) (string, error), error) {
		return func(string) (string, error) { called = true; return "active", nil }, nil
	}
	for _, body := range []string{`{"core":"sing-box","reality_port":443,"hysteria2_port":443}`, `{"core":"sing-box","enable_reality":false,"enable_hysteria2":false}`, `{"core":"xray","port":65536}`, `{"core":"sing-box","reality_port":-1}`} {
		w := deployRequest(s, srv.ID, body)
		if w.Code == http.StatusOK {
			t.Errorf("accepted invalid deployment %s", body)
		}
	}
	if called {
		t.Fatal("invalid configuration reached the remote runner")
	}
	if node, _ := s.nodeRepo.GetByServerID(srv.ID); node == nil || !node.IsRunning {
		t.Fatal("validation removed working core")
	}
}

func TestReinstallCleanupFailureAbortsAndRetainsOldNodes(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)
	old := &model.XrayNode{ServerID: srv.ID, Protocol: model.ProtocolHysteria2, Core: model.ProxyCoreSingBox, ListenPort: 8443, PrivateKeyEncrypted: []byte{}}
	if err := s.nodeRepo.Create(old); err != nil {
		t.Fatal(err)
	}
	installed := false
	s.runnerProvider = func(context.Context, *model.Server) (func(string) (string, error), error) {
		return func(script string) (string, error) {
			if strings.Contains(script, "QY_PROXY_CORE_CLEANUP") {
				return "permission denied", errors.New("cleanup failed")
			}
			if strings.Contains(script, "/usr/local/bin/xray") {
				installed = true
			}
			return "x86_64", nil
		}, nil
	}
	w := deployRequest(s, srv.ID, `{"core":"xray","port":24443}`)
	if w.Code != http.StatusInternalServerError || installed {
		t.Fatalf("cleanup failure must abort: %d %s", w.Code, w.Body.String())
	}
	if nodes, _ := s.nodeRepo.ListByServerID(srv.ID); len(nodes) != 1 {
		t.Fatal("cleanup failure erased old records")
	}
}

func TestDownloadFailurePreservesOldCoreAndCredentials(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)
	encPass, _ := s.crypto.EncryptString("keep-me")
	old := &model.XrayNode{
		ServerID: srv.ID, Protocol: model.ProtocolHysteria2, Core: model.ProxyCoreSingBox,
		ListenPort: 8443, CredentialEncrypted: encPass, PrivateKeyEncrypted: []byte{},
		CFRecordIDV4: "cf-rec-1", IsRunning: true,
	}
	if err := s.nodeRepo.Create(old); err != nil {
		t.Fatal(err)
	}
	cleanCalls := 0
	s.runnerProvider = func(context.Context, *model.Server) (func(string) (string, error), error) {
		return func(script string) (string, error) {
			if strings.Contains(script, "QY_PROXY_CORE_CLEANUP") {
				cleanCalls++
			}
			if strings.Contains(script, "VERSION=") {
				return "download failure", errors.New("download failed")
			}
			return "x86_64", nil
		}, nil
	}
	w := deployRequest(s, srv.ID, `{"core":"sing-box","reality_port":24443,"hysteria2_port":34443}`)
	if w.Code != http.StatusInternalServerError || cleanCalls != 0 {
		t.Fatalf("download failure must not clean working core: status=%d cleanCalls=%d body=%s", w.Code, cleanCalls, w.Body.String())
	}
	nodes, _ := s.nodeRepo.ListByServerID(srv.ID)
	if len(nodes) != 1 || !nodes[0].IsRunning || nodes[0].CFRecordIDV4 != "cf-rec-1" {
		t.Fatalf("download failure altered existing node records: %+v", nodes)
	}
}

func TestFailedCleanInstallRemovesPartialCoreAndRecords(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)
	cleanCalls := 0
	s.runnerProvider = func(context.Context, *model.Server) (func(string) (string, error), error) {
		return func(script string) (string, error) {
			if strings.Contains(script, "QY_PROXY_CORE_CLEANUP") {
				cleanCalls++
				if cleanCalls == 2 && (!strings.Contains(script, "24443/tcp") || !strings.Contains(script, "34443/udp")) {
					t.Error("partial protocol firewall rules were not removed")
				}
			}
			if strings.Contains(script, `install -m 755 "$BIN" /usr/local/bin/sing-box`) {
				return "install failure", errors.New("install failed")
			}
			return "x86_64", nil
		}, nil
	}
	w := deployRequest(s, srv.ID, `{"core":"sing-box","reality_port":24443,"hysteria2_port":34443}`)
	if w.Code != http.StatusInternalServerError || cleanCalls != 2 {
		t.Fatalf("bad failure cleanup: %d, calls=%d, %s", w.Code, cleanCalls, w.Body.String())
	}
	if nodes, _ := s.nodeRepo.ListByServerID(srv.ID); len(nodes) != 0 {
		t.Fatal("failed fresh install left phantom nodes")
	}
}

func TestFailedReinstallRetainsExistingCredentialsInDB(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)
	encPass, _ := s.crypto.EncryptString("keep-hy-pass")
	old := &model.XrayNode{
		ServerID: srv.ID, Protocol: model.ProtocolHysteria2, Core: model.ProxyCoreSingBox,
		ListenPort: 8443, CredentialEncrypted: encPass, PrivateKeyEncrypted: []byte{},
		CFRecordIDV4: "cf-rec-keep", IsRunning: true,
	}
	if err := s.nodeRepo.Create(old); err != nil {
		t.Fatal(err)
	}
	cleanCalls := 0
	s.runnerProvider = func(context.Context, *model.Server) (func(string) (string, error), error) {
		return func(script string) (string, error) {
			if strings.Contains(script, "QY_PROXY_CORE_CLEANUP") {
				cleanCalls++
			}
			if strings.Contains(script, "QY_SYSTEMD") {
				return "systemd start failed", errors.New("start failed")
			}
			return "x86_64", nil
		}, nil
	}
	w := deployRequest(s, srv.ID, `{"core":"sing-box","enable_reality":false,"hysteria2_port":34443}`)
	if w.Code != http.StatusInternalServerError || cleanCalls != 2 {
		t.Fatalf("expected 500 and 2 cleanups, got status=%d cleanCalls=%d body=%s", w.Code, cleanCalls, w.Body.String())
	}
	nodes, _ := s.nodeRepo.ListByServerID(srv.ID)
	if len(nodes) != 1 || nodes[0].IsRunning || nodes[0].CFRecordIDV4 != "cf-rec-keep" {
		t.Fatalf("expected existing DB credentials retained with IsRunning=false, got %+v", nodes)
	}
}

func TestCanceledInstallStillCleansPartialCore(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)
	requestCtx, cancelRequest := context.WithCancel(context.Background())
	defer cancelRequest()
	cleanCalls, runnerCalls := 0, 0
	s.runnerProvider = func(ctx context.Context, _ *model.Server) (func(string) (string, error), error) {
		runnerCalls++
		if err := ctx.Err(); err != nil {
			t.Errorf("runner received canceled context: %v", err)
			return nil, err
		}
		return func(script string) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if strings.Contains(script, "QY_PROXY_CORE_CLEANUP") {
				cleanCalls++
			}
			if strings.Contains(script, `install -m 755 "$BIN" /usr/local/bin/sing-box`) {
				cancelRequest()
				return "browser disconnected", context.Canceled
			}
			return "x86_64", nil
		}, nil
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/deploy", strings.NewReader(`{"core":"sing-box","reality_port":24443,"hysteria2_port":34443}`)).WithContext(requestCtx)
	s.handleDeploy(w, r, srv.ID)
	if w.Code != http.StatusInternalServerError || cleanCalls != 2 || runnerCalls != 2 {
		t.Fatalf("canceled install skipped independent cleanup: status=%d clean=%d runners=%d body=%s", w.Code, cleanCalls, runnerCalls, w.Body.String())
	}
	if nodes, _ := s.nodeRepo.ListByServerID(srv.ID); len(nodes) != 0 {
		t.Fatal("canceled install left phantom nodes")
	}
}

func TestUninstallBothProtocolsOnlyAfterRemoteSuccess(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)
	nodes := []*model.XrayNode{{ServerID: srv.ID, Core: model.ProxyCoreSingBox, Protocol: model.ProtocolVLESSReality, ListenPort: 443}, {ServerID: srv.ID, Core: model.ProxyCoreSingBox, Protocol: model.ProtocolHysteria2, ListenPort: 8443}}
	if err := s.nodeRepo.ReplaceServerNodes(srv.ID, nodes); err != nil {
		t.Fatal(err)
	}
	fail := true
	s.runnerProvider = func(context.Context, *model.Server) (func(string) (string, error), error) {
		return func(script string) (string, error) {
			if fail {
				return "offline", errors.New("offline")
			}
			if !strings.Contains(script, "443/tcp") || !strings.Contains(script, "8443/udp") {
				t.Error("missing protocol cleanup")
			}
			return "", nil
		}, nil
	}
	for _, want := range []int{http.StatusBadGateway, http.StatusOK} {
		w := httptest.NewRecorder()
		s.handleXrayUninstall(w, httptest.NewRequest(http.MethodDelete, "/xray", nil), srv.ID)
		if w.Code != want {
			t.Fatalf("got %d: %s", w.Code, w.Body.String())
		}
		remaining, _ := s.nodeRepo.ListByServerID(srv.ID)
		if fail && len(remaining) != 2 || !fail && len(remaining) != 0 {
			t.Fatalf("wrong remaining nodes: %d", len(remaining))
		}
		fail = false
	}
}

func TestConnectivityDefaultsIncludeBothTransports(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)
	if err := s.nodeRepo.ReplaceServerNodes(srv.ID, []*model.XrayNode{{Protocol: model.ProtocolVLESSReality, ListenPort: 24443}, {Protocol: model.ProtocolHysteria2, Core: model.ProxyCoreSingBox, ListenPort: 34443}}); err != nil {
		t.Fatal(err)
	}
	s.portChecker.DialContext = func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("connection refused") }
	w := httptest.NewRecorder()
	s.handleServerConnectivityCheck(w, httptest.NewRequest(http.MethodPost, "/connectivity", strings.NewReader(`{}`)), srv.ID)
	var response model.ConnectivityCheckResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil {
		t.Fatalf("bad connectivity result: %d %s", w.Code, w.Body.String())
	}
	seen := map[string]bool{}
	for _, result := range response.Results {
		seen[fmt.Sprintf("%s:%d", result.Protocol, result.Port)] = true
	}
	if !seen["tcp:24443"] || !seen["udp:34443"] || seen["tcp:34443"] {
		t.Fatalf("wrong default protocols: %v", seen)
	}
}

func TestConcurrentProxyLifecycleIsRejected(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	unlock, ok := s.acquireProxyOperation(httptest.NewRecorder(), "busy")
	if !ok {
		t.Fatal("lock failed")
	}
	defer unlock()
	w := deployRequest(s, "busy", `{"core":"xray"}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("expected conflict, got %d", w.Code)
	}
}

func TestSingBoxControlUpdatesBothProtocolsAndRejectsFalseStop(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)
	if err := s.nodeRepo.ReplaceServerNodes(srv.ID, []*model.XrayNode{{Core: model.ProxyCoreSingBox, Protocol: model.ProtocolVLESSReality, ListenPort: 443, IsRunning: true}, {Core: model.ProxyCoreSingBox, Protocol: model.ProtocolHysteria2, ListenPort: 8443, IsRunning: true}}); err != nil {
		t.Fatal(err)
	}
	status := "inactive"
	s.runnerProvider = func(context.Context, *model.Server) (func(string) (string, error), error) {
		return func(string) (string, error) { return status, nil }, nil
	}
	for _, action := range []string{"stop", "start"} {
		if action == "start" {
			status = "active"
		}
		w := httptest.NewRecorder()
		s.handleXrayAction(w, httptest.NewRequest(http.MethodPost, "/xray/action", strings.NewReader(`{"action":"`+action+`"}`)), srv.ID)
		if w.Code != 200 {
			t.Fatalf("action failed: %s", w.Body.String())
		}
		nodes, _ := s.nodeRepo.ListByServerID(srv.ID)
		for _, node := range nodes {
			if node.IsRunning != (action == "start") {
				t.Fatalf("diverged core instance: %+v", node)
			}
		}
	}
	w := httptest.NewRecorder()
	s.handleXrayAction(w, httptest.NewRequest(http.MethodPost, "/xray/action", strings.NewReader(`{"action":"stop"}`)), srv.ID)
	if w.Code != http.StatusInternalServerError {
		t.Fatal("reported successful stop while core remained active")
	}
}

func TestSingBoxConfigDisplaysAllProtocols(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)
	if err := s.nodeRepo.ReplaceServerNodes(srv.ID, []*model.XrayNode{{Core: model.ProxyCoreSingBox, Protocol: model.ProtocolVLESSReality, ListenPort: 443}, {Core: model.ProxyCoreSingBox, Protocol: model.ProtocolHysteria2, ListenPort: 8443}}); err != nil {
		t.Fatal(err)
	}
	s.runnerProvider = func(context.Context, *model.Server) (func(string) (string, error), error) {
		return func(script string) (string, error) {
			if script != "cat /usr/local/etc/sing-box/config.json" {
				t.Errorf("used Xray inspection for sing-box: %s", script)
			}
			return `{"inbounds":[{"type":"vless"},{"type":"hysteria2"}]}`, nil
		}, nil
	}
	w := httptest.NewRecorder()
	s.handleXrayInspect(w, httptest.NewRequest(http.MethodGet, "/xray/config", nil), srv.ID)
	var data struct {
		Core  string            `json:"core"`
		Nodes []*model.XrayNode `json:"nodes"`
		Raw   string            `json:"raw_config"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || len(data.Nodes) != 2 || data.Core != "sing-box" || !json.Valid([]byte(data.Raw)) {
		t.Fatalf("incomplete sing-box config: %s", w.Body.String())
	}
}

// TestApplyProxyClientsUnifiesDualProtocolSingBox 验证当主机包含 Hysteria2 节点时，
// 即使同主机的 Reality 节点 Core 字段标为 'xray'，applyProxyClients 也会将其统一下发至 sing-box，
// 避免双协议主机被错误拆散导致 Reality 入站丢失。
func TestApplyProxyClientsUnifiesDualProtocolSingBox(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)

	kp, _ := xray.GenerateRealityKeyPair()
	encPriv, _ := s.crypto.EncryptString(kp.PrivateKey)
	encHyPass, _ := s.crypto.EncryptString("test-hy-pass")

	realityNode := &model.XrayNode{
		ID:                  "node-reality-45483",
		ServerID:            srv.ID,
		Core:                model.ProxyCoreXray, // 模拟存量库默认值 'xray'
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          45483,
		UUID:                "00000000-0000-0000-0000-000000000001",
		PrivateKeyEncrypted: encPriv,
		ServerName:          "www.yahoo.com",
		ShortID:             "7a73ee5c",
		PublicKey:           kp.PublicKey,
		IsRunning:           true,
	}
	hyNode := &model.XrayNode{
		ID:                  "node-hy-44411",
		ServerID:            srv.ID,
		Core:                model.ProxyCoreSingBox,
		Protocol:            model.ProtocolHysteria2,
		ListenPort:          44411,
		CredentialEncrypted: encHyPass,
		Domain:              "de-kfc.example.com",
		ServerName:          "de-kfc.example.com",
		IsRunning:           true,
	}

	var appliedScripts []string
	runner := func(script string) (string, error) {
		appliedScripts = append(appliedScripts, script)
		return "QY_OK", nil
	}

	nodes := []*model.XrayNode{realityNode, hyNode}
	err := s.applyProxyClients(context.Background(), srv, runner, nodes)
	if err != nil {
		t.Fatalf("applyProxyClients failed: %v", err)
	}

	if len(appliedScripts) == 0 {
		t.Fatal("未执行任何下发脚本")
	}

	lastScript := appliedScripts[len(appliedScripts)-1]
	if !strings.Contains(lastScript, "sing-box") {
		t.Fatalf("双协议主机应下发 sing-box，实际脚本: %s", lastScript)
	}
	if !strings.Contains(lastScript, "45483") {
		t.Error("sing-box 配置中缺少 Reality 端口 45483")
	}
	if !strings.Contains(lastScript, "44411") {
		t.Error("sing-box 配置中缺少 Hysteria2 端口 44411")
	}
	if realityNode.Core != model.ProxyCoreSingBox {
		t.Errorf("Reality 节点 Core 应被自动纠正为 sing-box，实际: %s", realityNode.Core)
	}
}

// TestApplyProxyClientsHysteriaOnlyWithLegacyXrayCore 验证单 Hysteria2 主机即使库中 core 为 'xray'，
// 也能正确识别并下发 sing-box，而不会被误分入 xrayNodes 导致被静默跳过。
func TestApplyProxyClientsHysteriaOnlyWithLegacyXrayCore(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)

	encHyPass, _ := s.crypto.EncryptString("test-hy-pass")
	hyNode := &model.XrayNode{
		ID:                  "node-hy-38981",
		ServerID:            srv.ID,
		Core:                model.ProxyCoreXray, // 模拟历史未迁移字段
		Protocol:            model.ProtocolHysteria2,
		ListenPort:          38981,
		CredentialEncrypted: encHyPass,
		Domain:              "de-nc.example.com",
		ServerName:          "de-nc.example.com",
		IsRunning:           true,
	}

	var appliedScripts []string
	runner := func(script string) (string, error) {
		appliedScripts = append(appliedScripts, script)
		return "QY_OK", nil
	}

	nodes := []*model.XrayNode{hyNode}
	err := s.applyProxyClients(context.Background(), srv, runner, nodes)
	if err != nil {
		t.Fatalf("applyProxyClients failed: %v", err)
	}

	if len(appliedScripts) == 0 {
		t.Fatal("未执行任何下发脚本，Hysteria2 节点被漏下发")
	}
	lastScript := appliedScripts[len(appliedScripts)-1]
	if !strings.Contains(lastScript, "38981") {
		t.Error("下发的 sing-box 配置未包含 Hysteria2 端口 38981")
	}
	if hyNode.Core != model.ProxyCoreSingBox {
		t.Errorf("Hysteria2 节点 Core 应纠正为 sing-box，实际: %s", hyNode.Core)
	}
}

func TestDeployWithBBROption(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)

	var executedScripts []string
	s.runnerProvider = func(context.Context, *model.Server) (func(string) (string, error), error) {
		return func(script string) (string, error) {
			executedScripts = append(executedScripts, script)
			if strings.Contains(script, "is-active sing-box") || strings.Contains(script, "is-active xray") {
				return "active", nil
			}
			return "x86_64", nil
		}, nil
	}

	// 1. Deploy with enable_bbr = false
	executedScripts = nil
	w := deployRequest(s, srv.ID, `{"core":"sing-box","reality_port":24443,"hysteria2_port":34443,"enable_bbr":false}`)
	if w.Code != http.StatusOK {
		t.Fatalf("deploy failed: %d %s", w.Code, w.Body.String())
	}
	hasBBR := false
	for _, sc := range executedScripts {
		if strings.Contains(sc, "QY_BBR_CONFIG") {
			hasBBR = true
			break
		}
	}
	if hasBBR {
		t.Errorf("expected no BBR script when enable_bbr=false")
	}

	// 2. Deploy with enable_bbr = true
	executedScripts = nil
	w = deployRequest(s, srv.ID, `{"core":"sing-box","reality_port":24443,"hysteria2_port":34443,"enable_bbr":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("deploy failed: %d %s", w.Code, w.Body.String())
	}
	hasBBR = false
	for _, sc := range executedScripts {
		if strings.Contains(sc, "QY_BBR_CONFIG") {
			hasBBR = true
			break
		}
	}
	if !hasBBR {
		t.Errorf("expected BBR script when enable_bbr=true")
	}
}

func TestDeployWithDDNSOptionValidationAndPersistence(t *testing.T) {
	s, cleanup := setupTestServer(t)
	defer cleanup()
	srv := seedLifecycleServer(t, s)

	s.runnerProvider = func(context.Context, *model.Server) (func(string) (string, error), error) {
		return func(script string) (string, error) {
			if strings.Contains(script, "is-active sing-box") || strings.Contains(script, "is-active xray") {
				return "active", nil
			}
			return "x86_64", nil
		}, nil
	}

	// 1. 开启 enable_ddns 但未传 subdomain → 400
	w := deployRequest(s, srv.ID, `{"core":"sing-box","reality_port":24443,"hysteria2_port":34443,"enable_ddns":true}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when enable_ddns=true without subdomain, got %d: %s", w.Code, w.Body.String())
	}

	// 2. 开启 enable_ddns + subdomain 但未配置 Cloudflare Token → 400
	w = deployRequest(s, srv.ID, `{"core":"sing-box","reality_port":24443,"hysteria2_port":34443,"subdomain":"node.example.com","enable_ddns":true}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when enable_ddns=true without Cloudflare token, got %d: %s", w.Code, w.Body.String())
	}

	// 3. 写入 Cloudflare 配置后部署：即使测试环境下外部 CF API 不可达，节点也应保存 ddns_enabled=true（且 dns_ok=false）
	if err := s.settingsRepo.SaveCloudflare(&model.CloudflareConfig{
		APIToken: "dummy-token",
		ZoneID:   "dummy-zone",
		Domain:   "example.com",
	}, s.crypto); err != nil {
		t.Fatal(err)
	}
	cfCtx, cfCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cfCancel()
	w = httptest.NewRecorder()
	s.handleDeploy(w, httptest.NewRequest(http.MethodPost, "/deploy", strings.NewReader(`{"core":"sing-box","reality_port":24443,"hysteria2_port":34443,"subdomain":"node.example.com","enable_ddns":true}`)).WithContext(cfCtx), srv.ID)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 deploy with dns warning on unreachable CF API, got %d: %s", w.Code, w.Body.String())
	}
	nodes, err := s.nodeRepo.ListByServerID(srv.ID)
	if err != nil || len(nodes) == 0 {
		t.Fatalf("expected deployed nodes, got %+v, err=%v", nodes, err)
	}
	if !nodes[0].DDNSEnabled {
		t.Fatalf("expected primary node DDNSEnabled=true, got %+v", nodes[0])
	}
}
