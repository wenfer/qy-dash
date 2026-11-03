package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
	"qy-dash/internal/tui"

	tea "github.com/charmbracelet/bubbletea"
)

var (
	version = "dev"
)

func main() {
	dbPath := flag.String("db", "", "SQLite 数据库存储文件路径 (默认 ~/.qy-dash/qy-dash.db)")
	secret := flag.String("secret", "", "主解密密钥 (留空则使用本机安全密钥)")
	showVer := flag.Bool("v", false, "显示版本号")
	flag.Parse()

	if *showVer {
		fmt.Printf("qy-dash-tui v%s\n", version)
		return
	}

	// 1. Initialize Encryption Service (persisted alongside database directory)
	crypto, err := config.NewCryptoService(*secret, filepath.Dir(*dbPath))
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化加密服务失败: %v\n", err)
		os.Exit(1)
	}

	// 2. Initialize Database and Repositories
	db, err := store.InitDB(*dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化数据库失败: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)

	rawAuthKey, err := settingsRepo.Get(model.SettingKeyAuthKey)
	if err != nil {
		fmt.Fprintf(os.Stderr, "读取 authKey 失败: %v\n", err)
		os.Exit(1)
	}
	if err := crypto.ReconcileWithAuthKey(rawAuthKey); err != nil {
		fmt.Fprintf(os.Stderr, "\n❌ %v\n\n", err)
		os.Exit(1)
	}

	// 3. Initialize TUI Model
	app := tui.NewAppModel(serverRepo, nodeRepo, settingsRepo, crypto)

	// 4. Run Bubbletea Program with AltScreen
	p := tea.NewProgram(app, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "运行 TUI 失败: %v\n", err)
		os.Exit(1)
	}
}
