package subscriber

import (
	"context"
	"database/sql"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

type mgrFixture struct {
	mgr         *Manager
	sourceRepo  *store.SubscriptionSourceRepo
	ruleRepo    *store.ConversionRuleRepo
	outputRepo  *store.SubscriptionOutputRepo
	cacheRepo   *store.SubCacheRepo
	nodeRepo    *store.NodeRepository
	profileRepo *store.SubProfileRepo
	db          *sql.DB
	server      *httptest.Server
	content     string
	// failingUpstreamURL 记录 newUpstreamWithStatus 创建的故障上游地址
	failingUpstreamURL string
	fetches            int
	mu                 sync.Mutex
}

func newMgrFixture(t *testing.T) *mgrFixture {
	t.Helper()
	tempDir, err := os.MkdirTemp("", "qy-sub-mgr-test-*")
	if err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(tempDir) })
	t.Setenv("HOME", tempDir)

	db, err := store.InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatalf("初始化数据库失败: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	crypto, err := config.NewCryptoService("test-passphrase-abc", tempDir)
	if err != nil {
		t.Fatalf("创建加密服务失败: %v", err)
	}

	f := &mgrFixture{
		sourceRepo:  store.NewSubscriptionSourceRepo(db, crypto),
		ruleRepo:    store.NewConversionRuleRepo(db),
		outputRepo:  store.NewSubscriptionOutputRepo(db),
		cacheRepo:   store.NewSubCacheRepo(db),
		nodeRepo:    store.NewNodeRepository(db),
		profileRepo: store.NewSubProfileRepo(db),
		db:          db,
	}
	f.mgr = NewManager(f.sourceRepo, f.ruleRepo, f.outputRepo, f.cacheRepo, f.nodeRepo, f.profileRepo)
	// 放行 loopback 以驱动 httptest
	f.mgr.fetcher = newTestFetcher()
	f.mgr.disableBackgroundProbe = true
	return f
}

// newUpstream 启动一个返回订阅内容的上游。
// 内容存于 fixture 上而非闭包捕获参数，否则调用方重新赋值局部变量
// 并不会真正改变上游返回的内容（曾导致"内容变化→键变化"用例假通过）。
func (f *mgrFixture) newUpstream(t *testing.T, content string) string {
	t.Helper()
	f.content = content
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.fetches++
		body := f.content
		f.mu.Unlock()
		w.Header().Set("subscription-userinfo", "total=107374182400; expire=1767225600")
		w.Write([]byte(body))
	}))
	t.Cleanup(f.server.Close)
	return f.server.URL
}

// newUpstreamWithStatus 启动一个始终返回指定状态码的上游（构造失败场景）。
func (f *mgrFixture) newUpstreamWithStatus(t *testing.T, status int) {
	t.Helper()
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	t.Cleanup(f.server.Close)
	f.failingUpstreamURL = f.server.URL
}

// setUpstreamContent 替换上游返回的订阅内容。
func (f *mgrFixture) setUpstreamContent(content string) {
	f.mu.Lock()
	f.content = content
	f.mu.Unlock()
}

func (f *mgrFixture) fetchCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fetches
}

// seedRemoteSource 创建一个指向 url 的远端源。
func (f *mgrFixture) seedRemoteSource(t *testing.T, name, rawURL string, order int) *model.SubscriptionSource {
	t.Helper()
	src := &model.SubscriptionSource{
		Name:       name,
		SourceType: model.SubSourceRemote,
		URLPlain:   rawURL,
		Format:     model.SubFormatAuto,
		Enabled:    true,
		SortOrder:  order,
		TimeoutSec: 5,
	}
	if err := f.sourceRepo.Create(src); err != nil {
		t.Fatalf("创建订阅源失败: %v", err)
	}
	return src
}

func b64Sub(lines ...string) string {
	return base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n")))
}

func TestManagerRefreshSourceWritesStatus(t *testing.T) {
	f := newMgrFixture(t)
	url := f.newUpstream(t, b64Sub(
		"vless://u1@a.example.com:443#A",
		"trojan://pw2@b.example.com:8443#B",
	))
	src := f.seedRemoteSource(t, "机场A", url, 0)

	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("刷新失败: %v", err)
	}

	got, err := f.sourceRepo.GetByID(src.ID)
	if err != nil || got == nil {
		t.Fatalf("查询源失败: %v", err)
	}
	if got.LastStatus != model.SubStatusOK {
		t.Fatalf("状态应为 ok, got %q (%s)", got.LastStatus, got.LastError)
	}
	if got.NodeCount != 2 {
		t.Fatalf("节点数应为 2, got %d", got.NodeCount)
	}
	if got.ContentHash == "" {
		t.Fatalf("content_hash 应写入")
	}
	if got.LastSuccessAt == nil || got.LastFetchAt == nil {
		t.Fatalf("时间戳应写入")
	}
	if got.LastUserInfo == "" {
		t.Fatalf("subscription-userinfo 应回写")
	}
}

func TestManagerRefreshSourceFailureRecordsError(t *testing.T) {
	f := newMgrFixture(t)
	// 指向一个会 500 的上游
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	src := f.seedRemoteSource(t, "坏源", srv.URL, 0)

	if err := f.mgr.RefreshSource(context.Background(), src.ID); err == nil {
		t.Fatalf("上游 500 应报错")
	}
	got, _ := f.sourceRepo.GetByID(src.ID)
	if got.LastStatus != model.SubStatusError {
		t.Fatalf("状态应为 error, got %q", got.LastStatus)
	}
	if got.LastError == "" {
		t.Fatalf("last_error 应记录错误原因")
	}
}

func TestManagerRejectsPrivateIPSource(t *testing.T) {
	f := newMgrFixture(t)
	// Manager 默认使用 NewFetcher（含 SSRF 防护），内网地址应被拒绝
	src := f.seedRemoteSource(t, "内网源", "http://127.0.0.1:9/sub", 0)
	err := f.mgr.RefreshSource(context.Background(), src.ID)
	if err == nil {
		t.Fatalf("SSRF 防护应拒绝内网地址")
	}
	got, _ := f.sourceRepo.GetByID(src.ID)
	if got.LastStatus != model.SubStatusError {
		t.Fatalf("状态应为 error, got %q", got.LastStatus)
	}
}

