package singbox

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"strconv"
)

type RealityLinkOptions struct {
	UUID, Host, PublicKey, ShortID, ServerName, NodeName string
	Port                                                 int
}

type Hysteria2LinkOptions struct {
	Password, Host, ServerName, NodeName string
	Port                                 int
	Insecure                             bool
}

func GeneratePassword() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成 Hysteria2 密码失败: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func BuildRealityShareLink(p RealityLinkOptions) string {
	q := url.Values{}
	q.Set("encryption", "none")
	q.Set("flow", "xtls-rprx-vision")
	q.Set("security", "reality")
	q.Set("sni", p.ServerName)
	q.Set("fp", "chrome")
	q.Set("pbk", p.PublicKey)
	q.Set("sid", p.ShortID)
	q.Set("type", "tcp")
	return fmt.Sprintf("vless://%s@%s?%s#%s", url.PathEscape(p.UUID), endpoint(p.Host, p.Port), q.Encode(), url.QueryEscape(p.NodeName))
}

func BuildHysteria2ShareLink(p Hysteria2LinkOptions) string {
	q := url.Values{}
	q.Set("sni", p.ServerName)
	q.Set("alpn", "h3")
	if p.Insecure {
		q.Set("insecure", "1")
	}
	return fmt.Sprintf("hysteria2://%s@%s?%s#%s", url.User(p.Password).String(), endpoint(p.Host, p.Port), q.Encode(), url.QueryEscape(p.NodeName))
}

func endpoint(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}
