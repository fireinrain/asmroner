package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/fireinrain/asmroner/internal/api"
)

func TestParseSubtitleLRC(t *testing.T) {
	raw := "[00:01.20]第一句\n[00:05.00][00:09.00]第二句\n"
	track := parseSubtitle(raw)
	if track == nil {
		t.Fatal("lrc 字幕应解析成功")
	}
	if len(track.cues) != 3 {
		t.Fatalf("cues = %d，期望 3", len(track.cues))
	}
	if track.cues[0].Text != "第一句" {
		t.Fatalf("text = %q", track.cues[0].Text)
	}
	if track.cues[0].Start != 1200*time.Millisecond {
		t.Fatalf("start = %v", track.cues[0].Start)
	}
}

func TestParseSubtitleVTT(t *testing.T) {
	raw := "WEBVTT\n\n00:00:01.000 --> 00:00:04.000 align:start\n<v 旁白>你好</v>\n\n00:00:05.000 --> 00:00:08.000\n第二句\n第三句\n"
	track := parseSubtitle(raw)
	if track == nil || len(track.cues) != 2 {
		t.Fatalf("vtt 解析结果异常：%+v", track)
	}
	if track.cues[0].Text != "你好" {
		t.Fatalf("text = %q", track.cues[0].Text)
	}
	if track.cues[1].Text != "第二句 第三句" {
		t.Fatalf("多行文本应合并：%q", track.cues[1].Text)
	}
}

func TestParseSubtitleSRT(t *testing.T) {
	raw := "1\n00:00:02,500 --> 00:00:06,000\n第一句\n\n2\n00:00:07,000 --> 00:00:10,000\n第二句\n"
	track := parseSubtitle(raw)
	if track == nil || len(track.cues) != 2 {
		t.Fatalf("srt 解析结果异常：%+v", track)
	}
	if track.cues[0].Start != 2500*time.Millisecond {
		t.Fatalf("start = %v", track.cues[0].Start)
	}
}

func TestParseSubtitleJSON(t *testing.T) {
	raw := `[{"from":1.5,"to":4,"content":"第一句"},{"from":5,"to":8,"content":"第二句"}]`
	track := parseSubtitle(raw)
	if track == nil || len(track.cues) != 2 {
		t.Fatalf("json 字幕解析异常：%+v", track)
	}
	if track.cues[0].Start != 1500*time.Millisecond {
		t.Fatalf("start = %v", track.cues[0].Start)
	}
}

func TestParseSubtitleJSONEmbeddedText(t *testing.T) {
	raw := `{"type":"lrc","data":"[00:01.00]你好\n[00:03.00]世界"}`
	track := parseSubtitle(raw)
	if track == nil || len(track.cues) != 2 {
		t.Fatalf("内嵌文本解析异常：%+v", track)
	}
	if track.cues[0].Text != "你好" {
		t.Fatalf("text = %q", track.cues[0].Text)
	}
}

func TestParseSubtitlePlainTextFails(t *testing.T) {
	if track := parseSubtitle("这不是字幕"); track != nil {
		t.Fatalf("纯文本不应被解析为字幕：%+v", track)
	}
}

func TestSubtitleIndexAt(t *testing.T) {
	track := &subtitleTrack{cues: []subtitleCue{
		{Start: time.Second, End: 3 * time.Second, Text: "a"},
		{Start: 5 * time.Second, End: 8 * time.Second, Text: "b"},
	}}
	if idx := track.IndexAt(2 * time.Second); idx != 0 {
		t.Fatalf("index = %d，期望 0", idx)
	}
	if idx := track.IndexAt(4 * time.Second); idx != -1 {
		t.Fatalf("间隙应为 -1，实际 %d", idx)
	}
	if idx := track.IndexAt(6 * time.Second); idx != 1 {
		t.Fatalf("index = %d，期望 1", idx)
	}
	if idx := track.IndexAt(20 * time.Second); idx != -1 {
		t.Fatalf("超出结尾应为 -1，实际 %d", idx)
	}
}

