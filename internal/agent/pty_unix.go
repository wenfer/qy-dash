//go:build !windows

package agent

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/creack/pty"
)

var (
	ptyGeteuid          = os.Geteuid
	ptyLookupUser       = lookupPTYUser
	ptyLookupGroupIDs   = lookupUserGroupIDs
	ptyTermUserFilePath = "/etc/qy-agent/term.user"
	ptyReadPasswdFile   = func() ([]byte, error) {
		return os.ReadFile("/etc/passwd")
	}
)

type ptyUserTarget struct {
	username string
	uid      uint32
	gid      uint32
	groups   []uint32
	homeDir  string
	shell    string
}

type UnixPTY struct {
	ptmx   *os.File
	cmd    *exec.Cmd
	closed bool
	mu     sync.Mutex
}

func StartPTY(cols, rows int) (PTY, error) {
	target, err := resolvePTYUserTarget()
	if err != nil {
		return nil, err
	}

	var shell, initialDir string
	if target != nil {
		shell = target.shell
		initialDir = target.homeDir
	} else {
		shell = detectShellForTarget("")
		initialDir = getInitialDir()
	}
	env := getTerminalEnv(shell, target)

	ws := &pty.Winsize{
		Cols: uint16(cols),
		Rows: uint16(rows),
	}

	// Prepare process environment
	cmd := exec.Command(shell, "-l")
	cmd.Dir = initialDir
	cmd.Env = env

	ptmx, err := startPTYWithTarget(cmd, ws, target)
	if err != nil {
		// Fallback 1: Retry without -l (some minimal shells like busybox sh don't accept -l)
		cmd = exec.Command(shell)
		cmd.Dir = initialDir
		cmd.Env = env
		ptmx, err = startPTYWithTarget(cmd, ws, target)
	}

	if err != nil {
		// Fallback 2: Fallback to pipe-based shell if pty allocation is blocked by container/permission
		return startPipeFallback(shell, cols, rows, target)
	}

	return &UnixPTY{
		ptmx: ptmx,
		cmd:  cmd,
	}, nil
}

func startPTYWithTarget(cmd *exec.Cmd, ws *pty.Winsize, target *ptyUserTarget) (*os.File, error) {
	ptmx, tty, err := pty.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tty.Close() }()

	if ws != nil {
		if err := pty.Setsize(ptmx, ws); err != nil {
			_ = ptmx.Close()
			return nil, err
		}
	}

	sysProcAttr := &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
	}
	if target != nil {
		_ = os.Chown(tty.Name(), int(target.uid), -1)
		sysProcAttr.Credential = &syscall.Credential{
			Uid:    target.uid,
			Gid:    target.gid,
			Groups: target.groups,
		}
	}

	if cmd.Stdout == nil {
		cmd.Stdout = tty
	}
	if cmd.Stderr == nil {
		cmd.Stderr = tty
	}
	if cmd.Stdin == nil {
		cmd.Stdin = tty
	}
	cmd.SysProcAttr = sysProcAttr

	if err := cmd.Start(); err != nil {
		_ = ptmx.Close()
		return nil, err
	}
	return ptmx, nil
}

func lookupPTYUser(name string) (*user.User, error) {
	u, err := user.Lookup(name)
	if err == nil && u != nil {
		return u, nil
	}

	uidOut, uidErr := exec.Command("id", "-u", name).Output()
	gidOut, gidErr := exec.Command("id", "-g", name).Output()
	if uidErr != nil || gidErr != nil {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("lookup user %q failed: uidErr=%v gidErr=%v", name, uidErr, gidErr)
	}
	uidStr := strings.TrimSpace(string(uidOut))
	gidStr := strings.TrimSpace(string(gidOut))
	if _, pErr := strconv.ParseUint(uidStr, 10, 32); pErr != nil {
		return nil, fmt.Errorf("invalid uid %q for %q: %w", uidStr, name, pErr)
	}
	if _, pErr := strconv.ParseUint(gidStr, 10, 32); pErr != nil {
		return nil, fmt.Errorf("invalid gid %q for %q: %w", gidStr, name, pErr)
	}

	homeDir := lookupExternalUserHome(name)
	return &user.User{
		Username: name,
		Uid:      uidStr,
		Gid:      gidStr,
		HomeDir:  homeDir,
	}, nil
}

func lookupExternalUserHome(username string) string {
	if out, err := exec.Command("getent", "passwd", username).Output(); err == nil {
		for _, rawLine := range strings.Split(string(out), "\n") {
			fields := strings.Split(strings.TrimSpace(rawLine), ":")
			if len(fields) >= 6 && fields[0] == username {
				if home := strings.TrimSpace(fields[5]); home != "" {
					return home
				}
			}
		}
	}
	if runtime.GOOS == "darwin" {
		if out, err := exec.Command("dscl", ".", "-read", "/Users/"+username, "NFSHomeDirectory").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				if strings.HasPrefix(line, "NFSHomeDirectory:") {
					if home := strings.TrimSpace(strings.TrimPrefix(line, "NFSHomeDirectory:")); home != "" {
						return home
					}
				}
			}
		}
		candidate := filepath.Join("/Users", username)
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			return candidate
		}
	} else {
		candidate := filepath.Join("/home", username)
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			return candidate
		}
	}
	return ""
}

