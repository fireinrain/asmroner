package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/fireinrain/asmroner/internal/api"
	"github.com/fireinrain/asmroner/internal/config"
	"github.com/fireinrain/asmroner/internal/player"
	"github.com/fireinrain/asmroner/internal/selfupdate"
)

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.ensureVisible()
		return m, nil
	case tickMsg:
		m.clearToastIfExpired()
		m.spinner++
		m.updateSleepTimer()
		if m.player.Snapshot().State == player.StatePlaying && time.Since(m.lastSaveAt) >= 5*time.Second {
			m.saveCurrentHistory()
		}
		return m, tickCmd()
	case worksLoadedMsg:
		return m.handleWorksLoaded(msg)
	case detailLoadedMsg:
		return m.handleDetailLoaded(msg)
	case playlistsLoadedMsg:
		m.loading = false
		if msg.err != nil {
			m.setToast("加载播放列表失败：" + describeErr(msg.err))
			return m, nil
		}
		if msg.seq != m.seq {
			return m, nil
		}
		m.playlists = msg.playlists
		if m.playlistCursor >= len(m.playlists) {
			m.playlistCursor = len(m.playlists) - 1
		}
		if m.playlistCursor < 0 {
			m.playlistCursor = 0
		}
		return m, nil
	case reviewsLoadedMsg:
		m.loading = false
		if msg.err != nil {
			m.setToast("加载收藏失败：" + describeErr(msg.err))
			return m, nil
		}
		if msg.seq != m.seq {
			return m, nil
		}
		m.works = msg.works
		m.cursor = 0
		m.offset = 0
		m.refreshCover()
		return m, m.maybeLoadCover()
	case coverLoadedMsg:
		if msg.err == nil && msg.img != nil {
			m.covers.Put(msg.id, msg.img)
			work, ok := m.currentWork()
			if ok && work.ID == msg.id {
				m.coverID = msg.id
				m.coverLines = renderHalfBlocks(msg.img, 34, 12)
			}
			if m.mode == modeDetail && m.detail.ID == msg.id {
				m.coverID = msg.id
				m.coverLines = renderHalfBlocks(msg.img, 44, 16)
			}
		}
		return m, nil
	case loginDoneMsg:
		m.loading = false
		if msg.err != nil {
			m.setToast("登录失败：" + describeErr(msg.err))
			m.mode = modeLogin
			return m, nil
		}
		m.client.SetToken(msg.token)
		m.cfg.Token = msg.token
		m.cfg.UserName = msg.user.Name
		m.saveConfig()
		m.user = msg.user
		m.user.LoggedIn = true
		m.setStatus("已登录：" + msg.user.Name)
		m.mode = modeBrowse
		m.page = 1
		m.loading = true
		return m, m.loadWorksCmd(m.listSource, 1)
	case actionDoneMsg:
		m.loading = false
		if msg.err != nil {
			m.setToast(describeErr(msg.err))
			return m, nil
		}
		m.setStatus(msg.message)
		return m, m.refreshCurrent()
	case selfUpdateMsg:
		return m, m.handleSelfUpdate(msg)
	case playerEventMsg:
		cmd := waitPlayerEvent(m.player.Events())
		if msg.ev.Kind == player.EventEnded {
			if next := m.nextTrack(); next != nil {
				return m, tea.Batch(cmd, next)
			}
			m.setStatus("播放结束")
		}
		if msg.ev.Kind == player.EventError {
			m.setToast("播放错误：" + describeErr(msg.ev.Err))
		}
		return m, cmd
	case tea.KeyMsg:
		if m.searching {
			return m.updateSearchInput(msg)
		}
		if m.commanding {
			return m.updateCommandInput(msg)
		}
		if m.prompting {
			return m.updatePromptInput(msg)
		}
		if m.picking {
			return m.updatePicker(msg)
		}
		if m.mode == modeLogin {
			return m.updateLogin(msg)
		}
		return m.updateKeys(msg)
	}
	return m, nil
}

