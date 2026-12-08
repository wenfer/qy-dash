package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/ssh"
)

const checkLocationShieldScript = `#!/bin/sh
if ! command -v iptables >/dev/null 2>&1; then
    echo "RESULT=UNSUPPORTED"
    exit 0
fi
if iptables -C OUTPUT -p tcp --dport 443 -m string --string "geolocation.googleapis.com" --algo bm -m comment --comment "QY_ANTI_SONGZHONG" -j REJECT --reject-with tcp-reset 2>/dev/null || \
   iptables -C OUTPUT -p tcp --dport 443 -m string --string "geolocation.googleapis.com" --algo bm -j REJECT --reject-with tcp-reset 2>/dev/null; then
    echo "RESULT=ENABLED"
else
    echo "RESULT=DISABLED"
fi
`

const enableLocationShieldScript = `#!/bin/sh
if ! command -v iptables >/dev/null 2>&1; then
    echo "RESULT=UNSUPPORTED"
    exit 1
fi

# 1. 尝试以带 comment 的形式插入 OUTPUT 链
if ! iptables -C OUTPUT -p tcp --dport 443 -m string --string "geolocation.googleapis.com" --algo bm -m comment --comment "QY_ANTI_SONGZHONG" -j REJECT --reject-with tcp-reset 2>/dev/null && \
   ! iptables -C OUTPUT -p tcp --dport 443 -m string --string "geolocation.googleapis.com" --algo bm -j REJECT --reject-with tcp-reset 2>/dev/null; then
    if ! iptables -I OUTPUT 1 -p tcp --dport 443 -m string --string "geolocation.googleapis.com" --algo bm -m comment --comment "QY_ANTI_SONGZHONG" -j REJECT --reject-with tcp-reset 2>/dev/null; then
        # 兼容部分不支持 -m comment 的老旧或裁剪内核
        iptables -I OUTPUT 1 -p tcp --dport 443 -m string --string "geolocation.googleapis.com" --algo bm -j REJECT --reject-with tcp-reset 2>/dev/null || true
    fi
fi

# 2. 若存在 FORWARD 链，同步拦截转发流量与透明代理定位流量
if iptables -L FORWARD >/dev/null 2>&1; then
    if ! iptables -C FORWARD -p tcp --dport 443 -m string --string "geolocation.googleapis.com" --algo bm -j REJECT --reject-with tcp-reset 2>/dev/null; then
        iptables -I FORWARD 1 -p tcp --dport 443 -m string --string "geolocation.googleapis.com" --algo bm -j REJECT --reject-with tcp-reset 2>/dev/null || true
    fi
fi

# 3. 若存在 ip6tables，同步阻断 IPv6 定位流量
if command -v ip6tables >/dev/null 2>&1; then
    if ! ip6tables -C OUTPUT -p tcp --dport 443 -m string --string "geolocation.googleapis.com" --algo bm -j REJECT --reject-with tcp-reset 2>/dev/null; then
        ip6tables -I OUTPUT 1 -p tcp --dport 443 -m string --string "geolocation.googleapis.com" --algo bm -j REJECT --reject-with tcp-reset 2>/dev/null || true
    fi
fi

echo "RESULT=ENABLED"
`

const disableLocationShieldScript = `#!/bin/sh
if command -v iptables >/dev/null 2>&1; then
    while iptables -D OUTPUT -p tcp --dport 443 -m string --string "geolocation.googleapis.com" --algo bm -m comment --comment "QY_ANTI_SONGZHONG" -j REJECT --reject-with tcp-reset 2>/dev/null; do :; done
    while iptables -D OUTPUT -p tcp --dport 443 -m string --string "geolocation.googleapis.com" --algo bm -j REJECT --reject-with tcp-reset 2>/dev/null; do :; done
    if iptables -L FORWARD >/dev/null 2>&1; then
        while iptables -D FORWARD -p tcp --dport 443 -m string --string "geolocation.googleapis.com" --algo bm -j REJECT --reject-with tcp-reset 2>/dev/null; do :; done
    fi
fi
if command -v ip6tables >/dev/null 2>&1; then
    while ip6tables -D OUTPUT -p tcp --dport 443 -m string --string "geolocation.googleapis.com" --algo bm -j REJECT --reject-with tcp-reset 2>/dev/null; do :; done
fi
echo "RESULT=DISABLED"
`

