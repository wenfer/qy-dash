package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/probe"
	"qy-dash/internal/server"
	"qy-dash/internal/store"
	"qy-dash/web"
)

var (
	version = ""
)

func main() {
	if version == "" {
		version = web.Version()
	}
	defaultListen := os.Getenv("LISTEN")
	if defaultListen == "" {
		defaultListen = os.Getenv("QY_LISTEN")
	}
	if defaultListen == "" {
		defaultListen = ":2026"
	}

	defaultDB := os.Getenv("DB_PATH")
	if defaultDB == "" {
		defaultDB = os.Getenv("QY_DB_PATH")
	}

	defaultSecret := os.Getenv("SECRET")
	if defaultSecret == "" {
		defaultSecret = os.Getenv("QY_SECRET")
	}

	// 可信反向代理网段：留空表示不采信任何代理头（裸机直连的默认即安全）
	defaultTrustedProxies := os.Getenv("TRUSTED_PROXIES")
	if defaultTrustedProxies == "" {
		defaultTrustedProxies = os.Getenv("QY_TRUSTED_PROXIES")
	}
	trustCFEnv := strings.ToLower(strings.TrimSpace(os.Getenv("TRUST_CF_HEADER")))
	defaultTrustCF := trustCFEnv == "1" || trustCFEnv == "true" || trustCFEnv == "yes" || trustCFEnv == "on"

	defaultPFDomain := strings.TrimSpace(os.Getenv("PORT_FORWARD_DOMAIN"))
	if defaultPFDomain == "" {
		defaultPFDomain = strings.TrimSpace(os.Getenv("QY_PORT_FORWARD_DOMAIN"))
	}
	var defaultFileMaxMB int64 = 512
	if rawMB := strings.TrimSpace(os.Getenv("QY_FILE_MAX_SIZE_MB")); rawMB != "" {
		if _, err := fmt.Sscan(rawMB, &defaultFileMaxMB); err != nil || defaultFileMaxMB <= 0 {
			defaultFileMaxMB = 512
		}
	} else if rawMB := strings.TrimSpace(os.Getenv("FILE_MAX_SIZE_MB")); rawMB != "" {
		if _, err := fmt.Sscan(rawMB, &defaultFileMaxMB); err != nil || defaultFileMaxMB <= 0 {
			defaultFileMaxMB = 512
		}
	}

	listenAddr := flag.String("listen", defaultListen, "Web 控制台与 API 监听地址 (支持环境变量 LISTEN)")
	dbPath := flag.String("db", defaultDB, "SQLite 数据库存储路径 (支持环境变量 DB_PATH, 默认 ~/.qy-dash/qy-dash.db)")
	secret := flag.String("secret", defaultSecret, "加密主密钥 (支持环境变量 SECRET, 留空则使用本机安全密钥)")
	trustedProxies := flag.String("trusted-proxies", defaultTrustedProxies, "可信反向代理网段(逗号分隔 CIDR, 支持环境变量 TRUSTED_PROXIES; 留空=不信任任何代理头)")
	trustCFHeader := flag.Bool("trust-cf-header", defaultTrustCF, "是否在可信代理后采信 CF-Connecting-IP (支持环境变量 TRUST_CF_HEADER)")
	portForwardDomain := flag.String("port-forward-domain", defaultPFDomain, "临时端口映射独立子域名基址 (如 panel.example.com, 映射为 <token>.pf.<domain>)")
	fileMaxSizeMB := flag.Int64("file-max-size-mb", defaultFileMaxMB, "单文件传输大小上限 MiB (支持环境变量 QY_FILE_MAX_SIZE_MB)")
	probeInterval := flag.Duration("interval", 3*time.Second, "探针采样时间间隔 (默认 3s)")
	showVer := flag.Bool("v", false, "显示版本号")

	// Read Web Auth from Environment Variables (Docker standard) or flags
	envUser := os.Getenv("WEB_USER")
	if envUser == "" {
		envUser = os.Getenv("ADMIN_USER")
	}
	if envUser == "" {
		envUser = os.Getenv("QY_WEB_USER")
	}
	if envUser == "" {
		envUser = "admin"
	}

	envPass := os.Getenv("WEB_PASS")
	if envPass == "" {
		envPass = os.Getenv("ADMIN_PASS")
	}
	if envPass == "" {
		envPass = os.Getenv("QY_WEB_PASS")
	}
	if envPass == "" {
		envPass = "admin123"
	}

	webUser := flag.String("user", envUser, "Web 访问用户名 (支持环境变量 WEB_USER)")
	webPass := flag.String("pass", envPass, "Web 访问密码 (支持环境变量 WEB_PASS)")
	flag.Parse()

	if *showVer {
		fmt.Printf("qy-dash-core v%s\n", version)
		return
	}

	fmt.Printf("⚡ 启动 QY-DASH Core 守护进程 v%s ...\n", version)

	// 1. Initialize Encryption (persisted alongside database directory)
	crypto, err := config.NewCryptoService(*secret, filepath.Dir(*dbPath))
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

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)

	// 密钥自检与调和：检验 master.key 与 SECRET 是否一致，
	// 若存在冲突则以数据库中既有 authKey 的解密结果为准，自动纠正旧版本过期残留或阻止非法启动。
	rawAuthKey, err := settingsRepo.Get(model.SettingKeyAuthKey)
	if err != nil {
		// 读失败不能当成「没有 authKey」放行：调和会因此跳过裁决
		fmt.Fprintf(os.Stderr, "读取 authKey 失败: %v\n", err)
		_ = db.Close()
		os.Exit(1)
	}
	if err := crypto.ReconcileWithAuthKey(rawAuthKey); err != nil {
		fmt.Fprintf(os.Stderr, "\n❌ %v\n\n", err)
		_ = db.Close()
		os.Exit(1)
	}

	// 3. Initialize Probe Manager
	ctx, cancel := context.WithCancel(context.Background())

	trafficRepo := store.NewTrafficRepository(db)
	probeMgr := probe.NewManager(serverRepo, nodeRepo, crypto, *probeInterval)
	probeMgr.SetTrafficRepo(trafficRepo)
	probeMgr.Start(ctx)

	// 4. Initialize Core Server
	coreServer := server.NewServer(
		server.Config{
			ListenAddr: *listenAddr,
			DBPath:     *dbPath,
			Secret:     *secret,
			WebUser:    *webUser,
			WebPass:    *webPass,
			Version:    version,

			TrustedProxies:    *trustedProxies,
			TrustCFHeader:     *trustCFHeader,
			PortForwardDomain: *portForwardDomain,
			FileMaxSizeMB:     *fileMaxSizeMB,
		},
		db,
		serverRepo,
		nodeRepo,
		settingsRepo,
		crypto,
		probeMgr,
	)

	httpServer := &http.Server{
		Addr:              *listenAddr,
		Handler:           coreServer.Router(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	// 5. Launch background maintenance loops (IP auto-maintenance / DDNS)
	coreServer.StartBackgroundJobs(ctx)

	// Graceful shutdown listener
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		fmt.Printf("✔ Web 控制台已启动: http://0.0.0.0%s (管理员: %s)\n", *listenAddr, *webUser)
		fmt.Printf("✔ 探针采集频率: %v\n", *probeInterval)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "HTTP 服务异常退出: %v\n", err)
			os.Exit(1)
		}
	}()

	<-sigChan
	fmt.Println("\n正在停止 QY-DASH Core 服务...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		fmt.Fprintf(os.Stderr, "HTTP 服务关闭发生错误: %v\n", err)
	}

	// Explicit ordered teardown: cancel context -> stop managers -> stop probe -> close DB
	cancel()
	coreServer.Stop()
	probeMgr.Stop()
	_ = db.Close()

	fmt.Println("✔ 服务已安全终止。")
}
