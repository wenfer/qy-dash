package server

import (
	"net/http"
	"strconv"
	"strings"
)

// handleMCP dispatches public Model Context Protocol requests
func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if s.mcpRateLimiter != nil {
		if allowed, retryAfter := s.mcpRateLimiter.allow(s.getClientIP(r)); !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			s.writeError(w, http.StatusTooManyRequests, "请求过于频繁，请稍后再试")
			return
		}
	}
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	}
	path := strings.TrimPrefix(r.URL.Path, "/mcp/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		s.writeError(w, http.StatusBadRequest, "缺少 MCP 访问令牌")
		return
	}
	plainToken := parts[0]
	s.mcpHandler.HandleMCPRequest(w, r, plainToken)
}
