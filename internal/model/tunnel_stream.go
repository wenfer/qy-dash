package model

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var ErrTunnelWriterClosed = errors.New("tunnel connection closed")

type wsWriteItem struct {
	msgType int
	data    []byte
	errCh   chan error // optional synchronous error feedback for direct SendFrame
}

// PrioritizedTunnelWriter serializes outbound WebSocket frames on a single goroutine
// with two priority lanes so bulk file/port-forward chunks never starve control,
// heartbeat, or interactive terminal frames.
type PrioritizedTunnelWriter struct {
	conn         *websocket.Conn
	writeTimeout time.Duration
	hiCh         chan wsWriteItem
	bulkCh       chan wsWriteItem
	doneCh       chan struct{}
	closeOnce    sync.Once
	onError      func(error)
}

// NewPrioritizedTunnelWriter starts a prioritized writer loop for conn.
func NewPrioritizedTunnelWriter(conn *websocket.Conn, writeTimeout time.Duration, onError func(error)) *PrioritizedTunnelWriter {
	if writeTimeout <= 0 {
		writeTimeout = 10 * time.Second
	}
	w := &PrioritizedTunnelWriter{
		conn:         conn,
		writeTimeout: writeTimeout,
		hiCh:         make(chan wsWriteItem, 256),
		bulkCh:       make(chan wsWriteItem, 256),
		doneCh:       make(chan struct{}),
		onError:      onError,
	}
	if conn != nil {
		go w.loop()
	}
	return w
}

func (w *PrioritizedTunnelWriter) loop() {
	for {
		var item wsWriteItem
		select {
		case <-w.doneCh:
			return
		case item = <-w.hiCh:
		default:
			select {
			case <-w.doneCh:
				return
			case item = <-w.hiCh:
			case item = <-w.bulkCh:
			}
		}

		_ = w.conn.SetWriteDeadline(time.Now().Add(w.writeTimeout))
		err := w.conn.WriteMessage(item.msgType, item.data)
		if item.errCh != nil {
			item.errCh <- err
		}
		if err != nil {
			w.Close()
			if w.onError != nil {
				w.onError(err)
			}
			return
		}
	}
}

// SendFrame enqueues an encoded frame into the high-priority or bulk lane.
// Control/terminal/heartbeat frames wait synchronously for write completion
// when called from low-volume paths so callers observe immediate dead-socket errors.
func (w *PrioritizedTunnelWriter) SendFrame(frameType byte, sessionID uint32, payload []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), w.writeTimeout)
	defer cancel()
	return w.SendFrameCtx(ctx, frameType, sessionID, payload)
}

// SendFrameCtx enqueues a multiplexing frame with cancellation support.
func (w *PrioritizedTunnelWriter) SendFrameCtx(ctx context.Context, frameType byte, sessionID uint32, payload []byte) error {
	if w == nil || w.conn == nil {
		return ErrTunnelWriterClosed
	}
	frame := EncodeFrame(frameType, sessionID, payload)
	isBulk := IsBulkTunnelFrame(frameType)
	item := wsWriteItem{
		msgType: websocket.BinaryMessage,
		data:    frame,
	}
	if !isBulk {
		item.errCh = make(chan error, 1)
	}

	target := w.hiCh
	if isBulk {
		target = w.bulkCh
	}

	select {
	case <-w.doneCh:
		return ErrTunnelWriterClosed
	default:
	}

	select {
	case target <- item:
	case <-w.doneCh:
		return ErrTunnelWriterClosed
	case <-ctx.Done():
		return ctx.Err()
	}

	if item.errCh == nil {
		return nil
	}
	select {
	case err := <-item.errCh:
		return err
	case <-w.doneCh:
		return ErrTunnelWriterClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

// SendPong enqueues a WebSocket Pong control message on the high-priority lane.
func (w *PrioritizedTunnelWriter) SendPong(appData []byte) error {
	if w == nil || w.conn == nil {
		return ErrTunnelWriterClosed
	}
	copied := append([]byte(nil), appData...)
	item := wsWriteItem{
		msgType: websocket.PongMessage,
		data:    copied,
		errCh:   make(chan error, 1),
	}
	select {
	case w.hiCh <- item:
	case <-w.doneCh:
		return ErrTunnelWriterClosed
	}
	select {
	case err := <-item.errCh:
		return err
	case <-w.doneCh:
		return ErrTunnelWriterClosed
	}
}

// Close stops the writer goroutine and wakes any blocked senders.
func (w *PrioritizedTunnelWriter) Close() {
	if w == nil {
		return
	}
	w.closeOnce.Do(func() {
		close(w.doneCh)
		if w.conn != nil {
			_ = w.conn.Close()
		}
	})
}

// CreditWindow implements thread-safe credit-based flow control shared by
// file transfer and port-forward stream sessions.
type CreditWindow struct {
	mu       sync.Mutex
	avail    int64
	notifyCh chan struct{}
	closed   bool
	closeErr error
}

// NewCreditWindow initializes a flow-control window with initial credits.
func NewCreditWindow(initial int64) *CreditWindow {
	return &CreditWindow{
		avail:    initial,
		notifyCh: make(chan struct{}, 1),
	}
}

func (cw *CreditWindow) wake() {
	select {
	case cw.notifyCh <- struct{}{}:
	default:
	}
}

// Add replenishes delta credits and wakes a waiting sender.
func (cw *CreditWindow) Add(delta int64) {
	if delta <= 0 {
		return
	}
	cw.mu.Lock()
	if !cw.closed {
		cw.avail += delta
		cw.wake()
	}
	cw.mu.Unlock()
}

// Close closes the credit window with err and unblocks any waiting callers.
func (cw *CreditWindow) Close(err error) {
	if err == nil {
		err = ErrTunnelWriterClosed
	}
	cw.mu.Lock()
	if !cw.closed {
		cw.closed = true
		cw.closeErr = err
		cw.wake()
	}
	cw.mu.Unlock()
}

// AcquireExact blocks until amount credits are available or cancelCh/timeout fires.
func (cw *CreditWindow) AcquireExact(ctx context.Context, amount int64, stallTimeout time.Duration) error {
	if amount <= 0 {
		return nil
	}
	var timer *time.Timer
	var timerC <-chan time.Time
	if stallTimeout > 0 {
		timer = time.NewTimer(stallTimeout)
		defer timer.Stop()
		timerC = timer.C
	}

	for {
		cw.mu.Lock()
		if cw.closed {
			err := cw.closeErr
			cw.mu.Unlock()
			return err
		}
		if cw.avail >= amount {
			cw.avail -= amount
			cw.mu.Unlock()
			return nil
		}
		cw.mu.Unlock()

		select {
		case <-cw.notifyCh:
		case <-ctx.Done():
			return ctx.Err()
		case <-timerC:
			return context.DeadlineExceeded
		}
	}
}

// TryConsumeUpTo consumes between 1 and want credits without blocking, returning 0 if none available.
func (cw *CreditWindow) TryConsumeUpTo(want int64) (int64, error) {
	cw.mu.Lock()
	defer cw.mu.Unlock()
	if cw.closed {
		return 0, cw.closeErr
	}
	if cw.avail <= 0 || want <= 0 {
		return 0, nil
	}
	n := want
	if cw.avail < n {
		n = cw.avail
	}
	cw.avail -= n
	return n, nil
}

// WaitNotify returns the notification channel triggered when credits increase or window closes.
func (cw *CreditWindow) WaitNotify() <-chan struct{} {
	return cw.notifyCh
}
