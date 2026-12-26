package subscriber

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"qy-dash/internal/geo"
	"qy-dash/internal/model"
)

const (
	geoRenameConcurrency = 8
	// 异步任务使用较长超时，避免受 ip-api.com 0.65 req/s 限流影响导致大批节点未处理
	geoRenameTimeout = 5 * time.Minute
)

// countryDisplayByCode 是 regionCodes 的反向映射：国家码 → 项目既定的地区展示串。
// 仅使用地区词表内国家，确保生成的新名称一定能被 DetectRegionCode 识别、真正打通按国家分区
// （例如 TW 保持无旗帜的「台湾」，与地区词表一致）；词表未收录的国家单独统计，不写覆盖。
var countryDisplayByCode = func() map[string]string {
	out := make(map[string]string, len(regionCodes))
	for display, code := range regionCodes {
		if _, exists := out[code]; !exists {
			out[code] = display
		}
	}
	return out
}()

// RegionDisplayForCountry 返回国家码对应的地区展示串（旗帜 + 中文名）。
// 仅命中项目地区词表；未收录的国家返回空串（由调用方计入 Unlisted 单独统计）。
func RegionDisplayForCountry(countryCode string) string {
	cc := strings.ToUpper(strings.TrimSpace(countryCode))
	if cc == "" {
		return ""
	}
	return countryDisplayByCode[cc]
}

// BuildGeoNodeName 按 IP 归属国家码为节点生成规范名称，保留原名称中的业务信息。
// 格式：「<地区展示串> <原名称>」，例如「🇺🇸美国 45.87.166.251」。
// 地区词表未收录的国家返回空串，避免生成无法按国家分区的名称。
func BuildGeoNodeName(countryCode, originalName string) string {
	display := RegionDisplayForCountry(countryCode)
	if display == "" {
		return ""
	}
	base := strings.TrimSpace(originalName)
	if base == "" {
		return display
	}
	return display + " " + base
}

// GeoRenameSample 记录单条重命名明细，便于前端展示与核对。
type GeoRenameSample struct {
	NodeKey      string `json:"node_key"`
	OriginalName string `json:"original_name"`
	NewName      string `json:"new_name"`
	CountryCode  string `json:"country_code"`
}

// GeoRenameResult 批量按 IP 归属规范命名的统计结果。
type GeoRenameResult struct {
	Scanned       int               `json:"scanned"`
	Renamed       int               `json:"renamed"`
	Skipped       int               `json:"skipped"`        // 名称已含可识别地区
	Unresolved    int               `json:"unresolved"`     // IP 归属无法解析
	Unlisted      int               `json:"unlisted"`       // 归属国家未被地区词表收录
	TimedOut      int               `json:"timed_out"`      // 超时未及处理的节点
	OverrideTotal int               `json:"override_total"` // 当前生效的名称覆盖总数
	Samples       []GeoRenameSample `json:"samples,omitempty"`
}

// geoRenameTaskState 表示异步规范命名任务的状态，供前端轮询。
type geoRenameTaskState struct {
	Running bool             `json:"running"`
	Result  *GeoRenameResult `json:"result,omitempty"`
	Error   string           `json:"error,omitempty"`
}

func (m *Manager) nameOverride(node model.ProxyNode) (string, bool) {
	key := NodeKey(node)
	if key == "" {
		return "", false
	}
	if val, ok := m.nameOverrideMap.Load(key); ok {
		if custom, ok := val.(string); ok && custom != "" {
			return custom, true
		}
	}
	return "", false
}

// loadNameOverrides 从数据库加载名称覆盖到内存映射。
func (m *Manager) loadNameOverrides() {
	if m.sourceRepo == nil {
		return
	}
	overrides, err := m.sourceRepo.GetNodeNameOverrides()
	if err != nil {
		return
	}
	// 清空旧映射后重建，避免残留已删除的覆盖
	m.nameOverrideMap.Range(func(k, _ any) bool {
		m.nameOverrideMap.Delete(k)
		return true
	})
	for key, ov := range overrides {
		if ov.CustomName != "" {
			m.nameOverrideMap.Store(key, ov.CustomName)
		}
	}
}

