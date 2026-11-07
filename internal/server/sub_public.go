package server

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"qy-dash/internal/model"
	"qy-dash/internal/subscriber"
)

// ============================================================
// 订阅转换公开端点：按 Token 访问，支持 UA 嗅探与 ?format= 显式指定
//
//	GET /sub/:token                按 User-Agent 自动协商格式
//	GET /sub/:token?format=clash   强制指定格式
//	GET /sub/:token/clash          格式后缀快捷方式
//	GET /sub/:token/singbox
//	GET /sub/:token/shoes
//
// 客户端无法携带自定义 Header，故采用路径内嵌高熵 Token 鉴权。
// ============================================================

const (
	// subRatePerMinute 单 IP 每分钟请求上限（覆盖多设备正常拉取）。
	subRatePerMinute = 30
	// subRateBurst 令牌桶突发容量。
	subRateBurst = 5
	// maxLimiterEntries 限流条目上限，超出后裁剪，防止长期运行内存无界增长。
	maxLimiterEntries = 4096
)

// subLimiter 基于客户端 IP 的令牌桶限流，防止 Token 泄漏后被当公开资源刷流量。
type subLimiter struct {
	mu       sync.Mutex
	limiters map[string]*rate.Limiter
	rate     rate.Limit
	burst    int
}

func newSubLimiter() *subLimiter {
	return newSubLimiterWith(subRatePerMinute, subRateBurst)
}

// newSubLimiterWith 以指定额度构造限流器（测试用）。
func newSubLimiterWith(perMinute, burst int) *subLimiter {
	if perMinute <= 0 {
		perMinute = subRatePerMinute
	}
	if burst <= 0 {
		burst = subRateBurst
	}
	return &subLimiter{
		limiters: make(map[string]*rate.Limiter),
		rate:     rate.Limit(float64(perMinute) / 60),
		burst:    burst,
	}
}

// allow 判断该 IP 本次请求是否放行，并返回建议的 Retry-After 秒数。
func (l *subLimiter) allow(ip string) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()

	limiter, ok := l.limiters[ip]
	if !ok {
		if len(l.limiters) >= maxLimiterEntries {
			l.trimLocked()
		}
		limiter = rate.NewLimiter(l.rate, l.burst)
		l.limiters[ip] = limiter
	}
	if limiter.Allow() {
		return true, 0
	}
	// 按补充速率估算需等待的秒数（向上取整，至少 1 秒）
	reservation := limiter.Reserve()
	if !reservation.OK() {
		return false, 1
	}
	delay := int(reservation.Delay().Seconds() + 0.999)
	reservation.Cancel() // 仅用于估算，不真正消耗额度
	if delay < 1 {
		delay = 1
	}
	return false, delay
}

// trimLocked 裁剪限流条目到一半。调用方必须已持有锁。
// 条目本身很轻，重建成本可接受；被裁剪的 IP 会重新获得一次突发额度，
// 属于可接受的取舍——目的是挡住无界增长，而非精确计量。
func (l *subLimiter) trimLocked() {
	keep := make(map[string]*rate.Limiter, maxLimiterEntries/2)
	for ip, limiter := range l.limiters {
		if len(keep) >= maxLimiterEntries/2 {
			break
		}
		keep[ip] = limiter
	}
	l.limiters = keep
}

