package probe

import (
	"context"
	"sync"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

type BroadcastListener chan *model.ServerWithStats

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
	listeners       map[BroadcastListener]struct{}
	listenerMu      sync.RWMutex
	stopChan        chan struct{}
	onStatusChange  func(server *model.Server, oldStatus, newStatus model.ServerStatus)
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
		collector:       NewCollector(),
		serverRepo:      serverRepo,
		nodeRepo:        nodeRepo,
		crypto:          crypto,
		interval:        interval,
		statsMap:        make(map[string]*model.ProbeStats),
		lastReportedMap: make(map[string]time.Time),
		listeners:       make(map[BroadcastListener]struct{}),
		stopChan:        make(chan struct{}),
	}
}

// SetStatusChangeHook sets an asynchronous listener called when a server changes online/offline status.
func (m *Manager) SetStatusChangeHook(fn func(server *model.Server, oldStatus, newStatus model.ServerStatus)) {
	m.mu.Lock()
	m.onStatusChange = fn
	m.mu.Unlock()
}

// Start begins the background probe polling loop
func (m *Manager) Start(ctx context.Context) {
	ticker := time.NewTicker(m.interval)
	go func() {
		// Initial run
		m.pollAll()
		for {
			select {
			case <-ctx.Done():
				ticker.Stop()
				return
			case <-m.stopChan:
				ticker.Stop()
				return
			case <-ticker.C:
				m.pollAll()
			}
		}
	}()
}

func (m *Manager) Stop() {
	close(m.stopChan)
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

		// Heartbeat timeout check (15 seconds) using authoritative server receipt time
		isDead := false
		if !hasReport || stats == nil {
			if server.Status == model.ServerStatusOnline {
				isDead = true
			}
		} else if time.Since(lastReport) > 15*time.Second {
			isDead = true
		}

		if isDead {
			if server.Status != model.ServerStatusOffline {
				oldStatus := server.Status
				server.Status = model.ServerStatusOffline
				server.PingLatencyMs = -1
				if stats != nil {
					stats.SSHReachable = false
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

	// If server recently reported via Agent (within 15s), skip SSH poll
	m.mu.RLock()
	cachedStats := m.statsMap[server.ID]
	lastReport, hasReport := m.lastReportedMap[server.ID]
	m.mu.RUnlock()
	if cachedStats != nil && hasReport && time.Since(lastReport) < 15*time.Second {
		return
	}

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
	}

	m.mu.Lock()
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

	// Update detected IPs if available
	if stats != nil && stats.HostName != "" && server.Name == "" {
		server.Name = stats.HostName
	}

	node, nodes := m.nodesWithServiceState(server.ID, stats)
	sws := &model.ServerWithStats{Server: *server, Stats: stats, Node: node, Nodes: nodes}

	// Broadcast to WebSocket listeners
	m.broadcast(sws)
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
	if server == nil {
		return
	}
	m.mu.RLock()
	stats := m.statsMap[server.ID]
	m.mu.RUnlock()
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
	ch := make(BroadcastListener, 50)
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

// GetStats returns cached ProbeStats for a specific server
func (m *Manager) GetStats(serverID string) *model.ProbeStats {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.statsMap[serverID]
}

// ForgetServer drops the cached metrics for a server so a removed host does not
// keep occupying memory or resurface in derived views.
func (m *Manager) ForgetServer(serverID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.statsMap, serverID)
	delete(m.lastReportedMap, serverID)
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
		stats := m.statsMap[s.ID]
		lastReport, hasReport := m.lastReportedMap[s.ID]
		// Synchronize runtime status for agent-managed servers using authoritative server receipt time
		if s.AuthType == model.AuthTypeAgent || len(s.SSHCredentialEncrypted) == 0 {
			if !hasReport || stats == nil || time.Since(lastReport) > 15*time.Second {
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
		result = append(result, &model.ServerWithStats{
			Server: *s,
			Stats:  stats,
			Node:   primary,
			Nodes:  nodes,
		})
	}
	return result, nil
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
				overview.TotalSent += item.Stats.NetTotalSent
				overview.TotalRecv += item.Stats.NetTotalRecv
			}
		}
		for _, node := range item.Nodes {
			overview.TotalXrayNodes++
			if isOnline && node.IsRunning {
				overview.ActiveXrayNodes++
			}
		}
	}

	return overview, nil
}
