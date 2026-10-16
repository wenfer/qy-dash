package tui

import (
	"strings"

	"qy-xray/internal/tui/styles"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type DeployProgressModel struct {
	logs       []string
	isDone     bool
	isFailed   bool
	errText    string
	viewport   viewport.Model
	serverName string
}

func NewDeployProgressModel(serverName string, width, height int) DeployProgressModel {
	vp := viewport.New(width-4, height-8)
	vp.SetContent("等待连接并启动部署...")
	return DeployProgressModel{
		logs:       []string{},
		viewport:   vp,
		serverName: serverName,
	}
}

func (m *DeployProgressModel) AppendLog(line string) {
	m.logs = append(m.logs, line)
	content := strings.Join(m.logs, "\n")
	m.viewport.SetContent(content)
	m.viewport.GotoBottom()
}

func (m *DeployProgressModel) SetDone(success bool, errText string) {
	m.isDone = true
	if !success {
		m.isFailed = true
		m.errText = errText
		m.AppendLog("\n✖ 部署失败: " + errText)
	} else {
		m.AppendLog("\n✔ 部署流程全部执行完毕！")
	}
}

func (m DeployProgressModel) Update(msg tea.Msg) (DeployProgressModel, tea.Cmd) {
	var cmd tea.Cmd
	m.viewport, cmd = m.viewport.Update(msg)
	return m, cmd
}

func (m DeployProgressModel) View() string {
	statusBadge := styles.BadgeWarning.Render("● 正在部署中...")
	if m.isDone {
		if m.isFailed {
			statusBadge = styles.BadgeDanger.Render("✖ 部署失败")
		} else {
			statusBadge = styles.BadgeSuccess.Render("✔ 部署成功")
		}
	}

	header := lipgloss.JoinHorizontal(lipgloss.Center,
		styles.TitleStyle.Render("Xray 自动化安装与远程部署控制台"),
		"  ",
		lipgloss.NewStyle().Foreground(styles.ColorSubtle).Render("目标: "+m.serverName),
		"  ",
		statusBadge,
	)

	tips := lipgloss.NewStyle().Foreground(styles.ColorMuted).Render(
		"[↑/↓/PgUp/PgDn] 滚动日志   [Esc/Enter] 返回主界面",
	)

	return lipgloss.JoinVertical(lipgloss.Left,
		header,
		"",
		styles.PanelStyle.Render(m.viewport.View()),
		"",
		tips,
	)
}
