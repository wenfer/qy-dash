package xray

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
)

// SNICandidate is a Reality destination verified from the managed VPS itself.
// Proximity describes only observable IP-prefix/latency evidence; it never
// claims same-AS ownership without BGP data.
type SNICandidate struct {
	Domain      string  `json:"domain"`
	Name        string  `json:"name"`
	RemoteIP    string  `json:"remote_ip"`
	ConnectMS   float64 `json:"connect_ms"`
	HTTPVersion string  `json:"http_version"`
	Proximity   string  `json:"proximity"`
}

var realitySNICatalog = []struct{ domain, name string }{
	// 全球 CDN 与开发基础设施
	{"cdn.jsdelivr.net", "jsDelivr 全球 CDN"},
	{"www.fastly.com", "Fastly 全球边缘"},
	{"pypi.org", "PyPI 官方源 (Fastly)"},
	{"www.python.org", "Python 官方站"},
	{"www.cloudflare.com", "Cloudflare 全球边缘"},
	{"cp.cloudflare.com", "Cloudflare 连通性服务"},
	// 常见云厂商官网（便于同机房网段命中）
	{"www.digitalocean.com", "DigitalOcean"},
	{"www.vultr.com", "Vultr"},
	{"www.linode.com", "Akamai Connected Cloud"},
	{"www.hetzner.com", "Hetzner"},
	{"www.ovhcloud.com", "OVHcloud"},
	{"aws.amazon.com", "AWS 官网"},
	{"azure.microsoft.com", "Microsoft Azure"},
	{"www.oracle.com", "Oracle Cloud"},
	// 高信誉科技与硬件厂商官网（低特征）
	{"www.nvidia.com", "NVIDIA"},
	{"www.amd.com", "AMD"},
	{"www.lenovo.com", "Lenovo"},
	{"www.samsung.com", "Samsung"},
	{"www.asus.com", "ASUS"},
	{"www.sony.com", "Sony"},
	{"www.cisco.com", "Cisco"},
	{"www.redhat.com", "Red Hat"},
	{"www.hashicorp.com", "HashiCorp"},
	{"download.microsoft.com", "Microsoft 下载分发"},
}

// RecommendRealitySNI probes a conservative catalog from the VPS. curl is
// forced to TLS 1.3 and HTTP/2; failed certificate verification or missing h2
// candidates are omitted before ranking.
func RecommendRealitySNI(nodeIPv4, nodeIPv6 string, runner func(string) (string, error)) ([]SNICandidate, error) {
	if runner == nil {
		return nil, fmt.Errorf("SNI 实测需要在线 Agent")
	}
	domains := make([]string, 0, len(realitySNICatalog))
	labels := make(map[string]string, len(realitySNICatalog))
	for _, item := range realitySNICatalog {
		domains = append(domains, item.domain)
		labels[item.domain] = item.name
	}
	script := fmt.Sprintf(`
probe_sni() {
  domain="$1"
  result="$(curl -sS -o /dev/null --connect-timeout 4 --max-time 8 --tlsv1.3 --tls-max 1.3 --http2 -w "$domain|%%{remote_ip}|%%{time_connect}|%%{http_version}|%%{ssl_verify_result}" "https://$domain/" 2>/dev/null)" || return
  printf '%%s\n' "$result"
}
for domain in %s; do
  probe_sni "$domain" &
done
wait
`, strings.Join(domains, " "))
	out, err := runner(script)
	if err != nil && strings.TrimSpace(out) == "" {
		return nil, fmt.Errorf("从节点执行 SNI 实测失败: %w", err)
	}

	var candidates []SNICandidate
	for _, line := range strings.Split(out, "\n") {
		parts := strings.Split(strings.TrimSpace(line), "|")
		if len(parts) != 5 || labels[parts[0]] == "" || parts[4] != "0" {
			continue
		}
		if parts[3] != "2" && parts[3] != "3" {
			continue
		}
		seconds, parseErr := strconv.ParseFloat(parts[2], 64)
		if parseErr != nil || seconds <= 0 {
			continue
		}
		candidates = append(candidates, SNICandidate{
			Domain: parts[0], Name: labels[parts[0]], RemoteIP: parts[1],
			ConnectMS: seconds * 1000, HTTPVersion: parts[3],
			Proximity: classifySNIProximity(parts[1], nodeIPv4, nodeIPv6),
		})
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("未找到通过 TLS 1.3、HTTP/2 和证书校验的候选；请检查节点 curl 是否支持 HTTP/2")
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		ri, rj := proximityRank(candidates[i].Proximity), proximityRank(candidates[j].Proximity)
		if ri != rj {
			return ri < rj
		}
		return candidates[i].ConnectMS < candidates[j].ConnectMS
	})
	return candidates, nil
}

func classifySNIProximity(remote, nodeIPv4, nodeIPv6 string) string {
	target := net.ParseIP(strings.TrimSpace(remote))
	if target == nil {
		return "measured"
	}
	if v4 := target.To4(); v4 != nil {
		node := net.ParseIP(strings.TrimSpace(nodeIPv4)).To4()
		if node != nil && v4[0] == node[0] && v4[1] == node[1] {
			if v4[2] == node[2] {
				return "same_prefix_24"
			}
			return "same_prefix_16"
		}
		return "measured"
	}
	node := net.ParseIP(strings.TrimSpace(nodeIPv6)).To16()
	if node != nil && target.To16() != nil {
		t := target.To16()
		if string(t[:6]) == string(node[:6]) {
			return "same_prefix_48"
		}
		if string(t[:4]) == string(node[:4]) {
			return "same_prefix_32"
		}
	}
	return "measured"
}

func proximityRank(value string) int {
	switch value {
	case "same_prefix_24", "same_prefix_48":
		return 0
	case "same_prefix_16", "same_prefix_32":
		return 1
	default:
		return 2
	}
}
