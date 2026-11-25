package subscriber

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

type stubRemoteProber struct {
	viaNodeCalls []string
	autoCalls    int
	viaNodeFn    func(ctx context.Context, serverID string, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error)
	autoFn       func(ctx context.Context, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error)
}

func (s *stubRemoteProber) ProbeNodesViaNode(ctx context.Context, serverID string, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error) {
	s.viaNodeCalls = append(s.viaNodeCalls, serverID)
	if s.viaNodeFn != nil {
		return s.viaNodeFn(ctx, serverID, targets)
	}
	return nil, nil
}

func (s *stubRemoteProber) ProbeNodesWithAutoNode(ctx context.Context, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error) {
	s.autoCalls++
	if s.autoFn != nil {
		return s.autoFn(ctx, targets)
	}
	return nil, nil
}

func TestResolveSourceProbeMode(t *testing.T) {
	cases := []struct {
		name string
		src  *model.SubscriptionSource
		want string
	}{
		{name: "nil source", src: nil, want: model.SubProbeModeDirect},
		{name: "empty defaults direct", src: &model.SubscriptionSource{}, want: model.SubProbeModeDirect},
		{name: "explicit direct", src: &model.SubscriptionSource{ProbeMode: model.SubProbeModeDirect, ProxyMode: "node:hk1"}, want: model.SubProbeModeDirect},
		{name: "follow direct proxy", src: &model.SubscriptionSource{ProbeMode: model.SubProbeModeFollow, ProxyMode: model.SubProxyModeDirect}, want: model.SubProbeModeDirect},
		{name: "follow auto proxy", src: &model.SubscriptionSource{ProbeMode: model.SubProbeModeFollow, ProxyMode: model.SubProxyModeAuto}, want: model.SubProbeModeAuto},
		{name: "follow node proxy", src: &model.SubscriptionSource{ProbeMode: model.SubProbeModeFollow, ProxyMode: "node:srv-hk"}, want: "node:srv-hk"},
		{name: "explicit auto", src: &model.SubscriptionSource{ProbeMode: model.SubProbeModeAuto, ProxyMode: model.SubProxyModeDirect}, want: model.SubProbeModeAuto},
		{name: "explicit node", src: &model.SubscriptionSource{ProbeMode: "node:srv-jp", ProxyMode: "node:srv-hk"}, want: "node:srv-jp"},
	}

	for _, tc := range cases {
		if got := resolveSourceProbeMode(tc.src); got != tc.want {
			t.Fatalf("%s: resolveSourceProbeMode = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestRemoteNodeProberIntegrationAndPersistence(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "remote_probe.db")
	db, err := store.InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	crypto, err := config.NewCryptoService("test-passphrase-abc", tempDir)
	if err != nil {
		t.Fatalf("NewCryptoService failed: %v", err)
	}

	sourceRepo := store.NewSubscriptionSourceRepo(db, crypto)
	ruleRepo := store.NewConversionRuleRepo(db)
	outputRepo := store.NewSubscriptionOutputRepo(db)
	cacheRepo := store.NewSubCacheRepo(db)
	nodeRepo := store.NewNodeRepository(db)
	profileRepo := store.NewSubProfileRepo(db)

	mgr := NewManager(sourceRepo, ruleRepo, outputRepo, cacheRepo, nodeRepo, profileRepo)
	defer mgr.Stop()

	srcHK := &model.SubscriptionSource{
		Name:       "家宽订阅-指定前置",
		SourceType: model.SubSourceRemote,
		URLPlain:   "https://res.example.com/sub",
		Format:     model.SubFormatV2ray,
		Enabled:    true,
		ProxyMode:  model.SubProxyModeDirect,
		ProbeMode:  "node:srv-hk",
	}
	if err := sourceRepo.Create(srcHK); err != nil {
		t.Fatalf("Create srcHK failed: %v", err)
	}
	reloaded, err := sourceRepo.GetByID(srcHK.ID)
	if err != nil || reloaded == nil {
		t.Fatalf("GetByID failed: %v", err)
	}
	if reloaded.ProbeMode != "node:srv-hk" {
		t.Fatalf("expected persisted probe_mode=node:srv-hk, got %q", reloaded.ProbeMode)
	}

	srcFollow := &model.SubscriptionSource{
		Name:       "跟随代理订阅",
		SourceType: model.SubSourceRemote,
		URLPlain:   "https://res2.example.com/sub",
		Format:     model.SubFormatV2ray,
		Enabled:    true,
		ProxyMode:  model.SubProxyModeAuto,
		ProbeMode:  model.SubProbeModeFollow,
	}
	if err := sourceRepo.Create(srcFollow); err != nil {
		t.Fatalf("Create srcFollow failed: %v", err)
	}

	srcOffline := &model.SubscriptionSource{
		Name:       "离线前置订阅",
		SourceType: model.SubSourceRemote,
		URLPlain:   "https://res3.example.com/sub",
		Format:     model.SubFormatV2ray,
		Enabled:    true,
		ProbeMode:  "node:srv-offline",
	}
	if err := sourceRepo.Create(srcOffline); err != nil {
		t.Fatalf("Create srcOffline failed: %v", err)
	}

	prober := &stubRemoteProber{
		viaNodeFn: func(_ context.Context, serverID string, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error) {
			if serverID == "srv-offline" {
				return nil, fmt.Errorf("agent offline")
			}
			out := make([]model.RemoteNodeProbeResult, 0, len(targets))
			for _, tgt := range targets {
				out = append(out, model.RemoteNodeProbeResult{
					Key:       tgt.Key,
					IsAlive:   true,
					LatencyMs: 22.5,
				})
			}
			return out, nil
		},
		autoFn: func(_ context.Context, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error) {
			out := make([]model.RemoteNodeProbeResult, 0, len(targets))
			for _, tgt := range targets {
				out = append(out, model.RemoteNodeProbeResult{
					Key:       tgt.Key,
					IsAlive:   true,
					LatencyMs: 35.0,
				})
			}
			return out, nil
		},
	}
	mgr.SetNodeProber(prober)

	nodes := []model.ProxyNode{
		{
			Name:     "US家宽-01",
			Protocol: "socks5",
			Host:     "198.51.100.10",
			Port:     1080,
			SourceID: srcHK.ID,
		},
		{
			Name:     "JP家宽-02",
			Protocol: "hysteria2",
			Host:     "198.51.100.11",
			Port:     8443,
			SourceID: srcFollow.ID,
		},
		{
			Name:     "UK家宽-03",
			Protocol: "trojan",
			Host:     "198.51.100.12",
			Port:     443,
			SourceID: srcOffline.ID,
		},
	}

	statuses := mgr.evaluateAndSaveNodes(context.Background(), nodes)
	if len(statuses) != 3 {
		t.Fatalf("expected 3 statuses, got %d", len(statuses))
	}

	if prober.autoCalls != 1 {
		t.Fatalf("expected 1 auto probe batch call, got %d", prober.autoCalls)
	}

	stHK := mgr.GetNodeStatus(nodes[0])
	if stHK == nil || !stHK.IsAlive || stHK.LatencyMs != 22.5 {
		t.Fatalf("expected US家宽-01 alive via srv-hk (22.5ms), got %+v", stHK)
	}
	if stHK.Weight <= 0 {
		t.Fatalf("expected positive weight for alive remote node, got %v", stHK.Weight)
	}

	stFollow := mgr.GetNodeStatus(nodes[1])
	if stFollow == nil || !stFollow.IsAlive || stFollow.LatencyMs != 35.0 {
		t.Fatalf("expected JP家宽-02 alive via follow/auto (35ms), got %+v", stFollow)
	}

	stOffline := mgr.GetNodeStatus(nodes[2])
	if stOffline == nil || stOffline.IsAlive || !strings.Contains(stOffline.CheckError, "远端代测不可用") {
		t.Fatalf("expected UK家宽-03 to report remote probe error cleanly, got %+v", stOffline)
	}

	// 验证 ProbeMode 纳入源配置指纹，变更后自动使旧订阅缓存失效
	fpBefore := sourceConfigFingerprint(reloaded)
	reloaded.ProbeMode = model.SubProbeModeDirect
	if err := sourceRepo.Update(reloaded); err != nil {
		t.Fatalf("Update srcHK failed: %v", err)
	}
	fpAfter := sourceConfigFingerprint(reloaded)
	if fpBefore == fpAfter {
		t.Fatalf("expected sourceConfigFingerprint to change when ProbeMode changes")
	}
}

func TestProfileGroupExcludeInvalidToggleEndToEnd(t *testing.T) {
	// 1. 验证 buildRenderProfile 与 compileSelector 尊重组级别 ExcludeInvalid 开关
	prof := &model.SubProfile{
		Name: "混合分组过滤测试",
		Groups: []model.ProxyGroupDef{
			{
				Name:           "仅可用组",
				Type:           model.GroupTypeURLTest,
				Filter:         "",
				ExcludeInvalid: true,
			},
			{
				Name:           "家宽直通组",
				Type:           model.GroupTypeSelect,
				Filter:         "(?i)US|家宽",
				ExcludeInvalid: false,
				DialerProxy:    "仅可用组",
			},
		},
		Rules: []string{"MATCH,仅可用组"},
	}

	rp, err := buildRenderProfile(prof)
	if err != nil {
		t.Fatalf("buildRenderProfile failed: %v", err)
	}
	if len(rp.Groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(rp.Groups))
	}
	if rp.Groups[0].Selector == nil || !rp.Groups[0].Selector.ExcludeInvalid {
		t.Fatalf("expected 仅可用组 ExcludeInvalid=true, got %+v", rp.Groups[0].Selector)
	}
	if rp.Groups[1].Selector == nil || rp.Groups[1].Selector.ExcludeInvalid {
		t.Fatalf("expected 家宽直通组 ExcludeInvalid=false, got %+v", rp.Groups[1].Selector)
	}
	if !profileAllowsUnavailableNodes(&rp) {
		t.Fatalf("expected profileAllowsUnavailableNodes=true when a group has ExcludeInvalid=false")
	}

	nodes := []model.ProxyNode{
		{Name: "HK-01", Protocol: "trojan", Host: "hk1.example.com", Port: 443, IsAlive: true, Params: map[string]string{"password": "p1"}},
		{Name: "HK-Dead", Protocol: "trojan", Host: "hk2.example.com", Port: 443, IsAlive: false, Params: map[string]string{"password": "p2"}},
		{Name: "US-家宽-01", Protocol: "socks5", Host: "198.51.100.8", Port: 1080, IsAlive: false},
	}

	res, err := RenderWithProfile(nodes, model.OutputFormatClashMeta, &rp)
	if err != nil {
		t.Fatalf("RenderWithProfile failed: %v", err)
	}

	groupsStart := strings.Index(res.Content, "proxy-groups:")
	if groupsStart < 0 {
		t.Fatalf("missing proxy-groups section:\n%s", res.Content)
	}
	groupsBody := res.Content[groupsStart:]

	onlyAliveIdx := strings.Index(groupsBody, "- name: 仅可用组")
	resGroupIdx := strings.Index(groupsBody, "- name: 家宽直通组")
	if onlyAliveIdx < 0 || resGroupIdx < 0 || onlyAliveIdx >= resGroupIdx {
		t.Fatalf("missing rendered groups:\n%s", groupsBody)
	}
	onlyAliveSection := groupsBody[onlyAliveIdx:resGroupIdx]
	resGroupSection := groupsBody[resGroupIdx:]

	if !strings.Contains(onlyAliveSection, "HK-01") || strings.Contains(onlyAliveSection, "HK-Dead") || strings.Contains(onlyAliveSection, "US-家宽-01") {
		t.Fatalf("仅可用组应只保留存活节点:\n%s", onlyAliveSection)
	}
	if !strings.Contains(resGroupSection, "US-家宽-01") {
		t.Fatalf("关闭过滤不可用的家宽直通组应保留 US-家宽-01:\n%s", resGroupSection)
	}
}
