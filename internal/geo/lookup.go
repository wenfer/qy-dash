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
// GeoIP 查询
//
// 数据源：ip-api.com 的 /json 接口，与既有 probe/quality.go 保持一致
//（同一数据源免去维护两套解析，且两处结果口径一致）。
//
// 配额：免费额度 45 次/分钟/IP。**这是硬约束**——本文件提供的 Lookup
// 是逐 IP 的外部调用，绝不可放进每3 秒的心跳巡检路径，
// 调用时机必须由调用方按缓存策略控制（见 resolver.go）。
//
// 准确性：ip-api.com 的 /json 接受显式 IP 参数，返回的是**该 IP 的归属**，
// 与「谁发起查询」无关。因此面板侧直接查询 servers.detected_ipv4 是准确的——
// 那是 Agent 从目标机本地探测到的出口公网 IP。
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