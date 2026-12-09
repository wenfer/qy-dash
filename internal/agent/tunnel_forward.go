package agent

import (
	"context"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	"qy-dash/internal/model"
)

const (
	agentMaxTunnelStreams        = 32
	tunnelInitialWindowBytes     = 256 * 1024 // 256 KiB
	tunnelWindowRefillThreshold  = 128 * 1024 // 128 KiB
	tunnelDialTimeout            = 5 * time.Second
	tunnelStreamIdleTimeout      = 5 * time.Minute
	tunnelWriteChannelDepth      = 32
)

type tunnelFrameSender func(ctx context.Context, frameType byte, sessionID uint32, payload []byte) error

type agentTunnelStream struct {
	sessionID uint32
	conn      *net.TCPConn
	credits   *model.CreditWindow
	writeCh   chan []byte // nil items or closeWrite sentinel handled via closeWrite flag
	closeWrCh chan struct{}
	closed    chan struct{}
	closeOnce sync.Once

	pendingWindowMu sync.Mutex
	consumedBytes   uint32
	lastActivityMu  sync.Mutex
	lastActivity    time.Time

	eofMu          sync.Mutex
	localReadEOF   bool
	remoteCloseWr  bool
}

type agentTunnelManager struct {
	send    tunnelFrameSender
	mu      sync.Mutex
	streams map[uint32]*agentTunnelStream
}

func newAgentTunnelManager(send tunnelFrameSender) *agentTunnelManager {
	return &agentTunnelManager{
		send:    send,
		streams: make(map[uint32]*agentTunnelStream),
	}
}

func (m *agentTunnelManager) HandleFrame(frameType byte, sessionID uint32, payload []byte) {
	switch frameType {
	case model.FrameTunnelOpen:
		cp := append([]byte(nil), payload...)
		go m.handleOpen(sessionID, cp)

	case model.FrameTunnelData:
		cp := append([]byte(nil), payload...)
		m.mu.Lock()
		st := m.streams[sessionID]
		m.mu.Unlock()
		if st == nil {
			return
		}
		st.touch()
		select {
		case st.writeCh <- cp:
		case <-st.closed:
		default:
			m.closeStream(sessionID, true, model.TunnelCloseError, "tunnel rx overflow")
		}

	case model.FrameTunnelWindow:
		if addBytes, ok := model.DecodeUint32(payload); ok {
			m.mu.Lock()
			st := m.streams[sessionID]
			m.mu.Unlock()
			if st != nil {
				st.touch()
				st.credits.Add(int64(addBytes))
			}
		}

	case model.FrameTunnelCloseWrite:
		m.mu.Lock()
		st := m.streams[sessionID]
		m.mu.Unlock()
		if st != nil {
			st.triggerCloseWrite()
		}

	case model.FrameTunnelClose:
		m.closeStream(sessionID, false, 0, "")
	}
}

func (m *agentTunnelManager) CloseAll() {
	m.mu.Lock()
	list := make([]*agentTunnelStream, 0, len(m.streams))
	for sid, st := range m.streams {
		list = append(list, st)
		delete(m.streams, sid)
	}
	m.mu.Unlock()

	for _, st := range list {
		st.closeLocal()
	}
}

func (m *agentTunnelManager) sendAck(sessionID uint32, status byte, msg string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = m.send(ctx, model.FrameTunnelOpenAck, sessionID, model.EncodeTunnelStatusMsg(status, msg))
}

func (m *agentTunnelManager) sendClose(sessionID uint32, reason byte, msg string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = m.send(ctx, model.FrameTunnelClose, sessionID, model.EncodeTunnelStatusMsg(reason, msg))
}

func (m *agentTunnelManager) handleOpen(sessionID uint32, payload []byte) {
	port, _, ok := model.DecodeTunnelOpen(payload)
	if !ok || port == 0 {
		m.sendAck(sessionID, model.TunnelStatusInvalidPort, "无效端口号")
		return
	}

	m.mu.Lock()
	if len(m.streams) >= agentMaxTunnelStreams {
		m.mu.Unlock()
		m.sendAck(sessionID, model.TunnelStatusStreamLimit, "节点活跃映射连接数已达上限")
		return
	}
	m.mu.Unlock()

	// Strict loopback-only dial (never accept arbitrary hosts, blocking SSRF / metadata access)
	rawConn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))), tunnelDialTimeout)
	if err != nil {
		status := model.TunnelStatusRefused
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			status = model.TunnelStatusTimeout
		}
		m.sendAck(sessionID, status, err.Error())
		return
	}

	tcpConn, ok := rawConn.(*net.TCPConn)
	if !ok {
		_ = rawConn.Close()
		m.sendAck(sessionID, model.TunnelStatusRefused, "unexpected non-TCP socket")
		return
	}

	st := &agentTunnelStream{
		sessionID:    sessionID,
		conn:         tcpConn,
		credits:      model.NewCreditWindow(tunnelInitialWindowBytes),
		writeCh:      make(chan []byte, tunnelWriteChannelDepth),
		closeWrCh:    make(chan struct{}),
		closed:       make(chan struct{}),
		lastActivity: time.Now(),
	}

	m.mu.Lock()
	if len(m.streams) >= agentMaxTunnelStreams {
		m.mu.Unlock()
		_ = tcpConn.Close()
		m.sendAck(sessionID, model.TunnelStatusStreamLimit, "节点活跃映射连接数已达上限")
		return
	}
	m.streams[sessionID] = st
	m.mu.Unlock()

	m.sendAck(sessionID, model.TunnelStatusOK, "")

	go m.pumpLocalToWS(st)
	go m.pumpWSToLocal(st)
	go m.watchIdle(st)
}

