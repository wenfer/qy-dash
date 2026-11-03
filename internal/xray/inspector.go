package xray

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/ssh"
)

// InspectServerXray connects to the remote server via SSH and inspects the existing Xray installation and config
func InspectServerXray(ctx context.Context, server *model.Server, rawCredential string, agentRunner func(script string) (string, error)) (*model.XrayServerInfo, error) {
	var stdout string

	inspectScript := `
BIN=""
for p in /usr/local/bin/xray /usr/bin/xray $(which xray 2>/dev/null); do
    if [ -x "$p" ]; then
        BIN="$p"
        break
    fi
done

ACTIVE="inactive"
if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
    ACTIVE=$(systemctl is-active xray 2>/dev/null || echo "inactive")
elif [ -f /sbin/openrc-run ] || command -v rc-service >/dev/null 2>&1; then
    if rc-service xray status >/dev/null 2>&1; then
        ACTIVE="active"
    fi
elif pgrep -x xray >/dev/null 2>&1; then
    ACTIVE="active"
fi

VER=""
if [ -n "$BIN" ]; then
    VER=$("$BIN" version 2>/dev/null | head -n 1 || true)
fi

CONF=""
if command -v systemctl >/dev/null 2>&1; then
    UNIT_CONF=$(systemctl cat xray 2>/dev/null | grep -E "ExecStart=.*(-c|-config)" | head -n 1 | sed -E 's/.*(-c|-config)[ =]+//; s/ .*//' || true)
    if [ -f "$UNIT_CONF" ]; then
        CONF="$UNIT_CONF"
    fi
fi

if [ -z "$CONF" ]; then
    for c in /usr/local/etc/xray/config.json /etc/xray/config.json /usr/local/etc/xray/config.toml /etc/xray/config.toml; do
        if [ -f "$c" ]; then
            CONF="$c"
            break
        fi
    done
fi

echo "---META---"
echo "BIN:$BIN"
echo "ACTIVE:$ACTIVE"
echo "VER:$VER"
echo "CONF:$CONF"
echo "---CONFIG---"
if [ -n "$CONF" ] && [ -f "$CONF" ]; then
    cat "$CONF"
fi
`

	if agentRunner != nil {
		out, err := agentRunner(inspectScript)
		if err != nil && out == "" {
			return nil, fmt.Errorf("通过 Agent 探测 Xray 失败: %w", err)
		}
		stdout = out
	} else {
		if rawCredential == "" {
			return nil, fmt.Errorf("未配置 SSH 登录凭据且 Agent 处于离线状态")
		}
		client, err := ssh.DialContext(ctx, server, rawCredential, 12*time.Second)
		if err != nil {
			return nil, fmt.Errorf("SSH 连接失败: %w", err)
		}
		defer client.Close()

		out, stderr, err := client.RunContext(ctx, inspectScript)
		if err != nil && out == "" {
			return nil, fmt.Errorf("执行检查脚本失败: %v, %s", err, stderr)
		}
		stdout = out
	}

	info := &model.XrayServerInfo{
		Installed: false,
	}

	parts := strings.Split(stdout, "---CONFIG---")
	metaSection := parts[0]
	var configContent string
	if len(parts) > 1 {
		configContent = strings.TrimSpace(parts[1])
	}

	lines := strings.Split(metaSection, "\n")
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "BIN:") {
			info.BinaryPath = strings.TrimPrefix(l, "BIN:")
		} else if strings.HasPrefix(l, "ACTIVE:") {
			status := strings.TrimPrefix(l, "ACTIVE:")
			info.IsRunning = (status == "active")
		} else if strings.HasPrefix(l, "VER:") {
			info.Version = strings.TrimPrefix(l, "VER:")
		} else if strings.HasPrefix(l, "CONF:") {
			info.ConfigPath = strings.TrimPrefix(l, "CONF:")
		}
	}

	if info.BinaryPath != "" || info.ConfigPath != "" || configContent != "" {
		info.Installed = true
	}

	info.RawConfig = configContent

	if configContent != "" {
		connHost := server.Host
		inbounds, parseErr := ParseInbounds(configContent, connHost, server.FormattedNodeName())
		if parseErr == nil {
			info.Inbounds = inbounds
			if len(inbounds) > 0 {
				info.PrimaryLink = inbounds[0].ShareLink
			}
		} else {
			info.LastError = fmt.Sprintf("解析配置发生警告: %v", parseErr)
		}
	}

	return info, nil
}

