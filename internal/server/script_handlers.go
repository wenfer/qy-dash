package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/ssh"

	gossh "golang.org/x/crypto/ssh"
)

var invalidFilenameChars = regexp.MustCompile(`[^a-zA-Z0-9._\-\p{Han}]+`)

// handleScripts 处理 GET/POST /api/v1/scripts
func (s *Server) handleScripts(w http.ResponseWriter, r *http.Request) {
	if s.scriptRepo == nil {
		s.writeError(w, http.StatusServiceUnavailable, "脚本库未初始化")
		return
	}

	switch r.Method {
	case http.MethodGet:
		subID := strings.TrimSpace(r.URL.Query().Get("subscription_id"))
		list, err := s.scriptRepo.ListScripts(subID)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, list)

	case http.MethodPost:
		var req struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Content     string `json:"content"`
			Tags        string `json:"tags"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			s.writeError(w, http.StatusBadRequest, "脚本名称不能为空")
			return
		}
		if strings.TrimSpace(req.Content) == "" {
			s.writeError(w, http.StatusBadRequest, "脚本内容不能为空")
			return
		}

		script := &model.ShellScript{
			Name:        req.Name,
			Description: strings.TrimSpace(req.Description),
			Content:     req.Content,
			Tags:        strings.TrimSpace(req.Tags),
			SourceType:  model.ScriptSourceManual,
		}
		if err := s.scriptRepo.CreateScript(script); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusCreated, script)

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// handleScriptImport 处理 POST /api/v1/scripts/import
// 支持三种模式：
//   - url: 从远程 URL 拉取导入
//   - file: 直接上传单个脚本文件内容
//   - bundle: 批量导入脚本数组 (scripts)
func (s *Server) handleScriptImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.scriptRepo == nil || s.scriptManager == nil {
		s.writeError(w, http.StatusServiceUnavailable, "脚本库未初始化")
		return
	}

	var req struct {
		Mode        string `json:"mode"` // "url" | "file" | "bundle"
		URL         string `json:"url"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Tags        string `json:"tags"`
		Content     string `json:"content"`
		Scripts     []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Tags        string `json:"tags"`
			Content     string `json:"content"`
			SourceURL   string `json:"source_url"`
		} `json:"scripts"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析导入数据失败: "+err.Error())
		return
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		switch {
		case len(req.Scripts) > 0:
			mode = "bundle"
		case strings.TrimSpace(req.URL) != "":
			mode = "url"
		default:
			mode = "file"
		}
	}

	switch mode {
	case "url":
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		script, err := s.scriptManager.ImportFromURL(ctx, req.URL, req.Name, req.Description, req.Tags)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, "从链接导入脚本失败: "+err.Error())
			return
		}
		s.writeJSON(w, http.StatusCreated, map[string]any{
			"imported": 1,
			"scripts":  []*model.ShellScript{script},
		})

	case "file":
		if strings.TrimSpace(req.Content) == "" {
			s.writeError(w, http.StatusBadRequest, "导入的脚本内容不能为空")
			return
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = "imported-script"
		}
		script := &model.ShellScript{
			Name:        name,
			Description: strings.TrimSpace(req.Description),
			Content:     req.Content,
			Tags:        strings.TrimSpace(req.Tags),
			SourceType:  model.ScriptSourceImport,
		}
		if err := s.scriptRepo.CreateScript(script); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusCreated, map[string]any{
			"imported": 1,
			"scripts":  []*model.ShellScript{script},
		})

	case "bundle":
		if len(req.Scripts) == 0 {
			s.writeError(w, http.StatusBadRequest, "导入列表不能为空")
			return
		}
		created := make([]*model.ShellScript, 0, len(req.Scripts))
		for i, item := range req.Scripts {
			if strings.TrimSpace(item.Content) == "" {
				continue
			}
			name := strings.TrimSpace(item.Name)
			if name == "" {
				name = fmt.Sprintf("imported-script-%d", i+1)
			}
			sc := &model.ShellScript{
				Name:        name,
				Description: strings.TrimSpace(item.Description),
				Content:     item.Content,
				Tags:        strings.TrimSpace(item.Tags),
				SourceType:  model.ScriptSourceImport,
				SourceURL:   strings.TrimSpace(item.SourceURL),
			}
			if err := s.scriptRepo.CreateScript(sc); err != nil {
				s.writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			created = append(created, sc)
		}
		if len(created) == 0 {
			s.writeError(w, http.StatusBadRequest, "导入列表中没有有效脚本")
			return
		}
		s.writeJSON(w, http.StatusCreated, map[string]any{
			"imported": len(created),
			"scripts":  created,
		})

	default:
		s.writeError(w, http.StatusBadRequest, "不支持的导入模式: "+mode)
	}
}

// handleScriptExport 处理 GET /api/v1/scripts/export
func (s *Server) handleScriptExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.scriptRepo == nil {
		s.writeError(w, http.StatusServiceUnavailable, "脚本库未初始化")
		return
	}

	all, err := s.scriptRepo.ListScripts("")
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if idsParam := strings.TrimSpace(r.URL.Query().Get("ids")); idsParam != "" {
		wanted := make(map[string]struct{})
		for _, id := range strings.Split(idsParam, ",") {
			if id = strings.TrimSpace(id); id != "" {
				wanted[id] = struct{}{}
			}
		}
		filtered := make([]*model.ShellScript, 0, len(wanted))
		for _, sc := range all {
			if _, ok := wanted[sc.ID]; ok {
				filtered = append(filtered, sc)
			}
		}
		all = filtered
	}

	type exportItem struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Tags        string `json:"tags"`
		Content     string `json:"content"`
		SourceURL   string `json:"source_url,omitempty"`
	}
	items := make([]exportItem, 0, len(all))
	for _, sc := range all {
		items = append(items, exportItem{
			Name:        sc.Name,
			Description: sc.Description,
			Tags:        sc.Tags,
			Content:     sc.Content,
			SourceURL:   sc.SourceURL,
		})
	}

	payload := map[string]any{
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"count":       len(items),
		"scripts":     items,
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="qy-scripts-bundle.json"`)
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(payload)
}

