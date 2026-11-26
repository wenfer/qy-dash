package subscriber

import (
	"testing"

	"gopkg.in/yaml.v3"

	"qy-dash/internal/model"
)

// ============================================================
// Clash YAML 输出安全性与特殊字符转义测试
// ============================================================
// yamlPlainSafe 漏判两类值：
//  1. 以冒号结尾 → YAML **文件级**语法错误，整份订阅所有节点全部丢失
//  2. 形如数字 / 布尔 / null → 类型被隐式改写，Clash 按名字匹配 proxy-groups 失配
// ============================================================

// TestClashYAMLSurvivesHostileNodeNames 验证恶意节点名不会破坏整份配置。
func TestClashYAMLSurvivesHostileNodeNames(t *testing.T) {
	hostile := []string{
		"香港 01:",
		"节点:",
		"2024",
		"-1",
		"1.5",
		"true",
		"False",
		"null",
		"~",
		"0x1f",
		".inf",
		"2024-01-01",
		"on",
		" 前后空格 ",
		"# 井号开头",
		"[方括号]",
		"普通节点名",
		"🇭🇰 香港 01 | VLESS",
		"节点\x00零",
		"节点\x01控制符",
		"节点\x1b转义",
		"节点\x7fDEL",
	}

	var proxies []clashProxy
	var names []string
	for i, n := range hostile {
		name := n
		proxies = append(proxies, clashProxy{
			Name: name, Type: "trojan", Server: "a.example.com", Port: 443 + i,
			Password: "pw", Cipher: "aes-256-gcm", UDP: true,
		})
		names = append(names, name)
	}
	groups := []clashGroup{{Name: "PROXY", Type: "select", Proxies: names}}

	out := writeClashYAML(proxies, groups, nil, []string{"MATCH,PROXY"})

	// 整份配置必须可解析
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
		Groups  []map[string]any `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("含敌意节点名的配置解析失败（整份订阅会全部失效）: %v\n%s", err, out)
	}
	if len(doc.Proxies) != len(hostile) {
		t.Fatalf("节点数不符: got %d want %d", len(doc.Proxies), len(hostile))
	}

	// 每个 name 都必须是**字符串**且与输入完全一致
	for i, p := range doc.Proxies {
		got, ok := p["name"].(string)
		if !ok {
			t.Fatalf("节点 %d 的 name 被 YAML 隐式改写为 %T（%v）: %q",
				i, p["name"], p["name"], hostile[i])
		}
		if got != hostile[i] {
			t.Fatalf("节点 %d 的 name 往返不一致: got %q want %q", i, got, hostile[i])
		}
	}
}

// TestClashRenderPipelineHostileNames 端到端：经完整渲染管道仍输出合法 YAML。
func TestClashRenderPipelineHostileNames(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "trojan", Name: "香港 01:", Host: "a.example.com", Port: 443,
			Params: map[string]string{"password": "pw"}},
		{Protocol: "trojan", Name: "2024", Host: "b.example.com", Port: 8443,
			Params: map[string]string{"password": "pw"}},
	}
	out, err := Render(nodes, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatal(err)
	}
	if out.NodeCount != 2 {
		t.Fatalf("应渲染 2 个节点, got %d", out.NodeCount)
	}
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal([]byte(out.Content), &doc); err != nil {
		t.Fatalf("渲染结果不是合法 YAML: %v", err)
	}
	if _, ok := doc.Proxies[0]["name"].(string); !ok {
		t.Fatalf("name 类型被改写: %T", doc.Proxies[0]["name"])
	}
}

// TestYamlPlainSafeBoundaries 覆盖判定函数的边界。
func TestYamlPlainSafeBoundaries(t *testing.T) {
	cases := []struct {
		in   string
		safe bool
	}{
		{"普通名称", true},
		{"🇭🇰 香港 01 | VLESS", true},
		{"HK-01.example.com", true},
		{"a b c", true},
		{"2024", false},
		{"true", false},
		{"null", false},
		{"~", false},
		{"节点:", false},
		{"", false},
		{" 前后空格 ", false},
		{"# 井号", false},
		{"- 前缀", false},
		{"key: value", false},
		{"有 # 注释", false},
		{"0x1f", false},
		{"1e10", false},
	}
	for _, c := range cases {
		if got := yamlPlainSafe(c.in); got != c.safe {
			t.Fatalf("yamlPlainSafe(%q) = %v, want %v", c.in, got, c.safe)
		}
	}
}

// TestClashHysteriaV1RequiredFields 验证 Hysteria v1 节点在 Clash 输出中必含 up/down 与 auth-str。
func TestClashHysteriaV1RequiredFields(t *testing.T) {
	nodes := []model.ProxyNode{
		{
			Protocol: "hysteria",
			Name:     "美国-43-HYSTERIA",
			Host:     "38.6.222.131",
			Port:     11008,
			Params: map[string]string{
				"password": "dongtaiwang.com",
				"sni":      "bing.com",
			},
		},
		{
			Protocol: "hysteria",
			Name:     "美国-44-HYSTERIA-BW",
			Host:     "38.6.222.132",
			Port:     11009,
			Params: map[string]string{
				"auth_str": "secret-token",
				"upmbps":   "50",
				"downmbps": "200",
				"protocol": "udp",
				"obfs":     "xplus",
			},
		},
	}

	out, err := Render(nodes, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("Render 失败: %v", err)
	}
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal([]byte(out.Content), &doc); err != nil {
		t.Fatalf("YAML 解析失败: %v\n%s", err, out.Content)
	}
	if len(doc.Proxies) != 2 {
		t.Fatalf("节点数不符: got %d want 2", len(doc.Proxies))
	}

	p0 := doc.Proxies[0]
	if p0["up"] != "100 Mbps" || p0["down"] != "100 Mbps" {
		t.Fatalf("默认 up/down 缺失或错误: up=%v down=%v", p0["up"], p0["down"])
	}
	if p0["auth-str"] != "dongtaiwang.com" {
		t.Fatalf("Hysteria v1 应输出 auth-str: got %v", p0["auth-str"])
	}
	if _, hasPassword := p0["password"]; hasPassword {
		t.Fatalf("Hysteria v1 不应输出 password 字段")
	}

	p1 := doc.Proxies[1]
	if p1["up"] != "50 Mbps" || p1["down"] != "200 Mbps" {
		t.Fatalf("指定 upmbps/downmbps 转换错误: up=%v down=%v", p1["up"], p1["down"])
	}
	if p1["auth-str"] != "secret-token" || p1["protocol"] != "udp" || p1["obfs"] != "xplus" {
		t.Fatalf("Hysteria v1 扩展字段缺失: %+v", p1)
	}
}
