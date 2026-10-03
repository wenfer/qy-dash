package styles

import "github.com/charmbracelet/lipgloss"

var (
	// Colors
	ColorPrimary   = lipgloss.Color("#0ea5e9") // Ocean Blue
	ColorSecondary = lipgloss.Color("#6366f1") // Indigo
	ColorSuccess   = lipgloss.Color("#10b981") // Emerald Green
	ColorWarning   = lipgloss.Color("#f59e0b") // Amber
	ColorDanger    = lipgloss.Color("#ef4444") // Rose Red
	ColorMuted     = lipgloss.Color("#64748b") // Slate 500
	ColorSubtle    = lipgloss.Color("#94a3b8") // Slate 400
	ColorBgDark    = lipgloss.Color("#0f172a") // Slate 900
	ColorSurface   = lipgloss.Color("#1e293b") // Slate 800
	ColorText      = lipgloss.Color("#f8fafc") // Slate 50

	// Text Styles
	TitleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorText).
			Background(ColorPrimary).
			Padding(0, 1)

	SubTitleStyle = lipgloss.NewStyle().
			Foreground(ColorSubtle)

	HeaderStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorPrimary).
			MarginBottom(1)

	BadgeSuccess = lipgloss.NewStyle().
			Foreground(ColorSuccess).
			Bold(true)

	BadgeWarning = lipgloss.NewStyle().
			Foreground(ColorWarning).
			Bold(true)

	BadgeDanger = lipgloss.NewStyle().
			Foreground(ColorDanger).
			Bold(true)

	BadgeMuted = lipgloss.NewStyle().
			Foreground(ColorMuted)

	// Panel / Box Styles
	PanelStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#334155")).
			Padding(1)

	ActivePanelStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(ColorPrimary).
				Padding(1)

	DrawerStyle = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder(), true, false, false, false).
			BorderForeground(lipgloss.Color("#334155")).
			PaddingTop(1)

	// Table Styles
	TableHeaderStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(ColorPrimary).
				Border(lipgloss.NormalBorder(), false, false, true, false).
				BorderForeground(lipgloss.Color("#334155"))

	TableRowSelected = lipgloss.NewStyle().
				Background(lipgloss.Color("#1e3a5f")).
				Foreground(lipgloss.Color("#ffffff")).
				Bold(true)

	TableRowNormal = lipgloss.NewStyle().
			Foreground(ColorText)

	// Hotkey Bar
	HotkeyKey = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorPrimary)

	HotkeyDesc = lipgloss.NewStyle().
			Foreground(ColorSubtle)

	HotbarStyle = lipgloss.NewStyle().
			Background(lipgloss.Color("#1e293b")).
			Foreground(ColorSubtle).
			Padding(0, 1)
)
