package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/fireinrain/asmroner/internal/api"
	"github.com/fireinrain/asmroner/internal/config"
	"github.com/fireinrain/asmroner/internal/player"
	"github.com/fireinrain/asmroner/internal/store"
)

type mode int

const (
	modeBrowse mode = iota
	modePlaylists
	modePlaylistWorks
	modeReviews
	modeDetail
	modeSettings
	modeHelp
	modeLogin
)

type listSource int

const (
	sourceBrowse listSource = iota
	sourceSearch
	sourcePlaylist
	sourceReviews
	sourceTag
	sourceCircle
	sourceVA
	sourcePopular
	sourceNeighbors
)

type repeatMode int

const (
	repeatOff repeatMode = iota
	repeatOne
	repeatAll
)

type Model struct {
	cfg    config.Config
	client *api.Client
	store  *store.Store
	player *player.Player
	styles Styles

	width  int
	height int

	mode     mode
	prevMode mode
	helpOpen bool

	listSource listSource
	listTitle  string
	tagID      uint32
	circleID   string
	vaID       string
	neighborID uint32
	works      []api.Work
	cursor     int
	offset     int
	pagination api.Pagination
	page       int
	sortIdx    int
	loading    bool
	query      api.WorkQuery

	search            api.SearchFilter
	searching         bool
	searchInput       textinput.Model
	commanding        bool
	commandInput      textinput.Model
	prompting         bool
	promptInput       textinput.Model
	promptAction      string
	picking           bool
	pickCursor        int
	autoplay          bool
	showCoverInDetail bool

	detail        api.Work
	tracks        []api.TrackFile
	trackCursor   int
	trackOffset   int
	detailLoading bool

	playlists      []api.Playlist
	playlistCursor int
	playlistID     string
	playlistName   string
	reviewFilter   string

	queue    []player.Track
	queueIdx int
	repeat   repeatMode
	shuffle  bool

	covers     *coverCache
	coverOn    bool
	coverID    uint32
	coverLines []string

	user       api.User
	loginName  textinput.Model
	loginPass  textinput.Model
	loginFocus int

	status  string
	toast   string
	toastAt time.Time
	spinner int
	seq     int
	lastErr string

	playLabel string

	cacheBytes int64
	lastSaveAt time.Time

	sleepAt         time.Time
	sleepBaseVolume float64
}

func New(cfg config.Config, client *api.Client, st *store.Store, p *player.Player) *Model {
	m := &Model{
		cfg:               cfg,
		client:            client,
		store:             st,
		player:            p,
		styles:            newStyles(cfg.Theme),
		listSource:        sourceBrowse,
		listTitle:         "最新收录",
		query:             api.DefaultWorkQuery(),
		covers:            newCoverCache(8),
		coverOn:           true,
		searchInput:       newInput("搜索关键词、$tag:…$ 或 RJ 编号"),
		commandInput:      newInput("输入命令，如 sort rating / goto RJ012345 / vol 60"),
		promptInput:       newInput(""),
		loginName:         newInput("用户名"),
		loginPass:         newInput("密码"),
		reviewFilter:      "",
		showCoverInDetail: true,
	}
	m.loginPass.EchoMode = textinput.EchoPassword
	m.searchInput.Prompt = "/ "
	m.commandInput.Prompt = ": "
	m.page = 1
	m.sortIdx = sortIndex(api.SortCreateDate)
	if token := cfg.Token; token != "" {
		m.client.SetToken(token)
		m.user.Name = cfg.UserName
		m.user.LoggedIn = true
	}
	return m
}

func newInput(placeholder string) textinput.Model {
	input := textinput.New()
	input.Placeholder = placeholder
	input.CharLimit = 256
	input.Prompt = ""
	return input
}

func sortIndex(order api.SortOrder) int {
	for i, option := range api.SortOptions() {
		if option.Order == order {
			return i
		}
	}
	return 0
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(
		m.loadWorksCmd(m.listSource, m.page),
		tickCmd(),
		waitPlayerEvent(m.player.Events()),
	)
}

func (m *Model) setToast(msg string) {
	m.toast = msg
	m.toastAt = time.Now()
}

func (m *Model) setStatus(msg string) {
	m.status = msg
	m.toastAt = time.Now()
}

const storeTimeout = 5 * time.Second

func (m *Model) storeCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), storeTimeout)
}

func (m *Model) storeFailed(action string, err error) {
	if err == nil {
		return
	}
	m.lastErr = err.Error()
	m.setToast(action + "失败：" + err.Error())
}

func (m *Model) saveConfig() {
	m.storeFailed("保存配置", m.cfg.Save())
}

