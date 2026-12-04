package subscriber

import (
	"encoding/base64"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"qy-dash/internal/model"
)

func renderNodes() []model.ProxyNode {
	return []model.ProxyNode{
		{
			Protocol: "vless", Name: "🇭🇰 香港 01 | VLESS", Host: "hk01.example.com", Port: 443,
			Params: map[string]string{
				"uuid": "a8098c1a-f86e-11da-bd1a-00112444be1e", "flow": "xtls-rprx-vision",
				"security": "reality", "sni": "itunes.apple.com", "fp": "chrome",
				"pbk": "pubkey123", "sid": "ab12", "type": "tcp",
			},
			RawLink: "vless://a8098c1a-f86e-11da-bd1a-00112444be1e@hk01.example.com:443?security=reality#old",
		},
		{
			Protocol: "trojan", Name: "🇺🇸 美国 03", Host: "us01.example.com", Port: 8443,
			Params: map[string]string{
				"password": "pw123", "sni": "cdn.example.com", "type": "ws",
				"path": "/trojan", "host": "cdn.example.com", "allow_insecure": "1",
			},
		},
		{
			Protocol: "ss", Name: "🇸🇬 新加坡 05", Host: "sg01.example.com", Port: 8388,
			Params: map[string]string{"method": "aes-256-gcm", "password": "sspw"},
		},
		{
			Protocol: "hysteria2", Name: "HY2 节点", Host: "hy2.example.com", Port: 443,
			Params: map[string]string{"password": "hy2pw", "sni": "hy2.example.com"},
		},
		{
			Protocol: "vmess", Name: "🇯🇵 日本 02", Host: "jp01.example.com", Port: 80,
			Params: map[string]string{
				"uuid": "uuid-ws", "security": "auto", "type": "ws",
				"host": "cdn.example.com", "path": "/ray", "sni": "jp01.example.com",
			},
		},
	}
}

func TestRenderV2rayRoundTrip(t *testing.T) {
	nodes := renderNodes()
	out, err := Render(nodes, model.OutputFormatV2ray)
	if err != nil {
		t.Fatalf("渲染 v2ray 失败: %v", err)
	}
	if out.NodeCount != len(nodes) {
		t.Fatalf("节点数不一致: got %d want %d", out.NodeCount, len(nodes))
	}
	if out.ContentType != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type 错误: %q", out.ContentType)
	}

	// 输出整体是 base64，解码后应可被解析器完整读回（往返一致）
	decoded, err := base64.StdEncoding.DecodeString(out.Content)
	if err != nil {
		t.Fatalf("v2ray 输出应为标准 base64: %v", err)
	}
	reparsed, err := ParsePlainLines(string(decoded))
	if err != nil {
		t.Fatalf("回读失败: %v", err)
	}
	if len(reparsed) != len(nodes) {
		t.Fatalf("往返后节点数不一致: got %d want %d", len(reparsed), len(nodes))
	}
	for i, n := range reparsed {
		if n.Protocol != nodes[i].Protocol {
			t.Fatalf("节点 %d 协议不一致: %q vs %q", i, n.Protocol, nodes[i].Protocol)
		}
		if n.Host != nodes[i].Host || n.Port != nodes[i].Port {
			t.Fatalf("节点 %d host:port 不一致: %s:%d vs %s:%d", i, n.Host, n.Port, nodes[i].Host, nodes[i].Port)
		}
		if n.Name != nodes[i].Name {
			t.Fatalf("节点 %d 名称不一致: %q vs %q", i, n.Name, nodes[i].Name)
		}
	}
}

func TestRenderV2rayRealityParamsPreserved(t *testing.T) {
	nodes := renderNodes()
	out, err := Render(nodes, model.OutputFormatV2ray)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	decoded, _ := base64.StdEncoding.DecodeString(out.Content)
	firstLine := strings.SplitN(string(decoded), "\n", 2)[0]
	if !strings.HasPrefix(firstLine, "vless://") {
		t.Fatalf("首行应为 vless 链接: %q", firstLine)
	}
	for _, want := range []string{"security=reality", "pbk=pubkey123", "sid=ab12", "flow=xtls-rprx-vision", "fp=chrome", "sni=itunes.apple.com"} {
		if !strings.Contains(firstLine, want) {
			t.Fatalf("vless 链接缺少参数 %s: %q", want, firstLine)
		}
	}
}

