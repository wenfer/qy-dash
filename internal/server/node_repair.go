package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/singbox"
	"qy-dash/internal/subscriber"
	"qy-dash/internal/xray"
)

// RepairOptions 控制「一键修复」的范围。指针布尔值用于区分「未传」与「显式 false」，
// 未传时默认轮换凭据并硬重启核心。
type RepairOptions struct {
	RotateCredentials *bool    `json:"rotate_credentials,omitempty"`
	RestartCore       *bool    `json:"restart_core,omitempty"`
	NodeIDs           []string `json:"node_ids,omitempty"`
}

func (o RepairOptions) rotate() bool  { return o.RotateCredentials == nil || *o.RotateCredentials }
func (o RepairOptions) restart() bool { return o.RestartCore == nil || *o.RestartCore }

type RepairNodeResult struct {
	NodeID    string `json:"node_id"`
	Protocol  string `json:"protocol"`
	Port      int    `json:"port"`
	Action    string `json:"action,omitempty"` // rotated / reissued / failed
	ShareLink string `json:"share_link,omitempty"`
	Error     string `json:"error,omitempty"`
}

type RepairReport struct {
	ServerID          string             `json:"server_id"`
	Success           bool               `json:"success"`
	Message           string             `json:"message"`
	Results           []RepairNodeResult `json:"results"`
	SyncError         string             `json:"sync_error,omitempty"`
	SubscriptionError string             `json:"subscription_error,omitempty"`
	RestartError      string             `json:"restart_error,omitempty"`
}

