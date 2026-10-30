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
- **节点扩展诊断工具：IP 纯净度与流媒体/AI 解锁测试**：
  - **Google "送中" 状态深度分析**：精准检测 IP 是否被 Google 判定为中国大陆（CN）受限区域，排查 YouTube Premium 无法购买及搜索重定向异常。
  - **IP 归属与属性画像**：检测公网出口 IP、归属地理位置（国家/城市）、运营商/ISP、自治域 ASN、机房/数据中心（Datacenter）与原生住宅宽带（Residential）属性，以及 Cloudflare CDN 边缘节点三字码（Colo）与 WARP 状态。
  - **AI 与主流流媒体解锁矩阵**：实时探测 OpenAI / ChatGPT（API & Web 访问权限）、YouTube Premium、Netflix（全部片库/自制剧/封锁）、Disney+ 解锁状态。
- **网络与端口连通性检查 (TCPing & 防火墙排障)**：
  - **公网 TCP 握手时延测量**：支持单端口、多端口（`22, 80, 443, 8443`）或区间段（`8080-8085`）并发 TCP 握手，精准输出 `开放 (Open)`、`拒绝 (Closed)`、`超时/阻断 (Filtered)` 状态及毫秒级往返时延（RTT）。
  - **远端本地监听交叉校验**：联动在线 Agent 探测目标操作系统本地是否真正处于 `LISTEN` 状态。
  - **智能排障根因判定**：自动定位并指出“服务已在本地监听但外部完全超时，多为云服务商入方向安全组或系统防火墙未放行，亦或端口遭受网络阻断”等关键根因。
  - **双模式运行**：既可在单机节点操作栏一键发起，亦可在控制台顶部全局发起对任意第三方 IP/域名的通用 TCPing 测试。
- **订阅转换（多来源合并为一条订阅链接）**：
  - **多源聚合**：把机场订阅（v2ray Base64 / Clash YAML / sing-box JSON）与本系统自建节点合并为一个订阅地址，客户端导入一次即可用全部节点。
  - **转换管道**：Fetch → Decode → Merge → Filter → Dedup → Rename → Sort → Limit → Render，支持协议白名单、包含/排除关键词、自动剔除「过期 / 失效 / 官网 / 群」等引流占位节点、去重、重命名模板（含 `{region}` 等占位符）、地区排序与节点数截断。
  - **多格式渲染**：按目标格式输出 v2ray、Clash、Clash.Meta 与 sing-box；客户端按 `User-Agent` 自动适配格式，也可通过 `/clash`、`/singbox` 或 `?format=` 强制指定。
  - **地区组按节点生成**：地区没有可用节点时，省略该地区策略组、组引用及对应分流规则；节点恢复后自动重新生成。Clash、Clash.Meta、sing-box 与 Shoes 均支持。
  - **失败隔离与缓存**：上游任一源故障不影响整体输出，自动降级为最后一次成功的内容；渲染结果落库缓存，避免高频拉取反复回源触发机场风控。
  - **安全默认**：上游 URL 加密存储并脱敏展示；拉取外部地址启用 SSRF 防护（scheme 白名单、私有网段拦截、重定向逐跳校验、响应体上限）；公开订阅端点采用 256 位熵 Token 与按 IP 限流，并支持一键轮换。

---

## 快速接入被控 VPS 节点 (C/S 架构即插即用)

服务端启动后，在控制台点击 **“添加服务器”**，或直接在任何需要监控的被控 Linux VPS（支持 x86_64 与 ARM64，全面兼容 Debian/Ubuntu/CentOS 以及 Alpine Linux）上以 root 权限执行：

```bash
# 注册密钥可在控制台「添加主机」页面查看
SECRET=<你的注册密钥>

# 通用 Linux (Debian / Ubuntu / CentOS 等)
curl -fsSL http://<你的服务端IP或域名>:2026/install.sh | sh -s -- \
  --server http://<你的服务端IP或域名>:2026 --secret $SECRET --name <节点名称>

# Alpine Linux / 极简环境 (无需 curl / bash)
wget -qO- http://<你的服务端IP或域名>:2026/install.sh | sh -s -- \
  --server http://<你的服务端IP或域名>:2026 --secret $SECRET --name <节点名称>
```

> **安全说明**：安装脚本是**完全静态**的公开文件，服务端地址与注册密钥一律经
> `--server` / `--secret` 参数传入——任何人都能下载脚本，但拿不到面板密钥。
> 控制台「添加主机」页面会直接生成含密钥的完整命令，复制即可。

### 安装脚本执行过程：
1. 自动检测 VPS 的 CPU 架构（`x86_64` / `aarch64`）。
2. 从服务端获取匹配的静态二进制 `qy-agent` 至 `/usr/local/bin/qy-agent`。
3. 自动识别守护进程管理器：
   - **Systemd**：配置 `/etc/systemd/system/qy-agent.service` 并设为开机自启。
   - **OpenRC (Alpine Linux)**：配置 `/etc/init.d/qy-agent`，使用 `supervise-daemon` 实现崩溃自启与后台常驻。
4. 立即启动并向服务端建立长连接隧道，秒级在 Web 控制台点亮上线。

