package subscriber

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"qy-dash/internal/model"
)

// ============================================================
// 订阅访问命中统计测试
//
// 缺陷：hit_count 只在慢路径（重建）累加，缓存命中的快路径直接 return，
// 于是「命中统计」实际记录的是「重建次数」——实测 20 次请求后 hit_count=1。
// 而前端显示的是「命中 N 次」，口径完全不符。
//
// 附带问题：每次计数都写一次 SQLite，而本项目 SetMaxOpenConns(1)，
// 会与缓存读取争抢唯一连接。修复改为内存累加 + 随 tick 批量落库。
// ============================================================

// TestHitCountCountsEveryServe 确认每次成功服务都被计数（含缓存命中）。
func TestHitCountCountsEveryServe(t *testing.T) {
	f := newMgrFixture(t)
	url := f.newUpstream(t, b64Sub("vless://u1@a.example.com:443#A"))
	src := f.seedRemoteSource(t, "机场A", url, 0)
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatal(err)
	}
	out := &model.SubscriptionOutput{
		Name: "输出", Token: "tok_hits", Format: model.OutputFormatV2ray,
		SourceIDs: []string{src.ID}, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatal(err)
	}

	const requests = 20
	for i := 0; i < requests; i++ {
		if _, err := f.mgr.ServeOutput(context.Background(), out.ID, ""); err != nil {
			t.Fatalf("第 %d 次服务失败: %v", i+1, err)
		}
	}
	// 落库
	f.mgr.flushHits()

	got, err := f.outputRepo.GetByID(out.ID)
	if err != nil || got == nil {
		t.Fatalf("读取输出失败: %v", err)
	}
	if got.HitCount != requests {
		t.Fatalf("命中数应为 %d（每次成功服务都计）, got %d —— 统计口径仍是「重建次数」", requests, got.HitCount)
	}
	if got.LastAccessAt == nil {
		t.Fatalf("last_access_at 应被刷新")
	}
}

// TestHitCountNotInflatedByFailedServe 确认真正失败的服务不计入命中。
//
// 用「上游 500 → 全部源失败 → ServeOutput 返回错误」构造失败。
// 注意：引用一个不存在的源 ID 不会失败，而是静默产出空订阅并被计数——
// 那是另一个已知的遗留问题（引用存在性未校验），不在本用例范围内。
func TestHitCountNotInflatedByFailedServe(t *testing.T) {
	f := newMgrFixture(t)
	f.newUpstreamWithStatus(t, http.StatusInternalServerError)
	src := f.seedRemoteSource(t, "故障源", f.failingUpstreamURL, 0)

	out := &model.SubscriptionOutput{
		Name: "输出", Token: "tok_fail", Format: model.OutputFormatV2ray,
		SourceIDs: []string{src.ID}, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatal(err)
	}

	if _, err := f.mgr.ServeOutput(context.Background(), out.ID, ""); err == nil {
		t.Fatalf("上游全部失败时应返回错误")
	}
	f.mgr.flushHits()

	got, _ := f.outputRepo.GetByID(out.ID)
	if got.HitCount != 0 {
		t.Fatalf("失败的服务不应计入命中, got %d", got.HitCount)
	}
}

// TestHitCounterAccumulatesAndDrains 验证内存计数器的累加与取出语义。
func TestHitCounterAccumulatesAndDrains(t *testing.T) {
	c := newHitCounter()

	c.add("o1", 1)
	c.add("o1", 1)
	c.add("o2", 1)
	c.add("", 1)   // 空 ID 忽略
	c.add("o1", 0) // 0 忽略

	pending := c.drain()
	if pending["o1"] != 2 || pending["o2"] != 1 {
		t.Fatalf("累加结果错误: %+v", pending)
	}
	if len(pending) != 2 {
		t.Fatalf("不应出现空 ID 条目: %+v", pending)
	}
	// drain 后应清空
	if again := c.drain(); len(again) != 0 {
		t.Fatalf("drain 后应清空, got %+v", again)
	}
	// 继续累加不受影响
	c.add("o1", 5)
	if got := c.drain(); got["o1"] != 5 {
		t.Fatalf("drain 后继续累加异常: %+v", got)
	}
}

// TestHitCounterConcurrentAdd 确认并发累加不丢计数。
func TestHitCounterConcurrentAdd(t *testing.T) {
	c := newHitCounter()
	const goroutines, per = 8, 100

	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < per; i++ {
				c.add("o1", 1)
			}
		}()
	}
	wg.Wait()

	got := c.drain()
	if got["o1"] != goroutines*per {
		t.Fatalf("并发累加丢失计数: got %d, want %d", got["o1"], goroutines*per)
	}
}

