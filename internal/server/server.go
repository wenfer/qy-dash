package server

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-xray/internal/cloudflare"
	"qy-xray/internal/config"
	"qy-xray/internal/model"
	"qy-xray/internal/probe"
	"qy-xray/internal/ssh"
	"qy-xray/internal/store"
	"qy-xray/internal/xray"
	"qy-xray/web"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		return true // Allow all origins for dev/dashboard access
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
}

// Server represents the QY-XRAY core backend HTTP/WS service
type Server struct {
	cfg                Config
	version            string
	serverRepo         *store.ServerRepository
	nodeRepo           *store.NodeRepository
	settingsRepo       *store.SettingsRepository
	crypto             *config.CryptoService
	probeManager       *probe.Manager
	deployer           *xray.DeployOrchestrator
	authKey            []byte
	agentHub           *AgentHub
	qualityTester      *probe.IPQualityTester
	qualityCache       sync.Map // serverID -> *model.IPQualityResult
	portChecker        *probe.PortChecker
	lastUpgradeAttempt sync.Map // serverID -> time.Time
	lastDeployLogs     sync.Map // serverID -> []string
}

func NewServer(
	cfg Config,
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
	// Load existing persistent authKey from database, or generate and save permanently
	storedKey, err := settingsRepo.Get(model.SettingKeyAuthKey)
	if err == nil && len(storedKey) == 32 {
		copy(authKey, storedKey)
	} else {
		_, _ = rand.Read(authKey)
		_ = settingsRepo.Set(model.SettingKeyAuthKey, authKey)
	}

	ver := cfg.Version
	if ver == "" {
		ver = web.Version()
	}

	return &Server{
		cfg:           cfg,
		version:       ver,
		serverRepo:    serverRepo,
		nodeRepo:      nodeRepo,
		settingsRepo:  settingsRepo,
		crypto:        crypto,
		probeManager:  probeManager,
		deployer:      xray.NewDeployOrchestrator(),
		authKey:       authKey,
		agentHub:      NewAgentHub(),
		qualityTester: probe.NewIPQualityTester(),
		portChecker:   probe.NewPortChecker(),
	}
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
	mux.HandleFunc("/api/v1/network/connectivity-check", s.handleNetworkConnectivityCheck)

	// WebSocket Routes (Protected)
	mux.HandleFunc("/ws/metrics", s.handleWSMetrics)
	mux.HandleFunc("/ws/tty", s.handleWSTTY)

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

// getServerURL returns the canonical base URL (scheme://host) for the incoming request
func (s *Server) getServerURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s", scheme, r.Host)
}

