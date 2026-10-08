//go:build !linux

package agent

import (
	"fmt"
	"io"
	"os"
	"os/exec"
)

type GenericPTY struct {
	Stdin  io.WriteCloser
	Stdout io.ReadCloser
	Cmd    *exec.Cmd
}

func StartLinuxPTY(cols, rows int) (*GenericPTY, error) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
		if _, err := os.Stat(shell); err != nil {
			shell = "/bin/sh"
		}
	}

	cmd := exec.Command(shell)
	cmd.Env = append(os.Environ(),
		"TERM=xterm-256color",
	)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("stdin pipe: %w", err)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		stdin.Close()
		stdout.Close()
		return nil, fmt.Errorf("start shell %s: %w", shell, err)
	}

	return &GenericPTY{
		Stdin:  stdin,
		Stdout: stdout,
		Cmd:    cmd,
	}, nil
}

func (p *GenericPTY) SetWinsize(cols, rows int) error {
	return nil
}

func (p *GenericPTY) Read(b []byte) (int, error) {
	return p.Stdout.Read(b)
}

func (p *GenericPTY) Write(b []byte) (int, error) {
	return p.Stdin.Write(b)
}

func (p *GenericPTY) Close() error {
	if p.Stdin != nil {
		_ = p.Stdin.Close()
	}
	if p.Stdout != nil {
		_ = p.Stdout.Close()
	}
	if p.Cmd != nil && p.Cmd.Process != nil {
		_ = p.Cmd.Process.Kill()
		_ = p.Cmd.Wait()
	}
	return nil
}

func StartPTY(cols, rows int) (PTY, error) {
	return StartLinuxPTY(cols, rows)
}
