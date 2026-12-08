package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/aiagent"
	"qy-dash/internal/automation"
	"qy-dash/internal/config"
	"qy-dash/internal/ddns"
	"qy-dash/internal/model"
	"qy-dash/internal/notification"
	"qy-dash/internal/plugin"
	"qy-dash/internal/plugin/installer"
	"qy-dash/internal/plugin/market"
	"qy-dash/internal/probe"
	"qy-dash/internal/scripts"
	"qy-dash/internal/singbox"
	"qy-dash/internal/store"
	"qy-dash/internal/subscriber"
	"qy-dash/internal/xray"
	"qy-dash/web"

	"github.com/gorilla/websocket"
)

// upgrader 的 WebSocket 升级器。
//
// CheckOrigin 曾无条件返回 true：浏览器发起的 WebSocket **不受同源策略约束**，
// 恶意页面可跨源连接 /ws/tty 拿到 root shell（叠加 token 走 URLquery，
// 泄漏后可被任意站点直接利用）。
//
// 现改为同源校验；不带 Origin 头的一律放行——那是非浏览器客户端
// （Agent 的 /api/v1/agent/ws、以及各类 curl/脚本工具），它们不受浏览器
// 跨源策略威胁，误杀会导致 Agent 无法上线。
var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true // 非浏览器客户端
		}
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return false // file:// 等一律拒绝
		}
		// 同源判定：Origin 的 host 需等于 Host，或等于反代透传的原 Host。
		//
		// 为什么必须看 X-Forwarded-Host：面板常部署在反代之后
		// （Nginx proxy_pass / Caddy / CF Tunnel），此时后端收到的 r.Host
		// 可能是上游名或 host:port，而浏览器 Origin 是用户实际访问的域名，
		// 两者天然不等。只认r.Host 会把所有反代部署的 WS 连接全部拒掉
		// （线上症状：wss 连接建立前即被关闭）。
		//
		// 这不会削弱安全性：Origin 由浏览器强制设置，攻击者无法让受害者的
		// Origin 变成自己的域名；反向伪造 X-Forwarded-Host 只能匹配攻击者
		// 自己的域名，而那本就不是同源。
		if strings.EqualFold(u.Host, r.Host) {
			return true
		}
		if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); fwd != "" {
			// 该头可能是逗号分隔的链，取第一项（最靠近客户端的原始 Host）
			if i := strings.IndexByte(fwd, ','); i >= 0 {
				fwd = strings.TrimSpace(fwd[:i])
			}
			if strings.EqualFold(u.Host, fwd) {
				return true
			}
		}
		return false
	},
}

// Config represents core server configurations
type Config struct {
	ListenAddr string
	DBPath     string
	Secret     string
	WebUser    string
	WebPass    string
	Version    string
	// TrustedProxies 可信反向代理网段（逗号分隔的 CIDR 或单个 IP）。
	// 留空表示不信任任何代理头——裸机直连部署的默认即是安全的。
	// 仅当服务确实处于 Nginx / Cloudflare 等反代之后时才需配置。
	TrustedProxies string
	// TrustCFHeader 仅当显式开启（TRUST_CF_HEADER=true）时才采信 CF-Connecting-IP。
	// 否则在普通 Nginx/Caddy/Traefik 反代下默认仅解析 X-Forwarded-For，防止客户端伪造 CF 头绕过限流。
	TrustCFHeader bool
}

