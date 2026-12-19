// Package ddns keeps Cloudflare DNS records in sync with the actual public
// IP of each node.
//
// The problem it solves: VPS providers and container hosts recycle public IPs
// fairly often (reboot, redeploy, NAT gateway rotation). When a node's IP
// changes, the A/AAAA record still points at the old address and the node
// silently stops resolving — the subscription keeps working, nothing errors,
// but every client gets a dead endpoint.
//
// Detection works on two independent paths:
//
//   - Event-driven: when an agent heartbeat or SSH probe reports a new IP, the
//     server notifies the manager immediately, so recovery takes seconds.
//   - Periodic sweep: a ticker re-checks every managed node, covering the case
//     where a node goes silent and no report ever arrives.
package ddns

import (
	"context"
	"fmt"
	"log"
	"net"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/cloudflare"
	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

// Manager owns the IP auto-maintenance loop.
type Manager struct {
	serverRepo   *store.ServerRepository
	nodeRepo     *store.NodeRepository
	settingsRepo *store.SettingsRepository
	crypto       *config.CryptoService

	// interval is the sweep period; it is re-read from settings on every tick so
	// config changes take effect without a restart.
	interval time.Duration

	mu sync.RWMutex
	// knownIPs caches the last IP written per node, keyed by node ID. It lets the
	// sweep skip nodes that are known-good without hitting the Cloudflare API.
	knownIPs map[string]ipPair
	// inflight prevents concurrent syncs for the same node, which can otherwise
	// happen when an event trigger races the periodic sweep.
	inflight map[string]struct{}
	// dirty records nodes whose IP changed while an in-flight sync was running,
	// so the active worker re-reconciles the fresh IP instead of dropping it.
	dirty map[string]struct{}

	// ---- M-12：重试退避 ----
	//
	// 此前失败节点在下一轮立即重试，且每节点每轮都重新构造 Cloudflare 客户端。
	// 账号被限流（429）时，各节点轮流重试只会继续消耗配额，
	// 形成「限流 → 失败 → 再限流」的死循环。
	backoff map[string]*nodeBackoff

	// rateLimitUntil 是**全局**冷却截止时间：限流是账号级的，
	// 与其按节点各自退避，不如整体停手。
	rateLimitUntil time.Time

	// cfClient 按 token 缓存的 Cloudflare 客户端，避免每节点每轮重复构造。
	// 复用后底层 HTTP 连接也能复用，减少 TLS 握手。
	cfClient    *cloudflare.Client
	cfClientTok string

	stopOnce sync.Once
	stopChan chan struct{}

	// onChange is invoked after every state transition so the server can push
	// status updates to the Web UI.
	onChange func(*model.DDNSConfig)
}

// 退避参数。
const (
	// nodeBackoffBase 是节点首次失败后的基础退避时长。
	nodeBackoffBase = 60 * time.Second
	// nodeBackoffMax 封顶退避时长。
	nodeBackoffMax = 15 * time.Minute
	// rateLimitCooldown 遭遇 429 时的全局冷却时长。
	rateLimitCooldown = 5 * time.Minute
)

// nodeBackoff 记录单个节点的连续失败次数与下次可重试时刻。
type nodeBackoff struct {
	failures  int
	nextTryAt time.Time
}

// ipPair holds the public IPs a node currently answers on.
type ipPair struct {
	V4 string
	V6 string
}

// SyncOutcome describes the result of reconciling a single node.
type SyncOutcome struct {
	NodeID   string `json:"node_id"`
	NodeName string `json:"node_name"`
	Domain   string `json:"domain"`
	// Changed reports whether a Cloudflare record was actually rewritten.
	Changed  bool      `json:"changed"`
	Reason   string    `json:"reason"`
	Error    string    `json:"error,omitempty"`
	SyncedAt time.Time `json:"synced_at"`
}

func NewManager(
	serverRepo *store.ServerRepository,
	nodeRepo *store.NodeRepository,
	settingsRepo *store.SettingsRepository,
	crypto *config.CryptoService,
) *Manager {
	return &Manager{
		serverRepo:   serverRepo,
		nodeRepo:     nodeRepo,
		settingsRepo: settingsRepo,
		crypto:       crypto,
		interval:     model.DefaultDDNSInterval,
		knownIPs:     make(map[string]ipPair),
		inflight:     make(map[string]struct{}),
		dirty:        make(map[string]struct{}),
		backoff:      make(map[string]*nodeBackoff),
		stopChan:     make(chan struct{}),
	}
}

// SetChangeHook registers a callback fired whenever the DDNS status changes.
func (m *Manager) SetChangeHook(fn func(*model.DDNSConfig)) {
	m.mu.Lock()
	m.onChange = fn
	m.mu.Unlock()
}

// LoadConfig reads the persisted DDNS configuration, applying defaults.
func (m *Manager) LoadConfig() model.DDNSConfig {
	cfg := model.DDNSConfig{Interval: model.DefaultDDNSInterval}

	enabled, err := m.settingsRepo.GetBool(m.crypto, model.SettingKeyDDNSEnabled)
	if err == nil {
		cfg.Enabled = enabled
	}
	if v, err := m.settingsRepo.GetInt(m.crypto, "ddns_interval"); err == nil && v > 0 {
		cfg.Interval = time.Duration(v) * time.Second
	}
	if v, err := m.settingsRepo.GetString(m.crypto, "ddns_last_sync_at"); err == nil && v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			cfg.LastSyncAt = t
		}
	}
	if v, err := m.settingsRepo.GetString(m.crypto, "ddns_last_result"); err == nil {
		cfg.LastResult = v
	}

	cfg.NormalizeInterval()
	return cfg
}

