package server

import (
	"net"
	"net/http"
	"strings"
)

// ============================================================
// 反向代理信任策略
//
// 问题背景：本服务默认直接暴露公网（docker-compose 为 2026:2026），
// 若无条件采信 CF-Connecting-IP / X-Forwarded-For，任何人都能通过伪造
// 这两个头冒充任意 IP——公开订阅端点的限流因此形同虚设。
//
// 策略：**默认不信任任何代理头**。只有当 TCP 对端落在显式配置的可信代理
// 网段内时，才采信代理头。这样裸机部署（无反代）天然安全，套了反代的用户
// 需主动声明信任范围，安全与可用性都不牺牲。
//
// XFF 取值遵循 RFC 7239 的通行做法：从右向左跳过可信代理，取第一个
// 不可信地址作为客户端 IP。绝不能取最左侧——最左侧由客户端自行填写，
// 攻击者只要在 XFF 前面塞一个假 IP 就能伪造。
// ============================================================

// proxyTrust 保存已解析的可信代理网段。
type proxyTrust struct {
	nets          []*net.IPNet
	trustCFHeader bool
}

// newProxyTrust 解析逗号分隔的 CIDR 列表。
// 非法条目被忽略：宁可少信任，也不能因一个笔误导致全盘失效或误信任。
func newProxyTrust(cidrList string, trustCFHeader ...bool) *proxyTrust {
	trustCF := len(trustCFHeader) > 0 && trustCFHeader[0]
	t := &proxyTrust{trustCFHeader: trustCF}
	for _, item := range strings.Split(cidrList, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, netw, err := net.ParseCIDR(item); err == nil {
			t.nets = append(t.nets, netw)
			continue
		}
		// 允许直接写单个 IP（等价于 /32 或 /128）
		if ip := net.ParseIP(item); ip != nil {
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			t.nets = append(t.nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
		}
	}
	return t
}

// empty 表示未配置任何可信代理——此时所有代理头都不采信。
func (t *proxyTrust) empty() bool { return t == nil || len(t.nets) == 0 }

// isTrusted 判断 IP 是否落在可信代理网段内。
func (t *proxyTrust) isTrusted(ip net.IP) bool {
	if t == nil || ip == nil {
		return false
	}
	for _, n := range t.nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// peerIP 提取 TCP 对端地址。
func peerIP(r *http.Request) net.IP {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	return net.ParseIP(strings.TrimSpace(host))
}

// clientIPBehindTrustedProxy 在已知对端可信的前提下，从代理头还原真实客户端 IP。
//
// 顺序：
//  1. CF-Connecting-IP 是 Cloudflare 提供的单值字段，语义最明确，优先采用
//  2. 否则解析 X-Forwarded-For，从右向左跳过可信代理，取第一个不可信地址
//
// 若头部缺失或全部条目都可信（例如只有一条且等于对端），回退到对端地址。
func clientIPBehindTrustedProxy(r *http.Request, peer net.IP, trust *proxyTrust) string {
	if trust != nil && trust.trustCFHeader {
		if cfIP := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cfIP != "" {
			if parsed := net.ParseIP(cfIP); parsed != nil {
				return parsed.String()
			}
		}
	}

	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			candidate := strings.TrimSpace(parts[i])
			if candidate == "" {
				continue
			}
			parsed := net.ParseIP(candidate)
			if parsed == nil {
				// 出现不可解析的条目说明头部不可信，保守回退到对端
				break
			}
			if !trust.isTrusted(parsed) {
				return parsed.String()
			}
		}
	}

	if peer != nil {
		return peer.String()
	}
	return strings.TrimSpace(r.RemoteAddr)
}

// clientIP 返回用于限流分桶与展示的客户端 IP。
func (s *Server) clientIP(r *http.Request) string {
	peer := peerIP(r)
	if peer == nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	// 默认路径：对端即真实客户端，无条件忽略一切可伪造的代理头
	if s.trustedProxies.empty() {
		return peer.String()
	}
	if !s.trustedProxies.isTrusted(peer) {
		// 对端不在可信网段，说明请求并非来自我们声明的反代
		return peer.String()
	}
	return clientIPBehindTrustedProxy(r, peer, s.trustedProxies)
}
