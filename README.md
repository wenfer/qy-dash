# QY-XRAY v2.0 - 节点自动化管理与服务器监控系统

`QY-XRAY` 是一个面向 VPS 运维与代理协议管理的一站式系统。v2.0 进行了彻底的架构解耦与升级：抽取独立的 **`qy-core` 后端守护进程（支持 Docker 容器化或 Linux systemd 服务运行）**，内置**基准 Komari Monitor 的高精度服务器探针引擎**，并同时提供**现代 Web 监控控制台**与**沉浸式 TUI 终端客户端**。

---

## 核心架构与功能特性

### 1. 架构拓扑 (Core + Web & TUI 双端)
- **`qy-core`（服务端守护核心）**：
  - 承载整个系统的持久化（纯 Go SQLite，零 CGO）、凭据对称加密（AES-256-GCM）。
  - **Web 登录认证与鉴权**：保护管理端 API 与 WebSocket 管道，支持通过 Docker 环境变量或 CLI 参数指定管理员账号密码，采用安全无状态 HMAC-SHA256 Token 签名校验。
  - 提供 RESTful HTTP API 与用于实时指标广播的 WebSocket 管道 (`/ws/metrics`) 以及免客户端 Web 终端 (`/ws/tty`)。
  - 内嵌轻量现代化 SPA 网页控制台，启动即可通过浏览器访问。
- **现代化 C/S (Master / Agent) 架构 (主流探针模式)**：
  - **`qy-agent`（轻量采集客户端）**：单二进制（仅数 MB，内存占用 < 10MB），通过一键命令在被控 VPS 执行，自动注册并守护运行。
  - **零凭据暴露与零端口要求**：服务端不需要保存 VPS root 密码或私钥，被控端通过 HTTP/WebSocket 出站向服务端上报，即使机器在 NAT 内网或防火墙后也能即插即用。
  - **Web 一键添加节点**：进入控制台点击“添加服务器”，复制命令在 VPS 执行即可秒级上线。
- **Komari Monitor 级探针引擎 (Probe Engine)**：
  - **静态/硬件指标**：系统发行版、内核版本、架构、CPU 型号、CPU 核心数、系统已运行时间（Uptime）。
  - **动态资源占用**：CPU 实时使用率、内存与 Swap（已用/总量/百分比）、根磁盘占用、系统 1/5/15 分钟负载（Load Average）。
  - **网络与流量（Komari 核心）**：实时上行带宽（KB/s 或 MB/s）、实时下行带宽、历史累计出站与入站流量吞吐、活跃 TCP 连接数。
  - **高精度低开销**：毫秒级采样 `/proc` 与系统调用，零依赖、零额外负载。
- **双端客户端 (Dual Frontends)**：
  - **Web 控制台**：卡片与表格视图、实时网络流量柱状动效、Web 终端直连、Xray 节点二维码弹窗、暗色极客 UI。
  - **TUI 终端客户端 (`qy-tui`)**：使用 Charmbracelet (Bubbletea) 构建，纯键盘驱动，支持秒级快速操作。
- **Xray 节点与多网络栈/NAT 扩展编排**：
  - Xray 为可选扩展服务，默认不强制安装；未安装时主机纯监控运行。
  - 支持 `仅 IPv4`、`IPv4 & IPv6 双栈`、`IPv4 NAT (端口段白名单)` 及 `仅 IPv6 (NAT64 自动注入)`。
  - 自动为每个节点配置免证书的 VLESS-Reality 协议并配置 systemd 守护。
  - 联动 Cloudflare API 自动管理 A 与 AAAA 记录，实现域名智能绑定与随时一键彻底卸载。

---

## GitHub Actions 自动构建与镜像推送

本项目包含完善的自动化 CI/CD 工作流 [`.github/workflows/docker.yml`](.github/workflows/docker.yml)：
- **多架构原生构建**：自动编译并发布 `linux/amd64` 与 `linux/arm64` 双架构镜像（完美适配 x86_64 VPS 与 Oracle ARM 等云主机）。
- **零配置开箱即用**：原生推送到 GitHub Container Registry (`ghcr.io`)，使用仓库默认的 `GITHUB_TOKEN`，无需任何第三方凭据即可自动推送。
- **支持 Docker Hub（可选）**：若在仓库 `Settings -> Secrets and variables -> Actions` 中配置了 `DOCKERHUB_USERNAME` 和 `DOCKERHUB_TOKEN`，将同时自动推送到 Docker Hub。
- **触发机制**：
  - 推送代码到 `main` / `master` 分支：自动生成 `latest`、`main` 与 `sha-*` 标签。
  - 推送 Git Tag（如 `git tag v2.0.0 && git push --tags`）：自动生成版本标签与 `latest`。
  - 网页手动触发（`workflow_dispatch`）：在 GitHub Actions 页面随时手动点击运行。

### 1. 推送到 GitHub 触发自动打包
```bash
git remote add origin https://github.com/<你的用户名>/qy-xray.git
git branch -M main
git push -u origin main
```
推送后进入 GitHub 仓库页面点击 **Actions** 查看流水线。构建完成后，镜像将自动发布至：
```text
ghcr.io/<你的用户名>/qy-xray:latest
```

> **权限提示（GHCR 镜像公开）**：
> 默认情况下，首次推送的 Package 可能是 Private。在 GitHub 仓库右侧栏点击 **Packages** -> 点击 `qy-xray` -> 进入 **Package settings** -> 滑到最底部 **Danger Zone** -> 点击 **Change visibility** 修改为 **Public**，之后在任何 VPS 上均可免密直接拉取。

---

