package cloudflare

import (
	"context"
	"fmt"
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
	shouldHaveV4 := (netType == model.NetworkTypeIPv4Only || netType == model.NetworkTypeDualStack || netType == model.NetworkTypeIPv4NAT) && ipv4 != ""
	if shouldHaveV4 {
		if rec, exists := existingMap["A"]; exists {
			if rec.Content != ipv4 || (rec.Proxied != nil && *rec.Proxied) {
				// Update existing A record
				updateParams := cf.UpdateDNSRecordParams{
					ID:      rec.ID,
					Type:    "A",
					Name:    subdomain,
					Content: ipv4,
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
			// Create new A record
			createParams := cf.CreateDNSRecordParams{
				Type:    "A",
				Name:    subdomain,
				Content: ipv4,
				TTL:     1,
				Proxied: &proxiedFalse,
			}
			created, err := c.api.CreateDNSRecord(ctx, rc, createParams)
			if err != nil {
				return nil, fmt.Errorf("创建 A 记录失败: %w", err)
			}
			res.RecordIDV4 = created.ID
		}
	}

	// Handle IPv6 (AAAA record)
	shouldHaveV6 := (netType == model.NetworkTypeIPv6Only || netType == model.NetworkTypeDualStack) && ipv6 != ""
	if shouldHaveV6 {
		if rec, exists := existingMap["AAAA"]; exists {
			if rec.Content != ipv6 || (rec.Proxied != nil && *rec.Proxied) {
				// Update existing AAAA record
				updateParams := cf.UpdateDNSRecordParams{
					ID:      rec.ID,
					Type:    "AAAA",
					Name:    subdomain,
					Content: ipv6,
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
			// Create new AAAA record
			createParams := cf.CreateDNSRecordParams{
				Type:    "AAAA",
				Name:    subdomain,
				Content: ipv6,
				TTL:     1,
				Proxied: &proxiedFalse,
			}
			created, err := c.api.CreateDNSRecord(ctx, rc, createParams)
			if err != nil {
				return nil, fmt.Errorf("创建 AAAA 记录失败: %w", err)
			}
			res.RecordIDV6 = created.ID
		}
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
