package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"

	"github.com/gorilla/websocket"
)

// TerminalShareSession represents an active temporary terminal sharing token.
type TerminalShareSession struct {
	Token           string    `json:"token"`
	ServerID        string    `json:"server_id"`
	ServerName      string    `json:"server_name"`
	ExpiresAt       time.Time `json:"expires_at"`
	CreatedAt       time.Time `json:"created_at"`
	CreatedBy       string    `json:"created_by"`
	DurationMinutes int       `json:"duration_minutes"`

	sessionsMu     sync.Mutex
	activeSessions map[uint32]*TerminalSession
}

func (s *TerminalShareSession) attachSession(ts *TerminalSession) {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	if s.activeSessions == nil {
		s.activeSessions = make(map[uint32]*TerminalSession)
	}
	s.activeSessions[ts.SessionID] = ts
}

func (s *TerminalShareSession) detachSession(sessionID uint32) {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	delete(s.activeSessions, sessionID)
}

func (s *TerminalShareSession) drainSessions() []*TerminalSession {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	list := make([]*TerminalSession, 0, len(s.activeSessions))
	for _, ts := range s.activeSessions {
		list = append(list, ts)
	}
	s.activeSessions = nil
	return list
}

// CreateTerminalShareRequest is the request body for creating a share token.
type CreateTerminalShareRequest struct {
	DurationMinutes int `json:"duration_minutes"`
}

// CreateTerminalShareResponse is the response body returned after creating a share token.
type CreateTerminalShareResponse struct {
	Token           string    `json:"token"`
	ServerID        string    `json:"server_id"`
	ServerName      string    `json:"server_name"`
	ExpiresAt       time.Time `json:"expires_at"`
	CreatedAt       time.Time `json:"created_at"`
	DurationMinutes int       `json:"duration_minutes"`
	ShareURL        string    `json:"share_url"`
	APIExecURL      string    `json:"api_exec_url"`
}

