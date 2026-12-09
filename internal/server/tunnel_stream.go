package server

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"qy-dash/internal/model"
)

const (
	serverTunnelInitialWindow   = 256 * 1024 // 256 KiB
	serverTunnelRefillThreshold = 128 * 1024 // 128 KiB
	serverTunnelMaxLife         = 1 * time.Hour
	serverTunnelIdleTimeout     = 5 * time.Minute
	serverTunnelRxQueueDepth    = 64
)

type tunnelOpenAck struct {
	status byte
	msg    string
}

type tunnelAddr struct {
	label string
}

func (a tunnelAddr) Network() string { return "qy-tunnel" }
func (a tunnelAddr) String() string  { return a.label }

// TunnelStreamConn implements net.Conn (+ CloseWrite) over a single multiplexed sessionID.
type TunnelStreamConn struct {
	SessionID uint32
	ClientID  string

	hub   *AgentHub
	agent *AgentControlClient

	openAckCh chan tunnelOpenAck

	rxCh          chan []byte
	pendingBuf    []byte
	rxConsumedMu  sync.Mutex
	rxConsumed    uint32
	remoteEOF     atomic.Bool
	eofCh         chan struct{}
	eofOnce       sync.Once
	closed        chan struct{}
	closeOnce     sync.Once
	closeErrMu    sync.Mutex
	closeErr      error
	closeNotifyMu sync.Mutex
	onClose       func()

	credits *model.CreditWindow

	// Real timer-backed deadlines for http.Transport / tls.Client compatibility
	deadlineMu      sync.Mutex
	readDeadline    time.Time
	readTimer       *time.Timer
	readWakeCh      chan struct{}
	writeDeadline   time.Time
	writeTimer      *time.Timer
	writeWakeCh     chan struct{}
	lastActivityN   atomic.Int64
	maxLifetime     time.Duration
	lifetimeTimer   *time.Timer
	idleTimer       *time.Timer
	closeWriteOnce  sync.Once
	bytesTx         atomic.Int64
	bytesRx         atomic.Int64
}

func newTunnelStreamConn(hub *AgentHub, agent *AgentControlClient, clientID string, sessionID uint32, maxLife time.Duration) *TunnelStreamConn {
	if maxLife <= 0 || maxLife > serverTunnelMaxLife {
		maxLife = serverTunnelMaxLife
	}
	st := &TunnelStreamConn{
		SessionID:   sessionID,
		ClientID:    clientID,
		hub:         hub,
		agent:       agent,
		openAckCh:   make(chan tunnelOpenAck, 1),
		rxCh:        make(chan []byte, serverTunnelRxQueueDepth),
		eofCh:       make(chan struct{}),
		closed:      make(chan struct{}),
		credits:     model.NewCreditWindow(serverTunnelInitialWindow),
		readWakeCh:  make(chan struct{}, 1),
		writeWakeCh: make(chan struct{}, 1),
		maxLifetime: maxLife,
	}
	st.lastActivityN.Store(time.Now().UnixNano())
	return st
}

func (s *TunnelStreamConn) setOnClose(fn func()) {
	s.closeNotifyMu.Lock()
	s.onClose = fn
	alreadyClosed := false
	select {
	case <-s.closed:
		alreadyClosed = true
	default:
	}
	s.closeNotifyMu.Unlock()
	if alreadyClosed && fn != nil {
		fn()
	}
}

func (s *TunnelStreamConn) startTimers() {
	s.deadlineMu.Lock()
	s.lifetimeTimer = time.AfterFunc(s.maxLifetime, func() {
		s.closeWithReason(model.TunnelCloseExpired, "stream max lifetime reached")
	})
	s.idleTimer = time.AfterFunc(serverTunnelIdleTimeout, s.checkIdle)
	s.deadlineMu.Unlock()
}

func (s *TunnelStreamConn) checkIdle() {
	select {
	case <-s.closed:
		return
	default:
	}
	last := time.Unix(0, s.lastActivityN.Load())
	if idle := time.Since(last); idle >= serverTunnelIdleTimeout {
		s.closeWithReason(model.TunnelCloseIdleTimeout, "stream idle timeout")
		return
	} else {
		s.deadlineMu.Lock()
		if s.idleTimer != nil {
			s.idleTimer.Reset(serverTunnelIdleTimeout - idle)
		}
		s.deadlineMu.Unlock()
	}
}

func (s *TunnelStreamConn) touch() {
	s.lastActivityN.Store(time.Now().UnixNano())
}

func (s *TunnelStreamConn) handleRemoteData(payload []byte) {
	if len(payload) == 0 {
		return
	}
	s.touch()
	s.bytesRx.Add(int64(len(payload)))
	cp := append([]byte(nil), payload...)
	select {
	case <-s.closed:
		return
	case s.rxCh <- cp:
	default:
		s.closeWithReason(model.TunnelCloseError, "server rx overflow")
	}
}

