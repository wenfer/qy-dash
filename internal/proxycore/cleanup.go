// Package proxycore owns cleanup shared by core replacement and uninstall.
package proxycore

import (
	"fmt"
	"strings"

	"qy-dash/internal/model"
)

// CleanupScript removes both supported cores, including installations left by a
// previous core switch. Agent files and unrelated firewall rules are untouched.
func CleanupScript(nodes []*model.XrayNode) string {
	return cleanupScript(nodes, true)
}

// CleanupScriptForReplace removes installed proxy cores and old firewall rules
// while preserving temporary download staging directories created immediately
// before replacement cleanup runs.
func CleanupScriptForReplace(nodes []*model.XrayNode) string {
	return cleanupScript(nodes, false)
}

func cleanupScript(nodes []*model.XrayNode, removeStagingDirs bool) string {
	script := `
set -e
# QY_PROXY_CORE_CLEANUP
for core in xray sing-box; do
  if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
    systemctl stop "$core" >/dev/null 2>&1 || true
    systemctl disable "$core" >/dev/null 2>&1 || true
  fi
  if command -v rc-service >/dev/null 2>&1; then
    rc-service "$core" stop >/dev/null 2>&1 || true
    rc-update del "$core" default >/dev/null 2>&1 || true
  fi
  if command -v pkill >/dev/null 2>&1; then pkill -x "$core" >/dev/null 2>&1 || true; fi
  if command -v pgrep >/dev/null 2>&1 && pgrep -x "$core" >/dev/null 2>&1; then
    sleep 1
    if pgrep -x "$core" >/dev/null 2>&1; then
      echo "无法停止 $core，已中止清理" >&2
      exit 1
    fi
  fi
  rm -f "/etc/systemd/system/$core.service" "/usr/lib/systemd/system/$core.service" "/lib/systemd/system/$core.service"
  rm -rf "/etc/systemd/system/$core.service.d"
  rm -f "/etc/systemd/system/multi-user.target.wants/$core.service" "/etc/systemd/system/default.target.wants/$core.service"
  rm -f "/etc/runlevels/default/$core" "/etc/runlevels/boot/$core"
  rm -f "/etc/init.d/$core" "/etc/conf.d/$core"
  rm -f "/usr/local/bin/$core" "/usr/bin/$core" "/var/log/$core.log" "/run/$core.pid"
  rm -rf "/usr/local/etc/$core" "/etc/$core" "/var/log/$core"
done
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
  systemctl daemon-reload
  systemctl reset-failed xray sing-box >/dev/null 2>&1 || true
fi
`
	if removeStagingDirs {
		script += "\trm -rf /tmp/qy-sing-box-install /tmp/xray_install\n"
	}
	script += `	for tbl in iptables ip6tables; do
	  if command -v "$tbl" >/dev/null 2>&1; then
	    while "$tbl" -t nat -S PREROUTING 2>/dev/null | grep -q "qy-hy2-hop"; do
	      RULE="$("$tbl" -t nat -S PREROUTING 2>/dev/null | grep "qy-hy2-hop" | head -n 1)"
	      [ -z "$RULE" ] && break
	      DEL_ARGS="${RULE#-A }"
	      "$tbl" -t nat -D $DEL_ARGS >/dev/null 2>&1 || break
	    done
	  fi
	done
	`
	seen := make(map[string]bool)
	for _, node := range nodes {
		if node == nil || node.ListenPort < 1 || node.ListenPort > 65535 {
			continue
		}
		protocol := "tcp"
		if node.Protocol == model.ProtocolHysteria2 || strings.HasPrefix(node.Transport, "udp") {
			protocol = "udp"
		}
		key := fmt.Sprintf("%d/%s", node.ListenPort, protocol)
		if !seen[key] {
			seen[key] = true
			script += fmt.Sprintf(`
# Remove only the old node's exact port rules, including duplicate legacy rules.
if command -v ufw >/dev/null 2>&1; then ufw --force delete allow %s >/dev/null 2>&1 || true; fi
if command -v firewall-cmd >/dev/null 2>&1; then
  firewall-cmd --remove-port=%s >/dev/null 2>&1 || true
  firewall-cmd --permanent --remove-port=%s >/dev/null 2>&1 || true
fi
for table in iptables ip6tables; do
  if command -v "$table" >/dev/null 2>&1; then
    while "$table" -C INPUT -p %s --dport %d -j ACCEPT >/dev/null 2>&1; do
      "$table" -D INPUT -p %s --dport %d -j ACCEPT
    done
  fi
done
`, key, key, key, protocol, node.ListenPort, protocol, node.ListenPort)
		}

		if start, end, _, err := model.ParsePortHoppingRange(node.PortHopping); err == nil && start > 0 {
			hopKey := fmt.Sprintf("%d-%d/udp", start, end)
			if !seen[hopKey] {
				seen[hopKey] = true
				script += fmt.Sprintf(`
if command -v ufw >/dev/null 2>&1; then ufw --force delete allow %d:%d/udp >/dev/null 2>&1 || true; fi
if command -v firewall-cmd >/dev/null 2>&1; then
  firewall-cmd --remove-port=%d-%d/udp >/dev/null 2>&1 || true
  firewall-cmd --permanent --remove-port=%d-%d/udp >/dev/null 2>&1 || true
fi
for table in iptables ip6tables; do
  if command -v "$table" >/dev/null 2>&1; then
    while "$table" -C INPUT -p udp --dport %d:%d -j ACCEPT >/dev/null 2>&1; do
      "$table" -D INPUT -p udp --dport %d:%d -j ACCEPT
    done
  fi
done
`, start, end, start, end, start, end, start, end, start, end)
			}
		}
	}
	return script
}

func Clean(runner func(string) (string, error), nodes []*model.XrayNode) error {
	if runner == nil {
		return fmt.Errorf("清理代理核心需要在线 Agent 或 SSH 执行通道")
	}
	out, err := runner(CleanupScript(nodes))
	if err != nil {
		return fmt.Errorf("清理旧代理核心失败: %w: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func CleanForReplace(runner func(string) (string, error), nodes []*model.XrayNode) error {
	if runner == nil {
		return fmt.Errorf("清理代理核心需要在线 Agent 或 SSH 执行通道")
	}
	out, err := runner(CleanupScriptForReplace(nodes))
	if err != nil {
		return fmt.Errorf("清理旧代理核心失败: %w: %s", err, strings.TrimSpace(out))
	}
	return nil
}
