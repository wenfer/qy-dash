package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/notification"
	"qy-dash/internal/plugin/ipc"
	"qy-dash/internal/probe"
	"qy-dash/internal/store"
)

// BridgeConfig supplies host dependencies to the RPC bridge.
type BridgeConfig struct {
	ServerRepo *store.ServerRepository
	PluginRepo *store.PluginRepository
	ProbeMgr   *probe.Manager
	NotifyMgr  *notification.Manager
	OnShutdown func(pluginID string)
}

// ContextBridge handles incoming UDS frames and routes them to host services.
type ContextBridge struct {
	cfg      BridgeConfig
	session  *Session
	streamer *MetricsStreamer
}

// NewContextBridge creates a ContextBridge bound to an authenticated session.
func NewContextBridge(cfg BridgeConfig, session *Session) *ContextBridge {
	return &ContextBridge{
		cfg:      cfg,
		session:  session,
		streamer: NewMetricsStreamer(cfg.ProbeMgr, session),
	}
}

// Serve reads incoming frames until connection termination.
func (b *ContextBridge) Serve(ctx context.Context) error {
	defer b.Close()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		frame, err := ipc.ReadFrame(b.session.conn)
		if err != nil {
			if errorsIsNormalEOF(err) {
				return nil
			}
			return fmt.Errorf("read frame error on %s: %w", b.session.PluginID(), err)
		}

		b.dispatch(ctx, frame)
	}
}

func (b *ContextBridge) dispatch(ctx context.Context, f *ipc.Frame) {
	seq := f.SeqID

	switch f.Type {
	case ipc.TypePing:
		b.reply(ipc.TypePong, seq, f.Payload)

	case ipc.TypeGetServerListReq:
		b.handleGetServerList(seq)

	case ipc.TypeGetServerReq:
		b.handleGetServer(seq, f.Payload)

	case ipc.TypeSubscribeMetricsReq:
		b.handleSubscribeMetrics(ctx, seq, f.Payload)

	case ipc.TypeUnsubscribeMetricsReq:
		b.handleUnsubscribeMetrics(seq)

	case ipc.TypeStorageGetReq:
		b.handleStorageGet(seq, f.Payload)

	case ipc.TypeStorageSetReq:
		b.handleStorageSet(seq, f.Payload)

	case ipc.TypeStorageDeleteReq:
		b.handleStorageDelete(seq, f.Payload)

	case ipc.TypeStorageListReq:
		b.handleStorageList(seq, f.Payload)

	case ipc.TypeSendNotificationReq:
		b.handleSendNotification(ctx, seq, f.Payload)

	case ipc.TypeShutdownResp:
		if b.cfg.OnShutdown != nil {
			b.cfg.OnShutdown(b.session.PluginID())
		}

	default:
		b.replyError(seq, 400, fmt.Sprintf("unsupported message type: 0x%02X", f.Type))
	}
}

func (b *ContextBridge) handleGetServerList(seq uint32) {
	if b.cfg.ServerRepo == nil {
		b.replyError(seq, 500, "server repository not initialized")
		return
	}
	servers, err := b.cfg.ServerRepo.List()
	if err != nil {
		b.replyError(seq, 500, "failed to query server list: "+err.Error())
		return
	}
	payload, _ := json.Marshal(map[string]any{"servers": servers})
	b.reply(ipc.TypeGetServerListResp, seq, payload)
}

func (b *ContextBridge) handleGetServer(seq uint32, body []byte) {
	if b.cfg.ServerRepo == nil {
		b.replyError(seq, 500, "server repository not initialized")
		return
	}
	var req ipc.GetServerReq
	if err := json.Unmarshal(body, &req); err != nil || req.ServerID == "" {
		b.replyError(seq, 400, "invalid server request payload")
		return
	}
	s, err := b.cfg.ServerRepo.GetByID(req.ServerID)
	if err != nil {
		b.replyError(seq, 500, "failed to get server: "+err.Error())
		return
	}
	if s == nil {
		b.replyError(seq, 404, "server not found")
		return
	}
	payload, _ := json.Marshal(map[string]any{"server": s})
	b.reply(ipc.TypeGetServerResp, seq, payload)
}

func (b *ContextBridge) handleSubscribeMetrics(ctx context.Context, seq uint32, body []byte) {
	var req ipc.SubscribeMetricsReq
	_ = json.Unmarshal(body, &req)

	ok := b.streamer.Subscribe(ctx, req.ServerIDs)
	resp, _ := json.Marshal(ipc.SubscribeMetricsResp{Subscribed: ok})
	b.reply(ipc.TypeSubscribeMetricsResp, seq, resp)
}

func (b *ContextBridge) handleUnsubscribeMetrics(seq uint32) {
	ok := b.streamer.Unsubscribe()
	resp, _ := json.Marshal(ipc.UnsubscribeMetricsResp{Unsubscribed: ok})
	b.reply(ipc.TypeUnsubscribeMetricsResp, seq, resp)
}