// UpdateServerXrayConfig tests and applies new configuration JSON on the remote server
func UpdateServerXrayConfig(ctx context.Context, server *model.Server, rawCredential string, newConfigRaw string, autoRestart bool, agentRunner func(script string) (string, error)) (*model.XrayServerInfo, error) {
	// 1. Local JSON syntax check
	var dummy map[string]any
	if err := json.Unmarshal([]byte(newConfigRaw), &dummy); err != nil {
		return nil, fmt.Errorf("提交的配置非合法的 JSON 格式: %w", err)
	}

	var runner func(cmd string) (string, error)
	if agentRunner != nil {
		runner = agentRunner
	} else {
		if rawCredential == "" {
			return nil, fmt.Errorf("未配置 SSH 登录凭据且 Agent 处于离线状态")
		}
		client, err := ssh.DialContext(ctx, server, rawCredential, 12*time.Second)
		if err != nil {
			return nil, fmt.Errorf("SSH 连接失败: %w", err)
		}
		defer client.Close()
		runner = func(cmd string) (string, error) {
			out, stderr, err := client.RunContext(ctx, cmd)
			if err != nil {
				return out, fmt.Errorf("%w: %s", err, stderr)
			}
			return out, nil
		}
	}

	// 2. Identify binary and destination path on remote
	pathDetectScript := `
BIN=""
for p in /usr/local/bin/xray /usr/bin/xray $(which xray 2>/dev/null); do
    if [ -x "$p" ]; then
        BIN="$p"
        break
    fi
done

CONF=""
if command -v systemctl >/dev/null 2>&1; then
    UNIT_CONF=$(systemctl cat xray 2>/dev/null | grep -E "ExecStart=.*(-c|-config)" | head -n 1 | sed -E 's/.*(-c|-config)[ =]+//; s/ .*//' || true)
    if [ -f "$UNIT_CONF" ]; then
        CONF="$UNIT_CONF"
    fi
fi

if [ -z "$CONF" ]; then
    for c in /usr/local/etc/xray/config.json /etc/xray/config.json; do
        if [ -f "$c" ]; then
            CONF="$c"
            break
        fi
    done
fi

if [ -z "$CONF" ]; then
    CONF="/usr/local/etc/xray/config.json"
fi

echo "BIN:$BIN"
echo "CONF:$CONF"
`
	detOut, err := runner(pathDetectScript)
	if err != nil {
		return nil, fmt.Errorf("探测远程路径失败: %w", err)
	}

	binPath := ""
	confPath := "/usr/local/etc/xray/config.json"
	for _, l := range strings.Split(detOut, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "BIN:") {
			binPath = strings.TrimPrefix(l, "BIN:")
		} else if strings.HasPrefix(l, "CONF:") {
			detectedConf := strings.TrimPrefix(l, "CONF:")
			if detectedConf != "" {
				confPath = detectedConf
			}
		}
	}

	// binPath / confPath 来自**远端输出**（systemctl cat 的 ExecStart 行），
	// 属不可信输入：被入侵的远端只要在 unit 文件里放一个带引号的路径，
	// 就能闭合下方脚本的双引号，把命令注入到**控制端**执行。
	// 白名单校验，不合法一律退回已知安全默认值（功能略降但边界守住）。
	binPath = sanitizeRemotePath(binPath, "")
	confPath = sanitizeRemotePath(confPath, "/usr/local/etc/xray/config.json")

	// 3. Write temp config & test on remote host
	applyScript := buildApplyScript(newConfigRaw, binPath, confPath)

	out, err := runner(applyScript)
	if err != nil {
		if strings.Contains(out, "TEST_FAILED:") {
			testErrMsg := strings.TrimPrefix(out, "TEST_FAILED:")
			return nil, fmt.Errorf("Xray 配置文件测试未通过，配置未被修改:\n%s", strings.TrimSpace(testErrMsg))
		}
		return nil, fmt.Errorf("写入远程配置失败: %w", err)
	}

	// 4. Optionally restart service
	if autoRestart {
		restartScript := `
if command -v timeout >/dev/null 2>&1; then
    timeout 10s systemctl restart xray 2>/dev/null || timeout 10s rc-service xray restart 2>/dev/null || true
else
    systemctl restart xray 2>/dev/null || rc-service xray restart 2>/dev/null || true
fi
`
		_, _ = runner(restartScript)
	}

	// 5. Re-inspect and return updated info
	return InspectServerXray(ctx, server, rawCredential, agentRunner)
}