// RenameNodesByIP 对所有「名称无法识别地区」的节点，按节点 IP 归属批量生成规范名称并写入覆盖表。
// 只处理地区不明（含纯 IP 命名）的节点，已含 🇭🇰香港 / US / 东京 等地区标记的节点保持不动。
// 结果写入独立覆盖表，刷新订阅源不会丢失；订阅渲染缓存随即失效以立即生效。
func (m *Manager) RenameNodesByIP(ctx context.Context) (*GeoRenameResult, error) {
	if m.sourceRepo == nil {
		return nil, fmt.Errorf("订阅源仓库未初始化")
	}
	if !m.geoRenameRunMu.TryLock() {
		return nil, fmt.Errorf("按 IP 规范命名任务正在执行中，请稍后重试")
	}
	defer m.geoRenameRunMu.Unlock()

	runCtx, cancel := context.WithTimeout(ctx, geoRenameTimeout)
	defer cancel()

	// 1. 收集所有启用源（含自建节点）的原始缓存节点，按 NodeKey 去重。
	//    使用原始缓存名而非 annotate 后的名称（避免源前缀干扰地区判定）。
	candidates := make(map[string]model.ProxyNode)
	sources, err := m.sourceRepo.ListEnabled()
	if err != nil {
		return nil, fmt.Errorf("读取订阅源列表失败: %w", err)
	}
	collect := func(list []model.ProxyNode) {
		for _, n := range list {
			if n.IsTrafficInfo || nodeRequiresFronting(n) {
				continue
			}
			key := NodeKey(n)
			if key == "" {
				continue
			}
			if _, exists := candidates[key]; !exists {
				candidates[key] = n
			}
		}
	}
	for _, s := range sources {
		nodes, err := m.sourceRepo.GetSourceNodes(s.ID)
		if err == nil {
			collect(nodes)
		}
	}
	// 自建节点缓存与 GetAllNodes 保持一致：检查启用状态，缓存为空时回退 loadBuiltinNodes
	if builtinSrc, _ := m.sourceRepo.GetByID("builtin_xray"); builtinSrc == nil || builtinSrc.Enabled {
		builtinNodes, err := m.sourceRepo.GetSourceNodes("builtin_xray")
		if (err != nil || len(builtinNodes) == 0) && m.nodeRepo != nil {
			if b, bErr := m.loadBuiltinNodes(); bErr == nil && len(b) > 0 {
				builtinNodes = b
			}
		}
		collect(builtinNodes)
	}

	res := &GeoRenameResult{
		Scanned: len(candidates),
		Samples: []GeoRenameSample{},
	}

	// 2. 过滤出名称无法识别地区的节点
	var toResolve []model.ProxyNode
	for _, n := range candidates {
		if DetectRegionCode(n.Name) != "" {
			res.Skipped++
			continue
		}
		toResolve = append(toResolve, n)
	}
	if len(toResolve) == 0 {
		res.OverrideTotal = m.countNameOverrides()
		return res, nil
	}

	// 3. 并发查询 IP 归属（ResolveIPCountry 自带缓存，限流并发以避免压垮公开地理库）
	type resolved struct {
		node model.ProxyNode
		cc   string
	}
	resolvedCh := make(chan resolved, len(toResolve))
	jobs := make(chan model.ProxyNode, len(toResolve))
	for _, n := range toResolve {
		jobs <- n
	}
	close(jobs)

	var timedOut atomic.Int64
	var wg sync.WaitGroup
	workers := geoRenameConcurrency
	if len(toResolve) < workers {
		workers = len(toResolve)
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range jobs {
				// 超时后仍消费剩余 jobs 并逐条计数，保证统计口径完整、不静默丢弃
				if runCtx.Err() != nil {
					timedOut.Add(1)
					continue
				}
				cc := ResolveIPCountry(runCtx, n.Host)
				resolvedCh <- resolved{node: n, cc: cc}
			}
		}()
	}
	wg.Wait()
	close(resolvedCh)
	res.TimedOut = int(timedOut.Load())

	// 4. 生成覆盖记录并批量落库
	var overrides []model.NodeNameOverride
	for r := range resolvedCh {
		cc := strings.ToUpper(strings.TrimSpace(r.cc))
		if !geo.IsValidCountryCode(cc) {
			res.Unresolved++
			continue
		}
		if RegionDisplayForCountry(cc) == "" {
			res.Unlisted++
			continue
		}
		newName := BuildGeoNodeName(cc, r.node.Name)
		key := NodeKey(r.node)
		overrides = append(overrides, model.NodeNameOverride{
			NodeKey:      key,
			OriginalName: r.node.Name,
			CustomName:   newName,
			CountryCode:  cc,
		})
		if len(res.Samples) < 30 {
			res.Samples = append(res.Samples, GeoRenameSample{
				NodeKey:      key,
				OriginalName: r.node.Name,
				NewName:      newName,
				CountryCode:  cc,
			})
		}
	}

	if len(overrides) > 0 {
		if err := m.sourceRepo.SaveNodeNameOverrides(overrides); err != nil {
			return nil, fmt.Errorf("保存节点名称覆盖失败: %w", err)
		}
		for _, ov := range overrides {
			m.nameOverrideMap.Store(ov.NodeKey, ov.CustomName)
		}
		if m.cacheRepo != nil {
			_ = m.cacheRepo.PurgeAll()
		}
	}
	res.Renamed = len(overrides)
	res.OverrideTotal = m.countNameOverrides()
	return res, nil
}

