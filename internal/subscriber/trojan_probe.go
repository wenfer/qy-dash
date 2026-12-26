package subscriber

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"qy-dash/internal/model"
)

const (
	trojanGoogleProbeTimeout = 6 * time.Second
	trojanGoogleUA           = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36"
)

var (
	ytRegionGLPattern = regexp.MustCompile(`"(?:INNERTUBE_CONTEXT_GL|countryCode|GL)":"([A-Z]{2})"`)
	// trojanInnerRootCAs 仅供单测注入自签根证书；生产为 nil，使用系统根证书校验内层 Google/YouTube TLS。
	trojanInnerRootCAs *x509.CertPool
)

// trojanAuthHash 计算 Trojan 协议认证头 hex(SHA224(password))。
func trojanAuthHash(password string) string {
	sum := sha256.Sum224([]byte(password))
	return hex.EncodeToString(sum[:])
}

// dialTrojanTunnel 建立到 Trojan 节点的 TLS 连接，按标准 Trojan 协议发送
// hex(SHA224(password)) + "\r\n" + CMD(0x01) + ATYP + DST.ADDR + DST.PORT + "\r\n"，
// 返回可直接承载内层 TLS/HTTP 0-RTT 流量的连接。
// 标准 Trojan 无 SOCKS5 前缀、也不返回握手响应，隧道有效性由内层 TLS 握手验证。
func dialTrojanTunnel(ctx context.Context, node model.ProxyNode, targetHost string, targetPort int, timeout time.Duration) (net.Conn, error) {
	host := strings.Trim(strings.TrimSpace(node.Host), "[]")
	password := node.Params["password"]
	if host == "" || node.Port <= 0 || node.Port > 65535 || password == "" {
		return nil, fmt.Errorf("Trojan 节点缺少有效的 host/port/password")
	}
	if targetHost == "" || targetPort <= 0 || targetPort > 65535 {
		return nil, fmt.Errorf("Trojan 隧道目标地址无效")
	}

	sni := paramAny(node.Params, "sni", "servername")
	if strings.TrimSpace(sni) == "" {
		sni = host
	}

	dialer := &net.Dialer{Timeout: timeout}
	rawConn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(node.Port)))
	if err != nil {
		return nil, err
	}
	// Trojan 订阅节点常使用自签证书，此处与 VLESS-Reality 探针一致，仅做隧道连通性验证。
	tlsConn := tls.Client(rawConn, &tls.Config{
		ServerName:         sni,
		InsecureSkipVerify: true, //nolint:gosec // 探针仅用于测活与送中判定，不校验节点身份
	})
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("Trojan TLS 握手失败: %w", err)
	}
	_ = tlsConn.SetDeadline(time.Now().Add(timeout))

	// 标准 Trojan 请求体：CMD(1B) + ATYP(1B) + DST.ADDR + DST.PORT(2B) + CRLF
	var addr bytes.Buffer
	addr.WriteByte(0x01) // CMD = CONNECT
	if ip := net.ParseIP(strings.Trim(targetHost, "[]")); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			addr.WriteByte(0x01) // ATYP = IPv4
			addr.Write(ip4)
		} else {
			addr.WriteByte(0x04) // ATYP = IPv6
			addr.Write(ip.To16())
		}
	} else {
		if len(targetHost) > 255 {
			_ = tlsConn.Close()
			return nil, fmt.Errorf("Trojan 隧道目标域名过长")
		}
		addr.WriteByte(0x03) // ATYP = DOMAIN
		addr.WriteByte(byte(len(targetHost)))
		addr.WriteString(targetHost)
	}
	addr.WriteByte(byte(targetPort >> 8))
	addr.WriteByte(byte(targetPort))
	addr.WriteString("\r\n")

	// 认证头为 hex(SHA224(password))，固定 56 字节，后接 CRLF 与请求体
	payload := make([]byte, 0, 56+2+addr.Len())
	payload = append(payload, trojanAuthHash(password)...)
	payload = append(payload, '\r', '\n')
	payload = append(payload, addr.Bytes()...)
	if _, err := tlsConn.Write(payload); err != nil {
		_ = tlsConn.Close()
		return nil, fmt.Errorf("发送 Trojan 认证与 CONNECT 请求失败: %w", err)
	}

	// 0-RTT 协议：服务端不回 SOCKS5 响应，直接返回连接交给内层 TLS 握手验证
	_ = tlsConn.SetDeadline(time.Time{})
	return tlsConn, nil
}

type googleRegionProbeResult struct {
	GoogleLocation string
	YouTubeGL      string
	YouTubeUnavail bool
}