// SaveConfig persists the DDNS configuration and applies the new interval.
func (m *Manager) SaveConfig(ctx context.Context, cfg model.DDNSConfig) error {
	cfg.NormalizeInterval()

	if err := m.settingsRepo.SetBool(m.crypto, model.SettingKeyDDNSEnabled, cfg.Enabled); err != nil {
		return fmt.Errorf("保存 DDNS 开关失败: %w", err)
	}
	if err := m.settingsRepo.SetString(m.crypto, "ddns_interval", fmt.Sprintf("%d", int64(cfg.Interval.Seconds()))); err != nil {
		return fmt.Errorf("保存 DDNS 间隔失败: %w", err)
	}

	m.mu.Lock()
	m.interval = cfg.Interval
	m.mu.Unlock()

	// Turning the feature on should take effect immediately rather than waiting
	// for the next tick, so kick off a sweep right away with an independent context
	// rather than the transient HTTP request context.
	if cfg.Enabled {
		go func() {
			sweepCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if _, err := m.Sweep(sweepCtx); err != nil {
				log.Printf("[DDNS] 启用后立即巡检失败: %v", err)
			}
		}()
	} else {
		// Disabling drops the cached IPs so a later re-enable re-verifies from
		// scratch instead of trusting possibly stale state.
		m.mu.Lock()
		m.knownIPs = make(map[string]ipPair)
		m.mu.Unlock()
	}

	m.notify()
	return nil
}

// Status returns the current configuration plus a live count of managed nodes.
func (m *Manager) Status(ctx context.Context) (model.DDNSConfig, int, error) {
	cfg := m.LoadConfig()

	nodes, err := m.nodeRepo.ListWithDomain()
	if err != nil {
		return cfg, 0, err
	}
	if cfg.Enabled {
		return cfg, len(nodes), nil
	}
	managed := 0
	for _, n := range nodes {
		if n.IsDDNSEnabled() {
			managed++
		}
	}
	return cfg, managed, nil
}

// Start launches the periodic sweep loop.
func (m *Manager) Start(ctx context.Context) {
	cfg := m.LoadConfig()
	m.mu.Lock()
	m.interval = cfg.Interval
	m.mu.Unlock()

	go func() {
		activeInterval := m.currentInterval()
		ticker := time.NewTicker(activeInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-m.stopChan:
				return
			case <-ticker.C:
				// Re-sync the ticker so a settings change applies without restart.
				newInterval := m.currentInterval()
				if newInterval != activeInterval {
					ticker.Reset(newInterval)
					activeInterval = newInterval
				}
				if m.LoadConfig().Enabled {
					if _, err := m.Sweep(ctx); err != nil {
						log.Printf("[DDNS] 周期巡检失败: %v", err)
					}
				} else if _, err := m.SweepDDNSEnabled(ctx); err != nil {
					log.Printf("[DDNS] 周期巡检失败: %v", err)
				}
			}
		}
	}()
}

