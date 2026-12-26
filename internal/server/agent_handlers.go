package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/geo"
	"qy-dash/internal/model"

	"github.com/gorilla/websocket"
)

// getAgentSecret returns the configured agent registration secret
func (s *Server) getAgentSecret() string {
	if env := os.Getenv("AGENT_SECRET"); env != "" {
		return env
	}
	// Stable unique token permanently derived from persistent authKey
	h := sha256.Sum256(append([]byte("qy-agent-secret:"), s.authKey...))
	return hex.EncodeToString(h[:16])
}

// processAgentReport registers or updates server metrics from an agent report
// ErrAgentAuthFailed 表示 Agent 密钥校验失败。
// 用哨兵错误而非字符串比对，让 HTTP 层能把「鉴权失败」与「请求本身不合法」
// 区分开：前者应回 401，后者才是 400。
var ErrAgentAuthFailed = errors.New("Agent 密钥验证失败")

// ErrAgentClientIDConflict 表示同一节点编码被另一台在线主机重复使用。
var ErrAgentClientIDConflict = errors.New("节点编码已被另一台在线主机占用")

type agentIdentitySnapshot struct {
	ipv4     string
	ipv6     string
	remoteIP string
	hostName string
	seenAt   time.Time
}

// normalizeAgentIP 只接受可作为公网节点地址使用的 IP，并返回标准文本形式。
// net.IP.IsGlobalUnicast 会把 RFC1918 私网也判为 true，因此必须额外排除
// IsPrivate；100.64.0.0/10 是运营商级 NAT 地址，也不能作为公网连接目标。
func normalizeAgentIP(raw string, wantIPv4 bool) string {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return ""
	}
	isIPv4 := ip.To4() != nil
	if isIPv4 != wantIPv4 {
		return ""
	}
	if isIPv4 {
		v4 := ip.To4()
		if v4[0] == 100 && v4[1]&0xc0 == 0x40 { // 100.64.0.0/10
			return ""
		}
		return v4.String()
	}
	return ip.String()
}

// normalizePeerIP 规范化连接的对端 IP。
// 与 normalizeAgentIP 不同，允许公网 IP 以及 RFC1918 私网、CGNAT (100.64.0.0/10)、
// IPv6 ULA、回环等内网地址，仅拒绝未指定、组播与链路本地地址。
func normalizePeerIP(raw string) (ipStr string, isV4 bool, isPrivate bool) {
	clean := strings.TrimSpace(raw)
	if idx := strings.IndexByte(clean, '%'); idx != -1 {
		clean = clean[:idx]
	}
	ip := net.ParseIP(clean)
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return "", false, false
	}
	if v4 := ip.To4(); v4 != nil {
		priv := v4.IsPrivate() || v4.IsLoopback() || (v4[0] == 100 && v4[1]&0xc0 == 0x40)
		return v4.String(), true, priv
	}
	priv := ip.IsPrivate() || ip.IsLoopback()
	return ip.String(), false, priv
}

var (
	containerRuntimeOnce sync.Once
	inContainerRuntime   bool

	containerGWsOnce sync.Once
	containerGWs     map[string]struct{}

	// isInContainer 判断当前服务端是否运行在容器（Docker / Podman）内部。
	isInContainer = detectContainerRuntime

	// isDockerBridgePeer 判断对端 IP 是否为当前 Docker bridge 容器自身的默认网关（SNAT 跳点）。
	// 在宿主机或 --net=host / 正常内网部署下返回 false，确保真实内网 IP 不会被误过滤。
	isDockerBridgePeer = detectDockerBridgePeer
)

func detectContainerRuntime() bool {
	containerRuntimeOnce.Do(func() {
		if _, err := os.Stat("/.dockerenv"); err == nil {
			inContainerRuntime = true
			return
		}
		if _, err := os.Stat("/run/.containerenv"); err == nil {
			inContainerRuntime = true
		}
	})
	return inContainerRuntime
}

func detectDockerBridgePeer(peerIP string) bool {
	if peerIP == "" {
		return false
	}
	ip := net.ParseIP(peerIP)
	if ip == nil || !ip.IsPrivate() || ip.IsLoopback() {
		return false
	}
	containerGWsOnce.Do(func() {
		containerGWs = make(map[string]struct{})
		if !detectContainerRuntime() {
			return
		}
		data, err := os.ReadFile("/proc/net/route")
		if err != nil {
			return
		}
		for _, line := range strings.Split(string(data), "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) < 4 || fields[1] != "00000000" {
				continue
			}
			flags, err := strconv.ParseUint(fields[3], 16, 32)
			if err != nil || flags&0x2 == 0 {
				continue
			}
			gwHex, err := strconv.ParseUint(fields[2], 16, 32)
			if err != nil {
				continue
			}
			// /proc/net/route on little-endian Linux encodes gateway bytes in host byte order
			gw := net.IPv4(byte(gwHex), byte(gwHex>>8), byte(gwHex>>16), byte(gwHex>>24)).String()
			containerGWs[gw] = struct{}{}
		}
	})
	_, ok := containerGWs[ip.String()]
	return ok
}

// normalizePrivateLocalIP 校验 Agent 上报的局域网/回环接口地址，只接受私网、CGNAT 或回环地址。
func normalizePrivateLocalIP(raw string) (ipStr string, isV4 bool) {
	ipStr, isV4, isPriv := normalizePeerIP(raw)
	if ipStr == "" || !isPriv {
		return "", false
	}
	return ipStr, isV4
}

// resolveAgentPeerAddresses 以连接对端 IP 为核心解析节点最终地址。
// - 若对端是内网/私网地址：节点 IP 直接取对端内网 IP，不再用 Agent 公网出口探测覆盖。
// - 若对端是公网地址：对端地址优先写入对应协议族，另一协议族可由 Agent 自报双栈地址补齐。
// - 若对端被识别为 Docker bridge 容器网关（或容器环境下经由私网 NAT 访问面板），且 Agent 附带了本机私网/回环 LocalIP，则采用该 LocalIP。
// - 若对端被识别为 Docker bridge 容器网关且无 LocalIP（远端公网 VPS），忽略该 SNAT 地址并回退到 Agent 自报公网地址。
func resolveAgentPeerAddresses(rawRemoteIP string, report *model.AgentReport) (peerIP string, peerIsV4, peerIsPrivate bool, effectiveV4, effectiveV6 string) {
	report.IPv4 = normalizeAgentIP(report.IPv4, true)
	report.IPv6 = normalizeAgentIP(report.IPv6, false)

	localIP, localIsV4 := normalizePrivateLocalIP(report.LocalIP)

	peerIP, peerIsV4, peerIsPrivate = normalizePeerIP(rawRemoteIP)
	if peerIP != "" && isDockerBridgePeer(peerIP) {
		peerIP = ""
		peerIsPrivate = false
	}

	if localIP != "" && (peerIP == "" || (peerIsPrivate && isInContainer())) {
		peerIP = localIP
		peerIsV4 = localIsV4
		peerIsPrivate = true
	}

	if peerIP == "" {
		return "", false, false, report.IPv4, report.IPv6
	}
	if peerIsPrivate {
		if peerIsV4 {
			return peerIP, true, true, peerIP, ""
		}
		return peerIP, false, true, "", peerIP
	}
	if peerIsV4 {
		return peerIP, true, false, peerIP, report.IPv6
	}
	return peerIP, false, false, report.IPv4, peerIP
}

// verifyAgentSecret 校验 Agent 携带的密钥是否有效。
//
// 两个可接受来源：
//   - AGENT_SECRET 环境变量派生值（getAgentSecret）
//   - 面板自身的 SECRET（即安装时下发给 Agent 的注册密钥）
//
// 对已注册节点同样必须校验：本接口在 auth 白名单中是公开的，若按 client_id
// 放行，任意人猜到/拿到 client_id 即可冒名上报，改写 servers.Host 与
// DetectedIPv4 —— 前者会作为 SSH 连接目标（凭据外泄），后者驱动 DDNS
// 改写 Cloudflare 解析（DNS 劫持）。
func (s *Server) verifyAgentSecret(provided string) bool {
	if provided == "" {
		return false
	}
	expected := s.getAgentSecret()
	if subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1 {
		return true
	}
	if s.cfg.Secret != "" && subtle.ConstantTimeCompare([]byte(provided), []byte(s.cfg.Secret)) == 1 {
		return true
	}
	return false
}

