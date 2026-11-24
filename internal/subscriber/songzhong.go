package subscriber

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/probe"
	"qy-dash/internal/xray"
)

// NodeKey 生成节点的唯一查找键（小写 host:port 或 host）
func NodeKey(n model.ProxyNode) string {
	h := strings.ToLower(strings.TrimSpace(n.Host))
	if h != "" && n.Port > 0 {
		return fmt.Sprintf("%s:%d", h, n.Port)
	}
	if h != "" {
		return h
	}
	return strings.ToLower(strings.TrimSpace(n.Name))
}

// IsSongzhongByName 基于节点名称特征判定是否可能送中
func IsSongzhongByName(name string) bool {
	lower := strings.ToLower(name)
	// 明确送中/回国特征
	if strings.Contains(name, "送中") || strings.Contains(name, "回国") || strings.Contains(name, "返华") {
		return true
	}
	// 大陆/中国特征（必须排除港澳台）
	if strings.Contains(name, "中国") || strings.Contains(name, "大陆") {
		if !strings.Contains(name, "香港") && !strings.Contains(name, "台湾") && !strings.Contains(name, "澳门") {
			return true
		}
	}
	if strings.Contains(lower, "china") {
		if !strings.Contains(lower, "taiwan") && !strings.Contains(lower, "hong") && !strings.Contains(lower, "macau") {
			return true
		}
	}
	return false
}

var ipCountryCache sync.Map // ip -> countryCode

