package server

import (
	"net/http"
	"strings"
)

// handleMCP dispatches public Model Context Protocol requests
func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/mcp/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		s.writeError(w, http.StatusBadRequest, "缺少 MCP 访问令牌")
		return
	}
	plainToken := parts[0]
	s.mcpHandler.HandleMCPRequest(w, r, plainToken)
}