// processAgentReport 处理 Agent 上报。
//
// 鉴权对「已注册」与「新注册」一视同仁：两者都必须通过密钥校验。
// 历史上已注册节点免校验，那等于把 client_id 当成凭据，而它是公开传输的标识符。
func (s *Server) processAgentReport(report *model.AgentReport, remoteIP string) (*model.Server, error) {
	if report.ClientID == "" {
		return nil, fmt.Errorf("client_id 不能为空")
	}

	if report.Stats == nil {
		return nil, fmt.Errorf("stats 数据不能为空")
	}

	if report.Version != "" && report.Stats.AgentVersion == "" {
		report.Stats.AgentVersion = report.Version
	}

	if !s.verifyAgentSecret(report.Secret) {
		return nil, ErrAgentAuthFailed
	}

	// 优先以连接对端 IP 作为节点身份地址（包括内网直连时的私网 / CGNAT 对端 IP）；
	// 仅在检测到 Docker bridge 容器自身默认网关（docker-proxy SNAT 跳点）时忽略对端并回退到自报公网地址。
	rawRemoteIP := strings.TrimSpace(remoteIP)
	peerIP, peerIsV4, peerIsPrivate, effectiveV4, effectiveV6 := resolveAgentPeerAddresses(rawRemoteIP, report)
	remoteIP = peerIP

	// 1. Check if the server is already a registered node in the database
	srv, err := s.serverRepo.GetByID(report.ClientID)
	if err != nil {
		return nil, fmt.Errorf("查询服务器失败: %w", err)
	}

	// 2. New node registration
	if srv == nil {

		// Auto-register new node
		nodeName := report.Name
		if nodeName == "" {
			nodeName = report.Stats.HostName
		}
		if nodeName == "" {
			nodeName = "Node-" + report.ClientID[:8]
		}

		host := peerIP
		if host == "" {
			host = effectiveV4
		}
		if host == "" {
			host = effectiveV6
		}

		srv = &model.Server{
			ID:       report.ClientID,
			Name:     nodeName,
			Host:     host,
			SSHPort:  22,
			AuthType: model.AuthTypeAgent,
			SSHUser:  "root",
			// 首个心跳可能早于异步公网 IP 探测。此时先留空，后续心跳
			// 再按真实地址推断，不能把“尚未探测”误判为双栈。
			NetworkType:   "",
			PublicVisible: true,
			Status:        model.ServerStatusOnline,
			DetectedIPv4:  effectiveV4,
			DetectedIPv6:  effectiveV6,
		}

		if srv.DetectedIPv4 != "" && srv.DetectedIPv6 != "" {
			srv.NetworkType = model.NetworkTypeDualStack
		} else if srv.DetectedIPv6 != "" {
			if peerIsPrivate {
				srv.NetworkType = model.NetworkTypeIPv6Only
			} else {
				// 首个公网心跳若只含有 IPv6，可能由于异步公网 IPv4 探测仍在网络传输中，
				// 暂设为 DualStack，允许后续心跳补齐上报的 IPv4，而非立即草率锁死为 ipv6_only
				srv.NetworkType = model.NetworkTypeDualStack
			}
		} else if srv.DetectedIPv4 != "" {
			srv.NetworkType = model.NetworkTypeIPv4Only
		}

		if report.StealthReport {
			srv.StealthReport = true
			srv.StealthIntervalSec = model.NormalizeStealthIntervalSec(report.StealthIntervalSec)
			srv.StealthConnThreshold = model.NormalizeStealthConnThreshold(report.StealthConnThreshold)
			srv.StealthNoTunnel = report.StealthNoTunnel
		}

		if err := s.serverRepo.Create(srv); err != nil {
			return nil, fmt.Errorf("自动注册服务器失败: %w", err)
		}
		fmt.Printf("🎉 [Agent] 检测到新节点注册上线: %s (%s, IP: %s)\n", srv.Name, srv.ID, host)
	} else {
		// 冲突拦截：若同一 client_id 在 30 秒内刚收到过另一台主机（IP 或主机名不同）的上报，
		// 拒绝后来的机器，防止两台机器共用同一个编码导致主机列表信息来回闪烁覆盖。
		curHostName := strings.TrimSpace(report.Stats.HostName)
		if val, ok := s.agentIdentities.Load(srv.ID); ok {
			prev := val.(agentIdentitySnapshot)
			if time.Since(prev.seenAt) <= 30*time.Second {
				ipConflict := (peerIP != "" && prev.remoteIP != "" && peerIP != prev.remoteIP) ||
					(!peerIsPrivate && report.IPv4 != "" && prev.ipv4 != "" && report.IPv4 != prev.ipv4) ||
					(!peerIsPrivate && report.IPv6 != "" && prev.ipv6 != "" && report.IPv6 != prev.ipv6)
				hostConflict := curHostName != "" && prev.hostName != "" && curHostName != prev.hostName
				if ipConflict || hostConflict {
					return nil, fmt.Errorf("%w (%s): 请在面板「添加主机」点击「换新编码」生成新编码后重新安装", ErrAgentClientIDConflict, srv.ID)
				}
			}
		}

		// Existing node: update attributes if changed
		changed := false
		// Capture the pre-update addresses so we can tell an actual IP change
		// apart from cosmetic updates (rename, latency, and so on). Only a real
		// address change should wake the DDNS synchronizer.
		prevV4 := srv.ResolvedIPv4()
		prevV6 := srv.ResolvedIPv6()

		// 节点已存在：主机名称完全由数据库与控制台用户管理，心跳汇报决不能修改或覆盖主机名。

		// 清理 Docker bridge 模式下可能误写入的容器网桥网关地址。
		if peerIP == "" && rawRemoteIP != "" {
			if strings.TrimSpace(srv.Host) == rawRemoteIP {
				srv.Host = ""
				changed = true
			}
			if strings.TrimSpace(srv.DetectedIPv4) == rawRemoteIP {
				srv.DetectedIPv4 = ""
				changed = true
			}
			if strings.TrimSpace(srv.DetectedIPv6) == rawRemoteIP {
				srv.DetectedIPv6 = ""
				changed = true
			}
		}

		if srv.NetworkType == model.NetworkTypeIPv6Only {
			// IPv6-only 节点：锁定只认 IPv6，清空不可用的 IPv4 并保持 Host 指向可用 IPv6
			if srv.DetectedIPv4 != "" {
				srv.DetectedIPv4 = ""
				changed = true
			}
			if effectiveV6 != "" && srv.DetectedIPv6 != effectiveV6 {
				srv.DetectedIPv6 = effectiveV6
				changed = true
			}
			if srv.DetectedIPv6 != "" && srv.Host != srv.DetectedIPv6 {
				srv.Host = srv.DetectedIPv6
				changed = true
			}
		} else if srv.NetworkType == model.NetworkTypeIPv4Only || srv.NetworkType == model.NetworkTypeIPv4NAT {
			// IPv4-only / NAT 节点
			if effectiveV6 != "" {
				if srv.DetectedIPv6 != effectiveV6 {
					srv.DetectedIPv6 = effectiveV6
					changed = true
				}
				// 若当前为纯 IPv4 机器且具备合法公网 IPv6，自动升级为双栈节点
				if srv.NetworkType == model.NetworkTypeIPv4Only {
					srv.NetworkType = model.NetworkTypeDualStack
					changed = true
				}
			} else if srv.NetworkType == model.NetworkTypeIPv4Only {
				// 仅在无有效 IPv6 时，清理可能残留的无效 IPv6
				if srv.DetectedIPv6 != "" {
					srv.DetectedIPv6 = ""
					changed = true
				}
			}
			if srv.NetworkType == model.NetworkTypeIPv4NAT {
				// NAT 机器的 IPv4 通常为公网端口映射入口 IP，仅在尚未设置 DetectedIPv4 时采纳自动解析结果，已手动设置时严禁覆盖
				if srv.DetectedIPv4 == "" && effectiveV4 != "" {
					srv.DetectedIPv4 = effectiveV4
					changed = true
				}
			} else if effectiveV4 != "" && srv.DetectedIPv4 != effectiveV4 {
				srv.DetectedIPv4 = effectiveV4
				changed = true
			}
			if srv.DetectedIPv4 != "" && srv.Host != srv.DetectedIPv4 {
				srv.Host = srv.DetectedIPv4
				changed = true
			}
		} else {
			// Dual-stack 或未定类型：以对端连接 IP 为主，公网双栈场景允许补齐另一协议族
			if effectiveV4 != "" && srv.DetectedIPv4 != effectiveV4 {
				srv.DetectedIPv4 = effectiveV4
				changed = true
			}
			if effectiveV6 != "" && srv.DetectedIPv6 != effectiveV6 {
				srv.DetectedIPv6 = effectiveV6
				changed = true
			}
			if peerIP != "" && peerIsPrivate {
				if peerIsV4 && srv.DetectedIPv6 != "" {
					srv.DetectedIPv6 = ""
					changed = true
				} else if !peerIsV4 && srv.DetectedIPv4 != "" {
					srv.DetectedIPv4 = ""
					changed = true
				}
			}
			if srv.DetectedIPv4 == "" {
				if parsed := net.ParseIP(srv.Host); parsed != nil && parsed.To4() != nil {
					srv.DetectedIPv4 = parsed.To4().String()
					changed = true
				}
			}
			if srv.DetectedIPv6 == "" {
				if parsed := net.ParseIP(srv.Host); parsed != nil && parsed.To4() == nil {
					srv.DetectedIPv6 = parsed.String()
					changed = true
				}
			}

			preferredHost := peerIP
			if preferredHost == "" {
				preferredHost = effectiveV4
			}
			if preferredHost == "" {
				preferredHost = effectiveV6
			}
			if preferredHost == "" {
				preferredHost = srv.DetectedIPv4
			}
			if preferredHost == "" {
				preferredHost = srv.DetectedIPv6
			}
			if preferredHost != "" && srv.Host != preferredHost {
				srv.Host = preferredHost
				changed = true
			}
		}

		if srv.AuthType != model.AuthTypeAgent {
			srv.AuthType = model.AuthTypeAgent
			changed = true
		}

		// 仅在未配置网络类型时进行初次自动推断；若用户已显式指定 (ipv6_only / ipv4_only / ipv4_nat / dual_stack)，绝不覆盖
		if srv.NetworkType == "" {
			hasV4 := srv.ResolvedIPv4() != ""
			hasV6 := srv.ResolvedIPv6() != ""
			if hasV4 && hasV6 {
				srv.NetworkType = model.NetworkTypeDualStack
				changed = true
			} else if hasV6 {
				srv.NetworkType = model.NetworkTypeIPv6Only
				changed = true
			} else if hasV4 {
				srv.NetworkType = model.NetworkTypeIPv4Only
				changed = true
			}
		}
		if changed {
			_ = s.serverRepo.Update(srv)
		}

		// 归属地由 Agent 在本机探测后随心跳上报（Cloudflare trace 只能反映
		// 发起请求方的国家，服务端代查得到的是面板服务器的位置，对节点是错的）。
		//
		// 两点必须注意：
		//  1. 字段为空（**旧版 Agent 不带此字段**）时必须跳过，绝不能清空已有值——
		//     否则一次服务端升级就会让所有存量节点国旗集体消失。
		//  2. 走独立的 UpdateGeo 而不并入上面的 Update：那里拿到的是部分字段
		//     快照，混写会用陈旧值覆盖刚解析出的结果。
		if cc := strings.ToUpper(strings.TrimSpace(report.CountryCode)); geo.IsValidCountryCode(cc) {
			targetIP := srv.ResolvedIPv4()
			if targetIP == "" {
				targetIP = srv.ResolvedIPv6()
			}
			if srv.CountryCode != cc || srv.GeoResolvedIP != targetIP {
				_, nameCN := geo.FlagOf(cc)
				if err := s.serverRepo.UpdateGeo(srv.ID, cc, nameCN, srv.ResolvedIPv4(), time.Now()); err != nil {
					log.Printf("[GeoIP] 更新节点 %s 归属地失败: %v", srv.Name, err)
				}
			}
		}

		// IP drift detected: hand off to the DDNS manager so the Cloudflare
		// record follows the new address within seconds rather than on the next
		// scheduled sweep.
		if srv.ResolvedIPv4() != prevV4 || srv.ResolvedIPv6() != prevV6 {
			if s.ddnsManager != nil {
				s.ddnsManager.NotifyServerIP(srv.ID)
			}
		}
	}

	// 记录当前在线主机的身份快照，用于拦截多机复用同一 client_id
	s.agentIdentities.Store(srv.ID, agentIdentitySnapshot{
		ipv4:     report.IPv4,
		ipv6:     report.IPv6,
		remoteIP: remoteIP,
		hostName: strings.TrimSpace(report.Stats.HostName),
		seenAt:   time.Now(),
	})

	// Update ProbeStats in manager and broadcast to WebSocket
	s.probeManager.UpdateAgentStats(srv, report.Stats)

	// Automated disk auto-cleanup check (especially protects NAT VPS with small disk space)
	if report.Stats != nil {
		s.checkAutoCleanDisk(srv, report.Stats)
	}

	// Automated Agent Hot-Upgrade: Only when the server version is strictly greater than the client Agent version,
	// automatically dispatch an upgrade command so all VPS agents keep in sync without manual intervention.
	if s.version != "" && s.version != "dev" && report.Stats != nil && report.Stats.AgentVersion != "" && compareVersions(s.version, report.Stats.AgentVersion) > 0 {
		now := time.Now()
		if val, ok := s.lastUpgradeAttempt.Load(srv.ID); !ok || now.Sub(val.(time.Time)) > 15*time.Minute {
			s.lastUpgradeAttempt.Store(srv.ID, now)
			var jitterBytes [8]byte
			jitterMs := 2000
			if _, rErr := rand.Read(jitterBytes[:]); rErr == nil {
				jitterMs += int(binary.LittleEndian.Uint64(jitterBytes[:]) % 13001)
			}
			go func(serverID, serverName, currentVer, targetVer string, delayMs int) {
				time.Sleep(time.Duration(delayMs) * time.Millisecond) // stagger multi-node hot upgrades
				agentConn := s.agentHub.GetAgent(serverID)
				if agentConn != nil {
					fmt.Printf("🔄 [AutoUpgrade] 节点 %s (ID: %s) 运行的 Agent 版本 (v%s) 落后于服务端 (v%s)，自动下发热升级指令...\n",
						serverName, serverID, currentVer, targetVer)
					_ = agentConn.SendFrame(model.FrameUpgrade, 0, nil)
				}
			}(srv.ID, srv.Name, report.Stats.AgentVersion, s.version, jitterMs)
		}
	}

	return srv, nil
}

