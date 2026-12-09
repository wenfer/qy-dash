package agent

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"sync"
	"testing"
	"time"
)

// ============================================================
// M-10 回归测试：公网 IP 探测的 goroutine 泄漏与数据竞争
//
// 原实现的问题：
//  1. 守卫 `time.Since(lastIPCheck) < 5min && (ipv4 != "" || ipv6 != "")`
//     在「无 IPv6 且所有 IPv4 出口不可达」时两个条件永不同时成立，
//     于是每 3 秒心跳都新建一个探测 goroutine（每天 2.8 万个）。
//  2. 探测 goroutine 写 detectedIPv4/6、主循环在 reportOnce 读，无同步 → 数据竞争。
// ============================================================

func newTestClient() *Client {
	return &Client{
		cfg:        Config{Interval: time.Second},
		clientID:   "test-client",
		targetAddr: "127.0.0.1:2026",
		geo:        newGeoFetcher(),
	}
}

// TestIPCheckIsThrottledWhenNoIPFound 锁定泄漏修复的核心：
// 即使一个 IP 都拿不到，探测也必须被节流，不能每次心跳都发起。
func TestIPCheckIsThrottledWhenNoIPFound(t *testing.T) {
	c := newTestClient()

	// 模拟「探测全部失败」：拿不到任何 IP
	first := c.beginIPCheck()
	if !first {
		t.Fatal("首次探测应被允许")
	}
	c.endIPCheck() // 探测结束但未获得任何 IP

	// 紧接着的多次心跳都应被节流挡下
	for i := 0; i < 10; i++ {
		if c.beginIPCheck() {
			t.Fatalf("第 %d 次心跳未被节流 —— goroutine 泄漏仍然存在", i+1)
		}
	}
}

// TestIPCheckThrottleExpiresAfterRetryDelay 确认节流是有上界的：
// 超过重试间隔后仍会再次尝试（否则临时断网后永远无法恢复）。
func TestIPCheckThrottleExpiresAfterRetryDelay(t *testing.T) {
	c := newTestClient()

	if !c.beginIPCheck() {
		t.Fatal("首次应允许")
	}
	c.endIPCheck()

	// 把 lastIPCheck 往回拨，模拟重试间隔已过
	c.ipMu.Lock()
	c.lastIPCheck = time.Now().Add(-(ipCheckRetryDelay + time.Second))
	c.ipMu.Unlock()

	if !c.beginIPCheck() {
		t.Fatal("超过重试间隔后应允许再次探测")
	}
	c.endIPCheck()
}

// TestIPCheckSingleFlight 确认同一时刻只允许一个探测在途。
func TestIPCheckSingleFlight(t *testing.T) {
	c := newTestClient()

	if !c.beginIPCheck() {
		t.Fatal("首次应允许")
	}
	// 探测仍在途（未调用 endIPCheck）
	for i := 0; i < 5; i++ {
		if c.beginIPCheck() {
			t.Fatal("已有探测在途时不应再次发起")
		}
	}
	c.endIPCheck()
	// 结束后可再次发起（受节流约束，这里把时间拨回）
	c.ipMu.Lock()
	c.lastIPCheck = time.Now().Add(-(ipCheckRetryDelay + time.Second))
	c.ipMu.Unlock()
	if !c.beginIPCheck() {
		t.Fatal("前一次结束后、重试间隔已过时，应允许再次发起")
	}
	c.endIPCheck()
}

