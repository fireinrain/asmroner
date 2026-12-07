package ui

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fireinrain/asmroner/internal/api"
	"github.com/fireinrain/asmroner/internal/config"
	"github.com/fireinrain/asmroner/internal/player"
	"github.com/fireinrain/asmroner/internal/store"
)

func newTestModel(t *testing.T) *Model {
	t.Helper()
	cfg := config.Default()
	client, err := api.NewClient(api.Options{BaseURL: "https://api.asmr-200.com/api"})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ui.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	p := player.New(client, filepath.Join(t.TempDir(), "cache"))
	m := New(cfg, client, st, p)
	m.apiReady = true
	m.authChecked = true
	return m
}

func sampleWorks() []api.Work {
	return []api.Work{
		{
			ID:          123456,
			Title:       "治愈系耳语合集",
			Circle:      &api.Circle{ID: "c", Name: "静音工作室"},
			Vas:         []api.Va{{ID: "v", Name: "小铃"}},
			Tags:        []api.Tag{{ID: 1, Name: "舔耳"}, {ID: 2, Name: "ASMR"}},
			Release:     "2024-05-01",
			DLCount:     23456,
			RateAverage: 4.7,
			Duration:    7200,
		},
		{
			ID:          300123456,
			Title:       "VJ 测试作品",
			Circle:      &api.Circle{ID: "c2", Name: "测试社"},
			RateAverage: 4.1,
			AgeCategory: "adult",
			Duration:    1800,
		},
	}
}

func TestViewRenderBrowse(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	m.Update(worksLoadedMsg{
		seq:        m.seq,
		source:     sourceBrowse,
		works:      sampleWorks(),
		pagination: api.Pagination{CurrentPage: 1, PageSize: 24, TotalCount: 48},
	})
	view := m.View()
	if view == "" {
		t.Fatal("view should not be empty")
	}
	lines := strings.Split(view, "\n")
	if len(lines) != 36 {
		t.Fatalf("view height = %d, want 36", len(lines))
	}
	if !strings.Contains(view, "治愈系耳语合集") {
		t.Fatal("view should contain work title")
	}
}

func TestViewRenderDetail(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.Update(detailLoadedMsg{
		seq:  m.seq,
		work: sampleWorks()[0],
		tracks: []api.TrackFile{
			{Path: "01.mp3", Title: "第一轨", Kind: api.NodeAudio, URL: "http://example/01.mp3", Duration: 300},
			{Path: "folder/02.mp3", Title: "第二轨", Kind: api.NodeAudio, URL: "http://example/02.mp3", Duration: 600},
		},
	})
	if m.mode != modeDetail {
		t.Fatalf("mode = %d, want detail", m.mode)
	}
	view := m.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 40 {
		t.Fatalf("detail view height = %d, want 40", len(lines))
	}
	if !strings.Contains(view, "第一轨") {
		t.Fatal("detail view should list tracks")
	}
}

func TestRadioViewShowsWorkAndTracks(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.mode = modeRadio
	m.radio = true
	m.radioQueue = sampleWorks()
	m.radioIdx = 1
	m.radioCurrent = sampleWorks()[0]
	m.radioTracks = []api.TrackFile{
		{Path: "01.mp3", Title: "第一轨", Kind: api.NodeAudio, URL: "http://example/01.mp3", Duration: 300},
		{Path: "folder/02.mp3", Title: "第二轨", Kind: api.NodeAudio, URL: "http://example/02.mp3", Duration: 600},
	}
	m.radioCursor = 1
	view := m.View()
	if lines := strings.Split(view, "\n"); len(lines) != 40 {
		t.Fatalf("随心听页高度 = %d，期望 40", len(lines))
	}
	for _, want := range []string{"治愈系耳语合集", "静音工作室", "小铃", "第一轨", "第二轨"} {
		if !strings.Contains(view, want) {
			t.Fatalf("随心听页应展示 %q", want)
		}
	}
}

func TestRadioViewShowsSubtitlePreview(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.mode = modeRadio
	m.radio = true
	m.radioQueue = sampleWorks()
	m.radioIdx = 1
	m.radioCurrent = sampleWorks()[0]
	m.radioTracks = []api.TrackFile{
		{Path: "01.mp3", Title: "第一轨", Kind: api.NodeAudio, URL: "http://example/01.mp3", Duration: 300, Subtitle: "http://example/01.lrc"},
	}
	m.radioCursor = 0
	m.radioSubtitle = &subtitleTrack{cues: []subtitleCue{{Text: "耳边的低语"}}}
	view := m.View()
	if lines := strings.Split(view, "\n"); len(lines) != 40 {
		t.Fatalf("随心听页高度 = %d，期望 40", len(lines))
	}
	for _, want := range []string{"字幕预览", "耳边的低语", "第一轨"} {
		if !strings.Contains(view, want) {
			t.Fatalf("随心听页应展示 %q", want)
		}
	}
	// 音频行的类型标记应为「音」，字幕提示位于行末，避免被误读成类型标记。
	row := ""
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "第一轨") {
			row = line
			break
		}
	}
	if row == "" {
		t.Fatal("未找到第一轨的音轨行")
	}
	if !strings.Contains(row, "音") {
		t.Fatalf("音频行类型标记应为「音」，实际 %q", row)
	}
	if !strings.HasSuffix(strings.TrimRight(row, " │"), "带字幕") {
		t.Fatalf("字幕提示应位于行末，实际 %q", row)
	}
}

