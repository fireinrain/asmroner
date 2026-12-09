package ui

import (
	"context"
	"fmt"
	"image"
	"math/rand/v2"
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
	modePopular
	modeRecent
	modeTaxonomy
	modePlaylists
	modePlaylistWorks
	modeReviews
	modeDetail
	modeSettings
	modeHelp
	modeLogin
	modeRadio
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
	sourceRecent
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

	mode       mode
	prevMode   mode
	tabReturn  mode
	listReturn mode
	helpOpen   bool

	listSource listSource
	listTitle  string
	tagID      uint32
	circleID   string
	vaID       string
	neighborID uint32
	works      []api.Work
	allWorks   []api.Work
	filter     string
	filtering  bool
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
	filterInput       textinput.Model
	commanding        bool
	commandInput      textinput.Model
	prompting         bool
	promptInput       textinput.Model
	promptAction      string
	promptWorkID      uint32
	picking           bool
	pickCursor        int
	pickOffset        int
	pickTarget        api.Work
	pickMembers       map[string]bool
	pickSeq           int
	autoplay          bool
	showCoverInDetail bool

	detail        api.Work
	tracks        []api.TrackFile
	trackCursor   int
	trackOffset   int
	trackFilter   int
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

	radio                bool
	radioQueue           []api.Work
	radioIdx             int
	radioPending         bool
	radioAutoPlay        bool
	radioCurrent         api.Work
	radioTracks          []api.TrackFile
	radioCursor          int
	radioOffset          int
	radioFilter          int
	radioSubtitle        *subtitleTrack
	radioSubtitleKey     string
	radioSubtitleSeq     int
	radioSubtitleLoading bool

	taxKind        int
	taxTags        []api.Tag
	taxCircles     []api.Circle
	taxVas         []api.Va
	taxCursor      int
	taxOffset      int
	taxFilter      string
	taxFilterPrev  string
	taxFiltering   bool
	taxFilterInput textinput.Model
	taxLoaded      bool
	taxLoading     bool

	npNeighbors      []api.Work
	npNeighborCursor int
	npNeighborsFor   uint32
	npNeighborSeq    uint64

	covers     *coverCache
	coverOn    bool
	coverID    uint32
	coverW     int
	coverH     int
	coverLines []string
	thumbs     map[uint32][]string
	thumbQueue map[uint32]bool

	subtitles   map[string]*subtitleTrack
	subtitle    *subtitleTrack
	subtitleKey string
	subtitleSeq int

	nowPlaying   bool
	npCoverID    uint32
	npCoverW     int
	npCoverH     int
	npCoverLines []string
	npLoadingID  uint32
	npTitle      string
	npWorkID     uint32
	playSeq      uint64

	user       api.User
	loginName  textinput.Model
	loginPass  textinput.Model
	loginPass2 textinput.Model
	loginFocus int
	loginHint  string

	registering bool
	regOpen     bool
	regChecked  bool

	authEvents  chan struct{}
	authChecked bool
	authPending bool
	guestFailed bool
	authReturn  mode
	pendingPlay *player.Track

	status  string
	toast   string
	toastAt time.Time
	notices []notice
	spinner int
	seq     int
	lastErr string

	playLabel string

	cacheBytes int64
	lastSaveAt time.Time

	setupRequired  bool
	setupReason    string
	configProblems []string
	settingCursor  int
	settingOffset  int
	collapsed      map[string]bool

	sysProxy      string
	startupNotice string
	proxyNotice   string

	apiReady   bool
	probeSeq   int
	probeAfter func() tea.Cmd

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
		thumbs:            map[uint32][]string{},
		thumbQueue:        map[uint32]bool{},
		subtitles:         map[string]*subtitleTrack{},
		searchInput:       newInput("搜索关键词、$tag:…$ 或 RJ 编号"),
		filterInput:       newInput("输入关键词筛选当前列表，esc 清除"),
		taxFilterInput:    newInput("输入关键词过滤分类，enter 保留 · esc 取消"),
		commandInput:      newInput("输入命令，如 sort rating / goto RJ012345 / vol 60"),
		promptInput:       newInput(""),
		loginName:         newInput("用户名"),
		loginPass:         newInput("密码"),
		loginPass2:        newInput("确认密码"),
		reviewFilter:      "",
		showCoverInDetail: true,
		collapsed:         map[string]bool{},
	}
	m.loginPass.EchoMode = textinput.EchoPassword
	m.loginPass2.EchoMode = textinput.EchoPassword
	m.searchInput.Prompt = "/ "
	m.filterInput.Prompt = "筛选 "
	m.taxFilterInput.Prompt = "过滤 "
	m.commandInput.Prompt = ": "
	m.trackFilter = -1
	m.radioFilter = -1
	m.page = 1
	m.sortIdx = sortIndex(api.SortCreateDate)
	m.authEvents = make(chan struct{}, 1)
	m.attachAuth(client)
	if token := cfg.Token; token != "" {
		m.client.SetToken(token)
		m.user.Name = cfg.AccountName()
		m.user.LoggedIn = true
	}
	return m
}

