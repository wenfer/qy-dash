package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"qy-dash/internal/cloudflare"
	"qy-dash/internal/model"

	"github.com/gorilla/websocket"
)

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

		runner, err := s.getAgentRunner(ctx, srv)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		res, err := s.qualityTester.RunTest(ctx, srv, runner)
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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析参数失败: "+err.Error())
		return
	}

	targetHost := strings.TrimSpace(req.TargetHost)
	if targetHost == "" {
		targetHost = srv.Host
	}

	var targets []model.PortTarget
	if strings.TrimSpace(req.Ports) != "" {
		targets, err = model.ParseConnectivityPorts(req.Ports)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, "解析端口失败: "+err.Error())
			return
		}
	} else {
		sshPort := srv.SSHPort
		if sshPort <= 0 {
			sshPort = 22
		}
		for _, port := range []int{sshPort, 80, 443} {
			targets = append(targets, model.PortTarget{Port: port, Protocol: "tcp"})
		}
		nodes, listErr := s.nodeRepo.ListByServerID(serverID)
		if listErr != nil {
			s.writeError(w, http.StatusInternalServerError, listErr.Error())
			return
		}
		for _, node := range nodes {
			protocol := "tcp"
			if node.Protocol == model.ProtocolHysteria2 || strings.HasPrefix(node.Transport, "udp") {
				protocol = "udp"
			}
			targets = append(targets, model.PortTarget{Port: node.ListenPort, Protocol: protocol})
		}
	}

	timeout := 2500 * time.Millisecond
	if req.TimeoutMs > 0 && req.TimeoutMs <= 10000 {
		timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	var runner func(script string) (string, error)
	if req.CheckLocal {
		runner, _ = s.getAgentRunner(ctx, srv)
	}

	resp := s.portChecker.CheckHostTargets(ctx, targetHost, targets, timeout, runner)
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

	targets, err := model.ParseConnectivityPorts(req.Ports)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "解析端口定义失败: "+err.Error())
		return
	}

	timeout := 2500 * time.Millisecond
	if req.TimeoutMs > 0 && req.TimeoutMs <= 10000 {
		timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	resp := s.portChecker.CheckHostTargets(ctx, targetHost, targets, timeout, nil)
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

// WebSocket /ws/metrics 实时推送主机探针指标更新
func (s *Server) handleWSMetrics(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	ch := s.probeManager.Subscribe()
	defer s.probeManager.Unsubscribe(ch)

	// 后台 Ping 保活：防止 NAT 网关或反向代理因空闲切断连接
	pingTicker := time.NewTicker(25 * time.Second)
	defer pingTicker.Stop()

	pongCh := make(chan struct{}, 1)

	// 监听对端连接关闭、Pong 与客户端应用层 "ping"，快速探测半开 TCP 连接并响应前端心跳
	closeChan := make(chan struct{})
	go func() {
		defer close(closeChan)
		conn.SetReadLimit(512)
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		conn.SetPongHandler(func(string) error {
			_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
			return nil
		})
		for {
			mt, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
			if mt == websocket.TextMessage && strings.TrimSpace(string(msg)) == "ping" {
				select {
				case pongCh <- struct{}{}:
				default:
				}
			}
		}
	}()

	for {
		select {
		case <-closeChan:
			return
		case <-pongCh:
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"pong"}`)); err != nil {
				return
			}
		case <-pingTicker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case sws, ok := <-ch:
			if !ok {
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteJSON(sws); err != nil {
				return
			}
		}
	}
}

// findServerForNode 根据订阅节点的 sourceID 或 host 反查受管 VPS 服务器
func (s *Server) findServerForNode(sourceID string, host string) *model.Server {
	cleanHost := strings.Trim(strings.TrimSpace(host), "[]")

	// 1. 若 sourceID 明确指向某个受管服务器
	if sourceID != "" && sourceID != "builtin_xray" {
		if srv, err := s.serverRepo.GetByID(sourceID); err == nil && srv != nil {
			return srv
		}
	}

	// 2. 若是自建节点 (builtin_xray)，尝试从 xray_nodes 关联查找 server_id
	if (sourceID == "builtin_xray" || strings.Contains(sourceID, "builtin")) && s.nodeRepo != nil && cleanHost != "" {
		if nodes, err := s.nodeRepo.ListWithShareLink(); err == nil {
			for _, n := range nodes {
				if strings.EqualFold(n.Domain, cleanHost) || strings.EqualFold(n.ServerName, cleanHost) {
					if srv, err := s.serverRepo.GetByID(n.ServerID); err == nil && srv != nil {
						return srv
					}
				}
			}
		}
	}

	// 3. 通过 Host / DetectedIPv4 / DetectedIPv6 反查 Server
	if cleanHost != "" {
		if servers, err := s.serverRepo.List(); err == nil {
			for _, srv := range servers {
				if strings.EqualFold(srv.Host, cleanHost) ||
					strings.EqualFold(srv.DetectedIPv4, cleanHost) ||
					strings.EqualFold(srv.DetectedIPv6, cleanHost) {
					return srv
				}
			}
		}
	}

	return nil
}

// resolveServerQuality 联动 VPS 端安装的 Agent 双栈真实检测执行节点网络与送中诊断
func (s *Server) resolveServerQuality(ctx context.Context, sourceID string, host string) *model.IPQualityResult {
	srv := s.findServerForNode(sourceID, host)
	cleanHost := strings.Trim(strings.TrimSpace(host), "[]")

	if srv == nil {
		// 找不到对应受管服务器时，尝试在 qualityCache 中按 host 匹配历史缓存
		if cleanHost != "" {
			var matched *model.IPQualityResult
			s.qualityCache.Range(func(k, val any) bool {
				if q, ok := val.(*model.IPQualityResult); ok {
					if q.PublicIP == cleanHost || q.IPv4 == cleanHost || q.IPv6 == cleanHost {
						matched = q
						return false
					}
				}
				return true
			})
			return matched
		}
		return nil
	}

	// 1. 优先命中 10 分钟以内的有效内存缓存，避免频繁向 Agent 发起重复测试
	if val, ok := s.qualityCache.Load(srv.ID); ok {
		if q, ok := val.(*model.IPQualityResult); ok {
			if time.Since(q.TestedAt) < 10*time.Minute {
				return q
			}
		}
	}

	// 2. 检查 VPS 是否在线 (通过 Agent 隧道或测试提供者)
	runner, err := s.getAgentRunner(ctx, srv)
	if err != nil {
		// Agent 离线，兜底返回历史缓存（哪怕过期）
		if val, ok := s.qualityCache.Load(srv.ID); ok {
			if q, ok := val.(*model.IPQualityResult); ok {
				return q
			}
		}
		return nil
	}

	// 3. 通过 VPS 端 Agent 实际执行双网卡/双栈网络与送中真实诊断
	testCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	res, testErr := s.qualityTester.RunTest(testCtx, srv, runner)
	if testErr == nil && res != nil {
		s.qualityCache.Store(srv.ID, res)
		return res
	}

	// 探测失败时兜底返回已有缓存
	if val, ok := s.qualityCache.Load(srv.ID); ok {
		if q, ok := val.(*model.IPQualityResult); ok {
			return q
		}
	}
	return nil
}
