package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"qy-dash/internal/model"
)

const (
	fileTicketTTL           = 60 * time.Second
	maxActiveFileTickets    = 256
	fileRPCTimeout          = 10 * time.Second
	fileTransferStallPeriod = 30 * time.Second
	defaultMaxFileSizeMB    = 512
	maxTextEditBytes        = 2 << 20 // 2 MiB
)

type fileDownloadTicket struct {
	Token     string
	ServerID  string
	Path      string
	Username  string
	ExpiresAt time.Time
}

type deadlineReadCloser struct {
	rc      *http.ResponseController
	body    io.ReadCloser
	timeout time.Duration
}

func (d *deadlineReadCloser) Read(p []byte) (int, error) {
	if d.rc != nil && d.timeout > 0 {
		_ = d.rc.SetReadDeadline(time.Now().Add(d.timeout))
	}
	return d.body.Read(p)
}

func (d *deadlineReadCloser) Close() error {
	return d.body.Close()
}

// isTicketFileDownloadRequest strictly permits GET /api/v1/servers/<id>/files/download?ticket=...
// prior to authMiddleware Bearer check (runs before ServeMux cleans path segments).
func isTicketFileDownloadRequest(r *http.Request) bool {
	if r == nil || r.Method != http.MethodGet || r.URL == nil {
		return false
	}
	if strings.Contains(r.URL.Path, "..") || strings.Contains(r.URL.RawPath, "..") {
		return false
	}
	if !strings.HasPrefix(r.URL.Path, "/api/v1/servers/") {
		return false
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/servers/")
	parts := strings.Split(rest, "/")
	if len(parts) != 3 {
		return false
	}
	serverID := parts[0]
	if serverID == "" || serverID == "reorder" || parts[1] != "files" || parts[2] != "download" {
		return false
	}
	return strings.TrimSpace(r.URL.Query().Get("ticket")) != ""
}

func (s *Server) maxFileUploadBytes() int64 {
	mb := s.cfg.FileMaxSizeMB
	if mb <= 0 {
		mb = defaultMaxFileSizeMB
	}
	return mb << 20
}

func (s *Server) writeErrorCode(w http.ResponseWriter, status int, msg, code string) {
	s.writeJSON(w, status, map[string]string{
		"error": msg,
		"code":  code,
	})
}

func (s *Server) resolveServerFileAgent(w http.ResponseWriter, serverID string) (*model.Server, *AgentControlClient, bool) {
	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "目标服务器不存在")
		return nil, nil, false
	}
	if srv.StealthReport && srv.StealthNoTunnel {
		s.writeErrorCode(w, http.StatusConflict, "当前节点处于静默无长连模式，隧道已关闭", "stealth_no_tunnel")
		return srv, nil, false
	}
	agent := s.agentHub.GetAgent(serverID)
	if agent == nil {
		s.writeErrorCode(w, http.StatusServiceUnavailable, "目标主机处于离线状态", "agent_offline")
		return srv, nil, false
	}
	if !agent.HasCapability(model.AgentCapFile) {
		s.writeErrorCode(w, http.StatusNotImplemented, "当前节点探针版本不支持文件管理", "agent_upgrade_required")
		return srv, nil, false
	}
	return srv, agent, true
}

func (s *Server) resolveServerFileOpsAgent(w http.ResponseWriter, serverID string) (*model.Server, *AgentControlClient, bool) {
	srv, agent, ok := s.resolveServerFileAgent(w, serverID)
	if !ok {
		return nil, nil, false
	}
	if !agent.HasCapability(model.AgentCapFileOps) {
		s.writeErrorCode(w, http.StatusNotImplemented, "当前节点探针版本不支持文件修改操作", "agent_upgrade_required")
		return srv, nil, false
	}
	return srv, agent, true
}

func (s *Server) handleServerFiles(w http.ResponseWriter, r *http.Request, serverID string, rest []string) {
	if len(rest) == 0 || rest[0] == "" {
		switch r.Method {
		case http.MethodGet:
			s.handleServerFileList(w, r, serverID)
		case http.MethodDelete:
			s.handleServerFileDelete(w, r, serverID)
		default:
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		}
		return
	}
	if len(rest) == 1 {
		switch rest[0] {
		case "stat":
			s.handleServerFileStat(w, r, serverID)
			return
		case "download-ticket":
			s.handleServerFileDownloadTicket(w, r, serverID)
			return
		case "download":
			s.handleServerFileDownload(w, r, serverID)
			return
		case "upload":
			s.handleServerFileUpload(w, r, serverID)
			return
		case "content":
			s.handleServerFileContent(w, r, serverID)
			return
		case "mkdir":
			s.handleServerFileMkdir(w, r, serverID)
			return
		case "rename":
			s.handleServerFileRename(w, r, serverID)
			return
		case "delete":
			s.handleServerFileDelete(w, r, serverID)
			return
		}
	}
	s.writeError(w, http.StatusNotFound, "Not found")
}

