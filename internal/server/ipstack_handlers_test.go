package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qy-xray/internal/config"
	"qy-xray/internal/model"
	"qy-xray/internal/probe"
	"qy-xray/internal/store"
)

func TestParseIPStackOutput(t *testing.T) {
	out := "noise\n===IPSTACK_RESULT===\n" +
		"IPV4_SUPPORTED=1\nIPV4_ENABLED=0\nIPV4_DETAIL=主机缺少 ip 命令\n" +
		"IPV6_SUPPORTED=1\nIPV6_ENABLED=1\n" +
		"===END_IPSTACK===\n"

	ipv4, ipv6 := parseIPStackOutput(out)

	if !ipv4.Supported {
		t.Fatal("IPv4 应为 supported")
	}
	if ipv4.Enabled {
		t.Fatal("IPv4_ENABLED=0 时 IPv4 应为已禁用")
	}
	if ipv4.Detail != "主机缺少 ip 命令" {
		t.Fatalf("IPv4_DETAIL 解析错误: %q", ipv4.Detail)
	}
	if !ipv6.Supported || !ipv6.Enabled {
		t.Fatalf("IPv6 状态解析错误: %+v", ipv6)
	}
}

func TestParseIPStackOutputUnsupported(t *testing.T) {
	out := "===IPSTACK_RESULT===\nIPV4_SUPPORTED=0\nIPV6_SUPPORTED=0\n===END_IPSTACK===\n"

	ipv4, ipv6 := parseIPStackOutput(out)
	if ipv4.Supported || ipv6.Supported {
		t.Fatal("缺少 ip 命令时两个协议族都应报告不支持")
	}
	// 不支持时摘要必须说「不支持」，绝不能被渲染成「已禁用」
	if msg := ipStackSummary(ipv4, ipv6); msg != "主机环境不支持协议栈出口管理" {
		t.Fatalf("不支持时的摘要错误: %q", msg)
	}
}

func TestParseIPStackOutputIgnoresOutsideBlock(t *testing.T) {
	// 标记之外的内容必须被忽略，否则主机上无关的 KEY=VALUE 会污染状态
	out := "IPV4_ENABLED=0\n===IPSTACK_RESULT===\nIPV4_SUPPORTED=1\nIPV4_ENABLED=1\n===END_IPSTACK===\nIPV6_ENABLED=0\n"

	ipv4, _ := parseIPStackOutput(out)
	if !ipv4.Enabled {
		t.Fatal("标记外的 IPV4_ENABLED=0 不应影响解析结果")
	}
}

func TestBuildToggleIPStackScriptRejectsInvalidInput(t *testing.T) {
	if s := buildToggleIPStackScript("eth0", "disable"); s != "" {
		t.Fatal("family 只能是 ipv4/ipv6，eth0 必须被拒绝")
	}
	if s := buildToggleIPStackScript("ipv4", "down"); s != "" {
		t.Fatal("action 只能是 enable/disable，down 必须被拒绝")
	}
	if s := buildToggleIPStackScript("", ""); s != "" {
		t.Fatal("空参数必须被拒绝")
	}
}

func TestBuildToggleIPStackScriptUsesFamilyFlag(t *testing.T) {
	v4 := buildToggleIPStackScript("ipv4", "disable")
	if !strings.Contains(v4, `IPFAM="-4"`) {
		t.Fatalf("IPv4 脚本必须使用 -4 地址族: %s", v4)
	}
	if strings.Contains(v4, `IPFAM="-6"`) {
		t.Fatal("IPv4 脚本不应出现 -6")
	}

	v6 := buildToggleIPStackScript("ipv6", "disable")
	if !strings.Contains(v6, `IPFAM="-6"`) {
		t.Fatalf("IPv6 脚本必须使用 -6 地址族: %s", v6)
	}
}

