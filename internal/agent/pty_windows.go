//go:build windows

package agent

import (
	"fmt"
	"io"
	"os/exec"
	"sync"
)

type WindowsPTY struct {
	stdin  io.WriteCloser
	stdout io.ReadCloser
	cmd    *exec.Cmd
	closed bool
	mu     sync.Mutex
}

func StartPTY(cols, rows int) (PTY, error) {
	cmd := exec.Command("cmd.exe")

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
		return nil, fmt.Errorf("start cmd.exe: %w", err)
	}

	return &WindowsPTY{
		stdin:  stdin,
		stdout: stdout,
		cmd:    cmd,
	}, nil
}

func (p *WindowsPTY) Read(b []byte) (int, error) {
	return p.stdout.Read(b)
}

func (p *WindowsPTY) Write(b []byte) (int, error) {
	return p.stdin.Write(b)
}

func (p *WindowsPTY) SetWinsize(cols, rows int) error {
	return nil
}

func (p *WindowsPTY) Close() error {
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
