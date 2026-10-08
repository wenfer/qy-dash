# QY-XRAY v2.0 - 节点自动化管理与服务器监控系统

`QY-XRAY` 是一个专为 Linux 服务器设计的轻量运维管理与网络节点编排系统。v2.0 采用现代化 **C/S (Master / Agent) 架构**，彻底解耦服务端守护核心与被控端探针，内置高精度服务器性能指标采集引擎，并提供现代 Web 控制台与纯键盘驱动的 TUI 终端客户端。

---

## 核心架构与功能特性

### 1. 架构拓扑 (Master + Agent + Dual Frontends)
- **`qy-core`（服务端控制中枢）**：
  - **轻量持久化**：采用纯 Go SQLite 驱动，零外部数据库依赖，零 CGO 编译依赖。
  - **凭据安全**：内置 AES-256-GCM 对称加密，安全保护配置与关键数据。
  - **Web 登录认证与鉴权**：通过环境变量或参数自定义管理员账号密码，采用安全无状态 HMAC-SHA256 Token 鉴权。
  - **嵌入式控制台**：内嵌 React + TypeScript SPA 生产级前端，启动即通过浏览器开箱即用。
  - **实时通道**：提供 WebSocket 指标广播 (`/ws/metrics`) 以及免客户端 Web SSH 终端 (`/ws/tty`)。
- **`qy-agent`（轻量被控端客户端）**：
  - **主流 C/S 探针模式**：单二进制设计（仅数 MB，内存占用 < 10MB），无需常驻重型运行时。
  - **零凭据暴露与零端口开放要求**：服务端无需保存被控机 root 密码或 SSH 密钥；Agent 主动向服务端出站上报，兼容内网、NAT 与严格防火墙环境。
  - **秒级自动注册**：在 VPS 执行一键命令即可自动识别架构并注册到服务端控制台。
- **高精度低开销探针引擎**：
  - **静态硬件信息**：操作系统发行版、内核版本、CPU 架构、CPU 型号与核心数、系统已运行时间（Uptime）。
  - **动态资源占用**：CPU 实时使用率、内存与 Swap（已用/总量/占用百分比）、根磁盘用量、系统 1/5/15 分钟负载。
  - **网络与流量监控**：实时上下行带宽速率（KB/s 或 MB/s）、累计出站与入站流量吞吐统计、活跃 TCP 连接数。
  - **毫秒级系统采样**：直接读取 Linux `/proc` 与系统内核调用，CPU 与内存开销几乎为零。
- **Xray 节点与多网络栈编排 (可选扩展)**：
  - 支持 `仅 IPv4`、`IPv4 & IPv6 双栈`、`IPv4 NAT (端口段白名单)` 与 `仅 IPv6 (NAT64 自动注入)`。
  - 自动生成并配置免证书 VLESS-Reality 协议，配置 systemd 守护。
  - 联动 Cloudflare API 自动管理 A / AAAA 域名解析，支持随时一键彻底卸载。

---

## 快速接入被控 VPS 节点 (C/S 架构即插即用)

服务端启动后，在控制台点击 **“添加服务器”**，或直接在任何需要监控的被控 Linux VPS（支持 x86_64 与 ARM64）上以 root 权限执行：

```bash
curl -fsSL http://<你的服务端IP或域名>:2026/api/v1/agent/install-script | bash -s -- --server http://<你的服务端IP或域名>:2026 --name <节点名称>
```

### 安装脚本执行过程：
1. 自动检测 VPS 的 CPU 架构（`x86_64` / `aarch64`）。
2. 从服务端获取匹配的 `qy-agent` 二进制至 `/usr/local/bin/qy-agent`。
3. 创建 systemd 服务 `/etc/systemd/system/qy-agent.service` 并设为开机自启。
4. 立即启动并向服务端发送握手包，秒级在 Web 控制台点亮上线。

### 被控端常用运维命令：
```bash
# 查看 Agent 运行状态
systemctl status qy-agent

# 查看实时采集上报日志
journalctl -u qy-agent -f

# 停止并卸载 Agent
systemctl stop qy-agent && systemctl disable qy-agent && rm -f /etc/systemd/system/qy-agent.service /usr/local/bin/qy-agent
```

---

## 服务端生产环境部署 (Docker)

### 方式 1：Docker Compose 部署（推荐）

在 VPS 服务器上创建 `docker-compose.yml`：

```yaml
services:
  qy-xray:
    image: ghcr.io/<你的GitHub用户名>/qy-xray:latest
    container_name: qy-xray
    restart: unless-stopped
    ports:
      - "2026:2026"
    environment:
      # 管理员账号与密码 (首次部署请修改强密码)
      - WEB_USER=admin
      - WEB_PASS=your_strong_password
      # 数据库文件持久化位置 (挂载到 /data 卷)
      - DB_PATH=/data/qy-xray.db
    volumes:
      - ./data:/data
```

启动与维护：
```bash
# 启动服务
docker compose up -d

# 查看运行日志
docker compose logs -f

# 优雅更新到最新镜像 (避免产生悬空镜像)
docker compose down
docker compose pull
docker compose up -d
docker image prune -f
```

### 方式 2：Docker Run 单命令运行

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

## GitHub Actions 自动构建与 VPS 自动更新

