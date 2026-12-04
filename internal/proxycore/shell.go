package proxycore

import (
	"fmt"
	"strings"
)

// GitHubMirrorPrefixes lists built-in GitHub release proxy prefixes in priority order.
var GitHubMirrorPrefixes = []string{
	"https://gh-proxy.com/",
	"https://ghproxy.net/",
	"https://github.moeyy.xyz/",
}

// MirrorDownloadURLs returns candidate URLs starting with directURL followed by mirrored URLs.
func MirrorDownloadURLs(directURL string) []string {
	urls := make([]string, 0, 1+len(GitHubMirrorPrefixes))
	urls = append(urls, directURL)
	for _, prefix := range GitHubMirrorPrefixes {
		urls = append(urls, prefix+directURL)
	}
	return urls
}

// InstallPackagesShellSnippet generates a cross-distro shell block that installs packages
// specified in shell variable PKGS if the condition check fails.
func InstallPackagesShellSnippet(missingCondition, pkgsSetupScript string) string {
	return fmt.Sprintf(`if %s; then
    PKGS="ca-certificates"
%s
    if command -v apt-get >/dev/null 2>&1; then
        apt-get update -qq >/dev/null 2>&1 || true
        apt-get install -y -qq $PKGS >/dev/null 2>&1 || true
    elif command -v dnf >/dev/null 2>&1; then
        dnf install -y -q --setopt=timeout=10 $PKGS >/dev/null 2>&1 || true
    elif command -v microdnf >/dev/null 2>&1; then
        microdnf install -y $PKGS >/dev/null 2>&1 || true
    elif command -v yum >/dev/null 2>&1; then
        yum install -y -q --setopt=timeout=10 --setopt=retries=1 $PKGS >/dev/null 2>&1 || true
    elif command -v apk >/dev/null 2>&1; then
        apk add --no-cache $PKGS >/dev/null 2>&1 || true
    elif command -v zypper >/dev/null 2>&1; then
        zypper --non-interactive install --no-recommends $PKGS >/dev/null 2>&1 || true
    elif command -v pacman >/dev/null 2>&1; then
        pacman -Sy --noconfirm --needed $PKGS >/dev/null 2>&1 || true
    fi
fi`, missingCondition, pkgsSetupScript)
}

// PortHopRule 描述单条 UDP 端口跳跃 REDIRECT 映射规则。
type PortHopRule struct {
	Start      int
	End        int
	ListenPort int
}

// OpenFirewallShellSnippet generates a shell block opening the given TCP/UDP ports
// across ufw, firewalld, iptables, and ip6tables. Zero ports are skipped.
func OpenFirewallShellSnippet(tcpPort, udpPort int) string {
	var tcpPorts, udpPorts []int
	if tcpPort > 0 {
		tcpPorts = append(tcpPorts, tcpPort)
	}
	if udpPort > 0 {
		udpPorts = append(udpPorts, udpPort)
	}
	return OpenFirewallMultiShellSnippet(tcpPorts, udpPorts, nil)
}

