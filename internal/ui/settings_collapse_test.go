package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestSettingsCollapseMovesCursorToVisibleRow(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.Update(keyMsg("8"))
	rows := m.settingsRows()
	m.settingCursor = settingRowIndex(t, m, "代理")
	group := rows[m.settingCursor].group
	m.Update(keyMsg("z"))
	if !m.collapsed[group] {
		t.Fatalf("z 应折叠分组 %q", group)
	}
	entries := m.settingsDisplay(rows)
	if m.displayIndexOf(entries, m.settingCursor) < 0 {
		t.Fatalf("折叠后光标 %d 仍停留在隐藏行", m.settingCursor)
	}
}
