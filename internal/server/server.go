package server

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-xray/internal/cloudflare"
	"qy-xray/internal/config"
	"qy-xray/internal/ddns"
	"qy-xray/internal/model"
	"qy-xray/internal/probe"
	"qy-xray/internal/ssh"
	"qy-xray/internal/store"
	"qy-xray/internal/subscriber"
	"qy-xray/internal/xray"
	"qy-xray/web"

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

// Server represents the QY-XRAY core backend HTTP/WS service
type Server struct {
	cfg          Config
	version      string
	serverRepo   *store.ServerRepository
	nodeRepo     *store.NodeRepository
	settingsRepo *store.SettingsRepository
	crypto       *config.CryptoService
	probeManager *probe.Manager
	deployer     *xray.DeployOrchestrator
	ddnsManager  *ddns.Manager
	subManager         *subscriber.Manager
	subSourceRepo      *store.SubscriptionSourceRepo
	subRuleRepo        *store.ConversionRuleRepo
	subOutputRepo      *store.SubscriptionOutputRepo
	subCacheRepo       *store.SubCacheRepo
	subProfileRepo     *store.SubProfileRepo
	subRateLimiter     *subLimiter
	trustedProxies     *proxyTrust
	loginGuard         *loginGuard
	authKey            []byte
	agentHub           *AgentHub
	qualityTester      *probe.IPQualityTester
	qualityCache       sync.Map // serverID -> *model.IPQualityResult
	portChecker        *probe.PortChecker
	lastUpgradeAttempt sync.Map // serverID -> time.Time
	lastDeployLogs     sync.Map // serverID -> []string
	lastAutoDiskClean  sync.Map // serverID -> time.Time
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

	// 订阅转换：源 / 规则 / 输出 / 缓存 / 整形方案 五张表的仓储与后台刷新管理器
	subSourceRepo := store.NewSubscriptionSourceRepo(db, crypto)
	subRuleRepo := store.NewConversionRuleRepo(db)
	subOutputRepo := store.NewSubscriptionOutputRepo(db)
	subCacheRepo := store.NewSubCacheRepo(db)
	subProfileRepo := store.NewSubProfileRepo(db)
	subMgr := subscriber.NewManager(subSourceRepo, subRuleRepo, subOutputRepo, subCacheRepo, nodeRepo, subProfileRepo)

	srv := &Server{
		cfg:            cfg,
		version:        ver,
		serverRepo:     serverRepo,
		nodeRepo:       nodeRepo,
		settingsRepo:   settingsRepo,
		crypto:         crypto,
		probeManager:   probeManager,
		deployer:       xray.NewDeployOrchestrator(),
		ddnsManager:    dnsMgr,
		subManager:     subMgr,
		subSourceRepo:  subSourceRepo,
		subRuleRepo:    subRuleRepo,
		subOutputRepo:  subOutputRepo,
		subCacheRepo:   subCacheRepo,
		subProfileRepo: subProfileRepo,
		subRateLimiter: newSubLimiter(),
		trustedProxies: newProxyTrust(cfg.TrustedProxies),
		loginGuard:     newLoginGuard(),
		authKey:        authKey,
		agentHub:       NewAgentHub(),
		qualityTester:  probe.NewIPQualityTester(),
		portChecker:    probe.NewPortChecker(),
	}
	dnsMgr.SetChangeHook(srv.notifyDDNSChange)
	subMgr.SetChangeHook(srv.notifySubChange)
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
	s.ddnsManager.Start(ctx)
	s.subManager.Start(ctx)
}

// Router configures and returns the HTTP mux handler
func (s *Server) Router() http.Handler {
	mux := http.NewServeMux()

	// Auth Public Routes
	mux.HandleFunc("/api/v1/auth/login", s.handleAuthLogin)
	mux.HandleFunc("/api/v1/auth/status", s.handleAuthStatus)
	mux.HandleFunc("/api/v1/auth/logout", s.handleAuthLogout)

	// Agent C/S Routes
	mux.HandleFunc("/install.sh", s.handleAgentInstallScript)
	mux.HandleFunc("/api/v1/agent/install.sh", s.handleAgentInstallScript)
	mux.HandleFunc("/api/v1/agent/bin/", s.handleAgentBinaryDownload)
	mux.HandleFunc("/api/v1/agent/report", s.handleAgentReport)
	mux.HandleFunc("/api/v1/agent/install-info", s.handleAgentInstallInfo)
	mux.HandleFunc("/api/v1/agent/ws", s.handleAgentControlWS)

	// REST API Routes (Protected)
	mux.HandleFunc("/api/v1/overview", s.handleOverview)
	mux.HandleFunc("/api/v1/servers", s.handleServers)
	mux.HandleFunc("/api/v1/servers/", s.handleServerByID)
	mux.HandleFunc("/api/v1/settings/cloudflare", s.handleCloudflareSettings)
	mux.HandleFunc("/api/v1/settings/cloudflare/verify", s.handleVerifyCloudflareToken)
	mux.HandleFunc("/api/v1/ddns", s.handleDDNSConfig)
	mux.HandleFunc("/api/v1/ddns/sync", s.handleDDNSSync)
	mux.HandleFunc("/api/v1/network/connectivity-check", s.handleNetworkConnectivityCheck)

	// Subscription Conversion Admin Routes (Protected)
	mux.HandleFunc("/api/v1/subscriptions/sources", s.handleSubSources)
	mux.HandleFunc("/api/v1/subscriptions/sources/", s.handleSubSourceByID)
	mux.HandleFunc("/api/v1/subscriptions/rules", s.handleSubRules)
	mux.HandleFunc("/api/v1/subscriptions/rules/", s.handleSubRuleByID)
	mux.HandleFunc("/api/v1/subscriptions/profiles", s.handleSubProfiles)
	mux.HandleFunc("/api/v1/subscriptions/profiles/", s.handleSubProfileByID)
	mux.HandleFunc("/api/v1/subscriptions/outputs", s.handleSubOutputs)
	mux.HandleFunc("/api/v1/subscriptions/outputs/", s.handleSubOutputByID)
	mux.HandleFunc("/api/v1/subscriptions/export", s.handleSubExport)
	mux.HandleFunc("/api/v1/subscriptions/import", s.handleSubImport)

	// WebSocket Routes (Protected)
	mux.HandleFunc("/ws/metrics", s.handleWSMetrics)
	mux.HandleFunc("/ws/tty", s.handleWSTTY)

	// Public Subscription Endpoint (Token in path; clients cannot set headers)
	mux.HandleFunc("/sub/", s.handleSubPublic)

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

	// If Content-Encoding is already set (e.g. static assets pre-gzipped) or status is No Content/Not Modified, skip gzip
	if w.Header().Get("Content-Encoding") != "" || code == http.StatusNoContent || code == http.StatusNotModified {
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
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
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
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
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

// GET /api/v1/overview
func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	ov, err := s.probeManager.GetGlobalOverview()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, ov)
}