// OpenFirewallMultiShellSnippet 生成放行多个 TCP/UDP 端口及 UDP 端口跳跃范围的跨发行版防火墙脚本。
func OpenFirewallMultiShellSnippet(tcpPorts, udpPorts []int, hops []PortHopRule) string {
	var b strings.Builder
	for _, p := range tcpPorts {
		if p < 1 || p > 65535 {
			continue
		}
		fmt.Fprintf(&b, `if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "active"; then ufw allow %d/tcp >/dev/null 2>&1 || true; fi
if command -v firewall-cmd >/dev/null 2>&1 && command -v systemctl >/dev/null 2>&1 && systemctl is-active firewalld >/dev/null 2>&1; then firewall-cmd --add-port=%d/tcp --permanent >/dev/null 2>&1 || true; fi
if command -v iptables >/dev/null 2>&1; then iptables -C INPUT -p tcp --dport %d -j ACCEPT >/dev/null 2>&1 || iptables -I INPUT -p tcp --dport %d -j ACCEPT >/dev/null 2>&1 || true; fi
if command -v ip6tables >/dev/null 2>&1; then ip6tables -C INPUT -p tcp --dport %d -j ACCEPT >/dev/null 2>&1 || ip6tables -I INPUT -p tcp --dport %d -j ACCEPT >/dev/null 2>&1 || true; fi
`, p, p, p, p, p, p)
	}
	for _, p := range udpPorts {
		if p < 1 || p > 65535 {
			continue
		}
		fmt.Fprintf(&b, `if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "active"; then ufw allow %d/udp >/dev/null 2>&1 || true; fi
if command -v firewall-cmd >/dev/null 2>&1 && command -v systemctl >/dev/null 2>&1 && systemctl is-active firewalld >/dev/null 2>&1; then firewall-cmd --add-port=%d/udp --permanent >/dev/null 2>&1 || true; fi
if command -v iptables >/dev/null 2>&1; then iptables -C INPUT -p udp --dport %d -j ACCEPT >/dev/null 2>&1 || iptables -I INPUT -p udp --dport %d -j ACCEPT >/dev/null 2>&1 || true; fi
if command -v ip6tables >/dev/null 2>&1; then ip6tables -C INPUT -p udp --dport %d -j ACCEPT >/dev/null 2>&1 || ip6tables -I INPUT -p udp --dport %d -j ACCEPT >/dev/null 2>&1 || true; fi
`, p, p, p, p, p, p)
	}
	for _, h := range hops {
		if h.Start < 1 || h.End > 65535 || h.Start >= h.End {
			continue
		}
		fmt.Fprintf(&b, `if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "active"; then ufw allow %d:%d/udp >/dev/null 2>&1 || true; fi
if command -v firewall-cmd >/dev/null 2>&1 && command -v systemctl >/dev/null 2>&1 && systemctl is-active firewalld >/dev/null 2>&1; then firewall-cmd --add-port=%d-%d/udp --permanent >/dev/null 2>&1 || true; fi
if command -v iptables >/dev/null 2>&1; then iptables -C INPUT -p udp --dport %d:%d -j ACCEPT >/dev/null 2>&1 || iptables -I INPUT -p udp --dport %d:%d -j ACCEPT >/dev/null 2>&1 || true; fi
if command -v ip6tables >/dev/null 2>&1; then ip6tables -C INPUT -p udp --dport %d:%d -j ACCEPT >/dev/null 2>&1 || ip6tables -I INPUT -p udp --dport %d:%d -j ACCEPT >/dev/null 2>&1 || true; fi
`, h.Start, h.End, h.Start, h.End, h.Start, h.End, h.Start, h.End, h.Start, h.End, h.Start, h.End)
	}
	if len(tcpPorts) > 0 || len(udpPorts) > 0 || len(hops) > 0 {
		b.WriteString(`if command -v firewall-cmd >/dev/null 2>&1 && command -v systemctl >/dev/null 2>&1 && systemctl is-active firewalld >/dev/null 2>&1; then firewall-cmd --reload >/dev/null 2>&1 || true; fi
`)
	}
	return b.String()
}

// PortHoppingScript 生成幂等的 UDP 端口跳跃 NAT REDIRECT 脚本（供 systemd ExecStartPre 及即时加载使用）。
func PortHoppingScript(hops []PortHopRule) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\nset -e\n")
	b.WriteString(`for tbl in iptables ip6tables; do
  if command -v "$tbl" >/dev/null 2>&1; then
    while "$tbl" -t nat -S PREROUTING 2>/dev/null | grep -q "qy-hy2-hop"; do
      RULE="$("$tbl" -t nat -S PREROUTING 2>/dev/null | grep "qy-hy2-hop" | head -n 1)"
      [ -z "$RULE" ] && break
      DEL_ARGS="${RULE#-A }"
      # shellcheck disable=SC2086
      "$tbl" -t nat -D $DEL_ARGS >/dev/null 2>&1 || break
    done
  fi
done
`)
	for _, h := range hops {
		if h.Start < 1 || h.End > 65535 || h.Start >= h.End || h.ListenPort < 1 || h.ListenPort > 65535 {
			continue
		}
		fmt.Fprintf(&b, `for tbl in iptables ip6tables; do
  if command -v "$tbl" >/dev/null 2>&1; then
    "$tbl" -t nat -A PREROUTING -p udp --dport %d:%d -m comment --comment "qy-hy2-hop" -j REDIRECT --to-ports %d >/dev/null 2>&1 || true
  fi
done
`, h.Start, h.End, h.ListenPort)
	}
	return b.String()
}
