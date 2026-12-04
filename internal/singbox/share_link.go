package singbox

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"qy-dash/internal/xray"
)

type RealityLinkOptions struct {
	UUID, Host, PublicKey, ShortID, ServerName, NodeName string
	Port                                                 int
}

type Hysteria2LinkOptions struct {
	Password, Host, ServerName, NodeName, PortHopping string
	Port                                              int
	Insecure                                          bool
}

type AnyTLSLinkOptions struct {
	Password, Host, ServerName, NodeName string
	Port                                 int
	Insecure                             bool
}

func GeneratePassword() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成协议密码失败: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func BuildRealityShareLink(p RealityLinkOptions) string {
	return xray.BuildRealityShareLink(xray.ShareLinkParams{
		UUID:      url.PathEscape(p.UUID),
		Host:      p.Host,
		Port:      p.Port,
		PublicKey: p.PublicKey,
		ShortID:   p.ShortID,
		SNI:       p.ServerName,
		NodeName:  p.NodeName,
	})
}

func BuildHysteria2ShareLink(p Hysteria2LinkOptions) string {
	q := url.Values{}
	q.Set("sni", p.ServerName)
	q.Set("alpn", "h3")
	if p.Insecure {
		q.Set("insecure", "1")
	}
	if hop := strings.TrimSpace(p.PortHopping); hop != "" {
		q.Set("mport", hop)
	}
	return fmt.Sprintf("hysteria2://%s@%s?%s#%s", url.User(p.Password).String(), endpoint(p.Host, p.Port), q.Encode(), url.QueryEscape(p.NodeName))
}

func BuildAnyTLSShareLink(p AnyTLSLinkOptions) string {
	q := url.Values{}
	if p.ServerName != "" {
		q.Set("sni", p.ServerName)
	}
	if p.Insecure {
		q.Set("insecure", "1")
	}
	return fmt.Sprintf("anytls://%s@%s?%s#%s", url.User(p.Password).String(), endpoint(p.Host, p.Port), q.Encode(), url.QueryEscape(p.NodeName))
}

func endpoint(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}
