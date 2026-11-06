package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"qy-dash/internal/model"
)

// IPv4 / IPv6 出口协议栈开关。
//
// 为什么不用 sysctl disable_ipv6 / disable_ipv4：
//
//   - net.ipv6.conf.<iface>.disable_ipv6 是内核真实存在的开关（见
//     net/ipv6/addrconf.c 的 ipv6_devconf 表、Documentation/networking/ipv6.rst）；
//   - 但 IPv4 侧内核并没有对应的 disable_ipv4 开关（net/ipv4/sysctl_ipv4.c 的
//     ipv4_conf 表里没有该项），网上流传的
//     `sysctl net.ipv4.conf.all.disable_ipv4=1` 实际会报
//     "sysctl: cannot stat /proc/sys/net/ipv4/conf/all/disable_ipv4"。
//
// 两个协议族的内核能力不对等，无法用同一套 sysctl 对称实现，因此这里对两者
// 统一使用策略路由（ip rule + 专用路由表 + unreachable default）：
//
//	ip -4 route add unreachable default table 60912
//	ip -4 rule add pref 100 lookup 60912
//
// 效果是该协议族的所有出向流量立即被内核判为 unreachable（发送端立刻收到
// EHOSTUNREACH，而不是静默超时），并且完全可逆：删掉本功能加的规则与路由即恢复。
//
// 此外，禁用 IPv6 时会自动联动系统网络偏好：
//   - 向 /etc/gai.conf 注入 precedence ::ffff:0:0/96 100，让系统与代理内核优先解析与连接 IPv4，
//     避免客户端（如访问 Google、YouTube 等双栈服务）持续向已阻断的 IPv6 发起请求而超时卡死；
//   - 校验 /etc/resolv.conf 保证存在 IPv4 DNS 服务器；
//   - 重新启用 IPv6 时自动清理上述标记并恢复系统默认偏好。
//
// 与旧的「禁用网卡」相比：
//   - 不触碰网卡 link 状态，网卡始终保持 UP；
//   - 只影响出站，入站连接不受影响（local 表优先级更高）；
//   - 另一个协议族完全不受影响；
//   - 不会误伤 docker0 / veth 等虚拟接口。

const (
	// ipStackRuleTable 是本功能专用的策略路由表 ID。
	// 取一个常规环境不会用到的值，避免与用户自建的策略路由表冲突。
	ipStackRuleTable = 60912
	// ipStackExemptPref 是管理通道豁免规则的优先级（数值更小，优先匹配）。
	// 用于保证面板管理通道、SSH 会话与本地/私网通信畅通，不被阻断规则拦截。
	ipStackExemptPref = 90
	// ipStackRulePref 是策略路由阻断规则的优先级，数值越小越先匹配。
	// 必须小于 main 表默认的 32766，否则永远轮不到本规则生效。
	ipStackRulePref = 100
)

// IPStackState 描述某个主机某个协议族的出口开关状态。
type IPStackState struct {
	// Enabled 表示该协议族当前是否可以正常出网。
	Enabled bool `json:"enabled"`
	// Supported 表示内核/工具链是否支持对该协议族做此操作。
	Supported bool `json:"supported"`
	// ControlChannel 表示该协议族是否承载着面板与主机的管理通道。
	// 为 true 时禁用它会切断面板与该主机的连接。
	ControlChannel bool `json:"control_channel"`
	// Detail 为人类可读的补充说明（探测失败原因等）。
	Detail string `json:"detail,omitempty"`
}

// ServerIPStackStatus 是 /api/v1/servers/:id/ip-stack 的返回体。
type ServerIPStackStatus struct {
	ServerID string       `json:"server_id"`
	IPv4     IPStackState `json:"ipv4"`
	IPv6     IPStackState `json:"ipv6"`
	Message  string       `json:"message"`
}

// ipStackDetectShell 是探测/切换脚本共用的判定片段。
//
// 判定依据是内核策略路由本身，而不是「能不能 ping 通」——后者受目标站点、
// 防火墙与代理影响，不能作为开关是否生效的依据。
const ipStackDetectShell = `
has_rule() {
	# 规则以 "<pref>:" 开头打印，且必须指向本功能专用表；
	# 只比对 pref 会误判用户自建的同优先级规则。
	# 注意 $1 是 "ip -4" 这样的整体，必须拆成两个词执行，故此处用 $1 $2 形式。
	$1 $2 rule show 2>/dev/null | awk -v p="$3:" -v t="$4" \
		'$1 == p && index($0, "lookup " t) { found = 1 } END { exit !found }'
}

has_block() {
	# 专用表里存在 unreachable 默认路由才说明阻断真的生效；
	# 仅有规则而没有路由条目时，流量仍会落到 main 表，等于没拦住。
	$1 $2 route show table "$3" 2>/dev/null | grep -q "unreachable"
}
`

