package probe

import (
	"context"
	"sync"
	"time"

	"qy-xray/internal/config"
	"qy-xray/internal/model"
	"qy-xray/internal/store"
)

type BroadcastListener chan *model.ServerWithStats

// Manager periodically probes all servers and maintains in-memory real-time metrics
type Manager struct {
	mu           sync.RWMutex
	collector    *Collector
	serverRepo   *store.ServerRepository
	nodeRepo     *store.NodeRepository
	crypto       *config.CryptoService
	interval     time.Duration
	statsMap     map[string]*model.ProbeStats // serverID -> ProbeStats
	listeners    map[BroadcastListener]struct{}
	listenerMu   sync.RWMutex
	stopChan     chan struct{}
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
		collector:    NewCollector(),
		serverRepo:   serverRepo,
		nodeRepo:     nodeRepo,
		crypto:       crypto,
		interval:     interval,
		statsMap:     make(map[string]*model.ProbeStats),
		listeners:    make(map[BroadcastListener]struct{}),
		stopChan:     make(chan struct{}),
	}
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
	rawCred, err := m.crypto.DecryptString(server.SSHCredentialEncrypted)
	if err != nil {
		return
	}

	stats, err := m.collector.Collect(server, rawCred)
	newStatus := model.ServerStatusOnline
	if err != nil || !stats.SSHReachable {
		newStatus = model.ServerStatusOffline
	}

	// Update in-memory cache
	m.mu.Lock()
	m.statsMap[server.ID] = stats
	m.mu.Unlock()

	// Update DB latency & status
	_ = m.serverRepo.UpdateStatus(server.ID, newStatus, stats.PingLatencyMs)

	// Fetch node info
	node, _ := m.nodeRepo.GetByServerID(server.ID)
	if node != nil && stats.SSHReachable {
		if node.IsRunning != stats.XrayActive {
			node.IsRunning = stats.XrayActive
			_ = m.nodeRepo.Update(node)
		}
	}

	sws := &model.ServerWithStats{
		Server: *server,
		Stats:  stats,
		Node:   node,
	}

	// Broadcast to WebSocket listeners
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

// GetAllServersWithStats returns all servers along with their latest stats and nodes
func (m *Manager) GetAllServersWithStats() ([]*model.ServerWithStats, error) {
	servers, err := m.serverRepo.List()
	if err != nil {
		return nil, err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []*model.ServerWithStats
	for _, s := range servers {
		stats := m.statsMap[s.ID]
		node, _ := m.nodeRepo.GetByServerID(s.ID)
		result = append(result, &model.ServerWithStats{
			Server: *s,
			Stats:  stats,
			Node:   node,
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

	for _, item := range swsList {
		if item.Stats != nil && item.Stats.SSHReachable {
			overview.OnlineServers++
			overview.TotalUploadSpeed += item.Stats.NetUploadSpeed
			overview.TotalDownSpeed += item.Stats.NetDownloadSpeed
			overview.TotalSent += item.Stats.NetTotalSent
			overview.TotalRecv += item.Stats.NetTotalRecv
		}
		if item.Node != nil {
			overview.TotalXrayNodes++
			if item.Node.IsRunning {
				overview.ActiveXrayNodes++
			}
		}
	}

	return overview, nil
}
