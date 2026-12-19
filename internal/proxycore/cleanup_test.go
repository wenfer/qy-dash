package proxycore

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"qy-dash/internal/model"
)

func TestCleanupRemovesBothCoresAndKeepsAgent(t *testing.T) {
	for _, serviceManager := range []string{"systemd", "openrc", "process"} {
		t.Run(serviceManager, func(t *testing.T) {
			root := t.TempDir()
			var paths []string
			for _, core := range []string{"xray", "sing-box"} {
				for _, path := range []string{"/usr/local/bin/" + core, "/usr/bin/" + core, "/etc/systemd/system/" + core + ".service", "/etc/init.d/" + core, "/usr/local/etc/" + core + "/config.json", "/usr/local/etc/" + core + "/config.json.qy-bak", "/etc/" + core + "/config.json", "/var/log/" + core + ".log"} {
					path = root + path
					paths = append(paths, path)
					if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			agent := root + "/usr/local/bin/qy-agent"
			_ = os.WriteFile(agent, []byte("agent"), 0755)
			commands := root + "/commands"
			_ = os.Mkdir(commands, 0755)
			t.Setenv("QY_TEST_LOG", root+"/calls")
			for _, command := range []string{"systemctl", "rc-service", "rc-update", "pkill", "pgrep", "ufw", "firewall-cmd", "iptables", "ip6tables"} {
				if (command == "rc-service" || command == "rc-update") && serviceManager != "openrc" {
					continue
				}
				body := "#!/bin/sh\nprintf '%s %s\\n' '" + command + "' \"$*\" >> \"$QY_TEST_LOG\"\n"
				if command == "pgrep" || command == "iptables" || command == "ip6tables" {
					body += "exit 1\n"
				}
				if command == "rc-service" && serviceManager != "openrc" {
					body += "exit 1\n"
				}
				if err := os.WriteFile(commands+"/"+command, []byte(body), 0755); err != nil {
					t.Fatal(err)
				}
			}
			if serviceManager == "systemd" {
				_ = os.MkdirAll(root+"/run/systemd/system", 0755)
			}
			script := CleanupScript([]*model.XrayNode{{Protocol: model.ProtocolVLESSReality, ListenPort: 24443}, {Protocol: model.ProtocolHysteria2, ListenPort: 34443}})
			script = strings.NewReplacer("/usr/local/etc/", root+"/usr/local/etc/", "/usr/", root+"/usr/", "/etc/", root+"/etc/", "/lib/", root+"/lib/", "/var/", root+"/var/", "/run/", root+"/run/", "/tmp/qy-sing-box-install", root+"/work-sing-box", "/tmp/xray_install", root+"/work-xray").Replace(script)
			cmd := exec.Command("sh", "-c", script)
			cmd.Env = append(os.Environ(), "PATH="+commands+":/usr/bin:/bin")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("cleanup failed: %s: %v", out, err)
			}
			for _, path := range paths {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("left old core artifact %s", path)
				}
			}
			if _, err := os.Stat(agent); err != nil {
				t.Fatal("agent was removed")
			}
			calls, _ := os.ReadFile(root + "/calls")
			for _, rule := range []string{"24443/tcp", "34443/udp"} {
				if !strings.Contains(string(calls), rule) {
					t.Errorf("old firewall rule was not cleaned: %s", rule)
				}
			}
		})
	}
}

func TestCleanupForReplacePreservesStagingDirs(t *testing.T) {
	root := t.TempDir()
	var oldPaths []string
	for _, core := range []string{"xray", "sing-box"} {
		for _, path := range []string{"/usr/local/bin/" + core, "/usr/local/etc/" + core + "/config.json"} {
			full := root + path
			oldPaths = append(oldPaths, full)
			if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}

	stagingFiles := []string{
		root + "/work-sing-box/sing-box.tar.gz",
		root + "/work-xray/xray.zip",
	}
	for _, f := range stagingFiles {
		if err := os.MkdirAll(filepath.Dir(f), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("staged"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	commands := root + "/commands"
	_ = os.Mkdir(commands, 0755)
	t.Setenv("QY_TEST_LOG", root+"/calls")
	for _, command := range []string{"systemctl", "rc-service", "rc-update", "pkill", "pgrep", "ufw", "firewall-cmd", "iptables", "ip6tables"} {
		body := "#!/bin/sh\nprintf '%s %s\\n' '" + command + "' \"$*\" >> \"$QY_TEST_LOG\"\n"
		if command == "pgrep" || command == "iptables" || command == "ip6tables" || command == "rc-service" {
			body += "exit 1\n"
		}
		if err := os.WriteFile(commands+"/"+command, []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.MkdirAll(root+"/run/systemd/system", 0755)

	script := CleanupScriptForReplace([]*model.XrayNode{{Protocol: model.ProtocolVLESSReality, ListenPort: 24443}, {Protocol: model.ProtocolHysteria2, ListenPort: 34443}})
	if strings.Contains(script, "/tmp/qy-sing-box-install") || strings.Contains(script, "/tmp/xray_install") {
		t.Fatalf("replace cleanup script must not reference staging dirs: %s", script)
	}
	script = strings.NewReplacer("/usr/local/etc/", root+"/usr/local/etc/", "/usr/", root+"/usr/", "/etc/", root+"/etc/", "/lib/", root+"/lib/", "/var/", root+"/var/", "/run/", root+"/run/", "/tmp/qy-sing-box-install", root+"/work-sing-box", "/tmp/xray_install", root+"/work-xray").Replace(script)

	cmd := exec.Command("sh", "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+commands+":/usr/bin:/bin")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("replace cleanup failed: %s: %v", out, err)
	}

	for _, path := range oldPaths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("left old core artifact %s", path)
		}
	}
	for _, f := range stagingFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("staging file %s was removed or unreadable: %v", f, err)
		}
		if string(data) != "staged" {
			t.Fatalf("staging file %s content mutated: %q", f, string(data))
		}
	}
	calls, _ := os.ReadFile(root + "/calls")
	for _, rule := range []string{"24443/tcp", "34443/udp"} {
		if !strings.Contains(string(calls), rule) {
			t.Errorf("old firewall rule was not cleaned: %s", rule)
		}
	}
}