// RepairServer 修复一台主机上的节点凭据错配：生成自洽的密钥/密码与分享链接，
// 先用新凭据重建并下发核心配置，成功后再落库并刷新内置订阅源。
//
// 顺序至关重要：若先落库再下发，一旦下发失败，数据库/订阅已是新凭据而核心仍是旧凭据，
// 用户会陷入「面板显示正常但全部节点连不上」的更糟状态。这里只在下发成功后才写库。
func (s *Server) RepairServer(ctx context.Context, serverID string, opts RepairOptions) (*RepairReport, error) {
	report := &RepairReport{ServerID: serverID, Results: []RepairNodeResult{}}
	if s.serverRepo == nil || s.nodeRepo == nil || s.crypto == nil {
		return nil, fmt.Errorf("服务未初始化数据库或加密组件，无法执行修复")
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		if err != nil {
			return nil, fmt.Errorf("读取服务器 %s 失败: %w", serverID, err)
		}
		return nil, fmt.Errorf("服务器 %s 不存在", serverID)
	}

	dbNodes, err := s.nodeRepo.ListByServerID(serverID)
	if err != nil {
		return nil, fmt.Errorf("读取服务器 %s 节点失败: %w", serverID, err)
	}

	wanted := make(map[string]bool, len(opts.NodeIDs))
	for _, id := range opts.NodeIDs {
		wanted[id] = true
	}
	selected := make([]*model.XrayNode, 0, len(dbNodes))
	for _, n := range dbNodes {
		if len(wanted) > 0 && !wanted[n.ID] {
			continue
		}
		selected = append(selected, cloneXrayNode(n))
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("服务器 %s 没有匹配的可修复节点", serverID)
	}

	runner, rawCred, err := s.getRunnerAndCred(ctx, srv)
	if err != nil {
		return nil, fmt.Errorf("服务器 %s 无法连接: %w", serverID, err)
	}
	// Agent 离线时把 SSH 凭据适配成 runner，避免 nil 调用。
	runner = singBoxScriptRunner(ctx, srv, rawCred, runner)
	if runner == nil {
		return nil, fmt.Errorf("服务器 %s 没有可用的脚本执行通道", serverID)
	}

	// 1) 在内存中轮换凭据并重建分享链接，此时数据库仍是旧值。
	rotated := make(map[string]*model.XrayNode, len(selected))
	var changed []*model.XrayNode
	for _, n := range selected {
		res := RepairNodeResult{NodeID: n.ID, Protocol: string(n.Protocol), Port: n.ListenPort}
		action, err := s.repairNodeCredentials(n, opts.rotate())
		if err != nil {
			res.Action = "failed"
			res.Error = err.Error()
			report.Results = append(report.Results, res)
			log.Printf("[节点修复] %s 凭据重建失败: %v", nodeLabel(n), err)
			continue
		}
		res.Action = action
		res.ShareLink = n.ShareLink
		report.Results = append(report.Results, res)
		rotated[n.ID] = n
		changed = append(changed, n)
	}
	if len(changed) == 0 {
		report.Message = "所有选中节点的凭据重建均失败，未改动线上配置"
		return report, nil
	}

	// 2) 用「新旧混合」的节点列表下发配置：未选中节点保持原样，选中节点用新凭据。
	// 派生订阅用户也基于这份列表计算，保证 Hysteria2 base secret 与核心配置同源。
	hasSingBox := false
	for _, n := range dbNodes {
		if n.Core == model.ProxyCoreSingBox || n.Protocol == model.ProtocolHysteria2 || strings.Contains(strings.ToLower(string(n.Protocol)), "hysteria") {
			hasSingBox = true
			break
		}
	}
	applyNodes := make([]*model.XrayNode, 0, len(dbNodes))
	for _, n := range dbNodes {
		target := n
		if replacement := rotated[n.ID]; replacement != nil {
			target = replacement
		}
		if hasSingBox {
			target.Core = model.ProxyCoreSingBox
		}
		applyNodes = append(applyNodes, target)
	}

	if err := s.applyProxyClients(ctx, srv, runner, rawCred, applyNodes); err != nil {
		report.SyncError = err.Error()
		report.Message = "新凭据已生成，但核心配置下发失败；数据库与订阅未改动，请检查 Agent 连接后重试"
		return report, nil
	}

	// 3) 下发成功后才落库，避免核心与订阅长期处于错配状态。
	var persistErrs []error
	for _, n := range changed {
		if err := s.nodeRepo.Update(n); err != nil {
			log.Printf("[节点修复] %s 落库失败: %v", nodeLabel(n), err)
			persistErrs = append(persistErrs, fmt.Errorf("节点 %s 落库失败: %w", nodeLabel(n), err))
		}
	}
	if len(persistErrs) > 0 {
		report.SyncError = errors.Join(persistErrs...).Error()
		report.Message = fmt.Sprintf("核心配置已更新，但部分节点凭据未能写入数据库: %v", errors.Join(persistErrs...))
		return report, nil
	}

	// 4) 内置订阅源的内容哈希来自节点分享链接，必须主动刷新才能立刻让客户端拿到新凭据。
	if err := s.refreshBuiltinSubSources(ctx); err != nil {
		report.SubscriptionError = err.Error()
	}

	// 5) 按用户要求硬重启核心（下发阶段已平滑 reload/restart，这里确保状态完全重置）。
	if opts.restart() {
		if err := s.restartProxyCores(ctx, srv, runner, rawCred, applyNodes); err != nil {
			report.RestartError = err.Error()
		}
	}

	report.Success = report.SubscriptionError == "" && report.RestartError == ""
	if report.Success {
		report.Message = fmt.Sprintf("修复完成：%d 个节点凭据已重建，核心配置已下发并重启，订阅缓存已刷新", len(changed))
	} else {
		report.Message = "修复基本完成，但刷新订阅或重启核心时出现问题，请查看错误详情"
	}
	return report, nil
}

func cloneXrayNode(n *model.XrayNode) *model.XrayNode {
	if n == nil {
		return nil
	}
	c := *n
	if len(n.PrivateKeyEncrypted) > 0 {
		c.PrivateKeyEncrypted = append([]byte(nil), n.PrivateKeyEncrypted...)
	} else {
		c.PrivateKeyEncrypted = []byte{}
	}
	if len(n.CredentialEncrypted) > 0 {
		c.CredentialEncrypted = append([]byte(nil), n.CredentialEncrypted...)
	} else {
		c.CredentialEncrypted = []byte{}
	}
	return &c
}