func (m *Model) handleWorksLoaded(msg worksLoadedMsg) (tea.Model, tea.Cmd) {
	m.loading = false
	if msg.err != nil {
		m.setToast("加载失败：" + describeErr(msg.err))
		return m, nil
	}
	if msg.seq != m.seq {
		return m, nil
	}
	m.works = msg.works
	m.pagination = msg.pagination
	if m.page > 0 && int(msg.pagination.CurrentPage) > 0 {
		m.page = int(msg.pagination.CurrentPage)
	}
	if m.cursor >= len(m.works) {
		m.cursor = len(m.works) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	m.offset = 0
	m.ensureVisible()
	if msg.source == sourceSearch && msg.keyword != "" {
		ctx, cancel := m.storeCtx()
		err := m.store.RecordSearch(ctx, msg.keyword, len(msg.works))
		cancel()
		m.storeFailed("记录搜索", err)
	}
	ctx, cancel := m.storeCtx()
	err := m.store.UpsertWorks(ctx, m.works)
	cancel()
	m.storeFailed("缓存作品", err)
	m.refreshCover()
	return m, m.maybeLoadCover()
}

func (m *Model) handleDetailLoaded(msg detailLoadedMsg) (tea.Model, tea.Cmd) {
	m.loading = false
	m.detailLoading = false
	if msg.err != nil && msg.work.ID == 0 {
		m.setToast("加载作品失败：" + describeErr(msg.err))
		return m, nil
	}
	if msg.seq != m.seq {
		return m, nil
	}
	m.detail = msg.work
	m.tracks = msg.tracks
	m.trackCursor = 0
	m.trackOffset = 0
	m.prevMode = m.mode
	m.mode = modeDetail
	ctx, cancel := m.storeCtx()
	err := m.store.UpsertWorks(ctx, []api.Work{msg.work})
	cancel()
	m.storeFailed("缓存作品", err)
	if msg.warn != "" {
		m.setToast(msg.warn)
	}
	if msg.err != nil {
		m.setToast("音轨加载失败：" + describeErr(msg.err))
	}
	m.queue = m.queueFromTracks(msg.work, m.tracks)
	history, hasHistory := m.loadHistory(msg.work.ID)
	if !m.autoplay && hasHistory && history.PositionMS > 0 {
		m.setToast("上次播放至 " + formatDuration(time.Duration(history.PositionMS)*time.Millisecond) + "，按 P 从断点继续")
	}
	if m.autoplay && len(m.queue) > 0 {
		m.autoplay = false
		start := time.Duration(0)
		if hasHistory && history.TrackIndex < len(m.queue) {
			m.queueIdx = 0
			for i, track := range m.queue {
				if track.Index == history.TrackIndex {
					m.queueIdx = i
					break
				}
			}
			if m.queueIdx == 0 && history.PositionMS > 0 {
				start = time.Duration(history.PositionMS) * time.Millisecond
			}
			return m, m.playQueueAt(m.queueIdx, start)
		}
		return m, m.playQueueAt(0, 0)
	}
	m.autoplay = false
	if img, ok := m.covers.Get(msg.work.ID); ok {
		m.coverID = msg.work.ID
		m.coverLines = renderHalfBlocks(img, 44, 16)
		return m, nil
	}
	return m, m.loadCoverCmd(msg.work.ID)
}

func (m *Model) maybeLoadCover() tea.Cmd {
	if !m.coverOn {
		return nil
	}
	work, ok := m.currentWork()
	if !ok {
		return nil
	}
	if _, cached := m.covers.Get(work.ID); cached {
		return nil
	}
	return m.loadCoverCmd(work.ID)
}

func (m *Model) updateSearchInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.searching = false
		m.searchInput.Blur()
		return m, nil
	case "enter":
		m.searching = false
		m.searchInput.Blur()
		keyword := strings.TrimSpace(m.searchInput.Value())
		if keyword == "" {
			return m, nil
		}
		m.search = api.SearchFilter{Keyword: keyword}
		if id, err := api.ParseWorkID(keyword); err == nil {
			m.loading = true
			m.autoplay = false
			m.mode = modeBrowse
			return m, m.loadDetailCmd(id)
		}
		m.mode = modeBrowse
		m.loading = true
		return m, m.startSearch(keyword)
	}
	var cmd tea.Cmd
	m.searchInput, cmd = m.searchInput.Update(msg)
	return m, cmd
}

func (m *Model) updateCommandInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.commanding = false
		m.commandInput.Blur()
		return m, nil
	case "enter":
		m.commanding = false
		m.commandInput.Blur()
		line := strings.TrimSpace(m.commandInput.Value())
		m.commandInput.SetValue("")
		if line == "" {
			return m, nil
		}
		return m, m.runCommand(line)
	}
	var cmd tea.Cmd
	m.commandInput, cmd = m.commandInput.Update(msg)
	return m, cmd
}

func (m *Model) updatePromptInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.prompting = false
		m.promptInput.Blur()
		m.promptAction = ""
		return m, nil
	case "enter":
		value := strings.TrimSpace(m.promptInput.Value())
		action := m.promptAction
		m.prompting = false
		m.promptInput.Blur()
		m.promptAction = ""
		return m, m.applyPrompt(action, value)
	}
	var cmd tea.Cmd
	m.promptInput, cmd = m.promptInput.Update(msg)
	return m, cmd
}

func (m *Model) updatePicker(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.picking = false
		return m, nil
	case "j", "down":
		if m.pickCursor < len(m.playlists)-1 {
			m.pickCursor++
		}
	case "k", "up":
		if m.pickCursor > 0 {
			m.pickCursor--
		}
	case "enter":
		if len(m.playlists) == 0 {
			m.picking = false
			m.setToast("没有可用的播放列表，按 c 创建")
			return m, nil
		}
		playlist := m.playlists[m.pickCursor]
		work, ok := m.currentWork()
		m.picking = false
		if !ok {
			return m, nil
		}
		ctx, cancel := m.storeCtx()
		err := m.store.AddPlaylistWork(ctx, playlist.ID, work.ID)
		cancel()
		m.storeFailed("写入本地播放列表", err)
		m.loading = true
		return m, m.addToPlaylistCmd(playlist.ID, work.ID)
	}
	return m, nil
}

