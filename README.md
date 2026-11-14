# QY-DASH

<p align="center">
  <strong>Linux 节点监控 · 代理核心托管 · 声明式订阅分流转换系统</strong>
</p>

<p align="center">
  <a href="docs/USER_GUIDE.md"><img src="https://img.shields.io/badge/文档-使用指南-0284c7?style=flat-square" alt="使用指南" /></a>
  <img src="https://img.shields.io/badge/Go-1.24+-00ADD8?style=flat-square&logo=go" alt="Go 1.24+" />
  <img src="https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react" alt="React 19" />
  <img src="https://img.shields.io/badge/TypeScript-5.8+-3178C6?style=flat-square&logo=typescript" alt="TypeScript" />
  <img src="https://img.shields.io/badge/架构-Master%2FAgent-emerald?style=flat-square" alt="架构" />
  <img src="https://img.shields.io/badge/容器-Docker_GHCR-blue?style=flat-square" alt="Docker" />
  <img src="https://img.shields.io/badge/License-MIT-slate?style=flat-square" alt="License" />
</p>

---

![QY-DASH 控制台界面概览](docs/images/dashboard-overview.png)

QY-DASH 是一套面向 Linux 服务器的节点监控、双代理内核自动化编排与多端订阅分流转换系统。系统采用轻量 C/S 架构，服务端内嵌 SQLite 数据库与 React 19 单页应用，支持被控端主动长连接上报、Xray 与 Sing-box 核心协议共存管理、全网络栈适配、多维度网络质量检测与插件化扩展。

## 核心特性

- **轻量 C/S 运行架构**  
  控制端 `qy-dash-core` 单二进制交付，内嵌 Web 管理界面与持久化数据库，开箱即用。被控端 `qy-dash-agent` 资源占用低（常驻内存 < 10MB），无需在服务端保存目标主机 SSH 凭据，通过双向长连接主动上报指标并执行受控运维指令。
- **Xray 与 Sing-box 双内核并行管理**  
  单台 VPS 支持同时托管运行 VLESS-Reality（免申请 TLS 证书）、Hysteria2（UDP 拥塞控制）与 TUIC 协议，端口分配与伪装域名自动校验，互不干扰。
- **全场景网络栈支持**  
  原生支持 IPv4 单栈、IPv4/IPv6 双栈、NAT 端口映射机型；针对纯 IPv6 VPS，可自动配置 NAT64 路由与 DNS64 解析，确保境外网络访问连通性。
- **多维度网络与资产诊断**  
  内置 Google 与 YouTube 定位检测、IP 风险画像识别、流媒体与主流 AI 服务可用性测试、三网回程链路分析以及 GFW 阻断状态侦测。
- **声明式订阅转换与客户端自适应**  
  聚合外部订阅与自建节点，提供可视化的策略组配置、节点清洗与规范重命名规则。依据客户端 `User-Agent` 动态分发对应格式（Clash / Sing-box / V2Ray 等）。
- **进程隔离插件体系**  
  基于 UDS IPC 与独立进程隔离模型构建，提供插件生命周期管理、官方插件市场以及第三方仓库接入能力，支持运行时热挂载与前端动态组件扩展。
- **多渠道故障与运维告警**  
  支持 Telegram Bot 与通用 Webhook（覆盖飞书、企业微信、Discord、Slack 等平台），实时推送节点上下线事件与主机续费预警，内置防抖策略避免网络瞬时抖动造成告警轰炸。

---

## 系统架构

```
                             ┌────────────────────────┐
                             │    Web 浏览器 控制台    │
                             │   React 19 + Tailwind  │
                             └───────────┬────────────┘
                                         │ HTTP / WebSocket (/ws/metrics, /ws/tty)
                                         ▼
┌─────────────────────────────────────────────────────────────────────────────┐
│                         服务端核心 (qy-dash-core)                           │
│                                                                             │
│  ┌───────────────────────┐  ┌───────────────────────┐  ┌─────────────────┐ │
│  │      RESTful API      │  │ 实时指标广播 WebSocket │  │ 订阅聚合与转换管线 │ │
│  └───────────┬───────────┘  └───────────┬───────────┘  └────────┬────────┘ │
│              │                          │                       │          │
│  ┌───────────▼───────────┐  ┌───────────▼───────────┐  ┌────────▼────────┐ │
│  │ SQLite 存储引擎       │  │ AES-256 密钥安全存储  │  │ UDS IPC 插件引擎 │ │
│  └───────────────────────┘  └───────────────────────┘  └─────────────────┘ │
└──────────────────────────────────────▲──────────────────────────┼───────────┘
                                       │ WebSocket 长连接加密上报 │ 客户端拉取
                 ┌─────────────────────┴─────────────────────┐    │ (/sub/:token)
                 │                                           │    │
                 ▼                                           ▼    ▼
     ┌───────────────────────┐                   ┌───────────────────────┐
     │  被控 VPS 节点 A      │                   │   客户端软件订阅接入  │
     │  qy-dash-agent 探针   │                   │   Clash (Mihomo)      │
     │  Xray / Sing-box 核心 │                   │   Sing-box / V2Ray    │
     └───────────────────────┘                   └───────────────────────┘
```

---

## 界面展示