func mapAgentFileErrStatus(errCode string) int {
	switch errCode {
	case "not_found":
		return http.StatusNotFound
	case "permission_denied", "user_resolve_failed", "symlink_target":
		return http.StatusForbidden
	case "already_exists":
		return http.StatusConflict
	case "file_too_large":
		return http.StatusRequestEntityTooLarge
	case "binary_file":
		return http.StatusUnsupportedMediaType
	case "bad_request", "not_regular_file", "not_directory", "is_directory":
		return http.StatusBadRequest
	case "agent_offline":
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

func parseBoolQuery(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func joinRemotePath(dir, name string) string {
	dir = strings.TrimSpace(dir)
	if strings.Contains(dir, "\\") && !strings.Contains(dir, "/") {
		return strings.TrimRight(dir, "\\") + "\\" + name
	}
	if dir == "/" {
		return "/" + name
	}
	return strings.TrimRight(dir, "/") + "/" + name
}

func validateSingleFilename(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	return !strings.ContainsAny(name, "/\\\x00")
}

func authUsernameFromRequest(r *http.Request) string {
	if u, ok := r.Context().Value("auth_user").(string); ok && u != "" {
		return u
	}
	return "unknown"
}

func auditFileOp(user, clientIP, serverID, op, remotePath string, bytes int64, overwrite bool, outcome, errMsg string) {
	log.Printf("[FileAudit] user=%q ip=%s server=%s op=%s path=%q bytes=%d overwrite=%t outcome=%s err=%q",
		user, clientIP, serverID, op, remotePath, bytes, overwrite, outcome, errMsg)
}

func (s *Server) handleServerFileList(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	_, _, ok := s.resolveServerFileAgent(w, serverID)
	if !ok {
		return
	}

	reqPath := r.URL.Query().Get("path")
	showHidden := parseBoolQuery(r.URL.Query().Get("show_hidden"))
	reqBytes, _ := json.Marshal(model.FileListReq{
		Path:       reqPath,
		ShowHidden: showHidden,
	})

	ctx, cancel := context.WithTimeout(r.Context(), fileRPCTimeout)
	defer cancel()
	respBytes, err := s.agentHub.FileRPC(ctx, serverID, model.FrameFileListReq, model.FrameFileListResp, reqBytes)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			s.writeErrorCode(w, http.StatusGatewayTimeout, "探针响应目录列表超时", "timeout")
			return
		}
		s.writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	var resp model.FileListResp
	if err := json.Unmarshal(respBytes, &resp); err != nil {
		s.writeError(w, http.StatusBadGateway, "解析目录列表失败")
		return
	}
	if resp.Error != "" {
		auditFileOp(authUsernameFromRequest(r), s.getClientIP(r), serverID, "list", reqPath, 0, false, "error", resp.Error)
		s.writeErrorCode(w, mapAgentFileErrStatus(resp.ErrCode), resp.Error, resp.ErrCode)
		return
	}
	auditFileOp(authUsernameFromRequest(r), s.getClientIP(r), serverID, "list", resp.Path, int64(len(resp.Entries)), false, "ok", "")
	s.writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleServerFileStat(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	_, _, ok := s.resolveServerFileAgent(w, serverID)
	if !ok {
		return
	}

	reqPath := r.URL.Query().Get("path")
	reqBytes, _ := json.Marshal(model.FileStatReq{Path: reqPath})

	ctx, cancel := context.WithTimeout(r.Context(), fileRPCTimeout)
	defer cancel()
	respBytes, err := s.agentHub.FileRPC(ctx, serverID, model.FrameFileStatReq, model.FrameFileStatResp, reqBytes)
	if err != nil {
		s.writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	var resp model.FileStatResp
	if err := json.Unmarshal(respBytes, &resp); err != nil {
		s.writeError(w, http.StatusBadGateway, "解析文件信息失败")
		return
	}
	if resp.Error != "" {
		s.writeErrorCode(w, mapAgentFileErrStatus(resp.ErrCode), resp.Error, resp.ErrCode)
		return
	}
	s.writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleServerFileDownloadTicket(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if r.Header.Get("Origin") != "" && !upgrader.CheckOrigin(r) {
		s.writeError(w, http.StatusForbidden, "Forbidden origin")
		return
	}
	_, _, ok := s.resolveServerFileAgent(w, serverID)
	if !ok {
		return
	}

	var body struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "无效的请求体")
		return
	}
	cleanPath := strings.TrimSpace(body.Path)
	if cleanPath == "" {
		s.writeError(w, http.StatusBadRequest, "文件路径不能为空")
		return
	}

	tokenBuf := make([]byte, 32)
	if _, err := rand.Read(tokenBuf); err != nil {
		s.writeError(w, http.StatusInternalServerError, "生成下载票据失败")
		return
	}
	token := hex.EncodeToString(tokenBuf)
	now := time.Now()

	s.fileTicketsMu.Lock()
	if s.fileTickets == nil {
		s.fileTickets = make(map[string]*fileDownloadTicket)
	}
	for k, t := range s.fileTickets {
		if now.After(t.ExpiresAt) {
			delete(s.fileTickets, k)
		}
	}
	if len(s.fileTickets) >= maxActiveFileTickets {
		s.fileTicketsMu.Unlock()
		s.writeError(w, http.StatusTooManyRequests, "下载票据队列已满，请稍后再试")
		return
	}
	s.fileTickets[token] = &fileDownloadTicket{
		Token:     token,
		ServerID:  serverID,
		Path:      cleanPath,
		Username:  authUsernameFromRequest(r),
		ExpiresAt: now.Add(fileTicketTTL),
	}
	s.fileTicketsMu.Unlock()

	s.writeJSON(w, http.StatusOK, map[string]any{
		"ticket":     token,
		"expires_in": int(fileTicketTTL.Seconds()),
	})
}

func (s *Server) consumeFileDownloadTicket(token, serverID string) (*fileDownloadTicket, bool) {
	s.fileTicketsMu.Lock()
	defer s.fileTicketsMu.Unlock()
	t, ok := s.fileTickets[token]
	if !ok {
		return nil, false
	}
	delete(s.fileTickets, token)
	if t.ServerID != serverID || time.Now().After(t.ExpiresAt) {
		return nil, false
	}
	return t, true
}

func sanitizeContentDisposition(name string) string {
	cleaned := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' || r == '\\' || r == '/' {
			return '_'
		}
		return r
	}, name)
	if cleaned == "" {
		cleaned = "download"
	}
	var asciiBuf strings.Builder
	for i := 0; i < len(cleaned); i++ {
		c := cleaned[i]
		if c >= 0x20 && c < 0x7f {
			asciiBuf.WriteByte(c)
		} else {
			asciiBuf.WriteByte('_')
		}
	}
	asciiName := asciiBuf.String()
	if asciiName == "" {
		asciiName = "download"
	}
	return fmt.Sprintf("attachment; filename=%q; filename*=UTF-8''%s", asciiName, url.PathEscape(cleaned))
}

