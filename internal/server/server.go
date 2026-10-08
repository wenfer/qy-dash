package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"qy-xray/internal/cloudflare"
	"qy-xray/internal/config"
	"qy-xray/internal/model"
	"qy-xray/internal/probe"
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
}

// Server represents the QY-XRAY core backend HTTP/WS service
type Server struct {
	cfg          Config
	serverRepo   *store.ServerRepository
	nodeRepo     *store.NodeRepository
	settingsRepo *store.SettingsRepository
	crypto       *config.CryptoService
	probeManager *probe.Manager
	deployer     *xray.DeployOrchestrator
	authKey      []byte
	agentHub     *AgentHub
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
	if cfg.Secret != "" {
		h := sha256.Sum256([]byte("qy-auth-key:" + cfg.Secret))
		copy(authKey, h[:])
	} else if env := os.Getenv("AGENT_SECRET"); env != "" {
		h := sha256.Sum256([]byte("qy-auth-key:" + env))
		copy(authKey, h[:])
	} else {
		// Load existing persistent authKey from database, or generate and save permanently
		storedKey, err := settingsRepo.Get(model.SettingKeyAuthKey)
		if err == nil && len(storedKey) == 32 {
			copy(authKey, storedKey)
		} else {
			_, _ = rand.Read(authKey)
			_ = settingsRepo.Set(model.SettingKeyAuthKey, authKey)
		}
	}

	return &Server{
		cfg:          cfg,
		serverRepo:   serverRepo,
		nodeRepo:     nodeRepo,
		settingsRepo: settingsRepo,
		crypto:       crypto,
		probeManager: probeManager,
		deployer:     xray.NewDeployOrchestrator(),
		authKey:      authKey,
		agentHub:     NewAgentHub(),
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

	// WebSocket Routes (Protected)
	mux.HandleFunc("/ws/metrics", s.handleWSMetrics)
	mux.HandleFunc("/ws/tty", s.handleWSTTY)

	// Embedded Static React Web Frontend (Public, handles client routing)
	mux.Handle("/", web.Handler())

	return s.corsMiddleware(s.authMiddleware(mux))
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

	// Route: /api/v1/servers/:id/xray/*
	if len(parts) >= 2 && parts[1] == "xray" {
		if len(parts) >= 3 {
			switch parts[2] {
			case "deploy":
				s.handleDeploy(w, r, serverID)
				return
			case "action":
				s.handleXrayAction(w, r, serverID)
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

	rawCred, err := s.crypto.DecryptString(srv.SSHCredentialEncrypted)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "解密凭据失败: "+err.Error())
		return
	}

	ctx := context.Background()

	// Optional Cloudflare DNS auto-bind
	var cfV4, cfV6 string
	if req.AutoBindCF && req.Subdomain != "" {
		cf, _ := s.settingsRepo.GetCloudflare(s.crypto)
		if cf != nil && cf.APIToken != "" && cf.ZoneID != "" {
			cfClient, err := cloudflare.NewClient(cf.APIToken)
			if err == nil {
				res, err := cfClient.SyncDualStackRecord(ctx, cf.ZoneID, req.Subdomain, srv.Host, srv.DetectedIPv6, srv.NetworkType)
				if err != nil {
					s.writeError(w, http.StatusInternalServerError, "Cloudflare DNS 同步失败: "+err.Error())
					return
				}
				cfV4 = res.RecordIDV4
				cfV6 = res.RecordIDV6
			}
		}
	}

	deployRes, err := s.deployer.Deploy(ctx, xray.DeployOptions{
		Server:        srv,
		RawCredential: rawCred,
		Port:          req.Port,
		Subdomain:     req.Subdomain,
		DestSNI:       req.DestSNI,
		CryptoService: s.crypto,
	})
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "部署失败: "+err.Error())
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
	})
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

	rawCred, err := s.crypto.DecryptString(srv.SSHCredentialEncrypted)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "解密凭据失败: "+err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	isActive, err := s.deployer.ControlService(ctx, srv, rawCred, req.Action)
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

	rawCred, err := s.crypto.DecryptString(srv.SSHCredentialEncrypted)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "解密凭据失败: "+err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	info, err := xray.InspectServerXray(ctx, srv, rawCred)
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

	rawCred, err := s.crypto.DecryptString(srv.SSHCredentialEncrypted)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "解密凭据失败: "+err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	info, err := xray.UpdateServerXrayConfig(ctx, srv, rawCred, req.Config, req.AutoRestart)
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

	// 2. SSH into host and run uninstall script
	rawCred, err := s.crypto.DecryptString(srv.SSHCredentialEncrypted)
	if err == nil && rawCred != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		_ = s.deployer.Uninstall(ctx, srv, rawCred)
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
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "Invalid body: "+err.Error())
			return
		}

		if req.APIToken == "" {
			s.writeError(w, http.StatusBadRequest, "API Token 不能为空")
			return
		}

		cfClient, err := cloudflare.NewClient(req.APIToken)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, "初始化 Cloudflare 失败: "+err.Error())
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()

		if valid, err := cfClient.ValidateToken(ctx); err != nil || !valid {
			s.writeError(w, http.StatusBadRequest, "Cloudflare Token 校验失败: "+err.Error())
			return
		}

		zoneID := ""
		if req.Domain != "" {
			zid, err := cfClient.GetZoneID(ctx, req.Domain)
			if err != nil {
				s.writeError(w, http.StatusBadRequest, fmt.Sprintf("域名 %s 对应的 Zone 未找到: %v", req.Domain, err))
				return
			}
			zoneID = zid
		}

		cfg := &model.CloudflareConfig{
			APIToken: req.APIToken,
			ZoneID:   zoneID,
			ZoneName: req.Domain,
			Domain:   req.Domain,
		}

		if err := s.settingsRepo.SaveCloudflare(cfg, s.crypto); err != nil {
			s.writeError(w, http.StatusInternalServerError, "保存 Cloudflare 配置失败: "+err.Error())
			return
		}

		s.writeJSON(w, http.StatusOK, map[string]string{
			"message": "Cloudflare 配置保存成功",
			"zone_id": zoneID,
		})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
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
