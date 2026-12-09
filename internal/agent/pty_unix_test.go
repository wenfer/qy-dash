//go:build !windows

package agent

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePasswdShell(t *testing.T) {
	passwd := `
# comment line
root:x:0:0:root:/root:/bin/bash
sync:x:4:65534:sync:/bin:/bin/sync
www-data:x:33:33:www-data:/var/www:/usr/sbin/nologin
disabled:x:1001:1001::/home/disabled:/bin/false
ubuntu:x:1000:1000:Ubuntu:/home/ubuntu:/bin/zsh
`
	if got := parsePasswdShell([]byte(passwd), "ubuntu"); got != "/bin/zsh" {
		t.Fatalf("expected /bin/zsh for ubuntu, got %q", got)
	}
	if got := parsePasswdShell([]byte(passwd), "www-data"); got != "" {
		t.Fatalf("expected empty shell for nologin, got %q", got)
	}
	if got := parsePasswdShell([]byte(passwd), "disabled"); got != "" {
		t.Fatalf("expected empty shell for false, got %q", got)
	}
	if got := parsePasswdShell([]byte(passwd), "nonexistent"); got != "" {
		t.Fatalf("expected empty shell for missing user, got %q", got)
	}
}

func TestResolvePTYUserTarget(t *testing.T) {
	origGeteuid := ptyGeteuid
	origLookup := ptyLookupUser
	origLookupGroupIDs := ptyLookupGroupIDs
	origTermUserFile := ptyTermUserFilePath
	origReadPasswd := ptyReadPasswdFile
	defer func() {
		ptyGeteuid = origGeteuid
		ptyLookupUser = origLookup
		ptyLookupGroupIDs = origLookupGroupIDs
		ptyTermUserFilePath = origTermUserFile
		ptyReadPasswdFile = origReadPasswd
	}()

	tmpDir := t.TempDir()
	ptyTermUserFilePath = filepath.Join(tmpDir, "missing-term.user")
	t.Setenv("SUDO_USER", "")
	t.Setenv("DOAS_USER", "")
	ptyLookupGroupIDs = func(u *user.User) ([]string, error) {
		return []string{u.Gid}, nil
	}

	// 1. Empty TERM_USER -> nil (keeps default root behavior)
	t.Setenv("TERM_USER", "")
	ptyGeteuid = func() int { return 0 }
	if target, err := resolvePTYUserTarget(); err != nil || target != nil {
		t.Fatalf("expected nil target for empty TERM_USER, got target=%+v err=%v", target, err)
	}

	// 2. Explicit root -> nil
	t.Setenv("TERM_USER", "root")
	if target, err := resolvePTYUserTarget(); err != nil || target != nil {
		t.Fatalf("expected nil target for root TERM_USER, got target=%+v err=%v", target, err)
	}

	// 3. Non-root process (euid != 0) -> nil even if TERM_USER is set
	t.Setenv("TERM_USER", "ubuntu")
	ptyGeteuid = func() int { return 1000 }
	if target, err := resolvePTYUserTarget(); err != nil || target != nil {
		t.Fatalf("expected nil target when process euid != 0, got target=%+v err=%v", target, err)
	}

	// 4. Root process + unknown TERM_USER -> explicit error, NEVER fall back to root
	ptyGeteuid = func() int { return 0 }
	ptyLookupUser = func(name string) (*user.User, error) {
		return nil, fmt.Errorf("unknown user %s", name)
	}
	if target, err := resolvePTYUserTarget(); err == nil || target != nil {
		t.Fatalf("expected error for missing TERM_USER, got target=%+v err=%v", target, err)
	}

	// 5. Root process + valid non-root TERM_USER -> resolved uid/gid/homeDir/shell
	tempHome := t.TempDir()
	ptyLookupUser = func(name string) (*user.User, error) {
		return &user.User{
			Username: name,
			Uid:      "1000",
			Gid:      "1000",
			HomeDir:  tempHome,
		}, nil
	}
	ptyReadPasswdFile = func() ([]byte, error) {
		return []byte("ubuntu:x:1000:1000::" + tempHome + ":/bin/sh\n"), nil
	}

	target, err := resolvePTYUserTarget()
	if err != nil {
		t.Fatalf("resolvePTYUserTarget failed: %v", err)
	}
	if target == nil {
		t.Fatalf("expected non-nil ptyUserTarget")
	}
	if target.username != "ubuntu" || target.uid != 1000 || target.gid != 1000 {
		t.Fatalf("unexpected identity fields: %+v", target)
	}
	if target.homeDir != tempHome {
		t.Fatalf("expected homeDir=%q, got %q", tempHome, target.homeDir)
	}
	if target.shell != "/bin/sh" {
		t.Fatalf("expected shell=/bin/sh, got %q", target.shell)
	}
	if len(target.groups) == 0 {
		t.Fatalf("expected non-empty groups slice")
	}

	// Missing homeDir safely falls back to "/" (never "/root")
	ptyLookupUser = func(name string) (*user.User, error) {
		return &user.User{
			Username: name,
			Uid:      "1001",
			Gid:      "1001",
			HomeDir:  tempHome + "/does-not-exist",
		}, nil
	}
	target2, err := resolvePTYUserTarget()
	if err != nil || target2 == nil || target2.homeDir != "/" {
		t.Fatalf("expected fallback homeDir='/', got target=%+v err=%v", target2, err)
	}

	// 6. Fallback order when TERM_USER is empty: term.user file -> SUDO_USER -> DOAS_USER, and explicit TERM_USER=root overrides all
	ptyLookupUser = func(name string) (*user.User, error) {
		return &user.User{
			Username: name,
			Uid:      "1000",
			Gid:      "1000",
			HomeDir:  tempHome,
		}, nil
	}
	t.Setenv("TERM_USER", "")
	t.Setenv("SUDO_USER", "ubuntu")
	t.Setenv("DOAS_USER", "")
	if tgt, err := resolvePTYUserTarget(); err != nil || tgt == nil || tgt.username != "ubuntu" {
		t.Fatalf("expected SUDO_USER fallback to resolve ubuntu, got target=%+v err=%v", tgt, err)
	}

	t.Setenv("SUDO_USER", "")
	t.Setenv("DOAS_USER", "ubuntu")
	if tgt, err := resolvePTYUserTarget(); err != nil || tgt == nil || tgt.username != "ubuntu" {
		t.Fatalf("expected DOAS_USER fallback to resolve ubuntu, got target=%+v err=%v", tgt, err)
	}

	termUserFile := filepath.Join(tmpDir, "term.user")
	if err := os.WriteFile(termUserFile, []byte("ubuntu\n"), 0644); err != nil {
		t.Fatalf("write term.user failed: %v", err)
	}
	ptyTermUserFilePath = termUserFile
	t.Setenv("DOAS_USER", "")
	if tgt, err := resolvePTYUserTarget(); err != nil || tgt == nil || tgt.username != "ubuntu" {
		t.Fatalf("expected term.user file fallback to resolve ubuntu, got target=%+v err=%v", tgt, err)
	}

	t.Setenv("TERM_USER", "root")
	t.Setenv("SUDO_USER", "ubuntu")
	if tgt, err := resolvePTYUserTarget(); err != nil || tgt != nil {
		t.Fatalf("expected explicit TERM_USER=root to override fallbacks and return nil, got target=%+v err=%v", tgt, err)
	}
}

