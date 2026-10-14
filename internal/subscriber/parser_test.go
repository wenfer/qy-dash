package subscriber

import (
	"encoding/base64"
	"testing"
)

func TestDetectFormat(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"clash", "proxies:\n  - name: a\n    type: vless\n", FormatClash},
		{"singbox", `{"outbounds":[{"type":"vless"}]}`, FormatSingbox},
		{"v2ray base64", "dmxlc3M6Ly91dWlkQGhvc3Q6NDQzI05vZGU=", FormatV2ray},
		{"plain", "vless://uuid@host:443#Node\n", FormatPlain},
		{"empty", "", FormatPlain},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := DetectFormat(c.content); got != c.want {
				t.Fatalf("DetectFormat = %q, want %q", got, c.want)
			}
		})
	}
}

func TestParseVlessURI(t *testing.T) {
	raw := "vless://a8098c1a-f86e-11da-bd1a-00112444be1e@hk01.example.com:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=itunes.apple.com&fp=chrome&pbk=pubkey123&sid=ab12&type=tcp#%F0%9F%87%AD%F0%9F%87%B0%20%E9%A6%99%E6%B8%AF%2001"
	node, err := ParseURI(raw)
	if err != nil {
		t.Fatalf("解析 vless 失败: %v", err)
	}
	if node.Protocol != "vless" {
		t.Fatalf("protocol = %q", node.Protocol)
	}
	if node.Host != "hk01.example.com" || node.Port != 443 {
		t.Fatalf("host:port 解析错误: %s:%d", node.Host, node.Port)
	}
	if node.Name != "🇭🇰 香港 01" {
		t.Fatalf("name 解码错误: %q", node.Name)
	}
	want := map[string]string{
		"uuid":       "a8098c1a-f86e-11da-bd1a-00112444be1e",
		"encryption": "none",
		"flow":       "xtls-rprx-vision",
		"security":   "reality",
		"sni":        "itunes.apple.com",
		"fp":         "chrome",
		"pbk":        "pubkey123",
		"sid":        "ab12",
		"type":       "tcp",
	}
	for k, v := range want {
		if node.Params[k] != v {
			t.Fatalf("param %s = %q, want %q", k, node.Params[k], v)
		}
	}
}

func TestParseVmessURI(t *testing.T) {
	// vmess://base64({"v":"2","ps":"日本节点","add":"jp.example.com","port":"80","id":"uuid-1","scy":"auto","net":"ws","host":"cdn.example.com","path":"/ray","tls":"tls","sni":"jp.example.com"})
	b64 := "eyJ2IjoiMiIsInBzIjoi5pel5pys6IqC54K5IiwiYWRkIjoianAuZXhhbXBsZS5jb20iLCJwb3J0IjoiODAiLCJpZCI6InV1aWQtMSIsInNjeSI6ImF1dG8iLCJuZXQiOiJ3cyIsImhvc3QiOiJjZG4uZXhhbXBsZS5jb20iLCJwYXRoIjoiL3JheSIsInRscyI6InRscyIsInNuaSI6ImpwLmV4YW1wbGUuY29tIn0="
	node, err := ParseURI("vmess://" + b64)
	if err != nil {
		t.Fatalf("解析 vmess 失败: %v", err)
	}
	if node.Protocol != "vmess" || node.Name != "日本节点" {
		t.Fatalf("vmess 基础字段错误: %+v", node)
	}
	if node.Host != "jp.example.com" || node.Port != 80 {
		t.Fatalf("vmess host:port 错误: %s:%d", node.Host, node.Port)
	}
	if node.Params["uuid"] != "uuid-1" || node.Params["type"] != "ws" {
		t.Fatalf("vmess 参数错误: %+v", node.Params)
	}
	if node.Params["path"] != "/ray" || node.Params["host"] != "cdn.example.com" {
		t.Fatalf("vmess ws 参数错误: %+v", node.Params)
	}
	if node.Params["security"] != "tls" || node.Params["sni"] != "jp.example.com" {
		t.Fatalf("vmess tls 参数错误: %+v", node.Params)
	}
}

func TestParseTrojanURI(t *testing.T) {
	raw := "trojan://password123@trojan.example.com:8443?sni=cdn.example.com&type=ws&path=%2Ftrojan&allowInsecure=1#%E7%BE%8E%E5%9B%BD%2003"
	node, err := ParseURI(raw)
	if err != nil {
		t.Fatalf("解析 trojan 失败: %v", err)
	}
	if node.Protocol != "trojan" || node.Host != "trojan.example.com" || node.Port != 8443 {
		t.Fatalf("trojan 基础字段错误: %+v", node)
	}
	if node.Params["password"] != "password123" || node.Params["sni"] != "cdn.example.com" {
		t.Fatalf("trojan 参数错误: %+v", node.Params)
	}
	if node.Params["type"] != "ws" || node.Params["path"] != "/trojan" || node.Params["allowinsecure"] != "1" {
		t.Fatalf("trojan ws 参数错误: %+v", node.Params)
	}
	if node.Name != "美国 03" {
		t.Fatalf("trojan name 解码错误: %q", node.Name)
	}
}

