package server

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"qy-dash/internal/model"

	"github.com/gorilla/websocket"
)

// AgentHub manages persistent WebSocket control connections from qy-agent instances
// and routes multiplexed virtual terminal sessions and metrics over a single tunnel.
type AgentHub struct {
	mu     sync.RWMutex
	agents map[string]*AgentControlClient // clientID -> agentControlClient

	termMu        sync.RWMutex
	termSessions  map[uint32]*TerminalSession // sessionID -> TerminalSession
	nextSessionID uint32

	execMu      sync.Mutex
	execWaiters map[uint32]*execWaiter

	fetchMu      sync.Mutex
	fetchWaiters map[uint32]*fetchWaiter

	fileMu              sync.Mutex
	fileWaiters         map[uint32]*fileRPCWaiter
	fileStreams         map[uint32]*fileStreamSession
	fileClientTransfers map[string]int
	fileGlobalTransfers int

	tunnelMu            sync.Mutex
	tunnelStreams       map[uint32]*TunnelStreamConn
	tunnelClientCounts  map[string]int
}

type execWaiter struct {
	clientID  string
	ch        chan *ExecResult
	onChunk   func([]byte)
	mu        sync.Mutex
	buf       strings.Builder
	hasChunks bool
	truncated bool
}

type fetchWaiter struct {
	clientID string
	ch       chan *model.RemoteFetchResp
}

// ExecResult encapsulates the exit code and output of remote command execution
type ExecResult struct {
	ExitCode int
	Output   string
}

// AgentControlClient wraps the single physical WebSocket connection with an agent
type AgentControlClient struct {
	ClientID     string
	Conn         *websocket.Conn
	Capabilities map[string]bool
	SendMu       sync.Mutex
	writer       *model.PrioritizedTunnelWriter
}

// HasCapability reports whether the connected agent advertised capName on connect.
func (c *AgentControlClient) HasCapability(capName string) bool {
	if c == nil || len(c.Capabilities) == 0 {
		return false
	}
	return c.Capabilities[strings.ToLower(strings.TrimSpace(capName))]
}

// SendFrame thread-safely writes an encoded multiplexing binary frame to the agent
func (c *AgentControlClient) SendFrame(frameType byte, sessionID uint32, payload []byte) error {
	if c.writer != nil {
		return c.writer.SendFrame(frameType, sessionID, payload)
	}
	frame := model.EncodeFrame(frameType, sessionID, payload)
	c.SendMu.Lock()
	defer c.SendMu.Unlock()
	if c.Conn == nil {
		return model.ErrTunnelWriterClosed
	}
	_ = c.Conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return c.Conn.WriteMessage(websocket.BinaryMessage, frame)
}

// SendFrameCtx enqueues a multiplexing binary frame with caller cancellation support.
func (c *AgentControlClient) SendFrameCtx(ctx context.Context, frameType byte, sessionID uint32, payload []byte) error {
	if c.writer != nil {
		return c.writer.SendFrameCtx(ctx, frameType, sessionID, payload)
	}
	return c.SendFrame(frameType, sessionID, payload)
}

// SendPong thread-safely writes a WebSocket Pong control frame to the agent.
func (c *AgentControlClient) SendPong(appData []byte) error {
	if c.writer != nil {
		return c.writer.SendPong(appData)
	}
	c.SendMu.Lock()
	defer c.SendMu.Unlock()
	if c.Conn == nil {
		return model.ErrTunnelWriterClosed
	}
	_ = c.Conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return c.Conn.WriteMessage(websocket.PongMessage, appData)
}

// Close stops the writer goroutine and closes the underlying WebSocket connection.
func (c *AgentControlClient) Close() {
	if c == nil {
		return
	}
	if c.writer != nil {
		c.writer.Close()
		return
	}
	if c.Conn != nil {
		_ = c.Conn.Close()
	}
}

// TerminalSession represents an active virtual terminal session bridged to a browser
type TerminalSession struct {
	SessionID   uint32
	ClientID    string
	BrowserConn *websocket.Conn
	writeMu     sync.Mutex
	closed      bool
	closeMu     sync.Mutex
}

