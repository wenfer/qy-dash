// Package subscriber 的 Manager 负责取源调度与结果缓存。
//
// 客户端拉取订阅是高频行为（Clash 默认 60s 一次，多设备会放大到分钟级），
// 若每次请求都回源拉取全部上游机场站，既慢又极易触发上游风控。因此：
//
//   - 后台定时刷新上游，内容变化时写回 content_hash
//   - 公开端点按「内容派生缓存键」命中已渲染结果
//   - 上游故障时继续服务旧缓存（降级可用）
package subscriber

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

const (
	// scanInterval 后台扫描周期。
	scanInterval = 60 * time.Second
	// defaultPatrolInterval 后台节点可用性定时巡检周期。
	defaultPatrolInterval = 1 * time.Hour
	// sourceRefreshInterval 同一源两次自动刷新的最小间隔。
	// 上游机场站风控敏感，不宜过于频繁；客户端侧由 cache_ttl_sec 兜底新鲜度。
	sourceRefreshInterval = 6 * time.Hour
	// previewSampleLimit 预览返回的样本节点上限。
	previewSampleLimit = 20
	// outputPreviewNodeLimit 输出预览返回的节点上限。
	outputPreviewNodeLimit = 100

	// pipelineVersion 渲染管线版本，参与缓存键。
	//
	// 任何**改变渲染产物字节**的改动都必须递增它：名称唯一化规则、策略组
	// 展开方式、调和策略、模板语法……否则升级后缓存里的旧字节会继续被服务
	// 到 TTL 到期（最长 24h），用户看到「升级了但订阅没变」。
	//
	// 没有任何自动机制能发现你忘记递增，只能靠这条注释和 code review。
	pipelineVersion = 3
)

// hitCounter 是命中数的内存累加器。
//
// 公开订阅端点是高频请求路径，而本项目 SetMaxOpenConns(1)：每服务一次就写一次
// SQLite，会与缓存读取争抢唯一连接，把一次「读缓存」变成「读+写」。
// 因此先在内存累加，随 Sweep 周期批量落库。进程重启会丢失尚未落库的计数，
// 对「命中统计」这类近似指标可接受。
type hitCounter struct {
	mu      sync.Mutex
	pending map[string]int
}

func newHitCounter() *hitCounter {
	return &hitCounter{pending: make(map[string]int)}
}

func (c *hitCounter) add(id string, n int) {
	if c == nil || id == "" || n <= 0 {
		return
	}
	c.mu.Lock()
	c.pending[id] += n
	c.mu.Unlock()
}

// drain 取走并清空当前累计值。
func (c *hitCounter) drain() map[string]int {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.pending) == 0 {
		return nil
	}
	out := c.pending
	c.pending = make(map[string]int)
	return out
}

// Manager 拥有上游刷新循环与转换结果缓存。
type Manager struct {
	sourceRepo   *store.SubscriptionSourceRepo
	ruleRepo     *store.ConversionRuleRepo
	outputRepo   *store.SubscriptionOutputRepo
	cacheRepo    *store.SubCacheRepo
	nodeRepo     *store.NodeRepository
	profileRepo  *store.SubProfileRepo
	serverRepo   *store.ServerRepository
	fetcher      *Fetcher
	proxyFetcher RemoteProxyFetcher
	remoteProber RemoteNodeProber

	// ServerQualityGetter 运行时获取服务器 IP 质量与送中检测结果（支持联动 VPS Agent 执行真实双网卡/双栈判定）
	serverQualityGetter ServerQualityGetter

	// songzhongMap 内存送中判定状态映射（nodeKey -> *model.SubSongzhongStatus）
	songzhongMap sync.Map

	// nameOverrideMap 内存节点名称覆盖映射（nodeKey -> customName），与 sub_node_name_overrides 同步
	nameOverrideMap sync.Map

	// geoRenameRunMu 仅防止按 IP 规范命名任务重入（长任务期间持有，绝不用于状态读写）
	geoRenameRunMu sync.Mutex
	// geoRenameStateMu 仅瞬时保护异步任务状态字段的读写
	geoRenameStateMu sync.Mutex
	geoRenameRunning bool
	geoRenameState   geoRenameTaskState

	// interval 扫描周期
	interval time.Duration

	mu sync.RWMutex
	// inflight 防止定时刷新与手动刷新 API 并发拉取同一源
	inflight map[string]struct{}
	// inflightOutput 防止同一输出的并发构建
	inflightOutput map[string]*sync.Mutex

	stopOnce sync.Once
	stopChan chan struct{}

	// hits 内存命中累加器，随 Sweep 批量落库
	hits *hitCounter

	// onChange 状态变更回调（前端轮询/WS 刷新用）
	onChange func(sourceID string, status string)

	// disableBackgroundProbe 测试环境下禁用异步网络探测
	disableBackgroundProbe bool

	// trafficGetter 获取当月实际计算流量回调函数
	trafficGetter MonthTrafficGetter

	// patrolMu 巡检任务并发锁与报表读写锁
	patrolMu sync.RWMutex
	// patrolReport 节点巡检执行状态与统计汇总
	patrolReport model.NodePatrolReport
	// isPatrolling 巡检正在运行中标记
	isPatrolling bool
	// patrolInterval 巡检周期
	patrolInterval time.Duration
}

func NewManager(
	sourceRepo *store.SubscriptionSourceRepo,
	ruleRepo *store.ConversionRuleRepo,
	outputRepo *store.SubscriptionOutputRepo,
	cacheRepo *store.SubCacheRepo,
	nodeRepo *store.NodeRepository,
	profileRepo *store.SubProfileRepo,
) *Manager {
	m := &Manager{
		sourceRepo:     sourceRepo,
		ruleRepo:       ruleRepo,
		outputRepo:     outputRepo,
		cacheRepo:      cacheRepo,
		nodeRepo:       nodeRepo,
		profileRepo:    profileRepo,
		fetcher:        NewFetcher(),
		interval:       scanInterval,
		patrolInterval: defaultPatrolInterval,
		inflight:       make(map[string]struct{}),
		inflightOutput: make(map[string]*sync.Mutex),
		hits:           newHitCounter(),
		stopChan:       make(chan struct{}),
	}
	m.initSongzhongCache()
	m.loadNameOverrides()
	return m
}

// SetServerRepo 注入服务器仓库引用，供自建节点送中判定关联
func (m *Manager) SetServerRepo(repo *store.ServerRepository) {
	m.mu.Lock()
	m.serverRepo = repo
	m.mu.Unlock()
}

// ServerQualityGetter 运行时获取服务器 IP 质量检测结果的函数类型（接收 ctx 支持按需向 Agent 发起诊断）
type ServerQualityGetter func(ctx context.Context, serverID string, host string) *model.IPQualityResult

// SetServerQualityGetter 注入服务器 IP 质量检测结果获取函数
func (m *Manager) SetServerQualityGetter(fn ServerQualityGetter) {
	m.mu.Lock()
	m.serverQualityGetter = fn
	m.mu.Unlock()
}

// MonthTrafficGetter 获取当前自然月实际计算流量函数（出站字节，入站字节）
type MonthTrafficGetter func() (sent, recv uint64)

// SetTrafficGetter 注入获取当前自然月实际计算流量的回调函数
func (m *Manager) SetTrafficGetter(fn MonthTrafficGetter) {
	m.mu.Lock()
	m.trafficGetter = fn
	m.mu.Unlock()
}

// loadProfile 按输出绑定加载整形方案，并编译成渲染期形态。
//
// profile_id 为空 → 内置默认方案（与引入该字段前的行为一致）。
// 查不到（方案被删而引用未清）→ 同样退回默认方案，但这是**可观测的降级**：
// cacheKey 会写入 missing 标记，使键必然与「方案存在」时不同。
func (m *Manager) loadRawProfile(out *model.SubscriptionOutput) (*model.SubProfile, error) {
	if out == nil || out.ProfileID == "" || m.profileRepo == nil {
		return nil, nil
	}
	return m.profileRepo.GetByID(out.ProfileID)
}

func renderProfileFromModel(out *model.SubscriptionOutput, p *model.SubProfile) (*RenderProfile, error) {
	if p == nil {
		if out != nil && out.ProfileID != "" {
			log.Printf("[订阅转换] 输出 %s 引用的整形方案 %s 不存在，退回默认方案", out.ID, out.ProfileID)
		}
		return nil, nil
	}
	if len(p.Groups) == 0 {
		// 「有方案但一个组都没定义」与「没挂方案」对渲染端是同一件事，
		// 同样按格式走默认，而不是统一替换成 Clash 默认。
		return nil, nil
	}
	rp, err := buildRenderProfile(p)
	if err != nil {
		return nil, err
	}
	return &rp, nil
}

// loadProfile 加载输出挂载的整形方案，编译为渲染期形态。
//
// 返回指针且**四种「无方案」状态都返回 nil**——没挂方案、仓储未注入、
// 引用的方案已被删除、方案一个组都没定义。nil 会交给
// RenderWithProfile 按格式分流到各自的默认方案（Clash 用中文组名、
// sing-box 用 proxy / auto）。绝不能在这里替下游选定 defaultRenderProfile()：
// 那会让 sing-box 拿到 Clash 的组名，存量订阅的组 tag 随升级静默突变
// （由 TestServeOutputSingboxDefaultKeepsLegacyTags 锁定）。
func (m *Manager) loadProfile(out *model.SubscriptionOutput) (*RenderProfile, error) {
	p, err := m.loadRawProfile(out)
	if err != nil {
		return nil, err
	}
	return renderProfileFromModel(out, p)
}

// resolveEffectiveRules 统一解析输出订阅生效的节点转换规则：
// 若关联的 SubProfile 已配置声明式 NodePipeline，则以其为唯一真实源；
// 否则兼容回退到旧版 out.RuleIDs。
func (m *Manager) resolveEffectiveRules(out *model.SubscriptionOutput, rawProfile *model.SubProfile) ([]*model.ConversionRule, error) {
	if rawProfile != nil && rawProfile.NodePipeline != nil {
		return []*model.ConversionRule{rawProfile.NodePipeline.ToConversionRule()}, nil
	}
	if out == nil {
		return nil, nil
	}
	return m.loadRules(out.RuleIDs)
}

// SetChangeHook 注册状态变更回调。
func (m *Manager) SetChangeHook(fn func(sourceID string, status string)) {
	m.mu.Lock()
	m.onChange = fn
	m.mu.Unlock()
}

// SetFetcher 替换取源器（依赖注入，便于测试注入放行 loopback 的 Fetcher）。
func (m *Manager) SetFetcher(f *Fetcher) {
	m.mu.Lock()
	m.fetcher = f
	m.mu.Unlock()
}

// SetProxyFetcher 注入节点代拉取服务。
func (m *Manager) SetProxyFetcher(pf RemoteProxyFetcher) {
	m.mu.Lock()
	m.proxyFetcher = pf
	m.mu.Unlock()
}

// RemoteNodeProber 抽象通过在线 VPS Agent 远端批量探测节点存活与延迟的能力
type RemoteNodeProber interface {
	ProbeNodesViaNode(ctx context.Context, serverID string, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error)
	ProbeNodesWithAutoNode(ctx context.Context, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error)
}

// SetNodeProber 注入远端节点代测服务。
func (m *Manager) SetNodeProber(np RemoteNodeProber) {
	m.mu.Lock()
	m.remoteProber = np
	m.mu.Unlock()
}

func (m *Manager) currentNodeProber() RemoteNodeProber {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.remoteProber
}

