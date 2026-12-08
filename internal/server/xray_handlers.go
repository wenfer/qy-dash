package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/proxycore"
	"qy-dash/internal/ssh"
	"qy-dash/internal/xray"
)

// singBoxScriptRunner adapts either the persistent Agent channel or SSH into
// the script-only runner used by the sing-box orchestrator.
func singBoxScriptRunner(ctx context.Context, srv *model.Server, rawCred string, agentRunner func(string) (string, error)) func(string) (string, error) {
	if agentRunner != nil {
		return agentRunner
	}
	if rawCred == "" {
		return nil
	}
	return func(script string) (string, error) {
		client, err := ssh.DialContext(ctx, srv, rawCred, 8*time.Second)
		if err != nil {
			return "", err
		}
		defer client.Close()
		stdout, stderr, err := client.RunContext(ctx, script)
		return strings.TrimSpace(stdout + "\n" + stderr), err
	}
}

func (s *Server) getRunnerAndCred(ctx context.Context, srv *model.Server) (func(script string) (string, error), string, error) {
	if s.runnerProvider != nil {
		return s.runnerProvider(ctx, srv)
	}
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

func (s *Server) handleRealitySNIRecommendation(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}
	if !s.agentHub.IsAgentOnline(serverID) {
		s.writeError(w, http.StatusBadRequest, "节点 Agent 当前离线，无法从 VPS 所在线路实测 SNI")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	runner := func(script string) (string, error) {
		return s.agentHub.ExecScript(ctx, serverID, script)
	}
	candidates, err := xray.RecommendRealitySNI(srv.DetectedIPv4, srv.DetectedIPv6, runner)
	if err != nil {
		s.writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"recommended": candidates[0],
		"candidates":  candidates,
		"method":      "node_tls13_h2_prefix_latency",
	})
}

func (s *Server) handleXrayAction(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	unlock, ok := s.acquireProxyOperation(w, serverID)
	if !ok {
		return
	}
	defer unlock()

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

	var isActive bool
	if node.Core == model.ProxyCoreSingBox {
		isActive, err = s.singboxDeployer.ControlService(req.Action, singBoxScriptRunner(ctx, srv, rawCred, agentRunner))
	} else {
		isActive, err = s.deployer.ControlService(ctx, srv, rawCred, req.Action, agentRunner)
	}
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "执行服务控制失败: "+err.Error())
		return
	}

	_ = s.nodeRepo.SetRunningByServerID(serverID, isActive)

	s.writeJSON(w, http.StatusOK, map[string]any{
		"message":    fmt.Sprintf("代理核心服务 [%s] 指令执行完成", req.Action),
		"is_running": isActive,
	})
}

func (s *Server) handleXrayInspect(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	unlock, ok := s.acquireProxyOperation(w, serverID)
	if !ok {
		return
	}
	defer unlock()

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}
	if node, _ := s.nodeRepo.GetByServerID(serverID); node != nil && node.Core == model.ProxyCoreSingBox {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		agentRunner, rawCred, err := s.getRunnerAndCred(ctx, srv)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		runner := singBoxScriptRunner(ctx, srv, rawCred, agentRunner)
		out, err := runner("cat /usr/local/etc/sing-box/config.json")
		if err != nil || !json.Valid([]byte(out)) {
			s.writeError(w, http.StatusBadGateway, "读取 sing-box 配置失败")
			return
		}
		nodes, err := s.nodeRepo.ListByServerID(serverID)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"core": "sing-box", "raw_config": out, "nodes": nodes})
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

	s.writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleXrayUpdateConfig(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	unlock, ok := s.acquireProxyOperation(w, serverID)
	if !ok {
		return
	}
	defer unlock()

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}
	if node, _ := s.nodeRepo.GetByServerID(serverID); node != nil && node.Core == model.ProxyCoreSingBox {
		s.writeError(w, http.StatusBadRequest, "该服务器运行 sing-box，不能通过 Xray 配置编辑器修改")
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

	unlock, ok := s.acquireProxyOperation(w, serverID)
	if !ok {
		return
	}
	defer unlock()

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
	if node.Core == model.ProxyCoreSingBox {
		s.writeError(w, http.StatusBadRequest, "sing-box 多协议实例请通过重新部署统一修改，避免只更新一个入站导致配置不一致")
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
			var encErr error
			newPrivEnc, encErr = s.crypto.EncryptString(privKey)
			if encErr != nil {
				s.writeError(w, http.StatusInternalServerError, "加密 Reality 私钥失败: "+encErr.Error())
				return
			}
		}
	}

	s.extendWriteDeadline(w, 90*time.Second)
	ctx, cancel := context.WithTimeout(r.Context(), 75*time.Second)
	defer cancel()

	// 4. Generate new configuration (preserving existing server WARP split-routing config)
	extraClients := s.getActiveSubClientsForServer(srv.ID)
	var warpCfg *model.ServerWARPConfig
	if s.serverRepo != nil {
		warpCfg, _ = s.serverRepo.GetWARPConfig(srv.ID, s.crypto)
	}
	cfgJSON, err := xray.GenerateRealityConfigWithOptions(xray.RealityConfigOptions{
		Port:         req.Port,
		UUID:         uuid,
		DestSNI:      req.DestSNI,
		PrivateKey:   privKey,
		ShortID:      shortID,
		ExtraClients: extraClients,
		WARP:         warpCfg,
	})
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
	if info == nil || !info.IsRunning {
		s.writeError(w, http.StatusInternalServerError, "Xray 核心重载后未处于运行状态，已拒绝更新数据库配置")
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

	unlock, ok := s.acquireProxyOperation(w, serverID)
	if !ok {
		return
	}
	defer unlock()
	nodes, err := s.nodeRepo.ListByServerID(serverID)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(nodes) == 0 {
		s.writeError(w, http.StatusNotFound, "该服务器尚未安装代理核心")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	agentRunner, rawCred, err := s.getRunnerAndCred(ctx, srv)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := proxycore.Clean(singBoxScriptRunner(ctx, srv, rawCred, agentRunner), nodes); err != nil {
		s.writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	_ = s.nodeRepo.SetRunningByServerID(serverID, false)
	for _, node := range nodes {
		if _, err := s.deleteNodeDNSRecords(node); err != nil {
			s.writeError(w, http.StatusBadGateway, "代理核心已卸载，但 DNS 清理失败，节点记录已保留以便重试: "+err.Error())
			return
		}
	}
	if err := s.nodeRepo.DeleteByServerID(serverID); err != nil {
		s.writeError(w, http.StatusInternalServerError, "远端已卸载，删除节点记录失败: "+err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"message": "代理核心、全部协议实例及关联解析已清理"})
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
	if node.Core == model.ProxyCoreSingBox {
		s.writeError(w, http.StatusBadRequest, "sing-box 节点暂不支持服务端 Xray 出站探测，请使用端口检测或客户端连通性测试")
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
