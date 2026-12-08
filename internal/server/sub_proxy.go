package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/subscriber"
)

// ListAvailableNodes 返回当前在线且可用于代拉的节点清单
func (s *Server) ListAvailableNodes(ctx context.Context) ([]model.AvailableProxyNode, error) {
	if s.serverRepo == nil {
		return nil, nil
	}
	servers, err := s.serverRepo.List()
	if err != nil {
		return nil, err
	}
	var res []model.AvailableProxyNode
	for _, srv := range servers {
		if srv == nil || srv.StealthReport {
			continue
		}
		// 校验 Agent 是否当前在线
		if s.agentHub == nil || s.agentHub.GetAgent(srv.ID) == nil {
			continue
		}
		res = append(res, model.AvailableProxyNode{
			ID:          srv.ID,
			Name:        srv.FormattedNodeName(),
			CountryCode: srv.CountryCode,
			LatencyMs:   float64(srv.PingLatencyMs),
		})
	}

	// 按延迟升序排序 (正值优先，越小越快；-1 或 <=0 排在后面)
	sort.Slice(res, func(i, j int) bool {
		l1, l2 := res[i].LatencyMs, res[j].LatencyMs
		if l1 > 0 && l2 > 0 {
			return l1 < l2
		}
		if l1 > 0 {
			return true
		}
		return false
	})
	return res, nil
}

// FetchViaNode 通过指定的 serverID 节点发起远端 HTTP 拉取
func (s *Server) FetchViaNode(ctx context.Context, serverID, rawURL string, headers map[string]string, etag string, timeoutSec int) (*subscriber.FetchResult, error) {
	if s.agentHub == nil {
		return nil, fmt.Errorf("Agent 控制中心未就绪")
	}

	// 前置校验 URL 合法性（不回显原始 URL 避免暴露内嵌 token）
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("解析订阅 URL 失败: 格式不合法")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("仅支持 http/https 协议")
	}

	req := &model.RemoteFetchReq{
		URL:        rawURL,
		Headers:    headers,
		ETag:       etag,
		TimeoutSec: timeoutSec,
	}

	resp, err := s.agentHub.FetchRemote(ctx, serverID, req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == http.StatusNotModified {
		return &subscriber.FetchResult{
			NotModified: true,
			ETag:        resp.Headers["ETag"],
			UserInfo:    subscriber.ExtractUserInfoFromHeaderMap(resp.Headers),
		}, nil
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("节点代拉上游返回异常状态码 %d", resp.StatusCode)
	}

	return &subscriber.FetchResult{
		Content:  resp.Body,
		ETag:     resp.Headers["ETag"],
		UserInfo: subscriber.ExtractUserInfoFromHeaderMap(resp.Headers),
	}, nil
}

// FetchWithAutoNode 自动挑选当前可用节点池中的最佳节点进行代拉，失败时支持候选节点重试
func (s *Server) FetchWithAutoNode(ctx context.Context, rawURL string, headers map[string]string, etag string, timeoutSec int) (*subscriber.FetchResult, error) {
	nodes, err := s.ListAvailableNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("查询可用代拉节点失败: %w", err)
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("当前没有在线的可用探针节点")
	}

	// 轮询候选节点重试（最多尝试 3 个最优节点）
	maxTries := 3
	if len(nodes) < maxTries {
		maxTries = len(nodes)
	}

	var lastErr error
	for i := 0; i < maxTries; i++ {
		candidate := nodes[i]
		res, ferr := s.FetchViaNode(ctx, candidate.ID, rawURL, headers, etag, timeoutSec)
		if ferr == nil {
			return res, nil
		}
		lastErr = fmt.Errorf("候选节点 %s (%s) 代拉失败: %w", candidate.Name, candidate.ID, ferr)
	}
	return nil, lastErr
}

