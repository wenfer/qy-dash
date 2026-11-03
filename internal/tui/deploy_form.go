package tui

import (
	"fmt"
	"strconv"
	"strings"

	"qy-dash/internal/model"
	"qy-dash/internal/tui/styles"
	"qy-dash/internal/xray"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type DeployFormModel struct {
	server       *model.Server
	focusedIdx   int
	portInput    textinput.Model
	subdomInput  textinput.Model
	sniInput     textinput.Model
	autoBindCF   bool
	hasCFSetting bool
	errMsg       string
}

func NewDeployFormModel(s *model.Server, cfConfig *model.CloudflareConfig) DeployFormModel {
	port := textinput.New()
	port.Focus()

	defaultPort := 443
	if s.NetworkType == model.NetworkTypeIPv4NAT {
		if ports, err := model.ParseNATPortRange(s.NATPortRange); err == nil && len(ports) > 0 {
			defaultPort = ports[0]
		}
	}
	port.SetValue(strconv.Itoa(defaultPort))

	subdom := textinput.New()
	defaultSubdomain := ""
	hasCF := cfConfig != nil && cfConfig.APIToken != "" && cfConfig.Domain != ""
	if hasCF {
		cleanName := strings.ToLower(strings.ReplaceAll(s.Name, " ", "-"))
		defaultSubdomain = fmt.Sprintf("%s.%s", cleanName, cfConfig.Domain)
	}
	subdom.SetValue(defaultSubdomain)
	subdom.Placeholder = "例如: hk-01.example.com (留空则直连IP)"

	sni := textinput.New()
	sni.SetValue(xray.DefaultDestSNI)
	sni.Placeholder = "例如: " + xray.DefaultDestSNI

	return DeployFormModel{
		server:       s,
		focusedIdx:   0,
		portInput:    port,
		subdomInput:  subdom,
		sniInput:     sni,
		autoBindCF:   hasCF,
		hasCFSetting: hasCF,
	}
}

func (m *DeployFormModel) updateFocus() {
	inputs := []*textinput.Model{
		&m.portInput,
		&m.subdomInput,
		&m.sniInput,
		nil, // checkbox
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

func (m DeployFormModel) Update(msg tea.Msg) (DeployFormModel, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "shift+tab":
			m.focusedIdx--
			if m.focusedIdx < 0 {
				m.focusedIdx = 3
			}
			m.updateFocus()
			return m, nil
		case "down", "tab":
			m.focusedIdx++
			if m.focusedIdx > 3 {
				m.focusedIdx = 0
			}
			m.updateFocus()
			return m, nil
		case "space", "left", "right":
			if m.focusedIdx == 3 {
				m.autoBindCF = !m.autoBindCF
				return m, nil
			}
		}
	}

	switch m.focusedIdx {
	case 0:
		m.portInput, cmd = m.portInput.Update(msg)
	case 1:
		m.subdomInput, cmd = m.subdomInput.Update(msg)
	case 2:
		m.sniInput, cmd = m.sniInput.Update(msg)
	}

	return m, cmd
}

func (m DeployFormModel) Validate() (port int, subdomain string, sni string, autoBind bool, err error) {
	pStr := strings.TrimSpace(m.portInput.Value())
	port, err = strconv.Atoi(pStr)
	if err != nil || port < 1 || port > 65535 {
		return 0, "", "", false, fmt.Errorf("端口号必须在 1-65535 之间")
	}

	// If NAT, check range
	if m.server.NetworkType == model.NetworkTypeIPv4NAT {
		if !model.IsPortAllowed(port, m.server.NATPortRange) {
			return 0, "", "", false, fmt.Errorf("端口 %d 不在允许的 NAT 端口段 [%s] 内", port, m.server.NATPortRange)
		}
	}

	subdomain = strings.TrimSpace(m.subdomInput.Value())
	sni = strings.TrimSpace(m.sniInput.Value())
	if sni == "" {
		sni = xray.DefaultDestSNI
	}

	autoBind = m.autoBindCF && m.hasCFSetting && subdomain != ""

	return port, subdomain, sni, autoBind, nil
}

func (m DeployFormModel) View() string {
	title := styles.TitleStyle.Render(fmt.Sprintf("部署 Xray 节点 - [%s]", m.server.Name))

	fieldRenderer := func(label string, idx int, widget string, hint string) string {
		prefix := "  "
		labelStyle := lipgloss.NewStyle().Width(22).Foreground(styles.ColorSubtle)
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

	cfBox := "[  ] 未启用 (请在设置中配置 CF Token)"
	if m.hasCFSetting {
		if m.autoBindCF {
			cfBox = "[✔] 自动创建/更新 Cloudflare A/AAAA 解析记录"
		} else {
			cfBox = "[  ] 自动创建/更新 Cloudflare 解析记录"
		}
	}

	portHint := "推荐 443"
	if m.server.NetworkType == model.NetworkTypeIPv4NAT {
		portHint = fmt.Sprintf("必须在 NAT 端口段: %s", m.server.NATPortRange)
	}

	var fields []string
	fields = append(fields, fieldRenderer("监听与连接端口 (Port)", 0, m.portInput.View(), portHint))
	fields = append(fields, fieldRenderer("节点子域名 (Subdomain)", 1, m.subdomInput.View(), "留空则使用原生 IP"))
	fields = append(fields, fieldRenderer("Reality 目标伪装域名", 2, m.sniInput.View(), "Dest SNI"))
	fields = append(fields, fieldRenderer("Cloudflare 联动 (DNS)", 3, cfBox, "空格键切换"))

	body := strings.Join(fields, "\n\n")

	errBox := ""
	if m.errMsg != "" {
		errBox = "\n" + lipgloss.NewStyle().Foreground(styles.ColorDanger).Bold(true).Render("✖ 错误: "+m.errMsg)
	}

	tips := lipgloss.NewStyle().Foreground(styles.ColorMuted).Render(
		"[Tab/↑↓] 切换输入   [Space] 勾选开关   [Enter] 确认开始远程部署   [Esc] 取消",
	)

	return styles.ActivePanelStyle.Render(
		lipgloss.JoinVertical(lipgloss.Left, title, "", body, errBox, "", tips),
	)
}
