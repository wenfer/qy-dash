package tui

import (
	"fmt"
	"strconv"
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
	focusedIdx int

	nameInput     textinput.Model
	hostInput     textinput.Model
	portInput     textinput.Model
	userInput     textinput.Model
	credInput     textinput.Model
	natRangeInput textinput.Model

	authType    model.AuthType
	networkType model.NetworkType

	errMsg string
	width  int
	height int
}

func NewServerFormModel(s *model.Server, rawCred string) ServerFormModel {
	name := textinput.New()
	name.Placeholder = "例如: HK-BGP-01"
	name.Focus()

	host := textinput.New()
	host.Placeholder = "例如: 1.2.3.4 或 hk.vps.com"

	port := textinput.New()
	port.Placeholder = "22"
	port.SetValue("22")

	user := textinput.New()
	user.Placeholder = "root"
	user.SetValue("root")

	cred := textinput.New()
	cred.Placeholder = "SSH 登录密码或私钥内容"
	cred.EchoMode = textinput.EchoPassword

	natRange := textinput.New()
	natRange.Placeholder = "例如: 10000-10020, 10050"

	m := ServerFormModel{
		nameInput:     name,
		hostInput:     host,
		portInput:     port,
		userInput:     user,
		credInput:     cred,
		natRangeInput: natRange,
		authType:      model.AuthTypePassword,
		networkType:   model.NetworkTypeIPv4Only,
		focusedIdx:    0,
	}

	if s != nil {
		m.isEdit = true
		m.serverID = s.ID
		m.nameInput.SetValue(s.Name)
		m.hostInput.SetValue(s.Host)
		m.portInput.SetValue(strconv.Itoa(s.SSHPort))
		m.userInput.SetValue(s.SSHUser)
		m.authType = s.AuthType
		m.networkType = s.NetworkType
		m.natRangeInput.SetValue(s.NATPortRange)
		m.credInput.SetValue(rawCred)
	}

	return m
}

func (m ServerFormModel) maxFields() int {
	if m.networkType == model.NetworkTypeIPv4NAT {
		return 8 // includes natRangeInput
	}
	return 7
}

func (m *ServerFormModel) updateFocus() {
	inputs := []*textinput.Model{
		&m.nameInput,     // 0
		&m.hostInput,     // 1
		&m.portInput,     // 2
		&m.userInput,     // 3
		nil,              // 4: Auth Type
		&m.credInput,     // 5
		nil,              // 6: Network Type
		&m.natRangeInput, // 7
	}

	for i, inp := range inputs {
		if inp != nil {
			if i == m.focusedIdx {
				inp.Focus()
			} else {
				inp.Blur()
			}
		}
	}
}

