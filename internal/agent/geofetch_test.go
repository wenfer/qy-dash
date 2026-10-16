package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// ============================================================
// Agent 侧归属地探测
//
// 关键约束有两条，都由测试守住：
//  1. 缓存：心跳每 3 秒一次，不能每次都打外部请求。
//  2. 失败保留旧值：一次网络抖动不该让国旗消失。
// ============================================================

// TestParseTraceCountry 覆盖真实响应格式与各类异常输入。
func TestParseTraceCountry(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"真实响应", "fl=1173f10\nh=www.cloudflare.com\nip=2a12:4041:7:6b::a\nloc=JP\ncolo=NRT\n", "JP"},
		{"仅 loc 行", "loc=SG\n", "SG"},
		{"带CRLF", "loc=HK\r\ncolo=NRT\r\n", "HK"},
		{"小写", "loc=de\n", "DE"},
		{"值两侧空格", "loc= US \n", "US"},
		{"行首空格", "  loc=FR\n", "FR"},

		// 异常输入一律返回空，绝不把垃圾写进 country_code
		{"空响应", "", ""},
		{"无 loc 字段", "fl=abc\ncolo=NRT\n", ""},
		{"空值", "loc=\n", ""},
		{"单字母", "loc=J\n", ""},
		{"三字母", "loc=JPX\n", ""},
		{"非字母", "loc=12\n", ""},
		{"含符号", "loc=J-1\n", ""},
		{"HTML 错误页", "<html><body>Error</body></html>", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := parseTraceCountry(c.body); got != c.want {
				t.Errorf("parseTraceCountry() = %q, want %q", got, c.want)
			}
		})
	}
}

// TestGeoFetcherCachesWithinTTL 是配额保护的核心断言：
// 心跳每 3 秒一次，TTL 内必须只发一次外部请求。
func TestGeoFetcherCachesWithinTTL(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte("loc=JP\ncolo=NRT\n"))
	}))
	defer srv.Close()

	g := newGeoFetcher()
	g.client = srv.Client()
	g.endpoint = srv.URL

	// 模拟 20 次心跳
	for i := 0; i < 20; i++ {
		if got := g.CountryCode(context.Background(), "203.0.113.1"); got != "JP" {
			t.Fatalf("第 %d 次应返回 JP, got %q", i+1, got)
		}
	}
	total := calls.Load()
	if total != 1 {
		t.Fatalf("TTL 内应只请求 1 次, got %d（每 3 秒打一次会打爆外部服务）", total)
	}
	t.Logf("20 次心跳仅发起 %d 次外部请求", total)
}

// TestGeoFetcherRefetchesWhenIPChanges 确认出口 IP 变化会立即失效缓存：
// 节点漂移到新机房时，国家可能已变。
func TestGeoFetcherRefetchesWhenIPChanges(t *testing.T) {
	var calls atomic.Int32
	var loc atomic.Value
	loc.Store("JP")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte("loc=" + loc.Load().(string) + "\n"))
	}))
	defer srv.Close()

	g := newGeoFetcher()
	g.client = srv.Client()
	g.endpoint = srv.URL

	if got := g.CountryCode(context.Background(), "203.0.113.1"); got != "JP" {
		t.Fatalf("首次应返回 JP, got %q", got)
	}
	loc.Store("SG")
	// IP 未变时命中缓存，仍返回旧值
	if got := g.CountryCode(context.Background(), "203.0.113.1"); got != "JP" {
		t.Fatalf("IP 未变时应命中缓存, got %q", got)
	}
	// IP 变了 → 重新查
	if got := g.CountryCode(context.Background(), "198.51.100.9"); got != "SG" {
		t.Fatalf("IP 变更后应重新查询并返回 SG, got %q", got)
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("IP 变更应触发第2 次请求, got %d", n)
	}
}

// TestGeoFetcherKeepsOldValueOnFailure 锁定「失败保留旧值」：
// 一次网络抖动不该让节点列表上的国旗消失。
func TestGeoFetcherKeepsOldValueOnFailure(t *testing.T) {
	var fail atomic.Bool
	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if fail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("loc=JP\n"))
	}))
	defer srv.Close()

	g := newGeoFetcher()
	g.client = srv.Client()
	g.endpoint = srv.URL

	if got := g.CountryCode(context.Background(), "203.0.113.1"); got != "JP" {
		t.Fatalf("首次应成功, got %q", got)
	}

	fail.Store(true)
	// 让缓存过期以触发重试
	g.mu.Lock()
	g.fetchedAt = time.Now().Add(-geoCacheTTL - time.Minute)
	g.mu.Unlock()

	if got := g.CountryCode(context.Background(), "203.0.113.1"); got != "JP" {
		t.Fatalf("失败时应保留旧值, got %q", got)
	}
	t.Logf("外部故障后仍返回旧国旗（累计 %d 次请求）", calls.Load())
}

// TestGeoFetcherEmptyOnInitialFailure 确认首次失败返回空串而非报错：
// 上报空值时服务端会跳过更新，既有数据不受影响。
func TestGeoFetcherEmptyOnInitialFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	g := newGeoFetcher()
	g.client = srv.Client()
	g.endpoint = srv.URL

	if got := g.CountryCode(context.Background(), "203.0.113.1"); got != "" {
		t.Fatalf("首次失败应返回空串, got %q", got)
	}
}

