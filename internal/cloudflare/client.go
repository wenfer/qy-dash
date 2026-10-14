package cloudflare

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"qy-xray/internal/model"

	cf "github.com/cloudflare/cloudflare-go"
)

// Client wraps Cloudflare API operations
type Client struct {
	api *cf.API
}

// TokenZoneInfo represents basic zone information accessible by token
type TokenZoneInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// TokenVerifyDetails contains structured verification information for Cloudflare API Token
type TokenVerifyDetails struct {
	Valid         bool            `json:"valid"`
	ID            string          `json:"id,omitempty"`
	Status        string          `json:"status,omitempty"`
	NotBefore     time.Time       `json:"not_before,omitempty"`
	ExpiresOn     time.Time       `json:"expires_on,omitempty"`
	Zones         []TokenZoneInfo `json:"zones,omitempty"`
	Domain        string          `json:"domain,omitempty"`
	ZoneID        string          `json:"zone_id,omitempty"`
	DomainMatched bool            `json:"domain_matched,omitempty"`
	DomainError   string          `json:"domain_error,omitempty"`
	Message       string          `json:"message"`
}

// NewClient initializes a Cloudflare API client with an API token
func NewClient(apiToken string) (*Client, error) {
	if strings.TrimSpace(apiToken) == "" {
		return nil, fmt.Errorf("Cloudflare API Token 不能为空")
	}
	api, err := cf.NewWithAPIToken(apiToken)
	if err != nil {
		return nil, fmt.Errorf("初始化 Cloudflare SDK 失败: %w", err)
	}
	return &Client{api: api}, nil
}

// VerifyToken verifies the Cloudflare API token and attempts to retrieve accessible zones and domain match.
func (c *Client) VerifyToken(ctx context.Context, domain string) (*TokenVerifyDetails, error) {
	res, err := c.api.VerifyAPIToken(ctx)
	if err != nil {
		return &TokenVerifyDetails{
			Valid:   false,
			Message: fmt.Sprintf("Cloudflare API Token 鉴权失败: %v", err),
		}, fmt.Errorf("Cloudflare API Token 鉴权失败: %w", err)
	}

	details := &TokenVerifyDetails{
		Valid:     true,
		ID:        res.ID,
		Status:    res.Status,
		NotBefore: res.NotBefore,
		ExpiresOn: res.ExpiresOn,
		Message:   "Cloudflare API Token 验证有效 (active)",
	}

	// Try listing accessible zones (may fail if token has scoped permissions, which is fine)
	zones, err := c.api.ListZones(ctx)
	if err == nil {
		for _, z := range zones {
			details.Zones = append(details.Zones, TokenZoneInfo{
				ID:     z.ID,
				Name:   z.Name,
				Status: z.Status,
			})
		}
	}

	domain = strings.TrimSpace(domain)
	if domain != "" {
		details.Domain = domain
		zoneID, err := c.api.ZoneIDByName(domain)
		if err != nil {
			details.DomainMatched = false
			details.DomainError = fmt.Sprintf("未能通过该 Token 匹配到域名 %s 对应的 Zone (请检查域名拼写或 Token 授权范围)", domain)
		} else {
			details.DomainMatched = true
			details.ZoneID = zoneID
		}
	}

	return details, nil
}

// ValidateToken verifies that the token is valid and returns user identity or error
func (c *Client) ValidateToken(ctx context.Context) (bool, error) {
	_, err := c.api.VerifyAPIToken(ctx)
	if err != nil {
		return false, fmt.Errorf("Cloudflare API Token 鉴权失败: %w", err)
	}
	return true, nil
}

// ListZones returns the list of zones accessible with this token
func (c *Client) ListZones(ctx context.Context) ([]cf.Zone, error) {
	zones, err := c.api.ListZones(ctx)
	if err != nil {
		return nil, fmt.Errorf("查询 Zone 列表失败: %w", err)
	}
	return zones, nil
}

