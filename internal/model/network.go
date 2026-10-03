package model

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// NetworkType represents the IP network capability of a VPS
type NetworkType string

const (
	NetworkTypeIPv4Only  NetworkType = "ipv4_only"
	NetworkTypeDualStack NetworkType = "dual_stack"
	NetworkTypeIPv4NAT   NetworkType = "ipv4_nat"
	NetworkTypeIPv6Only  NetworkType = "ipv6_only"
)

// ValidNetworkTypes lists all supported network types
var ValidNetworkTypes = []NetworkType{
	NetworkTypeIPv4Only,
	NetworkTypeDualStack,
	NetworkTypeIPv4NAT,
	NetworkTypeIPv6Only,
}

// DisplayName returns a human-friendly description for the UI
func (n NetworkType) DisplayName() string {
	switch n {
	case NetworkTypeIPv4Only:
		return "仅 IPv4 (IPv4 Only)"
	case NetworkTypeDualStack:
		return "IPv4 & IPv6 双栈 (Dual-Stack)"
	case NetworkTypeIPv4NAT:
		return "IPv4 NAT (共享IP/端口映射)"
	case NetworkTypeIPv6Only:
		return "仅 IPv6 (IPv6 Only)"
	default:
		return string(n)
	}
}

// ParseNATPortRange parses a port range string such as "10000-10020,10030,10040-10045"
// and returns a deduplicated, sorted slice of valid ports (1-65535).
func ParseNATPortRange(raw string) ([]int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("端口范围不能为空")
	}

	portSet := make(map[int]struct{})
	segments := strings.Split(trimmed, ",")

	for _, seg := range segments {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}

		if strings.Contains(seg, "-") {
			parts := strings.Split(seg, "-")
			if len(parts) != 2 {
				return nil, fmt.Errorf("非法端口区间定义: %s", seg)
			}
			start, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
			end, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
			if err1 != nil || err2 != nil {
				return nil, fmt.Errorf("区间含非数字端口: %s", seg)
			}
			if start > end {
				return nil, fmt.Errorf("起始端口 %d 不能大于结束端口 %d", start, end)
			}
			if start < 1 || end > 65535 {
				return nil, fmt.Errorf("端口必须在 1-65535 范围内: %s", seg)
			}
			for p := start; p <= end; p++ {
				portSet[p] = struct{}{}
			}
		} else {
			port, err := strconv.Atoi(seg)
			if err != nil {
				return nil, fmt.Errorf("非法端口: %s", seg)
			}
			if port < 1 || port > 65535 {
				return nil, fmt.Errorf("端口必须在 1-65535 范围内: %d", port)
			}
			portSet[port] = struct{}{}
		}
	}

	if len(portSet) == 0 {
		return nil, errors.New("未能解析出任何有效端口")
	}

	ports := make([]int, 0, len(portSet))
	for p := range portSet {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	return ports, nil
}

// IsPortAllowed checks whether a specific port is in the allowed NAT port range.
func IsPortAllowed(port int, rawRange string) bool {
	ports, err := ParseNATPortRange(rawRange)
	if err != nil {
		return false
	}
	for _, p := range ports {
		if p == port {
			return true
		}
	}
	return false
}