func (m *Model) updateLogin(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeBrowse
		m.loginName.Blur()
		m.loginPass.Blur()
		return m, nil
	case "tab", "shift+tab":
		if m.loginFocus == 0 {
			m.loginFocus = 1
			m.loginName.Blur()
			m.loginPass.Focus()
		} else {
			m.loginFocus = 0
			m.loginPass.Blur()
			m.loginName.Focus()
		}
		return m, nil
	case "enter":
		name := strings.TrimSpace(m.loginName.Value())
		password := m.loginPass.Value()
		if name == "" || password == "" {
			m.setToast("请输入用户名与密码")
			return m, nil
		}
		m.loading = true
		return m, m.loginCmd(name, password)
	}
	var cmd tea.Cmd
	if m.loginFocus == 0 {
		m.loginName, cmd = m.loginName.Update(msg)
	} else {
		m.loginPass, cmd = m.loginPass.Update(msg)
	}
	return m, cmd
}

func (m *Model) updateKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.helpOpen {
		if msg.String() == "?" || msg.String() == "esc" || msg.String() == "q" {
			m.helpOpen = false
		}
		return m, nil
	}
	key := msg.String()
	switch key {
	case "ctrl+c":
		m.saveCurrentHistory()
		return m, tea.Quit
	case "q":
		m.saveCurrentHistory()
		return m, tea.Quit
	case "?":
		m.helpOpen = true
		return m, nil
	case "1":
		m.mode = modeBrowse
		return m, nil
	case "2":
		m.mode = modePlaylists
		m.loading = true
		return m, m.loadPlaylistsCmd()
	case "3":
		m.mode = modeReviews
		m.listSource = sourceReviews
		m.listTitle = "我的收藏"
		m.loading = true
		m.page = 1
		return m, m.loadWorksCmd(sourceReviews, 1)
	case "4":
		m.mode = modeSettings
		if size, err := m.player.CacheSize(); err == nil {
			m.cacheBytes = size
		}
		return m, nil
	case "5":
		m.mode = modeLogin
		m.loginFocus = 0
		m.loginName.SetValue(m.cfg.UserName)
		m.loginPass.SetValue("")
		m.loginName.Focus()
		return m, textinput.Blink
	case "/":
		m.searching = true
		m.searchInput.SetValue("")
		m.searchInput.Focus()
		return m, textinput.Blink
	case ":":
		m.commanding = true
		m.commandInput.SetValue("")
		m.commandInput.Focus()
		return m, textinput.Blink
	case "tab":
		return m, m.cycleTab(1)
	case "shift+tab":
		return m, m.cycleTab(-1)
	case " ":
		m.player.Toggle()
		return m, nil
	case "n":
		return m, m.nextTrack()
	case "p":
		return m, m.prevTrack()
	case "left":
		return m, m.seekBy(-5 * time.Second)
	case "right":
		return m, m.seekBy(5 * time.Second)
	case "[":
		return m, m.seekBy(-30 * time.Second)
	case "]":
		return m, m.seekBy(30 * time.Second)
	case "+", "=":
		m.player.SetVolume(m.player.Volume() + 0.05)
		return m, nil
	case "-":
		m.player.SetVolume(m.player.Volume() - 0.05)
		return m, nil
	case "m":
		muted := m.player.ToggleMute()
		if muted {
			m.setStatus("已静音")
		} else {
			m.setStatus("已取消静音")
		}
		return m, nil
	case "<":
		if err := m.player.SetSpeed(m.player.Speed() - 0.1); err != nil {
			m.setToast("设置倍速失败：" + describeErr(err))
		}
		return m, nil
	case ">":
		if err := m.player.SetSpeed(m.player.Speed() + 0.1); err != nil {
			m.setToast("设置倍速失败：" + describeErr(err))
		}
		return m, nil
	case "r":
		return m, m.refreshCurrent()
	case "g":
		m.cursor = 0
		m.offset = 0
		m.refreshCover()
		return m, m.maybeLoadCover()
	case "G":
		if len(m.works) > 0 {
			m.cursor = len(m.works) - 1
			m.ensureVisible()
			m.refreshCover()
		}
		return m, m.maybeLoadCover()
	}

	switch m.mode {
	case modeBrowse, modePlaylistWorks, modeReviews, modeDetail:
		return m.updateListKeys(msg)
	case modePlaylists:
		return m.updatePlaylistKeys(msg)
	case modeSettings:
		return m, nil
	case modeHelp:
		return m, nil
	}
	return m, nil
}

func (m *Model) seekBy(delta time.Duration) tea.Cmd {
	if err := m.player.Seek(delta); err != nil {
		m.setToast("跳转失败：" + describeErr(err))
	}
	return nil
}

func (m *Model) updateSleepTimer() {
	if m.sleepAt.IsZero() {
		return
	}
	remaining := time.Until(m.sleepAt)
	if remaining <= 0 {
		base := m.sleepBaseVolume
		m.sleepAt = time.Time{}
		m.sleepBaseVolume = 0
		if base > 0 {
			m.player.SetVolume(base)
		}
		m.player.Stop()
		m.setToast("睡眠定时结束，已停止播放")
		return
	}
	if remaining <= 10*time.Second {
		base := m.sleepBaseVolume
		if base <= 0 {
			base = m.player.Volume()
		}
		m.player.SetVolume(base * remaining.Seconds() / 10)
	}
}