func TestRenderClashMeta(t *testing.T) {
	nodes := renderNodes()
	out, err := Render(nodes, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("渲染 clash_meta 失败: %v", err)
	}
	if out.NodeCount != len(nodes) {
		t.Fatalf("clash_meta 应保留全部节点: got %d want %d", out.NodeCount, len(nodes))
	}
	if out.Skipped != 0 {
		t.Fatalf("clash_meta 不应跳过节点: %d", out.Skipped)
	}
	if out.ContentType != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type 错误: %q", out.ContentType)
	}

	content := out.Content
	for _, want := range []string{
		"proxies:", "proxy-groups:", "rules:",
		"type: vless", "type: trojan", "type: ss", "type: hysteria2", "type: vmess",
		"reality-opts:", "public-key: pubkey123", "short-id: ab12",
		"client-fingerprint: chrome", "servername: itunes.apple.com",
		"🚀 节点选择", "♻️ 自动选择", "MATCH,🚀 节点选择",
		"url: http://www.gstatic.com/generate_204",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("clash_meta 输出缺少 %q:\n%s", want, content)
		}
	}

	// 渲染结果可被解析器读回
	reparsed, err := ParseClashYAML(content)
	if err != nil {
		t.Fatalf("clash 输出无法回读: %v", err)
	}
	if len(reparsed) != len(nodes) {
		t.Fatalf("clash 往返节点数不一致: got %d want %d", len(reparsed), len(nodes))
	}
	if reparsed[0].Params["pbk"] != "pubkey123" {
		t.Fatalf("clash 往返 reality 参数丢失: %+v", reparsed[0].Params)
	}
}

func TestRenderClashSkipsReality(t *testing.T) {
	nodes := renderNodes()
	out, err := Render(nodes, model.OutputFormatClash)
	if err != nil {
		t.Fatalf("渲染 clash 失败: %v", err)
	}
	// REALITY vless + hysteria2（Meta 独有协议）应被跳过并计数
	if out.Skipped != 2 {
		t.Fatalf("clash 应跳过 2 个节点（REALITY + hysteria2），got %d", out.Skipped)
	}
	if out.NodeCount != 3 {
		t.Fatalf("clash 应保留 3 个节点，got %d", out.NodeCount)
	}
	if strings.Contains(out.Content, "reality-opts") {
		t.Fatalf("clash 输出不应包含 REALITY 配置")
	}
	if strings.Contains(out.Content, "type: hysteria2") {
		t.Fatalf("clash 输出不应包含 hysteria2")
	}
}

func TestRenderClashTrojanWSOpts(t *testing.T) {
	nodes := renderNodes()
	out, err := Render(nodes, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	for _, want := range []string{"network: ws", "path: /trojan", "skip-cert-verify: true", "servername: cdn.example.com"} {
		if !strings.Contains(out.Content, want) {
			t.Fatalf("trojan ws 配置缺少 %q:\n%s", want, out.Content)
		}
	}
}

func TestRenderSingbox(t *testing.T) {
	nodes := renderNodes()
	out, err := Render(nodes, model.OutputFormatSingbox)
	if err != nil {
		t.Fatalf("渲染 singbox 失败: %v", err)
	}
	if out.NodeCount != len(nodes) {
		t.Fatalf("singbox 应保留全部节点: got %d want %d", out.NodeCount, len(nodes))
	}
	if out.ContentType != "application/json" {
		t.Fatalf("Content-Type 错误: %q", out.ContentType)
	}

	content := out.Content
	for _, want := range []string{
		`"outbounds"`, `"route"`, `"type": "vless"`, `"type": "trojan"`,
		`"type": "shadowsocks"`, `"type": "hysteria2"`, `"type": "vmess"`,
		`"reality"`, `"public_key": "pubkey123"`, `"short_id": "ab12"`,
		`"server_name": "itunes.apple.com"`, `"type": "selector"`, `"type": "urltest"`,
		`"final": "proxy"`,
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("singbox 输出缺少 %q:\n%s", want, content)
		}
	}

	// 渲染结果可被解析器读回
	reparsed, err := ParseSingboxJSON(content)
	if err != nil {
		t.Fatalf("singbox 输出无法回读: %v", err)
	}
	// 注意：回读包含 selector/urltest 两个组节点，它们不是代理节点应被跳过
	if len(reparsed) != len(nodes) {
		t.Fatalf("singbox 往返代理节点数不一致: got %d want %d", len(reparsed), len(nodes))
	}
	if reparsed[0].Params["pbk"] != "pubkey123" {
		t.Fatalf("singbox 往返 reality 参数丢失: %+v", reparsed[0].Params)
	}
}