func (m *Model) attachAuth(client *api.Client) {
	client.SetUnauthorizedHandler(func() {
		select {
		case m.authEvents <- struct{}{}:
		default:
		}
	})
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

const (
	setupReasonFirst       = "first"
	setupReasonInvalid     = "invalid"
	setupReasonUnreachable = "unreachable"
)

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{tickCmd(), waitPlayerEvent(m.player.Events()), waitAuthEvent(m.authEvents)}
	if m.startupNotice != "" {
		m.setStatus(m.startupNotice)
		m.startupNotice = ""
	}
	if m.setupRequired {
		m.mode = modeSettings
		if m.proxyNotice != "" {
			m.setToast(m.proxyNotice)
		} else {
			m.setToast("请先确认镜像与代理，按 t 检测 API 连通性后再加载内容")
		}
		return tea.Batch(cmds...)
	}
	m.loading = true
	cmds = append(cmds, m.probeAPICmd(true))
	return tea.Batch(cmds...)
}

func (m *Model) setToast(msg string) {
	m.toast = msg
	m.toastAt = time.Now()
	m.pushNotice(msg, noticeWarn)
}

func (m *Model) setStatus(msg string) {
	m.status = msg
	m.toastAt = time.Now()
	m.pushNotice(msg, noticeInfo)
}

type noticeKind int

const (
	noticeInfo noticeKind = iota
	noticeWarn
)

const maxNotices = 3

type notice struct {
	text string
	kind noticeKind
	at   time.Time
}

func (n notice) ttl() time.Duration {
	if n.kind == noticeInfo {
		return 5 * time.Second
	}
	return 3 * time.Second
}

// pushNotice 把提示写入右下角通知队列；相同文案只刷新时间，避免重复堆叠。
func (m *Model) pushNotice(text string, kind noticeKind) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if len(m.notices) > 0 {
		last := &m.notices[len(m.notices)-1]
		if last.text == text {
			last.at = time.Now()
			return
		}
	}
	m.notices = append(m.notices, notice{text: text, kind: kind, at: time.Now()})
	if len(m.notices) > maxNotices {
		m.notices = m.notices[len(m.notices)-maxNotices:]
	}
}

func (m *Model) expireNotices() {
	now := time.Now()
	kept := m.notices[:0]
	for _, n := range m.notices {
		if now.Sub(n.at) <= n.ttl() {
			kept = append(kept, n)
		}
	}
	m.notices = kept
}

func (m *Model) noticeRows() int {
	if len(m.notices) > maxNotices {
		return maxNotices
	}
	return len(m.notices)
}

