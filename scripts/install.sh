#!/usr/bin/env bash
# ==============================================================================
# QY-DASH Core Linux 一键安装与服务管理脚本
# ==============================================================================
set -e

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
BLUE='\033[0;34m'
CYAN='\033[0;36m'
NC='\033[0m' # No Color

INSTALL_BIN="/usr/local/bin/qy-dash-core"
CONFIG_DIR="/etc/qy-dash"
DATA_DIR="/var/lib/qy-dash"
SERVICE_FILE="/etc/systemd/system/qy-dash-core.service"
DEFAULT_PORT="2026"

# 1. 检查 root 权限
if [ "$(id -u)" -ne 0 ]; then
    echo -e "${RED}✖ 错误: 此脚本必须以 root 权限运行，请使用 sudo bash install.sh${NC}"
    exit 1
fi

# 卸载逻辑
if [ "$1" == "uninstall" ]; then
    echo -e "${YELLOW}正在卸载 QY-DASH Core 服务...${NC}"
    systemctl stop qy-dash-core 2>/dev/null || true
    systemctl stop qy-core 2>/dev/null || true
    systemctl disable qy-dash-core 2>/dev/null || true
    systemctl disable qy-core 2>/dev/null || true
    rm -f "${SERVICE_FILE}" "/etc/systemd/system/qy-core.service"
    systemctl daemon-reload
    rm -f "${INSTALL_BIN}" "/usr/local/bin/qy-core"
    echo -e "${GREEN}✔ 服务与二进制文件已清理完毕。数据目录保留在: ${DATA_DIR}${NC}"
    exit 0
fi

echo -e "${CYAN}=====================================================${NC}"
echo -e "${CYAN}        ⚡ QY-DASH Core Linux 服务一键安装脚本        ${NC}"
echo -e "${CYAN}=====================================================${NC}"

# 2. 检查 systemd 支持
if ! command -v systemctl >/dev/null 2>&1; then
    echo -e "${RED}✖ 错误: 仅支持使用 systemd 的 Linux 发行版 (Debian / Ubuntu / CentOS / Rocky 等)${NC}"
    exit 1
fi

# 3. 架构检测
RAW_ARCH=$(uname -m)
case "${RAW_ARCH}" in
    x86_64|amd64)
        ARCH="amd64"
        ;;
    aarch64|arm64)
        ARCH="arm64"
        ;;
    *)
        echo -e "${RED}✖ 错误: 暂不支持的 CPU 架构: ${RAW_ARCH}${NC}"
        exit 1
        ;;
esac
echo -e "${GREEN}✔ 检测到系统架构: ${ARCH}${NC}"

# 4. 创建工作目录
mkdir -p "${CONFIG_DIR}"
mkdir -p "${DATA_DIR}"
chmod 700 "${DATA_DIR}"

# 5. 复制或编译二进制
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(dirname "${SCRIPT_DIR}")"

if [ -f "${PROJECT_ROOT}/bin/qy-dash-core-linux-${ARCH}" ]; then
    echo -e "${BLUE}ℹ 正在从本地产物安装: bin/qy-dash-core-linux-${ARCH}${NC}"
    cp -f "${PROJECT_ROOT}/bin/qy-dash-core-linux-${ARCH}" "${INSTALL_BIN}"
elif [ -f "${PROJECT_ROOT}/bin/qy-core-linux-${ARCH}" ]; then
    echo -e "${BLUE}ℹ 正在从本地产物安装: bin/qy-core-linux-${ARCH}${NC}"
    cp -f "${PROJECT_ROOT}/bin/qy-core-linux-${ARCH}" "${INSTALL_BIN}"
elif [ -f "${PROJECT_ROOT}/bin/qy-dash-core" ]; then
    echo -e "${BLUE}ℹ 正在从本地产物安装: bin/qy-dash-core${NC}"
    cp -f "${PROJECT_ROOT}/bin/qy-dash-core" "${INSTALL_BIN}"
elif [ -f "${PROJECT_ROOT}/bin/qy-core" ]; then
    echo -e "${BLUE}ℹ 正在从本地产物安装: bin/qy-core${NC}"
    cp -f "${PROJECT_ROOT}/bin/qy-core" "${INSTALL_BIN}"