// resolveSourceProbeMode 解析订阅源生效的节点测活模式：
// 未配置或 direct 返回 direct；follow 跟随 ProxyMode；其余返回 auto 或 node:<id>。
func resolveSourceProbeMode(src *model.SubscriptionSource) string {
	if src == nil {
		return model.SubProbeModeDirect
	}
	pm := strings.TrimSpace(src.ProbeMode)
	if pm == "" || pm == model.SubProbeModeDirect {
		return model.SubProbeModeDirect
	}
	if pm == model.SubProbeModeFollow {
		proxyMode := strings.TrimSpace(src.ProxyMode)
		if proxyMode == "" || proxyMode == model.SubProxyModeDirect {
			return model.SubProbeModeDirect
		}
		return proxyMode
	}
	return pm
}

func (m *Manager) currentProxyFetcher() RemoteProxyFetcher {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.proxyFetcher
}

// fetchSourceWithProxy 根据源的 ProxyMode 配置决定是走直连还是走探针节点代拉。
func (m *Manager) fetchSourceWithProxy(ctx context.Context, src *model.SubscriptionSource, headers map[string]string, etag string, timeoutSec int) (*FetchResult, error) {
	mode := strings.TrimSpace(src.ProxyMode)
	if mode == "" || mode == model.SubProxyModeDirect {
		return m.currentFetcher().Fetch(ctx, src.URLPlain, headers, etag, timeoutSec)
	}

	pf := m.currentProxyFetcher()
	if pf == nil {
		// 未注入代拉服务时平滑降级直连
		return m.currentFetcher().Fetch(ctx, src.URLPlain, headers, etag, timeoutSec)
	}

	if mode == model.SubProxyModeAuto {
		res, err := pf.FetchWithAutoNode(ctx, src.URLPlain, headers, etag, timeoutSec)
		if err != nil {
			return nil, fmt.Errorf("节点池代理代拉失败: %w", err)
		}
		return res, nil
	}

	if strings.HasPrefix(mode, "node:") {
		serverID := strings.TrimPrefix(mode, "node:")
		res, err := pf.FetchViaNode(ctx, serverID, src.URLPlain, headers, etag, timeoutSec)
		if err != nil {
			return nil, fmt.Errorf("指定节点 (ID: %s) 代拉失败: %w", serverID, err)
		}
		return res, nil
	}

	return m.currentFetcher().Fetch(ctx, src.URLPlain, headers, etag, timeoutSec)
}

// Start 启动定时刷新循环与后台节点巡检任务。
func (m *Manager) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(m.currentInterval())
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-m.stopChan:
				return
			case <-ticker.C:
				if err := m.Sweep(ctx); err != nil {
					log.Printf("[订阅转换] 周期刷新失败: %v", err)
				}
				// 惰性清理过期缓存行
				if err := m.cacheRepo.PurgeExpired(); err != nil {
					log.Printf("[订阅转换] 清理过期缓存失败: %v", err)
				}
				// 批量落库命中数：放在 tick 而非 Sweep 内，
				// 以免某次刷新出错就跳过计数落库
				m.flushHits()
			}
		}
	}()

	// 启动后台定时节点可用性巡检
	go m.startPatrolLoop(ctx)
}

// Stop 终止刷新循环（幂等）。
func (m *Manager) Stop() {
	m.stopOnce.Do(func() { close(m.stopChan) })
}

func (m *Manager) currentInterval() time.Duration {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.interval <= 0 {
		return scanInterval
	}
	return m.interval
}

// ---- inflight 守卫 ----

func (m *Manager) acquireSource(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, busy := m.inflight[id]; busy {
		return false
	}
	m.inflight[id] = struct{}{}
	return true
}

func (m *Manager) releaseSource(id string) {
	m.mu.Lock()
	delete(m.inflight, id)
	m.mu.Unlock()
}

// outputLock 返回该输出的构建锁，保证同一输出并发请求只构建一次。
func (m *Manager) outputLock(id string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	if lock, ok := m.inflightOutput[id]; ok {
		return lock
	}
	lock := &sync.Mutex{}
	m.inflightOutput[id] = lock
	return lock
}

// ---- 取源调度 ----

// Sweep 刷新所有「到期需刷新」的启用中源，并更新自建节点缓存与送中状态。
func (m *Manager) Sweep(ctx context.Context) error {
	sources, err := m.sourceRepo.ListEnabled()
	if err != nil {
		return err
	}
	for _, s := range sources {
		if !m.needsRefresh(s) {
			continue
		}
		if err := m.RefreshSource(ctx, s.ID); err != nil {
			// 单源失败不影响整体（错误已写入 last_error）
			log.Printf("[订阅转换] 刷新源 %s 失败: %v", s.Name, err)
		}
	}

	// 周期同步自建节点缓存
	if _, err := m.loadBuiltinNodes(); err != nil {
		log.Printf("[订阅转换] 周期同步自建节点失败: %v", err)
	}
	return nil
}

// flushHits 把内存中累计的命中数落库。落库失败则回填，
// 避免计数丢失后下个周期又被覆盖。
func (m *Manager) flushHits() {
	for id, n := range m.hits.drain() {
		if err := m.outputRepo.AddHits(id, n); err != nil {
			log.Printf("[订阅转换] 记录订阅命中数失败 (output=%s, n=%d): %v", id, n, err)
			m.hits.add(id, n)
		}
	}
}

// needsRefresh 判断源是否到达自动刷新时间点。
func (m *Manager) needsRefresh(s *model.SubscriptionSource) bool {
	if s.SourceType != model.SubSourceRemote {
		return false // 内置源无远端内容需刷新
	}
	if s.LastFetchAt == nil {
		return true
	}
	return time.Since(*s.LastFetchAt) >= sourceRefreshInterval
}

// RefreshSource 立即拉取并解析指定源，回写运行时状态。
// 拉取失败时记录 last_error 但保留旧状态内容（降级可用）。
func (m *Manager) RefreshSource(ctx context.Context, sourceID string) error {
	if !m.acquireSource(sourceID) {
		return nil // 已有刷新在进行中
	}
	defer m.releaseSource(sourceID)

	src, err := m.sourceRepo.GetByID(sourceID)
	if err != nil {
		return err
	}
	if src == nil {
		return fmt.Errorf("订阅源不存在")
	}

	if src.SourceType == model.SubSourceBuiltinXray {
		nodes, err := m.loadBuiltinNodes()
		if err != nil {
			m.recordSourceError(src, err)
			return err
		}
		now := time.Now().UTC()
		src.LastFetchAt = &now
		src.LastSuccessAt = &now
		src.LastStatus = model.SubStatusOK
		src.LastError = ""
		src.NodeCount = len(nodes)
		src.ContentHash = hashNodes(nodes)
		_ = m.sourceRepo.SaveSourceNodes(src.ID, nodes)
		go m.DetectSongzhongForNodes(nodes)
		if err := m.sourceRepo.UpdateFetchStatus(src); err != nil {
			return err
		}
		m.notify(src.ID, string(model.SubStatusOK))
		return nil
	}

	if strings.TrimSpace(src.URLPlain) == "" {
		err := fmt.Errorf("订阅源未配置 URL")
		m.recordSourceError(src, err)
		return err
	}

	headers, err := parseRequestHeaders(src.RequestHeaders)
	if err != nil {
		m.recordSourceError(src, err)
		return err
	}

	nodes, fetchMeta, err := m.fetchAndParse(ctx, src, headers)
	now := time.Now().UTC()
	if err == errNotModified {
		// 上游 304：内容未变，仅刷新时间戳，节点数与内容哈希沿用旧值
		src.LastFetchAt = &now
		src.LastSuccessAt = &now
		src.LastStatus = model.SubStatusOK
		src.LastError = ""
		if err := m.sourceRepo.UpdateFetchStatus(src); err != nil {
			return err
		}
		m.notify(src.ID, string(model.SubStatusOK))
		return nil
	}
	if err != nil {
		m.recordSourceError(src, err)
		return err
	}
	src.LastFetchAt = &now
	src.LastSuccessAt = &now
	src.LastStatus = model.SubStatusOK
	src.LastError = ""
	src.NodeCount = len(nodes)
	src.ContentHash = hashNodes(nodes)
	if fetchMeta.etag != "" {
		src.LastETag = fetchMeta.etag
	}
	src.LastUserInfo = fetchMeta.userInfo
	_ = m.sourceRepo.SaveSourceNodes(src.ID, nodes)
	go m.DetectSongzhongForNodes(nodes)
	if err := m.sourceRepo.UpdateFetchStatus(src); err != nil {
		return err
	}
	m.notify(src.ID, string(model.SubStatusOK))
	return nil
}

// fetchMeta 记录一次拉取协商到的元信息。
type fetchMeta struct {
	etag     string
	userInfo string
}

// fetchAndParse 拉取并按源配置解析上游内容。
func (m *Manager) fetchAndParse(ctx context.Context, src *model.SubscriptionSource, headers map[string]string) ([]model.ProxyNode, fetchMeta, error) {
	res, err := m.fetchSourceWithProxy(ctx, src, headers, src.LastETag, src.TimeoutSec)
	if err != nil {
		return nil, fetchMeta{}, err
	}
	if res.NotModified {
		// 上游 304：内容未变，若上游本次仍携带 userinfo 则更新，否则沿用旧值
		userInfo := src.LastUserInfo
		if res.UserInfo != "" {
			userInfo = res.UserInfo
		}
		return nil, fetchMeta{etag: src.LastETag, userInfo: userInfo}, errNotModified
	}

	nodes, err := m.parseByFormat(src.Format, res.Content)
	if err != nil {
		return nil, fetchMeta{}, err
	}
	// 标注来源，便于前端溯源与 {source} 占位符
	for i := range nodes {
		nodes[i].SourceID = src.ID
		nodes[i].SourceName = src.Name
		nodes[i].SourceOrder = src.SortOrder
	}
	return nodes, fetchMeta{etag: res.ETag, userInfo: res.UserInfo}, nil
}

// errNotModified 表示上游返回 304（内容未变化）。
var errNotModified = fmt.Errorf("上游内容未变化")

// parseByFormat 按源配置解析上游内容；format=auto 时自动嗅探。
func (m *Manager) parseByFormat(format model.SubSourceFormat, content string) ([]model.ProxyNode, error) {
	switch format {
	case model.SubFormatV2ray:
		return ParseV2rayBase64(content)
	case model.SubFormatClash:
		return ParseClashYAML(content)
	case model.SubFormatSingbox:
		return ParseSingboxJSON(content)
	default:
		return ParseContent(content)
	}
}

// recordSourceError 回写失败状态（保留旧缓存继续服务）。
func (m *Manager) recordSourceError(src *model.SubscriptionSource, cause error) {
	now := time.Now().UTC()
	src.LastFetchAt = &now
	src.LastStatus = model.SubStatusError
	src.LastError = truncateError(cause)
	_ = m.sourceRepo.UpdateFetchStatus(src)
	m.notify(src.ID, string(model.SubStatusError))
}

func truncateError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if len(msg) > 500 {
		msg = msg[:500] + "..."
	}
	return msg
}

func parseRequestHeaders(raw string) (map[string]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, fmt.Errorf("自定义请求头不是合法的 JSON 对象: %w", err)
	}
	return m, nil
}

// ---- 内置源 ----

func (m *Manager) loadBuiltinNodes() ([]model.ProxyNode, error) {
	nodes, err := m.nodeRepo.ListWithShareLink()
	if err != nil {
		return nil, err
	}
	parsed := FetchBuiltinNodes(nodes)
	_ = m.sourceRepo.SaveSourceNodes("builtin_xray", parsed)
	go m.DetectSongzhongForNodes(parsed)
	return parsed, nil
}