// handleScriptByID 分发 /api/v1/scripts/:id/*
func (s *Server) handleScriptByID(w http.ResponseWriter, r *http.Request) {
	if s.scriptRepo == nil {
		s.writeError(w, http.StatusServiceUnavailable, "脚本库未初始化")
		return
	}

	trimmed := strings.TrimPrefix(r.URL.Path, "/api/v1/scripts/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		s.writeError(w, http.StatusBadRequest, "缺少脚本 ID")
		return
	}
	scriptID := parts[0]

	if len(parts) >= 2 {
		switch parts[1] {
		case "rename":
			s.handleScriptRename(w, r, scriptID)
			return
		case "download":
			s.handleScriptDownload(w, r, scriptID)
			return
		case "run":
			s.handleScriptRun(w, r, scriptID)
			return
		default:
			s.writeError(w, http.StatusNotFound, "未知脚本操作")
			return
		}
	}

	switch r.Method {
	case http.MethodGet:
		sc, err := s.scriptRepo.GetScriptByID(scriptID)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if sc == nil {
			s.writeError(w, http.StatusNotFound, "脚本不存在")
			return
		}
		s.writeJSON(w, http.StatusOK, sc)

	case http.MethodPut, http.MethodPatch:
		existing, err := s.scriptRepo.GetScriptByID(scriptID)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if existing == nil {
			s.writeError(w, http.StatusNotFound, "脚本不存在")
			return
		}

		var req struct {
			Name        *string `json:"name"`
			Description *string `json:"description"`
			Content     *string `json:"content"`
			Tags        *string `json:"tags"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
			return
		}

		if req.Name != nil {
			name := strings.TrimSpace(*req.Name)
			if name == "" {
				s.writeError(w, http.StatusBadRequest, "脚本名称不能为空")
				return
			}
			existing.Name = name
		}
		if req.Description != nil {
			existing.Description = strings.TrimSpace(*req.Description)
		}
		if req.Content != nil {
			if strings.TrimSpace(*req.Content) == "" {
				s.writeError(w, http.StatusBadRequest, "脚本内容不能为空")
				return
			}
			existing.Content = *req.Content
		}
		if req.Tags != nil {
			existing.Tags = strings.TrimSpace(*req.Tags)
		}

		if err := s.scriptRepo.UpdateScript(existing); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, existing)

	case http.MethodDelete:
		err := s.scriptRepo.DeleteScript(scriptID)
		if errors.Is(err, sql.ErrNoRows) {
			s.writeError(w, http.StatusNotFound, "脚本不存在")
			return
		}
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": scriptID})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// handleScriptRename 处理 PATCH/POST /api/v1/scripts/:id/rename
func (s *Server) handleScriptRename(w http.ResponseWriter, r *http.Request, scriptID string) {
	if r.Method != http.MethodPatch && r.Method != http.MethodPost && r.Method != http.MethodPut {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
		return
	}
	updated, err := s.scriptRepo.RenameScript(scriptID, req.Name)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeError(w, http.StatusNotFound, "脚本不存在")
		return
	}
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, updated)
}

// handleScriptDownload 处理 GET /api/v1/scripts/:id/download
func (s *Server) handleScriptDownload(w http.ResponseWriter, r *http.Request, scriptID string) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	sc, err := s.scriptRepo.GetScriptByID(scriptID)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if sc == nil {
		s.writeError(w, http.StatusNotFound, "脚本不存在")
		return
	}

	safeName := invalidFilenameChars.ReplaceAllString(strings.TrimSpace(sc.Name), "_")
	safeName = strings.Trim(safeName, "._-")
	if safeName == "" {
		safeName = "script"
	}
	if !strings.HasSuffix(strings.ToLower(safeName), ".sh") {
		safeName += ".sh"
	}
	safeName = filepath.Base(safeName)

	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(sc.Content))
}

// handleScriptRun 处理 POST /api/v1/scripts/:id/run
func (s *Server) handleScriptRun(w http.ResponseWriter, r *http.Request, scriptID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		ServerID   string `json:"server_id"`
		Args       string `json:"args"`
		TimeoutSec int    `json:"timeout_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
		return
	}
	if strings.TrimSpace(req.ServerID) == "" {
		s.writeError(w, http.StatusBadRequest, "请指定目标 VPS 节点 (server_id)")
		return
	}
	s.executeScriptOnServer(w, r, scriptID, strings.TrimSpace(req.ServerID), req.Args, req.TimeoutSec)
}

// handleServerRunScript 处理 POST /api/v1/servers/:id/scripts/run
func (s *Server) handleServerRunScript(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.scriptRepo == nil {
		s.writeError(w, http.StatusServiceUnavailable, "脚本库未初始化")
		return
	}
	var req struct {
		ScriptID   string `json:"script_id"`
		Args       string `json:"args"`
		TimeoutSec int    `json:"timeout_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
		return
	}
	if strings.TrimSpace(req.ScriptID) == "" {
		s.writeError(w, http.StatusBadRequest, "请指定要运行的脚本 (script_id)")
		return
	}
	s.executeScriptOnServer(w, r, strings.TrimSpace(req.ScriptID), serverID, req.Args, req.TimeoutSec)
}

func (s *Server) executeScriptOnServer(w http.ResponseWriter, r *http.Request, scriptID, serverID, args string, timeoutSec int) {
	sc, err := s.scriptRepo.GetScriptByID(scriptID)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if sc == nil {
		s.writeError(w, http.StatusNotFound, "指定的脚本不存在")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "目标 VPS 节点不存在")
		return
	}

	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	if timeoutSec > 180 {
		timeoutSec = 180
	}
	if timeoutSec < 5 {
		timeoutSec = 5
	}

	// 放宽当前连接的 HTTP 写超时，避免长耗时脚本被全局 60s WriteTimeout 截断
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(time.Duration(timeoutSec+15) * time.Second))

	wantsStream := r.URL.Query().Get("stream") == "1" || strings.Contains(r.Header.Get("Accept"), "text/event-stream")

	// 预检执行通道可用性：离线且无 SSH 凭据时在写入 SSE Header 前直接返回 400
	if _, _, err := s.resolveScriptChannel(srv); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var sseMu sync.Mutex
	flusher, _ := w.(http.Flusher)
	sendEvent := func(event string, payload any) {
		if !wantsStream {
			return
		}
		data, err := json.Marshal(payload)
		if err != nil {
			return
		}
		sseMu.Lock()
		defer sseMu.Unlock()
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
		if flusher != nil {
			flusher.Flush()
		}
	}
	sendLog := func(msg string) {
		sendEvent("log", map[string]string{"message": msg})
	}
	onChunk := func(chunk []byte) {
		if len(chunk) == 0 {
			return
		}
		sendEvent("output", map[string]string{"chunk": string(chunk)})
	}

	if wantsStream {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		if flusher != nil {
			flusher.Flush()
		}
		sendLog(fmt.Sprintf("[准备] 目标节点: %s (%s) · 超时上限: %ds", srv.Name, srv.Host, timeoutSec))
	}

	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(timeoutSec)*time.Second)
	defer cancel()

	execRecord, httpStatus, err := s.runScriptDirect(ctx, srv, sc, args, wantsStream, sendLog, onChunk)
	if err != nil {
		if wantsStream {
			sendEvent("error", map[string]string{"error": err.Error()})
			return
		}
		if httpStatus == 0 {
			httpStatus = http.StatusBadRequest
		}
		s.writeError(w, httpStatus, err.Error())
		return
	}

	if wantsStream {
		sendEvent("done", execRecord)
		return
	}
	s.writeJSON(w, http.StatusOK, execRecord)
}

func (s *Server) resolveScriptChannel(srv *model.Server) (channelMode string, rawCred string, err error) {
	if s.agentHub != nil && s.agentHub.IsAgentOnline(srv.ID) {
		return "agent", "", nil
	}
	if s.runnerProvider != nil {
		return "mock", "", nil
	}
	if len(srv.SSHCredentialEncrypted) > 0 && s.crypto != nil {
		if cred, decErr := s.crypto.DecryptString(srv.SSHCredentialEncrypted); decErr == nil {
			rawCred = cred
		}
	}
	if rawCred == "" {
		return "", "", fmt.Errorf("目标主机 Agent 处于离线状态且未配置 SSH 登录凭据，无法运行脚本")
	}
	return "ssh", rawCred, nil
}

// runScriptDirect 供单机脚本执行接口、批量编排任务与自愈动作复用，自动持久化 script_executions 记录。
func (s *Server) runScriptDirect(
	ctx context.Context,
	srv *model.Server,
	sc *model.ShellScript,
	args string,
	stream bool,
	onLog func(string),
	onChunk func([]byte),
) (*model.ScriptExecution, int, error) {
	finalScript := strings.ReplaceAll(sc.Content, "\r\n", "\n")
	cleanArgs := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(args, "\r", " "), "\n", " "))
	if cleanArgs != "" {
		safeSetCmd, argErr := buildSafeShellSetArgs(cleanArgs)
		if argErr != nil {
			return nil, http.StatusBadRequest, argErr
		}
		if safeSetCmd != "" {
			finalScript = safeSetCmd + "\n" + finalScript
		}
	}

	mode, rawCred, err := s.resolveScriptChannel(srv)
	if err != nil {
		return nil, http.StatusBadRequest, err
	}

	emitLog := func(msg string) {
		if onLog != nil {
			onLog(msg)
		}
	}
	emitChunk := func(chunk []byte) {
		if onChunk != nil && len(chunk) > 0 {
			onChunk(chunk)
		}
	}

	start := time.Now()
	var (
		channel  string
		output   string
		exitCode int
		runErr   error
	)

	switch mode {
	case "agent":
		channel = "agent"
		emitLog("[通道] 已连接 Agent 安全隧道，正在下发脚本并实时接收输出...")
		res, err := s.agentHub.ExecScriptStream(ctx, srv.ID, finalScript, emitChunk)
		if err != nil {
			runErr = err
			exitCode = -1
		} else if res != nil {
			output = res.Output
			exitCode = res.ExitCode
			if exitCode != 0 {
				runErr = fmt.Errorf("脚本退出码 %d", exitCode)
			}
		}
	case "mock":
		channel = "agent"
		emitLog("[通道] 正在通过执行器运行脚本...")
		runner, _, err := s.runnerProvider(ctx, srv)
		if err != nil {
			return nil, http.StatusBadRequest, err
		}
		if runner != nil {
			output, runErr = runner(finalScript)
			if output != "" {
				emitChunk([]byte(output))
			}
			if runErr != nil {
				exitCode = 1
			}
		}
	default:
		channel = "ssh"
		emitLog(fmt.Sprintf("[通道] Agent 离线，正在通过 SSH 连接 %s:%d...", srv.Host, srv.SSHPort))
		client, dialErr := ssh.DialContext(ctx, srv, rawCred, 10*time.Second)
		if dialErr != nil {
			return nil, http.StatusBadGateway, fmt.Errorf("SSH 连接失败: %s", dialErr.Error())
		}
		defer client.Close()
		emitLog("[通道] SSH 连接已建立，开始执行脚本并实时读取输出...")
		var stdout, stderr string
		var err error
		if stream {
			stdout, stderr, err = client.RunStreamContext(ctx, finalScript, emitChunk)
		} else {
			stdout, stderr, err = client.RunContext(ctx, finalScript)
		}
		if stdout != "" && stderr != "" {
			output = stdout + "\n" + stderr
		} else if stdout != "" {
			output = stdout
		} else {
			output = stderr
		}
		if err != nil {
			runErr = err
			var exitErr *gossh.ExitError
			if errors.As(err, &exitErr) {
				exitCode = exitErr.ExitStatus()
			} else {
				exitCode = 1
			}
		}
	}

	durationMs := time.Since(start).Milliseconds()
	status := "success"
	errStr := ""
	if runErr != nil || exitCode != 0 {
		status = "failed"
		if runErr != nil {
			errStr = runErr.Error()
		}
	}

	execRecord := &model.ScriptExecution{
		ScriptID:   sc.ID,
		ScriptName: sc.Name,
		ServerID:   srv.ID,
		ServerName: srv.Name,
		Channel:    channel,
		Args:       cleanArgs,
		ExitCode:   exitCode,
		Output:     output,
		Status:     status,
		Error:      errStr,
		DurationMs: durationMs,
	}
	if s.scriptRepo != nil {
		_ = s.scriptRepo.CreateExecution(execRecord)
	}
	return execRecord, 0, nil
}

// buildSafeShellSetArgs parses shell-like arguments (supporting single/double quotes and backslash escapes)
// and re-emits them as a single-quoted POSIX `set -- 'arg1' 'arg2'` line so metacharacters like
// `;`, `|`, `&`, `$(...)`, and backticks in arguments cannot execute arbitrary commands.
func buildSafeShellSetArgs(raw string) (string, error) {
	tokens, err := splitShellArgs(raw)
	if err != nil {
		return "", err
	}
	if len(tokens) == 0 {
		return "", nil
	}
	quoted := make([]string, len(tokens))
	for i, tok := range tokens {
		if isBareSafeShellToken(tok) {
			quoted[i] = tok
		} else {
			quoted[i] = "'" + strings.ReplaceAll(tok, "'", `'\''`) + "'"
		}
	}
	return "set -- " + strings.Join(quoted, " "), nil
}

func isBareSafeShellToken(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			continue
		}
		switch r {
		case '-', '_', '.', '/', '=', ':', '@', ',', '+':
			continue
		default:
			return false
		}
	}
	return true
}

func splitShellArgs(input string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inToken := false
	inSingle := false
	inDouble := false
	escaped := false

	for _, r := range input {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			inToken = true
			continue
		}
		if inSingle {
			if r == '\'' {
				inSingle = false
			} else {
				cur.WriteRune(r)
			}
			inToken = true
			continue
		}
		if inDouble {
			switch r {
			case '\\':
				escaped = true
			case '"':
				inDouble = false
			default:
				cur.WriteRune(r)
			}
			inToken = true
			continue
		}
		switch r {
		case '\\':
			escaped = true
			inToken = true
		case '\'':
			inSingle = true
			inToken = true
		case '"':
			inDouble = true
			inToken = true
		case ' ', '\t', '\r', '\n':
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if escaped {
		return nil, fmt.Errorf("脚本参数末尾存在未完成的转义符 \\")
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("脚本参数存在未闭合的引号")
	}
	if inToken {
		args = append(args, cur.String())
	}
	return args, nil
}

// handleScriptExecutions 处理 GET /api/v1/scripts/executions
func (s *Server) handleScriptExecutions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.scriptRepo == nil {
		s.writeError(w, http.StatusServiceUnavailable, "脚本库未初始化")
		return
	}

	serverID := strings.TrimSpace(r.URL.Query().Get("server_id"))
	scriptID := strings.TrimSpace(r.URL.Query().Get("script_id"))
	limit := 50
	if l := strings.TrimSpace(r.URL.Query().Get("limit")); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 {
			limit = n
		}
	}

	list, err := s.scriptRepo.ListExecutions(serverID, scriptID, limit)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, list)
}

// handleScriptSubscriptions 处理 GET/POST /api/v1/scripts/subscriptions
func (s *Server) handleScriptSubscriptions(w http.ResponseWriter, r *http.Request) {
	if s.scriptRepo == nil || s.scriptManager == nil {
		s.writeError(w, http.StatusServiceUnavailable, "脚本库未初始化")
		return
	}

	switch r.Method {
	case http.MethodGet:
		list, err := s.scriptRepo.ListSubscriptions()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, list)

	case http.MethodPost:
		var req struct {
			Name              string `json:"name"`
			URL               string `json:"url"`
			Enabled           *bool  `json:"enabled"`
			AutoUpdate        *bool  `json:"auto_update"`
			UpdateIntervalMin int    `json:"update_interval_min"`
			SyncNow           *bool  `json:"sync_now"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		req.URL = strings.TrimSpace(req.URL)
		if req.Name == "" {
			s.writeError(w, http.StatusBadRequest, "订阅名称不能为空")
			return
		}
		if req.URL == "" {
			s.writeError(w, http.StatusBadRequest, "订阅链接不能为空")
			return
		}
		enabled := true
		if req.Enabled != nil {
			enabled = *req.Enabled
		}
		autoUpdate := true
		if req.AutoUpdate != nil {
			autoUpdate = *req.AutoUpdate
		}
		interval := req.UpdateIntervalMin
		if interval <= 0 {
			interval = 360
		}

		sub := &model.ScriptSubscription{
			Name:              req.Name,
			URL:               req.URL,
			Enabled:           enabled,
			AutoUpdate:        autoUpdate,
			UpdateIntervalMin: interval,
		}
		if err := s.scriptRepo.CreateSubscription(sub); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}

		syncNow := true
		if req.SyncNow != nil {
			syncNow = *req.SyncNow
		}
		var syncErrMsg string
		if syncNow && sub.Enabled {
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			defer cancel()
			updated, _, syncErr := s.scriptManager.SyncSubscription(ctx, sub.ID)
			if updated != nil {
				sub = updated
			}
			if syncErr != nil {
				syncErrMsg = syncErr.Error()
			}
		}

		s.writeJSON(w, http.StatusCreated, map[string]any{
			"subscription": sub,
			"sync_error":   syncErrMsg,
		})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// handleScriptSubscriptionsSyncAll 处理 POST /api/v1/scripts/subscriptions/sync-all
func (s *Server) handleScriptSubscriptionsSyncAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if s.scriptManager == nil {
		s.writeError(w, http.StatusServiceUnavailable, "脚本库未初始化")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	synced, failed := s.scriptManager.SyncAllEnabled(ctx)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"synced": synced,
		"failed": failed,
	})
}