### 被控端常用运维命令：
```bash
# 查看 Agent 运行状态
systemctl status qy-agent          # Systemd (Debian / Ubuntu / CentOS)
rc-service qy-agent status         # Alpine Linux (OpenRC)

# 查看实时采集上报日志
journalctl -u qy-agent -f          # Systemd
tail -f /var/log/qy-agent.log       # Alpine Linux (OpenRC)

# 一键卸载 Agent
curl -fsSL http://<你的服务端IP或域名>:2026/install.sh | sh -s -- --uninstall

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

  配置完成后，流水线遵循严格的发版规范：**仅在推送版本标签（例如 `v2.0.1`）时触发打包部署**，日常 `main` 分支代码提交不触发打包构建。流水线不仅会自动构建并推送多架构镜像，还会**自动通过 SSH 登录 VPS 执行免停机平滑更新**。

---

## 🏷️ 版本号管理与发版规范

项目严格遵循语义化版本号管理体系（详细见 [docs/VERSIONING.md](docs/VERSIONING.md)）：

- **第一位 Major (`X.0.0`)**：🔒 **严格红线** —— **用户未明确要求，绝对不得增加第一位版本号**。仅在系统发生代际颠覆性重构且经用户明确指示时方可增加。
- **第二位 Minor (`x.Y.0`)**：⚠️ **重构门槛** —— **无大规模重构，绝对不得增加第二位版本号**。仅在跨模块核心架构重写并向用户明确说明后方可增加。
- **第三位 Patch (`x.y.Z`)**：⚡ **默认规则** —— **日常迭代默认一律只变更第三位版本号**（功能新增、Bug 修复、UI 优化、配置调优等均在此位递增，如 `v2.0.0` ➔ `v2.0.1` ➔ `v2.0.2`）。

### 标准发版命令：
```bash
# 1. 提交日常代码至 main (不触发 CI 构建)
git add . && git commit -m "feat: 新特性描述" && git push origin main

# 2. 依据规范创建第三位递增标签并推送 (自动触发编译与部署)
git tag -a v2.0.1 -m "Release v2.0.1: 功能更新描述"
git push origin v2.0.1
```

---

## 环境变量与启动参数

| 环境变量 | CLI 参数 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `WEB_USER` | `-user` | `admin` | Web 控制台管理员用户名 |
| `WEB_PASS` | `-pass` | `admin123` | Web 控制台管理员密码 |
| `LISTEN` | `-listen` | `:2026` | 服务监听端口与地址 |
| `DB_PATH` | `-db` | `~/.qy-core/qy-core.db` | SQLite 数据库路径 (Docker 中为 `/data/qy-xray.db`) |
| `SECRET` | `-secret` | *(自动生成)* | AES-256 加密主密钥。留空时自动生成并持久化到 `master.key`；**若该文件无法写入，服务会拒绝启动**（否则重启后所有加密数据将永久无法解密）。**迁移数据库目录时必须一并迁移同目录的 `master.key`，否则旧数据不可解**；最稳妥的做法是显式设置本项 |
| `WEB_PASS` | `-pass` | ⚠️ `admin123` | 控制台管理员密码。**首次启动务必修改**——默认值公开可知，启动时若检测到弱口令会打印醒目告警 |
| `TRUSTED_PROXIES` | `-trusted-proxies` | *(空)* | 可信反向代理网段，逗号分隔的 CIDR 或单个 IP。**仅当服务位于 Nginx / Cloudflare 等反代之后时才需配置**；留空表示不采信 `CF-Connecting-IP` / `X-Forwarded-For`（裸机直连部署的默认即安全）。填错或过宽会削弱限流与审计的 IP 可信度 |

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
| `GET/POST` | `/api/v1/subscriptions/sources` | 需认证 | 订阅源列表（URL 脱敏）与新增 |
| `PUT/DELETE` | `/api/v1/subscriptions/sources/:id` | 需认证 | 更新 / 删除订阅源 |
| `POST` | `/api/v1/subscriptions/sources/:id/preview` | 需认证 | 试拉取 + 解析预览（不入库） |
| `POST` | `/api/v1/subscriptions/sources/:id/refresh` | 需认证 | 手动立即刷新指定源 |
| `GET/POST` | `/api/v1/subscriptions/rules` | 需认证 | 转换规则列表与新增 |
| `PUT/DELETE` | `/api/v1/subscriptions/rules/:id` | 需认证 | 更新 / 删除转换规则 |
| `GET/POST` | `/api/v1/subscriptions/outputs` | 需认证 | 输出订阅列表（含订阅链接）与新增 |
| `PUT/DELETE` | `/api/v1/subscriptions/outputs/:id` | 需认证 | 更新 / 删除输出订阅 |
| `POST` | `/api/v1/subscriptions/outputs/:id/rotate-token` | 需认证 | 重置公开 Token（旧链接立即失效） |
| `POST` | `/api/v1/subscriptions/outputs/:id/preview` | 需认证 | 用真实数据预览转换结果 |
| `GET` | `/sub/:token` | 公开（Token） | 客户端订阅入口，按 `User-Agent` 自动协商格式 |
| `GET` | `/sub/:token/clash`、`/sub/:token/singbox` | 公开（Token） | 指定格式后缀的订阅快捷方式 |
| `WS` | `/ws/metrics` | 需认证 | 探针实时指标推送管道（支持 `?token=` 鉴权） |
| `WS` | `/ws/tty` | 需认证 | 远程免客户端 Web SSH 终端直连 |
