package server

import (
	"strings"
	"testing"
)

func TestNicNamePatternRejectsInjection(t *testing.T) {
	invalid := []string{
		"",                          // 空
		"eth0; rm -rf /",            // 命令注入
		"eth0$(reboot)",             // 命令替换
		"eth0`id`",                  // 反引号
		"eth0 | ip link set lo down", // 管道
		"eth0\neth1",                // 换行
		"工具卡",                       // 非 ASCII
		"aaaaabbbbbbcccccdddd",      // 超过 IFNAMSIZ(15)
	}
	for _, name := range invalid {
		if nicNamePattern.MatchString(name) {
			t.Fatalf("网卡名 %q 应被拒绝", name)
		}
	}

	valid := []string{"eth0", "ens3", "enp0s3", "wlan0", "wg0", "tun0", "eth0.100", "eno1"}
	for _, name := range valid {
		if !nicNamePattern.MatchString(name) {
			t.Fatalf("合法网卡名 %q 不应被拒绝", name)
		}
	}
}

func TestIsVirtualNic(t *testing.T) {
	virtual := []string{"lo", "docker0", "br-57c1d40d0161", "vethf98d262", "virbr0", "vnet0", "podman0", "cni0", "cali1234", "flannel.1"}
	for _, name := range virtual {
		if !isVirtualNic(name) {
			t.Fatalf("虚拟网卡 %q 应被过滤", name)
		}
	}

	real := []string{"eth0", "ens3", "enp0s3", "wlan0", "wg0", "tun0", "ppp0"}
	for _, name := range real {
		if isVirtualNic(name) {
			t.Fatalf("真实网卡 %q 不应被过滤", name)
		}
	}
}

func TestParseNicList(t *testing.T) {
	out := "eth0|up\ndocker0|up\nbr-57c1d40d0161|up\nvethf98d262|down\neth1|down\n\nwlan0|weird\n"
	nics := parseNicList(out)

	// docker0 / br-* / veth* 必须被过滤，剩余 eth0/eth1/wlan0
	if len(nics) != 3 {
		t.Fatalf("应解析出 3 个真实网卡, got %d: %+v", len(nics), nics)
	}
	expectStates := map[string]string{"eth0": "up", "eth1": "down", "wlan0": "down"}
	for _, nic := range nics {
		if expectStates[nic.Name] != nic.State {
			t.Fatalf("网卡 %s 状态应为 %s, got %s", nic.Name, expectStates[nic.Name], nic.State)
		}
	}
}

func TestParseNicToggleOutput(t *testing.T) {
	out := "some noise\n===NIC_RESULT===\nIFACE=eth0\nBEFORE=up\nAFTER=down\n===END_NIC===\n"
	state, errMsg := parseNicToggleOutput(out)
	if errMsg != "" {
		t.Fatalf("正常输出不应报错: %s", errMsg)
	}
	if state != "down" {
		t.Fatalf("AFTER 应为 down, got %s", state)
	}

	notFound, errMsg2 := parseNicToggleOutput("===NIC_RESULT===\nERROR=not_found\n===END_NIC===")
	if errMsg2 == "" || !strings.Contains(errMsg2, "不存在") {
		t.Fatalf("not_found 应返回错误, got state=%s err=%q", notFound, errMsg2)
	}
}

func TestBuildToggleNicScriptQuotesIface(t *testing.T) {
	script := buildToggleNicScript("eth0", "down")
	if !strings.Contains(script, "IFACE='eth0'") {
		t.Fatalf("网卡名应以单引号包裹: %s", script)
	}
	if !strings.Contains(script, "ip link set \"...\"") == false && !strings.Contains(script, `ip link set "$IFACE" down`) {
		t.Fatalf("应包含 ip link set down: %s", script)
	}
}
