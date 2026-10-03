package tui

import (
	"fmt"

	"qy-xray/internal/model"
	"qy-xray/internal/tui/styles"
	"qy-xray/internal/xray"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type QRViewerModel struct {
	server    *model.Server
	node      *model.XrayNode
	qrCodeStr string
	copied    bool
}

func NewQRViewerModel(s *model.Server, n *model.XrayNode) QRViewerModel {
	qr, _ := xray.GenerateTerminalQRCode(n.ShareLink)
	return QRViewerModel{
		server:    s,
		node:      n,
		qrCodeStr: qr,
		copied:    false,
	}
}

func (m QRViewerModel) Update(msg tea.Msg) (QRViewerModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "c", "y":
			_ = clipboard.WriteAll(m.node.ShareLink)
			m.copied = true
			return m, nil
		}
	}
	return m, nil
}

func (m QRViewerModel) View() string {
	title := styles.TitleStyle.Render(fmt.Sprintf("节点二维码与分享链接 - [%s]", m.server.Name))

	infoLines := []string{
		fmt.Sprintf("节点别名: %s", m.server.Name),
		fmt.Sprintf("连接地址: %s", m.node.Domain),
		fmt.Sprintf("监听端口: %d", m.node.ListenPort),
		fmt.Sprintf("协议类型: %s (XTLS-Reality)", m.node.Protocol),
		fmt.Sprintf("UUID:     %s", m.node.UUID),
		fmt.Sprintf("伪装域名: %s", m.node.ServerName),
	}
	if m.node.Domain == "" {
		infoLines[1] = fmt.Sprintf("连接地址: %s", m.server.Host)
	}

	infoBox := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(styles.ColorPrimary).
		Padding(1).
		Render(lipgloss.JoinVertical(lipgloss.Left, infoLines...))

	qrBox := lipgloss.NewStyle().
		Padding(1).
		Render(m.qrCodeStr)

	centerContent := lipgloss.JoinHorizontal(lipgloss.Top, qrBox, "    ", infoBox)

	copyStatus := ""
	if m.copied {
		copyStatus = styles.BadgeSuccess.Render("✔ 已成功复制分享链接到系统剪贴板！\n")
	}

	linkDisplay := lipgloss.NewStyle().
		Foreground(styles.ColorSubtle).
		Width(80).
		Render(fmt.Sprintf("分享链接: %s", m.node.ShareLink))

	tips := lipgloss.NewStyle().Foreground(styles.ColorMuted).Render(
		"[c] 复制分享链接到剪贴板   [Esc/Enter] 返回主列表",
	)

	return lipgloss.JoinVertical(lipgloss.Center,
		title,
		"",
		centerContent,
		"",
		copyStatus,
		linkDisplay,
		"",
		tips,
	)
}