func lookupUserGroupIDs(u *user.User) ([]string, error) {
	if u == nil {
		return nil, fmt.Errorf("nil user")
	}
	gids, err := u.GroupIds()
	if err == nil && len(gids) > 0 {
		return gids, nil
	}
	if out, idErr := exec.Command("id", "-G", u.Username).Output(); idErr == nil {
		fields := strings.Fields(string(out))
		if len(fields) > 0 {
			return fields, nil
		}
	}
	return gids, err
}

func lookupExternalUserShell(username string) string {
	if out, err := exec.Command("getent", "passwd", username).Output(); err == nil {
		if sh := parsePasswdShell(out, username); sh != "" {
			return sh
		}
	}
	if runtime.GOOS == "darwin" {
		if out, err := exec.Command("dscl", ".", "-read", "/Users/"+username, "UserShell").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				if strings.HasPrefix(line, "UserShell:") {
					sh := strings.TrimSpace(strings.TrimPrefix(line, "UserShell:"))
					base := filepath.Base(sh)
					if sh != "" && base != "nologin" && base != "false" {
						return sh
					}
				}
			}
		}
	}
	return ""
}

func resolvePTYUserTarget() (*ptyUserTarget, error) {
	if ptyGeteuid() != 0 {
		return nil, nil
	}

	termUser := strings.TrimSpace(os.Getenv("TERM_USER"))
	if termUser == "root" {
		return nil, nil
	}
	if termUser == "" && ptyTermUserFilePath != "" {
		if data, err := os.ReadFile(ptyTermUserFilePath); err == nil {
			saved := strings.TrimSpace(string(data))
			if saved == "root" {
				return nil, nil
			}
			if saved != "" {
				termUser = saved
			}
		}
	}
	if termUser == "" {
		if sudoUser := strings.TrimSpace(os.Getenv("SUDO_USER")); sudoUser != "" && sudoUser != "root" {
			termUser = sudoUser
		} else if doasUser := strings.TrimSpace(os.Getenv("DOAS_USER")); doasUser != "" && doasUser != "root" {
			termUser = doasUser
		}
	}
	if termUser == "" || termUser == "root" {
		return nil, nil
	}

	u, err := ptyLookupUser(termUser)
	if err != nil {
		return nil, fmt.Errorf("查找远程终端用户 %q 失败: %w", termUser, err)
	}

	uid64, err := strconv.ParseUint(u.Uid, 10, 32)
	if err != nil {
		return nil, fmt.Errorf("解析用户 %q 的 UID 失败: %w", termUser, err)
	}
	if uid64 == 0 {
		return nil, nil
	}

	gid64, err := strconv.ParseUint(u.Gid, 10, 32)
	if err != nil {
		return nil, fmt.Errorf("解析用户 %q 的 GID 失败: %w", termUser, err)
	}

	var groups []uint32
	if groupIDs, err := ptyLookupGroupIDs(u); err == nil {
		for _, gs := range groupIDs {
			if g, parseErr := strconv.ParseUint(gs, 10, 32); parseErr == nil {
				groups = append(groups, uint32(g))
			}
		}
	}
	if len(groups) == 0 {
		groups = []uint32{uint32(gid64)}
	}

	homeDir := u.HomeDir
	if homeDir == "" {
		homeDir = "/"
	} else if st, statErr := os.Stat(homeDir); statErr != nil || !st.IsDir() {
		homeDir = "/"
	}

	shell := ""
	if passwdData, readErr := ptyReadPasswdFile(); readErr == nil {
		candidate := parsePasswdShell(passwdData, termUser)
		if candidate != "" {
			if _, statErr := os.Stat(candidate); statErr == nil {
				shell = candidate
			}
		}
	}
	if shell == "" {
		if candidate := lookupExternalUserShell(termUser); candidate != "" {
			if _, statErr := os.Stat(candidate); statErr == nil {
				shell = candidate
			}
		}
	}
	if shell == "" {
		shell = detectShellForTarget("")
	}

	return &ptyUserTarget{
		username: termUser,
		uid:      uint32(uid64),
		gid:      uint32(gid64),
		groups:   groups,
		homeDir:  homeDir,
		shell:    shell,
	}, nil
}