func (s *TunnelStreamConn) handleRemoteWindow(addBytes uint32) {
	s.touch()
	s.credits.Add(int64(addBytes))
}

func (s *TunnelStreamConn) handleRemoteCloseWrite() {
	s.touch()
	s.eofOnce.Do(func() {
		s.remoteEOF.Store(true)
		close(s.eofCh)
	})
}

func (s *TunnelStreamConn) accountRxConsumed(n int) {
	if n <= 0 {
		return
	}
	s.rxConsumedMu.Lock()
	s.rxConsumed += uint32(n)
	var refill uint32
	if s.rxConsumed >= serverTunnelRefillThreshold {
		refill = s.rxConsumed
		s.rxConsumed = 0
	}
	s.rxConsumedMu.Unlock()

	if refill > 0 && s.agent != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = s.agent.SendFrameCtx(ctx, model.FrameTunnelWindow, s.SessionID, model.EncodeUint32(refill))
		cancel()
	}
}

func (s *TunnelStreamConn) Read(b []byte) (int, error) {
	if len(b) == 0 {
		if s.isReadDeadlineExpired() {
			return 0, os.ErrDeadlineExceeded
		}
		return 0, nil
	}

	if len(s.pendingBuf) > 0 {
		n := copy(b, s.pendingBuf)
		s.pendingBuf = s.pendingBuf[n:]
		s.accountRxConsumed(n)
		return n, nil
	}

	for {
		if s.isReadDeadlineExpired() {
			return 0, os.ErrDeadlineExceeded
		}

		// Prioritize queued chunks before EOF/closed checks so trailing body bytes are never dropped
		select {
		case chunk := <-s.rxCh:
			n := copy(b, chunk)
			if n < len(chunk) {
				s.pendingBuf = chunk[n:]
			}
			s.accountRxConsumed(n)
			s.touch()
			return n, nil
		default:
		}

		select {
		case chunk := <-s.rxCh:
			n := copy(b, chunk)
			if n < len(chunk) {
				s.pendingBuf = chunk[n:]
			}
			s.accountRxConsumed(n)
			s.touch()
			return n, nil
		case <-s.readWakeCh:
			if s.isReadDeadlineExpired() {
				return 0, os.ErrDeadlineExceeded
			}
		case <-s.eofCh:
			// Drain any final data that arrived before close
			select {
			case chunk := <-s.rxCh:
				n := copy(b, chunk)
				if n < len(chunk) {
					s.pendingBuf = chunk[n:]
				}
				s.accountRxConsumed(n)
				return n, nil
			default:
				return 0, io.EOF
			}
		case <-s.closed:
			select {
			case chunk := <-s.rxCh:
				n := copy(b, chunk)
				if n < len(chunk) {
					s.pendingBuf = chunk[n:]
				}
				return n, nil
			default:
				err := s.getCloseErr()
				if err == nil || errors.Is(err, io.EOF) {
					return 0, io.EOF
				}
				return 0, err
			}
		}
	}
}

func (s *TunnelStreamConn) Write(b []byte) (int, error) {
	if len(b) == 0 {
		if s.isWriteDeadlineExpired() {
			return 0, os.ErrDeadlineExceeded
		}
		return 0, nil
	}

	written := 0
	for written < len(b) {
		if s.isWriteDeadlineExpired() {
			return written, os.ErrDeadlineExceeded
		}
		select {
		case <-s.closed:
			return written, net.ErrClosed
		default:
		}

		remain := len(b) - written
		want := int64(remain)
		if want > model.TunnelDataChunkSize {
			want = model.TunnelDataChunkSize
		}

		granted, err := s.credits.TryConsumeUpTo(want)
		if err != nil {
			return written, err
		}
		if granted == 0 {
			select {
			case <-s.credits.WaitNotify():
				continue
			case <-s.writeWakeCh:
				if s.isWriteDeadlineExpired() {
					return written, os.ErrDeadlineExceeded
				}
				continue
			case <-s.closed:
				return written, net.ErrClosed
			}
		}

		chunk := make([]byte, granted)
		copy(chunk, b[written:written+int(granted)])
		ctx, cancel := s.writeSendContext()
		err = s.agent.SendFrameCtx(ctx, model.FrameTunnelData, s.SessionID, chunk)
		cancel()
		if err != nil {
			return written, err
		}
		written += int(granted)
		s.bytesTx.Add(granted)
		s.touch()
	}
	return written, nil
}

