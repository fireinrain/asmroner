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
	bodyHeight := m.height - 4
	if bodyHeight < 3 {
		bodyHeight = 3
	}
	parts := []string{
		m.viewHeader(snap),
		m.viewBody(bodyHeight, snap),
		m.viewPlayerLine(snap),
		m.viewProgressLine(snap),
		m.viewHintLine(),
	}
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

func (m *Model) viewHeader(snap player.Snapshot) string {
	title := lipgloss.NewStyle().Bold(true).Foreground(m.styles.Theme.Accent).Render("♪ asmroner")
	tabs := []struct {
		label string
		mode  mode
	}{
		{"浏览", modeBrowse},
		{"播放列表", modePlaylists},
		{"收藏", modeReviews},
		{"设置", modeSettings},
		{"账户", modeLogin},
	}
	active := m.mode
	if active == modeDetail {
		active = m.prevMode
	}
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
	if m.client.HasToken() {
		name := m.user.Name
		if name == "" {
			name = m.cfg.UserName
		}
		if name == "" {
			name = "已登录"
		}
		parts = append(parts, m.styles.Success.Render("● "+name))
	} else {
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
	if m.width >= 100 && m.coverOn {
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
	return title
}

func (m *Model) listPanel(width, height int) string {
	rows := height - 3
	if rows < 1 {
		rows = 1
	}
	lines := make([]string, 0, rows)
	if len(m.works) == 0 {
		msg := "暂无内容"
		if m.loading {
			msg = m.spinnerChar() + " 正在加载…"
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
		lines = append(lines, m.renderWorkRow(work, i == m.cursor, playing, width-2))
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	return m.panel(m.listTitleText(), strings.Join(lines, "\n"), width, height, true)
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
	lines = append(lines, "", m.styles.Muted.Render("enter 详情 · P 播放 · a 收藏"))
	for len(lines) < height-3 {
		lines = append(lines, "")
	}
	return m.panel("预览", strings.Join(lines, "\n"), width, height, false)
}

func (m *Model) detailView(height int, snap player.Snapshot) string {
	rightW := 0
	if m.width >= 100 && m.showCoverInDetail {
		rightW = 46
	}
	leftW := m.width - rightW
	trackPanel := m.trackPanel(leftW, height, snap)
	if rightW == 0 {
		return trackPanel
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, trackPanel, m.detailPanel(rightW, height, snap))
}

func (m *Model) trackPanel(width, height int, snap player.Snapshot) string {
	rows := height - 3
	if rows < 1 {
		rows = 1
	}
	title := "音轨 · " + api.FormatWorkID(m.detail.ID)
	if m.detailLoading {
		title = "音轨 · " + m.spinnerChar() + " 加载中"
	}
	lines := make([]string, 0, rows)
	if len(m.tracks) == 0 {
		msg := "没有音轨数据"
		if m.loading {
			msg = m.spinnerChar() + " 正在加载音轨…"
		}
		lines = append(lines, m.styles.Muted.Render(msg))
	}
	end := m.trackOffset + rows
	if end > len(m.tracks) {
		end = len(m.tracks)
	}
	for i := m.trackOffset; i < end; i++ {
		file := m.tracks[i]
		selected := i == m.trackCursor
		current := snap.Track.WorkID == m.detail.ID && snap.Track.Path == file.Path && snap.Track.Title == file.Title
		marker := " "
		markerStyle := m.styles.Muted
		if current {
			marker = "▶"
			markerStyle = m.styles.Accent
		}
		dur := formatDuration(secondsToDuration(file.Duration))
		name := file.Title
		if name == "" {
			name = file.Path
		}
		prefix := ""
		if dir := dirOf(file.Path); dir != "" && len(m.tracks) > 0 {
			prefix = m.styles.Muted.Render(truncate(dir, 18) + "/")
		}
		nameWidth := width - 2 - 4 - 8 - 2
		if nameWidth < 10 {
			nameWidth = 10
		}
		row := fmt.Sprintf("%s %3d %s %s%s",
			markerStyle.Render(marker),
			i+1,
			m.styles.Muted.Render(fmt.Sprintf("%7s", dur)),
			prefix,
			truncate(name, nameWidth),
		)
		if selected {
			row = m.styles.RowSelected.Width(width - 2).Render(truncate(row, width-2))
		}
		lines = append(lines, row)
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	return m.panel(title, strings.Join(lines, "\n"), width, height, true)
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
	lines = append(lines, m.styles.Muted.Render("enter 播放 · P 全部 · f 评分 · l 状态 · a 收藏"))
	lines = append(lines, m.styles.Muted.Render("esc 返回 · ←/→ 5s · [/] 30s · +/- 音量 · </> 倍速"))
	for len(lines) < height-3 {
		lines = append(lines, "")
	}
	if len(lines) > height-3 {
		lines = lines[:height-3]
	}
	return m.panel("作品详情", strings.Join(lines, "\n"), width, height, false)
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
	user := "未登录"
	if m.client.HasToken() {
		user = m.user.Name
		if user == "" {
			user = m.cfg.UserName
		}
	}
	cache := fmt.Sprintf("%.1f MB", float64(m.cacheBytes)/1024/1024)
	cacheLimit := "不限制"
	if m.player.CacheLimit() > 0 {
		cacheLimit = config.FormatSize(m.player.CacheLimit())
	}
	proxy := m.cfg.Proxy
	if proxy == "" {
		proxy = "未设置"
	}
	items := [][2]string{
		{"镜像站点", m.cfg.MirrorLabel()},
		{"API 地址", m.cfg.BaseURL()},
		{"代理", proxy},
		{"当前用户", user},
		{"主题", m.cfg.Theme},
		{"默认音量", fmt.Sprintf("%.0f%%", m.player.Volume()*100)},
		{"播放倍速", fmt.Sprintf("%.1fx", m.player.Speed())},
		{"循环模式", m.repeatLabel()},
		{"随机播放", map[bool]string{true: "开启", false: "关闭"}[m.shuffle]},
		{"封面显示", map[bool]string{true: "开启", false: "关闭"}[m.coverOn]},
		{"音频缓存", cache},
		{"缓存上限", cacheLimit},
		{"数据目录", config.HomeDir()},
		{"配置文件", configPath()},
		{"数据库", dbPath()},
		{"版本", "v" + selfupdate.Version},
	}
	lines := make([]string, 0, len(items)+8)
	for _, item := range items {
		lines = append(lines, fmt.Sprintf(" %s %s",
			m.styles.Muted.Render(fmt.Sprintf("%-10s", item[0])),
			m.styles.Accent.Render(item[1]),
		))
	}
	lines = append(lines, "")
	lines = append(lines, m.styles.Muted.Render(" : 命令面板（vol/speed/sort/theme/mirror/proxy/cache 1GB/cache clear）"))
	lines = append(lines, m.styles.Muted.Render(" :version 版本 · :update check 检查更新 · :update 升级 · :uninstall 卸载"))
	lines = append(lines, m.styles.Muted.Render(" 5 账户 · / 搜索 · ? 帮助"))
	return m.panel("设置", strings.Join(lines, "\n"), m.width, height, true)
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
	b.WriteString("\n  tab 切换字段 · enter 登录 · esc 返回\n")
	b.WriteString("  登录后可使用音轨播放、评分、收藏、收听状态等功能\n")
	if m.user.LoggedIn {
		b.WriteString("\n  " + m.styles.Success.Render("当前已登录："+m.user.Name) + "\n")
	}
	return m.panel("登录 asmr.one", b.String(), m.width, height, true)
}

func (m *Model) pickerPanel(height int) string {
	rows := height - 3
	if rows < 1 {
		rows = 1
	}
	lines := make([]string, 0, rows)
	if len(m.playlists) == 0 {
		lines = append(lines, m.styles.Muted.Render("暂无播放列表，按 c 新建"))
	}
	for i, playlist := range m.playlists {
		selected := i == m.pickCursor
		row := fmt.Sprintf(" %s  %s", truncate(playlist.Name, 30), m.styles.Muted.Render(fmt.Sprintf("%d 部", playlist.WorksCount)))
		if selected {
			row = m.styles.RowSelected.Width(m.width - 2).Render(truncate(row, m.width-2))
		}
		lines = append(lines, row)
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	return m.panel("加入播放列表 · enter 确认 · esc 取消", strings.Join(lines, "\n"), m.width, height, true)
}

func (m *Model) helpPanel(width, height int) string {
	sections := [][2]string{
		{"导航", "1 浏览  2 播放列表  3 收藏  4 设置  5 账户  tab 切换  / 搜索  : 命令"},
		{"列表", "j/k 上下  ctrl+d/u 翻页  g/G 首尾  enter 详情  P 播放  a 收藏  f 评分  l 收听状态  D 删除评分"},
		{"排序", "s 切换排序  S 切换升降序  ctrl+←/→ 翻页"},
		{"详情", "j/k 音轨  enter 播放  P 全部播放  c 封面  esc 返回"},
		{"播放", "space 播放/暂停  n/p 上/下一首  ←/→ 5秒  [/] 30秒  +/- 音量  m 静音  </> 倍速"},
		{"命令", "sort rating | goto RJ012345 | vol 60 | speed 1.5 | filter 关键词 | theme dark | cache 1GB | cache clear"},
		{"命令2", "tag 12 | circle 社团ID | va 声优ID | popular | neighbors RJ012345 | vote 标签ID up|down | sleep 30"},
		{"命令3", "mirror asmr-one | proxy http://127.0.0.1:7890 | proxy off | stats | login | logout"},
		{"命令4", "version | update check | update | uninstall（需 yes 确认，yes --all 一并删除数据）"},
		{"播放列表", "enter 打开  c 新建  e 重命名  d 删除  L 点赞  R 刷新  x 移出作品"},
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

func (m *Model) viewPlayerLine(snap player.Snapshot) string {
	var left string
	if snap.Track.WorkID == 0 {
		left = m.styles.Muted.Render("♪ 未在播放")
	} else {
		state := "▶"
		if snap.State == player.StatePaused {
			state = "⏸"
		}
		if snap.State == player.StateLoading {
			state = m.spinnerChar()
		}
		title := snap.Track.Title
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

func (m *Model) viewHintLine() string {
	if m.searching {
		return " " + m.styles.Accent.Render(m.searchInput.View()) + m.styles.Muted.Render("  enter 搜索 · esc 取消")
	}
	if m.commanding {
		return " " + m.styles.Accent.Render(m.commandInput.View()) + m.styles.Muted.Render("  enter 执行 · esc 取消")
	}
	if m.prompting {
		return " " + m.styles.Accent.Render(m.promptInput.View()) + m.styles.Muted.Render("  enter 确认 · esc 取消")
	}
	if m.toast != "" {
		return " " + m.styles.Toast.Render(truncate(m.toast, m.width-2))
	}
	if m.status != "" {
		return " " + m.styles.Status.Render(truncate(m.status, m.width-2))
	}
	if m.lastErr != "" {
		return " " + m.styles.Error.Render(truncate(m.lastErr, m.width-2))
	}
	hints := "j/k 移动 · enter 详情 · P 播放 · / 搜索 · : 命令 · ? 帮助 · q 退出"
	if m.mode == modeDetail {
		hints = "j/k 音轨 · enter 播放 · P 全部 · esc 返回 · / 搜索 · ? 帮助"
	}
	if m.mode == modePlaylists {
		hints = "j/k 移动 · enter 打开 · c 新建 · e 重命名 · d 删除 · ? 帮助"
	}
	if m.mode == modeLogin {
		hints = "tab 切换 · enter 登录 · esc 返回"
	}
	return " " + m.styles.Hint.Render(truncate(hints, m.width-2))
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