func TestAttachSubtitlesMatchesNeighbor(t *testing.T) {
	files := []api.TrackFile{
		{Path: "a/01.mp3", Title: "01", Kind: api.NodeAudio, URL: "http://example/01.mp3"},
		{Path: "a/01.lrc", Title: "01.lrc", Kind: api.NodeText, URL: "http://example/01.lrc"},
		{Path: "b/02.mp3", Title: "02", Kind: api.NodeAudio, URL: "http://example/02.mp3"},
		{Path: "b/02.vtt", Title: "02.vtt", Kind: api.NodeText, URL: "http://example/02.vtt"},
	}
	attachSubtitles(files)
	if files[0].Subtitle != "http://example/01.lrc" {
		t.Fatalf("01 字幕 = %q", files[0].Subtitle)
	}
	if files[2].Subtitle != "http://example/02.vtt" {
		t.Fatalf("02 字幕 = %q", files[2].Subtitle)
	}
}

func TestNowPlayingViewShowsSubtitle(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
	m.subtitle = &subtitleTrack{cues: []subtitleCue{
		{Start: time.Second, End: 4 * time.Second, Text: "第一句"},
		{Start: 5 * time.Second, End: 9 * time.Second, Text: "第二句"},
	}}
	m.nowPlaying = true
	view := m.View()
	if !strings.Contains(view, "正在播放") {
		t.Fatal("播放页应显示标题")
	}
	if !strings.Contains(view, "第二句") {
		t.Fatal("播放页应显示字幕内容")
	}
}

func TestArrowKeysNavigate(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m.Update(worksLoadedMsg{seq: m.seq, source: sourceBrowse, works: sampleWorks()})
	if m.cursor != 0 {
		t.Fatalf("初始 cursor = %d", m.cursor)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.cursor != 1 {
		t.Fatalf("下方向键后 cursor = %d，期望 1", m.cursor)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.cursor != 0 {
		t.Fatalf("上方向键后 cursor = %d，期望 0", m.cursor)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if m.mode != modeBrowse {
		t.Fatalf("右方向键只翻页，不应切标签，实际 mode = %d", m.mode)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.mode != modeRecent {
		t.Fatalf("tab 应切到最近播放，实际 mode = %d", m.mode)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.mode != modeBrowse {
		t.Fatalf("shift+tab 应切回浏览，实际 mode = %d", m.mode)
	}
}

func TestNowPlayingArrowKeys(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.nowPlaying = true
	before := m.player.Volume()
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.player.Volume() <= before {
		t.Fatalf("上方向键应提高音量：%v -> %v", before, m.player.Volume())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.player.Volume() != before {
		t.Fatalf("下方向键应恢复音量：%v", m.player.Volume())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.nowPlaying {
		t.Fatal("esc 应退出播放页")
	}
}

func TestSubtitleCueLinesEnlargesCurrentCue(t *testing.T) {
	m := newTestModel(t)
	m.subtitle = &subtitleTrack{cues: []subtitleCue{
		{Start: 0, End: 3 * time.Second, Text: "前一句"},
		{Start: 3 * time.Second, End: 8 * time.Second, Text: "正在播放的句子"},
		{Start: 8 * time.Second, End: 12 * time.Second, Text: "下一句"},
	}}
	lines := m.subtitleCueLines(9, 40, 4*time.Second)
	if len(lines) != 4 {
		t.Fatalf("字幕行数 = %d，期望 4", len(lines))
	}
	idx := -1
	for i, line := range lines {
		if strings.Contains(line, "♪") {
			idx = i
		}
	}
	if idx <= 0 || idx >= len(lines)-1 {
		t.Fatalf("当前字幕行位置异常：%d", idx)
	}
	if lines[idx-1] != "" {
		t.Fatalf("当前字幕上方应留一行空白：%q", lines[idx-1])
	}
	if idx+1 < len(lines) && lines[idx+1] == "" {
		t.Fatal("当前字幕下方不应留白，避免滚动时画面跳动")
	}
	if w := lipgloss.Width(lines[idx]); w != 40 {
		t.Fatalf("当前字幕横幅宽度 = %d，期望 40", w)
	}
	if strings.Contains(lines[idx], "正在播放的句子") {
		t.Fatal("当前字幕应拉开字符间距放大展示")
	}
}

func TestSpreadCueTextWidens(t *testing.T) {
	if got := spreadCueText("あいうえお"); got != "あい うえ お" {
		t.Fatalf("spreadCueText = %q", got)
	}
	if got := spreadCueText("  单 "); got != "单" {
		t.Fatalf("spreadCueText 应去掉首尾空白：%q", got)
	}
}
