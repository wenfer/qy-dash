package probe

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"qy-xray/internal/model"
	"qy-xray/internal/ssh"
)

// TargetInfo defines a test target point in Mainland China
type TargetInfo struct {
	Key         string
	Carrier     model.RouteCarrier
	CarrierName string
	City        string
	IP          string
}

// DefaultRouteTargets defines standard Mainland China carrier test points across major POPs
var DefaultRouteTargets = []TargetInfo{
	// 中国电信
	{Key: "CT_BJ", Carrier: model.RouteCarrierTelecom, CarrierName: "中国电信", City: "北京", IP: "219.141.136.12"},
	{Key: "CT_SH", Carrier: model.RouteCarrierTelecom, CarrierName: "中国电信", City: "上海", IP: "202.96.209.133"},
	{Key: "CT_GZ", Carrier: model.RouteCarrierTelecom, CarrierName: "中国电信", City: "广州", IP: "58.60.188.222"},
	{Key: "CT_CD", Carrier: model.RouteCarrierTelecom, CarrierName: "中国电信", City: "成都", IP: "61.139.2.69"},

	// 中国联通
	{Key: "CU_BJ", Carrier: model.RouteCarrierUnicom, CarrierName: "中国联通", City: "北京", IP: "202.106.50.1"},
	{Key: "CU_SH", Carrier: model.RouteCarrierUnicom, CarrierName: "中国联通", City: "上海", IP: "210.22.97.1"},
	{Key: "CU_GZ", Carrier: model.RouteCarrierUnicom, CarrierName: "中国联通", City: "广州", IP: "210.21.196.6"},
	{Key: "CU_CD", Carrier: model.RouteCarrierUnicom, CarrierName: "中国联通", City: "成都", IP: "119.6.6.6"},

	// 中国移动
	{Key: "CM_BJ", Carrier: model.RouteCarrierMobile, CarrierName: "中国移动", City: "北京", IP: "221.179.155.161"},
	{Key: "CM_SH", Carrier: model.RouteCarrierMobile, CarrierName: "中国移动", City: "上海", IP: "211.136.112.200"},
	{Key: "CM_GZ", Carrier: model.RouteCarrierMobile, CarrierName: "中国移动", City: "广州", IP: "120.196.165.24"},
	{Key: "CM_CD", Carrier: model.RouteCarrierMobile, CarrierName: "中国移动", City: "成都", IP: "211.137.96.205"},
}

// RouteTester performs China return route detection on servers
type RouteTester struct {
	targets []TargetInfo
}

// NewRouteTester returns a new RouteTester instance
func NewRouteTester() *RouteTester {
	return &RouteTester{
		targets: DefaultRouteTargets,
	}
}

