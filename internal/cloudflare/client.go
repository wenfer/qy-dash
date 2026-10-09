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

// GetZoneID finds the Zone ID for a given domain name (e.g. "example.com")
func (c *Client) GetZoneID(ctx context.Context, zoneName string) (string, error) {
	zoneID, err := c.api.ZoneIDByName(zoneName)
	if err != nil {
		return "", fmt.Errorf("未找到域名对应的 Zone: %s: %w", zoneName, err)
	}
	return zoneID, nil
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