func TestManagerServeOutputCaches(t *testing.T) {
	f := newMgrFixture(t)
	url := f.newUpstream(t, b64Sub("vless://u1@a.example.com:443#A", "trojan://pw2@b.example.com:8443#B"))
	src := f.seedRemoteSource(t, "机场A", url, 0)
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("预刷新失败: %v", err)
	}

	out := &model.SubscriptionOutput{
		Name:        "我的订阅",
		Token:       "tok_test_123456",
		Format:      model.OutputFormatV2ray,
		SourceIDs:   []string{src.ID},
		CacheTTLSec: 300,
		Enabled:     true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}

	// 首次请求：构建并缓存
	served, err := f.mgr.ServeOutput(context.Background(), out.ID, "")
	if err != nil {
		t.Fatalf("首次服务失败: %v", err)
	}
	if served.NodeCount != 2 {
		t.Fatalf("应服务 2 个节点, got %d", served.NodeCount)
	}
	if served.ContentType != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type 错误: %q", served.ContentType)
	}
	if served.ETag == "" {
		t.Fatalf("ETag 应生成")
	}
	if served.UserInfo == "" {
		t.Fatalf("subscription-userinfo 应透传")
	}
	if served.Degraded {
		t.Fatalf("首次服务不应降级")
	}
	fetchesAfterFirst := f.fetchCount()

	// 二次请求：命中缓存，不应再回源
	served2, err := f.mgr.ServeOutput(context.Background(), out.ID, "")
	if err != nil {
		t.Fatalf("二次服务失败: %v", err)
	}
	if served2.Content != served.Content {
		t.Fatalf("缓存内容不一致")
	}
	if f.fetchCount() != fetchesAfterFirst {
		t.Fatalf("命中缓存时不应回源拉取, fetches %d -> %d", fetchesAfterFirst, f.fetchCount())
	}

	// 命中统计：计数在内存中累加、随 tick 批量落库，这里显式触发一次落库
	f.mgr.flushHits()
	got, _ := f.outputRepo.GetByID(out.ID)
	if got.HitCount < 2 {
		// 首次构建 + 第二次缓存命中，共 2 次成功服务
		t.Fatalf("hit_count 应为 2（构建+缓存命中）, got %d", got.HitCount)
	}
	if got.LastAccessAt == nil {
		t.Fatalf("last_access_at 应被刷新")
	}
}

func TestManagerCacheKeyChangesWithSourceContent(t *testing.T) {
	f := newMgrFixture(t)
	url := f.newUpstream(t, b64Sub("vless://u1@a.example.com:443#A"))
	src := f.seedRemoteSource(t, "机场A", url, 0)
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("刷新失败: %v", err)
	}

	out := &model.SubscriptionOutput{
		Name: "订阅", Token: "tok_key_change", Format: model.OutputFormatV2ray,
		SourceIDs: []string{src.ID}, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}
	keyBefore, err := f.mgr.cacheKey(out, nil, model.OutputFormatV2ray)
	if err != nil {
		t.Fatalf("计算缓存键失败: %v", err)
	}

	// 上游内容真实变化 → 刷新 → 新键
	f.setUpstreamContent(b64Sub("vless://u1@a.example.com:443#A", "trojan://pw@b.example.com:8443#B"))
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("二次刷新失败: %v", err)
	}
	keyAfter, err := f.mgr.cacheKey(out, nil, model.OutputFormatV2ray)
	if err != nil {
		t.Fatalf("计算缓存键失败: %v", err)
	}
	if keyBefore == keyAfter {
		t.Fatalf("上游内容变化后缓存键应改变")
	}
}

func TestManagerServesBuiltinNodes(t *testing.T) {
	f := newMgrFixture(t)
	// 自建节点外键关联 servers，需先建主机
	srvRepo := store.NewServerRepository(f.db)
	srv := &model.Server{
		Name: "HK-01", Host: "1.2.3.4", SSHPort: 22,
		AuthType: model.AuthTypePassword, SSHUser: "root", NetworkType: model.NetworkTypeDualStack,
	}
	if err := srvRepo.Create(srv); err != nil {
		t.Fatalf("创建主机失败: %v", err)
	}
	// 造一条自建节点记录（直接经 nodeRepo）
	node := &model.XrayNode{
		ServerID: srv.ID, Protocol: model.ProtocolVLESSReality, ListenPort: 443,
		UUID: "uuid-local", Flow: "xtls-rprx-vision", ServerName: "itunes.apple.com",
		PublicKey: "pk", PrivateKeyEncrypted: []byte("enc"), ShortID: "ab12",
		Domain:    "hk.example.com",
		ShareLink: "vless://uuid-local@hk.example.com:443?security=reality&pbk=pk#HK-01",
	}
	if err := f.nodeRepo.Create(node); err != nil {
		t.Fatalf("创建自建节点失败: %v", err)
	}

	src := &model.SubscriptionSource{
		Name: "自建节点", SourceType: model.SubSourceBuiltinXray,
		Format: model.SubFormatAuto, Enabled: true, SortOrder: 0,
	}
	if err := f.sourceRepo.Create(src); err != nil {
		t.Fatalf("创建内置源失败: %v", err)
	}
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("刷新内置源失败: %v", err)
	}

	out := &model.SubscriptionOutput{
		Name: "自建订阅", Token: "tok_builtin_1", Format: model.OutputFormatClashMeta,
		SourceIDs: []string{src.ID}, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}

	served, err := f.mgr.ServeOutput(context.Background(), out.ID, "")
	if err != nil {
		t.Fatalf("服务输出失败: %v", err)
	}
	if served.NodeCount != 1 {
		t.Fatalf("自建节点应被并入, got %d", served.NodeCount)
	}
	if served.ContentType != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type 错误: %q", served.ContentType)
	}
	if !contains(served.Content, "hk.example.com") {
		t.Fatalf("输出应含自建节点地址:\n%s", served.Content)
	}
}

