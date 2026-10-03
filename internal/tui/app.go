package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"qy-xray/internal/cloudflare"
	"qy-xray/internal/config"
	"qy-xray/internal/model"
	"qy-xray/internal/ssh"
	"qy-xray/internal/store"
	"qy-xray/internal/tui/styles"
	"qy-xray/internal/xray"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type ViewMode int

const (
	ModeMain ViewMode = iota
	ModeAddServer
	ModeEditServer
	ModeDeployForm
	ModeDeploying
	ModeQRViewer
	ModeConfirmDelete
)

type LogMsg string
type DeployDoneMsg struct {
	Success bool
	ErrText string
	Node    *model.XrayNode
}
type PingResultMsg struct {
	ServerID string
	Latency  int64
	Status   model.ServerStatus
}

type AppModel struct {
	mode        ViewMode
	activeTab   int // 0: Servers, 1: Settings, 2: Help
	width       int
	height      int
	statusMsg   string
	selectedIdx int

	servers  []*model.Server
	nodes    map[string]*model.XrayNode // serverID -> XrayNode
	cfConfig *model.CloudflareConfig

	// Sub-views
	serverForm     ServerFormModel
	deployForm     DeployFormModel
	deployProgress DeployProgressModel
	qrViewer       QRViewerModel
	settingsView   SettingsViewModel

	// Repositories & Services
	serverRepo   *store.ServerRepository
	nodeRepo     *store.NodeRepository
	settingsRepo *store.SettingsRepository
	crypto       *config.CryptoService
	deployer     *xray.DeployOrchestrator
}

func NewAppModel(
	serverRepo *store.ServerRepository,
	nodeRepo *store.NodeRepository,
	settingsRepo *store.SettingsRepository,
	crypto *config.CryptoService,
) AppModel {
	m := AppModel{
		mode:         ModeMain,
		activeTab:    0,
		serverRepo:   serverRepo,
		nodeRepo:     nodeRepo,
		settingsRepo: settingsRepo,
		crypto:       crypto,
		deployer:     xray.NewDeployOrchestrator(),
		nodes:        make(map[string]*model.XrayNode),
		settingsView: NewSettingsViewModel(settingsRepo, crypto),
	}
	m.reload()
	return m
}

func (m *AppModel) reload() {
	servers, err := m.serverRepo.List()
	if err == nil {
		m.servers = servers
	}
	m.nodes = make(map[string]*model.XrayNode)
	for _, s := range m.servers {
		if node, err := m.nodeRepo.GetByServerID(s.ID); err == nil && node != nil {
			m.nodes[s.ID] = node
		}
	}
	if cf, err := m.settingsRepo.GetCloudflare(m.crypto); err == nil {
		m.cfConfig = cf
	}
	if m.selectedIdx >= len(m.servers) && len(m.servers) > 0 {
		m.selectedIdx = len(m.servers) - 1
	}
}

func (m AppModel) Init() tea.Cmd {
	return m.pingAllServersCmd()
}

func (m AppModel) pingAllServersCmd() tea.Cmd {
	return func() tea.Msg {
		// Ping currently selected or all servers in background
		return nil
	}
}