const songzhongInjectScriptTpl = `#!/bin/sh
export LC_ALL=C
TARGET_CC="%s"
[ -z "$TARGET_CC" ] && TARGET_CC="US"

case "$TARGET_CC" in
    JP) G_HOST="www.google.co.jp"; LANG="ja-JP,ja;q=0.9,en;q=0.8"; QUERY="tokyo+weather" ;;
    HK) G_HOST="www.google.com.hk"; LANG="zh-HK,zh;q=0.9,en;q=0.8"; QUERY="hong+kong+weather" ;;
    TW) G_HOST="www.google.com.tw"; LANG="zh-TW,zh;q=0.9,en;q=0.8"; QUERY="taiwan+weather" ;;
    SG) G_HOST="www.google.com.sg"; LANG="en-SG,en;q=0.9"; QUERY="singapore+weather" ;;
    GB|UK) G_HOST="www.google.co.uk"; LANG="en-GB,en;q=0.9"; QUERY="london+weather" ;;
    DE) G_HOST="www.google.de"; LANG="de-DE,de;q=0.9,en;q=0.8"; QUERY="berlin+wetter" ;;
    *)  G_HOST="www.google.com"; LANG="en-US,en;q=0.9"; QUERY="los+angeles+weather" ;;
esac

USER_AGENT="Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36"

# 1. 本地化搜索请求 (IPv4 与 IPv6 双栈分别请求)
CODE1_V4=$(curl -4 -s -o /dev/null -w "%%{http_code}" --connect-timeout 4 --max-time 8 \
    -A "$USER_AGENT" -H "Accept-Language: $LANG" \
    "https://$G_HOST/search?q=$QUERY&hl=$TARGET_CC" 2>/dev/null || echo "000")
CODE1_V6=$(curl -6 -s -o /dev/null -w "%%{http_code}" --connect-timeout 4 --max-time 8 \
    -A "$USER_AGENT" -H "Accept-Language: $LANG" \
    "https://$G_HOST/search?q=$QUERY&hl=$TARGET_CC" 2>/dev/null || echo "000")

# 2. NCR 请求 (IPv4 与 IPv6 双栈分别请求)
CODE2_V4=$(curl -4 -s -o /dev/null -w "%%{http_code}" --connect-timeout 4 --max-time 8 \
    -A "$USER_AGENT" -H "Accept-Language: $LANG" \
    "https://www.google.com/ncr" 2>/dev/null || echo "000")
CODE2_V6=$(curl -6 -s -o /dev/null -w "%%{http_code}" --connect-timeout 4 --max-time 8 \
    -A "$USER_AGENT" -H "Accept-Language: $LANG" \
    "https://www.google.com/ncr" 2>/dev/null || echo "000")

# 3. 探测当前 Google 重定向位置与 YouTube 区域 (IPv4 与 IPv6)
CUR_LOC_V4=$(curl -4 -sI --connect-timeout 4 --max-time 6 -A "$USER_AGENT" "https://www.google.com" 2>/dev/null | grep -i "^location:" | awk '{print $2}' | tr -d '\r\n')
CUR_LOC_V6=$(curl -6 -sI --connect-timeout 4 --max-time 6 -A "$USER_AGENT" "https://www.google.com" 2>/dev/null | grep -i "^location:" | awk '{print $2}' | tr -d '\r\n')

YT_BODY_V4=$(curl -4 -sL --connect-timeout 4 --max-time 8 -A "$USER_AGENT" "https://www.youtube.com/premium" 2>/dev/null)
YT_GL_V4=$(echo "$YT_BODY_V4" | grep -oE '("INNERTUBE_CONTEXT_GL":"[A-Z]{2}"|"countryCode":"[A-Z]{2}"|"GL":"[A-Z]{2}")' | head -n 1 | cut -d'"' -f4)

YT_BODY_V6=$(curl -6 -sL --connect-timeout 4 --max-time 8 -A "$USER_AGENT" "https://www.youtube.com/premium" 2>/dev/null)
YT_GL_V6=$(echo "$YT_BODY_V6" | grep -oE '("INNERTUBE_CONTEXT_GL":"[A-Z]{2}"|"countryCode":"[A-Z]{2}"|"GL":"[A-Z]{2}")' | head -n 1 | cut -d'"' -f4)

CUR_LOC="${CUR_LOC_V4:-$CUR_LOC_V6}"
YT_GL="${YT_GL_V4:-$YT_GL_V6}"

echo "===INJECT_RESULT==="
echo "TARGET_CC=$TARGET_CC"
echo "SEARCH_CODE_V4=$CODE1_V4"
echo "SEARCH_CODE_V6=$CODE1_V6"
echo "SEARCH_CODE=${CODE1_V4:-$CODE1_V6}"
echo "NCR_CODE_V4=$CODE2_V4"
echo "NCR_CODE_V6=$CODE2_V6"
echo "NCR_CODE=${CODE2_V4:-$CODE2_V6}"
echo "CUR_LOC_V4=$CUR_LOC_V4"
echo "CUR_LOC_V6=$CUR_LOC_V6"
echo "CUR_LOC=$CUR_LOC"
echo "YT_GL_V4=$YT_GL_V4"
echo "YT_GL_V6=$YT_GL_V6"
echo "YT_GL=$YT_GL"
echo "===END_INJECT==="
`