// handleSubPublic 处理 /sub/:token 公开订阅请求。
func (s *Server) handleSubPublic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	// 限流（按真实客户端 IP）
	clientIP := s.getClientIP(r)
	if allowed, retryAfter := s.subRateLimiter.allow(clientIP); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		s.writeError(w, http.StatusTooManyRequests, "请求过于频繁，请稍后再试")
		return
	}

	token, formatHint, err := parseSubPath(r.URL.Path)
	if err != nil {
		s.writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if token == "" {
		s.writeError(w, http.StatusNotFound, "订阅 Token 缺失")
		return
	}

	// ?token= 兜底（与既有 extractToken 思路一致）
	if queryToken := strings.TrimSpace(r.URL.Query().Get("token")); queryToken != "" {
		token = queryToken
	}

	out, err := s.subOutputRepo.GetByToken(token)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "订阅查询失败")
		return
	}
	if out == nil {
		// 不区分「不存在」与「已禁用」，避免探测 Token 是否有效
		s.writeError(w, http.StatusNotFound, "订阅不存在或已失效")
		return
	}
	if !out.Enabled {
		s.writeError(w, http.StatusNotFound, "订阅不存在或已失效")
		return
	}

	// 检查并执行自动重置周期（每月重置日）
	if out.TrafficResetDay > 0 {
		if reset, _ := s.subOutputRepo.CheckAndAutoReset(out); reset {
			out.TrafficUsedBytes = 0
		}
	}

	// 格式协商：?format= > 路径后缀 > UA 嗅探 > 输出默认
	format := out.Format
	if explicit, err := parseFormatQuery(r.URL.Query().Get("format")); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	} else if explicit != "" {
		format = explicit
	} else if formatHint != "" {
		format = formatHint
	} else {
		format = subOutputFormatForUA(r.UserAgent(), out.Format)
	}

	// 流量控制与配额判定：检查是否已到期或超额
	isExpired := out.TrafficExpireAt != nil && time.Now().After(*out.TrafficExpireAt)
	isOverQuota := out.TrafficLimitBytes > 0 && out.TrafficUsedBytes >= out.TrafficLimitBytes

	// 构造标准 Subscription-Userinfo 响应头（供 Clash Verge / Shadowrocket / Mihomo 展示流量条与到期时间）
	var expireTimestamp int64 = 0
	if out.TrafficExpireAt != nil {
		expireTimestamp = out.TrafficExpireAt.Unix()
	}
	if out.TrafficLimitBytes > 0 || out.TrafficExpireAt != nil {
		userinfo := fmt.Sprintf("upload=0; download=%d; total=%d; expire=%d",
			out.TrafficUsedBytes, out.TrafficLimitBytes, expireTimestamp)
		w.Header().Set("Subscription-Userinfo", userinfo)
		w.Header().Set("subscription-userinfo", userinfo)
	}

	// 超额或到期拦截处理
	if isExpired || isOverQuota {
		reason := "订阅流量已耗尽"
		if isExpired {
			reason = "订阅已到期"
		}
		if out.OverQuotaAction == "notice" {
			noticeNode := subscriber.BuildExhaustedNoticeNode(reason)
			rendered, err := subscriber.RenderWithProfile([]model.ProxyNode{noticeNode}, format, nil)
			if err == nil {
				w.Header().Set("Content-Type", rendered.ContentType)
				w.Header().Set("Cache-Control", "no-cache")
				w.Header().Set("Content-Length", strconv.Itoa(len(rendered.Content)))
				w.WriteHeader(http.StatusOK)
				if r.Method == http.MethodGet {
					_, _ = w.Write([]byte(rendered.Content))
				}
				return
			}
		}
		s.writeError(w, http.StatusForbidden, fmt.Sprintf("%s (Subscription Limit Exceeded)", reason))
		return
	}

	served, err := s.subManager.ServeOutput(r.Context(), out.ID, format)
	if err != nil {
		s.writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	// 响应头：对齐主流机场与订阅转换服务标准
	// 1. Content-Disposition 使用 inline 并带 filename*，便于客户端（如 Clash Verge）解析订阅名称，
	//    同时避免浏览器直接触发文件下载对话框。
	// 2. 补充 profile-update-interval 与 profile-title 等客户端专属订阅配置头。
	w.Header().Set("Content-Type", served.ContentType)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Length", strconv.Itoa(len(served.Content)))
	w.Header().Set("ETag", served.ETag)
	w.Header().Set("Content-Disposition",
		fmt.Sprintf("inline; filename*=UTF-8''%s.%s",
			url.PathEscape(out.Name), subscriber.FormatExtension(served.Format)))
	updateInterval := 24
	if out.CacheTTLSec >= 3600 {
		updateInterval = out.CacheTTLSec / 3600
	}
	w.Header().Set("profile-update-interval", strconv.Itoa(updateInterval))
	w.Header().Set("profile-title", url.PathEscape(out.Name))
	// 上游订阅的流量信息（subscription-userinfo）仅在管理端后台展示，不透传给客户端
	if served.Degraded {
		// 上游故障降级：显式告知客户端当前内容可能滞后
		w.Header().Set("X-Sub-Degraded", "1")
	}

	// ETag 协商命中 → 304
	if match := r.Header.Get("If-None-Match"); match != "" && etagMatches(match, served.ETag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write([]byte(served.Content))
		if out.TrafficLimitBytes > 0 || out.TrafficExpireAt != nil || out.TrafficResetDay > 0 {
			_ = s.subOutputRepo.AddTrafficUsed(out.ID, int64(len(served.Content)))
		}
	}
}

// parseSubPath 解析 /sub/:token[/format]。
func parseSubPath(path string) (token string, format model.SubOutputFormat, err error) {
	rest := strings.Trim(strings.TrimPrefix(path, "/sub/"), "/")
	if rest == "" {
		return "", "", nil
	}
	parts := strings.Split(rest, "/")
	token = strings.TrimSpace(parts[0])

	if len(parts) >= 2 && parts[1] != "" {
		switch strings.ToLower(parts[1]) {
		case "v2ray", "base64":
			return token, model.OutputFormatV2ray, nil
		case "clash":
			return token, model.OutputFormatClashMeta, nil
		case "clash_meta", "mihomo":
			return token, model.OutputFormatClashMeta, nil
		case "singbox", "sing-box", "sing_box":
			return token, model.OutputFormatSingbox, nil
		case "shoes":
			return token, model.OutputFormatShoes, nil
		default:
			return "", "", fmt.Errorf("不支持的格式后缀 %q", parts[1])
		}
	}
	return token, "", nil
}

// etagMatches 判断 If-None-Match 是否命中当前 ETag（支持 * 与多值）。
func etagMatches(header, current string) bool {
	if current == "" {
		return false
	}
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" || candidate == current {
			return true
		}
		// 弱比较：W/"xxx" 与 "xxx" 等价
		if strings.TrimPrefix(candidate, "W/") == strings.TrimPrefix(current, "W/") {
			return true
		}
	}
	return false
}
