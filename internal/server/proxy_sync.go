package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/singbox"
	"qy-dash/internal/subscriber"
	"qy-dash/internal/xray"
)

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

	profileHasPipeline := make(map[string]bool)
	profileEmbeds := make(map[string]bool)
	if s.subProfileRepo != nil {
		if profiles, err := s.subProfileRepo.List(); err == nil {
			for _, p := range profiles {
				if p != nil && p.NodePipeline != nil {
					profileHasPipeline[p.ID] = true
					profileEmbeds[p.ID] = p.NodePipeline.EmbedLocalNodes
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
		if profileHasPipeline[out.ProfileID] {
			includesLocal = profileEmbeds[out.ProfileID]
		} else {
			for _, ruleID := range out.RuleIDs {
				if ruleEmbeds[ruleID] {
					includesLocal = true
					break
				}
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
TMPDIR=$(mktemp -d /tmp/qy_singbox_test.XXXXXX)
trap 'rm -rf "$TMPDIR"' EXIT
cat << 'EOF' > "$TMPDIR/config.json"
%s
EOF
if [ -x /usr/local/bin/sing-box ]; then
    if ! CHECK_OUT=$(/usr/local/bin/sing-box check -c "$TMPDIR/config.json" 2>&1); then
        echo "QY_CHECK_FAILED: $CHECK_OUT" >&2
        exit 1
    fi
fi
if cmp -s "$TMPDIR/config.json" /usr/local/etc/sing-box/config.json 2>/dev/null; then
    echo "QY_CONFIG_UNCHANGED"
    exit 0
fi
if [ -f /usr/local/etc/sing-box/config.json ]; then
    cp -p /usr/local/etc/sing-box/config.json /usr/local/etc/sing-box/config.json.qy-bak || true
fi
cp -f "$TMPDIR/config.json" /usr/local/etc/sing-box/config.json
chmod 600 /usr/local/etc/sing-box/config.json

RESTART_OK=0
if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
    if (systemctl reload sing-box 2>/dev/null || systemctl restart sing-box 2>/dev/null) && systemctl is-active --quiet sing-box; then
        RESTART_OK=1
    fi
elif command -v rc-service >/dev/null 2>&1; then
    if rc-service sing-box restart 2>/dev/null && rc-service sing-box status >/dev/null 2>&1; then
        RESTART_OK=1
    fi
else
    if pkill -HUP -x sing-box 2>/dev/null && pgrep -x sing-box >/dev/null 2>&1; then
        RESTART_OK=1
    fi
fi

if [ "$RESTART_OK" -ne 1 ]; then
    if [ -f /usr/local/etc/sing-box/config.json.qy-bak ]; then
        cp -p /usr/local/etc/sing-box/config.json.qy-bak /usr/local/etc/sing-box/config.json
        systemctl restart sing-box 2>/dev/null || rc-service sing-box restart 2>/dev/null || true
    fi
    echo "QY_RESTART_FAILED" >&2
    exit 1
fi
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

func (s *Server) syncXrayNodes(ctx context.Context, srv *model.Server, nodes []*model.XrayNode, runner func(string) (string, error)) error {
	return s.syncXrayNodesWithWARP(ctx, srv, nodes, nil, runner)
}

func (s *Server) syncXrayNodesWithWARP(ctx context.Context, srv *model.Server, nodes []*model.XrayNode, warpOverride *model.ServerWARPConfig, runner func(string) (string, error)) error {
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
		if _, err := xray.UpdateServerXrayConfig(ctx, srv, newCfg, true, runner); err != nil {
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
	unlock, ok := s.tryProxyOperation(serverID)
	if !ok {
		if strict {
			return fmt.Errorf("服务器 %s 正在执行其他代理核心操作，请稍后重试", serverID)
		}
		return nil
	}
	defer unlock()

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

	// 仅在 Agent 在线时执行同步
	runner, err := s.getAgentRunner(ctx, srv)
	if err != nil {
		if strict {
			return fmt.Errorf("服务器 %s 无法连接: %w", serverID, err)
		}
		return nil // 主机暂时无法连接，等待后续上线时同步
	}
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

	return s.applyProxyClients(ctx, srv, runner, nodes)
}

// applyProxyClients 按节点实际 Core 分流并下发配置。nodes 可以是数据库中的节点，
// 也可以是修复流程中已轮换凭据但尚未落库的节点——这是保证「先下发、后落库」的关键。
// 单台主机只运行一个代理核心（sing-box 或 xray）。若主机部署了 Hysteria2 或有节点属于 sing-box，
// 则整台主机统一由 sing-box 承载并下发（包含 Reality 入站），避免双协议主机被拆散导致配置漏下发或核心冲突。
func (s *Server) applyProxyClients(ctx context.Context, srv *model.Server, runner func(string) (string, error), nodes []*model.XrayNode) error {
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
		if err := s.syncXrayNodes(ctx, srv, xrayNodes, runner); err != nil {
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