func TestManagerDegradesOnUpstreamFailure(t *testing.T) {
	f := newMgrFixture(t)
	// 上游可控：先正常后 500
	var fail bool
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		isFail := fail
		mu.Unlock()
		if isFail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Write([]byte(b64Sub("vless://u1@a.example.com:443#A")))
	}))
	defer srv.Close()

	src := f.seedRemoteSource(t, "机场A", srv.URL, 0)
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("预刷新失败: %v", err)
	}
	out := &model.SubscriptionOutput{
		Name: "降级订阅", Token: "tok_degrade", Format: model.OutputFormatV2ray,
		SourceIDs: []string{src.ID}, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}
	if _, err := f.mgr.ServeOutput(context.Background(), out.ID, ""); err != nil {
		t.Fatalf("首次服务失败: %v", err)
	}

	// 后台同步遇到上游故障 + 输出缓存过期 → 应降级服务节点池缓存并标记 degraded
	mu.Lock()
	fail = true
	mu.Unlock()
	_ = f.mgr.RefreshSource(context.Background(), src.ID)
	if err := f.markCacheExpired(out.ID); err != nil {
		t.Fatalf("标记缓存过期失败: %v", err)
	}
	served, err := f.mgr.ServeOutput(context.Background(), out.ID, "")
	if err != nil {
		t.Fatalf("上游故障时应降级服务而非报错: %v", err)
	}
	if !served.Degraded {
		t.Fatalf("上游故障时应标记 degraded")
	}
	if served.NodeCount == 0 {
		t.Fatalf("降级应仍返回旧内容")
	}
}

func TestManagerDisabledOutputRejected(t *testing.T) {
	f := newMgrFixture(t)
	out := &model.SubscriptionOutput{
		Name: "禁用订阅", Token: "tok_disabled", Format: model.OutputFormatV2ray,
		SourceIDs: []string{}, CacheTTLSec: 300, Enabled: false,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}
	if _, err := f.mgr.ServeOutput(context.Background(), out.ID, ""); err == nil {
		t.Fatalf("禁用输出应被拒绝服务")
	}
}

func TestManagerFormatOverride(t *testing.T) {
	f := newMgrFixture(t)
	url := f.newUpstream(t, b64Sub("vless://u1@a.example.com:443#A"))
	src := f.seedRemoteSource(t, "机场A", url, 0)
	if err := f.mgr.RefreshSource(context.Background(), src.ID); err != nil {
		t.Fatalf("刷新失败: %v", err)
	}
	out := &model.SubscriptionOutput{
		Name: "多格式", Token: "tok_fmt", Format: model.OutputFormatV2ray,
		SourceIDs: []string{src.ID}, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}

	served, err := f.mgr.ServeOutput(context.Background(), out.ID, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("服务失败: %v", err)
	}
	if served.ContentType != "text/plain; charset=utf-8" {
		t.Fatalf("格式覆盖未生效: %q", served.ContentType)
	}
	if !contains(served.Content, "proxies:") {
		t.Fatalf("应输出 clash YAML")
	}
}

func TestManagerPreviewSource(t *testing.T) {
	f := newMgrFixture(t)
	url := f.newUpstream(t, b64Sub(
		"vless://u1@a.example.com:443#A",
		"vless://u2@b.example.com:443#B",
		"trojan://pw@c.example.com:8443#C",
	))
	src := f.seedRemoteSource(t, "机场A", url, 0)

	pv := f.mgr.PreviewSource(context.Background(), src.ID)
	if !pv.OK {
		t.Fatalf("预览应成功: %s", pv.Error)
	}
	if pv.NodeCount != 3 {
		t.Fatalf("节点数应为 3, got %d", pv.NodeCount)
	}
	if pv.FormatDetected != FormatV2ray {
		t.Fatalf("格式嗅探错误: %q", pv.FormatDetected)
	}
	if pv.ProtocolBreakdown["vless"] != 2 || pv.ProtocolBreakdown["trojan"] != 1 {
		t.Fatalf("协议分布错误: %+v", pv.ProtocolBreakdown)
	}
	if pv.UserInfo == "" {
		t.Fatalf("预览应回显 userinfo")
	}
	if pv.ElapsedMS < 0 {
		t.Fatalf("耗时不应为负")
	}
	// 预览不应写库
	got, _ := f.sourceRepo.GetByID(src.ID)
	if got.LastStatus != model.SubStatusNever {
		t.Fatalf("预览不应回写状态, got %q", got.LastStatus)
	}
}

func TestManagerPreviewOutputAppliesRule(t *testing.T) {
	f := newMgrFixture(t)
	url := f.newUpstream(t, b64Sub(
		"vless://u1@a.example.com:443#香港 01",
		"vless://u2@b.example.com:443#日本 02",
		"trojan://pw@c.example.com:8443#过期节点",
	))
	src := f.seedRemoteSource(t, "机场A", url, 0)

	rule := &model.ConversionRule{
		Name: "过滤过期", Protocols: "vless", FilterExpired: true,
		DedupBy: model.DedupByHostPort, SortBy: model.SortBySource,
	}
	if err := f.ruleRepo.Create(rule); err != nil {
		t.Fatalf("创建规则失败: %v", err)
	}
	out := &model.SubscriptionOutput{
		Name: "预览输出", Token: "tok_prev", Format: model.OutputFormatClashMeta,
		SourceIDs: []string{src.ID}, RuleIDs: []string{rule.ID}, CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}

	pv := f.mgr.PreviewOutput(context.Background(), out.ID, "")
	if !pv.OK {
		t.Fatalf("预览应成功: %s", pv.Error)
	}
	// 协议白名单 vless + 过期过滤 → 2 个
	if pv.NodeCount != 2 {
		t.Fatalf("规则过滤后应为 2 个节点, got %d: %+v", pv.NodeCount, pv.Nodes)
	}
	for _, n := range pv.Nodes {
		if n.Protocol != "vless" {
			t.Fatalf("协议白名单未生效: %+v", n)
		}
	}
}