// compareVersions compares two version strings (supports both semver e.g. "2.2.55" and CalVer e.g. "20264701").
// Returns 1 if v1 > v2, -1 if v1 < v2, and 0 if equal or uncomparable.
func compareVersions(v1, v2 string) int {
	clean1 := strings.TrimPrefix(strings.TrimSpace(v1), "v")
	clean2 := strings.TrimPrefix(strings.TrimSpace(v2), "v")
	if clean1 == clean2 {
		return 0
	}
	if clean1 == "dev" || clean2 == "dev" || clean1 == "" || clean2 == "" {
		return 0
	}
	parts1 := parseVersionParts(clean1)
	parts2 := parseVersionParts(clean2)
	maxLen := len(parts1)
	if len(parts2) > maxLen {
		maxLen = len(parts2)
	}
	for i := 0; i < maxLen; i++ {
		var n1, n2 int
		if i < len(parts1) {
			n1 = parts1[i]
		}
		if i < len(parts2) {
			n2 = parts2[i]
		}
		if n1 > n2 {
			return 1
		}
		if n1 < n2 {
			return -1
		}
	}
	return 0
}

func parseVersionParts(v string) []int {
	// 8-digit CalVer format: YYYYWWNN (Year 4 digits, Week 2 digits, Seq 2 digits)
	if len(v) == 8 && isAllDigits(v) {
		y, _ := strconv.Atoi(v[:4])
		w, _ := strconv.Atoi(v[4:6])
		s, _ := strconv.Atoi(v[6:8])
		return []int{y, w, s}
	}
	raw := strings.Split(v, ".")
	res := make([]int, len(raw))
	for i, p := range raw {
		res[i], _ = strconv.Atoi(p)
	}
	return res
}

func isAllDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (s *Server) buildAgentRuntimeConfig(srv *model.Server) model.AgentRuntimeConfig {
	if srv == nil || !srv.StealthReport {
		return model.AgentRuntimeConfig{
			StealthReport:        false,
			StealthIntervalSec:   model.DefaultStealthIntervalSec,
			StealthConnThreshold: model.DefaultStealthConnThreshold,
			StealthNoTunnel:      false,
		}
	}
	return model.AgentRuntimeConfig{
		StealthReport:        true,
		StealthIntervalSec:   model.NormalizeStealthIntervalSec(srv.StealthIntervalSec),
		StealthConnThreshold: model.NormalizeStealthConnThreshold(srv.StealthConnThreshold),
		StealthNoTunnel:      srv.StealthNoTunnel,
	}
}

func (s *Server) agentWSReadTimeout(serverID string) time.Duration {
	if val, ok := s.agentStealthDeadlines.Load(serverID); ok {
		if stealth, isBool := val.(bool); isBool && stealth {
			return 180 * time.Second
		}
	}
	return 60 * time.Second
}

func (s *Server) pushAgentRuntimeConfig(serverID string, srv *model.Server) {
	if s == nil || serverID == "" {
		return
	}
	cfg := s.buildAgentRuntimeConfig(srv)
	s.agentStealthDeadlines.Store(serverID, cfg.StealthReport)
	if s.agentHub == nil {
		return
	}
	if agentConn := s.agentHub.GetAgent(serverID); agentConn != nil {
		if payload, err := json.Marshal(cfg); err == nil {
			_ = agentConn.SendFrame(model.FrameConfigPush, 0, payload)
		}
	}
}

// POST /api/v1/agent/report
func (s *Server) handleAgentReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var report model.AgentReport
	if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析上报数据失败: "+err.Error())
		return
	}

	remoteIP := s.getClientIP(r)

	srv, err := s.processAgentReport(&report, remoteIP)
	if err != nil {
		// 鉴权失败回 401，让 Agent 与运维能一眼区分「密钥不对」和「数据不合法」
		if errors.Is(err, ErrAgentAuthFailed) {
			s.writeError(w, http.StatusUnauthorized, err.Error())
			return
		}
		if errors.Is(err, ErrAgentClientIDConflict) {
			s.writeError(w, http.StatusConflict, err.Error())
			return
		}
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"status":       "ok",
		"server_id":    srv.ID,
		"name":         srv.Name,
		"agent_config": s.buildAgentRuntimeConfig(srv),
	})
}

// POST /api/v1/agent/check-id
// 安装脚本在落盘 client.id 与启动服务前调用，提前拦截重复编码与无效密钥。
func (s *Server) handleAgentCheckID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req struct {
		ClientID string `json:"client_id"`
		Secret   string `json:"secret"`
		Hostname string `json:"hostname"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, http.StatusBadRequest, "解析校验请求失败: "+err.Error())
		return
	}
	if !s.verifyAgentSecret(req.Secret) {
		s.writeError(w, http.StatusUnauthorized, ErrAgentAuthFailed.Error())
		return
	}
	clientID := strings.TrimSpace(req.ClientID)
	if clientID == "" {
		s.writeError(w, http.StatusBadRequest, "client_id 不能为空")
		return
	}

	srv, err := s.serverRepo.GetByID(clientID)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "查询服务器失败: "+err.Error())
		return
	}
	if srv == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
		return
	}

	rawRemoteIP := strings.TrimSpace(s.getClientIP(r))
	remoteIP, _, _ := normalizePeerIP(rawRemoteIP)
	if remoteIP != "" && isDockerBridgePeer(remoteIP) {
		remoteIP = ""
	}
	reqHost := strings.TrimSpace(req.Hostname)

	if val, ok := s.agentIdentities.Load(srv.ID); ok {
		prev := val.(agentIdentitySnapshot)
		if time.Since(prev.seenAt) <= 30*time.Second {
			ipConflict := remoteIP != "" && prev.remoteIP != "" && remoteIP != prev.remoteIP &&
				remoteIP != prev.ipv4 && remoteIP != prev.ipv6
			hostConflict := reqHost != "" && prev.hostName != "" && reqHost != prev.hostName
			if ipConflict || hostConflict {
				s.writeError(w, http.StatusConflict, fmt.Sprintf("%s (%s): 请在面板「添加主机」点击「换新编码」生成新编码后重新安装", ErrAgentClientIDConflict, srv.ID))
				return
			}
		}
	} else if s.agentHub != nil && s.agentHub.GetAgent(srv.ID) != nil {
		if remoteIP != "" && srv.Host != "" && remoteIP != srv.Host && remoteIP != srv.DetectedIPv4 && remoteIP != srv.DetectedIPv6 {
			s.writeError(w, http.StatusConflict, fmt.Sprintf("%s (%s): 请在面板「添加主机」点击「换新编码」生成新编码后重新安装", ErrAgentClientIDConflict, srv.ID))
			return
		}
	}

	s.writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

// GET /install.sh & GET /api/v1/agent/install.sh
// handleAgentInstallScript 返回**静态**安装脚本。
//
// 安全约束（勿回退）：脚本正文不得包含任何服务端数据。
//   - 曾把 AGENT_SECRET 直接替换进正文，而该端点在 auth 白名单中是公开的
//     ——任何人 curl 一次即可拿到全面板共用的 Agent 密钥，进而顶替真实 Agent
//     接管 Web 终端、改写节点 IP 与 DNS 绑定。
//   - 曾用未经校验的 r.Host 拼进 SERVER_URL，配合双引号占位符形成
//     Host 头注入 → 未认证即可投递的 RCE 载荷。
//
// 现在服务端地址与密钥一律由命令行参数传入（控制台生成的安装命令本就带
// --server/--secret），脚本因此可以被安全地公开分发。
func (s *Server) handleAgentInstallScript(w http.ResponseWriter, r *http.Request) {
	scriptTemplate := `#!/bin/sh
# ==============================================================================
# QY-DASH Agent 一键全自动安装脚本
# 支持: Debian / Ubuntu / CentOS / RHEL / Oracle Linux / Rocky / AlmaLinux /
#       Fedora / Amazon Linux / openSUSE / SLES / Arch Linux (Systemd)
#       Alpine Linux (OpenRC)
# ==============================================================================
set -e

RED='\033[0;31m'
GREEN='\033[0;32m'
SKY='\033[0;36m'
YELLOW='\033[1;33m'
PLAIN='\033[0m'

# 服务端地址与注册密钥必须由命令行传入（见控制台生成的安装命令）
SERVER_URL=""
AGENT_SECRET=""
CLIENT_ID=""
NODE_NAME=""
TERM_USER=""
TERM_USER_EXPLICIT="false"
STEALTH_REPORT=""
STEALTH_INTERVAL=""
STEALTH_CONN_THRESHOLD=""
STEALTH_NO_TUNNEL=""
SERVICE_NAME="qy-agent"
ACTION="install"
CLEAN_INSTALL="false"

# 解析命令行参数 (POSIX sh 兼容)
while [ $# -gt 0 ]; do
    case "$1" in
        -s|--server)
            SERVER_URL="$2"
            shift 2
            ;;
        -p|-t|--secret|--token)
            AGENT_SECRET="$2"
            shift 2
            ;;
        --id|--client-id)
            CLIENT_ID="$2"
            shift 2
            ;;
        -n|--name)
            NODE_NAME="$2"
            shift 2
            ;;
        -u|--term-user)
            TERM_USER="$2"
            TERM_USER_EXPLICIT="true"
            shift 2
            ;;
        --stealth)
            STEALTH_REPORT="1"
            shift 1
            ;;
        --stealth-no-tunnel)
            STEALTH_REPORT="1"
            STEALTH_NO_TUNNEL="1"
            shift 1
            ;;
        --stealth-interval)
            STEALTH_INTERVAL="$2"
            STEALTH_REPORT="1"
            shift 2
            ;;
        --stealth-conn-limit)
            STEALTH_CONN_THRESHOLD="$2"
            STEALTH_REPORT="1"
            shift 2
            ;;
        --service-name)
            SERVICE_NAME="$2"
            shift 2
            ;;
        --clean|--reset)
            CLEAN_INSTALL="true"
            shift 1
            ;;
        --uninstall)
            ACTION="uninstall"
            shift 1
            ;;
        *)
            shift 1
            ;;
    esac
