# QY-DASH

<p align="center">
  <strong>Linux 节点自动化管理 · 探针监控 · 订阅分流转换系统</strong>
</p>

<p align="center">
  <a href="docs/USER_GUIDE.md"><img src="https://img.shields.io/badge/📖_详细使用指南-GitHub_Wiki-0284c7?style=flat-square" alt="详细使用指南" /></a>
  <img src="https://img.shields.io/badge/Go-1.24+-00ADD8?style=flat-square&logo=go" alt="Go 1.24+" />
  <img src="https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react" alt="React 19" />
  <img src="https://img.shields.io/badge/TypeScript-5.8+-3178C6?style=flat-square&logo=typescript" alt="TypeScript" />
  <img src="https://img.shields.io/badge/架构-C%2FS_Master%2FAgent-emerald?style=flat-square" alt="C/S 架构" />
  <img src="https://img.shields.io/badge/代理内核-Xray_%26_Sing--box-purple?style=flat-square" alt="双代理核心" />
  <img src="https://img.shields.io/badge/License-MIT-blue?style=flat-square" alt="License" />
</p>

---

## 📑 核心文档导航 (Documentation)

- 📘 **[详细使用与运维指南 (GitHub Wiki 深度文档)](docs/USER_GUIDE.md)**：包含全模块图文级使用说明、双代理内核实战配置、链式代理部署与常见问题排查 FAQ。
- 🏷️ **[版本号与发版规范 (Versioning Guide)](docs/VERSIONING.md)**：严格的语义化发版红线与 CI/CD 规范。

---

## 💡 系统特性

QY-DASH 是面向 Linux VPS 的轻量化节点管理与订阅转换系统，单二进制整合探针监控、双代理内核编排与多端订阅分发：

1. **轻量 C/S 架构**：
   服务端 `qy-dash-core` 采用纯 Go 编写，内嵌 SQLite 与 React 19 SPA 控制台，启动即用；被控端 `qy-dash-agent` 单二进制仅数 MB（常驻内存 < 10MB），无需服务端保存 VPS root 密码，主动出站建立长连接。
2. **Xray-core 与 Sing-box 双内核编排**：
   同时支持 **VLESS-Reality**（免证书）、**Hysteria2**（UDP 拥塞控制）与 **TUIC**。单机支持双协议并行托管，自动规划端口与伪装 SNI。
3. **多网络栈适配**：
   支持 `仅 IPv4`、`IPv4 & IPv6 双栈`、`IPv4 NAT (端口段白名单)` 以及针对廉价纯 IPv6 VPS 的 `仅 IPv6 (自动化 NAT64 路由与 DNS64 注入)`。
4. **网络诊断工具**：
   内置 Google 送中排查、IP 纯净度画像、流媒体与 AI 解锁测试、三网回国链路诊断、GFW 阻断侦测以及公网 TCPing 本地交叉排障。
5. **声明式订阅转换**：
   聚合外部机场与自建 VPS 节点为单一订阅，支持多级正则清洗与智能重命名；弹窗可视化编辑策略组与 `dialer-proxy` 前置代理，按客户端 User-Agent 自动自适应分发 Clash (Mihomo)、Sing-box、V2Ray 格式。
6. **多渠道实时告警通知**：
   原生支持 **Telegram 机器人** 与 **通用 Webhook**（兼容 Discord、Slack、企业微信与飞书），实时推送服务器离线失联、恢复上线以及 VPS 账单到期预警，内置状态防抖避免网络抖动刷屏。

---

## 🏛️ 系统架构拓扑

```
                            ┌────────────────────────┐
                            │    Web 浏览器 控制台    │
                            │   React 19 + Tailwind  │
                            └───────────┬────────────┘
                                        │ HTTP / WebSocket (/ws/metrics, /ws/tty)
                                        ▼
┌─────────────────────────────────────────────────────────────────────────────┐
│                       服务端控制中枢 (qy-dash-core)                         │
│                                                                             │
│  ┌───────────────────────┐  ┌───────────────────────┐  ┌─────────────────┐ │
│  │     RESTful API       │  │   实时指标广播 WebSocket│  │ 订阅转换聚合管线 │ │
│  └───────────┬───────────┘  └───────────┬───────────┘  └────────┬────────┘ │
│              │                          │                       │          │
│  ┌───────────▼───────────┐  ┌───────────▼───────────┐           │          │
│  │ SQLite 驱动 (无 CGO)  │  │  AES-256 主密钥保险箱 │           │          │
│  └───────────────────────┘  └───────────────────────┘           │          │
└──────────────────────────────────────▲──────────────────────────┼───────────┘
                                       │ 长连接加密上报           │
                 ┌─────────────────────┴─────────────────────┐    │ 客户端拉取
                 │                                           │    │ (/sub/:token)
                 ▼                                           ▼    ▼
     ┌───────────────────────┐                   ┌───────────────────────┐
     │  被控 VPS 节点 A      │                   │   客户端软件订阅接入  │
     │  qy-dash-agent 探针   │                   │   Clash / Mihomo      │
     │  Xray / Sing-box 核心 │                   │   Sing-box / V2Ray    │
     └───────────────────────┘                   └───────────────────────┘
```