// repairNodeCredentials 重建单个节点的密钥/密码与分享链接。
// rotate=false 时保留现有凭据，仅按现有私钥重新签发分享链接（用于修复链接漂移）。
func (s *Server) repairNodeCredentials(n *model.XrayNode, rotate bool) (string, error) {
	proto := strings.ToLower(string(n.Protocol))
	isReality := n.Protocol == model.ProtocolVLESSReality || strings.Contains(proto, "reality") || strings.Contains(proto, "vless")
	isHy2 := n.Protocol == model.ProtocolHysteria2 || strings.Contains(proto, "hysteria")
	if !isReality && !isHy2 {
		return "", fmt.Errorf("不支持的协议 %q", n.Protocol)
	}

	params := map[string]string{}
	host, name, port := n.Domain, nodeLabel(n), n.ListenPort
	if parsed, err := subscriber.ParseURI(n.ShareLink); err == nil {
		params = parsed.Params
		if parsed.Host != "" {
			host = parsed.Host
		}
		if parsed.Name != "" {
			name = parsed.Name
		}
		if parsed.Port > 0 {
			port = parsed.Port
		}
	}
	if host == "" {
		return "", fmt.Errorf("节点未记录域名且分享链接缺少主机，无法重建链接")
	}
	if port <= 0 {
		return "", fmt.Errorf("节点未记录监听端口，无法重建链接")
	}

	if isReality {
		sni := strings.TrimSpace(n.ServerName)
		if sni == "" {
			sni = strings.TrimSpace(params["sni"])
		}
		if sni == "" {
			sni = xray.DefaultDestSNI
		}

		privateKey := ""
		if rotate {
			kp, err := xray.GenerateRealityKeyPair()
			if err != nil {
				return "", fmt.Errorf("生成 Reality 密钥对失败: %w", err)
			}
			sid, err := xray.GenerateShortID()
			if err != nil {
				return "", fmt.Errorf("生成 Reality short-id 失败: %w", err)
			}
			privateKey, n.PublicKey, n.ShortID = kp.PrivateKey, kp.PublicKey, sid
			n.UUID = xray.GenerateUUID()
		} else {
			var err error
			privateKey, err = s.syncNodeSecret("Reality 私钥", n.PrivateKeyEncrypted, n.ShareLink, "")
			if err != nil {
				return "", err
			}
			derived, err := xray.DerivePublicKeyFromPrivate(privateKey)
			if err != nil {
				return "", fmt.Errorf("现有 Reality 私钥无效，请改用轮换模式: %w", err)
			}
			n.PublicKey = derived
		}

		enc, err := s.crypto.EncryptString(privateKey)
		if err != nil {
			return "", fmt.Errorf("加密 Reality 私钥失败: %w", err)
		}
		n.PrivateKeyEncrypted = enc
		n.ServerName = sni
		n.ShareLink = xray.BuildRealityShareLink(xray.ShareLinkParams{
			UUID:      n.UUID,
			Host:      host,
			Port:      port,
			PublicKey: n.PublicKey,
			ShortID:   n.ShortID,
			SNI:       sni,
			NodeName:  name,
		})
		if rotate {
			return "rotated", nil
		}
		return "reissued", nil
	}

	// Hysteria2：核心侧与订阅侧统一从分享链接取 base secret，因此必须两处一起更新。
	n.Core = model.ProxyCoreSingBox
	n.Transport = "udp-quic"
	password := ""
	if rotate {
		var err error
		password, err = singbox.GeneratePassword()
		if err != nil {
			return "", err
		}
	} else {
		var err error
		password, err = s.hysteriaBaseSecret(n)
		if err != nil {
			return "", err
		}
	}
	enc, err := s.crypto.EncryptString(password)
	if err != nil {
		return "", fmt.Errorf("加密 Hysteria2 密码失败: %w", err)
	}
	n.CredentialEncrypted = enc
	if n.PrivateKeyEncrypted == nil {
		n.PrivateKeyEncrypted = []byte{}
	}

	sni := strings.TrimSpace(n.ServerName)
	if sni == "" {
		sni = strings.TrimSpace(params["sni"])
	}
	if sni == "" {
		sni = host
	}
	n.ServerName = sni
	n.ShareLink = singbox.BuildHysteria2ShareLink(singbox.Hysteria2LinkOptions{
		Password:   password,
		Host:       host,
		ServerName: sni,
		NodeName:   name,
		Port:       port,
		Insecure:   strings.TrimSpace(params["insecure"]) == "1",
	})
	if rotate {
		return "rotated", nil
	}
	return "reissued", nil
}

