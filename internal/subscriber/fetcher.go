package subscriber

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"qy-dash/internal/model"
)

// ============================================================
// 取源：HTTP 拉取 + SSRF 防护 + ETag 协商
// ============================================================

// defaultUserAgent 未显式配置 UA 时使用。
const defaultUserAgent = "clash-verge/2.0.14"

const (
	// maxBodySize 上游响应体上限 10MB。
	maxBodySize = 10 << 20
	// maxRedirects 最多跟随 3 跳重定向，每一跳重新校验目标 IP。
	maxRedirects = 3
	// defaultTotalTimeout 单次拉取总超时。
	defaultTotalTimeout = 30 * time.Second
	// defaultConnectTimeout 连接超时（源未配 timeout_sec 时）。
	defaultConnectTimeout = 15 * time.Second
)

// FetchResult 一次拉取的结果。
type FetchResult struct {
	// Content 上游响应体（304 时为空）
	Content string
	// UserInfo 上游 subscription-userinfo 响应头，透传给客户端
	UserInfo string
	// ETag 上游响应头，供下次 If-None-Match 协商
	ETag string
	// NotModified 上游返回 304，内容未变化
	NotModified bool
}

// Fetcher 以上下文 guard 校验所有出站目标 IP。
type Fetcher struct {
	// guard 校验拨号/重定向目标 IP，返回非 nil 错误即拒绝。
	// 生产环境默认拒绝私有/回环/保留网段；测试可注入放行 loopback 的 guard。
	guard func(net.IP) error
	// resolver 用于重定向预校验，默认 net.DefaultResolver。
	resolver *net.Resolver
}

// NewFetcher 构造带默认 SSRF 防护的取源器。
func NewFetcher() *Fetcher {
	return NewFetcherWithIPGuard(defaultIPGuard)
}

// NewFetcherWithIPGuard 构造使用自定义 IP 校验策略的取源器。
// 主要供测试注入（例如放行 loopback 以驱动 httptest 服务器）。
// 生产代码应使用 NewFetcher，避免绕过 SSRF 防护。
func NewFetcherWithIPGuard(guard func(net.IP) error) *Fetcher {
	if guard == nil {
		guard = defaultIPGuard
	}
	return &Fetcher{
		guard:    guard,
		resolver: net.DefaultResolver,
	}
}

// Fetch 拉取远程订阅源。
// headers 为源配置的自定义请求头；etag 非空时携带 If-None-Match 协商。
func (f *Fetcher) Fetch(ctx context.Context, rawURL string, headers map[string]string, etag string, timeoutSec int) (*FetchResult, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("解析订阅 URL 失败: %w", err)
	}

	// 1. scheme 白名单：拒绝 file:// gopher:// dict:// 等
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("仅支持 http/https 协议，拒绝 %q  scheme", u.Scheme)
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("订阅 URL 缺少主机名")
	}

	// 2. 请求前解析校验（快速失败，明确错误信息）
	if err := f.preValidateHost(ctx, u); err != nil {
		return nil, err
	}

	connectTimeout := defaultConnectTimeout
	if timeoutSec > 0 {
		connectTimeout = time.Duration(timeoutSec) * time.Second
	}

	client := &http.Client{
		Timeout: defaultTotalTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return f.checkRedirect(req, via)
		},
		Transport: &http.Transport{
			DialContext:           f.dialContext(connectTimeout),
			TLSHandshakeTimeout:   connectTimeout,
			ResponseHeaderTimeout: connectTimeout,
			MaxIdleConns:          10,
			IdleConnTimeout:       30 * time.Second,
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("构造拉取请求失败: %w", err)
	}
	for k, v := range headers {
		if k == "" || v == "" {
			continue
		}
		req.Header.Set(k, v)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", defaultUserAgent)
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, redactURLError("拉取订阅源失败", err)
	}
	defer resp.Body.Close()

	// 3. 304 协商：内容未变化
	if resp.StatusCode == http.StatusNotModified {
		return &FetchResult{
			NotModified: true,
			ETag:        resp.Header.Get("ETag"),
			UserInfo:    extractUserInfo(resp),
		}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("上游返回异常状态码 %d", resp.StatusCode)
	}

	// 4. 响应体上限：读取 limit+1 字节，超出即拒绝（而非静默截断丢节点）
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodySize+1))
	if err != nil {
		return nil, fmt.Errorf("读取订阅内容失败: %w", err)
	}
	if len(body) > maxBodySize {
		return nil, fmt.Errorf("上游响应体超过 %dMB 上限", maxBodySize>>20)
	}

	return &FetchResult{
		Content:  string(body),
		UserInfo: extractUserInfo(resp),
		ETag:     resp.Header.Get("ETag"),
	}, nil
}