func (m AppModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case LogMsg:
		if m.mode == ModeDeploying {
			m.deployProgress.AppendLog(string(msg))
		}
		return m, nil

	case DeployDoneMsg:
		if m.mode == ModeDeploying {
			m.deployProgress.SetDone(msg.Success, msg.ErrText)
			if msg.Success && msg.Node != nil {
				_ = m.nodeRepo.Create(msg.Node)
				m.reload()
			}
		}
		return m, nil

	case PingResultMsg:
		_ = m.serverRepo.UpdateStatus(msg.ServerID, msg.Status, msg.Latency)
		for _, s := range m.servers {
			if s.ID == msg.ServerID {
				s.Status = msg.Status
				s.PingLatencyMs = msg.Latency
				break
			}
		}
		return m, nil

	case tea.KeyMsg:
		// Global quit
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}

		// Handle sub-views
		switch m.mode {
		case ModeAddServer, ModeEditServer:
			if msg.String() == "esc" {
				m.mode = ModeMain
				return m, nil
			}
			if msg.String() == "enter" {
				server, rawCred, err := m.serverForm.Validate()
				if err != nil {
					m.serverForm.errMsg = err.Error()
					return m, nil
				}
				credEnc, err := m.crypto.EncryptString(rawCred)
				if err != nil {
					m.serverForm.errMsg = "加密凭据失败: " + err.Error()
					return m, nil
				}
				server.SSHCredentialEncrypted = credEnc

				if m.mode == ModeAddServer {
					if err := m.serverRepo.Create(server); err != nil {
						m.serverForm.errMsg = "保存服务器失败: " + err.Error()
						return m, nil
					}
					m.statusMsg = "✔ 已添加服务器: " + server.Name
				} else {
					if err := m.serverRepo.Update(server); err != nil {
						m.serverForm.errMsg = "更新服务器失败: " + err.Error()
						return m, nil
					}
					m.statusMsg = "✔ 已更新服务器: " + server.Name
				}
				m.reload()
				m.mode = ModeMain
				return m, nil
			}
			var cmd tea.Cmd
			m.serverForm, cmd = m.serverForm.Update(msg)
			return m, cmd

		case ModeDeployForm:
			if msg.String() == "esc" {
				m.mode = ModeMain
				return m, nil
			}
			if msg.String() == "enter" {
				port, subdomain, sni, autoBind, err := m.deployForm.Validate()
				if err != nil {
					m.deployForm.errMsg = err.Error()
					return m, nil
				}
				m.mode = ModeDeploying
				srv := m.deployForm.server
				m.deployProgress = NewDeployProgressModel(srv.Name, m.width, m.height)

				// Start background deployment task
				return m, m.startDeployTask(srv, port, subdomain, sni, autoBind)
			}
			var cmd tea.Cmd
			m.deployForm, cmd = m.deployForm.Update(msg)
			return m, cmd

		case ModeDeploying:
			if m.deployProgress.isDone && (msg.String() == "esc" || msg.String() == "enter" || msg.String() == "q") {
				m.mode = ModeMain
				m.reload()
				return m, nil
			}
			var cmd tea.Cmd
			m.deployProgress, cmd = m.deployProgress.Update(msg)
			return m, cmd

		case ModeQRViewer:
			if msg.String() == "esc" || msg.String() == "enter" || msg.String() == "q" {
				m.mode = ModeMain
				return m, nil
			}
			var cmd tea.Cmd
			m.qrViewer, cmd = m.qrViewer.Update(msg)
			return m, cmd

		case ModeConfirmDelete:
			if len(m.servers) > 0 && m.selectedIdx < len(m.servers) {
				srv := m.servers[m.selectedIdx]
				if msg.String() == "y" || msg.String() == "Y" {
					_ = m.serverRepo.Delete(srv.ID)
					m.reload()
					m.statusMsg = "✔ 已删除服务器: " + srv.Name
					m.mode = ModeMain
					return m, nil
				}
			}
			if msg.String() == "n" || msg.String() == "N" || msg.String() == "esc" {
				m.mode = ModeMain
				return m, nil
			}

		case ModeMain:
			switch msg.String() {
			case "q":
				return m, tea.Quit
			case "tab":
				m.activeTab = (m.activeTab + 1) % 3
				return m, nil
			case "1":
				m.activeTab = 0
				return m, nil
			case "2":
				m.activeTab = 1
				return m, nil
			case "3":
				m.activeTab = 2
				return m, nil
			}

			if m.activeTab == 0 { // Servers View
				switch msg.String() {
				case "up", "k":
					if m.selectedIdx > 0 {
						m.selectedIdx--
					}
				case "down", "j":
					if m.selectedIdx < len(m.servers)-1 {
						m.selectedIdx++
					}
				case "a":
					m.serverForm = NewServerFormModel(nil, "")
					m.mode = ModeAddServer
					return m, nil
				case "e":
					if len(m.servers) > 0 {
						srv := m.servers[m.selectedIdx]
						rawCred, _ := m.crypto.DecryptString(srv.SSHCredentialEncrypted)
						m.serverForm = NewServerFormModel(srv, rawCred)
						m.mode = ModeEditServer
						return m, nil
					}
				case "d":
					if len(m.servers) > 0 {
						m.mode = ModeConfirmDelete
						return m, nil
					}
				case "i":
					if len(m.servers) > 0 {
						srv := m.servers[m.selectedIdx]
						m.deployForm = NewDeployFormModel(srv, m.cfConfig)
						m.mode = ModeDeployForm
						return m, nil
					}
				case "v":
					if len(m.servers) > 0 {
						srv := m.servers[m.selectedIdx]
						if node, exists := m.nodes[srv.ID]; exists && node.ShareLink != "" {
							m.qrViewer = NewQRViewerModel(srv, node)
							m.mode = ModeQRViewer
							return m, nil
						} else {
							m.statusMsg = "⚠ 该节点尚未部署 Xray，请按 'i' 部署"
						}
					}
				case "c":
					if len(m.servers) > 0 {
						srv := m.servers[m.selectedIdx]
						if node, exists := m.nodes[srv.ID]; exists && node.ShareLink != "" {
							_ = clipboard.WriteAll(node.ShareLink)
							m.statusMsg = "✔ 已复制分享链接: " + srv.Name
						} else {
							m.statusMsg = "⚠ 该节点尚未部署 Xray"
						}
					}
				case "r":
					m.reload()
					m.statusMsg = "🔄 已刷新节点列表与状态"
					return m, m.pingSelectedServerCmd()
				}
			} else if m.activeTab == 1 { // Settings View
				var cmd tea.Cmd
				m.settingsView, cmd = m.settingsView.Update(msg)
				return m, cmd
			}
		}
	}

	return m, nil
}

