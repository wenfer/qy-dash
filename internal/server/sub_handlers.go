package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/subscriber"
)

// ============================================================
// 订阅转换管理端 API（需登录鉴权）
//
//	GET    /api/v1/subscriptions/sources
//	POST   /api/v1/subscriptions/sources
//	PUT    /api/v1/subscriptions/sources/:id
//	DELETE /api/v1/subscriptions/sources/:id
//	POST   /api/v1/subscriptions/sources/:id/preview
//	POST   /api/v1/subscriptions/sources/:id/refresh
//	（rules / outputs 同构，见各自 handler）
// ============================================================

// ---- 订阅源 ----

func (s *Server) handleSubSources(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		sources, err := s.subSourceRepo.List()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, sources)
	case http.MethodPost:
		s.createSubSource(w, r)
	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (s *Server) createSubSource(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name           string `json:"name"`
		Prefix         string `json:"prefix"`
		SourceType     string `json:"source_type"`
		URL            string `json:"url"`
		Format         string `json:"format"`
		Enabled        *bool  `json:"enabled"`
		SortOrder      int    `json:"sort_order"`
		RequestHeaders string `json:"request_headers"`
		TimeoutSec     int    `json:"timeout_sec"`
		ProxyMode      string `json:"proxy_mode"`
		ProbeMode      string `json:"probe_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		s.writeError(w, http.StatusBadRequest, "订阅源名称不能为空")
		return
	}

	sourceType := model.SubSourceType(req.SourceType)
	if sourceType == "" {
		sourceType = model.SubSourceRemote
	}
	// builtin_xray 曾是并入自建节点的等价入口，但与转换规则上的
	// embed_local_nodes 开关读取同一份 xray_nodes.share_link，功能完全重叠，
	// 且易造成「勾了自建源就必然并入」的误解。自建节点的纳入统一由规则控制，
	// 故不再允许新建该类型。历史 builtin_xray 源的读取能力仍保留在
	// subscriber.mergeNodes 中，存量数据由启动迁移收敛。
	if sourceType == model.SubSourceBuiltinXray {
		s.writeError(w, http.StatusBadRequest,
			"不再支持创建「本系统自建节点」源：请在转换规则中勾选「并入本系统自建节点」")
		return
	}
	if sourceType != model.SubSourceRemote {
		s.writeError(w, http.StatusBadRequest, "不支持的源类型")
		return
	}
	subURL := normalizeSubSourceURL(req.URL)
	if sourceType == model.SubSourceRemote && subURL == "" {
		s.writeError(w, http.StatusBadRequest, "远端订阅源必须填写 URL")
		return
	}

	src := &model.SubscriptionSource{
		Name:           strings.TrimSpace(req.Name),
		Prefix:         strings.Trim(req.Prefix, "\r\n"),
		SourceType:     sourceType,
		URLPlain:       subURL,
		Format:         subSourceFormatOrDefault(req.Format),
		Enabled:        true,
		SortOrder:      req.SortOrder,
		RequestHeaders: strings.TrimSpace(req.RequestHeaders),
		TimeoutSec:     normalizeSubTimeout(req.TimeoutSec),
		ProxyMode:      normalizeProxyMode(req.ProxyMode),
		ProbeMode:      normalizeProbeMode(req.ProbeMode),
	}
	if req.Enabled != nil {
		src.Enabled = *req.Enabled
	}

	if err := s.subSourceRepo.Create(src); err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusCreated, src)
}

// handleSubSourceByID 分发 /sources/:id 及其子动作。
func (s *Server) handleSubSourceByID(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/subscriptions/sources/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		s.writeError(w, http.StatusNotFound, "缺少订阅源 ID")
		return
	}
	id := parts[0]

	if len(parts) >= 2 {
		switch parts[1] {
		case "url":
			if r.Method != http.MethodGet {
				s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
				return
			}
			src, err := s.subSourceRepo.GetByID(id)
			if err != nil {
				s.writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if src == nil {
				s.writeError(w, http.StatusNotFound, "订阅源不存在")
				return
			}
			s.writeJSON(w, http.StatusOK, map[string]string{
				"id":  src.ID,
				"url": src.URLPlain,
			})
			return
		case "preview":
			if r.Method != http.MethodPost {
				s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
				return
			}
			preview := s.subManager.PreviewSource(r.Context(), id)
			s.writeJSON(w, http.StatusOK, preview)
			return
		case "refresh":
			if r.Method != http.MethodPost {
				s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
				return
			}
			if err := s.subManager.RefreshSource(r.Context(), id); err != nil {
				s.writeError(w, http.StatusBadGateway, err.Error())
				return
			}
			src, _ := s.subSourceRepo.GetByID(id)
			s.writeJSON(w, http.StatusOK, src)
			return
		case "detect":
			if r.Method != http.MethodPost {
				s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
				return
			}
			nodes, err := s.subSourceRepo.GetSourceNodes(id)
			if err != nil {
				s.writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			go s.subManager.DetectSongzhongForNodes(nodes)
			s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "node_count": len(nodes), "message": "已在后台启动节点存活与健康检测"})
			return
		}
		s.writeError(w, http.StatusNotFound, "未知的子路径")
		return
	}

	switch r.Method {
	case http.MethodGet:
		src, err := s.subSourceRepo.GetByID(id)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if src == nil {
			s.writeError(w, http.StatusNotFound, "订阅源不存在")
			return
		}
		s.writeJSON(w, http.StatusOK, src)
	case http.MethodPut:
		s.updateSubSource(w, r, id)
	case http.MethodDelete:
		if err := s.subSourceRepo.Delete(id); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]string{"message": "订阅源已删除"})
	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (s *Server) updateSubSource(w http.ResponseWriter, r *http.Request, id string) {
	existing, err := s.subSourceRepo.GetByID(id)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing == nil {
		s.writeError(w, http.StatusNotFound, "订阅源不存在")
		return
	}

	var req struct {
		Name           *string `json:"name"`
		Prefix         *string `json:"prefix"`
		URL            *string `json:"url"`
		Format         *string `json:"format"`
		Enabled        *bool   `json:"enabled"`
		SortOrder      *int    `json:"sort_order"`
		RequestHeaders *string `json:"request_headers"`
		TimeoutSec     *int    `json:"timeout_sec"`
		ProxyMode      *string `json:"proxy_mode"`
		ProbeMode      *string `json:"probe_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
		return
	}

	// URL 仅在显式传入非空值时更新（留空表示保持原密文）
	if req.URL != nil && strings.TrimSpace(*req.URL) != "" {
		newURL := normalizeSubSourceURL(*req.URL)
		if newURL != existing.URLPlain {
			existing.URLPlain = newURL
			// URL 变更后，旧的 ETag、内容哈希与用户流量信息均失效，清理以避免悬挂旧源状态
			existing.LastETag = ""
			existing.LastUserInfo = ""
		}
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.Prefix != nil {
		existing.Prefix = strings.Trim(*req.Prefix, "\r\n")
	}
	if req.Format != nil {
		existing.Format = subSourceFormatOrDefault(*req.Format)
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if req.SortOrder != nil {
		existing.SortOrder = *req.SortOrder
	}
	if req.RequestHeaders != nil {
		existing.RequestHeaders = strings.TrimSpace(*req.RequestHeaders)
	}
	if req.TimeoutSec != nil {
		existing.TimeoutSec = normalizeSubTimeout(*req.TimeoutSec)
	}
	oldProbeMode := existing.ProbeMode
	oldProxyMode := existing.ProxyMode
	if req.ProxyMode != nil {
		existing.ProxyMode = normalizeProxyMode(*req.ProxyMode)
	}
	if req.ProbeMode != nil {
		existing.ProbeMode = normalizeProbeMode(*req.ProbeMode)
	}

	if err := s.subSourceRepo.Update(existing); err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// 若测活模式变化（或跟随模式下请求网络变化），立即异步按新网络模式重测该源缓存节点
	if s.subManager != nil && (existing.ProbeMode != oldProbeMode || (existing.ProbeMode == model.SubProbeModeFollow && existing.ProxyMode != oldProxyMode)) {
		s.subManager.DetectSourceNodes(existing.ID, true)
	}
	s.writeJSON(w, http.StatusOK, existing)
}

// normalizeSubSourceURL 规整订阅源 URL：
// 1. 如果是从客户端一键导入链接 (如 clash://install-config?url=...) 提取真实 HTTP(S) 地址
// 2. 补全误丢失或未携带的 https:// 协议头，防止 https 被过滤
func normalizeSubSourceURL(raw string) string {
	val := strings.TrimSpace(raw)
	if val == "" {
		return ""
	}

	// 1. 尝试从 clash:// / stash:// / sub:// 等客户端一键导入链接中提取 url 参数
	if strings.Contains(val, "://") && !strings.HasPrefix(strings.ToLower(val), "http://") && !strings.HasPrefix(strings.ToLower(val), "https://") {
		if parsed, err := url.Parse(val); err == nil {
			if target := parsed.Query().Get("url"); target != "" {
				val = strings.TrimSpace(target)
			}
		}
	}

	// 2. 补齐 https://
	if strings.HasPrefix(val, "://") {
		val = "https" + val
	} else if !strings.HasPrefix(strings.ToLower(val), "http://") && !strings.HasPrefix(strings.ToLower(val), "https://") {
		val = "https://" + val
	}

	return val
}

// validateOutputReferences 校验输出引用的源、规则与整形方案均真实存在。
//
// 缺了这一步，前端传错一个 UUID 会导致订阅「成功返回 200 但少了节点」，
// 而运行期对查不到的引用是静默跳过的——用户完全无从排查。
//
// profileID 为空串是合法的，表示使用内置默认方案。
func (s *Server) validateOutputReferences(sourceIDs, ruleIDs []string, profileID string) error {
	for _, id := range sourceIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			return fmt.Errorf("订阅源 ID 不能为空")
		}
		src, err := s.subSourceRepo.GetByID(id)
		if err != nil {
			return fmt.Errorf("校验订阅源 %s 失败: %w", id, err)
		}
		if src == nil {
			return fmt.Errorf("订阅源不存在: %s", id)
		}
	}
	for _, id := range ruleIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			return fmt.Errorf("转换规则 ID 不能为空")
		}
		rule, err := s.subRuleRepo.GetByID(id)
		if err != nil {
			return fmt.Errorf("校验转换规则 %s 失败: %w", id, err)
		}
		if rule == nil {
			return fmt.Errorf("转换规则不存在: %s", id)
		}
	}
	// 分流规则写错 ID 时运行期会静默退回默认规则：用户配了一套分组，
	// 订阅里却只有默认的两个组，而界面显示着「已绑定规则」。
	if profileID = strings.TrimSpace(profileID); profileID != "" {
		p, err := s.subProfileRepo.GetByID(profileID)
		if err != nil {
			return fmt.Errorf("校验分流规则 %s 失败: %w", profileID, err)
		}
		if p == nil {
			return fmt.Errorf("分流规则不存在: %s", profileID)
		}
	}
	return nil
}

