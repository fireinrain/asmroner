package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"net/url"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fireinrain/asmroner/internal/api"
	"github.com/fireinrain/asmroner/internal/player"
)

type worksLoadedMsg struct {
	seq        int
	source     listSource
	works      []api.Work
	pagination api.Pagination
	err        error
	keyword    string
}

type detailLoadedMsg struct {
	seq    int
	work   api.Work
	tracks []api.TrackFile
	err    error
	warn   string
}

type playlistsLoadedMsg struct {
	seq       int
	playlists []api.Playlist
	err       error
}

type reviewsLoadedMsg struct {
	seq   int
	works []api.Work
	err   error
}

type coverLoadedMsg struct {
	seq int
	id  uint32
	img image.Image
	err error
}

type subtitleLoadedMsg struct {
	seq   int
	key   string
	track *subtitleTrack
	err   error
}

type radioSubtitleLoadedMsg struct {
	seq   int
	key   string
	track *subtitleTrack
	err   error
}

type registrationStatusMsg struct {
	open bool
	err  error
}

type loginDoneMsg struct {
	token      string
	user       api.User
	name       string
	background bool
	err        error
}

type loginRequiredMsg struct {
	name    string
	expired bool
}

type authExpiredMsg struct{}

type authFailedMsg struct {
	guest bool
	err   error
}

type playStartedMsg struct {
	track player.Track
	start time.Duration
	prev  bool
	seq   uint64
	err   error
}

type playerEventMsg struct {
	ev player.Event
}

type tickMsg struct{}

var errNoDefaultPlaylist = errors.New("当前账户没有默认收藏夹")

type workInPlaylistsMsg struct {
	seq     int
	workID  uint32
	members map[string]bool
	err     error
}

type defaultPlaylistMsg struct {
	playlist api.Playlist
	workID   uint32
	err      error
}

type playlistAddMsg struct {
	playlistID   string
	playlistName string
	workID       uint32
	created      bool
	err          error
}

type actionDoneMsg struct {
	message string
	err     error
}

func tickCmd() tea.Cmd {
	return tea.Tick(400*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

func waitPlayerEvent(ch <-chan player.Event) tea.Cmd {
	return func() tea.Msg {
		return playerEventMsg{ev: <-ch}
	}
}

func waitAuthEvent(ch <-chan struct{}) tea.Cmd {
	return func() tea.Msg {
		<-ch
		return authExpiredMsg{}
	}
}

func (m *Model) loadWorksCmd(source listSource, page int) tea.Cmd {
	m.seq++
	seq := m.seq
	query := m.query
	query.Page = page
	filter := m.search
	playlistID := m.playlistID
	reviewFilter := m.reviewFilter
	tagID := m.tagID
	circleID := m.circleID
	vaID := m.vaID
	neighborID := m.neighborID
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var (
			works      []api.Work
			pagination api.Pagination
			err        error
		)
		switch source {
		case sourceSearch:
			var result api.WorkPage
			result, err = client.Search(ctx, filter.Build(), query)
			works, pagination = result.Works, result.Pagination
		case sourcePlaylist:
			var result api.PlaylistWorks
			result, err = client.PlaylistWorks(ctx, playlistID, page, query.PageSize)
			works, pagination = result.Works, result.Pagination
		case sourceReviews:
			var result api.WorkPage
			result, err = client.Reviews(ctx, page, query.PageSize, reviewFilter)
			works, pagination = result.Works, result.Pagination
		case sourceTag:
			var result api.WorkPage
			result, err = client.TagWorks(ctx, tagID, query)
			works, pagination = result.Works, result.Pagination
		case sourceCircle:
			var result api.WorkPage
			result, err = client.CircleWorks(ctx, circleID, query)
			works, pagination = result.Works, result.Pagination
		case sourceVA:
			var result api.WorkPage
			result, err = client.VaWorks(ctx, vaID, query)
			works, pagination = result.Works, result.Pagination
		case sourcePopular:
			var result api.WorkPage
			result, err = client.Popular(ctx, filter.Keyword, page, query.PageSize)
			works, pagination = result.Works, result.Pagination
		case sourceNeighbors:
			var result api.WorkPage
			result, err = client.ItemNeighbors(ctx, neighborID, filter.Keyword)
			works, pagination = result.Works, result.Pagination
		default:
			var result api.WorkPage
			result, err = client.ListWorks(ctx, query)
			works, pagination = result.Works, result.Pagination
		}
		return worksLoadedMsg{seq: seq, source: source, works: works, pagination: pagination, err: err, keyword: filter.Keyword}
	}
}

type taxonomyLoadedMsg struct {
	tags    []api.Tag
	circles []api.Circle
	vas     []api.Va
	err     error
}

type neighborsLoadedMsg struct {
	workID uint32
	seq    uint64
	works  []api.Work
	err    error
}

type radioReadyMsg struct {
	works []api.Work
	err   error
	auto  bool
}

// loadRecentCmd 从本地 history 读取最近播放，未登录时同样可用。
func (m *Model) loadRecentCmd() tea.Cmd {
	m.seq++
	seq := m.seq
	st := m.store
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		works, err := st.PlayedWorks(ctx, 60)
		return worksLoadedMsg{seq: seq, source: sourceRecent, works: works, err: err}
	}
}

