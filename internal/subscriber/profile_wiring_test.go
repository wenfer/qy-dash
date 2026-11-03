package subscriber

import (
	"context"
	"strings"
	"testing"

	"qy-dash/internal/model"
)

// ============================================================
// 整形方案接线测试
//
// 前面的测试都在渲染器层面打转。这里走**真实服务路径**，证明存进库里的
// 方案确实能走到客户端手上，以及缓存键确实跟着方案变——后者漏了的后果是
// 用户改完分组，在 TTL（最长 24h）内什么都不会发生。
// ============================================================

// seedProfileOutput 建一个「一个远端源 + 可选方案」的输出。
func seedProfileOutput(t *testing.T, f *mgrFixture, token string, profileID string) *model.SubscriptionOutput {
	t.Helper()
	url := f.newUpstream(t, b64Sub(
		"vless://u1@hk01.example.com:443#%F0%9F%87%AD%F0%9F%87%B0HK01",
		"vless://u2@hk02.example.com:443#%F0%9F%87%AD%F0%9F%87%B0HK02",
		"trojan://pw@jp01.example.com:443#%F0%9F%87%AF%F0%9F%87%B5JP01",
	))
	src := f.seedRemoteSource(t, "机场A", url, 0)

	out := &model.SubscriptionOutput{
		Name: "订阅", Token: token, Format: model.OutputFormatClashMeta,
		SourceIDs: []string{src.ID}, ProfileID: profileID,
		CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}
	return out
}