// Stop terminates the sweep loop.
func (m *Manager) Stop() {
	m.stopOnce.Do(func() { close(m.stopChan) })
}

func (m *Manager) currentInterval() time.Duration {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.interval <= 0 {
		return model.DefaultDDNSInterval
	}
	return m.interval
}

// shouldAutoSyncServer reports whether an IP change on serverID should trigger
// automatic Cloudflare synchronization (via either the global DDNS switch or a
// per-node DDNS toggle enabled during deployment).
func (m *Manager) shouldAutoSyncServer(serverID string) bool {
	if m.LoadConfig().Enabled {
		return true
	}
	nodes, err := m.nodeRepo.ListByServerID(serverID)
	if err != nil {
		return false
	}
	for _, n := range nodes {
		if n.IsDDNSEnabled() {
			return true
		}
	}
	return false
}

// NotifyServerIP is called by the server when a node reports a new public IP.
// It returns immediately; the actual Cloudflare write happens in the background
// so a slow API call can never delay an agent heartbeat.
func (m *Manager) NotifyServerIP(serverID string) {
	globalEnabled := m.LoadConfig().Enabled
	nodes, err := m.nodeRepo.ListByServerID(serverID)
	if err != nil {
		return
	}

	shouldSync := globalEnabled
	for _, n := range nodes {
		if !n.IsCloudflareManaged() {
			continue
		}
		if n.IsDDNSEnabled() {
			shouldSync = true
		}
		if globalEnabled || n.IsDDNSEnabled() {
			m.invalidateNode(n.ID)
			m.mu.Lock()
			if _, busy := m.inflight[n.ID]; busy {
				m.dirty[n.ID] = struct{}{}
			}
			m.mu.Unlock()
		}
	}

	if shouldSync {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			outcome, err := m.syncServer(ctx, serverID, false)
			switch {
			case err != nil:
				log.Printf("[DDNS] 事件触发同步失败 (server=%s): %v", serverID, err)
			case outcome != nil && outcome.Error != "":
				log.Printf("[DDNS] 事件触发同步出错 (server=%s, domain=%s): %s", serverID, outcome.Domain, outcome.Error)
			case outcome != nil && outcome.Changed:
				log.Printf("[DDNS] 检测到 IP 变更，已自动更新 %s -> %s", outcome.Domain, outcome.Reason)
			}
		}()
	}
}

// Sweep checks all Cloudflare-managed nodes and repairs drifted records.
func (m *Manager) Sweep(ctx context.Context) ([]SyncOutcome, error) {
	return m.sweep(ctx, false)
}

// SweepForce checks all Cloudflare-managed nodes immediately, bypassing the
// cached IP state, per-node backoff, and global rate-limit cooldown.
func (m *Manager) SweepForce(ctx context.Context) ([]SyncOutcome, error) {
	return m.sweep(ctx, true)
}

func (m *Manager) sweep(ctx context.Context, force bool) ([]SyncOutcome, error) {
	nodes, err := m.nodeRepo.ListWithDomain()
	if err != nil {
		return nil, err
	}
	return m.sweepNodes(ctx, nodes, force)
}