// loadTaxonomyCmd 拉取标签 / 社团 / 声优三个分类数据源。
func (m *Model) loadTaxonomyCmd() tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		tags, err := client.Tags(ctx)
		if err != nil {
			return taxonomyLoadedMsg{err: err}
		}
		circles, err := client.Circles(ctx)
		if err != nil {
			return taxonomyLoadedMsg{err: err}
		}
		vas, err := client.Vas(ctx)
		if err != nil {
			return taxonomyLoadedMsg{err: err}
		}
		return taxonomyLoadedMsg{tags: tags, circles: circles, vas: vas}
	}
}

// neighborsCmd 拉取当前作品的相似推荐，seq 用于丢弃过期结果。
func (m *Model) neighborsCmd(workID uint32) tea.Cmd {
	m.npNeighborSeq++
	seq := m.npNeighborSeq
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		page, err := client.ItemNeighbors(ctx, workID, "")
		return neighborsLoadedMsg{workID: workID, seq: seq, works: page.Works, err: err}
	}
}

// radioStartCmd 抽取一批作品作为随心听候选：登录用户优先用个性化推荐，
// 否则退回随机列表，保证访客也能使用。
func (m *Model) radioStartCmd() tea.Cmd {
	client := m.client
	uuid := m.user.RecommenderUUID
	auto := m.radioAutoPlay
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if uuid != "" {
			page, err := client.RecommendForUser(ctx, uuid, "", 1, 20)
			if err == nil && len(page.Works) > 0 {
				return radioReadyMsg{works: page.Works, auto: auto}
			}
			if err != nil && !api.IsUnauthorized(err) {
				return radioReadyMsg{err: err, auto: auto}
			}
		}
		query := api.DefaultWorkQuery()
		query.Order = api.SortRandom
		query.Seed = uint64(time.Now().UnixNano())
		query.PageSize = 20
		page, err := client.ListWorks(ctx, query)
		return radioReadyMsg{works: page.Works, err: err, auto: auto}
	}
}

// loadRadioSubtitleCmd 加载随心听页选中音轨的字幕预览。
func (m *Model) loadRadioSubtitleCmd(key, src string) tea.Cmd {
	m.radioSubtitleSeq++
	seq := m.radioSubtitleSeq
	client := m.client
	return func() tea.Msg {
		raw := src
		if u := subtitleRemoteURL(client.BaseURL(), src); u != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			data, err := client.GetBytes(ctx, u)
			if err != nil {
				return radioSubtitleLoadedMsg{seq: seq, key: key, err: err}
			}
			raw = string(data)
		}
		return radioSubtitleLoadedMsg{seq: seq, key: key, track: parseSubtitle(raw)}
	}
}