// ResolveZoneID attempts multiple strategies to resolve the Zone ID and Zone Name for a given domain:
// 1. If explicitZoneID is provided, verify it directly via DNS access / Zone details.
// 2. Direct lookup: ZoneIDByName(domain).
// 3. Parent domain fallback: if domain is sub.example.com, try parent domain example.com.
// 4. ListZones scan: match against any accessible zones (either exact match or suffix match).
func (c *Client) ResolveZoneID(ctx context.Context, domain string, explicitZoneID string) (string, string, error) {
	explicitZoneID = strings.TrimSpace(explicitZoneID)
	domain = strings.TrimSpace(strings.ToLower(domain))

	// 1. If an explicit Zone ID is provided, verify it directly
	if explicitZoneID != "" {
		rc := cf.ZoneIdentifier(explicitZoneID)
		_, _, err := c.api.ListDNSRecords(ctx, rc, cf.ListDNSRecordsParams{})
		if err == nil {
			zoneName := domain
			if z, err := c.api.ZoneDetails(ctx, explicitZoneID); err == nil && z.Name != "" {
				zoneName = z.Name
			}
			return explicitZoneID, zoneName, nil
		}
		return "", "", fmt.Errorf("指定的 Zone ID (%s) 无法通过当前 Token 访问或不存在: %w", explicitZoneID, err)
	}

	if domain == "" {
		// If no domain provided, try checking if token has access to exactly one zone
		zones, err := c.api.ListZones(ctx)
		if err == nil && len(zones) == 1 {
			return zones[0].ID, zones[0].Name, nil
		}
		return "", "", fmt.Errorf("请提供托管主域名 (Domain) 或 Zone ID")
	}

	// 2. Direct match by zone name
	zid, err := c.api.ZoneIDByName(domain)
	if err == nil && zid != "" {
		return zid, domain, nil
	}

	// 3. Parent domain fallback (e.g. user provided "node.example.com", actual zone is "example.com")
	parts := strings.Split(domain, ".")
	for i := 1; i < len(parts)-1; i++ {
		parent := strings.Join(parts[i:], ".")
		zid, err := c.api.ZoneIDByName(parent)
		if err == nil && zid != "" {
			return zid, parent, nil
		}
	}

	// 4. Scan accessible zones
	zones, err := c.api.ListZones(ctx)
	if err == nil && len(zones) > 0 {
		// Exact match
		for _, z := range zones {
			if strings.EqualFold(z.Name, domain) {
				return z.ID, z.Name, nil
			}
		}
		// Subdomain suffix match
		for _, z := range zones {
			if strings.HasSuffix(domain, "."+strings.ToLower(z.Name)) {
				return z.ID, z.Name, nil
			}
		}
		// If user didn't match and only 1 zone is available
		if len(zones) == 1 {
			return zones[0].ID, zones[0].Name, nil
		}
	}

	return "", "", fmt.Errorf("未能通过 API 自动检索到域名 %s 对应的 Zone。若您的 Token 权限已严格收敛（无全局区域读取权限），请在 Zone ID 输入框中直接填入该域名的 Zone ID 进行绑定", domain)
}

// GetZoneID finds the Zone ID for a given domain name (e.g. "example.com")
func (c *Client) GetZoneID(ctx context.Context, zoneName string) (string, error) {
	zid, _, err := c.ResolveZoneID(ctx, zoneName, "")
	return zid, err
}

// SyncResult stores the synced Cloudflare DNS record IDs
type SyncResult struct {
	RecordIDV4 string
	RecordIDV6 string
}

