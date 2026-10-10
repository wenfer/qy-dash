package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"qy-xray/internal/model"

	"github.com/gorilla/websocket"
)

// getAgentSecret returns the configured agent communication secret
func (s *Server) getAgentSecret() string {
	if s.cfg.Secret != "" {
		return s.cfg.Secret
	}
	if env := os.Getenv("AGENT_SECRET"); env != "" {
		return env
	}
	// Fallback to a stable hash derived from authKey
	h := sha256.Sum256(append([]byte("qy-agent-secret:"), s.authKey...))
	return hex.EncodeToString(h[:16])
}

// processAgentReport registers or updates server metrics from an agent report
func (s *Server) processAgentReport(report *model.AgentReport, remoteIP string) (*model.Server, error) {
	if report.ClientID == "" {
		return nil, fmt.Errorf("client_id 不能为空")
	}

	expectedSecret := s.getAgentSecret()
	if subtle.ConstantTimeCompare([]byte(report.Secret), []byte(expectedSecret)) != 1 {
		return nil, fmt.Errorf("Agent 密钥验证失败")
	}

	if report.Stats == nil {
		return nil, fmt.Errorf("stats 数据不能为空")
	}

	if report.Version != "" && report.Stats.AgentVersion == "" {
		report.Stats.AgentVersion = report.Version
	}

	// Find or automatically register the server
	srv, err := s.serverRepo.GetByID(report.ClientID)
	if err != nil {
		return nil, fmt.Errorf("查询服务器失败: %w", err)
	}

	if srv == nil {
		// Auto-register new node
		nodeName := report.Name
		if nodeName == "" {
			nodeName = report.Stats.HostName
		}
		if nodeName == "" {
			nodeName = "Node-" + report.ClientID[:8]
		}

		srv = &model.Server{
			ID:          report.ClientID,
			Name:        nodeName,
			Host:        remoteIP,
			SSHPort:     22,
			AuthType:    model.AuthTypeAgent,
			SSHUser:     "root",
			NetworkType: model.NetworkTypeDualStack,
			Status:      model.ServerStatusOnline,
		}

		if report.IPv4 != "" {
			srv.DetectedIPv4 = report.IPv4
		} else if parsed := net.ParseIP(remoteIP); parsed != nil && parsed.To4() != nil {
			srv.DetectedIPv4 = remoteIP
		}

		if report.IPv6 != "" {
			srv.DetectedIPv6 = report.IPv6
		} else if parsed := net.ParseIP(remoteIP); parsed != nil && parsed.To4() == nil {
			srv.DetectedIPv6 = remoteIP
		}

		if srv.DetectedIPv4 != "" && srv.DetectedIPv6 != "" {
			srv.NetworkType = model.NetworkTypeDualStack
		} else if srv.DetectedIPv6 != "" {
			srv.NetworkType = model.NetworkTypeIPv6Only
		} else if srv.DetectedIPv4 != "" {
			srv.NetworkType = model.NetworkTypeIPv4Only
		}

		if err := s.serverRepo.Create(srv); err != nil {
			return nil, fmt.Errorf("自动注册服务器失败: %w", err)
		}
		fmt.Printf("🎉 [Agent] 检测到新节点注册上线: %s (%s, IP: %s)\n", srv.Name, srv.ID, remoteIP)
	} else {
		// Existing node: update attributes if changed
		changed := false
		if report.Name != "" && srv.Name != report.Name {
			srv.Name = report.Name
			changed = true
		}
		if remoteIP != "" && srv.Host != remoteIP {
			srv.Host = remoteIP
			changed = true
		}
		if report.IPv4 != "" && srv.DetectedIPv4 != report.IPv4 {
			srv.DetectedIPv4 = report.IPv4
			changed = true
		}
		if report.IPv6 != "" && srv.DetectedIPv6 != report.IPv6 {
			srv.DetectedIPv6 = report.IPv6
			changed = true
		}
		if srv.DetectedIPv4 == "" {
			if parsed := net.ParseIP(remoteIP); parsed != nil && parsed.To4() != nil {
				srv.DetectedIPv4 = remoteIP
				changed = true
			} else if parsed := net.ParseIP(srv.Host); parsed != nil && parsed.To4() != nil {
				srv.DetectedIPv4 = srv.Host
				changed = true
			}
		}
		if srv.DetectedIPv6 == "" {
			if parsed := net.ParseIP(remoteIP); parsed != nil && parsed.To4() == nil {
				srv.DetectedIPv6 = remoteIP
				changed = true
			} else if parsed := net.ParseIP(srv.Host); parsed != nil && parsed.To4() == nil {
				srv.DetectedIPv6 = srv.Host
				changed = true
			}
		}
		if srv.AuthType != model.AuthTypeAgent {
			srv.AuthType = model.AuthTypeAgent
			changed = true
		}
		if srv.NetworkType != model.NetworkTypeIPv4NAT {
			hasV4 := srv.ResolvedIPv4() != ""
			hasV6 := srv.ResolvedIPv6() != ""
			var expectedNet model.NetworkType
			if hasV4 && hasV6 {
				expectedNet = model.NetworkTypeDualStack
			} else if hasV6 {
				expectedNet = model.NetworkTypeIPv6Only
			} else if hasV4 {
				expectedNet = model.NetworkTypeIPv4Only
			}
			if expectedNet != "" && srv.NetworkType != expectedNet {
				srv.NetworkType = expectedNet
				changed = true
			}
		}
		if changed {
			_ = s.serverRepo.Update(srv)
		}
	}

	// Update ProbeStats in manager and broadcast to WebSocket
	s.probeManager.UpdateAgentStats(srv, report.Stats)

	// Automated Agent Hot-Upgrade: If the connected node reports an agent version differing from server version,
	// automatically dispatch an upgrade command so all VPS agents keep in sync without manual intervention.
	if s.version != "" && s.version != "dev" && report.Stats != nil && report.Stats.AgentVersion != "" && report.Stats.AgentVersion != "dev" && report.Stats.AgentVersion != s.version {
		now := time.Now()
		if val, ok := s.lastUpgradeAttempt.Load(srv.ID); !ok || now.Sub(val.(time.Time)) > 15*time.Minute {
			s.lastUpgradeAttempt.Store(srv.ID, now)
			go func(serverID, serverName, currentVer, targetVer string) {
				time.Sleep(1500 * time.Millisecond) // slight delay to let initial connection settle
				agentConn := s.agentHub.GetAgent(serverID)
				if agentConn != nil {
					fmt.Printf("🔄 [AutoUpgrade] 节点 %s (ID: %s) 运行的 Agent 版本 (v%s) 落后于服务端 (v%s)，自动下发热升级指令...\n",
						serverName, serverID, currentVer, targetVer)
					_ = agentConn.SendFrame(model.FrameUpgrade, 0, nil)
				}
			}(srv.ID, srv.Name, report.Stats.AgentVersion, s.version)
		}
	}

	return srv, nil
}