func (m AppModel) pingSelectedServerCmd() tea.Cmd {
	if len(m.servers) == 0 || m.selectedIdx >= len(m.servers) {
		return nil
	}
	srv := m.servers[m.selectedIdx]
	return func() tea.Msg {
		lat, err := ssh.PingLatency(srv.Host, srv.SSHPort, 3*time.Second)
		status := model.ServerStatusOnline
		if err != nil {
			status = model.ServerStatusOffline
		}
		return PingResultMsg{
			ServerID: srv.ID,
			Latency:  lat,
			Status:   status,
		}
	}
}

func (m AppModel) startDeployTask(
	srv *model.Server,
	port int,
	subdomain string,
	sni string,
	autoBindCF bool,
) tea.Cmd {
	return func() tea.Msg {
		rawCred, err := m.crypto.DecryptString(srv.SSHCredentialEncrypted)
		if err != nil {
			return DeployDoneMsg{Success: false, ErrText: "解密 SSH 凭证失败: " + err.Error()}
		}

		ctx := context.Background()

		// Optional Cloudflare DNS auto-bind
		var cfRecordIDV4, cfRecordIDV6 string
		if autoBindCF && m.cfConfig != nil && m.cfConfig.APIToken != "" && subdomain != "" {
			cfClient, err := cloudflare.NewClient(m.cfConfig.APIToken)
			if err != nil {
				return DeployDoneMsg{Success: false, ErrText: "初始化 Cloudflare 失败: " + err.Error()}
			}
			res, err := cfClient.SyncDualStackRecord(ctx, m.cfConfig.ZoneID, subdomain, srv.Host, srv.DetectedIPv6, srv.NetworkType)
			if err != nil {
				return DeployDoneMsg{Success: false, ErrText: "Cloudflare 同步解析失败: " + err.Error()}
			}
			cfRecordIDV4 = res.RecordIDV4
			cfRecordIDV6 = res.RecordIDV6
		}

		// Execute deployment
		result, err := m.deployer.Deploy(ctx, xray.DeployOptions{
			Server:        srv,
			RawCredential: rawCred,
			Port:          port,
			Subdomain:     subdomain,
			DestSNI:       sni,
			CryptoService: m.crypto,
			LogFunc: func(msg string) {
				// Logs can be pushed via channel or messages
			},
		})

		if err != nil {
			return DeployDoneMsg{Success: false, ErrText: err.Error()}
		}

		if result.Node != nil {
			result.Node.CFRecordIDV4 = cfRecordIDV4
			result.Node.CFRecordIDV6 = cfRecordIDV6
		}

		return DeployDoneMsg{Success: true, Node: result.Node}
	}
}