// Server represents the QY-DASH core backend HTTP/WS service
type Server struct {
	runnerProvider     func(context.Context, *model.Server) (func(string) (string, error), string, error)
	proxyOperations    sync.Map // serverID -> *sync.Mutex; serializes core lifecycle operations
	cfg                Config
	version            string
	serverRepo         *store.ServerRepository
	nodeRepo           *store.NodeRepository
	settingsRepo       *store.SettingsRepository
	crypto             *config.CryptoService
	probeManager       *probe.Manager
	deployer           *xray.DeployOrchestrator
	singboxDeployer    *singbox.DeployOrchestrator
	ddnsManager        *ddns.Manager
	notifyManager      *notification.Manager
	subManager         *subscriber.Manager
	subSourceRepo      *store.SubscriptionSourceRepo
	subRuleRepo        *store.ConversionRuleRepo
	subOutputRepo      *store.SubscriptionOutputRepo
	subCacheRepo       *store.SubCacheRepo
	subProfileRepo     *store.SubProfileRepo
	subRateLimiter     *subLimiter
	trustedProxies     *proxyTrust
	loginGuard         *loginGuard
	oidcStatesMu       sync.Mutex
	oidcStates         map[string]oidcStateEntry
	oidcHTTPClient     *http.Client
	totpMu             sync.Mutex
	lastTOTPStep       int64
	shareRateLimiter   *subLimiter
	mcpRateLimiter     *subLimiter
	authKey            []byte
	agentHub           *AgentHub
	qualityTester      *probe.IPQualityTester
	qualityCache       sync.Map // serverID -> *model.IPQualityResult
	routeTester        *probe.RouteTester
	routeCache         sync.Map // serverID -> *model.ServerRouteTestResult
	portChecker        *probe.PortChecker
	gfwChecker         *probe.GFWChecker
	lastUpgradeAttempt sync.Map // serverID -> time.Time
	lastAutoDiskClean     sync.Map // serverID -> time.Time
	agentIdentities       sync.Map // serverID -> agentIdentitySnapshot
	agentStealthDeadlines sync.Map // serverID -> bool (true = use 180s WS read timeout)
	pluginRepo         *store.PluginRepository
	pluginEngine       *plugin.PluginEngine
	pluginMarket       *market.CatalogClient
	pluginRepoManager  *market.RepositoryManager
	mirrorManager      *market.MirrorManager
	pluginInstaller    *installer.PluginInstaller
	terminalSharesMu   sync.RWMutex
	terminalShares     map[string]*TerminalShareSession
	agentRepo          *store.AgentRepository
	aiRegistry         *aiagent.SkillRegistry
	mcpHandler         *aiagent.MCPHandler
	scriptRepo         *store.ScriptRepository
	scriptManager      *scripts.Manager
	nqRepo             *store.NQRepository
	nqJobs             sync.Map // serverID -> *nqActiveJob
	metricsRepo        *store.MetricsRepository
	pingRepo           *store.PingRepository
	pingScheduler      *PingScheduler
	automationRepo     *store.AutomationRepository
	automationEngine   *automation.Engine
}