func (s *TunnelStreamConn) writeSendContext() (context.Context, context.CancelFunc) {
	s.deadlineMu.Lock()
	dl := s.writeDeadline
	s.deadlineMu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	if !dl.IsZero() {
		ctx, cancel = context.WithDeadline(context.Background(), dl)
	}
	go func() {
		select {
		case <-s.closed:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// CloseWrite sends a half-close signal (FrameTunnelCloseWrite) so HTTP request EOF propagates cleanly.
func (s *TunnelStreamConn) CloseWrite() error {
	s.closeWriteOnce.Do(func() {
		if s.agent != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = s.agent.SendFrameCtx(ctx, model.FrameTunnelCloseWrite, s.SessionID, nil)
			cancel()
		}
	})
	return nil
}

func (s *TunnelStreamConn) Close() error {
	s.closeWithReason(model.TunnelCloseNormal, "")
	return nil
}

func (s *TunnelStreamConn) closeWithReason(reason byte, msg string) {
	if s.hub != nil {
		s.hub.removeTunnelStream(s.SessionID, s)
	}
	alreadyClosed := false
	s.closeOnce.Do(func() {
		alreadyClosed = true
		s.sendCloseFrame(reason, msg)
	})
	if alreadyClosed {
		s.closeLocal(net.ErrClosed)
	}
}

func (s *TunnelStreamConn) sendCloseFrame(reason byte, msg string) {
	if s.agent != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = s.agent.SendFrameCtx(ctx, model.FrameTunnelClose, s.SessionID, model.EncodeTunnelStatusMsg(reason, msg))
		cancel()
	}
}

func (s *TunnelStreamConn) closeLocal(err error) {
	s.closeOnce.Do(func() {})
	s.closeErrMu.Lock()
	if s.closeErr == nil {
		if err == nil {
			err = io.EOF
		}
		s.closeErr = err
	}
	s.closeErrMu.Unlock()

	s.deadlineMu.Lock()
	if s.readTimer != nil {
		s.readTimer.Stop()
	}
	if s.writeTimer != nil {
		s.writeTimer.Stop()
	}
	if s.lifetimeTimer != nil {
		s.lifetimeTimer.Stop()
	}
	if s.idleTimer != nil {
		s.idleTimer.Stop()
	}
	s.deadlineMu.Unlock()

	s.credits.Close(net.ErrClosed)

	select {
	case <-s.closed:
	default:
		close(s.closed)
	}

	s.closeNotifyMu.Lock()
	cb := s.onClose
	s.onClose = nil
	s.closeNotifyMu.Unlock()
	if cb != nil {
		cb()
	}
}

func (s *TunnelStreamConn) getCloseErr() error {
	s.closeErrMu.Lock()
	defer s.closeErrMu.Unlock()
	return s.closeErr
}

func (s *TunnelStreamConn) LocalAddr() net.Addr {
	return tunnelAddr{label: "qy-dash-panel"}
}

func (s *TunnelStreamConn) RemoteAddr() net.Addr {
	return tunnelAddr{label: "agent-" + s.ClientID}
}

func (s *TunnelStreamConn) SetDeadline(t time.Time) error {
	_ = s.SetReadDeadline(t)
	return s.SetWriteDeadline(t)
}

func (s *TunnelStreamConn) wakeRead() {
	select {
	case s.readWakeCh <- struct{}{}:
	default:
	}
}

func (s *TunnelStreamConn) wakeWrite() {
	select {
	case s.writeWakeCh <- struct{}{}:
	default:
	}
}

func (s *TunnelStreamConn) SetReadDeadline(t time.Time) error {
	s.deadlineMu.Lock()
	s.readDeadline = t
	if s.readTimer != nil {
		s.readTimer.Stop()
		s.readTimer = nil
	}
	if !t.IsZero() {
		if d := time.Until(t); d <= 0 {
			s.wakeRead()
		} else {
			s.readTimer = time.AfterFunc(d, s.wakeRead)
		}
	}
	s.deadlineMu.Unlock()
	s.wakeRead()
	return nil
}

func (s *TunnelStreamConn) SetWriteDeadline(t time.Time) error {
	s.deadlineMu.Lock()
	s.writeDeadline = t
	if s.writeTimer != nil {
		s.writeTimer.Stop()
		s.writeTimer = nil
	}
	if !t.IsZero() {
		if d := time.Until(t); d <= 0 {
			s.wakeWrite()
		} else {
			s.writeTimer = time.AfterFunc(d, s.wakeWrite)
		}
	}
	s.deadlineMu.Unlock()
	s.wakeWrite()
	return nil
}

func (s *TunnelStreamConn) isReadDeadlineExpired() bool {
	s.deadlineMu.Lock()
	dl := s.readDeadline
	s.deadlineMu.Unlock()
	return !dl.IsZero() && !time.Now().Before(dl)
}

func (s *TunnelStreamConn) isWriteDeadlineExpired() bool {
	s.deadlineMu.Lock()
	dl := s.writeDeadline
	s.deadlineMu.Unlock()
	return !dl.IsZero() && !time.Now().Before(dl)
}
