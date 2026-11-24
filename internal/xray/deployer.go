package xray

import (
	"context"
	"fmt"
	"strings"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/proxycore"
	"qy-dash/internal/ssh"
)

// DeployOptions holds options for deploying an Xray node to a remote server
type DeployOptions struct {
	Server        *model.Server
	RawCredential string
	Port          int
	Subdomain     string
	DestSNI       string
	EnableBBR     bool
	XrayVersion   string
	CryptoService *config.CryptoService
	LogFunc       func(msg string)
	AgentRunner   func(script string) (string, error)
	BeforeInstall func() error
	ExtraClients  []VLESSClient
}

// DeployResult holds the outcome of a successful deployment
type DeployResult struct {
	Node      *model.XrayNode
	ShareLink string
}

// DeployOrchestrator orchestrates the remote deployment of an Xray node
type DeployOrchestrator struct{}

func NewDeployOrchestrator() *DeployOrchestrator {
	return &DeployOrchestrator{}
}

func (d *DeployOrchestrator) Deploy(ctx context.Context, opts DeployOptions) (*DeployResult, error) {
	log := func(format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		if opts.LogFunc != nil {
			opts.LogFunc(msg)
		}
	}

	if opts.XrayVersion == "" {
		opts.XrayVersion = "v1.8.24"
	}
	if opts.DestSNI == "" {
		opts.DestSNI = DefaultDestSNI
	}

	if opts.Server == nil || opts.CryptoService == nil {
		return nil, fmt.Errorf("缺少服务器或加密服务")
	}
	if opts.Port < 1 || opts.Port > 65535 {
		return nil, fmt.Errorf("Reality TCP 端口必须在 1-65535 之间")
	}

	// 1. Validate NAT Port Range restriction
	if opts.Server.NetworkType == model.NetworkTypeIPv4NAT {
		log("[1/6] 正在校验 IPv4 NAT 端口约束...")
		if !model.IsPortAllowed(opts.Port, opts.Server.NATPortRange) {
			return nil, fmt.Errorf("部署失败: 端口 %d 不在允许的 NAT 端口段 [%s] 内", opts.Port, opts.Server.NATPortRange)
		}
		log("✔ 端口 %d 符合 NAT 端口段分配规则", opts.Port)
	}

	// Validate generated Reality configuration before removing a working core.
	log("[校验] 正在本地生成 x25519 密钥对与 Reality 配置...")
	keyPair, err := GenerateRealityKeyPair()
	if err != nil {
		return nil, fmt.Errorf("生成 Reality 密钥失败: %w", err)
	}
	nodeUUID := GenerateUUID()
	shortID, err := GenerateShortID()
	if err != nil {
		return nil, err
	}

	cfgJSON, err := GenerateRealityConfigWithClients(opts.Port, nodeUUID, opts.DestSNI, keyPair.PrivateKey, shortID, opts.ExtraClients)
	if err != nil {
		return nil, fmt.Errorf("生成 Xray 配置文件失败: %w", err)
	}

	var runner func(cmd string) (string, error)
	var xrayArch string

	if opts.AgentRunner != nil {
		log("[2/6] 正在通过 Agent 专属安全隧道建立执行通道 (0-RTT)...")
		runner = opts.AgentRunner
		log("✔ Agent 隧道就绪，无需 SSH 密码或入站开放端口")

		log("[3/6] 正在探测目标系统架构与网络环境...")
		archOut, err := runner("uname -m")
		if err != nil {
			return nil, fmt.Errorf("通过 Agent 探测系统架构失败: %w", err)
		}
		archStr := strings.ToLower(strings.TrimSpace(archOut))
		xrayArch = "64"
		if strings.Contains(archStr, "aarch64") || strings.Contains(archStr, "arm64") {
			xrayArch = "arm64-v8a"
		} else if strings.Contains(archStr, "armv7") {
			xrayArch = "arm32-v7a"
		}
		log("✔ 检测到系统架构: %s (Xray包架构: %s)", archStr, xrayArch)

		// Check IPv6-only or external reachability, and setup NAT64 if GitHub is unreachable
		log("ℹ 正在探测 VPS 对 GitHub 与外部资源的连通性...")
		// 与 SSH 路径共用同一脚本（追加去重，不覆盖既有 DNS）
		nat64Script := `
if ! curl -I -s -m 5 https://github.com >/dev/null 2>&1; then
    echo "ℹ GitHub 直连超时，正在配置公共 NAT64/DNS64 域名解析..."
fi
` + ssh.NAT64DNSScript
		if out, err := runner(nat64Script); err == nil {
			trimmed := strings.TrimSpace(out)
			if trimmed != "" {
				log("✔ %s", trimmed)
			} else {
				log("✔ 外部网络与 DNS 状态就绪")
			}
		}
	} else {
		if opts.RawCredential == "" {
			return nil, fmt.Errorf("目标主机未连接 Agent，且未配置 SSH 登录凭证")
		}
		log("[2/6] 正在建立 SSH 远程安全通道 (%s:%d)...", opts.Server.Host, opts.Server.SSHPort)
		client, err := ssh.DialContext(ctx, opts.Server, opts.RawCredential, 12*time.Second)
		if err != nil {
			return nil, fmt.Errorf("SSH 连接失败: %w", err)
		}
		defer client.Close()
		log("✔ SSH 握手成功，已建立远程会话")

		log("[3/6] 正在探测目标系统架构与网络环境...")
		inspector := ssh.NewInspector(client)
		sysInfo, err := inspector.Inspect()
		if err != nil {
			return nil, fmt.Errorf("探测系统环境失败: %w", err)
		}
		xrayArch = sysInfo.XrayArch
		log("✔ 检测到 OS: %s, 架构: %s (Xray包架构: %s)", sysInfo.OS, sysInfo.Arch, sysInfo.XrayArch)

		// Check GitHub connectivity and setup NAT64 if needed
		injected, err := inspector.SetupNAT64IfNeeded()
		if err != nil {
			log("⚠ 配置 NAT64 遇到警告: %v", err)
		} else if injected {
			log("✔ 已自动注入公共 NAT64 DNS，GitHub 访问畅通")
		}

		// 透传 ctx：部署脚本含 4 个 `curl -m 60`，最坏 240 秒。
		// 不接 ctx 的话上层超时形同虚设，请求也无法被取消。
		runner = func(cmd string) (string, error) {
			out, stderr, err := client.RunContext(ctx, cmd)
			if err != nil {
				return out, fmt.Errorf("%w: %s", err, stderr)
			}
			return out, nil
		}
	}

	if opts.BeforeInstall != nil {
		if err := opts.BeforeInstall(); err != nil {
			return nil, err
		}
	}
	// 4. Download and Install Xray binary
	log("[4/6] 正在远端下载并安装 Xray-core (%s)...", opts.XrayVersion)
	installScript := fmt.Sprintf(`
set -e
ARCH="%s"
VERSION="%s"
mkdir -p /tmp/xray_install
cd /tmp/xray_install

echo "准备检查并补齐安装工具 (curl, unzip, wget)..."
if ! command -v curl >/dev/null 2>&1 || ! command -v unzip >/dev/null 2>&1; then
    PKGS="ca-certificates"
    if ! command -v curl >/dev/null 2>&1; then PKGS="$PKGS curl wget"; fi
    if ! command -v unzip >/dev/null 2>&1; then PKGS="$PKGS unzip"; fi
    if command -v apt-get >/dev/null 2>&1; then
        apt-get update -qq >/dev/null 2>&1 || true
        apt-get install -y -qq $PKGS >/dev/null 2>&1 || true
    elif command -v dnf >/dev/null 2>&1; then
        dnf install -y -q --setopt=timeout=10 $PKGS >/dev/null 2>&1 || true
    elif command -v microdnf >/dev/null 2>&1; then
        microdnf install -y $PKGS >/dev/null 2>&1 || true
    elif command -v yum >/dev/null 2>&1; then
        yum install -y -q --setopt=timeout=10 --setopt=retries=1 $PKGS >/dev/null 2>&1 || true
    elif command -v apk >/dev/null 2>&1; then
        apk add --no-cache $PKGS >/dev/null 2>&1 || true
    elif command -v zypper >/dev/null 2>&1; then
        zypper --non-interactive install --no-recommends $PKGS >/dev/null 2>&1 || true
    elif command -v pacman >/dev/null 2>&1; then
        pacman -Sy --noconfirm --needed $PKGS >/dev/null 2>&1 || true
    fi
fi

TARGET_FILE="Xray-linux-${ARCH}.zip"
DOWNLOAD_SUCCESS=0

# 多镜像高可用下载链路 (官方源 -> 全球加速镜像 -> 境内加速镜像)
for URL in \
    "https://github.com/XTLS/Xray-core/releases/download/${VERSION}/${TARGET_FILE}" \
    "https://gh-proxy.com/https://github.com/XTLS/Xray-core/releases/download/${VERSION}/${TARGET_FILE}" \
    "https://ghproxy.net/https://github.com/XTLS/Xray-core/releases/download/${VERSION}/${TARGET_FILE}" \
    "https://github.moeyy.xyz/https://github.com/XTLS/Xray-core/releases/download/${VERSION}/${TARGET_FILE}"; do
    echo "正在尝试从镜像下载: ${URL}"
    rm -f xray.zip
    if curl -f -L --show-error -m 60 --connect-timeout 8 -o xray.zip "${URL}"; then
        if [ -s xray.zip ]; then
            if command -v unzip >/dev/null 2>&1 && unzip -t xray.zip >/dev/null 2>&1; then
                DOWNLOAD_SUCCESS=1
                echo "✔ 下载校验成功: ${URL}"
                break
            elif command -v python3 >/dev/null 2>&1 && python3 -c "import zipfile; zipfile.ZipFile('xray.zip').testzip()" >/dev/null 2>&1; then
                DOWNLOAD_SUCCESS=1
                echo "✔ 下载校验成功 (Python): ${URL}"
                break
            fi
        fi
    fi
    echo "⚠ 当前源下载或校验未通过，尝试下一个备用镜像..."
done

if [ "$DOWNLOAD_SUCCESS" -ne 1 ]; then
    echo "❌ 所有下载镜像均未成功，请检查目标主机网络连通性或 DNS"
    exit 1
fi

echo "正在解压并部署 Xray-core 二进制..."
if command -v unzip >/dev/null 2>&1; then
    unzip -o -q xray.zip
elif command -v python3 >/dev/null 2>&1; then
    python3 -m zipfile -e xray.zip .
elif command -v python >/dev/null 2>&1; then
    python -m zipfile -e xray.zip .
else
    echo "❌ 缺少解压工具 unzip"
    exit 1
fi

mkdir -p /usr/local/bin /usr/local/etc/xray /usr/local/share/xray
cp -f xray /usr/local/bin/xray
chmod 755 /usr/local/bin/xray
if command -v restorecon >/dev/null 2>&1; then
    restorecon -F /usr/local/bin/xray >/dev/null 2>&1 || true
fi
if [ -f geoip.dat ]; then
    cp -f geoip.dat /usr/local/share/xray/ 2>/dev/null || true
    cp -f geoip.dat /usr/local/bin/ 2>/dev/null || true
fi
if [ -f geosite.dat ]; then
    cp -f geosite.dat /usr/local/share/xray/ 2>/dev/null || true
    cp -f geosite.dat /usr/local/bin/ 2>/dev/null || true
fi

cd /
rm -rf /tmp/xray_install
echo "✔ Xray-core 二进制已部署至 /usr/local/bin/xray"
`, xrayArch, opts.XrayVersion)

	out, err := runner(installScript)
	if strings.TrimSpace(out) != "" {
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			if l := strings.TrimSpace(line); l != "" {
				log("  [远端] %s", l)
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("安装 Xray-core 二进制失败: %w", err)
	}
	log("✔ Xray-core 二进制安装成功并已部署至 /usr/local/bin/xray")

	log("[5/6] 下发 Reality 配置并安装服务...")
	// Write config and service unit file
	serviceSetupScript := fmt.Sprintf(`
set -e
mkdir -p /usr/local/etc/xray
# 覆盖前先备份既有配置：后续步骤失败时据此恢复。
# 只备份被覆盖的文件，不做「删干净」——若本机原本就有可运行的部署，
# 删干净反而比留着新配置更糟。
if [ -f /usr/local/etc/xray/config.json ]; then
    cp -p /usr/local/etc/xray/config.json /usr/local/etc/xray/config.json.qy-bak || true
fi
cat << 'EOF' > /usr/local/etc/xray/config.json
%s
EOF
chmod 600 /usr/local/etc/xray/config.json

# 自动放行防火墙端口
if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "active"; then
    ufw allow %d/tcp >/dev/null 2>&1 || true
fi
if command -v firewall-cmd >/dev/null 2>&1 && command -v systemctl >/dev/null 2>&1 && systemctl is-active firewalld >/dev/null 2>&1; then
    firewall-cmd --add-port=%d/tcp --permanent >/dev/null 2>&1 || true
    firewall-cmd --reload >/dev/null 2>&1 || true
fi
if command -v iptables >/dev/null 2>&1; then
    iptables -I INPUT -p tcp --dport %d -j ACCEPT >/dev/null 2>&1 || true
fi

# 识别系统守护类型 (Systemd vs OpenRC)
if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
	 systemctl stop sing-box >/dev/null 2>&1 || true
	 systemctl disable sing-box >/dev/null 2>&1 || true
    mkdir -p /etc/systemd/system
    cat << 'EOF' > /etc/systemd/system/xray.service
[Unit]
Description=Xray Service
Documentation=https://github.com/xtls
After=network.target nss-lookup.target

[Service]
Environment="XRAY_LOCATION_ASSET=/usr/local/share/xray"
User=root
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_BIND_SERVICE
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ExecStart=/usr/local/bin/xray run -config /usr/local/etc/xray/config.json
Restart=on-failure
RestartPreventExitStatus=23
LimitNPROC=10000
LimitNOFILE=1000000

[Install]
WantedBy=multi-user.target
EOF

    if command -v restorecon >/dev/null 2>&1; then
        restorecon -F /etc/systemd/system/xray.service >/dev/null 2>&1 || true
    fi
    systemctl daemon-reload
    systemctl enable xray >/dev/null 2>&1 || true
    systemctl restart xray

elif [ -f /sbin/openrc-run ] || command -v rc-service >/dev/null 2>&1; then
	 rc-service sing-box stop >/dev/null 2>&1 || true
    mkdir -p /etc/init.d /var/log
    if [ -x /sbin/supervise-daemon ] || command -v supervise-daemon >/dev/null 2>&1; then
        cat << 'EOF' > /etc/init.d/xray
#!/sbin/openrc-run

name="xray"
description="Xray Service"
supervisor="supervise-daemon"
command="/usr/local/bin/xray"
command_args="run -config /usr/local/etc/xray/config.json"
supervise_daemon_args="--stdout /var/log/xray.log --stderr /var/log/xray.log"

depend() {
    need net
    after firewall
}
EOF
    else
        cat << 'EOF' > /etc/init.d/xray
#!/sbin/openrc-run

name="xray"
description="Xray Service"
command="/usr/local/bin/xray"
command_args="run -config /usr/local/etc/xray/config.json"
command_background=true
pidfile="/run/xray.pid"
output_log="/var/log/xray.log"
error_log="/var/log/xray.log"

depend() {
    need net
    after firewall
}
EOF
    fi

    chmod 755 /etc/init.d/xray
    rc-update add xray default >/dev/null 2>&1 || true
    rc-service xray restart >/dev/null 2>&1 || rc-service xray start >/dev/null 2>&1

else
    mkdir -p /var/log
	pkill -x sing-box >/dev/null 2>&1 || true
    pkill -x xray >/dev/null 2>&1 || true
    nohup /usr/local/bin/xray run -config /usr/local/etc/xray/config.json >/var/log/xray.log 2>&1 &
fi
`, cfgJSON, opts.Port, opts.Port, opts.Port)

	_, err = runner(serviceSetupScript)
	if err != nil {
		return nil, fmt.Errorf("配置并启动 Xray 守护服务失败: %w", err)
	}

	// 6. Verify Service Status
	log("[6/6] 正在校验 Xray 服务运行状态...")
	statusCheckScript := `
if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
    systemctl is-active xray 2>/dev/null || echo "inactive"
elif command -v rc-service >/dev/null 2>&1; then
    if rc-service xray status >/dev/null 2>&1; then
        echo "active"
    else
        echo "inactive"
    fi
elif pgrep -x xray >/dev/null 2>&1; then
    echo "active"
else
    echo "inactive"
fi
`
	statusOut, _ := runner(statusCheckScript)
	isActive := strings.TrimSpace(statusOut) == "active"
	if !isActive {
		logDumpScript := `
if [ -d /run/systemd/system ] && command -v journalctl >/dev/null 2>&1; then
    journalctl -u xray -n 20 --no-pager 2>/dev/null || true
elif [ -f /var/log/xray.log ]; then
    tail -n 20 /var/log/xray.log 2>/dev/null || true
fi
/usr/local/bin/xray run -test -config /usr/local/etc/xray/config.json 2>&1 || true
`
		dumpOut, _ := runner(logDumpScript)

		// 回滚：恢复被覆盖的既有配置并重启服务。
		// 没有备份说明这是首次部署，无可回滚——此时保留新配置仅供排查。
		rollbackScript := `
if [ -f /usr/local/etc/xray/config.json.qy-bak ]; then
    cp -p /usr/local/etc/xray/config.json.qy-bak /usr/local/etc/xray/config.json
    rm -f /usr/local/etc/xray/config.json.qy-bak
    if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
        systemctl restart xray >/dev/null 2>&1 || true
    elif command -v rc-service >/dev/null 2>&1; then
        rc-service xray restart >/dev/null 2>&1 || true
    elif pgrep -x xray >/dev/null 2>&1; then
        pkill -x xray >/dev/null 2>&1 || true
        /usr/local/bin/xray -config /usr/local/etc/xray/config.json >/var/log/xray.log 2>&1 &
    fi
    echo "ROLLBACK_RESTORED"
else
    echo "ROLLBACK_NO_BACKUP"
fi
`
		if out, rerr := runner(rollbackScript); rerr == nil && strings.Contains(out, "ROLLBACK_RESTORED") {
			log("✔ 检测到部署失败，已回滚到上一份可用配置并尝试重启服务")
		} else {
			log("⚠ 部署失败且无可回滚的旧配置（首次部署或旧配置已损坏），请手工检查远端状态")
		}

		return nil, fmt.Errorf("Xray 启动失败，最近日志 / 配置自检信息:\n%s", dumpOut)
	}
	log("✔ Xray 服务状态: active (running)")

	if opts.EnableBBR {
		_ = proxycore.EnableBBR(runner, func(format string, args ...any) {
			log(format, args...)
		})
	}

	// Determine connection host: Subdomain if provided, else VPS Host
	connHost := opts.Subdomain
	if connHost == "" {
		connHost = opts.Server.Host
	}

	shareLink := BuildRealityShareLink(ShareLinkParams{
		UUID:      nodeUUID,
		Host:      connHost,
		Port:      opts.Port,
		PublicKey: keyPair.PublicKey,
		ShortID:   shortID,
		SNI:       opts.DestSNI,
		NodeName:  opts.Server.FormattedNodeName(),
	})

	privKeyEnc, _ := opts.CryptoService.EncryptString(keyPair.PrivateKey)
	now := time.Now().UTC()

	node := &model.XrayNode{
		ServerID:            opts.Server.ID,
		Protocol:            model.ProtocolVLESSReality,
		ListenPort:          opts.Port,
		UUID:                nodeUUID,
		Flow:                "xtls-rprx-vision",
		ServerName:          opts.DestSNI,
		PublicKey:           keyPair.PublicKey,
		PrivateKeyEncrypted: privKeyEnc,
		ShortID:             shortID,
		Domain:              opts.Subdomain,
		ShareLink:           shareLink,
		IsRunning:           true,
		InstalledVersion:    opts.XrayVersion,
		LastDeployedAt:      &now,
	}

	log("✔ Xray 扩展部署成功完成！")
	return &DeployResult{
		Node:      node,
		ShareLink: shareLink,
	}, nil
}

// Uninstall removes the Xray service, binaries, and configurations from the remote host
func (d *DeployOrchestrator) Uninstall(ctx context.Context, server *model.Server, rawCredential string, agentRunner func(script string) (string, error)) error {
	uninstallScript := `
if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
    systemctl stop xray >/dev/null 2>&1 || true
    systemctl disable xray >/dev/null 2>&1 || true
    rm -f /etc/systemd/system/xray.service
    systemctl daemon-reload >/dev/null 2>&1 || true
elif [ -f /sbin/openrc-run ] || command -v rc-service >/dev/null 2>&1; then
    rc-service xray stop >/dev/null 2>&1 || true
    rc-update del xray default >/dev/null 2>&1 || true
    rm -f /etc/init.d/xray
else
    pkill -x xray >/dev/null 2>&1 || true
fi
rm -rf /usr/local/etc/xray /etc/xray
rm -f /usr/local/bin/xray /var/log/xray.log
`
	if agentRunner != nil {
		_, err := agentRunner(uninstallScript)
		return err
	}

	if rawCredential == "" {
		return fmt.Errorf("未配置 SSH 登录凭据且 Agent 处于离线状态")
	}

	client, err := ssh.DialContext(ctx, server, rawCredential, 12*time.Second)
	if err != nil {
		return fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer client.Close()

	_, _, err = client.RunContext(ctx, uninstallScript)
	if err != nil {
		return fmt.Errorf("执行远程卸载脚本失败: %w", err)
	}
	return nil
}

// UninstallAgent removes the qy-agent probe from a remote server: service unit,
// executable, config directory and logs.
//
// Self-bootstrap caveat: when the script is dispatched through the agent's own
// exec channel, tearing down the service kills the very process waiting for the
// command to return. The teardown is therefore detached via `nohup ... &` with a
// short sleep so the caller still receives a clean exit status.
func (d *DeployOrchestrator) UninstallAgent(ctx context.Context, server *model.Server, rawCredential string, agentRunner func(script string) (string, error)) error {
	// Body executed in every case; kept in a variable so the SSH path runs it
	// inline while the agent path detaches it.
	const teardown = `
if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
    systemctl stop qy-dash-agent >/dev/null 2>&1 || true
    systemctl stop qy-agent >/dev/null 2>&1 || true
    systemctl disable qy-dash-agent >/dev/null 2>&1 || true
    systemctl disable qy-agent >/dev/null 2>&1 || true
    rm -f /etc/systemd/system/qy-dash-agent.service /etc/systemd/system/qy-agent.service
    systemctl daemon-reload >/dev/null 2>&1 || true
elif [ -f /sbin/openrc-run ] || command -v rc-service >/dev/null 2>&1; then
    rc-service qy-dash-agent stop >/dev/null 2>&1 || true
    rc-service qy-agent stop >/dev/null 2>&1 || true
    rc-update del qy-dash-agent default >/dev/null 2>&1 || true
    rc-update del qy-agent default >/dev/null 2>&1 || true
    rm -f /etc/init.d/qy-dash-agent /etc/init.d/qy-agent
else
    pkill -f "qy-dash-agent" >/dev/null 2>&1 || true
    pkill -f "qy-agent" >/dev/null 2>&1 || true
fi
rm -f /usr/local/bin/qy-dash-agent /usr/local/bin/qy-agent
rm -f /var/log/qy-dash-agent.log /var/log/qy-agent.log
rm -rf /etc/qy-dash-agent /etc/qy-agent
rm -f /root/.qy-agent/client.id
`

	if agentRunner != nil {
		// Detach so killing qy-agent does not truncate our own response.
		// 1. Background teardown sleeps 2 seconds BEFORE stopping the service,
		//    giving qy-agent enough time to send the confirmation frame back to the panel.
		// 2. Under systemd, prefer systemd-run to spawn in an independent transient unit
		//    so stopping qy-agent.service does not kill the teardown process via cgroup.
		// 3. Foreground script immediately prints confirmation and exits cleanly with 0.
		escapedTeardown := strings.ReplaceAll(teardown, "'", `'\''`)
		script := `if command -v systemd-run >/dev/null 2>&1; then
    systemd-run --description="qy-agent self teardown" sh -c 'sleep 2; ` + escapedTeardown + `' >/dev/null 2>&1 || nohup sh -c 'sleep 2; ` + escapedTeardown + `' >/dev/null 2>&1 &
else
    nohup sh -c 'sleep 2; ` + escapedTeardown + `' >/dev/null 2>&1 &
fi
echo QY_AGENT_UNINSTALL_SCHEDULED`
		_, err := agentRunner(script)
		return err
	}

	if rawCredential == "" {
		return fmt.Errorf("未配置 SSH 登录凭据且 Agent 处于离线状态")
	}

	client, err := ssh.DialContext(ctx, server, rawCredential, 12*time.Second)
	if err != nil {
		return fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer client.Close()

	if _, _, err := client.RunContext(ctx, teardown); err != nil {
		return fmt.Errorf("执行远程卸载脚本失败: %w", err)
	}
	return nil
}

// ControlService controls the remote Xray service ("start", "stop", "restart")
func (d *DeployOrchestrator) ControlService(ctx context.Context, server *model.Server, rawCredential string, action string, agentRunner func(script string) (string, error)) (bool, error) {
	var cmd string
	switch action {
	case "start":
		cmd = `
if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
    systemctl start xray && systemctl is-active xray
elif command -v rc-service >/dev/null 2>&1; then
    rc-service xray start >/dev/null 2>&1 || rc-service xray restart >/dev/null 2>&1
    rc-service xray status >/dev/null 2>&1 && echo "active" || echo "inactive"
else
    pkill -x xray >/dev/null 2>&1 || true
    nohup /usr/local/bin/xray run -config /usr/local/etc/xray/config.json >/var/log/xray.log 2>&1 &
    sleep 1
    pgrep -x xray >/dev/null 2>&1 && echo "active" || echo "inactive"
fi`
	case "stop":
		cmd = `
if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
    systemctl stop xray
elif command -v rc-service >/dev/null 2>&1; then
    rc-service xray stop >/dev/null 2>&1 || true
else
    pkill -x xray >/dev/null 2>&1 || true
fi`
	case "restart":
		cmd = `
if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
    systemctl restart xray && systemctl is-active xray
elif command -v rc-service >/dev/null 2>&1; then
    rc-service xray restart >/dev/null 2>&1 || rc-service xray start >/dev/null 2>&1
    rc-service xray status >/dev/null 2>&1 && echo "active" || echo "inactive"
else
    pkill -x xray >/dev/null 2>&1 || true
    nohup /usr/local/bin/xray run -config /usr/local/etc/xray/config.json >/var/log/xray.log 2>&1 &
    sleep 1
    pgrep -x xray >/dev/null 2>&1 && echo "active" || echo "inactive"
fi`
	default:
		return false, fmt.Errorf("不支持的控制指令: %s", action)
	}

	if agentRunner != nil {
		out, err := agentRunner(cmd)
		if action == "stop" {
			return false, err
		}
		return isServiceActive(out), err
	}

	if rawCredential == "" {
		return false, fmt.Errorf("未配置 SSH 登录凭据且 Agent 处于离线状态")
	}

	client, err := ssh.DialContext(ctx, server, rawCredential, 12*time.Second)
	if err != nil {
		return false, fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer client.Close()

	out, _, err := client.RunContext(ctx, cmd)
	if action == "stop" {
		return false, err
	}
	return isServiceActive(out), err
}

// isServiceActive 判断命令输出中是否有**整行等于 active**。
//
// 不能用 strings.Contains(out, "active")：systemctl / rc-service 在服务停止时
// 输出的是 "inactive"，而 "inactive" 含有子串 "active"，会让已停止的服务
// 被误判为运行中——同文件另有两处用的是精确比较，三种写法语义不一致。
func isServiceActive(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "active" {
			return true
		}
	}
	return false
}
