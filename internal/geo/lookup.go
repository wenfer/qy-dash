package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// ============================================================
// GeoIP 查询（仅用于 SSH 模式的节点）
//
// 定位说明：Agent 模式的节点由 Agent 在**本机**探测 Cloudflare trace 后
// 随心跳上报（见 internal/agent/geofetch.go），面板不代查——
// trace 只能反映「发起请求方」的归属地，面板代查会得到面板服务器的位置。
//
// 本文件保留 ip-api 作为 SSH 节点的采集方式：它支持查询**指定 IP**
// （`/json/{ip}`），因此面板侧直查 detected_ipv4 是准确的。
//
// 数据源：ip-api.com，与既有 probe/quality.go 保持一致
//（同一数据源免去维护两套解析，且两处结果口径一致）。
//
// ⚠️ 免费额度 45 次/分钟/IP，且**只提供明文 HTTP**（HTTPS 需商业版）。
// 若面板所在网络无法访问明文 HTTP，SSH 节点的国旗会缺失——
// 这是可接受的降级：宁可没有国旗，也不要显示面板自己的位置。
//
// 配额是硬约束：Lookup 是逐 IP 的外部调用，绝不可放进每3 秒的心跳巡检路径，
// 调用时机必须由调用方按缓存策略控制（见 resolver.go）。
// ============================================================

// lookupTimeout 单次查询超时。ip-api 在多数地区响应很快，
// 5s 足够，失败时应尽快放弃而非拖住后台巡检。
const lookupTimeout = 5 * time.Second

// sharedClient 是复用的 HTTP 客户端。
//
// 每次调用新建 http.Client 会导致每次查询都重新 TCP 握手，
// 且默认 Transport 会泄漏连接池。本包按 IP 逐个查询、调用者可能连续调用多次，
// 复用是必要的。具体到「每次新建 Client」的同类问题，
// 参见 internal/subscriber 的连接复用处理。
var sharedClient = &http.Client{Timeout: lookupTimeout}

// LookupResult 是 ip-api.com 的最小响应子集。
// 只取需要的字段，减少传输量。
type LookupResult struct {
	Query       string `json:"query"`
	Status      string `json:"status"`
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
}

// Lookup 查询单个公网 IP 的地理归属。
//
// 非公网 IP（回环/私有/链路本地/非法格式）直接返回 error 且**不发起任何
// 外部请求**——省掉一次无意义的配额消耗，也避免把内网地址泄露给第三方。
//
// 失败时调用方必须**保留旧值**而非清空：一次超时不应让节点列表上的国旗消失。
func Lookup(ctx context.Context, ip string) (*LookupResult, error) {
	parsed, err := normalizePublicIP(ip)
	if err != nil {
		return nil, err
	}

	url := fmt.Sprintf(
		"http://ip-api.com/json/%s?fields=status,country,countryCode,query&lang=zh-CN",
		parsed.String(),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("构造 GeoIP 请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := sharedClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GeoIP 查询失败: %w", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GeoIP 服务返回状态码 %d", resp.StatusCode)
	}

	var out LookupResult
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("解析 GeoIP 响应失败: %w", err)
	}
	// ip-api 用 status=fail 表达业务失败，此时 HTTP 仍是 200
	if out.Status != "success" {
		return nil, fmt.Errorf("GeoIP 查询未成功: status=%s", out.Status)
	}
	if !IsValidCountryCode(out.CountryCode) {
		// 返回了但国家码不可用（如 "XX"）：视作失败，让调用方保留旧值
		return nil, fmt.Errorf("GeoIP 返回了无效国家码 %q", out.CountryCode)
	}
	return &out, nil
}

// normalizePublicIP 校验并归一化 IP，拒绝一切非公网地址。
//
// 这里的校验是**防配额浪费 + 防内网地址外泄**，与 subscriber/fetcher.go
// 的 SSRF 防护是不同的问题（那是防止服务端被当成跳板访问内网）。
func normalizePublicIP(ip string) (net.IP, error) {
	s := strings.TrimSpace(ip)
	if s == "" {
		return nil, fmt.Errorf("IP 为空")
	}
	parsed := net.ParseIP(s)
	if parsed == nil {
		return nil, fmt.Errorf("IP 格式非法: %s", ip)
	}
	if !parsed.IsGlobalUnicast() || parsed.IsPrivate() ||
		parsed.IsLoopback() || parsed.IsLinkLocalUnicast() || parsed.IsLinkLocalMulticast() {
		return nil, fmt.Errorf("非公网 IP，不予查询: %s", ip)
	}
	return parsed, nil
}
