package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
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

	serverFlag := flag.String("server", defaultServer, "QY-DASH 服务端地址 (例如 http://panel.example.com:2026, 支持环境变量 SERVER_URL)")
	secretFlag := flag.String("secret", defaultSecret, "Agent 通信密钥 (支持环境变量 AGENT_SECRET)")
	idFlag := flag.String("id", defaultID, "指定节点唯一编码 (支持环境变量 CLIENT_ID，留空则读取/生成 /etc/qy-agent/client.id)")
	clientIDFlag := flag.String("client-id", "", "--id 的别名")
	nameFlag := flag.String("name", defaultName, "自定义节点别名 (默认使用机器主机名, 支持环境变量 NODE_NAME)")
	intervalFlag := flag.Duration("interval", 3*time.Second, "监控采样与上报间隔 (默认 3s)")
	showVer := flag.Bool("v", false, "显示版本号")

	flag.Parse()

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
		ServerURL: *serverFlag,
		Secret:    *secretFlag,
		ClientID:  explicitID,
		NodeName:  *nameFlag,
		Interval:  *intervalFlag,
		Version:   version,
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