// SyncDualStackRecord synchronizes A and/or AAAA records for a subdomain based on the VPS network type.
// All records are created with Proxied = false (DNS only) to support direct VLESS-Reality connections.
func (c *Client) SyncDualStackRecord(
	ctx context.Context,
	zoneID string,
	subdomain string,
	ipv4 string,
	ipv6 string,
	netType model.NetworkType,
) (*SyncResult, error) {
	subdomain = strings.TrimSpace(strings.ToLower(subdomain))
	res := &SyncResult{}

	// Clean and strictly validate IPv4 & IPv6
	v4 := strings.TrimSpace(ipv4)
	isV4Valid := false
	if ip := net.ParseIP(v4); ip != nil && ip.To4() != nil {
		isV4Valid = true
		v4 = ip.String()
	}

	v6 := strings.TrimSpace(ipv6)
	isV6Valid := false
	if ip := net.ParseIP(v6); ip != nil && ip.To4() == nil {
		isV6Valid = true
		v6 = ip.String()
	}

	// Auto-correct if caller accidentally passed IPv6 into ipv4 parameter, or vice versa
	if !isV4Valid && !isV6Valid {
		if ip := net.ParseIP(v4); ip != nil && ip.To4() == nil {
			isV6Valid = true
			v6 = ip.String()
			v4 = ""
		} else if ip := net.ParseIP(v6); ip != nil && ip.To4() != nil {
			isV4Valid = true
			v4 = ip.String()
			v6 = ""
		}
	} else if !isV4Valid && v4 != "" {
		if ip := net.ParseIP(v4); ip != nil && ip.To4() == nil && !isV6Valid {
			isV6Valid = true
			v6 = ip.String()
			v4 = ""
		}
	} else if !isV6Valid && v6 != "" {
		if ip := net.ParseIP(v6); ip != nil && ip.To4() != nil && !isV4Valid {
			isV4Valid = true
			v4 = ip.String()
			v6 = ""
		}
	}

	// Decide whether A (IPv4) or AAAA (IPv6) should be created
	shouldHaveV4 := isV4Valid && (netType == model.NetworkTypeIPv4Only || netType == model.NetworkTypeDualStack || netType == model.NetworkTypeIPv4NAT || netType == "")
	shouldHaveV6 := isV6Valid && (netType == model.NetworkTypeIPv6Only || netType == model.NetworkTypeDualStack || netType == "")

	// Graceful fallback: If only one valid IP stack is available, ensure that stack is synced regardless of netType mismatch
	if !shouldHaveV4 && !shouldHaveV6 {
		if isV4Valid {
			shouldHaveV4 = true
		} else if isV6Valid {
			shouldHaveV6 = true
		}
	}

	// If neither has a valid IP, return informative error
	if !shouldHaveV4 && !shouldHaveV6 {
		return nil, fmt.Errorf("未能检测到有效的公网 IPv4 或 IPv6 地址 (输入 IPv4: %q, IPv6: %q)，无法创建 Cloudflare DNS 解析记录", ipv4, ipv6)
	}

	// Retrieve existing DNS records for this exact name
	rc := cf.ZoneIdentifier(zoneID)
	existingRecords, _, err := c.api.ListDNSRecords(ctx, rc, cf.ListDNSRecordsParams{
		Name: subdomain,
	})
	if err != nil {
		return nil, fmt.Errorf("查询已有 DNS 记录失败: %w", err)
	}

	existingMap := make(map[string]cf.DNSRecord) // type -> record
	for _, rec := range existingRecords {
		existingMap[rec.Type] = rec
	}

	proxiedFalse := false

	// Handle IPv4 (A record)
	if shouldHaveV4 {
		if rec, exists := existingMap["A"]; exists {
			if rec.Content != v4 || (rec.Proxied != nil && *rec.Proxied) {
				updateParams := cf.UpdateDNSRecordParams{
					ID:      rec.ID,
					Type:    "A",
					Name:    subdomain,
					Content: v4,
					TTL:     1, // Auto TTL
					Proxied: &proxiedFalse,
				}
				updated, err := c.api.UpdateDNSRecord(ctx, rc, updateParams)
				if err != nil {
					return nil, fmt.Errorf("更新 A 记录失败: %w", err)
				}
				res.RecordIDV4 = updated.ID
			} else {
				res.RecordIDV4 = rec.ID
			}
		} else {
			createParams := cf.CreateDNSRecordParams{
				Type:    "A",
				Name:    subdomain,
				Content: v4,
				TTL:     1,
				Proxied: &proxiedFalse,
			}
			created, err := c.api.CreateDNSRecord(ctx, rc, createParams)
			if err != nil {
				return nil, fmt.Errorf("创建 A 记录失败: %w", err)
			}
			res.RecordIDV4 = created.ID
		}
	} else if rec, exists := existingMap["A"]; exists {
		// Node does not have IPv4 (e.g. IPv6-only), remove stale A record to prevent connection failures
		_ = c.api.DeleteDNSRecord(ctx, rc, rec.ID)
	}

	// Handle IPv6 (AAAA record)
	if shouldHaveV6 {
		if rec, exists := existingMap["AAAA"]; exists {
			if rec.Content != v6 || (rec.Proxied != nil && *rec.Proxied) {
				updateParams := cf.UpdateDNSRecordParams{
					ID:      rec.ID,
					Type:    "AAAA",
					Name:    subdomain,
					Content: v6,
					TTL:     1,
					Proxied: &proxiedFalse,
				}
				updated, err := c.api.UpdateDNSRecord(ctx, rc, updateParams)
				if err != nil {
					return nil, fmt.Errorf("更新 AAAA 记录失败: %w", err)
				}
				res.RecordIDV6 = updated.ID
			} else {
				res.RecordIDV6 = rec.ID
			}
		} else {
			createParams := cf.CreateDNSRecordParams{
				Type:    "AAAA",
				Name:    subdomain,
				Content: v6,
				TTL:     1,
				Proxied: &proxiedFalse,
			}
			created, err := c.api.CreateDNSRecord(ctx, rc, createParams)
			if err != nil {
				return nil, fmt.Errorf("创建 AAAA 记录失败: %w", err)
			}
			res.RecordIDV6 = created.ID
		}
	} else if rec, exists := existingMap["AAAA"]; exists {
		// Node does not have IPv6 (e.g. IPv4-only), remove stale AAAA record
		_ = c.api.DeleteDNSRecord(ctx, rc, rec.ID)
	}

	return res, nil
}