// POST /api/v1/agent/report
func (s *Server) handleAgentReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var report model.AgentReport
	if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析上报数据失败: "+err.Error())
		return
	}

	remoteIP := r.Header.Get("CF-Connecting-IP")
	if remoteIP == "" {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			remoteIP = strings.TrimSpace(strings.Split(xff, ",")[0])
		}
	}
	if remoteIP == "" {
		remoteIP, _, _ = net.SplitHostPort(r.RemoteAddr)
	}

	srv, err := s.processAgentReport(&report, remoteIP)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"server_id": srv.ID,
		"name":      srv.Name,
	})
}

// GET /install.sh & GET /api/v1/agent/install.sh
func (s *Server) handleAgentInstallScript(w http.ResponseWriter, r *http.Request) {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	serverURL := fmt.Sprintf("%s://%s", scheme, r.Host)
	secret := s.getAgentSecret()

	script := fmt.Sprintf(`#!/usr/bin/env bash
# ==============================================================================
# QY-XRAY Agent 一键全自动安装脚本
# ==============================================================================
set -e

RED='\033[0;31m'
GREEN='\033[0;32m'
SKY='\033[0;36m'
YELLOW='\033[1;33m'
PLAIN='\033[0m'

SERVER_URL="%s"
AGENT_SECRET="%s"
NODE_NAME=""

# 解析命令行参数
CLEAN_INSTALL=false
while [[ $# -gt 0 ]]; do
    case "$1" in
        -s|--server)
            SERVER_URL="$2"
            shift 2
            ;;
        -p|-t|--secret|--token)
            AGENT_SECRET="$2"
            shift 2
            ;;
        -n|--name)
            NODE_NAME="$2"
            shift 2
            ;;
        --clean|--reset)
            CLEAN_INSTALL=true
            shift
            ;;
        *)
            shift
            ;;
    esac
done

if [[ -z "$SERVER_URL" ]]; then
    echo -e "${RED}❌ 错误: 未指定服务端地址！请使用 -s <URL> 传入${PLAIN}"
    exit 1
fi

echo -e "${SKY}====================================================${PLAIN}"
echo -e "${SKY}       ⚡ 正在安装 / 覆盖更新 QY-XRAY Agent        ${PLAIN}"
echo -e "${SKY}====================================================${PLAIN}"
echo -e "📍 服务端地址: ${GREEN}${SERVER_URL}${PLAIN}"
[[ -n "$NODE_NAME" ]] && echo -e "🏷️ 节点别名: ${GREEN}${NODE_NAME}${PLAIN}"

# 1. 检查 root 权限
if [[ $EUID -ne 0 ]]; then
    echo -e "${RED}❌ 错误: 安装 Agent 必须使用 root 用户或 sudo 执行${PLAIN}"
    exit 1
fi

# 2. 识别系统架构
ARCH=$(uname -m)
case "$ARCH" in
    x86_64|amd64)
        BIN_ARCH="amd64"
        ;;
    aarch64|arm64)
        BIN_ARCH="arm64"
        ;;
    *)
        echo -e "${RED}❌ 不支持的 CPU 架构: ${ARCH}${PLAIN}"
        exit 1
        ;;
esac

echo -e "🔍 检测到系统架构: ${GREEN}${ARCH} (${BIN_ARCH})${PLAIN}"

# 3. 如果已有旧服务运行，先优雅停止，避免二进制写入时报 Text file busy
if systemctl is-active --quiet qy-agent 2>/dev/null; then
    echo -e "🔄 检测到已有 Agent 正在运行，正在停止旧服务进行平滑升级..."
    systemctl stop qy-agent 2>/dev/null || true
fi

# 4. 下载 Agent 二进制至临时文件并原子替换
INSTALL_DIR="/usr/local/bin"
AGENT_BIN="${INSTALL_DIR}/qy-agent"
AGENT_TMP="${INSTALL_DIR}/qy-agent.tmp"
mkdir -p "${INSTALL_DIR}"

DOWNLOAD_URL="${SERVER_URL}/api/v1/agent/bin/${BIN_ARCH}"
echo -e "📥 正在从服务端下载最新 Agent: ${DOWNLOAD_URL} ..."

if command -v curl &>/dev/null; then
    curl -fsSL "${DOWNLOAD_URL}" -o "${AGENT_TMP}"
elif command -v wget &>/dev/null; then
    wget -qO "${AGENT_TMP}" "${DOWNLOAD_URL}"
else
    echo -e "${RED}❌ 未检测到 curl 或 wget，请先安装 curl${PLAIN}"
    exit 1
fi

chmod +x "${AGENT_TMP}"
mv -f "${AGENT_TMP}" "${AGENT_BIN}"
echo -e "${GREEN}✓ 客户端二进制已就绪: ${AGENT_BIN}${PLAIN}"

# 5. 持久化 Client ID 目录与重置
mkdir -p /etc/qy-agent
if [[ "$CLEAN_INSTALL" == "true" ]]; then
    echo -e "🧹 正在清除旧节点 ID 以作为全新节点注册..."
    rm -f /etc/qy-agent/client_id
fi

# 6. 配置 systemd 系统服务
SERVICE_FILE="/etc/systemd/system/qy-agent.service"
echo -e "⚙️ 正在配置 systemd 系统守护服务: ${SERVICE_FILE} ..."

ARGS="--server ${SERVER_URL} --secret ${AGENT_SECRET}"
if [[ -n "$NODE_NAME" ]]; then
    ARGS="${ARGS} --name ${NODE_NAME}"
fi

cat <<EOF > "${SERVICE_FILE}"
[Unit]
Description=QY-XRAY Server Monitor Agent
After=network.target network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=${AGENT_BIN} ${ARGS}
Restart=always
RestartSec=3s
LimitNOFILE=65535
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
EOF

# 7. 重新加载并启动服务
systemctl daemon-reload
systemctl enable qy-agent >/dev/null 2>&1
systemctl restart qy-agent

sleep 1
if systemctl is-active --quiet qy-agent; then
    echo -e "${SKY}====================================================${PLAIN}"
    echo -e "${GREEN}🎉 QY-XRAY Agent 安装/覆盖更新成功并已顺利启动！${PLAIN}"
    echo -e "📡 节点已自动连接至服务端控制台，请在 Web 面板查看。"
    echo -e "📋 查看运行日志: ${YELLOW}journalctl -u qy-agent -f${PLAIN}"
    echo -e "${SKY}====================================================${PLAIN}"
else
    echo -e "${RED}⚠️ 服务启动可能遇到问题，正在检查状态:${PLAIN}"
    systemctl status qy-agent --no-pager
    exit 1
fi
`, serverURL, secret)

	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(script))
}