const routeProbeScript = `#!/bin/sh
export LC_ALL=C

# 检查并在缺失时安装 traceroute 工具
if ! command -v traceroute >/dev/null 2>&1 && ! command -v mtr >/dev/null 2>&1 && ! command -v tracepath >/dev/null 2>&1; then
    if command -v apt-get >/dev/null 2>&1; then
        export DEBIAN_FRONTEND=noninteractive
        # 优先使用现有本地索引快速直接安装
        apt-get install -y -qq --no-install-recommends traceroute >/dev/null 2>&1 || {
            apt-get update -qq >/dev/null 2>&1 && apt-get install -y -qq --no-install-recommends traceroute >/dev/null 2>&1 || true
        }
    elif command -v apk >/dev/null 2>&1; then
        apk add -q --no-cache traceroute >/dev/null 2>&1 || true
    elif command -v dnf >/dev/null 2>&1; then
        dnf install -y -q traceroute >/dev/null 2>&1 || true
    elif command -v yum >/dev/null 2>&1; then
        yum install -y -q traceroute >/dev/null 2>&1 || true
    elif command -v pacman >/dev/null 2>&1; then
        pacman -Sy --noconfirm traceroute >/dev/null 2>&1 || true
    fi
fi

# 检测 ping 的 TTL 选项参数（Linux 为 -t，BSD/macOS 为 -m）用于终极逐跳兜底
PING_TTL_FLAG=""
if ping -c 1 -W 1 -t 1 127.0.0.1 >/dev/null 2>&1; then
    PING_TTL_FLAG="-t"
elif ping -c 1 -m 1 127.0.0.1 >/dev/null 2>&1; then
    PING_TTL_FLAG="-m"
fi

# 原生 ping 逐跳路由追踪兜底函数（零额外依赖）
ping_trace() {
    target="$1"
    [ -z "$PING_TTL_FLAG" ] && return
    ttl=1
    max_hops=18
    while [ "$ttl" -le "$max_hops" ]; do
        resp=$(ping -c 1 -W 1 $PING_TTL_FLAG "$ttl" "$target" 2>&1)
        if echo "$resp" | grep -q "bytes from"; then
            ip=$(echo "$resp" | grep -oE '[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+' | head -n 1)
            lat=$(echo "$resp" | grep -oE 'time=[0-9]+(\.[0-9]+)?' | head -n 1 | cut -d= -f2)
            if [ -n "$lat" ]; then
                echo " $ttl  $ip  ${lat} ms"
            else
                echo " $ttl  $ip"
            fi
            break
        elif echo "$resp" | grep -qi "exceeded"; then
            ip=$(echo "$resp" | grep -oE '[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+' | head -n 1)
            lat=$(echo "$resp" | grep -oE 'time=[0-9]+(\.[0-9]+)?' | head -n 1 | cut -d= -f2)
            if [ -n "$lat" ]; then
                echo " $ttl  $ip  ${lat} ms"
            else
                echo " $ttl  $ip"
            fi
        else
            echo " $ttl  *"
        fi
        ttl=$((ttl + 1))
    done
}

TMPDIR=$(mktemp -d 2>/dev/null || mktemp -d -t 'qy_rtest' 2>/dev/null || (mkdir -p /tmp/qy_rtest_$$ && echo /tmp/qy_rtest_$$))

do_probe() {
    key="$1"
    ip="$2"
    f="$TMPDIR/${key}.txt"
    out=""
    if command -v traceroute >/dev/null 2>&1; then
        # 1. 优先尝试 ICMP 探测 (-I)，国内三大运营商骨干网回程效果最佳
        out=$(traceroute -I -n -m 18 -q 1 -w 1 "$ip" 2>/dev/null)
        # 2. 若 ICMP 不被支持或全部超时无 IP 响应，尝试 TCP SYN (-T -p 80) 穿越云厂商安全组/防火墙
        if ! echo "$out" | grep -E -q '[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+'; then
            tcp_out=$(traceroute -T -p 80 -n -m 18 -q 1 -w 1 "$ip" 2>/dev/null)
            if echo "$tcp_out" | grep -E -q '[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+'; then
                out="$tcp_out"
            fi
        fi
        # 3. 若仍无 IP 响应，尝试标准 UDP 探测
        if ! echo "$out" | grep -E -q '[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+'; then
            udp_out=$(traceroute -n -m 18 -q 1 -w 1 "$ip" 2>/dev/null)
            if echo "$udp_out" | grep -E -q '[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+'; then
                out="$udp_out"
            fi
        fi
    elif command -v mtr >/dev/null 2>&1; then
        out=$(mtr -n -c 1 -r -m 18 "$ip" 2>/dev/null)
    elif command -v tracepath >/dev/null 2>&1; then
        out=$(tracepath -n -m 18 "$ip" 2>/dev/null)
    fi

    # 4. 若上述工具皆无输出或未能获取任何 IP 跳点，使用原生 ping 逐跳追踪兜底
    if ! echo "$out" | grep -E -q '[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+'; then
        pout=$(ping_trace "$ip")
        if [ -n "$pout" ]; then
            out="$pout"
        fi
    fi

    echo "$out" > "$f"

    # Ping measurement for round-trip latency
    pavg=$(ping -c 2 -W 2 "$ip" 2>/dev/null | awk -F'/' 'END{print $5}')
    if [ -n "$pavg" ]; then
        echo "PING_AVG_MS=$pavg" >> "$f"
    fi
}

do_probe "CT_BJ" "219.141.136.12" &
do_probe "CT_SH" "202.96.209.133" &
do_probe "CT_GZ" "58.60.188.222" &
do_probe "CT_CD" "61.139.2.69" &

do_probe "CU_BJ" "202.106.50.1" &
do_probe "CU_SH" "210.22.97.1" &
do_probe "CU_GZ" "210.21.196.6" &
do_probe "CU_CD" "119.6.6.6" &

do_probe "CM_BJ" "221.179.155.161" &
do_probe "CM_SH" "211.136.112.200" &
do_probe "CM_GZ" "120.196.165.24" &
do_probe "CM_CD" "211.137.96.205" &

wait

echo "===BEGIN_ROUTE_TEST==="
for f in "$TMPDIR"/*.txt; do
    [ -f "$f" ] || continue
    name=$(basename "$f" .txt)
    echo "---TARGET:${name}---"
    cat "$f"
    echo "---END:${name}---"
done
rm -rf "$TMPDIR" 2>/dev/null
echo "===END_ROUTE_TEST==="
`