func (m *Model) cycleTab(delta int) tea.Cmd {
	tabs := []mode{modeBrowse, modePlaylists, modeReviews, modeSettings, modeLogin}
	index := 0
	for i, tab := range tabs {
		if tab == m.mode {
			index = i
		}
	}
	index = (index + delta + len(tabs)) % len(tabs)
	m.mode = tabs[index]
	switch m.mode {
	case modePlaylists:
		m.loading = true
		return m.loadPlaylistsCmd()
	case modeReviews:
		m.listSource = sourceReviews
		m.listTitle = "我的收藏"
		m.loading = true
		m.page = 1
		return m.loadWorksCmd(sourceReviews, 1)
	case modeLogin:
		m.loginFocus = 0
		m.loginName.SetValue(m.cfg.UserName)
		m.loginName.Focus()
		return textinput.Blink
	}
	return nil
}

func (m *Model) updateListKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	rows := m.listRows()
	if m.mode == modeDetail {
		return m.updateDetailKeys(msg)
	}
	switch key {
	case "j", "down", "ctrl+n":
		m.moveCursor(1)
		return m, m.maybeLoadCover()
	case "k", "up", "ctrl+p":
		m.moveCursor(-1)
		return m, m.maybeLoadCover()
	case "ctrl+d", "pgdown":
		m.moveCursor(rows)
		return m, m.maybeLoadCover()
	case "ctrl+u", "pgup":
		m.moveCursor(-rows)
		return m, m.maybeLoadCover()
	case "enter":
		work, ok := m.currentWork()
		if !ok {
			return m, nil
		}
		m.loading = true
		m.autoplay = false
		return m, m.loadDetailCmd(work.ID)
	case "P":
		work, ok := m.currentWork()
		if !ok {
			return m, nil
		}
		m.loading = true
		m.autoplay = true
		return m, m.loadDetailCmd(work.ID)
	case "a":
		if len(m.playlists) == 0 {
			m.loading = true
			cmd := m.loadPlaylistsCmd()
			m.picking = true
			m.pickCursor = 0
			return m, cmd
		}
		m.picking = true
		m.pickCursor = 0
		return m, nil
	case "f":
		work, ok := m.currentWork()
		if !ok {
			return m, nil
		}
		if !m.client.HasToken() {
			m.setToast("评分需要先登录（按 5）")
			return m, nil
		}
		m.openPrompt("rating", fmt.Sprintf("给 %s 评分 (1-5)", api.FormatWorkID(work.ID)))
		return m, textinput.Blink
	case "l":
		work, ok := m.currentWork()
		if !ok || !m.client.HasToken() {
			m.setToast("设置收听状态需要先登录（按 5）")
			return m, nil
		}
		return m, m.cycleProgress(work)
	case "s":
		return m, m.applySort(m.sortIdx + 1)
	case "S":
		if m.query.Sort == api.SortDesc {
			m.query.Sort = api.SortAsc
		} else {
			m.query.Sort = api.SortDesc
		}
		m.loading = true
		return m, m.loadWorksCmd(m.listSource, m.page)
	case "ctrl+right":
		if m.pagination.HasNext() {
			m.loading = true
			return m, m.loadWorksCmd(m.listSource, m.page+1)
		}
	case "ctrl+left":
		if m.page > 1 {
			m.loading = true
			return m, m.loadWorksCmd(m.listSource, m.page-1)
		}
	case "x":
		if m.mode == modePlaylistWorks {
			work, ok := m.currentWork()
			if !ok {
				return m, nil
			}
			ctx, cancel := m.storeCtx()
			err := m.store.RemovePlaylistWork(ctx, m.playlistID, work.ID)
			cancel()
			m.storeFailed("移出本地播放列表", err)
			m.loading = true
			return m, tea.Batch(
				m.removeFromPlaylistCmd(m.playlistID, work.ID),
				m.loadWorksCmd(sourcePlaylist, m.page),
			)
		}
	case "d":
		if m.mode == modePlaylistWorks {
			m.openPrompt("delete-playlist", "删除当前播放列表？输入 yes 确认")
			return m, textinput.Blink
		}
	case "D":
		if m.mode == modeReviews {
			work, ok := m.currentWork()
			if !ok {
				return m, nil
			}
			if !m.client.HasToken() {
				m.setToast("删除评分需要先登录（按 5）")
				return m, nil
			}
			m.openPrompt("delete-review", fmt.Sprintf("删除 %s 的评分？输入 yes 确认", api.FormatWorkID(work.ID)))
			return m, textinput.Blink
		}
	}
	return m, nil
}