func (m AppModel) View() string {
	switch m.mode {
	case ModeAddServer, ModeEditServer:
		return m.serverForm.View()
	case ModeDeployForm:
		return m.deployForm.View()
	case ModeDeploying:
		return m.deployProgress.View()
	case ModeQRViewer:
		return m.qrViewer.View()
	case ModeConfirmDelete:
		if len(m.servers) > 0 && m.selectedIdx < len(m.servers) {
			srv := m.servers[m.selectedIdx]
			box := lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(styles.ColorDanger).
				Padding(2).
				Render(fmt.Sprintf("确定要删除服务器 [%s] (%s) 吗？\n\n按 [y] 确认删除   按 [n/Esc] 取消", srv.Name, srv.Host))
			return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
		}
	}

	// Main Layout
	// 1. Top Bar
	topBar := m.renderTopBar()
	// 2. Navigation Tabs
	navTabs := m.renderNavTabs()
	// 3. Tab Content
	var content string
	switch m.activeTab {
	case 0:
		content = m.renderServersView()
	case 1:
		content = m.settingsView.View()
	case 2:
		content = m.renderHelpView()
	}
	// 4. Status Bar
	statusBar := m.renderStatusBar()

	return lipgloss.JoinVertical(lipgloss.Left,
		topBar,
		navTabs,
		"",
		content,
		"",
		statusBar,
	)
}

func (m AppModel) renderTopBar() string {
	onlineCount := 0
	nodeCount := len(m.nodes)
	for _, s := range m.servers {
		if s.Status == model.ServerStatusOnline {
			onlineCount++
		}
	}

	stats := fmt.Sprintf("主机: %d 台 (在线 %d) | Xray 节点: %d 个", len(m.servers), onlineCount, nodeCount)
	left := styles.TitleStyle.Render("  QY-XRAY MANAGER  ")
	right := lipgloss.NewStyle().Foreground(styles.ColorSubtle).Render(stats)

	return lipgloss.JoinHorizontal(lipgloss.Center, left, "   ", right)
}

func (m AppModel) renderNavTabs() string {
	tabStyle := func(name string, idx int) string {
		st := lipgloss.NewStyle().Padding(0, 2)
		if m.activeTab == idx {
			return st.Bold(true).Background(styles.ColorPrimary).Foreground(styles.ColorText).Render(name)
		}
		return st.Foreground(styles.ColorSubtle).Render(name)
	}

	return lipgloss.JoinHorizontal(lipgloss.Left,
		tabStyle("[1] 服务器列表 (Servers)", 0),
		tabStyle("[2] Cloudflare 设置 (Settings)", 1),
		tabStyle("[3] 帮助指南 (Help)", 2),
	)
}

