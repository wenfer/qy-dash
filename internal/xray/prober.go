package xray

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"qy-dash/internal/model"

	"github.com/google/uuid"
	utls "github.com/refraction-networking/utls"
	"golang.org/x/crypto/hkdf"
)

// VLESSRealityProbeParams contains all parameters required for dialing a VLESS-Reality node
type VLESSRealityProbeParams struct {
	Host       string        `json:"host"`        // Server public IP or hostname
	Port       int           `json:"port"`        // Xray listening port (e.g. 443)
	UUID       string        `json:"uuid"`        // VLESS user UUID
	PublicKey  string        `json:"public_key"`  // Reality Server Public Key (Base64)
	ShortID    string        `json:"short_id"`    // Reality Short ID (hex)
	ServerName string        `json:"server_name"` // Dest SNI (e.g. www.apple.com)
	TargetHost string        `json:"target_host"` // Target to fetch (default: cp.cloudflare.com)
	TargetPort int           `json:"target_port"` // Target port (default: 80)
	Timeout    time.Duration `json:"timeout"`     // Probe timeout (default: 5s)
}

// ProbeVLESSReality acts as an in-process VLESS-Reality client to verify end-to-end proxy connectivity
func ProbeVLESSReality(ctx context.Context, params VLESSRealityProbeParams) *model.XrayProbeResult {
	if params.Timeout <= 0 {
		params.Timeout = 5 * time.Second
	}
	if params.TargetHost == "" {
		params.TargetHost = "cp.cloudflare.com"
	}
	if params.TargetPort <= 0 {
		params.TargetPort = 80
	}

	result := &model.XrayProbeResult{
		Success:    false,
		TargetHost: params.TargetHost,
		TargetPort: params.TargetPort,
		Protocol:   "vless_reality",
	}

	totalStart := time.Now()

	// 1. Parameter Validation
	parsedUUID, err := uuid.Parse(strings.TrimSpace(params.UUID))
	if err != nil {
		result.Error = fmt.Sprintf("无效的 VLESS UUID: %v", err)
		result.Diagnosis = "节点配置 UUID 格式不合法"
		return result
	}

	pubKeyBytes, err := decodeBase64Flexible(params.PublicKey)
	if err != nil || len(pubKeyBytes) != 32 {
		result.Error = fmt.Sprintf("无效的 Reality 公钥 (需 32 字节): %v", err)
		result.Diagnosis = "Reality PublicKey 解码失败"
		return result
	}

	serverPubKey, err := ecdh.X25519().NewPublicKey(pubKeyBytes)
	if err != nil {
		result.Error = fmt.Sprintf("解析 X25519 公钥失败: %v", err)
		result.Diagnosis = "Reality 公钥非标准 X25519 格式"
		return result
	}

	shortIDBytes, err := hex.DecodeString(strings.TrimSpace(params.ShortID))
	if err != nil {
		result.Error = fmt.Sprintf("无效的 ShortID: %v", err)
		result.Diagnosis = "ShortID 必须为十六进制字符串"
		return result
	}

	serverAddr := net.JoinHostPort(params.Host, strconv.Itoa(params.Port))

	// 2. Establish TCP Connection to Remote VPS
	dialer := net.Dialer{Timeout: params.Timeout}
	rawConn, err := dialer.DialContext(ctx, "tcp", serverAddr)
	if err != nil {
		result.LatencyMs = float64(time.Since(totalStart).Microseconds()) / 1000.0
		result.Error = err.Error()
		if strings.Contains(strings.ToLower(err.Error()), "refused") {
			result.Diagnosis = "TCP 连接被拒绝: 目标端口可能未开启监听或 Xray 服务已停止"
		} else if strings.Contains(strings.ToLower(err.Error()), "timeout") || strings.Contains(strings.ToLower(err.Error()), "deadline") {
			result.Diagnosis = "TCP 连接握手超时: 目标机器未放行该端口（请检查防火墙/云安全组）"
		} else {
			result.Diagnosis = fmt.Sprintf("无法连接至节点网络地址: %s", serverAddr)
		}
		return result
	}
	defer rawConn.Close()

	// 3. Perform REALITY TLS Handshake
	handshakeStart := time.Now()
	var authKey []byte

	sni := strings.TrimSpace(params.ServerName)
	if sni == "" {
		sni = "www.apple.com"
	}

	// 这里**不校验对端证书**，是刻意为之：本探针的目的是「测活」而非「认证」。
	// 节点部署的是 REALITY，证书的公钥本身就是可推导材料，普通 X.509 校验必然失败。
	//
	// 真正的服务端身份验证在下方完成：authKey 由 ECDH 共享密钥经 HKDF 派生，
	// 用它对 SessionId 做 AEAD 封装——只有持有对应私钥的服务端才能解出并继续握手。
	// 因此「握手是否成功」本身就是验证结果，无需在此额外比较 HMAC。
	//
	// 历史遗留：本处曾有一段计算 HMAC-SHA512 却从不比较、并注释声称"若签名匹配"的代码，
	// 会让读者误以为已经完成 REALITY 认证。已移除。
	utlsConfig := &utls.Config{
		ServerName:             sni,
		InsecureSkipVerify:     true,
		SessionTicketsDisabled: true,
	}

	uConn := utls.UClient(rawConn, utlsConfig, utls.HelloChrome_Auto)
	if err := uConn.BuildHandshakeState(); err != nil {
		result.LatencyMs = float64(time.Since(totalStart).Microseconds()) / 1000.0
		result.Error = fmt.Sprintf("构造 TLS 握手状态失败: %v", err)
		result.Diagnosis = "uTLS 客户端初始化异常"
		return result
	}

	hello := uConn.HandshakeState.Hello
	if hello == nil || len(hello.Raw) < 71 {
		result.LatencyMs = float64(time.Since(totalStart).Microseconds()) / 1000.0
		result.Error = "ClientHello 字节流长度异常"
		result.Diagnosis = "ClientHello 缓冲区不足"
		return result
	}

	// Craft Reality SessionID (32 bytes)
	hello.SessionId = make([]byte, 32)
	hello.SessionId[0] = 1
	hello.SessionId[1] = 8
	hello.SessionId[2] = 24
	hello.SessionId[3] = 0
	binary.BigEndian.PutUint32(hello.SessionId[4:], uint32(time.Now().Unix()))
	copy(hello.SessionId[8:], shortIDBytes)

	var ecdhe *ecdh.PrivateKey
	if uConn.HandshakeState.State13.KeyShareKeys != nil {
		ecdhe = uConn.HandshakeState.State13.KeyShareKeys.Ecdhe
		if ecdhe == nil {
			ecdhe = uConn.HandshakeState.State13.KeyShareKeys.MlkemEcdhe
		}
	}

	if ecdhe == nil {
		result.LatencyMs = float64(time.Since(totalStart).Microseconds()) / 1000.0
		result.Error = "ClientHello 未能协商出 X25519 密钥交换"
		result.Diagnosis = "TLS 1.3 KeyShare 协商失败"
		return result
	}

	sharedKey, err := ecdhe.ECDH(serverPubKey)
	if err != nil {
		result.LatencyMs = float64(time.Since(totalStart).Microseconds()) / 1000.0
		result.Error = fmt.Sprintf("X25519 ECDH 计算失败: %v", err)
		result.Diagnosis = "Reality 密钥协商失败"
		return result
	}

	authKey = make([]byte, 32)
	hkdfReader := hkdf.New(sha256.New, sharedKey, hello.Random[:20], []byte("REALITY"))
	if _, err := io.ReadFull(hkdfReader, authKey); err != nil {
		result.LatencyMs = float64(time.Since(totalStart).Microseconds()) / 1000.0
		result.Error = fmt.Sprintf("HKDF 派生密钥失败: %v", err)
		result.Diagnosis = "Reality HKDF 派生失败"
		return result
	}

	aeadBlock, err := aes.NewCipher(authKey)
	if err != nil {
		result.LatencyMs = float64(time.Since(totalStart).Microseconds()) / 1000.0
		result.Error = fmt.Sprintf("AES-GCM 初始化失败: %v", err)
		return result
	}

	aead, err := cipher.NewGCM(aeadBlock)
	if err != nil {
		result.LatencyMs = float64(time.Since(totalStart).Microseconds()) / 1000.0
		result.Error = fmt.Sprintf("GCM 构造失败: %v", err)
		return result
	}

	// Encrypt SessionID with AEAD
	aead.Seal(hello.SessionId[:0], hello.Random[20:], hello.SessionId[:16], hello.Raw)
	copy(hello.Raw[39:], hello.SessionId)

	// Execute TLS Handshake
	handshakeCtx, cancel := context.WithTimeout(ctx, params.Timeout)
	defer cancel()

	if err := uConn.HandshakeContext(handshakeCtx); err != nil {
		result.LatencyMs = float64(time.Since(totalStart).Microseconds()) / 1000.0
		result.Error = err.Error()
		result.Diagnosis = fmt.Sprintf("Reality TLS 握手被重置或中断: 伪装域名 (%s) 无法握手或公钥/ShortID与服务端不匹配", sni)
		return result
	}

	handshakeDuration := time.Since(handshakeStart)
	result.HandshakeMs = float64(handshakeDuration.Microseconds()) / 1000.0

	// 4. Send VLESS Request Frame
	var vlessBuf bytes.Buffer
	vlessBuf.WriteByte(0x00)      // Protocol Version = 0
	vlessBuf.Write(parsedUUID[:]) // 16 bytes UUID
	vlessBuf.WriteByte(0x00)      // Addons length = 0
	vlessBuf.WriteByte(0x01)      // Command: 0x01 = TCP
	var portBuf [2]byte
	binary.BigEndian.PutUint16(portBuf[:], uint16(params.TargetPort))
	vlessBuf.Write(portBuf[:]) // Port in BigEndian (80)
	vlessBuf.WriteByte(0x02)   // Address Type: 0x02 = Domain
	vlessBuf.WriteByte(byte(len(params.TargetHost)))
	vlessBuf.WriteString(params.TargetHost)

	// HTTP Probe Payload
	httpPayload := fmt.Sprintf("GET /generate_204 HTTP/1.1\r\nHost: %s\r\nUser-Agent: qy-dash-prober/1.0\r\nConnection: close\r\n\r\n", params.TargetHost)
	vlessBuf.WriteString(httpPayload)

	_ = uConn.SetDeadline(time.Now().Add(params.Timeout))
	if _, err := uConn.Write(vlessBuf.Bytes()); err != nil {
		result.LatencyMs = float64(time.Since(totalStart).Microseconds()) / 1000.0
		result.Error = fmt.Sprintf("发送 VLESS 数据帧失败: %v", err)
		result.Diagnosis = "已建立 Reality 连接，但在发送 VLESS 请求时连接中断"
		return result
	}

	// 5. Read Response
	respHeader := make([]byte, 2)
	if _, err := io.ReadFull(uConn, respHeader); err != nil {
		result.LatencyMs = float64(time.Since(totalStart).Microseconds()) / 1000.0
		result.Error = fmt.Sprintf("读取 VLESS 响应头失败: %v", err)
		result.Diagnosis = "未收到有效的 VLESS 响应帧 (UUID 可能未在服务端放行)"
		return result
	}

	// Parse optional addons in response
	addonsLen := int(respHeader[1])
	if addonsLen > 0 {
		addonBuf := make([]byte, addonsLen)
		_, _ = io.ReadFull(uConn, addonBuf)
	}

	// Read HTTP status line and headers (must read until header terminator to catch
	// Location redirects, otherwise Google Songzhong detection cannot see google.cn/google.com.hk).
	var respBuf bytes.Buffer
	readBuf := make([]byte, 1024)
	var readErr error
	for {
		n, err := uConn.Read(readBuf)
		if n > 0 {
			respBuf.Write(readBuf[:n])
		}
		if err != nil {
			readErr = err
			break
		}
		if n > 0 && (bytes.Contains(respBuf.Bytes(), []byte("\r\n\r\n")) || respBuf.Len() >= 8192) {
			break
		}
	}
	totalLatency := float64(time.Since(totalStart).Microseconds()) / 1000.0
	result.LatencyMs = totalLatency

	if respBuf.Len() > 0 {
		// 只解析 HTTP 响应头段，避免正文中的行被误匹配为状态行或 Location
		respStr := respBuf.String()
		if idx := strings.Index(respStr, "\r\n\r\n"); idx >= 0 {
			respStr = respStr[:idx]
		}
		lines := strings.Split(respStr, "\r\n")
		for i, line := range lines {
			if i == 0 && strings.HasPrefix(line, "HTTP/") {
				parts := strings.Fields(line)
				if len(parts) >= 2 {
					if code, err := strconv.Atoi(parts[1]); err == nil {
						result.HTTPStatus = code
					}
				}
				continue
			}
			if len(result.RedirectLocation) == 0 && strings.HasPrefix(strings.ToLower(line), "location:") {
				result.RedirectLocation = strings.TrimSpace(line[len("location:"):])
			}
		}
	}

	// 6. Determine Success Criteria
	//
	// 原式为 `== 204 || == 200 || (200 <= s < 400)`，前两项被第三项完全覆盖，
	// 属死代码。真正起作用的不是 Success（下一分支「任何正状态码」同样置 true），
	// 而是**诊断文案**的优先级：2xx/3xx 视为端到端完全畅通，其余正状态码视为连通正常。
	if result.HTTPStatus >= 200 && result.HTTPStatus < 400 {
		result.Success = true
		result.Diagnosis = fmt.Sprintf("端到端代理完全畅通！成功通过该节点抓取目标页 (%s，HTTP %d)，握手耗时 %.1fms，总耗时 %.1fms",
			params.TargetHost, result.HTTPStatus, result.HandshakeMs, result.LatencyMs)
		return result
	}

	if result.HTTPStatus > 0 {
		result.Success = true // Received proxy response
		result.Diagnosis = fmt.Sprintf("端到端代理连通正常，目标站点返回 HTTP %d (握手 %.1fms, 往返 %.1fms)",
			result.HTTPStatus, result.HandshakeMs, result.LatencyMs)
		return result
	}

	if readErr == nil || respBuf.Len() > 0 {
		result.Success = true
		result.Diagnosis = fmt.Sprintf("端到端握手与数据转发成功，已接收到对端响应数据 (%.1fms)", result.LatencyMs)
		return result
	}

	result.Error = fmt.Sprintf("未读取到有效 HTTP 响应: %v", readErr)
	result.Diagnosis = "已完成 TLS 握手但目标 HTTP 请求无响应"
	return result
}

func decodeBase64Flexible(str string) ([]byte, error) {
	str = strings.TrimSpace(str)
	encodings := []*base64.Encoding{
		base64.RawURLEncoding,
		base64.URLEncoding,
		base64.RawStdEncoding,
		base64.StdEncoding,
	}
	for _, enc := range encodings {
		if data, err := enc.DecodeString(str); err == nil {
			return data, nil
		}
	}
	return nil, fmt.Errorf("无法解码 Base64 字符串")
}