// TestServeOutputUsesStoredProfile 存库的方案必须真的生效。
func TestServeOutputUsesStoredProfile(t *testing.T) {
	f := newMgrFixture(t)

	profile := &model.SubProfile{
		Name: "分地区",
		Groups: []model.ProxyGroupDef{
			{Name: "港区", Type: model.GroupTypeURLTest, Regions: []string{"HK"},
				URL: clashSpeedTestURL, Interval: 300},
			{Name: "日区", Type: model.GroupTypeURLTest, Regions: []string{"JP"},
				URL: clashSpeedTestURL, Interval: 300},
			{Name: "总出口", Type: model.GroupTypeSelect, Includes: []string{"港区", "日区", "DIRECT"}},
		},
		Rules: []string{"GEOIP,CN,DIRECT", "MATCH,总出口"},
	}
	if err := f.profileRepo.Create(profile); err != nil {
		t.Fatalf("创建方案失败: %v", err)
	}
	out := seedProfileOutput(t, f, "tok_profile_serve", profile.ID)

	served, err := f.mgr.ServeOutput(context.Background(), out.ID, "")
	if err != nil {
		t.Fatalf("服务订阅失败: %v", err)
	}
	content := served.Content

	// 自定义组名出现、默认组名消失
	for _, want := range []string{"name: 港区", "name: 日区", "name: 总出口"} {
		if !strings.Contains(content, want) {
			t.Errorf("缺少自定义策略组 %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, clashGroupMain) {
		t.Errorf("不该再出现默认组 %q —— 说明方案没被加载:\n%s", clashGroupMain, content)
	}
	// 地区选择器按节点名分流到位
	hkSection := sectionOf(content, "港区")
	if !strings.Contains(hkSection, "HK01") || !strings.Contains(hkSection, "HK02") {
		t.Errorf("港区应含两个香港节点:\n%s", hkSection)
	}
	if strings.Contains(hkSection, "JP01") {
		t.Errorf("港区不该含日本节点:\n%s", hkSection)
	}
	// 自定义规则按序输出
	for _, want := range []string{"- GEOIP,CN,DIRECT", "- MATCH,总出口"} {
		if !strings.Contains(content, want) {
			t.Errorf("缺少规则 %q:\n%s", want, content)
		}
	}
	if err := assertParseableYAML(content); err != nil {
		t.Errorf("服务出去的内容结构非法: %v", err)
	}
}

// sectionOf 截出某个策略组从它的 name 行到下一个 name 行之间的片段。
func sectionOf(content, groupName string) string {
	start := strings.Index(content, "- name: "+groupName+"\n")
	if start < 0 {
		return ""
	}
	rest := content[start+1:]
	if next := strings.Index(rest, "\n  - name: "); next >= 0 {
		return rest[:next]
	}
	return rest
}

// TestCacheKeyTracksProfile 缓存键必须跟着方案变。
//
// 漏了这条的症状极其隐蔽：用户改完分组保存成功、界面显示正常，但订阅
// 在 TTL 到期前（最长 24h）完全不变，只能以为是客户端缓存问题。
func TestCacheKeyTracksProfile(t *testing.T) {
	f := newMgrFixture(t)

	profile := &model.SubProfile{
		Name:   "初版",
		Groups: []model.ProxyGroupDef{{Name: "全部", Type: model.GroupTypeSelect}},
		Rules:  []string{"MATCH,全部"},
	}
	if err := f.profileRepo.Create(profile); err != nil {
		t.Fatalf("创建方案失败: %v", err)
	}
	out := seedProfileOutput(t, f, "tok_cachekey", profile.ID)

	rules, err := f.mgr.loadRules(out.RuleIDs)
	if err != nil {
		t.Fatalf("加载规则失败: %v", err)
	}
	keyBefore, err := f.mgr.cacheKey(out, rules, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("计算缓存键失败: %v", err)
	}

	// 改方案 → 键必须变
	profile.Groups = append(profile.Groups, model.ProxyGroupDef{
		Name: "新增组", Type: model.GroupTypeSelect, Includes: []string{"DIRECT"},
	})
	if err := f.profileRepo.Update(profile); err != nil {
		t.Fatalf("更新方案失败: %v", err)
	}
	keyAfter, err := f.mgr.cacheKey(out, rules, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("计算缓存键失败: %v", err)
	}
	if keyBefore == keyAfter {
		t.Error("改动方案后缓存键必须变化，否则用户改完分组在 TTL 内看不到任何效果")
	}

	// 不挂方案的输出，其键必须与挂了方案的不同
	bare := &model.SubscriptionOutput{
		Name: "无方案", Token: "tok_bare", Format: model.OutputFormatClashMeta,
		SourceIDs: out.SourceIDs, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(bare); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}
	bareKey, err := f.mgr.cacheKey(bare, rules, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("计算缓存键失败: %v", err)
	}
	if bareKey == keyAfter {
		t.Error("「用默认方案」与「挂了自定义方案」不能撞键")
	}
}

// TestCacheKeyMarksMissingProfile 方案被删但引用未清时，键要能区分出来。
func TestCacheKeyMarksMissingProfile(t *testing.T) {
	f := newMgrFixture(t)

	out := seedProfileOutput(t, f, "tok_missing_profile", "不存在的方案ID")
	rules, _ := f.mgr.loadRules(out.RuleIDs)

	missingKey, err := f.mgr.cacheKey(out, rules, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("计算缓存键失败: %v", err)
	}

	// 与「本来就没挂方案」必须不同：前者是可观测的降级，后者是正常状态
	out.ProfileID = ""
	defaultKey, err := f.mgr.cacheKey(out, rules, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("计算缓存键失败: %v", err)
	}
	if missingKey == defaultKey {
		t.Error("「方案已被删除」与「未挂方案」不能撞键")
	}
}

// TestPreviewOutputMatchesServedContent 预览与实服必须一致。
//
// 预览的全部价值就是让用户在发布前看到真实结果。两条路径各自取方案、
// 一旦分叉，用户看到的预览就是假的——而这类分叉不会报错。
func TestPreviewOutputMatchesServedContent(t *testing.T) {
	f := newMgrFixture(t)

	profile := &model.SubProfile{
		Name: "带分组",
		Groups: []model.ProxyGroupDef{
			{Name: "港区", Type: model.GroupTypeSelect, Regions: []string{"HK"}},
			{Name: "总出口", Type: model.GroupTypeSelect, Includes: []string{"港区", "DIRECT"}},
		},
		Rules: []string{"MATCH,总出口"},
	}
	if err := f.profileRepo.Create(profile); err != nil {
		t.Fatalf("创建方案失败: %v", err)
	}
	out := seedProfileOutput(t, f, "tok_preview_match", profile.ID)

	preview := f.mgr.PreviewOutput(context.Background(), out.ID, model.OutputFormatClashMeta)
	if preview.Error != "" {
		t.Fatalf("预览失败: %s", preview.Error)
	}
	served, err := f.mgr.ServeOutput(context.Background(), out.ID, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("服务失败: %v", err)
	}

	// 预览只返回统计与样本，不返回整份内容，因此比对节点数与分组是否都生效
	if preview.NodeCount != served.NodeCount {
		t.Errorf("预览与实服节点数不一致: 预览 %d, 实服 %d", preview.NodeCount, served.NodeCount)
	}
	if !strings.Contains(served.Content, "name: 港区") {
		t.Errorf("实服内容缺少方案里的分组:\n%s", served.Content)
	}
}

// TestServeOutputSingboxDefaultKeepsLegacyTags 走真实服务路径锁定存量行为：
//
// 无方案的输出渲染 sing-box 时，组 tag 必须仍是历史的 proxy / auto。
// profile 接入时 loadProfile 曾把 Clash 默认组名（🚀 节点选择）注入所有格式，
// 存量 sing-box 订阅的组 tag 会随升级静默突变——客户端里已保存的选择失效，
// 引用 tag 的用户脚本也全部断裂。golden 与 singbox 单测走的都是
// RenderWithProfile(nil) 分流，恰好测不到 manager 这条生产路径。
func TestServeOutputSingboxDefaultKeepsLegacyTags(t *testing.T) {
	f := newMgrFixture(t)

	url := f.newUpstream(t, b64Sub(
		"vless://u1@hk01.example.com:443#%F0%9F%87%AD%F0%9F%87%B0HK01",
	))
	src := f.seedRemoteSource(t, "机场A", url, 0)
	out := &model.SubscriptionOutput{
		Name: "SB默认", Token: "tok_sb_default", Format: model.OutputFormatSingbox,
		SourceIDs: []string{src.ID}, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}

	served, err := f.mgr.ServeOutput(context.Background(), out.ID, "")
	if err != nil {
		t.Fatalf("ServeOutput 失败: %v", err)
	}
	if !strings.Contains(served.Content, `"tag": "proxy"`) {
		t.Errorf("sing-box 组 tag 应保持历史值 proxy:\n%s", served.Content)
	}
	if strings.Contains(served.Content, clashGroupMain) {
		t.Errorf("sing-box 输出出现了 Clash 默认组名 %q——存量订阅的组 tag 被静默突变:\n%s",
			clashGroupMain, served.Content)
	}
	if !strings.Contains(served.Content, `"final": "proxy"`) {
		t.Errorf("route.final 应指向历史的 proxy 组:\n%s", served.Content)
	}

	// 空组方案（用户分步配置到一半）同样必须走 sing-box 自己的默认方案，
	// 而不是被统一替换成 Clash 默认组名。
	emptyProfile := &model.SubProfile{Name: "空方案"}
	if err := f.profileRepo.Create(emptyProfile); err != nil {
		t.Fatalf("创建空方案失败: %v", err)
	}
	out2 := &model.SubscriptionOutput{
		Name: "SB空方案", Token: "tok_sb_empty", Format: model.OutputFormatSingbox,
		SourceIDs: []string{src.ID}, ProfileID: emptyProfile.ID,
		CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out2); err != nil {
		t.Fatalf("创建空方案输出失败: %v", err)
	}
	served2, err := f.mgr.ServeOutput(context.Background(), out2.ID, "")
	if err != nil {
		t.Fatalf("空方案 ServeOutput 失败: %v", err)
	}
	if !strings.Contains(served2.Content, `"tag": "proxy"`) {
		t.Errorf("空组方案也应走 sing-box 默认的 proxy 组:\n%s", served2.Content)
	}
	if strings.Contains(served2.Content, clashGroupMain) {
		t.Errorf("空组方案不该出现 Clash 默认组名 %q:\n%s", clashGroupMain, served2.Content)
	}
}
