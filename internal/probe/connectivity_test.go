package probe

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/model"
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

	ports, err := checker.inspectListening(mockRunner)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ports[model.PortTarget{Port: 22, Protocol: "tcp"}] {
		t.Fatalf("expected port 22 to be listening")
	}
	if !ports[model.PortTarget{Port: 443, Protocol: "tcp"}] {
		t.Fatalf("expected port 443 to be listening")
	}
	if !ports[model.PortTarget{Port: 2026, Protocol: "tcp"}] {
		t.Fatalf("expected port 2026 to be listening")
	}
	if ports[model.PortTarget{Port: 80, Protocol: "tcp"}] {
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
	resp := checker.CheckHostTargets(ctx, "1.2.3.4", []model.PortTarget{
		{Port: 443, Protocol: "tcp"},
		{Port: 8080, Protocol: "tcp"},
	}, 1*time.Second, mockRunner)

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

func TestQUICUDPResponseAndSilence(t *testing.T) {
	for _, mode := range []string{"version-negotiation", "wrong-connection-id", "silence"} {
		t.Run(mode, func(t *testing.T) {
			conn, err := net.ListenPacket("udp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			done := make(chan struct{})
			go func() {
				defer close(done)
				request := make([]byte, 2048)
				n, addr, err := conn.ReadFrom(request)
				if err != nil || n != 1200 || mode == "silence" {
					return
				}
				response := make([]byte, 43)
				response[0], response[5], response[22], response[42] = 0x80, 16, 16, 1
				copy(response[6:22], request[23:39])
				copy(response[23:39], request[6:22])
				if mode == "wrong-connection-id" {
					response[6] ^= 1
				}
				_, _ = conn.WriteTo(response, addr)
			}()
			port := conn.LocalAddr().(*net.UDPAddr).Port
			result := NewPortChecker().CheckUDPPort(t.Context(), "127.0.0.1", port, 80*time.Millisecond)
			<-done
			want := "unconfirmed"
			if mode == "version-negotiation" {
				want = "open"
			}
			if result.Protocol != "udp" || result.Status != want {
				t.Fatalf("got %+v, want %s", result, want)
			}
		})
	}
}

func TestListeningIsTransportAwareAndParsesProcHex(t *testing.T) {
	for _, output := range []string{
		"QY_TCP\nLISTEN 0 128 [::]:443 [::]:*\nQY_UDP\nUNCONN 0 0 0.0.0.0:8443 0.0.0.0:*",
		"QY_TCP\ntcp6 0 0 :::443 :::* LISTEN\nQY_UDP\nudp 0 0 0.0.0.0:8443 0.0.0.0:*",
		"QY_TCP\n0: 00000000:01BB 00000000:0000 0A\nQY_UDP\n1: 00000000:20FB 00000000:0000 07",
	} {
		got, err := NewPortChecker().inspectListening(func(string) (string, error) { return output, nil })
		if err != nil {
			t.Fatal(err)
		}
		if !got[model.PortTarget{Protocol: "tcp", Port: 443}] || !got[model.PortTarget{Protocol: "udp", Port: 8443}] || len(got) != 2 {
			t.Fatalf("wrong endpoints: %v", got)
		}
	}
}

func TestSameNumberTCPAndUDPRemainSeparate(t *testing.T) {
	// A failed TCP dial must not suppress the UDP result for the same port.
	checker := NewPortChecker()
	checker.DialContext = func(_ context.Context, network, address string) (net.Conn, error) {
		return nil, errors.New("connection refused")
	}
	resp := checker.CheckHostTargets(t.Context(), "127.0.0.1", []model.PortTarget{{Protocol: "tcp", Port: 443}, {Protocol: "udp", Port: 443}}, time.Second, func(string) (string, error) { return "QY_TCP\nQY_UDP\nUNCONN 0 0 [::]:443 [::]:*", nil })
	if len(resp.Results) != 2 {
		t.Fatalf("lost transport: %+v", resp.Results)
	}
	for _, result := range resp.Results {
		if result.LocalListen == nil || *result.LocalListen != (result.Protocol == "udp") {
			t.Fatalf("crossed local listening status: %+v", result)
		}
	}
}