func (m *Model) loadDetailCmd(workID uint32) tea.Cmd {
	m.seq++
	seq := m.seq
	client := m.client
	store_ := m.store
	loggedIn := m.client.HasToken()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var work api.Work
		var err error
		if loggedIn {
			work, err = client.WorkDetail(ctx, workID)
		} else {
			work, err = client.WorkInfo(ctx, workID)
		}
		if err != nil {
			cached, ok, cacheErr := store_.CachedWork(ctx, workID)
			if cacheErr != nil {
				return detailLoadedMsg{seq: seq, err: err, warn: "读取作品缓存失败：" + cacheErr.Error()}
			}
			if ok {
				return detailLoadedMsg{seq: seq, work: cached}
			}
			return detailLoadedMsg{seq: seq, err: err}
		}
		warn := ""
		if cacheErr := store_.UpsertWorks(ctx, []api.Work{work}); cacheErr != nil {
			warn = "缓存作品失败：" + cacheErr.Error()
		}
		nodes, tracksErr := client.Tracks(ctx, workID)
		files := api.FlattenTracks(nodes)
		return detailLoadedMsg{seq: seq, work: work, tracks: files, err: tracksErr, warn: warn}
	}
}

func (m *Model) loadPlaylistsCmd() tea.Cmd {
	m.seq++
	seq := m.seq
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		page, err := client.Playlists(ctx, 1, 50, "all")
		return playlistsLoadedMsg{seq: seq, playlists: page.Playlists, err: err}
	}
}

func (m *Model) loadCoverCmd(workID uint32) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		data, err := client.FetchCover(ctx, workID)
		if err != nil {
			return coverLoadedMsg{id: workID, err: err}
		}
		img, err := decodeCover(data)
		if err != nil {
			return coverLoadedMsg{id: workID, err: err}
		}
		return coverLoadedMsg{id: workID, img: img}
	}
}

// loadSubtitleCmd 加载字幕：src 为 http(s) 地址时下载文本，否则视为字幕内容直接解析。
func (m *Model) loadSubtitleCmd(key, src string) tea.Cmd {
	m.subtitleSeq++
	seq := m.subtitleSeq
	client := m.client
	return func() tea.Msg {
		raw := src
		if u := subtitleRemoteURL(client.BaseURL(), src); u != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			data, err := client.GetBytes(ctx, u)
			if err != nil {
				return subtitleLoadedMsg{seq: seq, key: key, err: err}
			}
			raw = string(data)
		}
		return subtitleLoadedMsg{seq: seq, key: key, track: parseSubtitle(raw)}
	}
}

// subtitleRemoteURL 判断字幕来源是否为可下载地址，并补全站内相对路径。
func subtitleRemoteURL(base, src string) string {
	trimmed := strings.TrimSpace(src)
	if trimmed == "" || strings.Contains(trimmed, "\n") {
		return ""
	}
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		return trimmed
	}
	if !strings.HasPrefix(trimmed, "/") {
		return ""
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host + trimmed
}

func (m *Model) loginCmd(name, password string, background bool) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		result, err := client.Login(ctx, name, password)
		if err != nil {
			return loginDoneMsg{err: err, name: name, background: background}
		}
		return loginDoneMsg{token: result.Token, user: result.User, name: name, background: background}
	}
}

func (m *Model) registerCmd(name, password string) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		result, err := client.Register(ctx, name, password, "")
		if err != nil {
			return loginDoneMsg{err: err, name: name}
		}
		return loginDoneMsg{token: result.Token, user: result.User, name: name}
	}
}

func (m *Model) registrationStatusCmd() tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		open, err := client.RegistrationStatus(ctx)
		return registrationStatusMsg{open: open, err: err}
	}
}