// ---- 转换规则 ----

func (s *Server) handleSubRules(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rules, err := s.subRuleRepo.List()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, rules)
	case http.MethodPost:
		var rule model.ConversionRule
		rule.FilterEmoji = true
		rule.FilterExpired = true
		rule.FilterInvalid = true
		if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
			return
		}
		if strings.TrimSpace(rule.Name) == "" {
			s.writeError(w, http.StatusBadRequest, "规则名称不能为空")
			return
		}
		normalizeSubRule(&rule)
		// 模板占位符在保存期校验：未知占位符渲染时会原样留在节点名里，
		// 用户只会以为是系统故障，而拼写错误在他自己身上
		if err := subscriber.ValidateRenameTemplate(rule.RenameTemplate); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.subRuleRepo.Create(&rule); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.syncRuleToProfiles(&rule)
		s.writeJSON(w, http.StatusCreated, rule)
	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (s *Server) handleSubRuleByID(w http.ResponseWriter, r *http.Request) {
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/subscriptions/rules/"), "/")
	if id == "" {
		s.writeError(w, http.StatusNotFound, "缺少规则 ID")
		return
	}

	switch r.Method {
	case http.MethodGet:
		rule, err := s.subRuleRepo.GetByID(id)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if rule == nil {
			s.writeError(w, http.StatusNotFound, "转换规则不存在")
			return
		}
		s.writeJSON(w, http.StatusOK, rule)
	case http.MethodPut:
		existing, err := s.subRuleRepo.GetByID(id)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if existing == nil {
			s.writeError(w, http.StatusNotFound, "转换规则不存在")
			return
		}
		var req model.ConversionRule
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
			return
		}
		req.ID = existing.ID
		req.CreatedAt = existing.CreatedAt
		if strings.TrimSpace(req.Name) == "" {
			s.writeError(w, http.StatusBadRequest, "规则名称不能为空")
			return
		}
		normalizeSubRule(&req)
		// 与创建同一套占位符校验：更新是覆盖语义，同样会把坏模板写进库
		if err := subscriber.ValidateRenameTemplate(req.RenameTemplate); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.subRuleRepo.Update(&req); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.syncRuleToProfiles(&req)
		go s.SyncProxyClientsForAllServers(context.Background())
		s.writeJSON(w, http.StatusOK, req)
	case http.MethodDelete:
		// 清理引用与删除规则由 RuleRepo.Delete 在同一事务内完成
		if err := s.subRuleRepo.Delete(id); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		go s.SyncProxyClientsForAllServers(context.Background())
		s.writeJSON(w, http.StatusOK, map[string]string{"message": "转换规则已删除"})
	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// ---- 输出订阅 ----

func (s *Server) handleSubOutputs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		outputs, err := s.subOutputRepo.List()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		base := s.getServerURL(r)
		for _, o := range outputs {
			o.SubURL = buildSubURL(base, o)
		}
		s.writeJSON(w, http.StatusOK, outputs)
	case http.MethodPost:
		s.createSubOutput(w, r)
	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (s *Server) createSubOutput(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name               string   `json:"name"`
		Format             string   `json:"format"`
		SourceIDs          []string `json:"source_ids"`
		RuleIDs            []string `json:"rule_ids"`
		ProfileID          string   `json:"profile_id"`
		StripPrefix        string   `json:"strip_prefix"`
		StripEmoji         *bool    `json:"strip_emoji"`
		CacheTTLSec        int      `json:"cache_ttl_sec"`
		Enabled            *bool    `json:"enabled"`
		TrafficLimitBytes  int64    `json:"traffic_limit_bytes"`
		TrafficUsedBytes   int64    `json:"traffic_used_bytes"`
		TrafficExpireAt    *string  `json:"traffic_expire_at"`
		OverQuotaAction    string   `json:"over_quota_action"`
		TrafficResetDay    int      `json:"traffic_reset_day"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		s.writeError(w, http.StatusBadRequest, "输出订阅名称不能为空")
		return
	}
	format, err := normalizeOutputFormat(req.Format)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	profileID := strings.TrimSpace(req.ProfileID)
	if profileID == "" && s.subProfileRepo != nil {
		if profiles, _ := s.subProfileRepo.List(); len(profiles) > 0 {
			profileID = profiles[0].ID
		}
	}
	ruleIDs := req.RuleIDs
	if len(ruleIDs) == 0 && s.subRuleRepo != nil {
		if rules, _ := s.subRuleRepo.List(); len(rules) > 0 {
			ruleIDs = []string{rules[0].ID}
		}
	}

	if err := s.validateOutputReferences(req.SourceIDs, ruleIDs, profileID); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	token, err := generateSubToken()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	stripEmoji := true
	if req.StripEmoji != nil {
		stripEmoji = *req.StripEmoji
	}

	out := &model.SubscriptionOutput{
		Name:               strings.TrimSpace(req.Name),
		Token:              token,
		Format:             format,
		SourceIDs:          req.SourceIDs,
		RuleIDs:            ruleIDs,
		ProfileID:          profileID,
		StripPrefix:        strings.TrimSpace(req.StripPrefix),
		StripEmoji:         stripEmoji,
		CacheTTLSec:        normalizeSubCacheTTL(req.CacheTTLSec),
		Enabled:            true,
		TrafficLimitBytes:  req.TrafficLimitBytes,
		TrafficUsedBytes:   req.TrafficUsedBytes,
		OverQuotaAction:    req.OverQuotaAction,
		TrafficResetDay:    req.TrafficResetDay,
	}
	if out.TrafficLimitBytes < 0 {
		out.TrafficLimitBytes = 0
	}
	if out.TrafficUsedBytes < 0 {
		out.TrafficUsedBytes = 0
	}
	if out.TrafficResetDay < 0 || out.TrafficResetDay > 28 {
		out.TrafficResetDay = 0
	}
	if out.TrafficResetDay > 0 {
		now := time.Now().UTC()
		out.TrafficLastResetAt = &now
	}
	if out.OverQuotaAction != "notice" {
		out.OverQuotaAction = "block"
	}
	if req.TrafficExpireAt != nil && strings.TrimSpace(*req.TrafficExpireAt) != "" {
		expStr := strings.TrimSpace(*req.TrafficExpireAt)
		if t, err := time.Parse(time.RFC3339, expStr); err == nil {
			utc := t.UTC()
			out.TrafficExpireAt = &utc
		} else if t, err := time.Parse("2006-01-02", expStr); err == nil {
			utc := time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 0, time.UTC)
			out.TrafficExpireAt = &utc
		}
	}
	if req.Enabled != nil {
		out.Enabled = *req.Enabled
	}

	if err := s.subOutputRepo.Create(out); err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	go s.SyncProxyClientsForAllServers(context.Background())
	out.SubURL = buildSubURL(s.getServerURL(r), out)
	s.writeJSON(w, http.StatusCreated, out)
}

func (s *Server) handleSubOutputByID(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/subscriptions/outputs/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) == 0 || parts[0] == "" {
		s.writeError(w, http.StatusNotFound, "缺少输出订阅 ID")
		return
	}
	id := parts[0]

	if len(parts) >= 2 {
		switch parts[1] {
		case "reset-traffic":
			if r.Method != http.MethodPost {
				s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
				return
			}
			if err := s.subOutputRepo.ResetTraffic(id); err != nil {
				s.writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			go s.SyncProxyClientsForAllServers(context.Background())
			out, err := s.subOutputRepo.GetByID(id)
			if err != nil || out == nil {
				s.writeError(w, http.StatusNotFound, "输出订阅不存在")
				return
			}
			out.SubURL = buildSubURL(s.getServerURL(r), out)
			s.writeJSON(w, http.StatusOK, out)
			return
		case "rotate-token":
			if r.Method != http.MethodPost {
				s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
				return
			}
			token, err := generateSubToken()
			if err != nil {
				s.writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if err := s.subOutputRepo.RotateToken(id, token); err != nil {
				s.writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			out, err := s.subOutputRepo.GetByID(id)
			if err != nil || out == nil {
				s.writeError(w, http.StatusNotFound, "输出订阅不存在")
				return
			}
			out.SubURL = buildSubURL(s.getServerURL(r), out)
			s.writeJSON(w, http.StatusOK, out)
			return
		case "preview":
			if r.Method != http.MethodPost {
				s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
				return
			}
			format := model.SubOutputFormat(r.URL.Query().Get("format"))
			if format != "" {
				if _, err := normalizeOutputFormat(string(format)); err != nil {
					s.writeError(w, http.StatusBadRequest, err.Error())
					return
				}
			}
			preview := s.subManager.PreviewOutput(r.Context(), id, format)
			s.writeJSON(w, http.StatusOK, preview)
			return
		}
		s.writeError(w, http.StatusNotFound, "未知的子路径")
		return
	}

	switch r.Method {
	case http.MethodGet:
		out, err := s.subOutputRepo.GetByID(id)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if out == nil {
			s.writeError(w, http.StatusNotFound, "输出订阅不存在")
			return
		}
		out.SubURL = buildSubURL(s.getServerURL(r), out)
		s.writeJSON(w, http.StatusOK, out)
	case http.MethodPut:
		s.updateSubOutput(w, r, id)
	case http.MethodDelete:
		if err := s.subOutputRepo.Delete(id); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		go s.SyncProxyClientsForAllServers(context.Background())
		s.writeJSON(w, http.StatusOK, map[string]string{"message": "输出订阅已删除"})
	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (s *Server) updateSubOutput(w http.ResponseWriter, r *http.Request, id string) {
	existing, err := s.subOutputRepo.GetByID(id)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing == nil {
		s.writeError(w, http.StatusNotFound, "输出订阅不存在")
		return
	}

	var req struct {
		Name              *string   `json:"name"`
		Format            *string   `json:"format"`
		SourceIDs         *[]string `json:"source_ids"`
		RuleIDs           *[]string `json:"rule_ids"`
		ProfileID         *string   `json:"profile_id"`
		StripPrefix       *string   `json:"strip_prefix"`
		StripEmoji        *bool     `json:"strip_emoji"`
		CacheTTLSec       *int      `json:"cache_ttl_sec"`
		Enabled           *bool     `json:"enabled"`
		TrafficLimitBytes *int64    `json:"traffic_limit_bytes"`
		TrafficUsedBytes  *int64    `json:"traffic_used_bytes"`
		TrafficExpireAt   *string   `json:"traffic_expire_at"`
		OverQuotaAction   *string   `json:"over_quota_action"`
		TrafficResetDay   *int      `json:"traffic_reset_day"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
		return
	}

	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.Format != nil {
		format, err := normalizeOutputFormat(*req.Format)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		existing.Format = format
	}
	if req.SourceIDs != nil {
		existing.SourceIDs = *req.SourceIDs
	}
	if req.RuleIDs != nil {
		existing.RuleIDs = *req.RuleIDs
	}
	// 允许传空串来解绑方案（回到内置默认），所以不做「非空才赋值」的过滤
	if req.ProfileID != nil {
		existing.ProfileID = strings.TrimSpace(*req.ProfileID)
	}
	if req.StripPrefix != nil {
		existing.StripPrefix = strings.TrimSpace(*req.StripPrefix)
	}
	if req.StripEmoji != nil {
		existing.StripEmoji = *req.StripEmoji
	}
	if req.CacheTTLSec != nil {
		existing.CacheTTLSec = normalizeSubCacheTTL(*req.CacheTTLSec)
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if req.TrafficLimitBytes != nil {
		limit := *req.TrafficLimitBytes
		if limit < 0 {
			limit = 0
		}
		existing.TrafficLimitBytes = limit
	}
	if req.TrafficUsedBytes != nil {
		used := *req.TrafficUsedBytes
		if used < 0 {
			used = 0
		}
		existing.TrafficUsedBytes = used
	}
	if req.OverQuotaAction != nil {
		action := strings.TrimSpace(*req.OverQuotaAction)
		if action != "notice" {
			action = "block"
		}
		existing.OverQuotaAction = action
	}
	if req.TrafficResetDay != nil {
		day := *req.TrafficResetDay
		if day < 0 || day > 28 {
			day = 0
		}
		if day > 0 && (existing.TrafficResetDay != day || existing.TrafficLastResetAt == nil) {
			now := time.Now().UTC()
			existing.TrafficLastResetAt = &now
		}
		existing.TrafficResetDay = day
	}
	if req.TrafficExpireAt != nil {
		expStr := strings.TrimSpace(*req.TrafficExpireAt)
		if expStr == "" {
			existing.TrafficExpireAt = nil
		} else if t, err := time.Parse(time.RFC3339, expStr); err == nil {
			utc := t.UTC()
			existing.TrafficExpireAt = &utc
		} else if t, err := time.Parse("2006-01-02", expStr); err == nil {
			utc := time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 0, time.UTC)
			existing.TrafficExpireAt = &utc
		}
	}

	// 以最终生效的引用做校验（请求未携带的字段沿用原值）
	if err := s.validateOutputReferences(existing.SourceIDs, existing.RuleIDs, existing.ProfileID); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := s.subOutputRepo.Update(existing); err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	go s.SyncProxyClientsForAllServers(context.Background())
	existing.SubURL = buildSubURL(s.getServerURL(r), existing)
	s.writeJSON(w, http.StatusOK, existing)
}

