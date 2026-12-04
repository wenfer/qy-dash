package server

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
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
		trustedProxies:   newProxyTrust(cfg.TrustedProxies),
		loginGuard:       newLoginGuard(),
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

		catClient := market.NewCatalogClient(market.CatalogConfig{
			DiskCachePath: filepath.Join("./data", "cache", "plugin_catalog.json"),
			HostVersion:   ver,
			RepoManager:   repoMgr,
		}, mirrorMgr, nil)
		srv.pluginMarket = catClient

		releaseFetcher := market.NewReleaseFetcher(market.FetcherConfig{}, mirrorMgr, nil)

		if inst, err := installer.NewPluginInstaller(installer.Config{
			PluginsDir:    "./plugins",
			PluginRepo:    pluginRepo,
			MarketService: &MarketServiceAdapter{Catalog: catClient, Fetcher: releaseFetcher},
			MirrorService: mirrorMgr,
		}); err == nil {
			srv.pluginInstaller = inst
		}
	}

	return srv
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

var gzipWriterPool = sync.Pool{
	New: func() any {
		gw, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return gw
	},
}

type gzipResponseWriter struct {
	http.ResponseWriter
	writer      *gzip.Writer
	wroteHeader bool
	shouldGzip  bool
}

func (w *gzipResponseWriter) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true

	// If Content-Encoding is already set (e.g. static assets pre-gzipped), SSE stream, or status is No Content/Not Modified, skip gzip
	if w.Header().Get("Content-Encoding") != "" || strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") || code == http.StatusNoContent || code == http.StatusNotModified {
		w.shouldGzip = false
		w.ResponseWriter.WriteHeader(code)
		return
	}

	w.shouldGzip = true
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Add("Vary", "Accept-Encoding")
	w.Header().Del("Content-Length")
	w.ResponseWriter.WriteHeader(code)
}

func (w *gzipResponseWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.shouldGzip {
		return w.writer.Write(b)
	}
	return w.ResponseWriter.Write(b)
}

func (w *gzipResponseWriter) Flush() {
	if w.shouldGzip && w.writer != nil {
		_ = w.writer.Flush()
	}
	if fl, ok := w.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func (w *gzipResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hj, ok := w.ResponseWriter.(http.Hijacker); ok {
		return hj.Hijack()
	}
	return nil, nil, fmt.Errorf("underlying ResponseWriter does not implement http.Hijacker")
}

// Unwrap exposes the underlying ResponseWriter so http.NewResponseController
// (e.g. SetWriteDeadline for long-running SSE / deploy endpoints) works through gzip.
func (w *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (s *Server) extendWriteDeadline(w http.ResponseWriter, d time.Duration) {
	rc := http.NewResponseController(w)
	if d <= 0 {
		_ = rc.SetWriteDeadline(time.Time{})
		return
	}
	_ = rc.SetWriteDeadline(time.Now().Add(d))
}

func (s *Server) gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Skip if client doesn't support gzip
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}

		// Skip WebSocket connections
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade") {
			next.ServeHTTP(w, r)
			return
		}

		gw := gzipWriterPool.Get().(*gzip.Writer)
		gw.Reset(w)
		defer func() {
			_ = gw.Close()
			gzipWriterPool.Put(gw)
		}()

		gzw := &gzipResponseWriter{
			ResponseWriter: w,
			writer:         gw,
		}
		next.ServeHTTP(gzw, r)
	})
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func (s *Server) writeError(w http.ResponseWriter, status int, msg string) {
	s.writeJSON(w, status, map[string]string{"error": msg})
}

// 常见弱口令黑名单：命中即视为仍在使用默认/弱密码。
var weakPasswords = map[string]bool{
	"admin123": true, "admin": true, "password": true, "123456": true,
	"admin888": true, "12345678": true, "root": true, "admin@123": true,
}

// isDefaultPassword 判断口令是否为空或属于常见弱口令。
func isDefaultPassword(pass string) bool {
	p := strings.TrimSpace(pass)
	return p == "" || weakPasswords[strings.ToLower(p)]
}