func TestRenderEmptyNodes(t *testing.T) {
	for _, format := range []model.SubOutputFormat{
		model.OutputFormatV2ray, model.OutputFormatClash, model.OutputFormatClashMeta, model.OutputFormatSingbox,
	} {
		out, err := Render(nil, format)
		if err != nil {
			t.Fatalf("空节点渲染 %q 失败: %v", format, err)
		}
		if out.NodeCount != 0 {
			t.Fatalf("空节点应渲染 0 个, got %d", out.NodeCount)
		}
	}
}

func TestRenderUnknownProtocolPassthrough(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "naive", Name: "未知协议", RawLink: "naive+https://user:pass@naive.example.com:443#unknown"},
	}
	out, err := Render(nodes, model.OutputFormatV2ray)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if out.NodeCount != 1 {
		t.Fatalf("未知协议应透传, got %d", out.NodeCount)
	}
	decoded, _ := base64.StdEncoding.DecodeString(out.Content)
	if !strings.Contains(string(decoded), "naive+https://") {
		t.Fatalf("未知协议透传失败: %q", string(decoded))
	}
}

func TestFormatHelpers(t *testing.T) {
	cases := []struct {
		format   model.SubOutputFormat
		wantType string
		wantExt  string
	}{
		{model.OutputFormatV2ray, "text/plain; charset=utf-8", "txt"},
		{model.OutputFormatClash, "text/plain; charset=utf-8", "yaml"},
		{model.OutputFormatClashMeta, "text/plain; charset=utf-8", "yaml"},
		{model.OutputFormatShoes, "text/plain; charset=utf-8", "yaml"},
		{model.OutputFormatSingbox, "application/json", "json"},
	}
	for _, c := range cases {
		if got := FormatContentType(c.format); got != c.wantType {
			t.Fatalf("FormatContentType(%q) = %q, want %q", c.format, got, c.wantType)
		}
		if got := FormatExtension(c.format); got != c.wantExt {
			t.Fatalf("FormatExtension(%q) = %q, want %q", c.format, got, c.wantExt)
		}
	}
}

func TestRenderIPv6BracketInOutput(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "v6", Host: "2001:db8::1", Port: 443,
			Params: map[string]string{"uuid": "u", "security": "tls"}},
	}
	out, err := Render(nodes, model.OutputFormatV2ray)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	decoded, _ := base64.StdEncoding.DecodeString(out.Content)
	if !strings.Contains(string(decoded), "@[2001:db8::1]:443") {
		t.Fatalf("IPv6 主机应加方括号: %q", string(decoded))
	}
}

