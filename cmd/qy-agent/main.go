package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"qy-dash/internal/agent"
)

var (
	version = "dev"
)

func main() {
	defaultServer := os.Getenv("SERVER_URL")
	if defaultServer == "" {
		defaultServer = os.Getenv("SERVER")
	}

	defaultSecret := os.Getenv("AGENT_SECRET")
	if defaultSecret == "" {
		defaultSecret = os.Getenv("SECRET")
	}

	defaultName := os.Getenv("NODE_NAME")
	defaultID := os.Getenv("CLIENT_ID")
	defaultTermUser := os.Getenv("TERM_USER")
	defaultStealth := parseEnvBool(os.Getenv("STEALTH_REPORT"))
	defaultStealthNoTunnel := parseEnvBool(os.Getenv("STEALTH_NO_TUNNEL"))
	defaultStealthInterval := parseEnvInt(os.Getenv("STEALTH_INTERVAL"), 0)
	defaultStealthConnLimit := parseEnvInt(os.Getenv("STEALTH_CONN_THRESHOLD"), 0)

	serverFlag := flag.String("server", defaultServer, "QY-DASH 服务端地址 (例如 http://panel.example.com:2026, 支持环境变量 SERVER_URL)")
	secretFlag := flag.String("secret", defaultSecret, "Agent 通信密钥 (支持环境变量 AGENT_SECRET)")
	idFlag := flag.String("id", defaultID, "指定节点唯一编码 (支持环境变量 CLIENT_ID，留空则读取/生成 /etc/qy-agent/client.id)")
	clientIDFlag := flag.String("client-id", "", "--id 的别名")
	nameFlag := flag.String("name", defaultName, "自定义节点别名 (默认使用机器主机名, 支持环境变量 NODE_NAME)")
	termUserFlag := flag.String("term-user", defaultTermUser, "远程 Web 终端默认登录用户 (默认复用当前进程权限，支持环境变量 TERM_USER)")
	stealthFlag := flag.Bool("stealth", defaultStealth, "启用静默上报模式：拉长心跳间隔并带随机抖动，高连接数时暂停上报 (支持环境变量 STEALTH_REPORT)")
	stealthNoTunnelFlag := flag.Bool("stealth-no-tunnel", defaultStealthNoTunnel, "静默无长连接模式：关闭常驻 WS 隧道，仅低频短连接上报 (需配合静默模式，支持环境变量 STEALTH_NO_TUNNEL)")
	stealthIntervalFlag := flag.Int("stealth-interval", defaultStealthInterval, "静默上报间隔秒数 (15-600，默认 60，支持环境变量 STEALTH_INTERVAL)")
	stealthConnLimitFlag := flag.Int("stealth-conn-limit", defaultStealthConnLimit, "静默上报暂停阈值：活跃 TCP 连接数达到此值时暂停上报 (默认 300，支持环境变量 STEALTH_CONN_THRESHOLD)")
	intervalFlag := flag.Duration("interval", 3*time.Second, "监控采样与上报间隔 (默认 3s)")
	internalFileWorkerFlag := flag.Bool("internal-file-worker", false, "内部降权文件操作工作进程模式")
	showVer := flag.Bool("v", false, "显示版本号")

	flag.Parse()

	if *internalFileWorkerFlag {
		if err := agent.RunInternalFileWorker(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "file worker exit: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if trimmedTermUser := strings.TrimSpace(*termUserFlag); trimmedTermUser != "" {
		_ = os.Setenv("TERM_USER", trimmedTermUser)
	}

	if *showVer {
		fmt.Printf("qy-dash-agent v%s\n", version)
		return
	}

	if *serverFlag == "" {
		fmt.Fprintln(os.Stderr, "❌ 错误: 必须指定服务端地址 (--server)")
		flag.Usage()
		os.Exit(1)
	}

	unlock, err := agent.AcquireProcessLock()
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ 启动失败: %v\n", err)
		os.Exit(1)
	}
	defer unlock()

	explicitID := *idFlag
	if explicitID == "" {
		explicitID = *clientIDFlag
	}

	cfg := agent.Config{
		ServerURL:            *serverFlag,
		Secret:               *secretFlag,
		ClientID:             explicitID,
		NodeName:             *nameFlag,
		Interval:             *intervalFlag,
		Version:              version,
		StealthReport:        *stealthFlag || *stealthNoTunnelFlag,
		StealthIntervalSec:   *stealthIntervalFlag,
		StealthConnThreshold: *stealthConnLimitFlag,
		StealthNoTunnel:      *stealthNoTunnelFlag,
	}

	client, err := agent.NewClient(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化 Agent 失败: %v\n", err)
		os.Exit(1)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if err := client.Start(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "Agent 运行异常: %v\n", err)
		os.Exit(1)
	}
}

func parseEnvBool(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func parseEnvInt(raw string, fallback int) int {
	val, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return val
}