elif command -v go >/dev/null 2>&1; then
    echo -e "${BLUE}ℹ 本地检测到 Go 开发环境，正在现场编译最新版本...${NC}"
    (cd "${PROJECT_ROOT}" && CGO_ENABLED=0 go build -ldflags="-s -w" -o "${INSTALL_BIN}" ./cmd/qy-core)
else
    echo -e "${YELLOW}ℹ 正在从官方镜像下载预编译 Linux ${ARCH} 二进制包...${NC}"
    DOWNLOAD_URL="https://github.com/wenfer/qy-dash/releases/latest/download/qy-dash-core-linux-${ARCH}"
    curl -L -s -f -o "${INSTALL_BIN}" "${DOWNLOAD_URL}" || \
    curl -L -s -f -o "${INSTALL_BIN}" "https://github.com/wenfer/qy-xray/releases/latest/download/qy-core-linux-${ARCH}" || {
        echo -e "${RED}✖ 下载失败，请先在本地执行 make build-all 后再运行安装脚本。${NC}"
        exit 1
    }
fi

chmod 755 "${INSTALL_BIN}"
ln -sf "${INSTALL_BIN}" "/usr/local/bin/qy-core"
echo -e "${GREEN}✔ 二进制文件已就绪: ${INSTALL_BIN}${NC}"

# 6. 配置 systemd 服务文件
cat << EOF > "${SERVICE_FILE}"
[Unit]
Description=QY-DASH Core Service & Monitor
After=network.target

[Service]
Type=simple
User=root
WorkingDirectory=${DATA_DIR}
ExecStart=${INSTALL_BIN} --listen :${DEFAULT_PORT} --db ${DATA_DIR}/qy-dash.db --interval 3s
Restart=always
RestartSec=3s
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
EOF

# 7. 自动放行防火墙端口
if command -v ufw >/dev/null 2>&1 && ufw status | grep -q "active"; then
    ufw allow ${DEFAULT_PORT}/tcp >/dev/null 2>&1 || true
    echo -e "${GREEN}✔ 已自动在 UFW 防火墙放行端口 ${DEFAULT_PORT}/tcp${NC}"
fi
if command -v firewall-cmd >/dev/null 2>&1 && systemctl is-active firewalld >/dev/null 2>&1; then
    firewall-cmd --add-port=${DEFAULT_PORT}/tcp --permanent >/dev/null 2>&1 || true
    firewall-cmd --reload >/dev/null 2>&1 || true
    echo -e "${GREEN}✔ 已自动在 Firewalld 放行端口 ${DEFAULT_PORT}/tcp${NC}"
fi

# 8. 启动服务
systemctl daemon-reload
systemctl enable qy-dash-core
systemctl restart qy-dash-core

# 9. 检查服务健康度
sleep 1
if systemctl is-active --quiet qy-dash-core; then
    IP=$(curl -4 -s -m 3 https://api.ipify.org 2>/dev/null || curl -4 -s -m 3 https://ip.sb 2>/dev/null || echo "127.0.0.1")
    echo ""
    echo -e "${GREEN}🎉 恭喜！QY-DASH Core 服务已成功安装并启动！${NC}"
    echo -e "${CYAN}-----------------------------------------------------${NC}"
    echo -e "  🌐 Web 控制台访问地址 : ${YELLOW}http://${IP}:${DEFAULT_PORT}${NC}"
    echo -e "  🗄️  数据库存储路径     : ${BLUE}${DATA_DIR}/qy-dash.db${NC}"
    echo -e "  🛠️  服务状态查看       : ${BLUE}systemctl status qy-dash-core${NC}"
    echo -e "  📜 实时服务日志       : ${BLUE}journalctl -u qy-dash-core -f${NC}"
    echo -e "  🗑️  一键卸载命令       : ${BLUE}sudo bash scripts/install.sh uninstall${NC}"
    echo -e "${CYAN}-----------------------------------------------------${NC}"
else
    echo -e "${RED}✖ 服务启动异常，请使用 journalctl -u qy-dash-core -n 20 查看详细日志${NC}"
    exit 1
fi