func (s *Server) handleServerFileDownload(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var remotePath string
	user := authUsernameFromRequest(r)
	if ticketStr := strings.TrimSpace(r.URL.Query().Get("ticket")); ticketStr != "" {
		ticket, valid := s.consumeFileDownloadTicket(ticketStr, serverID)
		if !valid {
			s.writeError(w, http.StatusUnauthorized, "下载票据无效或已过期")
			return
		}
		remotePath = ticket.Path
		user = ticket.Username
	} else {
		if user == "unknown" {
			s.writeError(w, http.StatusUnauthorized, "未提供认证凭据")
			return
		}
		remotePath = strings.TrimSpace(r.URL.Query().Get("path"))
	}

	if remotePath == "" {
		s.writeError(w, http.StatusBadRequest, "文件路径不能为空")
		return
	}

	_, agent, ok := s.resolveServerFileAgent(w, serverID)
	if !ok {
		return
	}

	clientIP := s.getClientIP(r)
	sess, _, ack, err := s.agentHub.OpenFileStream(r.Context(), serverID, model.FileOpenReq{
		Op:   "download",
		Path: remotePath,
	})
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, errFileClientBusy) || errors.Is(err, errFileGlobalBusy) {
			status = http.StatusTooManyRequests
		}
		auditFileOp(user, clientIP, serverID, "download", remotePath, 0, false, "open_failed", err.Error())
		s.writeError(w, status, err.Error())
		return
	}
	if !ack.OK {
		auditFileOp(user, clientIP, serverID, "download", remotePath, 0, false, "rejected", ack.Error)
		s.writeErrorCode(w, mapAgentFileErrStatus(ack.ErrCode), ack.Error, ack.ErrCode)
		return
	}
	completed := false
	defer func() {
		s.agentHub.CloseFileStream(sess.sessionID, !completed, "handler exit")
	}()

	auditFileOp(user, clientIP, serverID, "download", remotePath, ack.Size, false, "started", "")

	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Now().Add(fileTransferStallPeriod))

	fileName := ack.Name
	if fileName == "" {
		fileName = "download"
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", sanitizeContentDisposition(fileName))
	w.Header().Set("Content-Length", strconv.FormatInt(ack.Size, 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.WriteHeader(http.StatusOK)

	fl, _ := w.(http.Flusher)
	var written int64
	var ackBatch uint32

	stallTimer := time.NewTimer(fileTransferStallPeriod)
	defer stallTimer.Stop()

	for {
		if !stallTimer.Stop() {
			select {
			case <-stallTimer.C:
			default:
			}
		}
		stallTimer.Reset(fileTransferStallPeriod)

		// Drain buffered data first before checking close/EOF
		select {
		case chunk := <-sess.dataCh:
			_ = rc.SetWriteDeadline(time.Now().Add(fileTransferStallPeriod))
			n, wErr := w.Write(chunk)
			written += int64(n)
			if wErr != nil {
				auditFileOp(user, clientIP, serverID, "download", remotePath, written, false, "http_write_err", wErr.Error())
				return
			}
			if fl != nil {
				fl.Flush()
			}
			ackBatch++
			if ackBatch >= fileChunkAckBatch {
				_ = agent.SendFrameCtx(r.Context(), model.FrameFileAck, sess.sessionID, model.EncodeUint32(ackBatch))
				ackBatch = 0
			}
			continue
		default:
		}

		select {
		case <-r.Context().Done():
			auditFileOp(user, clientIP, serverID, "download", remotePath, written, false, "canceled", r.Context().Err().Error())
			return
		case <-stallTimer.C:
			auditFileOp(user, clientIP, serverID, "download", remotePath, written, false, "stall_timeout", "download stall timeout")
			return
		case chunk := <-sess.dataCh:
			_ = rc.SetWriteDeadline(time.Now().Add(fileTransferStallPeriod))
			n, wErr := w.Write(chunk)
			written += int64(n)
			if wErr != nil {
				auditFileOp(user, clientIP, serverID, "download", remotePath, written, false, "http_write_err", wErr.Error())
				return
			}
			if fl != nil {
				fl.Flush()
			}
			ackBatch++
			if ackBatch >= fileChunkAckBatch {
				_ = agent.SendFrameCtx(r.Context(), model.FrameFileAck, sess.sessionID, model.EncodeUint32(ackBatch))
				ackBatch = 0
			}
		case closeMsg := <-sess.closeCh:
			// Drain any remaining chunks buffered before close
			for {
				select {
				case chunk := <-sess.dataCh:
					_ = rc.SetWriteDeadline(time.Now().Add(fileTransferStallPeriod))
					n, wErr := w.Write(chunk)
					written += int64(n)
					if wErr != nil {
						return
					}
					if fl != nil {
						fl.Flush()
					}
				default:
					if closeMsg != nil && closeMsg.OK {
						completed = true
						auditFileOp(user, clientIP, serverID, "download", remotePath, written, false, "ok", "")
					} else {
						errMsg := ""
						if closeMsg != nil {
							errMsg = closeMsg.Error
						}
						auditFileOp(user, clientIP, serverID, "download", remotePath, written, false, "aborted", errMsg)
					}
					return
				}
			}
		case <-sess.closed:
			auditFileOp(user, clientIP, serverID, "download", remotePath, written, false, "aborted", "session closed")
			return
		}
	}
}

func (s *Server) handleServerFileUpload(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if r.Header.Get("Origin") != "" && !upgrader.CheckOrigin(r) {
		s.writeError(w, http.StatusForbidden, "Forbidden origin")
		return
	}

	dir := strings.TrimSpace(r.URL.Query().Get("dir"))
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	overwrite := parseBoolQuery(r.URL.Query().Get("overwrite"))
	if dir == "" || !validateSingleFilename(name) {
		s.writeError(w, http.StatusBadRequest, "目标目录或文件名无效")
		return
	}

	maxBytes := s.maxFileUploadBytes()
	if r.ContentLength > maxBytes {
		s.writeErrorCode(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("文件超过单文件上限 (%d MiB)", maxBytes>>20), "file_too_large")
		return
	}

	_, agent, ok := s.resolveServerFileAgent(w, serverID)
	if !ok {
		return
	}

	remotePath := joinRemotePath(dir, name)
	user := authUsernameFromRequest(r)
	clientIP := s.getClientIP(r)

	sess, _, ack, err := s.agentHub.OpenFileStream(r.Context(), serverID, model.FileOpenReq{
		Op:        "upload",
		Path:      remotePath,
		Overwrite: overwrite,
		Size:      r.ContentLength,
	})
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, errFileClientBusy) || errors.Is(err, errFileGlobalBusy) {
			status = http.StatusTooManyRequests
		}
		auditFileOp(user, clientIP, serverID, "upload", remotePath, 0, overwrite, "open_failed", err.Error())
		s.writeError(w, status, err.Error())
		return
	}
	if !ack.OK {
		auditFileOp(user, clientIP, serverID, "upload", remotePath, 0, overwrite, "rejected", ack.Error)
		s.writeErrorCode(w, mapAgentFileErrStatus(ack.ErrCode), ack.Error, ack.ErrCode)
		return
	}

	committed := false
	defer func() {
		s.agentHub.CloseFileStream(sess.sessionID, !committed, "upload ended")
	}()

	auditFileOp(user, clientIP, serverID, "upload", remotePath, r.ContentLength, overwrite, "started", "")

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	limitedBody := http.MaxBytesReader(w, &deadlineReadCloser{
		rc:      rc,
		body:    r.Body,
		timeout: fileTransferStallPeriod,
	}, maxBytes)

	buf := make([]byte, model.TunnelDataChunkSize)
	var totalBytes uint64

	for {
		n, rErr := limitedBody.Read(buf)
		if n > 0 {
			if cErr := sess.credits.AcquireExact(r.Context(), 1, fileTransferStallPeriod); cErr != nil {
				auditFileOp(user, clientIP, serverID, "upload", remotePath, int64(totalBytes), overwrite, "flow_timeout", cErr.Error())
				_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
				s.writeError(w, http.StatusGatewayTimeout, "上传流控超时或连接已取消")
				return
			}
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			if sErr := agent.SendFrameCtx(r.Context(), model.FrameFileData, sess.sessionID, chunk); sErr != nil {
				auditFileOp(user, clientIP, serverID, "upload", remotePath, int64(totalBytes), overwrite, "tunnel_err", sErr.Error())
				_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
				s.writeError(w, http.StatusBadGateway, "发送文件数据到探针失败")
				return
			}
			totalBytes += uint64(n)
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			var maxErr *http.MaxBytesError
			_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if errors.As(rErr, &maxErr) {
				auditFileOp(user, clientIP, serverID, "upload", remotePath, int64(totalBytes), overwrite, "too_large", rErr.Error())
				s.writeErrorCode(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("文件超过单文件上限 (%d MiB)", maxBytes>>20), "file_too_large")
				return
			}
			auditFileOp(user, clientIP, serverID, "upload", remotePath, int64(totalBytes), overwrite, "read_err", rErr.Error())
			s.writeError(w, http.StatusBadRequest, "读取上传请求流失败: "+rErr.Error())
			return
		}
	}

	if err := agent.SendFrameCtx(r.Context(), model.FrameFileEOF, sess.sessionID, model.EncodeUint64(totalBytes)); err != nil {
		_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		s.writeError(w, http.StatusBadGateway, "发送上传结束帧失败")
		return
	}

	commitTimer := time.NewTimer(fileTransferStallPeriod)
	defer commitTimer.Stop()

	select {
	case <-r.Context().Done():
		auditFileOp(user, clientIP, serverID, "upload", remotePath, int64(totalBytes), overwrite, "canceled", r.Context().Err().Error())
		return
	case <-commitTimer.C:
		_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		auditFileOp(user, clientIP, serverID, "upload", remotePath, int64(totalBytes), overwrite, "commit_timeout", "commit timeout")
		s.writeError(w, http.StatusGatewayTimeout, "探针提交文件超时")
		return
	case <-sess.closed:
		_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		errMsg := "上传会话已关闭"
		if sess.closeErr != nil {
			errMsg = sess.closeErr.Error()
		}
		auditFileOp(user, clientIP, serverID, "upload", remotePath, int64(totalBytes), overwrite, "aborted", errMsg)
		s.writeError(w, http.StatusBadGateway, errMsg)
		return
	case msg := <-sess.closeCh:
		_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if msg == nil || !msg.OK {
			errCode := ""
			errMsg := "上传提交失败"
			if msg != nil {
				errCode = msg.ErrCode
				if msg.Error != "" {
					errMsg = msg.Error
				}
			}
			auditFileOp(user, clientIP, serverID, "upload", remotePath, int64(totalBytes), overwrite, "commit_err", errMsg)
			s.writeErrorCode(w, mapAgentFileErrStatus(errCode), errMsg, errCode)
			return
		}
		committed = true
		auditFileOp(user, clientIP, serverID, "upload", remotePath, int64(totalBytes), overwrite, "ok", "")
		s.writeJSON(w, http.StatusOK, map[string]any{
			"status": "ok",
			"name":   name,
			"path":   remotePath,
			"bytes":  totalBytes,
		})
	}
}

