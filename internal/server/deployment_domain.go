package server

import (
	"fmt"
	"net"
	"regexp"
	"strings"

	"qy-dash/internal/model"
)

var nodeDomainLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// Omitted values preserve legacy clients' connection domain. An explicit empty
// value switches back to the VPS address, including during a core migration.
func resolveDeploymentDomain(requested *string, existing ...*model.XrayNode) (string, error) {
	domain := ""
	if requested != nil {
		domain = *requested
	} else {
		for _, node := range existing {
			if node != nil && strings.TrimSpace(node.Domain) != "" {
				domain = node.Domain
				break
			}
		}
	}
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return "", nil
	}
	domain = strings.TrimSuffix(strings.ToLower(domain), ".")
	valid := len(domain) <= 253 && strings.Contains(domain, ".") && net.ParseIP(domain) == nil
	for _, label := range strings.Split(domain, ".") {
		valid = valid && nodeDomainLabel.MatchString(label)
	}
	if !valid {
		return "", fmt.Errorf("请输入完整的节点连接域名，例如 node.example.com，不要包含协议、端口或路径")
	}
	return domain, nil
}
