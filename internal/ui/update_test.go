package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fireinrain/asmroner/internal/api"
)

func keyMsg(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "shift+tab":
		return tea.KeyMsg{Type: tea.KeyShiftTab}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
}

func loadedBrowseModel(t *testing.T) *Model {
	t.Helper()
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	m.Update(worksLoadedMsg{
		seq:        m.seq,
		source:     sourceBrowse,
		works:      sampleWorks(),
		pagination: api.Pagination{CurrentPage: 1, PageSize: 20, TotalCount: 2},
	})
	return m
}

func TestUpdateBrowseCursorNavigation(t *testing.T) {
	m := loadedBrowseModel(t)
	if len(m.works) != 2 {
		t.Fatalf("works = %d，期望 2", len(m.works))
	}
	m.Update(keyMsg("j"))
	if m.cursor != 1 {
		t.Fatalf("cursor = %d，期望 1", m.cursor)
	}
	m.Update(keyMsg("k"))
	if m.cursor != 0 {
		t.Fatalf("cursor = %d，期望 0", m.cursor)
	}
	m.Update(keyMsg("G"))
	if m.cursor != len(m.works)-1 {
		t.Fatalf("cursor = %d，期望末项", m.cursor)
	}
	m.Update(keyMsg("g"))
	if m.cursor != 0 {
		t.Fatalf("cursor = %d，期望 0", m.cursor)
	}
}

func TestUpdateEnterDetailAndBack(t *testing.T) {
	m := loadedBrowseModel(t)
	_, cmd := m.Update(keyMsg("enter"))
	if cmd == nil {
		t.Fatal("enter 应触发详情加载")
	}
	if !m.loading {
		t.Fatal("enter 后应处于加载状态")
	}
	m.Update(detailLoadedMsg{
		seq:  m.seq,
		work: sampleWorks()[0],
		tracks: []api.TrackFile{
			{Path: "01.mp3", Title: "01 开场", Duration: 120},
			{Path: "02.mp3", Title: "02 耳语", Duration: 90},
		},
	})
	if m.mode != modeDetail {
		t.Fatalf("mode = %v，期望详情页", m.mode)
	}
	if len(m.tracks) != 2 {
		t.Fatalf("tracks = %d，期望 2", len(m.tracks))
	}
	if len(m.queue) != 2 {
		t.Fatalf("queue = %d，期望 2", len(m.queue))
	}
	m.Update(keyMsg("esc"))
	if m.mode != modeBrowse {
		t.Fatalf("esc 后 mode = %v，期望返回列表", m.mode)
	}
}

func TestUpdateSearchFlow(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(keyMsg("/"))
	if !m.searching {
		t.Fatal("按 / 应打开搜索框")
	}
	m.searchInput.SetValue("耳语")
	_, cmd := m.Update(keyMsg("enter"))
	if cmd == nil {
		t.Fatal("搜索提交应触发加载")
	}
	if m.searching {
		t.Fatal("提交后搜索框应关闭")
	}
	if m.listSource != sourceSearch {
		t.Fatalf("来源 = %v，期望搜索", m.listSource)
	}
	if m.listTitle != "搜索：耳语" {
		t.Fatalf("标题 = %q", m.listTitle)
	}
	if m.search.Keyword != "耳语" {
		t.Fatalf("关键词 = %q", m.search.Keyword)
	}
}

func TestUpdateCommandPalette(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(keyMsg(":"))
	if !m.commanding {
		t.Fatal("按 : 应打开命令面板")
	}
	m.commandInput.SetValue("theme light")
	if _, cmd := m.Update(keyMsg("enter")); cmd != nil {
		t.Fatal("切换主题不应产生异步命令")
	}
	if m.commanding {
		t.Fatal("命令提交后应关闭面板")
	}
	if m.cfg.Theme != "light" {
		t.Fatalf("主题 = %q，期望 light", m.cfg.Theme)
	}
	if !strings.Contains(m.status, "light") {
		t.Fatalf("status = %q，期望提示主题切换", m.status)
	}
}

func TestUpdateHelpOverlay(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(keyMsg("?"))
	if !m.helpOpen {
		t.Fatal("按 ? 应打开帮助")
	}
	m.Update(keyMsg("esc"))
	if m.helpOpen {
		t.Fatal("esc 应关闭帮助")
	}
}

func TestUpdateTabSwitching(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(keyMsg("tab"))
	if m.mode != modePlaylists {
		t.Fatalf("tab 后 mode = %v，期望播放列表", m.mode)
	}
	m.Update(keyMsg("shift+tab"))
	if m.mode != modeBrowse {
		t.Fatalf("shift+tab 后 mode = %v，期望浏览页", m.mode)
	}
}
