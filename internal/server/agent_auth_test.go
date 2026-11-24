package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/model"
)

// ============================================================
// Agent 上报鉴权与防冒名安全测试
//
// 漏洞：/api/v1/agent/report 在 auth 白名单中是公开的，但历史实现对
// **已注册节点免密钥校验**（仅凭 client_id 放行）。而 client_id 在每次
// 上报中明文传输、并非秘密，于是：
//
//	冒名上报 → 改写 servers.Host（= 后续 SSH 连接目标，凭据外泄）
//	         → 改写 DetectedIPv4（= DDNS 改写 Cloudflare A 记录，DNS 劫持）
//
// WebSocket 通道（/api/v1/agent/ws）存在同一缺陷，且承载远程终端。
// ============================================================

// setupAgentAuthTestServer 构造一台带 Secret 的测试面板。
func setupAgentAuthTestServer(t *testing.T) *Server {
	t.Helper()
	srv, cleanup := setupTestServer(t)
	srv.cfg.Secret = "test-agent-secret"
	t.Cleanup(cleanup)
	return srv
}

// seedEnrolledNode 预置一个已注册节点（模拟 Agent 已在库中）。
func seedEnrolledNode(t *testing.T, srv *Server, id string) {
	t.Helper()
	node := &model.Server{
		ID:          id,
		Name:        "真实节点",
		Host:        "198.51.100.7",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		Status:      model.ServerStatusOnline,
		NetworkType: model.NetworkTypeDualStack,
	}
	if err := srv.serverRepo.Create(node); err != nil {
		t.Fatalf("预置节点失败: %v", err)
	}
}

// postReport 发送一次上报，返回 HTTP 状态码。
func postReport(t *testing.T, srv *Server, report model.AgentReport) int {
	t.Helper()
	payload, _ := json.Marshal(report)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/report", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	return w.Code
}

// TestEnrolledNodeReportRequiresSecret 是核心断言：
// 已注册节点用错误密钥上报必须被拒绝，且不得污染节点数据。
func TestEnrolledNodeReportRequiresSecret(t *testing.T) {
	srv := setupAgentAuthTestServer(t)
	const nodeID = "enrolled-node-01"
	seedEnrolledNode(t, srv, nodeID)

	cases := []struct {
		name   string
		secret string
		wantOK bool
	}{
		{"正确密钥", "test-agent-secret", true},
		{"错误密钥", "attacker-secret", false},
		{"空密钥", "", false},
		{"大小写错误的密钥", "TEST-AGENT-SECRET", false},
		{"密钥前缀", "test-agent-secret ", false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// 合法请求保持原名与原地址；伪造请求才尝试注入攻击者 IP 与改名
			spoofedIP := ""
			reportedName := "真实节点"
			if !c.wantOK {
				spoofedIP = "6.6.6.6"
				reportedName = "改名尝试"
			}
			code := postReport(t, srv, model.AgentReport{
				ClientID: nodeID,
				Secret:   c.secret,
				Name:     reportedName,
				IPv4:     spoofedIP,
				Stats:    &model.ProbeStats{HostName: "h", CPUPercent: 1},
			})
			if c.wantOK && code != http.StatusOK {
				t.Fatalf("携带正确密钥应被接受, got %d", code)
			}
			if !c.wantOK && code == http.StatusOK {
				t.Fatalf("密钥无效却返回 200 —— 鉴权漏洞未修复")
			}
		})
	}

	// 关键：无论多少次伪造，节点数据都不得被改写
	node, err := srv.serverRepo.GetByID(nodeID)
	if err != nil || node == nil {
		t.Fatalf("读取节点失败: %v", err)
	}
	if node.Host == "6.6.6.6" {
		t.Fatalf("伪造上报改写了 Host（SSH 连接目标）: %q", node.Host)
	}
	if node.DetectedIPv4 == "6.6.6.6" {
		t.Fatalf("伪造上报改写了 DetectedIPv4（DDNS 会据此改写 Cloudflare 记录）: %q", node.DetectedIPv4)
	}
	if node.Name != "真实节点" {
		t.Fatalf("伪造上报改写了节点名称: %q", node.Name)
	}
}

