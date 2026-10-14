package subscriber

import (
	"encoding/base64"
	"strings"
	"testing"

	"qy-xray/internal/model"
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
	if out.ContentType != "application/yaml" {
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
		{model.OutputFormatClash, "application/yaml", "yaml"},
		{model.OutputFormatClashMeta, "application/yaml", "yaml"},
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