func NewServer(
	cfg Config,
	db *sql.DB,
	serverRepo *store.ServerRepository,
	nodeRepo *store.NodeRepository,
	settingsRepo *store.SettingsRepository,
	crypto *config.CryptoService,
	probeManager *probe.Manager,
) *Server {
	if cfg.WebUser == "" {
		cfg.WebUser = "admin"
	}
	if cfg.WebPass == "" {
		cfg.WebPass = "admin123"
	}

	authKey := make([]byte, 32)
	// authKey 是签发登录 Token 的根密钥，此前经 settingsRepo.Set **明文落库**——
	// 与同库中 Cloudflare Token 等敏感项一律加密的策略不一致。
	// 此处优先按密文读取；对 v2.0.13 及更早版本遗留的明文做原地升级，
	// 密钥材料保持不变（否则升级会把所有在线用户踢下线）。
	//
	// 读库失败必须与「没有 authKey」区分开：后者会走下面「生成并写入」的分支，
	// 把一次读失败当成后者，就会用新随机值覆盖库里真实的 authKey 密文。
	rawKey, err := settingsRepo.Get(model.SettingKeyAuthKey)
	if err != nil {
		panic(fmt.Sprintf("[Auth] 读取 authKey 失败，服务拒绝启动: %v", err))
	}
	var storedEnc string
	if len(rawKey) > 0 {
		// 解不开时留空，由下方 default 分支拒绝启动
		storedEnc, _ = crypto.DecryptString(rawKey)
	}
	switch {
	case len(storedEnc) == 32:
		copy(authKey, storedEnc)
	case len(rawKey) == 0:
		// 全新部署：尚无 authKey 记录，生成新随机密钥并加密持久化
		if _, err := rand.Read(authKey); err != nil {
			// 熵源不可用时 authKey 将是全零，签发的 Token 可被伪造。
			// 这种情况必须让服务起不来，而不是带着可预测密钥继续运行。
			panic(fmt.Sprintf("[Auth] 生成 authKey 失败，服务无法安全启动: %v", err))
		}
		if err := settingsRepo.SetString(crypto, model.SettingKeyAuthKey, string(authKey)); err != nil {
			// 持久化失败会导致重启后 Token 全部失效，但本次运行内存中的 key 仍有效；
			// 记录告警而不中断启动，避免因存储异常导致面板完全不可访问。
			log.Printf("[Auth] 警告: authKey 加密持久化失败，重启后需重新登录: %v", err)
		}
	case len(rawKey) == 32:
		// 老版本明文：沿用原值并改写为密文，保证既有 Token 继续有效
		copy(authKey, rawKey)
		log.Printf("[Auth] 检测到旧版本明文 authKey，已原地升级为加密存储")
		if err := settingsRepo.SetString(crypto, model.SettingKeyAuthKey, string(authKey)); err != nil {
			log.Printf("[Auth] 警告: authKey 加密持久化失败，重启后需重新登录: %v", err)
		}
	default:
		// 纵深防御：数据库中存在已加密的 authKey（例如 60 字节），但当前主密钥解密失败。
		// 严禁进入生成并覆盖分支，否则会破坏现有密文并造成不可逆的数据损失。
		panic(fmt.Sprintf(
			"[Auth] 致命错误：数据库中存在已加密的 authKey（%d 字节），但当前主密钥解密失败。"+
				"为防止不可逆的数据丢失与密钥覆盖，服务拒绝启动。请检查 master.key 或 SECRET 是否正确。",
			len(rawKey)))
	}

	ver := cfg.Version
	if ver == "" {
		ver = web.Version()
	}

	// 默认口令是公开可知的，攻击者无需爆破即可直接登录。
	// 这里不强制改密码（会影响存量部署），但必须显式告警。
	if isDefaultPassword(cfg.WebPass) {
		log.Printf("╔══════════════════════════════════════════════════════════╗")
		log.Printf("║ 严重安全警告：控制台仍在使用默认密码 %q                      ║", cfg.WebPass)
		log.Printf("║ 任何人都可以直接登录并控制全部节点。请立即通过 WEB_PASS   ║")
		log.Printf("║ 环境变量或 -pass 参数设置强密码。                            ║")
		log.Printf("╚══════════════════════════════════════════════════════════╝")
	}

	dnsMgr := ddns.NewManager(serverRepo, nodeRepo, settingsRepo, crypto)
	notifyMgr := notification.NewManager(settingsRepo, serverRepo, crypto)

	// 订阅转换：源 / 规则 / 输出 / 缓存 / 整形方案 五张表的仓储与后台刷新管理器
	subSourceRepo := store.NewSubscriptionSourceRepo(db, crypto)
	subRuleRepo := store.NewConversionRuleRepo(db)
	subOutputRepo := store.NewSubscriptionOutputRepo(db)
	subCacheRepo := store.NewSubCacheRepo(db)
	subProfileRepo := store.NewSubProfileRepo(db)
	subMgr := subscriber.NewManager(subSourceRepo, subRuleRepo, subOutputRepo, subCacheRepo, nodeRepo, subProfileRepo)

	agentRepo := store.NewAgentRepository(db, settingsRepo)
	aiRegistry := aiagent.NewSkillRegistry(subMgr, subSourceRepo, subRuleRepo, subProfileRepo, subOutputRepo, crypto)
	mcpHandler := aiagent.NewMCPHandler(agentRepo, aiRegistry)
	scriptRepo := store.NewScriptRepository(db, crypto)
	scriptMgr := scripts.NewManager(scriptRepo)

	srv := &Server{
		cfg:             cfg,
		version:         ver,
		serverRepo:      serverRepo,
		nodeRepo:        nodeRepo,
		settingsRepo:    settingsRepo,
		crypto:          crypto,
		probeManager:    probeManager,
		deployer:        xray.NewDeployOrchestrator(),
		singboxDeployer: singbox.NewDeployOrchestrator(),
		ddnsManager:     dnsMgr,
		notifyManager:   notifyMgr,
		subManager:      subMgr,
		subSourceRepo:   subSourceRepo,
		subRuleRepo:     subRuleRepo,
		subOutputRepo:   subOutputRepo,
		subCacheRepo:    subCacheRepo,
		subProfileRepo:  subProfileRepo,
		agentRepo:       agentRepo,
		aiRegistry:      aiRegistry,
		mcpHandler:      mcpHandler,
		scriptRepo:      scriptRepo,
		scriptManager:   scriptMgr,
		subRateLimiter:   newSubLimiter(),
		shareRateLimiter: newSubLimiterWith(60, 10),
		mcpRateLimiter:   newSubLimiterWith(120, 20),
		trustedProxies:   newProxyTrust(cfg.TrustedProxies, cfg.TrustCFHeader),
		loginGuard:       newLoginGuard(),
		oidcStates:       make(map[string]oidcStateEntry),
		authKey:         authKey,
		agentHub:        NewAgentHub(),
		qualityTester:   probe.NewIPQualityTester(),
		routeTester:     probe.NewRouteTester(),
		portChecker:     probe.NewPortChecker(),
		gfwChecker:      probe.NewGFWChecker(nil),
		terminalShares:  make(map[string]*TerminalShareSession),
	}
	subMgr.SetProxyFetcher(srv)
	subMgr.SetNodeProber(srv)
	aiRegistry.SetOnOutputsChanged(func() {
		go srv.SyncProxyClientsForAllServers(context.Background())
	})
	dnsMgr.SetChangeHook(srv.notifyDDNSChange)
	if settingsRepo != nil {
		srv.loginGuard.persistRevoke = func(hash string, until time.Time) {
			_ = settingsRepo.RevokeTokenHash(hash, until)
		}
		srv.loginGuard.pruneRevoked = func() {
			_ = settingsRepo.PruneExpiredRevokedTokens()
		}
		if loaded, err := settingsRepo.LoadRevokedTokenHashes(); err == nil {
			srv.loginGuard.loadRevokedHashes(loaded)
		}
	}
	var trafficRepo *store.TrafficRepository
	if db != nil {
		trafficRepo = store.NewTrafficRepository(db)
		metricsRepo := store.NewMetricsRepository(db)
		pingRepo := store.NewPingRepository(db)
		srv.metricsRepo = metricsRepo
		srv.pingRepo = pingRepo
		srv.nqRepo = store.NewNQRepository(db)
		_ = srv.nqRepo.MarkOrphanedRunningFailed()
		srv.pingScheduler = NewPingScheduler(pingRepo, serverRepo, srv.agentHub)
		srv.automationRepo = store.NewAutomationRepository(db)
		srv.automationEngine = automation.NewEngine(srv.automationRepo, srv)
		srv.pingScheduler.SetPingLossHook(func(serverID, taskID, taskName string, lossPct float64) {
			if srv.automationEngine == nil {
				return
			}
			if target, err := serverRepo.GetByID(serverID); err == nil && target != nil {
				srv.automationEngine.EvaluatePingLoss(target, taskName, lossPct)
			}
		})
		if probeManager != nil {
			probeManager.SetTrafficRepo(trafficRepo)
			probeManager.SetMetricsRepo(metricsRepo)
		}
	}
	if probeManager != nil {
		probeManager.SetStatusChangeHook(func(server *model.Server, oldStatus, newStatus model.ServerStatus) {
			notifyMgr.OnServerStatusChange(server, oldStatus, newStatus)
			if srv.automationEngine != nil {
				srv.automationEngine.OnServerStatusChange(server, oldStatus, newStatus)
			}
		})
		probeManager.SetStatsEvaluateHook(func(server *model.Server, stats *model.ProbeStats) {
			notifyMgr.EvaluateServerStats(server, stats)
			if srv.automationEngine != nil {
				srv.automationEngine.EvaluateMetrics(server, stats)
			}
		})
		probeManager.SetProxyTrafficHook(func(serverID string, deltaBytes uint64) {
			srv.handleProxyTrafficDelta(serverID, deltaBytes)
		})
		probeManager.SetUserProxyTrafficHook(func(serverID string, deltas map[string]uint64) {
			srv.handleUserProxyTrafficDelta(serverID, deltas)
		})
		subMgr.SetTrafficGetter(probeManager.GetCurrentMonthTraffic)
	} else if trafficRepo != nil {
		subMgr.SetTrafficGetter(func() (uint64, uint64) {
			s, r, _ := trafficRepo.GetMonthTraffic(time.Now().Format("2006-01"))
			return s, r
		})
	}
	subMgr.SetChangeHook(srv.notifySubChange)
	subMgr.SetServerRepo(serverRepo)
	subMgr.SetServerQualityGetter(func(ctx context.Context, serverID string, host string) *model.IPQualityResult {
		return srv.resolveServerQuality(ctx, serverID, host)
	})

	if db != nil {
		pluginRepo := store.NewPluginRepository(db)
		srv.pluginRepo = pluginRepo

		engineCfg := plugin.EngineConfig{
			HostVersion: ver,
			PluginRepo:  pluginRepo,
			ServerRepo:  serverRepo,
			ProbeMgr:    probeManager,
			NotifyMgr:   notifyMgr,
		}
		if pe, err := plugin.NewPluginEngine(engineCfg); err == nil {
			srv.pluginEngine = pe
		}

		mirrorMgr := market.NewMirrorManager(market.MirrorConfig{
			Prefix:  market.DefaultMirrorURL,
			Enabled: true,
		}, settingsRepo)
		srv.mirrorManager = mirrorMgr

		repoMgr := market.NewRepositoryManager(settingsRepo)
		srv.pluginRepoManager = repoMgr

		dataDir := resolvePersistentDataDir(cfg.DBPath)
		pluginsDir := strings.TrimSpace(os.Getenv("PLUGINS_DIR"))
		if pluginsDir == "" {
			pluginsDir = filepath.Join(dataDir, "plugins")
		}

		catClient := market.NewCatalogClient(market.CatalogConfig{
			DiskCachePath: filepath.Join(dataDir, "cache", "plugin_catalog.json"),
			HostVersion:   ver,
			RepoManager:   repoMgr,
		}, mirrorMgr, nil)
		srv.pluginMarket = catClient

		releaseFetcher := market.NewReleaseFetcher(market.FetcherConfig{}, mirrorMgr, nil)

		if inst, err := installer.NewPluginInstaller(installer.Config{
			PluginsDir:    pluginsDir,
			PluginRepo:    pluginRepo,
			MarketService: &MarketServiceAdapter{Catalog: catClient, Fetcher: releaseFetcher},
			MirrorService: mirrorMgr,
		}); err == nil {
			srv.pluginInstaller = inst
		}
	}

	return srv
}