// getServerURL returns the canonical base URL (scheme://host) for the incoming request
func (s *Server) getServerURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	} else if strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		peer := peerIP(r)
		trustedProxy := !s.trustedProxies.empty() && s.trustedProxies.isTrusted(peer)
		localReverseProxy := s.trustedProxies.empty() && peer != nil && (peer.IsLoopback() || peer.IsPrivate())
		if trustedProxy || localReverseProxy {
			scheme = "https"
		}
	}
	return fmt.Sprintf("%s://%s", scheme, r.Host)
}

// getClientIP 返回请求的真实客户端 IP。
//
// 委托给 clientIP：只有在 TCP 对端属于显式配置的可信代理网段时，才采信
// CF-Connecting-IP / X-Forwarded-For。详见 proxytrust.go 的策略说明。
func (s *Server) getClientIP(r *http.Request) string {
	return s.clientIP(r)
}

// handleUserProxyTrafficDelta 当节点上报细粒度单订阅用户代理流量增量时触发，精准累加到对应的输出订阅配额中。
func (s *Server) handleUserProxyTrafficDelta(serverID string, deltas map[string]uint64) {
	if len(deltas) == 0 || s.subOutputRepo == nil {
		return
	}

	for outID, deltaBytes := range deltas {
		if deltaBytes == 0 {
			continue
		}
		out, err := s.subOutputRepo.GetByID(outID)
		if err != nil || out == nil || !out.Enabled {
			continue
		}

		// 检查每月自动重置配额
		_, _ = s.subOutputRepo.CheckAndAutoReset(out)

		_ = s.subOutputRepo.AddTrafficUsed(out.ID, int64(deltaBytes))
	}
}

// listLocalSubOutputs 返回所有已启用且纳入了本机自建节点的输出订阅列表，供流量统计与代理凭据派生共用。
func (s *Server) listLocalSubOutputs() []*model.SubscriptionOutput {
	if s.subOutputRepo == nil {
		return nil
	}
	outputs, err := s.subOutputRepo.List()
	if err != nil || len(outputs) == 0 {
		return nil
	}

	ruleEmbeds := make(map[string]bool)
	if s.subRuleRepo != nil {
		if rules, err := s.subRuleRepo.List(); err == nil {
			for _, r := range rules {
				if r != nil && r.EmbedLocalNodes {
					ruleEmbeds[r.ID] = true
				}
			}
		}
	}

	builtinSources := make(map[string]bool)
	if s.subSourceRepo != nil {
		if sources, err := s.subSourceRepo.List(); err == nil {
			for _, src := range sources {
				if src != nil && src.SourceType == model.SubSourceBuiltinXray {
					builtinSources[src.ID] = true
				}
			}
		}
	}

	var localOutputs []*model.SubscriptionOutput
	for _, out := range outputs {
		if out == nil || !out.Enabled {
			continue
		}
		includesLocal := false
		for _, ruleID := range out.RuleIDs {
			if ruleEmbeds[ruleID] {
				includesLocal = true
				break
			}
		}
		if !includesLocal {
			for _, srcID := range out.SourceIDs {
				if builtinSources[srcID] || srcID == "builtin_xray" {
					includesLocal = true
					break
				}
			}
		}
		if includesLocal {
			localOutputs = append(localOutputs, out)
		}
	}
	return localOutputs
}

// handleProxyTrafficDelta 当节点产生真实代理流量增量时触发，自动累加到包含该节点的订阅输出配额中。
func (s *Server) handleProxyTrafficDelta(serverID string, deltaBytes uint64) {
	if deltaBytes == 0 || s.subOutputRepo == nil {
		return
	}

	// 检查该服务器是否配置了自建代理节点
	if s.nodeRepo != nil {
		nodes, err := s.nodeRepo.ListByServerID(serverID)
		if err == nil && len(nodes) == 0 {
			return
		}
	}

	outputs := s.listLocalSubOutputs()
	if len(outputs) == 0 {
		return
	}

	needsSync := false
	for _, out := range outputs {
		// 检查每月自动重置配额
		_, _ = s.subOutputRepo.CheckAndAutoReset(out)

		wasBlocked := (out.TrafficLimitBytes > 0 && out.TrafficUsedBytes >= out.TrafficLimitBytes && out.OverQuotaAction == "block") ||
			(out.TrafficExpireAt != nil && time.Now().After(*out.TrafficExpireAt))

		_ = s.subOutputRepo.AddTrafficUsed(out.ID, int64(deltaBytes))

		nowBlocked := (out.TrafficLimitBytes > 0 && (out.TrafficUsedBytes+int64(deltaBytes)) >= out.TrafficLimitBytes && out.OverQuotaAction == "block")
		if !wasBlocked && nowBlocked {
			needsSync = true
		}
	}

	if needsSync {
		go s.SyncProxyClientsForAllServers(context.Background())
	}
}