// ---- 辅助 ----

// generateSubToken 生成 256 位熵的公开访问凭据。
func generateSubToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成订阅 Token 失败: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// buildSubURL 拼装公开订阅链接。
func buildSubURL(base string, out *model.SubscriptionOutput) string {
	if out == nil || out.Token == "" {
		return ""
	}
	return base + "/sub/" + out.Token
}

func subSourceFormatOrDefault(format string) model.SubSourceFormat {
	switch model.SubSourceFormat(strings.TrimSpace(format)) {
	case model.SubFormatV2ray, model.SubFormatClash, model.SubFormatSingbox:
		return model.SubSourceFormat(strings.TrimSpace(format))
	default:
		return model.SubFormatAuto
	}
}

func normalizeOutputFormat(format string) (model.SubOutputFormat, error) {
	switch model.SubOutputFormat(strings.TrimSpace(format)) {
	case model.OutputFormatV2ray:
		return model.OutputFormatV2ray, nil
	case model.OutputFormatClash:
		return model.OutputFormatClash, nil
	case model.OutputFormatClashMeta:
		return model.OutputFormatClashMeta, nil
	case model.OutputFormatSingbox:
		return model.OutputFormatSingbox, nil
	case model.OutputFormatShoes:
		return model.OutputFormatShoes, nil
	default:
		return "", fmt.Errorf("不支持的输出格式 %q", format)
	}
}

