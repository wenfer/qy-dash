package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"qy-xray/internal/cloudflare"
	"qy-xray/internal/config"
	"qy-xray/internal/model"
	"qy-xray/internal/store"
	"qy-xray/internal/tui/styles"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type SettingsViewModel struct {
	tokenInput  textinput.Model
	domainInput textinput.Model
	focusedIdx  int
	zoneID      string
	statusMsg   string
	isError     bool

	settingsRepo *store.SettingsRepository
	crypto       *config.CryptoService
}

func NewSettingsViewModel(settingsRepo *store.SettingsRepository, crypto *config.CryptoService) SettingsViewModel {
	token := textinput.New()
	token.Placeholder = "例如: cf_api_token_xxxx..."
	token.EchoMode = textinput.EchoPassword
	token.Focus()

	domain := textinput.New()
	domain.Placeholder = "例如: mydomain.com"

	m := SettingsViewModel{
		tokenInput:   token,
		domainInput:  domain,
		focusedIdx:   0,
		settingsRepo: settingsRepo,
		crypto:       crypto,
	}

	if cfg, err := settingsRepo.GetCloudflare(crypto); err == nil && cfg != nil {
		m.tokenInput.SetValue(cfg.APIToken)
		m.domainInput.SetValue(cfg.Domain)
		m.zoneID = cfg.ZoneID
	}

	return m
}

func (m SettingsViewModel) Update(msg tea.Msg) (SettingsViewModel, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "shift+tab":
			m.focusedIdx--
			if m.focusedIdx < 0 {
				m.focusedIdx = 1
			}
			m.updateFocus()
			return m, nil
		case "down", "tab":
			m.focusedIdx++
			if m.focusedIdx > 1 {
				m.focusedIdx = 0
			}
			m.updateFocus()
			return m, nil
		case "enter":
			return m.SaveAndVerify()
		}
	}

	if m.focusedIdx == 0 {
		m.tokenInput, cmd = m.tokenInput.Update(msg)
	} else {
		m.domainInput, cmd = m.domainInput.Update(msg)
	}

	return m, cmd
}

func (m *SettingsViewModel) updateFocus() {
	if m.focusedIdx == 0 {
		m.tokenInput.Focus()
		m.domainInput.Blur()
	} else {
		m.domainInput.Focus()
		m.tokenInput.Blur()
	}
}

func (m SettingsViewModel) SaveAndVerify() (SettingsViewModel, tea.Cmd) {
	token := strings.TrimSpace(m.tokenInput.Value())
	domain := strings.TrimSpace(m.domainInput.Value())

	if token == "" {
		m.statusMsg = "Token 不能为空"
		m.isError = true
		return m, nil
	}

	// Verify Token with Cloudflare
	cfClient, err := cloudflare.NewClient(token)
	if err != nil {
		m.statusMsg = "初始化 Cloudflare 客户端失败: " + err.Error()
		m.isError = true
		return m, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	valid, err := cfClient.ValidateToken(ctx)
	if err != nil || !valid {
		m.statusMsg = "Cloudflare Token 验证失败，请确认权限 (Zone.DNS:Edit): " + err.Error()
		m.isError = true
		return m, nil
	}

	zoneID := ""
	if domain != "" {
		zid, err := cfClient.GetZoneID(ctx, domain)
		if err != nil {
			m.statusMsg = fmt.Sprintf("Token 有效，但未找到域名 %s 的 Zone: %v", domain, err)
			m.isError = true
			return m, nil
		}
		zoneID = zid
	}

	m.zoneID = zoneID

	// Save to DB
	cfg := &model.CloudflareConfig{
		APIToken: token,
		ZoneID:   zoneID,
		ZoneName: domain,
		Domain:   domain,
	}

	if err := m.settingsRepo.SaveCloudflare(cfg, m.crypto); err != nil {
		m.statusMsg = "保存至数据库失败: " + err.Error()
		m.isError = true
		return m, nil
	}

	m.statusMsg = "✔ Cloudflare 配置保存并验证成功！已关联 Zone: " + zoneID
	m.isError = false
	return m, nil
}

func (m SettingsViewModel) View() string {
	title := styles.HeaderStyle.Render("Cloudflare API 凭据与主域名配置")

	fieldRenderer := func(label string, idx int, widget string, hint string) string {
		prefix := "  "
		labelStyle := lipgloss.NewStyle().Width(24).Foreground(styles.ColorSubtle)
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

	var fields []string
	fields = append(fields, fieldRenderer("Cloudflare API Token", 0, m.tokenInput.View(), "需具备 Zone.DNS 编辑权限"))
	fields = append(fields, fieldRenderer("托管顶级主域名 (Domain)", 1, m.domainInput.View(), "例如 example.com"))

	zoneInfo := ""
	if m.zoneID != "" {
		zoneInfo = lipgloss.NewStyle().Foreground(styles.ColorSuccess).Render("当前已绑定的 Zone ID: " + m.zoneID)
	}

	statusBox := ""
	if m.statusMsg != "" {
		st := lipgloss.NewStyle().Bold(true)
		if m.isError {
			statusBox = st.Foreground(styles.ColorDanger).Render("✖ " + m.statusMsg)
		} else {
			statusBox = st.Foreground(styles.ColorSuccess).Render(m.statusMsg)
		}
	}

	tips := lipgloss.NewStyle().Foreground(styles.ColorMuted).Render(
		"[Tab/↑↓] 切换输入   [Enter] 验证并保存到加密库",
	)

	return lipgloss.JoinVertical(lipgloss.Left,
		title,
		"",
		strings.Join(fields, "\n\n"),
		"",
		zoneInfo,
		"",
		statusBox,
		"",
		tips,
	)
}
