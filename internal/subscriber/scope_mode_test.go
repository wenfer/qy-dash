package subscriber

import (
	"testing"

	"qy-dash/internal/model"
)

// ============================================================
// 范围模式（scope_mode）持久化后的选择器语义
//
// scope_mode 曾只存在于前端规则编辑器的组件 state 里，从未随方案落库，
// 导致用户选了「全部节点 / 仅自建 / 条件筛选」保存后刷新就回退。字段补上后
// 必须由 compileSelector 真正兑现，否则「存了但仍不生效」。这里锁定三种模式
// 的边界，并确认不带该字段的旧数据仍走原有推断逻辑。
// ============================================================

func cleanProxy(name string) clashProxy {
	return clashProxy{Name: name, Server: "1.1.1.1", Port: 443, Type: "vless", IsAlive: true}
}

func TestCompileSelectorScopeMode(t *testing.T) {
	t.Run("all 覆盖残留包含规则但仍执行排除", func(t *testing.T) {
		sel, err := compileSelector(model.ProxyGroupDef{
			Name: "Google", ScopeMode: "all",
			Filter: `(?i)US`, Exclude: `(?i)CN`,
		})
		if err != nil {
			t.Fatalf("不该报错: %v", err)
		}
		if !sel.matches(cleanProxy("东京 01")) {
			t.Error("all 模式应无视残留的包含正则，匹配任意节点")
		}
		if sel.matches(cleanProxy("北京 CN 01")) {
			t.Error("all 模式仍须执行排除正则")
		}
	})

	t.Run("self 只纳入自建节点", func(t *testing.T) {
		sel, err := compileSelector(model.ProxyGroupDef{Name: "任意名字", ScopeMode: "self"})
		if err != nil {
			t.Fatalf("不该报错: %v", err)
		}
		if !sel.OnlySelfBuilt {
			t.Error("self 模式必须置 OnlySelfBuilt，否则会把机场节点也纳入")
		}
	})

	t.Run("rule 且未配置条件时不匹配任何底层节点", func(t *testing.T) {
		sel, err := compileSelector(model.ProxyGroupDef{Name: "筛选组", ScopeMode: "rule"})
		if err != nil {
			t.Fatalf("不该报错: %v", err)
		}
		if sel == nil {
			t.Fatal("应返回选择器而不是nil")
		}
		if sel.matches(cleanProxy("任意节点")) {
			t.Error("显式条件筛选模式却没写条件，不能悄悄退化成全选")
		}
	})

	t.Run("rule 无条件但有显式成员视为纯组合组", func(t *testing.T) {
		sel, err := compileSelector(model.ProxyGroupDef{
			Name: "总开关", ScopeMode: "rule", Includes: []string{"DIRECT", "别的组"},
		})
		if err != nil {
			t.Fatalf("不该报错: %v", err)
		}
		if sel != nil {
			t.Error("纯组合组不应纳入底层节点，选择器应为 nil")
		}
	})

	t.Run("旧数据无 scope_mode 仍按原逻辑全选", func(t *testing.T) {
		sel, err := compileSelector(model.ProxyGroupDef{Name: "老方案组"})
		if err != nil {
			t.Fatalf("不该报错: %v", err)
		}
		if sel == nil || !sel.matches(cleanProxy("任意节点")) {
			t.Error("旧数据不应因新增字段改变行为")
		}
	})
}
