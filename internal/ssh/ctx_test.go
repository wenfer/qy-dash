package ssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"qy-xray/internal/model"

	gossh "golang.org/x/crypto/ssh"
)

// ============================================================
// ctx 透传回归测试（M-5）
//
// 修复前：Deploy/Uninstall/ControlService 及各 inspector/quality 的 SSH 调用
// 走 client.Run(cmd)，完全不感知 ctx——部署脚本含 4 个 `curl -m 60`，
// 最坏 240 秒，上层即使传了带 deadline 的 ctx 也形同虚设。
// 修复后：RunContext 在 ctx 取消时向远端发 SIGKILL 并立即返回。
//
// 本测试起一个**真实的本地 SSH 服务端**，因为「信号是否真的送达远端进程」
// 只有端到端才能证明，mock 做不到。
// ============================================================

const ctxTestPassword = "ctx-test-pass"

// startTestSSHServer 启动一个最小可用的 SSH 服务端。
func startTestSSHServer(t *testing.T) (addr string, cleanup func()) {
	t.Helper()

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("生成主机密钥失败: %v", err)
	}
	signer, err := gossh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("构造签名器失败: %v", err)
	}

	config := &gossh.ServerConfig{
		PasswordCallback: func(c gossh.ConnMetadata, pass []byte) (*gossh.Permissions, error) {
			if c.User() == "test" && string(pass) == ctxTestPassword {
				return nil, nil
			}
			return nil, fmt.Errorf("认证失败")
		},
		// 故意不限制时长：让测试能证明「是 ctx 在起作用，而非服务端超时」
		NoClientAuth: false,
	}
	config.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}

	var wg sync.WaitGroup
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				// gossh 无需完整握手即可结束：只要接受连接即可
				// 但为了让 exec 真正可用，必须完成握手
				sconn, chans, reqs, err := gossh.NewServerConn(conn, config)
				if err != nil {
					conn.Close()
					return
				}
				go gossh.DiscardRequests(reqs)
				for newCh := range chans {
					if newCh.ChannelType() != "session" {
						_ = newCh.Reject(gossh.UnknownChannelType, "unsupported")
						continue
					}
					ch, chReqs, err := newCh.Accept()
					if err != nil {
						continue
					}
					go handleSession(ch, chReqs)
				}
				sconn.Close()
			}()
		}
	}()

	cleanup = func() {
		ln.Close()
		<-done
		wg.Wait()
	}
	return ln.Addr().String(), cleanup
}

func handleSession(ch gossh.Channel, reqs <-chan *gossh.Request) {
	defer ch.Close()
	for req := range reqs {
		if req.Type != "exec" {
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
			continue
		}
		// 从 payload 中解析命令行
		var payload struct{ Command string }
		if err := gossh.Unmarshal(req.Payload, &payload); err != nil {
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
			continue
		}
		if req.WantReply {
			_ = req.Reply(true, nil)
		}
		go runTestCommand(ch, payload.Command)
	}
}

func newServerModel(t *testing.T, addr string) *model.Server {
	t.Helper()
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("解析监听地址失败: %v", err)
	}
	port, _ := strconv.Atoi(portStr)
	return &model.Server{
		Host: host, SSHPort: port, SSHUser: "test",
		AuthType: model.AuthTypePassword,
	}
}

// TestRunContextRespectsCancellation 是核心断言：ctx 取消后必须**立刻**返回，
// 而不是等远端 `sleep` 跑完。
func TestRunContextRespectsCancellation(t *testing.T) {
	addr, cleanup := startTestSSHServer(t)
	defer cleanup()

	client, err := Dial(newServerModel(t, addr), ctxTestPassword, 5*time.Second)
	if err != nil {
		t.Fatalf("连接测试 SSH 服务端失败: %v", err)
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, _, err = client.RunContext(ctx, "sleep 20")
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("ctx 超时后应返回错误")
	}
	// 错误文案取决于哪一端先完成：本地 ctx 分支，或远端回报的信号终止。
	// 两者都表示「远端已被中止」，本质要求是下面的耗时。
	if !strings.Contains(err.Error(), "取消") &&
		!strings.Contains(err.Error(), "signal") {
		t.Fatalf("错误应表明命令被中止, got: %v", err)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("ctx 取消未生效：耗时 %v，远端 sleep 20 会跑满", elapsed)
	}
	t.Logf("ctx 取消在 %v 内生效（远端命令为 sleep 20）", elapsed.Round(time.Millisecond))
}