// Plugin subsystem setters for custom initialization and test harnesses
func (s *Server) SetPluginRepo(repo *store.PluginRepository)       { s.pluginRepo = repo }
func (s *Server) SetPluginEngine(engine *plugin.PluginEngine)      { s.pluginEngine = engine }
func (s *Server) SetPluginMarket(m *market.CatalogClient)          { s.pluginMarket = m }
func (s *Server) SetPluginRepoManager(m *market.RepositoryManager) { s.pluginRepoManager = m }
func (s *Server) PluginRepoManager() *market.RepositoryManager     { return s.pluginRepoManager }
func (s *Server) SetMirrorManager(m *market.MirrorManager)         { s.mirrorManager = m }
func (s *Server) SetPluginInstaller(i *installer.PluginInstaller)  { s.pluginInstaller = i }

// getActiveSubClientsForServer 获取分配给指定服务器节点的所有有效输出订阅专属 VLESS clients
func (s *Server) getActiveSubClientsForServer(serverID string) []xray.VLESSClient {
	if s.nodeRepo == nil {
		return nil
	}

	nodes, err := s.nodeRepo.ListByServerID(serverID)
	if err != nil || len(nodes) == 0 {
		return nil
	}

	outputs := s.listLocalSubOutputs()
	if len(outputs) == 0 {
		return nil
	}

	now := time.Now()
	var clients []xray.VLESSClient
	seen := make(map[string]bool)

	for _, out := range outputs {
		// 检查每月自动重置配额
		if out.TrafficResetDay > 0 {
			if reset, _ := s.subOutputRepo.CheckAndAutoReset(out); reset {
				out.TrafficUsedBytes = 0
			}
		}

		// 检查是否过期
		if out.TrafficExpireAt != nil && now.After(*out.TrafficExpireAt) {
			continue
		}

		// 检查是否超额阻断
		if out.TrafficLimitBytes > 0 && out.TrafficUsedBytes >= out.TrafficLimitBytes && out.OverQuotaAction == "block" {
			continue
		}

		for _, n := range nodes {
			proto := strings.ToLower(string(n.Protocol))
			if !strings.Contains(proto, "vless") {
				continue
			}
			uuid := subscriber.DeriveSubClientUUID(out.ID, n.ID)
			if !seen[uuid] {
				seen[uuid] = true
				clients = append(clients, xray.VLESSClient{
					ID:    uuid,
					Flow:  "xtls-rprx-vision",
					Email: subscriber.SubClientUserTag(out.ID),
				})
			}
		}
	}

	return clients
}

// getActiveSingBoxUsersForServer 是 activeSingBoxUsersForNodes 的数据库版本，
// 供常规同步路径使用。修复流程会先轮换内存中的凭据再下发配置，因此必须使用
// 接受 nodes 参数的版本，否则派生用户仍会按旧密码计算，造成新一轮认证失败。
func (s *Server) getActiveSingBoxUsersForServer(serverID string) (realityUsers []singbox.SingBoxUser, hyUsers []singbox.SingBoxUser, anytlsUsers []singbox.SingBoxUser) {
	if s.nodeRepo == nil {
		return nil, nil, nil
	}
	nodes, err := s.nodeRepo.ListByServerID(serverID)
	if err != nil || len(nodes) == 0 {
		return nil, nil, nil
	}
	return s.activeSingBoxUsersForNodes(serverID, nodes)
}

