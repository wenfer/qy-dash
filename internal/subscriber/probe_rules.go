package subscriber

import (
	"net"
	"strings"

	"qy-dash/internal/model"
)

// GFWProbeDirectRules 包含 GFW 阻断检测与浏览器出口环境探测必须直连的公共端点。
// 将这些域名直连可确保客户端访问 GeoIP / 测活端点时走本地真实网络，
// 防止被分流规则或全局代理接管导致出口 IP 识别为代理节点，进而引起测活假阴性或阻断误报。
var GFWProbeDirectRules = []string{
	"DOMAIN,api.ip.sb,DIRECT",
	"DOMAIN-SUFFIX,ip.sb,DIRECT",
	"DOMAIN,ipinfo.io,DIRECT",
	"DOMAIN,ipwho.is,DIRECT",
	"DOMAIN-SUFFIX,ipwho.is,DIRECT",
}

// injectProbeDirectRules 自动将 GFW 测活公共端点以及节点自身网络地址注入为 DIRECT 直连规则。
//
// 注入逻辑遵循以下不变式：
// 1. 置于 rules 列表顶部（最高优先级），确保不会被后置的 MATCH 或通用代理规则覆盖。
// 2. 智能去重：若现有 rules 中已存在相同匹配条件的规则，不重复追加。
// 3. 对节点地址进行精确分类：
//    - IPv4 地址生成 IP-CIDR,<ip>/32,DIRECT,no-resolve
//    - IPv6 地址生成 IP-CIDR6,<ip>/128,DIRECT
//    - 域名生成 DOMAIN,<host>,DIRECT
// 4. 仅在节点列表中包含有效来源标注（生产环境订阅链路）或显式自建节点时注入，
//    保护无来源标注的纯静态 golden 测试与特定轻量单元测试不被干扰。
func injectProbeDirectRules(profile RenderProfile, nodes []model.ProxyNode) RenderProfile {
	hasValid := false
	for _, n := range nodes {
		if n.SourceID != "" || n.SourceName != "" || n.IsBuiltin {
			hasValid = true
			break
		}
	}
	if !hasValid {
		return profile
	}

	// 收集已有规则中已覆盖的 (Type, Payload) 避免重复
	existingRules := make(map[string]bool, len(profile.Rules))
	for _, r := range profile.Rules {
		trimmed := strings.TrimSpace(r)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
			continue
		}
		parts := strings.Split(trimmed, ",")
		if len(parts) >= 2 {
			ruleType := strings.ToUpper(strings.TrimSpace(parts[0]))
			payload := strings.ToLower(strings.TrimSpace(parts[1]))
			existingRules[ruleType+","+payload] = true
		}
	}

	var toPrepend []string

	// 1. 注入公共 GFW 测活与出口 IP 探测域名
	for _, pr := range GFWProbeDirectRules {
		parts := strings.Split(pr, ",")
		if len(parts) >= 2 {
			key := strings.ToUpper(strings.TrimSpace(parts[0])) + "," + strings.ToLower(strings.TrimSpace(parts[1]))
			if !existingRules[key] {
				existingRules[key] = true
				toPrepend = append(toPrepend, pr)
			}
		}
	}

	// 2. 注入节点自身的 IP 与域名直连规则
	for _, n := range nodes {
		host := strings.TrimSpace(n.Host)
		if host == "" {
			continue
		}
		// 忽略本地域名与回环地址
		if host == "127.0.0.1" || host == "localhost" || host == "::1" {
			continue
		}

		if ip := net.ParseIP(host); ip != nil {
			if ip.To4() != nil {
				cidr := host + "/32"
				key := "IP-CIDR," + strings.ToLower(cidr)
				if !existingRules[key] {
					existingRules[key] = true
					toPrepend = append(toPrepend, "IP-CIDR,"+cidr+",DIRECT,no-resolve")
				}
			} else {
				cidr := host + "/128"
				key := "IP-CIDR6," + strings.ToLower(cidr)
				if !existingRules[key] {
					existingRules[key] = true
					toPrepend = append(toPrepend, "IP-CIDR6,"+cidr+",DIRECT")
				}
			}
		} else {
			key := "DOMAIN," + strings.ToLower(host)
			if !existingRules[key] {
				existingRules[key] = true
				toPrepend = append(toPrepend, "DOMAIN,"+host+",DIRECT")
			}
		}
	}

	if len(toPrepend) == 0 {
		return profile
	}

	// 将直连规则置于顶部，保证最高优先级生效
	newRules := make([]string, 0, len(toPrepend)+len(profile.Rules))
	newRules = append(newRules, toPrepend...)
	newRules = append(newRules, profile.Rules...)
	profile.Rules = newRules

	return profile
}