func (m *Model) rebuildClient() error {
	client, err := api.NewClient(api.Options{
		BaseURL:   m.cfg.BaseURL(),
		UserAgent: m.cfg.UserAgent,
		Proxy:     m.cfg.Proxy,
	})
	if err != nil {
		return fmt.Errorf("重建 API 客户端: %w", err)
	}
	if m.cfg.Token != "" {
		client.SetToken(m.cfg.Token)
	}
	m.client = client
	m.player.SetClient(client)
	return nil
}

func (m *Model) cachedWork(id uint32) (api.Work, bool) {
	ctx, cancel := m.storeCtx()
	defer cancel()
	work, ok, err := m.store.CachedWork(ctx, id)
	m.storeFailed("读取作品缓存", err)
	return work, ok
}

func (m *Model) loadHistory(workID uint32) (store.History, bool) {
	ctx, cancel := m.storeCtx()
	defer cancel()
	history, ok, err := m.store.LoadHistory(ctx, workID)
	m.storeFailed("读取播放进度", err)
	return history, ok
}

func (m *Model) clearToastIfExpired() {
	if m.toast != "" && time.Since(m.toastAt) > 3*time.Second {
		m.toast = ""
	}
	if m.status != "" && time.Since(m.toastAt) > 5*time.Second {
		m.status = ""
	}
}

func (m *Model) currentWork() (api.Work, bool) {
	if m.cursor >= 0 && m.cursor < len(m.works) {
		return m.works[m.cursor], true
	}
	return api.Work{}, false
}

func (m *Model) currentPlaylist() (api.Playlist, bool) {
	if m.playlistCursor >= 0 && m.playlistCursor < len(m.playlists) {
		return m.playlists[m.playlistCursor], true
	}
	return api.Playlist{}, false
}

func (m *Model) moveCursor(delta int) {
	if len(m.works) == 0 {
		return
	}
	m.cursor += delta
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor >= len(m.works) {
		m.cursor = len(m.works) - 1
	}
	m.ensureVisible()
	m.refreshCover()
}