func resolvePersistentDataDir(dbPath string) string {
	trimmed := strings.TrimSpace(dbPath)
	if trimmed != "" && trimmed != ":memory:" && !strings.HasPrefix(trimmed, "file::memory:") {
		dir := filepath.Dir(trimmed)
		if dir != "" && dir != "." {
			return dir
		}
	}
	return "./data"
}

// notifySubChange 订阅源状态变化钩子。
// 与 DDNS 一致，状态以列表接口回显为准，此处保留钩子供后续 WS 推送接入。
func (s *Server) notifySubChange(sourceID string, status string) {
	_, _ = sourceID, status
}

// StartBackgroundJobs launches the periodic loops owned by the server.
// The caller supplies a context that cancels on shutdown.
func (s *Server) StartBackgroundJobs(ctx context.Context) {
	if s.ddnsManager != nil {
		s.ddnsManager.Start(ctx)
	}
	if s.subManager != nil {
		s.subManager.Start(ctx)
	}
	if s.notifyManager != nil {
		s.notifyManager.Start(ctx)
	}
	if s.scriptManager != nil {
		s.scriptManager.Start(ctx)
	}
	if s.pingScheduler != nil {
		s.pingScheduler.Start(ctx)
	}
	if s.automationEngine != nil {
		s.automationEngine.Start(ctx)
	}
	if s.pluginEngine != nil {
		_ = s.pluginEngine.Start(ctx)
	}
}

