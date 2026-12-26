package subscriber

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"io"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/model"
)

func mockTLSSertificate(t *testing.T) tls.Certificate {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "mock-trojan-probe"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost", "www.google.com", "www.youtube.com"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
}

type mockTrojanServer struct {
	port        int
	password    string
	cert        tls.Certificate
	googleResp  string
	youtubeResp string
}

func startMockTrojanServer(t *testing.T, password, googleResp, youtubeResp string) *mockTrojanServer {
	t.Helper()
	cert := mockTLSSertificate(t)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := &mockTrojanServer{
		port:        ln.Addr().(*net.TCPAddr).Port,
		password:    password,
		cert:        cert,
		googleResp:  googleResp,
		youtubeResp: youtubeResp,
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go srv.serve(conn)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return srv
}

func (s *mockTrojanServer) serve(conn net.Conn) {
	defer conn.Close()
	tlsConn, ok := conn.(*tls.Conn)
	if !ok {
		return
	}
	if err := tlsConn.Handshake(); err != nil {
		return
	}
	// 标准 Trojan 请求：hex(SHA224(password)) + CRLF + CMD(0x01) + ATYP + DST.ADDR + DST.PORT + CRLF + Payload
	// 使用精确读取，避免 bufio 预读掉 0-RTT 的内层 TLS ClientHello 字节
	auth := make([]byte, 56)
	if _, err := io.ReadFull(tlsConn, auth); err != nil {
		return
	}
	crlf := make([]byte, 2)
	if _, err := io.ReadFull(tlsConn, crlf); err != nil {
		return
	}
	if string(auth) != trojanAuthHash(s.password) || string(crlf) != "\r\n" {
		return
	}
	cmdAtyp := make([]byte, 2)
	if _, err := io.ReadFull(tlsConn, cmdAtyp); err != nil || cmdAtyp[0] != 0x01 {
		return
	}
	var host string
	switch cmdAtyp[1] {
	case 0x01:
		ip := make([]byte, 4)
		if _, err := io.ReadFull(tlsConn, ip); err != nil {
			return
		}
		host = net.IP(ip).String()
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(tlsConn, l[:]); err != nil {
			return
		}
		h := make([]byte, l[0])
		if _, err := io.ReadFull(tlsConn, h); err != nil {
			return
		}
		host = string(h)
	case 0x04:
		ip := make([]byte, 16)
		if _, err := io.ReadFull(tlsConn, ip); err != nil {
			return
		}
		host = net.IP(ip).String()
	default:
		return
	}
	port := make([]byte, 2)
	if _, err := io.ReadFull(tlsConn, port); err != nil {
		return
	}
	tail := make([]byte, 2)
	if _, err := io.ReadFull(tlsConn, tail); err != nil || string(tail) != "\r\n" {
		return
	}
	// 标准 Trojan 为 0-RTT 无响应头协议，服务端不回任何握手包

	// 内层 TLS（客户端经隧道访问 Google / YouTube）
	inner := tls.Server(tlsConn, &tls.Config{Certificates: []tls.Certificate{s.cert}})
	if err := inner.Handshake(); err != nil {
		return
	}
	defer inner.Close()
	// 读出 HTTP 请求头
	for {
		line, err := readLine(inner)
		if err != nil || line == "" {
			break
		}
	}
	switch host {
	case "www.google.com":
		_, _ = io.WriteString(inner, s.googleResp)
	case "www.youtube.com":
		_, _ = io.WriteString(inner, s.youtubeResp)
	}
}

func readLine(r io.Reader) (string, error) {
	var line []byte
	var b [1]byte
	for len(line) < 8192 {
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return "", err
		}
		line = append(line, b[0])
		if b[0] == '\n' {
			return strings.TrimRight(string(line), "\r\n"), nil
		}
	}
	return "", io.ErrUnexpectedEOF
}

func TestTrojanAuthHash(t *testing.T) {
	got := trojanAuthHash("03mwDnNxOmIc7GJvjb")
	if len(got) != 56 {
		t.Fatalf("Trojan 认证头应为 56 字节 hex，实际 %d", len(got))
	}
	if _, err := hex.DecodeString(got); err != nil {
		t.Fatalf("Trojan 认证头非合法 hex: %v", err)
	}
	if got == trojanAuthHash("other-password") {
		t.Fatal("不同密码不应产生相同认证头")
	}
}