func (m *Model) ensureVisible() {
	rows := m.listRows()
	if rows <= 0 {
		return
	}
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+rows {
		m.offset = m.cursor - rows + 1
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

func (m *Model) listRows() int {
	body := m.height - 5
	if body < 3 {
		body = 3
	}
	return body - 2
}

func (m *Model) refreshCover() {
	if !m.coverOn {
		m.coverLines = nil
		return
	}
	work, ok := m.currentWork()
	if !ok {
		m.coverLines = nil
		return
	}
	if m.coverID == work.ID && m.coverLines != nil {
		return
	}
	if img, ok := m.covers.Get(work.ID); ok {
		m.coverID = work.ID
		m.coverLines = renderHalfBlocks(img, 34, 12)
	}
}

func (m *Model) resetList(source listSource, title string) {
	m.listSource = source
	m.listTitle = title
	m.cursor = 0
	m.offset = 0
	m.works = nil
	m.pagination = api.Pagination{}
}

func (m *Model) startSearch(keyword string) tea.Cmd {
	m.search.Keyword = keyword
	m.resetList(sourceSearch, "搜索："+keyword)
	m.query.Page = 1
	m.page = 1
	m.loading = true
	return m.loadWorksCmd(sourceSearch, 1)
}

func (m *Model) applySort(idx int) tea.Cmd {
	options := api.SortOptions()
	m.sortIdx = (idx + len(options)) % len(options)
	option := options[m.sortIdx]
	m.query.Order = option.Order
	if option.Order == api.SortRandom || option.Order == api.SortBetterRand {
		m.query.Seed = uint64(time.Now().UnixNano())
	}
	m.query.Page = 1
	m.page = 1
	m.loading = true
	return m.loadWorksCmd(m.listSource, 1)
}

func (m *Model) queueFromTracks(work api.Work, files []api.TrackFile) []player.Track {
	queue := make([]player.Track, 0, len(files))
	for i, file := range files {
		if file.Kind != "" && file.Kind != api.NodeAudio {
			continue
		}
		queue = append(queue, player.Track{
			WorkID:   work.ID,
			Index:    i,
			Path:     file.Path,
			Title:    file.Title,
			URL:      file.URL,
			Hash:     file.Hash,
			Duration: file.Duration,
		})
	}
	return queue
}

func (m *Model) playQueueAt(idx int, start time.Duration) tea.Cmd {
	if idx < 0 || idx >= len(m.queue) {
		return nil
	}
	m.queueIdx = idx
	track := m.queue[idx]
	work, _ := m.currentWork()
	if work.ID == 0 {
		work, _ = m.cachedWork(track.WorkID)
	}
	if err := m.player.Play(track, start); err != nil {
		m.lastErr = err.Error()
		m.setToast("播放失败：" + err.Error())
		return nil
	}
	m.playLabel = api.FormatWorkID(track.WorkID)
	if title := work.DisplayTitle(); title != "" {
		m.playLabel += " " + title
	}
	m.setStatus(fmt.Sprintf("正在播放 %s", track.Title))
	ctx, cancel := m.storeCtx()
	err := m.store.BumpListen(ctx, track.WorkID, 0)
	cancel()
	m.storeFailed("记录播放", err)
	m.saveHistory(track, start)
	return nil
}

func (m *Model) saveHistory(track player.Track, pos time.Duration) {
	if track.WorkID == 0 {
		return
	}
	duration := time.Duration(track.Duration * float64(time.Second))
	ctx, cancel := m.storeCtx()
	defer cancel()
	m.lastSaveAt = time.Now()
	err := m.store.SaveHistory(ctx, store.History{
		WorkID:     track.WorkID,
		TrackIndex: track.Index,
		TrackPath:  track.Path,
		TrackTitle: track.Title,
		PositionMS: pos.Milliseconds(),
		DurationMS: duration.Milliseconds(),
	})
	m.storeFailed("保存播放进度", err)
}

func (m *Model) saveCurrentHistory() {
	snap := m.player.Snapshot()
	if snap.Track.WorkID == 0 {
		return
	}
	m.saveHistory(snap.Track, snap.Position)
}

func (m *Model) nextTrack() tea.Cmd {
	if len(m.queue) == 0 {
		return nil
	}
	if m.repeat == repeatOne {
		return m.playQueueAt(m.queueIdx, 0)
	}
	if m.shuffle && len(m.queue) > 1 {
		next := m.queueIdx
		for next == m.queueIdx {
			next = int(time.Now().UnixNano() % int64(len(m.queue)))
		}
		return m.playQueueAt(next, 0)
	}
	if m.queueIdx+1 < len(m.queue) {
		return m.playQueueAt(m.queueIdx+1, 0)
	}
	if m.repeat == repeatAll {
		return m.playQueueAt(0, 0)
	}
	return nil
}

func (m *Model) prevTrack() tea.Cmd {
	if len(m.queue) == 0 {
		return nil
	}
	if m.queueIdx > 0 {
		return m.playQueueAt(m.queueIdx-1, 0)
	}
	if m.repeat == repeatAll && len(m.queue) > 1 {
		return m.playQueueAt(len(m.queue)-1, 0)
	}
	return m.playQueueAt(0, 0)
}

func (m *Model) queueTrackIndex(workID uint32, trackIdx int) int {
	for i, track := range m.queue {
		if track.WorkID == workID && track.Index == trackIdx {
			return i
		}
	}
	return -1
}

func (m *Model) progressBar(width int) string {
	snap := m.player.Snapshot()
	if width < 12 {
		width = 12
	}
	duration := snap.Duration
	if duration <= 0 {
		duration = time.Duration(m.currentTrackDuration())
	}
	ratio := 0.0
	if duration > 0 {
		ratio = float64(snap.Position) / float64(duration)
	}
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(ratio * float64(width))
	var b strings.Builder
	b.WriteString(m.styles.Progress.Render(strings.Repeat("█", filled)))
	b.WriteString(m.styles.ProgressBg.Render(strings.Repeat("─", width-filled)))
	return b.String()
}

func (m *Model) currentTrackDuration() float64 {
	if len(m.queue) == 0 || m.queueIdx >= len(m.queue) {
		return 0
	}
	return m.queue[m.queueIdx].Duration
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	seconds := int(d.Seconds())
	hours := seconds / 3600
	minutes := (seconds % 3600) / 60
	secs := seconds % 60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, secs)
	}
	return fmt.Sprintf("%02d:%02d", minutes, secs)
}

func formatCount(n uint64) string {
	switch {
	case n >= 100000000:
		return fmt.Sprintf("%.1f亿", float64(n)/100000000)
	case n >= 10000:
		return fmt.Sprintf("%.1f万", float64(n)/10000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func truncate(text string, width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= width {
		return text
	}
	if width <= 1 {
		return string(runes[:width])
	}
	return string(runes[:width-1]) + "…"
}

func (m *Model) SetCoverEnabled(enabled bool) {
	m.coverOn = enabled
	m.showCoverInDetail = enabled
	if !enabled {
		m.coverLines = nil
	}
}

func (m *Model) ctx() context.Context {
	return context.Background()
}