// extractUserInfo 从 HTTP 响应头提取上游 subscription-userinfo。
// 兼容主流机场及变体头名，过滤空串及伪值（如 "null", "undefined", "none"）。
func extractUserInfo(resp *http.Response) string {
	if resp == nil || resp.Header == nil {
		return ""
	}
	candidates := []string{
		"subscription-userinfo",
		"Subscription-Userinfo",
		"Subscription-UserInfo",
		"x-subscription-userinfo",
		"userinfo",
	}
	for _, k := range candidates {
		val := strings.TrimSpace(resp.Header.Get(k))
		if val == "" {
			continue
		}
		lower := strings.ToLower(val)
		if lower == "null" || lower == "undefined" || lower == "none" || lower == "nil" || lower == "{}" {
			continue
		}
		return val
	}
	return ""
}

// ExtractUserInfoFromHeaderMap 从 map 格式的 HTTP 响应头中提取上游 subscription-userinfo。
func ExtractUserInfoFromHeaderMap(headers map[string]string) string {
	if len(headers) == 0 {
		return ""
	}
	candidates := []string{
		"subscription-userinfo",
		"Subscription-Userinfo",
		"Subscription-UserInfo",
		"x-subscription-userinfo",
		"userinfo",
	}
	for _, k := range candidates {
		for hk, hv := range headers {
			if strings.EqualFold(hk, k) {
				val := strings.TrimSpace(hv)
				if val == "" {
					continue
				}
				lower := strings.ToLower(val)
				if lower == "null" || lower == "undefined" || lower == "none" || lower == "nil" || lower == "{}" {
					continue
				}
				return val
			}
		}
	}
	return ""
}

// RemoteProxyFetcher 抽象通过探针节点代拉取远端订阅源的能力
type RemoteProxyFetcher interface {
	// FetchViaNode 通过指定的 serverID 节点发起远端 HTTP 拉取
	FetchViaNode(ctx context.Context, serverID, rawURL string, headers map[string]string, etag string, timeoutSec int) (*FetchResult, error)
	// FetchWithAutoNode 自动挑选当前可用节点池中的最佳节点进行代拉，失败时支持候选节点重试
	FetchWithAutoNode(ctx context.Context, rawURL string, headers map[string]string, etag string, timeoutSec int) (*FetchResult, error)
	// ListAvailableNodes 返回当前在线且可用于代拉的节点清单
	ListAvailableNodes(ctx context.Context) ([]model.AvailableProxyNode, error)
}

// preValidateHost 请求前解析主机名并逐个校验 IP（快速失败）。
// 拨号层的 guard 是最终防线，防止此处的 DNS 结果与拨号时不一致（TOCTOU）。
func (f *Fetcher) preValidateHost(ctx context.Context, u *url.URL) error {
	host := u.Hostname()
	// IP 字面量直接校验
	if ip := net.ParseIP(host); ip != nil {
		if err := f.guard(ip); err != nil {
			return err
		}
		return nil
	}
	addrs, err := f.resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return fmt.Errorf("解析订阅主机 %s 失败: %w", host, err)
	}
	// err 为 nil 但结果为空时，循环不执行——一个 IP 都没校验就直接放行，等于没防护
	if len(addrs) == 0 {
		return fmt.Errorf("订阅主机 %s 未解析到任何地址", host)
	}
	for _, addr := range addrs {
		if err := f.guard(addr.IP); err != nil {
			return fmt.Errorf("订阅主机 %s 解析到 %s: %w", host, addr.IP, err)
		}
	}
	return nil
}