func (m *Model) authBootstrapCmd() tea.Cmd {
	client := m.client
	token := client.Token()
	name := m.cfg.AccountName()
	guest := m.cfg.IsGuest()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		expired := false
		if token != "" {
			user, err := client.Me(ctx)
			switch {
			case err == nil:
				if user.Name == "" {
					user.Name = name
				}
				user.LoggedIn = true
				return loginDoneMsg{token: token, user: user, name: user.Name, background: true}
			case api.IsUnauthorized(err):
				expired = true
				client.SetToken("")
			default:
				return authFailedMsg{guest: guest, err: err}
			}
		}
		if guest {
			result, err := client.LoginGuest(ctx)
			if err != nil {
				return authFailedMsg{guest: true, err: err}
			}
			return loginDoneMsg{token: result.Token, user: result.User, name: api.GuestName, background: true}
		}
		return loginRequiredMsg{name: name, expired: expired}
	}
}

func (m *Model) updateReviewCmd(workID uint32, rating *uint8, text *string, progress *api.Progress) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := client.UpdateReview(ctx, api.ReviewUpdate{
			WorkID:     workID,
			Rating:     rating,
			ReviewText: text,
			Progress:   progress,
		})
		if err != nil {
			return actionDoneMsg{err: err}
		}
		return actionDoneMsg{message: "已更新评分/收听状态"}
	}
}

func (m *Model) addToPlaylistCmd(playlistID, playlistName string, workID uint32) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := client.AddPlaylistWorks(ctx, playlistID, []uint32{workID}); err != nil {
			return playlistAddMsg{playlistID: playlistID, playlistName: playlistName, workID: workID, err: err}
		}
		return playlistAddMsg{playlistID: playlistID, playlistName: playlistName, workID: workID}
	}
}

// checkWorkInPlaylistsCmd 查询作品已加入哪些播放列表，用于在收藏面板标注 ✓。
func (m *Model) checkWorkInPlaylistsCmd(workID uint32) tea.Cmd {
	m.pickSeq++
	seq := m.pickSeq
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		page, err := client.WorkExistStatus(ctx, workID, 1, 50)
		members := make(map[string]bool, len(page.Playlists))
		for _, p := range page.Playlists {
			members[p.ID] = true
		}
		return workInPlaylistsMsg{seq: seq, workID: workID, members: members, err: err}
	}
}

// favoriteDefaultCmd 把作品加入默认播放列表。
func (m *Model) favoriteDefaultCmd(work api.Work) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		playlist, err := client.DefaultMarkTargetPlaylist(ctx)
		if err != nil {
			return defaultPlaylistMsg{workID: work.ID, err: err}
		}
		if playlist.ID == "" {
			return defaultPlaylistMsg{workID: work.ID, err: errNoDefaultPlaylist}
		}
		if err := client.AddPlaylistWorks(ctx, playlist.ID, []uint32{work.ID}); err != nil {
			return defaultPlaylistMsg{playlist: playlist, workID: work.ID, err: err}
		}
		return defaultPlaylistMsg{playlist: playlist, workID: work.ID}
	}
}

// markProgressCmd 通过 review 接口设置收听状态（想听/在听/听过…）。
func (m *Model) markProgressCmd(workID uint32, progress api.Progress) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		p := progress
		if err := client.UpdateReview(ctx, api.ReviewUpdate{WorkID: workID, Progress: &p}); err != nil {
			return actionDoneMsg{err: err}
		}
		return actionDoneMsg{message: "已标记「" + progress.Label() + "」"}
	}
}

// createPlaylistWithWorkCmd 新建播放列表并直接放入作品，避免"先建后加"两步操作。
func (m *Model) createPlaylistWithWorkCmd(name string, workID uint32) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		id, err := client.CreatePlaylist(ctx, name, "", 0, []uint32{workID})
		if err != nil {
			return playlistAddMsg{workID: workID, err: err}
		}
		return playlistAddMsg{playlistID: id, playlistName: name, workID: workID, created: true}
	}
}

