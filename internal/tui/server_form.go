package tui

import (
	"fmt"
	"strings"

	"qy-xray/internal/model"
	"qy-xray/internal/tui/styles"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type ServerFormModel struct {
	isEdit     bool
	serverID   string
	host       string
	focusedIdx int

	nameInput     textinput.Model
	natRangeInput textinput.Model

	networkType model.NetworkType

	errMsg string
	width  int
	height int
}

func NewServerFormModel(s *model.Server) ServerFormModel {
	name := textinput.New()
	name.Placeholder = "例如: HK-BGP-01"
	name.Focus()

	natRange := textinput.New()
	natRange.Placeholder = "例如: 10000-10020, 10050"

	m := ServerFormModel{
		nameInput:     name,
		natRangeInput: natRange,
		networkType:   model.NetworkTypeDualStack,
		focusedIdx:    0,
	}

	if s != nil {
		m.isEdit = true
		m.serverID = s.ID
		m.host = s.Host
		m.nameInput.SetValue(s.Name)
		m.networkType = s.NetworkType
		m.natRangeInput.SetValue(s.NATPortRange)
	}

	return m
}

func (m ServerFormModel) maxFields() int {
	if m.networkType == model.NetworkTypeIPv4NAT {
		return 3 // nameInput(0), networkType(1), natRangeInput(2)
	}
	return 2 // nameInput(0), networkType(1)
}

func (m *ServerFormModel) updateFocus() {
	if m.focusedIdx == 0 {
		m.nameInput.Focus()
		m.natRangeInput.Blur()
	} else if m.focusedIdx == 2 && m.networkType == model.NetworkTypeIPv4NAT {
		m.nameInput.Blur()
		m.natRangeInput.Focus()
	} else {
		m.nameInput.Blur()
		m.natRangeInput.Blur()
	}
}

func (m ServerFormModel) Update(msg tea.Msg) (ServerFormModel, tea.Cmd) {
	if !m.isEdit {
		return m, nil
	}

	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "shift+tab":
			m.focusedIdx--
			if m.focusedIdx < 0 {
				m.focusedIdx = m.maxFields() - 1
			}
			m.updateFocus()
			return m, nil

		case "down", "tab":
			m.focusedIdx++
			if m.focusedIdx >= m.maxFields() {
				m.focusedIdx = 0
			}
			m.updateFocus()
			return m, nil

		case "left", "h":
			if m.focusedIdx == 1 { // Network Type
				m.cycleNetworkType(-1)
				if m.networkType != model.NetworkTypeIPv4NAT && m.focusedIdx >= 2 {
					m.focusedIdx = 1
				}
				m.updateFocus()
				return m, nil
			}

		case "right", "l", " ":
			if m.focusedIdx == 1 { // Network Type
				m.cycleNetworkType(1)
				if m.networkType != model.NetworkTypeIPv4NAT && m.focusedIdx >= 2 {
					m.focusedIdx = 1
				}
				m.updateFocus()
				return m, nil
			}
		}
	}

	// Route input keystrokes
	switch m.focusedIdx {
	case 0:
		m.nameInput, cmd = m.nameInput.Update(msg)
	case 2:
		if m.networkType == model.NetworkTypeIPv4NAT {
			m.natRangeInput, cmd = m.natRangeInput.Update(msg)
		}
	}

	return m, cmd
}

func (m *ServerFormModel) cycleNetworkType(delta int) {
	types := model.ValidNetworkTypes
	curIdx := 0
	for i, t := range types {
		if t == m.networkType {
			curIdx = i
			break
		}
	}
	nextIdx := (curIdx + delta + len(types)) % len(types)
	m.networkType = types[nextIdx]
}

func (m ServerFormModel) Validate() (*model.Server, error) {
	name := strings.TrimSpace(m.nameInput.Value())
	if name == "" {
		return nil, fmt.Errorf("服务器别名不能为空")
	}

	var natRange string
	if m.networkType == model.NetworkTypeIPv4NAT {
		natRange = strings.TrimSpace(m.natRangeInput.Value())
		if natRange == "" {
			return nil, fmt.Errorf("IPv4 NAT 机器必须指定可用端口范围 (如 10000-10020)")
		}
		if _, err := model.ParseNATPortRange(natRange); err != nil {
			return nil, fmt.Errorf("NAT 端口范围格式错误: %w", err)
		}
	}

	s := &model.Server{
		ID:           m.serverID,
		Name:         name,
		Host:         m.host,
		NetworkType:  m.networkType,
		NATPortRange: natRange,
	}

	return s, nil
}