func TestManagerInflightGuard(t *testing.T) {
	f := newMgrFixture(t)
	if !f.mgr.acquireSource("src-1") {
		t.Fatalf("首次 acquire 应成功")
	}
	if f.mgr.acquireSource("src-1") {
		t.Fatalf("同一源重复 acquire 应失败")
	}
	f.mgr.releaseSource("src-1")
	if !f.mgr.acquireSource("src-1") {
		t.Fatalf("release 后应可再次 acquire")
	}
}

func TestManagerStopIdempotent(t *testing.T) {
	f := newMgrFixture(t)
	f.mgr.Stop()
	f.mgr.Stop() // 幂等
	select {
	case <-f.mgr.stopChan:
	default:
		t.Fatalf("stopChan 应已关闭")
	}
}

func TestManagerNeedsRefresh(t *testing.T) {
	f := newMgrFixture(t)
	fresh := time.Now().UTC()
	old := time.Now().UTC().Add(-7 * time.Hour)
	cases := []struct {
		name string
		src  *model.SubscriptionSource
		want bool
	}{
		{"从未拉取", &model.SubscriptionSource{SourceType: model.SubSourceRemote}, true},
		{"刚拉取过", &model.SubscriptionSource{SourceType: model.SubSourceRemote, LastFetchAt: &fresh}, false},
		{"很久未拉取", &model.SubscriptionSource{SourceType: model.SubSourceRemote, LastFetchAt: &old}, true},
		{"内置源不需拉取", &model.SubscriptionSource{SourceType: model.SubSourceBuiltinXray, LastFetchAt: &old}, false},
	}
	for _, c := range cases {
		if got := f.mgr.needsRefresh(c.src); got != c.want {
			t.Fatalf("%s: needsRefresh = %v, want %v", c.name, got, c.want)
		}
	}
}

// markCacheExpired 手动把某输出当前缓存行的过期时间改到过去（构造降级场景）。
func (f *mgrFixture) markCacheExpired(outputID string) error {
	out, err := f.outputRepo.GetByID(outputID)
	if err != nil || out == nil {
		return err
	}
	key, err := f.mgr.cacheKey(out, nil, model.OutputFormatV2ray)
	if err != nil {
		return err
	}
	cached, err := f.cacheRepo.Get(key)
	if err != nil || cached == nil {
		return err
	}
	cached.ExpiresAt = time.Now().UTC().Add(-time.Minute)
	return f.cacheRepo.Put(cached)
}

// ---- 规则级自建节点开关 + 多规则链式执行 ----

// seedLocalNode 造一条自建节点（带 share_link）。
func (f *mgrFixture) seedLocalNode(t *testing.T) {
	t.Helper()
	srvRepo := store.NewServerRepository(f.db)
	srv := &model.Server{
		Name: "HK-01", Host: "1.2.3.4", SSHPort: 22,
		AuthType: model.AuthTypePassword, SSHUser: "root", NetworkType: model.NetworkTypeDualStack,
	}
	if err := srvRepo.Create(srv); err != nil {
		t.Fatalf("创建主机失败: %v", err)
	}
	node := &model.XrayNode{
		ServerID: srv.ID, Protocol: model.ProtocolVLESSReality, ListenPort: 443,
		UUID: "uuid-local", ServerName: "itunes.apple.com", PublicKey: "pk",
		PrivateKeyEncrypted: []byte("enc"), ShortID: "ab12", Domain: "hk.example.com",
		ShareLink: "vless://uuid-local@hk.example.com:443?security=reality#HK-01",
	}
	if err := f.nodeRepo.Create(node); err != nil {
		t.Fatalf("创建自建节点失败: %v", err)
	}
}

