package ssh

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	"qy-xray/internal/model"

	"golang.org/x/crypto/ssh"
)

// Client represents an SSH connection wrapper
type Client struct {
	server *model.Server
	client *ssh.Client
}

// Dial establishes an SSH connection to the server
func Dial(server *model.Server, rawCredential string, timeout time.Duration) (*Client, error) {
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
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, fmt.Errorf("连接远程主机 %s 超时或失败: %w", addr, err)
	}

	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, config)
	if err != nil {
		conn.Close()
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
	session, err := c.client.NewSession()
	if err != nil {
		return "", "", fmt.Errorf("创建 SSH Session 失败: %w", err)
	}
	defer session.Close()

	var stdoutBuf, stderrBuf bytes.Buffer
	session.Stdout = &stdoutBuf
	session.Stderr = &stderrBuf

	err = session.Run(cmd)
	return stdoutBuf.String(), stderrBuf.String(), err
}

// RunStream executes a command and streams output line by line through callbacks
func (c *Client) RunStream(cmd string, onStdout func(line string), onStderr func(line string)) error {
	session, err := c.client.NewSession()
	if err != nil {
		return fmt.Errorf("创建 SSH Session 失败: %w", err)
	}
	defer session.Close()

	stdoutPipe, err := session.StdoutPipe()
	if err != nil {
		return fmt.Errorf("绑定 StdoutPipe 失败: %w", err)
	}

	stderrPipe, err := session.StderrPipe()
	if err != nil {
		return fmt.Errorf("绑定 StderrPipe 失败: %w", err)
	}

	if err := session.Start(cmd); err != nil {
		return fmt.Errorf("执行远程命令启动失败: %w", err)
	}

	streamReader := func(r io.Reader, handler func(string)) {
		scanner := bufio.NewScanner(r)
		for scanner.Scan() {
			if handler != nil {
				handler(scanner.Text())
			}
		}
	}

	go streamReader(stderrPipe, onStderr)
	streamReader(stdoutPipe, onStdout)

	return session.Wait()
}
