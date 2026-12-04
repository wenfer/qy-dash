package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"qy-dash/internal/aiagent"
	"qy-dash/internal/model"
)

// handleAIConfig handles GET / POST /api/v1/ai/config
func (s *Server) handleAIConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, err := s.agentRepo.GetAIConfig(s.crypto)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, "获取 AI 配置失败: "+err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, cfg)

	case http.MethodPost:
		var cfg model.AIAgentConfig
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析 AI 配置失败")
			return
		}
		if err := s.agentRepo.SaveAIConfig(&cfg, s.crypto); err != nil {
			s.writeError(w, http.StatusInternalServerError, "保存 AI 配置失败: "+err.Error())
			return
		}

		saved, err := s.agentRepo.GetAIConfig(s.crypto)
		if err != nil {
			s.writeJSON(w, http.StatusOK, map[string]string{"message": "配置已保存"})
			return
		}
		s.writeJSON(w, http.StatusOK, saved)

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// handleAITest handles POST /api/v1/ai/test
func (s *Server) handleAITest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req model.AIAgentConfig
	_ = json.NewDecoder(r.Body).Decode(&req)

	savedCfg, err := s.agentRepo.GetAIConfig(s.crypto)
	if err != nil {
		savedCfg = &model.AIAgentConfig{}
	}

	// Fallback to saved values if not specified in request
	if strings.TrimSpace(req.BaseURL) == "" {
		req.BaseURL = savedCfg.BaseURL
	}
	if strings.TrimSpace(req.Model) == "" {
		req.Model = savedCfg.Model
	}

	rawKey := req.APIKey
	if strings.TrimSpace(rawKey) == "" || strings.HasPrefix(rawKey, "...") || strings.HasPrefix(rawKey, "***") {
		// Use saved raw key
		var err error
		rawKey, err = s.agentRepo.GetRawAPIKey(s.crypto)
		if err != nil || rawKey == "" {
			s.writeError(w, http.StatusBadRequest, "缺少 API Key，请先填写或保存密钥")
			return
		}
	}

	modelUsed, latency, err := aiagent.TestConnection(r.Context(), &req, rawKey)
	if err != nil {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"ok":         false,
			"error":      err.Error(),
			"latency_ms": latency,
		})
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"model":      modelUsed,
		"latency_ms": latency,
	})
}

// handleAIChat handles POST /api/v1/ai/chat
func (s *Server) handleAIChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req model.AgentChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
		return
	}
	if strings.TrimSpace(req.Message) == "" {
		s.writeError(w, http.StatusBadRequest, "输入内容不能为空")
		return
	}

	cfg, err := s.agentRepo.GetAIConfig(s.crypto)
	if err != nil || cfg == nil || strings.TrimSpace(cfg.BaseURL) == "" {
		s.writeError(w, http.StatusBadRequest, "请先在上方配置并测试 AI 接口后再开始对话")
		return
	}

	rawKey, err := s.agentRepo.GetRawAPIKey(s.crypto)
	if err != nil || strings.TrimSpace(rawKey) == "" {
		s.writeError(w, http.StatusBadRequest, "未找到有效的 AI 密钥，请重新配置 API Key")
		return
	}

	s.extendWriteDeadline(w, 3*time.Minute)
	start := time.Now()
	resp, err := aiagent.RunChatLoop(r.Context(), cfg, rawKey, s.aiRegistry, &req)
	durationMS := time.Since(start).Milliseconds()

	if err != nil {
		// Log error trace
		_ = s.agentRepo.RecordTrace(&model.AgentTrace{
			TraceID:    fmt.Sprintf("err_%d", time.Now().UnixNano()),
			SessionID:  req.SessionID,
			DurationMS: durationMS,
			Error:      err.Error(),
		})
		s.writeError(w, http.StatusInternalServerError, "AI 处理失败: "+err.Error())
		return
	}

	// Record trace for observability
	var skillsCalled []string
	for _, p := range resp.ToolProgress {
		skillsCalled = append(skillsCalled, p.Skill)
	}
	skillsJSON, _ := json.Marshal(skillsCalled)
	_ = s.agentRepo.RecordTrace(&model.AgentTrace{
		TraceID:        resp.TraceID,
		SessionID:      resp.SessionID,
		ResponseTokens: resp.TokensUsed,
		Skills:         string(skillsJSON),
		DurationMS:     durationMS,
	})

	s.writeJSON(w, http.StatusOK, resp)
}

// handleAIPlanApply handles POST /api/v1/ai/plan/apply
func (s *Server) handleAIPlanApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req model.AgentApplyPlanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败")
		return
	}

	preview, subURL, err := s.aiRegistry.ApplyPlan(r.Context(), &req.Plan)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "应用计划失败: "+err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "配置应用成功",
		"preview": preview,
		"sub_url": subURL,
	})
}