func (b *ContextBridge) handleStorageGet(seq uint32, body []byte) {
	if b.cfg.PluginRepo == nil {
		b.replyError(seq, 500, "plugin repository not initialized")
		return
	}
	var req ipc.StorageGetReq
	if err := json.Unmarshal(body, &req); err != nil || req.Key == "" {
		b.replyError(seq, 400, "invalid storage key")
		return
	}

	val, err := b.cfg.PluginRepo.StorageGet(b.session.PluginID(), req.Key)
	if err != nil {
		b.replyError(seq, 500, err.Error())
		return
	}
	resp := ipc.StorageGetResp{
		Key:   req.Key,
		Value: string(val),
		Found: val != nil,
	}
	payload, _ := json.Marshal(resp)
	b.reply(ipc.TypeStorageGetResp, seq, payload)
}

func (b *ContextBridge) handleStorageSet(seq uint32, body []byte) {
	if b.cfg.PluginRepo == nil {
		b.replyError(seq, 500, "plugin repository not initialized")
		return
	}
	var req ipc.StorageSetReq
	if err := json.Unmarshal(body, &req); err != nil || req.Key == "" {
		b.replyError(seq, 400, "invalid storage payload")
		return
	}

	err := b.cfg.PluginRepo.StorageSet(b.session.PluginID(), req.Key, []byte(req.Value))
	if err != nil {
		b.replyError(seq, 500, err.Error())
		return
	}
	resp := ipc.StorageSetResp{Success: true}
	payload, _ := json.Marshal(resp)
	b.reply(ipc.TypeStorageSetResp, seq, payload)
}

func (b *ContextBridge) handleStorageDelete(seq uint32, body []byte) {
	if b.cfg.PluginRepo == nil {
		b.replyError(seq, 500, "plugin repository not initialized")
		return
	}
	var req ipc.StorageDeleteReq
	if err := json.Unmarshal(body, &req); err != nil || req.Key == "" {
		b.replyError(seq, 400, "invalid storage key")
		return
	}

	err := b.cfg.PluginRepo.StorageDelete(b.session.PluginID(), req.Key)
	if err != nil {
		b.replyError(seq, 500, err.Error())
		return
	}
	resp := ipc.StorageDeleteResp{Success: true}
	payload, _ := json.Marshal(resp)
	b.reply(ipc.TypeStorageDeleteResp, seq, payload)
}

func (b *ContextBridge) handleStorageList(seq uint32, body []byte) {
	if b.cfg.PluginRepo == nil {
		b.replyError(seq, 500, "plugin repository not initialized")
		return
	}
	var req ipc.StorageListReq
	_ = json.Unmarshal(body, &req)

	keys, err := b.cfg.PluginRepo.StorageListKeys(b.session.PluginID(), req.Prefix)
	if err != nil {
		b.replyError(seq, 500, err.Error())
		return
	}
	entries, err := b.cfg.PluginRepo.StorageList(b.session.PluginID(), req.Prefix)
	if err != nil {
		b.replyError(seq, 500, err.Error())
		return
	}

	items := make(map[string]string, len(entries))
	for k, v := range entries {
		items[k] = string(v)
	}

	resp := ipc.StorageListResp{
		Keys:  keys,
		Items: items,
	}
	payload, _ := json.Marshal(resp)
	b.reply(ipc.TypeStorageListResp, seq, payload)
}

func (b *ContextBridge) handleSendNotification(ctx context.Context, seq uint32, body []byte) {
	var req ipc.SendNotificationReq
	if err := json.Unmarshal(body, &req); err != nil || req.Title == "" || req.Message == "" {
		b.replyError(seq, 400, "title and message are required for notification")
		return
	}

	if b.cfg.NotifyMgr != nil {
		cfg, err := b.cfg.NotifyMgr.GetConfig()
		if err != nil {
			b.replyError(seq, 500, "failed to get notification configuration: "+err.Error())
			return
		}
		payload := model.NotificationPayload{
			Event:     model.NotificationEvent("plugin"),
			Title:     req.Title,
			Message:   req.Message,
			ServerID:  req.ServerID,
			Details:   req.Details,
			Timestamp: time.Now().Unix(),
		}
		go b.cfg.NotifyMgr.Dispatch(ctx, cfg, payload)
	}

	resp := ipc.SendNotificationResp{Success: true}
	payload, _ := json.Marshal(resp)
	b.reply(ipc.TypeSendNotificationResp, seq, payload)
}

func (b *ContextBridge) reply(msgType ipc.MsgType, seq uint32, payload []byte) {
	frame := ipc.NewFrame(msgType, seq, payload)
	frame.Flags.Set(ipc.FlagJSON)
	if err := b.session.WriteFrame(frame); err != nil {
		log.Printf("[HostBridge] Failed to write reply frame %s to %s: %v", msgType, b.session.PluginID(), err)
	}
}

func (b *ContextBridge) replyError(seq uint32, code int, message string) {
	frame := ipc.NewErrorFrame(seq, code, message)
	_ = b.session.WriteFrame(frame)
}

// Close cleans up streaming goroutines and connections.
func (b *ContextBridge) Close() {
	if b.streamer != nil {
		b.streamer.Close()
	}
	_ = b.session.Close()
}

func errorsIsNormalEOF(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed)
}
