package server

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// handleGeoResolveAll 手动触发一轮地理解析。
//
// 存在的意义：后台巡检间隔是 6 小时（低频以保护 GeoIP 配额），
// 而用户刚纳管一台新机器后希望能立刻看到国旗。手动触发是明确的人为动作，
// 允许立即查询。
//
// 批量而非逐台：前端往往需要刷新全部节点，逐台调用会造成 N+1 请求。
//
// 路由：POST /api/v1/servers-geo/resolve
func (s *Server) handleGeoResolveAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	// 给整轮解析一个上界：单台内部已有 5s 超时，
	// 这里再兜一层，避免大量节点时请求悬挂过久。
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	resolved, err := s.geoResolver.ResolveAll(ctx)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "地理解析失败: "+err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"resolved": resolved,
		"message":  geoResolveMessage(resolved),
	})
}

// geoResolveMessage 生成用户可读的结果描述。
func geoResolveMessage(n int) string {
	switch {
	case n == 0:
		return "所有节点均已是最新，无需查询"
	case n == 1:
		return "已解析 1 个节点"
	default:
		return fmt.Sprintf("已解析 %d 个节点", n)
	}
}