// ---- Merge / 转换 ----

// profileAllowsUnavailableNodes 判断整形方案中是否存在关闭了「过滤不可用节点」(ExcludeInvalid=false)
// 且负责承接底层物理节点的策略组；若有，mergeNodes 不在源头抢先丢弃离线节点，交由规则与各策略组独立控制。
func profileAllowsUnavailableNodes(profile *RenderProfile) bool {
	if profile == nil {
		return false
	}
	for _, g := range profile.Groups {
		if g.Selector != nil && !g.Selector.ExcludeInvalid {
			return true
		}
	}
	return false
}

// mergeNodes 按 sub_sources.sort_order 升序拼接各源节点。
// builtin_xray 类型的源直接读自建节点；任一引用规则勾选 embed_local_nodes 时
// 额外并入全部自建节点（多个来源/规则勾选也只并入一次）。
func (m *Manager) mergeNodes(ctx context.Context, out *model.SubscriptionOutput, rules []*model.ConversionRule, allowUnavailable bool) ([]model.ProxyNode, []string, []model.OutputSourceStatus, bool, error) {
	all, err := m.sourceRepo.List()
	if err != nil {
		return nil, nil, nil, false, err
	}
	byID := make(map[string]*model.SubscriptionSource, len(all))
	for _, s := range all {
		byID[s.ID] = s
	}

	var warnings []string
	var sourceBreakdown []model.OutputSourceStatus
	var hasDegraded bool

	// 按输出声明的源集合，并按 sort_order 升序拼接
	var picked []*model.SubscriptionSource
	for _, id := range out.SourceIDs {
		if s, ok := byID[id]; ok {
			picked = append(picked, s)
		} else {
			warnings = append(warnings, fmt.Sprintf("输出订阅引用了不存在的订阅源 (ID: %s)", id))
			sourceBreakdown = append(sourceBreakdown, model.OutputSourceStatus{
				ID:     id,
				Name:   "已删除/不存在的源",
				Type:   "unknown",
				Status: "not_found",
				Error:  "未在订阅源列表中找到该源（ID 引用无效）",
			})
		}
	}
	sort.SliceStable(picked, func(i, j int) bool {
		return picked[i].SortOrder < picked[j].SortOrder
	})

	var nodes []model.ProxyNode
	// builtinMerged 标记本次合并是否已并入自建节点，避免多个源重复追加
	builtinMerged := false
	remoteCount, remoteFailed := 0, 0
	for _, s := range picked {
		if !s.Enabled {
			warnings = append(warnings, fmt.Sprintf("订阅源「%s」处于停用状态，已跳过其节点", s.Name))
			sourceBreakdown = append(sourceBreakdown, model.OutputSourceStatus{
				ID:     s.ID,
				Name:   s.Name,
				Type:   string(s.SourceType),
				Status: "disabled",
				Error:  "订阅源已被停用",
			})
			continue
		}
		if s.SourceType == model.SubSourceBuiltinXray {
			if !builtinMerged {
				builtin, err := m.loadBuiltinNodes()
				if err != nil {
					warnings = append(warnings, fmt.Sprintf("自建节点加载失败：%v", err))
					sourceBreakdown = append(sourceBreakdown, model.OutputSourceStatus{
						ID:     s.ID,
						Name:   s.Name,
						Type:   "builtin_xray",
						Status: "error",
						Error:  err.Error(),
					})
					return nil, nil, nil, false, err
				}
				nodes = append(nodes, m.annotate(builtin, s.ID, s.Name, s.SortOrder, s.EffectivePrefix())...)
				builtinMerged = true
				sourceBreakdown = append(sourceBreakdown, model.OutputSourceStatus{
					ID:        s.ID,
					Name:      s.Name,
					Type:      "builtin_xray",
					NodeCount: len(builtin),
					Status:    "ok",
				})
			}
			continue
		}
		remoteCount++
		sourceNodes, cachedFallback, err := m.nodesOfSource(ctx, s)
		if err != nil {
			if cachedFallback && len(sourceNodes) > 0 {
				hasDegraded = true
				warnings = append(warnings, fmt.Sprintf("订阅源「%s」远程抓取失败（%v），已降级使用上次成功的 %d 个缓存节点", s.Name, err, len(sourceNodes)))
				sourceBreakdown = append(sourceBreakdown, model.OutputSourceStatus{
					ID:        s.ID,
					Name:      s.Name,
					Type:      "remote",
					NodeCount: len(sourceNodes),
					Status:    "cached_fallback",
					Error:     fmt.Sprintf("抓取失败（已降级缓存）：%v", err),
				})
				nodes = append(nodes, sourceNodes...)
			} else {
				// 单源失败且无缓存可用：跳过该源，其余源继续服务
				log.Printf("[订阅转换] 合并阶段拉取源 %s 失败: %v", s.Name, err)
				warnings = append(warnings, fmt.Sprintf("订阅源「%s」远程拉取/解析失败：%v（该源 0 个节点并入输出）", s.Name, err))
				sourceBreakdown = append(sourceBreakdown, model.OutputSourceStatus{
					ID:     s.ID,
					Name:   s.Name,
					Type:   "remote",
					Status: "error",
					Error:  err.Error(),
				})
				remoteFailed++
				continue
			}
		} else {
			if len(sourceNodes) == 0 {
				warnings = append(warnings, fmt.Sprintf("订阅源「%s」拉取成功但解析出 0 个有效节点（当前配置格式：%s）", s.Name, s.Format))
			}
			nodes = append(nodes, sourceNodes...)
			sourceBreakdown = append(sourceBreakdown, model.OutputSourceStatus{
				ID:        s.ID,
				Name:      s.Name,
				Type:      "remote",
				NodeCount: len(sourceNodes),
				Status:    "ok",
			})
		}
	}

	// 全部远端源都失败且没有任何节点：视为构建失败，让上层走降级（服务旧缓存），
	// 而不是把一份空订阅发给客户端。
	if remoteCount > 0 && remoteFailed == remoteCount && len(nodes) == 0 {
		return nil, warnings, sourceBreakdown, false, fmt.Errorf("全部 %d 个远端订阅源均拉取失败", remoteCount)
	}

	// 规则级开关：任一规则勾选即并入自建节点（已并入过则不重复追加）
	if !builtinMerged && rulesIncludeLocalNodes(rules) {
		builtin, err := m.loadBuiltinNodes()
		if err != nil {
			return nil, warnings, sourceBreakdown, false, err
		}
		nodes = append(nodes, builtin...)
	}

	// 注入节点送中、存活状态标记与综合质量权重
	for i := range nodes {
		nodes[i].RequiresFronting = nodeRequiresFronting(nodes[i])
		nodes[i].IsResidential = isNodeResidential(nodes[i])
		if nodes[i].RequiresFronting {
			nodes[i].IsAlive = strings.TrimSpace(nodes[i].Host) != "" && nodes[i].Port > 0 && nodes[i].Port <= 65535
			nodes[i].IsSongzhong = false
			nodes[i].SongzhongReason = "需前置代理，跳过巡检"
			nodes[i].Weight = CalculateNodeWeight(nodes[i], nodes[i].IsAlive, 0, false)
			continue
		}
		nodes[i].IsSongzhong = m.IsNodeSongzhong(nodes[i])
		nodes[i].IsAlive = m.IsNodeAlive(nodes[i])
		if st := m.GetNodeStatus(nodes[i]); st != nil {
			nodes[i].LatencyMs = st.LatencyMs
			nodes[i].CheckError = st.CheckError
			nodes[i].SongzhongReason = st.Reason
			nodes[i].Weight = st.Weight
		} else {
			nodes[i].Weight = CalculateNodeWeight(nodes[i], nodes[i].IsAlive, nodes[i].LatencyMs, nodes[i].IsSongzhong)
		}
	}

	// 当策略组全部开启过滤（或未挂载允许不可用节点的方案）时，从源头过滤无效与离线节点；
	// 若方案中存在明确关闭 ExcludeInvalid 的策略组，则仅在此阶段过滤语法无效的空地址/非法端口节点，
	// 把「是否过滤不可用节点」下放给策略组各自决定。
	var validNodes []model.ProxyNode
	var offlineCount int
	for _, n := range nodes {
		if strings.TrimSpace(n.Host) == "" || n.Port <= 0 || n.Port > 65535 {
			offlineCount++
			continue
		}
		if !allowUnavailable && !n.IsAlive {
			offlineCount++
			continue
		}
		validNodes = append(validNodes, n)
	}
	// 熔断保护：若全部节点被判定为离线（例如测试环境或网络波动），保留有效主机与端口的节点，防止客户端因全空配置彻底崩溃
	if len(validNodes) == 0 && len(nodes) > 0 {
		for _, n := range nodes {
			if strings.TrimSpace(n.Host) != "" && n.Port > 0 && n.Port <= 65535 {
				validNodes = append(validNodes, n)
			}
		}
	} else if offlineCount > 0 {
		warnings = append(warnings, fmt.Sprintf("已从源头自动过滤 %d 个无效或离线节点（不参与任何后续条件计算）", offlineCount))
	}
	nodes = validNodes

	beforeRulesCount := len(nodes)
	ruleProcessedNodes, ruleWarnings := ApplyRulesWithWarnings(nodes, rules, out.StripPrefix, out.StripEmoji)
	warnings = append(warnings, ruleWarnings...)
	if beforeRulesCount > 0 && len(ruleProcessedNodes) == 0 {
		warnings = append(warnings, fmt.Sprintf("转换规则过滤后所有节点均被剔除（规则前 %d 个节点 -> 规则后 0 个节点），请检查分流与关键词过滤配置", beforeRulesCount))
	}

	// 为该输出订阅注入专有的自建节点客户端凭证 (UUID / Password)，保证多订阅流量单独计量
	ruleProcessedNodes = specializeBuiltinNodesForOutput(out, ruleProcessedNodes)

	return ruleProcessedNodes, warnings, sourceBreakdown, hasDegraded, nil
}

// specializeBuiltinNodesForOutput 为特定输出订阅注入专有的自建节点客户端凭据（UUID / Password），
// 实现多订阅输出连接同一节点时的内核级凭据隔离与独立流量计量。
func specializeBuiltinNodesForOutput(out *model.SubscriptionOutput, nodes []model.ProxyNode) []model.ProxyNode {
	if out == nil || out.ID == "" || len(nodes) == 0 {
		return nodes
	}
	result := make([]model.ProxyNode, len(nodes))
	for i, n := range nodes {
		if !n.IsBuiltin {
			result[i] = n
			continue
		}
		nodeCopy := n
		// 复制 Params map，避免并发修改共享引用
		nodeCopy.Params = make(map[string]string, len(n.Params)+2)
		for k, v := range n.Params {
			nodeCopy.Params[k] = v
		}

		nodeID := nodeCopy.Params["_builtin_node_id"]
		if nodeID == "" {
			nodeID = nodeCopy.Host + ":" + strconv.Itoa(nodeCopy.Port)
		}

		proto := CanonicalProtocol(nodeCopy.Protocol)
		switch proto {
		case "vless", "vmess":
			exclusiveUUID := DeriveSubClientUUID(out.ID, nodeID)
			nodeCopy.Params["uuid"] = exclusiveUUID
			if uri, ok := nodeToURI(nodeCopy); ok {
				nodeCopy.RawLink = uri
			}
		case "hysteria2", "trojan", "anytls":
			baseCred := nodeCopy.Params["password"]
			exclusivePassword := DeriveSubClientPassword(out.ID, nodeID, baseCred)
			nodeCopy.Params["password"] = exclusivePassword
			if uri, ok := nodeToURI(nodeCopy); ok {
				nodeCopy.RawLink = uri
			}
		}
		result[i] = nodeCopy
	}
	return result
}

