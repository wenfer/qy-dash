package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// 网卡禁用/启用：用于在面板上关闭指定上行网卡（例如已被送中的 IPv6 出口），
// 从源头屏蔽送中 IP 的对外出口。

// nicNamePattern Linux 网卡名合法性（内核 IFNAMSIZ 上限 15 字符）。
// 仅允许字母数字与 . _ -，杜绝经 shell 注入任意命令。
var nicNamePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,15}$`)

// isVirtualNic 虚拟网卡（docker 网桥/veth/libvirt 等）不可能是公网出口，
// 不允许列出与操作——禁用 docker0 会误伤主机上的容器。
func isVirtualNic(name string) bool {
	prefixes := []string{
		"docker", "br-", "veth", "virbr", "vnet", "podman",
		"cni", "cali", "flannel", "kube-ipvs", "lxdbr", "dummy",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return name == "lo"
}

// listNicsScript 列出网卡与管理状态（含 UP 标志即视为启用），每行输出 name|state。
const listNicsScript = `
ip -o link show 2>/dev/null | awk -F': ' '{
	name = $2;
	sub(/@.*/, "", name);
	state = ($3 ~ /<[^>]*UP/) ? "up" : "down";
	print name "|" state
}'`

// buildToggleNicScript 切换指定网卡的管理状态。
// iface 已在调用方经 nicNamePattern 严格校验，这里再用单引号包裹作双保险。
func buildToggleNicScript(iface, action string) string {
	return fmt.Sprintf(`
IFACE='%s'
if ! ip link show "$IFACE" >/dev/null 2>&1; then
	echo "===NIC_RESULT==="
	echo "ERROR=not_found"
	echo "===END_NIC==="
	exit 0
fi
BEFORE=$(ip -o link show "$IFACE" | awk -F': ' '{print $3}' | grep -oqw UP && echo up || echo down)
ip link set "$IFACE" %s
AFTER=$(ip -o link show "$IFACE" | awk -F': ' '{print $3}' | grep -oqw UP && echo up || echo down)
echo "===NIC_RESULT==="
echo "IFACE=$IFACE"
echo "BEFORE=$BEFORE"
echo "AFTER=$AFTER"
echo "===END_NIC==="`, iface, action)
}

// ServerNic 单个网卡及其管理状态。
type ServerNic struct {
	Name  string `json:"name"`
	State string `json:"state"` // "up" | "down"
}

// handleServerNics GET/POST /api/v1/servers/:id/nics
//   GET  列出真实网卡（已过滤虚拟接口）及启用状态
//   POST {iface, action: "down"|"up"} 切换网卡管理状态
func (s *Server) handleServerNics(w http.ResponseWriter, r *http.Request, serverID string) {
	srv, err := s.serverRepo.GetByID(serverID)
	if err != nil || srv == nil {
		s.writeError(w, http.StatusNotFound, "目标服务器不存在")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	runner, cleanup, err := s.getHostRunner(ctx, srv)
	if err != nil {
		s.writeError(w, http.StatusBadGateway, "无法建立与主机的执行通道: "+err.Error())
		return
	}
	defer cleanup()

	switch r.Method {
	case http.MethodGet:
		out, runErr := runner(listNicsScript)
		if runErr != nil {
			s.writeError(w, http.StatusInternalServerError, "获取网卡列表失败: "+runErr.Error())
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"server_id": serverID,
			"nics":      parseNicList(out),
		})

	case http.MethodPost:
		var req struct {
			Iface  string `json:"iface"`
			Action string `json:"action"` // "down" | "up"
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, "请求参数解析失败: "+err.Error())
			return
		}
		if !nicNamePattern.MatchString(req.Iface) {
			s.writeError(w, http.StatusBadRequest, "网卡名不合法")
			return
		}
		if isVirtualNic(req.Iface) {
			s.writeError(w, http.StatusBadRequest, "虚拟网卡（docker 网桥/veth 等）不允许操作")
			return
		}
		if req.Action != "down" && req.Action != "up" {
			s.writeError(w, http.StatusBadRequest, "action 仅支持 down/up")
			return
		}

		out, runErr := runner(buildToggleNicScript(req.Iface, req.Action))
		if runErr != nil {
			s.writeError(w, http.StatusInternalServerError, "切换网卡状态失败: "+runErr.Error())
			return
		}

		state, errMsg := parseNicToggleOutput(out)
		if errMsg != "" {
			s.writeError(w, http.StatusBadRequest, errMsg)
			return
		}
		if state != "up" && state != "down" {
			s.writeError(w, http.StatusInternalServerError, "切换网卡状态失败：无法从主机回读网卡状态")
			return
		}

		var msg string
		if state == "down" {
			msg = fmt.Sprintf("网卡 %s 已禁用，对应出口 IP 将不可达。注意：若主机当前连接经过该网卡可能导致失联，届时需通过主机商 VNC/控制台恢复。", req.Iface)
		} else {
			msg = fmt.Sprintf("网卡 %s 已启用。出口已变化，建议重新执行 IP 质量检测确认送中状态。", req.Iface)
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"server_id": serverID,
			"iface":     req.Iface,
			"state":     state,
			"message":   msg,
		})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// parseNicList 解析 listNicsScript 输出（name|state），过滤虚拟接口。
func parseNicList(out string) []ServerNic {
	var nics []ServerNic
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.Contains(line, "|") {
			continue
		}
		parts := strings.SplitN(line, "|", 2)
		name := strings.TrimSpace(parts[0])
		state := strings.TrimSpace(parts[1])
		if name == "" || isVirtualNic(name) {
			continue
		}
		if state != "up" && state != "down" {
			state = "down"
		}
		nics = append(nics, ServerNic{Name: name, State: state})
	}
	return nics
}

// parseNicToggleOutput 解析切换脚本的键值输出，返回操作后的状态。
func parseNicToggleOutput(out string) (string, string) {
	in := false
	kv := make(map[string]string)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "===NIC_RESULT===" {
			in = true
			continue
		}
		if line == "===END_NIC===" {
			break
		}
		if in {
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 {
				kv[parts[0]] = parts[1]
			}
		}
	}
	if kv["ERROR"] == "not_found" {
		return "", "网卡不存在或已被移除"
	}
	return strings.ToLower(strings.TrimSpace(kv["AFTER"])), ""
}