func (s *TerminalSession) WriteToBrowser(msgType int, data []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.BrowserConn != nil {
		_ = s.BrowserConn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	}
	return s.BrowserConn.WriteMessage(msgType, data)
}

func (s *TerminalSession) Close() {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if !s.closed {
		s.closed = true
		_ = s.BrowserConn.Close()
	}
}

func (s *TerminalSession) IsClosed() bool {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	return s.closed
}

func NewAgentHub() *AgentHub {
	return &AgentHub{
		agents:              make(map[string]*AgentControlClient),
		termSessions:        make(map[uint32]*TerminalSession),
		execWaiters:         make(map[uint32]*execWaiter),
		fetchWaiters:        make(map[uint32]*fetchWaiter),
		fileWaiters:         make(map[uint32]*fileRPCWaiter),
		fileStreams:         make(map[uint32]*fileStreamSession),
		fileClientTransfers: make(map[string]int),
		tunnelStreams:       make(map[uint32]*TunnelStreamConn),
		tunnelClientCounts:  make(map[string]int),
	}
}

// RegisterAgent registers an active agent control WebSocket
func (h *AgentHub) RegisterAgent(clientID string, conn *websocket.Conn) *AgentControlClient {
	return h.RegisterAgentWithCaps(clientID, conn, nil)
}

// RegisterAgentWithCaps registers an active agent control WebSocket along with negotiated capabilities.
func (h *AgentHub) RegisterAgentWithCaps(clientID string, conn *websocket.Conn, caps map[string]bool) *AgentControlClient {
	h.mu.Lock()
	old, hasOld := h.agents[clientID]
	if hasOld {
		fmt.Printf("[%s] ⚠️ [AgentHub] 客户端 %s 已存在活跃长连接，旧连接被新连接取代 (请检查被控端是否有多进程冲突)\n", time.Now().Format("15:04:05"), clientID)
		old.Close()
	}

	client := &AgentControlClient{
		ClientID:     clientID,
		Conn:         conn,
		Capabilities: caps,
		writer:       model.NewPrioritizedTunnelWriter(conn, 10*time.Second, nil),
	}
	h.agents[clientID] = client
	h.mu.Unlock()

	if hasOld {
		h.CloseAllAgentSessions(clientID, "Agent 连接被新连接取代")
	}
	return client
}

// UnregisterAgent removes an agent control connection if it matches
func (h *AgentHub) UnregisterAgent(clientID string, conn *websocket.Conn) {
	h.mu.Lock()
	cur, ok := h.agents[clientID]
	matched := ok && cur.Conn == conn
	if matched {
		delete(h.agents, clientID)
	}
	h.mu.Unlock()

	// Do not tear down sessions/waiters if a newer connection already replaced this one
	if !matched {
		return
	}
	cur.Close()

	// Terminate active terminal, file, and port-forward sessions tied to this disconnected agent
	go h.CloseAllAgentSessions(clientID, "目标主机 Agent 意外断开连接")

	// Notify any in-flight ExecScript calls waiting on this agent immediately
	h.execMu.Lock()
	for sid, w := range h.execWaiters {
		if w.clientID == clientID {
			select {
			case w.ch <- &ExecResult{ExitCode: -1, Output: "目标主机 Agent 处于离线状态或连接已断开"}:
			default:
			}
			delete(h.execWaiters, sid)
		}
	}
	h.execMu.Unlock()

	// Notify any in-flight FetchRemote calls waiting on this agent immediately
	h.fetchMu.Lock()
	for sid, w := range h.fetchWaiters {
		if w.clientID == clientID {
			select {
			case w.ch <- &model.RemoteFetchResp{Error: "目标主机 Agent 处于离线状态或连接已断开"}:
			default:
			}
			delete(h.fetchWaiters, sid)
		}
	}
	h.fetchMu.Unlock()
}

// GetAgent returns the active agent client if online
func (h *AgentHub) GetAgent(clientID string) *AgentControlClient {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.agents[clientID]
}

// IsAgentOnline checks if a given clientID has an active control channel
func (h *AgentHub) IsAgentOnline(clientID string) bool {
	return h.GetAgent(clientID) != nil
}