func normalizeSubTimeout(sec int) int {
	if sec <= 0 {
		return 15
	}
	if sec > 120 {
		return 120
	}
	return sec
}

func normalizeSubCacheTTL(sec int) int {
	if sec <= 0 {
		return 300
	}
	if sec > 86400 {
		return 86400
	}
	return sec
}

// syncRuleToProfiles 在过渡期双写桥接：当旧版「转换规则」API 创建或更新规则时，
// 将其节点筛选/去重/重命名/排序/并入自建配置同步到关联的 SubProfile.NodePipeline（或全局方案），
// 确保当前 UI 修改与新声明式模型始终一致。
func (s *Server) syncRuleToProfiles(rule *model.ConversionRule) {
	if rule == nil || s.subProfileRepo == nil {
		return
	}
	profiles, err := s.subProfileRepo.List()
	if err != nil || len(profiles) == 0 {
		return
	}
	targetIDs := make(map[string]bool)
	if s.subOutputRepo != nil {
		if outputs, err := s.subOutputRepo.List(); err == nil {
			for _, out := range outputs {
				if out == nil || out.ProfileID == "" {
					continue
				}
				for _, rid := range out.RuleIDs {
					if rid == rule.ID {
						targetIDs[out.ProfileID] = true
						break
					}
				}
			}
		}
	}
	if len(targetIDs) == 0 && len(profiles) == 1 {
		targetIDs[profiles[0].ID] = true
	} else if len(targetIDs) == 0 {
		for _, p := range profiles {
			if p != nil && p.Name == "全局分流规则" {
				targetIDs[p.ID] = true
				break
			}
		}
	}
	if len(targetIDs) == 0 {
		return
	}
	np := model.NodePipelineFromRule(rule)
	for _, p := range profiles {
		if p == nil || !targetIDs[p.ID] {
			continue
		}
		p.NodePipeline = np
		_ = s.subProfileRepo.Update(p)
	}
}