func TestPlayQueueAtShowsBufferingImmediately(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	track := player.Track{WorkID: 123456, Title: "第一轨", Path: "track.mp3", URL: "http://127.0.0.1:1/track.mp3"}
	m.queue = []player.Track{track}

	// 点播不能阻塞：点击后应立即进入播放页并显示缓冲提示。
	if cmd := m.playQueueAt(0, 0); cmd == nil {
		t.Fatal("playQueueAt 应返回后台加载命令")
	}
	if !m.nowPlaying {
		t.Fatal("点击播放后应立即切到播放页")
	}
	if m.npTitle != track.Title {
		t.Fatalf("npTitle = %q，期望 %q", m.npTitle, track.Title)
	}
	if !strings.Contains(m.status, "缓冲") {
		t.Fatalf("status = %q，期望包含缓冲提示", m.status)
	}
	if view := m.View(); !strings.Contains(view, "缓冲中") {
		t.Fatal("缓冲阶段视图应显示缓冲指示")
	}

	// 加载失败的回执要把界面回退，避免用户一直停在缓冲提示上。
	m.Update(playStartedMsg{track: track, prev: false, seq: m.playSeq, err: errors.New("boom")})
	if m.nowPlaying {
		t.Fatal("播放失败应回退到原页面")
	}
	if m.npTitle != "" {
		t.Fatalf("npTitle = %q，期望清空", m.npTitle)
	}
}

func TestViewNarrowTerminal(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	m.Update(worksLoadedMsg{seq: m.seq, source: sourceBrowse, works: sampleWorks()})
	view := m.View()
	if len(strings.Split(view, "\n")) != 20 {
		t.Fatalf("narrow view height mismatch")
	}
}

func TestHelpPanelToggle(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")})
	if !m.helpOpen {
		t.Fatal("help should open")
	}
	if !strings.Contains(m.View(), "帮助") {
		t.Fatal("help panel should render")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.helpOpen {
		t.Fatal("help should close on esc")
	}
}

func TestCommandPaletteSort(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	cmd := m.runCommand("sort rating")
	if m.sortIdx != sortIndex(api.SortRating) {
		t.Fatalf("sort idx = %d", m.sortIdx)
	}
	if cmd == nil {
		t.Fatal("sort command should trigger reload")
	}
	m.runCommand("vol 50")
	if m.player.Volume() < 0.49 || m.player.Volume() > 0.51 {
		t.Fatalf("volume = %v", m.player.Volume())
	}
}

func TestTruncateAndWrap(t *testing.T) {
	if got := truncate("abcdef", 4); got != "abc…" {
		t.Fatalf("truncate = %q", got)
	}
	if got := truncate("abc", 10); got != "abc" {
		t.Fatalf("truncate short = %q", got)
	}
	lines := wrapText("一二三四五六七八九十", 4)
	if len(lines) < 3 {
		t.Fatalf("wrap lines = %d", len(lines))
	}
}

func TestProgressBarWidth(t *testing.T) {
	m := newTestModel(t)
	bar := m.progressBar(20)
	if bar == "" {
		t.Fatal("progress bar should render")
	}
}

func TestViewRenderSettingsInteractive(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.Update(keyMsg("8"))
	m.settingCursor = 2
	view := m.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 40 {
		t.Fatalf("settings view height = %d, want 40", len(lines))
	}
	if !strings.Contains(view, "代理") || !strings.Contains(view, "测试连通性") {
		t.Fatal("设置页应包含可修改项与连通性测试项")
	}
	if !strings.Contains(view, "enter 修改") {
		t.Fatal("设置页应展示操作提示")
	}
}

func TestViewRenderSettingsSetupNotice(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.SetSetupRequired(true)
	m.mode = modeSettings
	view := m.View()
	if !strings.Contains(view, "首次运行") {
		t.Fatal("首次运行时应展示配置引导")
	}
	lines := strings.Split(view, "\n")
	if len(lines) != 40 {
		t.Fatalf("settings view height = %d, want 40", len(lines))
	}
}
