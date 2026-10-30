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