// SweepDDNSEnabled checks only nodes with per-node DDNS enabled.
func (m *Manager) SweepDDNSEnabled(ctx context.Context) ([]SyncOutcome, error) {
	allNodes, err := m.nodeRepo.ListWithDomain()
	if err != nil {
		return nil, err
	}
	nodes := make([]*model.XrayNode, 0, len(allNodes))
	for _, n := range allNodes {
		if n.IsDDNSEnabled() {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		return nil, nil
	}
	return m.sweepNodes(ctx, nodes, false)
}

func (m *Manager) sweepNodes(ctx context.Context, nodes []*model.XrayNode, force bool) ([]SyncOutcome, error) {
	// A Cloudflare client is only built when there is actually something to do.
	cfCfg, err := m.settingsRepo.GetCloudflare(m.crypto)
	if err != nil || cfCfg == nil || strings.TrimSpace(cfCfg.APIToken) == "" {
		if len(nodes) > 0 {
			return nil, fmt.Errorf("系统尚未配置有效的 Cloudflare API Token，无法执行 IP 自动维护")
		}
		return nil, nil
	}

	// 全局限流闸门：上一次撞上 429 时，本轮**一个节点都不碰**。
	// 逐节点靠退避挡虽然也能收敛，但每轮仍会先发若干次注定失败的请求；
	// 账号级冷却能真正让配额恢复。
	if !force && m.inRateLimitCooldown() {
		log.Printf("[DDNS] Cloudflare 处于限流冷却期，本轮跳过 %d 个节点的解析同步", len(nodes))
		return nil, nil
	}

	outcomes := m.reconcileAll(ctx, nodes, cfCfg, force)

	m.recordSweepResult(outcomes)
	return outcomes, nil
}

// SyncServer reconciles the Cloudflare-managed node belonging to serverID.
func (m *Manager) SyncServer(ctx context.Context, serverID string) (*SyncOutcome, error) {
	return m.syncServer(ctx, serverID, false)
}

// SyncServerForce reconciles the Cloudflare-managed node belonging to serverID
// immediately, bypassing the cached IP state and per-node backoff.
func (m *Manager) SyncServerForce(ctx context.Context, serverID string) (*SyncOutcome, error) {
	return m.syncServer(ctx, serverID, true)
}

func (m *Manager) syncServer(ctx context.Context, serverID string, force bool) (*SyncOutcome, error) {
	nodes, err := m.nodeRepo.ListByServerID(serverID)
	if err != nil {
		return nil, err
	}
	var target *model.XrayNode
	for _, n := range nodes {
		if !n.IsCloudflareManaged() {
			continue
		}
		if target == nil || n.IsDDNSEnabled() {
			target = n
			if n.IsDDNSEnabled() {
				break
			}
		}
	}
	if target == nil {
		// Direct IP and manually managed domains never trigger Cloudflare writes.
		return nil, nil
	}

	cfCfg, err := m.settingsRepo.GetCloudflare(m.crypto)
	if err != nil || cfCfg == nil || strings.TrimSpace(cfCfg.APIToken) == "" {
		return nil, fmt.Errorf("系统尚未配置有效的 Cloudflare API Token")
	}

	if o := m.reconcileNode(ctx, target, cfCfg, force); o != nil {
		m.recordSweepResult([]SyncOutcome{*o})
		return o, nil
	}
	return nil, nil
}

// reconcileNode is the single place where drift is detected and repaired.
func (m *Manager) reconcileNode(ctx context.Context, node *model.XrayNode, cfCfg *model.CloudflareConfig, force bool) *SyncOutcome {
	domain := strings.TrimSpace(strings.ToLower(node.Domain))

	// Guard against overlapping writes for the same node.
	if !m.acquire(node.ID) {
		return nil
	}
	released := false
	defer func() {
		if !released {
			m.release(node.ID)
		}
	}()

	var lastOutcome *SyncOutcome
	const maxPasses = 2
	for pass := 0; pass < maxPasses; pass++ {
		if pass > 0 {
			force = false
		}
		outcome := SyncOutcome{
			NodeID:   node.ID,
			Domain:   domain,
			SyncedAt: time.Now(),
		}

		srv, err := m.serverRepo.GetByID(node.ServerID)
		if err != nil {
			outcome.Error = err.Error()
			lastOutcome = &outcome
			break
		}
		if srv == nil {
			// 外键约束下正常不会发生（xray_nodes 必属某台 server），
			// 但 GetByID 查不到时返回的是 (nil, nil)，直接取 srv.Name 会 panic。
			outcome.Error = "节点所属主机不存在"
			lastOutcome = &outcome
			break
		}
		outcome.NodeName = srv.Name

		// 退避闸门：上一轮刚失败且仍在冷却期，本轮不再触碰 Cloudflare API。
		// 此前失败节点每轮立即重试，账号被限流时各节点轮流重试只会
		// 持续消耗配额，把一次限流放大成持续限流。
		if !force && m.shouldSkipDueToBackoff(node.ID) {
			lastOutcome = &SyncOutcome{
				NodeID:   node.ID,
				NodeName: srv.Name,
				Domain:   domain,
				SyncedAt: time.Now(),
				Reason:   "上一轮同步失败，退避冷却中，暂不重试",
			}
			break
		}

		current := ipPair{V4: canonicalIP(srv.ResolvedIPv4()), V6: canonicalIP(srv.ResolvedIPv6())}
		if current.V4 == "" && current.V6 == "" {
			outcome.Reason = "节点当前无有效公网 IP，跳过"
			lastOutcome = &outcome
			break
		}

		// Fast path: nothing to do. The cache is only trusted when both sides
		// matched on the previous sweep.
		if !force && m.matchesCache(node.ID, current) {
			outcome.Reason = "解析记录与当前 IP 一致，无需变更"
			lastOutcome = &outcome
			break
		}

		// Compare against what Cloudflare actually serves, so a stale cache or a
		// record edited by hand outside the panel is still corrected.
		zoneID, err := m.resolveZone(ctx, domain, cfCfg)
		if err != nil {
			outcome.Error = err.Error()
			m.recordFailure(node.ID)
			lastOutcome = &outcome
			break
		}

		remote, hasDup, err := m.queryRemote(ctx, cfCfg, zoneID, domain)
		if err != nil {
			outcome.Error = err.Error()
			m.recordFailure(node.ID)
			if cloudflare.IsRateLimited(err) {
				m.triggerRateLimitCooldown(err)
				outcome.Reason = "Cloudflare 触发限流，已进入全局冷却"
			}
			lastOutcome = &outcome
			break
		}

		if !hasDup && remote.V4 == current.V4 && remote.V6 == current.V6 {
			m.setCache(node.ID, current)
			m.recordSuccess(node.ID) // 成功即清除退避
			outcome.Reason = "解析记录与当前 IP 一致，无需变更"
			lastOutcome = &outcome
			if pass == maxPasses-1 || !m.consumeDirty(node.ID) {
				break
			}
			continue
		}

		// Drift confirmed — rewrite the record.
		client, err := m.cfClientFor(cfCfg.APIToken)
		if err != nil {
			outcome.Error = err.Error()
			m.recordFailure(node.ID)
			lastOutcome = &outcome
			break
		}

		res, err := client.SyncDualStackRecord(ctx, zoneID, domain, current.V4, current.V6, srv.NetworkType)
		if err != nil {
			outcome.Error = err.Error()
			m.recordFailure(node.ID)
			if cloudflare.IsRateLimited(err) {
				// 限流是**账号级**的：此时继续按节点重试只会加速耗尽配额，
				// 把一次偶发限流放大成持续限流，故整体冷却。
				m.triggerRateLimitCooldown(err)
				outcome.Reason = "Cloudflare 触发限流，已进入全局冷却"
			}
			lastOutcome = &outcome
			break
		}

		if (res.RecordIDV4 != "" || res.RecordIDV6 != "") &&
			(res.RecordIDV4 != node.CFRecordIDV4 || res.RecordIDV6 != node.CFRecordIDV6) {
			if err := m.nodeRepo.UpdateCFPointer(node.ID, res.RecordIDV4, res.RecordIDV6); err != nil {
				// Non-fatal: the record is live, only the local pointer is stale.
				log.Printf("[DDNS] 更新本地记录指针失败 (%s): %v", domain, err)
			} else {
				node.CFRecordIDV4 = res.RecordIDV4
				node.CFRecordIDV6 = res.RecordIDV6
			}
		}

		changeDesc := describeChange(remote, current)
		outcome.Changed = true
		outcome.Reason = changeDesc

		// Confirm the new address is actually being served before declaring success,
		// so a half-applied change cannot leave the node unreachable.
		if err := m.verifyPropagation(ctx, domain, current); err != nil {
			outcome.Reason = fmt.Sprintf("%s（但解析生效校验未通过: %v）", changeDesc, err)
		}

		m.setCache(node.ID, current)
		m.recordSuccess(node.ID) // 成功即清除退避
		lastOutcome = &outcome

		if pass == maxPasses-1 {
			break
		}
		if m.releaseIfClean(node.ID) {
			released = true
			break
		}
	}

	return lastOutcome
}

// resolveZone locates the Cloudflare zone that owns the node's subdomain.
func (m *Manager) resolveZone(ctx context.Context, domain string, cfCfg *model.CloudflareConfig) (string, error) {
	client, err := m.cfClientFor(cfCfg.APIToken)
	if err != nil {
		return "", err
	}
	zoneID, _, err := client.ResolveZoneID(ctx, domain, cfCfg.ZoneID)
	if err != nil && cfCfg.Domain != "" {
		zoneID, _, err = client.ResolveZoneID(ctx, cfCfg.Domain, cfCfg.ZoneID)
	}
	if err != nil {
		return "", fmt.Errorf("未能定位子域名 %s 对应的 Cloudflare Zone: %w", domain, err)
	}
	return zoneID, nil
}

// queryRemote reads what Cloudflare currently serves for the subdomain and
// reports whether duplicate A or AAAA records exist for that name.
func (m *Manager) queryRemote(ctx context.Context, cfCfg *model.CloudflareConfig, zoneID, domain string) (ipPair, bool, error) {
	var pair ipPair
	cfClient, err := m.cfClientFor(cfCfg.APIToken)
	if err != nil {
		return pair, false, err
	}
	records, err := cfClient.ListDNSRecords(ctx, zoneID, domain)
	if err != nil {
		return pair, false, fmt.Errorf("查询 Cloudflare 解析记录失败: %w", err)
	}
	var countV4, countV6 int
	for _, rec := range records {
		switch rec.Type {
		case "A":
			countV4++
			pair.V4 = canonicalIP(rec.Content)
		case "AAAA":
			countV6++
			pair.V6 = canonicalIP(rec.Content)
		}
	}
	hasDup := countV4 > 1 || countV6 > 1
	return pair, hasDup, nil
}

func canonicalIP(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if ip := net.ParseIP(trimmed); ip != nil {
		return ip.String()
	}
	return trimmed
}

// verifyPropagation waits for public DNS to reflect the new address.
// Cloudflare applies record changes immediately but recursive resolvers cache the
// old answer for a short while, so a single lookup can legitimately lag behind.
func (m *Manager) verifyPropagation(ctx context.Context, domain string, want ipPair) error {
	const maxAttempts = 6
	resolver := &net.Resolver{}

	// 立即做第一次检查。
	//
	// Cloudflare 的记录变更即时生效，递归解析器的负缓存通常只有几十秒，
	// 绝大多数节点在 t=0 就能验证通过。此前循环是「先睡后查」，
	// 即使立刻生效也要白等 3 秒——节点一多就是 3s × N 的无谓串行等待。
	//
	// 退避节奏保持 3/6/9/12/15 秒不变（只是把「先睡」改成「先查后睡」），
	// 检查次数仍为 maxAttempts 次，可用性判定标准不变。
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * 3 * time.Second):
			}
		} else {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}
		}

		addrs, err := resolver.LookupIP(ctx, "ip", domain)
		if err != nil {
			lastErr = err
			continue
		}
		var gotV4, gotV6 string
		for _, ip := range addrs {
			if ip.To4() != nil {
				if gotV4 == "" {
					gotV4 = ip.String()
				}
			} else if gotV6 == "" {
				gotV6 = ip.String()
			}
		}
		if want.V4 != "" && gotV4 != want.V4 {
			lastErr = fmt.Errorf("A 记录仍解析到 %s", gotV4)
			continue
		}
		if want.V6 != "" && gotV6 != want.V6 {
			lastErr = fmt.Errorf("AAAA 记录仍解析到 %s", gotV6)
			continue
		}
		return nil
	}
	return fmt.Errorf("等待 %d 次重试后仍未生效: %v", maxAttempts, lastErr)
}

