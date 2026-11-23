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

func TestParseURIRawFragmentWithPercent(t *testing.T) {
	// 节点名含百分号等无法 QueryUnescape 的非标准转义字符，不得丢失名称回退为空
	raw := "vless://a8098c1a-f86e-11da-bd1a-00112444be1e@hk01.example.com:443?type=tcp#🇭🇰 香港 01 - 50% 流量 [BGP集群]"
	node, err := ParseURI(raw)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if node.Name != "🇭🇰 香港 01 - 50% 流量 [BGP集群]" {
		t.Fatalf("含百分号的中文节点名称解析丢失: %q", node.Name)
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

func TestParseHTTPURI(t *testing.T) {
	// 1. 带认证 http
	raw1 := "http://user1:pass1@proxy.example.com:8080#测试HTTP"
	n1, err := ParseURI(raw1)
	if err != nil {
		t.Fatalf("解析 HTTP 失败: %v", err)
	}
	if n1.Protocol != "http" || n1.Host != "proxy.example.com" || n1.Port != 8080 || n1.Name != "测试HTTP" {
		t.Fatalf("HTTP 基础字段错误: %+v", n1)
	}
	if n1.Params["username"] != "user1" || n1.Params["password"] != "pass1" {
		t.Fatalf("HTTP 认证字段错误: %+v", n1.Params)
	}

	// 2. 无认证 https
	raw2 := "https://tls-proxy.example.com:8443?sni=sni.example.com&allowInsecure=1#测试HTTPS"
	n2, err := ParseURI(raw2)
	if err != nil {
		t.Fatalf("解析 HTTPS 失败: %v", err)
	}
	if n2.Protocol != "http" || n2.Host != "tls-proxy.example.com" || n2.Port != 8443 || n2.Name != "测试HTTPS" {
		t.Fatalf("HTTPS 基础字段错误: %+v", n2)
	}
	if n2.Params["security"] != "tls" || n2.Params["sni"] != "sni.example.com" || n2.Params["allowinsecure"] != "1" {
		t.Fatalf("HTTPS 参数错误: %+v", n2.Params)
	}

	// 3. Clash YAML http
	clashYAML := `
proxies:
  - name: "Clash HTTP Node"
    type: http
    server: clash-http.example.com
    port: 3128
    username: myuser
    password: mypassword
    tls: true
    skip-cert-verify: true
`
	clashNodes, err := ParseContent(clashYAML)
	if err != nil || len(clashNodes) != 1 {
		t.Fatalf("解析 Clash HTTP 失败 (err=%v, len=%d)", err, len(clashNodes))
	}
	if clashNodes[0].Protocol != "http" || clashNodes[0].Params["username"] != "myuser" || clashNodes[0].Params["security"] != "tls" {
		t.Fatalf("Clash HTTP 解析结果错误: %+v", clashNodes[0])
	}

	// 4. Sing-box JSON http
	sbJSON := `{
		"outbounds": [
			{
				"type": "http",
				"tag": "Singbox HTTP Node",
				"server": "sb-http.example.com",
				"server_port": 8888,
				"username": "sbuser",
				"password": "sbpassword",
				"tls": {
					"enabled": true,
					"server_name": "sb.example.com"
				}
			}
		]
	}`
	sbNodes, err := ParseContent(sbJSON)
	if err != nil || len(sbNodes) != 1 {
		t.Fatalf("解析 Singbox HTTP 失败 (err=%v, len=%d)", err, len(sbNodes))
	}
	if sbNodes[0].Protocol != "http" || sbNodes[0].Params["username"] != "sbuser" || sbNodes[0].Params["security"] != "tls" {
		t.Fatalf("Singbox HTTP 解析结果错误: %+v", sbNodes[0])
	}
}

func TestParseAnyTLSAndSocksAndShadowsocks(t *testing.T) {
	// 1. AnyTLS URI
	anyURI := "anytls://mypassword@anytls.example.com:443?sni=anytls.example.com#测试AnyTLS"
	anyNode, err := ParseURI(anyURI)
	if err != nil {
		t.Fatalf("解析 AnyTLS 失败: %v", err)
	}
	if anyNode.Protocol != "anytls" || anyNode.Params["password"] != "mypassword" || anyNode.Params["sni"] != "anytls.example.com" {
		t.Fatalf("AnyTLS 解析错误: %+v", anyNode)
	}

	// 2. Socks5 URI
	socksURI := "socks5://suser:spass@socks.example.com:1080#测试Socks5"
	socksNode, err := ParseURI(socksURI)
	if err != nil {
		t.Fatalf("解析 Socks5 失败: %v", err)
	}
	if socksNode.Protocol != "socks5" || socksNode.Params["username"] != "suser" || socksNode.Params["password"] != "spass" {
		t.Fatalf("Socks5 解析错误: %+v", socksNode)
	}

	// 3. Clash YAML (含 shadowsocks, anytls, socks5, tuic)
	clashMulti := `
proxies:
  - name: "SS Node"
    type: shadowsocks
    server: ss.example.com
    port: 8388
    cipher: aes-128-gcm
    password: sspw
  - name: "AnyTLS Node"
    type: anytls
    server: any.example.com
    port: 443
    password: anypw
    sni: any.example.com
  - name: "Socks Node"
    type: socks5
    server: socks.example.com
    port: 1080
    username: skuser
    password: skpass
  - name: "TUIC Node"
    type: tuic
    server: tuic.example.com
    port: 8443
    uuid: tuic-uuid
    password: tuic-pass
    congestion-controller: bbr
`
	nodes, err := ParseContent(clashMulti)
	if err != nil || len(nodes) != 4 {
		t.Fatalf("解析 Clash 多协议失败 (err=%v, len=%d)", err, len(nodes))
	}
	// shadowsocks 规约到 ss
	if nodes[0].Protocol != "ss" || nodes[0].Params["method"] != "aes-128-gcm" || nodes[0].Params["password"] != "sspw" {
		t.Errorf("Clash shadowsocks 别名映射错误: %+v", nodes[0])
	}
	if nodes[1].Protocol != "anytls" || nodes[1].Params["password"] != "anypw" {
		t.Errorf("Clash anytls 映射错误: %+v", nodes[1])
	}
	if nodes[2].Protocol != "socks" || nodes[2].Params["username"] != "skuser" {
		t.Errorf("Clash socks5 映射错误: %+v", nodes[2])
	}
	if nodes[3].Protocol != "tuic" || nodes[3].Params["uuid"] != "tuic-uuid" || nodes[3].Params["congestion_control"] != "bbr" {
		t.Errorf("Clash tuic 映射错误: %+v", nodes[3])
	}
}

func TestDialerProxyParsingAndCompatibility(t *testing.T) {
	// 1. Clash YAML 中包含 dialer-proxy
	clashYaml := `
proxies:
  - name: "香港前置"
    type: ss
    server: 1.1.1.1
    port: 8388
    cipher: aes-128-gcm
    password: pass
  - name: "美国落地"
    type: vless
    server: 2.2.2.2
    port: 443
    uuid: test-uuid
    dialer-proxy: "香港前置"
`
	nodes, err := ParseContent(clashYaml)
	if err != nil {
		t.Fatalf("ParseContent 失败: %v", err)
	}
	if len(nodes) != 2 {
		t.Fatalf("节点数量不符: %d", len(nodes))
	}
	if nodes[1].DialerProxy != "香港前置" {
		t.Errorf("节点 DialerProxy 应为 香港前置，实际为: %s", nodes[1].DialerProxy)
	}

	// 2. Sing-box JSON 中包含 detour
	singboxJSON := `
{
  "outbounds": [
    {
      "type": "vless",
      "tag": "落地节点",
      "server": "3.3.3.3",
      "server_port": 443,
      "uuid": "test-uuid-sb",
      "detour": "香港前置"
    }
  ]
}
`
	sbNodes, err := ParseContent(singboxJSON)
	if err != nil {
		t.Fatalf("ParseContent 失败: %v", err)
	}
	if len(sbNodes) != 1 {
		t.Fatalf("Singbox 节点数量不符: %d", len(sbNodes))
	}
	if sbNodes[0].DialerProxy != "香港前置" {
		t.Errorf("Singbox 节点 DialerProxy 应为 香港前置，实际为: %s", sbNodes[0].DialerProxy)
	}

	// 3. URI 携带 dialer_proxy
	uri := "vless://test-uuid@4.4.4.4:443?security=none&dialer_proxy=%E9%A6%99%E6%B8%AF%E5%89%8D%E7%BD%AE#%E6%B5%B7%E5%A4%96%E8%90%BD%E5%9C%B0"
	uriNode, err := ParseURI(uri)
	if err != nil {
		t.Fatalf("ParseURI 失败: %v", err)
	}
	if uriNode.DialerProxy != "香港前置" {
		t.Errorf("URI 节点 DialerProxy 应为 香港前置，实际为: %s", uriNode.DialerProxy)
	}
	// 4. Clash YAML 中自带 "前置-机场"，应自动归一化为 "前置节点"
	airportYaml := `
proxies:
  - name: "机场落地节点"
    type: vless
    server: 5.5.5.5
    port: 443
    uuid: test-uuid-airport
    dialer-proxy: "前置-机场"
`
	apNodes, err := ParseContent(airportYaml)
	if err != nil {
		t.Fatalf("ParseContent 失败: %v", err)
	}
	if len(apNodes) != 1 {
		t.Fatalf("节点数量不符: %d", len(apNodes))
	}
	if apNodes[0].DialerProxy != "前置节点" {
		t.Errorf("节点 DialerProxy 应被归一化为 前置节点，实际为: %s", apNodes[0].DialerProxy)
	}

	// 5. Singbox JSON 中自带 "前置-机场"，应自动归一化为 "前置节点"
	airportJSON := `
{
  "outbounds": [
    {
      "type": "vless",
      "tag": "机场落地节点SB",
      "server": "6.6.6.6",
      "server_port": 443,
      "uuid": "test-uuid-sb-airport",
      "detour": "前置-机场"
    }
  ]
}
`
	sbApNodes, err := ParseContent(airportJSON)
	if err != nil {
		t.Fatalf("ParseContent 失败: %v", err)
	}
	if len(sbApNodes) != 1 {
		t.Fatalf("Singbox 节点数量不符: %d", len(sbApNodes))
	}
	if sbApNodes[0].DialerProxy != "前置节点" {
		t.Errorf("Singbox 节点 DialerProxy 应被归一化为 前置节点，实际为: %s", sbApNodes[0].DialerProxy)
	}
}

func base64Encode(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(s))
}

func TestParseShadowsocksPlugins(t *testing.T) {
	// 1. Clash YAML 完整 obfs plugin-opts
	clashYaml := `
proxies:
  - name: "SS-OBFS"
    type: ss
    server: 118.163.198.43
    port: 2377
    cipher: aes-128-gcm
    password: testpassword
    plugin: obfs
    plugin-opts:
      mode: tls
      host: bing.com
`
	nodes, err := ParseClashYAML(clashYaml)
	if err != nil {
		t.Fatalf("ParseClashYAML 失败: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("节点数量错误: %d", len(nodes))
	}
	n := nodes[0]
	if n.Params["plugin_name"] != "obfs" || n.Params["plugin_mode"] != "tls" || n.Params["plugin_host"] != "bing.com" {
		t.Errorf("SS obfs 参数未完整保留: %+v", n.Params)
	}

	// 2. Clash YAML 缺失 plugin-opts 的 obfs 节点（对齐导致 OpenClash 崩溃的源头格式）
	clashYamlBare := `
proxies:
  - name: "SS-Bare-OBFS"
    type: ss
    server: 118.163.198.43
    port: 2377
    cipher: aes-128-gcm
    password: testpassword
    plugin: obfs
`
	bareNodes, err := ParseClashYAML(clashYamlBare)
	if err != nil {
		t.Fatalf("ParseClashYAML bare 失败: %v", err)
	}
	if len(bareNodes) != 1 {
		t.Fatalf("bare 节点数量错误: %d", len(bareNodes))
	}
	bn := bareNodes[0]
	// 必须自动补全安全兜底 mode: tls，绝不能留空
	if bn.Params["plugin_mode"] != "tls" {
		t.Errorf("bare obfs 节点未能自动推断 mode=tls: %+v", bn.Params)
	}

	// 3. SIP002/SIP003 URI 携带标准 obfs 参数
	uri := "ss://YWVzLTEyOC1nY206dGVzdHBhc3N3b3Jk@118.163.198.43:2377/?plugin=obfs-local%3Bobfs%3Dtls%3Bobfs-host%3Dexample.com#SS-URI-OBFS"
	uriNode, err := ParseURI(uri)
	if err != nil {
		t.Fatalf("ParseURI 失败: %v", err)
	}
	if uriNode.Params["plugin_name"] != "obfs" || uriNode.Params["plugin_mode"] != "tls" || uriNode.Params["plugin_host"] != "example.com" {
		t.Errorf("URI obfs 解析错误: %+v", uriNode.Params)
	}

	// 4. SIP002/SIP003 URI 缺失 obfs= 参数（仅有 obfs-host）
	uriMissingMode := "ss://YWVzLTEyOC1nY206dGVzdHBhc3N3b3Jk@118.163.198.43:2377/?plugin=obfs-local%3Bobfs-host%3Dexample.com#SS-URI-Fallback"
	uriFallbackNode, err := ParseURI(uriMissingMode)
	if err != nil {
		t.Fatalf("ParseURI missing mode 失败: %v", err)
	}
	if uriFallbackNode.Params["plugin_mode"] != "tls" || uriFallbackNode.Params["plugin_host"] != "example.com" {
		t.Errorf("URI obfs 缺失 mode 时未能自动兜底: %+v", uriFallbackNode.Params)
	}

	// 5. Sing-box JSON 携带 plugin 和 plugin_opts
	singboxJSON := `
{
  "outbounds": [
    {
      "type": "shadowsocks",
      "tag": "SS-SB",
      "server": "118.163.198.43",
      "server_port": 2377,
      "method": "aes-128-gcm",
      "password": "testpassword",
      "plugin": "obfs-local",
      "plugin_opts": "obfs=tls;obfs-host=bing.com"
    }
  ]
}
`
	sbNodes, err := ParseSingboxJSON(singboxJSON)
	if err != nil {
		t.Fatalf("ParseSingboxJSON 失败: %v", err)
	}
	if len(sbNodes) != 1 {
		t.Fatalf("Singbox 节点数量错误: %d", len(sbNodes))
	}
	sbn := sbNodes[0]
	if sbn.Params["plugin_name"] != "obfs" || sbn.Params["plugin_mode"] != "tls" || sbn.Params["plugin_host"] != "bing.com" {
		t.Errorf("Singbox SS obfs 解析错误: %+v", sbn.Params)
	}
}
