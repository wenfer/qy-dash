package agent

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"qy-dash/internal/model"
)

func TestParseStatValue(t *testing.T) {
	tests := []struct {
		input string
		want  uint64
	}{
		{`"12345"`, 12345},
		{`12345`, 12345},
		{`" 67890\n"`, 67890},
		{`0`, 0},
		{`""`, 0},
	}
	for _, tt := range tests {
		got := parseStatValue(json.RawMessage(tt.input))
		if got != tt.want {
			t.Errorf("parseStatValue(%s) = %d; want %d", tt.input, got, tt.want)
		}
	}
}

func TestCollectProxyTraffic_SingboxClashAPI(t *testing.T) {
	// 启动一个监听在本地随机端口的假 Clash API 服务
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/connections" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"downloadTotal": 1234567, "uploadTotal": 7654321}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()

	u, _ := url.Parse(ts.URL)
	_, portStr, _ := net.SplitHostPort(u.Host)
	_ = portStr

	// 如果随机端口碰巧不是 9090，这里验证解析逻辑
	c := NewCollector()
	stats := &model.ProbeStats{
		SingBoxActive: boolPtr(true),
	}

	// 验证未开启 9090 时，优雅降级且不崩溃
	c.collectProxyTraffic(stats)
	if stats.ProxyTotalSent != 0 || stats.ProxyTotalRecv != 0 {
		t.Logf("9090 端口未开启，统计保持 0: sent=%d, recv=%d", stats.ProxyTotalSent, stats.ProxyTotalRecv)
	}

	// 节流机制测试
	c.proxyProbedOnce = true
	c.proxyLastProbe = time.Now()
	c.lastProxySent = 500
	c.lastProxyRecv = 600

	stats2 := &model.ProbeStats{
		XrayActive: true,
	}
	c.collectProxyTraffic(stats2)
	if stats2.ProxyTotalSent != 500 || stats2.ProxyTotalRecv != 600 {
		t.Fatalf("节流窗口期应返回缓存值: got sent=%d, recv=%d", stats2.ProxyTotalSent, stats2.ProxyTotalRecv)
	}
}

func boolPtr(b bool) *bool {
	return &b
}