func (s *Server) refreshBuiltinSubSources(ctx context.Context) error {
	if s.subSourceRepo == nil || s.subManager == nil {
		return nil
	}
	sources, err := s.subSourceRepo.List()
	if err != nil {
		return fmt.Errorf("读取订阅源失败: %w", err)
	}
	var errs []error
	for _, src := range sources {
		if src == nil || src.SourceType != model.SubSourceBuiltinXray {
			continue
		}
		if err := s.subManager.RefreshSource(ctx, src.ID); err != nil {
			errs = append(errs, fmt.Errorf("订阅源 %s: %w", src.ID, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Server) restartProxyCores(ctx context.Context, srv *model.Server, runner func(string) (string, error), rawCred string, nodes []*model.XrayNode) error {
	seen := map[model.ProxyCore]bool{}
	var errs []error
	for _, n := range nodes {
		core := n.Core
		if seen[core] {
			continue
		}
		seen[core] = true
		switch core {
		case model.ProxyCoreSingBox:
			if s.singboxDeployer != nil {
				if _, err := s.singboxDeployer.ControlService("restart", runner); err != nil {
					errs = append(errs, fmt.Errorf("重启 sing-box 失败: %w", err))
				}
			}
		default:
			if s.deployer != nil {
				if _, err := s.deployer.ControlService(ctx, srv, rawCred, "restart", runner); err != nil {
					errs = append(errs, fmt.Errorf("重启 Xray 失败: %w", err))
				}
			}
		}
	}
	return errors.Join(errs...)
}

func decodeRepairOptions(r *http.Request) (RepairOptions, error) {
	var opts RepairOptions
	if r.Body == nil {
		return opts, nil
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&opts); err != nil && err.Error() != "EOF" {
		return opts, err
	}
	return opts, nil
}

// handleRepairServer: POST /api/v1/servers/:id/repair
func (s *Server) handleRepairServer(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	opts, err := decodeRepairOptions(r)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "请求参数无效: "+err.Error())
		return
	}
	unlock, ok := s.acquireProxyOperation(w, serverID)
	if !ok {
		return
	}
	defer unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	report, err := s.RepairServer(ctx, serverID, opts)
	if err != nil {
		s.writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, report)
}

// handleRepairAllServers: POST /api/v1/repair
func (s *Server) handleRepairAllServers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	opts, err := decodeRepairOptions(r)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "请求参数无效: "+err.Error())
		return
	}
	if s.serverRepo == nil {
		s.writeError(w, http.StatusInternalServerError, "服务未初始化服务器仓储")
		return
	}
	servers, err := s.serverRepo.List()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	reports := make([]*RepairReport, 0, len(servers))
	for _, srv := range servers {
		if srv == nil {
			continue
		}
		unlock, ok := s.tryProxyOperation(srv.ID)
		if !ok {
			reports = append(reports, &RepairReport{
				ServerID: srv.ID,
				Message:  "该主机正在执行其他代理操作，已跳过",
				Results:  []RepairNodeResult{},
			})
			continue
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		report, err := s.RepairServer(ctx, srv.ID, opts)
		cancel()
		unlock()
		if err != nil {
			reports = append(reports, &RepairReport{ServerID: srv.ID, Message: err.Error(), Results: []RepairNodeResult{}})
			continue
		}
		reports = append(reports, report)
	}

	okCount := 0
	for _, report := range reports {
		if report != nil && report.Success {
			okCount++
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"success": okCount == len(reports) && len(reports) > 0,
		"reports": reports,
	})
}
