package probe

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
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
	checker.HTTPClient = ts.Client()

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

func TestGFWChecker_WithoutDomesticProbeReturnsUnknownNotNormal(t *testing.T) {
	portChecker := NewPortChecker()
	portChecker.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		server, client := net.Pipe()
		go func() { _ = server.Close() }()
		return client, nil
	}

	checker := NewGFWChecker(portChecker)
	srv := &model.Server{
		ID:           "srv-no-domestic",
		NetworkType:  model.NetworkTypeIPv4Only,
		DetectedIPv4: "198.51.100.3",
	}
	nodes := []*model.XrayNode{
		{Protocol: model.ProtocolVLESSReality, Transport: "tcp", ListenPort: 53367},
	}

	res := checker.CheckServer(context.Background(), srv, nodes, "")
	if res.V4Result == nil {
		t.Fatalf("expected V4Result")
	}
	if !res.V4Result.OverseasOpen {
		t.Errorf("expected OverseasOpen=true")
	}
	if res.V4Result.Status != model.GFWStatusUnknown {
		t.Errorf("expected status unknown without domestic probe, got %v", res.V4Result.Status)
	}
}

func TestGFWChecker_FiltersUDPAndChecksAllTCPPorts(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		port := r.URL.Query().Get("port")
		w.Header().Set("Content-Type", "application/json")
		if port == "53367" {
			// Second TCP port is blocked in China
			_ = json.NewEncoder(w).Encode(DomesticProbeResponse{Open: false, Status: "timeout"})
		} else {
			_ = json.NewEncoder(w).Encode(DomesticProbeResponse{Open: true, Status: "open", LatencyMs: 42})
		}
	}))
	defer ts.Close()

	portChecker := NewPortChecker()
	portChecker.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		server, client := net.Pipe()
		go func() { _ = server.Close() }()
		return client, nil
	}

	checker := NewGFWChecker(portChecker)
	checker.HTTPClient = ts.Client()
	srv := &model.Server{
		ID:           "srv-multi",
		NetworkType:  model.NetworkTypeIPv4Only,
		DetectedIPv4: "198.51.100.4",
		SSHPort:      22,
	}
	nodes := []*model.XrayNode{
		{Protocol: model.ProtocolHysteria2, Transport: "udp-quic", ListenPort: 53302},
		{Protocol: model.ProtocolVLESSReality, Transport: "tcp", ListenPort: 443},
		{Protocol: model.ProtocolVLESSReality, Transport: "tcp", ListenPort: 53367},
	}

	res := checker.CheckServer(context.Background(), srv, nodes, ts.URL)
	if len(res.UDPPortsSkipped) != 1 || res.UDPPortsSkipped[0] != 53302 {
		t.Fatalf("expected UDP port 53302 skipped, got %v", res.UDPPortsSkipped)
	}
	if len(res.PortsChecked) != 2 || res.PortsChecked[0] != 443 || res.PortsChecked[1] != 53367 {
		t.Fatalf("expected TCP ports [443, 53367] checked, got %v", res.PortsChecked)
	}
	if res.V4Result == nil {
		t.Fatalf("expected V4Result")
	}
	if res.V4Result.Status != model.GFWStatusBlocked {
		t.Errorf("expected blocked because port 53367 is blocked in China, got %v", res.V4Result.Status)
	}
	if len(res.V4Result.PortResults) != 2 {
		t.Errorf("expected 2 per-port results, got %d", len(res.V4Result.PortResults))
	}
}

func TestGFWChecker_UDPOnlyFallsBackToSSHPort(t *testing.T) {
	portChecker := NewPortChecker()
	portChecker.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		server, client := net.Pipe()
		go func() { _ = server.Close() }()
		return client, nil
	}

	checker := NewGFWChecker(portChecker)
	srv := &model.Server{
		ID:           "srv-udp-only",
		NetworkType:  model.NetworkTypeIPv4Only,
		DetectedIPv4: "198.51.100.5",
		SSHPort:      2222,
	}
	nodes := []*model.XrayNode{
		{Protocol: model.ProtocolHysteria2, Transport: "udp-quic", ListenPort: 53302},
	}

	res := checker.CheckServer(context.Background(), srv, nodes, "")
	if len(res.UDPPortsSkipped) != 1 || res.UDPPortsSkipped[0] != 53302 {
		t.Fatalf("expected UDP port 53302 skipped, got %v", res.UDPPortsSkipped)
	}
	if len(res.PortsChecked) != 1 || res.PortsChecked[0] != 2222 {
		t.Fatalf("expected fallback to SSH port 2222, got %v", res.PortsChecked)
	}
}

func TestGFWChecker_BlocksLoopbackSSRFByDefault(t *testing.T) {
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(DomesticProbeResponse{Open: true, Status: "open"})
	}))
	defer ts.Close()

	portChecker := NewPortChecker()
	portChecker.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		server, client := net.Pipe()
		go func() { _ = server.Close() }()
		return client, nil
	}

	checker := NewGFWChecker(portChecker)
	srv := &model.Server{
		ID:           "srv-ssrf",
		NetworkType:  model.NetworkTypeIPv4Only,
		DetectedIPv4: "198.51.100.10",
	}
	nodes := []*model.XrayNode{{Protocol: model.ProtocolVLESSReality, Transport: "tcp", ListenPort: 443}}

	res := checker.CheckServer(context.Background(), srv, nodes, ts.URL)
	if hits.Load() != 0 {
		t.Fatalf("default GFWChecker HTTPClient must block loopback SSRF, got %d hits", hits.Load())
	}
	if res.V4Result == nil || res.V4Result.ChinaOpen != nil {
		t.Fatalf("expected ChinaOpen to remain nil when domestic probe URL is blocked, got %+v", res.V4Result)
	}
}