// TestRuleLevelEmbedLocalNodes 验证自建节点的纳入权由规则控制：
// 无规则 → 不含；任一规则勾选 → 含；多规则都勾选也只并入一次。
func TestRuleLevelEmbedLocalNodes(t *testing.T) {
	f := newMgrFixture(t)
	f.seedLocalNode(t)
	upstream := f.newUpstream(t, b64Sub("trojan://pw@remote.example.com:8443#远端节点"))
	src := f.seedRemoteSource(t, "机场A", upstream, 0)

	mkRule := func(t *testing.T, embedLocal bool) *model.ConversionRule {
		t.Helper()
		rule := &model.ConversionRule{
			Name: "规则", DedupBy: model.DedupByFullLink, SortBy: model.SortBySource,
			EmbedLocalNodes: embedLocal,
		}
		if err := f.ruleRepo.Create(rule); err != nil {
			t.Fatalf("创建规则失败: %v", err)
		}
		return rule
	}
	mkOutput := func(t *testing.T, ruleIDs []string, token string) *model.SubscriptionOutput {
		t.Helper()
		out := &model.SubscriptionOutput{
			Name: "输出", Token: token, Format: model.OutputFormatV2ray,
			SourceIDs: []string{src.ID}, RuleIDs: ruleIDs,
			CacheTTLSec: 300, Enabled: true,
		}
		if err := f.outputRepo.Create(out); err != nil {
			t.Fatalf("创建输出失败: %v", err)
		}
		return out
	}

	countLocal := func(t *testing.T, out *model.SubscriptionOutput) (total, local int) {
		t.Helper()
		pv := f.mgr.PreviewOutput(context.Background(), out.ID, "")
		if !pv.OK {
			t.Fatalf("预览失败: %s", pv.Error)
		}
		for _, n := range pv.Nodes {
			if n.Host == "hk.example.com" {
				local++
			}
		}
		return pv.NodeCount, local
	}

	// 1. 不挂规则 → 不含自建节点
	out1 := mkOutput(t, nil, "tok_no_rule")
	if total, local := countLocal(t, out1); local != 0 || total != 1 {
		t.Fatalf("无规则时不应含自建节点: total=%d local=%d", total, local)
	}

	// 2. 规则未勾选 → 不含自建节点
	rulePlain := mkRule(t, false)
	out2 := mkOutput(t, []string{rulePlain.ID}, "tok_rule_plain")
	if total, local := countLocal(t, out2); local != 0 || total != 1 {
		t.Fatalf("规则未勾选时不应含自建节点: total=%d local=%d", total, local)
	}

	// 3. 规则勾选 → 含自建节点，且排在远端节点之后
	ruleEmbed := mkRule(t, true)
	out3 := mkOutput(t, []string{ruleEmbed.ID}, "tok_rule_embed")
	total3, local3 := countLocal(t, out3)
	if local3 != 1 || total3 != 2 {
		t.Fatalf("规则勾选后应含 1 个自建节点: total=%d local=%d", total3, local3)
	}

	// 4. 多规则：任一勾选即生效
	out4 := mkOutput(t, []string{rulePlain.ID, ruleEmbed.ID}, "tok_multi_embed")
	total4, local4 := countLocal(t, out4)
	if local4 != 1 || total4 != 2 {
		t.Fatalf("多条规则中任一勾选即并入自建节点: total=%d local=%d", total4, local4)
	}

	// 5. 显式引用 builtin_xray 源 + 规则也勾选 → 自建节点不重复并入
	builtinSrc := &model.SubscriptionSource{
		Name: "自建", SourceType: model.SubSourceBuiltinXray,
		Format: model.SubFormatAuto, Enabled: true, SortOrder: 5,
	}
	if err := f.sourceRepo.Create(builtinSrc); err != nil {
		t.Fatalf("创建内置源失败: %v", err)
	}
	out5 := &model.SubscriptionOutput{
		Name: "输出5", Token: "tok_builtin_dup", Format: model.OutputFormatV2ray,
		SourceIDs: []string{src.ID, builtinSrc.ID}, RuleIDs: []string{ruleEmbed.ID},
		CacheTTLSec: 300, Enabled: true,
	}
	if err := f.outputRepo.Create(out5); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}
	total5, local5 := countLocal(t, out5)
	if local5 != 1 || total5 != 2 {
		t.Fatalf("内置源与规则同时勾选不应重复并入: total=%d local=%d", total5, local5)
	}
}

// TestApplyRulesChaining 验证多规则按 sort_order 串行执行。
func TestApplyRulesChaining(t *testing.T) {
	nodes := []model.ProxyNode{
		{Protocol: "vless", Name: "香港 A", Host: "a.example.com", Port: 443},
		{Protocol: "trojan", Name: "日本 B", Host: "b.example.com", Port: 443},
		{Protocol: "ss", Name: "美国 C", Host: "c.example.com", Port: 443},
	}

	// 规则1（先执行）：只保留 vless/trojan；规则2（后执行）：只保留香港
	rule1 := &model.ConversionRule{
		Name: "限协议", Protocols: "vless,trojan", DedupBy: model.DedupByFullLink,
		SortBy: model.SortBySource, SortOrder: 1,
	}
	rule2 := &model.ConversionRule{
		Name: "限香港", IncludeKeywords: "香港", DedupBy: model.DedupByFullLink,
		SortBy: model.SortBySource, SortOrder: 2,
	}

	out := ApplyRules(nodes, []*model.ConversionRule{rule1, rule2}, "")
	if len(out) != 1 || out[0].Name != "香港 A" {
		t.Fatalf("规则应串行收窄, got %+v", out)
	}

	// 顺序颠倒：先限香港（保留香港 A），再限协议（香港 A 仍是 vless，保留）
	out2 := ApplyRules(nodes, []*model.ConversionRule{rule2, rule1}, "")
	if len(out2) != 1 || out2[0].Name != "香港 A" {
		t.Fatalf("颠倒顺序结果应一致（交集语义）, got %+v", out2)
	}

	// 多级截断：先限 2 个再限 1 个 → 最终 1 个
	limit2 := &model.ConversionRule{DedupBy: model.DedupByFullLink, SortBy: model.SortBySource, MaxNodes: 2, SortOrder: 1}
	limit1 := &model.ConversionRule{DedupBy: model.DedupByFullLink, SortBy: model.SortBySource, MaxNodes: 1, SortOrder: 2}
	if got := ApplyRules(nodes, []*model.ConversionRule{limit2, limit1}, ""); len(got) != 1 {
		t.Fatalf("多级截断应逐级收窄到 1, got %d", len(got))
	}

	// 后一条规则的过滤看到前一条重命名后的名称
	rename := &model.ConversionRule{
		RenameTemplate: "香港-{name}", DedupBy: model.DedupByFullLink,
		SortBy: model.SortBySource, SortOrder: 1,
	}
	filterRenamed := &model.ConversionRule{
		IncludeKeywords: "香港-节点一", DedupBy: model.DedupByFullLink,
		SortBy: model.SortBySource, SortOrder: 2,
	}
	got := ApplyRules([]model.ProxyNode{
		{Protocol: "vless", Name: "节点一", Host: "x.com", Port: 443},
	}, []*model.ConversionRule{rename, filterRenamed}, "")
	if len(got) != 1 {
		t.Fatalf("后一条规则应基于前一条的改名结果过滤, got %+v", got)
	}
	// 反向验证：若过滤针对原始名称（而非改名结果），该节点应被淘汰
	got2 := ApplyRules([]model.ProxyNode{
		{Protocol: "vless", Name: "节点一", Host: "x.com", Port: 443},
	}, []*model.ConversionRule{rename, filterRenamed}, "")
	if len(got2) != 1 || got2[0].Name != "香港-节点一" {
		t.Fatalf("改名结果应生效: %+v", got2)
	}

	// 空规则集：仅执行 strip_prefix
	prefixed := []model.ProxyNode{{Protocol: "vless", Name: "【广告】节点", Host: "y.com", Port: 443}}
	if got := ApplyRules(prefixed, nil, "【广告】"); len(got) != 1 || got[0].Name != "节点" {
		t.Fatalf("空规则集应仅剔除前缀, got %+v", got)
	}
}

