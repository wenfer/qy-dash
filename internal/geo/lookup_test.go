package geo

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"qy-xray/internal/model"
	"qy-xray/internal/store"
)

// ============================================================
// GeoIP 查询与调度策略
//
// 配额是硬约束：ip-api.com 免费额度 45 次/分钟/IP。
// 因此本文件的核心断言不是「能查到」，而是「不该查时绝不查」。
// ============================================================

// TestLookupRejectsNonPublicIP 确认非公网 IP被拒绝。
// 关键点：拒绝必须发生在发起请求**之前**，
// 否则每次巡检都会把内网地址发给第三方并消耗配额。
func TestLookupRejectsNonPublicIP(t *testing.T) {
	cases := []string{
		"127.0.0.1",
		"10.0.0.1",
		"192.168.1.1",
		"172.16.0.1",
		"::1",
		"fe80::1",
		"169.254.1.1",
		"",
		"   ",
		"not-an-ip",
		"999.999.999.999",
	}
	for _, ip := range cases {
		t.Run(ip, func(t *testing.T) {
			// 若真的发起了请求，normalizePublicIP 会在网络层卡住；
			// 返回极快说明是本地校验直接拒绝。
			start := time.Now()
			_, err := Lookup(context.Background(), ip)
			elapsed := time.Since(start)
			if err == nil {
				t.Fatalf("非公网 IP %q 竟被接受", ip)
			}
			if elapsed > 50*time.Millisecond {
				t.Errorf("拒绝耗时 %v，疑似发起了外部请求后才失败", elapsed)
			}
		})
	}
}

// newTestServer 造一台带出口 IP 的服务器。
func newTestServer(t *testing.T, repo *store.ServerRepository, name, ipv4 string) *model.Server {
	t.Helper()
	s := &model.Server{
		Name:         name,
		Host:         "10.0.0.1",
		SSHPort:      22,
		AuthType:     model.AuthTypePassword,
		SSHUser:      "root",
		NetworkType:  model.NetworkTypeDualStack,
		DetectedIPv4: ipv4,
	}
	if err := repo.Create(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func newTestStore(t *testing.T) (*store.ServerRepository, func()) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.InitDB(filepath.Join(dir, "geo.db"))
	if err != nil {
		t.Fatal(err)
	}
	return store.NewServerRepository(db), func() { db.Close() }
}

// stubLookup 记录调用次数的假查询实现。
type stubLookup struct {
	calls    atomic.Int32
	cc       string
	err      error
	lastIP   atomic.Value
	returnCN bool
}

func (s *stubLookup) fn(_ context.Context, ip string) (*LookupResult, error) {
	s.calls.Add(1)
	s.lastIP.Store(ip)
	if s.err != nil {
		return nil, s.err
	}
	return &LookupResult{Query: ip, Status: "success", CountryCode: s.cc}, nil
}

// TestResolveAllQueriesOnceWhenUnresolved 确认从未解析过的节点会被查一次。
func TestResolveAllQueriesOnceWhenUnresolved(t *testing.T) {
	repo, cleanup := newTestStore(t)
	defer cleanup()
	newTestServer(t, repo, "未解析节点", "203.0.113.10")

	stub := &stubLookup{cc: "JP"}
	r := NewResolver(repo, stub.fn)

	n, err := r.ResolveAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("应解析 1 个节点, got %d", n)
	}
	if got := stub.calls.Load(); got != 1 {
		t.Fatalf("应恰好调用 1 次查询, got %d", got)
	}

	s, _ := repo.GetByID(mustListOne(t, repo).ID)
	if s.CountryCode != "JP" {
		t.Errorf("国家码未写入: %q", s.CountryCode)
	}
	if s.CountryName != "日本" {
		t.Errorf("中文名未由本地词表给出, got %q", s.CountryName)
	}
	if s.GeoResolvedIP != "203.0.113.10" {
		t.Errorf("应记录解析所用的 IP, got %q", s.GeoResolvedIP)
	}
	if s.GeoResolvedAt == nil {
		t.Error("应记录解析时间")
	}
}