func parsePasswdShell(data []byte, username string) string {
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) < 7 || fields[0] != username {
			continue
		}
		sh := strings.TrimSpace(fields[6])
		if sh == "" {
			return ""
		}
		base := filepath.Base(sh)
		if base == "nologin" || base == "false" {
			return ""
		}
		return sh
	}
	return ""
}

func (p *UnixPTY) Read(b []byte) (int, error) {
	return p.ptmx.Read(b)
}

func (p *UnixPTY) Write(b []byte) (int, error) {
	return p.ptmx.Write(b)
}

func (p *UnixPTY) SetWinsize(cols, rows int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.ptmx == nil {
		return nil
	}
	ws := &pty.Winsize{
		Cols: uint16(cols),
		Rows: uint16(rows),
	}
	return pty.Setsize(p.ptmx, ws)
}

func (p *UnixPTY) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true

	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
		_ = p.cmd.Wait()
	}
	if p.ptmx != nil {
		_ = p.ptmx.Close()
	}
	return nil
}

func detectShellForTarget(preferredEnvShell string) string {
	if preferredEnvShell != "" {
		if _, err := os.Stat(preferredEnvShell); err == nil {
			return preferredEnvShell
		}
	}
	candidates := []string{"/bin/bash", "/usr/bin/bash", "/bin/sh", "/usr/bin/sh", "/bin/zsh"}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return "/bin/sh"
}

func detectShell() string {
	return detectShellForTarget(os.Getenv("SHELL"))
}

func getInitialDir() string {
	home := os.Getenv("HOME")
	if home != "" {
		if _, err := os.Stat(home); err == nil {
			return home
		}
	}
	if _, err := os.Stat("/root"); err == nil {
		return "/root"
	}
	return "/"
}

func getTerminalEnv(shell string, target *ptyUserTarget) []string {
	envMap := make(map[string]string)
	for _, e := range os.Environ() {
		parts := strings.SplitN(e, "=", 2)
		if len(parts) == 2 {
			envMap[parts[0]] = parts[1]
		}
	}

	envMap["TERM"] = "xterm-256color"
	envMap["COLORTERM"] = "truecolor"
	if target != nil {
		envMap["USER"] = target.username
		envMap["LOGNAME"] = target.username
		envMap["HOME"] = target.homeDir
		envMap["SHELL"] = shell
		for _, k := range []string{
			"SUDO_USER", "SUDO_UID", "SUDO_GID", "SUDO_COMMAND",
			"DOAS_USER", "PKEXEC_UID", "TERM_USER", "XDG_RUNTIME_DIR",
			"AGENT_SECRET", "SECRET", "AGENT_SERVICE_NAME", "CLIENT_ID",
			"NODE_NAME", "SERVER_URL", "SERVER",
			"STEALTH_REPORT", "STEALTH_NO_TUNNEL", "STEALTH_INTERVAL", "STEALTH_CONN_THRESHOLD",
		} {
			delete(envMap, k)
		}
	} else {
		if envMap["SHELL"] == "" {
			envMap["SHELL"] = shell
		}
		if envMap["USER"] == "" {
			envMap["USER"] = "root"
		}
		if envMap["HOME"] == "" {
			envMap["HOME"] = getInitialDir()
		}
	}
	if envMap["LANG"] == "" {
		envMap["LANG"] = "en_US.UTF-8"
	}
	if envMap["PATH"] == "" {
		envMap["PATH"] = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	}

	var res []string
	for k, v := range envMap {
		res = append(res, fmt.Sprintf("%s=%s", k, v))
	}
	return res
}

type PipePTY struct {
	stdin  io.WriteCloser
	stdout io.ReadCloser
	cmd    *exec.Cmd
	closed bool
	mu     sync.Mutex
}

func startPipeFallback(shell string, cols, rows int, target *ptyUserTarget) (PTY, error) {
	cmd := exec.Command(shell)
	if target != nil {
		cmd.Dir = target.homeDir
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Credential: &syscall.Credential{
				Uid:    target.uid,
				Gid:    target.gid,
				Groups: target.groups,
			},
		}
	} else {
		cmd.Dir = getInitialDir()
	}
	cmd.Env = getTerminalEnv(shell, target)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("stdin pipe: %w", err)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("start fallback shell %s: %w", shell, err)
	}

	return &PipePTY{
		stdin:  stdin,
		stdout: stdout,
		cmd:    cmd,
	}, nil
}

func (p *PipePTY) Read(b []byte) (int, error) {
	return p.stdout.Read(b)
}

func (p *PipePTY) Write(b []byte) (int, error) {
	return p.stdin.Write(b)
}

func (p *PipePTY) SetWinsize(cols, rows int) error {
	return nil
}

func (p *PipePTY) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true

	if p.stdin != nil {
		_ = p.stdin.Close()
	}
	if p.stdout != nil {
		_ = p.stdout.Close()
	}
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
		_ = p.cmd.Wait()
	}
	return nil
}