func (m *Model) removeFromPlaylistCmd(playlistID string, workID uint32) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := client.RemovePlaylistWorks(ctx, playlistID, []uint32{workID}); err != nil {
			return actionDoneMsg{err: err}
		}
		return actionDoneMsg{message: "已移出播放列表"}
	}
}

func (m *Model) createPlaylistCmd(name string) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		id, err := client.CreatePlaylist(ctx, name, "", 0, nil)
		if err != nil {
			return actionDoneMsg{err: err}
		}
		return actionDoneMsg{message: "已创建播放列表 " + id}
	}
}

func (m *Model) deletePlaylistCmd(id string) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := client.DeletePlaylist(ctx, id); err != nil {
			return actionDoneMsg{err: err}
		}
		return actionDoneMsg{message: "已删除播放列表"}
	}
}

func (m *Model) deleteReviewCmd(workID uint32) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := client.DeleteReview(ctx, workID); err != nil {
			return actionDoneMsg{err: err}
		}
		return actionDoneMsg{message: "已删除评分"}
	}
}

func (m *Model) togglePlaylistLikeCmd(id string) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		liked, err := client.PlaylistLikedStatus(ctx, id)
		if err != nil {
			return actionDoneMsg{err: err}
		}
		if liked {
			if err := client.UnlikePlaylist(ctx, id); err != nil {
				return actionDoneMsg{err: err}
			}
			return actionDoneMsg{message: "已取消点赞"}
		}
		if err := client.LikePlaylist(ctx, id); err != nil {
			return actionDoneMsg{err: err}
		}
		return actionDoneMsg{message: "已点赞播放列表"}
	}
}

func (m *Model) voteTagCmd(workID, tagID uint32, up bool) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := client.VoteTag(ctx, workID, tagID, up); err != nil {
			return actionDoneMsg{err: err}
		}
		return actionDoneMsg{message: "标签投票已提交"}
	}
}

func tagSourceCmd(m *Model, id uint32, label string) tea.Cmd {
	m.tagID = id
	m.resetList(sourceTag, "标签："+label)
	m.page = 1
	m.query.Page = 1
	m.loading = true
	return m.loadWorksCmd(sourceTag, 1)
}

func circleSourceCmd(m *Model, id, label string) tea.Cmd {
	m.circleID = id
	m.resetList(sourceCircle, "社团："+label)
	m.page = 1
	m.query.Page = 1
	m.loading = true
	return m.loadWorksCmd(sourceCircle, 1)
}

func vaSourceCmd(m *Model, id, label string) tea.Cmd {
	m.vaID = id
	m.resetList(sourceVA, "声优："+label)
	m.page = 1
	m.query.Page = 1
	m.loading = true
	return m.loadWorksCmd(sourceVA, 1)
}

// openTagSource 从分类页跳转到标签作品列表。
func (m *Model) openTagSource(id uint32, label string) tea.Cmd {
	run := func() tea.Cmd {
		m.listReturn = m.tabOrigin()
		m.mode = modeBrowse
		return tagSourceCmd(m, id, label)
	}
	if cmd := m.gateAPI(run); cmd != nil {
		return cmd
	}
	return run()
}

// openCircleSource 从分类页跳转到社团作品列表。
func (m *Model) openCircleSource(id, label string) tea.Cmd {
	run := func() tea.Cmd {
		m.listReturn = m.tabOrigin()
		m.mode = modeBrowse
		return circleSourceCmd(m, id, label)
	}
	if cmd := m.gateAPI(run); cmd != nil {
		return cmd
	}
	return run()
}

// openVaSource 从分类页跳转到声优作品列表。
func (m *Model) openVaSource(id, label string) tea.Cmd {
	run := func() tea.Cmd {
		m.listReturn = m.tabOrigin()
		m.mode = modeBrowse
		return vaSourceCmd(m, id, label)
	}
	if cmd := m.gateAPI(run); cmd != nil {
		return cmd
	}
	return run()
}

func describeErr(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("%v", err)
}
