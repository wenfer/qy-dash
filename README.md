# QY-XRAY v2.0 - 节点自动化管理与服务器监控系统

`QY-XRAY` 是一个面向 VPS 运维与代理协议管理的一站式系统。v2.0 进行了彻底的架构解耦与升级：抽取独立的 **`qy-core` 后端守护进程（仅需在 Linux 服务端以 systemd 方式运行）**，内置**基准 Komari Monitor 的高精度服务器探针引擎**，并同时提供**现代 Web 监控控制台**与**沉浸式 TUI 终端客户端**。

---

## 🚀 核心架构与功能特性

### 1. 架构拓扑 (Core + Web & TUI 双端)
- **`qy-core`（Linux 服务端守护进程）**：
  - 承载整个系统的持久化（纯 Go SQLite，零 CGO）、凭据对称加密（AES-256-GCM）。
  - 提供 RESTful HTTP API 与用于实时指标广播的 WebSocket 管道。
  - 内嵌轻量现代化 SPA 网页控制台，启动即可通过浏览器访问。
- **Komari Monitor 级探针引擎 (Probe Engine)**：
  - **静态/硬件指标**：系统发行版、内核版本、架构、CPU 型号、CPU 核心数、系统已运行时间（Uptime）。
  - **动态资源占用**：CPU 实时使用率、内存与 Swap（已用/总量/百分比）、根磁盘占用、系统 1/5/15 分钟负载（Load Average）。
  - **网络与流量（Komari 核心）**：实时上行带宽（KB/s 或 MB/s）、实时下行带宽、历史累计出站与入站流量吞吐、活跃 TCP 连接数。
  - **免安装 Agent（零侵入）**：直接复用目标 VPS 的 SSH 会话，毫秒级读取 `/proc`，目标机器无需安装任何二进制或守护进程。
- **双端客户端 (Dual Frontends)**：
  - **Web 控制台**：卡片式仪表盘、实时网络流量柱状/仪表动效、Xray 节点二维码弹窗、暗色极客 UI。
  - **TUI 终端客户端 (`qy-tui`)**：使用 Charmbracelet (Bubbletea) 构建，纯键盘驱动，支持秒级快速操作。
- **Xray 节点与多网络栈/NAT 自动化编排**：
  - 支持 `仅 IPv4`、`IPv4 & IPv6 双栈`、`IPv4 NAT (端口段白名单)` 及 `仅 IPv6 (NAT64 自动注入)`。
  - 自动为每个节点配置免证书的 VLESS-Reality 协议并配置 systemd 守护。
  - 联动 Cloudflare API 自动管理 A 与 AAAA 记录，实现域名双栈智能绑定。

---

## 🛠️ Linux 服务端一键安装部署

只需在您的 Linux 宿主机上执行安装脚本：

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

安装成功后即可直接在浏览器中打开：
👉 `http://<服务器公网IP>:2026`

---

## 💻 本地构建与快速上手

### 1. 编译构建
```bash
# 编译本地可执行文件 (输出至 bin/)
make build

# 或一键编译全平台发布物
make build-all
```

构建输出：
- `bin/qy-core`：Linux 服务端核心（含 Web 控制台与探针引擎）
- `bin/qy-tui`：终端 TUI 客户端
- `bin/qy-core-linux-amd64` / `bin/qy-core-linux-arm64`：生产级 Linux Core 发布包
- `bin/qy-tui-*`：跨平台（macOS、Linux、Windows）终端客户端

### 2. 运行服务端
```bash
# 启动 core 服务端 (监听端口 2026)
./bin/qy-core --listen :2026 --db ~/.qy-core/qy-core.db
```

### 3. 运行 TUI 客户端
```bash
# 启动 TUI 界面
./bin/qy-tui
```

---

## 📡 核心 API 端点概览

| Method | Endpoint | 说明 |
| :--- | :--- | :--- |
| `GET` | `/` | 访问内嵌的 Komari 风格 Web 控制台 SPA |
| `GET` | `/api/v1/overview` | 全网聚合指标（总带宽、总流量、在线主机数） |
| `GET` | `/api/v1/servers` | 获取所有 VPS 服务器资产列表与最新探针快照 |
| `POST` | `/api/v1/servers` | 添加 VPS 主机（支持 IPv4/双栈/NAT/IPv6） |
| `DELETE` | `/api/v1/servers/:id?clean_dns=true` | 删除指定 VPS，支持联动清理 Cloudflare 记录 |
| `POST` | `/api/v1/servers/:id/deploy` | 远程一键部署 Xray (VLESS-Reality) |
| `GET/POST` | `/api/v1/settings/cloudflare` | Cloudflare API Token 与主域名配置及校验 |
| `WS` | `/ws/metrics` | 探针实时推送 WebSocket 管道（全节点秒级广播） |
