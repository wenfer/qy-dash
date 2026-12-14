package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"qy-dash/internal/model"

	"github.com/gorilla/websocket"
)

// SanitizeServerForPublic strips sensitive IP, SSH, billing, and proxy node information
// before exposing server telemetry to unauthenticated visitors.
func SanitizeServerForPublic(item *model.ServerWithStats) *model.ServerWithStats {
	if item == nil {
		return nil
	}
	srv := model.Server{
		ID:                item.Server.ID,
		Name:              item.Server.Name,
		NetworkType:       item.Server.NetworkType,
		CountryCode:       item.Server.CountryCode,
		CountryName:       item.Server.CountryName,
		TrafficLimitBytes: item.Server.TrafficLimitBytes,
		TrafficResetDay:   item.Server.TrafficResetDay,
		TrafficCalcMode:   item.Server.TrafficCalcMode,
		PublicVisible:     item.Server.PublicVisible,
		Status:            item.Server.Status,
		PingLatencyMs:     item.Server.PingLatencyMs,
		SortOrder:         item.Server.SortOrder,
		LastReportedAt:    item.Server.LastReportedAt,
		CreatedAt:         item.Server.CreatedAt,
		UpdatedAt:         item.Server.UpdatedAt,
	}

	var statsCopy *model.ProbeStats
	if item.Stats != nil {
		sc := *item.Stats
		sc.HostName = ""
		sc.UserProxyTraffic = nil
		statsCopy = &sc
	}

	return &model.ServerWithStats{
		Server: srv,
		Stats:  statsCopy,
	}
}

// GET /api/v1/public/status (public)
func (s *Server) handlePublicStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	cfg, err := s.settingsRepo.GetPublicStatusConfig(s.crypto)
	if err != nil {
		cfg = model.DefaultPublicStatusConfig()
	}
	themeCfg, _ := s.settingsRepo.GetThemeConfig(s.crypto)
	if !cfg.Enabled {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"enabled": false,
			"theme":   themeCfg,
		})
		return
	}

	allServers, err := s.probeManager.GetAllServersWithStats()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	visible := make([]*model.ServerWithStats, 0, len(allServers))
	ov := &model.GlobalOverview{
		Timestamp: time.Now().Unix(),
	}
	for _, item := range allServers {
		if !item.Server.PublicVisible {
			continue
		}
		if !cfg.ShowOfflineServers && item.Server.Status != model.ServerStatusOnline {
			continue
		}
		ov.TotalServers++
		if item.Server.Status == model.ServerStatusOnline {
			ov.OnlineServers++
			if item.Stats != nil {
				ov.TotalUploadSpeed += item.Stats.NetUploadSpeed
				ov.TotalDownSpeed += item.Stats.NetDownloadSpeed
			}
		}
		if item.Stats != nil {
			ov.TotalSent += item.Stats.MonthTotalSent
			ov.TotalRecv += item.Stats.MonthTotalRecv
		} else if s.probeManager != nil {
			ms, mr := s.probeManager.GetServerMonthTraffic(item.Server.ID)
			ov.TotalSent += ms
			ov.TotalRecv += mr
		}
		visible = append(visible, SanitizeServerForPublic(item))
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"enabled":          true,
		"site_title":       cfg.SiteTitle,
		"site_subtitle":    cfg.SiteSubtitle,
		"show_ping_charts": cfg.ShowPingCharts,
		"overview":         ov,
		"servers":          visible,
		"theme":            themeCfg,
	})
}

// GET /api/v1/public/servers/:id/metrics & /ping-records (public)
func (s *Server) handlePublicServerData(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	cfg, _ := s.settingsRepo.GetPublicStatusConfig(s.crypto)
	if cfg == nil || !cfg.Enabled {
		s.writeError(w, http.StatusForbidden, "公开状态页未启用")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/public/servers/")
	parts := strings.Split(path, "/")
	if len(parts) < 2 || parts[0] == "" {
		s.writeError(w, http.StatusBadRequest, "Invalid path")
		return
	}
	serverID := parts[0]
	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil || !srv.PublicVisible {
		s.writeError(w, http.StatusNotFound, "节点不存在或未公开")
		return
	}

	switch parts[1] {
	case "metrics":
		s.handleServerMetricsHistory(w, r, serverID)
	case "ping-records":
		if !cfg.ShowPingCharts {
			s.writeJSON(w, http.StatusOK, map[string]any{"server_id": serverID, "summaries": []any{}})
			return
		}
		s.handleServerPingRecords(w, r, serverID)
	default:
		s.writeError(w, http.StatusNotFound, "Not found")
	}
}

// GET /ws/public/metrics (public WebSocket for sanitized real-time telemetry)
func (s *Server) handleWSPublicMetrics(w http.ResponseWriter, r *http.Request) {
	cfg, _ := s.settingsRepo.GetPublicStatusConfig(s.crypto)
	if cfg == nil || !cfg.Enabled {
		http.Error(w, "Public status disabled", http.StatusForbidden)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	ch := s.probeManager.Subscribe()
	defer s.probeManager.Unsubscribe(ch)

	pingTicker := time.NewTicker(25 * time.Second)
	defer pingTicker.Stop()

	pongCh := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn.SetReadLimit(512)
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		conn.SetPongHandler(func(string) error {
			_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
			return nil
		})
		for {
			mt, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
			if mt == websocket.TextMessage && strings.TrimSpace(string(msg)) == "ping" {
				select {
				case pongCh <- struct{}{}:
				default:
				}
			}
		}
	}()

	for {
		select {
		case <-done:
			return
		case <-pongCh:
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"pong"}`)); err != nil {
				return
			}
		case <-pingTicker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case sws, ok := <-ch:
			if !ok {
				return
			}
			if !sws.Server.PublicVisible {
				continue
			}
			sanitized := SanitizeServerForPublic(sws)
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteJSON(sanitized); err != nil {
				return
			}
		}
	}
}

// GET & POST /api/v1/settings/public-status (protected)
func (s *Server) handlePublicStatusSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, err := s.settingsRepo.GetPublicStatusConfig(s.crypto)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, cfg)

	case http.MethodPost:
		var req model.PublicStatusConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析配置失败")
			return
		}
		req.SiteTitle = strings.TrimSpace(req.SiteTitle)
		if req.SiteTitle == "" {
			req.SiteTitle = "QY-DASH Status"
		}
		if err := s.settingsRepo.SavePublicStatusConfig(&req, s.crypto); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, req)

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// GET /api/v1/themes (public) & POST /api/v1/settings/themes (protected)
func (s *Server) handleThemeSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, err := s.settingsRepo.GetThemeConfig(s.crypto)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, cfg)

	case http.MethodPost:
		var req model.ThemeConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析主题配置失败")
			return
		}
		for _, pack := range req.CustomPacks {
			if err := validateSafeCustomCSS(pack.CustomCSS); err != nil {
				s.writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		if strings.TrimSpace(req.ActiveThemeID) == "" {
			req.ActiveThemeID = "apple-glass"
		}
		if err := s.settingsRepo.SaveThemeConfig(&req, s.crypto); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, req)

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func validateSafeCustomCSS(css string) error {
	if strings.TrimSpace(css) == "" {
		return nil
	}
	lower := strings.ToLower(css)
	for _, forbidden := range []string{"</style", "@import", "javascript:", "expression("} {
		if strings.Contains(lower, forbidden) {
			return fmt.Errorf("自定义 CSS 包含不安全语法 %q，已拒绝保存", forbidden)
		}
	}
	return nil
}