func (m *agentTunnelManager) watchIdle(st *agentTunnelStream) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-st.closed:
			return
		case <-ticker.C:
			st.lastActivityMu.Lock()
			idle := time.Since(st.lastActivity)
			st.lastActivityMu.Unlock()
			if idle >= tunnelStreamIdleTimeout {
				m.closeStream(st.sessionID, true, model.TunnelCloseIdleTimeout, "idle timeout")
				return
			}
		}
	}
}

func (m *agentTunnelManager) pumpLocalToWS(st *agentTunnelStream) {
	buf := make([]byte, model.TunnelDataChunkSize)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-st.closed
		cancel()
	}()
	defer cancel()

	for {
		n, err := st.conn.Read(buf)
		if n > 0 {
			st.touch()
			offset := 0
			for offset < n {
				// Wait for outbound window credits in bounded chunks
				want := int64(n - offset)
				granted, cErr := m.consumeStreamCredit(ctx, st, want)
				if cErr != nil {
					m.closeStream(st.sessionID, true, model.TunnelCloseError, cErr.Error())
					return
				}
				chunk := make([]byte, granted)
				copy(chunk, buf[offset:offset+int(granted)])
				if sErr := m.send(ctx, model.FrameTunnelData, st.sessionID, chunk); sErr != nil {
					m.closeStream(st.sessionID, false, 0, "")
					return
				}
				offset += int(granted)
			}
		}
		if err != nil {
			if err == io.EOF {
				ctxEnd, cancelEnd := context.WithTimeout(context.Background(), 5*time.Second)
				_ = m.send(ctxEnd, model.FrameTunnelCloseWrite, st.sessionID, nil)
				cancelEnd()
				if st.markLocalReadEOF() {
					m.closeStream(st.sessionID, true, model.TunnelCloseNormal, "")
				}
				return
			}
			m.closeStream(st.sessionID, true, model.TunnelCloseError, err.Error())
			return
		}
	}
}

func (m *agentTunnelManager) consumeStreamCredit(ctx context.Context, st *agentTunnelStream, want int64) (int64, error) {
	for {
		granted, err := st.credits.TryConsumeUpTo(want)
		if err != nil {
			return 0, err
		}
		if granted > 0 {
			return granted, nil
		}
		select {
		case <-st.credits.WaitNotify():
		case <-st.closed:
			return 0, context.Canceled
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
}

func (m *agentTunnelManager) pumpWSToLocal(st *agentTunnelStream) {
	closeWrSent := false
	for {
		select {
		case <-st.closed:
			return
		case data := <-st.writeCh:
			if err := writeAllTCP(st.conn, data); err != nil {
				m.closeStream(st.sessionID, true, model.TunnelCloseError, err.Error())
				return
			}
			st.touch()
			st.accountConsumed(len(data), m.send)
		case <-st.closeWrCh:
			// Drain any queued writes before calling CloseWrite
			for {
				select {
				case data := <-st.writeCh:
					if err := writeAllTCP(st.conn, data); err != nil {
						m.closeStream(st.sessionID, true, model.TunnelCloseError, err.Error())
						return
					}
					st.accountConsumed(len(data), m.send)
				default:
					if !closeWrSent {
						closeWrSent = true
						_ = st.conn.CloseWrite()
						if st.markRemoteCloseWrite() {
							m.closeStream(st.sessionID, true, model.TunnelCloseNormal, "")
							return
						}
					}
					goto waitClosedOnly
				}
			}
		}
	}

waitClosedOnly:
	<-st.closed
}

func writeAllTCP(conn net.Conn, data []byte) error {
	for len(data) > 0 {
		n, err := conn.Write(data)
		if err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

func (st *agentTunnelStream) accountConsumed(n int, send tunnelFrameSender) {
	if n <= 0 {
		return
	}
	st.pendingWindowMu.Lock()
	st.consumedBytes += uint32(n)
	var refill uint32
	if st.consumedBytes >= tunnelWindowRefillThreshold {
		refill = st.consumedBytes
		st.consumedBytes = 0
	}
	st.pendingWindowMu.Unlock()

	if refill > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = send(ctx, model.FrameTunnelWindow, st.sessionID, model.EncodeUint32(refill))
		cancel()
	}
}

func (st *agentTunnelStream) touch() {
	st.lastActivityMu.Lock()
	st.lastActivity = time.Now()
	st.lastActivityMu.Unlock()
}

func (st *agentTunnelStream) markLocalReadEOF() bool {
	st.eofMu.Lock()
	defer st.eofMu.Unlock()
	st.localReadEOF = true
	return st.localReadEOF && st.remoteCloseWr
}

func (st *agentTunnelStream) markRemoteCloseWrite() bool {
	st.eofMu.Lock()
	defer st.eofMu.Unlock()
	st.remoteCloseWr = true
	return st.localReadEOF && st.remoteCloseWr
}

func (st *agentTunnelStream) triggerCloseWrite() {
	select {
	case <-st.closeWrCh:
	default:
		close(st.closeWrCh)
	}
}

func (st *agentTunnelStream) closeLocal() {
	st.closeOnce.Do(func() {
		close(st.closed)
		st.credits.Close(model.ErrTunnelWriterClosed)
		if st.conn != nil {
			_ = st.conn.Close()
		}
	})
}

func (m *agentTunnelManager) closeStream(sessionID uint32, notify bool, reason byte, msg string) {
	m.mu.Lock()
	st, ok := m.streams[sessionID]
	if ok {
		delete(m.streams, sessionID)
	}
	m.mu.Unlock()

	if ok && st != nil {
		st.closeLocal()
	}
	if notify {
		m.sendClose(sessionID, reason, msg)
	}
}