// ProbeNodesViaNode 通过指定的在线 VPS Agent 对一组代理节点执行远端并发测活。
func (s *Server) ProbeNodesViaNode(ctx context.Context, serverID string, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	if s.agentHub == nil {
		return nil, fmt.Errorf("Agent 控制中心未就绪")
	}
	serverID = strings.TrimSpace(serverID)
	if serverID == "" || !s.agentHub.IsAgentOnline(serverID) {
		return nil, fmt.Errorf("指定代测节点 (%s) 离线或未连接", serverID)
	}

	resultsByKey := make(map[string]model.RemoteNodeProbeResult, len(targets))
	var validTargets []model.RemoteNodeProbeTarget
	for _, t := range targets {
		host := strings.Trim(strings.TrimSpace(t.Host), "[]")
		if host == "" || t.Port <= 0 || t.Port > 65535 {
			resultsByKey[t.Key] = model.RemoteNodeProbeResult{
				Key:   t.Key,
				Error: "节点缺少有效的主机地址或端口",
			}
			continue
		}
		if !isSafeProbeHost(host) {
			resultsByKey[t.Key] = model.RemoteNodeProbeResult{
				Key:   t.Key,
				Error: "节点主机地址包含非法字符",
			}
			continue
		}
		cleanTarget := t
		cleanTarget.Host = host
		cleanTarget.Protocol = subscriber.CanonicalProtocol(t.Protocol)
		validTargets = append(validTargets, cleanTarget)
	}

	if len(validTargets) > 0 {
		script, err := buildRemoteProbeScript(validTargets)
		if err != nil {
			return nil, fmt.Errorf("构造远端代测脚本失败: %w", err)
		}

		execCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
		defer cancel()

		execRes, err := s.agentHub.ExecScriptFull(execCtx, serverID, script)
		if err != nil {
			return nil, fmt.Errorf("远端代测执行失败: %w", err)
		}
		if execRes == nil {
			return nil, fmt.Errorf("远端代测未返回结果")
		}
		parsed, parseErr := parseRemoteProbeOutput(execRes.Output, validTargets)
		if parseErr != nil {
			return nil, fmt.Errorf("解析节点 %s 代测输出失败 (exit=%d): %w", serverID, execRes.ExitCode, parseErr)
		}
		for _, r := range parsed {
			resultsByKey[r.Key] = r
		}
	}

	ordered := make([]model.RemoteNodeProbeResult, 0, len(targets))
	for _, t := range targets {
		if r, ok := resultsByKey[t.Key]; ok {
			ordered = append(ordered, r)
		} else {
			ordered = append(ordered, model.RemoteNodeProbeResult{
				Key:   t.Key,
				Error: "远端代测未返回该节点结果",
			})
		}
	}
	return ordered, nil
}

// ProbeNodesWithAutoNode 自动优选在线海外探针节点执行远端测活，优先挑选非 CN 节点，失败时最多重试 3 个候选节点。
func (s *Server) ProbeNodesWithAutoNode(ctx context.Context, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	nodes, err := s.ListAvailableNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("查询可用代测节点失败: %w", err)
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("当前没有在线的可用探针节点")
	}

	// 优先选择非 CN 节点（境外 VPS 最适合代测不可 CN 直连的家宽/境外落地）
	var overseas, fallback []model.AvailableProxyNode
	for _, n := range nodes {
		if strings.ToUpper(strings.TrimSpace(n.CountryCode)) != "CN" {
			overseas = append(overseas, n)
		} else {
			fallback = append(fallback, n)
		}
	}
	candidates := append(overseas, fallback...)

	maxTries := 3
	if len(candidates) < maxTries {
		maxTries = len(candidates)
	}

	var lastErr error
	for i := 0; i < maxTries; i++ {
		c := candidates[i]
		res, perr := s.ProbeNodesViaNode(ctx, c.ID, targets)
		if perr == nil {
			return res, nil
		}
		lastErr = fmt.Errorf("候选节点 %s (%s) 代测失败: %w", c.Name, c.ID, perr)
	}
	return nil, lastErr
}