func (m *Manager) matchesCache(nodeID string, cur ipPair) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cached, ok := m.knownIPs[nodeID]
	if !ok {
		return false
	}
	return cached.V4 == cur.V4 && cached.V6 == cur.V6
}

func (m *Manager) setCache(nodeID string, cur ipPair) {
	m.mu.Lock()
	m.knownIPs[nodeID] = cur
	m.mu.Unlock()
}

func (m *Manager) acquire(nodeID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, busy := m.inflight[nodeID]; busy {
		return false
	}
	m.inflight[nodeID] = struct{}{}
	return true
}

func (m *Manager) release(nodeID string) {
	m.mu.Lock()
	delete(m.inflight, nodeID)
	m.mu.Unlock()
}

func (m *Manager) releaseIfClean(nodeID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, dirty := m.dirty[nodeID]; dirty {
		delete(m.dirty, nodeID)
		return false
	}
	delete(m.inflight, nodeID)
	return true
}

func (m *Manager) invalidateNode(nodeID string) {
	m.mu.Lock()
	delete(m.knownIPs, nodeID)
	delete(m.backoff, nodeID)
	m.mu.Unlock()
}

func (m *Manager) markDirty(nodeID string) {
	m.mu.Lock()
	m.dirty[nodeID] = struct{}{}
	m.mu.Unlock()
}