// rulesIncludeLocalNodes 判断规则集中是否有规则要求并入自建节点。
func rulesIncludeLocalNodes(rules []*model.ConversionRule) bool {
	for _, r := range rules {
		if r != nil && r.EmbedLocalNodes {
			return true
		}
	}
	return false
}

// loadRules 按输出声明的规则顺序（各自 sort_order 升序）加载规则实体，
// 忽略已被删除的悬空引用。
func (m *Manager) loadRules(ruleIDs []string) ([]*model.ConversionRule, error) {
	if len(ruleIDs) == 0 {
		return nil, nil
	}
	var loaded []*model.ConversionRule
	for _, id := range ruleIDs {
		rule, err := m.ruleRepo.GetByID(id)
		if err != nil {
			return nil, err
		}
		if rule != nil {
			loaded = append(loaded, rule)
		}
	}
	sort.SliceStable(loaded, func(i, j int) bool {
		return loaded[i].SortOrder < loaded[j].SortOrder
	})
	return loaded, nil
}

// nodesOfSource 解析单个远端源的节点（支持故障时自动降级历史缓存，并同步回写错误状态）。
func (m *Manager) nodesOfSource(ctx context.Context, s *model.SubscriptionSource) ([]model.ProxyNode, bool, error) {
	// 优先直接读取本地节点池（由后台定时 RefreshSource / 手动刷新维护），
	// 避免客户端订阅或输出缓存过期时并发回源拉取上游，降低上游与本机压力。
	if cached, cerr := m.sourceRepo.GetSourceNodes(s.ID); cerr == nil && len(cached) > 0 {
		if s.LastStatus == model.SubStatusError {
			errMsg := s.LastError
			if errMsg == "" {
				errMsg = "最近一次上游同步失败"
			}
			return m.annotate(cached, s.ID, s.Name, s.SortOrder, s.EffectivePrefix()), true, fmt.Errorf("%s", errMsg)
		}
		return m.annotate(cached, s.ID, s.Name, s.SortOrder, s.EffectivePrefix()), false, nil
	}

	if strings.TrimSpace(s.URLPlain) == "" {
		err := fmt.Errorf("订阅源未配置 URL")
		m.recordSourceError(s, err)
		return nil, false, err
	}
	headers, err := parseRequestHeaders(s.RequestHeaders)
	if err != nil {
		m.recordSourceError(s, err)
		return nil, false, err
	}
	// 节点池尚空（如新建源首次尚未同步）：回源拉取一次并落库节点池。
	res, err := m.fetchSourceWithProxy(ctx, s, headers, "", s.TimeoutSec)
	if err != nil {
		m.recordSourceError(s, err)
		if cached, cerr := m.sourceRepo.GetSourceNodes(s.ID); cerr == nil && len(cached) > 0 {
			return m.annotate(cached, s.ID, s.Name, s.SortOrder, s.EffectivePrefix()), true, err
		}
		return nil, false, err
	}
	if res.NotModified {
		// 未发送 If-None-Match 却收到 304，属上游协议违规；给出可诊断的错误而非静默返回空
		err304 := fmt.Errorf("上游在未协商 ETag 的情况下返回 304（协议违规）")
		m.recordSourceError(s, err304)
		if cached, cerr := m.sourceRepo.GetSourceNodes(s.ID); cerr == nil && len(cached) > 0 {
			return m.annotate(cached, s.ID, s.Name, s.SortOrder, s.EffectivePrefix()), true, err304
		}
		return nil, false, err304
	}
	nodes, err := m.parseByFormat(s.Format, res.Content)
	if err != nil {
		parseErr := fmt.Errorf("内容解析失败(%s): %w", s.Format, err)
		m.recordSourceError(s, parseErr)
		if cached, cerr := m.sourceRepo.GetSourceNodes(s.ID); cerr == nil && len(cached) > 0 {
			return m.annotate(cached, s.ID, s.Name, s.SortOrder, s.EffectivePrefix()), true, parseErr
		}
		return nil, false, parseErr
	}
	_ = m.sourceRepo.SaveSourceNodes(s.ID, nodes)
	now := time.Now().UTC()
	s.LastFetchAt = &now
	s.LastSuccessAt = &now
	s.LastStatus = model.SubStatusOK
	s.LastError = ""
	s.NodeCount = len(nodes)
	s.LastUserInfo = res.UserInfo
	_ = m.sourceRepo.UpdateFetchStatus(s)
	nodesCopy := make([]model.ProxyNode, len(nodes))
	copy(nodesCopy, nodes)
	for i := range nodesCopy {
		nodesCopy[i].SourceID = s.ID
		nodesCopy[i].SourceName = s.Name
		nodesCopy[i].SourceOrder = s.SortOrder
	}
	go m.DetectSongzhongForNodes(nodesCopy)
	return m.annotate(nodes, s.ID, s.Name, s.SortOrder, s.EffectivePrefix()), false, nil
}

// currentFetcher 返回当前取源器（可被 SetFetcher 替换）。
func (m *Manager) currentFetcher() *Fetcher {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.fetcher
}

// annotate 为节点补充溯源信息并拼接源前缀（纯函数，不应用名称覆盖，供单测使用）。
func annotate(nodes []model.ProxyNode, sourceID, sourceName string, order int, prefix ...string) []model.ProxyNode {
	p := ""
	if len(prefix) > 0 {
		p = prefix[0]
	}
	for i := range nodes {
		nodes[i].SourceID = sourceID
		nodes[i].SourceName = sourceName
		nodes[i].SourceOrder = order
		nodes[i].RequiresFronting = nodeRequiresFronting(nodes[i])
		if p != "" && !strings.HasPrefix(nodes[i].Name, p) {
			nodes[i].Name = p + nodes[i].Name
		}
		nodes[i].IsResidential = isNodeResidential(nodes[i])
	}
	return nodes
}

// annotate 在标注溯源信息的同时应用持久化名称覆盖，
// 确保按 IP 归属规范化后的名称在节点列表、预览与订阅渲染中一致生效。
// 仅在节点原名无法识别地区时应用覆盖：若上游后续补全了地区标记，上游新名优先，
// 避免历史覆盖永久压过上游；源前缀仍由 annotate 统一拼接，避免重复或丢失前缀。
func (m *Manager) annotate(nodes []model.ProxyNode, sourceID, sourceName string, order int, prefix ...string) []model.ProxyNode {
	for i := range nodes {
		if nodes[i].IsTrafficInfo || DetectRegionCode(nodes[i].Name) != "" {
			continue
		}
		if custom, ok := m.nameOverride(nodes[i]); ok {
			nodes[i].Name = custom
		}
	}
	return annotate(nodes, sourceID, sourceName, order, prefix...)
}

// ---- 预览 ----

// PreviewSource 试拉取 + 解析预览（不入库、不回写状态）。
func (m *Manager) PreviewSource(ctx context.Context, sourceID string) *model.SourcePreview {
	start := time.Now()
	// Samples 必须初始化为空切片而非留 nil：本函数有 4 条提前返回分支
	// （源不存在 / 请求头非法 / 拉取失败 / 解析失败），都不经过下面的赋值，
	// nil 切片序列化成 "samples": null，前端 sourcePreview?.samples.length
	// 会直接抛 TypeError。空切片序列化成 []，前端无需判空。
	preview := &model.SourcePreview{
		ProtocolBreakdown: map[string]int{},
		Samples:           []model.ProxyNode{},
	}

	src, err := m.sourceRepo.GetByID(sourceID)
	if err != nil || src == nil {
		preview.Error = "订阅源不存在"
		preview.ElapsedMS = time.Since(start).Milliseconds()
		return preview
	}

	var nodes []model.ProxyNode
	var userInfo string

	if src.SourceType == model.SubSourceBuiltinXray {
		nodes, err = m.loadBuiltinNodes()
		preview.FormatDetected = FormatPlain
	} else {
		headers, herr := parseRequestHeaders(src.RequestHeaders)
		if herr != nil {
			preview.Error = herr.Error()
			preview.ElapsedMS = time.Since(start).Milliseconds()
			return preview
		}
		res, ferr := m.fetchSourceWithProxy(ctx, src, headers, "", src.TimeoutSec)
		if ferr != nil {
			preview.Error = ferr.Error()
			preview.ElapsedMS = time.Since(start).Milliseconds()
			return preview
		}
		userInfo = res.UserInfo
		preview.FormatDetected = DetectFormat(res.Content)
		nodes, err = m.parseByFormat(src.Format, res.Content)
	}

	preview.ElapsedMS = time.Since(start).Milliseconds()
	if err != nil {
		preview.Error = err.Error()
		return preview
	}

	for _, n := range nodes {
		preview.ProtocolBreakdown[n.Protocol]++
	}
	preview.OK = true
	preview.NodeCount = len(nodes)
	preview.UserInfo = userInfo
	nodes = m.annotate(nodes, src.ID, src.Name, src.SortOrder, src.EffectivePrefix())
	for i := range nodes {
		nodes[i].RequiresFronting = nodeRequiresFronting(nodes[i])
		if nodes[i].RequiresFronting {
			nodes[i].IsAlive = strings.TrimSpace(nodes[i].Host) != "" && nodes[i].Port > 0 && nodes[i].Port <= 65535
			nodes[i].IsSongzhong = false
			nodes[i].SongzhongReason = "需前置代理，跳过巡检"
			continue
		}
		nodes[i].IsSongzhong = m.IsNodeSongzhong(nodes[i])
		nodes[i].IsAlive = m.IsNodeAlive(nodes[i])
		if st := m.GetNodeStatus(nodes[i]); st != nil {
			nodes[i].LatencyMs = st.LatencyMs
			nodes[i].CheckError = st.CheckError
			nodes[i].SongzhongReason = st.Reason
		}
	}
	if len(nodes) > previewSampleLimit {
		preview.Samples = nodes[:previewSampleLimit]
		preview.Truncated = true
	} else if nodes != nil {
		preview.Samples = nodes
	}
	return preview
}

