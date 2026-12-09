package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/fireinrain/asmroner/internal/api"
	"github.com/fireinrain/asmroner/internal/config"
	"github.com/fireinrain/asmroner/internal/player"
	"github.com/fireinrain/asmroner/internal/selfupdate"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (m *Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return "加载中…"
	}
	snap := m.player.Snapshot()
	bodyHeight := m.bodyHeight()
	parts := []string{
		m.viewHeader(snap),
		m.viewBody(bodyHeight, snap),
		m.viewPlayerLine(snap),
		m.viewProgressLine(snap),
	}
	if rows := m.viewNotices(); len(rows) > 0 {
		parts = append(parts, rows...)
	}
	parts = append(parts, m.viewHintLine(snap))
	lines := strings.Split(strings.Join(parts, "\n"), "\n")
	if len(lines) > m.height {
		lines = lines[:m.height]
	}
	for len(lines) < m.height {
		lines = append(lines, "")
	}
	for i, line := range lines {
		if lipgloss.Width(line) > m.width {
			lines[i] = ansi.Truncate(line, m.width, "…")
		}
	}
	return strings.Join(lines, "\n")
}

func (m *Model) spinnerChar() string {
	if !m.loading {
		return ""
	}
	return spinnerFrames[m.spinner%len(spinnerFrames)]
}

// buffering 判断当前是否处于"已点播但还没开始出声"的缓冲阶段：
// 点播后 npTitle 立即赋值，下载完成并开始解码后才清空。
func (m *Model) buffering(snap player.Snapshot) bool {
	return m.npTitle != "" || snap.State == player.StateLoading
}

// bufferLabel 生成缓冲提示文本，带下载百分比便于判断进度。
func (m *Model) bufferLabel(snap player.Snapshot) string {
	label := spinnerFrames[m.spinner%len(spinnerFrames)] + " 缓冲中"
	if snap.Buffered > 0 {
		label += fmt.Sprintf(" %d%%", int(snap.Buffered*100))
	}
	return label
}

func (m *Model) viewHeader(snap player.Snapshot) string {
	title := lipgloss.NewStyle().Bold(true).Foreground(m.styles.Theme.Accent).Render("♪ asmroner")
	tabs := appTabs()
	active := m.tabOrigin()
	var tabParts []string
	for _, tab := range tabs {
		if tab.mode == active {
			tabParts = append(tabParts, m.styles.TabActive.Render(tab.label))
		} else {
			tabParts = append(tabParts, m.styles.Tab.Render(tab.label))
		}
	}
	left := title + " " + strings.Join(tabParts, "")
	right := m.headerRight()
	return m.barLine(left, right, m.styles.Header)
}

func (m *Model) barLine(left, right string, style lipgloss.Style) string {
	inner := m.width - 2
	if inner < 1 {
		inner = 1
	}
	lw := lipgloss.Width(left)
	rw := lipgloss.Width(right)
	if lw+rw+1 > inner {
		avail := inner - rw - 1
		if avail < 1 {
			avail = 1
		}
		left = ansi.Truncate(left, avail, "…")
		lw = lipgloss.Width(left)
	}
	gap := inner - lw - rw
	if gap < 1 {
		gap = 1
	}
	line := left + strings.Repeat(" ", gap) + right
	return style.Width(m.width).Render(line)
}

func (m *Model) headerRight() string {
	var parts []string
	switch {
	case m.client.HasToken() && m.cfg.IsGuest():
		parts = append(parts, m.styles.Success.Render("● guest"))
	case m.client.HasToken():
		name := m.user.Name
		if name == "" {
			name = m.cfg.AccountName()
		}
		parts = append(parts, m.styles.Success.Render("● "+name))
	default:
		parts = append(parts, m.styles.Muted.Render("○ 未登录"))
	}
	parts = append(parts, m.styles.Muted.Render(m.cfg.MirrorLabel()))
	if spinner := m.spinnerChar(); spinner != "" {
		parts = append(parts, m.styles.Accent.Render(spinner))
	}
	return strings.Join(parts, " ")
}

func (m *Model) viewBody(height int, snap player.Snapshot) string {
	if m.helpOpen {
		return m.helpPanel(m.width, height)
	}
	if m.nowPlaying {
		return m.nowPlayingView(height, snap)
	}
	if m.picking {
		return m.pickerPanel(height)
	}
	switch m.mode {
	case modeDetail:
		return m.detailView(height, snap)
	case modePlaylists:
		return m.playlistsView(height)
	case modeSettings:
		return m.settingsView(height)
	case modeLogin:
		return m.loginView(height)
	case modeTaxonomy:
		return m.taxonomyView(height)
	case modeRadio:
		return m.radioView(height, snap)
	}
	return m.worksView(height, snap)
}

func (m *Model) panel(title, content string, width, height int, focused bool) string {
	innerW := width - 2
	innerH := height - 2
	if innerW < 1 {
		innerW = 1
	}
	if innerH < 1 {
		innerH = 1
	}
	titleLine := ansi.Truncate(m.styles.PanelTitle.Render(title), innerW, "…")
	body := make([]string, 0, innerH)
	body = append(body, titleLine)
	contentLines := strings.Split(content, "\n")
	maxContent := innerH - 1
	if maxContent < 0 {
		maxContent = 0
	}
	if len(contentLines) > maxContent {
		contentLines = contentLines[:maxContent]
	}
	for _, line := range contentLines {
		body = append(body, ansi.Truncate(line, innerW, "…"))
	}
	for len(body) < innerH {
		body = append(body, "")
	}
	style := m.styles.Panel
	if focused {
		style = m.styles.PanelFocus
	}
	return style.Width(innerW).Height(innerH).Render(strings.Join(body, "\n"))
}

func (m *Model) worksView(height int, snap player.Snapshot) string {
	rightW := 0
	if m.width >= 90 && m.coverOn {
		rightW = 42
	}
	leftW := m.width - rightW
	list := m.listPanel(leftW, height)
	if rightW == 0 {
		return list
	}
	preview := m.previewPanel(rightW, height, snap)
	return lipgloss.JoinHorizontal(lipgloss.Top, list, preview)
}

// trackCatMark 返回详情页每行的类型标记，一眼可区分音频与字幕/图片/文档。
func trackCatMark(file api.TrackFile) string {
	switch trackCategoryOf(file) {
	case trackCatAudio:
		return "音"
	case trackCatSubtitle:
		return "文"
	case trackCatImage:
		return "图"
	case trackCatDocument:
		return "档"
	}
	return "·"
}

// taxonomyView 是分类检索页：顶部三组切换，中部条目列表，底部提示。
func (m *Model) taxonomyView(height int) string {
	rows := height - 3
	if rows < 1 {
		rows = 1
	}
	lines := make([]string, 0, rows)
	var groupParts []string
	for i, label := range taxKindLabels {
		text := fmt.Sprintf("%d %s", i+1, label)
		if i == m.taxKind {
			groupParts = append(groupParts, m.styles.TabActive.Render(text))
		} else {
			groupParts = append(groupParts, m.styles.Tab.Render(text))
		}
	}
	lines = append(lines, strings.Join(groupParts, ""))
	rows--
	if m.taxFiltering {
		lines = append(lines, "  "+m.taxFilterInput.View())
		rows--
	} else if m.taxFilter != "" {
		lines = append(lines, m.styles.Muted.Render("  筛选「"+m.taxFilter+"」· esc 清除 · F 修改"))
		rows--
	}
	items := m.taxItems()
	switch {
	case m.taxLoading:
		lines = append(lines, m.styles.Muted.Render("  "+m.spinnerChar()+" 正在加载分类…"))
	case len(items) == 0:
		if m.taxLoaded {
			lines = append(lines, m.styles.Muted.Render("  没有匹配的"+taxKindLabels[m.taxKind]))
		} else {
			lines = append(lines, m.styles.Muted.Render("  暂无分类数据"))
		}
	}
	if rows < 0 {
		rows = 0
	}
	end := m.taxOffset + rows
	if end > len(items) {
		end = len(items)
	}
	for i := m.taxOffset; i < end; i++ {
		item := items[i]
		row := fmt.Sprintf(" %s  %s", m.styles.Muted.Render(fmt.Sprintf("%6d 部", item.count)), truncate(item.name, m.width-18))
		if i == m.taxCursor {
			row = m.styles.RowSelected.Width(m.width - 2).Render(truncate(row, m.width-2))
		}
		lines = append(lines, row)
	}
	for len(lines) < height-3 {
		lines = append(lines, "")
	}
	if len(lines) > height-3 {
		lines = lines[:height-3]
	}
	title := "分类检索 · " + taxKindLabels[m.taxKind] + fmt.Sprintf(" · 共 %d 项", m.taxRawCount())
	if m.taxFilter != "" {
		title = fmt.Sprintf("分类检索 · %s · 筛选「%s」%d/%d 项 · esc 清除", taxKindLabels[m.taxKind], m.taxFilter, len(items), m.taxRawCount())
	}
	title += " · ←/→ 切组 · enter 查看 · F 过滤"
	return m.panel(title, strings.Join(lines, "\n"), m.width, height, true)
}