func remoteBaseName(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	sep := "/"
	if strings.Contains(p, "\\") && !strings.Contains(p, "/") {
		sep = "\\"
	}
	trimmed := strings.TrimRight(p, sep)
	if trimmed == "" {
		return ""
	}
	idx := strings.LastIndex(trimmed, sep)
	if idx < 0 {
		return trimmed
	}
	return trimmed[idx+1:]
}

func (s *Server) handleServerFileContent(w http.ResponseWriter, r *http.Request, serverID string) {
	switch r.Method {
	case http.MethodGet:
		s.handleServerFileContentRead(w, r, serverID)
	case http.MethodPut:
		s.handleServerFileContentWrite(w, r, serverID)
	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (s *Server) handleServerFileContentRead(w http.ResponseWriter, r *http.Request, serverID string) {
	remotePath := strings.TrimSpace(r.URL.Query().Get("path"))
	if remotePath == "" {
		s.writeError(w, http.StatusBadRequest, "文件路径不能为空")
		return
	}

	_, agent, ok := s.resolveServerFileAgent(w, serverID)
	if !ok {
		return
	}

	user := authUsernameFromRequest(r)
	clientIP := s.getClientIP(r)
	sess, _, ack, err := s.agentHub.OpenFileStream(r.Context(), serverID, model.FileOpenReq{
		Op:   "download",
		Path: remotePath,
	})
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, errFileClientBusy) || errors.Is(err, errFileGlobalBusy) {
			status = http.StatusTooManyRequests
		}
		auditFileOp(user, clientIP, serverID, "read_text", remotePath, 0, false, "open_failed", err.Error())
		s.writeError(w, status, err.Error())
		return
	}
	if !ack.OK {
		auditFileOp(user, clientIP, serverID, "read_text", remotePath, 0, false, "rejected", ack.Error)
		s.writeErrorCode(w, mapAgentFileErrStatus(ack.ErrCode), ack.Error, ack.ErrCode)
		return
	}

	completed := false
	defer func() {
		s.agentHub.CloseFileStream(sess.sessionID, !completed, "content read exit")
	}()

	if ack.Size > maxTextEditBytes {
		auditFileOp(user, clientIP, serverID, "read_text", remotePath, ack.Size, false, "too_large", "exceeds text edit limit")
		s.writeErrorCode(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("文本文件超过在线编辑上限 (%d MiB)", maxTextEditBytes>>20), "file_too_large")
		return
	}

	var buf bytes.Buffer
	var ackBatch uint32
	stallTimer := time.NewTimer(fileTransferStallPeriod)
	defer stallTimer.Stop()

	appendChunk := func(chunk []byte) bool {
		if buf.Len()+len(chunk) > maxTextEditBytes {
			auditFileOp(user, clientIP, serverID, "read_text", remotePath, int64(buf.Len()+len(chunk)), false, "too_large", "exceeds text edit limit")
			s.writeErrorCode(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("文本文件超过在线编辑上限 (%d MiB)", maxTextEditBytes>>20), "file_too_large")
			return false
		}
		_, _ = buf.Write(chunk)
		ackBatch++
		if ackBatch >= fileChunkAckBatch {
			_ = agent.SendFrameCtx(r.Context(), model.FrameFileAck, sess.sessionID, model.EncodeUint32(ackBatch))
			ackBatch = 0
		}
		return true
	}

readLoop:
	for {
		if !stallTimer.Stop() {
			select {
			case <-stallTimer.C:
			default:
			}
		}
		stallTimer.Reset(fileTransferStallPeriod)

		select {
		case chunk := <-sess.dataCh:
			if !appendChunk(chunk) {
				return
			}
			continue
		default:
		}

		select {
		case <-r.Context().Done():
			auditFileOp(user, clientIP, serverID, "read_text", remotePath, int64(buf.Len()), false, "canceled", r.Context().Err().Error())
			return
		case <-stallTimer.C:
			auditFileOp(user, clientIP, serverID, "read_text", remotePath, int64(buf.Len()), false, "stall_timeout", "read stall timeout")
			s.writeError(w, http.StatusGatewayTimeout, "读取文件内容超时")
			return
		case chunk := <-sess.dataCh:
			if !appendChunk(chunk) {
				return
			}
		case closeMsg := <-sess.closeCh:
			for {
				select {
				case chunk := <-sess.dataCh:
					if !appendChunk(chunk) {
						return
					}
				default:
					if closeMsg == nil || !closeMsg.OK {
						errCode := ""
						errMsg := "读取文件内容失败"
						if closeMsg != nil {
							errCode = closeMsg.ErrCode
							if closeMsg.Error != "" {
								errMsg = closeMsg.Error
							}
						}
						auditFileOp(user, clientIP, serverID, "read_text", remotePath, int64(buf.Len()), false, "aborted", errMsg)
						s.writeErrorCode(w, mapAgentFileErrStatus(errCode), errMsg, errCode)
						return
					}
					completed = true
					break readLoop
				}
			}
		case <-sess.closed:
			auditFileOp(user, clientIP, serverID, "read_text", remotePath, int64(buf.Len()), false, "aborted", "session closed")
			s.writeError(w, http.StatusBadGateway, "读取会话已关闭")
			return
		}
	}

	data := buf.Bytes()
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		auditFileOp(user, clientIP, serverID, "read_text", remotePath, int64(len(data)), false, "binary", "binary file")
		s.writeErrorCode(w, http.StatusUnsupportedMediaType, "不支持在线编辑二进制文件", "binary_file")
		return
	}

	auditFileOp(user, clientIP, serverID, "read_text", remotePath, int64(len(data)), false, "ok", "")
	s.writeJSON(w, http.StatusOK, map[string]any{
		"path":    remotePath,
		"name":    ack.Name,
		"size":    len(data),
		"mtime":   ack.ModTime,
		"content": string(data),
	})
}