// PreviewOutput 用真实数据预览转换结果（不走缓存）。
func (m *Manager) PreviewOutput(ctx context.Context, outputID string, formatOverride model.SubOutputFormat) *model.OutputPreview {
	start := time.Now()
	// 同 PreviewSource：提前返回分支不赋值，Nodes 与切片必须预置为空切片
	preview := &model.OutputPreview{
		ProtocolBreakdown: map[string]int{},
		Nodes:             []model.ProxyNode{},
		SourceBreakdown:   []model.OutputSourceStatus{},
		Warnings:          []string{},
	}

	out, err := m.outputRepo.GetByID(outputID)
	if err != nil || out == nil {
		preview.Error = "输出订阅不存在"
		preview.ElapsedMS = time.Since(start).Milliseconds()
		return preview
	}
	format := out.Format
	if formatOverride != "" {
		format = formatOverride
	}
	preview.Format = string(format)

	rawProfile, pErr := m.loadRawProfile(out)
	if pErr != nil {
		preview.Error = pErr.Error()
		preview.ElapsedMS = time.Since(start).Milliseconds()
		return preview
	}
	profile, pErr := renderProfileFromModel(out, rawProfile)
	if pErr != nil {
		preview.Error = pErr.Error()
		preview.ElapsedMS = time.Since(start).Milliseconds()
		return preview
	}

	rules, err := m.resolveEffectiveRules(out, rawProfile)
	if err != nil {
		preview.Error = err.Error()
		preview.ElapsedMS = time.Since(start).Milliseconds()
		return preview
	}

	nodes, warnings, sourceBreakdown, _, err := m.mergeNodes(ctx, out, rules, profileAllowsUnavailableNodes(profile))
	preview.ElapsedMS = time.Since(start).Milliseconds()
	preview.SourceBreakdown = sourceBreakdown
	preview.Warnings = append(preview.Warnings, warnings...)
	if out.TrafficExpireAt != nil && time.Now().After(*out.TrafficExpireAt) {
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("订阅已到期（到期时间: %s），客户端拉取将按处置策略生效（%s）",
			out.TrafficExpireAt.Local().Format("2006-01-02 15:04:05"), out.OverQuotaAction))
	}
	if out.TrafficLimitBytes > 0 && out.TrafficUsedBytes >= out.TrafficLimitBytes {
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("订阅流量已耗尽（配额: %s, 已用: %s），客户端拉取将按处置策略生效（%s）",
			formatTrafficBytes(uint64(out.TrafficLimitBytes)), formatTrafficBytes(uint64(out.TrafficUsedBytes)), out.OverQuotaAction))
	}
	if err != nil {
		preview.Error = err.Error()
		return preview
	}

	// 预览必须与服务路径用同一套整形方案，否则「预览看到的」与
	// 「客户端实际拿到的」会静默分叉——而预览的全部价值就是让用户
	// 在发布前看到真实结果。
	rendered, err := RenderWithProfile(nodes, format, profile)
	if err != nil {
		preview.Error = err.Error()
		return preview
	}

	for _, n := range nodes {
		preview.ProtocolBreakdown[n.Protocol]++
	}
	preview.OK = true
	preview.NodeCount = len(nodes)
	preview.Skipped = rendered.Skipped
	if len(nodes) > outputPreviewNodeLimit {
		preview.Nodes = nodes[:outputPreviewNodeLimit]
	} else if nodes != nil {
		preview.Nodes = nodes
	}
	return preview
}

// PreviewCandidate 用候选配置或内联规则/方案实时预览转换结果（不落库、不走缓存）。
func (m *Manager) PreviewCandidate(ctx context.Context, out *model.SubscriptionOutput, inlineRules []*model.ConversionRule, inlineProfile *model.SubProfile, formatOverride model.SubOutputFormat) *model.OutputPreview {
	start := time.Now()
	preview := &model.OutputPreview{
		ProtocolBreakdown: map[string]int{},
		Nodes:             []model.ProxyNode{},
		SourceBreakdown:   []model.OutputSourceStatus{},
		Warnings:          []string{},
	}

	if out == nil {
		preview.Error = "候选输出订阅配置为空"
		preview.ElapsedMS = time.Since(start).Milliseconds()
		return preview
	}

	format := out.Format
	if formatOverride != "" {
		format = formatOverride
	}
	preview.Format = string(format)

	rawProfile, lpErr := m.loadRawProfile(out)
	if lpErr != nil {
		preview.Error = lpErr.Error()
		preview.ElapsedMS = time.Since(start).Milliseconds()
		return preview
	}

	var rules []*model.ConversionRule
	var err error
	switch {
	case len(inlineRules) > 0:
		rules = inlineRules
	case inlineProfile != nil && inlineProfile.NodePipeline != nil:
		rules = []*model.ConversionRule{inlineProfile.NodePipeline.ToConversionRule()}
	default:
		rules, err = m.resolveEffectiveRules(out, rawProfile)
		if err != nil {
			preview.Error = err.Error()
			preview.ElapsedMS = time.Since(start).Milliseconds()
			return preview
		}
	}

	var profile *RenderProfile
	if inlineProfile != nil && len(inlineProfile.Groups) > 0 {
		rp, rpErr := buildRenderProfile(inlineProfile)
		if rpErr != nil {
			preview.Error = rpErr.Error()
			preview.ElapsedMS = time.Since(start).Milliseconds()
			return preview
		}
		profile = &rp
	} else {
		var rpErr error
		profile, rpErr = renderProfileFromModel(out, rawProfile)
		if rpErr != nil {
			preview.Error = rpErr.Error()
			preview.ElapsedMS = time.Since(start).Milliseconds()
			return preview
		}
	}

	nodes, warnings, sourceBreakdown, _, err := m.mergeNodes(ctx, out, rules, profileAllowsUnavailableNodes(profile))
	preview.ElapsedMS = time.Since(start).Milliseconds()
	preview.SourceBreakdown = sourceBreakdown
	preview.Warnings = append(preview.Warnings, warnings...)

	if err != nil {
		preview.Error = err.Error()
		return preview
	}

	rendered, err := RenderWithProfile(nodes, format, profile)
	if err != nil {
		preview.Error = err.Error()
		return preview
	}

	for _, n := range nodes {
		preview.ProtocolBreakdown[n.Protocol]++
	}
	preview.OK = true
	preview.NodeCount = len(nodes)
	preview.Skipped = rendered.Skipped
	if len(nodes) > outputPreviewNodeLimit {
		preview.Nodes = nodes[:outputPreviewNodeLimit]
	} else if nodes != nil {
		preview.Nodes = nodes
	}
	return preview
}

// ---- 公开端点服务 ----

// ServedSubscription 一次订阅请求的服务结果。
type ServedSubscription struct {
	Content     string
	ContentType string
	ETag        string
	NodeCount   int
	// UserInfo 上游 subscription-userinfo（首个非空），透传给客户端
	UserInfo string
	// Degraded 为 true 表示上游故障、正以降级方式服务旧缓存
	Degraded bool
	// Format 实际使用的输出格式
	Format model.SubOutputFormat
}

// ServeOutput 按 token/输出服务订阅内容，命中缓存则直接返回。
func (m *Manager) ServeOutput(ctx context.Context, outputID string, formatOverride model.SubOutputFormat) (*ServedSubscription, error) {
	lock := m.outputLock(outputID)
	lock.Lock()
	defer lock.Unlock()

	out, err := m.outputRepo.GetByID(outputID)
	if err != nil {
		return nil, err
	}
	if out == nil {
		return nil, fmt.Errorf("输出订阅不存在")
	}
	if !out.Enabled {
		return nil, fmt.Errorf("该订阅已被禁用")
	}

	format := out.Format
	if formatOverride != "" {
		format = formatOverride
	}

	rawProfile, pErr := m.loadRawProfile(out)
	if pErr != nil {
		return nil, pErr
	}
	rules, err := m.resolveEffectiveRules(out, rawProfile)
	if err != nil {
		return nil, err
	}

	key, err := m.cacheKey(out, rules, format)
	if err != nil {
		return nil, err
	}

	// 快路径：内容未变化且缓存未过期
	if cached, err := m.cacheRepo.Get(key); err == nil && cached != nil && time.Now().Before(cached.ExpiresAt) {
		return m.finishServe(out, cached, format, false), nil
	}

	profile, pErr := renderProfileFromModel(out, rawProfile)
	if pErr != nil {
		return nil, pErr
	}

	// 慢路径：重新构建
	nodes, scriptWarnings, _, hasDegraded, err := m.mergeNodes(ctx, out, rules, profileAllowsUnavailableNodes(profile))
	if err != nil {
		// 构建失败：降级服务未过期的旧缓存（若有）
		if cached, gerr := m.cacheRepo.Get(key); gerr == nil && cached != nil {
			log.Printf("[订阅转换] 输出 %s 构建失败，降级服务旧缓存: %v", out.Name, err)
			return m.finishServe(out, cached, format, true), nil
		}
		return nil, err
	}

	rendered, err := RenderWithProfile(nodes, format, profile)
	if err != nil {
		return nil, err
	}
	// 脚本告警与渲染期告警同等对待：都意味着「用户的配置没有按预期生效」，
	// 日志里必须留痕——否则用户只能靠猜。
	// 但脚本的 console 输出（带「脚本输出：」前缀）仅供前端预览响应排查，
	// 严禁写入应用日志（防止日志刷屏与凭据暴露风险）。
	for _, w := range append(scriptWarnings, rendered.Warnings...) {
		if strings.HasPrefix(w, "脚本输出：") {
			continue
		}
		log.Printf("[订阅转换] 输出 %s: %s", out.Name, w)
	}

	// 构建期间可能发生了源刷新导致 key 变化，按最新状态重新计算并落库
	freshKey, err := m.cacheKey(out, rules, format)
	if err != nil {
		return nil, err
	}
	ttl := time.Duration(out.CacheTTLSec) * time.Second
	if ttl <= 0 {
		ttl = 300 * time.Second
	}
	etag := hashString(rendered.Content)
	cache := &model.SubCache{
		CacheKey:    freshKey,
		Payload:     []byte(rendered.Content),
		ContentType: rendered.ContentType,
		ETag:        etag,
		NodeCount:   rendered.NodeCount,
		ExpiresAt:   time.Now().UTC().Add(ttl),
	}
	if err := m.cacheRepo.Put(cache); err != nil {
		log.Printf("[订阅转换] 写入订阅缓存失败: %v", err)
	}

	// 旧键惰性清理（配置变更或内容变更后残留）
	if freshKey != key {
		_ = m.cacheRepo.PurgeExpired()
	}
	return m.finishServe(out, cache, format, hasDegraded), nil
}

// finishServe 组装最终响应所需的元信息，并累加命中数。
//
// 计数放在这里而非各调用点：ServeOutput 有三条返回路径（快路径命中、构建失败降级、
// 慢路径重建），历史上正是因为漏了其中两条，统计口径变成了「重建次数」，
// 而前端显示的是「命中次数」。
func (m *Manager) finishServe(out *model.SubscriptionOutput, cache *model.SubCache, format model.SubOutputFormat, degraded bool) *ServedSubscription {
	m.hits.add(out.ID, 1)
	return &ServedSubscription{
		Content:     string(cache.Payload),
		ContentType: cache.ContentType,
		ETag:        cache.ETag,
		NodeCount:   cache.NodeCount,
		UserInfo:    m.userInfoForOutput(out),
		Degraded:    degraded,
		Format:      format,
	}
}

// userInfoForOutput 取输出所引用源中首个启用且非空的 subscription-userinfo。
func (m *Manager) userInfoForOutput(out *model.SubscriptionOutput) string {
	all, err := m.sourceRepo.List()
	if err != nil {
		return ""
	}
	byID := make(map[string]*model.SubscriptionSource, len(all))
	for _, s := range all {
		byID[s.ID] = s
	}
	for _, id := range out.SourceIDs {
		if s, ok := byID[id]; ok && s.Enabled && s.LastUserInfo != "" {
			return s.LastUserInfo
		}
	}
	return ""
}

