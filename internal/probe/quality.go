package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"qy-xray/internal/model"
	"qy-xray/internal/ssh"
)

// IPQualityTester orchestrates remote IP quality, Songzhong, and unlock tests
type IPQualityTester struct{}

func NewIPQualityTester() *IPQualityTester {
	return &IPQualityTester{}
}

const qualityTestScript = `#!/bin/sh
export LC_ALL=C

TMPDIR=$(mktemp -d 2>/dev/null || mktemp -d -t 'qy_qtest' 2>/dev/null || (mkdir -p /tmp/qy_qtest_$$ && echo /tmp/qy_qtest_$$))

# Run all network probes concurrently in background subshells
(curl -s --connect-timeout 2 --max-time 4 "https://www.cloudflare.com/cdn-cgi/trace" > "$TMPDIR/cf_trace" 2>/dev/null) &
(curl -s --connect-timeout 2 --max-time 4 "http://ip-api.com/json/?fields=status,country,countryCode,regionName,city,isp,as,query,hosting" > "$TMPDIR/ip_api" 2>/dev/null) &
(curl -sI --connect-timeout 2 --max-time 4 -A "Mozilla/5.0 (Windows NT 10.0; Win64; x64)" "https://www.google.com" > "$TMPDIR/g_head" 2>/dev/null) &
(curl -sL --connect-timeout 2 --max-time 5 -A "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36" "https://www.youtube.com/premium" > "$TMPDIR/yt_body" 2>/dev/null) &
(curl -s --connect-timeout 2 --max-time 4 "https://api.openai.com/v1/models" > "$TMPDIR/oai_resp" 2>/dev/null) &
(curl -s -o /dev/null -w "%{http_code}" --connect-timeout 2 --max-time 4 "https://www.netflix.com/title/81280792" > "$TMPDIR/nf_res" 2>/dev/null) &
(curl -s -o /dev/null -w "%{http_code}" --connect-timeout 2 --max-time 4 "https://www.netflix.com/title/80018499" > "$TMPDIR/nf_orig" 2>/dev/null) &
(curl -s -o /dev/null -w "%{http_code}" --connect-timeout 2 --max-time 4 "https://www.disneyplus.com" > "$TMPDIR/dp_res" 2>/dev/null) &

# Wait for all background probes to finish
wait

# Parse Cloudflare Trace
CF_TRACE=$(cat "$TMPDIR/cf_trace" 2>/dev/null)
CF_IP=$(echo "$CF_TRACE" | grep "^ip=" | cut -d= -f2)
CF_COLO=$(echo "$CF_TRACE" | grep "^colo=" | cut -d= -f2)
CF_LOC=$(echo "$CF_TRACE" | grep "^loc=" | cut -d= -f2)
CF_WARP=$(echo "$CF_TRACE" | grep "^warp=" | cut -d= -f2)
[ -z "$CF_WARP" ] && CF_WARP="off"

# Parse IP-API
IP_API_RAW=$(cat "$TMPDIR/ip_api" 2>/dev/null)

# Parse Google Location
G_HEAD=$(cat "$TMPDIR/g_head" 2>/dev/null)
G_LOC=$(echo "$G_HEAD" | grep -i "^location:" | awk '{print $2}' | tr -d '\r\n')

# Parse YouTube
YT_BODY=$(cat "$TMPDIR/yt_body" 2>/dev/null)
YT_GL=$(echo "$YT_BODY" | grep -oE '("INNERTUBE_CONTEXT_GL":"[A-Z]{2}"|"countryCode":"[A-Z]{2}"|"GL":"[A-Z]{2}")' | head -n 1 | cut -d'"' -f4)
YT_NOT_AVAIL=0
if echo "$YT_BODY" | grep -qE -i "not available in your country|在您所在的国家/地区尚未推出"; then
    YT_NOT_AVAIL=1
fi

# Parse OpenAI
OAI_RESP=$(cat "$TMPDIR/oai_resp" 2>/dev/null)
OAI_UNSUPPORTED=0
OAI_AUTH_ERR=0
if echo "$OAI_RESP" | grep -qE "unsupported_country|Country, region, or territory not supported"; then
    OAI_UNSUPPORTED=1
elif echo "$OAI_RESP" | grep -qE "invalid_request_error|You didn't provide an API key"; then
    OAI_AUTH_ERR=1
fi

# Parse Streaming Codes
NF_RES=$(cat "$TMPDIR/nf_res" 2>/dev/null)
NF_ORIG=$(cat "$TMPDIR/nf_orig" 2>/dev/null)
DP_RES=$(cat "$TMPDIR/dp_res" 2>/dev/null)

# Clean up tempdir
rm -rf "$TMPDIR" 2>/dev/null

echo "===BEGIN_RESULT==="
echo "CF_IP=$CF_IP"
echo "CF_COLO=$CF_COLO"
echo "CF_LOC=$CF_LOC"
echo "CF_WARP=$CF_WARP"
echo "G_LOC=$G_LOC"
echo "YT_GL=$YT_GL"
echo "YT_NOT_AVAIL=$YT_NOT_AVAIL"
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

	cfIP := kvMap["CF_IP"]
	cfColo := kvMap["CF_COLO"]
	cfLoc := kvMap["CF_LOC"]
	cfWarp := kvMap["CF_WARP"]
	gLoc := kvMap["G_LOC"]
	ytGL := kvMap["YT_GL"]
	ytNotAvail := kvMap["YT_NOT_AVAIL"] == "1"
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

	if cfIP != "" {
		res.PublicIP = cfIP
	} else if apiData.Query != "" {
		res.PublicIP = apiData.Query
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

	// 2. Google & 送中判定 (Songzhong detection)
	res.YouTubeRegion = ytGL
	if res.YouTubeRegion == "" {
		res.YouTubeRegion = cfLoc
	}

	// Check if YouTube indicates China (CN) or blocked in mainland
	isCNByYT := strings.ToUpper(ytGL) == "CN"
	isCNByLoc := strings.Contains(strings.ToLower(gLoc), "google.cn") || strings.Contains(strings.ToLower(gLoc), "google.com.hk") && res.CountryCode != "HK"

	if isCNByYT || (ytNotAvail && (res.CountryCode != "" && res.CountryCode != "CN")) {
		res.IsSongzhong = true
		if isCNByYT {
			res.SongzhongReason = "YouTube 服务识别地区为中国大陆 (Region: CN)，Premium 无法购买"
		} else {
			res.SongzhongReason = "YouTube 提示所在地区不支持 Premium 服务，IP 归属已被 Google 判定为受限中国区"
		}
		res.YouTubePremium = false
		res.GoogleRegion = "CN"
	} else if isCNByLoc && res.CountryCode != "HK" {
		res.IsSongzhong = true
		res.SongzhongReason = fmt.Sprintf("访问 Google 重定向至 %s，与主机所在物理国家 (%s) 不符", gLoc, res.CountryCode)
		res.YouTubePremium = !ytNotAvail
		res.GoogleRegion = "CN"
	} else {
		res.IsSongzhong = false
		res.SongzhongReason = "未被送中，Google 搜索与 YouTube 服务地区识别正常"
		res.YouTubePremium = !ytNotAvail
		if ytGL != "" {
			res.GoogleRegion = ytGL
		} else if cfLoc != "" {
			res.GoogleRegion = cfLoc
		} else {
			res.GoogleRegion = res.CountryCode
		}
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