// getHostRunner returns a script runner function and a cleanup function
func (s *Server) getHostRunner(ctx context.Context, srv *model.Server) (func(cmd string) (string, error), func(), error) {
	agentRunner, rawCred, err := s.getRunnerAndCred(ctx, srv)
	if err != nil {
		return nil, nil, err
	}
	if agentRunner != nil {
		return agentRunner, func() {}, nil
	}
	if rawCred != "" {
		client, dialErr := ssh.DialContext(ctx, srv, rawCred, 10*time.Second)
		if dialErr != nil {
			return nil, nil, fmt.Errorf("SSH 连接失败: %w", dialErr)
		}
		runner := func(cmd string) (string, error) {
			out, _, err := client.RunContext(ctx, cmd)
			return out, err
		}
		return runner, func() { client.Close() }, nil
	}
	return nil, nil, fmt.Errorf("目标主机未在线且未配置 SSH 登录凭据")
}

// handleLocationShield handles GET & POST /api/v1/servers/:id/location-shield
func (s *Server) handleLocationShield(w http.ResponseWriter, r *http.Request, serverID string) {
	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "目标服务器不存在")
		return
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
		out, runErr := runner(checkLocationShieldScript)
		if runErr != nil {
			s.writeError(w, http.StatusInternalServerError, "检查防送中熔断规则失败: "+runErr.Error())
			return
		}

		enabled := strings.Contains(out, "RESULT=ENABLED")
		unsupported := strings.Contains(out, "RESULT=UNSUPPORTED")

		msg := "未开启防送中定位熔断"
		if enabled {
			msg = "防送中定位熔断已开启（保护中）"
		} else if unsupported {
			msg = "主机环境缺少 iptables，无法支持定位熔断"
		}

		s.writeJSON(w, http.StatusOK, map[string]any{
			"server_id":   serverID,
			"enabled":     enabled,
			"supported":   !unsupported,
			"message":     msg,
			"checked_at":  time.Now(),
		})

	case http.MethodPost:
		var req struct {
			Action string `json:"action"` // "enable" or "disable"
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "请求参数解析失败: "+err.Error())
			return
		}

		var script string
		if strings.ToLower(req.Action) == "disable" {
			script = disableLocationShieldScript
		} else {
			script = enableLocationShieldScript
		}

		out, runErr := runner(script)
		if runErr != nil {
			s.writeError(w, http.StatusInternalServerError, "配置防送中熔断规则失败: "+runErr.Error())
			return
		}

		enabled := strings.Contains(out, "RESULT=ENABLED")
		msg := "防送中定位熔断已开启，客户端无法向 Google 定位接口上报本地 Wi-Fi/基站信息"
		if !enabled {
			msg = "防送中定位熔断已关闭"
		}

		s.writeJSON(w, http.StatusOK, map[string]any{
			"server_id":  serverID,
			"enabled":    enabled,
			"supported":  !strings.Contains(out, "RESULT=UNSUPPORTED"),
			"message":    msg,
			"updated_at": time.Now(),
		})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// handleSongzhongInject handles POST /api/v1/servers/:id/songzhong-inject
func (s *Server) handleSongzhongInject(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "目标服务器不存在")
		return
	}

	var req struct {
		TargetCountry string `json:"target_country"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	targetCC := strings.ToUpper(strings.TrimSpace(req.TargetCountry))
	if targetCC == "" {
		targetCC = strings.ToUpper(strings.TrimSpace(srv.CountryCode))
	}
	if len(targetCC) != 2 || targetCC[0] < 'A' || targetCC[0] > 'Z' || targetCC[1] < 'A' || targetCC[1] > 'Z' || targetCC == "CN" {
		targetCC = "US"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	runner, cleanup, err := s.getHostRunner(ctx, srv)
	if err != nil {
		s.writeError(w, http.StatusBadGateway, "无法建立与主机的执行通道: "+err.Error())
		return
	}
	defer cleanup()

	script := fmt.Sprintf(songzhongInjectScriptTpl, targetCC)
	out, runErr := runner(script)
	if runErr != nil {
		s.writeError(w, http.StatusInternalServerError, "执行洗白注入任务失败: "+runErr.Error())
		return
	}

	kvMap := make(map[string]string)
	lines := strings.Split(out, "\n")
	inResult := false
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "===INJECT_RESULT===" {
			inResult = true
			continue
		}
		if l == "===END_INJECT===" {
			break
		}
		if inResult && strings.Contains(l, "=") {
			parts := strings.SplitN(l, "=", 2)
			kvMap[parts[0]] = parts[1]
		}
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"server_id":      serverID,
		"target_country": targetCC,
		"search_code":    kvMap["SEARCH_CODE"],
		"ncr_code":       kvMap["NCR_CODE"],
		"current_g_loc":  kvMap["CUR_LOC"],
		"current_yt_gl":  kvMap["YT_GL"],
		"message":        fmt.Sprintf("已向 Google 注入一轮 %s 本地化流量与搜索信号。提示：算法纠偏通常需要数天或数周，请确保开启防送中熔断规则。", targetCC),
	})
}