// TestRenderClashKeepsEmojiRaw 回归测试：yaml.v3 会把 4 字节 UTF-8（emoji）
// 转义成 \U0001F1ED 序列，手写输出器必须保留原始 emoji。
func TestRenderClashKeepsEmojiRaw(t *testing.T) {
	out, err := Render(renderNodes(), model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if strings.Contains(out.Content, `\U0001`) {
		t.Fatalf("Clash 输出不应包含 emoji 转义序列:\n%s", out.Content)
	}
	for _, want := range []string{"🇭🇰 香港 01 | VLESS", "🚀 节点选择", "♻️ 自动选择"} {
		if !strings.Contains(out.Content, want) {
			t.Fatalf("Clash 输出缺少原始 emoji %q:\n%s", want, out.Content)
		}
	}
	// 含 " | " 的名称在 YAML 中仍是合法裸标量（| 仅在标量首字符才是块标量指示符），
	// 以语义往返为准而非引号风格。
	reparsed, err := ParseClashYAML(out.Content)
	if err != nil {
		t.Fatalf("含 | 的名称导致 YAML 解析失败: %v", err)
	}
	if len(reparsed) == 0 || reparsed[0].Name != "🇭🇰 香港 01 | VLESS" {
		t.Fatalf("名称往返不一致: %+v", reparsed)
	}
}

func TestRenderHTTPNode(t *testing.T) {
	node := model.ProxyNode{
		Protocol: "http",
		Name:     "HTTP 节点",
		Host:     "proxy.example.com",
		Port:     8080,
		Params: map[string]string{
			"username": "user1",
			"password": "pass1",
		},
	}
	tlsNode := model.ProxyNode{
		Protocol: "http",
		Name:     "HTTPS 节点",
		Host:     "tls.example.com",
		Port:     8443,
		Params: map[string]string{
			"username": "user2",
			"password": "pass2",
			"security": "tls",
			"sni":      "tls.example.com",
		},
	}
	nodes := []model.ProxyNode{node, tlsNode}

	// 1. Clash
	clashOut, err := Render(nodes, model.OutputFormatClash)
	if err != nil {
		t.Fatalf("渲染 Clash HTTP 失败: %v", err)
	}
	if !strings.Contains(clashOut.Content, "type: http") || !strings.Contains(clashOut.Content, "username: user1") {
		t.Fatalf("Clash 配置缺少 HTTP 字段:\n%s", clashOut.Content)
	}
	if !strings.Contains(clashOut.Content, "tls: true") {
		t.Fatalf("Clash 配置缺少 HTTPS tls 字段:\n%s", clashOut.Content)
	}

	// 2. Sing-box
	sbOut, err := Render(nodes, model.OutputFormatSingbox)
	if err != nil {
		t.Fatalf("渲染 Singbox HTTP 失败: %v", err)
	}
	if !strings.Contains(sbOut.Content, `"type": "http"`) || !strings.Contains(sbOut.Content, `"username": "user1"`) {
		t.Fatalf("Singbox 配置缺少 HTTP 字段:\n%s", sbOut.Content)
	}

	// 3. V2Ray Base64
	v2Out, err := Render(nodes, model.OutputFormatV2ray)
	if err != nil {
		t.Fatalf("渲染 V2Ray HTTP 失败: %v", err)
	}
	dec, err := base64.StdEncoding.DecodeString(v2Out.Content)
	if err != nil {
		t.Fatalf("解码 V2Ray 输出失败: %v", err)
	}
	decStr := string(dec)
	if !strings.Contains(decStr, "http://user1:pass1@proxy.example.com:8080") {
		t.Fatalf("V2Ray 缺少 http 链接: %s", decStr)
	}
	if !strings.Contains(decStr, "https://user2:pass2@tls.example.com:8443") {
		t.Fatalf("V2Ray 缺少 https 链接: %s", decStr)
	}
}

func TestRenderAnyTLSAndSocksAndShadowsocks(t *testing.T) {
	nodes := []model.ProxyNode{
		{
			Protocol: "shadowsocks",
			Name:     "SS 节点",
			Host:     "ss.example.com",
			Port:     8388,
			Params:   map[string]string{"method": "aes-256-gcm", "password": "sspw"},
		},
		{
			Protocol: "anytls",
			Name:     "AnyTLS 节点",
			Host:     "any.example.com",
			Port:     443,
			Params:   map[string]string{"password": "anypw", "sni": "any.example.com"},
		},
		{
			Protocol: "socks5",
			Name:     "Socks5 节点",
			Host:     "socks.example.com",
			Port:     1080,
			Params:   map[string]string{"username": "skuser", "password": "skpw"},
		},
		{
			Protocol: "tuic",
			Name:     "TUIC 节点",
			Host:     "tuic.example.com",
			Port:     8443,
			Params:   map[string]string{"uuid": "tuic-u", "password": "tuic-p", "congestion_control": "bbr", "alpn": "h3"},
		},
	}

	// 1. Clash.Meta 渲染
	metaOut, err := Render(nodes, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("渲染 Clash.Meta 失败: %v", err)
	}
	if !strings.Contains(metaOut.Content, "type: ss") || !strings.Contains(metaOut.Content, "cipher: aes-256-gcm") {
		t.Errorf("Clash shadowsocks 别名渲染错误:\n%s", metaOut.Content)
	}
	if !strings.Contains(metaOut.Content, "type: anytls") || !strings.Contains(metaOut.Content, "password: anypw") {
		t.Errorf("Clash anytls 渲染错误:\n%s", metaOut.Content)
	}
	if !strings.Contains(metaOut.Content, "type: socks5") || !strings.Contains(metaOut.Content, "username: skuser") {
		t.Errorf("Clash socks5 渲染错误:\n%s", metaOut.Content)
	}
	if !strings.Contains(metaOut.Content, "type: tuic") || !strings.Contains(metaOut.Content, "congestion-controller: bbr") {
		t.Errorf("Clash tuic 渲染错误:\n%s", metaOut.Content)
	}

	// 2. sing-box 渲染
	sbOut, err := Render(nodes, model.OutputFormatSingbox)
	if err != nil {
		t.Fatalf("渲染 sing-box 失败: %v", err)
	}
	if !strings.Contains(sbOut.Content, `"type": "shadowsocks"`) {
		t.Errorf("sing-box shadowsocks 渲染错误:\n%s", sbOut.Content)
	}
	if !strings.Contains(sbOut.Content, `"type": "anytls"`) {
		t.Errorf("sing-box anytls 渲染错误:\n%s", sbOut.Content)
	}
	if !strings.Contains(sbOut.Content, `"type": "socks"`) {
		t.Errorf("sing-box socks 渲染错误:\n%s", sbOut.Content)
	}
	if !strings.Contains(sbOut.Content, `"type": "tuic"`) {
		t.Errorf("sing-box tuic 渲染错误:\n%s", sbOut.Content)
	}

	// 3. V2Ray Base64 渲染
	v2Out, err := Render(nodes, model.OutputFormatV2ray)
	if err != nil {
		t.Fatalf("渲染 v2ray 失败: %v", err)
	}
	dec, _ := base64.StdEncoding.DecodeString(v2Out.Content)
	decStr := string(dec)
	if !strings.Contains(decStr, "ss://") {
		t.Errorf("v2ray ss 链接缺失: %s", decStr)
	}
	if !strings.Contains(decStr, "anytls://anypw@any.example.com:443") {
		t.Errorf("v2ray anytls 链接缺失: %s", decStr)
	}
	if !strings.Contains(decStr, "socks5://skuser:skpw@socks.example.com:1080") {
		t.Errorf("v2ray socks5 链接缺失: %s", decStr)
	}
}

func TestClashVmessAlterIdAlwaysPresent(t *testing.T) {
	nodes := []model.ProxyNode{
		{
			Protocol: "vmess", Name: "vmess-zero", Host: "vm0.example.com", Port: 443,
			Params: map[string]string{
				"uuid": "00000000-0000-0000-0000-000000000000",
			},
		},
		{
			Protocol: "vmess", Name: "vmess-custom-aid", Host: "vm1.example.com", Port: 443,
			Params: map[string]string{
				"uuid":    "11111111-1111-1111-1111-111111111111",
				"alterId": "64",
			},
		},
	}

	out, err := Render(nodes, model.OutputFormatClash)
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}

	// 1. alterId: 0 必须显式输出，防止 Mihomo/Clash 报 "has unset fields: alterId"
	if !strings.Contains(out.Content, "alterId: 0") {
		t.Errorf("Clash 输出应包含 'alterId: 0'，实际内容:\n%s", out.Content)
	}
	// 2. 自定义 alterId 必须正确保留
	if !strings.Contains(out.Content, "alterId: 64") {
		t.Errorf("Clash 输出应包含 'alterId: 64'，实际内容:\n%s", out.Content)
	}
	// 3. cipher: auto 必须存在
	if !strings.Contains(out.Content, "cipher: auto") {
		t.Errorf("Clash 输出应包含 'cipher: auto'，实际内容:\n%s", out.Content)
	}
}

