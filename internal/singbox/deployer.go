package singbox

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"qy-xray/internal/config"
	"qy-xray/internal/model"
	"qy-xray/internal/xray"
)

type DeployOptions struct {
	Server          *model.Server
	RealityEnabled  bool
	HysteriaEnabled bool
	RealityPort     int
	HysteriaPort    int
	DestSNI         string
	Subdomain       string
	Version         string
	CryptoService   *config.CryptoService
	LogFunc         func(string)
	Runner          func(string) (string, error)
	// Preserve existing client identities during core migration and edits.
	ExistingReality  *model.XrayNode
	ExistingHysteria *model.XrayNode
}

type DeployResult struct {
	Nodes []*model.XrayNode
	Links []string
}

type DeployOrchestrator struct{}

func NewDeployOrchestrator() *DeployOrchestrator { return &DeployOrchestrator{} }

func (d *DeployOrchestrator) Deploy(ctx context.Context, opts DeployOptions) (*DeployResult, error) {
	_ = ctx
	log := func(format string, args ...any) {
		if opts.LogFunc != nil {
			opts.LogFunc(fmt.Sprintf(format, args...))
		}
	}
	if opts.Server == nil || opts.Runner == nil {
		return nil, fmt.Errorf("sing-box 部署需要在线 Agent 执行通道")
	}
	if opts.CryptoService == nil {
		return nil, fmt.Errorf("缺少凭据加密服务，拒绝以明文保存协议密钥")
	}
	if !opts.RealityEnabled && !opts.HysteriaEnabled {
		return nil, fmt.Errorf("至少需要选择一种部署协议")
	}
	if opts.Version == "" {
		opts.Version = DefaultVersion
	}
	if opts.DestSNI == "" {
		opts.DestSNI = xray.DefaultDestSNI
	}
	if opts.RealityEnabled && opts.HysteriaEnabled && opts.RealityPort == opts.HysteriaPort {
		return nil, fmt.Errorf("双协议部署请使用不同端口，便于防火墙与故障定位")
	}
	for label, port := range map[string]int{"VLESS Reality": opts.RealityPort, "Hysteria2": opts.HysteriaPort} {
		enabled := label == "VLESS Reality" && opts.RealityEnabled || label == "Hysteria2" && opts.HysteriaEnabled
		if enabled && (port < 1 || port > 65535) {
			return nil, fmt.Errorf("%s 端口必须在 1-65535 之间", label)
		}
		if enabled && opts.Server.NetworkType == model.NetworkTypeIPv4NAT && !model.IsPortAllowed(port, opts.Server.NATPortRange) {
			return nil, fmt.Errorf("%s 端口 %d 不在 NAT 端口段 [%s] 内", label, port, opts.Server.NATPortRange)
		}
	}

	connHost := strings.TrimSpace(opts.Subdomain)
	if connHost == "" {
		connHost = strings.TrimSpace(opts.Server.Host)
	}
	if !validServerName(connHost) {
		return nil, fmt.Errorf("缺少可用的公网连接地址，请等待 Agent 完成公网 IP 探测或填写子域名")
	}
	tlsName := connHost
	if opts.Subdomain != "" {
		tlsName = strings.TrimSpace(opts.Subdomain)
	}

	log("[1/7] 校验 sing-box 双协议参数与端口约束...")
	var realityCfg *RealityInboundOptions
	var hysteriaCfg *Hysteria2InboundOptions
	var realityPrivate, realityPublic, uuid, shortID, hyPassword string
	var err error
	if opts.RealityEnabled {
		if existing := opts.ExistingReality; existing != nil {
			if existing.UUID == "" || existing.PublicKey == "" || existing.ShortID == "" || len(existing.PrivateKeyEncrypted) == 0 {
				return nil, fmt.Errorf("现有 Reality 节点缺少可迁移的身份凭据，已拒绝静默轮换客户端密钥")
			}
			realityPrivate, err = opts.CryptoService.DecryptString(existing.PrivateKeyEncrypted)
			if err != nil {
				return nil, fmt.Errorf("无法解密现有 Reality 私钥，已保留原代理服务: %w", err)
			}
			if strings.TrimSpace(realityPrivate) == "" {
				return nil, fmt.Errorf("现有 Reality 私钥为空，已保留原代理服务")
			}
			realityPublic, uuid, shortID = existing.PublicKey, existing.UUID, existing.ShortID
			log("[1/7] 已读取现有 Reality 身份，将保留 UUID、密钥与客户端身份")
		} else {
			kp, keyErr := xray.GenerateRealityKeyPair()
			if keyErr != nil {
				return nil, keyErr
			}
			realityPrivate, realityPublic = kp.PrivateKey, kp.PublicKey
			uuid = xray.GenerateUUID()
			shortID, err = xray.GenerateShortID()
			if err != nil {
				return nil, err
			}
		}
		realityCfg = &RealityInboundOptions{Port: opts.RealityPort, UUID: uuid, Flow: "xtls-rprx-vision", ServerName: opts.DestSNI, PrivateKey: realityPrivate, ShortID: shortID}
	}
	if opts.HysteriaEnabled {
		if existing := opts.ExistingHysteria; existing != nil {
			if len(existing.CredentialEncrypted) == 0 {
				return nil, fmt.Errorf("现有 Hysteria2 节点缺少加密凭据，已拒绝轮换客户端密码")
			}
			hyPassword, err = opts.CryptoService.DecryptString(existing.CredentialEncrypted)
			if err != nil {
				return nil, fmt.Errorf("无法解密现有 Hysteria2 密码: %w", err)
			}
			if strings.TrimSpace(hyPassword) == "" {
				return nil, fmt.Errorf("现有 Hysteria2 密码为空，已拒绝轮换客户端密码")
			}
		} else {
			hyPassword, err = GeneratePassword()
			if err != nil {
				return nil, err
			}
		}
		hysteriaCfg = &Hysteria2InboundOptions{Port: opts.HysteriaPort, Password: hyPassword, ServerName: tlsName, CertificatePath: "/usr/local/etc/sing-box/tls.crt", KeyPath: "/usr/local/etc/sing-box/tls.key"}
	}

	cfgJSON, err := GenerateConfig(ConfigOptions{Reality: realityCfg, Hysteria: hysteriaCfg})
	if err != nil {
		return nil, err
	}

	log("[2/7] 探测目标架构并准备安装 sing-box %s...", opts.Version)
	archOut, err := opts.Runner("uname -m")
	if err != nil {
		return nil, fmt.Errorf("探测系统架构失败: %w", err)
	}
	arch := "amd64"
	archRaw := strings.ToLower(strings.TrimSpace(archOut))
	if strings.Contains(archRaw, "aarch64") || strings.Contains(archRaw, "arm64") {
		arch = "arm64"
	} else if strings.Contains(archRaw, "armv7") {
		arch = "armv7"
	}

	log("[3/7] 下载并校验 sing-box 核心...")
	installScript := fmt.Sprintf(`
set -e
VERSION="%s"
ARCH="%s"
WORK=/tmp/qy-sing-box-install
rm -rf "$WORK"
mkdir -p "$WORK" /usr/local/bin /usr/local/etc/sing-box
cd "$WORK"
if ! command -v curl >/dev/null 2>&1 || ! command -v tar >/dev/null 2>&1 || ! command -v openssl >/dev/null 2>&1; then
  if command -v apt-get >/dev/null 2>&1; then
    apt-get update -qq >/dev/null 2>&1 || true
    apt-get install -y -qq curl tar ca-certificates openssl >/dev/null 2>&1 || true
  elif command -v yum >/dev/null 2>&1; then
    yum install -y -q curl tar ca-certificates openssl >/dev/null 2>&1 || true
  elif command -v apk >/dev/null 2>&1; then
    apk add --no-cache curl tar ca-certificates openssl >/dev/null 2>&1 || true
  fi
fi
FILE="sing-box-${VERSION}-linux-${ARCH}.tar.gz"
OK=0
for URL in \
  "https://github.com/SagerNet/sing-box/releases/download/v${VERSION}/${FILE}" \
  "https://gh-proxy.com/https://github.com/SagerNet/sing-box/releases/download/v${VERSION}/${FILE}" \
  "https://ghproxy.net/https://github.com/SagerNet/sing-box/releases/download/v${VERSION}/${FILE}"; do
  rm -f sing-box.tar.gz
  if curl -fL --show-error -m 90 --connect-timeout 8 -o sing-box.tar.gz "$URL" && tar -tzf sing-box.tar.gz >/dev/null 2>&1; then
    OK=1
    break
  fi
done
if [ "$OK" -ne 1 ]; then
  echo "无法下载或校验 sing-box 发布包" >&2
  exit 1
fi
tar -xzf sing-box.tar.gz
BIN="$(find . -type f -name sing-box | head -n 1)"
test -n "$BIN"
install -m 755 "$BIN" /usr/local/bin/sing-box
/usr/local/bin/sing-box version
rm -rf "$WORK"
`, opts.Version, arch)
	if out, runErr := opts.Runner(installScript); runErr != nil {
		return nil, fmt.Errorf("安装 sing-box 失败: %w\n%s", runErr, strings.TrimSpace(out))
	}

	log("[4/7] 生成协议密钥、TLS 证书与 sing-box 配置...")
	certScript := ""
	if opts.HysteriaEnabled {
		san := "DNS:" + tlsName
		if net.ParseIP(tlsName) != nil {
			san = "IP:" + tlsName
		}
		certScript = fmt.Sprintf(`
openssl req -x509 -nodes -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
  -keyout /usr/local/etc/sing-box/tls.key -out /usr/local/etc/sing-box/tls.crt \
  -days 3650 -subj "/CN=%s" -addext "subjectAltName=%s" >/dev/null 2>&1
chmod 600 /usr/local/etc/sing-box/tls.key /usr/local/etc/sing-box/tls.crt
`, tlsName, san)
	}

	tcpPort, udpPort := 0, 0
	if opts.RealityEnabled {
		tcpPort = opts.RealityPort
	}
	if opts.HysteriaEnabled {
		udpPort = opts.HysteriaPort
	}
	serviceScript := fmt.Sprintf(`
set -e
mkdir -p /usr/local/etc/sing-box
if [ -f /usr/local/etc/sing-box/config.json ]; then
  cp -p /usr/local/etc/sing-box/config.json /usr/local/etc/sing-box/config.json.qy-bak
fi
cat << 'QY_SING_BOX_CONFIG' > /usr/local/etc/sing-box/config.json
%s
QY_SING_BOX_CONFIG
chmod 600 /usr/local/etc/sing-box/config.json
%s
/usr/local/bin/sing-box check -c /usr/local/etc/sing-box/config.json

TCP_PORT=%d
UDP_PORT=%d
if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q active; then
  [ "$TCP_PORT" -eq 0 ] || ufw allow "$TCP_PORT/tcp" >/dev/null 2>&1 || true
  [ "$UDP_PORT" -eq 0 ] || ufw allow "$UDP_PORT/udp" >/dev/null 2>&1 || true
fi
if command -v firewall-cmd >/dev/null 2>&1 && systemctl is-active firewalld >/dev/null 2>&1; then
  [ "$TCP_PORT" -eq 0 ] || firewall-cmd --add-port="$TCP_PORT/tcp" --permanent >/dev/null 2>&1 || true
  [ "$UDP_PORT" -eq 0 ] || firewall-cmd --add-port="$UDP_PORT/udp" --permanent >/dev/null 2>&1 || true
  firewall-cmd --reload >/dev/null 2>&1 || true
fi
if command -v iptables >/dev/null 2>&1; then
  [ "$TCP_PORT" -eq 0 ] || iptables -I INPUT -p tcp --dport "$TCP_PORT" -j ACCEPT >/dev/null 2>&1 || true
fi
if command -v ip6tables >/dev/null 2>&1; then
  [ "$TCP_PORT" -eq 0 ] || ip6tables -I INPUT -p tcp --dport "$TCP_PORT" -j ACCEPT >/dev/null 2>&1 || true
fi
if command -v iptables >/dev/null 2>&1; then
  [ "$UDP_PORT" -eq 0 ] || iptables -I INPUT -p udp --dport "$UDP_PORT" -j ACCEPT >/dev/null 2>&1 || true
fi
if command -v ip6tables >/dev/null 2>&1; then
  [ "$UDP_PORT" -eq 0 ] || ip6tables -I INPUT -p udp --dport "$UDP_PORT" -j ACCEPT >/dev/null 2>&1 || true
fi

if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
  XRAY_WAS_ACTIVE=0
  XRAY_WAS_ENABLED=0
  systemctl is-active --quiet xray && XRAY_WAS_ACTIVE=1 || true
  systemctl is-enabled --quiet xray && XRAY_WAS_ENABLED=1 || true
  systemctl stop xray >/dev/null 2>&1 || true
  systemctl disable xray >/dev/null 2>&1 || true
  cat << 'QY_SYSTEMD' > /etc/systemd/system/sing-box.service
[Unit]
Description=sing-box managed proxy service
After=network-online.target
Wants=network-online.target

[Service]
User=root
ExecStart=/usr/local/bin/sing-box run -c /usr/local/etc/sing-box/config.json
Restart=on-failure
RestartSec=3s
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
QY_SYSTEMD
  systemctl daemon-reload
  systemctl enable sing-box >/dev/null 2>&1
  if ! systemctl restart sing-box || ! systemctl is-active --quiet sing-box; then
    systemctl stop sing-box >/dev/null 2>&1 || true
    if [ -f /usr/local/etc/sing-box/config.json.qy-bak ]; then
      mv -f /usr/local/etc/sing-box/config.json.qy-bak /usr/local/etc/sing-box/config.json
    fi
    [ "$XRAY_WAS_ENABLED" -eq 0 ] || systemctl enable xray >/dev/null 2>&1 || true
    [ "$XRAY_WAS_ACTIVE" -eq 0 ] || systemctl start xray >/dev/null 2>&1 || true
    echo "sing-box 启动失败，已恢复原 Xray 服务" >&2
    exit 1
  fi
elif command -v rc-service >/dev/null 2>&1; then
  XRAY_WAS_ACTIVE=0
  rc-service xray status >/dev/null 2>&1 && XRAY_WAS_ACTIVE=1 || true
  rc-service xray stop >/dev/null 2>&1 || true
  cat << 'QY_OPENRC' > /etc/init.d/sing-box
#!/sbin/openrc-run
name="sing-box"
command="/usr/local/bin/sing-box"
command_args="run -c /usr/local/etc/sing-box/config.json"
command_background=true
pidfile="/run/sing-box.pid"
output_log="/var/log/sing-box.log"
error_log="/var/log/sing-box.log"
depend() { need net; }
QY_OPENRC
  chmod 755 /etc/init.d/sing-box
  rc-update add sing-box default >/dev/null 2>&1 || true
  if ! (rc-service sing-box restart >/dev/null 2>&1 || rc-service sing-box start); then
    [ "$XRAY_WAS_ACTIVE" -eq 0 ] || rc-service xray start >/dev/null 2>&1 || true
    echo "sing-box 启动失败，已恢复原 Xray 服务" >&2
    exit 1
  fi
else
  XRAY_WAS_ACTIVE=0
  pgrep -x xray >/dev/null 2>&1 && XRAY_WAS_ACTIVE=1 || true
  pkill -x xray >/dev/null 2>&1 || true
  pkill -x sing-box >/dev/null 2>&1 || true
  nohup /usr/local/bin/sing-box run -c /usr/local/etc/sing-box/config.json >/var/log/sing-box.log 2>&1 &
  sleep 1
  if ! pgrep -x sing-box >/dev/null 2>&1; then
    if [ "$XRAY_WAS_ACTIVE" -eq 1 ] && [ -x /usr/local/bin/xray ]; then
      nohup /usr/local/bin/xray run -config /usr/local/etc/xray/config.json >/var/log/xray.log 2>&1 &
    fi
    echo "sing-box 启动失败，已尝试恢复原 Xray 服务" >&2
    exit 1
  fi
fi
`, cfgJSON, certScript, tcpPort, udpPort)
	if out, runErr := opts.Runner(serviceScript); runErr != nil {
		if opts.ExistingReality != nil && opts.ExistingReality.Core == model.ProxyCoreXray {
			_, _ = opts.Runner(`
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
  systemctl stop sing-box >/dev/null 2>&1 || true
  systemctl disable sing-box >/dev/null 2>&1 || true
  systemctl enable xray >/dev/null 2>&1 || true
  systemctl start xray >/dev/null 2>&1 || true
elif command -v rc-service >/dev/null 2>&1; then
  rc-service sing-box stop >/dev/null 2>&1 || true
  rc-service xray start >/dev/null 2>&1 || true
fi`)
		} else {
			_, _ = opts.Runner(`
if [ -f /usr/local/etc/sing-box/config.json.qy-bak ]; then
  mv -f /usr/local/etc/sing-box/config.json.qy-bak /usr/local/etc/sing-box/config.json
  if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then systemctl restart sing-box >/dev/null 2>&1 || true; fi
  if command -v rc-service >/dev/null 2>&1; then rc-service sing-box restart >/dev/null 2>&1 || true; fi
fi`)
		}
		return nil, fmt.Errorf("应用 sing-box 配置失败: %w\n%s", runErr, strings.TrimSpace(out))
	}

	log("[5/7] 放行 TCP/UDP 防火墙并启动 sing-box 服务...")
	statusOut, _ := opts.Runner(`
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
  systemctl is-active sing-box 2>/dev/null || true
elif command -v rc-service >/dev/null 2>&1; then
  rc-service sing-box status >/dev/null 2>&1 && echo active || echo inactive
else
  pgrep -x sing-box >/dev/null 2>&1 && echo active || echo inactive
fi`)
	if strings.TrimSpace(statusOut) != "active" {
		dump, _ := opts.Runner(`(journalctl -u sing-box -n 40 --no-pager 2>/dev/null || tail -n 40 /var/log/sing-box.log 2>/dev/null) 2>&1`)
		_, _ = opts.Runner(`
if [ -f /usr/local/etc/sing-box/config.json.qy-bak ]; then
  mv -f /usr/local/etc/sing-box/config.json.qy-bak /usr/local/etc/sing-box/config.json
  if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then systemctl restart sing-box >/dev/null 2>&1 || true; fi
  if command -v rc-service >/dev/null 2>&1; then rc-service sing-box restart >/dev/null 2>&1 || true; fi
fi`)
		return nil, fmt.Errorf("sing-box 启动失败:\n%s", strings.TrimSpace(dump))
	}
	log("[6/7] 校验 sing-box 服务状态: active (running)")

	baseName := opts.Server.FormattedNodeName()
	now := time.Now().UTC()
	result := &DeployResult{Nodes: []*model.XrayNode{}, Links: []string{}}
	if opts.RealityEnabled {
		name := baseName + " [VLESS-REALITY]"
		link := BuildRealityShareLink(RealityLinkOptions{UUID: uuid, Host: connHost, Port: opts.RealityPort, PublicKey: realityPublic, ShortID: shortID, ServerName: opts.DestSNI, NodeName: name})
		privateEnc, _ := opts.CryptoService.EncryptString(realityPrivate)
		node := &model.XrayNode{ServerID: opts.Server.ID, Protocol: model.ProtocolVLESSReality, Core: model.ProxyCoreSingBox, Transport: "tcp", ListenPort: opts.RealityPort, UUID: uuid, Flow: "xtls-rprx-vision", ServerName: opts.DestSNI, PublicKey: realityPublic, PrivateKeyEncrypted: privateEnc, ShortID: shortID, Domain: opts.Subdomain, ShareLink: link, TLSMode: "reality", IsRunning: true, InstalledVersion: "v" + opts.Version, LastDeployedAt: &now}
		if existing := opts.ExistingReality; existing != nil {
			node.ID = existing.ID
			if strings.EqualFold(opts.Subdomain, existing.Domain) {
				node.CFRecordIDV4 = existing.CFRecordIDV4
				node.CFRecordIDV6 = existing.CFRecordIDV6
			}
		}
		result.Nodes = append(result.Nodes, node)
		result.Links = append(result.Links, link)
	}
	if opts.HysteriaEnabled {
		name := baseName + " [HYSTERIA2]"
		link := BuildHysteria2ShareLink(Hysteria2LinkOptions{Password: hyPassword, Host: connHost, Port: opts.HysteriaPort, ServerName: tlsName, NodeName: name, Insecure: true})
		credentialEnc, _ := opts.CryptoService.EncryptString(hyPassword)
		domain := ""
		if !opts.RealityEnabled {
			domain = opts.Subdomain
		}
		node := &model.XrayNode{ServerID: opts.Server.ID, Protocol: model.ProtocolHysteria2, Core: model.ProxyCoreSingBox, Transport: "udp-quic", ListenPort: opts.HysteriaPort, ServerName: tlsName, PrivateKeyEncrypted: []byte{}, CredentialEncrypted: credentialEnc, Domain: domain, ShareLink: link, TLSMode: "self_signed", IsRunning: true, InstalledVersion: "v" + opts.Version, LastDeployedAt: &now}
		if existing := opts.ExistingHysteria; existing != nil {
			node.ID = existing.ID
		}
		result.Nodes = append(result.Nodes, node)
		result.Links = append(result.Links, link)
	}
	log("[7/7] 已生成 %d 个带协议后缀的客户端节点", len(result.Nodes))
	return result, nil
}