// probeGoogleRegionViaTrojan 经 Trojan 节点实际访问 Google 与 YouTube，收集重定向与地区信号。
func probeGoogleRegionViaTrojan(ctx context.Context, node model.ProxyNode) (*googleRegionProbeResult, error) {
	transport := &http.Transport{
		DialContext: func(dialCtx context.Context, _network, addr string) (net.Conn, error) {
			targetHost, portStr, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			targetPort, err := strconv.Atoi(portStr)
			if err != nil {
				return nil, err
			}
			return dialTrojanTunnel(dialCtx, node, targetHost, targetPort, trojanGoogleProbeTimeout)
		},
		// 内层访问 Google/YouTube 必须校验服务端证书，防止恶意代理 MITM 伪造地区响应
		TLSClientConfig: &tls.Config{
			RootCAs:    trojanInnerRootCAs,
			MinVersion: tls.VersionTLS12,
		},
		TLSNextProto:          make(map[string]func(string, *tls.Conn) http.RoundTripper), // 强制 HTTP/1.1 以读取 Location
		DisableKeepAlives:     true,
		ResponseHeaderTimeout: trojanGoogleProbeTimeout,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   trojanGoogleProbeTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse // 保留 3xx 的 Location 用于送中判定
		},
	}

	newReq := func(url string) (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", trojanGoogleUA)
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
		return req, nil
	}

	res := &googleRegionProbeResult{}

	// 1. Google 地区重定向（送中时通常会 302 到 google.com.hk / google.cn）
	gReq, err := newReq("https://www.google.com/")
	if err != nil {
		return nil, err
	}
	gResp, err := client.Do(gReq)
	if err != nil {
		return nil, fmt.Errorf("经 Trojan 节点访问 Google 失败: %w", err)
	}
	res.GoogleLocation = gResp.Header.Get("Location")
	_, _ = io.Copy(io.Discard, io.LimitReader(gResp.Body, 4096))
	_ = gResp.Body.Close()

	// 2. YouTube 地区信号（GL / Premium 可用性）
	ytReq, err := newReq("https://www.youtube.com/premium")
	if err != nil {
		return nil, err
	}
	ytResp, err := client.Do(ytReq)
	if err != nil {
		// Google 已成功返回时，即使 YouTube 不可达也保留已有信号
		return res, fmt.Errorf("经 Trojan 节点访问 YouTube 失败: %w", err)
	}
	ytBody, err := io.ReadAll(io.LimitReader(ytResp.Body, 512*1024))
	_ = ytResp.Body.Close()
	if err != nil {
		return res, fmt.Errorf("读取 YouTube 响应失败: %w", err)
	}
	if m := ytRegionGLPattern.FindSubmatch(ytBody); len(m) >= 2 {
		res.YouTubeGL = string(m[1])
	}
	lowerBody := bytes.ToLower(ytBody)
	res.YouTubeUnavail = bytes.Contains(lowerBody, []byte("not available in your country")) ||
		bytes.Contains(ytBody, []byte("在您所在的国家/地区尚未推出"))

	return res, nil
}

// classifyGoogleSongzhong 按与 VPS Agent 双栈检测一致的口径判定 Google 送中。
func classifyGoogleSongzhong(res *googleRegionProbeResult, physicalCountry string) (bool, string) {
	cc := strings.ToUpper(strings.TrimSpace(physicalCountry))
	isCNByYT := strings.EqualFold(res.YouTubeGL, "CN")
	isCNByLoc := isGoogleSongzhongRedirect(res.GoogleLocation, cc)

	if isCNByYT {
		return true, fmt.Sprintf("经节点访问 YouTube 识别地区为中国大陆 (Region: CN，Google 重定向: %s)，判定送中", res.GoogleLocation)
	}
	if res.YouTubeUnavail && cc != "" && cc != "CN" {
		return true, fmt.Sprintf("经节点访问 YouTube 提示所在地区不支持 Premium，已被 Google 判定为受限中国区 (Google 重定向: %s)", res.GoogleLocation)
	}
	if isCNByLoc {
		return true, fmt.Sprintf("经节点访问 Google 重定向至 %s，与主机物理归属 (%s) 不符，判定送中", res.GoogleLocation, cc)
	}
	return false, fmt.Sprintf("经节点访问 Google/YouTube 判定地区正常 (Google 重定向: %s, YouTube: %s)", res.GoogleLocation, res.YouTubeGL)
}

// ProbeTrojanSongzhong 利用 Trojan 节点自身的代理出口探测 Google/YouTube 是否被判定为中国大陆。
func ProbeTrojanSongzhong(ctx context.Context, node model.ProxyNode) (bool, string, error) {
	if CanonicalProtocol(node.Protocol) != "trojan" {
		return false, "", fmt.Errorf("非 Trojan 协议")
	}
	// 原生 Trojan 探针仅支持 TLS over TCP；WebSocket / gRPC / HTTPUpgrade 等传输层需走 xray 内核
	if transport := strings.ToLower(strings.TrimSpace(paramAny(node.Params, "type", "network", "transport"))); transport != "" && transport != "tcp" && transport != "raw" {
		return false, "", fmt.Errorf("Trojan 节点使用非 TCP 传输层 (%s)，跳过原生探测", transport)
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*trojanGoogleProbeTimeout)
	defer cancel()

	res, err := probeGoogleRegionViaTrojan(probeCtx, node)
	if res == nil {
		return false, "", err
	}
	country := ResolveIPCountry(probeCtx, node.Host)
	isSongzhong, reason := classifyGoogleSongzhong(res, country)
	return isSongzhong, reason, err
}