// normalizeSubRule 填充枚举与开关默认值，避免非法值或遗漏默认值落库导致管道行为不可预期。
func normalizeSubRule(rule *model.ConversionRule) {
	// Emoji 过滤为系统全局默认行为，对齐表单固定项与历史数据迁移策略
	rule.FilterEmoji = true
	rule.FilterInvalid = true

	switch rule.DedupBy {
	case model.DedupByFullLink, model.DedupByName:
	default:
		rule.DedupBy = model.DedupByHostPort
	}
	switch rule.SortBy {
	case model.SortByName, model.SortByRegion:
	default:
		rule.SortBy = model.SortBySource
	}
	if rule.MaxNodes < 0 {
		rule.MaxNodes = 0
	}
}

// subOutputFormatForUA 按 User-Agent 嗅探输出格式（未显式指定时）。
func subOutputFormatForUA(ua string, fallback model.SubOutputFormat) model.SubOutputFormat {
	lower := strings.ToLower(ua)
	switch {
	case strings.Contains(lower, "clash"), strings.Contains(lower, "mihomo"), strings.Contains(lower, "clash-verge"):
		return model.OutputFormatClashMeta
	case strings.Contains(lower, "sing-box"), strings.Contains(lower, "sfa"), strings.Contains(lower, "singbox"):
		return model.OutputFormatSingbox
	case strings.Contains(lower, "shoes"):
		return model.OutputFormatShoes
	case strings.Contains(lower, "v2rayn"), strings.Contains(lower, "shadowrocket"),
		strings.Contains(lower, "nekoray"), strings.Contains(lower, "v2rayng"):
		return model.OutputFormatV2ray
	default:
		return fallback
	}
}

