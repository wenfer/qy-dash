package probe

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"qy-dash/internal/model"
)

func TestGFWChecker_DualStackBlockedV4NormalV6(t *testing.T) {
	// Mock domestic probe server
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.URL.Query().Get("host")
		w.Header().Set("Content-Type", "application/json")
		if host == "198.51.100.1" {
			// IPv4 is blocked in China
			_ = json.NewEncoder(w).Encode(DomesticProbeResponse{
				Open:   false,
				Status: "timeout",
			})
		} else if host == "2001:db8::1" {
			// IPv6 is normal in China
			_ = json.NewEncoder(w).Encode(DomesticProbeResponse{
				Open:      true,
				Status:    "open",
				LatencyMs: 38.5,
			})
		} else {
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	portChecker := NewPortChecker()
	// Mock overseas dialing: both v4 and v6 ports are open overseas
	portChecker.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		server, client := net.Pipe()
		go func() {
			_ = server.Close()
		}()
		return client, nil
	}

	checker := NewGFWChecker(portChecker)

	srv := &model.Server{
		ID:           "srv-1",
		NetworkType:  model.NetworkTypeDualStack,
		DetectedIPv4: "198.51.100.1",
		DetectedIPv6: "2001:db8::1",
	}
	nodes := []*model.XrayNode{
		{ListenPort: 443},
	}

	res := checker.CheckServer(context.Background(), srv, nodes, ts.URL)
	if res.V4Result == nil || res.V6Result == nil {
		t.Fatalf("expected both V4 and V6 results, got v4=%v, v6=%v", res.V4Result, res.V6Result)
	}

	if res.V4Result.Status != model.GFWStatusBlocked {
		t.Errorf("expected IPv4 status %v, got %v", model.GFWStatusBlocked, res.V4Result.Status)
	}
	if !res.V4Result.OverseasOpen {
		t.Errorf("expected IPv4 OverseasOpen to be true")
	}

	if res.V6Result.Status != model.GFWStatusNormal {
		t.Errorf("expected IPv6 status %v, got %v", model.GFWStatusNormal, res.V6Result.Status)
	}
	if !res.V6Result.OverseasOpen {
		t.Errorf("expected IPv6 OverseasOpen to be true")
	}
}

func TestGFWChecker_OverseasClosed(t *testing.T) {
	portChecker := NewPortChecker()
	// Mock overseas dialing: connection refused
	portChecker.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Err: &net.AddrError{Err: "connection refused"}}
	}

	checker := NewGFWChecker(portChecker)

	srv := &model.Server{
		ID:           "srv-2",
		NetworkType:  model.NetworkTypeIPv4Only,
		DetectedIPv4: "198.51.100.2",
	}

	res := checker.CheckServer(context.Background(), srv, nil, "")
	if res.V4Result == nil {
		t.Fatalf("expected V4 result")
	}
	if res.V4Result.OverseasOpen {
		t.Errorf("expected OverseasOpen to be false")
	}
	if res.V4Result.Status != model.GFWStatusUnknown {
		t.Errorf("expected GFWStatusUnknown when overseas is down, got %v", res.V4Result.Status)
	}
}