func (m *Model) updateDetailKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	rows := m.listRows()
	switch key {
	case "esc", "b":
		m.mode = m.prevMode
		if m.mode == modeLogin {
			m.mode = modeBrowse
		}
		return m, nil
	case "j", "down", "ctrl+n":
		if m.trackCursor < len(m.tracks)-1 {
			m.trackCursor++
			m.trackOffset = clampOffset(m.trackCursor, m.trackOffset, rows)
		}
		return m, nil
	case "k", "up", "ctrl+p":
		if m.trackCursor > 0 {
			m.trackCursor--
			m.trackOffset = clampOffset(m.trackCursor, m.trackOffset, rows)
		}
		return m, nil
	case "ctrl+d", "pgdown":
		m.trackCursor = minInt(m.trackCursor+rows, len(m.tracks)-1)
		m.trackOffset = clampOffset(m.trackCursor, m.trackOffset, rows)
		return m, nil
	case "ctrl+u", "pgup":
		m.trackCursor = maxInt(m.trackCursor-rows, 0)
		m.trackOffset = clampOffset(m.trackCursor, m.trackOffset, rows)
		return m, nil
	case "enter":
		return m, m.playTrackAtCursor()
	case "P":
		m.queue = m.queueFromTracks(m.detail, m.tracks)
		if len(m.queue) == 0 {
			m.setToast("没有可播放的音轨")
			return m, nil
		}
		return m, m.playQueueAt(0, 0)
	case "a":
		if len(m.playlists) == 0 {
			m.loading = true
			m.picking = true
			m.pickCursor = 0
			return m, m.loadPlaylistsCmd()
		}
		m.picking = true
		m.pickCursor = 0
		return m, nil
	case "f":
		if !m.client.HasToken() {
			m.setToast("评分需要先登录（按 5）")
			return m, nil
		}
		m.openPrompt("rating", fmt.Sprintf("给 %s 评分 (1-5)", api.FormatWorkID(m.detail.ID)))
		return m, textinput.Blink
	case "l":
		if !m.client.HasToken() {
			m.setToast("设置收听状态需要先登录（按 5）")
			return m, nil
		}
		return m, m.cycleProgress(m.detail)
	case "c":
		m.coverOn = !m.coverOn
		m.coverLines = nil
		m.refreshCover()
		if m.coverOn {
			return m, m.maybeLoadCover()
		}
		return m, nil
	case "g":
		m.trackCursor = 0
		m.trackOffset = 0
		return m, nil
	case "G":
		if len(m.tracks) > 0 {
			m.trackCursor = len(m.tracks) - 1
			m.trackOffset = clampOffset(m.trackCursor, m.trackOffset, rows)
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) updatePlaylistKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "j", "down":
		if m.playlistCursor < len(m.playlists)-1 {
			m.playlistCursor++
		}
	case "k", "up":
		if m.playlistCursor > 0 {
			m.playlistCursor--
		}
	case "enter":
		playlist, ok := m.currentPlaylist()
		if !ok {
			return m, nil
		}
		m.playlistID = playlist.ID
		m.playlistName = playlist.Name
		m.resetList(sourcePlaylist, "播放列表："+playlist.Name)
		m.page = 1
		m.query.Page = 1
		m.loading = true
		m.mode = modePlaylistWorks
		return m, m.loadWorksCmd(sourcePlaylist, 1)
	case "c":
		m.openPrompt("create-playlist", "新建播放列表名称")
		return m, textinput.Blink
	case "d":
		if playlist, ok := m.currentPlaylist(); ok {
			m.openPrompt("delete-playlist", "删除 "+playlist.Name+"？输入 yes 确认")
			return m, textinput.Blink
		}
	case "e":
		if playlist, ok := m.currentPlaylist(); ok {
			m.openPrompt("rename-playlist", "重命名 "+playlist.Name)
			return m, textinput.Blink
		}
	case "L":
		if !m.client.HasToken() {
			m.setToast("点赞需要先登录（按 5）")
			return m, nil
		}
		if playlist, ok := m.currentPlaylist(); ok {
			m.loading = true
			return m, m.togglePlaylistLikeCmd(playlist.ID)
		}
	case "R":
		m.loading = true
		return m, m.loadPlaylistsCmd()
	}
	return m, nil
}

func (m *Model) playTrackAtCursor() tea.Cmd {
	if m.trackCursor < 0 || m.trackCursor >= len(m.tracks) {
		return nil
	}
	file := m.tracks[m.trackCursor]
	if file.URL == "" {
		m.setToast("该条目不可播放：" + file.Title)
		return nil
	}
	queue := m.queueFromTracks(m.detail, m.tracks)
	m.queue = queue
	idx := 0
	for i, track := range queue {
		if track.Path == file.Path && track.Title == file.Title {
			idx = i
			break
		}
	}
	start := time.Duration(0)
	if history, ok := m.loadHistory(m.detail.ID); ok && history.TrackPath == file.Path && history.PositionMS > 0 {
		start = time.Duration(history.PositionMS) * time.Millisecond
	}
	return m.playQueueAt(idx, start)
}

func (m *Model) cycleProgress(work api.Work) tea.Cmd {
	current := api.ProgressMarked
	if work.Progress != nil {
		current = *work.Progress
	}
	next := current.Next()
	progress := next
	m.setStatus("收听状态 → " + next.Label())
	for i := range m.works {
		if m.works[i].ID == work.ID {
			m.works[i].Progress = &progress
		}
	}
	if m.detail.ID == work.ID {
		m.detail.Progress = &progress
	}
	return m.updateReviewCmd(work.ID, nil, nil, &progress)
}

