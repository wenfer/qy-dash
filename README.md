# QY-XRAY - 终端 Xray 节点与 VPS 自动化管理工具 (TUI)

`qy-xray` 是一款专为极客与网络运维打造的高颜值、沉浸式终端用户界面（TUI）管理工具。通过单一静态可执行文件，支持多台 VPS 主机资产管理、多网络栈/NAT 适配、Cloudflare 双栈域名解析自动同步、Xray 节点远程一键部署以及客户端连接快速导出。

---

## 🌟 核心特性

1. **多形态网络栈与 NAT 支持**：
   - `仅 IPv4 (IPv4 Only)`：标准公网 IPv4 主机。
   - `IPv4 & IPv6 双栈 (Dual-Stack)`：原生双栈公网主机。
   - `IPv4 NAT (共享 IP)`：支持配置可用端口范围（如 `10000-10020, 10050`），部署时严格进行端口合法性前置拦截。
   - `仅 IPv6 (IPv6 Only)`：支持纯 IPv6 VPS，并在远程部署时自动注入公共 NAT64 DNS，彻底解决纯 IPv6 主机无法访问 GitHub 的痛点。
2. **Cloudflare 双栈 DNS 自动绑定**：
   - 配置 Cloudflare API Token 与主域名。
   - 部署节点时，系统依据 VPS 真实网络类型自动创建/更新 `A` 记录（IPv4）、`AAAA` 记录（IPv6）或同时写入双栈记录，直连模式解析（`Proxied=false`）。
3. **自动化 Xray-core 部署（VLESS-Reality）**：
   - 远程环境自动识别（Debian / Ubuntu / CentOS / Alpine 及 amd64 / arm64 架构）。
   - 本地自动生成 x25519 密钥对与 ShortId，下发标准 Reality 模板。
   - 自动纳管 systemd 服务守护，并自动识别 `ufw` / `firewalld` / `iptables` 放行监听端口。
4. **客户端连接极速导出**：
   - 自动拼装标准 `vless://` 客户端分享链接，支持快捷键一键复制到剪贴板。
   - 终端内直接使用 Unicode/UTF-8 字符块渲染高清二维码，手机扫码即可导入。
5. **安全与零依赖交付**：
   - VPS 密码、私钥与 Cloudflare API Token 采用 **AES-256-GCM** 落盘加密存储。
   - 存储采用纯 Go SQLite 实现，**零 CGO 依赖**，全平台单文件绿色运行。

---

## 🚀 快速开始

### 1. 本地构建与运行

需要 Go 1.22+：

```bash
# 编译本地二进制 (输出至 bin/qy-xray)
make build

# 启动 TUI 界面
./bin/qy-xray
```

### 2. 常用运行选项

```bash
# 指定自定义数据库文件存储位置
./bin/qy-xray --db /path/to/my-nodes.db

# 指定主解密密钥 (若未指定，默认使用本机自动生成的安全密钥 ~/.qy-xray/master.key)
./bin/qy-xray --secret "my-custom-passphrase"
```

### 3. 全平台交叉编译

通过一条命令为 macOS、Linux 和 Windows 编译全部单文件分发物：

```bash
make build-all
```

输出产物位于 `bin/`：
- `qy-xray-darwin-arm64` (macOS Apple Silicon M系列)
- `qy-xray-darwin-amd64` (macOS Intel)
- `qy-xray-linux-amd64` (Linux x86_64)
- `qy-xray-linux-arm64` (Linux aarch64)
- `qy-xray-windows-amd64.exe` (Windows 64位)

---

## ⌨️ 快捷键与操作指南

### 主界面操作
- `Tab` / `1-3`：在 **[1] 服务器列表**、**[2] Cloudflare 设置**、**[3] 帮助指南** 之间切换。
- `↑ / ↓` 或 `k / j`：在服务器列表中移动光标。
- `a`：添加新的 VPS 服务器。
- `e`：编辑当前光标所在的 VPS 配置。
- `d`：删除当前 VPS 记录（带防误触确认对话框）。
- `i`：为选中的 VPS 触发一键自动部署 Xray。
- `v`：打开全屏终端二维码视图（支持在终端中直接扫码）。
- `c`：一键将当前节点的客户端分享链接复制到系统剪贴板。
- `r`：全局刷新，重新执行 TCP 延迟测试与探活。
- `q`：退出应用程序。

### 部署向导
1. 在 **[2] Cloudflare 设置** 中填入 Cloudflare API Token（需具备 `Zone.DNS:Edit` 权限）与托管的主域名（如 `example.com`），按 Enter 保存并校验。
2. 在 **[1] 服务器列表** 中按 `a` 录入 VPS 信息（指定主机、端口、密码与网络类型）。若是 NAT 机器，请填写 NAT 端口段。
3. 选中该服务器按 `i`，选择端口、子域名与伪装域名，按 Enter 启动全自动安装。
4. 安装完成后，按 `v` 扫码或按 `c` 复制链接使用！