// getClientIP extracts the real remote client IP respecting reverse proxies (Cloudflare, X-Forwarded-For)
func (s *Server) getClientIP(r *http.Request) string {
	if ip := r.Header.Get("CF-Connecting-IP"); ip != "" {
		return ip
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if len(parts) > 0 {
			return strings.TrimSpace(parts[0])
		}
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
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
		cleanDNS := r.URL.Query().Get("clean_dns") == "true"
		if cleanDNS {
			node, _ := s.nodeRepo.GetByServerID(serverID)
			cf, _ := s.settingsRepo.GetCloudflare(s.crypto)
			if node != nil && cf != nil && cf.APIToken != "" && cf.ZoneID != "" {
				if cfClient, err := cloudflare.NewClient(cf.APIToken); err == nil {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					_ = cfClient.DeleteRecord(ctx, cf.ZoneID, node.CFRecordIDV4)
					_ = cfClient.DeleteRecord(ctx, cf.ZoneID, node.CFRecordIDV6)
				}
			}
		}

		if err := s.serverRepo.Delete(serverID); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]string{"message": "Deleted successfully"})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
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

	ctx := r.Context()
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

	// Optional Cloudflare DNS auto-bind
	var cfV4, cfV6 string
	if req.AutoBindCF && req.Subdomain != "" {
		v4, v6, err := s.syncCloudflareDNS(ctx, srv, req.Subdomain, logFunc)
		if err != nil {
			logFunc("[DNS] ✖ 部署失败: " + err.Error())
			s.lastDeployLogs.Store(serverID, deployLogs)
			s.writeJSON(w, http.StatusBadRequest, map[string]any{
				"error": err.Error(),
				"logs":  deployLogs,
			})
			return
		}
		cfV4 = v4
		cfV6 = v6
	}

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
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{
			"error": "部署失败: " + err.Error(),
			"logs":  deployLogs,
		})
		return
	}

	if deployRes.Node != nil {
		deployRes.Node.CFRecordIDV4 = cfV4
		deployRes.Node.CFRecordIDV6 = cfV6
		_ = s.nodeRepo.DeleteByServerID(serverID)
		_ = s.nodeRepo.Create(deployRes.Node)
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"message":    "Xray 扩展服务部署成功！",
		"node":       deployRes.Node,
		"share_link": deployRes.ShareLink,
		"logs":       deployLogs,
	})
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
		client, dialErr := ssh.Dial(srv, rawCred, 8*time.Second)
		if dialErr != nil {
			s.writeError(w, http.StatusBadGateway, "SSH 连接失败: "+dialErr.Error())
			return
		}
		defer client.Close()
		logContent, _, err = client.Run(cmd)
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

	// If remote has valid inbounds, synchronize to nodeRepo so overview & cards reflect the node
	if info.Installed && len(info.Inbounds) > 0 {
		ib := info.Inbounds[0]
		nodeProto := model.ProtocolType(ib.Protocol)
		if ib.Security == "reality" {
			nodeProto = model.ProtocolVLESSReality
		}
		node := &model.XrayNode{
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
		}
		_ = s.nodeRepo.Upsert(node)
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

	// Update nodeRepo with new info
	if info.Installed && len(info.Inbounds) > 0 {
		ib := info.Inbounds[0]
		nodeProto := model.ProtocolType(ib.Protocol)
		if ib.Security == "reality" {
			nodeProto = model.ProtocolVLESSReality
		}
		node := &model.XrayNode{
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
		}
		_ = s.nodeRepo.Upsert(node)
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
		Subdomain      string `json:"subdomain"`
		AutoBindCF     bool   `json:"auto_bind_cf"`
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
		req.DestSNI = "itunes.apple.com"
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
		shortID = xray.GenerateShortID()
		pubKey = kp.PublicKey
		privKey = kp.PrivateKey
		if s.crypto != nil {
			newPrivEnc, _ = s.crypto.EncryptString(privKey)
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 75*time.Second)
	defer cancel()

	// 4. Optional Cloudflare DNS auto-bind
	cfV4 := node.CFRecordIDV4
	cfV6 := node.CFRecordIDV6
	subdomain := strings.TrimSpace(req.Subdomain)
	if req.AutoBindCF && subdomain != "" {
		cfCtx, cfCancel := context.WithTimeout(ctx, 20*time.Second)
		v4, v6, err := s.syncCloudflareDNS(cfCtx, srv, subdomain, nil)
		cfCancel()
		if err != nil {
			s.writeError(w, http.StatusBadRequest, "Cloudflare DNS 同步失败: "+err.Error())
			return
		}
		cfV4 = v4
		cfV6 = v6
	}

	// 5. Generate new configuration
	cfgJSON, err := xray.GenerateRealityConfig(req.Port, uuid, req.DestSNI, privKey, shortID)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "生成配置失败: "+err.Error())
		return
	}

	// 6. Connect to remote host and apply configuration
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

	// 7. Update database record
	node.ListenPort = req.Port
	node.ServerName = req.DestSNI
	node.UUID = uuid
	node.PublicKey = pubKey
	node.ShortID = shortID
	if newPrivEnc != nil {
		node.PrivateKeyEncrypted = newPrivEnc
	}
	if subdomain != "" {
		node.Domain = subdomain
	}
	node.CFRecordIDV4 = cfV4
	node.CFRecordIDV6 = cfV6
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
		NodeName:  srv.Name,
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
	cf, _ := s.settingsRepo.GetCloudflare(s.crypto)
	if cf != nil && cf.APIToken != "" && cf.ZoneID != "" {
		if cfClient, err := cloudflare.NewClient(cf.APIToken); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if node.CFRecordIDV4 != "" {
				_ = cfClient.DeleteRecord(ctx, cf.ZoneID, node.CFRecordIDV4)
			}
			if node.CFRecordIDV6 != "" {
				_ = cfClient.DeleteRecord(ctx, cf.ZoneID, node.CFRecordIDV6)
			}
		}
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