// GET & POST /api/v1/servers
func (s *Server) handleServers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		sws, err := s.probeManager.GetAllServersWithStats()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if sws == nil {
			sws = []*model.ServerWithStats{}
		}
		s.writeJSON(w, http.StatusOK, sws)

	case http.MethodPost:
		s.writeError(w, http.StatusBadRequest, "已移除 SSH 账号密码连接方式，请在目标 VPS 执行命令行一键安装 Agent 自动注册节点")
		return

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// /api/v1/servers/:id and /api/v1/servers/:id/deploy
func (s *Server) handleServerByID(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/servers/")
	parts := strings.Split(path, "/")
	serverID := parts[0]
	if serverID == "" {
		s.writeError(w, http.StatusBadRequest, "Missing server ID")
		return
	}

	// Route: POST /api/v1/servers/:id/deploy
	if len(parts) >= 2 && parts[1] == "deploy" {
		s.handleDeploy(w, r, serverID)
		return
	}

	// Route: POST /api/v1/servers/:id/upgrade-agent
	if len(parts) >= 2 && parts[1] == "upgrade-agent" {
		s.handleUpgradeAgent(w, r, serverID)
		return
	}

	// Route: GET & POST /api/v1/servers/:id/quality-test
	if len(parts) >= 2 && parts[1] == "quality-test" {
		s.handleQualityTest(w, r, serverID)
		return
	}

	// Route: POST /api/v1/servers/:id/connectivity-check
	if len(parts) >= 2 && parts[1] == "connectivity-check" {
		s.handleServerConnectivityCheck(w, r, serverID)
		return
	}

	// Route: GET /api/v1/servers/:id/logs
	if len(parts) >= 2 && parts[1] == "logs" {
		s.handleServerLogs(w, r, serverID)
		return
	}

	// Route: POST /api/v1/servers/:id/clean-disk
	if len(parts) >= 2 && parts[1] == "clean-disk" {
		s.handleServerCleanDisk(w, r, serverID)
		return
	}

	// Route: GET & POST /api/v1/servers/:id/location-shield
	if len(parts) >= 2 && parts[1] == "location-shield" {
		s.handleLocationShield(w, r, serverID)
		return
	}

	// Route: POST /api/v1/servers/:id/songzhong-inject
	if len(parts) >= 2 && parts[1] == "songzhong-inject" {
		s.handleSongzhongInject(w, r, serverID)
		return
	}

	// Route: /api/v1/servers/:id/xray/*
	if len(parts) >= 2 && parts[1] == "xray" {
		if len(parts) >= 3 {
			switch parts[2] {
			case "deploy":
				s.handleDeploy(w, r, serverID)
				return
			case "modify", "update":
				s.handleXrayModifyNode(w, r, serverID)
				return
			case "action":
				s.handleXrayAction(w, r, serverID)
				return
			case "probe":
				s.handleXrayProbe(w, r, serverID)
				return
			case "config":
				if r.Method == http.MethodGet {
					s.handleXrayInspect(w, r, serverID)
					return
				} else if r.Method == http.MethodPut || r.Method == http.MethodPost {
					s.handleXrayUpdateConfig(w, r, serverID)
					return
				}
				s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
				return
			case "inspect":
				s.handleXrayInspect(w, r, serverID)
				return
			}
		} else {
			if r.Method == http.MethodDelete {
				s.handleXrayUninstall(w, r, serverID)
				return
			}
		}
	}

	switch r.Method {
	case http.MethodGet:
		srv, err := s.serverRepo.GetByID(serverID)
		if err != nil || srv == nil {
			s.writeError(w, http.StatusNotFound, "Server not found")
			return
		}
		stats := s.probeManager.GetStats(serverID)
		node, _ := s.nodeRepo.GetByServerID(serverID)
		s.writeJSON(w, http.StatusOK, model.ServerWithStats{Server: *srv, Stats: stats, Node: node})

	case http.MethodPut, http.MethodPost:
		var req struct {
			Name         string            `json:"name"`
			NetworkType  model.NetworkType `json:"network_type"`
			NATPortRange string            `json:"nat_port_range"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
			return
		}

		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			s.writeError(w, http.StatusBadRequest, "服务器别名不能为空")
			return
		}

		srv, err := s.serverRepo.GetByID(serverID)
		if err != nil || srv == nil {
			s.writeError(w, http.StatusNotFound, "服务器不存在")
			return
		}

		srv.Name = req.Name
		if req.NetworkType != "" {
			srv.NetworkType = req.NetworkType
			// 用户明确指定单栈网络类型时，清理不可用单栈并同步主机地址
			if srv.NetworkType == model.NetworkTypeIPv6Only {
				srv.DetectedIPv4 = ""
				if srv.DetectedIPv6 != "" {
					srv.Host = srv.DetectedIPv6
				}
			} else if srv.NetworkType == model.NetworkTypeIPv4Only || srv.NetworkType == model.NetworkTypeIPv4NAT {
				srv.DetectedIPv6 = ""
				if srv.DetectedIPv4 != "" {
					srv.Host = srv.DetectedIPv4
				}
			}
		}
		srv.NATPortRange = strings.TrimSpace(req.NATPortRange)

		if srv.NetworkType == model.NetworkTypeIPv4NAT && srv.NATPortRange != "" {
			if _, err := model.ParseNATPortRange(srv.NATPortRange); err != nil {
				s.writeError(w, http.StatusBadRequest, "NAT 端口范围格式无效: "+err.Error())
				return
			}
		}

		if err := s.serverRepo.Update(srv); err != nil {
			s.writeError(w, http.StatusInternalServerError, "更新服务器记录失败: "+err.Error())
			return
		}

		s.writeJSON(w, http.StatusOK, srv)

	case http.MethodDelete:
		result := s.purgeServer(r, serverID)
		if result.Fatal != "" {
			s.writeError(w, http.StatusInternalServerError, result.Fatal)
			return
		}
		s.writeJSON(w, http.StatusOK, result)

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// PurgeStep records the outcome of a single teardown stage so the caller can
// report precisely what was cleaned and what may still linger on the host.
type PurgeStep struct {
	Stage  string `json:"stage"`
	Status string `json:"status"` // "done" | "skipped" | "failed"
	Detail string `json:"detail,omitempty"`
}

// PurgeResult is the full teardown report returned to the client.
type PurgeResult struct {
	Message  string      `json:"message"`
	Steps    []PurgeStep `json:"steps"`
	Warnings []string    `json:"warnings,omitempty"`
	Fatal    string      `json:"-"`
}

// purgeServer performs a full dual-sided teardown for a host: remote Xray
// service, remote qy-agent probe, Cloudflare DNS records, then local records.
//
// Ordering matters. Xray must go first because removing the agent tears down
// the very channel used to reach the host. A failing stage never aborts the
// remaining ones — a host that cannot be reached must still lose its DNS
// records and database entries, otherwise it lingers as a dead entry forever.
func (s *Server) purgeServer(r *http.Request, serverID string) *PurgeResult {
	result := &PurgeResult{}

	// Honour the legacy opt-out, but default to a full cleanup.
	cleanDNS := true
	if raw := r.URL.Query().Get("clean_dns"); raw != "" {
		cleanDNS = raw == "true"
	}
	uninstallAgent := r.URL.Query().Get("uninstall_agent") != "false"

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		result.Fatal = "服务器不存在"
		return result
	}
	node, _ := s.nodeRepo.GetByServerID(serverID)

	// --- Remote teardown -----------------------------------------------------
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()

	reachable := false
	runner, rawCred, credErr := s.getRunnerAndCred(ctx, srv)
	if credErr == nil && (runner != nil || rawCred != "") {
		reachable = true
	}

	if node != nil {
		if reachable {
			if err := s.deployer.Uninstall(ctx, srv, rawCred, runner); err != nil {
				result.Steps = append(result.Steps, PurgeStep{"xray", "failed", err.Error()})
				result.Warnings = append(result.Warnings, "Xray 远端卸载失败: "+err.Error())
			} else {
				result.Steps = append(result.Steps, PurgeStep{"xray", "done", "服务、配置与二进制已清理"})
			}
		} else {
			result.Steps = append(result.Steps, PurgeStep{"xray", "skipped", "主机失联，无法远程卸载"})
			result.Warnings = append(result.Warnings,
				"主机当前失联，Xray 服务与配置可能仍残留在远端，恢复连接后需手动清理")
		}
	} else {
		result.Steps = append(result.Steps, PurgeStep{"xray", "skipped", "该主机未部署 Xray 扩展"})
	}

	if uninstallAgent {
		// Only reachable through SSH at this point: an agent asked to delete
		// itself loses the channel before confirming, so require SSH creds.
		if rawCred != "" {
			if err := s.deployer.UninstallAgent(ctx, srv, rawCred, nil); err != nil {
				result.Steps = append(result.Steps, PurgeStep{"agent", "failed", err.Error()})
				result.Warnings = append(result.Warnings, "Agent 远端卸载失败: "+err.Error())
			} else {
				result.Steps = append(result.Steps, PurgeStep{"agent", "done", "探针服务、二进制与配置目录已清理"})
			}
		} else if runner != nil {
			// Fire-and-forget through the agent's own channel, detached so the
			// teardown survives the connection dropping mid-command.
			if err := s.deployer.UninstallAgent(ctx, srv, "", runner); err != nil {
				result.Steps = append(result.Steps, PurgeStep{"agent", "failed", err.Error()})
				result.Warnings = append(result.Warnings, "Agent 卸载指令下发失败: "+err.Error())
			} else {
				result.Steps = append(result.Steps, PurgeStep{"agent", "done", "探针自卸载指令已下发（主机将脱离纳管）"})
			}
		} else {
			result.Steps = append(result.Steps, PurgeStep{"agent", "skipped", "主机失联且无 SSH 凭据，无法卸载探针"})
			result.Warnings = append(result.Warnings,
				"主机失联且未配置 SSH 凭据，qy-agent 探针仍可能运行，需登录主机手动卸载")
		}
	} else {
		result.Steps = append(result.Steps, PurgeStep{"agent", "skipped", "调用方选择保留探针"})
	}

	// --- Cloudflare DNS ------------------------------------------------------
	switch {
	case !cleanDNS:
		result.Steps = append(result.Steps, PurgeStep{"dns", "skipped", "调用方选择保留解析记录"})
	case node == nil || node.Domain == "":
		result.Steps = append(result.Steps, PurgeStep{"dns", "skipped", "该主机未绑定子域名"})
	default:
		detail, err := s.deleteNodeDNSRecords(node)
		if err != nil {
			result.Steps = append(result.Steps, PurgeStep{"dns", "failed", err.Error()})
			result.Warnings = append(result.Warnings,
				"Cloudflare 解析记录清理失败，请手动核对: "+node.Domain)
		} else {
			result.Steps = append(result.Steps, PurgeStep{"dns", "done", "已删除 " + detail})
		}
	}

	// --- Local records & in-memory state -------------------------------------
	// Delete the node explicitly rather than leaning on ON DELETE CASCADE: the
	// cascade depends on a per-connection SQLite pragma, so an explicit delete
	// guarantees no orphaned node (and its share link) survives.
	if err := s.nodeRepo.DeleteByServerID(serverID); err != nil {
		result.Fatal = "删除本地节点记录失败: " + err.Error()
		return result
	}
	if err := s.serverRepo.Delete(serverID); err != nil {
		result.Fatal = "删除本地主机记录失败: " + err.Error()
		return result
	}
	result.Steps = append(result.Steps, PurgeStep{"database", "done", "主机与节点记录已删除"})

	// Release runtime state so a deleted host leaves no residue behind.
	s.probeManager.ForgetServer(serverID)
	s.qualityCache.Delete(serverID)
	s.lastDeployLogs.Delete(serverID)
	s.lastUpgradeAttempt.Delete(serverID)
	s.agentHub.CloseAllAgentSessions(serverID, "主机已被系统移除")

	result.Message = "主机已删除，远端服务与关联解析已清理"
	if len(result.Warnings) > 0 {
		result.Message = "主机已从控制台移除，但存在未完全清理的残留，请查看警告"
	}
	return result
}

// deleteNodeDNSRecords removes the A/AAAA records bound to a node, falling back
// to a lookup by record name when the stored IDs are missing.
func (s *Server) deleteNodeDNSRecords(node *model.XrayNode) (string, error) {
	cf, err := s.settingsRepo.GetCloudflare(s.crypto)
	if err != nil {
		return "", fmt.Errorf("读取 Cloudflare 配置失败: %w", err)
	}
	if cf == nil || cf.APIToken == "" || cf.ZoneID == "" {
		return "", fmt.Errorf("系统未配置有效的 Cloudflare API Token 或 Zone ID")
	}

	cfClient, err := cloudflare.NewClient(cf.APIToken)
	if err != nil {
		return "", fmt.Errorf("初始化 Cloudflare API 客户端失败: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	deleted := 0
	var lastErr error

	remove := func(recordID string) {
		if recordID == "" {
			return
		}
		if err := cfClient.DeleteRecord(ctx, cf.ZoneID, recordID); err != nil {
			lastErr = err
			return
		}
		deleted++
	}
	remove(node.CFRecordIDV4)
	remove(node.CFRecordIDV6)

	// Stored IDs may be empty or stale (e.g. records created outside the panel),
	// so sweep by name to guarantee no orphaned DNS entry survives.
	if records, err := cfClient.ListDNSRecords(ctx, cf.ZoneID, node.Domain); err == nil {
		for _, rec := range records {
			if rec.Type != "A" && rec.Type != "AAAA" {
				continue
			}
			if rec.ID == node.CFRecordIDV4 || rec.ID == node.CFRecordIDV6 {
				continue // already removed above
			}
			if err := cfClient.DeleteRecord(ctx, cf.ZoneID, rec.ID); err != nil {
				lastErr = err
				continue
			}
			deleted++
		}
	}

	if deleted == 0 && lastErr != nil {
		return "", lastErr
	}
	if deleted == 0 {
		return "未找到关联解析记录（可能已被手动清理）", nil
	}
	return fmt.Sprintf("%s 的 %d 条解析记录", node.Domain, deleted), nil
}

func (s *Server) syncCloudflareDNS(ctx context.Context, srv *model.Server, subdomain string, logFunc func(string)) (string, string, error) {
	if logFunc == nil {
		logFunc = func(string) {}
	}
	logFunc(fmt.Sprintf("[DNS] 准备为子域名 %s 同步 Cloudflare 解析记录...", subdomain))
	cf, err := s.settingsRepo.GetCloudflare(s.crypto)
	if err != nil || cf == nil || strings.TrimSpace(cf.APIToken) == "" {
		return "", "", fmt.Errorf("系统尚未配置有效的 Cloudflare API Token，无法为该节点自动绑定域名。请前往系统右上角完成 Cloudflare 绑定，或取消勾选自动同步")
	}

	cfClient, err := cloudflare.NewClient(cf.APIToken)
	if err != nil {
		return "", "", fmt.Errorf("初始化 Cloudflare API 客户端失败: %w", err)
	}

	targetZoneID := cf.ZoneID
	resolvedZoneID, zoneName, err := cfClient.ResolveZoneID(ctx, subdomain, targetZoneID)
	if err != nil && cf.Domain != "" {
		resolvedZoneID, zoneName, err = cfClient.ResolveZoneID(ctx, cf.Domain, targetZoneID)
	}
	if err != nil {
		return "", "", fmt.Errorf("未能定位子域名 %s 对应的 Cloudflare Zone: %w", subdomain, err)
	}
	targetZoneID = resolvedZoneID
	logFunc(fmt.Sprintf("  [DNS] 成功匹配 Cloudflare Zone: %s (Zone ID: %s)", zoneName, targetZoneID))

	v4 := srv.ResolvedIPv4()
	v6 := srv.ResolvedIPv6()
	if v4 == "" && v6 == "" && srv.Host != "" {
		if ips, err := net.LookupIP(srv.Host); err == nil && len(ips) > 0 {
			for _, ip := range ips {
				if ip.To4() != nil && v4 == "" {
					v4 = ip.String()
				} else if ip.To4() == nil && v6 == "" {
					v6 = ip.String()
				}
			}
		}
	}

	logFunc(fmt.Sprintf("  [DNS] 节点网络类型: %s (IPv4: %s, IPv6: %s)", srv.NetworkType, v4, v6))
	res, err := cfClient.SyncDualStackRecord(ctx, targetZoneID, subdomain, v4, v6, srv.NetworkType)
	if err != nil {
		return "", "", fmt.Errorf("Cloudflare DNS 同步失败: %w", err)
	}
	if res.RecordIDV4 != "" {
		logFunc(fmt.Sprintf("  [DNS] ✔ 成功同步 A 记录 (IPv4: %s, Record ID: %s)", v4, res.RecordIDV4))
	}
	if res.RecordIDV6 != "" {
		logFunc(fmt.Sprintf("  [DNS] ✔ 成功同步 AAAA 记录 (IPv6: %s, Record ID: %s)", v6, res.RecordIDV6))
	}
	return res.RecordIDV4, res.RecordIDV6, nil
}

func (s *Server) handleDeploy(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "Server not found")
		return
	}

	var req struct {
		Port       int    `json:"port"`
		DestSNI    string `json:"dest_sni"`
		Subdomain  string `json:"subdomain"`
		AutoBindCF bool   `json:"auto_bind_cf"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "Invalid body: "+err.Error())
		return
	}
	if req.Port <= 0 {
		req.Port = 443
	}

	// 部署会执行含 4 个 `curl -m 60` 的远端脚本，最坏约 240 秒；
	// 同文件其他 handler 都设了超时，这里此前直接用 r.Context()，
	// 导致部署既无法被取消、也没有服务端兜底 deadline。
	// 5 分钟留足余量，同时确保客户端断开时能立即中止远端操作。
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	agentRunner, rawCred, err := s.getRunnerAndCred(ctx, srv)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var deployLogs []string
	var logMu sync.Mutex
	logFunc := func(msg string) {
		logMu.Lock()
		deployLogs = append(deployLogs, msg)
		logMu.Unlock()
	}

	// 先部署，成功后再同步 DNS。
	//
	// 此前顺序相反（先改 DNS 再部署），部署在第 4/5/6 步失败时
	// Cloudflare 的 A/AAAA 记录已经指向该 VPS，而上面没有任何服务在监听——
	// 结果是一个「解析得到、连不上」的死节点，且失败路径不做任何回滚。
	//
	// 移到部署之后是根治而非补救：DNS 从此**任何时刻**都只指向已确认在跑的节点，
	// 连瞬时的错误指向也不会出现。部署本身不依赖该子域名解析
	// （安装脚本只从 GitHub 拉二进制，Subdomain 仅用于部署完成后生成分享链接）。
	deployRes, err := s.deployer.Deploy(ctx, xray.DeployOptions{
		Server:        srv,
		RawCredential: rawCred,
		Port:          req.Port,
		Subdomain:     req.Subdomain,
		DestSNI:       req.DestSNI,
		CryptoService: s.crypto,
		AgentRunner:   agentRunner,
		LogFunc:       logFunc,
	})

	// Cache last deployment logs
	s.lastDeployLogs.Store(serverID, deployLogs)

	if err != nil {
		// 部署失败：DNS 未被改动，无需回滚，节点不会处于「解析得到但连不上」的状态
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{
			"error": "部署失败: " + err.Error(),
			"logs":  deployLogs,
		})
		return
	}

	// 部署已成功。此时才同步 DNS。
	// 若 DNS 失败，节点是「已部署但未绑定域名」——可重试恢复的中间态，
	// 远好于「DNS 指向死节点」。因此不把它当作部署失败，而是明确回报部分成功。
	var cfV4, cfV6 string
	dnsOK := true
	var dnsErr string
	if req.AutoBindCF && req.Subdomain != "" {
		v4, v6, err := s.syncCloudflareDNS(ctx, srv, req.Subdomain, logFunc)
		if err != nil {
			dnsOK = false
			dnsErr = err.Error()
			logFunc("[DNS] ✖ 部署已成功，但域名绑定失败: " + err.Error())
		} else {
			cfV4 = v4
			cfV6 = v6
		}
	}

	if deployRes.Node != nil {
		deployRes.Node.CFRecordIDV4 = cfV4
		deployRes.Node.CFRecordIDV6 = cfV6
		_ = s.nodeRepo.DeleteByServerID(serverID)
		_ = s.nodeRepo.Create(deployRes.Node)
	}

	resp := map[string]any{
		"message":    "Xray 扩展服务部署成功！",
		"node":       deployRes.Node,
		"share_link": deployRes.ShareLink,
		"logs":       deployLogs,
	}
	if !dnsOK {
		// 部署本身成功，用 200 + 明确文案表达「部分成功」，
		// 避免调用方把已跑起来的节点当成失败而重复部署
		resp["message"] = "Xray 扩展服务部署成功，但域名绑定失败，请检查 Cloudflare 配置后重试绑定"
		resp["dns_error"] = dnsErr
		resp["deployed"] = true
	}
	s.writeJSON(w, http.StatusOK, resp)
}