func (m *Manager) consumeDirty(nodeID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.dirty[nodeID]; ok {
		delete(m.dirty, nodeID)
		return true
	}
	return false
}

// recordSweepResult persists a human-readable summary of the latest sweep.
func (m *Manager) recordSweepResult(outcomes []SyncOutcome) {
	changed, failed := 0, 0
	var errs []string
	for _, o := range outcomes {
		if o.Error != "" {
			failed++
			if len(errs) < 3 {
				errs = append(errs, fmt.Sprintf("%s: %s", o.Domain, o.Error))
			}
		} else if o.Changed {
			changed++
		}
	}

	summary := fmt.Sprintf("巡检 %d 个节点，更新 %d 个", len(outcomes), changed)
	if failed > 0 {
		summary += fmt.Sprintf("，失败 %d 个（%s）", failed, strings.Join(errs, "；"))
	}

	_ = m.settingsRepo.SetString(m.crypto, "ddns_last_sync_at", time.Now().Format(time.RFC3339))
	_ = m.settingsRepo.SetString(m.crypto, "ddns_last_result", summary)
	m.notify()
}

func (m *Manager) notify() {
	m.mu.RLock()
	hook := m.onChange
	m.mu.RUnlock()
	if hook != nil {
		hook(nil)
	}
}