// checkIPStackScript 探测主机当前的协议栈出口状态。
const checkIPStackScript = `#!/bin/sh
echo "===IPSTACK_RESULT==="

if ! command -v ip >/dev/null 2>&1; then
	echo "IPV4_SUPPORTED=0"
	echo "IPV6_SUPPORTED=0"
	echo "IPV4_ENABLED=0"
	echo "IPV6_ENABLED=0"
	echo "IPV4_DETAIL=主机缺少 ip 命令，无法管理策略路由"
	echo "IPV6_DETAIL=主机缺少 ip 命令，无法管理策略路由"
	echo "===END_IPSTACK==="
	exit 0
fi
` + ipStackDetectShell + `
if has_rule ip -4 100 60912 && has_block ip -4 60912; then
	echo "IPV4_SUPPORTED=1"
	echo "IPV4_ENABLED=0"
else
	echo "IPV4_SUPPORTED=1"
	echo "IPV4_ENABLED=1"
fi

if has_rule ip -6 100 60912 && has_block ip -6 60912; then
	echo "IPV6_SUPPORTED=1"
	echo "IPV6_ENABLED=0"
else
	echo "IPV6_SUPPORTED=1"
	echo "IPV6_ENABLED=1"
fi

echo "===END_IPSTACK==="
`