func (s *Server) handleServerFileContentWrite(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Header.Get("Origin") != "" && !upgrader.CheckOrigin(r) {
		s.writeError(w, http.StatusForbidden, "Forbidden origin")
		return
	}

	var body struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTextEditBytes+256*1024)).Decode(&body); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.writeErrorCode(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("文本内容超过上限 (%d MiB)", maxTextEditBytes>>20), "file_too_large")
			return
		}
		s.writeError(w, http.StatusBadRequest, "无效的请求体")
		return
	}

	remotePath := strings.TrimSpace(body.Path)
	baseName := remoteBaseName(remotePath)
	if remotePath == "" || !validateSingleFilename(baseName) {
		s.writeError(w, http.StatusBadRequest, "文件路径无效")
		return
	}

	contentBytes := []byte(body.Content)
	if len(contentBytes) > maxTextEditBytes {
		s.writeErrorCode(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("文本内容超过上限 (%d MiB)", maxTextEditBytes>>20), "file_too_large")
		return
	}

	_, agent, ok := s.resolveServerFileAgent(w, serverID)
	if !ok {
		return
	}

	user := authUsernameFromRequest(r)
	clientIP := s.getClientIP(r)
	sess, _, ack, err := s.agentHub.OpenFileStream(r.Context(), serverID, model.FileOpenReq{
		Op:        "upload",
		Path:      remotePath,
		Overwrite: true,
		Size:      int64(len(contentBytes)),
	})
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, errFileClientBusy) || errors.Is(err, errFileGlobalBusy) {
			status = http.StatusTooManyRequests
		}
		auditFileOp(user, clientIP, serverID, "write_text", remotePath, 0, true, "open_failed", err.Error())
		s.writeError(w, status, err.Error())
		return
	}
	if !ack.OK {
		auditFileOp(user, clientIP, serverID, "write_text", remotePath, 0, true, "rejected", ack.Error)
		s.writeErrorCode(w, mapAgentFileErrStatus(ack.ErrCode), ack.Error, ack.ErrCode)
		return
	}

	committed := false
	defer func() {
		s.agentHub.CloseFileStream(sess.sessionID, !committed, "content write ended")
	}()

	for off := 0; off < len(contentBytes); off += model.TunnelDataChunkSize {
		end := off + model.TunnelDataChunkSize
		if end > len(contentBytes) {
			end = len(contentBytes)
		}
		if cErr := sess.credits.AcquireExact(r.Context(), 1, fileTransferStallPeriod); cErr != nil {
			auditFileOp(user, clientIP, serverID, "write_text", remotePath, int64(off), true, "flow_timeout", cErr.Error())
			s.writeError(w, http.StatusGatewayTimeout, "保存流控超时或连接已取消")
			return
		}
		chunk := make([]byte, end-off)
		copy(chunk, contentBytes[off:end])
		if sErr := agent.SendFrameCtx(r.Context(), model.FrameFileData, sess.sessionID, chunk); sErr != nil {
			auditFileOp(user, clientIP, serverID, "write_text", remotePath, int64(off), true, "tunnel_err", sErr.Error())
			s.writeError(w, http.StatusBadGateway, "发送文件内容到探针失败")
			return
		}
	}

	totalBytes := uint64(len(contentBytes))
	if err := agent.SendFrameCtx(r.Context(), model.FrameFileEOF, sess.sessionID, model.EncodeUint64(totalBytes)); err != nil {
		s.writeError(w, http.StatusBadGateway, "发送保存结束帧失败")
		return
	}

	commitTimer := time.NewTimer(fileTransferStallPeriod)
	defer commitTimer.Stop()

	select {
	case <-r.Context().Done():
		auditFileOp(user, clientIP, serverID, "write_text", remotePath, int64(totalBytes), true, "canceled", r.Context().Err().Error())
		return
	case <-commitTimer.C:
		auditFileOp(user, clientIP, serverID, "write_text", remotePath, int64(totalBytes), true, "commit_timeout", "commit timeout")
		s.writeError(w, http.StatusGatewayTimeout, "探针保存文件超时")
		return
	case <-sess.closed:
		errMsg := "保存会话已关闭"
		if sess.closeErr != nil {
			errMsg = sess.closeErr.Error()
		}
		auditFileOp(user, clientIP, serverID, "write_text", remotePath, int64(totalBytes), true, "aborted", errMsg)
		s.writeError(w, http.StatusBadGateway, errMsg)
		return
	case msg := <-sess.closeCh:
		if msg == nil || !msg.OK {
			errCode := ""
			errMsg := "保存文件失败"
			if msg != nil {
				errCode = msg.ErrCode
				if msg.Error != "" {
					errMsg = msg.Error
				}
			}
			auditFileOp(user, clientIP, serverID, "write_text", remotePath, int64(totalBytes), true, "commit_err", errMsg)
			s.writeErrorCode(w, mapAgentFileErrStatus(errCode), errMsg, errCode)
			return
		}
		committed = true
		auditFileOp(user, clientIP, serverID, "write_text", remotePath, int64(totalBytes), true, "ok", "")
		s.writeJSON(w, http.StatusOK, map[string]any{
			"status": "ok",
			"path":   remotePath,
			"bytes":  totalBytes,
		})
	}
}

