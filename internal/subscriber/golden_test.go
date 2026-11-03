package subscriber

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"qy-dash/internal/model"
)

// ============================================================
// 渲染产物 golden 测试
//
// 存在的唯一目的：证明「把硬编码的策略组搬进显式的 defaultRenderProfile()」
// 这次重构**没有改变任何一个字节**的输出。
//
// 为什么必须是字节级：重构之后，硬编码路径就不存在了，defaultRenderProfile()
// 里任何一处笔误都会静默重写**每一个**存量用户的订阅——用户不会收到报错，
// 只会某天发现客户端里的节点或策略组不对了。节点数、组数这类弱断言挡不住
// 「组名少了个空格」这种改动。
//
// golden 文件在重构**之前**用以下命令生成，作为基线：
//
//	go test ./internal/subscriber/ -run TestGoldenRenderOutput -update-golden
//
// 日常只跑 go test，不带 -update-golden。若断言失败，先判断是预期的行为
// 变更还是回归；确属预期再重新生成，并在 commit 里说明为什么输出该变。
//
// 注意 v2ray 的 golden 是 base64 整体编码的，不可读属正常——它就是实际
// 发给客户端的字节。
// ============================================================

var updateGolden = flag.Bool("update-golden", false, "重新生成 golden 文件而非断言")

// goldenNodes 覆盖各渲染分支的代表性节点集。
//
// 刻意包含：ws 传输、REALITY（标准 Clash 会跳过）、vmess（scy 不能被 TLS 覆盖）、
// trojan、ss、hysteria2（Meta 独有协议）。少了任一类，重构就可能在未覆盖的
// 分支上悄悄改变输出。
func goldenNodes() []model.ProxyNode {
	return []model.ProxyNode{
		{
			Protocol: "vless", Name: "🇭🇰 香港 01", Host: "hk01.example.com", Port: 443,
			Params: map[string]string{
				"uuid":     "11111111-2222-3333-4444-555555555555",
				"security": "tls", "sni": "hk01.example.com",
				"type": "ws", "path": "/ws", "host": "hk01.example.com",
			},
		},
		{
			Protocol: "vless", Name: "🇭🇰 香港 02 | REALITY", Host: "hk02.example.com", Port: 443,
			Params: map[string]string{
				"uuid":     "22222222-3333-4444-5555-666666666666",
				"security": "reality", "sni": "itunes.apple.com",
				"pbk": "xJ9kLmNoPqRsTuVwXyZ0123456789abcdefghijklmn", "sid": "ab12",
				"fp": "chrome", "flow": "xtls-rprx-vision",
			},
		},
		{
			Protocol: "vmess", Name: "🇯🇵 日本 03", Host: "jp03.example.com", Port: 443,
			Params: map[string]string{
				"uuid": "33333333-4444-5555-6666-777777777777",
				"scy":  "auto", "alterId": "0",
				"type": "ws", "path": "/vm", "security": "tls", "sni": "jp03.example.com",
			},
		},
		{
			Protocol: "trojan", Name: "🇸🇬 新加坡 04", Host: "sg04.example.com", Port: 443,
			Params: map[string]string{"password": "trojan-pw-04", "sni": "sg04.example.com"},
		},
		{
			Protocol: "ss", Name: "🇺🇸 美国 05", Host: "us05.example.com", Port: 8388,
			Params: map[string]string{"method": "aes-256-gcm", "password": "ss-pw-05"},
		},
		{
			Protocol: "hysteria2", Name: "🇰🇷 韩国 06", Host: "kr06.example.com", Port: 443,
			Params: map[string]string{"password": "hy2-pw-06", "sni": "kr06.example.com"},
		},
	}
}

func TestGoldenRenderOutput(t *testing.T) {
	formats := []struct {
		format model.SubOutputFormat
		file   string
	}{
		{model.OutputFormatV2ray, "v2ray.golden"},
		{model.OutputFormatClash, "clash.golden"},
		{model.OutputFormatClashMeta, "clash_meta.golden"},
		{model.OutputFormatSingbox, "singbox.golden"},
	}

	for _, f := range formats {
		out, err := Render(goldenNodes(), f.format)
		if err != nil {
			t.Fatalf("%s 渲染失败: %v", f.format, err)
		}
		path := filepath.Join("testdata", f.file)

		if *updateGolden {
			if err := os.MkdirAll("testdata", 0o755); err != nil {
				t.Fatalf("创建 testdata 失败: %v", err)
			}
			if err := os.WriteFile(path, []byte(out.Content), 0o644); err != nil {
				t.Fatalf("写入 %s 失败: %v", path, err)
			}
			t.Logf("已生成 %s（%d 字节）", path, len(out.Content))
			continue
		}

		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读取 golden 失败（首次请加 -update-golden 生成）: %v", err)
		}
		if out.Content != string(want) {
			t.Errorf("%s 渲染输出与 golden 不一致 —— 这会静默改变所有存量用户的订阅。\n"+
				"若确属预期变更，请用 -update-golden 重新生成并在 commit 说明原因。\n"+
				"--- golden (%d 字节) ---\n%s\n--- 实际 (%d 字节) ---\n%s",
				f.format, len(want), string(want), len(out.Content), out.Content)
		}
	}
}

// TestGoldenRenderMetadata 一并锁住 RenderedOutput 的计数字段。
//
// golden 只覆盖 Content；NodeCount / Skipped 同样是对外契约
// （前端据此提示「已跳过 N 个节点」），重构也不该改动它们。
func TestGoldenRenderMetadata(t *testing.T) {
	cases := []struct {
		format              model.SubOutputFormat
		wantNodes, wantSkip int
	}{
		// 标准 Clash：跳过 REALITY（1 个）与 Meta 独有协议 hysteria2（1 个）
		{model.OutputFormatClash, 4, 2},
		{model.OutputFormatClashMeta, 6, 0},
	}
	for _, c := range cases {
		out, err := Render(goldenNodes(), c.format)
		if err != nil {
			t.Fatalf("%s 渲染失败: %v", c.format, err)
		}
		if out.NodeCount != c.wantNodes {
			t.Errorf("%s NodeCount got %d want %d", c.format, out.NodeCount, c.wantNodes)
		}
		if out.Skipped != c.wantSkip {
			t.Errorf("%s Skipped got %d want %d", c.format, out.Skipped, c.wantSkip)
		}
		if out.Renamed != 0 {
			t.Errorf("%s 样本无重名，Renamed 应为 0，实际 %d", c.format, out.Renamed)
		}
	}
}
