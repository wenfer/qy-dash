package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"qy-dash/internal/model"
)

const (
	maxFileTransfersPerClient = 2
	maxFileTransfersGlobal    = 16
	fileInitialCredits        = 16 // 16 * 32 KiB = 512 KiB
	fileChunkAckBatch         = 4
	maxTunnelStreamsPerClient = 32
)

var (
	errAgentOffline        = errors.New("目标主机 Agent 处于离线状态")
	errFileClientBusy      = errors.New("当前节点并发文件传输数已达上限 (最多 2 个)")
	errFileGlobalBusy      = errors.New("面板全局并发文件传输数已达上限，请稍后再试")
	errTunnelClientLimited = errors.New("当前节点并发端口映射连接数已达上限")
)

type fileRPCWaiter struct {
	clientID string
	respType byte
	ch       chan []byte
}

type fileStreamSession struct {
	sessionID uint32
	clientID  string
	op        string

	openCh  chan *model.FileOpenAck
	closeCh chan *model.FileCloseMsg

	dataCh   chan []byte // used for download (Agent -> Server chunks)
	eofMu    sync.Mutex
	hasEOF   bool
	eofBytes uint64

	credits   *model.CreditWindow // used for upload (Server -> Agent chunks)
	closed    chan struct{}
	closeOnce sync.Once
	closeErr  error
}

func (s *fileStreamSession) closeLocal(err error) {
	s.closeOnce.Do(func() {
		if err == nil {
			err = io.EOF
		}
		s.closeErr = err
		close(s.closed)
		if s.credits != nil {
			s.credits.Close(err)
		}
	})
}

// FileRPC dispatches a single request/response file control frame (list or stat) and waits for reply.
func (h *AgentHub) FileRPC(ctx context.Context, clientID string, reqType, respType byte, payload []byte) ([]byte, error) {
	agent := h.GetAgent(clientID)
	if agent == nil {
		return nil, errAgentOffline
	}

	sid := h.allocateSessionID()
	w := &fileRPCWaiter{
		clientID: clientID,
		respType: respType,
		ch:       make(chan []byte, 1),
	}

	h.fileMu.Lock()
	if h.fileWaiters == nil {
		h.fileWaiters = make(map[uint32]*fileRPCWaiter)
	}
	h.fileWaiters[sid] = w
	h.fileMu.Unlock()

	defer func() {
		h.fileMu.Lock()
		delete(h.fileWaiters, sid)
		h.fileMu.Unlock()
	}()

	if err := agent.SendFrameCtx(ctx, reqType, sid, payload); err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case resp := <-w.ch:
		return resp, nil
	}
}

// DispatchFileRPCForClient delivers a file list/stat response only if sessionID belongs to clientID.
func (h *AgentHub) DispatchFileRPCForClient(clientID string, sessionID uint32, frameType byte, payload []byte) {
	if clientID == "" {
		return
	}
	h.fileMu.Lock()
	w, ok := h.fileWaiters[sessionID]
	h.fileMu.Unlock()
	if !ok || w == nil || w.clientID != clientID || w.respType != frameType {
		return
	}
	copied := append([]byte(nil), payload...)
	select {
	case w.ch <- copied:
	default:
	}
}

// OpenFileStream reserves concurrency slots, registers a file stream session, and waits for FrameFileOpenAck.
func (h *AgentHub) OpenFileStream(ctx context.Context, clientID string, req model.FileOpenReq) (*fileStreamSession, *AgentControlClient, *model.FileOpenAck, error) {
	agent := h.GetAgent(clientID)
	if agent == nil {
		return nil, nil, nil, errAgentOffline
	}

	reqBytes, err := json.Marshal(req)
	if err != nil {
		return nil, nil, nil, err
	}

	sid := h.allocateSessionID()
	sess := &fileStreamSession{
		sessionID: sid,
		clientID:  clientID,
		op:        req.Op,
		openCh:    make(chan *model.FileOpenAck, 1),
		closeCh:   make(chan *model.FileCloseMsg, 1),
		closed:    make(chan struct{}),
	}
	if req.Op == "download" {
		sess.dataCh = make(chan []byte, fileInitialCredits+4)
	} else {
		sess.credits = model.NewCreditWindow(fileInitialCredits)
	}

	h.fileMu.Lock()
	if h.fileStreams == nil {
		h.fileStreams = make(map[uint32]*fileStreamSession)
	}
	if h.fileClientTransfers == nil {
		h.fileClientTransfers = make(map[string]int)
	}
	if h.fileClientTransfers[clientID] >= maxFileTransfersPerClient {
		h.fileMu.Unlock()
		return nil, nil, nil, errFileClientBusy
	}
	if h.fileGlobalTransfers >= maxFileTransfersGlobal {
		h.fileMu.Unlock()
		return nil, nil, nil, errFileGlobalBusy
	}
	h.fileClientTransfers[clientID]++
	h.fileGlobalTransfers++
	h.fileStreams[sid] = sess
	h.fileMu.Unlock()

	cleanupOnFail := func() {
		h.CloseFileStream(sid, false, "")
	}

	if err := agent.SendFrameCtx(ctx, model.FrameFileOpen, sid, reqBytes); err != nil {
		cleanupOnFail()
		return nil, nil, nil, err
	}

	openCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	select {
	case <-openCtx.Done():
		h.CloseFileStream(sid, true, "open timeout or canceled")
		return nil, nil, nil, fmt.Errorf("打开远程文件传输超时或取消: %w", openCtx.Err())
	case <-sess.closed:
		cleanupOnFail()
		return nil, nil, nil, sess.closeErr
	case ack := <-sess.openCh:
		if ack == nil {
			cleanupOnFail()
			return nil, nil, nil, errors.New("空文件传输应答")
		}
		if !ack.OK {
			cleanupOnFail()
			return nil, nil, ack, nil
		}
		return sess, agent, ack, nil
	}
}