// GET /api/v1/servers/:id/logs
func (s *Server) handleServerLogs(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "Server not found")
		return
	}

	serviceType := r.URL.Query().Get("service")
	if serviceType == "" {
		serviceType = "xray"
	}

	lines := 100
	if lStr := r.URL.Query().Get("lines"); lStr != "" {
		if n, err := strconv.Atoi(lStr); err == nil && n > 0 && n <= 1000 {
			lines = n
		}
	}

	// Deploy logs cached from last deployment run
	if serviceType == "deploy" {
		var logs []string
		if val, ok := s.lastDeployLogs.Load(serverID); ok {
			logs = val.([]string)
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"service":   "deploy",
			"server_id": serverID,
			"logs":      logs,
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	agentRunner, rawCred, err := s.getRunnerAndCred(ctx, srv)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "无法建立与目标主机的执行通道: "+err.Error())
		return
	}

	var cmd string
	switch serviceType {
	case "xray":
		cmd = fmt.Sprintf("(journalctl -u xray -n %d --no-pager 2>/dev/null || tail -n %d /var/log/xray.log 2>/dev/null || cat /var/log/xray/error.log 2>/dev/null || cat /var/log/xray/access.log 2>/dev/null) 2>&1", lines, lines)
	case "agent":
		cmd = fmt.Sprintf("(journalctl -u qy-agent -n %d --no-pager 2>/dev/null || tail -n %d /var/log/qy-agent.log 2>/dev/null) 2>&1", lines, lines)
	case "system":
		cmd = fmt.Sprintf("(journalctl -n %d --no-pager 2>/dev/null || tail -n %d /var/log/messages 2>/dev/null || dmesg | tail -n %d) 2>&1", lines, lines, lines)
	default:
		s.writeError(w, http.StatusBadRequest, "不支持的日志类型: "+serviceType)
		return
	}

	var logContent string
	if agentRunner != nil {
		logContent, err = agentRunner(cmd)
	} else if rawCred != "" {
		client, dialErr := ssh.DialContext(ctx, srv, rawCred, 8*time.Second)
		if dialErr != nil {
			s.writeError(w, http.StatusBadGateway, "SSH 连接失败: "+dialErr.Error())
			return
		}
		defer client.Close()
		logContent, _, err = client.RunContext(ctx, cmd)
	}

	if err != nil && strings.TrimSpace(logContent) == "" {
		s.writeError(w, http.StatusInternalServerError, "获取日志失败: "+err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"service":   serviceType,
		"server_id": serverID,
		"content":   logContent,
	})
}