// TestIPCheckLongerIntervalWhenIPFound 确认已拿到 IP 时用更长的间隔（5 分钟）。
func TestIPCheckLongerIntervalWhenIPFound(t *testing.T) {
	c := newTestClient()
	c.setDetectedIP("1.2.3.4", "")

	if !c.beginIPCheck() {
		t.Fatal("首次应允许")
	}
	c.endIPCheck()

	// 超过失败重试间隔（1 分钟）但未超过成功间隔（5 分钟）→ 仍应被挡下
	c.ipMu.Lock()
	c.lastIPCheck = time.Now().Add(-(ipCheckRetryDelay + time.Second))
	c.ipMu.Unlock()
	if c.beginIPCheck() {
		t.Fatal("已获得 IP 时应使用 5 分钟间隔，不应按 1 分钟重试间隔放行")
	}

	// 超过 5 分钟后应放行
	c.ipMu.Lock()
	c.lastIPCheck = time.Now().Add(-(ipCheckInterval + time.Second))
	c.ipMu.Unlock()
	if !c.beginIPCheck() {
		t.Fatal("超过成功间隔后应允许再次探测")
	}
}

// TestPublicIPsConcurrentAccess 是数据竞争的回归测试：
// 探测 goroutine 写、主循环读，必须无 race。
// 需配合 `go test -race` 运行。
func TestPublicIPsConcurrentAccess(t *testing.T) {
	c := newTestClient()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var wg sync.WaitGroup

	// 模拟探测侧：持续写
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			c.setDetectedIP("1.2.3.4", "fd00::1")
		}
	}()

	// 模拟心跳侧：持续读
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			_, _ = c.publicIPs()
		}
	}()

	// 模拟节流闸门侧：并发调用
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			if c.beginIPCheck() {
				c.endIPCheck()
			}
		}
	}()

	// 真实探测路径也并发跑几个（ctx 已带超时，不会拖太久）
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 3; i++ {
			c.updatePublicIPs(ctx)
		}
	}()

	wg.Wait()
}

// TestGoroutineCountStaysBounded 是泄漏的直接观测：
// 连续多次触发 updatePublicIPs，goroutine 数量不得随之线性增长。
func TestGoroutineCountStaysBounded(t *testing.T) {
	c := newTestClient()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 预热一次，让初始 goroutine 稳定
	c.updatePublicIPs(ctx)
	baseline := runtime.NumGoroutine()
	time.Sleep(200 * time.Millisecond)

	// 模拟 100 次心跳（远多于实际每 3 秒一次）
	for i := 0; i < 100; i++ {
		c.updatePublicIPs(ctx)
	}
	// 给已发起的探测一点结束时间
	time.Sleep(500 * time.Millisecond)

	after := runtime.NumGoroutine()
	// 允许少量波动（探测本身也会占 goroutine），但不接受线性增长
	if after > baseline+10 {
		buf := make([]byte, 1<<16)
		n := runtime.Stack(buf, true)
		t.Fatalf("100 次心跳后 goroutine 数从 %d 涨到 %d（疑似泄漏）:\n%s", baseline, after, buf[:n])
	}
}

// TestSetDetectedIPDoesNotClearOnEmpty 确认空结果不会抹掉已探到的 IP。
func TestSetDetectedIPDoesNotClearOnEmpty(t *testing.T) {
	c := newTestClient()
	c.setDetectedIP("1.2.3.4", "2001:db8::1")

	// 模拟后续探测失败返回空串
	c.setDetectedIP("", "")
	v4, v6 := c.publicIPs()
	if v4 != "1.2.3.4" || v6 != "2001:db8::1" {
		t.Fatalf("空结果不应清除已有 IP, got %q / %q", v4, v6)
	}

	// 部分更新：只给 v4 时 v6 应保留
	c.setDetectedIP("5.6.7.8", "")
	v4, v6 = c.publicIPs()
	if v4 != "5.6.7.8" || v6 != "2001:db8::1" {
		t.Fatalf("部分更新时另一地址不应丢失, got %q / %q", v4, v6)
	}
}

