//go:build !windows

package agent

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/creack/pty"
)

type UnixPTY struct {
	ptmx   *os.File
	cmd    *exec.Cmd
	closed bool
	mu     sync.Mutex
}

func StartPTY(cols, rows int) (PTY, error) {
	shell := detectShell()

	// Prepare process environment
	cmd := exec.Command(shell, "-l")
	cmd.Dir = getInitialDir()
	cmd.Env = getTerminalEnv(shell)

	ws := &pty.Winsize{
		Cols: uint16(cols),
		Rows: uint16(rows),
	}

	ptmx, err := pty.StartWithSize(cmd, ws)
	if err != nil {
		// Fallback 1: Retry without -l (some minimal shells like busybox sh don't accept -l)
		cmd = exec.Command(shell)
		cmd.Dir = getInitialDir()
		cmd.Env = getTerminalEnv(shell)
		ptmx, err = pty.StartWithSize(cmd, ws)
	}

	if err != nil {
		// Fallback 2: Fallback to pipe-based shell if pty allocation is blocked by container/permission
		return startPipeFallback(shell, cols, rows)
	}

	return &UnixPTY{
		ptmx: ptmx,
		cmd:  cmd,
	}, nil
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

func detectShell() string {
	shell := os.Getenv("SHELL")
	if shell != "" {
		if _, err := os.Stat(shell); err == nil {
			return shell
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

func getTerminalEnv(shell string) []string {
	envMap := make(map[string]string)
	for _, e := range os.Environ() {
		parts := strings.SplitN(e, "=", 2)
		if len(parts) == 2 {
			envMap[parts[0]] = parts[1]
		}
	}

	envMap["TERM"] = "xterm-256color"
	envMap["COLORTERM"] = "truecolor"
	if envMap["SHELL"] == "" {
		envMap["SHELL"] = shell
	}
	if envMap["USER"] == "" {
		envMap["USER"] = "root"
	}
	if envMap["HOME"] == "" {
		envMap["HOME"] = getInitialDir()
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

func startPipeFallback(shell string, cols, rows int) (PTY, error) {
	cmd := exec.Command(shell)
	cmd.Dir = getInitialDir()
	cmd.Env = getTerminalEnv(shell)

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