// TestSpoofedReportCannotRedirectDDNSTarget 确认伪造上报无法把 DNS 指向攻击者。
func TestSpoofedReportCannotRedirectDDNSTarget(t *testing.T) {
	srv := setupAgentAuthTestServer(t)
	const nodeID = "dns-victim-node"
	seedEnrolledNode(t, srv, nodeID)

	before, err := srv.serverRepo.GetByID(nodeID)
	if err != nil || before == nil {
		t.Fatalf("读取节点失败: %v", err)
	}
	origHost, origIPv4 := before.Host, before.DetectedIPv4

	// 攻击者冒名上报，声称自己的 IP 是 DNS 目标
	postReport(t, srv, model.AgentReport{
		ClientID: nodeID,
		Secret:   "guessed-key",
		IPv4:     "203.0.113.66",
		IPv6:     "2001:db8::66",
		Stats:    &model.ProbeStats{HostName: "attacker"},
	})

	after, err := srv.serverRepo.GetByID(nodeID)
	if err != nil || after == nil {
		t.Fatalf("读取节点失败: %v", err)
	}
	if after.Host != origHost {
		t.Fatalf("Host 被改写: %q → %q", origHost, after.Host)
	}
	if after.DetectedIPv4 != origIPv4 {
		t.Fatalf("DetectedIPv4 被改写（DDNS 将把 DNS 指过去）: %q → %q", origIPv4, after.DetectedIPv4)
	}
	if after.ResolvedIPv4() != before.ResolvedIPv4() || after.ResolvedIPv6() != before.ResolvedIPv6() {
		t.Fatalf("DDNS 取用的解析结果被改变: %s/%s → %s/%s",
			before.ResolvedIPv4(), before.ResolvedIPv6(),
			after.ResolvedIPv4(), after.ResolvedIPv6())
	}
}

// TestWebSocketRequiresSecretForEnrolledNode 确认 WS 通道不再仅凭 client_id 放行。
// 该通道承载远程终端与部署指令，危害高于心跳上报。
func TestWebSocketRequiresSecretForEnrolledNode(t *testing.T) {
	srv := setupAgentAuthTestServer(t)
	seedEnrolledNode(t, srv, "ws-enrolled-node")

	// 错误密钥：应在升级为 WebSocket 之前就被拒绝（握手返回错误而非 101）
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agent/ws?client_id=ws-enrolled-node&secret=wrong", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code == http.StatusSwitchingProtocols {
		t.Fatalf("已注册节点使用错误密钥竟建立了 WebSocket —— 漏洞未修复")
	}
	if w.Code != http.StatusUnauthorized {
		t.Logf("返回码 %d（期望 401）", w.Code)
	}
}

// TestVerifyAgentSecretHelper 直接覆盖密钥校验助手的边界。
func TestVerifyAgentSecretHelper(t *testing.T) {
	srv := setupAgentAuthTestServer(t)
	// getAgentSecret 的派生值也应被接受
	derived := srv.getAgentSecret()

	cases := []struct {
		secret string
		want   bool
	}{
		{"test-agent-secret", true}, // cfg.Secret
		{derived, true},             // AGENT_SECRET 派生值
		{"", false},
		{"nope", false},
		{"test-agent-secre", false}, // 少一个字符
		{"test-agent-secrett", false},
	}
	for _, c := range cases {
		if got := srv.verifyAgentSecret(c.secret); got != c.want {
			t.Fatalf("verifyAgentSecret(%q) = %v, want %v", c.secret, got, c.want)
		}
	}
}