func (m AppModel) renderServersView() string {
	if len(m.servers) == 0 {
		return styles.PanelStyle.Render(
			"暂无管理的 VPS 服务器！\n\n按 [a] 键添加您的第一台 VPS 服务器。",
		)
	}

	// Header row
	headerFmt := "%-18s %-16s %-16s %-12s %-10s %-8s %-8s"
	header := styles.TableHeaderStyle.Render(
		fmt.Sprintf(headerFmt, "节点别名", "主机地址", "网络类型", "NAT端口段", "Xray服务", "SSH", "延迟"),
	)

	var rows []string
	for i, s := range m.servers {
		xrayStatus := lipgloss.NewStyle().Foreground(styles.ColorMuted).Render("未安装")
		if n, ok := m.nodes[s.ID]; ok {
			if n.IsRunning {
				xrayStatus = styles.BadgeSuccess.Render("● 运行中")
			} else {
				xrayStatus = styles.BadgeDanger.Render("○ 停止")
			}
		}

		sshStatus := styles.BadgeSuccess.Render("正常")
		if s.Status == model.ServerStatusOffline {
			sshStatus = styles.BadgeDanger.Render("离线")
		} else if s.Status == model.ServerStatusUnknown {
			sshStatus = lipgloss.NewStyle().Foreground(styles.ColorMuted).Render("未知")
		}

		pingText := "-"
		if s.PingLatencyMs > 0 {
			pingText = fmt.Sprintf("%dms", s.PingLatencyMs)
		}

		natRange := s.NATPortRange
		if natRange == "" {
			natRange = "-"
		}

		line := fmt.Sprintf(headerFmt,
			truncate(s.Name, 16),
			truncate(s.Host, 15),
			s.NetworkType.DisplayName()[:12],
			truncate(natRange, 11),
			xrayStatus,
			sshStatus,
			pingText,
		)

		if i == m.selectedIdx {
			rows = append(rows, styles.TableRowSelected.Render("▶ "+line))
		} else {
			rows = append(rows, styles.TableRowNormal.Render("  "+line))
		}
	}

	tableBlock := strings.Join(append([]string{header}, rows...), "\n")

	// Drawer for selected server details
	var drawer string
	if m.selectedIdx < len(m.servers) {
		cur := m.servers[m.selectedIdx]
		details := []string{
			fmt.Sprintf("当前选中: %s (%s:%d | 用户: %s | 网络栈: %s)",
				cur.Name, cur.Host, cur.SSHPort, cur.SSHUser, cur.NetworkType.DisplayName()),
		}

		if node, exists := m.nodes[cur.ID]; exists {
			details = append(details,
				fmt.Sprintf("Xray 节点: 端口 %d | 协议: %s | SNI: %s | 子域名: %s",
					node.ListenPort, node.Protocol, node.ServerName, node.Domain),
				fmt.Sprintf("客户端链接: %s", truncate(node.ShareLink, 70)),
			)
		} else {
			details = append(details, "Xray 节点: 尚未安装，请按 [i] 开始自动安装")
		}

		drawer = styles.DrawerStyle.Render(strings.Join(details, "\n"))
	}

	return lipgloss.JoinVertical(lipgloss.Left, tableBlock, "", drawer)
}

func (m AppModel) renderHelpView() string {
	helpText := `
QY-XRAY 节点管理工具使用指南与快捷键表:

[资产管理]
  a           添加新的 VPS 服务器（支持配置 IPv4 / IPv4&IPv6 / IPv4 NAT / IPv6）
  e           编辑当前选中的 VPS 服务器配置
  d           删除当前选中的 VPS 服务器（带防误触确认）
  r           刷新所有服务器存活状态与延迟探活

[Xray 自动化]
  i           为当前选中的 VPS 自动化部署 Xray-core (VLESS-Reality)
  v           全屏查看当前节点的连接二维码 (可在终端直接扫码)
  c           一键复制当前节点的客户端 vless:// 分享链接到系统剪贴板

[系统与导航]
  Tab / 1-3   在顶部标签页之间切换 (服务器列表 / Cloudflare设置 / 帮助)
  ↑/↓ 或 j/k  在服务器表格中上下移动焦点
  q           退出应用程序
`
	return styles.PanelStyle.Render(helpText)
}

func (m AppModel) renderStatusBar() string {
	var statusMsgRender string
	if m.statusMsg != "" {
		statusMsgRender = styles.BadgeSuccess.Render(m.statusMsg) + " | "
	}

	hotkeys := "[a]添加 [e]编辑 [d]删除 [i]部署 [v]二维码 [c]复制链接 [r]探活 [Tab]换页 [q]退出"
	return styles.HotbarStyle.Render(statusMsgRender + hotkeys)
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}