func TestPanelLocalAddressDiscovery(t *testing.T) {
	origProxyFromEnv := panelProxyFromEnv
	defer func() {
		panelProxyFromEnv = origProxyFromEnv
	}()
	panelProxyFromEnv = func(*http.Request) (*url.URL, error) {
		return nil, nil
	}

	// 1. 面板地址为 127.0.0.1
	c1 := &Client{
		cfg:        Config{ServerURL: "http://127.0.0.1:2026"},
		targetAddr: "127.0.0.1:2026",
		serverHost: "127.0.0.1",
	}
	if got := c1.panelLocalAddress(); got != "127.0.0.1" {
		t.Fatalf("expected 127.0.0.1 for loopback server, got %q", got)
	}
	c1.recordPanelConnAddrs(
		&net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 54321},
		&net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 2026},
	)
	if got := c1.panelLocalAddress(); got != "127.0.0.1" {
		t.Fatalf("expected recorded 127.0.0.1, got %q", got)
	}

	// 2. 面板地址为 localhost 且连接走 ::1 时归一化为 127.0.0.1
	c2 := &Client{
		cfg:        Config{ServerURL: "http://localhost:2026"},
		targetAddr: "localhost:2026",
		serverHost: "localhost",
	}
	c2.recordPanelConnAddrs(
		&net.TCPAddr{IP: net.ParseIP("::1"), Port: 54321},
		&net.TCPAddr{IP: net.ParseIP("::1"), Port: 2026},
	)
	if got := c2.panelLocalAddress(); got != "127.0.0.1" {
		t.Fatalf("expected 127.0.0.1 for localhost over ::1, got %q", got)
	}

	// 3. 面板地址为局域网 IP (192.168.1.10)
	c3 := &Client{
		cfg:        Config{ServerURL: "http://192.168.1.10:2026"},
		targetAddr: "192.168.1.10:2026",
		serverHost: "192.168.1.10",
	}
	c3.recordPanelConnAddrs(
		&net.TCPAddr{IP: net.ParseIP("192.168.1.50"), Port: 54321},
		&net.TCPAddr{IP: net.ParseIP("192.168.1.10"), Port: 2026},
	)
	if got := c3.panelLocalAddress(); got != "192.168.1.50" {
		t.Fatalf("expected 192.168.1.50 for LAN server, got %q", got)
	}

	// 4. 公网面板域名 + 公网对端 IP，本机在 VPC 内网 (10.0.0.5) -> 不得上报 LocalIP
	c4 := &Client{
		cfg:        Config{ServerURL: "https://panel.example.com"},
		targetAddr: "panel.example.com:443",
		serverHost: "panel.example.com",
	}
	c4.recordPanelConnAddrs(
		&net.TCPAddr{IP: net.ParseIP("10.0.0.5"), Port: 54321},
		&net.TCPAddr{IP: net.ParseIP("203.0.113.10"), Port: 443},
	)
	if got := c4.panelLocalAddress(); got != "" {
		t.Fatalf("expected empty LocalIP for public panel, got %q", got)
	}

	// 5. 公网 IP 面板 + 本地 HTTP_PROXY (127.0.0.1:7890) -> 仍判定为公网，不得上报 LocalIP
	panelProxyFromEnv = func(*http.Request) (*url.URL, error) {
		return url.Parse("http://127.0.0.1:7890")
	}
	c5 := &Client{
		cfg:        Config{ServerURL: "https://203.0.113.10:2026"},
		targetAddr: "203.0.113.10:2026",
		serverHost: "203.0.113.10",
	}
	c5.recordPanelConnAddrs(
		&net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 54321},
		&net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 7890},
	)
	if got := c5.panelLocalAddress(); got != "" {
		t.Fatalf("expected empty LocalIP when proxying to public panel IP, got %q", got)
	}
	if isPanelTargetPrivate("https://panel.example.com", net.ParseIP("127.0.0.1")) {
		t.Fatal("expected public domain behind local HTTP proxy not to be treated as private")
	}
	if !isPanelTargetPrivate("http://panel.local:2026", net.ParseIP("127.0.0.1")) {
		t.Fatal("expected .local domain to be treated as private")
	}
}