func (s *Server) activeSingBoxUsersForNodes(serverID string, nodes []*model.XrayNode) (realityUsers []singbox.SingBoxUser, hyUsers []singbox.SingBoxUser, anytlsUsers []singbox.SingBoxUser) {
	if len(nodes) == 0 {
		return nil, nil, nil
	}

	outputs := s.listLocalSubOutputs()
	if len(outputs) == 0 {
		return nil, nil, nil
	}

	now := time.Now()
	seenUUID := make(map[string]bool)
	seenHyPass := make(map[string]bool)
	seenAnyPass := make(map[string]bool)

	for _, out := range outputs {
		// 检查每月自动重置配额
		if out.TrafficResetDay > 0 {
			if reset, _ := s.subOutputRepo.CheckAndAutoReset(out); reset {
				out.TrafficUsedBytes = 0
			}
		}

		if out.TrafficExpireAt != nil && now.After(*out.TrafficExpireAt) {
			continue
		}

		if out.TrafficLimitBytes > 0 && out.TrafficUsedBytes >= out.TrafficLimitBytes && out.OverQuotaAction == "block" {
			continue
		}

		tag := subscriber.SubClientUserTag(out.ID)

		for _, n := range nodes {
			proto := strings.ToLower(string(n.Protocol))
			isReality := strings.Contains(proto, "reality") || strings.Contains(proto, "vless")
			isHy2 := strings.Contains(proto, "hysteria")
			isAnyTLS := n.Protocol == model.ProtocolAnyTLS || proto == "anytls"

			if isReality {
				uuid := subscriber.DeriveSubClientUUID(out.ID, n.ID)
				if !seenUUID[uuid] {
					seenUUID[uuid] = true
					realityUsers = append(realityUsers, singbox.SingBoxUser{
						Name: tag,
						UUID: uuid,
						Flow: "xtls-rprx-vision",
					})
				}
			}

			if isHy2 {
				basePass, err := s.hysteriaBaseSecret(n)
				if err != nil {
					log.Printf("[代理同步] %v，跳过该订阅用户的派生", err)
					continue
				}
				pass := subscriber.DeriveSubClientPassword(out.ID, n.ID, basePass)
				if !seenHyPass[pass] {
					seenHyPass[pass] = true
					hyUsers = append(hyUsers, singbox.SingBoxUser{
						Name:     tag,
						Password: pass,
					})
				}
			}

			if isAnyTLS {
				basePass, err := s.passwordBaseSecret(n, "AnyTLS")
				if err != nil {
					log.Printf("[代理同步] %v，跳过该订阅用户的派生", err)
					continue
				}
				pass := subscriber.DeriveSubClientPassword(out.ID, n.ID, basePass)
				if !seenAnyPass[pass] {
					seenAnyPass[pass] = true
					anytlsUsers = append(anytlsUsers, singbox.SingBoxUser{
						Name:     tag,
						Password: pass,
					})
				}
			}
		}
	}

	return realityUsers, hyUsers, anytlsUsers
}

// hysteriaBaseSecret 返回 Hysteria2 的 base secret，供核心侧派生订阅专有密码。
func (s *Server) hysteriaBaseSecret(n *model.XrayNode) (string, error) {
	return s.passwordBaseSecret(n, "Hysteria2")
}

func (s *Server) passwordBaseSecret(n *model.XrayNode, label string) (string, error) {
	if n.ShareLink != "" {
		if parsed, err := subscriber.ParseURI(n.ShareLink); err == nil && parsed.Params != nil {
			if pwd := strings.TrimSpace(parsed.Params["password"]); pwd != "" {
				return pwd, nil
			}
		}
	}
	if len(n.CredentialEncrypted) > 0 && s.crypto != nil {
		pwd, err := s.crypto.DecryptString(n.CredentialEncrypted)
		if err != nil {
			return "", fmt.Errorf("节点 %q %s 密码解密失败: %w", nodeLabel(n), label, err)
		}
		if strings.TrimSpace(pwd) != "" {
			return strings.TrimSpace(pwd), nil
		}
	}
	return "", fmt.Errorf("节点 %q %s base secret 为空（分享链接与数据库均无可用密码）", nodeLabel(n), label)
}