func (m *Model) openPrompt(action, placeholder string) {
	m.prompting = true
	m.promptAction = action
	m.promptInput.SetValue("")
	m.promptInput.Placeholder = placeholder
	m.promptInput.Focus()
}

func (m *Model) applyPrompt(action, value string) tea.Cmd {
	switch action {
	case "rating":
		rating, err := strconv.Atoi(value)
		if err != nil || rating < 1 || rating > 5 {
			m.setToast("评分必须是 1-5")
			return nil
		}
		work, ok := m.currentWork()
		if m.mode == modeDetail {
			work = m.detail
			ok = true
		}
		if !ok {
			return nil
		}
		rating8 := uint8(rating)
		for i := range m.works {
			if m.works[i].ID == work.ID {
				m.works[i].UserRating = &rating8
			}
		}
		if m.detail.ID == work.ID {
			m.detail.UserRating = &rating8
		}
		m.setStatus(fmt.Sprintf("已给 %s 评分 %d 星", api.FormatWorkID(work.ID), rating))
		m.loading = true
		return m.updateReviewCmd(work.ID, &rating8, nil, nil)
	case "create-playlist":
		if value == "" {
			m.setToast("名称不能为空")
			return nil
		}
		m.loading = true
		return m.createPlaylistCmd(value)
	case "rename-playlist":
		if value == "" {
			m.setToast("名称不能为空")
			return nil
		}
		if playlist, ok := m.currentPlaylist(); ok {
			ctx, cancel := m.storeCtx()
			err := m.store.RenamePlaylist(ctx, playlist.ID, value)
			cancel()
			m.storeFailed("重命名本地播放列表", err)
			m.setStatus("已重命名为 " + value)
		}
		return nil
	case "delete-playlist":
		if strings.ToLower(value) != "yes" {
			m.setToast("已取消删除")
			return nil
		}
		if m.mode == modePlaylistWorks && m.playlistID != "" {
			id := m.playlistID
			ctx, cancel := m.storeCtx()
			err := m.store.DeletePlaylist(ctx, id)
			cancel()
			m.storeFailed("删除本地播放列表", err)
			m.mode = modePlaylists
			m.loading = true
			return tea.Batch(m.deletePlaylistCmd(id), m.loadPlaylistsCmd())
		}
		if playlist, ok := m.currentPlaylist(); ok {
			ctx, cancel := m.storeCtx()
			err := m.store.DeletePlaylist(ctx, playlist.ID)
			cancel()
			m.storeFailed("删除本地播放列表", err)
			m.loading = true
			return tea.Batch(m.deletePlaylistCmd(playlist.ID), m.loadPlaylistsCmd())
		}
	case "delete-review":
		if strings.ToLower(value) != "yes" {
			m.setToast("已取消删除")
			return nil
		}
		work, ok := m.currentWork()
		if !ok {
			return nil
		}
		m.loading = true
		return m.deleteReviewCmd(work.ID)
	case "uninstall":
		tokens := strings.Fields(strings.ToLower(value))
		if len(tokens) == 0 || tokens[0] != "yes" {
			m.setToast("已取消卸载")
			return nil
		}
		purge := false
		for _, token := range tokens[1:] {
			if token == "all" || token == "--all" || token == "purge" {
				purge = true
			}
		}
		exe, err := selfupdate.RemoveBinary()
		if err != nil {
			m.setToast(describeErr(err))
			return nil
		}
		if purge {
			if err := selfupdate.PurgeData(); err != nil {
				m.setToast("二进制已删除，但" + describeErr(err))
				return nil
			}
			m.setStatus("已卸载：" + exe + "，数据目录已删除")
		} else {
			m.setStatus("已删除二进制 " + exe + "，配置与数据保留（:uninstall 输入 yes --all 可一并删除）")
		}
		m.saveCurrentHistory()
		return nil
	case "goto":
		id, err := api.ParseWorkID(value)
		if err != nil {
			m.setToast("无效的作品编号：" + value)
			return nil
		}
		m.loading = true
		m.autoplay = false
		return m.loadDetailCmd(id)
	}
	return nil
}

func (m *Model) refreshCurrent() tea.Cmd {
	switch m.mode {
	case modeDetail:
		m.loading = true
		return m.loadDetailCmd(m.detail.ID)
	case modePlaylists:
		m.loading = true
		return m.loadPlaylistsCmd()
	case modeSettings:
		if size, err := m.player.CacheSize(); err == nil {
			m.cacheBytes = size
		}
		return nil
	}
	m.loading = true
	return m.loadWorksCmd(m.listSource, m.page)
}

