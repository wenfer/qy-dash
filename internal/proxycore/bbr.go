package proxycore

import (
	"strings"
)

// EnableBBRScript returns a shell script that checks, configures, and enables BBR.
func EnableBBRScript() string {
	return `
# QY_BBR_CONFIG
if sysctl net.ipv4.tcp_congestion_control 2>/dev/null | grep -q bbr; then
    echo "BBR 拥塞控制算法已处于启用状态"
    exit 0
fi

modprobe tcp_bbr >/dev/null 2>&1 || true

# 检查内核是否支持 bbr
if ! sysctl net.ipv4.tcp_available_congestion_control 2>/dev/null | grep -q bbr; then
    echo "当前系统内核未加载或未内置 BBR 模块，已跳过配置"
    exit 0
fi

# 写入 sysctl.d 配置
mkdir -p /etc/sysctl.d
cat << 'QY_BBR' > /etc/sysctl.d/99-qy-bbr.conf
net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = bbr
QY_BBR

# 兼容传统发行版 (/etc/sysctl.conf)
if [ -f /etc/sysctl.conf ]; then
    sed -i '/net.core.default_qdisc/d' /etc/sysctl.conf 2>/dev/null || true
    sed -i '/net.ipv4.tcp_congestion_control/d' /etc/sysctl.conf 2>/dev/null || true
    echo "net.core.default_qdisc = fq" >> /etc/sysctl.conf
    echo "net.ipv4.tcp_congestion_control = bbr" >> /etc/sysctl.conf
fi

# 触发内核参数重载
sysctl -p /etc/sysctl.d/99-qy-bbr.conf >/dev/null 2>&1 || sysctl -p >/dev/null 2>&1 || sysctl --system >/dev/null 2>&1 || true
sysctl -w net.core.default_qdisc=fq >/dev/null 2>&1 || true
sysctl -w net.ipv4.tcp_congestion_control=bbr >/dev/null 2>&1 || true

if sysctl net.ipv4.tcp_congestion_control 2>/dev/null | grep -q bbr; then
    echo "成功启用 BBR 拥塞控制算法 (fq + bbr)"
else
    echo "BBR 配置已持久化，将在系统重启后生效"
fi
`
}

// EnableBBR executes BBR configuration on the remote host via runner.
func EnableBBR(runner func(string) (string, error), log func(string, ...any)) error {
	if runner == nil {
		return nil
	}
	if log != nil {
		log("ℹ 正在检测并配置 VPS 内核 BBR 拥塞控制算法...")
	}
	out, err := runner(EnableBBRScript())
	trimmed := strings.TrimSpace(out)
	if err != nil {
		if log != nil {
			log("⚠ 配置 BBR 遇到警告: %v (%s)", err, trimmed)
		}
		return err
	}
	if log != nil && trimmed != "" {
		for _, line := range strings.Split(trimmed, "\n") {
			if l := strings.TrimSpace(line); l != "" {
				log("✔ %s", l)
			}
		}
	}
	return nil
}