// cacheKey 内容派生缓存键：
//
//	output_id | format | output.updated_at | 各 rule.updated_at
//	         | 各源 配置指纹 + content_hash | strip_prefix
//
// 任一依赖变化自然产生新键，避免「手动失效遗漏」导致用户拿到陈旧订阅。
//
// 两个关键取舍：
//   - format 必须入键：同一输出可按 ?format= 或 UA 协商渲染成不同格式，
//     否则 v2ray 请求会命中 clash 的缓存内容。
//   - 源用「配置指纹 + content_hash」而非 updated_at / last_success_at：
//     前两者会被运行时写入污染（UpdateFetchStatus 每次刷新都动 updated_at，
//     后台拿到 304 也照样更新 last_success_at），入键等于每轮刷新都让缓存失效。
//     content_hash 因 hashNodes 已覆盖凭据，足以代表内容本身。
func (m *Manager) cacheKey(out *model.SubscriptionOutput, rules []*model.ConversionRule, format model.SubOutputFormat) (string, error) {
	h := sha256.New()
	h.Write([]byte(out.ID))
	h.Write([]byte("|"))
	h.Write([]byte(string(format)))
	h.Write([]byte("|"))
	h.Write([]byte(out.UpdatedAt.UTC().Format(time.RFC3339Nano)))
	h.Write([]byte("|"))
	// 多规则：按 ID 排序后逐一纳入，任一规则或内嵌管道变更都会产生新键
	sortedRules := append([]*model.ConversionRule(nil), rules...)
	sort.SliceStable(sortedRules, func(i, j int) bool {
		return sortedRules[i].ID < sortedRules[j].ID
	})
	for _, rule := range sortedRules {
		if rule == nil {
			continue
		}
		h.Write([]byte(rule.ID))
		h.Write([]byte("@"))
		h.Write([]byte(rule.UpdatedAt.UTC().Format(time.RFC3339Nano)))
		h.Write([]byte("|"))
	}

	all, err := m.sourceRepo.List()
	if err != nil {
		// 不能静默降级：残缺键会被写进缓存库，造成无谓重建与缓存污染
		return "", fmt.Errorf("计算订阅缓存键失败: %w", err)
	}
	byID := make(map[string]*model.SubscriptionSource, len(all))
	for _, s := range all {
		byID[s.ID] = s
	}
	// 按 ID 排序，避免列表顺序波动导致 key 抖动
	ids := append([]string(nil), out.SourceIDs...)
	sort.Strings(ids)
	for _, id := range ids {
		h.Write([]byte("|"))
		s, ok := byID[id]
		if !ok {
			// 源被删除：留下显式标记，使键与「源存在」时必然不同
			h.Write([]byte(id + ":missing"))
			continue
		}
		h.Write([]byte(id))
		h.Write([]byte(":"))
		h.Write([]byte(sourceConfigFingerprint(s)))
		h.Write([]byte(":"))
		h.Write([]byte(s.ContentHash))
	}
	// 输出级前缀与表情剔除也会影响内容（自建节点并入与否已由规则 updated_at 体现）
	h.Write([]byte(fmt.Sprintf("|prefix=%s|strip_emoji=%t", out.StripPrefix, out.StripEmoji)))

	// 整形方案维度。
	//
	// profile 没有任何运行期写入者（不像源那样每 5 分钟被刷新回写），
	// 所以这里可以放心用 updated_at——用户改完分组立刻生效。
	// 空串与「方案已被删除」都要写成显式标记，使三种状态互不撞键。
	h.Write([]byte("|profile="))
	switch {
	case out.ProfileID == "":
		h.Write([]byte("default"))
	case m.profileRepo == nil:
		h.Write([]byte("default"))
	default:
		p, perr := m.profileRepo.GetByID(out.ProfileID)
		if perr != nil {
			// 与源列表读取失败同理：不能静默降级成残缺键再写进缓存库
			return "", fmt.Errorf("计算订阅缓存键失败: %w", perr)
		}
		if p == nil {
			h.Write([]byte(out.ProfileID + ":missing"))
		} else {
			h.Write([]byte(p.ID))
			h.Write([]byte("@"))
			h.Write([]byte(p.UpdatedAt.UTC().Format(time.RFC3339Nano)))
			if p.NodePipeline != nil {
				if npBytes, jerr := json.Marshal(p.NodePipeline); jerr == nil {
					h.Write([]byte("#np="))
					h.Write(npBytes)
				}
			}
		}
	}

	// 渲染管线版本。
	//
	// 在引入整形方案与模板之前，输出是「配置 + 上游内容」的确定函数，所以
	// 代码升级改了渲染逻辑也无妨。现在不是了：同样的配置在新旧代码下会渲染
	// 出不同字节。不把代码版本纳入键，升级后最长 24h（TTL 上限）都在发旧内容。
	//
	// 任何改变渲染产物的改动都必须递增这个常量——它是手工维护的，没有自动
	// 机制能替你发现忘记递增。
	h.Write([]byte(fmt.Sprintf("|pipeline=%d", pipelineVersion)))
	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return `"` + hex.EncodeToString(sum[:])[:32] + `"`
}