// redactURLError 去掉错误信息中的 URL 凭据后再向外返回。
//
// net/http 的错误通常是 *url.Error，其 Error() 含**完整 URL（含 query）**。
// 机场订阅 URL 里的 token 就是账号凭据，而订阅源的错误信息会写入 last_error
// 并原样回传前端——这等于绕过 URL 加密另开了一条泄漏通道。
func redactURLError(prefix string, err error) error {
	if err == nil {
		return nil
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		if u, perr := url.Parse(ue.URL); perr == nil && u.Host != "" {
			return fmt.Errorf("%s %s://%s: %w", prefix, u.Scheme, u.Host, ue.Err)
		}
		// URL 本身解析不了：连 host 都不给，避免误泄漏
		return fmt.Errorf("%s（原始错误含不可解析的 URL，已省略）: %v", prefix, ue.Err)
	}
	return fmt.Errorf("%s: %w", prefix, err)
}

// dialContext 在拨号层校验目标 IP，并**直接连接已校验的 IP**。
//
// 为什么不能只对 IP 字面量做校验：http.Transport 传给 DialContext 的 addr 来自
// canonicalAddr(req.URL)，主机名未解析——net.ParseIP("sub.example.com") 返回 nil，
// 于是 guard 一次都不会执行，而 dialer.DialContext 内部会再做一次 DNS 解析。
// 攻击者控制 DNS 时即可让「请求前校验」看到公网 IP、「拨号时解析」看到 127.0.0.1，
// 即 DNS 重绑定。
//
// 这里自行解析 → 逐个校验 → 直接拨已校验的 IP，从根上消除二次解析窗口。
func (f *Fetcher) dialContext(timeout time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: timeout}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("拆分拨号地址失败: %w", err)
		}

		// 已经是 IP 字面量，直接校验
		if ip := net.ParseIP(host); ip != nil {
			if err := f.guard(ip); err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, network, addr)
		}

		// 主机名：在此解析并逐个校验，命中内网/保留网段即拒绝
		addrs, err := f.resolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("解析目标主机 %s 失败: %w", host, err)
		}
		if len(addrs) == 0 {
			return nil, fmt.Errorf("目标主机 %s 未解析到任何地址", host)
		}
		var lastErr error
		for _, a := range addrs {
			if err := f.guard(a.IP); err != nil {
				lastErr = err
				continue
			}
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(a.IP.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("目标主机 %s 无可用地址", host)
		}
		return nil, lastErr
	}
}

// checkRedirect 重定向每一跳重新校验 scheme 与目标 IP（最多 3 跳）。
// checkRedirect 校验并收敛重定向：跨主机不转发凭据头，且禁止 https→http 降级。
//
// 用户配置的 header 常含 Authorization / API Key，Go 默认会把它们原样带到
// 重定向目标；跨主机转发等于把凭据送给了对方。
func (f *Fetcher) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("重定向次数超过 %d 跳，拒绝跟随", maxRedirects)
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return fmt.Errorf("重定向目标使用不允许的 scheme %q", req.URL.Scheme)
	}
	origin := via[0].URL
	// 禁止 https → http 降级：凭据会以明文发送
	if origin.Scheme == "https" && req.URL.Scheme == "http" {
		return fmt.Errorf("拒绝 https→http 降级重定向（目标 %s）", req.URL.Host)
	}
	// 跨主机时清空全部请求头，只保留 Go 自己加的基础头
	if !sameHost(origin.Host, req.URL.Host) {
		req.Header = make(http.Header)
		req.Header.Set("User-Agent", defaultUserAgent)
	}
	if err := f.preValidateHost(req.Context(), req.URL); err != nil {
		return fmt.Errorf("重定向目标校验失败: %w", err)
	}
	return nil
}

// sameHost 判断两个 URL authority 是否指向同一来源（用于决定重定向是否剥离凭据头）。
//
// 只忽略**默认端口**（http 的 80、https 的 443）：任意非默认端口都必须视为不同来源，
// 因为 127.0.0.1:1234 与 127.0.0.1:5678 可能是两个完全不同的服务。
func sameHost(a, b string) bool {
	return canonicalAuthority(a) == canonicalAuthority(b)
}

// canonicalAuthority 归一化 host[:port]：小写、补全默认端口。
func canonicalAuthority(hostport string) string {
	host := strings.ToLower(strings.TrimSpace(hostport))
	if host == "" {
		return ""
	}
	h, port, err := net.SplitHostPort(host)
	if err != nil {
		// 无端口或格式异常：按 http 默认端口处理
		return strings.Trim(host, "[]") + ":80"
	}
	h = strings.ToLower(strings.Trim(h, "[]"))
	switch port {
	case "", "80":
		return h + ":80"
	case "443":
		return h + ":443"
	default:
		return h + ":" + port
	}
}