## VPS 生产环境部署（拉取镜像）

### 方式 1：Docker Compose 部署（推荐）

在 VPS 任意目录下创建 `docker-compose.yml`：

```yaml
services:
  qy-xray:
    image: ghcr.io/<你的GitHub用户名>/qy-xray:latest
    container_name: qy-xray
    restart: unless-stopped
    ports:
      - "2026:2026"
    environment:
      # Web 控制台登录认证凭据 (请修改为强密码)
      - WEB_USER=admin
      - WEB_PASS=your_strong_password
      # 数据库存储路径 (挂载到 /data 卷)
      - DB_PATH=/data/qy-xray.db
    volumes:
      - ./data:/data
```

启动并运行：
```bash
# 启动
docker compose up -d

# 查看日志
docker compose logs -f

# 更新至最新镜像
docker compose pull && docker compose up -d
```

### 方式 2：Docker Run 命令行启动

```bash
mkdir -p /opt/qy-xray/data

docker run -d \
  --name qy-xray \
  --restart unless-stopped \
  -p 2026:2026 \
  -e WEB_USER=admin \
  -e WEB_PASS=your_strong_password \
  -v /opt/qy-xray/data:/data \
  ghcr.io/<你的GitHub用户名>/qy-xray:latest
```

---

## Linux 宿主机原生安装部署

### 1. 一键安装脚本
```bash
# 本地直接安装
sudo bash scripts/install.sh

# 一键卸载命令
sudo bash scripts/install.sh uninstall
```

**脚本自动完成：**
1. 校验 CPU 架构（支持 `x86_64` 与 `aarch64`）。
2. 将 `qy-core` 安装至 `/usr/local/bin/qy-core`。
3. 注册并启动 systemd 系统服务 `/etc/systemd/system/qy-core.service`。
4. 自动在 UFW 或 Firewalld 防火墙中放行默认 Web 端口 `2026/tcp`。
5. 服务开机自动启动，奔溃自动重启。

---

## 环境变量与启动参数

| 环境变量 | CLI 参数 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `WEB_USER` | `-user` | `admin` | Web 控制台管理员登录用户名 |
| `WEB_PASS` | `-pass` | `admin123` | Web 控制台管理员登录密码 |
| `LISTEN` | `-listen` | `:2026` | 服务监听端口与地址 |
| `DB_PATH` | `-db` | `~/.qy-core/qy-core.db` | SQLite 数据库持久化路径 |
| `SECRET` | `-secret` | *(自动生成)* | SSH 密码/密钥等资产 AES-256 加密主密钥 |

---

## 本地构建与快速上手

### 1. 编译构建
```bash
# 1. 编译前端生产静态资源
make build-web

# 2. 编译服务端核心与 TUI 客户端 (输出至 bin/)
make build

# 或一键编译全平台发布物
make build-all
```

构建输出：
- `bin/qy-core`：Linux 服务端核心（内嵌 React SPA 前端与探针引擎）
- `bin/qy-tui`：终端 TUI 客户端
- `bin/qy-core-linux-amd64` / `bin/qy-core-linux-arm64`：生产级 Linux Core 发布包
- `bin/qy-tui-*`：跨平台（macOS、Linux、Windows）终端客户端

### 2. 启动服务端
```bash
# 带自定义用户名密码启动
WEB_USER=admin WEB_PASS=mypassword ./bin/qy-core --listen :2026
```

---

## 核心 API 端点概览

| Method | Endpoint | 认证需求 | 说明 |
| :--- | :--- | :--- | :--- |
| `GET` | `/` | 公开 | 访问内嵌的 Komari 风格 Web 控制台 SPA |
| `POST` | `/api/v1/auth/login` | 公开 | 用户密码登录，签发 7 天有效期的 Token |
| `GET` | `/api/v1/auth/status` | 公开 | 查询当前登录状态与当前用户名 |
| `POST` | `/api/v1/auth/logout` | 公开 | 退出登录 |
| `GET` | `/api/v1/overview` | 需认证 | 全网聚合指标（总带宽、总流量、在线主机数） |
| `GET` | `/api/v1/servers` | 需认证 | 获取所有 VPS 服务器资产列表与最新探针快照 |
| `POST` | `/api/v1/servers` | 需认证 | 添加/修改 VPS 主机（支持 IPv4/双栈/NAT/IPv6） |
| `DELETE` | `/api/v1/servers/:id?clean_dns=true` | 需认证 | 删除指定 VPS，支持联动清理 Cloudflare 记录 |
| `POST` | `/api/v1/servers/:id/deploy` | 需认证 | 远程一键部署 Xray 扩展服务 (VLESS-Reality) |
| `GET` | `/api/v1/servers/:id/xray/config` | 需认证 | 读取/探测服务器现有 Xray 配置与解析连接方式 |
| `PUT` | `/api/v1/servers/:id/xray/config` | 需认证 | 远端语法校验、备份并应用修改后的 Xray 配置 |
| `POST` | `/api/v1/servers/:id/xray/action` | 需认证 | 控制远程 Xray 服务的启动/停止/重启 |
| `DELETE` | `/api/v1/servers/:id/xray` | 需认证 | 彻底卸载 Xray 扩展服务并清理 DNS 解析 |
| `GET/POST`| `/api/v1/settings/cloudflare` | 需认证 | Cloudflare API Token 与主域名配置及校验 |
| `WS` | `/ws/metrics` | 需认证 | 探针实时推送 WebSocket 管道（支持 query param `?token=`） |
| `WS` | `/ws/tty` | 需认证 | 远程 VPS 免客户端 Web SSH 终端 |
