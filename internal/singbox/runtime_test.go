package singbox

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/proxy"

	"qy-dash/internal/probe"
	"qy-dash/internal/xray"
)

// Opt-in real-core test: validates generated configurations with the release
// binary, probes real QUIC responses, then authenticates HY2 through a client.
func TestSingBoxRuntimeMatrix(t *testing.T) {
	binary := os.Getenv("QY_TEST_SINGBOX_BINARY")
	if binary == "" {
		t.Skip("set QY_TEST_SINGBOX_BINARY to run real sing-box integration")
	}
	certServer := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	cert := certServer.TLS.Certificates[0]
	certServer.Close()
	certFile, keyFile := filepath.Join(t.TempDir(), "cert.pem"), filepath.Join(t.TempDir(), "key.pem")
	writeTestCertificate(t, cert, certFile, keyFile)
	key, err := xray.GenerateRealityKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hy2-authenticated-through-proxy"))
	}))
	defer target.Close()
	for _, mode := range []string{"tcp", "udp", "dual"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			tcpPort, udpPort := freePort(t), freePort(t)
			opts := ConfigOptions{}
			if mode != "udp" {
				opts.Reality = &RealityInboundOptions{Port: tcpPort, UUID: xray.GenerateUUID(), PrivateKey: key.PrivateKey, ShortID: "abcd1234", ServerName: "www.yahoo.com"}
			}
			if mode != "tcp" {
				opts.Hysteria = &Hysteria2InboundOptions{Port: udpPort, Password: "runtime-password", ServerName: "localhost", CertificatePath: certFile, KeyPath: keyFile}
			}
			config, err := GenerateConfig(opts)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "server.json")
			if err := os.WriteFile(path, []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(binary, "check", "-c", path).CombinedOutput(); err != nil {
				t.Fatalf("server config rejected: %s %v", out, err)
			}
			stop := startTestCore(t, binary, path, filepath.Join(dir, "server.log"))
			defer stop()
			if mode != "udp" {
				waitTCP(t, tcpPort)
			}
			if mode != "tcp" {
				checker := probe.NewPortChecker()
				var resultStatus string
				for i := 0; i < 20; i++ {
					result := checker.CheckUDPPort(t.Context(), "127.0.0.1", udpPort, 150*time.Millisecond)
					resultStatus = result.Status
					if resultStatus == "open" {
						break
					}
					time.Sleep(20 * time.Millisecond)
				}
				if resultStatus != "open" {
					logs, _ := os.ReadFile(filepath.Join(dir, "server.log"))
					t.Fatalf("QUIC probe did not receive version negotiation: %s, %s", resultStatus, logs)
				}
				socksPort := freePort(t)
				client := map[string]any{"log": map[string]any{"level": "warn"}, "inbounds": []any{map[string]any{"type": "socks", "listen": "127.0.0.1", "listen_port": socksPort}}, "outbounds": []any{map[string]any{"type": "hysteria2", "server": "127.0.0.1", "server_port": udpPort, "password": "runtime-password", "tls": map[string]any{"enabled": true, "server_name": "localhost", "insecure": true}}}}
				data, _ := json.Marshal(client)
				clientPath := filepath.Join(dir, "client.json")
				_ = os.WriteFile(clientPath, data, 0600)
				stopClient := startTestCore(t, binary, clientPath, filepath.Join(dir, "client.log"))
				defer stopClient()
				waitTCP(t, socksPort)
				dialer, err := proxy.SOCKS5("tcp", fmt.Sprintf("127.0.0.1:%d", socksPort), nil, proxy.Direct)
				if err != nil {
					t.Fatal(err)
				}
				transport := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
					return dialer.(proxy.ContextDialer).DialContext(ctx, network, address)
				}}
				defer transport.CloseIdleConnections()
				clientHTTP := &http.Client{Transport: transport, Timeout: 5 * time.Second}
				response, err := clientHTTP.Get(target.URL)
				if err != nil {
					logs, _ := os.ReadFile(filepath.Join(dir, "client.log"))
					t.Fatalf("HY2 auth/proxy failed: %v %s", err, logs)
				}
				defer response.Body.Close()
				body, _ := io.ReadAll(response.Body)
				if !strings.Contains(string(body), "hy2-authenticated-through-proxy") {
					t.Fatalf("wrong HY2 response: %s", body)
				}
			}
		})
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return p
}
func waitTCP(t *testing.T, port int) {
	t.Helper()
	for i := 0; i < 100; i++ {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 50*time.Millisecond)
		if err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("core did not listen on %d", port)
}
func startTestCore(t *testing.T, binary, path, logPath string) func() {
	t.Helper()
	log, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "run", "-c", path)
	cmd.Stdout = log
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return func() { _ = cmd.Process.Kill(); _ = cmd.Wait(); _ = log.Close() }
}

func writeTestCertificate(t *testing.T, cert tls.Certificate, certFile, keyFile string) {
	t.Helper()
	private, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), 0600); err != nil {
		t.Fatal(err)
	}
}
