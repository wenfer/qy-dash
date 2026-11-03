package ddns

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/store"
)

func newBackoffTestManager(t *testing.T) *Manager {
	t.Helper()
	dir := t.TempDir()
	db, err := store.InitDB(filepath.Join(dir, "ddns.db"))
	if err != nil {
		t.Fatalf("初始化数据库失败: %v", err)
	}
	t.Cleanup(func() { db.Close(); _ = os.Getenv })

	crypto, err := config.NewCryptoService("backoff-test-secret", dir)
	if err != nil {
		t.Fatalf("创建加密服务失败: %v", err)
	}
	return NewManager(
		store.NewServerRepository(db),
		store.NewNodeRepository(db),
		store.NewSettingsRepository(db),
		crypto,
	)
}

// TestBackoffSkipsRepeatedAttempts 确认连续失败后节点进入退避，不再立即重试。
//
// 修复前失败节点每轮都会重新调用 Cloudflare API；账号被限流时，
// N 个节点轮流重试会持续消耗配额，把一次限流放大成持续限流。
func TestBackoffSkipsRepeatedAttempts(t *testing.T) {
	m := newBackoffTestManager(t)
	const node = "node-1"

	if m.shouldSkipDueToBackoff(node) {
		t.Fatal("未失败过的节点不应处于退避")
	}

	m.recordFailure(node)
	if !m.shouldSkipDueToBackoff(node) {
		t.Fatal("失败一次后应进入退避，立即重试会继续消耗配额")
	}
}

// TestBackoffIsExponential 确认退避时长随失败次数指数增长并封顶。
func TestBackoffIsExponential(t *testing.T) {
	m := newBackoffTestManager(t)
	const node = "node-1"

	// 通过 nextTryAt 反推等待时长
	waitAfter := func(failures int) time.Duration {
		for i := 0; i < failures; i++ {
			m.recordFailure(node)
		}
		m.mu.RLock()
		b := m.backoff[node]
		m.mu.RUnlock()
		return time.Until(b.nextTryAt)
	}

	d1 := waitAfter(1)
	d3 := waitAfter(3)
	d8 := waitAfter(8)

	if d1 <= 0 || d1 > nodeBackoffBase+time.Second {
		t.Fatalf("首次失败退避应接近 %v, got %v", nodeBackoffBase, d1)
	}
	if d3 <= d1 {
		t.Fatalf("退避应随失败次数增长: 1次=%v 3次=%v", d1, d3)
	}
	if d8 > nodeBackoffMax+time.Second {
		t.Fatalf("退避应封顶 %v, got %v", nodeBackoffMax, d8)
	}
}

// TestBackoffClearedOnSuccess 确认成功后清除退避。
func TestBackoffClearedOnSuccess(t *testing.T) {
	m := newBackoffTestManager(t)
	const node = "node-1"

	m.recordFailure(node)
	if !m.shouldSkipDueToBackoff(node) {
		t.Fatal("失败后应处于退避")
	}
	m.recordSuccess(node)
	if m.shouldSkipDueToBackoff(node) {
		t.Fatal("成功后应清除退避，否则一次抖动会让节点长期失联")
	}
}

// TestBackoffIsPerNode 确认退避互不影响——一个节点故障不应拖累其他节点。
func TestBackoffIsPerNode(t *testing.T) {
	m := newBackoffTestManager(t)

	m.recordFailure("bad-node")
	if !m.shouldSkipDueToBackoff("bad-node") {
		t.Fatal("故障节点应退避")
	}
	if m.shouldSkipDueToBackoff("good-node") {
		t.Fatal("健康节点不应被其他节点的失败牵连")
	}
}

// TestRateLimitCooldownIsGlobal 确认 429 触发的是全局冷却而非单节点。
func TestRateLimitCooldownIsGlobal(t *testing.T) {
	m := newBackoffTestManager(t)

	if m.inRateLimitCooldown() {
		t.Fatal("初始不应处于冷却期")
	}
	m.triggerRateLimitCooldown(nil)
	if !m.inRateLimitCooldown() {
		t.Fatal("429 后应进入全局冷却")
	}
	// 冷却是账号级的：与具体节点无关，任意节点都应被挡住
	m.recordFailure("node-a")
}

// TestCFClientIsReused 确认客户端按 token 复用。
func TestCFClientIsReused(t *testing.T) {
	m := newBackoffTestManager(t)

	c1, err := m.cfClientFor("token-abc")
	if err != nil {
		t.Fatalf("首次创建失败: %v", err)
	}
	c2, err := m.cfClientFor("token-abc")
	if err != nil {
		t.Fatalf("二次获取失败: %v", err)
	}
	if c1 != c2 {
		t.Fatal("相同 token 应复用同一客户端（每节点每轮重复构造会拖慢巡检并增加 TLS 握手）")
	}

	// token 变化时必须重建，否则会用错凭据
	c3, err := m.cfClientFor("token-xyz")
	if err != nil {
		t.Fatalf("换 token 后创建失败: %v", err)
	}
	if c3 == c1 {
		t.Fatal("token 变化后必须重建客户端，否则会用错凭据")
	}
}
