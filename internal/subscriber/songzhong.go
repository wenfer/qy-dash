package subscriber

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"qy-xray/internal/model"
	"qy-xray/internal/xray"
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

// CheckIPCountryCN 检查节点 IP 是否物理归属于中国大陆 (CN)
func CheckIPCountryCN(ctx context.Context, host string) (bool, string) {
	ipStr := strings.TrimSpace(host)
	ip := net.ParseIP(ipStr)
	if ip == nil {
		// 尝试解析域名
		r := &net.Resolver{}
		lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		addrs, err := r.LookupHost(lookupCtx, host)
		if err == nil && len(addrs) > 0 {
			ipStr = addrs[0]
			ip = net.ParseIP(ipStr)
		}
	}
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() {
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
	if data.Status == "success" && strings.ToUpper(data.CountryCode) == "CN" {
		return true, fmt.Sprintf("节点物理 IP (%s) 归属于中国大陆 (%s)", ipStr, data.Country)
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