done

# 1. 检查 root 权限 (POSIX id -u)
CURRENT_UID="$(id -u 2>/dev/null || echo 1)"
if [ "$CURRENT_UID" -ne 0 ]; then
    printf "${RED}❌ 错误: 操作 Agent 必须使用 root 用户或 sudo 执行${PLAIN}\n"
    exit 1
fi

# 1.1 若通过 sudo / doas / pkexec 提权安装且未显式指定 --term-user，则记录原调用用户用于远程终端权限隔离
if [ -z "$TERM_USER" ] && [ "$TERM_USER_EXPLICIT" != "true" ]; then
    if [ -n "${SUDO_USER:-}" ] && [ "${SUDO_USER}" != "root" ]; then
        TERM_USER="${SUDO_USER}"
    elif [ -n "${DOAS_USER:-}" ] && [ "${DOAS_USER}" != "root" ]; then
        TERM_USER="${DOAS_USER}"
    elif [ -n "${PKEXEC_UID:-}" ]; then
        case "${PKEXEC_UID}" in
            *[!0-9]*) ;;
            *)
                if [ "${PKEXEC_UID}" -ne 0 ] 2>/dev/null; then
                    TERM_USER="$(id -nu "${PKEXEC_UID}" 2>/dev/null || true)"
                fi
                ;;
        esac
    fi
    if [ -z "$TERM_USER" ] && command -v logname >/dev/null 2>&1; then
        LOGIN_NAME="$(logname 2>/dev/null || true)"
        if [ -n "$LOGIN_NAME" ] && [ "$LOGIN_NAME" != "root" ]; then
            TERM_USER="$LOGIN_NAME"
        fi
    fi
    if [ -z "$TERM_USER" ] && [ -r /proc/self/loginuid ]; then
        LOGIN_UID="$(tr -d ' \t\r\n' < /proc/self/loginuid 2>/dev/null || true)"
        case "$LOGIN_UID" in
            ""|*[!0-9]*) ;;
            *)
                if [ "$LOGIN_UID" != "0" ] && [ "$LOGIN_UID" != "4294967295" ]; then
                    TERM_USER="$(id -nu "$LOGIN_UID" 2>/dev/null || true)"
                    if [ -z "$TERM_USER" ] && [ -r /etc/passwd ]; then
                        TERM_USER="$(awk -F: -v u="$LOGIN_UID" '$3 == u { print $1; exit }' /etc/passwd 2>/dev/null || true)"
                    fi
                fi
                ;;
        esac
    fi
    if [ -z "$TERM_USER" ] && command -v tty >/dev/null 2>&1; then
        TTY_PATH=""
        if [ -t 0 ]; then
            TTY_PATH="$(tty 2>/dev/null || true)"
        elif [ -t 1 ]; then
            TTY_PATH="$(tty <&1 2>/dev/null || true)"
        elif [ -t 2 ]; then
            TTY_PATH="$(tty <&2 2>/dev/null || true)"
        fi
        if [ -n "$TTY_PATH" ] && [ -e "$TTY_PATH" ]; then
            TTY_OWNER="$(stat -c '%U' "$TTY_PATH" 2>/dev/null || stat -f '%Su' "$TTY_PATH" 2>/dev/null || true)"
            if [ -n "$TTY_OWNER" ] && [ "$TTY_OWNER" != "root" ] && [ "$TTY_OWNER" != "UNKNOWN" ]; then
                TERM_USER="$TTY_OWNER"
            fi
        fi
    fi
    if [ -z "$TERM_USER" ] && [ "$CLEAN_INSTALL" != "true" ] && [ -f /etc/qy-agent/term.user ]; then
        SAVED_TERM_USER="$(tr -d ' \t\r\n' < /etc/qy-agent/term.user 2>/dev/null || true)"
        if [ -n "$SAVED_TERM_USER" ] && [ "$SAVED_TERM_USER" != "root" ]; then
            TERM_USER="$SAVED_TERM_USER"
        fi
    fi
fi
if [ "$TERM_USER" = "root" ]; then
    TERM_USER=""
elif [ -n "$TERM_USER" ]; then
    case "$TERM_USER" in
        *[!A-Za-z0-9._-]*)
            printf "${YELLOW}⚠️  忽略非法的终端用户名 (--term-user): %s${PLAIN}\n" "${TERM_USER}"
            TERM_USER=""
            ;;
        *)
            if ! id "${TERM_USER}" >/dev/null 2>&1; then
                printf "${YELLOW}⚠️  系统中不存在用户 %s，远程终端将沿用默认权限${PLAIN}\n" "${TERM_USER}"
                TERM_USER=""
            elif [ "$(id -u "${TERM_USER}" 2>/dev/null || echo 0)" -eq 0 ]; then
                TERM_USER=""
            fi
            ;;
    esac
fi

# 1.2 校验服务名（支持自定义伪装服务名，防关键字进程/单元扫描）
if [ -z "$SERVICE_NAME" ]; then
    SERVICE_NAME="qy-agent"
fi
case "$SERVICE_NAME" in
    *[!A-Za-z0-9._-]*)
        printf "${RED}❌ 错误: 非法的服务名 (--service-name): %s${PLAIN}\n" "${SERVICE_NAME}"
        exit 1
        ;;
esac

# 2. 识别系统 Init 管理器 (Systemd vs OpenRC)
INIT_SYSTEM=""
if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
    INIT_SYSTEM="systemd"
elif [ -f /sbin/openrc-run ] || command -v rc-service >/dev/null 2>&1; then
    INIT_SYSTEM="openrc"
fi

# 如果是卸载流程
if [ "$ACTION" = "uninstall" ]; then
    printf "${YELLOW}正在卸载服务 (${SERVICE_NAME})...${PLAIN}\n"
    if [ "$INIT_SYSTEM" = "systemd" ]; then
        systemctl stop "${SERVICE_NAME}" >/dev/null 2>&1 || true
        systemctl stop qy-dash-agent >/dev/null 2>&1 || true
        systemctl stop qy-agent >/dev/null 2>&1 || true
        systemctl disable "${SERVICE_NAME}" >/dev/null 2>&1 || true
        systemctl disable qy-dash-agent >/dev/null 2>&1 || true
        systemctl disable qy-agent >/dev/null 2>&1 || true
        rm -f "/etc/systemd/system/${SERVICE_NAME}.service" /etc/systemd/system/qy-dash-agent.service /etc/systemd/system/qy-agent.service
        systemctl daemon-reload >/dev/null 2>&1 || true
    elif [ "$INIT_SYSTEM" = "openrc" ]; then
        rc-service "${SERVICE_NAME}" stop >/dev/null 2>&1 || true
        rc-service qy-dash-agent stop >/dev/null 2>&1 || true
        rc-service qy-agent stop >/dev/null 2>&1 || true
        rc-update del "${SERVICE_NAME}" default >/dev/null 2>&1 || true
        rc-update del qy-dash-agent default >/dev/null 2>&1 || true
        rc-update del qy-agent default >/dev/null 2>&1 || true
        rm -f "/etc/init.d/${SERVICE_NAME}" /etc/init.d/qy-dash-agent /etc/init.d/qy-agent
    else
        pkill -f "/usr/local/bin/${SERVICE_NAME}" >/dev/null 2>&1 || true
        pkill -f "/usr/local/bin/qy-dash-agent" >/dev/null 2>&1 || true
        pkill -f "/usr/local/bin/qy-agent" >/dev/null 2>&1 || true
    fi
    rm -f "/usr/local/bin/${SERVICE_NAME}" /usr/local/bin/qy-dash-agent /usr/local/bin/qy-agent
    rm -f "/var/log/${SERVICE_NAME}.log" /var/log/qy-dash-agent.log /var/log/qy-agent.log
    rm -f /etc/qy-agent/term.user /etc/qy-dash-agent/term.user
    printf "${GREEN}✔ QY-DASH Agent 服务与可执行文件已清理完毕。${PLAIN}\n"
    exit 0