// nodeLabel 为日志提供稳定可读的节点标识（XrayNode 没有 Name 字段）。
func nodeLabel(n *model.XrayNode) string {
	if n == nil {
		return "<nil>"
	}
	label := string(n.Protocol)
	if n.ListenPort > 0 {
		label += fmt.Sprintf(":%d", n.ListenPort)
	}
	if n.ID != "" {
		label += " (" + n.ID + ")"
	}
	return label
}

// syncNodeSecret 解密节点凭据。历史上这里用 `privKey, _ = DecryptString(...)` 吞掉错误，
// 解密失败时静默写入空私钥/空密码，轻则配置生成失败被丢弃、重则以错误凭据覆盖线上配置，
// 客户端表现为「节点全部连不上」而服务端毫无日志。现在任何解密失败都硬失败并上报。
func (s *Server) syncNodeSecret(label string, encrypted []byte, shareLink, shareParam string) (string, error) {
	if len(encrypted) > 0 && s.crypto != nil {
		v, err := s.crypto.DecryptString(encrypted)
		if err != nil {
			return "", fmt.Errorf("%s 解密失败: %w", label, err)
		}
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), nil
		}
	}
	// 老数据可能只有分享链接里保存了明文凭据（4d0b546 之后的兜底逻辑）。
	if shareLink != "" && shareParam != "" {
		if parsed, err := subscriber.ParseURI(shareLink); err == nil && parsed.Params != nil {
			if v := strings.TrimSpace(parsed.Params[shareParam]); v != "" {
				return v, nil
			}
		}
	}
	return "", fmt.Errorf("%s 为空且分享链接无可用兜底", label)
}

// validateRealityIdentity 校验服务端即将写入的 Reality 私钥与订阅分发的公钥是同一对，
// 且 short-id / SNI 与分享链接一致。REALITY 在 TLS 握手阶段就完成认证，
// 任何一处不一致都会让客户端收到 "REALITY: processed invalid connection"，
// 与用户 UUID 无关——因此必须在覆盖线上配置之前拦截。
func validateRealityIdentity(n *model.XrayNode, privKey string, params map[string]string) error {
	recorded := strings.TrimSpace(n.PublicKey)
	pbk := strings.TrimSpace(params["pbk"])
	// 老数据可能没有记录公钥（只有私钥），无法做密钥对交叉校验；此时跳过该检查，
	// 但 short-id / SNI 仍照常校验，避免把「完全无校验」当成兼容策略。
	if recorded != "" || pbk != "" {
		derived, err := xray.DerivePublicKeyFromPrivate(privKey)
		if err != nil {
			return fmt.Errorf("节点 %q Reality 私钥无效: %w", nodeLabel(n), err)
		}
		if recorded != "" && !strings.EqualFold(recorded, derived) {
			return fmt.Errorf("节点 %q Reality 私钥与记录公钥不匹配（私钥推导=%s，记录=%s），拒绝覆盖线上配置",
				nodeLabel(n), derived, recorded)
		}
		if pbk != "" && !strings.EqualFold(pbk, derived) {
			return fmt.Errorf("节点 %q Reality 私钥与订阅公钥不匹配（私钥推导=%s，订阅=%s），拒绝覆盖线上配置",
				nodeLabel(n), derived, pbk)
		}
	}
	if sid := strings.TrimSpace(params["sid"]); sid != "" && strings.TrimSpace(n.ShortID) != "" &&
		!strings.EqualFold(sid, strings.TrimSpace(n.ShortID)) {
		return fmt.Errorf("节点 %q Reality short-id 不一致（线上=%s，订阅=%s），拒绝覆盖线上配置",
			nodeLabel(n), n.ShortID, sid)
	}
	if sni := strings.TrimSpace(params["sni"]); sni != "" && strings.TrimSpace(n.ServerName) != "" &&
		!strings.EqualFold(sni, strings.TrimSpace(n.ServerName)) {
		return fmt.Errorf("节点 %q Reality SNI 不一致（线上=%s，订阅=%s），拒绝覆盖线上配置",
			nodeLabel(n), n.ServerName, sni)
	}
	return nil
}

func (s *Server) syncSingBoxNodes(ctx context.Context, serverID string, nodes []*model.XrayNode, runner func(string) (string, error)) error {
	return s.syncSingBoxNodesWithWARP(ctx, serverID, nodes, nil, runner)
}