// sanitizeRemotePath 校验来自远端的路径是否可以安全使用。
//
// 只接受「绝对路径 + 安全字符集」：任何 shell 元字符、引号、空格、反斜杠一律拒绝，
// 宁可退回默认值（功能降级）也不能让远端内容进入控制端 shell。
// fallback 为空串表示该值可选（留空即不执行二进制测试）。
func sanitizeRemotePath(raw, fallback string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return fallback
	}
	if !strings.HasPrefix(p, "/") || len(p) > 512 {
		return fallback
	}
	for _, c := range p {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '/' || c == '.' || c == '-' || c == '_':
		default:
			return fallback
		}
	}
	if strings.Contains(p, "..") {
		return fallback
	}
	return p
}

// shellQuote 用单引号包裹值并转义其中的单引号。
//
// 双引号不足以保护 shell：$()、反引号在 "..." 内仍会被求值。
// 单引号内不做任何展开，唯一要处理的是值里的单引号本身。
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// buildApplyScript 生成远端「配置语法校验 + 应用」脚本。
//
// 独立成函数以便直接对它做命令注入回归测试。
// bin/conf 已在调用处做过白名单校验，这里再叠一层 shell 引用作为纵深防御：
// 将来若新增调用点绕过校验，也不会直接退化成注入。
func buildApplyScript(newConfigRaw, binPath, confPath string) string {
	bin := shellQuote(binPath)
	conf := shellQuote(confPath)
	return fmt.Sprintf(`
set -e
mkdir -p /tmp/qy_xray_test_dir
cat << 'EOF' > /tmp/qy_xray_test_dir/config.json
%s
EOF

# If xray binary exists, test configuration syntax
if [ -n %s ] && [ -x %s ]; then
    TO_CMD=""
    if command -v timeout >/dev/null 2>&1; then
        TO_CMD="timeout 5s"
    fi
    TEST_OUT=$($TO_CMD %s run -test -c /tmp/qy_xray_test_dir/config.json 2>&1 || $TO_CMD %s -test -config /tmp/qy_xray_test_dir/config.json 2>&1 || true)
    if echo "$TEST_OUT" | grep -iq "failed"; then
        echo "TEST_FAILED:$TEST_OUT"
        rm -rf /tmp/qy_xray_test_dir
        exit 1
    fi
fi

# Ensure target directory exists
mkdir -p "$(dirname %s)"

# Backup existing config
if [ -f %s ]; then
    cp -f %s %s.bak.$(date +%%s) 2>/dev/null || true
fi

# Apply new config
cp -f /tmp/qy_xray_test_dir/config.json %s
chmod 600 %s
rm -rf /tmp/qy_xray_test_dir

echo "APPLY_OK"
`, newConfigRaw, bin, bin, bin, bin, conf, conf, conf, conf, conf, conf)
}
