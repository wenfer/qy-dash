package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeIPBin 在临时目录里生成一个假的 ip 命令，用于在 CI 上真实执行
// 生成的 shell 脚本。
//
// 它按参数匹配返回预置输出，并把每次调用的完整 argv 记录到 log 文件，
// 这样测试就能断言「ip -4 rule show」这类调用确实被拆成了正确的参数，
// 而不是被当成一个名为 "ip -4" 的命令。
func fakeIPBin(t *testing.T, rulesOut, routesOut string) (binDir, logPath string) {
	t.Helper()

	binDir = t.TempDir()
	logPath = filepath.Join(binDir, "ip.log")

	// shell 脚本：把 "$@" 原样记到日志，再按第一个参数族输出预置内容。
	script := `#!/bin/sh
{
	for a in "$@"; do
		printf '%s\n' "$a" >> "` + logPath + `"
	done
	printf -- '---\n' >> "` + logPath + `"
}

case "$1" in
	-4|-6)
		shift
		case "$1" in
			rule)
				[ "$2" = "show" ] && printf '%s' "` + rulesOut + `"
				exit 0
				;;
			route)
				[ "$2" = "show" ] && printf '%s' "` + routesOut + `"
				exit 0
				;;
		esac
		;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(binDir, "ip"), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake ip failed: %v", err)
	}
	return binDir, logPath
}

// runShellScript 在带假 ip 的 PATH 下执行脚本，返回 stdout 与 ip 调用日志。
func runShellScript(t *testing.T, binDir, logPath, script string) (stdout, ipLog string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "script.sh")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write script failed: %v", err)
	}

	cmd := exec.Command("/bin/sh", path)
	cmd.Env = append(os.Environ(), "PATH="+binDir+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("script execution failed: %v\n%s", err, out)
	}

	log, err := os.ReadFile(logPath)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("read ip log failed: %v", err)
	}
	return string(out), string(log)
}

// TestIPStackScriptInvocationIsWellFormed 真实执行生成的脚本，
// 确认 ip 的地址族参数被正确拆开（ip -4 ... 而不是名为 "ip -4" 的命令）。
//
// 这类错误用纯字符串断言很难发现：脚本里 "$IPFAM" 写法在 Go 源码中
// 完全合法，但 shell 会把它当成单个命令名，导致主机上静默失败。
func TestIPStackScriptInvocationIsWellFormed(t *testing.T) {
	binDir, logPath := fakeIPBin(t, "", "")

	_, ipLog := runShellScript(t, binDir, logPath, buildToggleIPStackScript("ipv6", "disable"))

	// 记录的是传给 ip 的参数，脚本若把 "ip -4" 整体当成命令名执行，
	// 会直接 command not found，假 ip 一次都不会被调用，日志为空。
	if strings.TrimSpace(ipLog) == "" {
		t.Fatal("脚本未调用 ip，地址族参数拆分可能有问题")
	}
	// 每条调用记录以 --- 分隔，第一项应是地址族参数，第二项应是子命令。
	for _, block := range strings.Split(ipLog, "---\n") {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		if len(lines) == 0 || lines[0] == "" {
			continue
		}
		if lines[0] != "-4" && lines[0] != "-6" {
			t.Fatalf("地址族参数未正确拆分: %q", lines)
		}
		if len(lines) < 2 || (lines[1] != "rule" && lines[1] != "route") {
			t.Fatalf("ip 子命令异常: %q", lines)
		}
	}
}

// TestIPStackDetectScriptInvokesRuleShow 确认探测脚本真的调用了
// `ip <family> rule show`——地址族参数若没拆开，这条调用会静默失败，
// 导致状态永远被判为"正常"，界面与实际脱节。
func TestIPStackDetectScriptInvokesRuleShow(t *testing.T) {
	binDir, logPath := fakeIPBin(t, "", "")

	_, ipLog := runShellScript(t, binDir, logPath, checkIPStackScript)

	ruleShow := 0
	for _, block := range strings.Split(ipLog, "---\n") {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		if len(lines) >= 3 && (lines[0] == "-4" || lines[0] == "-6") &&
			lines[1] == "rule" && lines[2] == "show" {
			ruleShow++
		}
	}
	if ruleShow == 0 {
		t.Fatalf("探测脚本未正确调用 ip <family> rule show:\n%s", ipLog)
	}
}

// TestIPStackScriptUsesCorrectFamily 确认禁用 IPv6 时不会误操作 IPv4 路由表/规则。
func TestIPStackScriptUsesCorrectFamily(t *testing.T) {
	binDir, logPath := fakeIPBin(t, "", "")

	_, ipLog := runShellScript(t, binDir, logPath, buildToggleIPStackScript("ipv6", "disable"))

	if !strings.Contains(ipLog, "-6") {
		t.Fatalf("禁用 IPv6 时未使用 -6 地址族:\n%s", ipLog)
	}
	// 每次调用的第一个参数都必须是 -6
	for _, block := range strings.Split(ipLog, "---\n") {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		if len(lines) < 2 || lines[0] == "" {
			continue
		}
		if lines[0] != "-6" {
			t.Fatalf("IPv6 脚本误用了地址族 %q", lines[0])
		}
	}
}

// TestIPStackScriptDisableAddsRuleAndRoute 确认禁用动作真的建了规则与 unreachable 路由。
func TestIPStackScriptDisableAddsRuleAndRoute(t *testing.T) {
	binDir, logPath := fakeIPBin(t, "", "")

	_, ipLog := runShellScript(t, binDir, logPath, buildToggleIPStackScript("ipv4", "disable"))

	if !strings.Contains(ipLog, "rule") || !strings.Contains(ipLog, "add") {
		t.Fatalf("禁用动作未创建策略路由规则:\n%s", ipLog)
	}
	if !strings.Contains(ipLog, "route") || !strings.Contains(ipLog, "unreachable") {
		t.Fatalf("禁用动作未创建 unreachable 路由:\n%s", ipLog)
	}
	if !strings.Contains(ipLog, "lookup") || !strings.Contains(ipLog, "60912") {
		t.Fatalf("禁用动作未指向本功能专用路由表:\n%s", ipLog)
	}
}

// TestIPStackScriptEnableOnlyCleansUp 确认启用动作不会残留 unreachable 路由创建。
func TestIPStackScriptEnableOnlyCleansUp(t *testing.T) {
	binDir, logPath := fakeIPBin(t, "", "")

	_, ipLog := runShellScript(t, binDir, logPath, buildToggleIPStackScript("ipv4", "enable"))

	if strings.Contains(ipLog, "unreachable\n") {
		// 允许 flush 出现，但不允许 add unreachable
		for _, block := range strings.Split(ipLog, "---\n") {
			lines := strings.Split(strings.TrimSpace(block), "\n")
			if len(lines) < 3 {
				continue
			}
			if lines[1] == "route" && lines[2] == "add" && strings.Contains(strings.Join(lines, " "), "unreachable") {
				t.Fatalf("启用动作不应再创建 unreachable 路由:\n%s", ipLog)
			}
		}
	}
}

// TestIPStackDetectScriptIdentifiesBlockedFamily 用预置的 ip 输出验证探测结果。
func TestIPStackDetectScriptIdentifiesBlockedFamily(t *testing.T) {
	rules := "100:\tfrom all to all lookup 60912\n32766:\tfrom all lookup main\n"
	routes := "unreachable default 0.0.0.0/0 metric 42760\n"

	binDir, logPath := fakeIPBin(t, rules, routes)
	stdout, _ := runShellScript(t, binDir, logPath, checkIPStackScript)

	ipv4, ipv6 := parseIPStackOutput(stdout)
	if ipv4.Enabled {
		t.Fatal("存在规则与 unreachable 路由时，IPv4 应被判定为已禁用")
	}
	if !ipv6.Supported {
		t.Fatal("IPv6 应为 supported")
	}
}

// TestIPStackDetectScriptIdentifiesUnblockedFamily 确认没有阻断痕迹时判定为正常。
func TestIPStackDetectScriptIdentifiesUnblockedFamily(t *testing.T) {
	rules := "32766:\tfrom all lookup main\n"
	routes := ""

	binDir, logPath := fakeIPBin(t, rules, routes)
	stdout, _ := runShellScript(t, binDir, logPath, checkIPStackScript)

	ipv4, ipv6 := parseIPStackOutput(stdout)
	if !ipv4.Enabled || !ipv6.Enabled {
		t.Fatalf("无阻断痕迹时两个协议族都应判定为正常: %+v %+v", ipv4, ipv6)
	}
}

// TestIPStackDetectScriptIgnoresForeignRule 确认用户自建的同优先级规则不会被
// 误判成本功能的阻断（那会导致 UI 显示"已禁用"但实际没拦住）。
func TestIPStackDetectScriptIgnoresForeignRule(t *testing.T) {
	// 同为 pref 100，但指向用户自己的表
	rules := "100:\tfrom all to all lookup 200\n32766:\tfrom all lookup main\n"
	routes := ""

	binDir, logPath := fakeIPBin(t, rules, routes)
	stdout, _ := runShellScript(t, binDir, logPath, checkIPStackScript)

	ipv4, _ := parseIPStackOutput(stdout)
	if !ipv4.Enabled {
		t.Fatal("用户自建规则不应被误判为本功能的阻断")
	}
}

// TestIPStackScriptDisableExemptsControlIPs 确认禁用动作会把下发的面板与控制端 IP
// 添加到 pref 90 的豁免规则中，直查 main 表保证管理通道不被阻断。
func TestIPStackScriptDisableExemptsControlIPs(t *testing.T) {
	binDir, logPath := fakeIPBin(t, "", "")

	panelIPv6 := "2400:8902::f03c:93ff:fee3:d4a1"
	script := buildToggleIPStackScript("ipv6", "disable", panelIPv6, "invalid IP ignored")

	_, ipLog := runShellScript(t, binDir, logPath, script)

	// 应针对该 IPv6 添加 pref 90 to <IP> lookup main
	foundExempt := false
	for _, block := range strings.Split(ipLog, "---\n") {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		joined := strings.Join(lines, " ")
		if strings.Contains(joined, "pref 90") && strings.Contains(joined, "to "+panelIPv6) && strings.Contains(joined, "lookup main") {
			foundExempt = true
			break
		}
	}
	if !foundExempt {
		t.Fatalf("未针对面板 IPv6 添加豁免规则 (pref 90 lookup main):\n%s", ipLog)
	}
}

// TestIPStackScriptDisableExemptsLoopbackAndPrivateRanges 确认禁用动作会自动豁免环回与私网地址。
func TestIPStackScriptDisableExemptsLoopbackAndPrivateRanges(t *testing.T) {
	binDir, logPath := fakeIPBin(t, "", "")

	script := buildToggleIPStackScript("ipv4", "disable")
	_, ipLog := runShellScript(t, binDir, logPath, script)

	// 应针对 127.0.0.0/8 添加豁免
	foundLoopback := false
	for _, block := range strings.Split(ipLog, "---\n") {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		joined := strings.Join(lines, " ")
		if strings.Contains(joined, "pref 90") && strings.Contains(joined, "to 127.0.0.0/8") && strings.Contains(joined, "lookup main") {
			foundLoopback = true
			break
		}
	}
	if !foundLoopback {
		t.Fatalf("未针对 IPv4 环回网段添加豁免规则:\n%s", ipLog)
	}
}