func (s *Server) syncSingBoxNodesWithWARP(ctx context.Context, serverID string, nodes []*model.XrayNode, warpOverride *model.ServerWARPConfig, runner func(string) (string, error)) error {
	realityUsers, hyUsers, anytlsUsers := s.activeSingBoxUsersForNodes(serverID, nodes)
	var realities []singbox.RealityInboundOptions
	var hysterias []singbox.Hysteria2InboundOptions
	var anytlsList []singbox.AnyTLSInboundOptions

	for _, n := range nodes {
		proto := strings.ToLower(string(n.Protocol))
		switch {
		case n.Protocol == model.ProtocolVLESSReality || strings.Contains(proto, "reality"):
			privKey, err := s.syncNodeSecret("Reality 私钥", n.PrivateKeyEncrypted, "", "")
			if err != nil {
				return fmt.Errorf("节点 %s: %w", nodeLabel(n), err)
			}
			params := map[string]string{}
			if n.ShareLink != "" {
				if parsed, err := subscriber.ParseURI(n.ShareLink); err == nil && parsed.Params != nil {
					params = parsed.Params
				}
			}
			if err := validateRealityIdentity(n, privKey, params); err != nil {
				return err
			}
			realities = append(realities, singbox.RealityInboundOptions{
				Port:       n.ListenPort,
				UUID:       n.UUID,
				Flow:       "xtls-rprx-vision",
				ServerName: n.ServerName,
				PrivateKey: privKey,
				ShortID:    n.ShortID,
				ExtraUsers: realityUsers,
			})
		case n.Protocol == model.ProtocolHysteria2 || strings.Contains(proto, "hysteria"):
			pwd, err := s.hysteriaBaseSecret(n)
			if err != nil {
				return fmt.Errorf("节点 %s: %w", nodeLabel(n), err)
			}
			tlsName := n.ServerName
			if tlsName == "" {
				tlsName = n.Domain
			}
			hysterias = append(hysterias, singbox.Hysteria2InboundOptions{
				Port:            n.ListenPort,
				Password:        pwd,
				ServerName:      tlsName,
				CertificatePath: "/usr/local/etc/sing-box/tls.crt",
				KeyPath:         "/usr/local/etc/sing-box/tls.key",
				ExtraUsers:      hyUsers,
			})
		case n.Protocol == model.ProtocolAnyTLS || proto == "anytls":
			pwd, err := s.passwordBaseSecret(n, "AnyTLS")
			if err != nil {
				return fmt.Errorf("节点 %s: %w", nodeLabel(n), err)
			}
			tlsName := n.ServerName
			if tlsName == "" {
				tlsName = n.Domain
			}
			anytlsList = append(anytlsList, singbox.AnyTLSInboundOptions{
				Port:            n.ListenPort,
				Password:        pwd,
				ServerName:      tlsName,
				CertificatePath: "/usr/local/etc/sing-box/tls.crt",
				KeyPath:         "/usr/local/etc/sing-box/tls.key",
				ExtraUsers:      anytlsUsers,
			})
		}
	}

	if len(realities) == 0 && len(hysterias) == 0 && len(anytlsList) == 0 {
		return nil
	}
	warpCfg := warpOverride
	if warpCfg == nil && s.serverRepo != nil {
		warpCfg, _ = s.serverRepo.GetWARPConfig(serverID, s.crypto)
	}
	newCfg, err := singbox.GenerateConfig(singbox.ConfigOptions{
		Realities:   realities,
		Hysterias:   hysterias,
		AnyTLSSlice: anytlsList,
		WARP:        warpCfg,
	})
	if err != nil {
		return fmt.Errorf("生成 sing-box 配置失败: %w", err)
	}

	applyScript := fmt.Sprintf(`
set -e
TMPDIR=/tmp/qy_singbox_test
mkdir -p "$TMPDIR"
cat << 'EOF' > "$TMPDIR/config.json"
%s
EOF
if [ -x /usr/local/bin/sing-box ]; then
    if ! CHECK_OUT=$(/usr/local/bin/sing-box check -c "$TMPDIR/config.json" 2>&1); then
        echo "QY_CHECK_FAILED: $CHECK_OUT" >&2
        rm -rf "$TMPDIR"
        exit 1
    fi
fi
if cmp -s "$TMPDIR/config.json" /usr/local/etc/sing-box/config.json 2>/dev/null; then
    echo "QY_CONFIG_UNCHANGED"
    rm -rf "$TMPDIR"
    exit 0
fi
cp -f "$TMPDIR/config.json" /usr/local/etc/sing-box/config.json
chmod 600 /usr/local/etc/sing-box/config.json
rm -rf "$TMPDIR"
systemctl reload sing-box 2>/dev/null || systemctl restart sing-box 2>/dev/null || rc-service sing-box restart 2>/dev/null || pkill -HUP -x sing-box 2>/dev/null || true
`, newCfg)
	out, err := runner(applyScript)
	if err != nil {
		return fmt.Errorf("下发 sing-box 配置失败: %w（输出: %s）", err, out)
	}
	if strings.Contains(out, "QY_CHECK_FAILED") {
		return fmt.Errorf("sing-box check 未通过: %s", out)
	}
	if !strings.Contains(out, "QY_CONFIG_UNCHANGED") {
		log.Printf("[代理同步] 服务器 %s 的 sing-box 配置已更新并重载", serverID)
	}
	return nil
}

