package geo

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"

	"qy-xray/internal/model"
	"qy-xray/internal/store"
)

// ============================================================
// 地理解析调度
//
// 这个包里最容易做错的地方是**查询频率**。ip-api.com 免费额度只有
// 45 次/分钟/IP，而心跳是每 3 秒一次、N 个节点——放进巡检循环会立刻打爆配额。
//
// 因此这里的策略是「稳态零请求」：
//
//	从未解析过→ 查一次
//	出口 IP 变了      → 查一次
//	超过 refreshTTL   → 查一次（兜底纠正）
//	其余              → 跳过，不发请求
//
// 10 个节点稳态下每天最多 10 次查询，远低于配额上限。
// ============================================================

const (
	// DefaultRefreshTTL 是兜底重查周期。归属地很少变化，
	// 一周一次足以纠正数据库更新带来的偏差。
	DefaultRefreshTTL = 7 * 24 * time.Hour

	// DefaultSweepInterval 是后台巡检间隔。
	// 注意这是**巡检**（读本地数据库判断是否需要查），
	// 不是查询周期——绝大多数巡检轮次不会产生任何外部请求。
	DefaultSweepInterval = 6 * time.Hour

	// initialSweepDelay 是启动后首轮巡检的延迟。
	// 给服务留出初始化时间，避免刚启动就发起外部查询。
	initialSweepDelay = 10 * time.Second

	// 失败退避：base * 2^(failures-1)，封顶 max
	failureBackoffBase = 5 * time.Minute
	failureBackoffMax  = 6 * time.Hour
)

// failure 记录单个服务器的连续失败次数与下次可重试时刻。
type failure struct {
	count     int
	nextTryAt time.Time
}

// LookupFunc 是可替换的查询实现，便于测试注入。
type LookupFunc func(ctx context.Context, ip string) (*LookupResult, error)

// Resolver 负责按缓存策略把服务器出口 IP 解析为地理归属。
//
// 刻意**不接入**每3 秒的心跳/探针巡检：那是高���路径，
// 而地理解析是低频后台任务，两者混在一起会打爆外部 API 配额。
type Resolver struct {
	serverRepo *store.ServerRepository
	lookup     LookupFunc

	interval time.Duration
	ttl      time.Duration

	mu      sync.Mutex
	failing map[string]*failure

	stopOnce sync.Once
	stopChan chan struct{}
}

// NewResolver 构造解析器。lookup 为 nil 时使用包级Lookup。
func NewResolver(serverRepo *store.ServerRepository, lookup LookupFunc) *Resolver {
	if lookup == nil {
		lookup = Lookup
	}
	return &Resolver{
		serverRepo: serverRepo,
		lookup:     lookup,
		interval:   DefaultSweepInterval,
		ttl:        DefaultRefreshTTL,
		failing:    make(map[string]*failure),
		stopChan:   make(chan struct{}),
	}
}

// SetInterval 调整巡检间隔（测试用）。
func (r *Resolver) SetInterval(d time.Duration) {
	if d > 0 {
		r.interval = d
	}
}

// NeedResolve 判断某服务器是否需要发起查询。
// 纯逻辑、无副作用，便于单独测试缓存策略。
func (r *Resolver) NeedResolve(s *model.Server, now time.Time) bool {
	if s == nil {
		return false
	}
	ip := strings.TrimSpace(s.DetectedIPv4)
	if ip == "" {
		// 没有出口 IP 就无从查询；等Agent 心跳探测到之后再解析
		return false
	}

	// 正在失败退避中
	r.mu.Lock()
	if f, ok := r.failing[s.ID]; ok && now.Before(f.nextTryAt) {
		r.mu.Unlock()
		return false
	}
	r.mu.Unlock()

	// Agent 模式节点由 Agent 本机探测后随心跳上报，面板不代查。
	//
	// 原因：Cloudflare trace 只能反映「发起请求方」的归属地。面板代查得到的是
	// **面板服务器**所在国家，对节点是错的——宁可暂时没有国旗，也不能显示错国旗。
	if s.AuthType == model.AuthTypeAgent {
		return false
	}

	// 从未解析过
	if strings.TrimSpace(s.CountryCode) == "" {
		return true
	}
	// 出口 IP 变了 → 国家可能也变了
	if s.GeoResolvedIP != "" && s.GeoResolvedIP != ip {
		return true
	}
	// 兜底纠正
	if s.GeoResolvedAt != nil && now.Sub(*s.GeoResolvedAt) > r.ttl {
		return true
	}
	return false
}

// ResolveAll 巡检一次：解析所有需要更新的服务器。
//
// 串行执行：地理解析是低频任务，并发只会无谓地冲击配额上限。
func (r *Resolver) ResolveAll(ctx context.Context) (resolved int, err error) {
	servers, err := r.serverRepo.List()
	if err != nil {
		return 0, err
	}
	now := time.Now()
	for _, s := range servers {
		if !r.NeedResolve(s, now) {
			continue
		}
		select {
		case <-ctx.Done():
			return resolved, ctx.Err()
		case <-r.stopChan:
			return resolved, nil
		default:
		}
		if r.resolveOne(ctx, s) {
			resolved++
		}
	}
	return resolved, nil
}