func (m *Model) listTitleText() string {
	title := m.listTitle
	if m.listSource == sourceBrowse {
		option := api.SortOptions()[m.sortIdx]
		arrow := "↓"
		if m.query.Sort == api.SortAsc {
			arrow = "↑"
		}
		title = fmt.Sprintf("%s · %s%s", title, option.Label, arrow)
	}
	if m.pagination.TotalCount > 0 {
		title = fmt.Sprintf("%s · 第 %d/%d 页 · 共 %d 项", title, m.page, m.pagination.TotalPages(), m.pagination.TotalCount)
	}
	if m.filter != "" {
		title = fmt.Sprintf("%s · 筛选「%s」%d 项", title, m.filter, len(m.works))
	}
	return title
}

func (m *Model) listPanel(width, height int) string {
	rows := (height - 3) / m.rowHeight()
	if rows < 1 {
		rows = 1
	}
	lines := make([]string, 0, height-3)
	if len(m.works) == 0 {
		msg := "暂无内容"
		switch {
		case m.loading:
			msg = m.spinnerChar() + " 正在加载…"
		case m.listSource == sourceRecent:
			msg = "还没有播放记录：按 1 浏览作品，enter 详情后按 P 播放即可生成记录"
		}
		if m.lastErr != "" {
			msg = m.styles.Error.Render(truncate(m.lastErr, width-4))
		}
		lines = append(lines, m.styles.Muted.Render(msg))
	}
	end := m.offset + rows
	if end > len(m.works) {
		end = len(m.works)
	}
	snap := m.player.Snapshot()
	for i := m.offset; i < end; i++ {
		work := m.works[i]
		playing := snap.Track.WorkID == work.ID
		lines = append(lines, m.renderWorkEntry(work, i == m.cursor, playing, width-2)...)
	}
	for len(lines) < height-3 {
		lines = append(lines, "")
	}
	return m.panel(m.listTitleText(), strings.Join(lines, "\n"), width, height, true)
}

// renderWorkEntry 渲染列表条目：开启封面时两行展示缩略图与作品信息。
func (m *Model) renderWorkEntry(work api.Work, selected, playing bool, width int) []string {
	if m.rowHeight() == 1 {
		return []string{m.renderWorkRow(work, selected, playing, width)}
	}
	textW := width - thumbCellsW - 2
	if textW < 12 {
		textW = 12
	}
	head := m.workHeadLine(work, selected, playing, textW)
	meta := m.workMetaLine(work, selected, textW)
	thumb := m.thumbOf(work.ID)
	cells := make([]string, 0, thumbCellsH)
	for i := 0; i < thumbCellsH; i++ {
		if i < len(thumb) {
			cells = append(cells, thumb[i])
			continue
		}
		cells = append(cells, m.styles.Muted.Render(strings.Repeat("·", thumbCellsW)))
	}
	return []string{cells[0] + "  " + head, cells[1] + "  " + meta}
}

func (m *Model) workHeadLine(work api.Work, selected, playing bool, width int) string {
	marker := " "
	if playing {
		marker = "▶"
	}
	id := api.FormatWorkID(work.ID)
	rating := "  -  "
	if work.RateAverage > 0 {
		rating = fmt.Sprintf("%.1f★", work.RateAverage)
	}
	badge := ""
	if work.IsAdult() {
		badge = "[18] "
	}
	if work.Progress != nil && *work.Progress != "" {
		badge += "[" + work.Progress.Label() + "] "
	}
	prefix := marker + " " + id + " " + rating + " " + badge
	titleW := width - lipgloss.Width(prefix)
	if titleW < 6 {
		titleW = 6
	}
	title := truncate(work.DisplayTitle(), titleW)
	if selected {
		return m.styles.RowSelected.Width(width).Render(prefix + title)
	}
	markerStyle := m.styles.Muted
	if playing {
		markerStyle = m.styles.Accent
	}
	var b strings.Builder
	b.WriteString(markerStyle.Render(marker))
	b.WriteString(" ")
	b.WriteString(m.styles.Muted.Render(id))
	b.WriteString(" ")
	b.WriteString(m.styles.Star.Render(rating))
	b.WriteString(" ")
	if badge != "" {
		b.WriteString(m.styles.Warning.Render(badge))
	}
	b.WriteString(title)
	return b.String()
}

func (m *Model) workMetaLine(work api.Work, selected bool, width int) string {
	parts := make([]string, 0, 5)
	if circle := work.CircleName(); circle != "" {
		parts = append(parts, "社团 "+circle)
	}
	parts = append(parts, formatCount(work.DLCount)+" 销量")
	duration := "--:--"
	if work.Duration != 0 {
		duration = formatDuration(work.DurationTime())
	}
	parts = append(parts, duration)
	if work.Release != "" {
		parts = append(parts, work.Release)
	}
	if work.UserRating != nil && *work.UserRating > 0 {
		parts = append(parts, fmt.Sprintf("我的评分 %d★", *work.UserRating))
	}
	line := truncate("  "+strings.Join(parts, " · "), width)
	if selected {
		return lipgloss.NewStyle().
			Foreground(m.styles.Theme.Muted).
			Background(m.styles.Theme.SelectBg).
			Width(width).
			Render(line)
	}
	return m.styles.Muted.Render(line)
}

func (m *Model) renderWorkRow(work api.Work, selected, playing bool, width int) string {
	marker := " "
	markerStyle := m.styles.Muted
	if playing {
		marker = "▶"
		markerStyle = m.styles.Accent
	}
	id := api.FormatWorkID(work.ID)
	rating := "  -  "
	if work.RateAverage > 0 {
		rating = fmt.Sprintf("%.1f★", work.RateAverage)
	}
	duration := formatDuration(work.DurationTime())
	if work.Duration == 0 {
		duration = "--:--"
	}
	metaWidth := 1 + 11 + 6 + 7 + 8
	titleWidth := width - metaWidth - 1
	if titleWidth < 8 {
		titleWidth = 8
	}
	title := truncate(work.DisplayTitle(), titleWidth)
	circle := work.CircleName()
	if circle != "" && titleWidth > 20 {
		short := truncate(circle, 12)
		title = title + m.styles.Muted.Render(" · "+short)
	}
	if work.IsAdult() {
		title = m.styles.Danger.Render("[18] ") + title
	}
	if work.Progress != nil && *work.Progress != "" {
		title = m.styles.Warning.Render("["+work.Progress.Label()+"] ") + title
	}
	row := fmt.Sprintf("%s %s %s %s %s %s",
		markerStyle.Render(marker),
		m.styles.Muted.Render(id),
		m.styles.Star.Render(rating),
		m.styles.Muted.Render(fmt.Sprintf("%6s", formatCount(work.DLCount))),
		m.styles.Muted.Render(fmt.Sprintf("%7s", duration)),
		title,
	)
	if selected {
		row = m.styles.RowSelected.Width(width).Render(truncate(strings.Repeat(" ", 0)+row, width))
	}
	return row
}