func (s *Server) getRunnerAndCred(ctx context.Context, srv *model.Server) (func(script string) (string, error), string, error) {
	var agentRunner func(script string) (string, error)
	if s.agentHub.IsAgentOnline(srv.ID) {
		agentRunner = func(script string) (string, error) {
			return s.agentHub.ExecScript(ctx, srv.ID, script)
		}
	}

	var rawCred string
	if len(srv.SSHCredentialEncrypted) > 0 {
		cred, err := s.crypto.DecryptString(srv.SSHCredentialEncrypted)
		if err == nil {
			rawCred = cred
		}
	}

	if agentRunner == nil && rawCred == "" {
		return nil, "", fmt.Errorf("目标主机 Agent 处于离线状态且未配置 SSH 登录凭据，无法连接执行操作")
	}

	return agentRunner, rawCred, nil
}

func (s *Server) handleXrayAction(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req struct {
		Action string `json:"action"` // "start", "stop", "restart"
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析参数失败: "+err.Error())
		return
	}
	if req.Action != "start" && req.Action != "stop" && req.Action != "restart" {
		s.writeError(w, http.StatusBadRequest, "未知的控制指令，仅支持: start, stop, restart")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}

	node, err := s.nodeRepo.GetByServerID(serverID)
	if err != nil || node == nil {
		s.writeError(w, http.StatusNotFound, "该服务器尚未启用或探测到 Xray 扩展")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	agentRunner, rawCred, err := s.getRunnerAndCred(ctx, srv)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	isActive, err := s.deployer.ControlService(ctx, srv, rawCred, req.Action, agentRunner)
	if err != nil && req.Action != "stop" {
		s.writeError(w, http.StatusInternalServerError, "执行服务控制失败: "+err.Error())
		return
	}

	if node != nil {
		node.IsRunning = isActive
		_ = s.nodeRepo.Update(node)
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"message":    fmt.Sprintf("Xray 扩展服务 [%s] 指令执行完成", req.Action),
		"is_running": isActive,
	})
}