// TestRunContextAlreadyCancelled 确认已取消的 ctx 立即返回。
func TestRunContextAlreadyCancelled(t *testing.T) {
	addr, cleanup := startTestSSHServer(t)
	defer cleanup()

	client, err := Dial(newServerModel(t, addr), ctxTestPassword, 5*time.Second)
	if err != nil {
		t.Fatalf("连接失败: %v", err)
	}
	defer client.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 立即取消

	start := time.Now()
	if _, _, err := client.RunContext(ctx, "sleep 5"); err == nil {
		t.Fatal("已取消的 ctx 应返回错误")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("已取消的 ctx 仍耗时 %v", elapsed)
	}
}

// TestRunContextNormalCompletion 确认正常路径不受影响。
func TestRunContextNormalCompletion(t *testing.T) {
	addr, cleanup := startTestSSHServer(t)
	defer cleanup()

	client, err := Dial(newServerModel(t, addr), ctxTestPassword, 5*time.Second)
	if err != nil {
		t.Fatalf("连接失败: %v", err)
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	out, _, err := client.RunContext(ctx, "echo hello-ctx")
	if err != nil {
		t.Fatalf("正常命令不应失败: %v", err)
	}
	if !strings.Contains(out, "hello-ctx") {
		t.Fatalf("输出不符预期: %q", out)
	}
}

// TestRunWithoutContextStillWorks 确认旧签名 Run 保持可用（退化为 Background）。
func TestRunWithoutContextStillWorks(t *testing.T) {
	addr, cleanup := startTestSSHServer(t)
	defer cleanup()

	client, err := Dial(newServerModel(t, addr), ctxTestPassword, 5*time.Second)
	if err != nil {
		t.Fatalf("连接失败: %v", err)
	}
	defer client.Close()

	out, _, err := client.Run("echo legacy-run")
	if err != nil {
		t.Fatalf("Run 不应失败: %v", err)
	}
	if !strings.Contains(out, "legacy-run") {
		t.Fatalf("输出不符预期: %q", out)
	}
}

// TestDialContextRespectsCancellation 确认连接阶段也受 ctx 约束。
func TestDialContextRespectsCancellation(t *testing.T) {
	// 不可路由地址，连 TCP 都会挂住
	srv := &model.Server{
		Host: "10.255.255.1", SSHPort: 22, SSHUser: "test",
		AuthType: model.AuthTypePassword,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := DialContext(ctx, srv, "pw", 30*time.Second)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("不可达主机应返回错误")
	}
	if elapsed > 10*time.Second {
		t.Fatalf("DialContext 未响应 ctx 取消，耗时 %v", elapsed)
	}
	t.Logf("DialContext 在 %v 内响应 ctx 取消", elapsed.Round(time.Millisecond))
}

// runTestCommand 在测试服务端上执行最小命令集。
//
// 只支持 echo 与 sleep：前者验证输出通路，后者用于验证取消是否真的
// 中断了远端进程（而不是服务端自己超时）。
func runTestCommand(ch gossh.Channel, command string) {
	cmd := strings.TrimSpace(command)
	switch {
	case strings.HasPrefix(cmd, "echo "):
		_, _ = ch.Write([]byte(strings.TrimPrefix(cmd, "echo ") + "\n"))
		_, _ = ch.SendRequest("exit-status", false, gossh.Marshal(struct{ Status uint32 }{0}))
		// 必须关闭信道：客户端的 session.Run 等的是「stdout EOF + exit-status」，
		// 只发 exit-status 而不关闭会让 Run 一直阻塞。
		_ = ch.Close()
	case strings.HasPrefix(cmd, "sleep "):
		d, err := strconv.Atoi(strings.TrimPrefix(cmd, "sleep "))
		if err != nil {
			d = 1
		}
		// 收到关闭信号时立即结束，模拟真实进程被 SIGKILL
		go func() {
			_, _ = io.ReadAll(ch) // 阻塞直到信道关闭
		}()
		select {
		case <-time.After(time.Duration(d) * time.Second):
			_, _ = ch.SendRequest("exit-status", false, gossh.Marshal(struct{ Status uint32 }{0}))
		case <-chReadDone(ch):
			// 进程被信号终止：真实 sshd 会回 exit-signal 再关闭信道
			// 字段顺序须与 x/crypto 的 exitSignalMsg 完全一致（含 Lang），
			// 否则客户端 Unmarshal 会报 "unmarshal error for field Lang"
			_, _ = ch.SendRequest("exit-signal", false, gossh.Marshal(struct {
				Signal     string
				CoreDumped bool
				Error      string
				Lang       string
			}{Signal: "KILL", CoreDumped: false, Error: "terminated by signal", Lang: "en-US"}))
		}
		_ = ch.Close()
	default:
		_, _ = ch.Write([]byte("unsupported\n"))
		_, _ = ch.SendRequest("exit-status", false, gossh.Marshal(struct{ Status uint32 }{1}))
		_ = ch.Close()
	}
}

// chReadDone 返回一个在信道关闭时触发的信道。
func chReadDone(ch gossh.Channel) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.ReadAll(ch)
	}()
	return done
}