func (s *Server) syncXrayNodes(ctx context.Context, srv *model.Server, rawCred string, nodes []*model.XrayNode, runner func(string) (string, error)) error {
	return s.syncXrayNodesWithWARP(ctx, srv, rawCred, nodes, nil, runner)
}

func (s *Server) syncXrayNodesWithWARP(ctx context.Context, srv *model.Server, rawCred string, nodes []*model.XrayNode, warpOverride *model.ServerWARPConfig, runner func(string) (string, error)) error {
	extraClients := s.getActiveSubClientsForServer(srv.ID)
	warpCfg := warpOverride
	if warpCfg == nil && s.serverRepo != nil {
		warpCfg, _ = s.serverRepo.GetWARPConfig(srv.ID, s.crypto)
	}
	var errs []error
	for _, n := range nodes {
		if n.Protocol != model.ProtocolVLESSReality && n.Protocol != model.ProtocolVLESS {
			continue
		}
		privKey := ""
		if len(n.PrivateKeyEncrypted) > 0 && s.crypto != nil {
			var err error
			privKey, err = s.crypto.DecryptString(n.PrivateKeyEncrypted)
			if err != nil {
				errs = append(errs, fmt.Errorf("节点 %s Reality 私钥解密失败: %w", nodeLabel(n), err))
				continue
			}
		}
		newCfg, err := xray.GenerateRealityConfigWithOptions(xray.RealityConfigOptions{
			Port:         n.ListenPort,
			UUID:         n.UUID,
			DestSNI:      n.ServerName,
			PrivateKey:   privKey,
			ShortID:      n.ShortID,
			ExtraClients: extraClients,
			WARP:         warpCfg,
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("节点 %s 生成 Xray 配置失败: %w", nodeLabel(n), err))
			continue
		}
		if _, err := xray.UpdateServerXrayConfig(ctx, srv, rawCred, newCfg, true, runner); err != nil {
			errs = append(errs, fmt.Errorf("节点 %s 下发 Xray 配置失败: %w", nodeLabel(n), err))
		}
	}
	return errors.Join(errs...)
}

// SyncProxyClientsForServer 动态同步指定服务器上代理核心（Xray/Sing-box）的各订阅输出专属客户端凭据，并平滑热重载。
// 主机离线/服务器不存在属于预期情况，按历史行为静默跳过；需要明确失败原因的调用方请使用 Strict 版本。
func (s *Server) SyncProxyClientsForServer(ctx context.Context, serverID string) error {
	return s.syncProxyClientsForServer(ctx, serverID, false)
}

// SyncProxyClientsForServerStrict 与 SyncProxyClientsForServer 相同，但主机不可达、
// 服务器不存在、节点为空等都会返回明确错误，供「一键修复」等需要向用户报告结果的流程使用。
func (s *Server) SyncProxyClientsForServerStrict(ctx context.Context, serverID string) error {
	return s.syncProxyClientsForServer(ctx, serverID, true)
}