本项目内置完整的 GitHub Actions 持续集成与交付流水线 [`.github/workflows/docker.yml`](.github/workflows/docker.yml)：

- **原生双架构支持**：自动构建发布 `linux/amd64` 与 `linux/arm64` 双架构镜像（完美适配 x86 服务器与各类 ARM 云服务器）。
- **极速流水线优化**：在 GitHub Runner 上利用 Go 原生并发交叉编译，容器打包仅拷贝二进制，流水线整体耗时压降至约 1 分钟。
- **免配置 GHCR 镜像发布**：自动推送至 GitHub Container Registry (`ghcr.io/<用户名>/qy-xray:latest`)。
- **生产 VPS 自动化部署 (CD)**：
  在 GitHub 仓库中进入 **Settings -> Secrets and variables -> Actions**，配置以下 Secrets：
  - `DEPLOY_HOST`：VPS 服务器 IP 或解析域名
  - `DEPLOY_PASS`：VPS 的 root 登录密码
  - `DEPLOY_PATH`：VPS 上存放 `docker-compose.yml` 的目录绝对路径（例如 `/opt/qy-xray`）
  - `DEPLOY_PORT`：（可选）SSH 端口，默认为 `22`

  配置完成后，每次向 `main` 分支推送代码或发布版本标签，流水线不仅会自动构建推送最新镜像，还会**自动通过 SSH 登录 VPS 执行免停机平滑更新**，完全无需人工手动拉取重启。

---

## 环境变量与启动参数

| 环境变量 | CLI 参数 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `WEB_USER` | `-user` | `admin` | Web 控制台管理员用户名 |
| `WEB_PASS` | `-pass` | `admin123` | Web 控制台管理员密码 |
| `LISTEN` | `-listen` | `:2026` | 服务监听端口与地址 |
| `DB_PATH` | `-db` | `~/.qy-core/qy-core.db` | SQLite 数据库路径 (Docker 中为 `/data/qy-xray.db`) |
| `SECRET` | `-secret` | *(自动生成)* | AES-256 加密主密钥 (留空则自动生成并持久化) |

---

## 本地编译与开发构建

系统仅面向 Linux 服务器运行（支持 x86_64 与 ARM64）：

```bash
# 1. 编译前端生产静态资源 (生成至 web/dist)
make build-web

# 2. 编译服务端、探针客户端与 TUI 客户端
make build

# 3. 高速交叉编译 Linux 双架构生产分发包 (供 Docker 构建与分发)
make build-dist

# 4. 执行全量单元测试
make test
```

构建生成物：
- `bin/qy-core`：服务端核心（内嵌前端静态资源）
- `bin/qy-agent`：被控端探针采集程序
- `bin/qy-tui`：终端 TUI 管理客户端
- `bin/dist/amd64/` & `bin/dist/arm64/`：生产级 Linux 分发二进制

---

## 核心 API 端点概览

| 请求方法 | 端点路径 | 认证需求 | 说明 |
| :--- | :--- | :--- | :--- |
| `GET` | `/` | 公开 | 访问内嵌的 Web 监控控制台 SPA |
| `POST` | `/api/v1/auth/login` | 公开 | 用户名密码登录，签发安全 Token |
| `GET` | `/api/v1/auth/status` | 公开 | 查询当前登录状态与用户信息 |
| `POST` | `/api/v1/auth/logout` | 公开 | 退出登录并作废凭据 |
| `GET` | `/api/v1/agent/install-script` | 公开 | 获取被控端一键自动化安装 Shell 脚本 |
| `GET` | `/api/v1/agent/binary` | 公开 | 按请求架构动态分发 `qy-agent` 二进制 |
| `POST` | `/api/v1/agent/report` | 公开 | Agent 节点自动注册上线与周期性指标上报 |
| `GET` | `/api/v1/overview` | 需认证 | 全网聚合指标（总带宽、总吞吐、在线率等） |
| `GET` | `/api/v1/servers` | 需认证 | 获取所有服务器资产与最新探针快照 |
| `POST` | `/api/v1/servers` | 需认证 | 手动注册或修改服务器属性与网络栈 |
| `DELETE` | `/api/v1/servers/:id` | 需认证 | 删除指定服务器（支持 `?clean_dns=true` 联动清理） |
| `POST` | `/api/v1/servers/:id/deploy` | 需认证 | 远程部署 Xray 扩展服务 (VLESS-Reality) |
| `GET` | `/api/v1/servers/:id/xray/config` | 需认证 | 读取/探测远程 Xray 配置文件及解析节点链接 |
| `PUT` | `/api/v1/servers/:id/xray/config` | 需认证 | 语法校验、备份并更新远端 Xray 配置 |
| `POST` | `/api/v1/servers/:id/xray/action` | 需认证 | 控制远程 Xray 服务的启动、停止与重启 |
| `DELETE` | `/api/v1/servers/:id/xray` | 需认证 | 彻底卸载 Xray 服务并清理 DNS 解析 |
| `GET/POST`| `/api/v1/settings/cloudflare` | 需认证 | 配置与验证 Cloudflare API Token 及主域名 |
| `WS` | `/ws/metrics` | 需认证 | 探针实时指标推送管道（支持 `?token=` 鉴权） |
| `WS` | `/ws/tty` | 需认证 | 远程免客户端 Web SSH 终端直连 |