// resolveOne 解析单个服务器。失败时**保留旧值**。
func (r *Resolver) resolveOne(ctx context.Context, s *model.Server) bool {
	ip := strings.TrimSpace(s.DetectedIPv4)

	// 单次查询超时，防止外部服务挂起时拖住整个巡检
	qctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()

	res, err := r.lookup(qctx, ip)
	if err != nil {
		r.recordFailure(s.ID)
		// 只在首次失败与每若干次失败时记日志，避免刷屏
		if count := r.failureCount(s.ID); count == 1 || count%10 == 0 {
			log.Printf("[GeoIP] 解析 %s(%s) 失败（连续第 %d 次）: %v",
				s.Name, ip, count, err)
		}
		// 关键：不写库、不清空 country_code。
		// 一次超时不值得让节点列表上的国旗消失。
		return false
	}

	// ip-api 返回的 Country 是英文/本地化名，中文名统一由本地词表给出，
	// 保证 UI 文案一致（不同地区 locale 可能返回不同语言）。
	_, nameCN := FlagOf(res.CountryCode)
	if nameCN == "" {
		nameCN = res.Country
	}

	if err := r.serverRepo.UpdateGeo(s.ID, res.CountryCode, nameCN, ip, time.Now()); err != nil {
		r.recordFailure(s.ID)
		log.Printf("[GeoIP] 写入 %s 的地理归属失败: %v", s.Name, err)
		return false
	}

	r.clearFailure(s.ID)
	log.Printf("[GeoIP] %s (%s) → %s %s", s.Name, ip, res.CountryCode, nameCN)
	return true
}

// recordFailure 记录一次失败并设置下次可重试时刻。
func (r *Resolver) recordFailure(serverID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f, ok := r.failing[serverID]
	if !ok {
		f = &failure{}
		r.failing[serverID] = f
	}
	f.count++
	wait := failureBackoffBase
	for i := 1; i < f.count; i++ {
		wait *= 2
		if wait >= failureBackoffMax {
			wait = failureBackoffMax
			break
		}
	}
	f.nextTryAt = time.Now().Add(wait)
}

func (r *Resolver) clearFailure(serverID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.failing, serverID)
}

func (r *Resolver) failureCount(serverID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if f, ok := r.failing[serverID]; ok {
		return f.count
	}
	return 0
}

// failureNextTryAt 返回该服务器的下次可重试时刻；无退避记录时返回零值。
// 仅供测试断言退避递增用。
func (r *Resolver) failureNextTryAt(serverID string) time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	if f, ok := r.failing[serverID]; ok {
		return f.nextTryAt
	}
	return time.Time{}
}

// Start 启动后台巡检循环。
//
// 启动后**立即跑一轮**，之后才按 interval 周期执行。
// 纯 ticker 会让首轮等满6 小时——而升级到本版本的存量节点
// 本来就期待立刻看到国旗，让用户对着占位符空等6 小时是设计失误。
func (r *Resolver) Start(ctx context.Context) {
	go func() {
		// 首轮延迟一小会儿再跑：服务刚启动时数据库连接与网络尚未就绪，
		// 立刻发起外部查询容易拿到无意义的失败并触发一轮退避。
		firstRun := time.NewTimer(initialSweepDelay)
		defer firstRun.Stop()
		select {
		case <-ctx.Done():
			return
		case <-r.stopChan:
			return
		case <-firstRun.C:
		}
		r.runOnce(ctx)

		ticker := time.NewTicker(r.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-r.stopChan:
				return
			case <-ticker.C:
				r.runOnce(ctx)
			}
		}
	}()
}

// runOnce 执行一轮巡检并记录日志。
func (r *Resolver) runOnce(ctx context.Context) {
	n, err := r.ResolveAll(ctx)
	switch {
	case err != nil && ctx.Err() == nil:
		log.Printf("[GeoIP] 巡检失败: %v", err)
	case n > 0:
		log.Printf("[GeoIP] 本轮解析 %d 台服务器", n)
	}
}

// Stop 停止巡检循环。
func (r *Resolver) Stop() {
	r.stopOnce.Do(func() { close(r.stopChan) })
}

// ResolveNow 立即解析单台服务器（供 API 手动触发）。
func (r *Resolver) ResolveNow(ctx context.Context, serverID string) error {
	s, err := r.serverRepo.GetByID(serverID)
	if err != nil {
		return err
	}
	if s == nil {
		return ErrServerNotFound
	}
	// 手动触发时清掉退避——用户既然点了，就不该被退避拦住
	r.clearFailure(serverID)
	r.resolveOne(ctx, s)
	return nil
}