// allocateSessionID generates a cryptographically random non-zero 32-bit session ID
// unused across terminal, exec, and remote-fetch waiters.
func (h *AgentHub) allocateSessionID() uint32 {
	for i := 0; i < 16; i++ {
		var buf [4]byte
		var sid uint32
		if _, err := rand.Read(buf[:]); err == nil {
			sid = binary.BigEndian.Uint32(buf[:])
		} else {
			sid = atomic.AddUint32(&h.nextSessionID, 1)
		}
		if sid == 0 {
			continue
		}
		if !h.isSessionIDInUse(sid) {
			return sid
		}
	}
	for {
		sid := atomic.AddUint32(&h.nextSessionID, 1)
		if sid != 0 && !h.isSessionIDInUse(sid) {
			return sid
		}
	}
}

func (h *AgentHub) isSessionIDInUse(sid uint32) bool {
	h.termMu.RLock()
	_, inTerm := h.termSessions[sid]
	h.termMu.RUnlock()
	if inTerm {
		return true
	}
	h.execMu.Lock()
	_, inExec := h.execWaiters[sid]
	h.execMu.Unlock()
	if inExec {
		return true
	}
	h.fetchMu.Lock()
	_, inFetch := h.fetchWaiters[sid]
	h.fetchMu.Unlock()
	if inFetch {
		return true
	}
	h.fileMu.Lock()
	_, inFileWaiter := h.fileWaiters[sid]
	_, inFileStream := h.fileStreams[sid]
	h.fileMu.Unlock()
	if inFileWaiter || inFileStream {
		return true
	}
	h.tunnelMu.Lock()
	_, inTunnel := h.tunnelStreams[sid]
	h.tunnelMu.Unlock()
	return inTunnel
}

// CreateTerminalSession opens a new multiplexed terminal session on the existing Agent tunnel (0-RTT)
func (h *AgentHub) CreateTerminalSession(clientID string, browserConn *websocket.Conn, cols, rows int) (*TerminalSession, *AgentControlClient, error) {
	agent := h.GetAgent(clientID)
	if agent == nil {
		return nil, nil, fmt.Errorf("目标主机 Agent (ID: %s) 处于离线状态", clientID)
	}

	sessionID := h.allocateSessionID()

	sess := &TerminalSession{
		SessionID:   sessionID,
		ClientID:    clientID,
		BrowserConn: browserConn,
	}

	h.termMu.Lock()
	h.termSessions[sessionID] = sess
	h.termMu.Unlock()

	// Send FrameTermOpen with window size payload down the single existing WebSocket tunnel
	winPayload := model.EncodeWindowSize(cols, rows)
	if err := agent.SendFrame(model.FrameTermOpen, sessionID, winPayload); err != nil {
		h.termMu.Lock()
		delete(h.termSessions, sessionID)
		h.termMu.Unlock()
		return nil, nil, fmt.Errorf("向 Agent 下发开辟虚拟终端指令失败: %w", err)
	}

	return sess, agent, nil
}

// GetTerminalSession looks up a session by its 32-bit ID
func (h *AgentHub) GetTerminalSession(sessionID uint32) *TerminalSession {
	h.termMu.RLock()
	defer h.termMu.RUnlock()
	return h.termSessions[sessionID]
}

// GetTerminalSessionForClient looks up a session by ID only if it belongs to clientID.
func (h *AgentHub) GetTerminalSessionForClient(clientID string, sessionID uint32) *TerminalSession {
	if clientID == "" {
		return nil
	}
	h.termMu.RLock()
	defer h.termMu.RUnlock()
	sess := h.termSessions[sessionID]
	if sess == nil || sess.ClientID != clientID {
		return nil
	}
	return sess
}

// CloseTerminalSession removes the session and notifies the agent
func (h *AgentHub) CloseTerminalSession(sessionID uint32) {
	h.termMu.Lock()
	sess, ok := h.termSessions[sessionID]
	if ok {
		delete(h.termSessions, sessionID)
	}
	h.termMu.Unlock()

	if !ok || sess == nil {
		return
	}

	sess.Close()

	// Notify agent that terminal session has closed
	if agent := h.GetAgent(sess.ClientID); agent != nil {
		_ = agent.SendFrame(model.FrameTermClose, sessionID, nil)
	}
}

