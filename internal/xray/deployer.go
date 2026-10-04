package xray

import (
	"context"
	"fmt"
	"strings"
	"time"

	"qy-xray/internal/config"
	"qy-xray/internal/model"
	"qy-xray/internal/ssh"
)

// DeployOptions holds options for deploying an Xray node to a remote server
type DeployOptions struct {
	Server        *model.Server
	RawCredential string
	Port          int
	Subdomain     string
	DestSNI       string
	XrayVersion   string
	CryptoService *config.CryptoService
	LogFunc       func(msg string)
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
		opts.DestSNI = "itunes.apple.com"
	}

	// 1. Validate NAT Port Range restriction
	if opts.Server.NetworkType == model.NetworkTypeIPv4NAT {
		log("[1/6] 正在校验 IPv4 NAT 端口约束...")
		if !model.IsPortAllowed(opts.Port, opts.Server.NATPortRange) {
			return nil, fmt.Errorf("部署失败: 端口 %d 不在允许的 NAT 端口段 [%s] 内", opts.Port, opts.Server.NATPortRange)
		}
		log("✔ 端口 %d 符合 NAT 端口段分配规则", opts.Port)
	}

	// 2. Establish SSH connection
	log("[2/6] 正在建立 SSH 远程安全通道 (%s:%d)...", opts.Server.Host, opts.Server.SSHPort)
	client, err := ssh.Dial(opts.Server, opts.RawCredential, 12*time.Second)
	if err != nil {
		return nil, fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer client.Close()
	log("✔ SSH 握手成功，已建立远程会话")

	// 3. Inspect Remote Environment & NAT64 injection
	log("[3/6] 正在探测目标系统架构与网络环境...")
	inspector := ssh.NewInspector(client)
	sysInfo, err := inspector.Inspect()
	if err != nil {
		return nil, fmt.Errorf("探测系统环境失败: %w", err)
	}
	log("✔ 检测到 OS: %s, 架构: %s (Xray包架构: %s)", sysInfo.OS, sysInfo.Arch, sysInfo.XrayArch)

	// If IPv6-Only or GitHub unreachable, setup NAT64
	if opts.Server.NetworkType == model.NetworkTypeIPv6Only || (!sysInfo.HasIPv4 && sysInfo.HasIPv6) {
		log("ℹ 检测为纯 IPv6 环境，正在检查 GitHub 连通性与配置 NAT64...")
		injected, err := inspector.SetupNAT64IfNeeded()
		if err != nil {
			return nil, fmt.Errorf("配置 NAT64 失败: %w", err)
		}
		if injected {
			log("✔ 已自动注入公共 NAT64 DNS，GitHub 访问畅通")
		}
	}

	// Check if port is available on the remote host
	available, err := inspector.IsPortAvailable(opts.Port)
	if err != nil || !available {
		log("⚠ 警告: 端口 %d 在远程主机上似乎已被占用或处于监听状态", opts.Port)
	}

	// 4. Download and Install Xray binary
	log("[4/6] 正在远端下载并安装 Xray-core (%s)...", opts.XrayVersion)
	installScript := fmt.Sprintf(`
set -e
ARCH="%s"
VERSION="%s"
mkdir -p /tmp/xray_install
cd /tmp/xray_install

# 补齐必要工具
if command -v apt-get >/dev/null 2>&1; then
    apt-get update -qq >/dev/null 2>&1 || true
    apt-get install -y -qq curl unzip wget >/dev/null 2>&1 || true
elif command -v yum >/dev/null 2>&1; then
    yum install -y -q curl unzip wget >/dev/null 2>&1 || true
elif command -v apk >/dev/null 2>&1; then
    apk add --no-cache curl unzip wget >/dev/null 2>&1 || true
fi

DOWNLOAD_URL="https://github.com/XTLS/Xray-core/releases/download/${VERSION}/Xray-linux-${ARCH}.zip"
# 若直连慢则使用备用加速源
curl -L -s -m 60 -f -o xray.zip "${DOWNLOAD_URL}" || curl -L -s -m 60 -f -o xray.zip "https://ghproxy.net/${DOWNLOAD_URL}"

unzip -o -q xray.zip
mkdir -p /usr/local/bin /usr/local/etc/xray
cp -f xray /usr/local/bin/xray
chmod 755 /usr/local/bin/xray

cd /
rm -rf /tmp/xray_install
`, sysInfo.XrayArch, opts.XrayVersion)

	err = client.RunStream(installScript, func(line string) {
		log("  [远端] %s", line)
	}, func(line string) {
		log("  [远端错误] %s", line)
	})
	if err != nil {
		return nil, fmt.Errorf("安装 Xray-core 二进制失败: %w", err)
	}
	log("✔ Xray-core 二进制安装成功并已部署至 /usr/local/bin/xray")

	// 5. Generate Reality Keypair and Configuration
	log("[5/6] 正在本地生成 x25519 密钥对并下发 Reality 配置...")
	keyPair, err := GenerateRealityKeyPair()
	if err != nil {
		return nil, fmt.Errorf("生成 Reality 密钥失败: %w", err)
	}
	nodeUUID := GenerateUUID()
	shortID := GenerateShortID()

	cfgJSON, err := GenerateRealityConfig(opts.Port, nodeUUID, opts.DestSNI, keyPair.PrivateKey, shortID)
	if err != nil {
		return nil, fmt.Errorf("生成 Xray 配置文件失败: %w", err)
	}

	// Write config and systemd unit file
	serviceSetupScript := fmt.Sprintf(`
set -e
cat << 'EOF' > /usr/local/etc/xray/config.json
%s
EOF
chmod 600 /usr/local/etc/xray/config.json

cat << 'EOF' > /etc/systemd/system/xray.service
[Unit]
Description=Xray Service
Documentation=https://github.com/xtls
After=network.target nss-lookup.target

[Service]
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

# 自动放行防火墙端口
if command -v ufw >/dev/null 2>&1 && ufw status | grep -q "active"; then
    ufw allow %d/tcp >/dev/null 2>&1 || true
fi
if command -v firewall-cmd >/dev/null 2>&1 && systemctl is-active firewalld >/dev/null 2>&1; then
    firewall-cmd --add-port=%d/tcp --permanent >/dev/null 2>&1 || true
    firewall-cmd --reload >/dev/null 2>&1 || true
fi
if command -v iptables >/dev/null 2>&1; then
    iptables -I INPUT -p tcp --dport %d -j ACCEPT >/dev/null 2>&1 || true
fi

systemctl daemon-reload
systemctl enable xray >/dev/null 2>&1 || true
systemctl restart xray
`, cfgJSON, opts.Port, opts.Port, opts.Port)

	_, _, err = client.Run(serviceSetupScript)
	if err != nil {
		return nil, fmt.Errorf("配置并启动 systemd 服务失败: %w", err)
	}

	// 6. Verify Service Status
	log("[6/6] 正在校验 Xray 服务运行状态...")
	statusOut, _, err := client.Run("systemctl is-active xray")
	isActive := strings.TrimSpace(statusOut) == "active"
	if !isActive {
		journalOut, _, _ := client.Run("journalctl -u xray -n 20 --no-pager")
		return nil, fmt.Errorf("Xray 启动失败，最近日志:\n%s", journalOut)
	}
	log("✔ Xray 服务状态: active (running)")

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
		NodeName:  opts.Server.Name,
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
func (d *DeployOrchestrator) Uninstall(ctx context.Context, server *model.Server, rawCredential string) error {
	client, err := ssh.Dial(server, rawCredential, 12*time.Second)
	if err != nil {
		return fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer client.Close()

	uninstallScript := `
systemctl stop xray >/dev/null 2>&1 || true
systemctl disable xray >/dev/null 2>&1 || true
rm -f /etc/systemd/system/xray.service
systemctl daemon-reload >/dev/null 2>&1 || true
rm -rf /etc/xray
rm -f /usr/local/bin/xray
`
	_, _, err = client.Run(uninstallScript)
	if err != nil {
		return fmt.Errorf("执行远程卸载脚本失败: %w", err)
	}
	return nil
}

// ControlService controls the remote Xray systemd service ("start", "stop", "restart")
func (d *DeployOrchestrator) ControlService(ctx context.Context, server *model.Server, rawCredential string, action string) (bool, error) {
	client, err := ssh.Dial(server, rawCredential, 12*time.Second)
	if err != nil {
		return false, fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer client.Close()

	var cmd string
	switch action {
	case "start":
		cmd = "systemctl start xray && systemctl is-active xray"
	case "stop":
		cmd = "systemctl stop xray"
	case "restart":
		cmd = "systemctl restart xray && systemctl is-active xray"
	default:
		return false, fmt.Errorf("不支持的控制指令: %s", action)
	}

	out, _, err := client.Run(cmd)
	if action == "stop" {
		return false, err
	}
	isActive := strings.TrimSpace(out) == "active"
	return isActive, err
}