// TestFlushHitsAccumulatesAcrossCycles 确认多轮 tick 的计数会正确累加落库，
// 且 drain 后不重复计数。
func TestFlushHitsAccumulatesAcrossCycles(t *testing.T) {
	f := newMgrFixture(t)
	out := &model.SubscriptionOutput{
		Name: "输出", Token: "tok_cycles", Format: model.OutputFormatV2ray,
		SourceIDs: []string{}, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatal(err)
	}

	// 第一轮
	f.mgr.hits.add(out.ID, 3)
	f.mgr.flushHits()
	got, _ := f.outputRepo.GetByID(out.ID)
	if got.HitCount != 3 {
		t.Fatalf("第一轮应落库 3 次, got %d", got.HitCount)
	}

	// 第二轮：应累加而非覆盖
	f.mgr.hits.add(out.ID, 4)
	f.mgr.flushHits()
	got2, _ := f.outputRepo.GetByID(out.ID)
	if got2.HitCount != 7 {
		t.Fatalf("第二轮应累加为 7, got %d", got2.HitCount)
	}

	// 空轮询不应改动计数
	f.mgr.flushHits()
	got3, _ := f.outputRepo.GetByID(out.ID)
	if got3.HitCount != 7 {
		t.Fatalf("空轮询不应改动计数, got %d", got3.HitCount)
	}
}

// TestHitCountDoesNotBreakCacheKey 确认计数不刷新 updated_at——
// 否则每次命中都会改变内容派生的缓存键，导致缓存永不命中。
func TestHitCountDoesNotBreakCacheKey(t *testing.T) {
	f := newMgrFixture(t)
	url := f.newUpstream(t, b64Sub("vless://u1@a.example.com:443#A"))
	src := f.seedRemoteSource(t, "机场A", url, 0)
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatal(err)
	}
	out := &model.SubscriptionOutput{
		Name: "输出", Token: "tok_key", Format: model.OutputFormatV2ray,
		SourceIDs: []string{src.ID}, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatal(err)
	}

	if _, err := f.mgr.ServeOutput(context.Background(), out.ID, ""); err != nil {
		t.Fatal(err)
	}
	fetched, _ := f.outputRepo.GetByID(out.ID)
	updatedBefore := fetched.UpdatedAt

	f.mgr.hits.add(out.ID, 5)
	f.mgr.flushHits()

	after, _ := f.outputRepo.GetByID(out.ID)
	if !after.UpdatedAt.Equal(updatedBefore) {
		t.Fatalf("计数不应改动 updated_at（它参与缓存键）: %v → %v", updatedBefore, after.UpdatedAt)
	}
	keyBefore, err := f.mgr.cacheKey(fetched, nil, model.OutputFormatV2ray)
	if err != nil {
		t.Fatal(err)
	}
	fetched2, _ := f.outputRepo.GetByID(out.ID)
	keyAfter, err := f.mgr.cacheKey(fetched2, nil, model.OutputFormatV2ray)
	if err != nil {
		t.Fatal(err)
	}
	if keyBefore != keyAfter {
		t.Fatalf("计数后缓存键发生变化，缓存将永不命中")
	}
}

// TestPublicEndpointCountsEveryRequest 端到端确认公开端点的每次请求都被计数。
func TestPublicEndpointCountsEveryRequest(t *testing.T) {
	f := newMgrFixture(t)
	url := f.newUpstream(t, b64Sub("vless://u1@a.example.com:443#A"))
	src := f.seedRemoteSource(t, "机场A", url, 0)
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatal(err)
	}
	out := &model.SubscriptionOutput{
		Name: "输出", Token: "tok_http_hits", Format: model.OutputFormatV2ray,
		SourceIDs: []string{src.ID}, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatal(err)
	}

	const requests = 5
	for i := 0; i < requests; i++ {
		if _, err := f.mgr.ServeOutput(context.Background(), out.ID, ""); err != nil {
			t.Fatalf("第 %d 次服务失败: %v", i+1, err)
		}
	}
	f.mgr.flushHits()

	got, _ := f.outputRepo.GetByID(out.ID)
	if got.HitCount != requests {
		t.Fatalf("公开端点式访问 %d 次应计 %d, got %d", requests, requests, got.HitCount)
	}
}
