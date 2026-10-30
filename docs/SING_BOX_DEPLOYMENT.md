# sing-box 部署设计

面板支持在部署时选择 Xray-core 或 sing-box。旧请求未传 `core` 时仍按 Xray-core 的 VLESS Reality 模式处理；新界面默认选择 sing-box，并可独立启用以下协议实例：

| 实例 | 传输 | 默认用途 | 服务端端口 |
| --- | --- | --- | --- |
| VLESS + REALITY + Vision | TCP | 稳定的通用代理连接 | 独立 TCP 端口 |
| Hysteria2 | QUIC / UDP | 高丢包、高延迟链路 | 独立 UDP 端口 |

双协议由同一个 sing-box 进程管理，但各自使用独立端口和凭据。节点名称分别追加 `[VLESS-REALITY]` 与 `[HYSTERIA2]`，数据库保存两条协议节点，二维码界面可切换查看，内置订阅会同时聚合两个分享链接。

## Reality 目标域名实测

部署界面的“节点实测推荐”由目标 VPS 自己并发访问候选域名，只保留满足以下条件的目标：

- 强制 TLS 1.3 握手成功；
- ALPN 协商为 HTTP/2 或 HTTP/3；
- 公共证书链校验成功；
- 在节点线路上的 TCP 建连延迟可接受。

若候选解析地址与节点公网地址属于相同 IPv4 `/24`、`/16` 或 IPv6 `/48`、`/32` 前缀，会优先排序；否则按节点实测建连延迟排序。地址前缀相近不等同于同 ASN，因此界面不会将普通低延迟候选标成“同 ASN 邻居”。Apple 域名仅保留为手动备用，不参与随机选择，默认回退目标为 `www.yahoo.com`。

同一套实测控件也用于已部署节点的“重新安装”表单。Xray-core 与 sing-box 的 Reality 实例都可以重新实测、选择候选并应用 SNI。

## 从 Xray-core 切换到 sing-box

已部署的 Xray Reality 节点可从管理抽屉选择“重新安装”，再选择 sing-box 和所需协议。表单会回填现有 Reality 端口、SNI 和连接域名；切换时保留 UUID、x25519 密钥对和 ShortID，为新增的 Hysteria2 实例生成独立密码和 UDP 端口。保持原连接参数时，已有 VLESS 客户端链接继续适用。

远端先下载 sing-box、生成候选配置并执行 `sing-box check`，通过后才停止 Xray 并切换服务。若 sing-box 启动失败，会重新启用并启动原 Xray；若远端切换成功但数据库事务失败，也会恢复旧服务或旧 sing-box 配置，避免控制面记录与实际运行状态分叉。

sing-box 部署后仍可通过“重新安装”同时管理 Reality TCP、Hysteria2 UDP、SNI 和协议开关。修改会保留仍然启用的协议凭据；关闭某协议会从订阅中移除对应节点，之后重新启用时会生成新凭据。

## 节点连接域名与 DNS

“节点连接域名”可填写由任意 DNS 服务商管理的完整域名，无需 Cloudflare 账号或凭证；留空使用 VPS 地址。连接域名用于客户端分享链接，与 Reality 目标伪装域名（SNI）独立。TCP 与 UDP 两条分享链接使用同一个连接域名及各自的端口。

新部署默认不启用 Cloudflare 自动配置。使用自定义域名时，请自行将 A / AAAA 记录解析到 VPS 对应的公网 IP，使用仅 DNS 解析模式。面板不会同步或清理用户自行管理的解析记录；填写域名也不会自动申请公共 CA 证书，Hysteria2 仍使用下述自签名证书方案。

已配置 Cloudflare 时，可勾选“通过 Cloudflare 自动配置并维护 DNS”，由面板同步 A / AAAA 记录。后台 DDNS 只维护带 Cloudflare 记录 ID 的节点。重新安装时关闭该选项，会解除面板的 DNS 管理关系并保留已有远端 DNS 记录；清空连接域名则改回 VPS 地址。

## 远端布局

- 核心：`/usr/local/bin/sing-box`
- 配置：`/usr/local/etc/sing-box/config.json`
- Hysteria2 证书：`/usr/local/etc/sing-box/tls.crt` 与 `tls.key`
- 服务：`sing-box.service`，并兼容 OpenRC 和无服务管理器环境
- 日志：systemd journal，回退到 `/var/log/sing-box.log`

部署脚本会校验 CPU 架构、NAT 端口范围和配置语法，分别放行 TCP/UDP 防火墙规则。配置覆盖前会创建备份；配置校验或启动失败时恢复旧配置并尝试重启原服务。切换核心时会停止另一个核心，避免端口占用和双进程并存。

## Hysteria2 TLS 边界

当前版本自动生成有效期十年的自签名 EC 证书，客户端链接包含 `insecure=1`。链路仍然加密，但客户端不通过公共 CA 验证服务器身份。界面会明确提示该取舍。

数据模型已预留 `tls_mode`，后续可以增加 ACME 模式而无需迁移节点结构。ACME 需要域名已解析到 VPS，并处理 HTTP-01、TLS-ALPN-01 或 DNS-01 的验证条件。

## 客户端兼容性

- sing-box 客户端与 Mihomo/Clash Meta 可使用 Hysteria2。
- 支持 Reality 的客户端可使用 VLESS Reality 节点。
- 不支持 Hysteria2 的传统 Clash 客户端会跳过或拒绝对应节点，应使用 Reality 节点或升级内核。

## API 兼容

`POST /api/v1/servers/:id/deploy` 新增 `core`、`reality_port`、`hysteria2_port`、`enable_reality` 和 `enable_hysteria2`。响应同时返回 `nodes`/`share_links`，并保留旧版 `node`/`share_link` 字段，主节点优先选择 VLESS Reality。

`subdomain` 是可选的节点连接域名，`auto_bind_cf=false` 时不依赖 Cloudflare。省略 `subdomain` 保留已有连接域名；显式传空字符串恢复 VPS 地址。`auto_bind_cf=true` 要求有效的连接域名和 Cloudflare 凭证，部署前校验。
