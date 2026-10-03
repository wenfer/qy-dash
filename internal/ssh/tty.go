package ssh

import (
	"fmt"
	"io"

	"golang.org/x/crypto/ssh"
)

// PTYSession wraps an active SSH interactive PTY session
type PTYSession struct {
	Session *ssh.Session
	Stdin   io.WriteCloser
	Stdout  io.Reader
}

// StartPTY requests a pseudo-terminal on the remote host and launches an interactive login shell
func (c *Client) StartPTY(cols, rows int) (*PTYSession, error) {
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 36
	}

	session, err := c.client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("创建 SSH Session 失败: %w", err)
	}

	modes := ssh.TerminalModes{
		ssh.ECHO:          1,     // Enable echoing
		ssh.TTY_OP_ISPEED: 14400, // input speed = 14.4kbaud
		ssh.TTY_OP_OSPEED: 14400, // output speed = 14.4kbaud
	}

	if err := session.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		session.Close()
		return nil, fmt.Errorf("请求 PTY 伪终端失败: %w", err)
	}

	stdin, err := session.StdinPipe()
	if err != nil {
		session.Close()
		return nil, fmt.Errorf("获取 StdinPipe 失败: %w", err)
	}

	stdout, err := session.StdoutPipe()
	if err != nil {
		session.Close()
		return nil, fmt.Errorf("获取 StdoutPipe 失败: %w", err)
	}

	// Launch interactive shell
	if err := session.Shell(); err != nil {
		session.Close()
		return nil, fmt.Errorf("启动远端 Shell 失败: %w", err)
	}

	return &PTYSession{
		Session: session,
		Stdin:   stdin,
		Stdout:  stdout,
	}, nil
}

// WindowChange changes the terminal window size dynamically
func (p *PTYSession) WindowChange(cols, rows int) error {
	if p.Session != nil {
		return p.Session.WindowChange(rows, cols)
	}
	return nil
}

// Close closes the PTY session
func (p *PTYSession) Close() error {
	if p.Stdin != nil {
		p.Stdin.Close()
	}
	if p.Session != nil {
		return p.Session.Close()
	}
	return nil
}
