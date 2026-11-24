package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"

	"qy-dash/internal/model"
	"qy-dash/internal/subscriber"
)

// ListAvailableNodes 返回当前在线且可用于代拉的节点清单
func (s *Server) ListAvailableNodes(ctx context.Context) ([]model.AvailableProxyNode, error) {
	if s.serverRepo == nil {
		return nil, nil
	}
	servers, err := s.serverRepo.List()
	if err != nil {
		return nil, err
	}
	var res []model.AvailableProxyNode
	for _, srv := range servers {
		if srv == nil {
			continue
		}
		// 校验 Agent 是否当前在线
		if s.agentHub == nil || s.agentHub.GetAgent(srv.ID) == nil {
			continue
		}
		res = append(res, model.AvailableProxyNode{
			ID:          srv.ID,
			Name:        srv.FormattedNodeName(),
			CountryCode: srv.CountryCode,
			LatencyMs:   float64(srv.PingLatencyMs),
		})
	}

	// 按延迟升序排序 (正值优先，越小越快；-1 或 <=0 排在后面)
	sort.Slice(res, func(i, j int) bool {
		l1, l2 := res[i].LatencyMs, res[j].LatencyMs
		if l1 > 0 && l2 > 0 {
			return l1 < l2
		}
		if l1 > 0 {
			return true
		}
		return false
	})
	return res, nil
}

// FetchViaNode 通过指定的 serverID 节点发起远端 HTTP 拉取
func (s *Server) FetchViaNode(ctx context.Context, serverID, rawURL string, headers map[string]string, etag string, timeoutSec int) (*subscriber.FetchResult, error) {
	if s.agentHub == nil {
		return nil, fmt.Errorf("Agent 控制中心未就绪")
	}

	// 前置校验 URL 合法性
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("解析订阅 URL 失败: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("仅支持 http/https 协议")
	}

	req := &model.RemoteFetchReq{
		URL:        rawURL,
		Headers:    headers,
		ETag:       etag,
		TimeoutSec: timeoutSec,
	}

	resp, err := s.agentHub.FetchRemote(ctx, serverID, req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == http.StatusNotModified {
		return &subscriber.FetchResult{
			NotModified: true,
			ETag:        resp.Headers["ETag"],
			UserInfo:    subscriber.ExtractUserInfoFromHeaderMap(resp.Headers),
		}, nil
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("节点代拉上游返回异常状态码 %d", resp.StatusCode)
	}

	return &subscriber.FetchResult{
		Content:  resp.Body,
		ETag:     resp.Headers["ETag"],
		UserInfo: subscriber.ExtractUserInfoFromHeaderMap(resp.Headers),
	}, nil
}

// FetchWithAutoNode 自动挑选当前可用节点池中的最佳节点进行代拉，失败时支持候选节点重试
func (s *Server) FetchWithAutoNode(ctx context.Context, rawURL string, headers map[string]string, etag string, timeoutSec int) (*subscriber.FetchResult, error) {
	nodes, err := s.ListAvailableNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("查询可用代拉节点失败: %w", err)
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("当前没有在线的可用探针节点")
	}

	// 轮询候选节点重试（最多尝试 3 个最优节点）
	maxTries := 3
	if len(nodes) < maxTries {
		maxTries = len(nodes)
	}

	var lastErr error
	for i := 0; i < maxTries; i++ {
		candidate := nodes[i]
		res, ferr := s.FetchViaNode(ctx, candidate.ID, rawURL, headers, etag, timeoutSec)
		if ferr == nil {
			return res, nil
		}
		lastErr = fmt.Errorf("候选节点 %s (%s) 代拉失败: %w", candidate.Name, candidate.ID, ferr)
	}
	return nil, lastErr
}