func (m ServerFormModel) Update(msg tea.Msg) (ServerFormModel, tea.Cmd) {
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
			if m.focusedIdx == 4 { // Auth Type
				if m.authType == model.AuthTypePassword {
					m.authType = model.AuthTypePrivateKey
					m.credInput.EchoMode = textinput.EchoNormal
				} else {
					m.authType = model.AuthTypePassword
					m.credInput.EchoMode = textinput.EchoPassword
				}
				return m, nil
			}
			if m.focusedIdx == 6 { // Network Type
				m.cycleNetworkType(-1)
				return m, nil
			}

		case "right", "l", " ":
			if m.focusedIdx == 4 { // Auth Type
				if m.authType == model.AuthTypePassword {
					m.authType = model.AuthTypePrivateKey
					m.credInput.EchoMode = textinput.EchoNormal
				} else {
					m.authType = model.AuthTypePassword
					m.credInput.EchoMode = textinput.EchoPassword
				}
				return m, nil
			}
			if m.focusedIdx == 6 { // Network Type
				m.cycleNetworkType(1)
				return m, nil
			}
		}
	}

	// Route input keystrokes
	switch m.focusedIdx {
	case 0:
		m.nameInput, cmd = m.nameInput.Update(msg)
	case 1:
		m.hostInput, cmd = m.hostInput.Update(msg)
	case 2:
		m.portInput, cmd = m.portInput.Update(msg)
	case 3:
		m.userInput, cmd = m.userInput.Update(msg)
	case 5:
		m.credInput, cmd = m.credInput.Update(msg)
	case 7:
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

func (m ServerFormModel) Validate() (*model.Server, string, error) {
	name := strings.TrimSpace(m.nameInput.Value())
	if name == "" {
		return nil, "", fmt.Errorf("服务器别名不能为空")
	}

	host := strings.TrimSpace(m.hostInput.Value())
	if host == "" {
		return nil, "", fmt.Errorf("主机 IP 或域名不能为空")
	}

	portStr := strings.TrimSpace(m.portInput.Value())
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil, "", fmt.Errorf("SSH 端口必须在 1-65535 之间")
	}

	user := strings.TrimSpace(m.userInput.Value())
	if user == "" {
		user = "root"
	}

	cred := strings.TrimSpace(m.credInput.Value())
	if cred == "" {
		return nil, "", fmt.Errorf("SSH 密码或私钥不能为空")
	}

	var natRange string
	if m.networkType == model.NetworkTypeIPv4NAT {
		natRange = strings.TrimSpace(m.natRangeInput.Value())
		if natRange == "" {
			return nil, "", fmt.Errorf("IPv4 NAT 机器必须指定可用端口范围 (如 10000-10020)")
		}
		if _, err := model.ParseNATPortRange(natRange); err != nil {
			return nil, "", fmt.Errorf("NAT 端口范围格式错误: %w", err)
		}
	}

	s := &model.Server{
		ID:           m.serverID,
		Name:         name,
		Host:         host,
		SSHPort:      port,
		SSHUser:      user,
		AuthType:     m.authType,
		NetworkType:  m.networkType,
		NATPortRange: natRange,
		Status:       model.ServerStatusUnknown,
	}

	return s, cred, nil
}

func (m ServerFormModel) View() string {
	title := "添加新服务器 (Add VPS)"
	if m.isEdit {
		title = "编辑服务器 (Edit VPS)"
	}

	titleRender := styles.TitleStyle.Render(title)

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

	// Auth Type widget
	authWidget := ""
	if m.authType == model.AuthTypePassword {
		authWidget = "[● 密码 (Password)]   [○ 私钥 (Private Key)]"
	} else {
		authWidget = "[○ 密码 (Password)]   [● 私钥 (Private Key)]"
	}

	// Network Type widget
	netWidget := fmt.Sprintf("[ ◀ %s ▶ ]", m.networkType.DisplayName())

	var fields []string
	fields = append(fields, fieldRenderer("服务器别名 (Name)", 0, m.nameInput.View(), "便于记忆的名称"))
	fields = append(fields, fieldRenderer("主机IP/域名 (Host)", 1, m.hostInput.View(), "公网地址"))
	fields = append(fields, fieldRenderer("SSH 端口 (Port)", 2, m.portInput.View(), "默认 22"))
	fields = append(fields, fieldRenderer("SSH 用户 (User)", 3, m.userInput.View(), "默认 root"))
	fields = append(fields, fieldRenderer("认证方式 (Auth)", 4, authWidget, "方向键/空格切换"))
	fields = append(fields, fieldRenderer("登录凭据 (Secret)", 5, m.credInput.View(), "密码或私钥"))
	fields = append(fields, fieldRenderer("网络栈类型 (Net)", 6, netWidget, "方向键/空格切换"))

	if m.networkType == model.NetworkTypeIPv4NAT {
		fields = append(fields, fieldRenderer("NAT 端口范围 (Range)", 7, m.natRangeInput.View(), "例如 10000-10020"))
	}

	formBody := strings.Join(fields, "\n\n")

	errBox := ""
	if m.errMsg != "" {
		errBox = "\n" + lipgloss.NewStyle().Foreground(styles.ColorDanger).Bold(true).Render("✖ 错误: "+m.errMsg)
	}

	tips := lipgloss.NewStyle().Foreground(styles.ColorMuted).Render(
		"[Tab/↑↓] 切换输入项   [←→/Space] 切换选项   [Enter] 保存   [Esc] 取消返回",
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
