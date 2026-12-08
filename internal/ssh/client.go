package ssh

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	"qy-dash/internal/model"

	"golang.org/x/crypto/ssh"
)

// Client represents an SSH connection wrapper
type Client struct {
	server *model.Server
	client *ssh.Client
}

// Dial 建立 SSH 连接（不带 ctx 取消，仅有超时）。
//
// 新代码请用 DialContext：部署/卸载等操作必须能被上层 ctx 取消，
// 否则一个卡住的远端命令会占住 HTTP 请求直到脚本自身超时。
func Dial(server *model.Server, rawCredential string, timeout time.Duration) (*Client, error) {
	return DialContext(context.Background(), server, rawCredential, timeout)
}

// DialContext 建立 SSH 连接，ctx 取消或超时时立即返回。
func DialContext(ctx context.Context, server *model.Server, rawCredential string, timeout time.Duration) (*Client, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	var authMethods []ssh.AuthMethod
	if server.AuthType == model.AuthTypePrivateKey {
		signer, err := ssh.ParsePrivateKey([]byte(rawCredential))
		if err != nil {
			return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	} else {
		authMethods = append(authMethods, ssh.Password(rawCredential))
	}

	config := &ssh.ClientConfig{
		User:            server.SSHUser,
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // Automatically accept host keys
		Timeout:         timeout,
	}

	addr := net.JoinHostPort(server.Host, strconv.Itoa(server.SSHPort))
	dialer := &net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("连接远程主机 %s 超时或失败: %w", addr, err)
	}

	// 握手阶段同样要能被 ctx 打断：TCP 已连上但 SSH 协商卡住时
	// config.Timeout 只能覆盖部分情况。
	handshakeDone := make(chan struct{})
	var closeOnce sync.Once
	stopWatch := func() { closeOnce.Do(func() { close(handshakeDone) }) }
	go func() {
		select {
		case <-ctx.Done():
			conn.Close()
		case <-handshakeDone:
		}
	}()

	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, config)
	stopWatch()
	if err != nil {
		conn.Close()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("SSH 握手被取消: %w", ctxErr)
		}
		return nil, fmt.Errorf("SSH 握手鉴权失败: %w", err)
	}

	client := ssh.NewClient(sshConn, chans, reqs)
	return &Client{
		server: server,
		client: client,
	}, nil
}

// Close closes the SSH connection
func (c *Client) Close() error {
	if c.client != nil {
		return c.client.Close()
	}
	return nil
}

// Run executes a command and returns the complete stdout and stderr
func (c *Client) Run(cmd string) (string, string, error) {
	return c.RunContext(context.Background(), cmd)
}

// RunContext 执行远程命令，ctx 取消时向远端发送 SIGKILL 并立即返回。
//
// 这是 M-5 的核心修复：此前 Run 完全不感知 ctx，部署脚本里连续 4 个
// `curl -m 60` 最坏要 240 秒，期间 HTTP 请求无法取消，调用方也拿不到
// 超时控制权——上层即使传了带 deadline 的 ctx 也形同虚设。
func (c *Client) RunContext(ctx context.Context, cmd string) (string, string, error) {
	return c.RunStreamContext(ctx, cmd, nil)
}

type syncStreamWriter struct {
	mu      sync.Mutex
	onChunk func([]byte)
}

func (w *syncStreamWriter) Write(p []byte) (int, error) {
	if len(p) > 0 && w.onChunk != nil {
		copied := append([]byte(nil), p...)
		w.mu.Lock()
		w.onChunk(copied)
		w.mu.Unlock()
	}
	return len(p), nil
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// RunStreamContext 执行远程命令，同时通过 onChunk 实时回调 stdout/stderr 输出片段。
func (c *Client) RunStreamContext(ctx context.Context, cmd string, onChunk func([]byte)) (string, string, error) {
	session, err := c.client.NewSession()
	if err != nil {
		return "", "", fmt.Errorf("创建 SSH Session 失败: %w", err)
	}
	defer session.Close()

	var stdoutBuf, stderrBuf syncBuffer
	if onChunk != nil {
		sw := &syncStreamWriter{onChunk: onChunk}
		session.Stdout = io.MultiWriter(&stdoutBuf, sw)
		session.Stderr = io.MultiWriter(&stderrBuf, sw)
	} else {
		session.Stdout = &stdoutBuf
		session.Stderr = &stderrBuf
	}

	// ctx 取消时向远端进程发信号：只 Close 本地 session 的话，
	// 远端 curl 仍会继续跑完，端口与临时文件也就继续占着。
	done := make(chan error, 1)
	go func() { done <- session.Run(cmd) }()

	select {
	case err = <-done:
		return stdoutBuf.String(), stderrBuf.String(), err
	case <-ctx.Done():
		_ = session.Signal(ssh.SIGKILL)
		// 等远端确认退出，避免 goroutine 泄漏
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
		return stdoutBuf.String(), stderrBuf.String(), fmt.Errorf("远程命令被取消: %w", ctx.Err())
	}
}