func (s *Server) handleXrayInspect(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	agentRunner, rawCred, err := s.getRunnerAndCred(ctx, srv)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	info, err := xray.InspectServerXray(ctx, srv, rawCred, agentRunner)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "探测 Xray 配置失败: "+err.Error())
		return
	}

	// 同步远端实际运行中的配置，让概览与卡片反映真实状态。
	//
	// 这里必须用局部更新而非 Upsert（全字段 UPDATE）：探测路径拿不到
	// private_key_encrypted / domain / cf_record_id，用 Upsert 会把这些
	// 部署期资产的零值覆盖回去 —— 私钥被清空会导致下次热修改静默轮换密钥对、
	// 所有已分发订阅链接失效；domain 被清空会让节点退出 DDNS 管理。
	if info.Installed && len(info.Inbounds) > 0 {
		ib := info.Inbounds[0]
		if existing, err := s.nodeRepo.GetByServerID(srv.ID); err == nil && existing != nil {
			if err := s.nodeRepo.UpdateRuntimeState(existing.ID, ib.Port, ib.UUID, ib.Flow,
				ib.SNI, ib.PublicKey, ib.ShortID, info.PrimaryLink,
				info.IsRunning, info.Version); err != nil {
				log.Printf("[Xray] 同步节点运行期状态失败 (server=%s): %v", srv.ID, err)
			}
		} else {
			// 首次探测：节点尚未入库，此时创建是合理的
			nodeProto := model.ProtocolType(ib.Protocol)
			if ib.Security == "reality" {
				nodeProto = model.ProtocolVLESSReality
			}
			if err := s.nodeRepo.Create(&model.XrayNode{
				ServerID:         srv.ID,
				Protocol:         nodeProto,
				ListenPort:       ib.Port,
				UUID:             ib.UUID,
				Flow:             ib.Flow,
				ServerName:       ib.SNI,
				PublicKey:        ib.PublicKey,
				ShortID:          ib.ShortID,
				ShareLink:        info.PrimaryLink,
				IsRunning:        info.IsRunning,
				InstalledVersion: info.Version,
			}); err != nil {
				log.Printf("[Xray] 首次登记节点失败 (server=%s): %v", srv.ID, err)
			}
		}
	}

	s.writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleXrayUpdateConfig(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}

	var req struct {
		Config      string `json:"config"`
		AutoRestart bool   `json:"auto_restart"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Config) == "" {
		s.writeError(w, http.StatusBadRequest, "配置内容不能为空")
		return
	}
	var dummy map[string]any
	if err := json.Unmarshal([]byte(req.Config), &dummy); err != nil {
		s.writeError(w, http.StatusBadRequest, "提交的配置非合法的 JSON 格式: "+err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()

	runner, rawCred, err := s.getRunnerAndCred(ctx, srv)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	info, err := xray.UpdateServerXrayConfig(ctx, srv, rawCred, req.Config, req.AutoRestart, runner)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// 同 handleXrayInspect：只同步运行期字段，保留部署期资产
	// （private_key_encrypted / domain / cf_record_id）。
	if info.Installed && len(info.Inbounds) > 0 {
		ib := info.Inbounds[0]
		if existing, err := s.nodeRepo.GetByServerID(srv.ID); err == nil && existing != nil {
			if err := s.nodeRepo.UpdateRuntimeState(existing.ID, ib.Port, ib.UUID, ib.Flow,
				ib.SNI, ib.PublicKey, ib.ShortID, info.PrimaryLink,
				info.IsRunning, info.Version); err != nil {
				log.Printf("[Xray] 同步节点运行期状态失败 (server=%s): %v", srv.ID, err)
			}
		} else {
			nodeProto := model.ProtocolType(ib.Protocol)
			if ib.Security == "reality" {
				nodeProto = model.ProtocolVLESSReality
			}
			if err := s.nodeRepo.Create(&model.XrayNode{
				ServerID:         srv.ID,
				Protocol:         nodeProto,
				ListenPort:       ib.Port,
				UUID:             ib.UUID,
				Flow:             ib.Flow,
				ServerName:       ib.SNI,
				PublicKey:        ib.PublicKey,
				ShortID:          ib.ShortID,
				ShareLink:        info.PrimaryLink,
				IsRunning:        info.IsRunning,
				InstalledVersion: info.Version,
			}); err != nil {
				log.Printf("[Xray] 首次登记节点失败 (server=%s): %v", srv.ID, err)
			}
		}
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"message": "Xray 配置文件已成功保存并在远端应用！",
		"info":    info,
	})
}

// POST /api/v1/servers/:id/xray/modify
func (s *Server) handleXrayModifyNode(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}

	node, err := s.nodeRepo.GetByServerID(serverID)
	if err != nil || node == nil {
		s.writeError(w, http.StatusBadRequest, "该服务器尚未部署 Xray 节点，请先进行部署")
		return
	}

	var req struct {
		Port           int    `json:"port"`
		DestSNI        string `json:"dest_sni"`
		RegenerateKeys bool   `json:"regenerate_keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
		return
	}

	// 1. Port check
	if req.Port <= 0 {
		req.Port = node.ListenPort
	}
	if req.Port <= 0 || req.Port > 65535 {
		s.writeError(w, http.StatusBadRequest, "无效的端口号，取值范围必须在 1-65535 之间")
		return
	}
	if srv.NetworkType == model.NetworkTypeIPv4NAT {
		if !model.IsPortAllowed(req.Port, srv.NATPortRange) {
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("端口 %d 不在允许的 NAT 端口段 [%s] 内", req.Port, srv.NATPortRange))
			return
		}
	}

	// 2. DestSNI check
	req.DestSNI = strings.TrimSpace(req.DestSNI)
	if req.DestSNI == "" {
		req.DestSNI = node.ServerName
	}
	if req.DestSNI == "" {
		req.DestSNI = xray.DefaultDestSNI
	}

	// 3. Keys preparation
	uuid := node.UUID
	shortID := node.ShortID
	pubKey := node.PublicKey
	privKey := ""

	if len(node.PrivateKeyEncrypted) > 0 && s.crypto != nil {
		if dec, err := s.crypto.DecryptString(node.PrivateKeyEncrypted); err == nil {
			privKey = dec
		}
	}

	var newPrivEnc []byte
	if req.RegenerateKeys || privKey == "" || uuid == "" || shortID == "" || pubKey == "" {
		kp, err := xray.GenerateRealityKeyPair()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, "生成 Reality 密钥对失败: "+err.Error())
			return
		}
		uuid = xray.GenerateUUID()
		shortID, err = xray.GenerateShortID()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		pubKey = kp.PublicKey
		privKey = kp.PrivateKey
		if s.crypto != nil {
			newPrivEnc, _ = s.crypto.EncryptString(privKey)
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 75*time.Second)
	defer cancel()

	// 4. Generate new configuration
	cfgJSON, err := xray.GenerateRealityConfig(req.Port, uuid, req.DestSNI, privKey, shortID)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "生成配置失败: "+err.Error())
		return
	}

	// 5. Connect to remote host and apply configuration
	runner, rawCred, err := s.getRunnerAndCred(ctx, srv)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Open firewall port if port changed
	if req.Port != node.ListenPort {
		fwScript := fmt.Sprintf(`
TO_CMD=""
if command -v timeout >/dev/null 2>&1; then
    TO_CMD="timeout 5s"
fi
if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "active"; then
    $TO_CMD ufw allow %d/tcp >/dev/null 2>&1 || true
fi
if command -v firewall-cmd >/dev/null 2>&1 && command -v systemctl >/dev/null 2>&1 && systemctl is-active firewalld >/dev/null 2>&1; then
    $TO_CMD firewall-cmd --add-port=%d/tcp --permanent >/dev/null 2>&1 || true
    $TO_CMD firewall-cmd --reload >/dev/null 2>&1 || true
fi
if command -v iptables >/dev/null 2>&1; then
    $TO_CMD iptables -I INPUT -p tcp --dport %d -j ACCEPT >/dev/null 2>&1 || true
fi
`, req.Port, req.Port, req.Port)
		_, _ = runner(fwScript)
	}

	// Safely test and update remote Xray config
	info, err := xray.UpdateServerXrayConfig(ctx, srv, rawCred, cfgJSON, true, runner)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "远程应用配置失败: "+err.Error())
		return
	}

	// 6. Update database record (Cloudflare DNS records and Domain are preserved without changes)
	node.ListenPort = req.Port
	node.ServerName = req.DestSNI
	node.UUID = uuid
	node.PublicKey = pubKey
	node.ShortID = shortID
	if newPrivEnc != nil {
		node.PrivateKeyEncrypted = newPrivEnc
	}
	node.IsRunning = info.IsRunning

	connHost := node.Domain
	if connHost == "" {
		connHost = srv.Host
	}
	node.ShareLink = xray.BuildRealityShareLink(xray.ShareLinkParams{
		UUID:      node.UUID,
		Host:      connHost,
		Port:      node.ListenPort,
		PublicKey: node.PublicKey,
		ShortID:   node.ShortID,
		SNI:       node.ServerName,
		NodeName:  srv.FormattedNodeName(),
	})

	now := time.Now().UTC()
	node.LastDeployedAt = &now
	if err := s.nodeRepo.Update(node); err != nil {
		s.writeError(w, http.StatusInternalServerError, "更新节点数据失败: "+err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"message":    "Xray 节点配置修改成功并已热重载生效！",
		"node":       node,
		"share_link": node.ShareLink,
	})
}