// TestLoadRulesOrderAndDangling 验证规则按 sort_order 排序且忽略悬空引用。
func TestLoadRulesOrderAndDangling(t *testing.T) {
	f := newMgrFixture(t)

	late := &model.ConversionRule{Name: "后执行", SortOrder: 9, DedupBy: model.DedupByFullLink, SortBy: model.SortBySource}
	early := &model.ConversionRule{Name: "先执行", SortOrder: 1, DedupBy: model.DedupByFullLink, SortBy: model.SortBySource}
	for _, r := range []*model.ConversionRule{late, early} {
		if err := f.ruleRepo.Create(r); err != nil {
			t.Fatalf("创建规则失败: %v", err)
		}
	}

	rules, err := f.mgr.loadRules([]string{late.ID, early.ID, "已删除的规则ID"})
	if err != nil {
		t.Fatalf("加载规则失败: %v", err)
	}
	if len(rules) != 2 {
		t.Fatalf("应忽略悬空引用后返回 2 条, got %d", len(rules))
	}
	if rules[0].ID != early.ID || rules[1].ID != late.ID {
		t.Fatalf("规则应按 sort_order 升序: %s, %s", rules[0].Name, rules[1].Name)
	}

	// 空输入返回 nil
	empty, err := f.mgr.loadRules(nil)
	if err != nil || empty != nil {
		t.Fatalf("空规则列表应返回 nil, nil: %v %+v", err, empty)
	}
}

func TestOutputPreviewSourceFailureVisibilityAndDiagnostics(t *testing.T) {
	f := newMgrFixture(t)

	// 1. Healthy upstream server
	goodSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(b64Sub("vless://u1@good.example.com:443#GoodNode")))
	}))
	defer goodSrv.Close()

	// 2. Failing upstream server (returns 502)
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		w.Write([]byte("502 Bad Gateway from upstream CDN"))
	}))
	defer badSrv.Close()

	goodSrc := f.seedRemoteSource(t, "正常机场", goodSrv.URL, 1)
	badSrc := f.seedRemoteSource(t, "故障机场", badSrv.URL, 2)

	out := &model.SubscriptionOutput{
		Name:        "聚合订阅",
		Token:       "tok_multi_diag",
		Format:      model.OutputFormatV2ray,
		SourceIDs:   []string{goodSrc.ID, badSrc.ID},
		CacheTTLSec: 300,
		Enabled:     true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}

	// 运行预览
	pv := f.mgr.PreviewOutput(context.Background(), out.ID, "")
	if !pv.OK {
		t.Fatalf("单源故障不应导致整体预览失败: %s", pv.Error)
	}

	// 校验 SourceBreakdown
	if len(pv.SourceBreakdown) != 2 {
		t.Fatalf("SourceBreakdown 应有 2 个条目, got %d", len(pv.SourceBreakdown))
	}

	var foundGood, foundBad *model.OutputSourceStatus
	for i := range pv.SourceBreakdown {
		sb := &pv.SourceBreakdown[i]
		if sb.ID == goodSrc.ID {
			foundGood = sb
		}
		if sb.ID == badSrc.ID {
			foundBad = sb
		}
	}

	if foundGood == nil || foundGood.Status != "ok" || foundGood.NodeCount != 1 {
		t.Fatalf("正常源状态不符合预期: %+v", foundGood)
	}

	if foundBad == nil || foundBad.Status != "error" || foundBad.NodeCount != 0 {
		t.Fatalf("故障源状态不符合预期: %+v", foundBad)
	}
	if !strings.Contains(foundBad.Error, "502") {
		t.Fatalf("故障源错误信息应包含 502, got %q", foundBad.Error)
	}

	// 校验 Warnings 告警回显
	var hasBadWarning bool
	for _, w := range pv.Warnings {
		if strings.Contains(w, "故障机场") && strings.Contains(w, "502") {
			hasBadWarning = true
			break
		}
	}
	if !hasBadWarning {
		t.Fatalf("Warnings 列表中应明确记录故障机场失败原因, warnings: %+v", pv.Warnings)
	}

	// 校验数据库中订阅源状态同步回写（让用户在源列表中也能看到原因）
	reloadedBad, err := f.sourceRepo.GetByID(badSrc.ID)
	if err != nil || reloadedBad == nil {
		t.Fatalf("读取订阅源失败: %v", err)
	}
	if reloadedBad.LastStatus != model.SubStatusError || reloadedBad.LastError == "" {
		t.Fatalf("数据库中的源状态应同步回写为 error, got status=%q, error=%q", reloadedBad.LastStatus, reloadedBad.LastError)
	}

	// 3. 测试缓存降级能力：当故障源已有本地缓存时，不应丢弃节点，而应降级使用缓存并告警
	mockCachedNode := model.ProxyNode{
		Protocol: "vless",
		Name:     "历史缓存节点",
		Host:     "cached.example.com",
		Port:     443,
	}
	_ = f.sourceRepo.SaveSourceNodes(badSrc.ID, []model.ProxyNode{mockCachedNode})

	pvCached := f.mgr.PreviewOutput(context.Background(), out.ID, "")
	if !pvCached.OK {
		t.Fatalf("降级预览失败: %s", pvCached.Error)
	}
	// 此时应包含正常源 1 个 + 故障源降级缓存 1 个 = 2 个节点！
	if pvCached.NodeCount != 2 {
		t.Fatalf("降级使用缓存后总节点数应为 2, got %d", pvCached.NodeCount)
	}

	var foundBadCached *model.OutputSourceStatus
	for i := range pvCached.SourceBreakdown {
		if pvCached.SourceBreakdown[i].ID == badSrc.ID {
			foundBadCached = &pvCached.SourceBreakdown[i]
			break
		}
	}
	if foundBadCached == nil || foundBadCached.Status != "cached_fallback" || foundBadCached.NodeCount != 1 {
		t.Fatalf("降级状态应为 cached_fallback, got %+v", foundBadCached)
	}
}