func TestClashH2OptsPathIsStringAndHostIsList(t *testing.T) {
	node := model.ProxyNode{
		Protocol: "vless",
		Name:     "vless-h2-node",
		Host:     "h2.example.com",
		Port:     443,
		Params: map[string]string{
			"uuid":     "11111111-2222-3333-4444-555555555555",
			"type":     "h2",
			"path":     "/h2path",
			"host":     "h2host.example.com",
			"security": "tls",
		},
	}

	out, err := Render([]model.ProxyNode{node}, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}

	// 1. h2-opts.path 必须是 string (path: /h2path)，绝不能是列表 (path: \n - /h2path)
	//    否则 Mihomo/Clash 会抛出：'h2-opts.path' expected type 'string', got unconvertible type '[]interface {}'
	if !strings.Contains(out.Content, "h2-opts:") {
		t.Fatalf("Clash Meta 输出应包含 'h2-opts:'，实际内容:\n%s", out.Content)
	}
	if !strings.Contains(out.Content, "path: /h2path") {
		t.Errorf("h2-opts.path 必须是标量字符串 'path: /h2path'，实际内容:\n%s", out.Content)
	}
	// 2. host 必须是列表
	if !strings.Contains(out.Content, "host:\n        - h2host.example.com") {
		t.Errorf("h2-opts.host 必须是列表，实际内容:\n%s", out.Content)
	}

	// 3. 验证回解析 ParseClashYAML 能够完整正确解析
	reparsed, err := ParseClashYAML(out.Content)
	if err != nil {
		t.Fatalf("回解析生成的 Clash YAML 失败: %v", err)
	}
	if len(reparsed) != 1 {
		t.Fatalf("回解析节点数错误: %d", len(reparsed))
	}
	if reparsed[0].Params["path"] != "/h2path" {
		t.Errorf("回解析 path 错误: %q", reparsed[0].Params["path"])
	}
	if reparsed[0].Params["host"] != "h2host.example.com" {
		t.Errorf("回解析 host 错误: %q", reparsed[0].Params["host"])
	}
}