func TestGetTerminalEnvForNonRootTarget(t *testing.T) {
	t.Setenv("USER", "root")
	t.Setenv("LOGNAME", "root")
	t.Setenv("HOME", "/root")
	t.Setenv("SHELL", "/bin/zsh")
	t.Setenv("SUDO_USER", "ubuntu")
	t.Setenv("SUDO_UID", "1000")
	t.Setenv("SUDO_GID", "1000")
	t.Setenv("SUDO_COMMAND", "/bin/sh -s")
	t.Setenv("DOAS_USER", "ubuntu")
	t.Setenv("PKEXEC_UID", "1000")
	t.Setenv("TERM_USER", "ubuntu")
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/0")
	t.Setenv("AGENT_SECRET", "super-secret")
	t.Setenv("SECRET", "super-secret")
	t.Setenv("AGENT_SERVICE_NAME", "qy-agent")
	t.Setenv("CLIENT_ID", "node-123")

	target := &ptyUserTarget{
		username: "ubuntu",
		uid:      1000,
		gid:      1000,
		groups:   []uint32{1000, 27},
		homeDir:  "/home/ubuntu",
		shell:    "/bin/bash",
	}

	envList := getTerminalEnv("/bin/bash", target)
	envMap := make(map[string]string, len(envList))
	for _, entry := range envList {
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) == 2 {
			envMap[parts[0]] = parts[1]
		}
	}

	if envMap["USER"] != "ubuntu" || envMap["LOGNAME"] != "ubuntu" {
		t.Fatalf("expected USER/LOGNAME=ubuntu, got USER=%q LOGNAME=%q", envMap["USER"], envMap["LOGNAME"])
	}
	if envMap["HOME"] != "/home/ubuntu" {
		t.Fatalf("expected HOME=/home/ubuntu, got %q", envMap["HOME"])
	}
	if envMap["SHELL"] != "/bin/bash" {
		t.Fatalf("expected SHELL=/bin/bash, got %q", envMap["SHELL"])
	}
	for _, stripped := range []string{
		"SUDO_USER", "SUDO_UID", "SUDO_GID", "SUDO_COMMAND",
		"DOAS_USER", "PKEXEC_UID", "TERM_USER", "XDG_RUNTIME_DIR",
		"AGENT_SECRET", "SECRET", "AGENT_SERVICE_NAME", "CLIENT_ID",
	} {
		if v, exists := envMap[stripped]; exists {
			t.Fatalf("expected %s to be stripped from non-root terminal env, got %q", stripped, v)
		}
	}

	_ = os.Getenv("PATH")
}