func (s *Server) handleXrayUninstall(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodDelete {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}

	node, err := s.nodeRepo.GetByServerID(serverID)
	if err != nil || node == nil {
		s.writeError(w, http.StatusNotFound, "该服务器尚未安装 Xray 扩展")
		return
	}

	// 1. Clean Cloudflare DNS if configured
	if _, err := s.deleteNodeDNSRecords(node); err != nil {
		// Non-fatal: the remote uninstall below still matters more.
		fmt.Fprintf(os.Stderr, "[qy-xray] 节点 %s 的 Cloudflare 解析记录清理失败: %v\n", serverID, err)
	}

	// 2. Clean host service via Agent or SSH
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()

	runner, rawCred, _ := s.getRunnerAndCred(ctx, srv)
	if runner != nil || rawCred != "" {
		_ = s.deployer.Uninstall(ctx, srv, rawCred, runner)
	}

	// 3. Remove node from database
	if err := s.nodeRepo.DeleteByServerID(serverID); err != nil {
		s.writeError(w, http.StatusInternalServerError, "删除本地节点数据失败: "+err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]string{
		"message": "Xray 扩展服务已彻底卸载并清理远端配置与关联解析",
	})
}

// POST & GET /api/v1/servers/:id/xray/probe
func (s *Server) handleXrayProbe(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}

	node, err := s.nodeRepo.GetByServerID(serverID)
	if err != nil || node == nil {
		s.writeError(w, http.StatusBadRequest, "该服务器尚未部署 Xray 节点")
		return
	}

	var req struct {
		TargetHost string `json:"target_host"`
		TimeoutMs  int    `json:"timeout_ms"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}

	timeout := 5 * time.Second
	if req.TimeoutMs > 0 {
		timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}

	targetHost := req.TargetHost
	if targetHost == "" {
		targetHost = "cp.cloudflare.com"
	}

	host := srv.Host
	if srv.DetectedIPv4 != "" {
		host = srv.DetectedIPv4
	}

	params := xray.VLESSRealityProbeParams{
		Host:       host,
		Port:       node.ListenPort,
		UUID:       node.UUID,
		PublicKey:  node.PublicKey,
		ShortID:    node.ShortID,
		ServerName: node.ServerName,
		TargetHost: targetHost,
		TargetPort: 80,
		Timeout:    timeout,
	}

	ctx, cancel := context.WithTimeout(r.Context(), timeout+2*time.Second)
	defer cancel()

	result := xray.ProbeVLESSReality(ctx, params)
	s.writeJSON(w, http.StatusOK, result)
}

// GET & POST /api/v1/servers/:id/quality-test
func (s *Server) handleQualityTest(w http.ResponseWriter, r *http.Request, serverID string) {
	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}

	switch r.Method {
	case http.MethodGet:
		if cached, ok := s.qualityCache.Load(serverID); ok {
			s.writeJSON(w, http.StatusOK, cached)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"tested": false})

	case http.MethodPost:
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		defer cancel()

		runner, rawCred, err := s.getRunnerAndCred(ctx, srv)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		res, err := s.qualityTester.RunTest(ctx, srv, rawCred, runner)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, "执行 IP 质量与送中测试失败: "+err.Error())
			return
		}

		s.qualityCache.Store(serverID, res)
		s.writeJSON(w, http.StatusOK, res)

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// POST /api/v1/servers/:id/connectivity-check
func (s *Server) handleServerConnectivityCheck(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}

	var req model.ConnectivityCheckRequest
	_ = json.NewDecoder(r.Body).Decode(&req)

	targetHost := strings.TrimSpace(req.TargetHost)
	if targetHost == "" {
		targetHost = srv.Host
	}

	var ports []int
	if strings.TrimSpace(req.Ports) != "" {
		parsedPorts, err := model.ParseNATPortRange(req.Ports)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, "解析端口失败: "+err.Error())
			return
		}
		ports = parsedPorts
	} else {
		// Default port set: SSH port, 80, 443, and Xray port if configured
		portMap := make(map[int]bool)
		sshPort := srv.SSHPort
		if sshPort <= 0 {
			sshPort = 22
		}
		portMap[sshPort] = true
		portMap[80] = true
		portMap[443] = true

		if node, _ := s.nodeRepo.GetByServerID(serverID); node != nil && node.ListenPort > 0 {
			portMap[node.ListenPort] = true
		}

		for p := range portMap {
			ports = append(ports, p)
		}
	}

	timeout := 2500 * time.Millisecond
	if req.TimeoutMs > 0 {
		timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	var runner func(script string) (string, error)
	if req.CheckLocal {
		r, _, _ := s.getRunnerAndCred(ctx, srv)
		runner = r
	}

	resp := s.portChecker.CheckHostPorts(ctx, targetHost, ports, timeout, runner)
	s.writeJSON(w, http.StatusOK, resp)
}

// POST /api/v1/network/connectivity-check
func (s *Server) handleNetworkConnectivityCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req model.ConnectivityCheckRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析参数失败: "+err.Error())
		return
	}

	targetHost := strings.TrimSpace(req.TargetHost)
	if targetHost == "" {
		s.writeError(w, http.StatusBadRequest, "目标主机/IP (target_host) 不能为空")
		return
	}

	if strings.TrimSpace(req.Ports) == "" {
		s.writeError(w, http.StatusBadRequest, "测试端口 (ports) 不能为空")
		return
	}

	ports, err := model.ParseNATPortRange(req.Ports)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "解析端口定义失败: "+err.Error())
		return
	}

	timeout := 2500 * time.Millisecond
	if req.TimeoutMs > 0 {
		timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	resp := s.portChecker.CheckHostPorts(ctx, targetHost, ports, timeout, nil)
	s.writeJSON(w, http.StatusOK, resp)
}

// GET & POST /api/v1/settings/cloudflare
func (s *Server) handleCloudflareSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cf, err := s.settingsRepo.GetCloudflare(s.crypto)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, cf)

	case http.MethodPost:
		var req struct {
			APIToken string `json:"api_token"`
			Domain   string `json:"domain"`
			ZoneID   string `json:"zone_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "Invalid body: "+err.Error())
			return
		}

		token := strings.TrimSpace(req.APIToken)
		domain := strings.TrimSpace(strings.ToLower(req.Domain))
		explicitZoneID := strings.TrimSpace(req.ZoneID)

		if token == "" {
			s.writeError(w, http.StatusBadRequest, "API Token 不能为空")
			return
		}

		cfClient, err := cloudflare.NewClient(token)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, "初始化 Cloudflare 失败: "+err.Error())
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		if valid, err := cfClient.ValidateToken(ctx); err != nil || !valid {
			errMsg := "Cloudflare Token 鉴权失败"
			if err != nil {
				errMsg = err.Error()
			}
			s.writeError(w, http.StatusBadRequest, errMsg)
			return
		}

		zoneID, zoneName, err := cfClient.ResolveZoneID(ctx, domain, explicitZoneID)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		if domain == "" && zoneName != "" {
			domain = zoneName
		}

		cfg := &model.CloudflareConfig{
			APIToken: token,
			ZoneID:   zoneID,
			ZoneName: zoneName,
			Domain:   domain,
		}

		if err := s.settingsRepo.SaveCloudflare(cfg, s.crypto); err != nil {
			s.writeError(w, http.StatusInternalServerError, "保存 Cloudflare 配置失败: "+err.Error())
			return
		}

		s.writeJSON(w, http.StatusOK, map[string]string{
			"message":   "Cloudflare 配置保存成功",
			"zone_id":   zoneID,
			"zone_name": zoneName,
			"domain":    domain,
		})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// POST & GET /api/v1/settings/cloudflare/verify
func (s *Server) handleVerifyCloudflareToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req struct {
		APIToken string `json:"api_token"`
		Domain   string `json:"domain"`
	}
	if r.Method == http.MethodPost && r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}

	token := strings.TrimSpace(req.APIToken)
	domain := strings.TrimSpace(req.Domain)

	// If no token was provided, fallback to stored config in database
	if token == "" {
		stored, err := s.settingsRepo.GetCloudflare(s.crypto)
		if err == nil && stored != nil {
			token = strings.TrimSpace(stored.APIToken)
			if domain == "" {
				domain = strings.TrimSpace(stored.Domain)
			}
		}
	}

	if token == "" {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"valid":   false,
			"message": "未提供且系统中未配置 Cloudflare API Token",
		})
		return
	}

	cfClient, err := cloudflare.NewClient(token)
	if err != nil {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"valid":   false,
			"message": "初始化 Cloudflare 失败: " + err.Error(),
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	details, err := cfClient.VerifyToken(ctx, domain)
	if err != nil {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"valid":   false,
			"message": err.Error(),
		})
		return
	}

	s.writeJSON(w, http.StatusOK, details)
}

// WebSocket /ws/metrics
func (s *Server) handleWSMetrics(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	ch := s.probeManager.Subscribe()
	defer s.probeManager.Unsubscribe(ch)

	for sws := range ch {
		if err := conn.WriteJSON(sws); err != nil {
			break
		}
	}
}