fi

if [ -z "$SERVER_URL" ]; then
    printf "${RED}❌ 错误: 未指定服务端地址！请使用 -s <URL> 传入${PLAIN}\n"
    exit 1
fi

if [ -z "$AGENT_SECRET" ]; then
    printf "${RED}❌ 错误: 未指定注册密钥！请使用 -p <SECRET> 传入${PLAIN}\n"
    printf "   注册密钥可在控制台「添加主机」页面查看${PLAIN}\n"
    exit 1
fi

if [ -n "$CLIENT_ID" ]; then
    case "$CLIENT_ID" in
        *[!A-Za-z0-9._-]*)
            printf "${RED}❌ 错误: 无效的节点唯一编码 (--id): %s${PLAIN}\n" "${CLIENT_ID}"
            exit 1
            ;;
    esac

    # 安装前向服务端预检编码与密钥，防止多台主机重复使用同一编码导致互踢闪烁
    LOCAL_HOSTNAME="$(hostname 2>/dev/null | tr -d '\r\n"\\' || true)"
    SAFE_SECRET="$(printf '%s' "$AGENT_SECRET" | tr -d '\r\n"\\')"
    CHECK_PAYLOAD="{\"client_id\":\"${CLIENT_ID}\",\"secret\":\"${SAFE_SECRET}\",\"hostname\":\"${LOCAL_HOSTNAME}\"}"
    CHECK_CODE=""
    if command -v curl >/dev/null 2>&1; then
        CHECK_CODE="$(curl -sS -o /dev/null -w '%{http_code}' --connect-timeout 5 --max-time 8 -X POST -H 'Content-Type: application/json' -d "${CHECK_PAYLOAD}" "${SERVER_URL}/api/v1/agent/check-id" 2>/dev/null || true)"
    elif command -v wget >/dev/null 2>&1; then
        CHECK_CODE="$(wget -q -S -O /dev/null --timeout=8 --header='Content-Type: application/json' --post-data="${CHECK_PAYLOAD}" "${SERVER_URL}/api/v1/agent/check-id" 2>&1 | awk '/^  HTTP\//{c=$2} END{print c}' || true)"
    fi
    if [ "$CHECK_CODE" = "409" ]; then
        printf "${RED}❌ 安装中止: 节点编码 %s 已被另一台在线主机占用！${PLAIN}\n" "${CLIENT_ID}"
        printf "${YELLOW}💡 请回到面板「添加主机」弹窗点击「换新编码」生成新编码后，再重新复制安装命令。${PLAIN}\n"
        exit 1
    elif [ "$CHECK_CODE" = "401" ]; then
        printf "${RED}❌ 安装中止: Agent 注册密钥验证失败，请检查 --secret 参数。${PLAIN}\n"
        exit 1
    fi
fi

printf "${SKY}====================================================${PLAIN}\n"
printf "${SKY}       ⚡ 正在安装 / 覆盖更新 QY-DASH Agent        ${PLAIN}\n"
printf "${SKY}====================================================${PLAIN}\n"
printf "📍 服务端地址: ${GREEN}%s${PLAIN}\n" "${SERVER_URL}"
if [ -n "$CLIENT_ID" ]; then
    printf "🆔 节点唯一编码: ${GREEN}%s${PLAIN}\n" "${CLIENT_ID}"
fi
if [ -n "$NODE_NAME" ]; then
    printf "🏷️  节点别名: ${GREEN}%s${PLAIN}\n" "${NODE_NAME}"
fi
if [ -n "$TERM_USER" ]; then
    printf "👤 远程终端用户: ${GREEN}%s${PLAIN} (复用安装用户权限)\n" "${TERM_USER}"
fi
if [ "$STEALTH_REPORT" = "1" ]; then
    if [ "$STEALTH_NO_TUNNEL" = "1" ]; then
        printf "🕶️  静默上报模式: ${GREEN}已启用 (无常驻连接 + 低频随机短连接 + 高连接静默)${PLAIN}\n"
    else
        printf "🕶️  静默上报模式: ${GREEN}已启用 (低连接特征 + 高连接数静默)${PLAIN}\n"
    fi
fi
if [ "$SERVICE_NAME" != "qy-agent" ]; then
    printf "🛡️  伪装服务名称: ${GREEN}%s${PLAIN}\n" "${SERVICE_NAME}"
fi

# 3. 识别操作系统与架构 (支持 Linux 与 macOS)
OS_RAW="$(uname -s)"
case "$OS_RAW" in
    Linux|linux)
        BIN_OS="linux"
        ;;
    Darwin|darwin)
        BIN_OS="darwin"
        ;;
    *)
        printf "${RED}❌ 不支持的操作系统: %s (Windows 请使用 PowerShell 安装命令)${PLAIN}\n" "${OS_RAW}"
        exit 1
        ;;
esac

ARCH="$(uname -m)"
case "$ARCH" in
    x86_64|amd64)
        BIN_ARCH="amd64"
        ;;
    aarch64|arm64)
        BIN_ARCH="arm64"
        ;;
    *)
        printf "${RED}❌ 不支持的 CPU 架构: %s${PLAIN}\n" "${ARCH}"
        exit 1
        ;;
esac
printf "🔍 检测到系统环境: ${GREEN}%s/%s (%s)${PLAIN}\n" "${BIN_OS}" "${BIN_ARCH}" "${ARCH}"

# 4. 停止正在运行的旧服务，避免写入时遭遇 Text file busy
if [ "$INIT_SYSTEM" = "systemd" ]; then
    systemctl stop "${SERVICE_NAME}" >/dev/null 2>&1 || true
    systemctl stop qy-dash-agent >/dev/null 2>&1 || true
    systemctl stop qy-agent >/dev/null 2>&1 || true
elif [ "$INIT_SYSTEM" = "openrc" ]; then
    rc-service "${SERVICE_NAME}" stop >/dev/null 2>&1 || true
    rc-service qy-dash-agent stop >/dev/null 2>&1 || true
    rc-service qy-agent stop >/dev/null 2>&1 || true
else
    pkill -f "${SERVICE_NAME}" >/dev/null 2>&1 || true
    pkill -f "qy-dash-agent" >/dev/null 2>&1 || true
    pkill -f "qy-agent" >/dev/null 2>&1 || true
fi

# 5. 按需补齐下载工具、CA 根证书与基础网络诊断工具 (traceroute/ping)
# 注意：Oracle Linux 8/9、RHEL 8/9、Rocky 8/9 等最小化镜像默认预装 curl-minimal，
# 若已有 curl 命令却再安装 curl，会因包冲突导致 dnf/yum 整条命令失败；因此只安装缺失组件。
NEED_DL=""
if ! command -v curl >/dev/null 2>&1 && ! command -v wget >/dev/null 2>&1; then
    NEED_DL="1"
fi
NEED_TRACEROUTE=""
if ! command -v traceroute >/dev/null 2>&1; then
    NEED_TRACEROUTE="1"
fi
NEED_PING=""
if ! command -v ping >/dev/null 2>&1; then
    NEED_PING="1"
fi

if [ -n "$NEED_DL" ] || [ -n "$NEED_TRACEROUTE" ] || [ -n "$NEED_PING" ]; then
    PKGS=""
    if [ -n "$NEED_DL" ]; then
        PKGS="$PKGS curl"
    fi
    if [ -n "$NEED_TRACEROUTE" ]; then
        PKGS="$PKGS traceroute"
    fi

    if command -v apk >/dev/null 2>&1; then
        if [ -n "$NEED_PING" ]; then PKGS="$PKGS iputils"; fi
        PKGS="$PKGS ca-certificates"
        printf "📦 正在补齐依赖组件 (%s)...\n" "${PKGS# }"
        apk add --no-cache $PKGS >/dev/null 2>&1 || true
    elif command -v apt-get >/dev/null 2>&1; then
        if [ -n "$NEED_PING" ]; then PKGS="$PKGS iputils-ping"; fi
        PKGS="$PKGS ca-certificates"
        printf "📦 正在补齐依赖组件 (%s)...\n" "${PKGS# }"
        export DEBIAN_FRONTEND=noninteractive
        apt-get install -y --no-install-recommends $PKGS >/dev/null 2>&1 || {
            apt-get update -y >/dev/null 2>&1 && apt-get install -y --no-install-recommends $PKGS >/dev/null 2>&1 || true
        }
    elif command -v dnf >/dev/null 2>&1; then
        if [ -n "$NEED_PING" ]; then PKGS="$PKGS iputils"; fi
        PKGS="$PKGS ca-certificates"
        printf "📦 正在补齐依赖组件 (%s)...\n" "${PKGS# }"
        dnf install -y -q --setopt=timeout=10 $PKGS >/dev/null 2>&1 || true
    elif command -v microdnf >/dev/null 2>&1; then
        if [ -n "$NEED_PING" ]; then PKGS="$PKGS iputils"; fi
        PKGS="$PKGS ca-certificates"
        printf "📦 正在补齐依赖组件 (%s)...\n" "${PKGS# }"
        microdnf install -y $PKGS >/dev/null 2>&1 || true
    elif command -v yum >/dev/null 2>&1; then
        if [ -n "$NEED_PING" ]; then PKGS="$PKGS iputils"; fi
        PKGS="$PKGS ca-certificates"
        printf "📦 正在补齐依赖组件 (%s)...\n" "${PKGS# }"
        yum install -y -q --setopt=timeout=10 --setopt=retries=1 $PKGS >/dev/null 2>&1 || true
    elif command -v zypper >/dev/null 2>&1; then
        if [ -n "$NEED_PING" ]; then PKGS="$PKGS iputils"; fi
        PKGS="$PKGS ca-certificates"
        printf "📦 正在补齐依赖组件 (%s)...\n" "${PKGS# }"
        zypper --non-interactive install --no-recommends $PKGS >/dev/null 2>&1 || true
    elif command -v pacman >/dev/null 2>&1; then
        if [ -n "$NEED_PING" ]; then PKGS="$PKGS iputils"; fi
        PKGS="$PKGS ca-certificates"
        printf "📦 正在补齐依赖组件 (%s)...\n" "${PKGS# }"
        pacman -Sy --noconfirm --needed $PKGS >/dev/null 2>&1 || true
    elif command -v tdnf >/dev/null 2>&1; then
        if [ -n "$NEED_PING" ]; then PKGS="$PKGS iputils"; fi
        PKGS="$PKGS ca-certificates"
        printf "📦 正在补齐依赖组件 (%s)...\n" "${PKGS# }"
        tdnf install -y $PKGS >/dev/null 2>&1 || true
    fi