func TestParseSSSIP002(t *testing.T) {
	// base64("aes-256-gcm:mypassword") = YWVzLTI1Ni1nY206bXlwYXNzd29yZA==
	raw := "ss://YWVzLTI1Ni1nY206bXlwYXNzd29yZA==@ss.example.com:8388#SS%20Node"
	node, err := ParseURI(raw)
	if err != nil {
		t.Fatalf("解析 ss SIP002 失败: %v", err)
	}
	if node.Protocol != "ss" || node.Host != "ss.example.com" || node.Port != 8388 {
		t.Fatalf("ss 基础字段错误: %+v", node)
	}
	if node.Params["method"] != "aes-256-gcm" || node.Params["password"] != "mypassword" {
		t.Fatalf("ss 参数错误: %+v", node.Params)
	}
	if node.Name != "SS Node" {
		t.Fatalf("ss name 解码错误: %q", node.Name)
	}
}

func TestParseSSLegacy(t *testing.T) {
	// legacy: base64("aes-128-gcm:pass@legacy.example.com:9443")
	// 预先计算该串的 base64
	const b64 = "YWVzLTEyOC1nY206cGFzc0BsZWdhY3kuZXhhbXBsZS5jb206OTQ0Mw=="
	node, err := ParseURI("ss://" + b64 + "#Legacy")
	if err != nil {
		t.Fatalf("解析 ss legacy 失败: %v", err)
	}
	if node.Host != "legacy.example.com" || node.Port != 9443 {
		t.Fatalf("ss legacy host:port 错误: %s:%d", node.Host, node.Port)
	}
	if node.Params["method"] != "aes-128-gcm" || node.Params["password"] != "pass" {
		t.Fatalf("ss legacy 参数错误: %+v", node.Params)
	}
}

func TestParseHysteria2URI(t *testing.T) {
	raw := "hysteria2://password456@hy2.example.com:443?sni=hy2.example.com&insecure=1#HY2"
	node, err := ParseURI(raw)
	if err != nil {
		t.Fatalf("解析 hysteria2 失败: %v", err)
	}
	if node.Protocol != "hysteria2" || node.Host != "hy2.example.com" || node.Port != 443 {
		t.Fatalf("hysteria2 基础字段错误: %+v", node)
	}
	if node.Params["password"] != "password456" || node.Params["insecure"] != "1" {
		t.Fatalf("hysteria2 参数错误: %+v", node.Params)
	}
}

func TestParseIPv6URI(t *testing.T) {
	raw := "vless://uuid-6@[2001:db8::1]:443?security=tls#IPv6Node"
	node, err := ParseURI(raw)
	if err != nil {
		t.Fatalf("解析 IPv6 vless 失败: %v", err)
	}
	if node.Host != "2001:db8::1" {
		t.Fatalf("IPv6 host 应去括号存储: %q", node.Host)
	}
	if hostPortStr(node.Host, node.Port) != "[2001:db8::1]:443" {
		t.Fatalf("IPv6 渲染应加方括号: %q", hostPortStr(node.Host, node.Port))
	}
}

func TestParseUnknownProtocolPassthrough(t *testing.T) {
	raw := "anytls://password@anytls.example.com:443#AnyTLS"
	nodes, err := ParsePlainLines(raw + "\n")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("应有 1 个透传节点, got %d", len(nodes))
	}
	if nodes[0].RawLink != raw {
		t.Fatalf("RawLink 透传失败: %q", nodes[0].RawLink)
	}
	if nodes[0].Name != "AnyTLS" {
		t.Fatalf("透传节点 name 解析失败: %q", nodes[0].Name)
	}
}

func TestParsePlainLinesSkipsJunk(t *testing.T) {
	content := "# 注释行\n\nvless://uuid@a.com:443#A\nnot a uri line\nvmess://invalid-base64!!!\n"
	nodes, err := ParsePlainLines(content)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("应只解析出 1 个有效节点, got %d: %+v", len(nodes), nodes)
	}
	if nodes[0].Name != "A" {
		t.Fatalf("节点 name 错误: %q", nodes[0].Name)
	}
}