func (s *Server) execFileMutate(w http.ResponseWriter, r *http.Request, serverID string, req model.FileMutateReq) {
	_, _, ok := s.resolveServerFileOpsAgent(w, serverID)
	if !ok {
		return
	}

	reqBytes, _ := json.Marshal(req)
	ctx, cancel := context.WithTimeout(r.Context(), fileRPCTimeout)
	defer cancel()
	user := authUsernameFromRequest(r)
	clientIP := s.getClientIP(r)

	respBytes, err := s.agentHub.FileRPC(ctx, serverID, model.FrameFileMutateReq, model.FrameFileMutateResp, reqBytes)
	if err != nil {
		auditFileOp(user, clientIP, serverID, req.Op, req.Path, 0, req.Recursive, "rpc_err", err.Error())
		if errors.Is(err, context.DeadlineExceeded) {
			s.writeErrorCode(w, http.StatusGatewayTimeout, "探针响应文件操作超时", "timeout")
			return
		}
		s.writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	var resp model.FileMutateResp
	if err := json.Unmarshal(respBytes, &resp); err != nil {
		s.writeError(w, http.StatusBadGateway, "解析文件操作结果失败")
		return
	}
	if !resp.OK {
		auditFileOp(user, clientIP, serverID, req.Op, req.Path, 0, req.Recursive, "error", resp.Error)
		s.writeErrorCode(w, mapAgentFileErrStatus(resp.ErrCode), resp.Error, resp.ErrCode)
		return
	}
	outPath := resp.Path
	if outPath == "" {
		outPath = req.Path
	}
	auditFileOp(user, clientIP, serverID, req.Op, outPath, 0, req.Recursive, "ok", "")
	s.writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"path":   outPath,
	})
}