// CloseFileStream releases the concurrency slot, tears down the stream, and optionally notifies the agent.
func (h *AgentHub) CloseFileStream(sessionID uint32, notifyAgent bool, reason string) {
	h.fileMu.Lock()
	sess, ok := h.fileStreams[sessionID]
	if ok {
		delete(h.fileStreams, sessionID)
		if h.fileClientTransfers[sess.clientID] > 0 {
			h.fileClientTransfers[sess.clientID]--
			if h.fileClientTransfers[sess.clientID] == 0 {
				delete(h.fileClientTransfers, sess.clientID)
			}
		}
		if h.fileGlobalTransfers > 0 {
			h.fileGlobalTransfers--
		}
	}
	h.fileMu.Unlock()

	if !ok || sess == nil {
		return
	}

	sess.closeLocal(errors.New(reason))

	if notifyAgent {
		if agent := h.GetAgent(sess.clientID); agent != nil {
			msgBytes, _ := json.Marshal(model.FileCloseMsg{
				OK:      false,
				ErrCode: "canceled",
				Error:   reason,
			})
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = agent.SendFrameCtx(ctx, model.FrameFileClose, sessionID, msgBytes)
			cancel()
		}
	}
}

// DispatchFileStreamForClient routes incoming 0x75-0x79 frames only if sessionID belongs to clientID.
func (h *AgentHub) DispatchFileStreamForClient(clientID string, sessionID uint32, frameType byte, payload []byte) {
	if clientID == "" {
		return
	}
	h.fileMu.Lock()
	sess := h.fileStreams[sessionID]
	h.fileMu.Unlock()
	if sess == nil || sess.clientID != clientID {
		return
	}

	switch frameType {
	case model.FrameFileOpenAck:
		var ack model.FileOpenAck
		if err := json.Unmarshal(payload, &ack); err != nil {
			ack = model.FileOpenAck{OK: false, ErrCode: "bad_ack", Error: err.Error()}
		}
		select {
		case sess.openCh <- &ack:
		default:
		}

	case model.FrameFileData:
		if sess.dataCh == nil {
			return
		}
		copied := append([]byte(nil), payload...)
		select {
		case <-sess.closed:
			return
		case sess.dataCh <- copied:
		default:
			// Peer violated credit window -> abort stream immediately without blocking WS reader
			h.CloseFileStream(sessionID, true, "flow_overflow")
		}

	case model.FrameFileAck:
		if credits, ok := model.DecodeUint32(payload); ok && sess.credits != nil {
			sess.credits.Add(int64(credits))
		}

	case model.FrameFileEOF:
		if total, ok := model.DecodeUint64(payload); ok {
			sess.eofMu.Lock()
			sess.hasEOF = true
			sess.eofBytes = total
			sess.eofMu.Unlock()
		}

	case model.FrameFileClose:
		var msg model.FileCloseMsg
		if err := json.Unmarshal(payload, &msg); err != nil {
			msg = model.FileCloseMsg{OK: false, ErrCode: "bad_close", Error: err.Error()}
		}
		select {
		case sess.closeCh <- &msg:
		default:
		}
		if !msg.OK {
			errMsg := msg.Error
			if errMsg == "" {
				errMsg = "传输被对端中止"
			}
			sess.closeLocal(errors.New(errMsg))
		}
	}
}