func TestDecodeBase64Tolerant(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantOK  bool
		wantHas string
	}{
		{"标准带 padding", "dmxlc3M6Ly9hLmNvbTo0NDM=", true, "vless://a.com:443"},
		{"缺 padding", "dmxlc3M6Ly9hLmNvbTo0NDM", true, "vless://a.com:443"},
		{"URL-safe 字符集", "dmxlc3M6Ly9hLmNvbTo0NDM-", true, "vless://a.com:443"},
		{"内部换行", "dmxlc3M6Ly9hLmNvb\nTo0NDM=", true, "vless://a.com:443"},
		{"首尾空白", "  dmxlc3M6Ly9hLmNvbTo0NDM=  ", true, "vless://a.com:443"},
		{"vmess JSON 负载", "eyJ2IjoiMiJ9", true, `{"v":"2"}`},
		{"非 base64", "这不是base64!!!", false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			decoded, ok := decodeBase64Tolerant(c.input)
			if ok != c.wantOK {
				t.Fatalf("decodeBase64Tolerant ok = %v, want %v (decoded=%q)", ok, c.wantOK, decoded)
			}
			if ok && !contains(decoded, c.wantHas) {
				t.Fatalf("decoded = %q, want contains %q", decoded, c.wantHas)
			}
		})
	}
}

// TestDetectFormatRejectsNonSubscriptionBase64 验证「base64 可解码但非订阅内容」不会被误判为 v2ray。
func TestDetectFormatRejectsNonSubscriptionBase64(t *testing.T) {
	if got := DetectFormat("aGVsbG8gd29ybGQ="); got != FormatPlain {
		t.Fatalf("普通 base64 文本应判为 plain, got %q", got)
	}
	if got := DetectFormat(base64Encode("hello world")); got != FormatPlain {
		t.Fatalf("base64 的非订阅内容应判为 plain, got %q", got)
	}
	if got := DetectFormat(base64Encode("vless://u@a.com:443#A")); got != FormatV2ray {
		t.Fatalf("base64 的订阅内容应判为 v2ray, got %q", got)
	}
}

func TestParseV2rayBase64FullChain(t *testing.T) {
	// 两行订阅的 base64（缺 padding 形态）
	plain := "vless://u1@a.com:443#A\ntrojan://pw@b.com:8443#B"
	b64 := base64Encode(plain)
	nodes, err := ParseContent(b64)
	if err != nil {
		t.Fatalf("解析 base64 订阅失败: %v", err)
	}
	if len(nodes) != 2 {
		t.Fatalf("应有 2 个节点, got %d", len(nodes))
	}
	if nodes[0].Protocol != "vless" || nodes[1].Protocol != "trojan" {
		t.Fatalf("节点顺序/协议错误: %+v", nodes)
	}
}

func TestParseClashYAML(t *testing.T) {
	content := `
proxies:
  - name: "🇭🇰 香港 01 | VLESS"
    type: vless
    server: hk01.example.com
    port: 443
    uuid: "a8098c1a-f86e-11da-bd1a-00112444be1e"
    network: tcp
    tls: true
    servername: itunes.apple.com
    flow: xtls-rprx-vision
    client-fingerprint: chrome
    reality-opts:
      public-key: "pubkey123"
      short-id: "ab12"
  - name: "WS 节点"
    type: vmess
    server: ws.example.com
    port: 80
    uuid: "uuid-ws"
    network: ws
    ws-opts:
      path: "/ray"
      headers:
        Host: "cdn.example.com"
  - name: "SS 节点"
    type: ss
    server: ss.example.com
    port: 8388
    cipher: aes-256-gcm
    password: "mypassword"
  - name: "HY2 节点"
    type: hysteria2
    server: hy2.example.com
    port: 443
    password: "pw-hy2"
    sni: hy2.example.com
    skip-cert-verify: true
proxy-groups:
  - name: "🚀 节点选择"
    type: select
`
	nodes, err := ParseClashYAML(content)
	if err != nil {
		t.Fatalf("解析 Clash YAML 失败: %v", err)
	}
	if len(nodes) != 4 {
		t.Fatalf("应有 4 个节点, got %d: %+v", len(nodes), nodes)
	}

	vless := nodes[0]
	if vless.Protocol != "vless" || vless.Host != "hk01.example.com" || vless.Port != 443 {
		t.Fatalf("clash vless 基础字段错误: %+v", vless)
	}
	if vless.Params["uuid"] != "a8098c1a-f86e-11da-bd1a-00112444be1e" {
		t.Fatalf("clash vless uuid 错误: %+v", vless.Params)
	}
	if vless.Params["security"] != "reality" || vless.Params["pbk"] != "pubkey123" || vless.Params["sid"] != "ab12" {
		t.Fatalf("clash vless reality 参数错误: %+v", vless.Params)
	}
	if vless.Params["fp"] != "chrome" || vless.Params["flow"] != "xtls-rprx-vision" {
		t.Fatalf("clash vless fp/flow 错误: %+v", vless.Params)
	}

	ws := nodes[1]
	if ws.Params["type"] != "ws" || ws.Params["path"] != "/ray" || ws.Params["host"] != "cdn.example.com" {
		t.Fatalf("clash ws-opts 解析错误: %+v", ws.Params)
	}

	ss := nodes[2]
	if ss.Params["method"] != "aes-256-gcm" || ss.Params["password"] != "mypassword" {
		t.Fatalf("clash ss 解析错误: %+v", ss.Params)
	}

	hy2 := nodes[3]
	if hy2.Params["password"] != "pw-hy2" || hy2.Params["allow_insecure"] != "1" {
		t.Fatalf("clash hysteria2 解析错误: %+v", hy2.Params)
	}
}