// TestGeoFetcherIgnoresGarbageResponse 确认异常响应不会被当成国家码。
func TestGeoFetcherIgnoresGarbageResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>403 Forbidden</html>"))
	}))
	defer srv.Close()

	g := newGeoFetcher()
	g.client = srv.Client()
	g.endpoint = srv.URL

	if got := g.CountryCode(context.Background(), "203.0.113.1"); got != "" {
		t.Fatalf("HTML 响应不应被解析为国家码, got %q", got)
	}
}

// TestGeoFetcherRespectsContextCancellation 确认上下文取消能及时中止。
func TestGeoFetcherRespectsContextCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
		_, _ = w.Write([]byte("loc=JP\n"))
	}))
	defer srv.Close()

	g := newGeoFetcher()
	g.client = srv.Client()
	g.endpoint = srv.URL

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 立即取消

	start := time.Now()
	got := g.CountryCode(ctx, "203.0.113.1")
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("上下文已取消却耗时 %v，说明请求未被中止", elapsed)
	}
	if got != "" {
		t.Errorf("取消后应返回空串, got %q", got)
	}
}

// TestGeoFetcherBackoffAfterFailure 锁定失败退避——这是心跳稳定性的关键：
//
// cloudflare.com 不可达的网络（出口过滤、DNS 污染）里，若无退避，fetch 失败
// 不更新时间戳，每 3 秒的心跳都会先同步等满 5 秒超时才发报告，心跳节奏从
// 3s 永久退化到 8s。退避窗口内必须零请求；出口 IP 变化属于新信息，应清除
// 退避并立即重查。
func TestGeoFetcherBackoffAfterFailure(t *testing.T) {
	var fail atomic.Bool
	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("loc=JP\n"))
	}))
	defer srv.Close()

	g := newGeoFetcher()
	g.client = srv.Client()
	g.endpoint = srv.URL

	// 首次失败：返回空串（服务端收到空值会跳过更新，既有数据不受影响）
	fail.Store(true)
	if got := g.CountryCode(context.Background(), "203.0.113.1"); got != "" {
		t.Fatalf("首次失败应返回空串, got %q", got)
	}

	// 退避窗口内模拟 5 次心跳：不得发起任何新请求
	for i := 0; i < 5; i++ {
		if got := g.CountryCode(context.Background(), "203.0.113.1"); got != "" {
			t.Fatalf("退避窗口内应返回缓存值（空）, got %q", got)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("退避窗口内不应发起新请求（每 3 秒撞一次不可达端点=心跳被拖垮）, got %d", n)
	}

	// 出口 IP 变化 = 新信息：清除退避，立即重查
	fail.Store(false)
	if got := g.CountryCode(context.Background(), "198.51.100.9"); got != "JP" {
		t.Fatalf("IP 变化应清除退避并立即重查到 JP, got %q", got)
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("IP 变化应触发第 2 次请求, got %d", n)
	}
}

// TestGeoFetcherBackoffOnGarbageResponse 锁定「200+垃圾响应」也进入退避：
// 被劫持/门户页会返回 200 与 HTML 正文——它没有 err，但和超时一样不可自愈，
// 不退避的话每 3 秒的心跳都会重试一个注定无效的端点。
func TestGeoFetcherBackoffOnGarbageResponse(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte("<html>403 Forbidden</html>"))
	}))
	defer srv.Close()

	g := newGeoFetcher()
	g.client = srv.Client()
	g.endpoint = srv.URL

	if got := g.CountryCode(context.Background(), "203.0.113.1"); got != "" {
		t.Fatalf("垃圾响应不应被解析为国家码, got %q", got)
	}
	for i := 0; i < 3; i++ {
		_ = g.CountryCode(context.Background(), "203.0.113.1")
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("垃圾响应同样应触发退避（首次后零请求）, got %d", n)
	}
}

// TestGeoFetcherConcurrentSafe 确认并发调用无数据竞争。
// 心跳与 IP 探测在不同 goroutine 中运行。需配合 -race。
func TestGeoFetcherConcurrentSafe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("loc=JP\n"))
	}))
	defer srv.Close()

	g := newGeoFetcher()
	g.client = srv.Client()
	g.endpoint = srv.URL

	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func(i int) {
			defer func() { done <- struct{}{} }()
			for j := 0; j < 20; j++ {
				_ = g.CountryCode(context.Background(), "203.0.113.1")
			}
		}(i)
	}
	for i := 0; i < 8; i++ {
		<-done
	}
}

// TestGeoFetcherEmptyPublicIPPreservesIPAnchor 确认 publicIP 为空时的成功探测不会清空 IP 锚点。
func TestGeoFetcherEmptyPublicIPPreservesIPAnchor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("loc=JP\n"))
	}))
	defer srv.Close()

	g := newGeoFetcher()
	g.client = srv.Client()
	g.endpoint = srv.URL

	// 首次探测带 IP
	if got := g.CountryCode(context.Background(), "1.2.3.4"); got != "JP" {
		t.Fatalf("got %q, want JP", got)
	}
	if g.ip != "1.2.3.4" {
		t.Fatalf("g.ip 应记录初始 IP 1.2.3.4, got %q", g.ip)
	}

	// 模拟过期后传入空 IP 探测成功
	g.fetchedAt = time.Time{}
	if got := g.CountryCode(context.Background(), ""); got != "JP" {
		t.Fatalf("got %q, want JP", got)
	}
	if g.ip != "1.2.3.4" {
		t.Fatalf("传入空 publicIP 成功时不应清空既有 IP 锚点，实际: %q", g.ip)
	}
}