func TestClashHTTPOptsPathIsList(t *testing.T) {
	node := model.ProxyNode{
		Protocol: "vmess",
		Name:     "vmess-http-node",
		Host:     "http.example.com",
		Port:     443,
		Params: map[string]string{
			"uuid":     "11111111-2222-3333-4444-555555555555",
			"type":     "http",
			"path":     "/httppath",
			"host":     "httphost.example.com",
			"security": "tls",
		},
	}

	out, err := Render([]model.ProxyNode{node}, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}

	// 1. http-opts.path 必须是列表
	if !strings.Contains(out.Content, "http-opts:") {
		t.Fatalf("Clash Meta 输出应包含 'http-opts:'，实际内容:\n%s", out.Content)
	}
	if !strings.Contains(out.Content, "path:\n        - /httppath") {
		t.Errorf("http-opts.path 必须是列表，实际内容:\n%s", out.Content)
	}

	// 2. 验证回解析 ParseClashYAML 能够完整正确解析
	reparsed, err := ParseClashYAML(out.Content)
	if err != nil {
		t.Fatalf("回解析生成的 Clash YAML 失败: %v", err)
	}
	if len(reparsed) != 1 {
		t.Fatalf("回解析节点数错误: %d", len(reparsed))
	}
	if reparsed[0].Params["path"] != "/httppath" {
		t.Errorf("回解析 path 错误: %q", reparsed[0].Params["path"])
	}
	if reparsed[0].Params["host"] != "httphost.example.com" {
		t.Errorf("回解析 host 错误: %q", reparsed[0].Params["host"])
	}
}