func TestParseSingboxJSON(t *testing.T) {
	content := `{
  "outbounds": [
    {
      "type": "vless",
      "tag": "🇯🇵 日本 01",
      "server": "jp01.example.com",
      "server_port": 443,
      "uuid": "uuid-sb",
      "flow": "xtls-rprx-vision",
      "tls": {
        "enabled": true,
        "server_name": "itunes.apple.com",
        "utls": {"fingerprint": "chrome"},
        "reality": {"public_key": "pbk-sb", "short_id": "sid-sb"}
      },
      "transport": {
        "type": "grpc",
        "service_name": "grpc-svc"
      }
    },
    {
      "type": "trojan",
      "tag": "trojan-01",
      "server": "tj.example.com",
      "server_port": 8443,
      "password": "pw-tj",
      "tls": {"enabled": true, "server_name": "tj.example.com"}
    }
  ]
}`
	nodes, err := ParseSingboxJSON(content)
	if err != nil {
		t.Fatalf("解析 sing-box JSON 失败: %v", err)
	}
	if len(nodes) != 2 {
		t.Fatalf("应有 2 个节点, got %d", len(nodes))
	}

	vless := nodes[0]
	if vless.Name != "🇯🇵 日本 01" || vless.Host != "jp01.example.com" || vless.Port != 443 {
		t.Fatalf("singbox vless 基础字段错误: %+v", vless)
	}
	if vless.Params["uuid"] != "uuid-sb" || vless.Params["flow"] != "xtls-rprx-vision" {
		t.Fatalf("singbox vless 用户字段错误: %+v", vless.Params)
	}
	if vless.Params["security"] != "reality" || vless.Params["pbk"] != "pbk-sb" || vless.Params["sid"] != "sid-sb" {
		t.Fatalf("singbox vless reality 参数错误: %+v", vless.Params)
	}
	if vless.Params["type"] != "grpc" || vless.Params["grpc_service_name"] != "grpc-svc" {
		t.Fatalf("singbox vless transport 参数错误: %+v", vless.Params)
	}

	trojan := nodes[1]
	if trojan.Params["password"] != "pw-tj" || trojan.Params["sni"] != "tj.example.com" {
		t.Fatalf("singbox trojan 参数错误: %+v", trojan.Params)
	}
}

func TestParseContentAutoDetect(t *testing.T) {
	// auto 嗅探各格式
	if nodes, err := ParseContent("proxies:\n  - name: x\n    type: trojan\n    server: a.com\n    port: 443\n    password: p\n"); err != nil || len(nodes) != 1 {
		t.Fatalf("clash 自动嗅探失败: %v %+v", err, nodes)
	}
	if nodes, err := ParseContent(`{"outbounds":[{"type":"trojan","server":"a.com","server_port":443,"password":"p"}]}`); err != nil || len(nodes) != 1 {
		t.Fatalf("singbox 自动嗅探失败: %v %+v", err, nodes)
	}
	if nodes, err := ParseContent(base64Encode("trojan://p@a.com:443#T")); err != nil || len(nodes) != 1 {
		t.Fatalf("v2ray 自动嗅探失败: %v %+v", err, nodes)
	}
	if nodes, err := ParseContent("trojan://p@a.com:443#T"); err != nil || len(nodes) != 1 {
		t.Fatalf("plain 自动嗅探失败: %v %+v", err, nodes)
	}
}

func TestParseEmptyContent(t *testing.T) {
	nodes, err := ParseContent("")
	if err != nil {
		t.Fatalf("空内容不应报错: %v", err)
	}
	if len(nodes) != 0 {
		t.Fatalf("空内容应返回 0 节点, got %d", len(nodes))
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func base64Encode(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(s))
}