---

## ⚡ 快速接入被控 VPS 节点

服务端部署完成后，在 Web 控制台点击 **「添加服务器」** 复制一键命令，或直接在任何被控 Linux VPS（Debian / Ubuntu / CentOS / Alpine Linux 等，支持 x86_64 与 ARM64）上执行：

```bash
# 获取注册密钥：Web 控制台「添加服务器」弹窗中可见
SECRET=<你的服务端注册密钥>

# 通用 Linux (Debian / Ubuntu / CentOS 等)
curl -fsSL http://<服务端IP或域名>:2026/install.sh | sh -s -- \
  --server http://<服务端IP或域名>:2026 --secret $SECRET --name "我的节点名称"

# Alpine Linux / 极简环境 (无需 curl / bash)
wget -qO- http://<服务端IP或域名>:2026/install.sh | sh -s -- \
  --server http://<服务端IP或域名>:2026 --secret $SECRET --name "我的节点名称"
```

> **安全机制**：`install.sh` 为公开完全静态脚本，不包含任何服务端凭据，敏感密钥一律通过 `--secret` 显式入参。安装后自动由 Systemd 或 OpenRC 托管常驻并配置开机自启。

常用运维命令：
```bash
systemctl status qy-dash-agent     # 查看 Agent 状态 (Systemd)
rc-service qy-dash-agent status    # 查看 Agent 状态 (Alpine OpenRC)
curl -fsSL http://<服务端IP>:2026/install.sh | sh -s -- --uninstall # 一键卸载
```

---

## 🐳 服务端生产部署 (Docker)

### 方式 1：Docker Compose 部署 (推荐)

在 VPS 上创建 `docker-compose.yml`：

```yaml
services:
  qy-dash:
    image: ghcr.io/<你的GitHub用户名>/qy-dash:latest
    container_name: qy-dash
    restart: unless-stopped
    ports:
      - "2026:2026"
    environment:
      # 管理员账号与密码 (首次部署请设定强密码)
      - WEB_USER=admin
      - WEB_PASS=Your_Strong_Password_2026!
      # 数据库文件持久化位置
      - DB_PATH=/data/qy-dash.db
      # 显式设定固定对称密钥 (建议 32 位随机字符)
      - SECRET=Your_Super_Secret_Key_32_Characters!
    volumes:
      - ./data:/data
```

启动运行：
```bash
docker compose up -d
docker compose logs -f
```

### 方式 2：Docker Run 单命令部署

```bash
mkdir -p /opt/qy-dash/data

docker run -d \
  --name qy-dash \
  --restart unless-stopped \
  -p 2026:2026 \
  -e WEB_USER=admin \
  -e WEB_PASS=Your_Strong_Password_2026! \
  -e SECRET=Your_Super_Secret_Key_32_Characters! \
  -v /opt/qy-dash/data:/data \
  ghcr.io/<你的GitHub用户名>/qy-dash:latest
```

---

## 🎛️ 核心功能全览

### 1. 资产与探针监控
- **毫秒级系统采样**：直读 Linux `/proc`，采集 CPU 利用率、物理内存与 Swap、多盘位存储用量、系统 1/5/15 分钟负载。
- **动态流量与连接**：实时上行/下行速率监控（B/s, KB/s, MB/s 自动切换）、进出双向累计流量、实时 TCP 活跃连接数。
- **免客户端 Web SSH 终端**：浏览器内直接呼出全功能 xterm.js 命令行终端，支持复杂按键与代码高亮。
- **一键磁盘垃圾清理**：安全清理 Docker 悬空层、Systemd 历史日志与 APT/YUM 缓存，自动防范磁盘打满。

### 2. 双代理内核与多网络栈
- **Xray-core**：托管 VLESS-Reality 协议，自动生成密钥对与随机 SNI，无需申请证书。
- **Sing-box**：支持 Hysteria2 与 TUIC 协议，可与 Xray 在同一 VPS 上并存运行，互不干扰。
- **网络栈自适应**：原生适配双栈网络与 NAT 主机；自动注入 NAT64 路由与 DNS64，适配纯 IPv6 主机。
- **Cloudflare 联动**：自动同步创建与清理节点 A / AAAA 域名解析。