// Stop gracefully terminates all background managers owned by the server.
func (s *Server) Stop() {
	if s.ddnsManager != nil {
		s.ddnsManager.Stop()
	}
	if s.subManager != nil {
		s.subManager.Stop()
	}
	if s.notifyManager != nil {
		s.notifyManager.Stop()
	}
	if s.scriptManager != nil {
		s.scriptManager.Stop()
	}
	if s.pingScheduler != nil {
		s.pingScheduler.Stop()
	}
	if s.automationEngine != nil {
		s.automationEngine.Stop()
	}
	if s.pluginEngine != nil {
		_ = s.pluginEngine.Shutdown(context.Background())
	}
}

// Router configures and returns the HTTP mux handler
func (s *Server) Router() http.Handler {
	mux := http.NewServeMux()

	// Auth Public & Protected Routes
	mux.HandleFunc("/api/v1/auth/login", s.handleAuthLogin)
	mux.HandleFunc("/api/v1/auth/status", s.handleAuthStatus)
	mux.HandleFunc("/api/v1/auth/logout", s.handleAuthLogout)
	mux.HandleFunc("/api/v1/auth/providers", s.handleAuthProviders)
	mux.HandleFunc("/api/v1/auth/2fa/verify", s.handleAuth2FAVerify)
	mux.HandleFunc("/api/v1/auth/2fa/status", s.handle2FAStatus)
	mux.HandleFunc("/api/v1/auth/2fa/setup", s.handle2FASetup)
	mux.HandleFunc("/api/v1/auth/2fa/enable", s.handle2FAEnable)
	mux.HandleFunc("/api/v1/auth/2fa/disable", s.handle2FADisable)
	mux.HandleFunc("/api/v1/auth/oidc/login", s.handleOIDCLogin)
	mux.HandleFunc("/api/v1/auth/oidc/callback", s.handleOIDCCallback)

	// Public Read-Only Status & Themes Routes
	mux.HandleFunc("/api/v1/public/status", s.handlePublicStatus)
	mux.HandleFunc("/api/v1/public/servers/", s.handlePublicServerData)
	mux.HandleFunc("/ws/public/metrics", s.handleWSPublicMetrics)
	mux.HandleFunc("/api/v1/themes", s.handleThemeSettings)

	// Agent C/S Routes
	mux.HandleFunc("/install.sh", s.handleAgentInstallScript)
	mux.HandleFunc("/install.ps1", s.handleAgentInstallPS1)
	mux.HandleFunc("/api/v1/agent/install.sh", s.handleAgentInstallScript)
	mux.HandleFunc("/api/v1/agent/install.ps1", s.handleAgentInstallPS1)
	mux.HandleFunc("/api/v1/agent/bin/", s.handleAgentBinaryDownload)
	mux.HandleFunc("/api/v1/agent/report", s.handleAgentReport)
	mux.HandleFunc("/api/v1/agent/check-id", s.handleAgentCheckID)
	mux.HandleFunc("/api/v1/agent/install-info", s.handleAgentInstallInfo)
	mux.HandleFunc("/api/v1/agent/ws", s.handleAgentControlWS)

	// REST API Routes (Protected)
	mux.HandleFunc("/api/v1/overview", s.handleOverview)
	mux.HandleFunc("/api/v1/servers", s.handleServers)
	mux.HandleFunc("/api/v1/servers/reorder", s.handleServersReorder)
	mux.HandleFunc("/api/v1/servers/", s.handleServerByID)
	mux.HandleFunc("/api/v1/ping-tasks", s.handlePingTasks)
	mux.HandleFunc("/api/v1/ping-tasks/", s.handlePingTaskByID)
	mux.HandleFunc("/api/v1/settings/public-status", s.handlePublicStatusSettings)
	mux.HandleFunc("/api/v1/settings/oidc", s.handleOIDCSettings)
	mux.HandleFunc("/api/v1/settings/themes", s.handleThemeSettings)
	mux.HandleFunc("/api/v1/settings/cloudflare", s.handleCloudflareSettings)
	mux.HandleFunc("/api/v1/settings/cloudflare/verify", s.handleVerifyCloudflareToken)
	mux.HandleFunc("/api/v1/notifications", s.handleNotifications)
	mux.HandleFunc("/api/v1/notifications/test", s.handleNotificationTest)
	mux.HandleFunc("/api/v1/settings/notifications", s.handleNotifications)
	mux.HandleFunc("/api/v1/settings/notifications/test", s.handleNotificationTest)
	mux.HandleFunc("/api/v1/ddns", s.handleDDNSConfig)
	mux.HandleFunc("/api/v1/ddns/sync", s.handleDDNSSync)
	mux.HandleFunc("/api/v1/network/connectivity-check", s.handleNetworkConnectivityCheck)
	mux.HandleFunc("/api/v1/warp/register", s.handleWARPRegister)

	// Subscription Conversion Admin Routes (Protected)
	mux.HandleFunc("/api/v1/subscriptions/sources", s.handleSubSources)
	mux.HandleFunc("/api/v1/subscriptions/sources/", s.handleSubSourceByID)
	mux.HandleFunc("/api/v1/subscriptions/rules", s.handleSubRules)
	mux.HandleFunc("/api/v1/subscriptions/rules/", s.handleSubRuleByID)
	mux.HandleFunc("/api/v1/subscriptions/profiles", s.handleSubProfiles)
	mux.HandleFunc("/api/v1/subscriptions/profiles/", s.handleSubProfileByID)
	mux.HandleFunc("/api/v1/subscriptions/outputs", s.handleSubOutputs)
	mux.HandleFunc("/api/v1/subscriptions/outputs/", s.handleSubOutputByID)
	mux.HandleFunc("/api/v1/subscriptions/nodes", s.handleSubNodes)
	mux.HandleFunc("/api/v1/subscriptions/nodes/detect", s.handleSubNodesDetect)
	mux.HandleFunc("/api/v1/subscriptions/nodes/patrol", s.handleSubNodesPatrol)
	mux.HandleFunc("/api/v1/subscriptions/proxy-nodes", s.handleSubProxyNodes)
	mux.HandleFunc("/api/v1/subscriptions/export", s.handleSubExport)
	mux.HandleFunc("/api/v1/subscriptions/import", s.handleSubImport)

	// Subscription Conversion AI Agent Routes (Protected)
	mux.HandleFunc("/api/v1/ai/config", s.handleAIConfig)
	mux.HandleFunc("/api/v1/ai/test", s.handleAITest)
	mux.HandleFunc("/api/v1/ai/chat", s.handleAIChat)
	mux.HandleFunc("/api/v1/ai/plan/apply", s.handleAIPlanApply)
	mux.HandleFunc("/api/v1/ai/feedback", s.handleAIFeedback)
	mux.HandleFunc("/api/v1/ai/mcp/tokens", s.handleAIMCPTokens)
	mux.HandleFunc("/api/v1/ai/mcp/tokens/", s.handleAIMCPTokenByID)
	mux.HandleFunc("/api/v1/ai/mcp/confirmations", s.handleAIMCPConfirmations)
	mux.HandleFunc("/api/v1/ai/mcp/confirmations/", s.handleAIMCPConfirmations)

	// Script Library REST API Routes (Protected)
	mux.HandleFunc("/api/v1/scripts", s.handleScripts)
	mux.HandleFunc("/api/v1/scripts/import", s.handleScriptImport)
	mux.HandleFunc("/api/v1/scripts/export", s.handleScriptExport)
	mux.HandleFunc("/api/v1/scripts/executions", s.handleScriptExecutions)
	mux.HandleFunc("/api/v1/scripts/subscriptions", s.handleScriptSubscriptions)
	mux.HandleFunc("/api/v1/scripts/subscriptions/sync-all", s.handleScriptSubscriptionsSyncAll)
	mux.HandleFunc("/api/v1/scripts/subscriptions/", s.handleScriptSubscriptionByID)
	mux.HandleFunc("/api/v1/scripts/", s.handleScriptByID)

	// Automation (Fleet Ops, Cron & Self-Healing Playbook) Routes (Protected)
	mux.HandleFunc("/api/v1/automation/summary", s.handleAutomationSummary)
	mux.HandleFunc("/api/v1/automation/fleet/run", s.handleAutomationFleetRun)
	mux.HandleFunc("/api/v1/automation/fleet/jobs", s.handleAutomationFleetJobs)
	mux.HandleFunc("/api/v1/automation/fleet/jobs/", s.handleAutomationFleetJobByID)
	mux.HandleFunc("/api/v1/automation/cron", s.handleAutomationCron)
	mux.HandleFunc("/api/v1/automation/cron/", s.handleAutomationCronByID)
	mux.HandleFunc("/api/v1/automation/heal/rules", s.handleAutomationHealRules)
	mux.HandleFunc("/api/v1/automation/heal/rules/", s.handleAutomationHealRuleByID)
	mux.HandleFunc("/api/v1/automation/heal/runs", s.handleAutomationHealRuns)
	mux.HandleFunc("/api/v1/automation/heal/runs/", s.handleAutomationHealRunAction)

	// Plugin System REST API Routes (Protected)
	mux.HandleFunc("/api/v1/plugins", s.handlePlugins)
	mux.HandleFunc("/api/v1/plugins/install", s.handlePluginInstall)
	mux.HandleFunc("/api/v1/plugins/market", s.handlePluginMarket)
	mux.HandleFunc("/api/v1/plugins/market/mirror", s.handlePluginMarketMirror)
	mux.HandleFunc("/api/v1/plugins/market/repositories", s.handlePluginMarketRepositoriesRoute)
	mux.HandleFunc("/api/v1/plugins/market/repositories/", s.handlePluginMarketRepositoriesRoute)
	mux.HandleFunc("/api/v1/plugins/", s.handlePluginByID)

	// WebSocket Routes (Protected)
	mux.HandleFunc("/ws/metrics", s.handleWSMetrics)
	mux.HandleFunc("/ws/tty", s.handleWSTTY)

	// Public Terminal Share Routes (Protected by 256-bit capability token in URL)
	mux.HandleFunc("/api/v1/terminal/share/", s.handlePublicTerminalShareAPI)
	mux.HandleFunc("/ws/terminal/share/", s.handlePublicTerminalShareWS)

	// Public Subscription Endpoint (Token in path; clients cannot set headers)
	mux.HandleFunc("/sub/", s.handleSubPublic)

	// Public Model Context Protocol (MCP) Streamable HTTP & SSE Endpoint
	mux.HandleFunc("/mcp/", s.handleMCP)

	// Embedded Static React Web Frontend (Public, handles client routing)
	mux.Handle("/", web.Handler())

	return s.corsMiddleware(s.gzipMiddleware(s.authMiddleware(mux)))
}

// Plugin subsystem setters for custom initialization and test harnesses
func (s *Server) SetPluginRepo(repo *store.PluginRepository)       { s.pluginRepo = repo }
func (s *Server) SetPluginEngine(engine *plugin.PluginEngine)      { s.pluginEngine = engine }
func (s *Server) SetPluginMarket(m *market.CatalogClient)          { s.pluginMarket = m }
func (s *Server) SetPluginRepoManager(m *market.RepositoryManager) { s.pluginRepoManager = m }
func (s *Server) PluginRepoManager() *market.RepositoryManager     { return s.pluginRepoManager }
func (s *Server) SetMirrorManager(m *market.MirrorManager)         { s.mirrorManager = m }
func (s *Server) SetPluginInstaller(i *installer.PluginInstaller)  { s.pluginInstaller = i }