// buildToggleIPStackScript 构造启用/禁用某一协议族出口的脚本。
//
// family 取 "ipv4" / "ipv6"；action 取 "disable" / "enable"。
// exemptIPs 传入需要豁免的 IP / CIDR（如面板地址），保证管理与运维通道不被策略路由拦截。
// 所有外部传入的参数均经白名单/格式校验，绝不直接拼接未知字符串进脚本。
func buildToggleIPStackScript(family, action string, exemptIPs ...string) string {
	if family != "ipv4" && family != "ipv6" {
		return ""
	}
	if action != "disable" && action != "enable" {
		return ""
	}
	// ipFamilyFlag 是 "ip" 命令的地址族参数：-4 / -6。
	ipFamilyFlag := "-4"
	if family == "ipv6" {
		ipFamilyFlag = "-6"
	}

	var cleanExempt []string
	for _, raw := range exemptIPs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if net.ParseIP(raw) != nil {
			cleanExempt = append(cleanExempt, raw)
		} else if _, _, err := net.ParseCIDR(raw); err == nil {
			cleanExempt = append(cleanExempt, raw)
		}
	}
	exemptLiteral := strings.Join(cleanExempt, " ")

	// 启停动作直接固化进脚本，不在 shell 里做运行时分支：
	// Go 侧已经完成白名单校验，生成的脚本只包含本动作真正要执行的命令，
	// 便于逐条审阅，也不会出现「分支走错」这类隐患。
	//
	// 注意：ip 的地址族参数必须与 ip 命令分开成两个词（ip -4 ...），
	// 因此统一用 $IPBIN $IPFAM 的写法，不能把 "-4" 塞进带引号的单个变量里。
	disableBody := fmt.Sprintf(`
# 1. 准备豁免目标列表（私网/环回 + 服务端下发 IP + 运行时自发现 IP）
EXEMPT_TARGETS=""
if [ "$IPFAM" = "-6" ]; then
	EXEMPT_TARGETS="::1/128 fe80::/10 fc00::/7"
else
	EXEMPT_TARGETS="127.0.0.0/8 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 169.254.0.0/16"
fi

# 注入服务端识别到的面板/管理对端 IP
for ip in %[4]s; do
	[ -n "$ip" ] && EXEMPT_TARGETS="$EXEMPT_TARGETS $ip"
done

# 运行时自发现：Agent 环境变量中的面板 IP
if [ -n "$QY_PANEL_IP" ]; then
	EXEMPT_TARGETS="$EXEMPT_TARGETS $QY_PANEL_IP"
fi

# 运行时自发现：SSH 客户端 IP
if [ -n "$SSH_CLIENT" ]; then
	ssh_ip=$(echo "$SSH_CLIENT" | awk '{print $1}')
	[ -n "$ssh_ip" ] && EXEMPT_TARGETS="$EXEMPT_TARGETS $ssh_ip"
fi

# 运行时自发现：通过 ss 探测 qy-agent 进程当前活跃的对端 IP
if command -v ss >/dev/null 2>&1; then
	active_peers=$(ss -ntH -p 2>/dev/null | awk -v ppid="$PPID" -v pid="$$" '
		$0 ~ "pid=" ppid "," || $0 ~ "pid=" pid "," || $0 ~ "qy-agent" {
			split($5, a, "]")
			if (length(a) > 1) {
				sub(/^\[/, "", a[1])
				print a[1]
			} else {
				split($5, b, ":")
				if (b[1] != "" && b[1] != "*" && b[1] != "0.0.0.0") print b[1]
			}
		}
	')
	for peer in $active_peers; do
		[ -n "$peer" ] && EXEMPT_TARGETS="$EXEMPT_TARGETS $peer"
	done
fi

# 2. 先建专用路由表的 unreachable 默认路由
$IPBIN $IPFAM route add unreachable default table %[2]d 2>/dev/null || {
	echo "ERROR=route_add_failed"
	echo "===END_IPSTACK==="
	exit 0
}

# 3. 逐一添加管理通道豁免规则（优先级高于阻断规则，直查 main 表保证面板与运维连接不中断）
for target in $EXEMPT_TARGETS; do
	case "$IPFAM" in
		-6)
			case "$target" in
				*:*) $IPBIN -6 rule add pref %[1]d to "$target" lookup main 2>/dev/null || true ;;
			esac
			;;
		-4)
			case "$target" in
				*:*) ;;
				*.*) $IPBIN -4 rule add pref %[1]d to "$target" lookup main 2>/dev/null || true ;;
			esac
			;;
	esac
done

# 4. 最后添加阻断规则（所有未被豁免的公网出站流量匹配到专用表，立即返回 unreachable）
$IPBIN $IPFAM rule add pref %[3]d lookup %[2]d 2>/dev/null || {
	echo "ERROR=rule_add_failed"
	echo "===END_IPSTACK==="
	exit 0
}
`, ipStackExemptPref, ipStackRuleTable, ipStackRulePref, exemptLiteral)

	if family == "ipv6" {
		disableBody += `
# 5. IPv6 联动：写入 /etc/gai.conf 优先 IPv4，避免 Google 等双栈服务持续尝试不可达的 IPv6 导致连接超时
GAI_CONF="${QY_GAI_CONF:-/etc/gai.conf}"
gai_dir=$(dirname "$GAI_CONF" 2>/dev/null || echo "/etc")
if [ -w "$gai_dir" ] || [ -w "$GAI_CONF" 2>/dev/null ]; then
	if [ ! -f "$GAI_CONF" ] || ! grep -q "^[[:space:]]*precedence[[:space:]]*::ffff:0:0/96[[:space:]]*100" "$GAI_CONF" 2>/dev/null; then
		echo "precedence ::ffff:0:0/96 100 # QY_IPSTACK_PREFER_IPV4" >> "$GAI_CONF" 2>/dev/null || true
	fi
fi

# 6. IPv6 联动：检查 /etc/resolv.conf 是否缺乏 IPv4 nameserver，避免纯 IPv6 DNS 环境下解析完全中断
RESOLV_CONF="${QY_RESOLV_CONF:-/etc/resolv.conf}"
resolv_dir=$(dirname "$RESOLV_CONF" 2>/dev/null || echo "/etc")
if [ -w "$resolv_dir" ] || [ -w "$RESOLV_CONF" 2>/dev/null ]; then
	if [ -f "$RESOLV_CONF" ]; then
		has_v4_dns=$(grep -E '^[[:space:]]*nameserver[[:space:]]+[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+' "$RESOLV_CONF" 2>/dev/null || true)
		if [ -z "$has_v4_dns" ]; then
			echo "nameserver 1.1.1.1 # QY_IPSTACK_BACKUP_DNS" >> "$RESOLV_CONF" 2>/dev/null || true
			echo "nameserver 8.8.8.8 # QY_IPSTACK_BACKUP_DNS" >> "$RESOLV_CONF" 2>/dev/null || true
		fi
	fi
fi

# 7. IPv6 联动：若存在运行中的代理服务（Xray / sing-box），平滑重启使其立即应用 IPv4 优先
if command -v systemctl >/dev/null 2>&1; then
	if systemctl is-active --quiet xray 2>/dev/null; then
		systemctl restart xray 2>/dev/null || true
	fi
	if systemctl is-active --quiet sing-box 2>/dev/null; then
		systemctl restart sing-box 2>/dev/null || true
	fi
fi
`
	}

	body := ""
	if action == "disable" {
		body = disableBody
	} else if family == "ipv6" {
		body = `
# 启用 IPv6 时，若存在活跃的代理服务，平滑重启恢复双栈网络出网
if command -v systemctl >/dev/null 2>&1; then
	if systemctl is-active --quiet xray 2>/dev/null; then
		systemctl restart xray 2>/dev/null || true
	fi
	if systemctl is-active --quiet sing-box 2>/dev/null; then
		systemctl restart sing-box 2>/dev/null || true
	fi
fi
`
	}

	return `#!/bin/sh
echo "===IPSTACK_RESULT==="

if ! command -v ip >/dev/null 2>&1; then
	echo "ERROR=no_ip_command"
	echo "===END_IPSTACK==="
	exit 0
fi
` + ipStackDetectShell + fmt.Sprintf(`
IPBIN="ip"
IPFAM="%[1]s"

# 清理本功能可能残留的豁免与阻断规则及路由（两个动作都要清理，重复执行保持幂等；带计数上限防止死循环）
clean_count=0
while has_rule $IPBIN $IPFAM %[2]d main && [ $clean_count -lt 30 ]; do
	$IPBIN $IPFAM rule del pref %[2]d 2>/dev/null || break
	clean_count=$((clean_count + 1))
done

clean_count=0
while has_rule $IPBIN $IPFAM %[3]d %[4]d && [ $clean_count -lt 30 ]; do
	$IPBIN $IPFAM rule del pref %[3]d lookup %[4]d 2>/dev/null || break
	clean_count=$((clean_count + 1))
done

# 该表专属于本功能，直接整表清空即可（IPv4/IPv6 各有独立的路由表空间）
$IPBIN $IPFAM route flush table %[4]d 2>/dev/null || true

# 清理本功能添加的 /etc/gai.conf 与 /etc/resolv.conf 联动标记
clean_file_marker() {
	target_file="$1"
	marker="$2"
	[ -f "$target_file" ] && [ -w "$target_file" ] || return 0
	if grep -q "$marker" "$target_file" 2>/dev/null; then
		grep -v "$marker" "$target_file" > "$target_file.qy_tmp" 2>/dev/null || true
		cat "$target_file.qy_tmp" > "$target_file" 2>/dev/null
		rm -f "$target_file.qy_tmp" 2>/dev/null
	fi
}

if [ "$IPFAM" = "-6" ]; then
	clean_file_marker "${QY_GAI_CONF:-/etc/gai.conf}" "QY_IPSTACK_PREFER_IPV4"
	clean_file_marker "${QY_RESOLV_CONF:-/etc/resolv.conf}" "QY_IPSTACK_BACKUP_DNS"
fi
`, ipFamilyFlag, ipStackExemptPref, ipStackRulePref, ipStackRuleTable) + body + fmt.Sprintf(`
# 读回真实状态
if has_rule $IPBIN $IPFAM %[1]d %[2]d && has_block $IPBIN $IPFAM %[2]d; then
	echo "IP_ENABLED=0"
else
	echo "IP_ENABLED=1"
fi

echo "===END_IPSTACK==="
`, ipStackRulePref, ipStackRuleTable)
}