// RunTest executes route testing on the server via runner or fallback SSH
func (t *RouteTester) RunTest(ctx context.Context, server *model.Server, rawCredential string, runner func(script string) (string, error)) (*model.ServerRouteTestResult, error) {
	execRunner := runner
	if execRunner == nil {
		if rawCredential == "" {
			return nil, fmt.Errorf("主机 Agent 离线且未配置 SSH 登录凭据")
		}
		client, err := ssh.DialContext(ctx, server, rawCredential, 12*time.Second)
		if err != nil {
			return nil, fmt.Errorf("建立 SSH 连接失败: %w", err)
		}
		defer client.Close()
		execRunner = func(cmd string) (string, error) {
			out, stderr, err := client.RunContext(ctx, cmd)
			if err != nil {
				return out, fmt.Errorf("%w: %s", err, stderr)
			}
			return out, nil
		}
	}

	stdout, err := execRunner(routeProbeScript)
	if err != nil && !strings.Contains(stdout, "===BEGIN_ROUTE_TEST===") {
		return nil, fmt.Errorf("执行线路探测脚本失败: %w", err)
	}

	result := t.ParseOutput(server.ID, server.Name, stdout)
	return result, nil
}

// ParseOutput parses the script output and classifies carrier routes
func (t *RouteTester) ParseOutput(serverID, serverName, rawOutput string) *model.ServerRouteTestResult {
	targetOutputs := make(map[string]string)

	startIdx := strings.Index(rawOutput, "===BEGIN_ROUTE_TEST===")
	endIdx := strings.Index(rawOutput, "===END_ROUTE_TEST===")
	content := rawOutput
	if startIdx >= 0 && endIdx > startIdx {
		content = rawOutput[startIdx+len("===BEGIN_ROUTE_TEST===") : endIdx]
	}

	lines := strings.Split(content, "\n")
	var currentTarget string
	var currentBuf strings.Builder

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "---TARGET:") && strings.HasSuffix(trimmed, "---") {
			currentTarget = strings.TrimSuffix(strings.TrimPrefix(trimmed, "---TARGET:"), "---")
			currentBuf.Reset()
			continue
		}
		if strings.HasPrefix(trimmed, "---END:") && strings.HasSuffix(trimmed, "---") {
			if currentTarget != "" {
				targetOutputs[currentTarget] = currentBuf.String()
				currentTarget = ""
			}
			continue
		}
		if currentTarget != "" {
			currentBuf.WriteString(line + "\n")
		}
	}

	var results []model.RouteTargetResult
	carrierPoints := make(map[model.RouteCarrier][]model.RouteTargetResult)

	for _, tgt := range t.targets {
		raw := targetOutputs[tgt.Key]
		res := t.parseTargetResult(tgt, raw)
		results = append(results, res)
		carrierPoints[tgt.Carrier] = append(carrierPoints[tgt.Carrier], res)
	}

	// Calculate carrier summaries
	carrierSummaries := t.calculateCarrierSummaries(carrierPoints)

	// Calculate overall server summary
	overallSummary := t.calculateOverallSummary(carrierSummaries)

	return &model.ServerRouteTestResult{
		ServerID:         serverID,
		ServerName:       serverName,
		TestedAt:         time.Now(),
		OverallSummary:   overallSummary,
		CarrierSummaries: carrierSummaries,
		Results:          results,
	}
}

