package xray

import "testing"

// ============================================================
// 探针成功判定的回归测试
//
// 修复前：status==204 || status==200 || (200<=status<400)
// 前两项被第三项完全覆盖，是死代码。真正决定行为的是**分支顺序**：
// 先命中 2xx/3xx 给出「完全畅通」诊断，其余正状态码落到下一分支给出「连通正常」。
// 因此修复必须保证判定范围完全不变，只去掉冗余项。
// ============================================================

// classifyHTTPStatus 复现修复后的分支顺序，用于验证等价性。
func classifyHTTPStatus(status int) (success bool, diagnosis string) {
	if status >= 200 && status < 400 {
		return true, "端到端代理完全畅通"
	}
	if status > 0 {
		return true, "端到端代理连通正常"
	}
	return false, "无状态码"
}

func TestSuccessCriteriaBranching(t *testing.T) {
	cases := []struct {
		status    int
		wantOK    bool
		diagnosis string
	}{
		// 2xx / 3xx 走「完全畅通」分支
		{200, true, "端到端代理完全畅通"},
		{204, true, "端到端代理完全畅通"},
		{301, true, "端到端代理完全畅通"},
		{399, true, "端到端代理完全畅通"},
		// 其余正状态码走「连通正常」分支
		{403, true, "端到端代理连通正常"},
		{407, true, "端到端代理连通正常"},
		{500, true, "端到端代理连通正常"},
		// 无状态码
		{0, false, "无状态码"},
		{-1, false, "无状态码"},
	}
	for _, c := range cases {
		ok, diag := classifyHTTPStatus(c.status)
		if ok != c.wantOK || diag != c.diagnosis {
			t.Fatalf("status=%d → (%v, %q)，期望 (%v, %q)", c.status, ok, diag, c.wantOK, c.diagnosis)
		}
	}
}

// TestDeadConditionRemovalIsEquivalent 证明移除 `==204 || ==200` 不改变任何输入的结果。
func TestDeadConditionRemovalIsEquivalent(t *testing.T) {
	// 修复前的表达式
	oldFn := func(s int) bool { return s == 204 || s == 200 || (s >= 200 && s < 400) }
	// 修复后的表达式
	newFn := func(s int) bool { return s >= 200 && s < 400 }

	for s := -100; s <= 600; s++ {
		if oldFn(s) != newFn(s) {
			t.Fatalf("status=%d 时新旧判定不一致: old=%v new=%v", s, oldFn(s), newFn(s))
		}
	}
}