// TestResolveAllIsIdempotent 是配额保护的核心断言：
// 连续多轮巡检中，已解析且 IP 未变的节点**不得再发起任何查询**。
func TestResolveAllIsIdempotent(t *testing.T) {
	repo, cleanup := newTestStore(t)
	defer cleanup()
	for i, ip := range []string{"203.0.113.1", "203.0.113.2", "203.0.113.3"} {
		newTestServer(t, repo, string(rune('A'+i))+"节点", ip)
	}

	stub := &stubLookup{cc: "SG"}
	r := NewResolver(repo, stub.fn)

	if _, err := r.ResolveAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := stub.calls.Load()
	if first != 3 {
		t.Fatalf("首轮应查询 3 次, got %d", first)
	}

	// 再跑 20 轮，模拟长时间运行
	for i := 0; i < 20; i++ {
		if _, err := r.ResolveAll(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got := stub.calls.Load(); got != first {
		t.Fatalf("IP 未变时仍在重复查询: %d → %d（配额会被打爆）", first, got)
	}
	t.Logf("20 轮巡检零额外查询（累计 %d 次）", first)
}

// TestResolveAgainWhenIPChanges 确认 IP 变更会触发重新解析。
func TestResolveAgainWhenIPChanges(t *testing.T) {
	repo, cleanup := newTestStore(t)
	defer cleanup()
	srv := newTestServer(t, repo, "会换IP", "203.0.113.1")

	stub := &stubLookup{cc: "JP"}
	r := NewResolver(repo, stub.fn)

	if _, err := r.ResolveAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if stub.calls.Load() != 1 {
		t.Fatalf("首轮应查 1 次, got %d", stub.calls.Load())
	}

	// Agent 心跳报告了新的出口 IP
	srv.DetectedIPv4 = "198.51.100.9"
	if err := repo.Update(srv); err != nil {
		t.Fatal(err)
	}

	n, err := r.ResolveAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || stub.calls.Load() != 2 {
		t.Fatalf("IP 变更后应重新解析: resolved=%d calls=%d", n, stub.calls.Load())
	}
	if got := stub.lastIP.Load().(string); got != "198.51.100.9" {
		t.Errorf("应查询新的 IP, got %q", got)
	}
}

// TestResolveAgainAfterTTL 确认 7 天兜底重查生效。
func TestResolveAgainAfterTTL(t *testing.T) {
	repo, cleanup := newTestStore(t)
	defer cleanup()
	srv := newTestServer(t, repo, "旧数据", "203.0.113.1")

	stub := &stubLookup{cc: "JP"}
	r := NewResolver(repo, stub.fn)
	r.ttl = time.Hour // 缩短便于测试

	if _, err := r.ResolveAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if stub.calls.Load() != 1 {
		t.Fatalf("首轮应查 1 次, got %d", stub.calls.Load())
	}

	// 把解析时间拨到 TTL 之前
	old := time.Now().Add(-2 * time.Hour)
	if err := repo.UpdateGeo(srv.ID, "JP", "日本", "203.0.113.1", old); err != nil {
		t.Fatal(err)
	}

	if _, err := r.ResolveAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if stub.calls.Load() != 2 {
		t.Fatalf("超过 TTL 后应重新解析, calls=%d", stub.calls.Load())
	}
}

// TestSkipsServerWithoutIPv4 确认没有出口 IP 的节点不会被查询。
func TestSkipsServerWithoutIPv4(t *testing.T) {
	repo, cleanup := newTestStore(t)
	defer cleanup()
	newTestServer(t, repo, "尚未上线", "") // Agent 还没探测到 IP

	stub := &stubLookup{cc: "JP"}
	r := NewResolver(repo, stub.fn)

	n, err := r.ResolveAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 || stub.calls.Load() != 0 {
		t.Fatalf("无出口 IP 时不应查询: resolved=%d calls=%d", n, stub.calls.Load())
	}
}

// TestFailureKeepsOldValue 是验收清单第 4 条：
// GeoIP 服务不可用时，**保留旧国旗**，不清空、不报错刷屏。
func TestFailureKeepsOldValue(t *testing.T) {
	repo, cleanup := newTestStore(t)
	defer cleanup()
	srv := newTestServer(t, repo, "已有国旗", "203.0.113.1")

	// 先成功解析一次
	okStub := &stubLookup{cc: "JP"}
	r1 := NewResolver(repo, okStub.fn)
	if _, err := r1.ResolveAll(context.Background()); err != nil {
		t.Fatal(err)
	}

	// 出口 IP 变了，但查询失败
	srv.DetectedIPv4 = "198.51.100.77"
	if err := repo.Update(srv); err != nil {
		t.Fatal(err)
	}
	failStub := &stubLookup{err: errors.New("GeoIP 服务不可用")}
	r2 := NewResolver(repo, failStub.fn)

	n, err := r2.ResolveAll(context.Background())
	if err != nil {
		t.Fatalf("单个节点解析失败不应导致整轮报错: %v", err)
	}
	if n != 0 {
		t.Fatalf("失败时不应计为已解析, got %d", n)
	}

	after, _ := repo.GetByID(srv.ID)
	if after.CountryCode != "JP" {
		t.Errorf("失败后旧国旗被清空了: %q", after.CountryCode)
	}
	if after.CountryName != "日本" {
		t.Errorf("失败后旧中文名被清空了: %q", after.CountryName)
	}
}

// TestFailureBackoffBlocksRetries 确认失败退避生效：
// 服务不可用时不应每个巡检周期都重试。
func TestFailureBackoffBlocksRetries(t *testing.T) {
	repo, cleanup := newTestStore(t)
	defer cleanup()
	newTestServer(t, repo, "持续失败", "203.0.113.1")

	stub := &stubLookup{err: errors.New("boom")}
	r := NewResolver(repo, stub.fn)

	for i := 0; i < 10; i++ {
		if _, err := r.ResolveAll(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	total := stub.calls.Load()
	if total != 1 {
		t.Fatalf("退避期间应只查 1 次, got %d", total)
	}
	t.Logf("连续 10 轮巡检仅发起 %d 次查询", total)
}

// TestBackoffIsExponential 验证退避时长随失败次数增长。
func TestBackoffIsExponential(t *testing.T) {
	repo, cleanup := newTestStore(t)
	defer cleanup()
	srv := newTestServer(t, repo, "退避递增", "203.0.113.1")

	r := NewResolver(repo, (&stubLookup{err: errors.New("x")}).fn)

	r.recordFailure(srv.ID)
	first := time.Until(r.failureNextTryAt(srv.ID))
	r.recordFailure(srv.ID)
	second := time.Until(r.failureNextTryAt(srv.ID))
	r.recordFailure(srv.ID)
	third := time.Until(r.failureNextTryAt(srv.ID))

	if second <= first {
		t.Errorf("退避未递增: %v → %v", first, second)
	}
	if third <= second {
		t.Errorf("退避未递增: %v → %v", second, third)
	}
	if third > failureBackoffMax {
		t.Errorf("退避未封顶: %v > %v", third, failureBackoffMax)
	}
	t.Logf("退避序列: %v → %v → %v", first, second, third)
}

// TestContextCancellationStopsLoop 确认取消后立即停止。
func TestContextCancellationStopsLoop(t *testing.T) {
	repo, cleanup := newTestStore(t)
	defer cleanup()
	for i := 0; i < 5; i++ {
		newTestServer(t, repo, string(rune('A'+i))+"节点", "203.0.113.1")
	}
	stub := &stubLookup{cc: "JP"}
	r := NewResolver(repo, stub.fn)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n, err := r.ResolveAll(ctx)
	if err != context.Canceled {
		t.Fatalf("取消后应返回 context.Canceled, got %v", err)
	}
	if stub.calls.Load() != 0 {
		t.Errorf("取消后不应再发起查询, got %d", stub.calls.Load())
	}
	_ = n
}

// mustListOne 取第一台服务器，测试辅助。
func mustListOne(t *testing.T, repo *store.ServerRepository) *model.Server {
	t.Helper()
	list, err := repo.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) == 0 {
		t.Fatal("期望至少一台服务器")
	}
	return list[0]
}