// radioView 渲染随心听页：左侧作品信息与音轨列表，右侧在选中音轨带字幕时展示字幕预览。
func (m *Model) radioView(height int, snap player.Snapshot) string {
	if m.radio && m.radioCurrent.ID != 0 && m.width >= 90 && m.radioSelectedHasSubtitle() {
		rightW := 38
		return lipgloss.JoinHorizontal(lipgloss.Top,
			m.radioTrackPanel(m.width-rightW, height, snap),
			m.radioSubtitlePanel(rightW, height))
	}
	return m.radioTrackPanel(m.width, height, snap)
}

func (m *Model) radioTrackPanel(width, height int, snap player.Snapshot) string {
	innerW := width - 2
	if innerW < 1 {
		innerW = 1
	}
	contentH := height - 3
	if contentH < 1 {
		contentH = 1
	}
	title := "随心听 · 随机连续播放"
	lines := make([]string, 0, contentH)
	switch {
	case !m.radio:
		title = "随心听"
		lines = append(lines, m.styles.Hint.Render("  按 enter 随机挑选一部作品"))
		lines = append(lines, "")
		lines = append(lines, m.styles.Muted.Render("  选中音轨后再按 enter 才会开始播放，R 关闭随心听"))
	case m.radioCurrent.ID == 0:
		spinner := spinnerFrames[m.spinner%len(spinnerFrames)]
		lines = append(lines, "  "+m.styles.Muted.Render(spinner+" 正在挑选随机作品…"))
	default:
		work := m.radioCurrent
		title = fmt.Sprintf("随心听 · 随机连续播放 · %d/%d", m.radioIdx, len(m.radioQueue))
		lines = append(lines, m.workHeadLine(work, false, true, innerW))
		lines = append(lines, m.workMetaLine(work, false, innerW))
		detail := ""
		if names := work.VaNames(); len(names) > 0 {
			detail = "声优 " + strings.Join(names, "、")
		}
		if len(work.Tags) > 0 {
			tags := make([]string, 0, len(work.Tags))
			for _, tag := range work.Tags {
				tags = append(tags, tag.Name)
			}
			if detail != "" {
				detail += " · "
			}
			detail += "标签 " + strings.Join(tags, "、")
		}
		if work.HasSubtitle {
			if detail != "" {
				detail += " · "
			}
			detail += "含字幕"
		}
		if detail != "" {
			lines = append(lines, m.styles.Muted.Render(truncate("  "+detail, innerW)))
		}
		lines = append(lines, "")
		lines = append(lines, m.trackCatBarOf(m.radioTrackCounts(), m.radioFilter, innerW))
		view := m.radioTrackView()
		if len(view) == 0 {
			msg := "当前分类没有文件，按 t 切换到其他分类"
			if len(m.radioTracks) == 0 {
				msg = m.spinnerChar() + " 正在加载音轨…"
			}
			lines = append(lines, m.styles.Muted.Render(msg))
		} else {
			limit := contentH - len(lines)
			if limit < 0 {
				limit = 0
			}
			lines = append(lines, m.trackRowsLines(view, m.radioCursor, m.radioOffset, limit, innerW, func(file api.TrackFile) bool {
				return snap.Track.WorkID == work.ID && snap.Track.Path == file.Path && snap.Track.Title == file.Title
			})...)
		}
	}
	for len(lines) < contentH {
		lines = append(lines, "")
	}
	if len(lines) > contentH {
		lines = lines[:contentH]
	}
	return m.panel(title, strings.Join(lines, "\n"), width, height, true)
}

