package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"qy-xray/internal/ssh"

	"github.com/gorilla/websocket"
)

type TTYControlMessage struct {
	Type string `json:"type"` // "resize"
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// handleWSTTY handles real-time bidirectional Web TTY terminal connections over WebSocket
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

	// 1. Fetch Server
	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte("\r\n✖ 错误: 目标服务器不存在或已删除\r\n"))
		return
	}

	// 2. Decrypt Credentials
	rawCred, err := s.crypto.DecryptString(srv.SSHCredentialEncrypted)
	if err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte("\r\n✖ 错误: 凭证解密失败: "+err.Error()+"\r\n"))
		return
	}

	_ = conn.WriteMessage(websocket.TextMessage, []byte(
		"\r\n\033[1;36m⚡ 正在建立安全 SSH 交互式通道 ("+srv.Host+":"+strconv.Itoa(srv.SSHPort)+")...\033[0m\r\n",
	))

	// 3. Dial SSH
	sshClient, err := ssh.Dial(srv, rawCred, 10*time.Second)
	if err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte(
			"\r\n\033[1;31m✖ SSH 连接鉴权失败: "+err.Error()+"\033[0m\r\n",
		))
		return
	}
	defer sshClient.Close()

	// 4. Request PTY & Launch Shell
	ptySession, err := sshClient.StartPTY(cols, rows)
	if err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte(
			"\r\n\033[1;31m✖ 启动 PTY 终端会话失败: "+err.Error()+"\033[0m\r\n",
		))
		return
	}
	defer ptySession.Close()

	closeChan := make(chan struct{})

	// Goroutine: Read from SSH PTY stdout -> Write to WebSocket
	go func() {
		defer close(closeChan)
		buf := make([]byte, 4096)
		for {
			n, err := ptySession.Stdout.Read(buf)
			if n > 0 {
				if err := conn.WriteMessage(websocket.BinaryMessage, buf[:n]); err != nil {
					return
				}
			}
			if err != nil {
				if err != io.EOF {
					_ = conn.WriteMessage(websocket.TextMessage, []byte("\r\n[会话已结束: "+err.Error()+"]\r\n"))
				} else {
					_ = conn.WriteMessage(websocket.TextMessage, []byte("\r\n[SSH 会话已退出]\r\n"))
				}
				return
			}
		}
	}()

	// Read from WebSocket -> Write to SSH PTY stdin or handle window resize
	for {
		select {
		case <-closeChan:
			return
		default:
			msgType, data, err := conn.ReadMessage()
			if err != nil {
				return
			}

			if msgType == websocket.TextMessage && len(data) > 0 && data[0] == '{' {
				var ctrl TTYControlMessage
				if err := json.Unmarshal(data, &ctrl); err == nil && ctrl.Type == "resize" {
					if ctrl.Cols > 0 && ctrl.Rows > 0 {
						_ = ptySession.WindowChange(ctrl.Cols, ctrl.Rows)
					}
					continue
				}
			}

			// Forward keyboard input directly to SSH stdin
			if _, err := ptySession.Stdin.Write(data); err != nil {
				return
			}
		}
	}
}
