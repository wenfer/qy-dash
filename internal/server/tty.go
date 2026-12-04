package server

import (
	"encoding/json"
	"net/http"
	"strconv"

	"qy-dash/internal/model"

	"github.com/gorilla/websocket"
)

type TTYControlMessage struct {
	Type string `json:"type"` // "resize"
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// handleWSTTY handles real-time bidirectional Web TTY terminal connections over WebSocket
// using multiplexed single-tunnel mode through qy-agent on the managed node.
func (s *Server) handleWSTTY(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	query := r.URL.Query()
	serverID := query.Get("server_id")
	if serverID == "" {
		_ = conn.WriteMessage(websocket.TextMessage, []byte("\r\n✖ 错误: 未指定目标服务器 ID (server_id)\r\n"))
		return
	}

	cols, _ := strconv.Atoi(query.Get("cols"))
	if cols <= 0 {
		cols = 120
	}
	rows, _ := strconv.Atoi(query.Get("rows"))
	if rows <= 0 {
		rows = 36
	}

	// 1. Fetch Server from DB
	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte("\r\n✖ 错误: 目标服务器不存在或已删除\r\n"))
		return
	}

	// 2. Target Agent ID
	clientID := srv.ID

	// 3. Create multiplexed terminal session on the existing Agent tunnel (0-RTT)
	sess, agent, err := s.agentHub.CreateTerminalSession(clientID, conn, cols, rows)
	if err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte(
			"\r\n\033[1;31m✖ 目标主机 Agent 处于离线状态，无法建立多路复用终端连接。\033[0m\r\n"+
				"\033[1;33m提示: 系统现已升级为单连接多路复用隧道模式，无需服务端持有 SSH 凭证。\r\n请确保目标 VPS 已安装并启动 qy-agent 服务 (systemctl status qy-agent)。\033[0m\r\n",
		))
		return
	}
	defer s.agentHub.CloseTerminalSession(sess.SessionID)

	_ = sess.WriteToBrowser(websocket.TextMessage, []byte(
		"\r\n\033[1;36m⚡ 正在通过 Agent 多路复用隧道直连交互式终端 ("+srv.Name+")...\033[0m\r\n",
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
					_ = agent.SendFrame(model.FrameTermResize, sess.SessionID, model.EncodeWindowSize(ctrl.Cols, ctrl.Rows))
				}
				continue
			}
		}

		// Forward keystrokes / input directly as FrameTermData
		if err := agent.SendFrame(model.FrameTermData, sess.SessionID, data); err != nil {
			return
		}
	}
}
