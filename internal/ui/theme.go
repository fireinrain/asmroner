package ui

import (
	"github.com/charmbracelet/lipgloss"
)

type Theme struct {
	Name        string
	Accent      lipgloss.Color
	AccentDim   lipgloss.Color
	Muted       lipgloss.Color
	Text        lipgloss.Color
	Success     lipgloss.Color
	Warning     lipgloss.Color
	Danger      lipgloss.Color
	Border      lipgloss.Color
	BorderFocus lipgloss.Color
	SelectBg    lipgloss.Color
	HeaderBg    lipgloss.Color
}

var themes = map[string]Theme{
	"dark": {
		Name:        "dark",
		Accent:      lipgloss.Color("#7D56F4"),
		AccentDim:   lipgloss.Color("#5B3FB0"),
		Muted:       lipgloss.Color("#6C6C7A"),
		Text:        lipgloss.Color("#E4E4E9"),
		Success:     lipgloss.Color("#4EC9B0"),
		Warning:     lipgloss.Color("#E5C07B"),
		Danger:      lipgloss.Color("#E06C75"),
		Border:      lipgloss.Color("#3A3A46"),
		BorderFocus: lipgloss.Color("#7D56F4"),
		SelectBg:    lipgloss.Color("#2C2C3A"),
		HeaderBg:    lipgloss.Color("#20202A"),
	},
	"light": {
		Name:        "light",
		Accent:      lipgloss.Color("#5B3FB0"),
		AccentDim:   lipgloss.Color("#7D56F4"),
		Muted:       lipgloss.Color("#8A8A99"),
		Text:        lipgloss.Color("#1F1F28"),
		Success:     lipgloss.Color("#0F8A70"),
		Warning:     lipgloss.Color("#B07A16"),
		Danger:      lipgloss.Color("#C0392B"),
		Border:      lipgloss.Color("#C9C9D4"),
		BorderFocus: lipgloss.Color("#5B3FB0"),
		SelectBg:    lipgloss.Color("#EDEDF5"),
		HeaderBg:    lipgloss.Color("#F2F2F7"),
	},
}

func themeByName(name string) Theme {
	if t, ok := themes[name]; ok {
		return t
	}
	return themes["dark"]
}

type Styles struct {
	Theme Theme

	Header    lipgloss.Style
	Tab       lipgloss.Style
	TabActive lipgloss.Style
	Footer    lipgloss.Style
	Hint      lipgloss.Style
	Status    lipgloss.Style
	Error     lipgloss.Style
	Toast     lipgloss.Style

	Panel       lipgloss.Style
	PanelFocus  lipgloss.Style
	PanelTitle  lipgloss.Style
	Row         lipgloss.Style
	RowSelected lipgloss.Style
	RowCurrent  lipgloss.Style
	Muted       lipgloss.Style
	Accent      lipgloss.Style
	Success     lipgloss.Style
	Warning     lipgloss.Style
	Danger      lipgloss.Style
	Badge       lipgloss.Style
	Star        lipgloss.Style
	Progress    lipgloss.Style
	ProgressBg  lipgloss.Style
}

func newStyles(name string) Styles {
	t := themeByName(name)
	s := Styles{Theme: t}
	s.Header = lipgloss.NewStyle().Background(t.HeaderBg).Foreground(t.Text).Padding(0, 1)
	s.Tab = lipgloss.NewStyle().Foreground(t.Muted).Padding(0, 1)
	s.TabActive = lipgloss.NewStyle().
		Foreground(lipgloss.Color("#FFFFFF")).Background(t.Accent).
		Padding(0, 1).Bold(true)
	s.Footer = lipgloss.NewStyle().Background(t.HeaderBg).Foreground(t.Text).Padding(0, 1)
	s.Hint = lipgloss.NewStyle().Foreground(t.Muted)
	s.Status = lipgloss.NewStyle().Foreground(t.Success)
	s.Error = lipgloss.NewStyle().Foreground(t.Danger)
	s.Toast = lipgloss.NewStyle().Foreground(t.Warning).Bold(true)

	s.Panel = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(t.Border)
	s.PanelFocus = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(t.BorderFocus)
	s.PanelTitle = lipgloss.NewStyle().Foreground(t.Accent).Bold(true)
	s.Row = lipgloss.NewStyle().Foreground(t.Text)
	s.RowSelected = lipgloss.NewStyle().Foreground(t.Text).Background(t.SelectBg).Bold(true)
	s.RowCurrent = lipgloss.NewStyle().Foreground(t.Accent).Bold(true)
	s.Muted = lipgloss.NewStyle().Foreground(t.Muted)
	s.Accent = lipgloss.NewStyle().Foreground(t.Accent)
	s.Success = lipgloss.NewStyle().Foreground(t.Success)
	s.Warning = lipgloss.NewStyle().Foreground(t.Warning)
	s.Danger = lipgloss.NewStyle().Foreground(t.Danger)
	s.Badge = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(t.Danger).Padding(0, 1)
	s.Star = lipgloss.NewStyle().Foreground(t.Warning)
	s.Progress = lipgloss.NewStyle().Foreground(t.Accent)
	s.ProgressBg = lipgloss.NewStyle().Foreground(t.Border)
	return s
}