// bodyHeight 返回主体区域高度，通知队列出现时自动压缩主体，避免遮挡内容。
func (m *Model) bodyHeight() int {
	height := m.height - 4 - m.noticeRows()
	if height < 3 {
		height = 3
	}
	return height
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

// PersistConfig 在退出前把内存中的配置再落盘一次，确保最后一次改动不会丢失。
func (m *Model) PersistConfig() {
	m.saveConfig()
}

func (m *Model) rebuildClient() error {
	client, err := api.NewClient(api.Options{
		BaseURL:   m.cfg.BaseURL(),
		UserAgent: m.cfg.UserAgent,
		Proxy:     m.cfg.EffectiveProxy(),
	})
	if err != nil {
		return fmt.Errorf("重建 API 客户端: %w", err)
	}
	if m.cfg.Token != "" {
		client.SetToken(m.cfg.Token)
	}
	m.attachAuth(client)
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
	m.expireNotices()
}

func (m *Model) currentWork() (api.Work, bool) {
	if m.cursor >= 0 && m.cursor < len(m.works) {
		return m.works[m.cursor], true
	}
	return api.Work{}, false
}

// addTargetWork 返回当前页面收藏动作的目标作品。
func (m *Model) addTargetWork() (api.Work, bool) {
	if m.nowPlaying {
		if id := m.npWork(m.player.Snapshot()); id != 0 {
			return api.Work{ID: id}, true
		}
		return api.Work{}, false
	}
	if m.mode == modeDetail && m.detail.ID != 0 {
		return m.detail, true
	}
	if m.mode == modeRadio && m.radioCurrent.ID != 0 {
		return m.radioCurrent, true
	}
	return m.currentWork()
}

// pickerRows 返回收藏面板可同时展示的播放列表行数。
func (m *Model) pickerRows() int {
	rows := m.bodyHeight() - 3
	if rows < 1 {
		rows = 1
	}
	return rows
}

// openPlaylistPicker 打开收藏面板，同时异步查询该作品已在哪些播放列表里。
func (m *Model) openPlaylistPicker(work api.Work) tea.Cmd {
	m.picking = true
	m.pickCursor = 0
	m.pickOffset = 0
	m.pickTarget = work
	m.pickMembers = map[string]bool{}
	cmds := []tea.Cmd{m.checkWorkInPlaylistsCmd(work.ID)}
	if len(m.playlists) == 0 {
		m.loading = true
		cmds = append(cmds, m.loadPlaylistsCmd())
	}
	return tea.Batch(cmds...)
}

// addToDefaultPlaylist 把作品直接加入账户的默认播放列表，
// 未设置默认列表时退化为手动选择面板。
func (m *Model) addToDefaultPlaylist(work api.Work) tea.Cmd {
	m.loading = true
	m.setStatus("正在加入默认播放列表 " + api.FormatWorkID(work.ID) + "…")
	return m.favoriteDefaultCmd(work)
}

// markWantToListen 通过 review 接口把作品标记为「想听」，与播放列表收藏是两件事。
func (m *Model) markWantToListen(work api.Work) tea.Cmd {
	if work.Progress != nil && *work.Progress == api.ProgressMarked {
		m.setStatus(api.FormatWorkID(work.ID) + " 已标记为「想听」")
		return nil
	}
	marked := api.ProgressMarked
	m.patchWorks(work.ID, func(w *api.Work) {
		p := marked
		w.Progress = &p
	})
	if m.detail.ID == work.ID {
		p := marked
		m.detail.Progress = &p
	}
	m.loading = true
	return m.markProgressCmd(work.ID, marked)
}

// playlistKey 处理作品相关快捷键：a 加入默认播放列表，A 标记想听，ctrl+a 手动选择列表。
func (m *Model) playlistKey(key string) tea.Cmd {
	work, ok := m.addTargetWork()
	if !ok {
		m.setToast("没有选中作品")
		return nil
	}
	if cmd := m.gateAPI(func() tea.Cmd { return m.playlistKey(key) }); cmd != nil {
		return cmd
	}
	if !m.client.HasToken() {
		m.setToast("该操作需要先登录（按 9）")
		return nil
	}
	switch key {
	case "A":
		return m.markWantToListen(work)
	case "ctrl+a":
		return m.openPlaylistPicker(work)
	}
	return m.addToDefaultPlaylist(work)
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

// setWorks 记录完整列表并应用当前筛选条件，m.works 始终是用于展示的子集。
func (m *Model) setWorks(works []api.Work) {
	m.allWorks = works
	m.applyFilter()
}

// applyFilter 按当前筛选词重建可见列表，保持光标与偏移在合法范围。
func (m *Model) applyFilter() {
	m.filter = strings.TrimSpace(m.filter)
	if m.filter == "" {
		m.works = m.allWorks
	} else {
		filtered := make([]api.Work, 0, len(m.allWorks))
		for _, work := range m.allWorks {
			if fuzzyMatchWork(work, m.filter) {
				filtered = append(filtered, work)
			}
		}
		m.works = filtered
	}
	if m.cursor >= len(m.works) {
		m.cursor = len(m.works) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	m.ensureVisible()
	m.coverLines = nil
	m.refreshCover()
}

// patchWorks 同步更新可见列表与完整列表中的同一作品，避免筛选态下数据不一致。
func (m *Model) patchWorks(id uint32, fn func(*api.Work)) {
	for i := range m.works {
		if m.works[i].ID == id {
			fn(&m.works[i])
		}
	}
	for i := range m.allWorks {
		if m.allWorks[i].ID == id {
			fn(&m.allWorks[i])
		}
	}
}

// fuzzyMatchWork 对编号、标题、社团与标签做模糊子序列匹配。
func fuzzyMatchWork(work api.Work, query string) bool {
	var b strings.Builder
	b.WriteString(api.FormatWorkID(work.ID))
	b.WriteString(" ")
	b.WriteString(work.DisplayTitle())
	b.WriteString(" ")
	b.WriteString(work.CircleName())
	for _, tag := range work.Tags {
		b.WriteString(" ")
		b.WriteString(tag.Name)
	}
	for _, va := range work.VaNames() {
		b.WriteString(" ")
		b.WriteString(va)
	}
	return fuzzySubsequence(strings.ToLower(b.String()), strings.ToLower(query))
}

func fuzzySubsequence(haystack, needle string) bool {
	needles := []rune(needle)
	if len(needles) == 0 {
		return true
	}
	index := 0
	for _, r := range haystack {
		if index < len(needles) && r == needles[index] {
			index++
		}
	}
	return index == len(needles)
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

// rowHeight 返回列表中单条作品占用的行数：开启封面时用两行同时展示缩略图与信息。
func (m *Model) rowHeight() int {
	if m.coverOn && m.width >= 72 {
		return 2
	}
	return 1
}

func (m *Model) listRows() int {
	body := m.bodyHeight() - 1
	if body < 3 {
		body = 3
	}
	rows := (body - 2) / m.rowHeight()
	if rows < 1 {
		rows = 1
	}
	return rows
}

// coverMaxCells 返回当前视图下封面可用的最大单元格宽高。
func (m *Model) coverMaxCells() (int, int) {
	switch m.mode {
	case modeDetail:
		if m.width >= 90 && m.showCoverInDetail {
			return m.detailCoverWidth(), m.coverHeightBudget(26, 15)
		}
		return 34, 12
	default:
		if m.width >= 90 && m.coverOn {
			return 40, m.coverHeightBudget(26, 12)
		}
		return 34, 12
	}
}

// detailCoverWidth 返回详情页右侧信息栏宽度，宽屏时给封面留出更大画幅。
func (m *Model) detailCoverWidth() int {
	if m.width >= 120 {
		return 52
	}
	return 46
}

// coverHeightBudget 把侧栏里除文字外剩余的纵向空间尽量交给封面，
// 在不挤压信息行的前提下提高封面的像素密度。
func (m *Model) coverHeightBudget(maxRows, reserved int) int {
	rows := m.bodyHeight() - 3 - reserved
	if rows < 8 {
		rows = 8
	}
	if rows > maxRows {
		rows = maxRows
	}
	return rows
}

// npCoverMaxCells 返回播放页封面可用的最大单元格宽高。
func (m *Model) npCoverMaxCells() (int, int) {
	maxW := 42
	if m.width < 90 {
		if inner := m.width - 2; inner < maxW {
			maxW = inner
		}
		return maxW, 12
	}
	return maxW, m.coverHeightBudget(30, 9)
}

func (m *Model) refreshCover() {
	if !m.coverOn {
		m.coverLines = nil
		m.coverID = 0
		return
	}
	id := uint32(0)
	if m.mode == modeDetail && m.detail.ID != 0 {
		id = m.detail.ID
	} else if work, ok := m.currentWork(); ok {
		id = work.ID
	}
	if id == 0 {
		m.coverLines = nil
		m.coverID = 0
		return
	}
	img, cached := m.covers.Get(id)
	if !cached {
		if m.coverID != id {
			m.coverLines = nil
			m.coverID = 0
		}
		return
	}
	maxW, maxH := m.coverMaxCells()
	w, h := coverFitCells(img, maxW, maxH)
	if m.coverID == id && m.coverW == w && m.coverH == h && m.coverLines != nil {
		return
	}
	m.coverID = id
	m.coverW, m.coverH = w, h
	m.coverLines = renderHalfBlocks(img, w, h)
}

func (m *Model) resetList(source listSource, title string) {
	m.listSource = source
	m.listTitle = title
	m.cursor = 0
	m.offset = 0
	m.works = nil
	m.allWorks = nil
	m.filter = ""
	m.filtering = false
	m.filterInput.SetValue("")
	m.pagination = api.Pagination{}
}

func (m *Model) startSearch(keyword string) tea.Cmd {
	run := func() tea.Cmd {
		m.search.Keyword = keyword
		m.listReturn = modeBrowse
		m.resetList(sourceSearch, "搜索："+keyword)
		m.query.Page = 1
		m.page = 1
		m.loading = true
		return m.loadWorksCmd(sourceSearch, 1)
	}
	if cmd := m.gateAPI(run); cmd != nil {
		return cmd
	}
	return run()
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
		if !audioFileKind(file) {
			continue
		}
		queue = append(queue, player.Track{
			WorkID:   work.ID,
			Index:    i,
			Path:     file.Path,
			Title:    file.Title,
			URL:      file.URL,
			Hash:     file.Hash,
			Subtitle: file.Subtitle,
			Duration: file.Duration,
		})
	}
	return queue
}

// attachSubtitles 为音轨匹配字幕来源：优先使用节点自带字幕，
// 其次尝试同目录下同名或就近的 .vtt/.srt/.lrc 文本节点。
func attachSubtitles(files []api.TrackFile) {
	var candidates []api.TrackFile
	for _, file := range files {
		if subtitleFileKind(file) {
			candidates = append(candidates, file)
		}
	}
	if len(candidates) == 0 {
		return
	}
	for i := range files {
		if !audioFileKind(files[i]) || files[i].Subtitle != "" {
			continue
		}
		if src := nearestSubtitle(files[i], candidates); src != "" {
			files[i].Subtitle = src
		}
	}
}

// 文件类型以扩展名为准：扩展名缺失时才回退到节点类型。
var (
	audioExts    = []string{".mp3", ".wav", ".flac", ".m4a", ".aac", ".ogg", ".opus", ".wma", ".ape", ".aiff", ".aif", ".mka", ".amr"}
	subtitleExts = []string{".lrc", ".srt", ".vtt", ".ass", ".ssa", ".sub", ".smi"}
	imageExts    = []string{".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".tif", ".tiff"}
	videoExts    = []string{".mp4", ".mkv", ".avi", ".mov", ".webm", ".flv", ".wmv", ".m4v"}
	docExts      = []string{".txt", ".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".md", ".csv", ".json", ".rtf", ".epub"}
)

// fileExtOf 取文件路径（其次标题）的小写扩展名，没有扩展名时返回空串。
func fileExtOf(file api.TrackFile) string {
	for _, name := range []string{file.Path, file.Title} {
		if ext := strings.ToLower(filepathExt(name)); ext != "" {
			return ext
		}
	}
	return ""
}

func extIn(ext string, list []string) bool {
	for _, item := range list {
		if item == ext {
			return true
		}
	}
	return false
}

// trackCategoryOfExt 按扩展名归类，无法识别时返回 false。
func trackCategoryOfExt(ext string) (int, bool) {
	switch {
	case extIn(ext, audioExts):
		return trackCatAudio, true
	case extIn(ext, subtitleExts):
		return trackCatSubtitle, true
	case extIn(ext, imageExts):
		return trackCatImage, true
	case extIn(ext, docExts):
		return trackCatDocument, true
	case extIn(ext, videoExts):
		return trackCatOther, true
	}
	return 0, false
}

func audioFileKind(file api.TrackFile) bool {
	return trackCategoryOf(file) == trackCatAudio
}

func subtitleFileKind(file api.TrackFile) bool {
	if file.URL == "" {
		return false
	}
	return trackCategoryOf(file) == trackCatSubtitle
}

func nearestSubtitle(audio api.TrackFile, candidates []api.TrackFile) string {
	dir := dirOf(audio.Path)
	base := strings.TrimSuffix(filepathBase(audio.Path), filepathExt(audio.Path))
	var best string
	bestScore := -1
	for _, cand := range candidates {
		if cand.URL == "" {
			continue
		}
		score := 0
		if dirOf(cand.Path) == dir {
			score += 2
		}
		candBase := strings.TrimSuffix(filepathBase(cand.Path), filepathExt(cand.Path))
		if base != "" && candBase != "" && (strings.HasPrefix(candBase, base) || strings.HasPrefix(base, candBase)) {
			score += 4
		}
		if score > bestScore {
			bestScore = score
			best = cand.URL
		}
	}
	return best
}

func filepathBase(path string) string {
	if idx := strings.LastIndex(path, "/"); idx >= 0 {
		return path[idx+1:]
	}
	return path
}

func filepathExt(path string) string {
	base := filepathBase(path)
	if idx := strings.LastIndex(base, "."); idx >= 0 {
		return base[idx:]
	}
	return ""
}

func subtitleKeyOf(track player.Track) string {
	return fmt.Sprintf("%d|%s", track.WorkID, track.Path)
}

// indexOfTrack 在播放队列中查找与给定音轨匹配的位置，用于登录恢复后继续播放。
func (m *Model) indexOfTrack(track player.Track) int {
	for i, item := range m.queue {
		if item.WorkID == track.WorkID && item.Index == track.Index {
			return i
		}
	}
	return -1
}

func (m *Model) playQueueAt(idx int, start time.Duration) tea.Cmd {
	if idx < 0 || idx >= len(m.queue) {
		return nil
	}
	m.queueIdx = idx
	track := m.queue[idx]
	work, _ := m.currentWork()
	if work.ID != track.WorkID {
		work = api.Work{}
		if m.radioCurrent.ID == track.WorkID {
			work = m.radioCurrent
		} else if cached, ok := m.cachedWork(track.WorkID); ok {
			work = cached
		}
	}
	m.playLabel = api.FormatWorkID(track.WorkID)
	if title := work.DisplayTitle(); title != "" {
		m.playLabel += " " + title
	}
	// 立即切到播放页并展示缓冲状态，真正的下载与解码放到后台执行，避免界面卡住。
	prev := m.nowPlaying
	m.nowPlaying = true
	m.npTitle = track.Title
	if m.npTitle == "" {
		m.npTitle = track.Path
	}
	m.npCoverID = 0
	m.npCoverW, m.npCoverH = 0, 0
	m.npCoverLines = nil
	m.npWorkID = track.WorkID
	m.playSeq++
	m.setStatus("正在缓冲 " + m.npTitle + " …")
	return tea.Batch(
		m.playTrackCmd(track, start, prev, m.playSeq),
		m.prepareSubtitle(track),
		m.ensurePlayingCoverFor(track.WorkID),
		m.ensureNeighborsFor(track.WorkID),
	)
}

// playTrackCmd 在后台完成加载与播放，结果通过 playStartedMsg 回传。
func (m *Model) playTrackCmd(track player.Track, start time.Duration, prev bool, seq uint64) tea.Cmd {
	p := m.player
	return func() tea.Msg {
		return playStartedMsg{track: track, start: start, prev: prev, seq: seq, err: p.Play(track, start)}
	}
}

// prepareSubtitle 在开始播放时加载当前音轨对应的字幕。
func (m *Model) prepareSubtitle(track player.Track) tea.Cmd {
	key := subtitleKeyOf(track)
	m.subtitleKey = key
	m.subtitle = nil
	if track.Subtitle == "" {
		return nil
	}
	if cached, ok := m.subtitles[key]; ok {
		m.subtitle = cached
		return nil
	}
	return m.loadSubtitleCmd(key, track.Subtitle)
}

// npWork 返回播放页应展示封面的作品 ID：缓冲阶段取点播目标，其余取播放器当前音轨。
func (m *Model) npWork(snap player.Snapshot) uint32 {
	if m.npWorkID != 0 {
		return m.npWorkID
	}
	return snap.Track.WorkID
}

// hasPlayback 判断是否存在可回到播放页的内容：点播缓冲阶段或播放器已载入音轨。
// 播放器 Stop 会清空音轨，因此停止后这里返回 false，避免打开空白播放页。
func (m *Model) hasPlayback(snap player.Snapshot) bool {
	return m.npTitle != "" || m.npWork(snap) != 0
}

// ensurePlayingCover 在播放页打开时补齐当前作品的封面，避免重复请求。
func (m *Model) ensurePlayingCover() tea.Cmd {
	return m.ensurePlayingCoverFor(m.npWork(m.player.Snapshot()))
}

// ensurePlayingCoverFor 按作品 ID 补齐播放页封面，供缓冲阶段提前加载。
func (m *Model) ensurePlayingCoverFor(id uint32) tea.Cmd {
	if id == 0 || !m.coverOn {
		return nil
	}
	maxW, maxH := m.npCoverMaxCells()
	if img, ok := m.covers.Get(id); ok {
		w, h := coverFitCells(img, maxW, maxH)
		if m.npCoverID == id && m.npCoverW == w && m.npCoverH == h && len(m.npCoverLines) > 0 {
			return nil
		}
		m.npCoverID = id
		m.npCoverW, m.npCoverH = w, h
		m.npCoverLines = renderHalfBlocks(img, w, h)
		return nil
	}
	if m.npLoadingID == id {
		return nil
	}
	m.npLoadingID = id
	return m.loadCoverCmd(id)
}

// thumbCellsW/thumbCellsH 是列表缩略图的固定尺寸，保证每行宽度一致。
const (
	thumbCellsW = 6
	thumbCellsH = 2
)

func (m *Model) thumbOf(workID uint32) []string {
	if !m.coverOn || m.width < 72 {
		return nil
	}
	return m.thumbs[workID]
}

// rememberThumb 缓存列表缩略图，供滚动时复用。
func (m *Model) rememberThumb(workID uint32, img image.Image) {
	if img == nil {
		return
	}
	if len(m.thumbs) > 512 {
		m.thumbs = map[uint32][]string{}
	}
	m.thumbs[workID] = renderThumb(img, thumbCellsW, thumbCellsH)
}

// ensureListCovers 逐个补齐当前可见作品的封面，用节流方式避免一次性发起大量请求。
func (m *Model) ensureListCovers() tea.Cmd {
	if !m.coverOn || m.nowPlaying || m.width < 72 || m.loading {
		return nil
	}
	switch m.mode {
	case modeBrowse, modeReviews, modePlaylistWorks:
	default:
		return nil
	}
	end := m.offset + m.listRows()
	if end > len(m.works) {
		end = len(m.works)
	}
	for i := m.offset; i < end; i++ {
		id := m.works[i].ID
		if id == 0 {
			continue
		}
		if _, ok := m.thumbs[id]; ok {
			continue
		}
		if m.thumbQueue[id] {
			continue
		}
		if img, ok := m.covers.Get(id); ok {
			m.rememberThumb(id, img)
			continue
		}
		m.thumbQueue[id] = true
		return m.loadCoverCmd(id)
	}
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

// SetSetupRequired 标记启动时需要用户先完成配置（首次运行或配置不合法）。
func (m *Model) SetSetupRequired(required bool) {
	m.setupRequired = required
	if required {
		m.apiReady = false
		if len(m.configProblems) > 0 {
			m.setupReason = setupReasonInvalid
		} else if m.setupReason != setupReasonUnreachable {
			m.setupReason = setupReasonFirst
		}
	}
}

// SetConfigProblems 记录配置校验发现的问题，供设置页展示。
func (m *Model) SetConfigProblems(problems []string) {
	m.configProblems = problems
	if len(problems) > 0 && m.setupRequired {
		m.setupReason = setupReasonInvalid
	}
}

// SetSysProxy 记录启动时探测到的系统代理，用于设置页展示与重新探测。
func (m *Model) SetSysProxy(proxy string) {
	m.sysProxy = proxy
}

// SetStartupNotice 记录启动时的一条成功提示（例如已自动启用系统代理）。
func (m *Model) SetStartupNotice(text string) {
	m.startupNotice = text
}

// SetProxyNotice 记录系统代理不可用的原因，在设置页常驻展示。
func (m *Model) SetProxyNotice(text string) {
	m.proxyNotice = text
}

func (m *Model) ctx() context.Context {
	return context.Background()
}

// 音轨分类：详情页按音频 / 字幕 / 图片 / 文档分组展示。
const (
	trackCatAudio = iota
	trackCatSubtitle
	trackCatImage
	trackCatDocument
	trackCatOther
	trackCatTotal
)

var trackCatLabels = [trackCatTotal]string{"音频", "字幕", "图片", "文档", "其他"}

func trackCategoryOf(file api.TrackFile) int {
	if cat, ok := trackCategoryOfExt(fileExtOf(file)); ok {
		return cat
	}
	switch file.Kind {
	case api.NodeImage:
		return trackCatImage
	case api.NodeText, api.NodeOther:
		return trackCatDocument
	case api.NodeVideo:
		return trackCatOther
	}
	// 扩展名与节点类型都缺失时按音频处理，保持旧数据的可播放性。
	return trackCatAudio
}

// trackCounts 统计各类文件数量，供分类标签栏展示。
func (m *Model) trackCounts() [trackCatTotal]int {
	var counts [trackCatTotal]int
	for _, file := range m.tracks {
		counts[trackCategoryOf(file)]++
	}
	return counts
}

// trackView 返回当前分类下可见的文件列表。
func (m *Model) trackView() []api.TrackFile {
	if len(m.tracks) == 0 {
		return nil
	}
	return filterTracks(m.tracks, m.trackFilter)
}

// filterTracks 按分类筛选音轨，filter 为负表示全部。
func filterTracks(files []api.TrackFile, filter int) []api.TrackFile {
	if filter < 0 || filter >= trackCatTotal {
		return files
	}
	view := make([]api.TrackFile, 0, len(files))
	for _, file := range files {
		if trackCategoryOf(file) == filter {
			view = append(view, file)
		}
	}
	return view
}

// radioTrackView 返回随心听当前作品在所选分类下的音轨列表。
func (m *Model) radioTrackView() []api.TrackFile {
	return filterTracks(m.radioTracks, m.radioFilter)
}

// radioTrackCounts 统计随心听当前作品各类音轨数量。
func (m *Model) radioTrackCounts() [trackCatTotal]int {
	var counts [trackCatTotal]int
	for _, file := range m.radioTracks {
		counts[trackCategoryOf(file)]++
	}
	return counts
}

// cycleRadioTrackFilter 在「全部 + 五类」之间循环切换随心听音轨分类。
func (m *Model) cycleRadioTrackFilter(delta int) {
	total := trackCatTotal + 1
	index := m.radioFilter + 1
	if index < 0 || index >= total {
		index = 0
	}
	index = (index + delta + total) % total
	m.radioFilter = index - 1
	m.radioCursor = 0
	m.radioOffset = 0
}

// cycleTrackFilter 在「全部 + 五类」之间循环切换，并把光标与偏移复位。
func (m *Model) cycleTrackFilter(delta int) {
	total := trackCatTotal + 1
	index := m.trackFilter + 1
	if index < 0 || index >= total {
		index = 0
	}
	index = (index + delta + total) % total
	m.trackFilter = index - 1
	m.trackCursor = 0
	m.trackOffset = 0
}

// trackFilterLabel 返回当前分类名称，-1 表示全部。
func (m *Model) trackFilterLabel() string {
	if m.trackFilter < 0 || m.trackFilter >= trackCatTotal {
		return "全部"
	}
	return trackCatLabels[m.trackFilter]
}

// shuffleWorks 打乱候选作品顺序，供随心听使用。
func shuffleWorks(works []api.Work) []api.Work {
	out := make([]api.Work, len(works))
	copy(out, works)
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// radioPlayNext 加载随心听队列中的下一部作品并自动播放；候选耗尽时重新抽取。
func (m *Model) radioPlayNext() tea.Cmd {
	return m.radioLoadNext(true)
}

// radioLoadNext 加载队列中的下一部作品；auto 为真时加载完成后立即播放，
// 否则只展示作品信息与音轨列表，等待用户挑选音轨。
func (m *Model) radioLoadNext(auto bool) tea.Cmd {
	if !m.radio {
		return nil
	}
	m.radioAutoPlay = auto
	if m.radioIdx >= len(m.radioQueue) {
		return m.radioStartCmd()
	}
	work := m.radioQueue[m.radioIdx]
	m.radioIdx++
	m.radioCurrent = work
	m.radioTracks = nil
	m.radioCursor = 0
	m.radioOffset = 0
	m.radioFilter = -1
	m.radioSubtitle = nil
	m.radioSubtitleKey = ""
	m.radioSubtitleLoading = false
	m.radioPending = true
	m.loading = true
	if auto {
		m.setStatus("随心听：正在加载《" + work.DisplayTitle() + "》")
	} else {
		m.setStatus("随心听：随机挑选了《" + work.DisplayTitle() + "》，选择音轨后按 enter 播放")
	}
	return m.loadDetailCmd(work.ID)
}

// firstAudioTrackIndex 返回当前分类视图中第一条可播放音频的位置。
func (m *Model) firstAudioTrackIndex() int {
	view := m.radioTrackView()
	for i, file := range view {
		if audioFileKind(file) && file.URL != "" {
			return i
		}
	}
	return 0
}

// radioCursorForTrack 在随心听当前分类视图中定位指定音轨。
func (m *Model) radioCursorForTrack(path, title string) int {
	view := m.radioTrackView()
	for i, file := range view {
		if file.Path == path && file.Title == title {
			return i
		}
	}
	return 0
}

// radioSelectedHasSubtitle 判断随心听页选中的音轨是否带字幕来源。
func (m *Model) radioSelectedHasSubtitle() bool {
	view := m.radioTrackView()
	if m.radioCursor < 0 || m.radioCursor >= len(view) {
		return false
	}
	file := view[m.radioCursor]
	return audioFileKind(file) && file.Subtitle != ""
}

// ensureRadioSubtitle 为随心听页选中的音轨加载字幕预览，无字幕时清空。
func (m *Model) ensureRadioSubtitle() tea.Cmd {
	view := m.radioTrackView()
	if m.radioCursor < 0 || m.radioCursor >= len(view) {
		m.radioSubtitle = nil
		m.radioSubtitleKey = ""
		m.radioSubtitleLoading = false
		return nil
	}
	file := view[m.radioCursor]
	if !audioFileKind(file) || file.Subtitle == "" {
		m.radioSubtitle = nil
		m.radioSubtitleKey = ""
		m.radioSubtitleLoading = false
		return nil
	}
	key := fmt.Sprintf("%d|%s", m.radioCurrent.ID, file.Path)
	if key == m.radioSubtitleKey {
		return nil
	}
	m.radioSubtitleKey = key
	if cached, ok := m.subtitles[key]; ok && cached != nil {
		m.radioSubtitle = cached
		m.radioSubtitleLoading = false
		return nil
	}
	m.radioSubtitle = nil
	m.radioSubtitleLoading = true
	return m.loadRadioSubtitleCmd(key, file.Subtitle)
}

// radioStop 关闭随心听，不影响当前播放。
func (m *Model) radioStop() {
	m.radio = false
	m.radioPending = false
	m.radioQueue = nil
	m.radioIdx = 0
	m.radioCurrent = api.Work{}
	m.radioTracks = nil
	m.radioCursor = 0
	m.radioOffset = 0
	m.radioAutoPlay = false
	m.radioSubtitle = nil
	m.radioSubtitleKey = ""
	m.radioSubtitleLoading = false
	m.setStatus("随心听已关闭")
}

// ensureNeighborsFor 按作品 ID 拉取相似推荐，已加载过则跳过。
func (m *Model) ensureNeighborsFor(id uint32) tea.Cmd {
	if id == 0 {
		return nil
	}
	if m.npNeighborsFor == id && len(m.npNeighbors) > 0 {
		return nil
	}
	m.npNeighbors = nil
	m.npNeighborCursor = 0
	return m.neighborsCmd(id)
}

// taxItem 是分类页统一展示的一行：标签 / 社团 / 声优共用。
type taxItem struct {
	id    string
	name  string
	count uint64
}

var taxKindLabels = [3]string{"标签", "社团", "声优"}

// taxItems 返回当前分组经过本地过滤后的条目列表。
func (m *Model) taxItems() []taxItem {
	var all []taxItem
	switch m.taxKind {
	case 0:
		for _, tag := range m.taxTags {
			all = append(all, taxItem{id: fmt.Sprintf("%d", tag.ID), name: tag.DisplayName(m.cfg.Locale), count: tag.Count})
		}
	case 1:
		for _, circle := range m.taxCircles {
			all = append(all, taxItem{id: circle.ID.String(), name: circle.Name, count: circle.Count})
		}
	default:
		for _, va := range m.taxVas {
			all = append(all, taxItem{id: va.ID.String(), name: va.Name, count: va.Count})
		}
	}
	query := strings.ToLower(strings.TrimSpace(m.taxFilter))
	if query == "" {
		return all
	}
	items := make([]taxItem, 0, len(all))
	for _, item := range all {
		if fuzzySubsequence(strings.ToLower(item.name+" "+item.id), query) {
			items = append(items, item)
		}
	}
	return items
}

// taxRawCount 返回当前分组未经过滤的条目总数。
func (m *Model) taxRawCount() int {
	switch m.taxKind {
	case 0:
		return len(m.taxTags)
	case 1:
		return len(m.taxCircles)
	default:
		return len(m.taxVas)
	}
}

// clampTaxCursor 在切换分组或过滤后把光标收敛到合法范围。
func (m *Model) clampTaxCursor() {
	items := m.taxItems()
	if m.taxCursor >= len(items) {
		m.taxCursor = len(items) - 1
	}
	if m.taxCursor < 0 {
		m.taxCursor = 0
	}
	m.ensureTaxVisible()
}

// clearTaxFilter 清空分类页的本地过滤，并把光标移回顶部。
func (m *Model) clearTaxFilter() {
	m.taxFilter = ""
	m.taxFilterPrev = ""
	m.taxFilterInput.SetValue("")
	m.taxCursor = 0
	m.taxOffset = 0
	m.clampTaxCursor()
	m.setStatus("已清除分类筛选")
}

// taxRows 返回分类列表一屏可容纳的行数（预留标题与分类标签行）。
func (m *Model) taxRows() int {
	rows := m.bodyHeight() - 5
	if rows < 1 {
		rows = 1
	}
	return rows
}

func (m *Model) ensureTaxVisible() {
	rows := m.taxRows()
	if m.taxCursor < m.taxOffset {
		m.taxOffset = m.taxCursor
	}
	if m.taxCursor >= m.taxOffset+rows {
		m.taxOffset = m.taxCursor - rows + 1
	}
	if m.taxOffset < 0 {
		m.taxOffset = 0
	}
}