func TestRenderShadowsocksPlugins(t *testing.T) {
	nodes := []model.ProxyNode{
		{
			Protocol: "ss",
			Name:     "SS-OBFS-Full",
			Host:     "118.163.198.43",
			Port:     2377,
			Params: map[string]string{
				"method":      "aes-128-gcm",
				"password":    "testpass",
				"plugin":      "obfs-local;obfs=tls;obfs-host=bing.com",
				"plugin_name": "obfs",
				"plugin_mode": "tls",
				"plugin_host": "bing.com",
			},
		},
		{
			Protocol: "ss",
			Name:     "SS-OBFS-Bare",
			Host:     "118.163.198.43",
			Port:     2377,
			Params: map[string]string{
				"method":   "aes-128-gcm",
				"password": "testpass",
				"plugin":   "obfs", // 模拟历史残留或上游仅声明 plugin: obfs 的异常节点
			},
		},
		{
			Protocol: "ss",
			Name:     "SS-V2Ray-Plugin",
			Host:     "ss-v2.example.com",
			Port:     443,
			Params: map[string]string{
				"method":      "aes-128-gcm",
				"password":    "testpass",
				"plugin_name": "v2ray-plugin",
				"plugin_mode": "websocket",
				"plugin_host": "ss-v2.example.com",
				"plugin_path": "/ws",
				"plugin_tls":  "true",
			},
		},
	}

	// 1. Clash 格式渲染
	clashOut, err := Render(nodes, model.OutputFormatClash)
	if err != nil {
		t.Fatalf("Render Clash failed: %v", err)
	}

	// 验证 YAML 文本结构
	if !strings.Contains(clashOut.Content, "plugin: obfs") {
		t.Errorf("Clash 输出应包含 plugin: obfs:\n%s", clashOut.Content)
	}
	if !strings.Contains(clashOut.Content, "mode: tls") {
		t.Errorf("Clash 输出应包含 mode: tls:\n%s", clashOut.Content)
	}
	if !strings.Contains(clashOut.Content, "tls: true") {
		t.Errorf("v2ray-plugin 的 tls 应渲染为布尔字面量 tls: true:\n%s", clashOut.Content)
	}

	// 2. 模拟 Clash / OpenClash 内核加载与严格校验逻辑
	var clashDoc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal([]byte(clashOut.Content), &clashDoc); err != nil {
		t.Fatalf("Clash YAML 解析失败: %v", err)
	}
	if len(clashDoc.Proxies) != 3 {
		t.Fatalf("解析得到的代理数不正确: %d", len(clashDoc.Proxies))
	}

	for i, proxy := range clashDoc.Proxies {
		plugin, _ := proxy["plugin"].(string)
		if plugin == "obfs" || plugin == "obfs-local" || plugin == "simple-obfs" {
			opts, ok := proxy["plugin-opts"].(map[string]any)
			if !ok {
				t.Fatalf("proxy %d: 缺少 plugin-opts，将导致 OpenClash 启动崩溃: %+v", i, proxy)
			}
			mode, ok := opts["mode"].(string)
			if !ok || (mode != "tls" && mode != "http") {
				t.Fatalf("proxy %d: obfs mode error: %s (OpenClash 报错根因断言)", i, mode)
			}
		}
	}

	// 3. sing-box 渲染
	sbOut, err := Render(nodes, model.OutputFormatSingbox)
	if err != nil {
		t.Fatalf("Render sing-box failed: %v", err)
	}
	if !strings.Contains(sbOut.Content, `"plugin": "obfs-local"`) {
		t.Errorf("sing-box 应包含 obfs-local 插件: %s", sbOut.Content)
	}
	if !strings.Contains(sbOut.Content, `"plugin_opts": "obfs=tls;obfs-host=bing.com"`) {
		t.Errorf("sing-box 应包含完整的 plugin_opts: %s", sbOut.Content)
	}

	// 4. v2ray 订阅（SIP003 URI 链接）
	v2Out, err := Render(nodes, model.OutputFormatV2ray)
	if err != nil {
		t.Fatalf("Render v2ray failed: %v", err)
	}
	v2Dec, err := base64.StdEncoding.DecodeString(v2Out.Content)
	if err != nil {
		t.Fatalf("解码 v2ray 订阅失败: %v", err)
	}
	uriStr := string(v2Dec)
	if !strings.Contains(uriStr, "plugin=obfs-local%3Bobfs%3Dtls") {
		t.Errorf("v2ray 输出应包含 URL 编码的标准 SIP003 插件参数: %s", uriStr)
	}
}

func TestRenderAnyTLSAndHysteria2PortHopping(t *testing.T) {
	hyURI := "hysteria2://hysecret@203.0.113.5:8443?sni=node.example.com&alpn=h3&insecure=1&mport=20000-30000#US-Hy2"
	anyURI := "anytls://anysecret@203.0.113.5:9443?sni=node.example.com&insecure=1#US-AnyTLS"

	n1, err := ParseURI(hyURI)
	if err != nil {
		t.Fatalf("ParseURI hy2 failed: %v", err)
	}
	n2, err := ParseURI(anyURI)
	if err != nil {
		t.Fatalf("ParseURI anytls failed: %v", err)
	}
	nodes := []model.ProxyNode{n1, n2}

	clashMeta, err := Render(nodes, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("Render ClashMeta failed: %v", err)
	}
	if !strings.Contains(clashMeta.Content, "ports: 20000-30000") {
		t.Errorf("expected ClashMeta hysteria2 ports field, got:\n%s", clashMeta.Content)
	}
	if !strings.Contains(clashMeta.Content, "type: anytls") || !strings.Contains(clashMeta.Content, "sni: node.example.com") {
		t.Errorf("expected ClashMeta anytls with sni, got:\n%s", clashMeta.Content)
	}

	sbOut, err := Render(nodes, model.OutputFormatSingbox)
	if err != nil {
		t.Fatalf("Render sing-box failed: %v", err)
	}
	if !strings.Contains(sbOut.Content, `"20000:30000"`) || !strings.Contains(sbOut.Content, `"hop_interval": "30s"`) {
		t.Errorf("expected sing-box hysteria2 server_ports and hop_interval, got:\n%s", sbOut.Content)
	}
	if !strings.Contains(sbOut.Content, `"type": "anytls"`) {
		t.Errorf("expected sing-box anytls outbound, got:\n%s", sbOut.Content)
	}
}
