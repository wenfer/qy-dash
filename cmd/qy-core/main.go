package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"qy-xray/internal/config"
	"qy-xray/internal/probe"
	"qy-xray/internal/server"
	"qy-xray/internal/store"
)

var (
	version = "2.0.0"
)

func main() {
	listenAddr := flag.String("listen", ":2026", "Web 控制台与 API 监听地址")
	dbPath := flag.String("db", "", "SQLite 数据库存储路径 (默认 ~/.qy-core/qy-core.db)")
	secret := flag.String("secret", "", "加密主密钥 (留空则使用本机安全密钥)")
	probeInterval := flag.Duration("interval", 3*time.Second, "探针采样时间间隔 (默认 3s)")
	showVer := flag.Bool("v", false, "显示版本号")
	flag.Parse()

	if *showVer {
		fmt.Printf("qy-core v%s\n", version)
		return
	}

	fmt.Printf("⚡ 启动 QY-XRAY Core 守护进程 v%s ...\n", version)

	// 1. Initialize Encryption
	crypto, err := config.NewCryptoService(*secret)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化加密模块失败: %v\n", err)
		os.Exit(1)
	}

	// 2. Initialize Database
	db, err := store.InitDB(*dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化数据库失败: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)

	// 3. Initialize Probe Manager
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	probeMgr := probe.NewManager(serverRepo, nodeRepo, crypto, *probeInterval)
	probeMgr.Start(ctx)
	defer probeMgr.Stop()

	// 4. Initialize Core Server
	coreServer := server.NewServer(
		server.Config{
			ListenAddr: *listenAddr,
			DBPath:     *dbPath,
			Secret:     *secret,
		},
		serverRepo,
		nodeRepo,
		settingsRepo,
		crypto,
		probeMgr,
	)

	httpServer := &http.Server{
		Addr:         *listenAddr,
		Handler:      coreServer.Router(),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 60 * time.Second,
	}

	// Graceful shutdown listener
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		fmt.Printf("✔ Web 控制台已启动: http://0.0.0.0%s\n", *listenAddr)
		fmt.Printf("✔ 探针采集频率: %v\n", *probeInterval)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "HTTP 服务异常退出: %v\n", err)
			os.Exit(1)
		}
	}()

	<-sigChan
	fmt.Println("\n正在停止 QY-XRAY Core 服务...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		fmt.Fprintf(os.Stderr, "HTTP 服务关闭发生错误: %v\n", err)
	}

	fmt.Println("✔ 服务已安全终止。")
}