func injectTrojanTestRootCA(t *testing.T, srv *mockTrojanServer) {
	t.Helper()
	cert, err := x509.ParseCertificate(srv.cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	prev := trojanInnerRootCAs
	trojanInnerRootCAs = pool
	t.Cleanup(func() { trojanInnerRootCAs = prev })
}

func TestIsGoogleSongzhongRedirect(t *testing.T) {
	cases := []struct {
		loc     string
		country string
		want    bool
	}{
		{"https://www.google.com.hk/?gws_rd=ssl", "US", true},
		{"https://www.google.com.hk/", "HK", false}, // 物理归属 HK 访问香港站不算送中
		{"https://www.google.cn/", "HK", true},      // google.cn 无条件送中
		{"https://www.google.cn/", "US", true},
		{"http://www.google.com.hk/generate_204", "US", true},
		{"https://www.google.com/", "US", false},
		{"", "US", false},
	}
	for _, tc := range cases {
		if got := isGoogleSongzhongRedirect(tc.loc, tc.country); got != tc.want {
			t.Errorf("isGoogleSongzhongRedirect(%q, %q) = %v, want %v", tc.loc, tc.country, got, tc.want)
		}
	}
}

func TestClassifyGoogleSongzhong(t *testing.T) {
	cases := []struct {
		name      string
		res       *googleRegionProbeResult
		country   string
		want      bool
		wantInMsg string
	}{
		{
			name:      "Google 重定向至香港站且物理 IP 为美国",
			res:       &googleRegionProbeResult{GoogleLocation: "https://www.google.com.hk/"},
			country:   "US",
			want:      true,
			wantInMsg: "重定向至",
		},
		{
			name:      "物理 IP 本身在香港，重定向至香港站不算送中",
			res:       &googleRegionProbeResult{GoogleLocation: "https://www.google.com.hk/"},
			country:   "HK",
			want:      false,
			wantInMsg: "正常",
		},
		{
			name:      "YouTube 地区为 CN",
			res:       &googleRegionProbeResult{YouTubeGL: "CN"},
			country:   "US",
			want:      true,
			wantInMsg: "Region: CN",
		},
		{
			name:      "YouTube Premium 地区不支持且物理 IP 非 CN",
			res:       &googleRegionProbeResult{YouTubeUnavail: true},
			country:   "US",
			want:      true,
			wantInMsg: "Premium",
		},
		{
			name:      "Google 与 YouTube 均正常",
			res:       &googleRegionProbeResult{GoogleLocation: "https://www.google.com/", YouTubeGL: "US"},
			country:   "US",
			want:      false,
			wantInMsg: "正常",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := classifyGoogleSongzhong(tc.res, tc.country)
			if got != tc.want {
				t.Errorf("classifyGoogleSongzhong() = %v, want %v (reason=%s)", got, tc.want, reason)
			}
			if !strings.Contains(reason, tc.wantInMsg) {
				t.Errorf("reason %q 不含 %q", reason, tc.wantInMsg)
			}
		})
	}
}

func TestProbeTrojanSongzhong(t *testing.T) {
	const password = "03mwDnNxOmIc7GJvjb"
	okGoogle := "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n"
	ytResp := func(gl string) string {
		return "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\n<html>\"INNERTUBE_CONTEXT_GL\":\"" + gl + "\"</html>"
	}
	cases := []struct {
		name        string
		googleResp  string
		youtubeResp string
		want        bool
	}{
		{
			name:        "Google 重定向 HK 判定送中",
			googleResp:  "HTTP/1.1 302 Found\r\nLocation: https://www.google.com.hk/\r\nContent-Length: 0\r\n\r\n",
			youtubeResp: ytResp("US"),
			want:        true,
		},
		{
			name:        "Google 重定向 CN 判定送中",
			googleResp:  "HTTP/1.1 302 Found\r\nLocation: https://www.google.cn/\r\nContent-Length: 0\r\n\r\n",
			youtubeResp: ytResp("US"),
			want:        true,
		},
		{
			name:        "YouTube 地区 CN 判定送中",
			googleResp:  okGoogle,
			youtubeResp: ytResp("CN"),
			want:        true,
		},
		{
			name:        "正常美国节点不误判",
			googleResp:  okGoogle,
			youtubeResp: ytResp("US"),
			want:        false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := startMockTrojanServer(t, password, tc.googleResp, tc.youtubeResp)
			injectTrojanTestRootCA(t, srv)
			node := model.ProxyNode{
				Protocol: "trojan",
				Name:     "美国-US-3-流量倍率:1.0",
				Host:     "127.0.0.1",
				Port:     srv.port,
				Params:   map[string]string{"password": password},
			}
			got, reason, err := ProbeTrojanSongzhong(context.Background(), node)
			if err != nil {
				t.Fatalf("ProbeTrojanSongzhong 返回错误: %v", err)
			}
			if got != tc.want {
				t.Errorf("ProbeTrojanSongzhong() = %v, want %v (reason=%s)", got, tc.want, reason)
			}
		})
	}
}

func TestProbeTrojanSongzhongWrongPassword(t *testing.T) {
	srv := startMockTrojanServer(t, "correct-password",
		"HTTP/1.1 302 Found\r\nLocation: https://www.google.com.hk/\r\nContent-Length: 0\r\n\r\n",
		"HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
	injectTrojanTestRootCA(t, srv)
	node := model.ProxyNode{
		Protocol: "trojan",
		Host:     "127.0.0.1",
		Port:     srv.port,
		Params:   map[string]string{"password": "wrong-password"},
	}
	got, _, err := ProbeTrojanSongzhong(context.Background(), node)
	if err == nil {
		t.Fatal("密码错误时不应成功完成隧道探测")
	}
	if got {
		t.Fatal("探测失败时不应误判为送中")
	}
}

func TestProbeTrojanSongzhongSkipsNonTCPTransport(t *testing.T) {
	for _, transport := range []string{"ws", "grpc", "httpupgrade", "h2"} {
		node := model.ProxyNode{
			Protocol: "trojan",
			Host:     "127.0.0.1",
			Port:     443,
			Params:   map[string]string{"password": "pwd", "type": transport},
		}
		_, _, err := ProbeTrojanSongzhong(context.Background(), node)
		if err == nil || !strings.Contains(err.Error(), "非 TCP 传输层") {
			t.Errorf("transport=%q 应跳过原生探测，实际 err=%v", transport, err)
		}
	}
}