func TestManagerGetAllNodesAndDetectAllNodes(t *testing.T) {
	f := newMgrFixture(t)
	ctx := context.Background()

	// 1. 初始化一个订阅源并在缓存中存储节点
	src := &model.SubscriptionSource{
		Name:       "测试机场",
		SourceType: model.SubSourceRemote,
		URLPlain:   "https://example.com/sub",
		Enabled:    true,
		SortOrder:  1,
	}
	if err := f.sourceRepo.Create(src); err != nil {
		t.Fatalf("Create source 失败: %v", err)
	}
	nodes := []model.ProxyNode{
		{
			Protocol: "vless",
			Name:     "HK-Node-01",
			Host:     "1.1.1.1",
			Port:     443,
		},
		{
			Protocol: "trojan",
			Name:     "US-Node-02",
			Host:     "8.8.8.8",
			Port:     443,
		},
	}
	if err := f.sourceRepo.SaveSourceNodes(src.ID, nodes); err != nil {
		t.Fatalf("SaveSourceNodes 失败: %v", err)
	}

	// 2. 测试 GetAllNodes
	allNodes, err := f.mgr.GetAllNodes(ctx)
	if err != nil {
		t.Fatalf("GetAllNodes 失败: %v", err)
	}
	if len(allNodes) != 2 {
		t.Fatalf("期望获取到 2 个节点, got %d", len(allNodes))
	}
	if allNodes[0].SourceName != "测试机场" || allNodes[0].SourceID != src.ID {
		t.Fatalf("节点溯源信息不匹配: %+v", allNodes[0])
	}

	// 3. 测试 DetectAllNodes (异步执行)
	count, err := f.mgr.DetectAllNodes(ctx, true)
	if err != nil {
		t.Fatalf("DetectAllNodes 失败: %v", err)
	}
	if count != 2 {
		t.Fatalf("DetectAllNodes 返回节点数应为 2, got %d", count)
	}

	// 4. 禁用该订阅源后，GetAllNodes 应当移除该源的节点
	src.Enabled = false
	if err := f.sourceRepo.Update(src); err != nil {
		t.Fatalf("Update source 禁用失败: %v", err)
	}
	disabledNodes, err := f.mgr.GetAllNodes(ctx)
	if err != nil {
		t.Fatalf("禁用源后 GetAllNodes 失败: %v", err)
	}
	if len(disabledNodes) != 0 {
		t.Fatalf("禁用订阅源后，节点列表中应移除该源节点，期望 0 个节点, got %d", len(disabledNodes))
	}
	countDisabled, err := f.mgr.DetectAllNodes(ctx, true)
	if err != nil {
		t.Fatalf("禁用源后 DetectAllNodes 失败: %v", err)
	}
	if countDisabled != 0 {
		t.Fatalf("禁用源后 DetectAllNodes 期望 0 个节点, got %d", countDisabled)
	}

	// 5. 重新启用该源后，节点应重新恢复
	src.Enabled = true
	if err := f.sourceRepo.Update(src); err != nil {
		t.Fatalf("重新启用 source 失败: %v", err)
	}
	reEnabledNodes, err := f.mgr.GetAllNodes(ctx)
	if err != nil {
		t.Fatalf("重新启用后 GetAllNodes 失败: %v", err)
	}
	if len(reEnabledNodes) != 2 {
		t.Fatalf("重新启用后应恢复 2 个节点, got %d", len(reEnabledNodes))
	}
}

func TestManagerPatrolRespectsCooldownInterval(t *testing.T) {
	f := newMgrFixture(t)
	ctx := context.Background()

	// Disable test stub shortcut so patrolAllNodesInternal executes filtering & cooldown logic
	f.mgr.disableBackgroundProbe = false
	f.mgr.patrolInterval = 1 * time.Hour

	upstream := f.newUpstream(t, b64Sub("vless://11111111-1111-1111-1111-111111111111@203.0.113.10:443#US-01"))
	src := f.seedRemoteSource(t, "冷却测试源", upstream, 0)
	src.ProbeMode = model.SubProbeModeAuto
	if err := f.sourceRepo.Update(src); err != nil {
		t.Fatalf("Update source failed: %v", err)
	}
	if err := f.mgr.RefreshSource(ctx, src.ID); err != nil {
		t.Fatalf("RefreshSource failed: %v", err)
	}

	nodes, err := f.mgr.GetAllNodes(ctx)
	if err != nil || len(nodes) == 0 {
		t.Fatalf("expected seeded node, got len=%d err=%v", len(nodes), err)
	}
	nodeKey := NodeKey(nodes[0])

	var probeCalls int
	f.mgr.SetServerQualityGetter(func(_ context.Context, _ string, _ string) *model.IPQualityResult {
		return &model.IPQualityResult{IsSongzhong: false, SongzhongReason: "test-ok"}
	})
	f.mgr.SetNodeProber(&testNodeProber{
		onProbe: func(targets []model.RemoteNodeProbeTarget) []model.RemoteNodeProbeResult {
			probeCalls++
			out := make([]model.RemoteNodeProbeResult, 0, len(targets))
			for _, tgt := range targets {
				out = append(out, model.RemoteNodeProbeResult{
					Key:       tgt.Key,
					IsAlive:   true,
					LatencyMs: 42.0,
				})
			}
			return out
		},
	})

	// Seed a fresh status checked 5 minutes ago
	f.mgr.songzhongMap.Store(nodeKey, &model.SubSongzhongStatus{
		NodeKey:   nodeKey,
		IsAlive:   true,
		LatencyMs: 25.0,
		CheckedAt: time.Now().Add(-5 * time.Minute),
	})

	// Non-force patrol must skip recently checked node
	rep, err := f.mgr.PatrolAllNodes(ctx, false)
	if err != nil {
		t.Fatalf("PatrolAllNodes(false) failed: %v", err)
	}
	if probeCalls != 0 {
		t.Fatalf("expected 0 probe calls within cooldown window, got %d", probeCalls)
	}
	if rep.TotalNodes != 1 || rep.AliveNodes != 1 {
		t.Fatalf("expected cached node accounted in patrol report, got %+v", rep)
	}

	// Force patrol must re-probe regardless of cooldown
	if _, err := f.mgr.PatrolAllNodes(ctx, true); err != nil {
		t.Fatalf("PatrolAllNodes(true) failed: %v", err)
	}
	if probeCalls == 0 {
		t.Fatalf("expected force patrol to invoke prober")
	}
}