// ExecShareCommandRequest represents a command execution request sent via the share token.
type ExecShareCommandRequest struct {
	Command        string `json:"command"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

// ExecShareCommandResponse represents the output of a command execution.
type ExecShareCommandResponse struct {
	Output     string `json:"output"`
	ExitCode   int    `json:"exit_code"`
	DurationMs int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}

// shareWSUpgrader upgrades WebSocket connections for shared terminals.
// Allows connections since authorization is fully secured by the 256-bit capability token.
var shareWSUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

// CreateTerminalShare creates a new temporary terminal sharing session for a server.
func (s *Server) CreateTerminalShare(serverID string, durationMinutes int, createdBy string) (*TerminalShareSession, error) {
	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		return nil, fmt.Errorf("目标服务器不存在或已删除")
	}

	if durationMinutes <= 0 {
		durationMinutes = 60
	} else if durationMinutes > 1440*7 { // Maximum 7 days
		durationMinutes = 1440 * 7
	}

	// Generate 32 bytes cryptographically secure random token (64 hex chars)
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, fmt.Errorf("生成分享令牌失败: %w", err)
	}
	token := hex.EncodeToString(tokenBytes)

	now := time.Now()
	expiresAt := now.Add(time.Duration(durationMinutes) * time.Minute)

	sess := &TerminalShareSession{
		Token:           token,
		ServerID:        serverID,
		ServerName:      srv.Name,
		CreatedAt:       now,
		ExpiresAt:       expiresAt,
		CreatedBy:       createdBy,
		DurationMinutes: durationMinutes,
	}

	s.terminalSharesMu.Lock()
	if s.terminalShares == nil {
		s.terminalShares = make(map[string]*TerminalShareSession)
	}
	s.terminalShares[token] = sess
	s.terminalSharesMu.Unlock()

	return sess, nil
}

// GetTerminalShare retrieves an active terminal share session by token, auto-cleaning if expired.
func (s *Server) GetTerminalShare(token string) (*TerminalShareSession, bool) {
	if token == "" {
		return nil, false
	}

	s.terminalSharesMu.Lock()
	defer s.terminalSharesMu.Unlock()

	sess, ok := s.terminalShares[token]
	if !ok {
		return nil, false
	}

	if time.Now().After(sess.ExpiresAt) {
		delete(s.terminalShares, token)
		return nil, false
	}

	return sess, true
}

// ListTerminalShares returns all active, non-expired terminal shares for a server.
func (s *Server) ListTerminalShares(serverID string) []*TerminalShareSession {
	s.terminalSharesMu.Lock()
	defer s.terminalSharesMu.Unlock()

	now := time.Now()
	var list []*TerminalShareSession

	for token, sess := range s.terminalShares {
		if now.After(sess.ExpiresAt) {
			delete(s.terminalShares, token)
			continue
		}
		if sess.ServerID == serverID {
			list = append(list, sess)
		}
	}

	return list
}

// RevokeTerminalShare removes a terminal share session and terminates any active WS connections.
func (s *Server) RevokeTerminalShare(token string) bool {
	return s.revokeTerminalShare("", token)
}

// RevokeTerminalShareForServer removes a terminal share session owned by serverID and closes active WS connections.
func (s *Server) RevokeTerminalShareForServer(serverID, token string) bool {
	return s.revokeTerminalShare(serverID, token)
}

func (s *Server) revokeTerminalShare(serverID, token string) bool {
	s.terminalSharesMu.Lock()
	sess, ok := s.terminalShares[token]
	if !ok || (serverID != "" && sess.ServerID != serverID) {
		s.terminalSharesMu.Unlock()
		return false
	}
	delete(s.terminalShares, token)
	s.terminalSharesMu.Unlock()

	for _, ts := range sess.drainSessions() {
		if !ts.IsClosed() {
			_ = ts.WriteToBrowser(websocket.TextMessage, []byte(
				"\r\n\r\n\033[1;31m✖ 终端分享链接已被管理员吊销，连接已断开。\033[0m\r\n",
			))
		}
		if s.agentHub != nil {
			s.agentHub.CloseTerminalSession(ts.SessionID)
		} else {
			ts.Close()
		}
	}
	return true
}

// handleServerTerminalShare handles admin routes for managing terminal shares:
// POST   /api/v1/servers/:id/terminal-share        - Create share
// GET    /api/v1/servers/:id/terminal-share        - List shares for server
// DELETE /api/v1/servers/:id/terminal-share/:token - Revoke share
func (s *Server) handleServerTerminalShare(w http.ResponseWriter, r *http.Request, serverID string, subParts []string) {
	switch r.Method {
	case http.MethodPost:
		var req CreateTerminalShareRequest
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&req)
		}
		if req.DurationMinutes <= 0 {
			req.DurationMinutes = 60
		}

		user := "admin"
		if authUser, ok := r.Context().Value("auth_user").(string); ok && authUser != "" {
			user = authUser
		}

		sess, err := s.CreateTerminalShare(serverID, req.DurationMinutes, user)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		resp := CreateTerminalShareResponse{
			Token:           sess.Token,
			ServerID:        sess.ServerID,
			ServerName:      sess.ServerName,
			ExpiresAt:       sess.ExpiresAt,
			CreatedAt:       sess.CreatedAt,
			DurationMinutes: sess.DurationMinutes,
			ShareURL:        fmt.Sprintf("/terminal/share/%s", sess.Token),
			APIExecURL:      fmt.Sprintf("/api/v1/terminal/share/%s/exec", sess.Token),
		}
		s.writeJSON(w, http.StatusOK, resp)

	case http.MethodGet:
		shares := s.ListTerminalShares(serverID)
		if shares == nil {
			shares = []*TerminalShareSession{}
		}
		s.writeJSON(w, http.StatusOK, shares)

	case http.MethodDelete:
		if len(subParts) == 0 || subParts[0] == "" {
			s.writeError(w, http.StatusBadRequest, "缺少需吊销的分享令牌 (token)")
			return
		}
		token := subParts[0]
		if !s.RevokeTerminalShareForServer(serverID, token) {
			s.writeError(w, http.StatusNotFound, "终端分享令牌不存在或不属于当前主机")
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]string{
			"message": "已成功吊销终端分享链接",
		})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	}
}

// handlePublicTerminalShareAPI handles public API operations using the capability token:
// GET  /api/v1/terminal/share/:token/info
// POST /api/v1/terminal/share/:token/exec
func (s *Server) handlePublicTerminalShareAPI(w http.ResponseWriter, r *http.Request) {
	if s.shareRateLimiter != nil {
		if allowed, retryAfter := s.shareRateLimiter.allow(s.getClientIP(r)); !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			s.writeError(w, http.StatusTooManyRequests, "请求过于频繁，请稍后再试")
			return
		}
	}

	// Path prefix: /api/v1/terminal/share/
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/terminal/share/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		s.writeError(w, http.StatusBadRequest, "缺少终端分享 Token")
		return
	}

	token := parts[0]
	sess, ok := s.GetTerminalShare(token)
	if !ok {
		s.writeError(w, http.StatusUnauthorized, "终端分享链接无效或已过期")
		return
	}

	action := "info"
	if len(parts) >= 2 && parts[1] != "" {
		action = parts[1]
	}

	switch action {
	case "info":
		if r.Method != http.MethodGet {
			s.writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}
		agent := s.agentHub.GetAgent(sess.ServerID)
		s.writeJSON(w, http.StatusOK, map[string]any{
			"valid":             true,
			"token":             sess.Token,
			"server_id":         sess.ServerID,
			"server_name":       sess.ServerName,
			"created_at":        sess.CreatedAt,
			"expires_at":        sess.ExpiresAt,
			"remaining_seconds": int(time.Until(sess.ExpiresAt).Seconds()),
			"agent_online":      agent != nil,
		})

	case "exec":
		if r.Method != http.MethodPost {
			s.writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var req ExecShareCommandRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "无效的 JSON 请求体")
			return
		}

		req.Command = strings.TrimSpace(req.Command)
		if req.Command == "" {
			s.writeError(w, http.StatusBadRequest, "执行命令不能为空")
			return
		}

		timeout := 30 * time.Second
		if req.TimeoutSeconds > 0 && req.TimeoutSeconds <= 60 {
			timeout = time.Duration(req.TimeoutSeconds) * time.Second
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()

		start := time.Now()
		res, err := s.agentHub.ExecScriptFull(ctx, sess.ServerID, req.Command)
		durationMs := time.Since(start).Milliseconds()

		if err != nil {
			exitCode := -1
			output := ""
			if res != nil {
				exitCode = res.ExitCode
				output = res.Output
			}
			s.writeJSON(w, http.StatusOK, ExecShareCommandResponse{
				Output:     output,
				ExitCode:   exitCode,
				DurationMs: durationMs,
				Error:      err.Error(),
			})
			return
		}

		s.writeJSON(w, http.StatusOK, ExecShareCommandResponse{
			Output:     res.Output,
			ExitCode:   res.ExitCode,
			DurationMs: durationMs,
		})

	default:
		s.writeError(w, http.StatusNotFound, "未知的分享接口路径")
	}
}

// handlePublicTerminalShareWS handles real-time bidirectional Web TTY terminal connections over WebSocket
// for shared capability tokens.
func (s *Server) handlePublicTerminalShareWS(w http.ResponseWriter, r *http.Request) {
	if s.shareRateLimiter != nil {
		if allowed, retryAfter := s.shareRateLimiter.allow(s.getClientIP(r)); !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
			return
		}
	}

	// Validate capability token and target server BEFORE WebSocket upgrade so unauthenticated
	// callers cannot tie up upgraded connections.
	path := strings.TrimPrefix(r.URL.Path, "/ws/terminal/share/")
	token := strings.Trim(path, "/")
	if token == "" {
		token = r.URL.Query().Get("token")
	}
	if token == "" {
		http.Error(w, "Unauthorized: missing terminal share token", http.StatusUnauthorized)
		return
	}

	sess, ok := s.GetTerminalShare(token)
	if !ok {
		http.Error(w, "Unauthorized: invalid or expired terminal share token", http.StatusUnauthorized)
		return
	}

	srv, err := s.serverRepo.GetByID(sess.ServerID)
	if err != nil || srv == nil {
		http.Error(w, "Not Found: target server does not exist", http.StatusNotFound)
		return
	}

	conn, err := shareWSUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	query := r.URL.Query()
	cols, _ := strconv.Atoi(query.Get("cols"))
	if cols <= 0 {
		cols = 120
	}
	rows, _ := strconv.Atoi(query.Get("rows"))
	if rows <= 0 {
		rows = 36
	}

	// Create multiplexed terminal session on the existing Agent tunnel
	sessHub, agent, err := s.agentHub.CreateTerminalSession(sess.ServerID, conn, cols, rows)
	if err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte(
			"\r\n\033[1;31m✖ 目标主机 Agent 处于离线状态，无法建立多路复用终端连接。\033[0m\r\n"+
				"\033[1;33m请确保目标 VPS 已安装并启动 qy-agent 服务 (systemctl status qy-agent)。\033[0m\r\n",
		))
		return
	}
	defer s.agentHub.CloseTerminalSession(sessHub.SessionID)
	sess.attachSession(sessHub)
	defer sess.detachSession(sessHub.SessionID)

	remaining := time.Until(sess.ExpiresAt)
	if remaining <= 0 {
		_ = sessHub.WriteToBrowser(websocket.TextMessage, []byte("\r\n\033[1;31m✖ 临时会话已过期\033[0m\r\n"))
		return
	}

	// Schedule automatic disconnect when token expires
	timer := time.AfterFunc(remaining, func() {
		if !sessHub.IsClosed() {
			_ = sessHub.WriteToBrowser(websocket.TextMessage, []byte(
				"\r\n\r\n\033[1;31m✖ 临时排查终端授权时间已截止，会话自动断开。\033[0m\r\n",
			))
		}
		s.agentHub.CloseTerminalSession(sessHub.SessionID)
	})
	defer timer.Stop()

	_ = sessHub.WriteToBrowser(websocket.TextMessage, []byte(
		fmt.Sprintf("\r\n\033[1;36m⚡ 正在通过 Agent 隧道连接临时排查终端 (%s)...\033[0m\r\n"+
			"\033[1;33m⏳ 本会话有效期限至: %s (到期自动断开)\033[0m\r\n\r\n",
			srv.Name, sess.ExpiresAt.Format("2006-01-02 15:04:05")),
	))

	// Read from Browser -> Forward to Agent via multiplexed tunnel
	for {
		msgType, data, err := conn.ReadMessage()
		if err != nil {
			return
		}

		if msgType == websocket.TextMessage && len(data) > 0 && data[0] == '{' {
			var ctrl TTYControlMessage
			if err := json.Unmarshal(data, &ctrl); err == nil && ctrl.Type == "resize" {
				if ctrl.Cols > 0 && ctrl.Rows > 0 {
					_ = agent.SendFrame(model.FrameTermResize, sessHub.SessionID, model.EncodeWindowSize(ctrl.Cols, ctrl.Rows))
				}
				continue
			}
		}

		if err := agent.SendFrame(model.FrameTermData, sessHub.SessionID, data); err != nil {
			return
		}
	}
}