func (m *Model) runCommand(line string) tea.Cmd {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return nil
	}
	command := strings.ToLower(fields[0])
	rest := strings.Join(fields[1:], " ")
	switch command {
	case "q", "quit", "exit":
		m.saveCurrentHistory()
		return tea.Quit
	case "help":
		m.helpOpen = true
	case "version", "ver", "about":
		m.setStatus(m.versionLine())
	case "update", "upgrade":
		checkOnly := false
		force := false
		for _, token := range strings.Fields(rest) {
			switch strings.ToLower(token) {
			case "check", "--check", "-c":
				checkOnly = true
			case "force", "--force", "-f":
				force = true
			default:
				m.setToast("用法：update [check|force]")
				return nil
			}
		}
		m.setStatus("正在检查更新…")
		return selfUpdateCmd(m.cfg.Proxy, checkOnly, force)
	case "uninstall", "remove":
		m.openPrompt("uninstall", "输入 yes 确认卸载，或 yes --all 连同数据目录删除")
		return textinput.Blink
	case "sort":
		for i, option := range api.SortOptions() {
			if strings.EqualFold(string(option.Order), rest) || option.Label == rest {
				m.loading = true
				return m.applySort(i)
			}
		}
		m.setToast("未知排序：" + rest)
	case "order":
		if rest == "asc" {
			m.query.Sort = api.SortAsc
		} else if rest == "desc" {
			m.query.Sort = api.SortDesc
		} else {
			m.setToast("排序方向必须是 asc 或 desc")
			return nil
		}
		m.loading = true
		return m.loadWorksCmd(m.listSource, m.page)
	case "page":
		page, err := strconv.Atoi(rest)
		if err != nil || page < 1 {
			m.setToast("页码无效")
			return nil
		}
		m.loading = true
		return m.loadWorksCmd(m.listSource, page)
	case "goto", "play":
		m.openPrompt("goto", "输入 RJ/VJ/BJ 编号")
		return textinput.Blink
	case "vol", "volume":
		value, err := strconv.Atoi(rest)
		if err != nil || value < 0 || value > 100 {
			m.setToast("音量必须是 0-100")
			return nil
		}
		m.player.SetVolume(float64(value) / 100)
		m.cfg.Volume = m.player.Volume()
		m.saveConfig()
		m.setStatus(fmt.Sprintf("音量 %d%%", value))
	case "speed":
		value, err := strconv.ParseFloat(rest, 64)
		if err != nil || value < 0.5 || value > 2 {
			m.setToast("倍速范围 0.5-2.0")
			return nil
		}
		if err := m.player.SetSpeed(value); err != nil {
			m.setToast("设置倍速失败：" + describeErr(err))
			return nil
		}
		m.cfg.Speed = value
		m.saveConfig()
		m.setStatus(fmt.Sprintf("倍速 %.1fx", value))
	case "filter", "search":
		if rest == "" {
			m.setToast("请输入搜索内容")
			return nil
		}
		m.mode = modeBrowse
		m.loading = true
		return m.startSearch(rest)
	case "theme":
		if _, ok := themes[rest]; !ok {
			m.setToast("主题可选 dark / light")
			return nil
		}
		m.cfg.Theme = rest
		m.styles = newStyles(rest)
		m.saveConfig()
		m.setStatus("主题已切换为 " + rest)
	case "mirror":
		if rest == "" {
			m.setStatus("当前镜像：" + m.cfg.MirrorLabel())
			return nil
		}
		if _, ok := config.MirrorBase(rest); ok {
			m.cfg.Mirror = rest
			m.cfg.APIBase = ""
		} else if strings.HasPrefix(rest, "http://") || strings.HasPrefix(rest, "https://") {
			m.cfg.APIBase = rest
		} else {
			m.setToast("未知镜像：" + rest + "（可选 " + strings.Join(config.MirrorNames(), " / ") + "）")
			return nil
		}
		m.saveConfig()
		if err := m.rebuildClient(); err != nil {
			m.setToast("切换镜像失败：" + describeErr(err))
			return nil
		}
		m.setStatus("镜像已切换为 " + m.cfg.MirrorLabel())
		m.loading = true
		return m.loadWorksCmd(m.listSource, 1)
	case "proxy":
		switch rest {
		case "", "off", "none":
			m.cfg.Proxy = ""
		default:
			m.cfg.Proxy = rest
		}
		m.saveConfig()
		if err := m.rebuildClient(); err != nil {
			m.setToast("设置代理失败：" + describeErr(err))
			return nil
		}
		if m.cfg.Proxy == "" {
			m.setStatus("已关闭代理")
		} else {
			m.setStatus("代理已设置为 " + m.cfg.Proxy)
		}
	case "cover":
		switch rest {
		case "on":
			m.coverOn = true
			return m.maybeLoadCover()
		case "off":
			m.coverOn = false
			m.coverLines = nil
		default:
			m.coverOn = !m.coverOn
			m.coverLines = nil
			if m.coverOn {
				return m.maybeLoadCover()
			}
		}
	case "cache":
		switch {
		case rest == "clear":
			if err := m.player.ClearCache(); err != nil {
				m.setToast("清理缓存失败：" + describeErr(err))
				return nil
			}
			m.cacheBytes = 0
			m.setStatus("缓存已清理")
		case rest == "":
			limit := "不限制"
			if m.player.CacheLimit() > 0 {
				limit = config.FormatSize(m.player.CacheLimit())
			}
			m.setStatus(fmt.Sprintf("缓存占用 %s / 上限 %s", config.FormatSize(m.cacheBytes), limit))
		default:
			limit, ok := config.ParseSize(rest)
			if !ok {
				m.setToast("无法识别的缓存上限：" + rest + "（示例：512MB / 1GB / 2GB / 0 表示不限制）")
				return nil
			}
			m.player.SetCacheLimit(limit)
			if limit > 0 {
				m.cfg.CacheMax = rest
			} else {
				m.cfg.CacheMax = config.CacheUnlimited
			}
			m.saveConfig()
			if size, err := m.player.CacheSize(); err == nil {
				m.cacheBytes = size
			}
			m.setStatus("缓存上限已设置为 " + m.cfg.CacheMax)
		}
	case "login":
		m.mode = modeLogin
		m.loginFocus = 0
		m.loginName.Focus()
		return textinput.Blink
	case "logout":
		m.client.SetToken("")
		m.cfg.Token = ""
		m.cfg.UserName = ""
		m.saveConfig()
		m.user = api.User{}
		m.setStatus("已退出登录")
	case "repeat":
		switch rest {
		case "one":
			m.repeat = repeatOne
		case "all":
			m.repeat = repeatAll
		default:
			m.repeat = repeatOff
		}
		m.setStatus("循环模式：" + m.repeatLabel())
	case "shuffle":
		m.shuffle = !m.shuffle
		if m.shuffle {
			m.setStatus("随机播放已开启")
		} else {
			m.setStatus("随机播放已关闭")
		}
	case "tag":
		id, err := strconv.ParseUint(rest, 10, 32)
		if err != nil {
			m.setToast("标签 ID 无效")
			return nil
		}
		return tagSourceCmd(m, uint32(id), rest)
	case "circle":
		if rest == "" {
			m.setToast("用法：circle <社团 ID>")
			return nil
		}
		m.circleID = rest
		m.resetList(sourceCircle, "社团："+rest)
		m.loading = true
		return m.loadWorksCmd(sourceCircle, 1)
	case "va":
		if rest == "" {
			m.setToast("用法：va <声优 ID>")
			return nil
		}
		m.vaID = rest
		m.resetList(sourceVA, "声优："+rest)
		m.loading = true
		return m.loadWorksCmd(sourceVA, 1)
	case "popular":
		m.search.Keyword = rest
		m.resetList(sourcePopular, "热门推荐")
		m.loading = true
		return m.loadWorksCmd(sourcePopular, 1)
	case "neighbors", "similar":
		id, err := api.ParseWorkID(rest)
		if err != nil {
			m.setToast("作品编号无效：" + rest)
			return nil
		}
		m.neighborID = id
		m.resetList(sourceNeighbors, "相似作品："+api.FormatWorkID(id))
		m.loading = true
		return m.loadWorksCmd(sourceNeighbors, 1)
	case "vote":
		parts := strings.Fields(rest)
		if len(parts) != 2 {
			m.setToast("用法：vote <标签 ID> up|down")
			return nil
		}
		tagID, err := strconv.ParseUint(parts[0], 10, 32)
		if err != nil {
			m.setToast("标签 ID 无效")
			return nil
		}
		if !m.client.HasToken() {
			m.setToast("标签投票需要先登录（按 5）")
			return nil
		}
		work, ok := m.currentWork()
		if !ok {
			m.setToast("请先选中一个作品")
			return nil
		}
		up := strings.EqualFold(parts[1], "up") || parts[1] == "1"
		m.loading = true
		return m.voteTagCmd(work.ID, uint32(tagID), up)
	case "sleep":
		if rest == "off" || rest == "0" {
			if !m.sleepAt.IsZero() && m.sleepBaseVolume > 0 {
				m.player.SetVolume(m.sleepBaseVolume)
			}
			m.sleepAt = time.Time{}
			m.sleepBaseVolume = 0
			m.setStatus("睡眠定时已取消")
			return nil
		}
		minutes, err := strconv.Atoi(rest)
		if err != nil || minutes <= 0 {
			m.setToast("用法：sleep <分钟数> 或 sleep off")
			return nil
		}
		m.sleepBaseVolume = m.player.Volume()
		m.sleepAt = time.Now().Add(time.Duration(minutes) * time.Minute)
		m.setStatus(fmt.Sprintf("睡眠定时：%d 分钟后停止", minutes))
	case "stats":
		ctx, cancel := m.storeCtx()
		stats, err := m.store.TotalStats(ctx)
		cancel()
		if err != nil {
			m.storeFailed("读取收听统计", err)
			return nil
		}
		if stats.Works > 0 {
			m.setStatus(fmt.Sprintf("累计 %d 秒 / %d 次 / %d 部作品", stats.TotalSeconds, stats.PlayCount, stats.Works))
		} else {
			m.setStatus("暂无收听统计")
		}
	default:
		m.setToast("未知命令：" + command)
	}
	return nil
}

func (m *Model) repeatLabel() string {
	switch m.repeat {
	case repeatOne:
		return "单曲循环"
	case repeatAll:
		return "列表循环"
	}
	return "关闭"
}

func clampOffset(cursor, offset, rows int) int {
	if rows <= 0 {
		return 0
	}
	if cursor < offset {
		return cursor
	}
	if cursor >= offset+rows {
		return cursor - rows + 1
	}
	if offset < 0 {
		return 0
	}
	return offset
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clampFloat(v, lo, hi float64) float64 {
	return math.Min(math.Max(v, lo), hi)
}