// CloseAllAgentSessions terminates all open terminal sessions for a given client ID
func (h *AgentHub) CloseAllAgentSessions(clientID string, reason string) {
	h.termMu.Lock()
	var toClose []*TerminalSession
	for sid, sess := range h.termSessions {
		if sess.ClientID == clientID {
			toClose = append(toClose, sess)
			delete(h.termSessions, sid)
		}
	}
	h.termMu.Unlock()

	for _, sess := range toClose {
		if !sess.IsClosed() {
			_ = sess.WriteToBrowser(websocket.TextMessage, []byte("\r\n\033[1;31m✖ ["+reason+"]\033[0m\r\n"))
			sess.Close()
		}
	}

	h.closeAgentFileAndTunnelSessions(clientID, reason)
}

// ExecScript executes a bash script on the remote agent through the multiplexed WebSocket tunnel
func (h *AgentHub) ExecScript(ctx context.Context, clientID string, script string) (string, error) {
	res, err := h.ExecScriptFull(ctx, clientID, script)
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return res.Output, fmt.Errorf("执行失败 (退出码 %d): %s", res.ExitCode, res.Output)
	}
	return res.Output, nil
}

// ExecScriptFull executes a script on the remote agent and returns the complete ExecResult (ExitCode and Output)
func (h *AgentHub) ExecScriptFull(ctx context.Context, clientID string, script string) (*ExecResult, error) {
	return h.ExecScriptStream(ctx, clientID, script, nil)
}

// ExecScriptStream executes a script on the remote agent and streams output chunks via onChunk as they arrive.
func (h *AgentHub) ExecScriptStream(ctx context.Context, clientID string, script string, onChunk func([]byte)) (*ExecResult, error) {
	agent := h.GetAgent(clientID)
	if agent == nil {
		return nil, fmt.Errorf("目标主机 Agent (ID: %s) 处于离线状态", clientID)
	}

	sessionID := h.allocateSessionID()

	w := &execWaiter{
		clientID: clientID,
		ch:       make(chan *ExecResult, 1),
		onChunk:  onChunk,
	}
	h.execMu.Lock()
	h.execWaiters[sessionID] = w
	h.execMu.Unlock()

	defer func() {
		h.execMu.Lock()
		delete(h.execWaiters, sessionID)
		h.execMu.Unlock()
	}()

	if err := agent.SendFrame(model.FrameExecCmd, sessionID, []byte(script)); err != nil {
		return nil, fmt.Errorf("向 Agent 下发执行指令失败: %w", err)
	}

	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("执行超时或取消: %w", ctx.Err())
	case res := <-w.ch:
		return res, nil
	}
}

// DispatchExecOutput forwards a streaming output chunk from agent to the waiting caller.
func (h *AgentHub) DispatchExecOutput(sessionID uint32, chunk []byte) {
	h.dispatchExecOutput("", sessionID, chunk)
}

// DispatchExecOutputForClient forwards a streaming output chunk only if sessionID belongs to clientID.
func (h *AgentHub) DispatchExecOutputForClient(clientID string, sessionID uint32, chunk []byte) {
	if clientID == "" {
		return
	}
	h.dispatchExecOutput(clientID, sessionID, chunk)
}

const maxExecOutputBytes = 2 << 20

func (h *AgentHub) dispatchExecOutput(clientID string, sessionID uint32, chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	h.execMu.Lock()
	w, ok := h.execWaiters[sessionID]
	h.execMu.Unlock()
	if !ok || w == nil {
		return
	}
	if clientID != "" && w.clientID != clientID {
		return
	}

	copied := append([]byte(nil), chunk...)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hasChunks = true
	if !w.truncated {
		if w.buf.Len() < maxExecOutputBytes {
			rem := maxExecOutputBytes - w.buf.Len()
			if len(copied) <= rem {
				w.buf.Write(copied)
			} else {
				w.buf.Write(copied[:rem])
				w.buf.WriteString("\n[output truncated at 2MB limit]")
				w.truncated = true
			}
		} else {
			w.buf.WriteString("\n[output truncated at 2MB limit]")
			w.truncated = true
		}
	}
	if w.onChunk != nil {
		w.onChunk(copied)
	}
}

