package server

import (
	"encoding/json"
	"net/http"

	"qy-dash/internal/model"
)

// GET & POST /api/v1/notifications
func (s *Server) handleNotifications(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, err := s.notifyManager.GetConfig()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, "获取通知配置失败: "+err.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, cfg)

	case http.MethodPost:
		var cfg model.NotificationConfig
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			s.writeError(w, http.StatusBadRequest, "解析通知配置参数失败: "+err.Error())
			return
		}

		if err := s.notifyManager.SaveConfig(&cfg); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		s.writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"message": "通知配置保存成功",
			"config":  cfg,
		})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// POST /api/v1/notifications/test
func (s *Server) handleNotificationTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req model.NotificationTestRequest
	if r.Body != nil && r.ContentLength > 0 {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}

	res, err := s.notifyManager.SendTest(r.Context(), req)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "发送测试通知失败: "+err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, res)
}