func (s *Server) handleServerFileMkdir(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if r.Header.Get("Origin") != "" && !upgrader.CheckOrigin(r) {
		s.writeError(w, http.StatusForbidden, "Forbidden origin")
		return
	}
	var body struct {
		Dir  string `json:"dir"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "无效的请求体")
		return
	}
	dir := strings.TrimSpace(body.Dir)
	name := strings.TrimSpace(body.Name)
	if dir == "" || !validateSingleFilename(name) {
		s.writeError(w, http.StatusBadRequest, "目标目录或文件夹名无效")
		return
	}
	s.execFileMutate(w, r, serverID, model.FileMutateReq{
		Op:   "mkdir",
		Path: joinRemotePath(dir, name),
	})
}

func (s *Server) handleServerFileRename(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if r.Header.Get("Origin") != "" && !upgrader.CheckOrigin(r) {
		s.writeError(w, http.StatusForbidden, "Forbidden origin")
		return
	}
	var body struct {
		Path    string `json:"path"`
		NewName string `json:"new_name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&body); err != nil {
		s.writeError(w, http.StatusBadRequest, "无效的请求体")
		return
	}
	targetPath := strings.TrimSpace(body.Path)
	newName := strings.TrimSpace(body.NewName)
	if targetPath == "" || !validateSingleFilename(newName) {
		s.writeError(w, http.StatusBadRequest, "目标路径或新名称无效")
		return
	}
	s.execFileMutate(w, r, serverID, model.FileMutateReq{
		Op:      "rename",
		Path:    targetPath,
		NewName: newName,
	})
}

func (s *Server) handleServerFileDelete(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodDelete && r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if r.Header.Get("Origin") != "" && !upgrader.CheckOrigin(r) {
		s.writeError(w, http.StatusForbidden, "Forbidden origin")
		return
	}

	var targetPath string
	var recursive bool
	if r.Method == http.MethodDelete {
		targetPath = strings.TrimSpace(r.URL.Query().Get("path"))
		recursive = parseBoolQuery(r.URL.Query().Get("recursive"))
	} else {
		var body struct {
			Path      string `json:"path"`
			Recursive bool   `json:"recursive"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&body); err != nil {
			s.writeError(w, http.StatusBadRequest, "无效的请求体")
			return
		}
		targetPath = strings.TrimSpace(body.Path)
		recursive = body.Recursive
	}
	if targetPath == "" {
		s.writeError(w, http.StatusBadRequest, "目标路径不能为空")
		return
	}
	s.execFileMutate(w, r, serverID, model.FileMutateReq{
		Op:        "delete",
		Path:      targetPath,
		Recursive: recursive,
	})
}