func (d *DeployOrchestrator) ControlService(action string, runner func(string) (string, error)) (bool, error) {
	if runner == nil {
		return false, fmt.Errorf("sing-box 服务控制需要在线 Agent")
	}
	if action != "start" && action != "stop" && action != "restart" {
		return false, fmt.Errorf("不支持的 sing-box 服务操作: %s", action)
	}
	script := fmt.Sprintf(`
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
  systemctl %s sing-box
  systemctl is-active sing-box 2>/dev/null || true
elif command -v rc-service >/dev/null 2>&1; then
  rc-service sing-box %s >/dev/null 2>&1 || true
  rc-service sing-box status >/dev/null 2>&1 && echo active || echo inactive
else
  [ "%s" = stop ] && pkill -x sing-box >/dev/null 2>&1 || true
  if [ "%s" != stop ]; then
    pkill -x sing-box >/dev/null 2>&1 || true
    nohup /usr/local/bin/sing-box run -c /usr/local/etc/sing-box/config.json >/var/log/sing-box.log 2>&1 &
    sleep 1
  fi
  pgrep -x sing-box >/dev/null 2>&1 && echo active || echo inactive
fi`, action, action, action, action)
	out, err := runner(script)
	return strings.TrimSpace(out) == "active", err
}

func (d *DeployOrchestrator) Uninstall(runner func(string) (string, error)) error {
	if runner == nil {
		return fmt.Errorf("sing-box 卸载需要在线 Agent")
	}
	_, err := runner(`
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
  systemctl stop sing-box >/dev/null 2>&1 || true
  systemctl disable sing-box >/dev/null 2>&1 || true
  rm -f /etc/systemd/system/sing-box.service
  systemctl daemon-reload >/dev/null 2>&1 || true
elif command -v rc-service >/dev/null 2>&1; then
  rc-service sing-box stop >/dev/null 2>&1 || true
  rc-update del sing-box default >/dev/null 2>&1 || true
  rm -f /etc/init.d/sing-box
else
  pkill -x sing-box >/dev/null 2>&1 || true
fi
rm -rf /usr/local/etc/sing-box
rm -f /usr/local/bin/sing-box /var/log/sing-box.log`)
	return err
}