// CheckIPCountryCN 检查节点 IP 是否物理归属于中国大陆 (CN)
func CheckIPCountryCN(ctx context.Context, host string) (bool, string) {
	ipStr := strings.Trim(strings.TrimSpace(host), "[]")
	ip := net.ParseIP(ipStr)
	if ip == nil {
		// 尝试解析域名
		r := &net.Resolver{}
		lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		addrs, err := r.LookupHost(lookupCtx, ipStr)
		if err == nil && len(addrs) > 0 {
			ipStr = addrs[0]
			ip = net.ParseIP(ipStr)
		}
	}
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() {
		return false, ""
	}

	// 优先命中本地 IP 归属缓存，避免大批量节点重复请求公开 API
	if val, ok := ipCountryCache.Load(ipStr); ok {
		if cc, ok := val.(string); ok && strings.ToUpper(cc) == "CN" {
			return true, fmt.Sprintf("节点物理 IP (%s) 归属于中国大陆", ipStr)
		}
		return false, ""
	}

	// 快速调用公开 IP 地理库
	reqURL := fmt.Sprintf("http://ip-api.com/json/%s?fields=status,countryCode,country", ipStr)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return false, ""
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return false, ""
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return false, ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return false, ""
	}

	var data struct {
		Status      string `json:"status"`
		CountryCode string `json:"countryCode"`
		Country     string `json:"country"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return false, ""
	}
	if data.Status == "success" {
		ipCountryCache.Store(ipStr, data.CountryCode)
		if strings.ToUpper(data.CountryCode) == "CN" {
			return true, fmt.Sprintf("节点物理 IP (%s) 归属于中国大陆 (%s)", ipStr, data.Country)
		}
	}
	return false, ""
}

// ProbeVLESSRealitySongzhong 利用 VLESS-Reality 内建探针对 Google 发起请求，
// 探测 Google 是否将该节点重定向至 google.com.hk 或 google.cn
func ProbeVLESSRealitySongzhong(ctx context.Context, node model.ProxyNode) (bool, string, error) {
	if strings.ToLower(node.Protocol) != "vless" || strings.ToLower(node.Params["security"]) != "reality" {
		return false, "", fmt.Errorf("非 VLESS-Reality 协议")
	}

	port := node.Port
	if port <= 0 {
		return false, "", fmt.Errorf("无效端口")
	}

	timeout := 4 * time.Second
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	params := xray.VLESSRealityProbeParams{
		Host:       node.Host,
		Port:       port,
		UUID:       node.Params["uuid"],
		PublicKey:  node.Params["pbk"],
		ShortID:    node.Params["sid"],
		ServerName: node.Params["sni"],
		TargetHost: "www.google.com",
		TargetPort: 80,
		Timeout:    timeout,
	}

	result := xray.ProbeVLESSReality(probeCtx, params)
	if !result.Success {
		return false, "", fmt.Errorf("节点探测失败: %s", result.Error)
	}

	// 检查重定向特征
	diagLower := strings.ToLower(result.Diagnosis)
	if strings.Contains(diagLower, "google.cn") || strings.Contains(diagLower, "google.com.hk") {
		return true, "通过 VLESS-Reality 访问 Google 触发重定向至国内地区 (google.cn/google.com.hk)", nil
	}

	return false, "通过 VLESS-Reality 访问 Google 判定地区正常", nil
}

// CheckNodeLiveness 探测单个节点的存活状态、延迟与异常原因
func CheckNodeLiveness(ctx context.Context, node model.ProxyNode) (bool, float64, string) {
	host := strings.Trim(strings.TrimSpace(node.Host), "[]")
	port := node.Port
	if host == "" || port <= 0 || port > 65535 {
		return false, 0, "节点缺少有效的主机地址或端口"
	}

	proto := CanonicalProtocol(node.Protocol)
	timeout := 2500 * time.Millisecond

	// 特殊处理 VLESS-Reality: 如果配置了完整 Reality 参数，可调用真实握手探测
	if proto == "vless" && strings.ToLower(node.Params["security"]) == "reality" {
		probeCtx, probeCancel := context.WithTimeout(ctx, timeout)
		defer probeCancel()

		params := xray.VLESSRealityProbeParams{
			Host:       host,
			Port:       port,
			UUID:       node.Params["uuid"],
			PublicKey:  node.Params["pbk"],
			ShortID:    node.Params["sid"],
			ServerName: node.Params["sni"],
			TargetHost: "www.google.com",
			TargetPort: 80,
			Timeout:    timeout,
		}
		res := xray.ProbeVLESSReality(probeCtx, params)
		if res.Success {
			return true, res.LatencyMs, ""
		}
		// 若因目标网站超时但 TCP 端口可达，仍兜底做 TCP 连通性测试
	}

	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// UDP 协议分支（Hysteria, Hysteria2, TUIC, WireGuard）
	if proto == "hysteria2" || proto == "hysteria" || proto == "tuic" || proto == "wireguard" {
		ip := net.ParseIP(host)
		if ip == nil {
			r := &net.Resolver{}
			addrs, err := r.LookupHost(dialCtx, host)
			if err != nil || len(addrs) == 0 {
				return false, 0, fmt.Sprintf("域名解析失败: %v", err)
			}
		}

		// QUIC 系协议（Hysteria, Hysteria2, TUIC）：使用 RFC 9000 QUIC Version Negotiation 握手探测真实连通性与往返延迟
		if proto == "hysteria2" || proto == "hysteria" || proto == "tuic" {
			checker := probe.NewPortChecker()
			res := checker.CheckUDPPort(dialCtx, host, port, timeout)
			if res.Status == "open" {
				return true, res.LatencyMs, ""
			}
			if res.Status == "closed" {
				return false, 0, "UDP 端口不可达或已被对端主机拒绝"
			}
			return false, 0, "UDP 握手无响应或被防火墙丢包阻断 (QUIC Timeout)"
		}

		// WireGuard 等无 QUIC 协议分支：无凭据握手无法验证 UDP 存活，不虚报 0ms
		return false, 0, "UDP 协议不支持无凭据存活探测"
	}

	// TCP 协议分支（TCP, HTTP, SOCKS5, VMess, VLESS, Trojan, Shadowsocks, AnyTLS）
	start := time.Now()
	var d net.Dialer
	d.Timeout = timeout
	conn, err := d.DialContext(dialCtx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	lat := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		errStr := strings.ToLower(err.Error())
		if strings.Contains(errStr, "refused") || strings.Contains(errStr, "reset") {
			return false, 0, "对端主机拒绝连接 (Connection Refused)"
		} else if strings.Contains(errStr, "timeout") || strings.Contains(errStr, "deadline") {
			return false, 0, "TCP 连接握手超时 (Timed Out)"
		}
		return false, 0, fmt.Sprintf("网络连接失败: %v", err)
	}
	conn.Close()
	return true, lat, ""
}

// CalculateNodeWeight 根据存活状态、探测延迟、送中状态、协议特征及节点归属计算综合质量权重（0 ~ 100 分）
func CalculateNodeWeight(node model.ProxyNode, isAlive bool, latencyMs float64, isSongzhong bool) float64 {
	// 1. 离线/不可用节点直接赋予 0 分（一票否决，排至末端）
	if !isAlive {
		return 0
	}

	// 2. 基础分：存活基准分 20 分
	score := 20.0

	// 3. 延迟平滑得分（最高 55 分）
	if latencyMs <= 0 {
		score += 15.0 // 未知延迟给保守基础分
	} else if latencyMs <= 50 {
		score += 55.0 - (latencyMs/50.0)*5.0 // 50~55 分（近场低延迟极速）
	} else if latencyMs <= 120 {
		score += 45.0 + ((120.0-latencyMs)/70.0)*5.0 // 45~50 分（东亚直连）
	} else if latencyMs <= 200 {
		score += 32.0 + ((200.0-latencyMs)/80.0)*13.0 // 32~45 分（美西/普通直连）
	} else if latencyMs <= 350 {
		score += 18.0 + ((350.0-latencyMs)/150.0)*14.0 // 18~32 分（跨洲绕路）
	} else if latencyMs <= 600 {
		score += 8.0 + ((600.0-latencyMs)/250.0)*10.0 // 8~18 分（高延迟拥堵）
	} else {
		score += 5.0 // 超高延迟保底分
	}

	// 4. 自建 VPS 节点加权 (+15 分)：独享带宽、私有 IP、无邻居挤占风险
	if node.SourceID == "builtin_xray" || strings.Contains(node.Name, "自建") {
		score += 15.0
	}

	// 5. 协议先进性与抗弱网加分 (+5 分)
	proto := CanonicalProtocol(node.Protocol)
	if proto == "hysteria2" || proto == "tuic" || proto == "wireguard" {
		score += 5.0
	} else if proto == "vless" && strings.ToLower(node.Params["security"]) == "reality" {
		score += 5.0
	}

	// 6. 送中惩罚 (-20 分)：Google 重定向至国内或无法使用 YouTube Premium 等
	if isSongzhong {
		score -= 20.0
	}

	// 约束在 [1, 100] 分之间（已存活节点的最低分为 1 分，离线为 0 分）
	if score > 100.0 {
		score = 100.0
	}
	if score < 1.0 {
		score = 1.0
	}

	return math.Round(score*10) / 10
}