// DispatchExecResult dispatches the command execution response from agent to the waiting caller
func (h *AgentHub) DispatchExecResult(sessionID uint32, exitCode int, output string) {
	h.dispatchExecResult("", sessionID, exitCode, output)
}

// DispatchExecResultForClient dispatches the command execution response only if sessionID belongs to clientID.
func (h *AgentHub) DispatchExecResultForClient(clientID string, sessionID uint32, exitCode int, output string) {
	if clientID == "" {
		return
	}
	h.dispatchExecResult(clientID, sessionID, exitCode, output)
}

func (h *AgentHub) dispatchExecResult(clientID string, sessionID uint32, exitCode int, output string) {
	h.execMu.Lock()
	w, ok := h.execWaiters[sessionID]
	h.execMu.Unlock()

	if !ok || w == nil {
		return
	}
	if clientID != "" && w.clientID != clientID {
		return
	}

	w.mu.Lock()
	finalOutput := output
	if w.hasChunks {
		if output != "" && w.buf.Len() == 0 {
			w.buf.WriteString(output)
		}
		finalOutput = w.buf.String()
	} else if output != "" && w.onChunk != nil {
		// Fallback for older agents that only send output in FrameExecResp
		w.onChunk([]byte(output))
	}
	w.mu.Unlock()

	select {
	case w.ch <- &ExecResult{ExitCode: exitCode, Output: finalOutput}:
	default:
	}
}

// FetchRemote dispatches an HTTP fetch request to a remote agent and waits for the response
func (h *AgentHub) FetchRemote(ctx context.Context, clientID string, req *model.RemoteFetchReq) (*model.RemoteFetchResp, error) {
	agent := h.GetAgent(clientID)
	if agent == nil {
		return nil, fmt.Errorf("目标主机 Agent (ID: %s) 处于离线状态", clientID)
	}

	sessionID := h.allocateSessionID()

	w := &fetchWaiter{
		clientID: clientID,
		ch:       make(chan *model.RemoteFetchResp, 1),
	}
	h.fetchMu.Lock()
	h.fetchWaiters[sessionID] = w
	h.fetchMu.Unlock()

	defer func() {
		h.fetchMu.Lock()
		delete(h.fetchWaiters, sessionID)
		h.fetchMu.Unlock()
	}()

	payload, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("序列化代拉请求失败: %w", err)
	}

	if err := agent.SendFrame(model.FrameFetchReq, sessionID, payload); err != nil {
		return nil, fmt.Errorf("向 Agent 下发代拉指令失败: %w", err)
	}

	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("Agent 代拉超时或取消: %w", ctx.Err())
	case res := <-w.ch:
		if res.Error != "" {
			return nil, errors.New(res.Error)
		}
		return res, nil
	}
}

// DispatchFetchResult dispatches the remote fetch response from agent to the waiting caller
func (h *AgentHub) DispatchFetchResult(sessionID uint32, payload []byte) {
	h.dispatchFetchResult("", sessionID, payload)
}

// DispatchFetchResultForClient dispatches the remote fetch response only if sessionID belongs to clientID.
func (h *AgentHub) DispatchFetchResultForClient(clientID string, sessionID uint32, payload []byte) {
	if clientID == "" {
		return
	}
	h.dispatchFetchResult(clientID, sessionID, payload)
}

func (h *AgentHub) dispatchFetchResult(clientID string, sessionID uint32, payload []byte) {
	h.fetchMu.Lock()
	w, ok := h.fetchWaiters[sessionID]
	h.fetchMu.Unlock()

	if !ok || w == nil {
		return
	}
	if clientID != "" && w.clientID != clientID {
		return
	}

	var resp model.RemoteFetchResp
	if err := json.Unmarshal(payload, &resp); err != nil {
		resp = model.RemoteFetchResp{Error: fmt.Sprintf("反序列化代拉响应失败: %v", err)}
	}

	select {
	case w.ch <- &resp:
	default:
	}
}