// radioSubtitlePanel 展示随心听选中音轨的字幕预览。
func (m *Model) radioSubtitlePanel(width, height int) string {
	innerW := width - 2
	if innerW < 1 {
		innerW = 1
	}
	rows := height - 3
	if rows < 1 {
		rows = 1
	}
	lines := make([]string, 0, rows)
	switch {
	case m.radioSubtitleLoading:
		lines = append(lines, m.styles.Muted.Render(m.spinnerChar()+" 正在加载字幕…"))
	case m.radioSubtitle == nil || len(m.radioSubtitle.cues) == 0:
		lines = append(lines, m.styles.Muted.Render("该音轨没有可用字幕"))
		lines = append(lines, "")
		lines = append(lines, m.styles.Muted.Render("按 enter 播放该音轨"))
	default:
		cues := m.radioSubtitle.cues
		for i := 0; i < len(cues) && len(lines) < rows; i++ {
			stamp := formatDuration(cues[i].Start)
			lines = append(lines, m.styles.Muted.Render(truncate(fmt.Sprintf("%s  %s", stamp, cues[i].Text), innerW-2)))
		}
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	if len(lines) > rows {
		lines = lines[:rows]
	}
	return m.panel("字幕预览", strings.Join(lines, "\n"), width, height, false)
}

func (m *Model) previewPanel(width, height int, snap player.Snapshot) string {
	innerW := width - 2
	lines := make([]string, 0, height-2)
	work, ok := m.currentWork()
	if !ok {
		return m.panel("预览", m.styles.Muted.Render("选中作品后显示详情"), width, height, false)
	}
	if m.coverOn {
		if m.coverID == work.ID && len(m.coverLines) > 0 {
			lines = append(lines, m.coverLines...)
		} else {
			coverW := 34
			if innerW < coverW {
				coverW = innerW
			}
			for i := 0; i < 12; i++ {
				lines = append(lines, m.styles.Muted.Render(strings.Repeat("·", coverW)))
			}
		}
		lines = append(lines, "")
	}
	title := m.styles.Accent.Bold(true).Render(truncate(work.DisplayTitle(), innerW))
	lines = append(lines, wrapText(title, innerW)...)
	if circle := work.CircleName(); circle != "" {
		lines = append(lines, m.styles.Muted.Render(truncate("社团 "+circle, innerW)))
	}
	lines = append(lines, fmt.Sprintf("%s  %s  %s",
		m.styles.Muted.Render(api.FormatWorkID(work.ID)),
		m.styles.Star.Render(fmt.Sprintf("%.2f★", work.RateAverage)),
		m.styles.Muted.Render(formatCount(work.DLCount)+" 销量"),
	))
	if len(work.Vas) > 0 {
		lines = append(lines, wrapText(m.styles.Muted.Render("声优 "+truncate(strings.Join(work.VaNames(), "、"), innerW*2)), innerW)...)
	}
	if len(work.Tags) > 0 {
		tagText := make([]string, 0, len(work.Tags))
		for _, tag := range work.Tags {
			tagText = append(tagText, tag.DisplayName(m.cfg.Locale))
		}
		lines = append(lines, wrapText(m.styles.Accent.Render(truncate(strings.Join(tagText, " · "), innerW*3)), innerW)...)
	}
	info := fmt.Sprintf("%s  %s", work.Release, formatDuration(work.DurationTime()))
	lines = append(lines, m.styles.Muted.Render(truncate(info, innerW)))
	if work.Progress != nil && *work.Progress != "" {
		lines = append(lines, m.styles.Warning.Render("状态 "+work.Progress.Label()))
	}
	if work.UserRating != nil && *work.UserRating > 0 {
		lines = append(lines, m.styles.Star.Render(fmt.Sprintf("我的评分 %d★", *work.UserRating)))
	}
	lines = append(lines, "", m.styles.Muted.Render("enter 详情 · P 播放 · a 加入列表 · A 想听"))
	for len(lines) < height-3 {
		lines = append(lines, "")
	}
	return m.panel("预览", strings.Join(lines, "\n"), width, height, false)
}

func (m *Model) detailView(height int, snap player.Snapshot) string {
	rightW := 0
	if m.width >= 90 && m.showCoverInDetail {
		rightW = m.detailCoverWidth()
	}
	leftW := m.width - rightW
	trackPanel := m.trackPanel(leftW, height, snap)
	if rightW == 0 {
		return trackPanel
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, trackPanel, m.detailPanel(rightW, height, snap))
}

func (m *Model) trackPanel(width, height int, snap player.Snapshot) string {
	rows := height - 4
	if rows < 1 {
		rows = 1
	}
	title := "音轨 · " + api.FormatWorkID(m.detail.ID)
	if m.detailLoading {
		title = "音轨 · " + m.spinnerChar() + " 加载中"
	}
	lines := make([]string, 0, rows+1)
	lines = append(lines, m.trackCatBar(width-2))
	view := m.trackView()
	if len(view) == 0 {
		msg := "当前分类没有文件，按 t 切换到其他分类"
		if len(m.tracks) == 0 {
			msg = "没有音轨数据"
			if m.loading {
				msg = m.spinnerChar() + " 正在加载音轨…"
			}
		}
		lines = append(lines, m.styles.Muted.Render(msg))
	}
	lines = append(lines, m.trackRowsLines(view, m.trackCursor, m.trackOffset, rows, width-2, func(file api.TrackFile) bool {
		return snap.Track.WorkID == m.detail.ID && snap.Track.Path == file.Path && snap.Track.Title == file.Title
	})...)
	for len(lines) < height-3 {
		lines = append(lines, "")
	}
	if len(lines) > height-3 {
		lines = lines[:height-3]
	}
	return m.panel(title, strings.Join(lines, "\n"), width, height, true)
}

// trackCatBar 渲染分类标签行：当前分类高亮，括号内是该类文件数量。
func (m *Model) trackCatBar(width int) string {
	return m.trackCatBarOf(m.trackCounts(), m.trackFilter, width)
}

// trackCatBarOf 按给定统计与选中分类渲染分类标签行。
func (m *Model) trackCatBarOf(counts [trackCatTotal]int, filter, width int) string {
	parts := make([]string, 0, trackCatTotal+1)
	all := 0
	for i := 0; i < trackCatTotal; i++ {
		all += counts[i]
	}
	labels := make([]string, 0, trackCatTotal+1)
	labels = append(labels, "全部")
	labels = append(labels, trackCatLabels[:]...)
	for i, label := range labels {
		count := all
		if i > 0 {
			count = counts[i-1]
		}
		text := fmt.Sprintf("%s %d", label, count)
		if i-1 == filter {
			parts = append(parts, m.styles.TabActive.Render(text))
		} else {
			parts = append(parts, m.styles.Tab.Render(text))
		}
	}
	bar := strings.Join(parts, "")
	if lipgloss.Width(bar) > width {
		bar = ansi.Truncate(bar, width, "…")
	}
	return bar
}

// trackRowsLines 渲染音轨列表行，current 用于标记正在播放的音轨。
func (m *Model) trackRowsLines(files []api.TrackFile, cursor, offset, limit, contentW int, current func(api.TrackFile) bool) []string {
	if limit <= 0 {
		return nil
	}
	end := offset + limit
	if end > len(files) {
		end = len(files)
	}
	if offset < 0 {
		offset = 0
	}
	lines := make([]string, 0, end-offset)
	for i := offset; i < end; i++ {
		file := files[i]
		selected := i == cursor
		playing := current != nil && current(file)
		marker := " "
		markerStyle := m.styles.Muted
		if playing {
			marker = "▶"
			markerStyle = m.styles.Accent
		}
		dur := formatDuration(secondsToDuration(file.Duration))
		name := file.Title
		if name == "" {
			name = file.Path
		}
		prefix := ""
		if dir := dirOf(file.Path); dir != "" {
			prefix = m.styles.Muted.Render(truncate(dir, 14) + "/")
		}
		kind := trackCatMark(file)
		subTag := ""
		subWidth := 0
		if audioFileKind(file) && file.Subtitle != "" {
			subTag = " " + m.styles.Success.Render("|带字幕")
			subWidth = lipgloss.Width(subTag)
		}
		nameWidth := contentW - 2 - 4 - 2 - 2 - 8 - 2 - subWidth
		if nameWidth < 10 {
			nameWidth = 10
		}
		row := fmt.Sprintf("%s %3d %s %s%s %s",
			markerStyle.Render(marker),
			i+1,
			m.styles.Muted.Render(kind),
			m.styles.Muted.Render(fmt.Sprintf("%7s", dur)),
			prefix,
			truncate(name, nameWidth),
		)
		row += subTag
		if selected {
			row = m.styles.RowSelected.Width(contentW).Render(truncate(row, contentW))
		}
		lines = append(lines, row)
	}
	return lines
}

func (m *Model) detailPanel(width, height int, snap player.Snapshot) string {
	innerW := width - 2
	lines := make([]string, 0, height-2)
	if m.coverOn && m.coverID == m.detail.ID && len(m.coverLines) > 0 {
		lines = append(lines, m.coverLines...)
		lines = append(lines, "")
	}
	work := m.detail
	lines = append(lines, wrapText(m.styles.Accent.Bold(true).Render(work.DisplayTitle()), innerW)...)
	if circle := work.CircleName(); circle != "" {
		lines = append(lines, m.styles.Muted.Render(truncate("社团 "+circle, innerW)))
	}
	lines = append(lines, fmt.Sprintf("%s  %s",
		m.styles.Muted.Render(api.FormatWorkID(work.ID)),
		m.styles.Star.Render(fmt.Sprintf("%.2f★ (%d)", work.RateAverage, work.RateCount)),
	))
	lines = append(lines, m.styles.Muted.Render(truncate(fmt.Sprintf("发售 %s · 时长 %s", work.Release, formatDuration(work.DurationTime())), innerW)))
	lines = append(lines, m.styles.Muted.Render(truncate(fmt.Sprintf("销量 %s · 价格 %d · 评价 %d", formatCount(work.DLCount), work.Price, work.ReviewCount), innerW)))
	if len(work.Vas) > 0 {
		lines = append(lines, wrapText(m.styles.Muted.Render("声优 "+strings.Join(work.VaNames(), "、")), innerW)...)
	}
	if len(work.Tags) > 0 {
		tagText := make([]string, 0, len(work.Tags))
		for _, tag := range work.Tags {
			tagText = append(tagText, tag.DisplayName(m.cfg.Locale))
		}
		lines = append(lines, wrapText(m.styles.Accent.Render(strings.Join(tagText, " · ")), innerW)...)
	}
	var badges []string
	if work.IsAdult() {
		badges = append(badges, m.styles.Badge.Render("18+"))
	}
	if work.HasSubtitle {
		badges = append(badges, m.styles.Success.Render("字幕"))
	}
	if work.Progress != nil && *work.Progress != "" {
		badges = append(badges, m.styles.Warning.Render(work.Progress.Label()))
	}
	if work.UserRating != nil && *work.UserRating > 0 {
		badges = append(badges, m.styles.Star.Render(fmt.Sprintf("%d★", *work.UserRating)))
	}
	if len(badges) > 0 {
		lines = append(lines, strings.Join(badges, " "))
	}
	lines = append(lines, "")
	lines = append(lines, m.styles.Muted.Render("enter 播放 · P 全部 · a 加入列表 · A 想听 · f 评分 · l 状态"))
	lines = append(lines, m.styles.Muted.Render("esc 返回 · ←/→ 5s · [/] 30s · +/- 音量 · </> 倍速"))
	for len(lines) < height-3 {
		lines = append(lines, "")
	}
	if len(lines) > height-3 {
		lines = lines[:height-3]
	}
	return m.panel("作品详情", strings.Join(lines, "\n"), width, height, false)
}

// nowPlayingView 是播放页：左侧封面与曲目信息，右侧同步滚动字幕。
func (m *Model) nowPlayingView(height int, snap player.Snapshot) string {
	if m.width >= 90 {
		leftW := 48
		return lipgloss.JoinHorizontal(lipgloss.Top,
			m.nowPlayingCoverPanel(leftW, height, snap),
			m.nowPlayingLyricPanel(m.width-leftW, height, snap))
	}
	return m.nowPlayingStackedPanel(m.width, height, snap)
}

func (m *Model) nowPlayingCoverPanel(width, height int, snap player.Snapshot) string {
	innerW := width - 2
	lines := make([]string, 0, height-2)
	npWork := m.npWork(snap)
	if m.coverOn {
		if m.npCoverID == npWork && len(m.npCoverLines) > 0 {
			for _, line := range m.npCoverLines {
				lines = append(lines, ansi.Truncate(line, innerW, "…"))
			}
		} else {
			coverW := innerW
			if coverW > 42 {
				coverW = 42
			}
			for i := 0; i < 12; i++ {
				lines = append(lines, m.styles.Muted.Render(strings.Repeat("·", coverW)))
			}
			lines = append(lines, m.styles.Muted.Render("封面加载中…"))
		}
	}
	lines = append(lines, "")
	title := m.npTitle
	if title == "" {
		title = snap.Track.Title
	}
	if title == "" {
		title = snap.Track.Path
	}
	lines = append(lines, wrapText(m.styles.Accent.Bold(true).Render(title), innerW)...)
	label := m.playLabel
	if label == "" {
		label = api.FormatWorkID(snap.Track.WorkID)
	}
	lines = append(lines, m.styles.Muted.Render(truncate(label, innerW)))
	state := "▶ 播放中"
	buffering := m.buffering(snap)
	switch {
	case buffering:
		state = m.bufferLabel(snap)
	case snap.State == player.StatePaused:
		state = "⏸ 已暂停"
	case snap.State == player.StateIdle:
		state = "■ 已停止"
	}
	lines = append(lines, m.styles.Success.Render(state))
	if buffering {
		lines = append(lines, m.styles.Muted.Render("正在下载音频，请稍候…"))
	}
	if m.subtitle != nil && len(m.subtitle.cues) > 0 {
		lines = append(lines, m.styles.Muted.Render("字幕已载入 · "+fmt.Sprintf("%d 条", len(m.subtitle.cues))))
	}
	if m.radio {
		lines = append(lines, m.styles.Warning.Render("随心听 · 播完自动接续下一部"))
	}
	if avail := height - 2 - len(lines); avail >= 2 && len(m.npNeighbors) > 0 {
		lines = append(lines, m.styles.PanelTitle.Render("相似推荐 · j/k · enter"))
		avail--
		if avail > 6 {
			avail = 6
		}
		start := 0
		if m.npNeighborCursor >= avail {
			start = m.npNeighborCursor - avail + 1
		}
		end := start + avail
		if end > len(m.npNeighbors) {
			end = len(m.npNeighbors)
		}
		for i := start; i < end; i++ {
			work := m.npNeighbors[i]
			row := " " + api.FormatWorkID(work.ID) + "  " + truncate(work.DisplayTitle(), innerW-14)
			if i == m.npNeighborCursor {
				row = m.styles.RowSelected.Width(innerW).Render(truncate(row, innerW))
			}
			lines = append(lines, row)
		}
	}
	for len(lines) < height-2 {
		lines = append(lines, "")
	}
	if len(lines) > height-2 {
		lines = lines[:height-2]
	}
	return m.panel("正在播放", strings.Join(lines, "\n"), width, height, false)
}

func (m *Model) nowPlayingLyricPanel(width, height int, snap player.Snapshot) string {
	rows := height - 3
	if rows < 1 {
		rows = 1
	}
	lines := make([]string, 0, rows)
	if m.subtitle == nil || len(m.subtitle.cues) == 0 {
		lines = append(lines, m.styles.Muted.Render("该音轨没有字幕文件"))
		lines = append(lines, "")
		lines = append(lines, m.styles.Muted.Render("space 暂停 · n/p 切歌 · ←/→ 5s"))
		lines = append(lines, m.styles.Muted.Render("[/] 30s · ↑/↓ 音量 · esc 返回"))
	} else {
		lines = append(lines, m.subtitleCueLines(rows, width-2, snap.Position)...)
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	if len(lines) > rows {
		lines = lines[:rows]
	}
	return m.panel("字幕 · esc 返回", strings.Join(lines, "\n"), width, height, true)
}

// subtitleCueLines 以当前时间为中心滚动显示字幕，当前句放大突出。
func (m *Model) subtitleCueLines(rows, width int, pos time.Duration) []string {
	if rows <= 0 {
		return nil
	}
	cues := m.subtitle.cues
	current := m.subtitle.IndexAt(pos)
	anchor := current
	if anchor < 0 {
		anchor = m.subtitleNextIndex(pos)
	}
	if anchor < 0 {
		anchor = len(cues) - 1
	}
	// 当前句渲染为加宽加粗的高亮横幅，只在上方预留一行空白抬高视线；
	// 下方不留白，避免滚动时后续字幕行整体上下跳动。
	banner := current >= 0 && rows >= 4
	budget := rows
	if banner {
		budget = rows - 1
	}
	start := anchor - budget/2
	if start < 0 {
		start = 0
	}
	end := start + budget
	if end > len(cues) {
		end = len(cues)
		start = end - budget
		if start < 0 {
			start = 0
		}
	}
	lines := make([]string, 0, rows)
	for i := start; i < end; i++ {
		if i == current {
			if banner {
				lines = append(lines, "")
			}
			lines = append(lines, m.nowCueBanner(cues[i].Text, width))
			continue
		}
		text := truncate(cues[i].Text, width-8)
		stamp := formatDuration(cues[i].Start)
		lines = append(lines, m.styles.Muted.Render("  "+stamp+"  "+text))
	}
	return lines
}

// nowCueBanner 把正在播放的字幕渲染成整行铺底的加粗横幅：
// 字符间距拉开到约 1.5 倍宽，配合高亮底色，明显区别于普通字幕行。
func (m *Model) nowCueBanner(text string, width int) string {
	if width < 6 {
		return m.styles.Accent.Bold(true).Render(ansi.Truncate("♪ "+text, width, "…"))
	}
	inner := width - 2
	label := "♪ " + text
	if spaced := "♪ " + spreadCueText(text); lipgloss.Width(spaced) <= inner {
		label = spaced
	}
	label = ansi.Truncate(label, inner, "…")
	return lipgloss.NewStyle().
		Foreground(m.styles.Theme.Accent).
		Background(m.styles.Theme.SelectBg).
		Bold(true).
		Padding(0, 1).
		Width(width).
		Render(label)
}

// spreadCueText 每隔一个字符插入空格，把字幕横向拉伸到约 1.5 倍宽，
// 在终端字号无法真正放大的前提下营造「字号更大」的观感。
func spreadCueText(text string) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) < 2 {
		return string(runes)
	}
	var b strings.Builder
	b.Grow(len(runes) * 2)
	for i, r := range runes {
		if i > 0 && i%2 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (m *Model) subtitleNextIndex(pos time.Duration) int {
	if m.subtitle == nil {
		return -1
	}
	for i, cue := range m.subtitle.cues {
		if cue.Start > pos {
			return i
		}
	}
	return -1
}

// nowPlayingStackedPanel 在窄终端下把封面与字幕合并为单栏。
func (m *Model) nowPlayingStackedPanel(width, height int, snap player.Snapshot) string {
	innerW := width - 2
	rows := height - 3
	if rows < 3 {
		rows = 3
	}
	lines := make([]string, 0, rows)
	if m.coverOn && m.npCoverID == m.npWork(snap) && len(m.npCoverLines) > 0 {
		coverRows := rows / 3
		if coverRows < 4 {
			coverRows = 4
		}
		for i := 0; i < coverRows && i < len(m.npCoverLines); i++ {
			lines = append(lines, ansi.Truncate(m.npCoverLines[i], innerW, "…"))
		}
	}
	title := m.npTitle
	if title == "" {
		title = snap.Track.Title
	}
	if title == "" {
		title = snap.Track.Path
	}
	lines = append(lines, wrapText(m.styles.Accent.Bold(true).Render(title), innerW)...)
	remaining := rows - len(lines)
	if m.subtitle == nil || len(m.subtitle.cues) == 0 {
		lines = append(lines, m.styles.Muted.Render("该音轨没有字幕文件"))
	} else {
		lines = append(lines, m.subtitleCueLines(remaining, innerW, snap.Position)...)
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	if len(lines) > rows {
		lines = lines[:rows]
	}
	return m.panel("正在播放 · esc 返回", strings.Join(lines, "\n"), width, height, true)
}

func (m *Model) playlistsView(height int) string {
	rows := height - 3
	if rows < 1 {
		rows = 1
	}
	lines := make([]string, 0, rows)
	if len(m.playlists) == 0 {
		msg := "还没有播放列表，按 c 创建"
		if m.loading {
			msg = m.spinnerChar() + " 正在加载…"
		}
		lines = append(lines, m.styles.Muted.Render(msg))
	}
	for i, playlist := range m.playlists {
		selected := i == m.playlistCursor
		row := fmt.Sprintf(" %s  %s  %s",
			m.styles.Accent.Render(truncate(playlist.Name, 28)),
			m.styles.Muted.Render(fmt.Sprintf("%d 部", playlist.WorksCount)),
			m.styles.Muted.Render(playlist.PrivacyLabel()),
		)
		if selected {
			row = m.styles.RowSelected.Width(m.width - 2).Render(truncate(row, m.width-2))
		}
		lines = append(lines, row)
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	return m.panel("播放列表 · enter 打开 · c 新建 · e 重命名 · d 删除", strings.Join(lines, "\n"), m.width, height, true)
}

func (m *Model) settingsView(height int) string {
	rows := m.settingsRows()
	m.clampSettings(len(rows))
	entries := m.settingsDisplay(rows)
	visible := m.settingsVisibleRows()
	lines := make([]string, 0, visible+6)
	if m.setupRequired {
		lines = append(lines, m.styles.Warning.Render(" "+truncate(m.setupNotice(), m.width-2)))
		lines = append(lines, m.styles.Muted.Render(" 连通检测通过后会自动加载内容"))
		lines = append(lines, "")
	}
	// 非法代理只暂时禁用、不销毁原值，这里常驻提示，避免用户以为配置被清空了。
	if warning := m.cfg.ProxyWarning(); warning != "" {
		lines = append(lines, m.styles.Warning.Render(" "+truncate(warning, m.width-2)))
		lines = append(lines, "")
	}
	// 系统代理探测到却连不通时，常驻提示原因，并引导用户手动填写代理。
	if m.proxyNotice != "" {
		lines = append(lines, m.styles.Warning.Render(" "+truncate(m.proxyNotice, m.width-2)))
		lines = append(lines, "")
	}
	end := m.settingOffset + visible
	if end > len(entries) {
		end = len(entries)
	}
	for i := m.settingOffset; i < end; i++ {
		entry := entries[i]
		if entry.row < 0 {
			mark := "▾"
			if m.collapsed[entry.header] {
				mark = "▸"
			}
			lines = append(lines, " "+m.styles.PanelTitle.Render(mark+" "+entry.header))
			continue
		}
		row := rows[entry.row]
		selected := entry.row == m.settingCursor
		marker := " "
		markerStyle := m.styles.Muted
		if selected {
			marker = "›"
			markerStyle = m.styles.Accent
		}
		value := row.value
		if strings.TrimSpace(value) == "" {
			value = "—"
		}
		valueStyle := m.styles.Accent
		if row.action == "" {
			valueStyle = m.styles.Muted
		}
		line := fmt.Sprintf("%s %s %s",
			markerStyle.Render(marker),
			m.styles.Muted.Render(fmt.Sprintf("  %-10s", row.label)),
			valueStyle.Render(value),
		)
		if selected {
			plain := fmt.Sprintf(" %s   %-10s %s", marker, row.label, value)
			line = m.styles.RowSelected.Width(m.width - 2).Render(truncate(plain, m.width-2))
		}
		lines = append(lines, line)
	}
	lines = append(lines, "")
	hint := " j/k 选择 · enter 修改 · z 折叠分组 · Z 展开全部 · t 测试连通 · c 清理缓存 · g/G 首尾"
	onTheme := m.settingCursor >= 0 && m.settingCursor < len(rows) && rows[m.settingCursor].label == "主题"
	if onTheme {
		hint = " ←/→ 切换配色 · j/k 选择 · enter 修改 · z 折叠分组 · Z 展开全部 · t 测试连通"
		lines = append(lines, m.themeSwatch())
	}
	lines = append(lines, m.styles.Muted.Render(hint))
	lines = append(lines, m.styles.Muted.Render(" : 命令面板 · :version · :update · :uninstall · ? 帮助"))
	return m.panel("设置", strings.Join(lines, "\n"), m.width, height, true)
}

// themeSwatch 渲染当前主题的调色板预览，方便在设置页直观挑选配色。
func (m *Model) themeSwatch() string {
	t := m.styles.Theme
	block := strings.Repeat("██", 2)
	swatches := []lipgloss.Color{
		t.Accent, t.AccentDim, t.Success, t.Warning, t.Danger, t.Muted, t.SelectBg,
	}
	parts := make([]string, 0, len(swatches))
	for _, color := range swatches {
		parts = append(parts, lipgloss.NewStyle().Foreground(color).Render(block))
	}
	return " " + strings.Join(parts, " ") + "  " + m.styles.Muted.Render(ThemeLabel(t.Name))
}

func (m *Model) loginView(height int) string {
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString("  用户名\n")
	if m.loginFocus == 0 {
		b.WriteString("  " + m.loginName.View() + "\n")
	} else {
		b.WriteString("  " + m.styles.Muted.Render(m.loginName.Value()) + "\n")
	}
	b.WriteString("\n  密码\n")
	if m.loginFocus == 1 {
		b.WriteString("  " + m.loginPass.View() + "\n")
	} else {
		b.WriteString("  " + m.styles.Muted.Render(strings.Repeat("•", len(m.loginPass.Value()))) + "\n")
	}
	if m.registering {
		b.WriteString("\n  确认密码\n")
		if m.loginFocus == 2 {
			b.WriteString("  " + m.loginPass2.View() + "\n")
		} else {
			b.WriteString("  " + m.styles.Muted.Render(strings.Repeat("•", len(m.loginPass2.Value()))) + "\n")
		}
	}
	if m.registering {
		b.WriteString("\n  ↑/↓ 切换字段 · tab 切标签 · enter 注册并登录 · ctrl+r 返回登录 · esc 返回\n")
	} else {
		b.WriteString("\n  ↑/↓ 切换字段 · tab 切标签 · enter 登录 · ctrl+r 注册新账户 · esc 返回\n")
	}
	if m.loginHint != "" {
		b.WriteString("  " + m.styles.Warning.Render(m.loginHint) + "\n")
	}
	if m.registering {
		if !m.regChecked {
			b.WriteString("  " + m.styles.Muted.Render("正在确认服务端是否开放注册…") + "\n")
		} else if m.regOpen {
			b.WriteString("  " + m.styles.Success.Render("服务端已开放注册，注册成功后自动登录") + "\n")
		} else {
			b.WriteString("  " + m.styles.Danger.Render("服务端未开放注册") + "\n")
		}
	} else if m.cfg.IsGuest() {
		b.WriteString("  当前为访客模式：用户名 guest、密码留空即可直接登录\n")
	} else {
		b.WriteString("  当前账户 " + m.cfg.AccountName() + "：密码不会被保存，登录后仅记住用户名与 token\n")
	}
	b.WriteString("  登录后可使用音轨播放、评分、收藏、收听状态等功能\n")
	switch {
	case m.user.LoggedIn && m.cfg.IsGuest():
		b.WriteString("\n  " + m.styles.Success.Render("当前已以访客 guest 登录") + "\n")
	case m.user.LoggedIn:
		name := m.user.Name
		if name == "" {
			name = m.cfg.AccountName()
		}
		b.WriteString("\n  " + m.styles.Success.Render("当前已登录："+name) + "\n")
	}
	return m.panel("账户 · asmr.one", b.String(), m.width, height, true)
}

func (m *Model) pickerPanel(height int) string {
	rows := m.pickerRows()
	if rows > height-3 {
		rows = height - 3
	}
	if rows < 1 {
		rows = 1
	}
	lines := make([]string, 0, rows)
	if len(m.playlists) == 0 {
		lines = append(lines, m.styles.Muted.Render("暂无播放列表，按 c 新建并收藏"))
	}
	cursor := m.pickCursor
	if cursor >= len(m.playlists) {
		cursor = len(m.playlists) - 1
	}
	end := m.pickOffset + rows
	if end > len(m.playlists) {
		end = len(m.playlists)
	}
	for i := m.pickOffset; i < end; i++ {
		playlist := m.playlists[i]
		mark := " "
		if m.pickMembers[playlist.ID] {
			mark = m.styles.Success.Render("✓")
		}
		row := fmt.Sprintf(" %s %s  %s", mark, truncate(playlist.Name, 28), m.styles.Muted.Render(fmt.Sprintf("%d 部", playlist.WorksCount)))
		if i == cursor {
			row = m.styles.RowSelected.Width(m.width - 2).Render(truncate(row, m.width-2))
		}
		lines = append(lines, row)
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	title := "加入播放列表"
	if m.pickTarget.ID != 0 {
		title = "加入播放列表 · " + api.FormatWorkID(m.pickTarget.ID)
	}
	return m.panel(title+" · enter 确认 · c 新建 · esc 取消", strings.Join(lines, "\n"), m.width, height, true)
}

func (m *Model) helpPanel(width, height int) string {
	sections := [][2]string{
		{"当前页面", m.modeHints() + " · " + m.pageName()},
		{"导航", "1 浏览  2 最近  3 热门  4 随心听  5 分类  6 播放列表  7 收藏  8 设置  9 账户  tab 循环切标签  ←/→ 翻页  / 搜索  F 筛选  J 定位  : 命令"},
		{"随心听", "4 打开随心听页  enter 随机挑选作品  j/k 选音轨  enter 播放选中  N 换一部  t/T 分类  a 加入默认播放列表  A 标记想听  R 开启/关闭"},
		{"列表", "j/k 或 ↑/↓ 上下  ctrl+d/u 翻页  g/G 首尾  enter 详情  P 播放  v 播放页  a 加入默认播放列表  A 标记想听  ctrl+a 选择其他列表  f 评分  l 收听状态  D 删除评分"},
		{"最近播放", "2 打开最近播放页（本地记录，未登录可用）  d 移出选中作品  D 清空全部记录  （两者均输入 yes 确认，播放断点保留）  :recent clear 同效清空"},
		{"排序", "s 切换排序（收藏与播放列表固定按加入时间倒序）  S 切换升降序  ←/→ 或 ctrl+←/→ 翻页"},
		{"详情", "j/k 或 ↑/↓ 音轨  t/T 切换分类（全部/音频/字幕/图片/文档）  enter 播放  P 全部播放  a 加入默认播放列表  A 标记想听  ctrl+a 选择其他列表  c 封面  esc 返回"},
		{"播放页", "任意页面按 v 或点击底栏播放信息进入  封面 + 同步字幕（有字幕文件时）  j/k 相似推荐  enter 打开  space 播放/暂停  n/p 切歌  a 加入默认播放列表  A 标记想听  tab 关页并切标签  esc 返回原页面"},
		{"播放", "space 播放/暂停  n/p 上/下一首  ←/→ 5秒  [/] 30秒  ↑/↓ 音量  m 静音  </> 倍速"},
		{"鼠标", "滚轮滚动列表 点击选中条目 点击顶部标签切页 点击底栏播放信息回播放页 点击进度条跳转"},
		{"命令", "np | sort rating | goto RJ012345 | vol 60 | speed 1.5 | filter 关键词 | theme dark | cache 1GB | cache clear"},
		{"命令2", "tag 12 | circle 社团ID | va 声优ID | popular | recent | recent clear（清空最近播放，需 yes 确认） | neighbors RJ012345 | vote 标签ID up|down | sleep 30"},
		{"分类", "5 打开分类页  1/2/3 或 ←/→ 切换标签/社团/声优  F 过滤  enter 查看作品  esc 先清筛选再退出"},
		{"命令3", "mirror asmr-one | proxy http://127.0.0.1:7890 | proxy detect（自动读取系统代理） | proxy off | stats | login | logout | radio | radio off"},
		{"命令4", "version | update check | update | uninstall（需 yes 确认，yes --all 一并删除数据）"},
		{"播放列表", "enter 打开  c 新建  e 重命名  d 删除  L 点赞  R 刷新  x 移出作品  a 把作品加入其他列表"},
		{"配色", "设置页主题行 ←/→ 即时预览  也可 :theme " + strings.Join(ThemeNames(), " / ")},
		{"说明", "搜索支持 $tag:xxx$ $va:xxx$ $circle:xxx$ $rate:4-5$ $price:0-1000$ 等命名空间语法"},
		{"关于", "asmroner v" + selfupdate.Version + " · asmr.one 命令行浏览播放器 · esc/? 关闭帮助"},
	}
	lines := make([]string, 0, len(sections)+4)
	for _, section := range sections {
		lines = append(lines, " "+m.styles.PanelTitle.Render(section[0]))
		lines = append(lines, wrapText("   "+section[1], width-2)...)
		lines = append(lines, "")
	}
	return m.panel("帮助 · ? / esc 关闭", strings.Join(lines, "\n"), width, height, true)
}

// pageName 返回当前页面的中文名称，用于帮助面板定位上下文。
func (m *Model) pageName() string {
	if m.nowPlaying {
		return "播放页"
	}
	if m.picking {
		return "选择播放列表"
	}
	switch m.mode {
	case modeDetail:
		return "作品详情"
	case modePlaylists:
		return "播放列表"
	case modePlaylistWorks:
		return "列表内作品"
	case modePopular:
		return "热门推荐"
	case modeRecent:
		return "最近播放"
	case modeRadio:
		return "随心听"
	case modeTaxonomy:
		return "分类检索"
	case modeSettings:
		return "设置"
	case modeLogin:
		return "账户登录"
	case modeReviews:
		return "收藏"
	}
	return "浏览"
}

func (m *Model) viewPlayerLine(snap player.Snapshot) string {
	var left string
	if !m.hasPlayback(snap) {
		left = m.styles.Muted.Render("♪ 未在播放")
	} else {
		state := "▶"
		if snap.State == player.StatePaused {
			state = "⏸"
		}
		if m.buffering(snap) {
			state = spinnerFrames[m.spinner%len(spinnerFrames)]
			if snap.Buffered > 0 {
				state += fmt.Sprintf(" %d%%", int(snap.Buffered*100))
			}
		}
		title := m.npTitle
		if title == "" {
			title = snap.Track.Title
		}
		if title == "" {
			title = snap.Track.Path
		}
		label := m.playLabel
		if label == "" {
			label = api.FormatWorkID(snap.Track.WorkID)
		}
		left = fmt.Sprintf("%s %s  %s",
			m.styles.Accent.Render(state),
			m.styles.Accent.Render(truncate(title, m.width/2)),
			m.styles.Muted.Render(truncate(label, m.width/3)),
		)
		// 播放页本身不需要这个提示，其余页面用它说明「点这里 / 按 v 能回到播放页」。
		if !m.nowPlaying {
			left += "  " + m.styles.Hint.Render("v 播放页")
		}
	}
	right := fmt.Sprintf("%s / %s  %s  %s",
		m.styles.Accent.Render(formatDuration(snap.Position)),
		m.styles.Muted.Render(formatDuration(snap.Duration)),
		m.styles.Muted.Render(fmt.Sprintf("音量 %.0f%%", snap.Volume*100)),
		m.styles.Muted.Render(fmt.Sprintf("%.1fx", snap.Speed)),
	)
	if snap.Muted {
		right = strings.Replace(right, fmt.Sprintf("音量 %.0f%%", snap.Volume*100), "静音", 1)
	}
	if m.repeat != repeatOff || m.shuffle {
		var flags []string
		if m.repeat != repeatOff {
			flags = append(flags, "循环")
		}
		if m.shuffle {
			flags = append(flags, "随机")
		}
		right = right + "  " + m.styles.Warning.Render(strings.Join(flags, "·"))
	}
	if !m.sleepAt.IsZero() {
		remaining := time.Until(m.sleepAt)
		if remaining < 0 {
			remaining = 0
		}
		right = right + "  " + m.styles.Warning.Render("睡眠 "+formatDuration(remaining))
	}
	return m.barLine(left, right, m.styles.Footer)
}

func (m *Model) viewProgressLine(snap player.Snapshot) string {
	width := m.width - 2
	if width < 12 {
		width = 12
	}
	bar := m.progressBar(width)
	return lipgloss.NewStyle().Padding(0, 1).Width(m.width).Render(bar)
}

// viewNotices 渲染右下角通知队列：按时间堆叠，最多三行，右对齐贴近底栏。
func (m *Model) viewNotices() []string {
	if len(m.notices) == 0 {
		return nil
	}
	lines := make([]string, 0, len(m.notices))
	for _, n := range m.notices {
		style := m.styles.Success
		icon := "✓ "
		if n.kind == noticeWarn {
			style = m.styles.Warning
			icon = "! "
		}
		text := truncate(icon+n.text, m.width-6)
		rendered := style.Render(text)
		gap := m.width - 2 - lipgloss.Width(rendered)
		if gap < 0 {
			gap = 0
		}
		lines = append(lines, " "+strings.Repeat(" ", gap)+rendered+" ")
	}
	return lines
}

func (m *Model) viewHintLine(snap player.Snapshot) string {
	if m.filtering {
		suffix := "  enter 保留 · esc 清除"
		if m.filter != "" {
			suffix = fmt.Sprintf("  %d 项匹配 · enter 保留 · esc 清除", len(m.works))
		}
		return " " + m.styles.Accent.Render(m.filterInput.View()) + m.styles.Muted.Render(suffix)
	}
	if m.searching {
		return " " + m.styles.Accent.Render(m.searchInput.View()) + m.styles.Muted.Render("  enter 搜索 · esc 取消")
	}
	if m.commanding {
		return " " + m.styles.Accent.Render(m.commandInput.View()) + m.styles.Muted.Render("  enter 执行 · esc 取消")
	}
	if m.prompting {
		suffix := "  enter 确认 · esc 取消"
		if promptConfirmActions[m.promptAction] {
			// 破坏性操作必须显式输入 yes，提示里直接写明，避免用户直接回车。
			suffix = "  输入 yes 后 enter 确认 · esc 取消"
		}
		return " " + m.styles.Accent.Render(m.promptInput.View()) + m.styles.Muted.Render(suffix)
	}
	if m.lastErr != "" {
		return " " + m.styles.Error.Render(truncate(m.lastErr, m.width-2))
	}
	if m.nowPlaying {
		return " " + m.styles.Hint.Render(truncate("space 暂停 · n/p 切歌 · ←/→ 5s · ↑/↓ 音量 · esc 返回 · tab 切标签", m.width-2))
	}
	hints := m.modeHints()
	// 有在播放的内容时，把回播放页的入口放到提示最前面，窄终端截断后也不会被吃掉。
	if m.hasPlayback(snap) && !strings.Contains(hints, "v 播放页") {
		hints = "v 播放页 · " + hints
	}
	return " " + m.styles.Hint.Render(truncate(hints, m.width-2))
}

// modeHints 按当前页面返回对应的快捷键提示，避免跨页语义混淆。
func (m *Model) modeHints() string {
	switch m.mode {
	case modeDetail:
		return "j/k 或 ↑/↓ 音轨 · t/T 切换分类 · ←/→ 翻页 · enter 播放 · P 全部 · a 加入列表 · A 想听 · c 封面 · esc 返回 · ? 帮助"
	case modePlaylists:
		return "j/k 或 ↑/↓ 移动 · enter 打开 · c 新建 · e 重命名 · d 删除 · ? 帮助"
	case modeSettings:
		return "j/k 或 ↑/↓ 选择 · enter 修改 · t 测试连通 · c 清理缓存 · tab 切标签"
	case modeLogin:
		return "↑↓ 切换字段 · enter 登录 · ctrl+r 注册 · tab 切标签 · esc 返回"
	case modeTaxonomy:
		if m.taxFiltering {
			suffix := "  enter 保留 · esc 取消"
			if m.taxFilter != "" {
				suffix = fmt.Sprintf("  %d 项匹配 · enter 保留 · esc 取消", len(m.taxItems()))
			}
			return "过滤 " + m.taxFilterInput.Value() + suffix
		}
		if m.taxFilter != "" {
			return fmt.Sprintf("筛选「%s」%d/%d 项 · j/k 或 ↑/↓ 移动 · enter 查看 · F 修改 · esc 清除 · 1/2/3 或 ←/→ 切组", m.taxFilter, len(m.taxItems()), m.taxRawCount())
		}
		return "j/k 或 ↑/↓ 移动 · 1/2/3 或 ←/→ 切换分组 · F 过滤 · enter 查看 · tab 切标签 · esc 返回"
	case modeRecent:
		return "j/k 或 ↑/↓ 移动 · enter 详情 · P 播放 · d 移出本条 · D 清空全部 · a 加入列表 · A 想听 · esc 返回 · ? 帮助"
	case modeRadio:
		if m.radio {
			return "j/k 选音轨 · enter 播放选中 · N 换一部 · t/T 分类 · a 加入列表 · A 想听 · R 停止 · tab 切标签 · esc 返回"
		}
		return "enter 随机挑选作品 · tab 切标签 · esc 返回 · ? 帮助"
	}
	hints := "j/k 或 ↑/↓ 移动 · tab 切标签 · ←/→ 翻页 · enter 详情 · P 播放 · v 播放页 · a 加入列表 · A 想听 · / 搜索 · F 筛选 · ? 帮助"
	if m.filter != "" {
		hints = fmt.Sprintf("筛选「%s」%d 项 · F 修改 · esc 清除 · enter 详情 · ? 帮助", m.filter, len(m.works))
	}
	return hints
}

func wrapText(text string, width int) []string {
	if width <= 0 {
		return []string{text}
	}
	if lipgloss.Width(text) <= width {
		return []string{text}
	}
	runes := []rune(text)
	var lines []string
	var current []rune
	count := 0
	for _, r := range runes {
		widthRune := 1
		if r > 0x1100 {
			widthRune = 2
		}
		if count+widthRune > width {
			lines = append(lines, string(current))
			current = nil
			count = 0
		}
		current = append(current, r)
		count += widthRune
	}
	if len(current) > 0 {
		lines = append(lines, string(current))
	}
	return lines
}

func dirOf(path string) string {
	idx := strings.LastIndex(path, "/")
	if idx < 0 {
		return ""
	}
	return path[:idx]
}

func secondsToDuration(seconds float64) time.Duration {
	return time.Duration(seconds * float64(time.Second))
}

func configPath() string { return config.ConfigPath() }

func dbPath() string { return config.DBPath() }