fi

# 6. 下载 Agent 二进制至临时文件并安全落盘（避免 mv 保留 /tmp 的 SELinux 上下文）
INSTALL_DIR="/usr/local/bin"
if [ "$SERVICE_NAME" = "qy-agent" ]; then
    AGENT_BIN="${INSTALL_DIR}/qy-dash-agent"
else
    AGENT_BIN="${INSTALL_DIR}/${SERVICE_NAME}"
fi
AGENT_TMP="/tmp/${SERVICE_NAME}.tmp.$$"
mkdir -p "${INSTALL_DIR}" /tmp
rm -f "${AGENT_TMP}" "/usr/local/bin/qy-dash-agent.tmp" "/usr/local/bin/qy-agent.tmp" 2>/dev/null || true

DOWNLOAD_URL="${SERVER_URL}/api/v1/agent/bin/${BIN_OS}-${BIN_ARCH}"
printf "📥 正在从服务端下载最新 Agent: %s ...\n" "${DOWNLOAD_URL}"

DOWNLOAD_SUCCESS=false
if command -v curl >/dev/null 2>&1; then
    if curl -fsSL --connect-timeout 10 --max-time 120 "${DOWNLOAD_URL}" -o "${AGENT_TMP}"; then
        DOWNLOAD_SUCCESS=true
    else
        printf "${YELLOW}⚠️ curl 下载或校验失败，尝试使用 wget 备用通道...${PLAIN}\n"
    fi
fi

if [ "$DOWNLOAD_SUCCESS" != "true" ] && command -v wget >/dev/null 2>&1; then
    if wget -qO "${AGENT_TMP}" "${DOWNLOAD_URL}"; then
        DOWNLOAD_SUCCESS=true
    fi
fi

if [ "$DOWNLOAD_SUCCESS" != "true" ] || [ ! -s "${AGENT_TMP}" ]; then
    printf "${RED}❌ 下载 Agent 客户端失败！${PLAIN}\n"
    printf "常见排查建议:\n"
    printf "1. 运行 'df -h /' 检查磁盘根目录是否已满 (需至少 15MB 可用空间)\n"
    printf "2. 若为老旧 CentOS 7 / RHEL 7 提示证书错误，可先更新根证书: 'yum update -y ca-certificates && update-ca-trust'\n"
    printf "3. 若系统使用 Snap 安装的 curl，可能受沙箱隔离限制，可安装 wget 后重试\n"
    printf "4. 检查 /tmp 与 /usr/local/bin 目录是否被挂载为只读或存在权限限制\n"
    rm -f "${AGENT_TMP}" 2>/dev/null || true
    exit 1
fi

rm -f "${AGENT_BIN}"
if command -v install >/dev/null 2>&1; then
    install -m 0755 "${AGENT_TMP}" "${AGENT_BIN}"
else
    cp -f "${AGENT_TMP}" "${AGENT_BIN}"
    chmod 755 "${AGENT_BIN}"
fi
rm -f "${AGENT_TMP}"
if [ "$SERVICE_NAME" = "qy-agent" ]; then
    ln -sf "${AGENT_BIN}" "${INSTALL_DIR}/qy-agent"
    if command -v restorecon >/dev/null 2>&1; then
        restorecon -F "${AGENT_BIN}" "${INSTALL_DIR}/qy-agent" >/dev/null 2>&1 || true
    fi
elif command -v restorecon >/dev/null 2>&1; then
    restorecon -F "${AGENT_BIN}" >/dev/null 2>&1 || true
fi
printf "${GREEN}✓ 客户端二进制已就绪: %s${PLAIN}\n" "${AGENT_BIN}"

# 7. 持久化配置目录与节点编码绑定
mkdir -p /etc/qy-dash-agent /etc/qy-agent
if [ -n "$CLIENT_ID" ]; then
    printf "🆔 绑定节点唯一编码: ${GREEN}%s${PLAIN}\n" "${CLIENT_ID}"
    rm -f /etc/qy-dash-agent/client_id /etc/qy-agent/client_id /etc/qy-agent/client.id \
          /root/.qy-agent/client.id "${HOME}/.qy-agent/client.id" ./client.id 2>/dev/null || true
    printf '%s' "${CLIENT_ID}" > /etc/qy-agent/client.id
    chmod 644 /etc/qy-agent/client.id
elif [ "$CLEAN_INSTALL" = "true" ]; then
    printf "🧹 正在清除旧节点 ID 以作为全新节点注册...\n"
    rm -f /etc/qy-dash-agent/client_id /etc/qy-agent/client_id /etc/qy-agent/client.id \
          /root/.qy-agent/client.id "${HOME}/.qy-agent/client.id" ./client.id 2>/dev/null || true
fi
if [ -n "$TERM_USER" ]; then
    printf '%s' "${TERM_USER}" > /etc/qy-agent/term.user
    chmod 644 /etc/qy-agent/term.user
elif [ "$TERM_USER_EXPLICIT" = "true" ] || [ "$CLEAN_INSTALL" = "true" ]; then
    rm -f /etc/qy-agent/term.user /etc/qy-dash-agent/term.user 2>/dev/null || true
fi

# 8. 组装启动参数（节点编码与别名通过环境变量注入，避免空格或旧版二进制 flag 兼容问题）
ARGS="--server ${SERVER_URL} --secret ${AGENT_SECRET}"
if [ -n "$TERM_USER" ]; then
    ARGS="${ARGS} --term-user ${TERM_USER}"
fi
SYSTEMD_ENV_ID_LINE=""
if [ -n "$CLIENT_ID" ]; then
    SYSTEMD_ENV_ID_LINE="Environment=\"CLIENT_ID=${CLIENT_ID}\""
fi
SYSTEMD_ENV_NAME_LINE=""
if [ -n "$NODE_NAME" ]; then
    ESCAPED_NODE_NAME="$(printf '%s' "$NODE_NAME" | sed 's/\\/\\\\/g; s/"/\\"/g')"
    SYSTEMD_ENV_NAME_LINE="Environment=\"NODE_NAME=${ESCAPED_NODE_NAME}\""
fi
SYSTEMD_ENV_TERM_USER_LINE=""
if [ -n "$TERM_USER" ]; then
    SYSTEMD_ENV_TERM_USER_LINE="Environment=\"TERM_USER=${TERM_USER}\""
fi
SYSTEMD_ENV_STEALTH_LINES=""
if [ "$STEALTH_REPORT" = "1" ]; then
    SYSTEMD_ENV_STEALTH_LINES="Environment=\"STEALTH_REPORT=1\""
    if [ "$STEALTH_NO_TUNNEL" = "1" ]; then
        SYSTEMD_ENV_STEALTH_LINES="${SYSTEMD_ENV_STEALTH_LINES}
Environment=\"STEALTH_NO_TUNNEL=1\""
    fi
    if [ -n "$STEALTH_INTERVAL" ]; then
        SYSTEMD_ENV_STEALTH_LINES="${SYSTEMD_ENV_STEALTH_LINES}
Environment=\"STEALTH_INTERVAL=${STEALTH_INTERVAL}\""
    fi
    if [ -n "$STEALTH_CONN_THRESHOLD" ]; then
        SYSTEMD_ENV_STEALTH_LINES="${SYSTEMD_ENV_STEALTH_LINES}
Environment=\"STEALTH_CONN_THRESHOLD=${STEALTH_CONN_THRESHOLD}\""
    fi
fi

# 9. 配置守护服务并启动
if [ "$INIT_SYSTEM" = "systemd" ]; then
    SERVICE_FILE="/etc/systemd/system/${SERVICE_NAME}.service"
    printf "⚙️ 正在配置 systemd 系统守护服务: %s ...\n" "${SERVICE_FILE}"

    cat <<EOF > "${SERVICE_FILE}"
[Unit]
Description=${SERVICE_NAME} System Monitor Service
After=network.target network-online.target
Wants=network-online.target

[Service]
Type=simple
Environment="AGENT_SERVICE_NAME=${SERVICE_NAME}"
${SYSTEMD_ENV_ID_LINE}
${SYSTEMD_ENV_NAME_LINE}
${SYSTEMD_ENV_TERM_USER_LINE}
${SYSTEMD_ENV_STEALTH_LINES}
ExecStart=${AGENT_BIN} ${ARGS}
Restart=always
RestartSec=3s
LimitNOFILE=65535
CPUQuota=20%
MemoryMax=128M
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
EOF

    if command -v restorecon >/dev/null 2>&1; then
        restorecon -F "${SERVICE_FILE}" >/dev/null 2>&1 || true
    fi
    systemctl daemon-reload
    systemctl enable "${SERVICE_NAME}" >/dev/null 2>&1
    systemctl restart "${SERVICE_NAME}"

    sleep 1
    if systemctl is-active --quiet "${SERVICE_NAME}" >/dev/null 2>&1; then
        printf "${SKY}====================================================${PLAIN}\n"
        printf "${GREEN}🎉 Agent 服务 (${SERVICE_NAME}) 安装/更新成功并已顺利启动！(Systemd)${PLAIN}\n"
        printf "📡 节点已自动连接至服务端控制台，请在 Web 面板查看。\n"
        printf "📋 查看运行日志: ${YELLOW}journalctl -u ${SERVICE_NAME} -f${PLAIN}\n"
        printf "${SKY}====================================================${PLAIN}\n"
    else
        printf "${RED}⚠️ 服务启动可能遇到问题，正在检查状态:${PLAIN}\n"
        systemctl status "${SERVICE_NAME}" --no-pager || true
        exit 1
    fi