// handleScriptSubscriptionByID 分发 /api/v1/scripts/subscriptions/:id/*
func (s *Server) handleScriptSubscriptionByID(w http.ResponseWriter, r *http.Request) {
	if s.scriptRepo == nil || s.scriptManager == nil {
		s.writeError(w, http.StatusServiceUnavailable, "脚本库未初始化")
		return
	}

	trimmed := strings.TrimPrefix(r.URL.Path, "/api/v1/scripts/subscriptions/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		s.writeError(w, http.StatusBadRequest, "缺少订阅 ID")
		return
	}
	subID := parts[0]

	if len(parts) >= 2 && parts[1] == "sync" {
		if r.Method != http.MethodPost {
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		sub, count, err := s.scriptManager.SyncSubscription(ctx, subID)
		if err != nil {
			if sub != nil {
				s.writeJSON(w, http.StatusBadGateway, map[string]any{
					"error":        err.Error(),
					"subscription": sub,
				})
				return
			}
			s.writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"subscription": sub,
			"script_count": count,
		})
		return
	}

	switch r.Method {
	case http.MethodPut, http.MethodPatch:
		existing, err := s.scriptRepo.GetSubscriptionByID(subID)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if existing == nil {
			s.writeError(w, http.StatusNotFound, "脚本订阅不存在")
			return
		}

		var req struct {
			Name              *string `json:"name"`
			URL               *string `json:"url"`
			Enabled           *bool   `json:"enabled"`
			AutoUpdate        *bool   `json:"auto_update"`
			UpdateIntervalMin *int    `json:"update_interval_min"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析请求参数失败: "+err.Error())
			return
		}
		if req.Name != nil {
			name := strings.TrimSpace(*req.Name)
			if name == "" {
				s.writeError(w, http.StatusBadRequest, "订阅名称不能为空")
				return
			}
			existing.Name = name
		}
		if req.URL != nil {
			urlVal := strings.TrimSpace(*req.URL)
			if urlVal == "" {
				s.writeError(w, http.StatusBadRequest, "订阅链接不能为空")
				return
			}
			if urlVal != existing.URL {
				existing.URL = urlVal
				existing.LastETag = ""
			}
		}
		if req.Enabled != nil {
			existing.Enabled = *req.Enabled
		}
		if req.AutoUpdate != nil {
			existing.AutoUpdate = *req.AutoUpdate
		}
		if req.UpdateIntervalMin != nil && *req.UpdateIntervalMin > 0 {
			existing.UpdateIntervalMin = *req.UpdateIntervalMin
		}

		if err := s.scriptRepo.UpdateSubscription(existing); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, existing)

	case http.MethodDelete:
		deleteScripts := strings.EqualFold(r.URL.Query().Get("delete_scripts"), "true") || r.URL.Query().Get("delete_scripts") == "1"
		err := s.scriptRepo.DeleteSubscription(subID, deleteScripts)
		if errors.Is(err, sql.ErrNoRows) {
			s.writeError(w, http.StatusNotFound, "脚本订阅不存在")
			return
		}
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": subID})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}