func (s *Server) syncProxyClientsForServer(ctx context.Context, serverID string, strict bool) error {
	if s.serverRepo == nil || s.nodeRepo == nil {
		if strict {
			return fmt.Errorf("服务未初始化节点仓储，无法同步")
		}
		return nil
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		if strict {
			if err != nil {
				return fmt.Errorf("读取服务器 %s 失败: %w", serverID, err)
			}
			return fmt.Errorf("服务器 %s 不存在", serverID)
		}
		return nil
	}

	// 仅在 Agent 在线或配置了 SSH 凭据时执行同步
	runner, rawCred, err := s.getRunnerAndCred(ctx, srv)
	if err != nil {
		if strict {
			return fmt.Errorf("服务器 %s 无法连接: %w", serverID, err)
		}
		return nil // 主机暂时无法连接，等待后续上线时同步
	}
	// Agent 离线但配置了 SSH 时，getRunnerAndCred 只返回凭据而不返回 runner；
	// 这里必须适配成可执行脚本的 runner，否则 sing-box 下发会空调用。
	runner = singBoxScriptRunner(ctx, srv, rawCred, runner)
	if runner == nil {
		if strict {
			return fmt.Errorf("服务器 %s 没有可用的脚本执行通道", serverID)
		}
		return nil
	}

	nodes, err := s.nodeRepo.ListByServerID(serverID)
	if err != nil || len(nodes) == 0 {
		if strict {
			if err != nil {
				return fmt.Errorf("读取服务器 %s 节点失败: %w", serverID, err)
			}
			return fmt.Errorf("服务器 %s 没有可同步的节点", serverID)
		}
		return nil
	}

	return s.applyProxyClients(ctx, srv, runner, rawCred, nodes)
}

// applyProxyClients 按节点实际 Core 分流并下发配置。nodes 可以是数据库中的节点，
// 也可以是修复流程中已轮换凭据但尚未落库的节点——这是保证「先下发、后落库」的关键。
// 单台主机只运行一个代理核心（sing-box 或 xray）。若主机部署了 Hysteria2 或有节点属于 sing-box，
// 则整台主机统一由 sing-box 承载并下发（包含 Reality 入站），避免双协议主机被拆散导致配置漏下发或核心冲突。
func (s *Server) applyProxyClients(ctx context.Context, srv *model.Server, runner func(string) (string, error), rawCred string, nodes []*model.XrayNode) error {
	hasSingBox := false
	for _, n := range nodes {
		if n.Core == model.ProxyCoreSingBox || n.Protocol == model.ProtocolHysteria2 || n.Protocol == model.ProtocolAnyTLS || strings.Contains(strings.ToLower(string(n.Protocol)), "hysteria") {
			hasSingBox = true
			break
		}
	}

	var singBoxNodes, xrayNodes []*model.XrayNode
	if hasSingBox {
		for _, n := range nodes {
			n.Core = model.ProxyCoreSingBox
			singBoxNodes = append(singBoxNodes, n)
		}
	} else {
		for _, n := range nodes {
			xrayNodes = append(xrayNodes, n)
		}
	}

	var errs []error
	if len(singBoxNodes) > 0 {
		if err := s.syncSingBoxNodes(ctx, srv.ID, singBoxNodes, runner); err != nil {
			errs = append(errs, err)
		}
	}
	if len(xrayNodes) > 0 {
		if err := s.syncXrayNodes(ctx, srv, rawCred, xrayNodes, runner); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// SyncProxyClientsForAllServers 遍历所有配置了自建节点的服务器，并发同步最新的专属客户端凭据。
func (s *Server) SyncProxyClientsForAllServers(ctx context.Context) {
	if s.serverRepo == nil {
		return
	}
	servers, err := s.serverRepo.List()
	if err != nil || len(servers) == 0 {
		return
	}
	for _, srv := range servers {
		if srv == nil {
			continue
		}
		serverID := srv.ID
		go func(sid string) {
			timeoutCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := s.SyncProxyClientsForServer(timeoutCtx, sid); err != nil {
				log.Printf("[代理同步] 服务器 %s 同步失败: %v", sid, err)
			}
		}(serverID)
	}
}