// parseFormatQuery 解析 ?format= 参数。
func parseFormatQuery(v string) (model.SubOutputFormat, error) {
	if strings.TrimSpace(v) == "" {
		return "", nil
	}
	return normalizeOutputFormat(v)
}

// ---- 全部节点管理 API ----

// handleSubNodes 提供全部底层节点概况读取（毫秒级只读缓存）
// GET /api/v1/subscriptions/nodes
func (s *Server) handleSubNodes(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/v1/subscriptions/nodes/detect" {
		s.handleSubNodesDetect(w, r)
		return
	}
	if r.URL.Path == "/api/v1/subscriptions/nodes/patrol" {
		s.handleSubNodesPatrol(w, r)
		return
	}
	if r.URL.Path == "/api/v1/subscriptions/nodes/rename-by-geo" {
		s.handleSubNodesRenameByGeo(w, r)
		return
	}
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.subManager == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"total":           0,
			"alive_count":     0,
			"dead_count":      0,
			"songzhong_count": 0,
			"avg_latency":     0,
			"nodes":           []model.ProxyNode{},
		})
		return
	}

	nodes, err := s.subManager.GetAllNodes(r.Context())
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if nodes == nil {
		nodes = []model.ProxyNode{}
	}

	var aliveCount, deadCount, songzhongCount int
	var totalLatency float64
	var latencySampleCount int

	for _, n := range nodes {
		if n.IsAlive {
			aliveCount++
			if n.LatencyMs > 0 {
				totalLatency += n.LatencyMs
				latencySampleCount++
			}
		} else {
			deadCount++
		}
		if n.IsSongzhong {
			songzhongCount++
		}
	}

	var avgLatency float64
	if latencySampleCount > 0 {
		avgLatency = totalLatency / float64(latencySampleCount)
	}

	patrolRep := s.subManager.GetPatrolReport()
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"total":           len(nodes),
		"alive_count":     aliveCount,
		"dead_count":      deadCount,
		"songzhong_count": songzhongCount,
		"avg_latency":     avgLatency,
		"nodes":           nodes,
		"patrol":          patrolRep,
	})
}

