package ui

import (
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type Theme struct {
	Name        string
	Label       string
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
		Label:       "暗夜紫",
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
		Label:       "晨雾白",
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
	"nord": {
		Name:        "nord",
		Label:       "北境蓝",
		Accent:      lipgloss.Color("#88C0D0"),
		AccentDim:   lipgloss.Color("#5E81AC"),
		Muted:       lipgloss.Color("#616E88"),
		Text:        lipgloss.Color("#ECEFF4"),
		Success:     lipgloss.Color("#A3BE8C"),
		Warning:     lipgloss.Color("#EBCB8B"),
		Danger:      lipgloss.Color("#BF616A"),
		Border:      lipgloss.Color("#434C5E"),
		BorderFocus: lipgloss.Color("#88C0D0"),
		SelectBg:    lipgloss.Color("#3B4252"),
		HeaderBg:    lipgloss.Color("#272C36"),
	},
	"dracula": {
		Name:        "dracula",
		Label:       "德古拉",
		Accent:      lipgloss.Color("#BD93F9"),
		AccentDim:   lipgloss.Color("#6272A4"),
		Muted:       lipgloss.Color("#6272A4"),
		Text:        lipgloss.Color("#F8F8F2"),
		Success:     lipgloss.Color("#50FA7B"),
		Warning:     lipgloss.Color("#F1FA8C"),
		Danger:      lipgloss.Color("#FF5555"),
		Border:      lipgloss.Color("#44475A"),
		BorderFocus: lipgloss.Color("#BD93F9"),
		SelectBg:    lipgloss.Color("#44475A"),
		HeaderBg:    lipgloss.Color("#21222C"),
	},
	"gruvbox": {
		Name:        "gruvbox",
		Label:       "暖沙棕",
		Accent:      lipgloss.Color("#83A598"),
		AccentDim:   lipgloss.Color("#458588"),
		Muted:       lipgloss.Color("#928374"),
		Text:        lipgloss.Color("#EBDBB2"),
		Success:     lipgloss.Color("#B8BB26"),
		Warning:     lipgloss.Color("#FABD2F"),
		Danger:      lipgloss.Color("#FB4934"),
		Border:      lipgloss.Color("#3C3836"),
		BorderFocus: lipgloss.Color("#83A598"),
		SelectBg:    lipgloss.Color("#3C3836"),
		HeaderBg:    lipgloss.Color("#1D2021"),
	},
	"tokyo": {
		Name:        "tokyo",
		Label:       "东京夜",
		Accent:      lipgloss.Color("#7AA2F7"),
		AccentDim:   lipgloss.Color("#3D59A1"),
		Muted:       lipgloss.Color("#565F89"),
		Text:        lipgloss.Color("#C0CAF5"),
		Success:     lipgloss.Color("#9ECE6A"),
		Warning:     lipgloss.Color("#E0AF68"),
		Danger:      lipgloss.Color("#F7768E"),
		Border:      lipgloss.Color("#292E42"),
		BorderFocus: lipgloss.Color("#7AA2F7"),
		SelectBg:    lipgloss.Color("#292E42"),
		HeaderBg:    lipgloss.Color("#16161E"),
	},
	"catppuccin": {
		Name:        "catppuccin",
		Label:       "猫猫浅紫",
		Accent:      lipgloss.Color("#89B4FA"),
		AccentDim:   lipgloss.Color("#7287FD"),
		Muted:       lipgloss.Color("#6C7086"),
		Text:        lipgloss.Color("#CDD6F4"),
		Success:     lipgloss.Color("#A6E3A1"),
		Warning:     lipgloss.Color("#F9E2AF"),
		Danger:      lipgloss.Color("#F38BA8"),
		Border:      lipgloss.Color("#45475A"),
		BorderFocus: lipgloss.Color("#89B4FA"),
		SelectBg:    lipgloss.Color("#313244"),
		HeaderBg:    lipgloss.Color("#1E1E2E"),
	},
	"solarized": {
		Name:        "solarized",
		Label:       "日光青",
		Accent:      lipgloss.Color("#268BD2"),
		AccentDim:   lipgloss.Color("#2AA198"),
		Muted:       lipgloss.Color("#586E75"),
		Text:        lipgloss.Color("#93A1A1"),
		Success:     lipgloss.Color("#859900"),
		Warning:     lipgloss.Color("#B58900"),
		Danger:      lipgloss.Color("#DC322F"),
		Border:      lipgloss.Color("#073642"),
		BorderFocus: lipgloss.Color("#268BD2"),
		SelectBg:    lipgloss.Color("#073642"),
		HeaderBg:    lipgloss.Color("#002B36"),
	},
	"rosepine": {
		Name:        "rosepine",
		Label:       "玫瑰松林",
		Accent:      lipgloss.Color("#C4A7E7"),
		AccentDim:   lipgloss.Color("#9CCFD8"),
		Muted:       lipgloss.Color("#6E6A86"),
		Text:        lipgloss.Color("#E0DEF4"),
		Success:     lipgloss.Color("#9CCFD8"),
		Warning:     lipgloss.Color("#F6C177"),
		Danger:      lipgloss.Color("#EB6F92"),
		Border:      lipgloss.Color("#403D52"),
		BorderFocus: lipgloss.Color("#C4A7E7"),
		SelectBg:    lipgloss.Color("#26233A"),
		HeaderBg:    lipgloss.Color("#1F1D2E"),
	},
	"everforest": {
		Name:        "everforest",
		Label:       "常青林",
		Accent:      lipgloss.Color("#A7C080"),
		AccentDim:   lipgloss.Color("#83C092"),
		Muted:       lipgloss.Color("#859289"),
		Text:        lipgloss.Color("#D3C6AA"),
		Success:     lipgloss.Color("#A7C080"),
		Warning:     lipgloss.Color("#DBBC7F"),
		Danger:      lipgloss.Color("#E67E80"),
		Border:      lipgloss.Color("#475258"),
		BorderFocus: lipgloss.Color("#A7C080"),
		SelectBg:    lipgloss.Color("#3D484D"),
		HeaderBg:    lipgloss.Color("#232A2E"),
	},
	"kanagawa": {
		Name:        "kanagawa",
		Label:       "神奈川浪",
		Accent:      lipgloss.Color("#957FB8"),
		AccentDim:   lipgloss.Color("#7E9CD8"),
		Muted:       lipgloss.Color("#727169"),
		Text:        lipgloss.Color("#DCD7BA"),
		Success:     lipgloss.Color("#98BB6C"),
		Warning:     lipgloss.Color("#C0A36E"),
		Danger:      lipgloss.Color("#E46876"),
		Border:      lipgloss.Color("#363646"),
		BorderFocus: lipgloss.Color("#957FB8"),
		SelectBg:    lipgloss.Color("#2A2A37"),
		HeaderBg:    lipgloss.Color("#1F1F28"),
	},
	"onedark": {
		Name:        "onedark",
		Label:       "午夜原子",
		Accent:      lipgloss.Color("#61AFEF"),
		AccentDim:   lipgloss.Color("#56B6C2"),
		Muted:       lipgloss.Color("#5C6370"),
		Text:        lipgloss.Color("#ABB2BF"),
		Success:     lipgloss.Color("#98C379"),
		Warning:     lipgloss.Color("#E5C07B"),
		Danger:      lipgloss.Color("#E06C75"),
		Border:      lipgloss.Color("#3E4451"),
		BorderFocus: lipgloss.Color("#61AFEF"),
		SelectBg:    lipgloss.Color("#3E4451"),
		HeaderBg:    lipgloss.Color("#21252B"),
	},
	"synthwave": {
		Name:        "synthwave",
		Label:       "霓虹赛博",
		Accent:      lipgloss.Color("#FF7EDB"),
		AccentDim:   lipgloss.Color("#36F9F6"),
		Muted:       lipgloss.Color("#848BBD"),
		Text:        lipgloss.Color("#F0EFF1"),
		Success:     lipgloss.Color("#72F1B8"),
		Warning:     lipgloss.Color("#FEDE5D"),
		Danger:      lipgloss.Color("#FF8B39"),
		Border:      lipgloss.Color("#495495"),
		BorderFocus: lipgloss.Color("#FF7EDB"),
		SelectBg:    lipgloss.Color("#34294F"),
		HeaderBg:    lipgloss.Color("#1E1B2C"),
	},
}

// ThemeNames 返回按字母序排列的主题名，用于设置页循环切换与命令补全。
func ThemeNames() []string {
	names := make([]string, 0, len(themes))
	for name := range themes {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// themeOrder 是设置页与 theme 命令循环切换时使用的展示顺序。
var themeOrder = []string{"dark", "light", "nord", "dracula", "gruvbox", "tokyo", "catppuccin", "solarized", "rosepine", "everforest", "kanagawa", "onedark", "synthwave"}

// NextTheme 在展示顺序中前后移动 delta 步，返回目标主题名。
func NextTheme(current string, delta int) string {
	current = strings.ToLower(strings.TrimSpace(current))
	idx := 0
	for i, name := range themeOrder {
		if name == current {
			idx = i
			break
		}
	}
	n := len(themeOrder)
	idx = (idx + delta%n + n) % n
	return themeOrder[idx]
}

// ThemeLabel 返回主题的中文展示名，未知主题回退到原始名。
func ThemeLabel(name string) string {
	if t, ok := themes[strings.ToLower(name)]; ok {
		return t.Label
	}
	return name
}

// IsValidTheme 判断主题名是否存在，供命令行参数校验使用。
func IsValidTheme(name string) bool {
	_, ok := themes[strings.ToLower(strings.TrimSpace(name))]
	return ok
}

func themeByName(name string) Theme {
	if t, ok := themes[strings.ToLower(strings.TrimSpace(name))]; ok {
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