### 1. 主机监控与运维抽屉

控制台提供全局节点概览，支持查看各节点 CPU、内存、存储与实时网络吞吐。在侧边抽屉中可直接执行节点网络诊断、IP 质量检测与磁盘垃圾清理。

![主机管理与运维抽屉](docs/images/host-drawer.png)

### 2. 订阅管理与分流配置

支持对多来源订阅进行聚合、过滤与重命名，并通过可视化界面编排策略组与路由规则，生成具备流量配额管控的单条通用订阅链接。

![订阅管理与分流配置](docs/images/subscription-manager.png)

### 3. 插件中心与扩展市场

支持在线浏览与安装官方生态插件，提供进程级隔离保护，并允许用户添加第三方 Git 插件仓库。

![插件中心与扩展市场](docs/images/plugin-market.png)

---

## 快速开始

### 1. 服务端部署 (Docker Compose)

在控制机或主 VPS 上创建 `docker-compose.yml`：

```yaml
services:
  qy-dash:
    image: ghcr.io/wenfer/qy-dash:latest
    container_name: qy-dash
    restart: unless-stopped
    ports:
      - "2026:2026"
    environment:
      # 管理员账号与密码（首次部署请务必修改为强密码）
      - WEB_USER=admin
      - WEB_PASS=Your_Strong_Password_Here
      # 数据库文件挂载路径
      - DB_PATH=/data/qy-dash.db
      # 加密主密钥种子（可选；留空时将自动生成 master.key 保存在数据卷中）
      - SECRET=Your_Deterministic_Secret_Seed_32_Chars
    volumes:
      - ./data:/data
```

启动服务：

```bash
docker compose up -d
docker compose logs -f
```

启动完成后，使用浏览器访问 `http://<服务端IP>:2026` 即可进入管理控制台。

### 2. 接入被控 VPS 节点

在 Web 控制台点击 **「添加主机」**，复制为当前实例生成的一键接入命令，并在被控 Linux 服务器（Debian / Ubuntu / CentOS / Alpine，支持 x86_64 与 ARM64）上执行：

```bash
# 获取注册密钥：在控制台「添加主机」弹窗中复制
SECRET=<控制台展示的注册密钥>

# 标准 Linux (Debian / Ubuntu / CentOS / Rocky 等)
curl -fsSL http://<服务端地址>:2026/install.sh | sh -s -- \
  --server http://<服务端地址>:2026 --secret $SECRET --name "节点名称"

# Alpine Linux / 极简环境
wget -qO- http://<服务端地址>:2026/install.sh | sh -s -- \
  --server http://<服务端地址>:2026 --secret $SECRET --name "节点名称"
```

被控端服务将由系统 Systemd 或 OpenRC 自动托管常驻并设置开机自启。

常用管理命令：

```bash
systemctl status qy-dash-agent     # 查看 Agent 状态 (Systemd)
rc-service qy-dash-agent status    # 查看 Agent 状态 (Alpine OpenRC)
curl -fsSL http://<服务端地址>:2026/install.sh | sh -s -- --uninstall # 卸载 Agent
```

---

## 环境变量参考

| 变量名 | 命令行参数 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `WEB_USER` | `-user` | `admin` | Web 控制台管理员用户名 |
| `WEB_PASS` | `-pass` | `admin123` | Web 控制台管理员密码（**生产环境必须修改**） |
| `LISTEN` | `-listen` | `:2026` | 服务监听端口与地址 |
| `DB_PATH` | `-db` | `~/.qy-dash/qy-dash.db` | SQLite 数据库文件绝对路径（自动兼容老版本数据文件） |
| `SECRET` | `-secret` | *(自动生成)* | AES-256 加密主密钥。未显式指定时会在数据库同级目录生成 `master.key`；**迁移数据库时必须一同备份迁移 `master.key`** |
| `TRUSTED_PROXIES` | `-trusted-proxies` | *(空)* | 可信反向代理 CIDR 网段。服务部署在 Nginx / Cloudflare 之后需还原真实来源 IP 时配置 |

---

## 本地编译与构建

项目采用 Go 1.24+ 与 Node.js 22+：

```bash
# 1. 构建前端 SPA 产物（生成至 web/dist）
make build-web

# 2. 编译服务端、探针端与 TUI 客户端二进制
make build

# 3. 交叉编译 Linux 双架构生产分发产物（用于 Docker 封装）
make build-dist

# 4. 执行全量单元测试
make test
```

构建生成的二进制文件位于 `bin/` 目录：
- `bin/qy-dash-core`：主控端服务（已内嵌 Web 前端静态资源）
- `bin/qy-dash-agent`：被控端探针客户端
- `bin/qy-dash-tui`：终端纯键盘驱动管理工具

---

## 拓展文档

- [详细使用与运维指南](docs/USER_GUIDE.md)：涵盖各功能模块操作指南、双内核协议实操、链式代理排障与 FAQ。
- [官方插件生态与开发手册](https://github.com/wenfer/qy-plugins)：官方插件市场、插件清单规范、Go SDK 与开发示例。
- [版本号规范与发版流程](docs/VERSIONING.md)：语义化版本控制规范与 CI/CD 说明。

---

## 开源协议

本项目基于 [MIT License](LICENSE) 开源。
