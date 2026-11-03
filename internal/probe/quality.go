package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/ssh"
)

// IPQualityTester orchestrates remote IP quality, Songzhong, and unlock tests
type IPQualityTester struct{}

func NewIPQualityTester() *IPQualityTester {
	return &IPQualityTester{}
}

const qualityTestScript = `#!/bin/sh
export LC_ALL=C

TMPDIR=$(mktemp -d 2>/dev/null || mktemp -d -t 'qy_qtest' 2>/dev/null || (mkdir -p /tmp/qy_qtest_$$ && echo /tmp/qy_qtest_$$))

USER_AGENT="Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36"

# 1. 默认出口探测与默认路由倾向 (判断系统默认出口优先 v4 还是优先 v6)
(curl -s --connect-timeout 2 --max-time 4 "https://www.cloudflare.com/cdn-cgi/trace" > "$TMPDIR/cf_trace_def" 2>/dev/null) &

# 2. IPv4 独立出口探测
(curl -4 -s --connect-timeout 2 --max-time 4 "https://www.cloudflare.com/cdn-cgi/trace" > "$TMPDIR/cf_trace_v4" 2>/dev/null) &
(curl -4 -sI --connect-timeout 2 --max-time 4 -A "$USER_AGENT" "https://www.google.com" > "$TMPDIR/g_head_v4" 2>/dev/null) &
(curl -4 -sL --connect-timeout 2 --max-time 5 -A "$USER_AGENT" "https://www.youtube.com/premium" > "$TMPDIR/yt_body_v4" 2>/dev/null) &
(curl -4 -s --connect-timeout 2 --max-time 4 "http://ip-api.com/json/?fields=status,country,countryCode,regionName,city,isp,as,query,hosting" > "$TMPDIR/ip_api_v4" 2>/dev/null) &

# 3. IPv6 独立出口探测
(curl -6 -s --connect-timeout 2 --max-time 4 "https://www.cloudflare.com/cdn-cgi/trace" > "$TMPDIR/cf_trace_v6" 2>/dev/null) &
(curl -6 -sI --connect-timeout 2 --max-time 4 -A "$USER_AGENT" "https://www.google.com" > "$TMPDIR/g_head_v6" 2>/dev/null) &
(curl -6 -sL --connect-timeout 2 --max-time 5 -A "$USER_AGENT" "https://www.youtube.com/premium" > "$TMPDIR/yt_body_v6" 2>/dev/null) &

# 4. 主流流媒体与 AI 解锁探测
(curl -s --connect-timeout 2 --max-time 4 "https://api.openai.com/v1/models" > "$TMPDIR/oai_resp" 2>/dev/null) &
(curl -s -o /dev/null -w "%{http_code}" --connect-timeout 2 --max-time 4 "https://www.netflix.com/title/81280792" > "$TMPDIR/nf_res" 2>/dev/null) &
(curl -s -o /dev/null -w "%{http_code}" --connect-timeout 2 --max-time 4 "https://www.netflix.com/title/80018499" > "$TMPDIR/nf_orig" 2>/dev/null) &
(curl -s -o /dev/null -w "%{http_code}" --connect-timeout 2 --max-time 4 "https://www.disneyplus.com" > "$TMPDIR/dp_res" 2>/dev/null) &

# 等待所有后台网络探测完成
wait

# 解析默认出口与倾向
DEF_TRACE=$(cat "$TMPDIR/cf_trace_def" 2>/dev/null)
DEF_IP=$(echo "$DEF_TRACE" | grep "^ip=" | cut -d= -f2)
DEFAULT_STACK="ipv4"
case "$DEF_IP" in
    *:*) DEFAULT_STACK="ipv6" ;;
    *)   DEFAULT_STACK="ipv4" ;;
esac

# 解析本地网卡（仅保留真实出口可达的物理/上行网卡；
# docker 网桥、veth、libvirt 等虚拟接口不可能是公网出口，列出只会误导）
LOCAL_IFACES=$(ip -o link show 2>/dev/null | awk -F': ' '{print $2}' | grep -vE '^(lo|docker[0-9]*|br-[0-9a-f]+|veth.*|virbr[0-9]*|vnet[0-9]*|podman[0-9]*|cni.*|cali.*|flannel.*|kube-ipvs.*|lxdbr[0-9]*|dummy.*)$' | tr '\n' ',' | sed 's/,$//')
[ -z "$LOCAL_IFACES" ] && LOCAL_IFACES=$(ifconfig 2>/dev/null | grep '^[a-zA-Z0-9]' | awk '{print $1}' | tr -d ':' | grep -vE '^(lo|docker[0-9]*|br-[0-9a-f]+|veth.*|virbr[0-9]*|vnet[0-9]*|podman[0-9]*)' | tr '\n' ',' | sed 's/,$//')

# 解析 IPv4
CF_TRACE_V4=$(cat "$TMPDIR/cf_trace_v4" 2>/dev/null)
V4_IP=$(echo "$CF_TRACE_V4" | grep "^ip=" | cut -d= -f2)
V4_COLO=$(echo "$CF_TRACE_V4" | grep "^colo=" | cut -d= -f2)
V4_LOC=$(echo "$CF_TRACE_V4" | grep "^loc=" | cut -d= -f2)
V4_WARP=$(echo "$CF_TRACE_V4" | grep "^warp=" | cut -d= -f2)
[ -z "$V4_WARP" ] && V4_WARP="off"

G_HEAD_V4=$(cat "$TMPDIR/g_head_v4" 2>/dev/null)
V4_G_LOC=$(echo "$G_HEAD_V4" | grep -i "^location:" | awk '{print $2}' | tr -d '\r\n')

YT_BODY_V4=$(cat "$TMPDIR/yt_body_v4" 2>/dev/null)
V4_YT_GL=$(echo "$YT_BODY_V4" | grep -oE '("INNERTUBE_CONTEXT_GL":"[A-Z]{2}"|"countryCode":"[A-Z]{2}"|"GL":"[A-Z]{2}")' | head -n 1 | cut -d'"' -f4)
V4_YT_NOT_AVAIL=0
if echo "$YT_BODY_V4" | grep -qE -i "not available in your country|在您所在的国家/地区尚未推出"; then
    V4_YT_NOT_AVAIL=1
fi

IP_API_RAW=$(cat "$TMPDIR/ip_api_v4" 2>/dev/null)

# 解析 IPv6
CF_TRACE_V6=$(cat "$TMPDIR/cf_trace_v6" 2>/dev/null)
V6_IP=$(echo "$CF_TRACE_V6" | grep "^ip=" | cut -d= -f2)
V6_COLO=$(echo "$CF_TRACE_V6" | grep "^colo=" | cut -d= -f2)
V6_LOC=$(echo "$CF_TRACE_V6" | grep "^loc=" | cut -d= -f2)

G_HEAD_V6=$(cat "$TMPDIR/g_head_v6" 2>/dev/null)
V6_G_LOC=$(echo "$G_HEAD_V6" | grep -i "^location:" | awk '{print $2}' | tr -d '\r\n')

YT_BODY_V6=$(cat "$TMPDIR/yt_body_v6" 2>/dev/null)
V6_YT_GL=$(echo "$YT_BODY_V6" | grep -oE '("INNERTUBE_CONTEXT_GL":"[A-Z]{2}"|"countryCode":"[A-Z]{2}"|"GL":"[A-Z]{2}")' | head -n 1 | cut -d'"' -f4)
V6_YT_NOT_AVAIL=0
if echo "$YT_BODY_V6" | grep -qE -i "not available in your country|在您所在的国家/地区尚未推出"; then
    V6_YT_NOT_AVAIL=1
fi

# 解析流媒体与 AI
OAI_RESP=$(cat "$TMPDIR/oai_resp" 2>/dev/null)
OAI_UNSUPPORTED=0
OAI_AUTH_ERR=0
if echo "$OAI_RESP" | grep -qE "unsupported_country|Country, region, or territory not supported"; then
    OAI_UNSUPPORTED=1
elif echo "$OAI_RESP" | grep -qE "invalid_request_error|You didn't provide an API key"; then
    OAI_AUTH_ERR=1
fi

NF_RES=$(cat "$TMPDIR/nf_res" 2>/dev/null)
NF_ORIG=$(cat "$TMPDIR/nf_orig" 2>/dev/null)
DP_RES=$(cat "$TMPDIR/dp_res" 2>/dev/null)

# 清理临时目录
rm -rf "$TMPDIR" 2>/dev/null

echo "===BEGIN_RESULT==="
echo "DEFAULT_STACK=$DEFAULT_STACK"
echo "LOCAL_IFACES=$LOCAL_IFACES"
echo "V4_IP=$V4_IP"
echo "V4_COLO=$V4_COLO"
echo "V4_LOC=$V4_LOC"
echo "V4_WARP=$V4_WARP"
echo "V4_G_LOC=$V4_G_LOC"
echo "V4_YT_GL=$V4_YT_GL"
echo "V4_YT_NOT_AVAIL=$V4_YT_NOT_AVAIL"
echo "V6_IP=$V6_IP"
echo "V6_COLO=$V6_COLO"
echo "V6_LOC=$V6_LOC"
echo "V6_G_LOC=$V6_G_LOC"
echo "V6_YT_GL=$V6_YT_GL"
echo "V6_YT_NOT_AVAIL=$V6_YT_NOT_AVAIL"
echo "CF_IP=${DEF_IP:-$V4_IP}"
echo "CF_COLO=${V4_COLO:-$V6_COLO}"
echo "CF_LOC=${V4_LOC:-$V6_LOC}"
echo "CF_WARP=$V4_WARP"
echo "G_LOC=${V4_G_LOC:-$V6_G_LOC}"
echo "YT_GL=${V4_YT_GL:-$V6_YT_GL}"
echo "YT_NOT_AVAIL=$V4_YT_NOT_AVAIL"
echo "OAI_UNSUPPORTED=$OAI_UNSUPPORTED"
echo "OAI_AUTH_ERR=$OAI_AUTH_ERR"
echo "NF_RES=$NF_RES"
echo "NF_ORIG=$NF_ORIG"
echo "DP_RES=$DP_RES"
echo "IP_API_RAW=$IP_API_RAW"
echo "===END_RESULT==="
`