// GET /api/v1/agent/bin/:arch
func (s *Server) handleAgentBinaryDownload(w http.ResponseWriter, r *http.Request) {
	// e.g. /api/v1/agent/bin/amd64 or /api/v1/agent/bin/arm64
	path := r.URL.Path
	arch := strings.TrimPrefix(path, "/api/v1/agent/bin/")
	arch = strings.TrimPrefix(arch, "linux-")

	if arch != "amd64" && arch != "arm64" {
		arch = "amd64" // fallback
	}

	// Possible binary search locations in container or local dev
	candidatePaths := []string{
		fmt.Sprintf("/app/agents/qy-agent-linux-%s", arch),
		fmt.Sprintf("bin/dist/agents/qy-agent-linux-%s", arch),
		fmt.Sprintf("bin/qy-agent-linux-%s", arch),
		fmt.Sprintf("/app/bin/qy-agent-linux-%s", arch),
		fmt.Sprintf("/data/agents/qy-agent-linux-%s", arch),
		"/app/bin/qy-agent",
		"/app/qy-agent",
		"bin/qy-agent",
	}

	for _, p := range candidatePaths {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=qy-agent-linux-%s", arch))
			http.ServeFile(w, r, p)
			return
		}
	}

	// If binary does not exist on disk, attempt current executable as fallback
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		binP := filepath.Join(dir, "qy-agent")
		if fi, err := os.Stat(binP); err == nil && !fi.IsDir() {
			w.Header().Set("Content-Type", "application/octet-stream")
			http.ServeFile(w, r, binP)
			return
		}
	}

	s.writeError(w, http.StatusNotFound, fmt.Sprintf("未在服务端找到适用于 %s 架构的 qy-agent 二进制文件", arch))
}