### 3. 网络诊断
- **Google 送中检测**：测试 Google 搜索与 YouTube 区域定位，识别送中状态。
- **IP 纯净度画像**：出口 IP、国家地区、运营商 ASN、原生家宽（Residential）与机房（Datacenter）属性判别。
- **流媒体与 AI 解锁**：实测 Netflix、Disney+、YouTube Premium、OpenAI (ChatGPT Web & API) 访问权限。
- **回国路由与 GFW 阻断检测**：三网（电信/联通/移动）回国路径追踪，独立检测 IPv4 与 IPv6 代理端口在境内的阻断状态。
- **TCPing 交叉排障**：公网握手时延测量，联动本地 `LISTEN` 状态诊断安全组/防火墙未放行根因。

### 4. 声明式订阅转换与链式代理
- **多源聚合与容灾降级**：机场外部源（Clash、Sing-box、v2ray、Surge）与自建节点合并输出；上游故障自动降级为最后一次成功缓存。
- **独立节点管理台**：表格化浏览全局节点，支持批量并发延迟与丢包测速，展示 GFW 阻断与送中状态。
- **声明式清洗与格式化**：过滤过期/引流关键词、去除 Emoji、协议白名单、Host:Port 去重、`{region} {index:02d}` 格式化重命名。
- **弹窗策略组编辑器 (`SubProfileGroupModal`)**：
  - 支持 `select`、`url-test`、`fallback` 与 `load-balance` 模式（兼容新版 Clash/Mihomo 规范，已移除 relay）。
  - 内置 URL-TEST 探针库与常用预设模板，支持常用地区快速筛选与置顶成员次序调整。
  - **链式代理支持 (dialer-proxy / detour)**：策略组弹窗直接配置前置中转跳板，支持规则级批量附加前置代理；双向解析 Clash YAML 的 `dialer-proxy`、Sing-box 的 `detour` 与 URI 的 `dialer_proxy`。
- **自适应客户端分发**：根据 HTTP `User-Agent` 自动协商返回对应格式（Clash / Sing-box / V2Ray）；支持 256 位熵安全 Token 与一键轮换。

### 5. 多渠道告警通知 (Telegram & Webhook)
- **Telegram 机器人**：支持配置 Bot Token 与 Chat ID，支持自定义反向代理 API 地址，自动格式化富文本，一键发送联通测试。
- **通用 Webhook**：支持自定义 POST 端点与签名 Secret，兼容标准 Webhook 及 Discord、Slack、企业微信与飞书机器人。
- **智能事件过滤与防抖**：服务器连续超时失联即时告警、恢复上线通知、防抖防轰炸冷却机制；每日自动巡检 VPS 到期时间并在前 7 天、3 天、1 天发送续费预警。

---

## ⚙️ 环境变量与启动参数

| 环境变量 | CLI 参数 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `WEB_USER` | `-user` | `admin` | Web 控制台管理员用户名 |
| `WEB_PASS` | `-pass` | ⚠️ `admin123` | Web 控制台管理员密码（**首次部署请务必修改**） |
| `LISTEN` | `-listen` | `:2026` | 服务监听端口与地址 |
| `DB_PATH` | `-db` | `~/.qy-dash/qy-dash.db` | SQLite 数据库文件绝对路径（自动兼容老版本 `~/.qy-xray/qy-xray.db`） |
| `SECRET` | `-secret` | *(自动生成)* | AES-256 加密主密钥。未指定时会自动在数据库同级目录生成 `master.key`；**迁移数据库时必须同时迁移 `master.key`，否则已有加密数据不可解** |
| `TRUSTED_PROXIES` | `-trusted-proxies` | *(空)* | 可信反向代理 CIDR 网段。仅在位于 Nginx/Cloudflare 之后且需还原真实客户端 IP 时配置 |

---

## 🛠️ 本地开发与代码编译

系统面向 Linux 服务器运行（支持 x86_64 与 ARM64 双架构）：

```bash
# 1. 编译前端生产静态资源 (生成至 web/dist)
make build-web

# 2. 编译服务端、探针客户端与 TUI 客户端
make build

# 3. 高速交叉编译 Linux 双架构生产分发包 (供 Docker 构建与分发)
make build-dist

# 4. 执行全量单元测试 (后端 + 前端)
make test
```

构建产物位于 `bin/` 目录：
- `bin/qy-dash-core`（软链接 `bin/qy-core`）：控制中枢主服务（已内嵌 Web 前端静态资源）
- `bin/qy-dash-agent`（软链接 `bin/qy-agent`）：被控端探针轻量客户端
- `bin/qy-dash-tui`（软链接 `bin/qy-tui`）：终端纯键盘驱动管理客户端

---

## 📄 开源许可证

本项目基于 [MIT 许可证](LICENSE) 开源。