elif [ "$INIT_SYSTEM" = "openrc" ]; then
    INIT_FILE="/etc/init.d/${SERVICE_NAME}"
    printf "⚙️ 正在配置 OpenRC 系统守护服务 (Alpine Linux): %s ...\n" "${INIT_FILE}"
    mkdir -p /var/log
    OPENRC_ENV_ID_LINE=""
    if [ -n "$CLIENT_ID" ]; then
        OPENRC_ENV_ID_LINE="export CLIENT_ID='${CLIENT_ID}'"
    fi
    OPENRC_ENV_NAME_LINE=""
    if [ -n "$NODE_NAME" ]; then
        ESCAPED_SQ_NAME="$(printf '%s' "$NODE_NAME" | sed "s/'/'\\\\''/g")"
        OPENRC_ENV_NAME_LINE="export NODE_NAME='${ESCAPED_SQ_NAME}'"
    fi
    OPENRC_ENV_TERM_USER_LINE=""
    if [ -n "$TERM_USER" ]; then
        OPENRC_ENV_TERM_USER_LINE="export TERM_USER='${TERM_USER}'"
    fi
    OPENRC_ENV_STEALTH_LINES=""
    if [ "$STEALTH_REPORT" = "1" ]; then
        OPENRC_ENV_STEALTH_LINES="export STEALTH_REPORT=1"
        if [ "$STEALTH_NO_TUNNEL" = "1" ]; then
            OPENRC_ENV_STEALTH_LINES="${OPENRC_ENV_STEALTH_LINES}
export STEALTH_NO_TUNNEL=1"
        fi
        if [ -n "$STEALTH_INTERVAL" ]; then
            OPENRC_ENV_STEALTH_LINES="${OPENRC_ENV_STEALTH_LINES}
export STEALTH_INTERVAL='${STEALTH_INTERVAL}'"
        fi
        if [ -n "$STEALTH_CONN_THRESHOLD" ]; then
            OPENRC_ENV_STEALTH_LINES="${OPENRC_ENV_STEALTH_LINES}
export STEALTH_CONN_THRESHOLD='${STEALTH_CONN_THRESHOLD}'"
        fi
    fi

    if [ -x /sbin/supervise-daemon ] || command -v supervise-daemon >/dev/null 2>&1; then
        cat <<EOF > "${INIT_FILE}"
#!/sbin/openrc-run

name="${SERVICE_NAME}"
description="${SERVICE_NAME} System Monitor Service"
export AGENT_SERVICE_NAME='${SERVICE_NAME}'
${OPENRC_ENV_ID_LINE}
${OPENRC_ENV_NAME_LINE}
${OPENRC_ENV_TERM_USER_LINE}
${OPENRC_ENV_STEALTH_LINES}
supervisor="supervise-daemon"
command="${AGENT_BIN}"
command_args="${ARGS}"
supervise_daemon_args="--stdout /var/log/${SERVICE_NAME}.log --stderr /var/log/${SERVICE_NAME}.log"

depend() {
    need net
    after firewall
}
EOF
    else
        cat <<EOF > "${INIT_FILE}"
#!/sbin/openrc-run

name="${SERVICE_NAME}"
description="${SERVICE_NAME} System Monitor Service"
export AGENT_SERVICE_NAME='${SERVICE_NAME}'
${OPENRC_ENV_ID_LINE}
${OPENRC_ENV_NAME_LINE}
${OPENRC_ENV_TERM_USER_LINE}
${OPENRC_ENV_STEALTH_LINES}
command="${AGENT_BIN}"
command_args="${ARGS}"
command_background=true
pidfile="/run/${SERVICE_NAME}.pid"
output_log="/var/log/${SERVICE_NAME}.log"
error_log="/var/log/${SERVICE_NAME}.log"

depend() {
    need net
    after firewall
}
EOF
    fi

    chmod 755 "${INIT_FILE}"
    rc-update add "${SERVICE_NAME}" default >/dev/null 2>&1 || true
    rc-service "${SERVICE_NAME}" restart >/dev/null 2>&1 || rc-service "${SERVICE_NAME}" start >/dev/null 2>&1

    sleep 1
    if rc-service "${SERVICE_NAME}" status >/dev/null 2>&1; then
        printf "${SKY}====================================================${PLAIN}\n"
        printf "${GREEN}🎉 Agent 服务 (${SERVICE_NAME}) 安装/更新成功并已顺利启动！(Alpine OpenRC)${PLAIN}\n"
        printf "📡 节点已自动连接至服务端控制台，请在 Web 面板查看。\n"
        printf "📋 查看运行日志: ${YELLOW}tail -f /var/log/${SERVICE_NAME}.log${PLAIN}\n"
        printf "⚙️ 服务状态管理: ${YELLOW}rc-service ${SERVICE_NAME} status|restart${PLAIN}\n"
        printf "${SKY}====================================================${PLAIN}\n"
    else
        printf "${RED}⚠️ OpenRC 服务启动可能遇到问题，正在检查状态:${PLAIN}\n"
        rc-service "${SERVICE_NAME}" status || true
        exit 1
    fi

else
    printf "⚠️ 未检测到 systemd 或 OpenRC 服务管理器，正在以后台常驻进程方式启动...\n"
    mkdir -p /var/log
    export AGENT_SERVICE_NAME="${SERVICE_NAME}"
    if [ -n "$CLIENT_ID" ]; then
        export CLIENT_ID
    fi
    if [ -n "$NODE_NAME" ]; then
        export NODE_NAME
    fi
    if [ -n "$TERM_USER" ]; then
        export TERM_USER
    fi
    if [ "$STEALTH_REPORT" = "1" ]; then
        export STEALTH_REPORT
        if [ "$STEALTH_NO_TUNNEL" = "1" ]; then export STEALTH_NO_TUNNEL; fi
        if [ -n "$STEALTH_INTERVAL" ]; then export STEALTH_INTERVAL; fi
        if [ -n "$STEALTH_CONN_THRESHOLD" ]; then export STEALTH_CONN_THRESHOLD; fi
    fi
    nohup "${AGENT_BIN}" ${ARGS} >"/var/log/${SERVICE_NAME}.log" 2>&1 &
    sleep 1
    printf "${SKY}====================================================${PLAIN}\n"
    printf "${GREEN}🎉 Agent 服务 (${SERVICE_NAME}) 已在后台启动！${PLAIN}\n"
    printf "📡 节点已连接至服务端控制台，请在 Web 面板查看。\n"
    printf "📋 查看运行日志: ${YELLOW}tail -f /var/log/${SERVICE_NAME}.log${PLAIN}\n"
    printf "${SKY}====================================================${PLAIN}\n"
fi
`

	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(scriptTemplate))
}

// GET /api/v1/agent/bin/:target
// Supports: amd64, arm64, linux-amd64, linux-arm64, darwin-amd64, darwin-arm64, windows-amd64, windows-arm64
func (s *Server) handleAgentBinaryDownload(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimPrefix(r.URL.Path, "/api/v1/agent/bin/")
	raw = strings.TrimSuffix(raw, ".exe")
	raw = strings.TrimSpace(strings.ToLower(raw))

	osName := "linux"
	arch := "amd64"
	switch {
	case strings.HasPrefix(raw, "linux-"):
		osName = "linux"
		arch = strings.TrimPrefix(raw, "linux-")
	case strings.HasPrefix(raw, "darwin-"):
		osName = "darwin"
		arch = strings.TrimPrefix(raw, "darwin-")
	case strings.HasPrefix(raw, "windows-"):
		osName = "windows"
		arch = strings.TrimPrefix(raw, "windows-")
	default:
		arch = raw
	}
	if arch != "amd64" && arch != "arm64" {
		arch = "amd64"
	}

	ext := ""
	if osName == "windows" {
		ext = ".exe"
	}
	fileName := fmt.Sprintf("qy-agent-%s-%s%s", osName, arch, ext)
	dashFileName := fmt.Sprintf("qy-dash-agent-%s-%s%s", osName, arch, ext)

	candidatePaths := []string{
		fmt.Sprintf("/app/agents/%s", fileName),
		fmt.Sprintf("/app/agents/%s", dashFileName),
		fmt.Sprintf("bin/dist/agents/%s", fileName),
		fmt.Sprintf("bin/dist/agents/%s", dashFileName),
		fmt.Sprintf("bin/%s", fileName),
		fmt.Sprintf("/app/bin/%s", fileName),
		fmt.Sprintf("/data/agents/%s", fileName),
	}
	if osName == "linux" {
		candidatePaths = append(candidatePaths, "/app/bin/qy-agent", "/app/qy-agent", "bin/qy-agent")
	}

	for _, p := range candidatePaths {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			serveAgentBinaryWithHash(w, r, p, fileName)
			return
		}
	}

	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		binP := filepath.Join(dir, "qy-agent"+ext)
		if osName == "linux" {
			if fi, err := os.Stat(binP); err == nil && !fi.IsDir() {
				serveAgentBinaryWithHash(w, r, binP, fileName)
				return
			}
		}
	}

	s.writeError(w, http.StatusNotFound, fmt.Sprintf("未在服务端找到适用于 %s/%s 的 qy-agent 二进制文件", osName, arch))
}

func serveAgentBinaryWithHash(w http.ResponseWriter, r *http.Request, filePath, downloadName string) {
	if f, err := os.Open(filePath); err == nil {
		h := sha256.New()
		if _, err := io.Copy(h, f); err == nil {
			w.Header().Set("X-Agent-SHA256", hex.EncodeToString(h.Sum(nil)))
		}
		_ = f.Close()
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	if downloadName != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s", downloadName))
	}
	http.ServeFile(w, r, filePath)
}

// GET /install.ps1 & GET /api/v1/agent/install.ps1
func (s *Server) handleAgentInstallPS1(w http.ResponseWriter, r *http.Request) {
	ps1 := `# QY-DASH Agent Windows PowerShell Installer