type testNodeProber struct {
	onProbe func(targets []model.RemoteNodeProbeTarget) []model.RemoteNodeProbeResult
}

func (p *testNodeProber) ProbeNodesViaNode(_ context.Context, _ string, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error) {
	return p.onProbe(targets), nil
}

func (p *testNodeProber) ProbeNodesWithAutoNode(_ context.Context, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error) {
	return p.onProbe(targets), nil
}

// TestSubProfileNodePipelineTakesPrecedenceAndEmbedsLocal 验证 SubProfile.NodePipeline 作为唯一真实源：
// 1. 当输出关联的 SubProfile 包含 NodePipeline 时，过滤、重命名与自建节点并入直接由 Profile 驱动并覆盖旧 RuleIDs；
// 2. 更新 Profile.NodePipeline 会立刻反映在订阅预览与输出渲染中；
// 3. 当 Profile.NodePipeline == nil 时兼容回退到 legacy out.RuleIDs。
func TestSubProfileNodePipelineTakesPrecedenceAndEmbedsLocal(t *testing.T) {
	f := newMgrFixture(t)
	f.seedLocalNode(t)
	upstream := f.newUpstream(t, b64Sub("trojan://pw1@jp.example.com:443#JP-01\nvless://uuid2@us.example.com:443#US-01"))
	src := f.seedRemoteSource(t, "机场源", upstream, 0)

	// 旧规则仅保留 US 且不并入自建节点
	legacyRule := &model.ConversionRule{
		Name:            "旧规则",
		IncludeKeywords: "US",
		DedupBy:         model.DedupByFullLink,
		SortBy:          model.SortBySource,
		EmbedLocalNodes: false,
	}
	if err := f.ruleRepo.Create(legacyRule); err != nil {
		t.Fatalf("创建旧规则失败: %v", err)
	}

	// 新声明式 Profile 保留 JP 且开启 EmbedLocalNodes + 重命名模板
	prof := &model.SubProfile{
		Name: "统一声明方案",
		NodePipeline: &model.NodePipelineConfig{
			IncludeKeywords: "JP,HK",
			DedupBy:         model.DedupByFullLink,
			SortBy:          model.SortBySource,
			RenameTemplate:  "Unified-{name}",
			EmbedLocalNodes: true,
		},
		Groups: []model.ProxyGroupDef{
			{Name: "节点选择", Type: model.GroupTypeSelect, ExcludeInvalid: true},
		},
		Rules: []string{"MATCH,节点选择"},
	}
	if err := f.profileRepo.Create(prof); err != nil {
		t.Fatalf("创建 Profile 失败: %v", err)
	}

	out := &model.SubscriptionOutput{
		Name:        "统一输出",
		Token:       "tok_unified_profile",
		Format:      model.OutputFormatClashMeta,
		SourceIDs:   []string{src.ID},
		RuleIDs:     []string{legacyRule.ID},
		ProfileID:   prof.ID,
		CacheTTLSec: 300,
		Enabled:     true,
	}
	if err := f.outputRepo.Create(out); err != nil {
		t.Fatalf("创建输出失败: %v", err)
	}

	pv := f.mgr.PreviewOutput(context.Background(), out.ID, "")
	if !pv.OK {
		t.Fatalf("PreviewOutput 失败: %s", pv.Error)
	}
	// Profile.NodePipeline 应当生效：保留 Unified-JP-01 与自建 Unified-HK-01，剔除 US-01
	if pv.NodeCount != 2 {
		t.Fatalf("期望 Profile.NodePipeline 筛选出 2 个节点（JP + 自建 HK），实际 %d: %+v", pv.NodeCount, pv.Nodes)
	}
	for _, n := range pv.Nodes {
		if !strings.HasPrefix(n.Name, "Unified-") {
			t.Fatalf("期望节点经 NodePipeline 重命名，实际: %s", n.Name)
		}
		if strings.Contains(n.Name, "US-01") {
			t.Fatalf("Profile.NodePipeline 应覆盖旧 RuleIDs，不应保留 US-01")
		}
	}

	served1, err := f.mgr.ServeOutput(context.Background(), out.ID, "")
	if err != nil {
		t.Fatalf("ServeOutput 失败: %v", err)
	}
	if !strings.Contains(served1.Content, "Unified-HK-01") || strings.Contains(served1.Content, "US-01") {
		t.Fatalf("ServeOutput 未应用 NodePipeline:\n%s", served1.Content)
	}

	// 验证当 NodePipeline == nil 时向后兼容回退到 legacy RuleIDs
	prof.NodePipeline = nil
	if err := f.profileRepo.Update(prof); err != nil {
		t.Fatalf("清空 NodePipeline 失败: %v", err)
	}
	servedFallback, err := f.mgr.ServeOutput(context.Background(), out.ID, "")
	if err != nil {
		t.Fatalf("回退 ServeOutput 失败: %v", err)
	}
	if !strings.Contains(servedFallback.Content, "US-01") || strings.Contains(servedFallback.Content, "HK-01") {
		t.Fatalf("NodePipeline 为空时应回退至 legacy RuleIDs:\n%s", servedFallback.Content)
	}
}
