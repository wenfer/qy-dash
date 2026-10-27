package server

import (
	"context"
	"net/http"
	"time"
)

// handleRouteTest handles GET & POST /api/v1/servers/:id/route-test
func (s *Server) handleRouteTest(w http.ResponseWriter, r *http.Request, serverID string) {
	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "服务器不存在")
		return
	}

	switch r.Method {
	case http.MethodGet:
		if cached, ok := s.routeCache.Load(serverID); ok {
			s.writeJSON(w, http.StatusOK, cached)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"tested": false})

	case http.MethodPost:
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		defer cancel()

		runner, rawCred, err := s.getRunnerAndCred(ctx, srv)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		res, err := s.routeTester.RunTest(ctx, srv, rawCred, runner)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, "执行线路测试失败: "+err.Error())
			return
		}

		s.routeCache.Store(serverID, res)
		s.writeJSON(w, http.StatusOK, res)

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}