func (m ServerFormModel) View() string {
	if !m.isEdit {
		titleRender := styles.TitleStyle.Render("添加新服务器 (Agent 命令行自动注册)")
		desc := lipgloss.NewStyle().Foreground(styles.ColorSubtle).Render(
			"已移除 SSH 账号密码连接方式，全面采用 C/S 架构轻量探针 Agent 自动注册上线。",
		)

		boxStyle := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(styles.ColorPrimary).
			Padding(1, 2)

		cmdText := lipgloss.NewStyle().Foreground(styles.ColorSuccess).Bold(true).Render(
			"curl -fsSL http://<服务端地址>:<端口>/install.sh | bash",
		)

		instructions := fmt.Sprintf(
			"📌 操作步骤:\n\n"+
				"1. 登录目标 VPS 终端（需 root 权限或 sudo）\n"+
				"2. 执行一键安装注册命令:\n\n"+
				"   %s\n\n"+
				"3. Agent 启动后将秒级自动探测硬件与 IP，并自动注册上线至本面板！\n"+
				"   (若服务端配置了通信密钥，请追加: --secret <密钥>)",
			cmdText,
		)

		tips := lipgloss.NewStyle().Foreground(styles.ColorMuted).Render(
			"[Esc / Enter] 返回服务器列表",
		)

		content := lipgloss.JoinVertical(lipgloss.Left,
			titleRender,
			"",
			desc,
			"",
			boxStyle.Render(instructions),
			"",
			tips,
		)

		return styles.ActivePanelStyle.Render(content)
	}

	titleRender := styles.TitleStyle.Render("编辑服务器 (Edit VPS)")

	fieldRenderer := func(label string, idx int, widget string, hint string) string {
		prefix := "  "
		labelStyle := lipgloss.NewStyle().Width(18).Foreground(styles.ColorSubtle)
		if m.focusedIdx == idx {
			prefix = "▶ "
			labelStyle = labelStyle.Bold(true).Foreground(styles.ColorPrimary)
		}

		line := fmt.Sprintf("%s%s: %s", prefix, labelStyle.Render(label), widget)
		if hint != "" {
			line += " " + lipgloss.NewStyle().Foreground(styles.ColorMuted).Render("("+hint+")")
		}
		return line
	}

	netWidget := fmt.Sprintf("[ ◀ %s ▶ ]", m.networkType.DisplayName())

	var fields []string
	fields = append(fields, fieldRenderer("服务器别名 (Name)", 0, m.nameInput.View(), "便于记忆的名称"))
	fields = append(fields, fmt.Sprintf("  %s: %s %s",
		lipgloss.NewStyle().Width(18).Foreground(styles.ColorSubtle).Render("主机地址 (Host)"),
		lipgloss.NewStyle().Foreground(styles.ColorMuted).Render(m.host),
		lipgloss.NewStyle().Foreground(styles.ColorMuted).Render("(探针自动上报，只读)"),
	))
	fields = append(fields, fieldRenderer("网络栈类型 (Net)", 1, netWidget, "方向键/空格切换"))

	if m.networkType == model.NetworkTypeIPv4NAT {
		fields = append(fields, fieldRenderer("NAT 端口范围 (Range)", 2, m.natRangeInput.View(), "例如 10000-10020"))
	}

	formBody := strings.Join(fields, "\n\n")

	errBox := ""
	if m.errMsg != "" {
		errBox = "\n" + lipgloss.NewStyle().Foreground(styles.ColorDanger).Bold(true).Render("✖ 错误: "+m.errMsg)
	}

	tips := lipgloss.NewStyle().Foreground(styles.ColorMuted).Render(
		"[Tab/↑↓] 切换输入项   [←→/Space] 切换网络选项   [Enter] 保存   [Esc] 取消返回",
	)

	content := lipgloss.JoinVertical(lipgloss.Left,
		titleRender,
		"",
		formBody,
		errBox,
		"",
		tips,
	)

	return styles.ActivePanelStyle.Render(content)
}