// handleAIFeedback handles POST /api/v1/ai/feedback
func (s *Server) handleAIFeedback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var fb model.AgentFeedback
	if err := json.NewDecoder(r.Body).Decode(&fb); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析反馈参数失败")
		return
	}
	if fb.ID == "" {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		fb.ID = "fb_" + hex.EncodeToString(b)
	}
	if fb.PromptVersion == "" {
		fb.PromptVersion = aiagent.PromptVersion
	}

	if err := s.agentRepo.CreateFeedback(&fb); err != nil {
		s.writeError(w, http.StatusInternalServerError, "保存反馈失败: "+err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
		"id": fb.ID,
	})
}

// handleAIMCPTokens handles GET / POST /api/v1/ai/mcp/tokens
func (s *Server) handleAIMCPTokens(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		tokens, err := s.agentRepo.ListMCPTokens("admin")
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, "获取 MCP 令牌列表失败: "+err.Error())
			return
		}
		if tokens == nil {
			tokens = []model.AgentMCPToken{}
		}
		s.writeJSON(w, http.StatusOK, tokens)

	case http.MethodPost:
		var req struct {
			Scope  string `json:"scope"`
			TTLSec int    `json:"ttl_sec"`
			Note   string `json:"note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析参数失败")
			return
		}

		scope := strings.ToLower(strings.TrimSpace(req.Scope))
		if scope != "readwrite" {
			scope = "readonly"
		}
		ttl := req.TTLSec
		if ttl <= 0 {
			ttl = 3600 // 1 hour default
		}
		if ttl > 86400 {
			ttl = 86400 // 24 hours max
		}

		// Generate 32 bytes high-entropy random token
		tokenBytes := make([]byte, 32)
		if _, err := rand.Read(tokenBytes); err != nil {
			s.writeError(w, http.StatusInternalServerError, "生成随机令牌失败")
			return
		}
		plainToken := hex.EncodeToString(tokenBytes)
		tokenHash := sha256.Sum256([]byte(plainToken))

		idBytes := make([]byte, 8)
		_, _ = rand.Read(idBytes)
		tokenID := "mcp_" + hex.EncodeToString(idBytes)

		tokenRecord := &model.AgentMCPToken{
			ID:          tokenID,
			UserID:      "admin",
			TokenPrefix: plainToken[:8],
			TokenHash:   hex.EncodeToString(tokenHash[:]),
			Scope:       scope,
			TTLSec:      ttl,
			ExpiresAt:   time.Now().UTC().Add(time.Duration(ttl) * time.Second),
			Note:        strings.TrimSpace(req.Note),
			PlainToken:  plainToken,
		}

		if err := s.agentRepo.CreateMCPToken(tokenRecord); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		// Construct full MCP URL
		baseURL := s.getServerURL(r)
		mcpURL := fmt.Sprintf("%s/mcp/%s", baseURL, plainToken)

		s.writeJSON(w, http.StatusCreated, map[string]any{
			"token":       tokenRecord,
			"plain_token": plainToken,
			"mcp_url":     mcpURL,
		})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// handleAIMCPTokenByID handles DELETE /api/v1/ai/mcp/tokens/:id
func (s *Server) handleAIMCPTokenByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	id := strings.TrimPrefix(r.URL.Path, "/api/v1/ai/mcp/tokens/")
	id = strings.TrimSpace(strings.Trim(id, "/"))
	if id == "" {
		s.writeError(w, http.StatusBadRequest, "缺少令牌 ID")
		return
	}

	if err := s.agentRepo.RevokeMCPToken(id); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "MCP 临时地址已撤销",
	})
}

// handleAIMCPConfirmations handles GET / POST on /api/v1/ai/mcp/confirmations
func (s *Server) handleAIMCPConfirmations(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/ai/mcp/confirmations")
	path = strings.Trim(path, "/")

	if path == "" {
		if r.Method != http.MethodGet {
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
		list, err := s.agentRepo.ListPendingConfirmations()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, "获取待确认列表失败: "+err.Error())
			return
		}
		if list == nil {
			list = []model.AgentConfirmation{}
		}
		s.writeJSON(w, http.StatusOK, list)
		return
	}

	// Sub-actions: /confirmations/:id/approve or /confirmations/:id/reject
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		s.writeError(w, http.StatusBadRequest, "无效的确认操作路径")
		return
	}

	confirmID := parts[0]
	action := parts[1]

	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	switch action {
	case "approve":
		if err := s.agentRepo.ApproveConfirmation(confirmID); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已确认批准写入操作"})

	case "reject":
		if err := s.agentRepo.RejectConfirmation(confirmID); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已拒绝该写入操作"})

	default:
		s.writeError(w, http.StatusBadRequest, "未知操作: "+action)
	}
}
