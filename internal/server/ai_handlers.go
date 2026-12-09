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

	"qy-dash/internal/model"
)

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