// ResetNodeNameOverrides 清空全部名称覆盖，恢复上游原始名称。
// 若规范命名任务正在执行则拒绝重置，避免刚清空即被后台任务写回覆盖。
func (m *Manager) ResetNodeNameOverrides() error {
	if m.sourceRepo == nil {
		return fmt.Errorf("订阅源仓库未初始化")
	}
	if !m.geoRenameRunMu.TryLock() {
		return fmt.Errorf("按 IP 规范命名任务正在执行中，请待其完成后再恢复原名")
	}
	defer m.geoRenameRunMu.Unlock()

	if err := m.sourceRepo.DeleteNodeNameOverrides(); err != nil {
		return fmt.Errorf("清空节点名称覆盖失败: %w", err)
	}
	m.nameOverrideMap.Range(func(k, _ any) bool {
		m.nameOverrideMap.Delete(k)
		return true
	})
	// 清空异步任务状态，避免前端轮询拿到重置前的旧结果
	m.geoRenameStateMu.Lock()
	m.geoRenameState = geoRenameTaskState{}
	m.geoRenameStateMu.Unlock()
	if m.cacheRepo != nil {
		_ = m.cacheRepo.PurgeAll()
	}
	return nil
}

func (m *Manager) countNameOverrides() int {
	n := 0
	m.nameOverrideMap.Range(func(_, _ any) bool {
		n++
		return true
	})
	return n
}

// TriggerRenameByIPAsync 后台启动按 IP 归属规范命名任务，避免大节点池下 HTTP 请求阻塞超时。
// 状态锁仅在读写状态字段时瞬时持有，绝不在 RenameNodesByIP 执行期间持有，避免轮询阻塞。
func (m *Manager) TriggerRenameByIPAsync() geoRenameTaskState {
	m.geoRenameStateMu.Lock()
	if m.geoRenameRunning {
		st := m.geoRenameState
		m.geoRenameStateMu.Unlock()
		return st
	}
	m.geoRenameRunning = true
	m.geoRenameState = geoRenameTaskState{Running: true}
	m.geoRenameStateMu.Unlock()

	go func() {
		// RenameNodesByIP 内部持有 geoRenameRunMu 并自带超时，此处不持状态锁
		res, err := m.RenameNodesByIP(context.Background())
		m.geoRenameStateMu.Lock()
		m.geoRenameRunning = false
		if err != nil {
			m.geoRenameState = geoRenameTaskState{Error: err.Error()}
		} else {
			m.geoRenameState = geoRenameTaskState{Result: res}
		}
		m.geoRenameStateMu.Unlock()
	}()
	return geoRenameTaskState{Running: true}
}

// GetGeoRenameStatus 返回异步规范命名任务的最新状态与结果（瞬时持锁，不阻塞长任务）。
func (m *Manager) GetGeoRenameStatus() geoRenameTaskState {
	m.geoRenameStateMu.Lock()
	defer m.geoRenameStateMu.Unlock()
	return m.geoRenameState
}
