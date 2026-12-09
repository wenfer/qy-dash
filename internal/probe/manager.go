package probe

import (
	"context"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

type BroadcastListener chan *model.ServerWithStats

type rawNetStats struct {
	sent      uint64
	recv      uint64
	proxySent uint64
	proxyRecv uint64
	uptime    uint64
	init      bool
	proxyInit bool
	userProxy map[string]uint64
}

type serverMonthCache struct {
	cycleKey  string // "2006-01" or "2006-01-02"
	sent      uint64
	recv      uint64
	proxySent uint64
	proxyRecv uint64
}

// agentHeartbeatTimeout 是 Agent 上报超时的判定阈值。
//
// 设为 60 秒：Agent 心跳间隔默认 3 秒，单次 HTTP 上报超时上限 8 秒，TCP Ping 测速 2 秒。
// 在多节点高并发、跨大洲公网弱网抖动场景下，60 秒允许容忍多达 15~20 次心跳周期的网络波动、重传与排队，
// 既符合业界（如哪吒探针、Prometheus）通用的 1 分钟离线告警标准，又能彻底杜绝瞬时公网抖动导致的频繁假离线与闪烁。
const (
	agentHeartbeatTimeout = 60 * time.Second
	// sshPollInterval 限制走 SSH 兜底轮询时的最小建连间隔，避免每 3 秒一次高频 SSH 短连接触发 VPS 供应商连接数或防爆破风控。
	sshPollInterval = 30 * time.Second
)

// Manager periodically probes all servers and maintains in-memory real-time metrics
type Manager struct {
	mu              sync.RWMutex
	collector       *Collector
	serverRepo      *store.ServerRepository
	nodeRepo        *store.NodeRepository
	crypto          *config.CryptoService
	interval        time.Duration
	statsMap        map[string]*model.ProbeStats // serverID -> ProbeStats
	lastReportedMap map[string]time.Time         // serverID -> LastReportedAt（纯内存维护，避免高频写入 SQLite）
	lastSSHPollMap  map[string]time.Time         // serverID -> 上次 SSH 主动轮询时间
	listeners       map[BroadcastListener]struct{}
	listenerMu      sync.RWMutex
	stopOnce        sync.Once
	stopChan        chan struct{}
	onStatusChange          func(server *model.Server, oldStatus, newStatus model.ServerStatus)
	onProxyTrafficDelta     func(serverID string, deltaBytes uint64)
	onUserProxyTrafficDelta func(serverID string, deltas map[string]uint64)
	onStatsEvaluated        func(server *model.Server, stats *model.ProbeStats)

	trafficRepo        *store.TrafficRepository
	metricsRepo        *store.MetricsRepository
	trafficMu          sync.Mutex
	lastRawStats       map[string]rawNetStats              // serverID -> rawNetStats (纯内存维护，用于增量计算)
	pendingDeltas      map[string]*model.DailyTrafficDelta // serverID:date -> delta (内存累加，定时或按需批量落库)
	serverMonthTraffic map[string]*serverMonthCache        // serverID -> serverMonthCache (单机当前计费周期累计流量缓存)

	metricsMu          sync.Mutex
	pendingMetrics     []*model.MetricSample
	lastMetricSampleAt map[string]time.Time
	lastPruneAt        time.Time
}

func NewManager(
	serverRepo *store.ServerRepository,
	nodeRepo *store.NodeRepository,
	crypto *config.CryptoService,
	interval time.Duration,
) *Manager {
	if interval <= 0 {
		interval = 3 * time.Second
	}
	return &Manager{
		collector:          NewCollector(),
		serverRepo:         serverRepo,
		nodeRepo:           nodeRepo,
		crypto:             crypto,
		interval:           interval,
		statsMap:           make(map[string]*model.ProbeStats),
		lastReportedMap:    make(map[string]time.Time),
		lastSSHPollMap:     make(map[string]time.Time),
		listeners:          make(map[BroadcastListener]struct{}),
		stopChan:           make(chan struct{}),
		lastRawStats:       make(map[string]rawNetStats),
		pendingDeltas:      make(map[string]*model.DailyTrafficDelta),
		serverMonthTraffic: make(map[string]*serverMonthCache),
		lastMetricSampleAt: make(map[string]time.Time),
	}
}

// SetTrafficRepo sets the TrafficRepository for natural-day traffic persistence.
func (m *Manager) SetTrafficRepo(repo *store.TrafficRepository) {
	m.trafficMu.Lock()
	m.trafficRepo = repo
	m.trafficMu.Unlock()
}

// SetMetricsRepo sets the MetricsRepository for historical time-series persistence.
func (m *Manager) SetMetricsRepo(repo *store.MetricsRepository) {
	m.metricsMu.Lock()
	m.metricsRepo = repo
	m.metricsMu.Unlock()
}

// SetStatsEvaluateHook sets an asynchronous listener called on each fresh stats report (for alerts/quotas).
func (m *Manager) SetStatsEvaluateHook(fn func(server *model.Server, stats *model.ProbeStats)) {
	m.mu.Lock()
	m.onStatsEvaluated = fn
	m.mu.Unlock()
}

// SetStatusChangeHook sets an asynchronous listener called when a server changes online/offline status.
func (m *Manager) SetStatusChangeHook(fn func(server *model.Server, oldStatus, newStatus model.ServerStatus)) {
	m.mu.Lock()
	m.onStatusChange = fn
	m.mu.Unlock()
}

// SetProxyTrafficHook sets an asynchronous listener called when proxy traffic delta is recorded.
func (m *Manager) SetProxyTrafficHook(fn func(serverID string, deltaBytes uint64)) {
	m.mu.Lock()
	m.onProxyTrafficDelta = fn
	m.mu.Unlock()
}

// SetUserProxyTrafficHook sets an asynchronous listener called when per-user proxy traffic delta is recorded.
func (m *Manager) SetUserProxyTrafficHook(fn func(serverID string, deltas map[string]uint64)) {
	m.mu.Lock()
	m.onUserProxyTrafficDelta = fn
	m.mu.Unlock()
}

// Start begins the background probe polling loop and periodic traffic flush
func (m *Manager) Start(ctx context.Context) {
	ticker := time.NewTicker(m.interval)
	flushTicker := time.NewTicker(30 * time.Second)
	go func() {
		defer ticker.Stop()
		defer flushTicker.Stop()
		// Initial run
		m.pollAll()
		for {
			select {
			case <-ctx.Done():
				_ = m.FlushTraffic()
				return
			case <-m.stopChan:
				_ = m.FlushTraffic()
				return
			case <-ticker.C:
				m.pollAll()
			case <-flushTicker.C:
				_ = m.FlushTraffic()
			}
		}
	}()
}

func (m *Manager) Stop() {
	m.stopOnce.Do(func() {
		_ = m.FlushTraffic()
		close(m.stopChan)
	})
}

func (m *Manager) pollAll() {
	servers, err := m.serverRepo.List()
	if err != nil {
		return
	}

	var wg sync.WaitGroup
	for _, s := range servers {
		wg.Add(1)
		go func(srv *model.Server) {
			defer wg.Done()
			m.pollServer(srv)
		}(s)
	}
	wg.Wait()
}

func (m *Manager) pollServer(server *model.Server) {
	// If server is managed via C/S Agent or has no SSH credential
	if server.AuthType == model.AuthTypeAgent || len(server.SSHCredentialEncrypted) == 0 {
		m.mu.RLock()
		stats := m.statsMap[server.ID]
		lastReport, hasReport := m.lastReportedMap[server.ID]
		m.mu.RUnlock()

		// Heartbeat timeout check using authoritative server receipt time
		timeout := agentTimeoutForServer(server)
		isDead := false
		if !hasReport || stats == nil {
			if server.Status == model.ServerStatusOnline {
				isDead = true
			}
		} else if time.Since(lastReport) > timeout {
			isDead = true
		}

		if isDead {
			if server.Status != model.ServerStatusOffline {
				oldStatus := server.Status
				server.Status = model.ServerStatusOffline
				server.PingLatencyMs = -1
				if stats != nil {
					m.mu.Lock()
					if cur := m.statsMap[server.ID]; cur != nil {
						cur.SSHReachable = false
					}
					m.mu.Unlock()
				}
				_ = m.serverRepo.UpdateStatus(server.ID, model.ServerStatusOffline, -1)
				node, nodes := m.nodesWithServiceState(server.ID, nil)
				m.mu.RLock()
				hook := m.onStatusChange
				if t, ok := m.lastReportedMap[server.ID]; ok && !t.IsZero() {
					ts := t.UTC()
					server.LastReportedAt = &ts
				}
				m.mu.RUnlock()
				if hook != nil {
					go hook(server, oldStatus, model.ServerStatusOffline)
				}
				m.broadcast(&model.ServerWithStats{
					Server: *server,
					Stats:  stats,
					Node:   node,
					Nodes:  nodes,
				})
			}
		}
		return
	}

	// If server recently reported via Agent, skip SSH poll
	m.mu.RLock()
	cachedStats := m.statsMap[server.ID]
	lastReport, hasReport := m.lastReportedMap[server.ID]
	lastSSHPoll := m.lastSSHPollMap[server.ID]
	m.mu.RUnlock()
	if cachedStats != nil && hasReport && time.Since(lastReport) < agentTimeoutForServer(server) {
		return
	}
	if cachedStats != nil && !lastSSHPoll.IsZero() && time.Since(lastSSHPoll) < sshPollInterval {
		return
	}
	m.mu.Lock()
	m.lastSSHPollMap[server.ID] = time.Now()
	m.mu.Unlock()

	rawCred, err := m.crypto.DecryptString(server.SSHCredentialEncrypted)
	if err != nil {
		return
	}

	stats, err := m.collector.Collect(server, rawCred)
	newStatus := model.ServerStatusOnline
	now := time.Now().UTC()
	if err != nil || !stats.SSHReachable {
		newStatus = model.ServerStatusOffline
	} else {
		m.mu.Lock()
		m.lastReportedMap[server.ID] = now
		m.mu.Unlock()
		server.LastReportedAt = &now
		m.recordTrafficDelta(server, stats)
		m.recordMetricSample(server.ID, stats, now)
	}

	// Update in-memory cache
	m.mu.Lock()
	m.statsMap[server.ID] = stats
	m.mu.Unlock()

	// 仅当状态改变时才写入 SQLite，避免高频轮询引起频繁刷盘
	if server.Status != newStatus {
		oldStatus := server.Status
		_ = m.serverRepo.UpdateStatus(server.ID, newStatus, stats.PingLatencyMs)
		server.Status = newStatus
		m.mu.RLock()
		hook := m.onStatusChange
		m.mu.RUnlock()
		if hook != nil {
			go hook(server, oldStatus, newStatus)
		}
	}
	server.PingLatencyMs = stats.PingLatencyMs

	// Report every protocol instance, with service state from its own core.
	node, nodes := m.nodesWithServiceState(server.ID, stats)
	sws := &model.ServerWithStats{Server: *server, Stats: stats, Node: node, Nodes: nodes}

	// Broadcast to WebSocket listeners
	m.broadcast(sws)

	m.mu.RLock()
	evalHook := m.onStatsEvaluated
	m.mu.RUnlock()
	if evalHook != nil && stats != nil && stats.SSHReachable {
		srvCopy := *server
		statsCopy := *stats
		go evalHook(&srvCopy, &statsCopy)
	}
}

func normalizeAggregateDiskStats(stats *model.ProbeStats) {
	if stats == nil || len(stats.DiskPartitions) <= 1 {
		return
	}

	isHelperMount := func(mount string) bool {
		switch mount {
		case "/System/Volumes/VM",
			"/System/Volumes/Preboot",
			"/System/Volumes/Update",
			"/System/Volumes/xarts",
			"/System/Volumes/iSCPreboot",
			"/System/Volumes/Hardware",
			"/System/Volumes/Recovery",
			"/private/var/vm",
			"/dev":
			return true
		}
		return strings.HasPrefix(mount, "/System/Volumes/Update/")
	}

	apfsContainerKey := func(dev string) string {
		if !strings.HasPrefix(dev, "/dev/disk") {
			return dev
		}
		rest := strings.TrimPrefix(dev, "/dev/disk")
		if idx := strings.IndexByte(rest, 's'); idx > 0 {
			return "/dev/disk" + rest[:idx]
		}
		return dev
	}

	type dedupeItem struct {
		prio int
		part model.DiskPartitionInfo
	}
	byKey := make(map[string]dedupeItem, len(stats.DiskPartitions))
	var order []string

	for _, p := range stats.DiskPartitions {
		if p.Total == 0 || isHelperMount(p.MountPoint) {
			continue
		}
		isAPFS := strings.EqualFold(p.FSType, "apfs")
		isZFS := strings.EqualFold(p.FSType, "zfs")
		var key string
		prio := 1
		switch {
		case isAPFS && p.Device != "":
			key = "apfs:" + apfsContainerKey(p.Device)
			if p.MountPoint == "/System/Volumes/Data" {
				prio = 0
			} else if p.MountPoint != "/" {
				prio = 2
			}
		case isZFS && p.Device != "":
			key = "zfs:" + strings.SplitN(p.Device, "/", 2)[0]
		case p.Device != "":
			key = "dev:" + p.Device
			if p.MountPoint == "/" {
				prio = 0
			}
		default:
			key = "mnt:" + p.MountPoint
		}

		if existing, ok := byKey[key]; ok {
			if prio < existing.prio {
				byKey[key] = dedupeItem{prio: prio, part: p}
			}
			continue
		}
		byKey[key] = dedupeItem{prio: prio, part: p}
		order = append(order, key)
	}

	var sumTotal, sumUsed uint64
	for _, k := range order {
		p := byKey[k].part
		sumTotal += p.Total
		sumUsed += p.Used
	}
	if sumTotal > stats.DiskTotal {
		stats.DiskTotal = sumTotal
		stats.DiskUsed = sumUsed
		stats.DiskPercent = float64(sumUsed) / float64(sumTotal) * 100.0
	}
}

// UpdateAgentStats records metric reports directly from a C/S agent
func (m *Manager) UpdateAgentStats(server *model.Server, stats *model.ProbeStats) {
	now := time.Now().UTC()
	// Always normalize stats.Timestamp to server authoritative receipt time.
	// This prevents client VPS clock skew/drift (e.g. unsynced NTP or timezone errors)
	// from causing false offline detections.
	if stats != nil {
		stats.Timestamp = now
		stats.SSHReachable = true
		normalizeAggregateDiskStats(stats)
		m.recordTrafficDelta(server, stats)
		m.recordMetricSample(server.ID, stats, now)
	}

	m.mu.Lock()
	if stats != nil {
		if prev := m.statsMap[server.ID]; prev != nil {
			if stats.OS == "" {
				stats.OS = prev.OS
			}
			if stats.Kernel == "" {
				stats.Kernel = prev.Kernel
			}
			if stats.Arch == "" {
				stats.Arch = prev.Arch
			}
			if stats.CPUModel == "" {
				stats.CPUModel = prev.CPUModel
			}
			if stats.CPUCores == 0 {
				stats.CPUCores = prev.CPUCores
			}
			if stats.AgentVersion == "" && prev.AgentVersion != "" {
				stats.AgentVersion = prev.AgentVersion
			}
		}
	}
	m.statsMap[server.ID] = stats
	m.lastReportedMap[server.ID] = now
	m.mu.Unlock()

	// 纯内存维护状态与最后上报时间，避免每次心跳都写入 SQLite 导致磁盘 I/O 暴增
	if stats != nil {
		server.PingLatencyMs = stats.PingLatencyMs
	}
	server.LastReportedAt = &now

	// 仅当节点从非在线状态（如刚注册、离线恢复）变更为在线时，才向 SQLite 写一次状态，平稳心跳期间不写 DB
	if server.Status != model.ServerStatusOnline {
		oldStatus := server.Status
		var pingMs int64
		if stats != nil {
			pingMs = stats.PingLatencyMs
		}
		_ = m.serverRepo.UpdateStatus(server.ID, model.ServerStatusOnline, pingMs)
		server.Status = model.ServerStatusOnline
		m.mu.RLock()
		hook := m.onStatusChange
		m.mu.RUnlock()
		if hook != nil {
			go hook(server, oldStatus, model.ServerStatusOnline)
		}
	}

	node, nodes := m.nodesWithServiceState(server.ID, stats)
	sws := &model.ServerWithStats{Server: *server, Stats: stats, Node: node, Nodes: nodes}

	// Broadcast to WebSocket listeners
	m.broadcast(sws)

	m.mu.RLock()
	evalHook := m.onStatsEvaluated
	m.mu.RUnlock()
	if evalHook != nil && stats != nil {
		srvCopy := *server
		statsCopy := *stats
		go evalHook(&srvCopy, &statsCopy)
	}
}

func (m *Manager) nodesWithServiceState(serverID string, stats *model.ProbeStats) (*model.XrayNode, []*model.XrayNode) {
	nodes, _ := m.nodeRepo.ListByServerID(serverID)
	if stats != nil && stats.SSHReachable {
		for _, node := range nodes {
			active := stats.XrayActive
			if node.Core == model.ProxyCoreSingBox {
				if stats.SingBoxActive == nil {
					continue
				} // old agents cannot report this core
				active = *stats.SingBoxActive
			}
			if node.IsRunning != active {
				node.IsRunning = active
				_ = m.nodeRepo.Update(node)
			}
		}
	}
	if len(nodes) == 0 {
		return nil, nodes
	}
	return nodes[0], nodes
}

// BroadcastServer broadcasts a server update to all active WebSocket listeners
func (m *Manager) BroadcastServer(server *model.Server) {
	if m == nil || server == nil {
		return
	}
	m.mu.RLock()
	stats := m.statsMap[server.ID]
	lastReport, hasReport := m.lastReportedMap[server.ID]
	m.mu.RUnlock()

	// Synchronize runtime status using authoritative receipt time
	if server.AuthType == model.AuthTypeAgent || len(server.SSHCredentialEncrypted) == 0 {
		if !hasReport || stats == nil || time.Since(lastReport) > agentTimeoutForServer(server) {
			server.Status = model.ServerStatusOffline
			server.PingLatencyMs = -1
			if stats != nil {
				stats.SSHReachable = false
			}
		} else {
			server.Status = model.ServerStatusOnline
			server.PingLatencyMs = stats.PingLatencyMs
			t := lastReport.UTC()
			server.LastReportedAt = &t
		}
	} else {
		if stats != nil && !stats.SSHReachable {
			server.Status = model.ServerStatusOffline
			server.PingLatencyMs = -1
		}
	}

	node, nodes := m.nodesWithServiceState(server.ID, stats)
	sws := &model.ServerWithStats{Server: *server, Stats: stats, Node: node, Nodes: nodes}
	m.broadcast(sws)
}

func (m *Manager) broadcast(sws *model.ServerWithStats) {
	m.listenerMu.RLock()
	defer m.listenerMu.RUnlock()
	for ch := range m.listeners {
		select {
		case ch <- sws:
		default:
		}
	}
}

// Subscribe registers a new listener channel for real-time metric pushes
func (m *Manager) Subscribe() BroadcastListener {
	ch := make(BroadcastListener, 1024)
	m.listenerMu.Lock()
	m.listeners[ch] = struct{}{}
	m.listenerMu.Unlock()
	return ch
}

// Unsubscribe removes a listener channel
func (m *Manager) Unsubscribe(ch BroadcastListener) {
	m.listenerMu.Lock()
	delete(m.listeners, ch)
	close(ch)
	m.listenerMu.Unlock()
}

// GetStats returns a shallow copy of cached ProbeStats for a specific server.
func (m *Manager) GetStats(serverID string) *model.ProbeStats {
	m.mu.RLock()
	defer m.mu.RUnlock()
	src := m.statsMap[serverID]
	if src == nil {
		return nil
	}
	cp := *src
	return &cp
}

// UpdateDiskStats atomically updates cached disk metrics for a server after cleanup.
func (m *Manager) UpdateDiskStats(serverID string, used, total uint64, percent float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if stats := m.statsMap[serverID]; stats != nil {
		stats.DiskUsed = used
		stats.DiskTotal = total
		stats.DiskPercent = percent
	}
}

// ForgetServer drops the cached metrics for a server so a removed host does not
// keep occupying memory or resurface in derived views.
func (m *Manager) ForgetServer(serverID string) {
	m.mu.Lock()
	delete(m.statsMap, serverID)
	delete(m.lastReportedMap, serverID)
	delete(m.lastSSHPollMap, serverID)
	m.mu.Unlock()

	m.trafficMu.Lock()
	delete(m.lastRawStats, serverID)
	delete(m.serverMonthTraffic, serverID)
	m.trafficMu.Unlock()

	m.metricsMu.Lock()
	delete(m.lastMetricSampleAt, serverID)
	m.metricsMu.Unlock()
}

// getServerCycleTrafficLocked 获取或初始化指定服务器在当前计费周期中的累计流量缓存（调用方需持有 trafficMu）
func (m *Manager) getServerCycleTrafficLocked(server *model.Server, now time.Time) (uint64, uint64) {
	if m.serverMonthTraffic == nil {
		m.serverMonthTraffic = make(map[string]*serverMonthCache)
	}
	startDate, endDate, cycleKey := model.TrafficCycleWindow(server.TrafficResetDay, now)
	cache, ok := m.serverMonthTraffic[server.ID]
	if ok && cache != nil && cache.cycleKey == cycleKey {
		return cache.sent, cache.recv
	}

	var sent, recv uint64
	if m.trafficRepo != nil {
		dbSent, dbRecv, err := m.trafficRepo.GetServerTrafficBetween(server.ID, startDate, endDate)
		if err == nil {
			sent = dbSent
			recv = dbRecv
		}
	}
	for _, d := range m.pendingDeltas {
		if d.ServerID == server.ID && d.Date >= startDate && d.Date <= endDate {
			sent += d.Sent
			recv += d.Recv
		}
	}

	m.serverMonthTraffic[server.ID] = &serverMonthCache{
		cycleKey: cycleKey,
		sent:     sent,
		recv:     recv,
	}
	return sent, recv
}

// GetServerMonthTraffic 获取指定服务器当前计费周期的出入站累计流量
func (m *Manager) GetServerMonthTraffic(serverID string) (sent, recv uint64) {
	var resetDay int
	if m.serverRepo != nil {
		if srv, err := m.serverRepo.GetByID(serverID); err == nil && srv != nil {
			resetDay = srv.TrafficResetDay
		}
	}
	m.trafficMu.Lock()
	defer m.trafficMu.Unlock()
	return m.getServerCycleTrafficLocked(&model.Server{ID: serverID, TrafficResetDay: resetDay}, time.Now())
}

// recordTrafficDelta 纯内存累加自然日流量增量，平稳运行期间完全不产生 SQLite I/O。
func (m *Manager) recordTrafficDelta(server *model.Server, stats *model.ProbeStats) {
	if server == nil || stats == nil {
		return
	}
	serverID := server.ID
	curSent := stats.NetTotalSent
	curRecv := stats.NetTotalRecv
	curUptime := stats.UptimeSeconds
	curProxySent := stats.ProxyTotalSent
	curProxyRecv := stats.ProxyTotalRecv
	proxyActive := curProxySent > 0 || curProxyRecv > 0

	nowLocal := time.Now()
	today := nowLocal.Format("2006-01-02")

	m.trafficMu.Lock()

	// 确保单机当前周期累计流量缓存就绪
	m.getServerCycleTrafficLocked(server, nowLocal)

	prev, exists := m.lastRawStats[serverID]
	if !exists || !prev.init {
		// 建立该服务器的首次观测基线，避免把系统历史上累积的几百GB当成单次增量误计
		m.lastRawStats[serverID] = rawNetStats{
			sent:      curSent,
			recv:      curRecv,
			proxySent: curProxySent,
			proxyRecv: curProxyRecv,
			uptime:    curUptime,
			init:      true,
			proxyInit: proxyActive,
			userProxy: cloneUserProxy(stats.UserProxyTraffic),
		}
		if cache := m.serverMonthTraffic[serverID]; cache != nil {
			stats.MonthTotalSent = cache.sent
			stats.MonthTotalRecv = cache.recv
			stats.TrafficUsedBytes = model.ComputeEffectiveTraffic(cache.sent, cache.recv, server.TrafficCalcMode)
			stats.MonthProxyTotalSent = cache.proxySent
			stats.MonthProxyTotalRecv = cache.proxyRecv
		}
		m.trafficMu.Unlock()
		return
	}

	// 检查是否发生系统重启：
	// 真实重启时 uptime 归零重新计时。若未重启（uptime 持续增加），
	// 则计数器减少是由于虚拟网卡销毁、网络命名空间注销或采样丢包，严禁当作重启全量累加！
	isReboot := false
	if prev.uptime > 0 && curUptime > 0 {
		if curUptime+5 < prev.uptime || (prev.uptime > 60 && curUptime < 30) {
			isReboot = true
		}
	} else if curSent < prev.sent && prev.uptime == 0 && curUptime == 0 {
		// 兼容未 mock uptime 的测试场景
		isReboot = true
	}

	var dSent, dRecv uint64
	if curSent >= prev.sent {
		dSent = curSent - prev.sent
	} else if isReboot {
		// 确实重启了，网卡计数器归零重新累加，当前值即为重启后的新增流量
		dSent = curSent
	} else {
		// 未重启但计数器读数减少：增量置 0，平滑同步新基准，杜绝虚增数十GB
		dSent = 0
	}

	if curRecv >= prev.recv {
		dRecv = curRecv - prev.recv
	} else if isReboot {
		dRecv = curRecv
	} else {
		dRecv = 0
	}

	// 代理核心增量计算
	var dProxySent, dProxyRecv uint64
	proxyInit := prev.proxyInit
	if proxyActive {
		if !prev.proxyInit {
			// 首次捕获代理核心流量，建立代理基线
			proxyInit = true
		} else {
			if curProxySent >= prev.proxySent {
				dProxySent = curProxySent - prev.proxySent
			} else {
				// 核心重启
				dProxySent = curProxySent
			}
			if curProxyRecv >= prev.proxyRecv {
				dProxyRecv = curProxyRecv - prev.proxyRecv
			} else {
				dProxyRecv = curProxyRecv
			}
		}
	}

	var dProxyTotal uint64
	if dProxySent > 0 || dProxyRecv > 0 {
		dProxyTotal = dProxySent + dProxyRecv
	} else if !proxyActive && (stats.XrayActive || (stats.SingBoxActive != nil && *stats.SingBoxActive)) {
		// 回退兼容：代理核心运行中但尚未暴露 Stats API 时，以网卡物理增量作为代理流量
		dProxyTotal = dSent + dRecv
	}

	// 计算细粒度各订阅用户的代理流量增量 (多输出订阅独立计量)
	dUserDeltas := make(map[string]uint64)
	if len(stats.UserProxyTraffic) > 0 {
		for outID, curTraffic := range stats.UserProxyTraffic {
			prevTraffic, hasPrev := prev.userProxy[outID]
			if !hasPrev {
				// 首次观测到该输出订阅流量，建立基准，增量计 0
				continue
			}
			if curTraffic >= prevTraffic {
				delta := curTraffic - prevTraffic
				if delta > 0 {
					dUserDeltas[outID] = delta
				}
			} else if isReboot {
				dUserDeltas[outID] = curTraffic
			}
		}
	}

	m.lastRawStats[serverID] = rawNetStats{
		sent:      curSent,
		recv:      curRecv,
		proxySent: curProxySent,
		proxyRecv: curProxyRecv,
		uptime:    curUptime,
		init:      true,
		proxyInit: proxyInit,
		userProxy: cloneUserProxy(stats.UserProxyTraffic),
	}

	if dSent > 0 || dRecv > 0 {
		key := serverID + ":" + today
		delta, ok := m.pendingDeltas[key]
		if !ok {
			delta = &model.DailyTrafficDelta{
				ServerID: serverID,
				Date:     today,
			}
			m.pendingDeltas[key] = delta
		}
		delta.Sent += dSent
		delta.Recv += dRecv

		if cache := m.serverMonthTraffic[serverID]; cache != nil {
			cache.sent += dSent
			cache.recv += dRecv
		}
	}

	if cache := m.serverMonthTraffic[serverID]; cache != nil {
		if dProxySent > 0 || dProxyRecv > 0 {
			cache.proxySent += dProxySent
			cache.proxyRecv += dProxyRecv
		} else if !proxyActive && dProxyTotal > 0 {
			cache.proxySent += dSent
			cache.proxyRecv += dRecv
		}
		stats.MonthTotalSent = cache.sent
		stats.MonthTotalRecv = cache.recv
		stats.TrafficUsedBytes = model.ComputeEffectiveTraffic(cache.sent, cache.recv, server.TrafficCalcMode)
		stats.MonthProxyTotalSent = cache.proxySent
		stats.MonthProxyTotalRecv = cache.proxyRecv
	}
	m.trafficMu.Unlock()

	// 异步触发细粒度用户代理流量增量 Hook（精确扣除对应订阅输出流量）；
	// 若无细粒度指标则回退至整机代理增量 Hook (广播兼容)
	if len(dUserDeltas) > 0 {
		m.mu.RLock()
		userHook := m.onUserProxyTrafficDelta
		m.mu.RUnlock()
		if userHook != nil {
			go userHook(serverID, dUserDeltas)
		}
	} else if dProxyTotal > 0 {
		m.mu.RLock()
		hook := m.onProxyTrafficDelta
		m.mu.RUnlock()
		if hook != nil {
			go hook(serverID, dProxyTotal)
		}
	}
}

func cloneUserProxy(m map[string]uint64) map[string]uint64 {
	if m == nil {
		return nil
	}
	cp := make(map[string]uint64, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}

const metricSampleInterval = 30 * time.Second

func (m *Manager) recordMetricSample(serverID string, stats *model.ProbeStats, now time.Time) {
	if stats == nil || serverID == "" {
		return
	}
	m.metricsMu.Lock()
	defer m.metricsMu.Unlock()
	if m.metricsRepo == nil {
		return
	}
	if last, ok := m.lastMetricSampleAt[serverID]; ok && now.Sub(last) < metricSampleInterval {
		return
	}
	m.lastMetricSampleAt[serverID] = now

	var gpuUsage, gpuMemPct float64
	if len(stats.GPUs) > 0 {
		for _, g := range stats.GPUs {
			gpuUsage += g.Usage
			gpuMemPct += g.MemPercent
		}
		gpuUsage /= float64(len(stats.GPUs))
		gpuMemPct /= float64(len(stats.GPUs))
	}
	var cpuTemp float64
	for _, t := range stats.Temperatures {
		if t.Temperature > cpuTemp {
			cpuTemp = t.Temperature
		}
	}

	m.pendingMetrics = append(m.pendingMetrics, &model.MetricSample{
		ServerID:         serverID,
		Timestamp:        now.Unix(),
		CPUPercent:       stats.CPUPercent,
		MemPercent:       stats.MemPercent,
		DiskPercent:      stats.DiskPercent,
		Load1:            stats.Load1,
		NetUploadSpeed:   stats.NetUploadSpeed,
		NetDownloadSpeed: stats.NetDownloadSpeed,
		TCPConnCount:     stats.TCPConnCount,
		PingLatencyMs:    stats.PingLatencyMs,
		GPUUsage:         gpuUsage,
		GPUMemPercent:    gpuMemPct,
		CPUTemp:          cpuTemp,
	})
}

// FlushTraffic 将内存中所有待落盘的自然日流量增量与时序监控样本批量写入 SQLite。
func (m *Manager) FlushTraffic() error {
	m.trafficMu.Lock()
	repo := m.trafficRepo
	var batch []*model.DailyTrafficDelta
	if repo != nil && len(m.pendingDeltas) > 0 {
		batch = make([]*model.DailyTrafficDelta, 0, len(m.pendingDeltas))
		for _, d := range m.pendingDeltas {
			batch = append(batch, d)
		}
		m.pendingDeltas = make(map[string]*model.DailyTrafficDelta)
	}
	m.trafficMu.Unlock()

	var firstErr error
	if repo != nil && len(batch) > 0 {
		firstErr = repo.RecordDeltas(batch)
	}

	m.metricsMu.Lock()
	mRepo := m.metricsRepo
	var mBatch []*model.MetricSample
	shouldPrune := false
	if mRepo != nil {
		if len(m.pendingMetrics) > 0 {
			mBatch = m.pendingMetrics
			m.pendingMetrics = nil
		}
		if m.lastPruneAt.IsZero() || time.Since(m.lastPruneAt) >= 6*time.Hour {
			m.lastPruneAt = time.Now()
			shouldPrune = true
		}
	}
	m.metricsMu.Unlock()

	if mRepo != nil && len(mBatch) > 0 {
		if err := mRepo.InsertBatch(mBatch); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if mRepo != nil && shouldPrune {
		_ = mRepo.PruneOlderThan(time.Now().Add(-31 * 24 * time.Hour).Unix())
	}

	return firstErr
}

// GetCurrentMonthTraffic 计算当前自然月全集群实际总出站与入站流量（合并 SQLite 历史与内存未落盘增量）。
func (m *Manager) GetCurrentMonthTraffic() (sent, recv uint64) {
	m.trafficMu.Lock()
	defer m.trafficMu.Unlock()

	currentMonth := time.Now().Format("2006-01")
	repo := m.trafficRepo

	// 如果有未落盘的数据且有 repo，先批量写入 SQLite，确保读写串行、零双算风险
	if repo != nil && len(m.pendingDeltas) > 0 {
		batch := make([]*model.DailyTrafficDelta, 0, len(m.pendingDeltas))
		for _, d := range m.pendingDeltas {
			batch = append(batch, d)
		}
		m.pendingDeltas = make(map[string]*model.DailyTrafficDelta)
		_ = repo.RecordDeltas(batch)
	}

	if repo != nil {
		dbSent, dbRecv, err := repo.GetMonthTraffic(currentMonth)
		if err == nil {
			sent = dbSent
			recv = dbRecv
		}
	} else {
		// repo 为空（纯内存/单元测试模式）
		for _, d := range m.pendingDeltas {
			if strings.HasPrefix(d.Date, currentMonth) {
				sent += d.Sent
				recv += d.Recv
			}
		}
	}

	return sent, recv
}

// GetAllServersWithStats returns all servers along with their latest stats and nodes
func (m *Manager) GetAllServersWithStats() ([]*model.ServerWithStats, error) {
	servers, err := m.serverRepo.List()
	if err != nil {
		return nil, err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	// 空列表必须是 [] 而非 null：前端拿到 null 后遍历即崩
	result := []*model.ServerWithStats{}
	// 一次性取出全部节点，避免对每个 server 各查一次（N+1）
	nodesByServer, err := m.nodeRepo.NodeListsByServerID()
	if err != nil {
		return nil, err
	}

	for _, s := range servers {
		var stats *model.ProbeStats
		if rawStats := m.statsMap[s.ID]; rawStats != nil {
			cp := *rawStats
			stats = &cp
		}
		lastReport, hasReport := m.lastReportedMap[s.ID]
		// Synchronize runtime status for agent-managed servers using authoritative server receipt time
		if s.AuthType == model.AuthTypeAgent || len(s.SSHCredentialEncrypted) == 0 {
			if !hasReport || stats == nil || time.Since(lastReport) > agentTimeoutForServer(s) {
				s.Status = model.ServerStatusOffline
				s.PingLatencyMs = -1
				if stats != nil {
					stats.SSHReachable = false
				}
			} else {
				s.Status = model.ServerStatusOnline
				s.PingLatencyMs = stats.PingLatencyMs
				t := lastReport.UTC()
				s.LastReportedAt = &t
			}
		} else {
			if stats != nil && !stats.SSHReachable {
				s.Status = model.ServerStatusOffline
				s.PingLatencyMs = -1
			}
		}
		nodes := nodesByServer[s.ID]
		var primary *model.XrayNode
		if len(nodes) > 0 {
			primary = nodes[0]
		}
		if stats != nil {
			if stats.MonthTotalSent == 0 && stats.MonthTotalRecv == 0 {
				m.trafficMu.Lock()
				stats.MonthTotalSent, stats.MonthTotalRecv = m.getServerCycleTrafficLocked(s, time.Now())
				m.trafficMu.Unlock()
			}
			stats.TrafficUsedBytes = model.ComputeEffectiveTraffic(stats.MonthTotalSent, stats.MonthTotalRecv, s.TrafficCalcMode)
		}
		result = append(result, &model.ServerWithStats{
			Server: *s,
			Stats:  stats,
			Node:   primary,
			Nodes:  nodes,
		})
	}
	return result, nil
}

// InvalidateTrafficCache clears cached cycle traffic for a server so quota/reset-day edits take effect immediately.
func (m *Manager) InvalidateTrafficCache(serverID string) {
	m.trafficMu.Lock()
	delete(m.serverMonthTraffic, serverID)
	m.trafficMu.Unlock()
}

// GetGlobalOverview calculates aggregate summary across all servers
func (m *Manager) GetGlobalOverview() (*model.GlobalOverview, error) {
	swsList, err := m.GetAllServersWithStats()
	if err != nil {
		return nil, err
	}

	overview := &model.GlobalOverview{
		TotalServers: len(swsList),
		Timestamp:    time.Now().Unix(),
	}

	now := time.Now()
	for _, item := range swsList {
		if item.Server.ExpiresAt != nil && !item.Server.ExpiresAt.IsZero() {
			if days, ok := model.DaysUntilExpiry(item.Server.ExpiresAt, now); ok {
				if days < 0 {
					overview.ExpiredServers++
				} else if days <= 7 {
					overview.ExpiringServers++
				}
			}
		}

		isOnline := false
		if item.Server.AuthType == model.AuthTypeAgent || len(item.Server.SSHCredentialEncrypted) == 0 {
			isOnline = item.Server.Status == model.ServerStatusOnline
		} else {
			if (item.Stats != nil && item.Stats.SSHReachable) || item.Server.Status == model.ServerStatusOnline {
				isOnline = true
			}
		}

		if isOnline {
			overview.OnlineServers++
			if item.Stats != nil {
				overview.TotalUploadSpeed += item.Stats.NetUploadSpeed
				overview.TotalDownSpeed += item.Stats.NetDownloadSpeed
			}
		}
		for _, node := range item.Nodes {
			overview.TotalXrayNodes++
			if isOnline && node.IsRunning {
				overview.ActiveXrayNodes++
			}
		}
	}

	// 首页展示当月自然月实际累计流量（以自然日为单位统计）
	monthSent, monthRecv := m.GetCurrentMonthTraffic()
	overview.TotalSent = monthSent
	overview.TotalRecv = monthRecv

	return overview, nil
}

func agentTimeoutForServer(server *model.Server) time.Duration {
	if server != nil && server.StealthReport {
		intervalSec := model.NormalizeStealthIntervalSec(server.StealthIntervalSec)
		t := 3*time.Duration(intervalSec)*time.Second + 30*time.Second
		if t < 3*time.Minute {
			t = 3 * time.Minute
		}
		return t
	}
	return agentHeartbeatTimeout
}

// TouchAgentLiveness refreshes lastReportedMap when a silent/stealth agent sends a WS keepalive ping,
// preventing false offline transitions while metric reporting is suppressed due to high TCP connection counts.
func (m *Manager) TouchAgentLiveness(serverID string) {
	if m == nil || serverID == "" {
		return
	}
	m.mu.Lock()
	if m.statsMap[serverID] != nil {
		m.lastReportedMap[serverID] = time.Now()
	}
	m.mu.Unlock()
}
