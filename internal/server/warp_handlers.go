package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/proxycore"
)

// POST /api/v1/warp/register
// 一键向 Cloudflare WARP 接口注册免费设备密钥对与地址，返回给前端表单填回。
func (s *Server) handleWARPRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	cfg, err := proxycore.RegisterFreeWARP(ctx, nil)
	if err != nil {
		s.writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, cfg)
}

// GET/PUT /api/v1/servers/:id/warp
func (s *Server) handleServerWARP(w http.ResponseWriter, r *http.Request, serverID string) {
	if s.serverRepo == nil {
		s.writeError(w, http.StatusServiceUnavailable, "服务未初始化")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "目标服务器不存在")
		return
	}

	switch r.Method {
	case http.MethodGet:
		cfg, err := s.serverRepo.GetWARPConfig(serverID, s.crypto)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		presetKeys := make([]string, 0, len(model.WARPDomainPresets))
		for k := range model.WARPDomainPresets {
			presetKeys = append(presetKeys, k)
		}
		sort.Strings(presetKeys)
		s.writeJSON(w, http.StatusOK, map[string]any{
			"config":  cfg.RedactedCopy(),
			"presets": presetKeys,
		})

	case http.MethodPut, http.MethodPost:
		unlock, ok := s.acquireProxyOperation(w, serverID)
		if !ok {
			return
		}
		defer unlock()

		var req model.ServerWARPConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析 WARP 配置失败: "+err.Error())
			return
		}

		// 若编辑时未重填私钥或 SOCKS5 密码（空串或脱敏占位符），则保留数据库内现有密文。
		existing, _ := s.serverRepo.GetWARPConfig(serverID, s.crypto)
		if existing != nil {
			if strings.TrimSpace(req.WGPrivateKey) == "" || req.WGPrivateKey == model.WARPRedactedMask {
				req.WGPrivateKey = existing.WGPrivateKey
			}
			if strings.TrimSpace(req.SocksPass) == "" || req.SocksPass == model.WARPRedactedMask {
				req.SocksPass = existing.SocksPass
			}
		}
		req.Normalize()
		if err := req.Validate(); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		// 先下发并重载线上核心，确认成功后才落库（铁律）。
		appliedToCore := false
		if s.nodeRepo != nil {
			nodes, err := s.nodeRepo.ListByServerID(serverID)
			if err != nil {
				s.writeError(w, http.StatusInternalServerError, "读取节点列表失败: "+err.Error())
				return
			}
			if len(nodes) > 0 {
				s.extendWriteDeadline(w, 90*time.Second)
				ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
				defer cancel()

				agentRunner, rawCred, err := s.getRunnerAndCred(ctx, srv)
				if err != nil {
					s.writeError(w, http.StatusBadRequest, "无法连接目标主机以热更新 WARP 配置，已拒绝落库: "+err.Error())
					return
				}
				runner := singBoxScriptRunner(ctx, srv, rawCred, agentRunner)
				if runner == nil {
					s.writeError(w, http.StatusBadRequest, "目标主机没有可用的执行通道，已拒绝落库")
					return
				}

				hasSingBox := false
				for _, n := range nodes {
					if n.Core == model.ProxyCoreSingBox || n.Protocol == model.ProtocolHysteria2 || n.Protocol == model.ProtocolAnyTLS {
						hasSingBox = true
						break
					}
				}
				if hasSingBox {
					if err := s.syncSingBoxNodesWithWARP(ctx, serverID, nodes, &req, runner); err != nil {
						s.writeError(w, http.StatusBadGateway, "下发 sing-box WARP 配置失败（已回滚，未修改数据库）: "+err.Error())
						return
					}
				} else {
					if err := s.syncXrayNodesWithWARP(ctx, srv, rawCred, nodes, &req, runner); err != nil {
						s.writeError(w, http.StatusBadGateway, "下发 Xray WARP 配置失败（已回滚，未修改数据库）: "+err.Error())
						return
					}
				}
				appliedToCore = true
			}
		}

		if err := s.serverRepo.SaveWARPConfig(serverID, &req, s.crypto); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if updated, err := s.serverRepo.GetByID(serverID); err == nil && updated != nil {
			s.probeManager.BroadcastServer(updated)
		}

		msg := "WARP 分流配置已保存（将在部署代理核心时自动生效）"
		if appliedToCore {
			msg = "WARP 分流配置已热应用到代理核心并持久化"
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"success":         true,
			"applied_to_core": appliedToCore,
			"message":         msg,
			"config":          req.RedactedCopy(),
		})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}
