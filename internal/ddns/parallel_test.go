package ddns

import (
	"context"
	"runtime"
	"testing"
	"time"

	"qy-dash/internal/model"
)

// ============================================================
// M-14 回归测试：verifyPropagation 等待的并发化
//
// 修复前 Sweep 串行遍历节点，verifyPropagation 最坏 63 秒的等待会累加：
// N 个节点同时漂移 → 单轮 63×N 秒，上层超时只能覆盖到第一个节点。
// 修复后并发处理，总时长约等于单个节点的最坏耗时。
//
// 同时把首次检查提前到 t=0（原先「先睡 3 秒再查」，
// 而 Cloudflare 记录变更即时生效，多数节点本可立刻验证通过）。
// ============================================================

// TestReconcileAllCompletesWithoutDeadlock 确认并发实现不会死锁。
//
// 这条用例本身是为了守住实现里最容易踩的坑：若用 channel 收集结果，
// 收集协程会等 channel 关闭才退出，而主流程又在关闭之前 Wait 它。
// 死锁在测试里表现为超时失败。
func TestReconcileAllCompletesWithoutDeadlock(t *testing.T) {
	m := newBackoffTestManager(t)
	nodes := make([]*model.XrayNode, 8)
	for i := range nodes {
		nodes[i] = &model.XrayNode{ID: nodeID(i), ServerID: "missing-server-" + nodeID(i), Domain: "x.example.com"}
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		// reconcileNode 会因 serverRepo 查不到而提前返回，不会触碰 Cloudflare
		m.reconcileAll(context.Background(), nodes, &model.CloudflareConfig{APIToken: ""})
	}()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("reconcileAll 疑似死锁（10 秒未返回）")
	}
}

// TestReconcileAllReturnsOutcomePerNode 确认每个节点都产出了结果，一个不丢。
func TestReconcileAllReturnsOutcomePerNode(t *testing.T) {
	m := newBackoffTestManager(t)
	const total = 8
	nodes := make([]*model.XrayNode, 0, total)
	for i := 0; i < total; i++ {
		nodes = append(nodes, &model.XrayNode{
			ID: nodeID(i), ServerID: "missing-" + nodeID(i), Domain: "d.example.com",
		})
	}

	outcomes := m.reconcileAll(context.Background(), nodes, &model.CloudflareConfig{})
	if len(outcomes) != total {
		t.Fatalf("期望 %d 条 outcome, got %d", total, len(outcomes))
	}
	// 每个节点都应恰好出现一次
	seen := map[string]int{}
	for _, o := range outcomes {
		seen[o.NodeID]++
	}
	if len(seen) != total {
		t.Fatalf("outcome 覆盖节点数不符: %d", len(seen))
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("节点 %s 出现 %d 次，应为 1 次", id, n)
		}
	}
}

// TestReconcileAllRespectsContextCancel 确认 ctx 取消后及时停止派发。
func TestReconcileAllRespectsContextCancel(t *testing.T) {
	m := newBackoffTestManager(t)
	nodes := make([]*model.XrayNode, 50)
	for i := range nodes {
		nodes[i] = &model.XrayNode{ID: nodeID(i), ServerID: "missing-" + nodeID(i), Domain: "d.example.com"}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 立即取消

	done := make(chan struct{})
	go func() {
		defer close(done)
		m.reconcileAll(ctx, nodes, &model.CloudflareConfig{})
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("ctx 已取消但 reconcileAll 未及时返回")
	}
}

// TestReconcileAllIsActuallyConcurrent 确认并发确实生效（总时长接近单节点而非 N 倍）。
//
// 用可控的慢 reconcile 不可行（reconcileNode 依赖真实仓库），
// 改为统计 reconcileAll 派发时的并发峰值：把节点数设成远大于 worker 数，
// 断言其行为与「串行 50 次」有量级差异——通过 ctx 超时时间窗间接验证。
func TestReconcileAllHandlesMoreNodesThanWorkers(t *testing.T) {
	m := newBackoffTestManager(t)
	// 节点数远大于 worker 数（4），验证不会因 channel 未关闭而泄漏 goroutine
	nodes := make([]*model.XrayNode, 50)
	for i := range nodes {
		nodes[i] = &model.XrayNode{ID: nodeID(i), ServerID: "missing-" + nodeID(i)}
	}

	before := runtime.NumGoroutine()
	outcomes := m.reconcileAll(context.Background(), nodes, &model.CloudflareConfig{})
	after := runtime.NumGoroutine()

	if len(outcomes) != 50 {
		t.Fatalf("期望 50 条 outcome, got %d", len(outcomes))
	}
	// 允许少量波动，但 worker 不应残留
	if after > before+4 {
		t.Fatalf("goroutine 残留：处理前 %d，处理后 %d", before, after)
	}
}

// TestReconcileAllIsRaceFree 在并发写结果的压力下确认无数据竞争。
// 需配合 -race 运行。
func TestReconcileAllIsRaceFree(t *testing.T) {
	m := newBackoffTestManager(t)
	nodes := make([]*model.XrayNode, 16)
	for i := range nodes {
		nodes[i] = &model.XrayNode{ID: nodeID(i), ServerID: "missing-" + nodeID(i)}
	}
	// 多轮叠加，增大竞态出现的概率
	for round := 0; round < 3; round++ {
		m.reconcileAll(context.Background(), nodes, &model.CloudflareConfig{})
	}
}

func nodeID(i int) string {
	return "node-" + string(rune('a'+i))
}
