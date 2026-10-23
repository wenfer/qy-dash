package xray

import (
	"fmt"
	"net"
	"net/url"
	"strings"

	"qy-xray/internal/model"

	"github.com/skip2/go-qrcode"
)

// ShareLinkParams holds the parameters needed to build a client VLESS-Reality link
type ShareLinkParams struct {
	UUID      string
	Host      string // Subdomain or IP
	Port      int
	PublicKey string
	ShortID   string
	SNI       string
	NodeName  string
}

// BuildRealityShareLink generates a standard vless:// URI
func BuildRealityShareLink(p ShareLinkParams) string {
	if p.SNI == "" {
		p.SNI = DefaultDestSNI
	}

	host := p.Host
	if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		if !strings.HasPrefix(host, "[") && !strings.HasSuffix(host, "]") {
			host = "[" + host + "]"
		}
	}

	values := url.Values{}
	values.Set("encryption", "none")
	values.Set("flow", "xtls-rprx-vision")
	values.Set("security", "reality")
	values.Set("sni", p.SNI)
	values.Set("fp", "chrome")
	values.Set("pbk", p.PublicKey)
	values.Set("sid", p.ShortID)
	values.Set("type", "tcp")

	rawURL := fmt.Sprintf("vless://%s@%s:%d?%s#%s",
		p.UUID,
		host,
		p.Port,
		values.Encode(),
		url.QueryEscape(p.NodeName),
	)

	return rawURL
}

// GenerateTerminalQRCode renders the given content as an ANSI/Unicode text QR code suitable for terminal viewing
func GenerateTerminalQRCode(content string) (string, error) {
	qr, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		return "", fmt.Errorf("生成二维码失败: %w", err)
	}
	// ToSmallString(false) renders compact block characters
	return qr.ToSmallString(false), nil
}

// UpdateShareLinkNodeName updates or appends the node name (#fragment) in a proxy share link.
func UpdateShareLinkNodeName(shareLink, newNodeName string) string {
	return model.UpdateShareLinkNodeName(shareLink, newNodeName)
}