// ---- SSRF 网段防护 ----

// privateCIDRs 禁止访问的网段（含 IPv4-mapped IPv6 的等价 IPv4 校验）。
var privateCIDRS = func() []*net.IPNet {
	cidrs := []string{
		// IPv4
		"0.0.0.0/8",      // "本网络"
		"10.0.0.0/8",     // 私有
		"100.64.0.0/10",  // CGNAT
		"127.0.0.0/8",    // 回环
		"169.254.0.0/16", // 链路本地（含云元数据 169.254.169.254）
		"172.16.0.0/12",  // 私有
		"192.0.0.0/24",   // IETF 协议分配
		"192.168.0.0/16", // 私有
		// 注意：不列 198.18.0.0/15（基准测试网段）—— Clash/Mihomo/Surge 默认使用 198.18.0.1/16 作为 Fake-IP 寻址池，
		// 若将其拦截会导致宿主机运行代理/TUN 模式时解析出的 Fake-IP 订阅域名被误报为内网 SSRF 并拒绝拉取。
		"224.0.0.0/4",    // 组播
		"240.0.0.0/4",    // 保留
		// IPv6
		"::1/128",       // 回环
		"::/128",        // 未指定
		"fc00::/7",      // 唯一本地
		"fe80::/10",     // 链路本地
		"2001:db8::/32", // 文档前缀
		"64:ff9b::/96",  // NAT64（映射到 IPv4 私有段的风险面）
		// 注意：不列 ::ffff:0:0/96 —— 该网段覆盖所有 IPv4-mapped 地址，
		// 会误杀全部 IPv4 流量；IPv4-mapped 由 defaultIPGuard 的 To4() 分支覆盖。
	}
	var nets []*net.IPNet
	for _, c := range cidrs {
		if _, n, err := net.ParseCIDR(c); err == nil {
			nets = append(nets, n)
		}
	}
	return nets
}()

// defaultIPGuard 拒绝私有/回环/保留网段目标。
func defaultIPGuard(ip net.IP) error {
	if ip == nil {
		return fmt.Errorf("目标 IP 为空")
	}
	// IPv4-mapped IPv6（::ffff:127.0.0.1）先归一化为 IPv4 判断
	if v4 := ip.To4(); v4 != nil {
		for _, n := range privateCIDRS {
			if n.Contains(v4) {
				return fmt.Errorf("目标 %s 命中内网/保留网段 %s，已拒绝（SSRF 防护）", v4, n.String())
			}
		}
		return nil
	}
	for _, n := range privateCIDRS {
		if n.Contains(ip) {
			return fmt.Errorf("目标 %s 命中内网/保留网段 %s，已拒绝（SSRF 防护）", ip, n.String())
		}
	}
	return nil
}

// FetchBuiltinNodes 读取本系统自建节点作为内置源（零改造复用 xray_nodes.share_link）。
// 该函数不触发网络，无 SSRF 风险面。
func FetchBuiltinNodes(nodes []*model.XrayNode) []model.ProxyNode {
	out := make([]model.ProxyNode, 0, len(nodes))
	for _, n := range nodes {
		link := strings.TrimSpace(n.ShareLink)
		if link == "" {
			continue
		}
		node, err := ParseURI(link)
		if err != nil {
			// 自建节点链接损坏时透传保留，避免静默丢失
			out = append(out, rawNode(link))
			continue
		}
		if node.Name == "" {
			node.Name = n.Domain
		}
		// 确保自建节点携带协议类型后缀（防止同主机多协议如 TCP/UDP 节点在重命名或去重时发生重名冲突）
		suffix := model.ProtocolSuffix(n.Protocol)
		if suffix != "" && !strings.Contains(node.Name, suffix) {
			node.Name = strings.TrimSpace(node.Name) + " " + suffix
		}
		node.SourceID = "builtin_xray"
		node.SourceName = "本系统自建节点"
		node.IsBuiltin = true
		if node.Params == nil {
			node.Params = make(map[string]string)
		}
		if n.ID != "" {
			node.Params["_builtin_node_id"] = n.ID
		}
		if n.ServerID != "" {
			node.Params["_builtin_server_id"] = n.ServerID
		}
		out = append(out, node)
	}
	return out
}