// parseIPStackOutput 解析探测脚本输出。
//
// 不支持（缺少 ip 命令）时 Enabled 保持 false，但 Supported 同样为 false，
// 调用方据此展示「不支持」而不是「已禁用」，避免误导用户。
func parseIPStackOutput(out string) (ipv4, ipv6 IPStackState) {
	kv := parseIPStackBlock(out)

	ipv4.Supported = kv["IPV4_SUPPORTED"] == "1"
	ipv4.Enabled = kv["IPV4_ENABLED"] == "1"
	ipv4.Detail = kv["IPV4_DETAIL"]

	ipv6.Supported = kv["IPV6_SUPPORTED"] == "1"
	ipv6.Enabled = kv["IPV6_ENABLED"] == "1"
	ipv6.Detail = kv["IPV6_DETAIL"]

	return ipv4, ipv6
}

// parseIPStackBlock 提取两个标记之间的 KEY=VALUE 行。
func parseIPStackBlock(out string) map[string]string {
	kv := make(map[string]string)
	in := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "===IPSTACK_RESULT===" {
			in = true
			continue
		}
		if line == "===END_IPSTACK===" {
			break
		}
		if !in {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			kv[parts[0]] = parts[1]
		}
	}
	return kv
}

// handleIPStack GET & POST /api/v1/servers/:id/ip-stack
//
// GET  返回该主机 IPv4 / IPv6 的出口开关状态（读自主机真实策略路由）。
// POST 启用/禁用某一协议族的出口。
func (s *Server) handleIPStack(w http.ResponseWriter, r *http.Request, serverID string) {
	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "目标服务器不存在")
		return
	}

	// POST 的参数先于执行通道校验：参数非法时应当直接 400，
	// 不该先花时间（甚至失败于）建立主机连接。
	var req struct {
		Family string `json:"family"` // "ipv4" | "ipv6"
		Action string `json:"action"` // "enable" | "disable"
	}
	if r.Method == http.MethodPost {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "请求参数解析失败: "+err.Error())
			return
		}
		if req.Family != "ipv4" && req.Family != "ipv6" {
			s.writeError(w, http.StatusBadRequest, "family 仅支持 ipv4/ipv6")
			return
		}
		if req.Action != "enable" && req.Action != "disable" {
			s.writeError(w, http.StatusBadRequest, "action 仅支持 enable/disable")
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()

	runner, cleanup, err := s.getHostRunner(ctx, srv)
	if err != nil {
		s.writeError(w, http.StatusBadGateway, "无法建立与主机的执行通道: "+err.Error())
		return
	}
	defer cleanup()

	switch r.Method {
	case http.MethodGet:
		out, runErr := runner(checkIPStackScript)
		if runErr != nil {
			s.writeError(w, http.StatusInternalServerError, "检测协议栈出口状态失败: "+runErr.Error())
			return
		}
		ipv4, ipv6 := parseIPStackOutput(out)
		s.markControlChannel(srv, &ipv4, &ipv6)
		s.writeJSON(w, http.StatusOK, ServerIPStackStatus{
			ServerID: serverID,
			IPv4:     ipv4,
			IPv6:     ipv6,
			Message:  ipStackSummary(ipv4, ipv6),
		})

	case http.MethodPost:
		exemptIPs := s.resolveExemptIPs(r, srv)
		script := buildToggleIPStackScript(req.Family, req.Action, exemptIPs...)
		if script == "" {
			s.writeError(w, http.StatusBadRequest, "参数非法")
			return
		}

		out, runErr := runner(script)
		if runErr != nil {
			s.writeError(w, http.StatusInternalServerError, "配置协议栈出口开关失败: "+runErr.Error())
			return
		}
		kv := parseIPStackBlock(out)
		if errMsg := kv["ERROR"]; errMsg != "" {
			s.writeError(w, http.StatusInternalServerError, "配置协议栈出口开关失败: "+errMsg)
			return
		}

		// 以主机读回的真实状态为准，不臆断操作结果
		stateOut, stateErr := runner(checkIPStackScript)
		if stateErr != nil {
			s.writeError(w, http.StatusInternalServerError, "回读协议栈出口状态失败: "+stateErr.Error())
			return
		}
		ipv4, ipv6 := parseIPStackOutput(stateOut)
		s.markControlChannel(srv, &ipv4, &ipv6)

		familyName := "IPv4"
		if req.Family == "ipv6" {
			familyName = "IPv6"
		}
		msg := fmt.Sprintf("%s 出口已启用", familyName)
		if req.Action == "disable" {
			msg = fmt.Sprintf("%s 出口已禁用（该协议族出站流量将立即失败）", familyName)
			if req.Family == "ipv6" {
				msg = "IPv6 出口已禁用（已联动设置系统 IPv4 优先，避免 Google 等双栈服务超时）"
			}
		} else if req.Family == "ipv6" {
			msg = "IPv6 出口已启用（已恢复系统默认网络偏好）"
		}

		s.writeJSON(w, http.StatusOK, ServerIPStackStatus{
			ServerID: serverID,
			IPv4:     ipv4,
			IPv6:     ipv6,
			Message:  msg,
		})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// resolveExemptIPs 收集当前需要豁免的面板与控制端 IP，避免策略路由阻断管理通道。
func (s *Server) resolveExemptIPs(r *http.Request, srv *model.Server) []string {
	var ips []string
	seen := make(map[string]bool)

	addIP := func(ipStr string) {
		ipStr = strings.TrimSpace(ipStr)
		if ipStr == "" || seen[ipStr] {
			return
		}
		if ip := net.ParseIP(ipStr); ip != nil {
			seen[ipStr] = true
			ips = append(ips, ipStr)
		}
	}

	// 1. 从当前请求的 Host 头解析（前端访问面板所用的主机名/IP）
	if r != nil && r.Host != "" {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if ip := net.ParseIP(host); ip != nil {
			addIP(host)
		} else {
			// 解析域名对应的所有 A 与 AAAA 记录
			if resolved, err := net.LookupIP(host); err == nil {
				for _, rip := range resolved {
					addIP(rip.String())
				}
			}
		}
	}

	// 2. 从 Agent WebSocket 连接的本端地址推导
	if srv != nil && s.agentHub != nil && s.agentHub.IsAgentOnline(srv.ID) {
		if agent := s.agentHub.GetAgent(srv.ID); agent != nil && agent.Conn != nil {
			if lHost, _, err := net.SplitHostPort(agent.Conn.LocalAddr().String()); err == nil {
				addIP(lHost)
			}
		}
	}

	return ips
}

// markControlChannel 标注哪个协议族承载着面板与该主机的管理通道。
//
// Agent 通道由主机主动向面板发起（出站），SSH 通道由面板连主机、主机回包（出站）。
// 两种情况下禁用承载通道的协议族都会让面板失去对该主机的控制，必须提前告知用户。
func (s *Server) markControlChannel(srv *model.Server, ipv4, ipv6 *IPStackState) {
	family := s.controlChannelFamily(srv)
	switch family {
	case "ipv4":
		ipv4.ControlChannel = true
	case "ipv6":
		ipv6.ControlChannel = true
	}
}

// controlChannelFamily 推断面板与该主机通信所用的地址族。
func (s *Server) controlChannelFamily(srv *model.Server) string {
	// Agent 在线时优先用 Agent 通道：它的远端地址就是主机侧发起连接用的地址族。
	if s.agentHub != nil && s.agentHub.IsAgentOnline(srv.ID) {
		if agent := s.agentHub.GetAgent(srv.ID); agent != nil && agent.Conn != nil {
			if host, _, err := net.SplitHostPort(agent.Conn.RemoteAddr().String()); err == nil {
				if ip := net.ParseIP(host); ip != nil {
					if ip.To4() != nil {
						return "ipv4"
					}
					return "ipv6"
				}
			}
		}
	}
	// 退化为 SSH 通道：面板连主机时用的目标地址即主机侧回包所用的地址族。
	if ip := net.ParseIP(strings.TrimSpace(srv.Host)); ip != nil {
		if ip.To4() != nil {
			return "ipv4"
		}
		return "ipv6"
	}
	return ""
}

// ipStackSummary 生成一句人类可读的状态摘要。
func ipStackSummary(ipv4, ipv6 IPStackState) string {
	switch {
	case !ipv4.Supported && !ipv6.Supported:
		return "主机环境不支持协议栈出口管理"
	case !ipv4.Supported:
		return "IPv4 不支持管理，" + familyStateText("IPv6", ipv6)
	case !ipv6.Supported:
		return "IPv6 不支持管理，" + familyStateText("IPv4", ipv4)
	case ipv4.Enabled && ipv6.Enabled:
		return "IPv4 / IPv6 出口均正常"
	case !ipv4.Enabled && !ipv6.Enabled:
		return "IPv4 / IPv6 出口均已禁用"
	case !ipv4.Enabled:
		return "IPv4 出口已禁用，IPv6 出口正常"
	default:
		return "IPv6 出口已禁用，IPv4 出口正常"
	}
}

// familyStateText 描述单个协议族的出口状态。
func familyStateText(label string, st IPStackState) string {
	if st.Enabled {
		return label + " 出口正常"
	}
	return label + " 出口已禁用"
}