// DeleteRecord deletes a DNS record by ID
func (c *Client) DeleteRecord(ctx context.Context, zoneID string, recordID string) error {
	if recordID == "" {
		return nil
	}
	rc := cf.ZoneIdentifier(zoneID)
	return c.api.DeleteDNSRecord(ctx, rc, recordID)
}

// ListDNSRecords returns the DNS records currently present for an exact hostname.
// DDNS uses this to compare what Cloudflare serves against the node's real IP.
func (c *Client) ListDNSRecords(ctx context.Context, zoneID, name string) ([]cf.DNSRecord, error) {
	name = strings.TrimSpace(strings.ToLower(name))
	rc := cf.ZoneIdentifier(zoneID)
	records, _, err := c.api.ListDNSRecords(ctx, rc, cf.ListDNSRecordsParams{Name: name})
	if err != nil {
		return nil, err
	}
	return records, nil
}

// IsRateLimited 判断错误是否为 Cloudflare 限流（HTTP 429）。
//
// DDNS 巡检据此做全局冷却：限流是**账号级**的，按节点各自重试只会
// 继续消耗配额，形成「限流—失败—再限流」的死循环。
func IsRateLimited(err error) bool {
	var apiErr *cf.Error
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == http.StatusTooManyRequests
	}
	// SDK 某些路径会把错误包成字符串，兜底做一次文本匹配
	if err != nil {
		msg := strings.ToLower(err.Error())
		return strings.Contains(msg, "429") || strings.Contains(msg, "rate limit")
	}
	return false
}

// IsAuthError 判断错误是否为鉴权/权限问题（401/403）。
// 这类错误重试无意义，应尽早暴露给用户而不是反复消耗巡检次数。
func IsAuthError(err error) bool {
	var apiErr *cf.Error
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden
	}
	return false
}