// GET /api/v1/agent/install-info (Requires Web Auth)
func (s *Server) handleAgentInstallInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	serverURL := fmt.Sprintf("%s://%s", scheme, r.Host)
	secret := s.getAgentSecret()

	installCmd := fmt.Sprintf("curl -fsSL %s/install.sh | bash -s -- --server %s --secret %s", serverURL, serverURL, secret)
	dockerCmd := fmt.Sprintf("docker run -d --name qy-agent --restart always --net=host ghcr.io/%s:latest /app/qy-agent --server %s --secret %s",
		"wenfer/qy-xray", serverURL, secret)

	s.writeJSON(w, http.StatusOK, map[string]any{
		"server_url":  serverURL,
		"secret":      secret,
		"install_cmd": installCmd,
		"docker_cmd":  dockerCmd,
	})
}

// GET /api/v1/agent/ws?client_id=...&secret=...
func (s *Server) handleAgentControlWS(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	secret := query.Get("secret")
	if secret != s.getAgentSecret() {
		http.Error(w, "Unauthorized: invalid agent secret", http.StatusUnauthorized)
		return
	}

	clientID := query.Get("client_id")
	if clientID == "" {
		http.Error(w, "Bad Request: client_id required", http.StatusBadRequest)
		return
	}

	remoteIP := r.Header.Get("CF-Connecting-IP")
	if remoteIP == "" {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			remoteIP = strings.TrimSpace(strings.Split(xff, ",")[0])
		}
	}
	if remoteIP == "" {
		remoteIP, _, _ = net.SplitHostPort(r.RemoteAddr)
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	client := s.agentHub.RegisterAgent(clientID, conn)
	defer s.agentHub.UnregisterAgent(clientID, conn)

	// Multiplexed packet reading loop over the single persistent WebSocket
	for {
		msgType, data, err := conn.ReadMessage()
		if err != nil {
			break
		}

		if msgType != websocket.BinaryMessage {
			continue
		}

		frameType, sessionID, payload, ok := model.DecodeFrame(data)
		if !ok {
			continue
		}

		switch frameType {
		case model.FramePing:
			_ = client.SendFrame(model.FramePong, 0, nil)

		case model.FramePong:
			// keepalive ack

		case model.FrameReport:
			var report model.AgentReport
			if err := json.Unmarshal(payload, &report); err == nil {
				_, _ = s.processAgentReport(&report, remoteIP)
			}

		case model.FrameTermData:
			if sess := s.agentHub.GetTerminalSession(sessionID); sess != nil {
				_ = sess.WriteToBrowser(websocket.BinaryMessage, payload)
			}

		case model.FrameTermClose:
			if sess := s.agentHub.GetTerminalSession(sessionID); sess != nil {
				if len(payload) > 0 {
					errMsg := string(payload)
					_ = sess.WriteToBrowser(websocket.TextMessage, []byte(fmt.Sprintf("\r\n\033[1;31m✖ 终端会话退出: %s\033[0m\r\n", errMsg)))
				} else {
					_ = sess.WriteToBrowser(websocket.TextMessage, []byte("\r\n\033[1;33m[终端会话已退出]\033[0m\r\n"))
				}
				s.agentHub.CloseTerminalSession(sessionID)
			}

		case model.FrameExecResp:
			if len(payload) >= 1 {
				exitCode := int(payload[0])
				output := string(payload[1:])
				s.agentHub.DispatchExecResult(sessionID, exitCode, output)
			}
		}
	}
}

// POST /api/v1/servers/:id/upgrade-agent
func (s *Server) handleUpgradeAgent(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "目标服务器不存在")
		return
	}

	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	serverURL := fmt.Sprintf("%s://%s", scheme, r.Host)
	secret := s.getAgentSecret()
	installCmd := fmt.Sprintf("curl -fsSL %s/install.sh | bash -s -- --server %s --secret %s", serverURL, serverURL, secret)

	agentConn := s.agentHub.GetAgent(serverID)
	if agentConn != nil {
		if err := agentConn.SendFrame(model.FrameUpgrade, 0, nil); err == nil {
			s.writeJSON(w, http.StatusOK, map[string]any{
				"status":  "ok",
				"mode":    "online",
				"message": "已成功向 Agent 下发热更新指令，被控端正在拉取最新程序并自动重启！",
				"command": installCmd,
			})
			return
		}
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"status":  "offline",
		"mode":    "manual",
		"message": "该节点当前长连接未就绪或处于离线状态，请登录 VPS 执行覆盖更新命令。",
		"command": installCmd,
	})
}