var (
	ipRegex      = regexp.MustCompile(`\b(?:[0-9]{1,3}\.){3}[0-9]{1,3}\b`)
	latencyRegex = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*ms`)
	hopNumRegex  = regexp.MustCompile(`^([0-9]{1,2})[:\.\s]`)
)

func (t *RouteTester) parseTargetResult(tgt TargetInfo, raw string) model.RouteTargetResult {
	res := model.RouteTargetResult{
		Carrier:     tgt.Carrier,
		CarrierName: tgt.CarrierName,
		City:        tgt.City,
		TargetIP:    tgt.IP,
		Status:      "timeout",
	}

	if strings.TrimSpace(raw) == "" {
		res.Status = "timeout"
		res.LineCode = string(tgt.Carrier) + "_other"
		res.LineName = "测试超时 / 无响应"
		return res
	}

	var hops []model.RouteHop
	var pingLatency float64
	hopIndex := 1

	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		if strings.HasPrefix(trimmed, "PING_AVG_MS=") {
			valStr := strings.TrimPrefix(trimmed, "PING_AVG_MS=")
			if val, err := strconv.ParseFloat(strings.TrimSpace(valStr), 64); err == nil && val > 0 {
				pingLatency = val
			}
			continue
		}

		// Skip traceroute / mtr / tracepath headers and meta lines
		if strings.HasPrefix(trimmed, "traceroute to") ||
			strings.HasPrefix(trimmed, "HOST:") ||
			strings.HasPrefix(trimmed, "Resume:") ||
			strings.Contains(trimmed, "[LOCALHOST]") {
			continue
		}

		// Extract hop number if line starts with an integer (e.g., "1 ", "2: ", "3.|-- ")
		currentHop := hopIndex
		if m := hopNumRegex.FindStringSubmatch(trimmed); len(m) > 1 {
			if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
				currentHop = n
			}
		}

		// Detect timeout hop (*, no reply, ???)
		if !ipRegex.MatchString(trimmed) && (strings.Contains(trimmed, "*") || strings.Contains(trimmed, "no reply") || strings.Contains(trimmed, "???")) {
			hops = append(hops, model.RouteHop{
				Hop:       currentHop,
				IP:        "*",
				LatencyMs: 0,
			})
			hopIndex = currentHop + 1
			continue
		}

		// Find IP address
		matchedIP := ipRegex.FindString(trimmed)
		if matchedIP == "" {
			continue
		}

		// Find latency
		var lat float64
		if m := latencyRegex.FindStringSubmatch(trimmed); len(m) > 1 {
			if f, err := strconv.ParseFloat(m[1], 64); err == nil {
				lat = f
			}
		} else {
			// If mtr style, look for last numbers
			fields := strings.Fields(trimmed)
			for i := len(fields) - 1; i >= 0; i-- {
				if f, err := strconv.ParseFloat(fields[i], 64); err == nil && f > 0 {
					lat = f
					break
				}
			}
		}

		asn, isp := LookupIPMeta(matchedIP)

		hops = append(hops, model.RouteHop{
			Hop:       currentHop,
			IP:        matchedIP,
			ASN:       asn,
			ISP:       isp,
			LatencyMs: lat,
		})
		hopIndex = currentHop + 1
	}

	res.Hops = hops
	res.HopCount = len(hops)

	// Determine final latency
	if pingLatency > 0 {
		res.LatencyMs = math.Round(pingLatency*10) / 10
	} else {
		// Use latency of last reachable hop
		for i := len(hops) - 1; i >= 0; i-- {
			if hops[i].IP != "*" && hops[i].LatencyMs > 0 {
				res.LatencyMs = hops[i].LatencyMs
				break
			}
		}
	}

	// Classify route line
	lineCode, lineName, isPremium := classifyRoute(tgt.Carrier, hops)
	res.LineCode = lineCode
	res.LineName = lineName
	res.IsPremium = isPremium

	hasAnyReply := false
	for _, h := range hops {
		if h.IP != "*" && h.IP != "" {
			hasAnyReply = true
			break
		}
	}

	if hasAnyReply || pingLatency > 0 {
		res.Status = "success"
	} else if len(hops) == 0 {
		res.Status = "timeout"
		res.LineName = "测试超时 / 无响应"
	} else {
		res.Status = "timeout"
		res.LineName = "全链路无应答"
	}

	return res
}

// classifyRoute identifies the routing line (9929, 4837, CN2 GIA, CN2 GT, CMIN2, CMI, etc.)
func classifyRoute(carrier model.RouteCarrier, hops []model.RouteHop) (string, string, bool) {
	var ips []string
	for _, h := range hops {
		if h.IP != "*" && h.IP != "" {
			ips = append(ips, h.IP)
		}
	}

	switch carrier {
	case model.RouteCarrierUnicom:
		// 联通 9929 (CU Premium / A网): 218.105.*, 210.51.*
		for _, ip := range ips {
			if strings.HasPrefix(ip, "218.105.") || strings.HasPrefix(ip, "210.51.") {
				return "cu_9929", "联通 9929 精品", true
			}
		}
		// 联通 10099 (CUG 国际精品网): 210.13.*, 210.72.*
		for _, ip := range ips {
			if strings.HasPrefix(ip, "210.13.") || strings.HasPrefix(ip, "210.72.") {
				return "cu_10099", "联通 10099 (CUG)", true
			}
		}
		// 联通 4837 (169骨干网): 219.158.*
		for _, ip := range ips {
			if strings.HasPrefix(ip, "219.158.") {
				return "cu_4837", "联通 4837", false
			}
		}
		return "cu_other", "国际普通绕路", false

	case model.RouteCarrierTelecom:
		// 电信 CN2 (59.43.*)
		hasCN2 := false
		has163 := false
		for _, ip := range ips {
			if strings.HasPrefix(ip, "59.43.") {
				hasCN2 = true
			}
			if strings.HasPrefix(ip, "202.97.") {
				has163 = true
			}
		}

		if hasCN2 {
			if has163 {
				// CN2 GT: 国际走 59.43，国内转 202.97
				return "ct_cn2_gt", "电信 CN2 GT", false
			}
			// CN2 GIA: 全程/回程走 59.43 直通各省
			return "ct_cn2_gia", "电信 CN2 GIA", true
		}

		if has163 {
			// 163 骨干网 (202.97.*)
			return "ct_163", "电信 163 骨干", false
		}

		return "ct_other", "国际普通绕路", false

	case model.RouteCarrierMobile:
		// 移动 CMIN2 (精品专线 AS58807): 223.120.19/17/16/13.*, 58.156.*
		for _, ip := range ips {
			if strings.HasPrefix(ip, "223.120.19.") ||
				strings.HasPrefix(ip, "223.120.17.") ||
				strings.HasPrefix(ip, "223.120.16.") ||
				strings.HasPrefix(ip, "223.120.13.") ||
				strings.HasPrefix(ip, "58.156.") {
				return "cm_cmin2", "移动 CMIN2 精品", true
			}
		}
		// 移动 CMI (国际骨干直连 AS58453): 223.118-121.*
		for _, ip := range ips {
			if strings.HasPrefix(ip, "223.118.") ||
				strings.HasPrefix(ip, "223.119.") ||
				strings.HasPrefix(ip, "223.120.") ||
				strings.HasPrefix(ip, "223.121.") {
				return "cm_cmi", "移动 CMI 直连", false
			}
		}
		// 移动 CMNET (国内骨干网 AS9808): 221.176.*, 221.183.*
		for _, ip := range ips {
			if strings.HasPrefix(ip, "221.176.") || strings.HasPrefix(ip, "221.183.") {
				return "cm_cmnet", "移动 CMNET", false
			}
		}
		return "cm_other", "国际普通绕路", false
	}

	return "other", "未知线路", false
}

// LookupIPMeta looks up well-known network ASNs and ISP descriptions for transit hops
func LookupIPMeta(ip string) (string, string) {
	switch {
	// Telecom
	case strings.HasPrefix(ip, "59.43."):
		return "AS4809", "中国电信 CN2 优质骨干网"
	case strings.HasPrefix(ip, "202.97."):
		return "AS4134", "中国电信 163 骨干网"

	// Unicom
	case strings.HasPrefix(ip, "218.105.") || strings.HasPrefix(ip, "210.51."):
		return "AS9929", "中国联通 9929 精品网"
	case strings.HasPrefix(ip, "210.13.") || strings.HasPrefix(ip, "210.72."):
		return "AS10099", "中国联通 10099 CUG"
	case strings.HasPrefix(ip, "219.158."):
		return "AS4837", "中国联通 169 骨干网"

	// Mobile
	case strings.HasPrefix(ip, "223.120.19.") || strings.HasPrefix(ip, "223.120.17.") ||
		strings.HasPrefix(ip, "223.120.16.") || strings.HasPrefix(ip, "223.120.13.") ||
		strings.HasPrefix(ip, "58.156."):
		return "AS58807", "中国移动 CMIN2 精品专线"
	case strings.HasPrefix(ip, "223.118.") || strings.HasPrefix(ip, "223.119.") ||
		strings.HasPrefix(ip, "223.120.") || strings.HasPrefix(ip, "223.121."):
		return "AS58453", "中国移动 CMI 国际骨干"
	case strings.HasPrefix(ip, "221.176.") || strings.HasPrefix(ip, "221.183."):
		return "AS9808", "中国移动 CMNET 骨干网"

	// International Transits
	case strings.HasPrefix(ip, "129.250."):
		return "AS2914", "NTT Communications"
	case strings.HasPrefix(ip, "62.115.") || strings.HasPrefix(ip, "213.155.") || strings.HasPrefix(ip, "80.91."):
		return "AS1299", "Arelion (Telia)"
	case strings.HasPrefix(ip, "154.54.") || strings.HasPrefix(ip, "130.117."):
		return "AS174", "Cogent Communications"
	case strings.HasPrefix(ip, "180.87.") || strings.HasPrefix(ip, "216.6."):
		return "AS6453", "TATA Communications"
	case strings.HasPrefix(ip, "4.68.") || strings.HasPrefix(ip, "4.69.") || strings.HasPrefix(ip, "8.24."):
		return "AS3356", "Lumen / Level3"
	case strings.HasPrefix(ip, "63.218.") || strings.HasPrefix(ip, "63.223."):
		return "AS3491", "PCCW Global"
	case strings.HasPrefix(ip, "206.111.") || strings.HasPrefix(ip, "209.244."):
		return "AS6939", "Hurricane Electric (HE)"
	default:
		return "", ""
	}
}

func (t *RouteTester) calculateCarrierSummaries(points map[model.RouteCarrier][]model.RouteTargetResult) []model.CarrierRouteSummary {
	var summaries []model.CarrierRouteSummary

	carriers := []struct {
		carrier model.RouteCarrier
		name    string
	}{
		{model.RouteCarrierTelecom, "中国电信"},
		{model.RouteCarrierUnicom, "中国联通"},
		{model.RouteCarrierMobile, "中国移动"},
	}

	for _, c := range carriers {
		pts := points[c.carrier]
		if len(pts) == 0 {
			continue
		}

		// Separate successful/probed points from unreached/timeout points
		var validPts []model.RouteTargetResult
		for _, p := range pts {
			if p.Status == "success" && !strings.Contains(p.LineName, "超时") {
				validPts = append(validPts, p)
			}
		}

		activePts := validPts
		if len(activePts) == 0 {
			activePts = pts // Fallback to all if none succeeded
		}

		// Count frequency of each line code
		counts := make(map[string]int)
		lineNames := make(map[string]string)
		isPremiumMap := make(map[string]bool)
		var totalLat float64
		var latCount int

		for _, p := range activePts {
			counts[p.LineCode]++
			lineNames[p.LineCode] = p.LineName
			if p.IsPremium {
				isPremiumMap[p.LineCode] = true
			}
			if p.LatencyMs > 0 {
				totalLat += p.LatencyMs
				latCount++
			}
		}

		// Prefer premium line if detected among valid points
		topCode := ""
		for code, isPrem := range isPremiumMap {
			if isPrem && counts[code] > 0 {
				topCode = code
				break
			}
		}

		// Otherwise find most frequent line code
		if topCode == "" {
			maxCount := -1
			for code, cnt := range counts {
				if cnt > maxCount {
					maxCount = cnt
					topCode = code
				}
			}
		}

		avgLat := 0.0
		if latCount > 0 {
			avgLat = math.Round((totalLat/float64(latCount))*10) / 10
		}

		summaries = append(summaries, model.CarrierRouteSummary{
			Carrier:     c.carrier,
			CarrierName: c.name,
			LineCode:    topCode,
			LineName:    lineNames[topCode],
			IsPremium:   isPremiumMap[topCode],
			AvgLatency:  avgLat,
		})
	}

	return summaries
}

func (t *RouteTester) calculateOverallSummary(summaries []model.CarrierRouteSummary) string {
	var premiumLines []string
	var directLines []string

	for _, s := range summaries {
		if s.IsPremium {
			premiumLines = append(premiumLines, s.LineName)
		} else if !strings.Contains(s.LineCode, "other") && s.LineName != "" && !strings.Contains(s.LineName, "超时") {
			directLines = append(directLines, s.LineName)
		}
	}

	if len(premiumLines) > 0 {
		return strings.Join(premiumLines, " + ")
	}

	if len(directLines) > 0 {
		return strings.Join(directLines, " / ")
	}

	return "普通公网 / 国际绕路"
}