// OpenTunnelStream dials 127.0.0.1:<port> through the agent's multiplexed tunnel and returns a *TunnelStreamConn.
func (h *AgentHub) OpenTunnelStream(ctx context.Context, clientID string, port uint16, maxLifetime time.Duration) (*TunnelStreamConn, error) {
	agent := h.GetAgent(clientID)
	if agent == nil {
		return nil, errAgentOffline
	}
	if !agent.HasCapability(model.AgentCapTunnel) {
		return nil, errors.New("当前节点探针版本不支持端口映射")
	}

	sid := h.allocateSessionID()
	st := newTunnelStreamConn(h, agent, clientID, sid, maxLifetime)

	h.tunnelMu.Lock()
	if h.tunnelStreams == nil {
		h.tunnelStreams = make(map[uint32]*TunnelStreamConn)
	}
	if h.tunnelClientCounts == nil {
		h.tunnelClientCounts = make(map[string]int)
	}
	if h.tunnelClientCounts[clientID] >= maxTunnelStreamsPerClient {
		h.tunnelMu.Unlock()
		return nil, errTunnelClientLimited
	}
	h.tunnelClientCounts[clientID]++
	h.tunnelStreams[sid] = st
	h.tunnelMu.Unlock()

	if err := agent.SendFrameCtx(ctx, model.FrameTunnelOpen, sid, model.EncodeTunnelOpen(port, 0)); err != nil {
		h.removeTunnelStream(sid, st)
		st.closeLocal(err)
		return nil, err
	}

	ackCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	select {
	case <-ackCtx.Done():
		h.removeTunnelStream(sid, st)
		st.sendCloseFrame(model.TunnelCloseError, "open timeout or canceled")
		st.closeLocal(ackCtx.Err())
		return nil, ackCtx.Err()
	case <-st.closed:
		h.removeTunnelStream(sid, st)
		return nil, st.getCloseErr()
	case ack := <-st.openAckCh:
		if ack.status != model.TunnelStatusOK {
			err := model.TunnelStatusError(ack.status, ack.msg)
			h.removeTunnelStream(sid, st)
			st.closeLocal(err)
			return nil, err
		}
		st.startTimers()
		return st, nil
	}
}

func (h *AgentHub) removeTunnelStream(sessionID uint32, target *TunnelStreamConn) {
	h.tunnelMu.Lock()
	st, ok := h.tunnelStreams[sessionID]
	if ok && (target == nil || st == target) {
		delete(h.tunnelStreams, sessionID)
		if h.tunnelClientCounts[st.ClientID] > 0 {
			h.tunnelClientCounts[st.ClientID]--
			if h.tunnelClientCounts[st.ClientID] == 0 {
				delete(h.tunnelClientCounts, st.ClientID)
			}
		}
	}
	h.tunnelMu.Unlock()
}

// DispatchTunnelFrameForClient routes inbound 0x81-0x85 frames only if sessionID belongs to clientID.
func (h *AgentHub) DispatchTunnelFrameForClient(clientID string, sessionID uint32, frameType byte, payload []byte) {
	if clientID == "" {
		return
	}
	h.tunnelMu.Lock()
	st := h.tunnelStreams[sessionID]
	h.tunnelMu.Unlock()
	if st == nil || st.ClientID != clientID {
		return
	}

	switch frameType {
	case model.FrameTunnelOpenAck:
		status, msg, ok := model.DecodeTunnelStatusMsg(payload)
		if !ok {
			status = model.TunnelStatusRefused
			msg = "malformed open ack"
		}
		select {
		case st.openAckCh <- tunnelOpenAck{status: status, msg: msg}:
		default:
		}

	case model.FrameTunnelData:
		st.handleRemoteData(payload)

	case model.FrameTunnelWindow:
		if addBytes, ok := model.DecodeUint32(payload); ok {
			st.handleRemoteWindow(addBytes)
		}

	case model.FrameTunnelCloseWrite:
		st.handleRemoteCloseWrite()

	case model.FrameTunnelClose:
		reason, msg, _ := model.DecodeTunnelStatusMsg(payload)
		h.removeTunnelStream(sessionID, st)
		err := io.EOF
		if reason != model.TunnelCloseNormal && msg != "" {
			err = errors.New(msg)
		}
		st.closeLocal(err)
	}
}

func (h *AgentHub) closeAgentFileAndTunnelSessions(clientID string, reason string) {
	// Wake pending file list/stat waiters
	h.fileMu.Lock()
	for sid, w := range h.fileWaiters {
		if w.clientID == clientID {
			errPayload, _ := json.Marshal(model.FileListResp{Error: reason, ErrCode: "agent_offline"})
			select {
			case w.ch <- errPayload:
			default:
			}
			delete(h.fileWaiters, sid)
		}
	}
	var fileSessions []*fileStreamSession
	for sid, sess := range h.fileStreams {
		if sess.clientID == clientID {
			fileSessions = append(fileSessions, sess)
			delete(h.fileStreams, sid)
		}
	}
	delete(h.fileClientTransfers, clientID)
	if h.fileGlobalTransfers >= len(fileSessions) {
		h.fileGlobalTransfers -= len(fileSessions)
	} else {
		h.fileGlobalTransfers = 0
	}
	h.fileMu.Unlock()

	offlineErr := errors.New(reason)
	for _, sess := range fileSessions {
		sess.closeLocal(offlineErr)
	}

	// Terminate all active port-forward tunnel streams
	h.tunnelMu.Lock()
	var streams []*TunnelStreamConn
	for sid, st := range h.tunnelStreams {
		if st.ClientID == clientID {
			streams = append(streams, st)
			delete(h.tunnelStreams, sid)
		}
	}
	delete(h.tunnelClientCounts, clientID)
	h.tunnelMu.Unlock()

	for _, st := range streams {
		st.closeLocal(offlineErr)
	}
}