func isSafeProbeHost(host string) bool {
	if host == "" || len(host) > 253 || strings.HasPrefix(host, "-") {
		return false
	}
	for i := 0; i < len(host); i++ {
		ch := host[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') ||
			ch == '.' || ch == '-' || ch == ':' || ch == '_' {
			continue
		}
		return false
	}
	return true
}

func buildRemoteProbeScript(targets []model.RemoteNodeProbeTarget) (string, error) {
	payload, err := json.Marshal(targets)
	if err != nil {
		return "", err
	}
	b64 := base64.StdEncoding.EncodeToString(payload)

	var fallbackLines strings.Builder
	for i, t := range targets {
		fmt.Fprintf(&fallbackLines, "%d|%s|%d|%s\n", i, t.Host, t.Port, t.Protocol)
	}

	script := fmt.Sprintf(`if command -v python3 >/dev/null 2>&1; then
QY_TARGETS_B64='%s' python3 - <<'QY_PY_EOF'
import base64
import concurrent.futures
import json
import os
import socket
import struct
import time

TIMEOUT = 2.5
targets = json.loads(base64.b64decode(os.environ['QY_TARGETS_B64']).decode('utf-8'))

def probe_quic(host, port):
    try:
        infos = socket.getaddrinfo(host, port, 0, socket.SOCK_DGRAM)
    except socket.gaierror as e:
        return False, 0.0, f"域名解析失败: {e}"
    dcid = os.urandom(16)
    scid = os.urandom(16)
    pkt = bytearray(1200)
    pkt[0] = 0xc0
    pkt[1:5] = b'\x0a\x0a\x0a\x0a'
    pkt[5] = 16
    pkt[6:22] = dcid
    pkt[22] = 16
    pkt[23:39] = scid
    last_status = "timeout"
    for af, socktype, proto, _, sa in infos:
        s = None
        t0 = time.monotonic()
        try:
            s = socket.socket(af, socktype, proto)
            s.settimeout(TIMEOUT)
            s.connect(sa)
            s.sendall(pkt)
            while True:
                buf = s.recv(2048)
                n = len(buf)
                if (
                    n >= 43
                    and (buf[0] & 0x80) != 0
                    and struct.unpack('>I', buf[1:5])[0] == 0
                    and buf[5] == 16
                    and buf[22] == 16
                    and buf[6:22] == scid
                    and buf[23:39] == dcid
                    and (n - 39) %% 4 == 0
                ):
                    lat = round((time.monotonic() - t0) * 1000.0, 2)
                    return True, lat, ""
        except ConnectionRefusedError:
            last_status = "closed"
        except socket.timeout:
            last_status = "timeout"
        except OSError as e:
            if "refused" in str(e).lower():
                last_status = "closed"
            elif "timed out" in str(e).lower():
                last_status = "timeout"
            else:
                last_status = f"err:{e}"
        finally:
            if s is not None:
                try:
                    s.close()
                except Exception:
                    pass
    if last_status == "closed":
        return False, 0.0, "UDP 端口不可达或已被对端主机拒绝"
    return False, 0.0, "UDP 握手无响应或被防火墙丢包阻断 (QUIC Timeout)"

def probe_tcp(host, port):
    try:
        infos = socket.getaddrinfo(host, port, 0, socket.SOCK_STREAM)
    except socket.gaierror as e:
        return False, 0.0, f"域名解析失败: {e}"
    last_err = "TCP 连接握手超时 (Timed Out)"
    for af, socktype, proto, _, sa in infos:
        s = None
        t0 = time.monotonic()
        try:
            s = socket.socket(af, socktype, proto)
            s.settimeout(TIMEOUT)
            s.connect(sa)
            lat = round((time.monotonic() - t0) * 1000.0, 2)
            return True, lat, ""
        except ConnectionRefusedError:
            last_err = "对端主机拒绝连接 (Connection Refused)"
        except socket.timeout:
            last_err = "TCP 连接握手超时 (Timed Out)"
        except OSError as e:
            msg = str(e).lower()
            if "refused" in msg or "reset" in msg:
                last_err = "对端主机拒绝连接 (Connection Refused)"
            elif "timed out" in msg:
                last_err = "TCP 连接握手超时 (Timed Out)"
            else:
                last_err = f"网络连接失败: {e}"
        finally:
            if s is not None:
                try:
                    s.close()
                except Exception:
                    pass
    return False, 0.0, last_err

def probe_one(t):
    proto = (t.get('protocol') or '').lower()
    host = t.get('host') or ''
    port = int(t.get('port') or 0)
    if proto in ('hysteria2', 'hysteria', 'tuic'):
        alive, lat, err = probe_quic(host, port)
    elif proto == 'wireguard':
        alive, lat, err = False, 0.0, "UDP 协议不支持无凭据存活探测"
    else:
        alive, lat, err = probe_tcp(host, port)
    return {'key': t.get('key', ''), 'is_alive': alive, 'latency_ms': lat, 'error': err}

workers = min(16, max(1, len(targets)))
with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
    results = list(pool.map(probe_one, targets))

print("QY_PROBE_JSON_START")
print(json.dumps(results, ensure_ascii=False))
print("QY_PROBE_JSON_END")
QY_PY_EOF
else
while IFS='|' read -r idx host port proto; do
  [ -z "$idx" ] && continue
  case "$proto" in
    hysteria2|hysteria|tuic|wireguard)
      echo "QY_PROBE_SH|$idx|fail|0|远端节点未安装 python3，暂无法探测 UDP 协议"
      continue
      ;;
  esac
  t0_ns=$(date +%%s%%N 2>/dev/null || true)
  ok=0
  if command -v nc >/dev/null 2>&1; then
    nc -z -w 3 "$host" "$port" >/dev/null 2>&1 && ok=1
  elif command -v timeout >/dev/null 2>&1 && command -v bash >/dev/null 2>&1; then
    timeout 3 bash -c "exec 3<>/dev/tcp/$host/$port" >/dev/null 2>&1 && ok=1
  fi
  if [ "$ok" -eq 1 ]; then
    t1_ns=$(date +%%s%%N 2>/dev/null || true)
    lat_ms="1.0"
    case "$t0_ns$t1_ns" in
      *[!0-9]*|'') ;;
      *)
        if [ ${#t0_ns} -gt 10 ] && [ ${#t1_ns} -gt 10 ]; then
          diff_ms=$(( (t1_ns - t0_ns) / 1000000 ))
          [ "$diff_ms" -le 0 ] && diff_ms=1
          lat_ms="$diff_ms"
        fi
        ;;
    esac
    echo "QY_PROBE_SH|$idx|ok|$lat_ms|"
  else
    echo "QY_PROBE_SH|$idx|fail|0|TCP 连接握手超时或拒绝"
  fi
done <<'QY_LIST_EOF'
%sQY_LIST_EOF
fi`, b64, fallbackLines.String())

	return script, nil
}

func parseRemoteProbeOutput(output string, targets []model.RemoteNodeProbeTarget) ([]model.RemoteNodeProbeResult, error) {
	const startMarker = "QY_PROBE_JSON_START"
	const endMarker = "QY_PROBE_JSON_END"

	if startIdx := strings.Index(output, startMarker); startIdx >= 0 {
		rest := output[startIdx+len(startMarker):]
		if endIdx := strings.Index(rest, endMarker); endIdx >= 0 {
			jsonBody := strings.TrimSpace(rest[:endIdx])
			var results []model.RemoteNodeProbeResult
			if err := json.Unmarshal([]byte(jsonBody), &results); err != nil {
				return nil, fmt.Errorf("JSON 解码失败: %w", err)
			}
			for i := range results {
				if results[i].LatencyMs > 0 {
					results[i].LatencyMs = math.Round(results[i].LatencyMs*100) / 100
				}
			}
			return results, nil
		}
	}

	var results []model.RemoteNodeProbeResult
	foundSH := false
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "QY_PROBE_SH|") {
			continue
		}
		foundSH = true
		parts := strings.SplitN(line, "|", 5)
		if len(parts) < 5 {
			continue
		}
		idx, err := strconv.Atoi(parts[1])
		if err != nil || idx < 0 || idx >= len(targets) {
			continue
		}
		alive := parts[2] == "ok"
		lat, _ := strconv.ParseFloat(parts[3], 64)
		if lat < 0 {
			lat = 0
		}
		results = append(results, model.RemoteNodeProbeResult{
			Key:       targets[idx].Key,
			IsAlive:   alive,
			LatencyMs: math.Round(lat*100) / 100,
			Error:     strings.TrimSpace(parts[4]),
		})
	}
	if foundSH {
		return results, nil
	}

	snippet := strings.TrimSpace(output)
	if len(snippet) > 200 {
		snippet = snippet[:200] + "..."
	}
	return nil, fmt.Errorf("未检测到代测结果标记 (%s)", snippet)
}
