//go:build linux

package agent

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

type LinuxPTY struct {
	Master *os.File
	Slave  *os.File
	Cmd    *exec.Cmd
}

func StartLinuxPTY(cols, rows int) (*LinuxPTY, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, fmt.Errorf("open /dev/ptmx: %w", err)
	}

	defer func() {
		if err != nil && master != nil {
			master.Close()
		}
	}()

	// Unlock PTY: TIOCSPTLCK
	var unlock int = 0
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, unlock); err != nil {
		return nil, fmt.Errorf("ioctl TIOCSPTLCK: %w", err)
	}

	// Get PTY number: TIOCGPTN
	ptyno, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		return nil, fmt.Errorf("ioctl TIOCGPTN: %w", err)
	}

	ptsName := fmt.Sprintf("/dev/pts/%d", ptyno)
	slave, err := os.OpenFile(ptsName, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", ptsName, err)
	}

	// Set initial window size
	ws := unix.Winsize{
		Col: uint16(cols),
		Row: uint16(rows),
	}
	_ = unix.IoctlSetWinsize(int(master.Fd()), unix.TIOCSWINSZ, &ws)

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
		"COLORTERM=truecolor",
	)
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
		Ctty:    int(slave.Fd()),
	}

	if err := cmd.Start(); err != nil {
		slave.Close()
		return nil, fmt.Errorf("start shell %s: %w", shell, err)
	}

	// Once the child process has started, we should close the slave file descriptor in the parent
	_ = slave.Close()

	return &LinuxPTY{
		Master: master,
		Cmd:    cmd,
	}, nil
}

func (p *LinuxPTY) Read(b []byte) (int, error) {
	return p.Master.Read(b)
}

func (p *LinuxPTY) Write(b []byte) (int, error) {
	return p.Master.Write(b)
}

func (p *LinuxPTY) SetWinsize(cols, rows int) error {
	ws := unix.Winsize{
		Col: uint16(cols),
		Row: uint16(rows),
	}
	return unix.IoctlSetWinsize(int(p.Master.Fd()), unix.TIOCSWINSZ, &ws)
}

func (p *LinuxPTY) Close() error {
	if p.Cmd != nil && p.Cmd.Process != nil {
		_ = p.Cmd.Process.Kill()
		_ = p.Cmd.Wait()
	}
	if p.Master != nil {
		_ = p.Master.Close()
	}
	return nil
}

func StartPTY(cols, rows int) (PTY, error) {
	return StartLinuxPTY(cols, rows)
}