func TestBuildToggleIPStackScriptDisableAndEnableDiffer(t *testing.T) {
	disable := buildToggleIPStackScript("ipv4", "disable")
	enable := buildToggleIPStackScript("ipv4", "enable")

	if !strings.Contains(disable, "route add unreachable default table") {
		t.Fatal("禁用脚本必须创建 unreachable 默认路由")
	}
	if !strings.Contains(disable, "rule add pref") {
		t.Fatal("禁用脚本必须创建策略路由规则")
	}
	if strings.Contains(enable, "route add unreachable default table") {
		t.Fatal("启用脚本不应再创建 unreachable 路由")
	}
	// 两个脚本都必须先清理残留，保证重复执行幂等
	for name, script := range map[string]string{"disable": disable, "enable": enable} {
		if !strings.Contains(script, "rule del pref") {
			t.Fatalf("%s 脚本必须清理残留规则", name)
		}
	}
}

func TestBuildToggleIPStackScriptUsesDedicatedTable(t *testing.T) {
	script := buildToggleIPStackScript("ipv6", "disable")
	if !strings.Contains(script, "table 60912") {
		t.Fatalf("脚本必须使用本功能专用路由表: %s", script)
	}
	// 绝不能落到 main 表，否则会摧毁主机的默认路由
	if strings.Contains(script, "table main") {
		t.Fatal("脚本绝不能修改 main 路由表")
	}
}

func TestBuildToggleIPStackScriptNoShellInjection(t *testing.T) {
	// family/action 已在函数入口白名单校验，这里确认生成的脚本里
	// 不存在把用户输入拼进命令行的路径
	script := buildToggleIPStackScript("ipv4", "disable")
	if strings.Contains(script, "$(hostname)") || strings.Contains(script, "`") {
		t.Fatal("脚本中不应出现命令替换")
	}
}

func TestIPStackSummary(t *testing.T) {
	enabled := IPStackState{Supported: true, Enabled: true}
	disabled := IPStackState{Supported: true, Enabled: false}

	cases := []struct {
		ipv4, ipv6 IPStackState
		want       string
	}{
		{enabled, enabled, "IPv4 / IPv6 出口均正常"},
		{disabled, enabled, "IPv4 出口已禁用，IPv6 出口正常"},
		{enabled, disabled, "IPv6 出口已禁用，IPv4 出口正常"},
		{disabled, disabled, "IPv4 / IPv6 出口均已禁用"},
	}
	for _, c := range cases {
		if got := ipStackSummary(c.ipv4, c.ipv6); got != c.want {
			t.Fatalf("摘要错误: got %q want %q", got, c.want)
		}
	}
}

func TestControlChannelFamily(t *testing.T) {
	s := &Server{}

	if got := s.controlChannelFamily(&model.Server{Host: "203.0.113.5"}); got != "ipv4" {
		t.Fatalf("IPv4 主机应识别为 ipv4 通道, got %q", got)
	}
	if got := s.controlChannelFamily(&model.Server{Host: "2001:db8::1"}); got != "ipv6" {
		t.Fatalf("IPv6 主机应识别为 ipv6 通道, got %q", got)
	}
	// 域名无法判断地址族，必须返回空而不是瞎猜
	if got := s.controlChannelFamily(&model.Server{Host: "example.com"}); got != "" {
		t.Fatalf("域名主机应返回未知通道, got %q", got)
	}
}

func TestHandleIPStackValidation(t *testing.T) {
	tmpDir := t.TempDir()
	db, err := store.InitDB(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	crypto, err := config.NewCryptoService("test-secret-32-chars-long-123456", tmpDir)
	if err != nil {
		t.Fatalf("NewCryptoService failed: %v", err)
	}

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)
	probeManager := probe.NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)

	srv := NewServer(Config{Secret: "test-secret"}, db, serverRepo, nodeRepo, settingsRepo, crypto, probeManager)

	// 1. Server Not Found
	req := httptest.NewRequest(http.MethodGet, "/api/v1/servers/non-existent/ip-stack", nil)
	w := httptest.NewRecorder()
	srv.handleIPStack(w, req, "non-existent")
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found, got %d", w.Code)
	}
}

