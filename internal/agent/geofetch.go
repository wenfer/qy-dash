package agent

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ============================================================
// 出口归属地探测（Agent 侧）
//
// 为什么必须在节点本地执行：
// Cloudflare 的 cdn-cgi/trace 返回的是**发起请求方**的归属地，
// 它没有「查询指定 IP」的接口。若由服务端发起请求，得到的是
// 面板服务器的归属地，对节点而言完全错误。
//
// 频率控制是本文件的核心约束：心跳每 3 秒一次，而这里每次都是
// 一次外部 HTTPS 请求。必须缓存到 TTL 到期才重查。
// ============================================================

const (
	// traceEndpoint 是 Cloudflare 的诊断端点，返回 key=value 文本。
	// 选它的原因：走 HTTPS（ip-api 免费版只有明文 HTTP）、
	// 无需密钥、无配额限制、全球CDN 边缘节点响应快。
	traceEndpoint = "https://www.cloudflare.com/cdn-cgi/trace"

	// geoCacheTTL 是归属地缓存时长。
	// 归属地对同一出口 IP 几乎不变，24 小时足够；
	// 出口 IP 变了会由 updatePublicIPs 的检测逻辑触发重查。
	geoCacheTTL = 24 * time.Hour

	// geoRetryDelay 是查询失败后的退避窗口。
	//
	// 没有它会发生什么：fetch 失败不更新 fetchedAt，而心跳每 3 秒调一次
	// CountryCode——在 cloudflare.com 不可达的网络（出口过滤、DNS 污染）
	// 里，每次心跳都会先同步等满 5 秒超时才发报告，心跳节奏从 3s 永久
	// 退化到 8s。归属地是低价值数据，失败后休眠 10 分钟再试足够了。
	// 面板侧 resolver.go 的同名机制（failureBackoffBase）与本常量是同一
	// 个教训的两处落地，别只修一边。
	geoRetryDelay = 10 * time.Minute

	// geoTimeout 单次查询超时。超过即放弃本轮，下次心跳重试。
	geoTimeout = 5 * time.Second
)

// geoFetcher 缓存节点归属地，避免每 3 秒打一次外部请求。
type geoFetcher struct {
	client *http.Client
	// endpoint 可被测试替换。硬编码 URL 会让测试打到真实 Cloudflare，
	// 既无法构造异常响应，又让测试依赖外网——必须留注入点。
	endpoint string

	mu        sync.Mutex
	cache     string // ISO alpha-2 国家码
	fetchedAt time.Time
	ip        string    // 最近一次心跳携带的出口 IP；与缓存值比较，变化即失效
	nextRetry time.Time // 失败退避：此时刻之前不发起任何外部请求
	inflight  bool      // 有一次探测正在进行，后来者直接用当前缓存
}

// newGeoFetcher 构造带缓存的归属地探测器。
func newGeoFetcher() *geoFetcher {
	return &geoFetcher{
		// 复用 Client 实例：每次新建会丢失连接池，
		// 且默认 Transport 在高频调用下会泄漏连接。
		client:   &http.Client{Timeout: geoTimeout},
		endpoint: traceEndpoint,
	}
}

// CountryCode 返回本机出口的国家码。
//
// 缓存命中时零成本；未命中或出口 IP 变化时才发起一次查询。
// 查询失败返回空串——调用方据此判定「本次无新信息」，
// 绝不能因此中断心跳。
//
// 外部请求在锁**外**发起（fetch 最长 5 秒）。当前唯一调用方是心跳
// goroutine，锁内做 IO 暂无实害，但与全项目「持锁不做慢操作」的纪律
// 相悖——将来出现第二个调用方时，锁内 IO 会直接阻塞心跳。inflight
// 标志保证并发场景下同一时刻最多一次探测，后来者直接取当前缓存。
func (g *geoFetcher) CountryCode(ctx context.Context, publicIP string) string {
	g.mu.Lock()
	now := time.Now()
	// 出口 IP 变了 → 归属地可能也变了，立即失效。IP 变化同时是**新信息**，
	// 足以清除上一次失败留下的退避——节点都换了机房，旧失败的参考价值为零。
	if g.ip != "" && publicIP != "" && g.ip != publicIP {
		g.cache = ""
		g.nextRetry = time.Time{}
	}
	// 无论本次走向哪个分支，都记录当前出口 IP：首次探测就失败时 g.ip
	// 一直为空，之后的 IP 变化将无从感知，退避会带着旧网络的失败惩罚
	// 跨过整个网络环境的切换。缓存非空时上面的判定已保证 g.ip ==
	// publicIP，此赋值是无害的同值刷新。
	if publicIP != "" {
		g.ip = publicIP
	}
	if g.cache != "" && now.Sub(g.fetchedAt) < geoCacheTTL {
		out := g.cache
		g.mu.Unlock()
		return out
	}
	// 失败退避窗口内不发起请求（理由见 geoRetryDelay 的注释）
	if now.Before(g.nextRetry) {
		out := g.cache
		g.mu.Unlock()
		return out
	}
	if g.inflight {
		out := g.cache
		g.mu.Unlock()
		return out
	}
	g.inflight = true
	g.mu.Unlock()

	// ---- 锁外：外部 HTTPS 请求，最长 geoTimeout ----
	code, err := g.fetch(ctx)

	g.mu.Lock()
	g.inflight = false
	if err == nil && code != "" {
		g.cache = code
		g.fetchedAt = now
		if publicIP != "" {
			g.ip = publicIP
		}
		out := g.cache
		g.mu.Unlock()
		return out
	}
	// 失败时保留旧值：一次网络抖动不该让国旗消失；同时进入退避。
	// 注意 200+垃圾响应（被劫持/门户页回 HTML）也算失败——它和超时一样
	// 不可自愈，不退避的话每 3 秒的心跳都会重试一个注定无效的端点。
	g.nextRetry = now.Add(geoRetryDelay)
	out := g.cache
	g.mu.Unlock()
	return out
}

// fetch 发起一次 trace 查询并解析出国家码。
func (g *geoFetcher) fetch(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, geoTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "qy-xray-agent")

	resp, err := g.client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", &traceError{status: resp.StatusCode}
	}

	// 响应体很小但仍设上限：外部端点不应被信任到可以无限回吐数据
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	if err != nil {
		return "", err
	}
	return parseTraceCountry(string(body)), nil
}

// traceError 便于测试断言与日志区分的 HTTP 错误。
type traceError struct{ status int }

func (e *traceError) Error() string {
	return "trace 接口返回状态码 " + http.StatusText(e.status)
}

// parseTraceCountry 从 trace 文本中取出 loc 字段。
//
// 响应形如：
//
//	fl=1173f10
//	h=www.cloudflare.com
//	ip=2a12:4041:7:6b::a
//	loc=JP
//	colo=NRT
//
// 必须严格校验：只有恰好两个 ASCII 字母才接受，
// 避免异常内容被写进 country_code。
func parseTraceCountry(body string) string {
	for _, line := range strings.Split(body, "\n") {
		key, val, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || key != "loc" {
			continue
		}
		val = strings.ToUpper(strings.TrimSpace(val))
		if isAlphaPair(val) {
			return val
		}
		return ""
	}
	return ""
}

func isAlphaPair(s string) bool {
	if len(s) != 2 {
		return false
	}
	for i := 0; i < 2; i++ {
		if s[i] < 'A' || s[i] > 'Z' {
			return false
		}
	}
	return true
}
