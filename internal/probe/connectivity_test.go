package probe

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"qy-xray/internal/model"
)

type mockConn struct {
	net.Conn
}

func (m *mockConn) Close() error {
	return nil
}

func TestCheckPortOpen(t *testing.T) {
	checker := NewPortChecker()
	checker.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return &mockConn{}, nil
	}

	ctx := context.Background()
	res := checker.CheckPort(ctx, "127.0.0.1", 443, 2*time.Second)

	if res.Status != "open" {
		t.Fatalf("expected open, got %s (err: %s)", res.Status, res.Error)
	}
	if res.LatencyMs < 0 {
		t.Fatalf("expected non-negative latency, got %f", res.LatencyMs)
	}
}

func TestCheckPortClosed(t *testing.T) {
	checker := NewPortChecker()
	checker.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return nil, errors.New("connect: connection refused")
	}

	ctx := context.Background()
	res := checker.CheckPort(ctx, "127.0.0.1", 9999, 500*time.Millisecond)

	if res.Status != "closed" {
		t.Fatalf("expected closed, got %s", res.Status)
	}
}

func TestCheckPortTimeout(t *testing.T) {
	checker := NewPortChecker()
	checker.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return nil, errors.New("i/o timeout")
	}

	ctx := context.Background()
	res := checker.CheckPort(ctx, "127.0.0.1", 12345, 500*time.Millisecond)

	if res.Status != "timeout" {
		t.Fatalf("expected timeout, got %s", res.Status)
	}
}

func TestInspectLocalListeningPorts(t *testing.T) {
	checker := NewPortChecker()

	mockRunner := func(script string) (string, error) {
		return `State    Recv-Q Send-Q Local Address:Port Peer Address:PortProcess
LISTEN   0      128          0.0.0.0:22        0.0.0.0:*
LISTEN   0      511          0.0.0.0:443       0.0.0.0:*
LISTEN   0      128        127.0.0.1:2026      0.0.0.0:*
`, nil
	}

	ports, err := checker.InspectLocalListeningPorts(mockRunner)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ports[22] {
		t.Fatalf("expected port 22 to be listening")
	}
	if !ports[443] {
		t.Fatalf("expected port 443 to be listening")
	}
	if !ports[2026] {
		t.Fatalf("expected port 2026 to be listening")
	}
	if ports[80] {
		t.Fatalf("expected port 80 to not be listening")
	}
}

func TestCheckHostPortsSynthesis(t *testing.T) {
	checker := NewPortChecker()
	checker.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if strings.HasSuffix(address, ":443") {
			return &mockConn{}, nil
		}
		return nil, errors.New("connection timeout")
	}

	mockRunner := func(script string) (string, error) {
		return "LISTEN 0 128 0.0.0.0:443 0.0.0.0:*\nLISTEN 0 128 0.0.0.0:8080 0.0.0.0:*\n", nil
	}

	ctx := context.Background()
	resp := checker.CheckHostPorts(ctx, "1.2.3.4", []int{443, 8080}, 1*time.Second, mockRunner)

	if len(resp.Results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(resp.Results))
	}

	var res443, res8080 *model.PortCheckResult
	for _, r := range resp.Results {
		if r.Port == 443 {
			res443 = r
		} else if r.Port == 8080 {
			res8080 = r
		}
	}

	if res443 == nil || res443.Status != "open" {
		t.Fatalf("expected 443 to be open")
	}
	if res443.LocalListen == nil || !*res443.LocalListen {
		t.Fatalf("expected 443 LocalListen=true")
	}

	if res8080 == nil || res8080.Status != "timeout" {
		t.Fatalf("expected 8080 to be timeout")
	}
	if res8080.LocalListen == nil || !*res8080.LocalListen {
		t.Fatalf("expected 8080 LocalListen=true")
	}
	// res8080 is timeout but locally listening -> smart diagnosis should highlight firewall/security group
	if !strings.Contains(res8080.Diagnosis, "安全组") && !strings.Contains(res8080.Diagnosis, "防火墙") {
		t.Fatalf("expected diagnosis to mention firewall/security group, got: %s", res8080.Diagnosis)
	}
}