// describeChange renders a short, log-friendly description of what moved.
func describeChange(old, cur ipPair) string {
	switch {
	case old.V4 != "" && old.V4 != cur.V4 && (cur.V4 != ""):
		return fmt.Sprintf("IPv4 %s → %s", old.V4, cur.V4)
	case old.V6 != "" && old.V6 != cur.V6 && (cur.V6 != ""):
		return fmt.Sprintf("IPv6 %s → %s", old.V6, cur.V6)
	case old.V4 == "" && cur.V4 != "":
		return fmt.Sprintf("新增 IPv4 %s", cur.V4)
	case old.V6 == "" && cur.V6 != "":
		return fmt.Sprintf("新增 IPv6 %s", cur.V6)
	case cur.V4 != "":
		return fmt.Sprintf("IPv4 修正为 %s", cur.V4)
	default:
		return fmt.Sprintf("IPv6 修正为 %s", cur.V6)
	}
}

// ---- M-12：客户端复用与重试退避 ----

// cfClientFor 返回按 token 缓存的 Cloudflare 客户端。
//
// 此前 reconcileNode / resolveZone / queryRemote 各自 NewClient 一次，
// 即每节点每轮至少构造 3 个客户端（底层还要各自建 HTTP 连接池）。
// 复用后客户端与连接都能复用，TLS 握手也随之减少。
func (m *Manager) cfClientFor(apiToken string) (*cloudflare.Client, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfClient != nil && m.cfClientTok == apiToken {
		return m.cfClient, nil
	}
	client, err := cloudflare.NewClient(apiToken)
	if err != nil {
		return nil, err
	}
	m.cfClient = client
	m.cfClientTok = apiToken
	return client, nil
}