func TestHandleIPStackRejectsInvalidParams(t *testing.T) {
	tmpDir := t.TempDir()
	db, err := store.InitDB(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	crypto, err := config.NewCryptoService("test-secret-32-chars-long-123456", tmpDir)
	if err != nil {
		t.Fatalf("NewCryptoService failed: %v", err)
	}

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)
	probeManager := probe.NewManager(serverRepo, nodeRepo, crypto, 10*time.Second)

	srv := NewServer(Config{Secret: "test-secret"}, db, serverRepo, nodeRepo, settingsRepo, crypto, probeManager)

	// 造一个存在的服务器，让请求能走到参数校验分支
	if err := serverRepo.Create(&model.Server{
		Name: "test-host",
		Host: "203.0.113.5",
	}); err != nil {
		t.Fatalf("Create server failed: %v", err)
	}
	list, err := serverRepo.List()
	if err != nil || len(list) == 0 {
		t.Fatalf("List servers failed: %v", err)
	}
	created := list[0]

	// family 非法
	body := strings.NewReader(`{"family":"eth0","action":"disable"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/servers/x/ip-stack", body)
	w := httptest.NewRecorder()
	srv.handleIPStack(w, req, created.ID)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("非法 family 期望 400, got %d (%s)", w.Code, w.Body.String())
	}

	// action 非法
	body = strings.NewReader(`{"family":"ipv4","action":"down"}`)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/x/ip-stack", body)
	w = httptest.NewRecorder()
	srv.handleIPStack(w, req, created.ID)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("非法 action 期望 400, got %d (%s)", w.Code, w.Body.String())
	}

	// 正常参数：会走到执行通道，因无 Agent/SSH 凭据应返回 502
	body = strings.NewReader(`{"family":"ipv4","action":"disable"}`)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/servers/x/ip-stack", body)
	w = httptest.NewRecorder()
	srv.handleIPStack(w, req, created.ID)
	if w.Code != http.StatusBadGateway {
		t.Fatalf("无执行通道期望 502, got %d (%s)", w.Code, w.Body.String())
	}
}

func TestServerIPStackStatusJSONShape(t *testing.T) {
	// 前端依赖字段名，锁住 JSON 契约避免改名后静默出错
	status := ServerIPStackStatus{
		ServerID: "srv-1",
		IPv4:     IPStackState{Enabled: true, Supported: true},
		IPv6:     IPStackState{Enabled: false, Supported: true, ControlChannel: true},
		Message:  "IPv6 出口已禁用，IPv4 出口正常",
	}
	data, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	for _, key := range []string{"server_id", "ipv4", "ipv6", "message", "enabled", "supported", "control_channel"} {
		if !strings.Contains(string(data), key) {
			t.Fatalf("JSON 缺少字段 %q: %s", key, data)
		}
	}
}

func TestResolveExemptIPs(t *testing.T) {
	srv := &Server{}

	// Host 包含 IPv4
	req := httptest.NewRequest(http.MethodPost, "http://1.2.3.4:2026/api/v1/servers/x/ip-stack", nil)
	ips := srv.resolveExemptIPs(req, nil)
	foundV4 := false
	for _, ip := range ips {
		if ip == "1.2.3.4" {
			foundV4 = true
		}
	}
	if !foundV4 {
		t.Fatalf("未能从 Host 解析出 IPv4: %v", ips)
	}

	// Host 包含 IPv6
	req6 := httptest.NewRequest(http.MethodPost, "http://[2001:db8::1]:2026/api/v1/servers/x/ip-stack", nil)
	ips6 := srv.resolveExemptIPs(req6, nil)
	foundV6 := false
	for _, ip := range ips6 {
		if ip == "2001:db8::1" {
			foundV6 = true
		}
	}
	if !foundV6 {
		t.Fatalf("未能从 Host 解析出 IPv6: %v", ips6)
	}
}