// handleSubNodesDetect 触发后台异步测活与送中探测（非阻塞）
// POST /api/v1/subscriptions/nodes/detect
func (s *Server) handleSubNodesDetect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.subManager == nil {
		s.writeError(w, http.StatusInternalServerError, "订阅管理器未就绪")
		return
	}

	count, err := s.subManager.DetectAllNodes(r.Context(), true)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"node_count": count,
		"message":    fmt.Sprintf("已在后台启动 %d 个节点的存活与延迟异步检测", count),
	})
}

// handleSubNodesPatrol 手动触发全量节点可用性巡检
// POST /api/v1/subscriptions/nodes/patrol
func (s *Server) handleSubNodesPatrol(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.subManager == nil {
		s.writeError(w, http.StatusInternalServerError, "订阅管理器未就绪")
		return
	}

	report, err := s.subManager.TriggerPatrolAsync()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "已在后台启动节点全量可用性巡检任务",
		"patrol":  report,
	})
}

// handleSubNodesRenameByGeo 按 IP 归属批量规范命名地区不明的节点（名称覆盖，不改动上游缓存）
// POST   /api/v1/subscriptions/nodes/rename-by-geo  后台异步启动批量规范命名
// GET    /api/v1/subscriptions/nodes/rename-by-geo  查询异步任务状态与结果
// DELETE /api/v1/subscriptions/nodes/rename-by-geo  清空全部名称覆盖，恢复上游原名
func (s *Server) handleSubNodesRenameByGeo(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost, http.MethodGet, http.MethodDelete:
	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.subManager == nil {
		s.writeError(w, http.StatusInternalServerError, "订阅管理器未就绪")
		return
	}

	if r.Method == http.MethodDelete {
		if err := s.subManager.ResetNodeNameOverrides(); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "已恢复全部节点的上游原始名称",
		})
		return
	}

	if r.Method == http.MethodGet {
		st := s.subManager.GetGeoRenameStatus()
		resp := map[string]any{"ok": true, "task": st}
		if st.Result != nil {
			res := st.Result
			resp["result"] = res
			timeoutHint := ""
			if res.TimedOut > 0 {
				timeoutHint = fmt.Sprintf("，超时未完成 %d 个，请稍后重试", res.TimedOut)
			}
			resp["message"] = fmt.Sprintf("已按 IP 归属规范命名 %d 个节点（跳过已识别地区 %d 个，归属未解析 %d 个，地区词表未收录 %d 个%s）",
				res.Renamed, res.Skipped, res.Unresolved, res.Unlisted, timeoutHint)
		} else if st.Error != "" {
			resp["error"] = st.Error
		}
		s.writeJSON(w, http.StatusOK, resp)
		return
	}

	st := s.subManager.TriggerRenameByIPAsync()
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "已在后台启动按 IP 归属规范命名任务",
		"task":    st,
	})
}

// handleSubProxyNodes 获取当前可用于代拉订阅源的在线探针节点清单
// GET /api/v1/subscriptions/proxy-nodes
func (s *Server) handleSubProxyNodes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	nodes, err := s.ListAvailableNodes(r.Context())
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if nodes == nil {
		nodes = []model.AvailableProxyNode{}
	}
	s.writeJSON(w, http.StatusOK, nodes)
}

func normalizeProxyMode(mode string) string {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		return model.SubProxyModeDirect
	}
	return mode
}

func normalizeProbeMode(mode string) string {
	mode = strings.TrimSpace(mode)
	switch {
	case mode == "", mode == model.SubProbeModeDirect:
		return model.SubProbeModeDirect
	case mode == model.SubProbeModeAuto, mode == model.SubProbeModeFollow:
		return mode
	case strings.HasPrefix(mode, "node:") && strings.TrimSpace(strings.TrimPrefix(mode, "node:")) != "":
		return "node:" + strings.TrimSpace(strings.TrimPrefix(mode, "node:"))
	default:
		return model.SubProbeModeDirect
	}
}