// inRateLimitCooldown 判断当前是否处于全局限流冷却期。
func (m *Manager) inRateLimitCooldown() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return time.Now().Before(m.rateLimitUntil)
}

// triggerRateLimitCooldown 遭遇限流后进入全局冷却。
//
// 限流是账号级的：此时继续按节点重试只会加速耗尽配额，
// 因此整体停手，等冷却结束再恢复。
func (m *Manager) triggerRateLimitCooldown(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rateLimitUntil = time.Now().Add(rateLimitCooldown)
}

// shouldSkipDueToBackoff 判断节点是否处于退避期。
func (m *Manager) shouldSkipDueToBackoff(nodeID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.backoff[nodeID]
	if !ok {
		return false
	}
	return time.Now().Before(b.nextTryAt)
}

// recordFailure 记录一次失败并计算下次可重试时刻（指数退避，封顶 15 分钟）。
func (m *Manager) recordFailure(nodeID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.backoff[nodeID]
	if !ok {
		b = &nodeBackoff{}
		m.backoff[nodeID] = b
	}
	b.failures++
	// base * 2^(failures-1)，封顶 nodeBackoffMax
	wait := nodeBackoffBase
	for i := 1; i < b.failures; i++ {
		wait *= 2
		if wait >= nodeBackoffMax {
			wait = nodeBackoffMax
			break
		}
	}
	b.nextTryAt = time.Now().Add(wait)
}

// recordSuccess 清除该节点的退避状态。
func (m *Manager) recordSuccess(nodeID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.backoff, nodeID)
}

// reconcileConcurrency 是节点并发处理的并发度。
//
// 取 4 而非更高：并发确实能把「N 个节点漂移」的墙钟时间从 63×N 秒
// 压到约 63 秒，但也会**抬高瞬时请求速率**——而 Cloudflare 限流正是
// 刚通过 M-12 的退避才缓解的。4 是「明显提速」与「不加剧限流」的折中，
// 且 A/AAAA 各一次写入，单节点 2~3 次请求，4 并发约等于 8~12 QPS 的瞬时峰值。
var reconcileConcurrency = 4

// reconcileAll 并发处理所有节点，替代原先的串行循环。
//
// 串行时，verifyPropagation 的等待会累加：N 个节点同时漂移 → 单轮 63×N 秒，
// 上层超时只能覆盖到第一个节点。并行后总时长约等于单个节点的最坏耗时。
//
// 安全性：
//   - reconcileNode 内部有 per-node inflight 锁，与事件触发的 SyncServer 互斥
//   - M-12 的每节点退避与全局 429 冷却依旧生效，并发不会绕过它们
//   - ctx 取消后立即停止派发新任务
func (m *Manager) reconcileAll(ctx context.Context, nodes []*model.XrayNode, cfCfg *model.CloudflareConfig, force bool) []SyncOutcome {
	if len(nodes) == 0 {
		return nil
	}
	// 节点少时并发无收益，退回串行
	workers := reconcileConcurrency
	if len(nodes) < workers {
		workers = len(nodes)
	}

	var (
		mu       sync.Mutex
		outcomes []SyncOutcome
		workerWg sync.WaitGroup
	)
	// 结果收集**不经 channel**：channel 需要额外协调收集协程的退出时机，
	// 很容易和 worker 的 Wait 形成死锁。worker 数量固定、每个节点至多产出一个
	// outcome，直接加锁追加即可。
	taskCh := make(chan *model.XrayNode)

	for i := 0; i < workers; i++ {
		workerWg.Add(1)
		go func() {
			defer workerWg.Done()
			for node := range taskCh {
				o := m.reconcileNode(ctx, node, cfCfg, force)
				if o == nil {
					continue
				}
				mu.Lock()
				outcomes = append(outcomes, *o)
				mu.Unlock()
			}
		}()
	}

	// 派发；ctx 取消后立即停止
dispatch:
	for _, node := range nodes {
		select {
		case <-ctx.Done():
			break dispatch
		case taskCh <- node:
		}
	}
	close(taskCh)
	workerWg.Wait()

	return outcomes
}
