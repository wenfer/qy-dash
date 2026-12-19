package server

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"qy-dash/internal/model"
)

// GET & PUT /api/v1/ddns
//
// Reads or updates the IP auto-maintenance configuration.
func (s *Server) handleDDNSConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, managed, err := s.ddnsManager.Status(r.Context())
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"enabled":          cfg.Enabled,
			"interval":         int(cfg.Interval.Seconds()),
			"last_sync_at":     cfg.LastSyncAt,
			"last_result":      cfg.LastResult,
			"managed_nodes":    managed,
			"min_interval":     int(model.MinDDNSInterval.Seconds()),
			"max_interval":     int(model.MaxDDNSInterval.Seconds()),
			"default_interval": int(model.DefaultDDNSInterval.Seconds()),
		})

	case http.MethodPut, http.MethodPost:
		var req struct {
			Enabled      bool `json:"enabled"`
			IntervalSecs int  `json:"interval"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
			return
		}

		cfg := model.DDNSConfig{
			Enabled:  req.Enabled,
			Interval: time.Duration(req.IntervalSecs) * time.Second,
		}
		// Enabling without a usable Cloudflare binding would silently never work,
		// so fail fast with an actionable message instead.
		if cfg.Enabled {
			cfCfg, err := s.settingsRepo.GetCloudflare(s.crypto)
			if err != nil || cfCfg == nil || cfCfg.APIToken == "" {
				s.writeError(w, http.StatusBadRequest,
					"启用前请先完成 Cloudflare 绑定（API Token），否则 IP 变更无法自动同步")
				return
			}
		}

		if err := s.ddnsManager.SaveConfig(r.Context(), cfg); err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}

		status, managed, err := s.ddnsManager.Status(r.Context())
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		msg := "IP 自动维护已关闭"
		if status.Enabled {
			msg = "IP 自动维护已启用"
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"message":       msg,
			"enabled":       status.Enabled,
			"interval":      int(status.Interval.Seconds()),
			"managed_nodes": managed,
		})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// POST /api/v1/ddns/sync
//
// Runs one reconciliation pass immediately. Optionally scoped to a single node
// via ?server_id=..., which is what the per-node "同步解析" button uses.
func (s *Server) handleDDNSSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	serverID := r.URL.Query().Get("server_id")

	// Bound generously: the propagation check intentionally waits and retries.
	s.extendWriteDeadline(w, 2*time.Minute)
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()

	if serverID != "" {
		outcome, err := s.ddnsManager.SyncServerForce(ctx, serverID)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if outcome == nil {
			s.writeJSON(w, http.StatusOK, map[string]any{
				"message": "该节点未绑定域名，无需同步解析",
				"changed": false,
			})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"changed": outcome.Changed,
			"outcome": outcome,
		})
		return
	}

	outcomes, err := s.ddnsManager.SweepForce(ctx)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	changed, failed := 0, 0
	for _, o := range outcomes {
		if o.Error != "" {
			failed++
		} else if o.Changed {
			changed++
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"checked":  len(outcomes),
		"changed":  changed,
		"failed":   failed,
		"outcomes": outcomes,
	})
}

// notifyDDNSChange is wired as the manager's change hook so status updates can
// be surfaced without waiting for the next poll.
func (s *Server) notifyDDNSChange(cfg *model.DDNSConfig) {
	// Reserved for future WebSocket push; the status endpoint already reflects
	// the latest sweep, so no action is required here.
	_ = cfg
}