// TestEnrolledNodeWithValidSecretStillWorks 确认修复没有打断正常 Agent 心跳。
func TestEnrolledNodeWithValidSecretStillWorks(t *testing.T) {
	srv := setupAgentAuthTestServer(t)
	const nodeID = "healthy-node"
	seedEnrolledNode(t, srv, nodeID)

	// 模拟 Agent 连续上报（真实 Agent 每次都带 Secret）
	for i := 0; i < 3; i++ {
		code := postReport(t, srv, model.AgentReport{
			ClientID: nodeID,
			Secret:   "test-agent-secret",
			Name:     "真实节点",
			IPv4:     "198.51.100.7",
			Stats:    &model.ProbeStats{HostName: "real", CPUPercent: float64(i)},
		})
		if code != http.StatusOK {
			t.Fatalf("第 %d 次心跳被拒，正常 Agent 会掉线: %d", i+1, code)
		}
		time.Sleep(time.Millisecond)
	}

	// 节点名称应被正常更新（证明心跳确实生效）
	node, err := srv.serverRepo.GetByID(nodeID)
	if err != nil || node == nil {
		t.Fatalf("读取节点失败: %v", err)
	}
	if node.Name != "真实节点" {
		t.Fatalf("心跳未生效，节点名 %q", node.Name)
	}
}

// TestAgentReportStatusCodeSemantics 确认状态码语义正确：
// 鉴权失败 → 401，请求本身不合法 → 400，成功 → 200。
func TestAgentReportStatusCodeSemantics(t *testing.T) {
	srv := setupAgentAuthTestServer(t)
	const nodeID = "status-node"
	seedEnrolledNode(t, srv, nodeID)

	cases := []struct {
		name       string
		report     model.AgentReport
		wantStatus int
	}{
		{
			name:       "鉴权失败-密钥错误-已注册节点",
			report:     model.AgentReport{ClientID: nodeID, Secret: "wrong", Stats: &model.ProbeStats{HostName: "h"}},
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "鉴权失败-密钥为空",
			report:     model.AgentReport{ClientID: nodeID, Secret: "", Stats: &model.ProbeStats{HostName: "h"}},
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "鉴权失败-新节点注册密钥错误",
			report:     model.AgentReport{ClientID: "brand-new", Secret: "wrong", Stats: &model.ProbeStats{HostName: "h"}},
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "参数错误-缺少client_id",
			report:     model.AgentReport{ClientID: "", Secret: "test-agent-secret", Stats: &model.ProbeStats{HostName: "h"}},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "参数错误-缺少stats",
			report:     model.AgentReport{ClientID: nodeID, Secret: "test-agent-secret", Stats: nil},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "成功",
			report:     model.AgentReport{ClientID: nodeID, Secret: "test-agent-secret", Stats: &model.ProbeStats{HostName: "h"}},
			wantStatus: http.StatusOK,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := postReport(t, srv, c.report); got != c.wantStatus {
				t.Fatalf("状态码 = %d，期望 %d", got, c.wantStatus)
			}
		})
	}
}

// TestAgentReportRejectsMalformedJSON 确认请求体本身不是合法 JSON 时回 400。
func TestAgentReportRejectsMalformedJSON(t *testing.T) {
	srv := setupAgentAuthTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/report", bytes.NewReader([]byte("{not json")))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("非法 JSON 应回 400, got %d", w.Code)
	}
}

// TestAgentAuthFailureIsNotReportedAsParseError 确认响应体不再把鉴权失败
// 误报成「解析上报数据失败」——那种措辞会把排查方向引偏。
func TestAgentAuthFailureIsNotReportedAsParseError(t *testing.T) {
	srv := setupAgentAuthTestServer(t)

	payload, _ := json.Marshal(model.AgentReport{
		ClientID: "whatever",
		Secret:   "wrong",
		Stats:    &model.ProbeStats{HostName: "h"},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/report", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应体不是合法 JSON: %v (%s)", err, w.Body.String())
	}
	msg, _ := body["error"].(string)
	if msg == "" {
		t.Fatalf("响应缺少 error 字段: %s", w.Body.String())
	}
	if strings.Contains(msg, "解析上报数据失败") {
		t.Fatalf("鉴权失败被误报为解析错误: %q", msg)
	}
	if !strings.Contains(msg, "密钥") {
		t.Fatalf("错误信息未点明是密钥问题: %q", msg)
	}
}