// hashNodes 用节点集合指纹填充 content_hash。
//
// 必须覆盖凭据（uuid / 密码 / 加密方式等）：否则同 host:port 轮换 uuid 或改密码时
// 指纹不变，缓存键不变，客户端会一直拿到失效凭据。
// Params 的遍历顺序随机，因此按键排序后写入以保证指纹稳定。
func hashNodes(nodes []model.ProxyNode) string {
	h := sha256.New()
	for _, n := range nodes {
		h.Write([]byte(n.Protocol))
		h.Write([]byte("|"))
		h.Write([]byte(strings.ToLower(n.Host)))
		h.Write([]byte("|"))
		fmt.Fprintf(h, "%d|", n.Port)
		h.Write([]byte(n.Name))
		h.Write([]byte("|"))
		h.Write([]byte(n.RawLink))

		keys := make([]string, 0, len(n.Params))
		for k := range n.Params {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			h.Write([]byte(k))
			h.Write([]byte("="))
			h.Write([]byte(n.Params[k]))
			h.Write([]byte(","))
		}
		h.Write([]byte(";"))
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// sourceConfigFingerprint 计算源的「配置指纹」：凡影响输出的配置项全部纳入。
//
// 用它替代 updated_at 是因为 updated_at 会被运行时状态写入
// （UpdateFetchStatus）污染——每 5 分钟的后台刷新都会改动它，
// 若入键会导致每次刷新都让客户端缓存失效。
// 覆盖：URL（含其变更）、启用状态、上游格式、拼接顺序、源名称（影响 {source} 占位符）、
// 自定义请求头、超时。
func sourceConfigFingerprint(s *model.SubscriptionSource) string {
	h := sha256.New()
	h.Write([]byte(string(s.SourceType)))
	h.Write([]byte("|"))
	h.Write([]byte(string(s.Format)))
	h.Write([]byte("|"))
	if s.Enabled {
		h.Write([]byte("on"))
	} else {
		h.Write([]byte("off"))
	}
	fmt.Fprintf(h, "|%d|", s.SortOrder)
	h.Write([]byte(s.Name))
	h.Write([]byte("|"))
	h.Write([]byte(s.EffectivePrefix()))
	h.Write([]byte("|"))
	fmt.Fprintf(h, "%d|", s.TimeoutSec)
	h.Write([]byte(s.RequestHeaders))
	h.Write([]byte("|"))
	// URL 是凭据，只参与哈希不落明文；URLPlain 仅在服务内解密后可得
	h.Write([]byte(s.URLPlain))
	if pm := strings.TrimSpace(s.ProbeMode); pm != "" && pm != model.SubProbeModeDirect {
		h.Write([]byte("|probe="))
		h.Write([]byte(pm))
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

func (m *Manager) notify(sourceID, status string) {
	m.mu.RLock()
	hook := m.onChange
	m.mu.RUnlock()
	if hook != nil {
		hook(sourceID, status)
	}
}

// ---- 送中检测与标记 ----

// ---- 节点存活与送中检测 ----

// initSongzhongCache 从数据库预热节点检测状态到内存，并初始化巡检报告汇总
func (m *Manager) initSongzhongCache() {
	if m.sourceRepo == nil {
		return
	}
	all, err := m.sourceRepo.GetAllSongzhongStatus()
	if err != nil {
		log.Printf("[订阅转换] 预热节点检测状态缓存失败: %v", err)
		return
	}
	var alive, dead, sz, sampleCount int
	var totalLat float64
	var latestCheck time.Time
	for k, v := range all {
		m.songzhongMap.Store(k, v)
		if strings.Contains(k, ":") {
			if v.IsAlive {
				alive++
				if v.LatencyMs > 0 {
					totalLat += v.LatencyMs
					sampleCount++
				}
			} else {
				dead++
			}
			if v.IsSongzhong {
				sz++
			}
			if v.CheckedAt.After(latestCheck) {
				latestCheck = v.CheckedAt
			}
		}
	}
	intervalSec := int(m.patrolInterval.Seconds())
	if intervalSec <= 0 {
		intervalSec = int(defaultPatrolInterval.Seconds())
	}
	m.patrolMu.Lock()
	var avgLat float64
	if sampleCount > 0 {
		avgLat = totalLat / float64(sampleCount)
	}
	m.patrolReport = model.NodePatrolReport{
		LastPatrolAt:    latestCheck,
		IsPatrolling:    false,
		TotalNodes:      alive + dead,
		AliveNodes:      alive,
		DeadNodes:       dead,
		SongzhongNodes:  sz,
		AvgLatencyMs:    avgLat,
		PatrolIntervalS: intervalSec,
	}
	m.patrolMu.Unlock()
}

// IsNodeAlive 快速判断节点是否存活（未检测的节点默认保留视为存活，避免异步检测前误杀）
func (m *Manager) IsNodeAlive(node model.ProxyNode) bool {
	if strings.TrimSpace(node.Host) == "" || node.Port <= 0 || node.Port > 65535 {
		return false
	}
	if nodeRequiresFronting(node) {
		return true
	}
	key := NodeKey(node)
	if val, ok := m.songzhongMap.Load(key); ok {
		if st, ok := val.(*model.SubSongzhongStatus); ok {
			return st.IsAlive
		}
	}
	if node.Host != "" {
		if val, ok := m.songzhongMap.Load(strings.ToLower(strings.TrimSpace(node.Host))); ok {
			if st, ok := val.(*model.SubSongzhongStatus); ok {
				return st.IsAlive
			}
		}
	}
	return true
}

// GetNodeStatus 获取节点详细检测结果（包含存活、延迟与送中状态）
func (m *Manager) GetNodeStatus(node model.ProxyNode) *model.SubSongzhongStatus {
	key := NodeKey(node)
	if val, ok := m.songzhongMap.Load(key); ok {
		if st, ok := val.(*model.SubSongzhongStatus); ok {
			return st
		}
	}
	if node.Host != "" {
		if val, ok := m.songzhongMap.Load(strings.ToLower(strings.TrimSpace(node.Host))); ok {
			if st, ok := val.(*model.SubSongzhongStatus); ok {
				return st
			}
		}
	}
	return nil
}

// IsNodeSongzhong 快速判断节点是否送中（优先读取内存缓存，耗时为微秒级）
func (m *Manager) IsNodeSongzhong(node model.ProxyNode) bool {
	if IsSongzhongByName(node.Name) {
		return true
	}
	key := NodeKey(node)
	if val, ok := m.songzhongMap.Load(key); ok {
		if st, ok := val.(*model.SubSongzhongStatus); ok {
			return st.IsSongzhong
		}
	}
	if node.Host != "" {
		if val, ok := m.songzhongMap.Load(strings.ToLower(strings.TrimSpace(node.Host))); ok {
			if st, ok := val.(*model.SubSongzhongStatus); ok {
				return st.IsSongzhong
			}
		}
	}
	return false
}

// GetAllNodes 获取系统中所有已知节点（含自建节点和各启用订阅源已缓存节点），
// 并结合内存/持久化检测状态注入存活、延迟与送中判定信息。已停用的订阅源节点会被排除。
// 此方法微秒/毫秒级返回，不发网络请求。
func (m *Manager) GetAllNodes(ctx context.Context) ([]model.ProxyNode, error) {
	var allNodes []model.ProxyNode

	// 1. 自建节点
	if m.sourceRepo != nil {
		builtinSrc, _ := m.sourceRepo.GetByID("builtin_xray")
		builtinEnabled := builtinSrc == nil || builtinSrc.Enabled
		if builtinEnabled {
			builtinNodes, err := m.sourceRepo.GetSourceNodes("builtin_xray")
			if (err != nil || len(builtinNodes) == 0) && m.nodeRepo != nil {
				if b, bErr := m.loadBuiltinNodes(); bErr == nil && len(b) > 0 {
					builtinNodes = b
				}
			}
			if len(builtinNodes) > 0 {
				builtinPrefix := "[自建节点]"
				if builtinSrc != nil {
					builtinPrefix = builtinSrc.EffectivePrefix()
				}
				allNodes = append(allNodes, m.annotate(builtinNodes, "builtin_xray", "自建节点", -1, builtinPrefix)...)
			}
		}
	}

	// 2. 远端订阅源节点（仅读取启用中的订阅源，停用源的节点在节点列表中移除）
	if m.sourceRepo != nil {
		sources, err := m.sourceRepo.ListEnabled()
		if err == nil {
			for _, s := range sources {
				if s.SourceType == model.SubSourceBuiltinXray {
					continue
				}
				nodes, err := m.sourceRepo.GetSourceNodes(s.ID)
				if err == nil && len(nodes) > 0 {
					allNodes = append(allNodes, m.annotate(nodes, s.ID, s.Name, s.SortOrder, s.EffectivePrefix())...)
				}
			}
		}
	}

	// 3. 注入存活、延迟、送中检测状态与综合权重
	for i := range allNodes {
		allNodes[i].RequiresFronting = nodeRequiresFronting(allNodes[i])
		allNodes[i].IsResidential = isNodeResidential(allNodes[i])
		if allNodes[i].RequiresFronting {
			allNodes[i].IsAlive = strings.TrimSpace(allNodes[i].Host) != "" && allNodes[i].Port > 0 && allNodes[i].Port <= 65535
			allNodes[i].IsSongzhong = false
			allNodes[i].SongzhongReason = "需前置代理，跳过巡检"
			allNodes[i].Weight = CalculateNodeWeight(allNodes[i], allNodes[i].IsAlive, 0, false)
			continue
		}
		allNodes[i].IsSongzhong = m.IsNodeSongzhong(allNodes[i])
		allNodes[i].IsAlive = m.IsNodeAlive(allNodes[i])
		if st := m.GetNodeStatus(allNodes[i]); st != nil {
			allNodes[i].LatencyMs = st.LatencyMs
			allNodes[i].CheckError = st.CheckError
			allNodes[i].SongzhongReason = st.Reason
			allNodes[i].Weight = st.Weight
			if !st.CheckedAt.IsZero() {
				chk := st.CheckedAt
				allNodes[i].CheckedAt = &chk
			}
		} else {
			allNodes[i].Weight = CalculateNodeWeight(allNodes[i], allNodes[i].IsAlive, allNodes[i].LatencyMs, allNodes[i].IsSongzhong)
		}
	}

	return allNodes, nil
}

// GetPatrolReport 获取最新的节点巡检报告
func (m *Manager) GetPatrolReport() model.NodePatrolReport {
	m.patrolMu.RLock()
	defer m.patrolMu.RUnlock()
	report := m.patrolReport
	report.IsPatrolling = m.isPatrolling
	if report.PatrolIntervalS == 0 {
		if m.patrolInterval > 0 {
			report.PatrolIntervalS = int(m.patrolInterval.Seconds())
		} else {
			report.PatrolIntervalS = int(defaultPatrolInterval.Seconds())
		}
	}
	return report
}

// SetPatrolInterval 设置巡检周期
func (m *Manager) SetPatrolInterval(d time.Duration) {
	m.patrolMu.Lock()
	defer m.patrolMu.Unlock()
	if d <= 0 {
		d = defaultPatrolInterval
	}
	m.patrolInterval = d
	m.patrolReport.PatrolIntervalS = int(d.Seconds())
}

func (m *Manager) getPatrolInterval() time.Duration {
	m.patrolMu.RLock()
	defer m.patrolMu.RUnlock()
	if m.patrolInterval <= 0 {
		return defaultPatrolInterval
	}
	return m.patrolInterval
}

// startPatrolLoop 后台定时巡检循环
func (m *Manager) startPatrolLoop(ctx context.Context) {
	if m.disableBackgroundProbe {
		return
	}

	// 进程启动 10 秒后执行初次全量巡检
	initialTimer := time.NewTimer(10 * time.Second)
	select {
	case <-ctx.Done():
		initialTimer.Stop()
		return
	case <-m.stopChan:
		initialTimer.Stop()
		return
	case <-initialTimer.C:
		if _, err := m.PatrolAllNodes(ctx, false); err != nil {
			log.Printf("[订阅转换] 首次节点巡检执行失败: %v", err)
		}
	}

	ticker := time.NewTicker(m.getPatrolInterval())
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-m.stopChan:
			return
		case <-ticker.C:
			if _, err := m.PatrolAllNodes(ctx, false); err != nil {
				log.Printf("[订阅转换] 定时节点巡检执行失败: %v", err)
			}
		}
	}
}

// TriggerPatrolAsync 异步触发一次全量节点巡检（若已在巡检中则不重复触发）
func (m *Manager) TriggerPatrolAsync() (model.NodePatrolReport, error) {
	m.patrolMu.Lock()
	if m.isPatrolling {
		rep := m.patrolReport
		rep.IsPatrolling = true
		m.patrolMu.Unlock()
		return rep, nil
	}
	m.isPatrolling = true
	rep := m.patrolReport
	rep.IsPatrolling = true
	m.patrolMu.Unlock()

	go func() {
		defer func() {
			m.patrolMu.Lock()
			m.isPatrolling = false
			m.patrolMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if _, err := m.patrolAllNodesInternal(ctx, true); err != nil {
			log.Printf("[订阅转换] 异步巡检执行出错: %v", err)
		}
	}()

	return rep, nil
}

// PatrolAllNodes 同步执行全量节点巡检并返回最新报告
func (m *Manager) PatrolAllNodes(ctx context.Context, force bool) (*model.NodePatrolReport, error) {
	m.patrolMu.Lock()
	if m.isPatrolling {
		rep := m.patrolReport
		rep.IsPatrolling = true
		m.patrolMu.Unlock()
		return &rep, nil
	}
	m.isPatrolling = true
	m.patrolMu.Unlock()

	defer func() {
		m.patrolMu.Lock()
		m.isPatrolling = false
		m.patrolMu.Unlock()
	}()

	return m.patrolAllNodesInternal(ctx, force)
}

func (m *Manager) patrolAllNodesInternal(ctx context.Context, force bool) (*model.NodePatrolReport, error) {
	start := time.Now()
	nodes, err := m.GetAllNodes(ctx)
	if err != nil {
		return nil, err
	}

	if m.disableBackgroundProbe {
		intSec := int(m.patrolInterval.Seconds())
		if intSec <= 0 {
			intSec = int(defaultPatrolInterval.Seconds())
		}
		m.patrolMu.Lock()
		m.patrolReport = model.NodePatrolReport{
			LastPatrolAt:    time.Now().UTC(),
			IsPatrolling:    false,
			TotalNodes:      len(nodes),
			AliveNodes:      len(nodes),
			DeadNodes:       0,
			SongzhongNodes:  0,
			AvgLatencyMs:    50.0,
			DurationMs:      time.Since(start).Milliseconds(),
			PatrolIntervalS: intSec,
		}
		rep := m.patrolReport
		m.patrolMu.Unlock()
		return &rep, nil
	}

	interval := m.patrolInterval
	if interval <= 0 {
		interval = defaultPatrolInterval
	}

	// 找出所有需要巡检的唯一节点（非 force 模式下跳过冷却窗口内的节点）
	seenKey := make(map[string]struct{})
	var toCheck []model.ProxyNode
	var cachedStatuses []*model.SubSongzhongStatus
	for _, n := range nodes {
		if n.IsTrafficInfo || nodeRequiresFronting(n) {
			continue
		}
		key := NodeKey(n)
		if key == "" {
			continue
		}
		if _, seen := seenKey[key]; seen {
			continue
		}
		seenKey[key] = struct{}{}
		if !force {
			if prevVal, ok := m.songzhongMap.Load(key); ok {
				if prev, ok := prevVal.(*model.SubSongzhongStatus); ok && prev != nil && !prev.CheckedAt.IsZero() && time.Since(prev.CheckedAt) < interval {
					cachedStatuses = append(cachedStatuses, prev)
					continue
				}
			}
		}
		toCheck = append(toCheck, n)
	}

	toSave := m.evaluateAndSaveNodes(ctx, toCheck)
	allStatuses := make([]*model.SubSongzhongStatus, 0, len(cachedStatuses)+len(toSave))
	allStatuses = append(allStatuses, cachedStatuses...)
	allStatuses = append(allStatuses, toSave...)

	var aliveCount, deadCount, szCount int
	var totalLat float64
	var latencyCount int

	for _, st := range allStatuses {
		if st.IsAlive {
			aliveCount++
			if st.LatencyMs > 0 {
				totalLat += st.LatencyMs
				latencyCount++
			}
		} else {
			deadCount++
		}
		if st.IsSongzhong {
			szCount++
		}
	}

	var avgLat float64
	if latencyCount > 0 {
		avgLat = totalLat / float64(latencyCount)
	}

	durationMs := time.Since(start).Milliseconds()
	nowUTC := time.Now().UTC()

	intSec := int(m.patrolInterval.Seconds())
	if intSec <= 0 {
		intSec = int(defaultPatrolInterval.Seconds())
	}
	m.patrolMu.Lock()
	m.patrolReport = model.NodePatrolReport{
		LastPatrolAt:    nowUTC,
		IsPatrolling:    false,
		TotalNodes:      len(allStatuses),
		AliveNodes:      aliveCount,
		DeadNodes:       deadCount,
		SongzhongNodes:  szCount,
		AvgLatencyMs:    avgLat,
		DurationMs:      durationMs,
		PatrolIntervalS: intSec,
	}
	rep := m.patrolReport
	m.patrolMu.Unlock()

	return &rep, nil
}

// DetectAllNodes 对所有自建与订阅源节点触发后台异步存活、延迟与送中检测。
// force 为 true 时强制重新探测。
func (m *Manager) DetectAllNodes(ctx context.Context, force bool) (int, error) {
	nodes, err := m.GetAllNodes(ctx)
	if err != nil {
		return 0, err
	}
	if len(nodes) == 0 {
		return 0, nil
	}
	if _, err := m.TriggerPatrolAsync(); err != nil {
		return 0, err
	}
	return len(nodes), nil
}

// DetectSongzhongForNodes 异步对一组节点执行存活检测与送中情况检测并标记（1小时内已测过且有状态的节点自动跳过）
func (m *Manager) DetectSongzhongForNodes(nodes []model.ProxyNode) {
	m.detectSongzhongForNodesInternal(nodes, false)
}

func (m *Manager) detectSongzhongForNodesInternal(nodes []model.ProxyNode, force bool) {
	if m.disableBackgroundProbe || len(nodes) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	// 过滤近期已检测且未过期的节点（非 force 时 1 小时内已测过且非空状态跳过，同批内去重）
	seenKey := make(map[string]struct{})
	var toCheck []model.ProxyNode
	for _, node := range nodes {
		if nodeRequiresFronting(node) {
			continue
		}
		key := NodeKey(node)
		if key == "" {
			continue
		}
		if _, seen := seenKey[key]; seen {
			continue
		}
		seenKey[key] = struct{}{}

		if !force {
			if val, ok := m.songzhongMap.Load(key); ok {
				if st, ok := val.(*model.SubSongzhongStatus); ok {
					if time.Since(st.CheckedAt) < 1*time.Hour {
						continue
					}
				}
			}
		}
		toCheck = append(toCheck, node)
	}

	if len(toCheck) == 0 {
		return
	}

	m.evaluateAndSaveNodes(ctx, toCheck)
}

// DetectSourceNodes 对指定订阅源的缓存节点触发一次异步测活（例如切换 probe_mode 后立即刷新结果）。
func (m *Manager) DetectSourceNodes(sourceID string, force bool) {
	if m.disableBackgroundProbe || m.sourceRepo == nil || strings.TrimSpace(sourceID) == "" {
		return
	}
	src, err := m.sourceRepo.GetByID(sourceID)
	if err != nil || src == nil || !src.Enabled {
		return
	}
	nodes, err := m.sourceRepo.GetSourceNodes(sourceID)
	if err != nil || len(nodes) == 0 {
		return
	}
	annotated := m.annotate(nodes, src.ID, src.Name, src.SortOrder, src.EffectivePrefix())
	go m.detectSongzhongForNodesInternal(annotated, force)
}

const maxRemoteProbeBatchSize = 60

// evaluateAndSaveNodes 对待检测节点执行分组远端代测（若所属源配置）与本地直连并发评估，并批量写库。
func (m *Manager) evaluateAndSaveNodes(ctx context.Context, toCheck []model.ProxyNode) []*model.SubSongzhongStatus {
	var filtered []model.ProxyNode
	for _, n := range toCheck {
		if !nodeRequiresFronting(n) {
			filtered = append(filtered, n)
		}
	}
	toCheck = filtered
	if len(toCheck) == 0 {
		return nil
	}

	// 1. 解析每个节点所属订阅源的测活网络配置，归集需走远端代测的批次
	var sourcesByID map[string]*model.SubscriptionSource
	if m.sourceRepo != nil {
		if all, err := m.sourceRepo.List(); err == nil {
			sourcesByID = make(map[string]*model.SubscriptionSource, len(all))
			for _, s := range all {
				if s != nil {
					sourcesByID[s.ID] = s
				}
			}
		}
	}

	remoteResults := make(map[string]*model.RemoteNodeProbeResult)
	if np := m.currentNodeProber(); np != nil {
		batches := make(map[string][]model.RemoteNodeProbeTarget)
		for _, n := range toCheck {
			effMode := resolveSourceProbeMode(sourcesByID[n.SourceID])
			if effMode == model.SubProbeModeAuto || strings.HasPrefix(effMode, "node:") {
				key := NodeKey(n)
				if key == "" {
					continue
				}
				batches[effMode] = append(batches[effMode], model.RemoteNodeProbeTarget{
					Key:      key,
					Host:     strings.Trim(strings.TrimSpace(n.Host), "[]"),
					Port:     n.Port,
					Protocol: CanonicalProtocol(n.Protocol),
				})
			}
		}

		for mode, targets := range batches {
			for start := 0; start < len(targets); start += maxRemoteProbeBatchSize {
				end := start + maxRemoteProbeBatchSize
				if end > len(targets) {
					end = len(targets)
				}
				chunk := targets[start:end]

				var res []model.RemoteNodeProbeResult
				var err error
				if mode == model.SubProbeModeAuto {
					res, err = np.ProbeNodesWithAutoNode(ctx, chunk)
				} else {
					serverID := strings.TrimPrefix(mode, "node:")
					res, err = np.ProbeNodesViaNode(ctx, serverID, chunk)
				}

				if err != nil {
					errMsg := fmt.Sprintf("远端代测不可用: %v", err)
					for _, t := range chunk {
						cp := model.RemoteNodeProbeResult{
							Key:     t.Key,
							IsAlive: false,
							Error:   errMsg,
						}
						remoteResults[t.Key] = &cp
					}
					continue
				}

				for i := range res {
					r := res[i]
					remoteResults[r.Key] = &r
				}
			}
		}
	}

	// 2. 并发执行综合状态评估（送中判定 + 存活结果合流 + 权重计算）
	concurrency := 16
	if len(toCheck) < concurrency {
		concurrency = len(toCheck)
	}
	if concurrency <= 0 {
		concurrency = 1
	}

	ch := make(chan model.ProxyNode, len(toCheck))
	for _, n := range toCheck {
		ch <- n
	}
	close(ch)

	resultsCh := make(chan *model.SubSongzhongStatus, len(toCheck))
	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for node := range ch {
				select {
				case <-ctx.Done():
					return
				default:
				}

				key := NodeKey(node)
				st := m.checkNodeStatusWithLiveness(ctx, node, remoteResults[key])
				m.songzhongMap.Store(key, st)
				if node.Host != "" {
					m.songzhongMap.Store(strings.ToLower(strings.TrimSpace(node.Host)), st)
				}
				resultsCh <- st
			}
		}()
	}
	wg.Wait()
	close(resultsCh)

	// 批量写入持久化层，避免逐条写入频繁触发事务与磁盘 fsync
	var toSave []*model.SubSongzhongStatus
	for st := range resultsCh {
		toSave = append(toSave, st)
	}
	if len(toSave) > 0 && m.sourceRepo != nil {
		_ = m.sourceRepo.SaveSongzhongStatusBatch(toSave)
	}
	return toSave
}

// checkNodeStatus 对单个节点进行综合存活与送中检测判定
func (m *Manager) checkNodeStatus(ctx context.Context, node model.ProxyNode) *model.SubSongzhongStatus {
	return m.checkNodeStatusWithLiveness(ctx, node, nil)
}

func (m *Manager) checkNodeStatusWithLiveness(ctx context.Context, node model.ProxyNode, livenessOverride *model.RemoteNodeProbeResult) *model.SubSongzhongStatus {
	key := NodeKey(node)
	st := &model.SubSongzhongStatus{
		NodeKey:   key,
		CheckedAt: time.Now().UTC(),
	}

	// 1. 节点名特征匹配
	if IsSongzhongByName(node.Name) {
		st.IsSongzhong = true
		st.Reason = "节点名称包含送中/中国大陆标识"
	}

	// 2. 自建节点与关联服务器质量检测结果联动 (优先由 VPS 端安装的 Agent 双网卡/双栈真实检测执行判定)
	m.mu.RLock()
	sqGetter := m.serverQualityGetter
	m.mu.RUnlock()
	if sqGetter != nil && (node.Host != "" || node.SourceID != "") {
		if q := sqGetter(ctx, node.SourceID, node.Host); q != nil {
			st.IsSongzhong = q.IsSongzhong
			if q.SongzhongReason != "" {
				st.Reason = q.SongzhongReason
			} else if q.IsSongzhong {
				st.Reason = "关联 VPS Agent 双网卡/双栈检测已判定为送中"
			} else {
				st.Reason = "关联 VPS Agent 双网卡/双栈检测正常，未标记为送中"
			}
		}
	}

	// 3. 存活与连通性检测（优先使用远端前置 Agent 代测结果）
	// 放在送中探测之前，避免对离线节点执行昂贵的 Google/YouTube 出口探测
	var isAlive bool
	var latency float64
	var liveErr string
	if livenessOverride != nil {
		isAlive = livenessOverride.IsAlive
		latency = livenessOverride.LatencyMs
		liveErr = livenessOverride.Error
	} else {
		isAlive, latency, liveErr = CheckNodeLiveness(ctx, node)
	}
	st.IsAlive = isAlive
	st.LatencyMs = latency
	st.CheckError = liveErr

	// 仅在尚未由 VPS Agent 完成判定且节点存活时，才走服务端启发式兜底
	var outletProbed bool
	var probeErr error
	if st.Reason == "" && isAlive {
		// 4. 经由节点代理出口的真实 Google 送中探测
		// 仅直连场景执行；走远端代测的家宽等节点跳过，避免无效超时
		if livenessOverride == nil {
			proto := CanonicalProtocol(node.Protocol)
			switch {
			case proto == "vless" && strings.ToLower(node.Params["security"]) == "reality":
				outletProbed = true
				isSZ, reason, err := ProbeVLESSRealitySongzhong(ctx, node)
				probeErr = err
				if isSZ {
					st.IsSongzhong = true
					st.Reason = reason
				}
			case proto == "trojan":
				outletProbed = true
				isSZ, reason, err := ProbeTrojanSongzhong(ctx, node)
				probeErr = err
				// YouTube 不可达但 Google 已确认送中时，仍须采纳已获得的信号
				if isSZ {
					st.IsSongzhong = true
					st.Reason = reason
				}
			}
		}

		// 5. IP 物理归属 CN 检测（不覆盖出口探测已给出的精确送中原因）
		if !st.IsSongzhong {
			if isCN, reason := CheckIPCountryCN(ctx, node.Host); isCN {
				st.IsSongzhong = true
				st.Reason = reason
			}
		}
	}

	if st.Reason == "" {
		switch {
		case !isAlive:
			st.Reason = "节点离线，未执行送中判定"
		case !outletProbed:
			if livenessOverride != nil {
				st.Reason = "由远端前置 Agent 代测，未执行服务端出口探测"
			} else {
				st.Reason = fmt.Sprintf("协议 %s 未执行 Google/YouTube 出口探测，送中状态未知", node.Protocol)
			}
		case probeErr != nil:
			st.Reason = fmt.Sprintf("Google/YouTube 出口探测失败，未能判定送中: %v", probeErr)
		default:
			st.Reason = "经节点访问 Google/YouTube 未发现送中特征，未标记为送中"
		}
	}

	// 6. 综合质量权重计算 (0 ~ 100)
	st.Weight = CalculateNodeWeight(node, isAlive, latency, st.IsSongzhong)

	return st
}

// sweepSongzhongCheck 周期巡检所有源中未打标或打标过期的节点
func (m *Manager) sweepSongzhongCheck(ctx context.Context) {
	_, _ = m.PatrolAllNodes(ctx, false)
}

// MarkServerNodesUnavailable 将指定服务器名下的所有自建节点在订阅节点池中标记为不可用，
// 并立即清空订阅输出缓存，确保排障/阻断自愈后客户端订阅不再分发故障节点。
func (m *Manager) MarkServerNodesUnavailable(serverID, reason string) (int, error) {
	if m.nodeRepo == nil {
		return 0, fmt.Errorf("节点仓库未初始化")
	}
	nodes, err := m.nodeRepo.ListByServerID(serverID)
	if err != nil {
		return 0, err
	}
	parsed := FetchBuiltinNodes(nodes)
	if len(parsed) == 0 {
		return 0, nil
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "自愈引擎标记为不可用"
	}

	now := time.Now()
	statuses := make([]*model.SubSongzhongStatus, 0, len(parsed))
	for _, pn := range parsed {
		key := NodeKey(pn)
		if key == "" {
			continue
		}
		st := &model.SubSongzhongStatus{
			NodeKey:    key,
			IsAlive:    false,
			LatencyMs:  0,
			CheckError: reason,
			Weight:     0,
			CheckedAt:  now,
		}
		if prevVal, ok := m.songzhongMap.Load(key); ok {
			if prev, ok := prevVal.(*model.SubSongzhongStatus); ok && prev != nil {
				st.IsSongzhong = prev.IsSongzhong
				st.Reason = prev.Reason
			}
		}
		m.songzhongMap.Store(key, st)
		statuses = append(statuses, st)
	}

	if len(statuses) > 0 && m.sourceRepo != nil {
		if err := m.sourceRepo.SaveSongzhongStatusBatch(statuses); err != nil {
			return 0, err
		}
	}
	if m.cacheRepo != nil {
		_ = m.cacheRepo.PurgeAll()
	}
	return len(statuses), nil
}
