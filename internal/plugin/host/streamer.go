package host

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"

	"qy-dash/internal/plugin/ipc"
	"qy-dash/internal/probe"
)

// MetricsStreamer streams live metrics from probe.Manager to a UDS session.
type MetricsStreamer struct {
	mu           sync.Mutex
	probeMgr     *probe.Manager
	session      *Session
	cancelStream context.CancelFunc
	metricsSeq   uint32
}

// NewMetricsStreamer creates a streamer instance.
func NewMetricsStreamer(probeMgr *probe.Manager, session *Session) *MetricsStreamer {
	return &MetricsStreamer{
		probeMgr: probeMgr,
		session:  session,
	}
}

// Subscribe starts streaming metrics matching the optional serverIDs filter.
func (s *MetricsStreamer) Subscribe(parentCtx context.Context, serverIDs []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Cancel prior stream if running
	if s.cancelStream != nil {
		s.cancelStream()
		s.cancelStream = nil
	}

	if s.probeMgr == nil {
		return false
	}

	filterMap := make(map[string]bool)
	for _, id := range serverIDs {
		filterMap[id] = true
	}

	ctx, cancel := context.WithCancel(parentCtx)
	s.cancelStream = cancel

	ch := s.probeMgr.Subscribe()
	go s.runStream(ctx, ch, filterMap)
	return true
}

func (s *MetricsStreamer) runStream(ctx context.Context, ch probe.BroadcastListener, filter map[string]bool) {
	defer s.probeMgr.Unsubscribe(ch)

	for {
		select {
		case <-ctx.Done():
			return
		case sws, ok := <-ch:
			if !ok {
				return
			}
			if sws == nil || sws.Server.ID == "" {
				continue
			}
			if len(filter) > 0 && !filter[sws.Server.ID] {
				continue
			}

			payload, err := json.Marshal(sws)
			if err != nil {
				continue
			}

			seq := atomic.AddUint32(&s.metricsSeq, 1)
			frame := ipc.NewFrame(ipc.TypeMetricsEvent, seq, payload)
			frame.Flags.Set(ipc.FlagJSON)
			if err := s.session.WriteFrame(frame); err != nil {
				return // Connection broken or closed
			}
		}
	}
}

// Unsubscribe stops metrics streaming.
func (s *MetricsStreamer) Unsubscribe() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cancelStream != nil {
		s.cancelStream()
		s.cancelStream = nil
		return true
	}
	return false
}

// Close stops streaming and cleans up resources.
func (s *MetricsStreamer) Close() {
	s.Unsubscribe()
}