param(
    [string]$Server = "",
    [string]$Secret = "",
    [string]$Id = "",
    [string]$Name = ""
)
$ErrorActionPreference = "Stop"
if (-not $Server -or -not $Secret) {
    Write-Host "Usage: irm <URL>/install.ps1 | iex (or pass -Server and -Secret)" -ForegroundColor Red
    exit 1
}
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
$installDir = "$env:ProgramData\qy-agent"
New-Item -ItemType Directory -Force -Path $installDir | Out-Null
$binPath = "$installDir\qy-dash-agent.exe"
$dlUrl = "$($Server.TrimEnd('/'))/api/v1/agent/bin/windows-$arch"
Write-Host "Downloading QY-DASH Agent from $dlUrl ..." -ForegroundColor Cyan
Invoke-WebRequest -Uri $dlUrl -OutFile $binPath -UseBasicParsing
$argList = @("--server", $Server, "--secret", $Secret)
if ($Id) { $argList += @("--id", $Id) }
if ($Name) { $argList += @("--name", $Name) }
$taskName = "QY-DASH-Agent"
$action = New-ScheduledTaskAction -Execute $binPath -Argument ($argList -join " ")
$trigger = New-ScheduledTaskTrigger -AtStartup
$principal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -RunLevel Highest
Register-ScheduledTask -TaskName $taskName -Action $action -Trigger $trigger -Principal $principal -Force | Out-Null
Start-ScheduledTask -TaskName $taskName
Write-Host "QY-DASH Agent installed and started via Task Scheduler ($taskName)." -ForegroundColor Green
`
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(ps1))
}

func newRandomNodeID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%016x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// GET /api/v1/agent/install-info (Requires Web Auth)
func (s *Server) handleAgentInstallInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	serverURL := s.getServerURL(r)
	secret := s.getAgentSecret()

	nodeID := ""
	serverName := ""
	if reqServerID := strings.TrimSpace(r.URL.Query().Get("server_id")); reqServerID != "" {
		srv, err := s.serverRepo.GetByID(reqServerID)
		if err != nil || srv == nil {
			s.writeError(w, http.StatusNotFound, "指定节点不存在")
			return
		}
		nodeID = srv.ID
		serverName = srv.Name
	} else {
		nodeID = newRandomNodeID()
	}

	installCmd := fmt.Sprintf("curl -fsSL %s/install.sh | sh -s -- --server %s --secret %s --id %s", serverURL, serverURL, secret, nodeID)
	dockerCmd := fmt.Sprintf("docker run -d --name qy-dash-agent --restart always --net=host ghcr.io/%s:latest /app/qy-dash-agent --server %s --secret %s --id %s",
		"wenfer/qy-dash", serverURL, secret, nodeID)
	windowsCmd := fmt.Sprintf(`$s="$env:TEMP\qy-install.ps1"; irm %s/install.ps1 -OutFile $s; & $s -Server '%s' -Secret '%s' -Id '%s'`, serverURL, serverURL, secret, nodeID)

	resp := map[string]any{
		"server_url":  serverURL,
		"secret":      secret,
		"node_id":     nodeID,
		"install_cmd": installCmd,
		"docker_cmd":  dockerCmd,
		"windows_cmd": windowsCmd,
	}
	if serverName != "" {
		resp["server_name"] = serverName
	}
	s.writeJSON(w, http.StatusOK, resp)
}

// GET /api/v1/agent/ws (prefer X-Agent-Client-ID / X-Agent-Secret headers, fallback to legacy query params)
func (s *Server) handleAgentControlWS(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	clientID := strings.TrimSpace(r.Header.Get("X-Agent-Client-ID"))
	if clientID == "" {
		clientID = query.Get("client_id")
	}
	if clientID == "" {
		http.Error(w, "Bad Request: client_id required", http.StatusBadRequest)
		return
	}

	secret := strings.TrimSpace(r.Header.Get("X-Agent-Secret"))
	if secret == "" {
		secret = query.Get("secret")
	}

	// 鉴权：已注册节点同样必须通过密钥校验。
	// 该通道承载远程终端与部署指令，仅凭 client_id 放行等于把 shell 暴露给
	// 任何拿到该标识符的人；client_id 在每次上报中都会明文传输，不是秘密。
	if !s.verifyAgentSecret(secret) {
		http.Error(w, "Unauthorized: invalid agent secret", http.StatusUnauthorized)
		return
	}

	remoteIP := s.getClientIP(r)

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(model.AgentMaxWSReadLimit)

	caps := model.ParseAgentCapabilities(r.Header.Get("X-Agent-Capabilities"))
	client := s.agentHub.RegisterAgentWithCaps(clientID, conn, caps)
	defer s.agentHub.UnregisterAgent(clientID, conn)

	if s.serverRepo != nil {
		if srv, err := s.serverRepo.GetByID(clientID); err == nil && srv != nil {
			s.pushAgentRuntimeConfig(clientID, srv)
		}
	}

	// Agent 上线时，自动异步同步专属代理客户端配置
	go func(sid string) {
		timeoutCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := s.SyncProxyClientsForServer(timeoutCtx, sid); err != nil {
			log.Printf("[代理同步] Agent 上线后服务器 %s 同步失败: %v", sid, err)
		}
	}(clientID)

	// 设置读超时（常规 60s，静默模式 180s），
	// 若超时未收到任何数据则视为底层网络已半开断开，主动释放连接资源，杜绝僵死 socket 累积
	_ = conn.SetReadDeadline(time.Now().Add(s.agentWSReadTimeout(clientID)))
	conn.SetPingHandler(func(appData string) error {
		_ = conn.SetReadDeadline(time.Now().Add(s.agentWSReadTimeout(clientID)))
		return client.SendPong([]byte(appData))
	})

	// Multiplexed packet reading loop over the single persistent WebSocket
	for {
		msgType, data, err := conn.ReadMessage()
		if err != nil {
			if !websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				fmt.Printf("[%s] ℹ️ [AgentWS] 客户端 %s (IP: %s) 断开: %v\n", time.Now().Format("15:04:05"), clientID, remoteIP, err)
			}
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(s.agentWSReadTimeout(clientID)))

		if msgType != websocket.BinaryMessage {
			continue
		}

		frameType, sessionID, payload, ok := model.DecodeFrame(data)
		if !ok {
			continue
		}

		switch frameType {
		case model.FramePing:
			if s.probeManager != nil {
				s.probeManager.TouchAgentLiveness(clientID)
			}
			_ = client.SendFrame(model.FramePong, 0, nil)

		case model.FramePong:
			// keepalive ack

		case model.FrameReport:
			var report model.AgentReport
			if err := json.Unmarshal(payload, &report); err == nil {
				// Enforce binding to the authenticated WS clientID to prevent cross-node spoofing
				report.ClientID = clientID
				_, _ = s.processAgentReport(&report, remoteIP)
			}

		case model.FrameTermData:
			if sess := s.agentHub.GetTerminalSessionForClient(clientID, sessionID); sess != nil {
				_ = sess.WriteToBrowser(websocket.BinaryMessage, payload)
			}

		case model.FrameTermClose:
			if sess := s.agentHub.GetTerminalSessionForClient(clientID, sessionID); sess != nil {
				if len(payload) > 0 {
					errMsg := string(payload)
					_ = sess.WriteToBrowser(websocket.TextMessage, []byte(fmt.Sprintf("\r\n\033[1;31m✖ 终端会话退出: %s\033[0m\r\n", errMsg)))
				} else {
					_ = sess.WriteToBrowser(websocket.TextMessage, []byte("\r\n\033[1;33m[终端会话已退出]\033[0m\r\n"))
				}
				s.agentHub.CloseTerminalSession(sessionID)
			}

		case model.FrameExecOutput:
			if len(payload) > 0 {
				s.agentHub.DispatchExecOutputForClient(clientID, sessionID, payload)
			}

		case model.FrameExecResp:
			if len(payload) >= 1 {
				exitCode := int(payload[0])
				output := string(payload[1:])
				s.agentHub.DispatchExecResultForClient(clientID, sessionID, exitCode, output)
			}

		case model.FrameFetchResp:
			s.agentHub.DispatchFetchResultForClient(clientID, sessionID, payload)

		case model.FramePingResult:
			if s.pingScheduler != nil {
				s.pingScheduler.HandleAgentResults(clientID, payload)
			}

		case model.FrameFileListResp, model.FrameFileStatResp, model.FrameFileMutateResp:
			s.agentHub.DispatchFileRPCForClient(clientID, sessionID, frameType, payload)

		case model.FrameFileOpenAck, model.FrameFileData, model.FrameFileAck, model.FrameFileEOF, model.FrameFileClose:
			s.agentHub.DispatchFileStreamForClient(clientID, sessionID, frameType, payload)

		case model.FrameTunnelOpenAck, model.FrameTunnelData, model.FrameTunnelWindow, model.FrameTunnelClose, model.FrameTunnelCloseWrite:
			s.agentHub.DispatchTunnelFrameForClient(clientID, sessionID, frameType, payload)
		}
	}
}

// POST /api/v1/servers/:id/upgrade-agent
func (s *Server) handleUpgradeAgent(w http.ResponseWriter, r *http.Request, serverID string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "目标服务器不存在")
		return
	}

	serverURL := s.getServerURL(r)
	secret := s.getAgentSecret()
	installCmd := fmt.Sprintf("curl -fsSL %s/install.sh | sh -s -- --server %s --secret %s", serverURL, serverURL, secret)

	agentConn := s.agentHub.GetAgent(serverID)
	if agentConn != nil {
		if err := agentConn.SendFrame(model.FrameUpgrade, 0, nil); err == nil {
			s.writeJSON(w, http.StatusOK, map[string]any{
				"status":  "ok",
				"mode":    "online",
				"message": "已成功向 Agent 下发热更新指令，被控端正在拉取最新程序并自动重启！",
				"command": installCmd,
			})
			return
		}
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"status":  "offline",
		"mode":    "manual",
		"message": "该节点当前长连接未就绪或处于离线状态，请登录 VPS 执行覆盖更新命令。",
		"command": installCmd,
	})
}
