package singbox

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"qy-dash/internal/model"
)

// Set SING_BOX_BINARY to validate the generated schema with the real core.
// CI without a downloaded core still runs the structural JSON tests above.
func TestGeneratedConfigAcceptedBySingBox(t *testing.T) {
	binary := os.Getenv("SING_BOX_BINARY")
	if binary == "" {
		t.Skip("SING_BOX_BINARY 未设置")
	}
	keyOutput, err := exec.Command(binary, "generate", "reality-keypair").CombinedOutput()
	if err != nil {
		t.Fatalf("生成 Reality 密钥失败: %v: %s", err, keyOutput)
	}
	match := regexp.MustCompile(`PrivateKey:\s*(\S+)`).FindStringSubmatch(string(keyOutput))
	if len(match) != 2 {
		t.Fatalf("无法解析 Reality 私钥: %s", keyOutput)
	}
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	certOutput, err := exec.Command("openssl", "req", "-x509", "-nodes", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1", "-keyout", key, "-out", cert, "-days", "1", "-subj", "/CN=node.example.com", "-addext", "subjectAltName=DNS:node.example.com").CombinedOutput()
	if err != nil {
		t.Fatalf("生成测试证书失败: %v: %s", err, certOutput)
	}
	cfg, err := GenerateConfig(ConfigOptions{
		Reality:  &RealityInboundOptions{Port: 24443, UUID: "7a15bca8-b647-4b4c-a761-bfdbfbc0710a", ServerName: "www.apple.com", PrivateKey: match[1], ShortID: "1234abcd"},
		Hysteria: &Hysteria2InboundOptions{Port: 34443, Password: "strong-password", ServerName: "node.example.com", CertificatePath: cert, KeyPath: key},
	})
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(configPath, []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(binary, "check", "-c", configPath).CombinedOutput()
	if err != nil {
		t.Fatalf("sing-box 拒绝生成的配置: %v\n%s\n%s", err, out, cfg)
	}
}

func TestGenerateDualProtocolConfig(t *testing.T) {
	cfg, err := GenerateConfig(ConfigOptions{
		Reality:  &RealityInboundOptions{Port: 24443, UUID: "7a15bca8-b647-4b4c-a761-bfdbfbc0710a", Flow: "xtls-rprx-vision", ServerName: "www.apple.com", PrivateKey: "private-key", ShortID: "1234abcd"},
		Hysteria: &Hysteria2InboundOptions{Port: 34443, Password: "strong-password", ServerName: "node.example.com", CertificatePath: "/etc/sing-box/tls.crt", KeyPath: "/etc/sing-box/tls.key"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(cfg), &decoded); err != nil {
		t.Fatalf("配置不是合法 JSON: %v", err)
	}
	inbounds := decoded["inbounds"].([]any)
	if len(inbounds) != 2 {
		t.Fatalf("期望两个入站，实际 %d", len(inbounds))
	}
	if !strings.Contains(cfg, `"type": "vless"`) || !strings.Contains(cfg, `"type": "hysteria2"`) {
		t.Fatalf("双协议配置缺失入站: %s", cfg)
	}
}

func TestShareLinksCarryProtocolNames(t *testing.T) {
	vless := BuildRealityShareLink(RealityLinkOptions{UUID: "u", Host: "2001:4860::1", Port: 443, PublicKey: "p", ShortID: "s", ServerName: "www.apple.com", NodeName: "JP-Node [VLESS-REALITY]"})
	hy2 := BuildHysteria2ShareLink(Hysteria2LinkOptions{Password: "p@ss", Host: "node.example.com", Port: 8443, ServerName: "node.example.com", NodeName: "JP-Node [HYSTERIA2]", Insecure: true})
	if !strings.Contains(vless, "security=reality") || !strings.Contains(vless, "[2001:4860::1]:443") {
		t.Fatalf("Reality 分享链接错误: %s", vless)
	}
	if !strings.Contains(hy2, "insecure=1") || !strings.Contains(hy2, "HYSTERIA2") {
		t.Fatalf("Hysteria2 分享链接错误: %s", hy2)
	}
}

func TestGenerateMultiUserConfig(t *testing.T) {
	cfg, err := GenerateConfig(ConfigOptions{
		Reality: &RealityInboundOptions{
			Port: 24443, UUID: "admin-uuid", Flow: "xtls-rprx-vision", ServerName: "www.apple.com", PrivateKey: "private-key", ShortID: "1234abcd",
			ExtraUsers: []SingBoxUser{
				{Name: "sub_out-1", UUID: "sub-1-uuid"},
				{Name: "sub_out-2", UUID: "sub-2-uuid"},
			},
		},
		Hysteria: &Hysteria2InboundOptions{
			Port: 34443, Password: "admin-password", ServerName: "node.example.com", CertificatePath: "/etc/sing-box/tls.crt", KeyPath: "/etc/sing-box/tls.key",
			ExtraUsers: []SingBoxUser{
				{Name: "sub_out-1", Password: "sub-1-password"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	var decoded struct {
		Inbounds []struct {
			Type  string `json:"type"`
			Users []struct {
				Name string `json:"name"`
			} `json:"users"`
		} `json:"inbounds"`
		Experimental struct {
			V2RayAPI any `json:"v2ray_api"`
			ClashAPI struct {
				ExternalController string `json:"external_controller"`
			} `json:"clash_api"`
		} `json:"experimental"`
	}
	if err := json.Unmarshal([]byte(cfg), &decoded); err != nil {
		t.Fatalf("配置不是合法 JSON: %v", err)
	}

	if len(decoded.Inbounds[0].Users) != 3 {
		t.Fatalf("Reality 应有 3 个用户 (admin + 2 extra), 实际 %d", len(decoded.Inbounds[0].Users))
	}
	if len(decoded.Inbounds[1].Users) != 2 {
		t.Fatalf("Hysteria2 应有 2 个用户 (admin + 1 extra), 实际 %d", len(decoded.Inbounds[1].Users))
	}
	if decoded.Experimental.V2RayAPI != nil {
		t.Fatalf("官方发布版 sing-box 默认未启用 with_v2ray_api 构建标签，严禁生成 v2ray_api 配置导致启动失败")
	}
	if decoded.Experimental.ClashAPI.ExternalController != "127.0.0.1:9090" {
		t.Fatalf("sing-box clash_api 监听地址错误: %s", decoded.Experimental.ClashAPI.ExternalController)
	}
}

// TestGenerateMultiNodeConfig 保证同一主机上同协议的多个节点都能生成独立 inbound，
// 不再出现「循环里反复赋值 -> 只有最后一个节点生效」导致整类节点无监听端口的问题。
func TestGenerateMultiNodeConfig(t *testing.T) {
	cfg, err := GenerateConfig(ConfigOptions{
		Realities: []RealityInboundOptions{
			{Port: 443, UUID: "u-1", ServerName: "cdn.jsdelivr.net", PrivateKey: "priv-1", ShortID: "aaaa1111"},
			{Port: 8443, UUID: "u-2", ServerName: "www.nvidia.com", PrivateKey: "priv-2", ShortID: "bbbb2222"},
		},
		Hysterias: []Hysteria2InboundOptions{
			{Port: 9443, Password: "pw-1", ServerName: "hy1.example.com", CertificatePath: "/tls.crt", KeyPath: "/tls.key"},
			{Port: 9444, Password: "pw-2", ServerName: "hy2.example.com", CertificatePath: "/tls.crt", KeyPath: "/tls.key"},
		},
	})
	if err != nil {
		t.Fatalf("GenerateConfig 失败: %v", err)
	}

	var decoded struct {
		Inbounds []struct {
			Tag        string `json:"tag"`
			Type       string `json:"type"`
			ListenPort int    `json:"listen_port"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal([]byte(cfg), &decoded); err != nil {
		t.Fatalf("配置不是合法 JSON: %v", err)
	}
	if len(decoded.Inbounds) != 4 {
		t.Fatalf("应有 4 个 inbound，实际 %d", len(decoded.Inbounds))
	}

	ports := map[string]int{}
	tags := map[string]bool{}
	for _, in := range decoded.Inbounds {
		if tags[in.Tag] {
			t.Errorf("inbound tag 重复: %s", in.Tag)
		}
		tags[in.Tag] = true
		ports[in.Type+":"+in.Tag] = in.ListenPort
	}
	for _, want := range []struct {
		key  string
		port int
	}{
		{"vless:vless-reality-in-1", 443},
		{"vless:vless-reality-in-2", 8443},
		{"hysteria2:hysteria2-in-1", 9443},
		{"hysteria2:hysteria2-in-2", 9444},
	} {
		if got := ports[want.key]; got != want.port {
			t.Errorf("inbound %s 端口应为 %d，实际 %d（配置: %s）", want.key, want.port, got, cfg)
		}
	}
}

// TestGenerateSingleNodeKeepsStableTag 保证单节点时 tag 不变，避免打断 agent 的流量采集断点。
func TestGenerateSingleNodeKeepsStableTag(t *testing.T) {
	cfg, err := GenerateConfig(ConfigOptions{
		Reality: &RealityInboundOptions{Port: 443, UUID: "u", ServerName: "cdn.jsdelivr.net", PrivateKey: "priv", ShortID: "aaaa1111"},
	})
	if err != nil {
		t.Fatalf("GenerateConfig 失败: %v", err)
	}
	if !strings.Contains(cfg, `"tag": "vless-reality-in"`) {
		t.Errorf("单节点 Reality tag 必须保持 vless-reality-in:\n%s", cfg)
	}
	if !strings.Contains(cfg, `"listen_port": 443`) {
		t.Errorf("单节点 Reality 端口缺失:\n%s", cfg)
	}
}

func TestGenerateConfig_BlockCN(t *testing.T) {
	// 默认启用 BlockCN
	cfgDefault, err := GenerateConfig(ConfigOptions{
		Reality: &RealityInboundOptions{Port: 443, UUID: "u", ServerName: "cdn.jsdelivr.net", PrivateKey: "priv", ShortID: "aaaa1111"},
	})
	if err != nil {
		t.Fatalf("GenerateConfig 失败: %v", err)
	}
	if !strings.Contains(cfgDefault, `"ip_is_private": true`) {
		t.Errorf("默认应包含 ip_is_private 阻断规则: %s", cfgDefault)
	}
	if !strings.Contains(cfgDefault, `"geoip-cn"`) || !strings.Contains(cfgDefault, `"geosite-cn"`) {
		t.Errorf("默认应包含 geoip-cn/geosite-cn 阻断规则与规则集: %s", cfgDefault)
	}
	if !strings.Contains(cfgDefault, `"cache_file"`) {
		t.Errorf("启用 BlockCN 时应开启 cache_file: %s", cfgDefault)
	}

	// 显式禁用 BlockCN
	disabled := false
	cfgDisabled, err := GenerateConfig(ConfigOptions{
		Reality: &RealityInboundOptions{Port: 443, UUID: "u", ServerName: "cdn.jsdelivr.net", PrivateKey: "priv", ShortID: "aaaa1111"},
		BlockCN: &disabled,
	})
	if err != nil {
		t.Fatalf("GenerateConfig 禁用 BlockCN 失败: %v", err)
	}
	if strings.Contains(cfgDisabled, `"ip_is_private"`) {
		t.Errorf("禁用 BlockCN 时不应包含 ip_is_private 规则: %s", cfgDisabled)
	}
	if strings.Contains(cfgDisabled, `"geoip-cn"`) {
		t.Errorf("禁用 BlockCN 时不应包含 geoip-cn 规则集: %s", cfgDisabled)
	}
	if !strings.Contains(cfgDisabled, `"action": "sniff"`) || !strings.Contains(cfgDisabled, `"protocol": "bittorrent"`) {
		t.Errorf("无论是否启用 BlockCN 都应包含 sniff 与 bittorrent 阻断规则: %s", cfgDisabled)
	}
}

func TestGenerateTriProtocolAndWARPConfig(t *testing.T) {
	cfg, err := GenerateConfig(ConfigOptions{
		Reality:  &RealityInboundOptions{Port: 24443, UUID: "u1", ServerName: "cdn.jsdelivr.net", PrivateKey: "priv", ShortID: "1234abcd"},
		Hysteria: &Hysteria2InboundOptions{Port: 34443, Password: "hy-pw", ServerName: "node.example.com", CertificatePath: "/etc/tls.crt", KeyPath: "/etc/tls.key"},
		AnyTLS:   &AnyTLSInboundOptions{Port: 44443, Password: "any-pw", ServerName: "node.example.com", CertificatePath: "/etc/tls.crt", KeyPath: "/etc/tls.key"},
		WARP: &model.ServerWARPConfig{
			Enabled:      true,
			Mode:         "wireguard",
			RouteMode:    "domains",
			Presets:      []string{"openai"},
			WGPrivateKey: "wg-priv-key",
			WGAddressV4:  "172.16.0.2/32",
			WGReserved:   []int{1, 2, 3},
		},
	})
	if err != nil {
		t.Fatalf("GenerateConfig failed: %v", err)
	}
	if !strings.Contains(cfg, `"type": "anytls"`) || !strings.Contains(cfg, `"padding_scheme"`) {
		t.Fatalf("expected anytls inbound with padding_scheme: %s", cfg)
	}
	if !strings.Contains(cfg, `"endpoints"`) || !strings.Contains(cfg, `"type": "wireguard"`) || !strings.Contains(cfg, `"openai.com"`) {
		t.Fatalf("expected wireguard endpoint and openai domain rule: %s", cfg)
	}

	// Global SOCKS5 WARP mode
	cfgSocks, err := GenerateConfig(ConfigOptions{
		AnyTLS: &AnyTLSInboundOptions{Port: 44443, Password: "any-pw", ServerName: "node.example.com", CertificatePath: "/etc/tls.crt", KeyPath: "/etc/tls.key"},
		WARP: &model.ServerWARPConfig{
			Enabled:   true,
			Mode:      "socks5",
			RouteMode: "global",
			SocksAddr: "127.0.0.1:40000",
		},
	})
	if err != nil {
		t.Fatalf("GenerateConfig socks5 global failed: %v", err)
	}
	if !strings.Contains(cfgSocks, `"type": "socks"`) || !strings.Contains(cfgSocks, `"final": "warp-out"`) {
		t.Fatalf("expected socks warp-out and global final: %s", cfgSocks)
	}
}