// RunTest executes the remote quality script via the provided runner or fallback SSH
func (t *IPQualityTester) RunTest(ctx context.Context, server *model.Server, rawCredential string, runner func(script string) (string, error)) (*model.IPQualityResult, error) {
	startTime := time.Now()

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

	stdout, err := execRunner(qualityTestScript)
	if err != nil {
		return nil, fmt.Errorf("执行 IP 质量测试脚本失败: %w", err)
	}

	res := t.parseOutput(stdout, server)
	res.DurationMs = time.Since(startTime).Milliseconds()
	res.TestedAt = time.Now()
	return res, nil
}

type ipAPIData struct {
	Status      string `json:"status"`
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
	RegionName  string `json:"regionName"`
	City        string `json:"city"`
	ISP         string `json:"isp"`
	AS          string `json:"as"`
	Query       string `json:"query"`
	Hosting     bool   `json:"hosting"`
}

func (t *IPQualityTester) parseOutput(stdout string, server *model.Server) *model.IPQualityResult {
	res := &model.IPQualityResult{
		ServerID:   server.ID,
		ServerName: server.Name,
		PublicIP:   server.Host,
		CFWarp:     "off",
	}

	// Extract lines between ===BEGIN_RESULT=== and ===END_RESULT===
	lines := strings.Split(stdout, "\n")
	inResult := false
	kvMap := make(map[string]string)

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "===BEGIN_RESULT===" {
			inResult = true
			continue
		}
		if line == "===END_RESULT===" {
			break
		}
		if inResult && strings.Contains(line, "=") {
			parts := strings.SplitN(line, "=", 2)
			kvMap[parts[0]] = parts[1]
		}
	}

	defaultStack := kvMap["DEFAULT_STACK"]
	localIfaces := kvMap["LOCAL_IFACES"]

	v4IP := kvMap["V4_IP"]
	v4Colo := kvMap["V4_COLO"]
	v4Loc := kvMap["V4_LOC"]
	v4Warp := kvMap["V4_WARP"]
	v4GLoc := kvMap["V4_G_LOC"]
	v4YtGL := kvMap["V4_YT_GL"]
	v4YtNotAvail := kvMap["V4_YT_NOT_AVAIL"] == "1"

	v6IP := kvMap["V6_IP"]
	v6Colo := kvMap["V6_COLO"]
	v6Loc := kvMap["V6_LOC"]
	v6GLoc := kvMap["V6_G_LOC"]
	v6YtGL := kvMap["V6_YT_GL"]
	v6YtNotAvail := kvMap["V6_YT_NOT_AVAIL"] == "1"

	// 兼容旧单栈或未分栈输出
	cfIP := kvMap["CF_IP"]
	if v4IP == "" && cfIP != "" && !strings.Contains(cfIP, ":") {
		v4IP = cfIP
	}
	if v6IP == "" && cfIP != "" && strings.Contains(cfIP, ":") {
		v6IP = cfIP
	}
	if v4GLoc == "" && v6GLoc == "" {
		gLoc := kvMap["G_LOC"]
		if v4IP != "" || v6IP == "" {
			v4GLoc = gLoc
		} else {
			v6GLoc = gLoc
		}
	}
	if v4YtGL == "" && v6YtGL == "" {
		ytGL := kvMap["YT_GL"]
		if v4IP != "" || v6IP == "" {
			v4YtGL = ytGL
			if kvMap["YT_NOT_AVAIL"] == "1" {
				v4YtNotAvail = true
			}
		} else {
			v6YtGL = ytGL
			if kvMap["YT_NOT_AVAIL"] == "1" {
				v6YtNotAvail = true
			}
		}
	}

	cfColo := kvMap["CF_COLO"]
	if cfColo == "" {
		if v4Colo != "" {
			cfColo = v4Colo
		} else {
			cfColo = v6Colo
		}
	}
	cfWarp := kvMap["CF_WARP"]
	if cfWarp == "" {
		cfWarp = v4Warp
	}
	oaiUnsupported := kvMap["OAI_UNSUPPORTED"] == "1"
	oaiAuthErr := kvMap["OAI_AUTH_ERR"] == "1"
	nfRes := kvMap["NF_RES"]
	nfOrig := kvMap["NF_ORIG"]
	dpRes := kvMap["DP_RES"]
	ipAPIRaw := kvMap["IP_API_RAW"]

	// 1. IP and Geolocation
	var apiData ipAPIData
	if ipAPIRaw != "" {
		_ = json.Unmarshal([]byte(ipAPIRaw), &apiData)
	}

	res.Country = apiData.Country
	res.CountryCode = apiData.CountryCode
	res.RegionName = apiData.RegionName
	res.City = apiData.City
	res.ISP = apiData.ISP
	res.ASN = apiData.AS
	res.CFColo = cfColo
	if cfWarp != "" {
		res.CFWarp = cfWarp
	}

	if apiData.Hosting {
		res.IPType = "数据中心机房 (Datacenter)"
	} else if apiData.CountryCode != "" {
		res.IPType = "原生住宅宽带 (Residential)"
	} else {
		res.IPType = "标准网络 (Standard)"
	}

	hasV4 := v4IP != ""
	hasV6 := v6IP != ""

	if defaultStack == "" {
		if hasV6 && !hasV4 {
			defaultStack = "ipv6"
		} else {
			defaultStack = "ipv4"
		}
	}
	res.DefaultStack = defaultStack
	res.NetworkInterfaces = localIfaces

	// 设置公网 IP
	if defaultStack == "ipv6" && hasV6 {
		res.PublicIP = v6IP
	} else if hasV4 {
		res.PublicIP = v4IP
	} else if hasV6 {
		res.PublicIP = v6IP
	} else if apiData.Query != "" {
		res.PublicIP = apiData.Query
	}

	// 2. 双栈出口判定 (IPv4 与 IPv6 独立评判)
	res.HasIPv4 = hasV4
	res.IPv4 = v4IP
	v4Region := v4YtGL
	if v4Region == "" {
		v4Region = v4Loc
	}
	if v4Region == "" {
		v4Region = res.CountryCode
	}
	res.IPv4GoogleRegion = v4Region
	res.IPv4YouTubeRegion = v4YtGL
	res.IPv4YouTubePremium = !v4YtNotAvail

	isCNByYTV4 := strings.ToUpper(v4YtGL) == "CN"
	isCNByLocV4 := strings.Contains(strings.ToLower(v4GLoc), "google.cn") || (strings.Contains(strings.ToLower(v4GLoc), "google.com.hk") && res.CountryCode != "HK")

	var v4Songzhong bool
	var v4Reason string
	if hasV4 {
		if isCNByYTV4 || (v4YtNotAvail && res.CountryCode != "" && res.CountryCode != "CN") {
			v4Songzhong = true
			if isCNByYTV4 {
				v4Reason = "IPv4 YouTube 服务识别地区为中国大陆 (Region: CN)，Premium 无法购买"
			} else {
				v4Reason = "IPv4 YouTube 提示所在地区不支持 Premium，已被 Google 判定为受限中国区"
			}
			res.IPv4GoogleRegion = "CN"
		} else if isCNByLocV4 && res.CountryCode != "HK" {
			v4Songzhong = true
			v4Reason = fmt.Sprintf("IPv4 访问 Google 重定向至 %s，与主机所在物理国家 (%s) 不符", v4GLoc, res.CountryCode)
			res.IPv4GoogleRegion = "CN"
		} else {
			v4Songzhong = false
			if v4YtGL != "" {
				v4Reason = fmt.Sprintf("IPv4 出口未送中，Google 与 YouTube 识别正常 (%s)", v4Region)
			} else {
				// YouTube 区域未获取时不可断言"识别正常"，如实说明数据缺失
				v4Reason = fmt.Sprintf("IPv4 出口未送中（Google 识别: %s；YouTube 区域未获取，不参与判定）", v4Region)
			}
		}
	} else {
		v4Reason = "未检测到公网 IPv4 出口"
	}
	res.IPv4IsSongzhong = v4Songzhong
	res.IPv4SongzhongReason = v4Reason

	// IPv6 判定
	res.HasIPv6 = hasV6
	res.IPv6 = v6IP
	v6Region := v6YtGL
	if v6Region == "" {
		v6Region = v6Loc
	}
	if v6Region == "" {
		v6Region = res.CountryCode
	}
	res.IPv6GoogleRegion = v6Region
	res.IPv6YouTubeRegion = v6YtGL
	res.IPv6YouTubePremium = !v6YtNotAvail

	isCNByYTV6 := strings.ToUpper(v6YtGL) == "CN"
	isCNByLocV6 := strings.Contains(strings.ToLower(v6GLoc), "google.cn") || (strings.Contains(strings.ToLower(v6GLoc), "google.com.hk") && res.CountryCode != "HK")

	var v6Songzhong bool
	var v6Reason string
	if hasV6 {
		if isCNByYTV6 || (v6YtNotAvail && res.CountryCode != "" && res.CountryCode != "CN") {
			v6Songzhong = true
			if isCNByYTV6 {
				v6Reason = "IPv6 YouTube 服务识别地区为中国大陆 (Region: CN)，Premium 无法购买"
			} else {
				v6Reason = "IPv6 YouTube 提示所在地区不支持 Premium，已被 Google 判定为受限中国区"
			}
			res.IPv6GoogleRegion = "CN"
		} else if isCNByLocV6 && res.CountryCode != "HK" {
			v6Songzhong = true
			v6Reason = fmt.Sprintf("IPv6 访问 Google 重定向至 %s，与主机所在物理国家 (%s) 不符", v6GLoc, res.CountryCode)
			res.IPv6GoogleRegion = "CN"
		} else {
			v6Songzhong = false
			if v6YtGL != "" {
				v6Reason = fmt.Sprintf("IPv6 出口未送中，Google 与 YouTube 识别正常 (%s)", v6Region)
			} else {
				// YouTube 区域未获取时不可断言"识别正常"，如实说明数据缺失
				v6Reason = fmt.Sprintf("IPv6 出口未送中（Google 识别: %s；YouTube 区域未获取，不参与判定）", v6Region)
			}
		}
	} else {
		v6Reason = "未检测到公网 IPv6 出口或网络未分配 IPv6"
	}
	res.IPv6IsSongzhong = v6Songzhong
	res.IPv6SongzhongReason = v6Reason

	// 3. Google & 送中综合判定 (结合双网卡/双栈出口与默认优先级)
	if hasV4 && hasV6 {
		// 双网卡/双栈环境
		if v4Songzhong && v6Songzhong {
			res.IsSongzhong = true
			res.SongzhongReason = fmt.Sprintf("双网卡/双栈均已送中：IPv4 与 IPv6 出口均被 Google 识别为中国大陆 (优先出口: %s)", strings.ToUpper(defaultStack))
			res.GoogleRegion = "CN"
			res.YouTubeRegion = "CN"
			res.YouTubePremium = false
		} else if !v4Songzhong && v6Songzhong {
			res.IsSongzhong = true
			if defaultStack == "ipv6" {
				res.SongzhongReason = fmt.Sprintf("双网卡/双栈检测：系统默认优先走 IPv6 出口，但 IPv6 已送中 (识别为 CN)！实际出站流量将被重定向 (IPv4 正常: %s)", v4Region)
				res.GoogleRegion = "CN"
				res.YouTubeRegion = "CN"
				res.YouTubePremium = false
			} else {
				res.SongzhongReason = fmt.Sprintf("双网卡/双栈检测：IPv6 出口已送中 (识别为 CN)，IPv4 正常 (%s)。若代理客户端启用 IPv6 将被重定向", v4Region)
				res.GoogleRegion = v4Region
				res.YouTubeRegion = v4YtGL
				res.YouTubePremium = !v4YtNotAvail
			}
		} else if v4Songzhong && !v6Songzhong {
			res.IsSongzhong = true
			if defaultStack == "ipv4" {
				res.SongzhongReason = fmt.Sprintf("双网卡/双栈检测：系统默认优先走 IPv4 出口，但 IPv4 已送中 (识别为 CN)！实际流量将受影响 (IPv6 正常: %s)", v6Region)
				res.GoogleRegion = "CN"
				res.YouTubeRegion = "CN"
				res.YouTubePremium = false
			} else {
				res.SongzhongReason = fmt.Sprintf("双网卡/双栈检测：IPv4 出口已送中 (识别为 CN)，IPv6 正常 (%s)。仅 IPv4 访问受影响", v6Region)
				res.GoogleRegion = v6Region
				res.YouTubeRegion = v6YtGL
				res.YouTubePremium = !v6YtNotAvail
			}
		} else {
			res.IsSongzhong = false
			res.SongzhongReason = fmt.Sprintf("双网卡/双栈出口均正常，未被送中 (默认优先: %s, IPv4: %s, IPv6: %s)", strings.ToUpper(defaultStack), v4Region, v6Region)
			if defaultStack == "ipv6" {
				res.GoogleRegion = v6Region
				res.YouTubeRegion = v6YtGL
				res.YouTubePremium = !v6YtNotAvail
			} else {
				res.GoogleRegion = v4Region
				res.YouTubeRegion = v4YtGL
				res.YouTubePremium = !v4YtNotAvail
			}
		}
	} else if hasV4 && !hasV6 {
		// 单栈 IPv4
		res.IsSongzhong = v4Songzhong
		if v4Songzhong {
			res.SongzhongReason = fmt.Sprintf("单网卡/单栈 IPv4 检测：已被 Google 判定为送中 (%s)", v4Reason)
			res.GoogleRegion = "CN"
			res.YouTubeRegion = "CN"
			res.YouTubePremium = false
		} else {
			res.SongzhongReason = fmt.Sprintf("单网卡/单栈 IPv4 检测正常，未被 Google 标记为送中 (IPv4: %s)", v4Region)
			res.GoogleRegion = v4Region
			res.YouTubeRegion = v4YtGL
			res.YouTubePremium = !v4YtNotAvail
		}
	} else if !hasV4 && hasV6 {
		// 单栈 IPv6
		res.IsSongzhong = v6Songzhong
		if v6Songzhong {
			res.SongzhongReason = fmt.Sprintf("单网卡/单栈 IPv6 检测：已被 Google 判定为送中 (%s)", v6Reason)
			res.GoogleRegion = "CN"
			res.YouTubeRegion = "CN"
			res.YouTubePremium = false
		} else {
			res.SongzhongReason = fmt.Sprintf("单网卡/单栈 IPv6 检测正常，未被 Google 标记为送中 (IPv6: %s)", v6Region)
			res.GoogleRegion = v6Region
			res.YouTubeRegion = v6YtGL
			res.YouTubePremium = !v6YtNotAvail
		}
	} else {
		// 探针完全未拿到 IP
		res.IsSongzhong = false
		res.SongzhongReason = "未检测到活跃公网 IP 出口，无法完成送中判定"
		res.GoogleRegion = res.CountryCode
		res.YouTubePremium = false
	}
	if res.YouTubeRegion == "" {
		res.YouTubeRegion = res.GoogleRegion
	}

	// 3. AI: OpenAI / ChatGPT
	if oaiUnsupported {
		res.OpenAIStatus = "地区不支持 (Unsupported Region)"
	} else if oaiAuthErr {
		res.OpenAIStatus = "原生支持 (Unlocked)"
	} else {
		res.OpenAIStatus = "受限或阻断 (Blocked)"
	}

	// 4. Streaming: Netflix
	if nfRes == "200" || nfRes == "301" || nfRes == "302" {
		res.NetflixStatus = "完整解锁 (Full Native)"
	} else if nfOrig == "200" || nfOrig == "301" || nfOrig == "302" {
		res.NetflixStatus = "仅自制剧 (Originals Only)"
	} else {
		res.NetflixStatus = "不支持或阻断 (Banned)"
	}

	// 5. Streaming: Disney+
	if dpRes == "200" || dpRes == "301" || dpRes == "302" {
		res.DisneyStatus = "支持解锁 (Unlocked)"
	} else {
		res.DisneyStatus = "不支持或阻断 (Blocked)"
	}

	return res
}
