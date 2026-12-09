package ui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/fireinrain/asmroner/internal/api"
	"github.com/fireinrain/asmroner/internal/config"
	"github.com/fireinrain/asmroner/internal/player"
	"github.com/fireinrain/asmroner/internal/selfupdate"
	"github.com/fireinrain/asmroner/internal/sysproxy"
)

const probeTimeout = 8 * time.Second

type apiProbeMsg struct {
	seq    int
	first  bool
	mirror string
	err    error
}

// sysProxyMsg 携带一次系统代理探测结果。
type sysProxyMsg struct {
	seq    int
	report sysproxy.Report
}

// probeAPICmd 在发起真实数据请求前探测 API 是否可用。
// first 为 true 表示启动时的首次探测，成功后会自动加载列表。
func (m *Model) probeAPICmd(first bool) tea.Cmd {
	client := m.client
	mirror := m.cfg.MirrorLabel()
	m.probeSeq++
	seq := m.probeSeq
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
		defer cancel()
		_, err := client.ProbeHealth(ctx)
		return apiProbeMsg{seq: seq, first: first, mirror: mirror, err: err}
	}
}

// gateAPI 在 API 连通性尚未确认时先探测，并把后续操作暂存到探测成功后重放。
// 返回非 nil 命令表示本次操作被拦截，调用方应直接返回该命令。
func (m *Model) gateAPI(after func() tea.Cmd) tea.Cmd {
	if m.apiReady {
		return nil
	}
	m.probeAfter = after
	m.loading = true
	m.setToast("正在检测 API 连通性…")
	return m.probeAPICmd(false)
}

func (m *Model) handleAPIProbe(msg apiProbeMsg) tea.Cmd {
	if msg.seq != m.probeSeq {
		return nil
	}
	m.loading = false
	if msg.err != nil {
		m.apiReady = false
		m.setupRequired = true
		m.setupReason = setupReasonUnreachable
		m.probeAfter = nil
		m.mode = modeSettings
		if m.radio && m.radioCurrent.ID == 0 && len(m.radioQueue) == 0 {
			m.radio = false
		}
		m.lastErr = m.probeFailureHint(msg.err)
		m.setToast("无法连接 API：" + m.lastErr)
		return nil
	}
	m.apiReady = true
	m.setupRequired = false
	m.setupReason = ""
	m.lastErr = ""
	m.guestFailed = false
	m.setStatus("API 连通正常：" + msg.mirror)
	after := m.probeAfter
	m.probeAfter = nil
	if !m.authChecked {
		// 首次连通后先完成登录（访客自动登录或校验已有 token），
		// 被暂存的操作在登录成功后重放，避免未登录状态发起请求。
		m.authChecked = true
		m.authPending = true
		m.probeAfter = after
		m.loading = true
		return m.authBootstrapCmd()
	}
	if after != nil {
		return after()
	}
	if msg.first {
		m.mode = modeBrowse
		m.loading = true
		return m.loadWorksCmd(m.listSource, m.page)
	}
	return nil
}

// detectSysProxyCmd 在后台读取系统代理并做一次真实连通性验证，结果通过 sysProxyMsg 回传。
func (m *Model) detectSysProxyCmd() tea.Cmd {
	base := m.cfg.BaseURL()
	m.probeSeq++
	seq := m.probeSeq
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		detected := sysproxy.Detect(base)
		if detected == "" {
			return sysProxyMsg{seq: seq}
		}
		report := sysproxy.Report{Detected: detected}
		if err := sysproxy.Check(ctx, detected, base); err != nil {
			report.Err = err
		} else {
			report.Adopted = true
		}
		return sysProxyMsg{seq: seq, report: report}
	}
}

// handleSysProxy 把探测结果落到配置里：可用就写入并启用，不可用只提示不改动原配置。
func (m *Model) handleSysProxy(msg sysProxyMsg) tea.Cmd {
	if msg.seq != m.probeSeq {
		return nil
	}
	m.loading = false
	m.sysProxy = msg.report.Detected
	switch {
	case msg.report.Detected == "":
		m.proxyNotice = ""
		m.setToast("未检测到系统代理：可手动填写代理地址后按 t 检测")
		return nil
	case msg.report.Err != nil:
		m.proxyNotice = msg.report.Notice()
		m.setToast("检测到系统代理 " + msg.report.Detected + "，但无法联通网络：" + describeErr(msg.report.Err))
		return nil
	}
	m.cfg.Proxy = msg.report.Detected
	m.proxyNotice = ""
	m.saveConfig()
	if err := m.rebuildClient(); err != nil {
		m.setToast("启用系统代理失败：" + describeErr(err))
		return nil
	}
	m.setStatus("已启用系统代理 " + m.cfg.Proxy)
	m.apiReady = false
	m.loading = true
	m.probeAfter = func() tea.Cmd {
		m.loading = true
		return m.loadWorksCmd(m.listSource, m.page)
	}
	return m.probeAPICmd(false)
}

// sysProxyLabel 描述设置页里「系统代理」一行显示的内容。
func (m *Model) sysProxyLabel() string {
	if strings.TrimSpace(m.sysProxy) == "" {
		return "未检测到（enter 自动探测）"
	}
	if strings.TrimSpace(m.cfg.Proxy) == m.sysProxy {
		return m.sysProxy + "（已启用）"
	}
	return m.sysProxy + "（未启用）"
}

func (m *Model) apiHost() string {
	u, err := url.Parse(m.cfg.BaseURL())
	if err != nil || u.Host == "" {
		return m.cfg.BaseURL()
	}
	return u.Host
}

// probeFailureHint 把底层网络错误翻译成用户可操作的中文提示。
func (m *Model) probeFailureHint(err error) string {
	if err == nil {
		return ""
	}
	host := m.apiHost()
	var (
		dnsErr *net.DNSError
		apiErr *api.APIError
		netErr *net.OpError
	)
	switch {
	case errors.As(err, &dnsErr):
		return "域名解析失败（" + host + "）：请检查网络，或在设置页配置代理后按 t 重试"
	case errors.As(err, &apiErr):
		return fmt.Sprintf("API 返回 HTTP %d：镜像地址可能有误或服务暂不可用", apiErr.Status)
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "连接超时（" + host + " 无响应）：请检查网络，或在设置页配置代理后按 t 重试"
	case errors.As(err, &netErr):
		return "无法连接到 " + host + "：请检查网络，或在设置页配置代理后按 t 重试"
	}
	text := describeErr(err)
	if strings.Contains(text, "timeout") || strings.Contains(text, "deadline exceeded") {
		return "连接超时（" + host + " 无响应）：请检查网络，或在设置页配置代理后按 t 重试"
	}
	return text
}

// noteNetworkFailure 判断错误是否属于网络层失败；是则撤销连通性标记，
// 使后续操作重新走探测流程。返回 true 表示已判定为网络问题。
func (m *Model) noteNetworkFailure(err error) bool {
	if err == nil {
		return false
	}
	var (
		dnsErr *net.DNSError
		netErr *net.OpError
	)
	if errors.As(err, &dnsErr) || errors.As(err, &netErr) ||
		errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		m.apiReady = false
		m.setupRequired = true
		m.setupReason = setupReasonUnreachable
		return true
	}
	return false
}

// authGate 拦截 token 失效错误：清空登录态并等待后台重新登录，成功后自动刷新当前页面。
// 返回的 cmd 非空时表示需要重新拉取数据，handled 为 true 表示调用方不再展示错误提示。
func (m *Model) authGate(err error) (tea.Cmd, bool) {
	if err == nil || !api.IsUnauthorized(err) {
		return nil, false
	}
	m.user.LoggedIn = false
	if !m.client.HasToken() {
		m.loading = true
		if m.authPending {
			return nil, true
		}
		// 未持有 token 时请求必然被拒，这里主动触发一次重新登录，
		// 避免只依赖 InvalidateToken 事件而出现无人接管的挂起状态。
		return m.handleAuthExpired(), true
	}
	// token 已在并发请求期间刷新成功，本次 401 属于过期响应，直接重新拉取即可。
	return m.refreshCurrent(), true
}

// networkFailureToast 生成网络失败提示，引导用户进入设置页处理代理。
func (m *Model) networkFailureToast(prefix string, err error) {
	m.setToast(prefix + "：" + m.probeFailureHint(err) + "（按 8 打开设置页）")
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		if m.width > 2 {
			// 预留最右一列：写满整行最后一格会让终端进入待换行状态，
			// 帧差分渲染跳过未变行时会残留上一帧内容，形成重影。
			m.width--
		}
		m.ensureVisible()
		m.refreshCover()
		return m, m.ensurePlayingCover()
	case tickMsg:
		m.clearToastIfExpired()
		m.spinner++
		m.updateSleepTimer()
		snap := m.player.Snapshot()
		if snap.State == player.StatePlaying && time.Since(m.lastSaveAt) >= 5*time.Second {
			m.saveCurrentHistory()
		}
		if m.nowPlaying {
			if cmd := m.ensurePlayingCover(); cmd != nil {
				return m, tea.Batch(tickCmd(), cmd)
			}
		}
		if cmd := m.ensureListCovers(); cmd != nil {
			return m, tea.Batch(tickCmd(), cmd)
		}
		return m, tickCmd()
	case apiProbeMsg:
		return m, m.handleAPIProbe(msg)
	case sysProxyMsg:
		return m, m.handleSysProxy(msg)
	case worksLoadedMsg:
		return m.handleWorksLoaded(msg)
	case detailLoadedMsg:
		return m.handleDetailLoaded(msg)
	case playlistsLoadedMsg:
		if cmd, handled := m.authGate(msg.err); handled {
			return m, cmd
		}
		m.loading = false
		if msg.err != nil {
			if m.noteNetworkFailure(msg.err) {
				m.networkFailureToast("加载播放列表失败", msg.err)
			} else {
				m.setToast("加载播放列表失败：" + describeErr(msg.err))
			}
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
		if cmd, handled := m.authGate(msg.err); handled {
			return m, cmd
		}
		m.loading = false
		if msg.err != nil {
			if m.noteNetworkFailure(msg.err) {
				m.networkFailureToast("加载收藏失败", msg.err)
			} else {
				m.setToast("加载收藏失败：" + describeErr(msg.err))
			}
			return m, nil
		}
		if msg.seq != m.seq {
			return m, nil
		}
		m.setWorks(msg.works)
		m.cursor = 0
		m.offset = 0
		m.refreshCover()
		return m, m.maybeLoadCover()
	case coverLoadedMsg:
		if m.npLoadingID == msg.id {
			m.npLoadingID = 0
		}
		delete(m.thumbQueue, msg.id)
		if msg.err == nil && msg.img != nil {
			m.covers.Put(msg.id, msg.img)
			m.rememberThumb(msg.id, msg.img)
			m.refreshCover()
			if snap := m.player.Snapshot(); snap.Track.WorkID == msg.id {
				m.ensurePlayingCover()
			}
		}
		return m, nil
	case radioSubtitleLoadedMsg:
		if msg.seq != m.radioSubtitleSeq {
			return m, nil
		}
		m.radioSubtitleLoading = false
		if msg.key != m.radioSubtitleKey {
			return m, nil
		}
		if msg.err != nil {
			m.radioSubtitle = m.subtitles[msg.key]
			return m, nil
		}
		m.radioSubtitle = msg.track
		if msg.track != nil {
			if m.subtitles == nil {
				m.subtitles = map[string]*subtitleTrack{}
			}
			m.subtitles[msg.key] = msg.track
		}
		return m, nil
	case subtitleLoadedMsg:
		if msg.seq != m.subtitleSeq {
			return m, nil
		}
		if msg.err != nil {
			m.subtitle = nil
			m.setStatus("字幕加载失败，继续播放")
			return m, nil
		}
		if msg.key != m.subtitleKey {
			return m, nil
		}
		m.subtitle = msg.track
		if msg.track != nil {
			if m.subtitles == nil {
				m.subtitles = map[string]*subtitleTrack{}
			}
			m.subtitles[msg.key] = msg.track
		} else {
			m.setStatus("字幕格式无法识别，继续播放")
		}
		return m, nil
	case taxonomyLoadedMsg:
		m.taxLoading = false
		if msg.err != nil {
			if m.noteNetworkFailure(msg.err) {
				m.networkFailureToast("加载分类失败", msg.err)
			} else {
				m.setToast("加载分类失败：" + describeErr(msg.err))
			}
			return m, nil
		}
		m.taxTags = msg.tags
		m.taxCircles = msg.circles
		m.taxVas = msg.vas
		m.taxLoaded = true
		m.clampTaxCursor()
		return m, nil
	case neighborsLoadedMsg:
		if msg.seq != m.npNeighborSeq {
			return m, nil
		}
		if msg.err != nil {
			m.npNeighbors = nil
			return m, nil
		}
		m.npNeighbors = msg.works
		m.npNeighborsFor = msg.workID
		m.npNeighborCursor = 0
		return m, nil
	case radioReadyMsg:
		if msg.err != nil {
			m.radio = false
			if m.noteNetworkFailure(msg.err) {
				m.networkFailureToast("随心听启动失败", msg.err)
			} else {
				m.setToast("随心听启动失败：" + describeErr(msg.err))
			}
			return m, nil
		}
		candidates := shuffleWorks(msg.works)
		if len(candidates) == 0 {
			m.radio = false
			m.setToast("随心听暂无候选作品")
			return m, nil
		}
		m.radio = true
		m.radioQueue = candidates
		m.radioIdx = 0
		m.radioAutoPlay = msg.auto
		if msg.auto {
			m.setStatus("随心听已开启：随机连续播放")
		}
		return m, m.radioLoadNext(msg.auto)
	case registrationStatusMsg:
		m.regChecked = msg.err == nil
		m.regOpen = msg.open
		if msg.err != nil {
			m.setToast("无法确认注册开关：" + describeErr(msg.err))
			return m, nil
		}
		if !msg.open {
			m.registering = false
			m.loginFocus = 0
			m.blurLoginInputs()
			m.loginName.Focus()
			m.loginHint = "服务端未开放注册，请直接登录或使用访客模式"
		}
		return m, nil
	case loginDoneMsg:
		if !msg.background {
			m.loading = false
		}
		if msg.err != nil {
			m.authPending = false
			m.user.LoggedIn = false
			action := "登录失败"
			if m.registering {
				action = "注册失败"
			}
			if m.noteNetworkFailure(msg.err) {
				m.networkFailureToast(action, msg.err)
			} else {
				m.setToast(action + "：" + describeErr(msg.err))
			}
			if !msg.background {
				m.mode = modeLogin
			}
			return m, nil
		}
		m.registering = false
		m.authPending = false
		m.guestFailed = false
		m.client.SetToken(msg.token)
		name := strings.TrimSpace(msg.name)
		if name == "" || strings.EqualFold(name, config.DefaultAccount) {
			// 访客模式不落库用户名，仅保存 token，后续启动默认仍走匿名登录。
			name = ""
		}
		m.cfg.SetSession(name, msg.token)
		m.saveConfig()
		m.user = msg.user
		if strings.TrimSpace(m.user.Name) == "" {
			m.user.Name = msg.name
		}
		m.user.LoggedIn = true
		m.setStatus("已登录：" + m.user.Name)
		if track := m.pendingPlay; track != nil {
			m.pendingPlay = nil
			if idx := m.indexOfTrack(*track); idx >= 0 {
				m.setStatus("登录已恢复，正在继续播放 " + track.Title)
				return m, m.playQueueAt(idx, 0)
			}
		}
		if after := m.probeAfter; after != nil {
			m.probeAfter = nil
			return m, after()
		}
		if msg.background {
			if m.mode == modeLogin {
				m.mode = modeBrowse
				m.page = 1
			}
			return m, m.refreshCurrent()
		}
		m.mode = m.authReturn
		m.authReturn = modeBrowse
		return m, m.refreshCurrent()
	case authExpiredMsg:
		return m, m.handleAuthExpired()
	case loginRequiredMsg:
		m.authPending = false
		if msg.expired {
			m.promptLogin("登录状态已失效，请重新输入密码")
		} else {
			m.promptLogin("账户 " + msg.name + " 尚未登录，请输入密码")
		}
		return m, nil
	case authFailedMsg:
		m.authPending = false
		if msg.guest {
			m.guestFailed = true
			m.loading = false
			m.setStatus("访客自动登录失败，可按 9 手动登录，或按 8 检查网络与代理")
		} else {
			m.setToast("自动登录失败：" + describeErr(msg.err))
			m.promptLogin("自动登录失败，请重新输入密码")
		}
		return m, nil
	case actionDoneMsg:
		if cmd, handled := m.authGate(msg.err); handled {
			return m, cmd
		}
		m.loading = false
		if msg.err != nil {
			if m.noteNetworkFailure(msg.err) {
				m.networkFailureToast("操作失败", msg.err)
			} else {
				m.setToast(describeErr(msg.err))
			}
			return m, nil
		}
		m.setStatus(msg.message)
		return m, m.refreshCurrent()
	case workInPlaylistsMsg:
		if msg.seq != m.pickSeq || msg.workID != m.pickTarget.ID {
			return m, nil
		}
		if msg.err != nil {
			if cmd, handled := m.authGate(msg.err); handled {
				return m, cmd
			}
			if m.noteNetworkFailure(msg.err) {
				m.networkFailureToast("查询播放列表状态失败", msg.err)
			}
			return m, nil
		}
		m.pickMembers = msg.members
		return m, nil
	case defaultPlaylistMsg:
		if cmd, handled := m.authGate(msg.err); handled {
			return m, cmd
		}
		m.loading = false
		if errors.Is(msg.err, errNoDefaultPlaylist) {
			if work, ok := m.addTargetWork(); ok {
				m.setStatus("未设置默认播放列表，请手动选择一个")
				return m, m.openPlaylistPicker(work)
			}
			return m, nil
		}
		if msg.err != nil {
			if m.noteNetworkFailure(msg.err) {
				m.networkFailureToast("加入播放列表失败", msg.err)
			} else {
				m.setToast("加入播放列表失败：" + describeErr(msg.err))
			}
			return m, nil
		}
		ctx, cancel := m.storeCtx()
		err := m.store.AddPlaylistWork(ctx, msg.playlist.ID, msg.workID)
		cancel()
		m.storeFailed("写入本地播放列表", err)
		m.setStatus("已加入「" + msg.playlist.Name + "」")
		return m, nil
	case playlistAddMsg:
		if cmd, handled := m.authGate(msg.err); handled {
			return m, cmd
		}
		m.loading = false
		if msg.err != nil {
			if m.noteNetworkFailure(msg.err) {
				m.networkFailureToast("加入播放列表失败", msg.err)
			} else {
				m.setToast("加入播放列表失败：" + describeErr(msg.err))
			}
			return m, nil
		}
		ctx, cancel := m.storeCtx()
		if msg.created {
			m.storeFailed("写入本地播放列表", m.store.CreatePlaylist(ctx, msg.playlistID, msg.playlistName, "", msg.playlistID))
		}
		m.storeFailed("写入本地播放列表", m.store.AddPlaylistWork(ctx, msg.playlistID, msg.workID))
		cancel()
		m.setStatus("已加入「" + msg.playlistName + "」")
		return m, m.loadPlaylistsCmd()
	case selfUpdateMsg:
		return m, m.handleSelfUpdate(msg)
	case playStartedMsg:
		return m, m.handlePlayStarted(msg)
	case playerEventMsg:
		cmd := waitPlayerEvent(m.player.Events())
		if msg.ev.Kind == player.EventEnded {
			if next := m.nextTrack(); next != nil {
				return m, tea.Batch(cmd, next)
			}
			if m.radio {
				return m, tea.Batch(cmd, m.radioPlayNext())
			}
			m.setStatus("播放结束")
		}
		if msg.ev.Kind == player.EventError {
			m.setToast("播放错误：" + describeErr(msg.ev.Err))
		}
		return m, cmd
	case tea.KeyMsg:
		if m.filtering {
			return m.updateFilterInput(msg)
		}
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
	case tea.MouseMsg:
		return m.updateMouse(msg)
	}
	return m, nil
}

// handlePlayStarted 处理后台播放的回执：成功则记录收听，失败则回退提示。
func (m *Model) handlePlayStarted(msg playStartedMsg) tea.Cmd {
	// 只认最新一次点播的回执，过期回执不再改动界面状态。
	if msg.seq != m.playSeq || errors.Is(msg.err, player.ErrPlaySuperseded) {
		return nil
	}
	if msg.err != nil {
		m.nowPlaying = msg.prev
		m.npTitle = ""
		m.npWorkID = 0
		if api.IsUnauthorized(msg.err) {
			m.pendingPlay = &msg.track
			m.setStatus("登录状态已失效，重新登录后将自动继续播放 " + msg.track.Title)
			return nil
		}
		m.lastErr = msg.err.Error()
		m.setToast("播放失败：" + msg.err.Error())
		return nil
	}
	// 用户在随心听之外点播了别的作品时关闭随心听，避免播完后被随机续播打断。
	if m.radio && m.radioCurrent.ID != 0 && msg.track.WorkID != m.radioCurrent.ID {
		m.radioStop()
	}
	m.npTitle = ""
	m.npWorkID = 0
	m.setStatus(fmt.Sprintf("正在播放 %s", msg.track.Title))
	ctx, cancel := m.storeCtx()
	err := m.store.BumpListen(ctx, msg.track.WorkID, 0)
	cancel()
	m.storeFailed("记录播放", err)
	m.saveHistory(msg.track, msg.start)
	return m.ensurePlayingCover()
}

func (m *Model) handleWorksLoaded(msg worksLoadedMsg) (tea.Model, tea.Cmd) {
	if cmd, handled := m.authGate(msg.err); handled {
		return m, cmd
	}
	m.loading = false
	if msg.err != nil {
		if m.noteNetworkFailure(msg.err) {
			m.networkFailureToast("加载失败", msg.err)
		} else {
			m.setToast("加载失败：" + describeErr(msg.err))
		}
		return m, nil
	}
	if msg.seq != m.seq {
		return m, nil
	}
	m.setWorks(msg.works)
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
	err := m.store.UpsertWorks(ctx, m.allWorks)
	cancel()
	m.storeFailed("缓存作品", err)
	m.refreshCover()
	return m, m.maybeLoadCover()
}

func (m *Model) handleDetailLoaded(msg detailLoadedMsg) (tea.Model, tea.Cmd) {
	m.loading = false
	m.detailLoading = false
	if msg.err != nil && msg.work.ID == 0 {
		if m.radioPending {
			m.radioPending = false
			m.radio = false
			m.setToast("随心听加载作品失败，已停止")
		} else if m.noteNetworkFailure(msg.err) {
			m.networkFailureToast("加载作品失败", msg.err)
		} else {
			m.setToast("加载作品失败：" + describeErr(msg.err))
		}
		return m, nil
	}
	if msg.seq != m.seq {
		return m, nil
	}
	m.detail = msg.work
	m.tracks = msg.tracks
	m.trackCursor = 0
	m.trackOffset = 0
	m.trackFilter = -1
	radioPending := m.radioPending
	m.radioPending = false
	if radioPending {
		m.radioTracks = msg.tracks
		m.radioCursor = 0
		m.radioOffset = 0
		m.radioFilter = -1
	} else {
		m.prevMode = m.mode
		m.mode = modeDetail
	}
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
	attachSubtitles(m.tracks)
	m.queue = m.queueFromTracks(msg.work, m.tracks)
	if radioPending {
		auto := m.radioAutoPlay
		m.radioAutoPlay = false
		if auto {
			if len(m.queue) == 0 {
				m.setToast("《" + msg.work.DisplayTitle() + "》没有可播放音轨，跳过")
				return m, m.radioPlayNext()
			}
			m.queueIdx = 0
			m.radioCursor = m.radioCursorForTrack(m.queue[0].Path, m.queue[0].Title)
			m.radioOffset = clampOffset(m.radioCursor, 0, m.radioTrackRows())
			return m, tea.Batch(m.playQueueAt(0, 0), m.ensureRadioSubtitle())
		}
		m.queueIdx = 0
		m.radioCursor = m.firstAudioTrackIndex()
		m.radioOffset = clampOffset(m.radioCursor, 0, m.radioTrackRows())
		m.setStatus("随心听：选择音轨后按 enter 播放")
		return m, m.ensureRadioSubtitle()
	}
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
	if _, ok := m.covers.Get(msg.work.ID); ok {
		m.refreshCover()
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

// updateFilterInput 处理列表本地筛选：输入即筛选，enter 保留，esc 清除。
func (m *Model) updateFilterInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.filtering = false
		m.filterInput.Blur()
		m.filterInput.SetValue("")
		m.filter = ""
		m.applyFilter()
		return m, nil
	case "enter":
		m.filtering = false
		m.filterInput.Blur()
		m.filter = strings.TrimSpace(m.filterInput.Value())
		m.applyFilter()
		if m.filter != "" {
			m.setStatus(fmt.Sprintf("已筛选 %d 项：%s", len(m.works), m.filter))
		}
		return m, nil
	case "up":
		m.moveCursor(-1)
		return m, m.maybeLoadCover()
	case "down":
		m.moveCursor(1)
		return m, m.maybeLoadCover()
	}
	var cmd tea.Cmd
	m.filterInput, cmd = m.filterInput.Update(msg)
	m.filter = strings.TrimSpace(m.filterInput.Value())
	m.cursor = 0
	m.applyFilter()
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
		// 破坏性动作必须显式输入 yes：空输入或错拼时不关闭确认框，避免误以为按键无效。
		if promptConfirmActions[action] && !promptConfirmed(action, value) && !promptDeclined(value) {
			m.promptInput.SetValue("")
			m.setToast("需要输入 yes 才能确认，按 esc 取消")
			return m, nil
		}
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
	rows := m.pickerRows()
	switch msg.String() {
	case "esc", "q":
		m.picking = false
		m.pickMembers = nil
		m.pickTarget = api.Work{}
		return m, nil
	case "j", "down":
		if m.pickCursor < len(m.playlists)-1 {
			m.pickCursor++
			m.pickOffset = clampOffset(m.pickCursor, m.pickOffset, rows)
		}
		return m, nil
	case "k", "up":
		if m.pickCursor > 0 {
			m.pickCursor--
			m.pickOffset = clampOffset(m.pickCursor, m.pickOffset, rows)
		}
		return m, nil
	case "c":
		if m.pickTarget.ID == 0 {
			m.setToast("没有选中作品")
			return m, nil
		}
		m.picking = false
		m.pickMembers = nil
		m.openPrompt("pick-create", "新播放列表名称（创建后自动加入该作品）")
		return m, textinput.Blink
	case "enter":
		if len(m.playlists) == 0 {
			m.picking = false
			m.setToast("还没有播放列表，重新按 a 后按 c 可新建")
			return m, nil
		}
		if m.pickCursor >= len(m.playlists) {
			m.pickCursor = len(m.playlists) - 1
		}
		playlist := m.playlists[m.pickCursor]
		work := m.pickTarget
		if work.ID == 0 {
			m.picking = false
			return m, nil
		}
		if m.pickMembers[playlist.ID] {
			m.picking = false
			m.pickMembers = nil
			m.pickTarget = api.Work{}
			m.setStatus("已在「" + playlist.Name + "」中")
			return m, nil
		}
		m.picking = false
		m.pickMembers = nil
		m.pickTarget = api.Work{}
		m.loading = true
		return m, m.addToPlaylistCmd(playlist.ID, playlist.Name, work.ID)
	}
	return m, nil
}

func (m *Model) promptLogin(hint string) tea.Cmd {
	m.loginHint = hint
	if m.mode == modeLogin {
		return nil
	}
	m.authReturn = m.tabOrigin()
	m.mode = modeLogin
	m.loginFocus = 1
	m.loginName.SetValue(m.cfg.AccountName())
	m.loginName.Blur()
	m.loginPass.SetValue("")
	m.loginPass.Focus()
	return textinput.Blink
}

func (m *Model) handleAuthExpired() tea.Cmd {
	wait := waitAuthEvent(m.authEvents)
	if m.authPending {
		return wait
	}
	if m.client.HasToken() {
		// 登录态已在并发流程中恢复，重复的失效事件直接忽略。
		return wait
	}
	if m.cfg.IsGuest() {
		if m.guestFailed {
			m.loading = false
			m.setToast("访客自动登录失败，请按 9 打开账户页手动登录，或按 8 检查网络与代理")
			return wait
		}
		m.authPending = true
		m.user.LoggedIn = false
		m.setStatus("登录状态已失效，正在重新登录访客账号…")
		return tea.Batch(wait, m.authBootstrapCmd())
	}
	m.user.LoggedIn = false
	return tea.Batch(wait, m.promptLogin("登录状态已失效，请重新输入密码"))
}

func (m *Model) updateLogin(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		target := m.authReturn
		m.authReturn = modeBrowse
		m.loginHint = ""
		m.blurLoginInputs()
		return m, m.leaveTo(target)
	case "ctrl+r":
		return m, m.toggleRegisterMode()
	case "tab":
		return m, m.cycleTab(1)
	case "shift+tab":
		return m, m.cycleTab(-1)
	case "down", "up":
		m.moveLoginFocus(msg.String() == "up")
		return m, nil
	case "enter":
		return m, m.submitLoginForm()
	}
	var cmd tea.Cmd
	switch m.loginFocus {
	case 0:
		m.loginName, cmd = m.loginName.Update(msg)
	case 1:
		m.loginPass, cmd = m.loginPass.Update(msg)
	default:
		m.loginPass2, cmd = m.loginPass2.Update(msg)
	}
	return m, cmd
}

// blurLoginInputs 清空输入焦点，避免离开账户页后按键继续写入表单。
func (m *Model) blurLoginInputs() {
	m.loginName.Blur()
	m.loginPass.Blur()
	m.loginPass2.Blur()
}

// toggleRegisterMode 在登录与注册之间切换：注册需要服务端开放 auth/reg 开关。
func (m *Model) toggleRegisterMode() tea.Cmd {
	if m.registering {
		m.registering = false
		m.loginFocus = 0
		m.blurLoginInputs()
		m.loginName.Focus()
		m.loginHint = ""
		return nil
	}
	if m.regChecked && !m.regOpen {
		m.setToast("服务端未开放注册")
		return nil
	}
	m.registering = true
	m.loginHint = ""
	m.loginFocus = 0
	m.blurLoginInputs()
	m.loginName.Focus()
	if m.regChecked {
		return nil
	}
	return m.registrationStatusCmd()
}

// moveLoginFocus 在用户名/密码/确认密码之间循环移动焦点，注册模式才有第三个字段。
func (m *Model) moveLoginFocus(back bool) {
	fields := 2
	if m.registering {
		fields = 3
	}
	if back {
		m.loginFocus = (m.loginFocus + fields - 1) % fields
	} else {
		m.loginFocus = (m.loginFocus + 1) % fields
	}
	m.blurLoginInputs()
	switch m.loginFocus {
	case 0:
		m.loginName.Focus()
	case 1:
		m.loginPass.Focus()
	default:
		m.loginPass2.Focus()
	}
}

// submitLoginForm 校验表单并发起登录或注册请求。
func (m *Model) submitLoginForm() tea.Cmd {
	name := strings.TrimSpace(m.loginName.Value())
	password := m.loginPass.Value()
	if name == "" {
		m.setToast("请输入用户名")
		return nil
	}
	if m.registering {
		if len(name) < 3 {
			m.setToast("用户名至少 3 个字符")
			return nil
		}
		if password == "" {
			m.setToast("请输入密码")
			return nil
		}
		if password != m.loginPass2.Value() {
			m.setToast("两次输入的密码不一致")
			return nil
		}
		register := func() tea.Cmd {
			m.loading = true
			return m.registerCmd(name, password)
		}
		if cmd := m.gateAPI(register); cmd != nil {
			return cmd
		}
		return register()
	}
	if strings.EqualFold(name, config.DefaultAccount) && password == "" {
		password = api.GuestPassword
	}
	if password == "" {
		m.setToast("请输入密码")
		return nil
	}
	login := func() tea.Cmd {
		m.loading = true
		return m.loginCmd(name, password, false)
	}
	if cmd := m.gateAPI(login); cmd != nil {
		return cmd
	}
	return login()
}

// updateMouse 处理鼠标事件：滚轮滚动列表、点击选中条目、点击标签切换、点击进度条跳转。
func (m *Model) updateMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.helpOpen || m.searching || m.commanding || m.prompting || m.filtering || m.taxFiltering {
		return m, nil
	}
	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		delta := 1
		if msg.Button == tea.MouseButtonWheelUp {
			delta = -1
		}
		return m, m.scrollBy(delta)
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	if msg.Y == 0 {
		if target, ok := m.tabAtX(msg.X); ok {
			return m, m.openMode(target)
		}
		return m, nil
	}
	if m.nowPlaying {
		return m, nil
	}
	// 点击底部播放信息一行等同于按 v：回到播放页。没有播放内容时静默忽略点击。
	if msg.Y == m.bodyHeight()+1 {
		if m.hasPlayback(m.player.Snapshot()) {
			return m, m.openPlayer()
		}
		return m, nil
	}
	if msg.Y == m.bodyHeight()+2 {
		return m, m.seekToX(msg.X)
	}
	if msg.Y >= 1 && msg.Y <= m.bodyHeight() {
		return m, m.clickBody(msg.X, msg.Y)
	}
	return m, nil
}

// scrollBy 让滚轮在所有列表类视图里滚动光标。
func (m *Model) scrollBy(delta int) tea.Cmd {
	if m.nowPlaying {
		m.player.SetVolume(m.player.Volume() + float64(delta)*0.05)
		return nil
	}
	switch m.mode {
	case modeRadio:
		return nil
	case modeSettings:
		m.moveSetting(delta)
		return nil
	case modeTaxonomy:
		m.taxCursor += delta
		m.clampTaxCursor()
		return nil
	case modePlaylists:
		cursor := m.playlistCursor + delta
		if cursor < 0 {
			cursor = 0
		}
		if cursor >= len(m.playlists) {
			cursor = len(m.playlists) - 1
		}
		m.playlistCursor = cursor
		return nil
	case modeDetail:
		rows := m.listRows()
		cursor := m.trackCursor + delta
		if cursor < 0 {
			cursor = 0
		}
		if cursor >= len(m.tracks) {
			cursor = len(m.tracks) - 1
		}
		m.trackCursor = cursor
		m.trackOffset = clampOffset(m.trackCursor, m.trackOffset, rows)
		return nil
	}
	m.moveCursor(delta)
	return m.maybeLoadCover()
}

type tabEntry struct {
	label string
	mode  mode
}

func appTabs() []tabEntry {
	return []tabEntry{
		{"浏览", modeBrowse},
		{"最近", modeRecent},
		{"热门", modePopular},
		{"随心听", modeRadio},
		{"分类", modeTaxonomy},
		{"播放列表", modePlaylists},
		{"收藏", modeReviews},
		{"设置", modeSettings},
		{"账户", modeLogin},
	}
}

func tabOf(m mode) mode {
	switch m {
	case modePlaylistWorks:
		return modePlaylists
	case modeDetail:
		return modeBrowse
	}
	return m
}

func (m *Model) tabOrigin() mode {
	switch m.mode {
	case modeDetail:
		return tabOf(m.prevMode)
	case modePlaylistWorks:
		return modePlaylists
	}
	return tabOf(m.mode)
}

func (m *Model) rememberTab(target mode) {
	if origin := m.tabOrigin(); origin != target {
		m.tabReturn = origin
	}
}

func (m *Model) leaveTo(target mode) tea.Cmd {
	if target == modeLogin {
		return m.openLoginPage()
	}
	if target == m.mode && target != modeBrowse {
		target = modeBrowse
	}
	m.mode = target
	if target == modeBrowse && len(m.works) == 0 {
		m.loading = true
		return m.loadWorksCmd(m.listSource, m.page)
	}
	return nil
}

// tabAtX 根据顶栏点击位置定位标签，用于鼠标切换页面。
func (m *Model) tabAtX(x int) (mode, bool) {
	title := lipgloss.NewStyle().Bold(true).Foreground(m.styles.Theme.Accent).Render("♪ asmroner")
	tabs := appTabs()
	cursor := 1 + lipgloss.Width(title) + 1
	for _, tab := range tabs {
		w := lipgloss.Width(tab.label) + 2
		if x >= cursor && x < cursor+w {
			return tab.mode, true
		}
		cursor += w
	}
	return 0, false
}

func (m *Model) openSettings() tea.Cmd {
	m.mode = modeSettings
	if size, err := m.player.CacheSize(); err == nil {
		m.cacheBytes = size
	}
	return nil
}

// openMode 切换到鼠标点中的标签页，复用键盘入口以保持行为一致。
func (m *Model) openMode(target mode) tea.Cmd {
	if target != modeTaxonomy && m.taxFiltering {
		m.taxFiltering = false
		m.taxFilterInput.Blur()
	}
	if target != modeLogin {
		m.blurLoginInputs()
	}
	m.rememberTab(target)
	switch target {
	case modeBrowse:
		return m.openBrowse()
	case modePlaylists:
		return m.openPlaylists()
	case modeReviews:
		return m.openReviews()
	case modeSettings:
		return m.openSettings()
	case modeLogin:
		return m.openLoginPage()
	case modePopular:
		return m.openPopular()
	case modeRadio:
		return m.openRadio()
	case modeRecent:
		return m.openRecent()
	case modeTaxonomy:
		return m.openTaxonomy()
	}
	return nil
}

// openLoginPage 打开账户页：用户名预填当前账户（未设置时显示访客名），密码始终留空。
func (m *Model) openLoginPage() tea.Cmd {
	if m.mode != modeLogin {
		m.authReturn = m.tabOrigin()
	}
	m.mode = modeLogin
	m.loginFocus = 0
	m.loginHint = ""
	m.registering = false
	m.loginName.SetValue(m.cfg.AccountName())
	m.loginPass.SetValue("")
	m.loginPass2.SetValue("")
	m.blurLoginInputs()
	m.loginName.Focus()
	return textinput.Blink
}

// clickBody 把主体区域的点击换算成具体条目并选中。
func (m *Model) clickBody(x, y int) tea.Cmd {
	// 主体面板占 1 行边框 + 1 行标题，内容首行位于屏幕第 3 行。
	line := y - 3
	if line < 0 {
		return nil
	}
	switch m.mode {
	case modeSettings:
		rows := m.settingsRows()
		entries := m.settingsDisplay(rows)
		index := m.settingOffset + line
		if m.setupRequired {
			index -= 3
		}
		if index < 0 || index >= len(entries) {
			return nil
		}
		entry := entries[index]
		if entry.row < 0 {
			if m.collapsed == nil {
				m.collapsed = map[string]bool{}
			}
			m.collapsed[entry.header] = !m.collapsed[entry.header]
			return nil
		}
		m.settingCursor = entry.row
		m.clampSettings(len(rows))
		return m.activateSetting(rows[entry.row])
	case modePlaylists:
		index := line
		if index < 0 || index >= len(m.playlists) {
			return nil
		}
		m.playlistCursor = index
		return nil
	case modeDetail:
		index := m.trackOffset + line - 1
		view := m.trackView()
		if index < 0 || index >= len(view) {
			return nil
		}
		m.trackCursor = index
		return nil
	case modeTaxonomy:
		index := m.taxOffset + line - 1
		if m.taxFilter != "" {
			index--
		}
		items := m.taxItems()
		if index < 0 || index >= len(items) {
			return nil
		}
		m.taxCursor = index
		return nil
	case modeRadio:
		if m.radioCurrent.ID == 0 {
			return nil
		}
		index := m.radioOffset + line - m.radioInfoRows()
		view := m.radioTrackView()
		if index < 0 || index >= len(view) {
			return nil
		}
		m.radioCursor = index
		return m.ensureRadioSubtitle()
	}
	index := m.offset + line/m.rowHeight()
	if index < 0 || index >= len(m.works) {
		return nil
	}
	m.cursor = index
	m.refreshCover()
	return m.maybeLoadCover()
}

// seekToX 把进度条上的点击换算成播放位置。
func (m *Model) seekToX(x int) tea.Cmd {
	width := m.width - 2
	if width < 12 {
		width = 12
	}
	ratio := float64(x-1) / float64(width)
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	snap := m.player.Snapshot()
	duration := snap.Duration
	if duration <= 0 {
		duration = time.Duration(m.currentTrackDuration() * float64(time.Second))
	}
	if duration <= 0 {
		m.setStatus("当前没有可跳转的音轨")
		return nil
	}
	target := time.Duration(float64(duration) * ratio)
	return m.seekTo(target)
}

func (m *Model) seekTo(target time.Duration) tea.Cmd {
	delta := target - m.player.Snapshot().Position
	return m.seekBy(delta)
}

func (m *Model) updateKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.helpOpen {
		if msg.String() == "?" || msg.String() == "esc" || msg.String() == "q" {
			m.helpOpen = false
		}
		return m, nil
	}
	key := msg.String()
	if m.nowPlaying {
		return m.updateNowPlayingKeys(msg)
	}
	// tab 始终用于在顶部标签之间循环，页面内部的切换改用方向键与数字键。
	if key == "tab" {
		return m, m.cycleTab(1)
	}
	if key == "shift+tab" {
		return m, m.cycleTab(-1)
	}
	if m.mode == modeSettings && (key == "g" || key == "G") {
		return m.updateSettingsKeys(msg)
	}
	if m.mode == modeTaxonomy && (m.taxFiltering || taxonomyKeys(key)) {
		return m.updateTaxonomyKeys(msg)
	}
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
		return m, m.openMode(modeBrowse)
	case "2":
		return m, m.openMode(modeRecent)
	case "3":
		return m, m.openMode(modePopular)
	case "4":
		return m, m.openMode(modeRadio)
	case "5":
		return m, m.openMode(modeTaxonomy)
	case "6":
		return m, m.openMode(modePlaylists)
	case "7":
		return m, m.openMode(modeReviews)
	case "8":
		return m, m.openMode(modeSettings)
	case "9":
		return m, m.openMode(modeLogin)
	case "R":
		if m.mode != modePlaylists && m.mode != modeLogin {
			if m.radio {
				m.radioStop()
				return m, nil
			}
			m.rememberTab(modeRadio)
			m.mode = modeRadio
			m.radioAutoPlay = true
			start := func() tea.Cmd { return m.radioStartCmd() }
			if cmd := m.gateAPI(start); cmd != nil {
				return m, cmd
			}
			return m, start()
		}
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
	case " ":
		m.player.Toggle()
		return m, nil
	case "n":
		return m, m.nextTrack()
	case "p":
		return m, m.prevTrack()
	case "left":
		if m.mode == modeRadio {
			m.moveRadioCursor(-m.radioTrackRows(), m.radioTrackRows(), m.radioTrackView())
			return m, m.ensureRadioSubtitle()
		}
		if m.mode == modeDetail {
			return m, m.trackPageBy(-1)
		}
		if m.mode == modeSettings {
			return m, m.cycleThemeSetting(-1)
		}
		return m, m.pageBy(-1)
	case "right":
		if m.mode == modeRadio {
			m.moveRadioCursor(m.radioTrackRows(), m.radioTrackRows(), m.radioTrackView())
			return m, m.ensureRadioSubtitle()
		}
		if m.mode == modeDetail {
			return m, m.trackPageBy(1)
		}
		if m.mode == modeSettings {
			return m, m.cycleThemeSetting(1)
		}
		return m, m.pageBy(1)
	case "v":
		return m, m.openPlayer()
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
		refresh := func() tea.Cmd { return m.refreshCurrent() }
		if cmd := m.gateAPI(refresh); cmd != nil {
			return m, cmd
		}
		return m, refresh()
	case "g":
		if m.mode == modeRadio {
			m.radioCursor = 0
			m.radioOffset = 0
			return m, m.ensureRadioSubtitle()
		}
		m.cursor = 0
		m.offset = 0
		m.refreshCover()
		return m, m.maybeLoadCover()
	case "G":
		if m.mode == modeRadio {
			view := m.radioTrackView()
			if len(view) > 0 {
				m.radioCursor = len(view) - 1
				m.radioOffset = clampOffset(m.radioCursor, m.radioOffset, m.radioTrackRows())
			}
			return m, m.ensureRadioSubtitle()
		}
		if len(m.works) > 0 {
			m.cursor = len(m.works) - 1
			m.ensureVisible()
			m.refreshCover()
		}
		return m, m.maybeLoadCover()
	}

	switch m.mode {
	case modeBrowse, modePopular, modeRecent, modePlaylistWorks, modeReviews, modeDetail:
		return m.updateListKeys(msg)
	case modeRadio:
		return m.updateRadioKeys(msg)
	case modePlaylists:
		return m.updatePlaylistKeys(msg)
	case modeTaxonomy:
		return m.updateTaxonomyKeys(msg)
	case modeSettings:
		return m.updateSettingsKeys(msg)
	case modeHelp:
		return m, nil
	}
	return m, nil
}

type settingRow struct {
	group       string
	label       string
	value       string
	action      string
	placeholder string
}

// settingEntry 是设置页的一行展示内容：分组标题或具体设置项。
type settingEntry struct {
	header string
	row    int
}

// openPlayer 从任意页面回到播放页：有在播放的内容才打开，否则只提示。
// 播放页只覆盖显示层，不改变当前页面，所以 esc 关闭后仍回到原来那一页。
func (m *Model) openPlayer() tea.Cmd {
	if m.nowPlaying {
		return nil
	}
	if !m.hasPlayback(m.player.Snapshot()) {
		m.setToast("当前没有正在播放的内容，先在列表里按 enter 或 P 点播")
		return nil
	}
	m.nowPlaying = true
	m.npCoverID = 0
	m.npCoverW, m.npCoverH = 0, 0
	m.npCoverLines = nil
	return m.ensurePlayingCover()
}

// updateNowPlayingKeys 处理播放页按键：方向键跳转与调音量，空格暂停。
func (m *Model) updateNowPlayingKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "v":
		m.nowPlaying = false
		if m.radio && m.mode == modeRadio {
			// 从随心听页进入播放页时保留随心听状态，回到当前作品的音轨列表。
			return m, m.ensureRadioSubtitle()
		}
		return m, nil
	case "tab", "shift+tab":
		m.nowPlaying = false
		if m.radio {
			m.radioStop()
		}
		delta := 1
		if msg.String() == "shift+tab" {
			delta = -1
		}
		return m, m.cycleTab(delta)
	case "j":
		if len(m.npNeighbors) > 0 {
			if m.npNeighborCursor < len(m.npNeighbors)-1 {
				m.npNeighborCursor++
			}
			return m, nil
		}
		m.player.SetVolume(m.player.Volume() - 0.05)
		return m, nil
	case "k":
		if len(m.npNeighbors) > 0 {
			if m.npNeighborCursor > 0 {
				m.npNeighborCursor--
			}
			return m, nil
		}
		m.player.SetVolume(m.player.Volume() + 0.05)
		return m, nil
	case "enter":
		if len(m.npNeighbors) > 0 {
			work := m.npNeighbors[m.npNeighborCursor]
			m.nowPlaying = false
			m.loading = true
			m.autoplay = false
			return m, m.loadDetailCmd(work.ID)
		}
		m.player.Toggle()
		return m, nil
	case " ":
		m.player.Toggle()
		return m, nil
	case "n":
		return m, m.nextTrack()
	case "a", "A", "ctrl+a":
		return m, m.playlistKey(msg.String())
	case "p":
		return m, m.prevTrack()
	case "left":
		return m, m.seekBy(-5 * time.Second)
	case "right":
		return m, m.seekBy(5 * time.Second)
	case "up", "+", "=":
		m.player.SetVolume(m.player.Volume() + 0.05)
		return m, nil
	case "down", "-":
		m.player.SetVolume(m.player.Volume() - 0.05)
		return m, nil
	case "[":
		return m, m.seekBy(-30 * time.Second)
	case "]":
		return m, m.seekBy(30 * time.Second)
	case "m":
		muted := m.player.ToggleMute()
		if muted {
			m.setStatus("已静音")
		} else {
			m.setStatus("已取消静音")
		}
		return m, nil
	case "q", "ctrl+c":
		m.saveCurrentHistory()
		return m, tea.Quit
	}
	return m, nil
}

func (m *Model) settingsRows() []settingRow {
	mirror := m.cfg.Mirror
	if strings.TrimSpace(m.cfg.APIBase) != "" {
		mirror = m.cfg.APIBase
	}
	user := "未登录"
	switch {
	case m.user.LoggedIn && m.cfg.IsGuest():
		user = "guest（访客自动登录）"
	case m.user.LoggedIn:
		user = m.cfg.AccountName()
		if name := strings.TrimSpace(m.user.Name); name != "" {
			user = name
		}
		user += "（自定义账户）"
	case m.client.HasToken():
		user = "登录状态待校验"
	}
	cacheLimit := "不限制"
	if m.player.CacheLimit() > 0 {
		cacheLimit = config.FormatSize(m.player.CacheLimit())
	}
	proxyValue := m.cfg.Proxy
	if config.ProxyProblem(proxyValue) != "" {
		proxyValue = strings.TrimSpace(proxyValue) + "（已暂时禁用）"
	}
	return []settingRow{
		{"网络", "镜像站点", mirror, "prompt:mirror", "镜像名（如 asmr-200）或完整 API 地址"},
		{"网络", "API 地址", m.cfg.BaseURL(), "", ""},
		{"网络", "代理", proxyValue, "prompt:proxy", "http://127.0.0.1:7890 · socks5://… · 留空关闭"},
		{"网络", "系统代理", m.sysProxyLabel(), "run:proxy detect", "自动读取系统设置并测试连通性"},
		{"网络", "测试连通性", "enter 或 t 检测 API", "probe", ""},
		{"外观", "主题", ThemeLabel(m.cfg.Theme) + " (" + m.cfg.Theme + ")", "run:theme " + m.nextThemeCommand(), ""},
		{"外观", "封面显示", map[bool]string{true: "开启", false: "关闭"}[m.coverOn], "run:cover", ""},
		{"播放", "默认音量", fmt.Sprintf("%.0f%%", m.player.Volume()*100), "prompt:vol", "0-100"},
		{"播放", "播放倍速", fmt.Sprintf("%.1fx", m.player.Speed()), "prompt:speed", "0.5-2.0"},
		{"播放", "循环模式", m.repeatLabel(), "run:repeat " + m.nextRepeatCommand(), ""},
		{"播放", "随机播放", map[bool]string{true: "开启", false: "关闭"}[m.shuffle], "run:shuffle", ""},
		{"数据", "缓存上限", cacheLimit, "prompt:cache", "512MB / 1GB / 2GB / 0 表示不限制"},
		{"数据", "音频缓存", config.FormatSize(m.cacheBytes), "clear-cache", ""},
		{"数据", "数据目录", config.HomeDir(), "", ""},
		{"数据", "配置文件", configPath(), "", ""},
		{"数据", "数据库", dbPath(), "", ""},
		{"账户", "当前用户", user, "", ""},
		{"关于", "版本", "v" + selfupdate.Version, "", ""},
	}
}

// settingsDisplay 把设置行按分组展开成展示序列，分组标题仅在首次出现时插入；
// 已折叠的分组只保留标题，其余行不进入展示序列。
func (m *Model) settingsDisplay(rows []settingRow) []settingEntry {
	entries := make([]settingEntry, 0, len(rows)+4)
	lastGroup := ""
	for i, row := range rows {
		if row.group != lastGroup {
			entries = append(entries, settingEntry{header: row.group, row: -1})
			lastGroup = row.group
		}
		if m.collapsed[row.group] {
			continue
		}
		entries = append(entries, settingEntry{row: i})
	}
	return entries
}

// displayIndexOf 返回某个设置行在展示序列中的位置。
func (m *Model) displayIndexOf(entries []settingEntry, rowIdx int) int {
	for i, entry := range entries {
		if entry.row == rowIdx {
			return i
		}
	}
	return -1
}

func (m *Model) nextThemeCommand() string {
	return NextTheme(m.cfg.Theme, 1)
}

// applyTheme 校验并立即应用主题，未知主题时提示可选列表。
func (m *Model) applyTheme(name string) tea.Cmd {
	name = strings.ToLower(strings.TrimSpace(name))
	if _, ok := themes[name]; !ok {
		m.setToast("未知主题：" + name + " · 可选 " + strings.Join(ThemeNames(), " / "))
		return nil
	}
	m.cfg.Theme = name
	m.styles = newStyles(name)
	m.saveConfig()
	m.setStatus("主题已切换为 " + ThemeLabel(name) + " (" + name + ")")
	return nil
}

func (m *Model) nextRepeatCommand() string {
	switch m.repeat {
	case repeatOff:
		return "one"
	case repeatOne:
		return "all"
	default:
		return "off"
	}
}

func (m *Model) settingsVisibleRows() int {
	visible := m.height - 10
	if m.setupRequired {
		visible -= 3
	}
	if visible < 3 {
		visible = 3
	}
	return visible
}

// setupNotice 返回设置页顶部横幅文案，区分首次运行、配置非法与探测失败。
func (m *Model) setupNotice() string {
	switch m.setupReason {
	case setupReasonFirst:
		return "首次运行：请确认镜像与代理，按 t 检测 API 连通性"
	case setupReasonInvalid:
		if len(m.configProblems) > 0 {
			return "配置存在问题：" + strings.Join(m.configProblems, "；")
		}
		return "配置不完整：请确认镜像与代理后按 t 检测连通性"
	case setupReasonUnreachable:
		if m.lastErr != "" {
			return m.lastErr
		}
		return "无法连接 API：请检查网络或代理后按 t 重试"
	default:
		return "请确认镜像与代理，按 t 检测 API 连通性"
	}
}

func (m *Model) clampSettings(rows int) {
	visible := m.settingsVisibleRows()
	if m.settingCursor < 0 {
		m.settingCursor = 0
	}
	if m.settingCursor >= rows {
		m.settingCursor = rows - 1
	}
	entries := m.settingsDisplay(m.settingsRows())
	index := m.displayIndexOf(entries, m.settingCursor)
	if index < 0 {
		m.settingOffset = 0
		return
	}
	if index < m.settingOffset {
		m.settingOffset = index
	}
	if index >= m.settingOffset+visible {
		m.settingOffset = index - visible + 1
	}
	maxOffset := len(entries) - visible
	if maxOffset < 0 {
		maxOffset = 0
	}
	if m.settingOffset > maxOffset {
		m.settingOffset = maxOffset
	}
	if m.settingOffset < 0 {
		m.settingOffset = 0
	}
}

// cycleThemeSetting 在设置页选中主题行时用左右键即时预览切换配色；
// 其余行不响应左右键，标签切换只保留给 tab。
func (m *Model) cycleThemeSetting(delta int) tea.Cmd {
	rows := m.settingsRows()
	if m.settingCursor < 0 || m.settingCursor >= len(rows) || rows[m.settingCursor].label != "主题" {
		return nil
	}
	return m.applyTheme(NextTheme(m.cfg.Theme, delta))
}

func (m *Model) updateSettingsKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	rows := m.settingsRows()
	switch msg.String() {
	case "esc":
		return m, m.leaveTo(m.tabReturn)
	case "j", "down":
		m.moveSetting(1)
		return m, nil
	case "k", "up":
		m.moveSetting(-1)
		return m, nil
	case "g":
		m.settingOffset = 0
		m.moveSettingToEdge(false)
		return m, nil
	case "G":
		m.moveSettingToEdge(true)
		return m, nil
	case "z":
		m.toggleSettingGroup()
		return m, nil
	case "Z":
		m.collapsed = map[string]bool{}
		m.clampSettings(len(rows))
		return m, nil
	case "t":
		return m, m.probeFromSettings()
	case "c":
		return m, m.clearAudioCache()
	case "enter":
		if m.settingCursor < 0 || m.settingCursor >= len(rows) {
			return m, nil
		}
		return m, m.activateSetting(rows[m.settingCursor])
	}
	return m, nil
}

// moveSetting 在可见设置项之间移动光标，折叠分组的隐藏行会被跳过。
func (m *Model) moveSetting(delta int) {
	rows := m.settingsRows()
	entries := m.settingsDisplay(rows)
	index := m.displayIndexOf(entries, m.settingCursor)
	if index < 0 {
		m.moveSettingToEdge(delta < 0)
		return
	}
	for i := index + delta; i >= 0 && i < len(entries); i += delta {
		if entries[i].row >= 0 {
			m.settingCursor = entries[i].row
			m.clampSettings(len(rows))
			return
		}
	}
}

// moveSettingToEdge 把光标移到第一个或最后一个可见设置项。
func (m *Model) moveSettingToEdge(last bool) {
	rows := m.settingsRows()
	entries := m.settingsDisplay(rows)
	if last {
		for i := len(entries) - 1; i >= 0; i-- {
			if entries[i].row >= 0 {
				m.settingCursor = entries[i].row
				break
			}
		}
	} else {
		for _, entry := range entries {
			if entry.row >= 0 {
				m.settingCursor = entry.row
				break
			}
		}
	}
	m.clampSettings(len(rows))
}

// toggleSettingGroup 折叠或展开光标所在分组；分组被折叠后光标退回最近的可见行。
func (m *Model) toggleSettingGroup() {
	rows := m.settingsRows()
	if m.settingCursor < 0 || m.settingCursor >= len(rows) {
		return
	}
	group := rows[m.settingCursor].group
	if m.collapsed == nil {
		m.collapsed = map[string]bool{}
	}
	m.collapsed[group] = !m.collapsed[group]
	entries := m.settingsDisplay(rows)
	if m.displayIndexOf(entries, m.settingCursor) < 0 {
		m.moveSettingToEdge(false)
		return
	}
	m.clampSettings(len(rows))
}

// probeFromSettings 在设置页手动触发连通性检测，成功后自动进入浏览页并加载列表。
func (m *Model) probeFromSettings() tea.Cmd {
	m.loading = true
	m.setToast("正在检测 API 连通性…")
	m.probeAfter = func() tea.Cmd {
		m.mode = modeBrowse
		m.loading = true
		return m.loadWorksCmd(m.listSource, m.page)
	}
	return m.probeAPICmd(false)
}

func (m *Model) activateSetting(row settingRow) tea.Cmd {
	switch row.action {
	case "":
		m.setStatus(row.label + " 为只读项")
		return nil
	case "probe":
		return m.probeFromSettings()
	case "clear-cache":
		return m.clearAudioCache()
	}
	if cmd, ok := strings.CutPrefix(row.action, "prompt:"); ok {
		m.openPrompt("setting:"+cmd, row.placeholder)
		m.promptInput.SetValue(row.value)
		return textinput.Blink
	}
	if cmd, ok := strings.CutPrefix(row.action, "run:"); ok {
		return m.runCommand(cmd)
	}
	return nil
}

func (m *Model) clearAudioCache() tea.Cmd {
	if err := m.player.ClearCache(); err != nil {
		m.setToast("清理缓存失败：" + describeErr(err))
		return nil
	}
	m.cacheBytes = 0
	m.setStatus("缓存已清理")
	return nil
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
	tabs := appTabs()
	index := 0
	current := m.tabOrigin()
	for i, tab := range tabs {
		if tab.mode == current {
			index = i
		}
	}
	index = (index + delta + len(tabs)) % len(tabs)
	return m.openMode(tabs[index].mode)
}

// openBrowse 切换到浏览页；若 API 连通性未确认则先探测，成功后自动进入。
func (m *Model) openBrowse() tea.Cmd {
	open := func() tea.Cmd {
		switch m.listSource {
		case sourcePlaylist, sourceReviews, sourcePopular, sourceRecent, sourceNeighbors:
			m.resetList(sourceBrowse, "最新收录")
			m.page = 1
			m.query.Page = 1
		}
		m.mode = modeBrowse
		if len(m.works) == 0 {
			m.loading = true
			return m.loadWorksCmd(m.listSource, m.page)
		}
		return nil
	}
	if cmd := m.gateAPI(open); cmd != nil {
		return cmd
	}
	return open()
}

// openPlaylists 切换到播放列表页；若 API 连通性未确认则先探测。
func (m *Model) openPlaylists() tea.Cmd {
	open := func() tea.Cmd {
		m.mode = modePlaylists
		m.loading = true
		return m.loadPlaylistsCmd()
	}
	if cmd := m.gateAPI(open); cmd != nil {
		return cmd
	}
	return open()
}

// openReviews 切换到收藏页；若 API 连通性未确认则先探测。
func (m *Model) openReviews() tea.Cmd {
	open := func() tea.Cmd {
		m.mode = modeReviews
		m.listSource = sourceReviews
		m.listTitle = "我的收藏"
		m.loading = true
		m.page = 1
		return m.loadWorksCmd(sourceReviews, 1)
	}
	if cmd := m.gateAPI(open); cmd != nil {
		return cmd
	}
	return open()
}

// openPopular 切换到热门推荐页；若 API 连通性未确认则先探测。
func (m *Model) openPopular() tea.Cmd {
	open := func() tea.Cmd {
		m.mode = modePopular
		m.listSource = sourcePopular
		m.listTitle = "热门推荐"
		m.loading = true
		m.page = 1
		return m.loadWorksCmd(sourcePopular, 1)
	}
	if cmd := m.gateAPI(open); cmd != nil {
		return cmd
	}
	return open()
}

// openRadio 切换到随心听页：只切换页面并补齐字幕预览，不自动播放。
func (m *Model) openRadio() tea.Cmd {
	m.mode = modeRadio
	return m.ensureRadioSubtitle()
}

// openRecent 切换到最近播放页：数据来自本地 history，无需联网。
func (m *Model) openRecent() tea.Cmd {
	m.mode = modeRecent
	m.listSource = sourceRecent
	m.listTitle = "最近播放"
	m.loading = true
	m.page = 1
	return m.loadRecentCmd()
}

// promptClearRecent 清空最近播放前先要求确认，避免误触丢掉整份记录。
func (m *Model) promptClearRecent() tea.Cmd {
	// 只有站在最近播放页时 m.works 才是 history 记录，其他页面无法据此判断是否为空。
	if m.mode == modeRecent && len(m.works) == 0 {
		m.setToast("最近播放已经是空的")
		return nil
	}
	m.openPrompt("clear-recent", "清空最近播放记录？输入 yes 确认")
	return textinput.Blink
}

// promptRemoveRecent 单条移除前先确认，提示里带上编号便于核对目标作品。
func (m *Model) promptRemoveRecent() tea.Cmd {
	work, ok := m.currentWork()
	if !ok {
		m.setToast("当前没有可移出的记录")
		return nil
	}
	m.openPrompt("remove-recent", fmt.Sprintf("从最近播放移除 %s？输入 yes 确认", api.FormatWorkID(work.ID)))
	m.promptWorkID = work.ID
	return textinput.Blink
}

// removeRecentWork 把单个作品从最近播放列表移出，播放断点保留。
// 按 ID 重建切片而不是就地 append，避免与 m.works 共享底层数组的 m.allWorks 被污染。
func (m *Model) removeRecentWork(workID uint32) tea.Cmd {
	ctx, cancel := m.storeCtx()
	removed, err := m.store.RemovePlayedWork(ctx, workID)
	cancel()
	if err != nil {
		m.storeFailed("移出最近播放", err)
		return nil
	}
	if !removed {
		m.setToast("该作品已不在最近播放")
		return nil
	}
	remaining := make([]api.Work, 0, len(m.allWorks))
	for _, w := range m.allWorks {
		if w.ID == workID {
			continue
		}
		remaining = append(remaining, w)
	}
	// 先就地重建可见列表，界面立刻少掉这一条，不闪屏也不跳光标。
	m.setWorks(remaining)
	m.setStatus(fmt.Sprintf("已移出 %s，播放断点已保留", api.FormatWorkID(workID)))
	if m.mode != modeRecent {
		return m.maybeLoadCover()
	}
	// 再从库里重载一次，确保渲染结果与持久化数据严格一致。
	m.loading = true
	return tea.Batch(m.loadRecentCmd(), m.maybeLoadCover())
}

// clearRecent 清空本地最近播放记录；播放进度断点会保留，下次点播仍能续播。
func (m *Model) clearRecent() tea.Cmd {
	ctx, cancel := m.storeCtx()
	removed, err := m.store.ClearPlayedWorks(ctx)
	cancel()
	if err != nil {
		m.storeFailed("清空最近播放", err)
		return nil
	}
	m.setStatus(fmt.Sprintf("已清空最近播放 %d 条，播放断点已保留", removed))
	if m.mode != modeRecent {
		// 在别的页面执行 :recent clear 时不要重载列表，否则会把当前页内容替换成空列表。
		return nil
	}
	m.loading = true
	return m.loadRecentCmd()
}

// openTaxonomy 切换到分类页，首次进入时拉取标签/社团/声优数据。
func (m *Model) openTaxonomy() tea.Cmd {
	m.mode = modeTaxonomy
	m.taxCursor = 0
	m.taxOffset = 0
	if m.taxLoaded {
		m.clampTaxCursor()
		return nil
	}
	load := func() tea.Cmd {
		m.taxLoading = true
		return m.loadTaxonomyCmd()
	}
	if cmd := m.gateAPI(load); cmd != nil {
		return cmd
	}
	return load()
}

// taxonomyKeys 列出分类页自行处理的按键，避免被全局快捷键抢走。
func taxonomyKeys(key string) bool {
	switch key {
	case "1", "2", "3",
		"j", "k", "down", "up", "ctrl+n", "ctrl+p",
		"ctrl+d", "ctrl+u", "pgdown", "pgup",
		"g", "G", "F", "enter", "esc", "left", "right", "s", "S", "r":
		return true
	}
	return false
}

// updateTaxonomyKeys 处理分类页：分组切换、本地过滤、进入作品列表。
func (m *Model) updateTaxonomyKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.taxFiltering {
		switch msg.String() {
		case "esc":
			m.taxFiltering = false
			m.taxFilterInput.Blur()
			m.taxFilter = m.taxFilterPrev
			m.taxFilterInput.SetValue(m.taxFilter)
			m.taxCursor = 0
			m.clampTaxCursor()
			return m, nil
		case "enter":
			m.taxFiltering = false
			m.taxFilterInput.Blur()
			m.taxFilter = strings.TrimSpace(m.taxFilterInput.Value())
			m.taxCursor = 0
			m.clampTaxCursor()
			return m, nil
		case "up":
			m.taxCursor--
			m.clampTaxCursor()
			return m, nil
		case "down":
			m.taxCursor++
			m.clampTaxCursor()
			return m, nil
		}
		var cmd tea.Cmd
		m.taxFilterInput, cmd = m.taxFilterInput.Update(msg)
		m.taxFilter = strings.TrimSpace(m.taxFilterInput.Value())
		m.taxCursor = 0
		m.clampTaxCursor()
		return m, cmd
	}
	rows := m.taxRows()
	switch msg.String() {
	case "esc":
		if m.taxFilter != "" {
			m.clearTaxFilter()
			return m, nil
		}
		return m, m.leaveTo(m.tabReturn)
	case "j", "down", "ctrl+n":
		m.taxCursor++
		m.clampTaxCursor()
		return m, nil
	case "k", "up", "ctrl+p":
		m.taxCursor--
		m.clampTaxCursor()
		return m, nil
	case "ctrl+d", "pgdown":
		m.taxCursor += rows
		m.clampTaxCursor()
		return m, nil
	case "ctrl+u", "pgup":
		m.taxCursor -= rows
		m.clampTaxCursor()
		return m, nil
	case "g":
		m.taxCursor = 0
		m.taxOffset = 0
		return m, nil
	case "G":
		m.taxCursor = len(m.taxItems()) - 1
		m.clampTaxCursor()
		return m, nil
	case "1", "2", "3":
		kind := int(msg.String()[0] - '1')
		if kind != m.taxKind {
			m.taxKind = kind
			m.taxCursor = 0
			m.taxOffset = 0
		}
		return m, nil
	case "left":
		m.taxKind = (m.taxKind + 2) % 3
		m.taxCursor = 0
		m.taxOffset = 0
		return m, nil
	case "right":
		m.taxKind = (m.taxKind + 1) % 3
		m.taxCursor = 0
		m.taxOffset = 0
		return m, nil
	case "s", "S":
		m.setStatus("分类页用 1/2/3 或 ←/→ 切换分组，tab 切换顶部标签")
		return m, nil
	case "r":
		m.taxLoaded = false
		m.taxLoading = true
		return m, m.loadTaxonomyCmd()
	case "F":
		m.taxFilterPrev = m.taxFilter
		m.taxFiltering = true
		m.taxFilterInput.SetValue(m.taxFilter)
		m.taxFilterInput.CursorEnd()
		m.taxFilterInput.Focus()
		return m, textinput.Blink
	case "enter":
		items := m.taxItems()
		if m.taxCursor < 0 || m.taxCursor >= len(items) {
			return m, nil
		}
		item := items[m.taxCursor]
		switch m.taxKind {
		case 0:
			id, err := strconv.ParseUint(item.id, 10, 32)
			if err != nil {
				m.setToast("标签编号无效")
				return m, nil
			}
			return m, m.openTagSource(uint32(id), item.name)
		case 1:
			return m, m.openCircleSource(item.id, item.name)
		default:
			return m, m.openVaSource(item.id, item.name)
		}
	}
	return m, nil
}

// listNetworkKeys 列出列表页中会立刻发起 API 请求的按键。
func listNetworkKeys(key string) bool {
	switch key {
	case "enter", "P", "a", "A", "ctrl+a", "s", "S", "l", "x", "ctrl+left", "ctrl+right":
		return true
	}
	return false
}

// pageBy 翻到上一页或下一页；无更多页时只给出提示，不发起请求。
func (m *Model) pageBy(delta int) tea.Cmd {
	if m.mode == modePlaylists {
		m.setStatus("播放列表不分页")
		return nil
	}
	if m.listSource == sourceRecent {
		m.setStatus("最近播放不分页")
		return nil
	}
	if delta > 0 {
		if !m.pagination.HasNext() {
			m.setStatus("已是最后一页")
			return nil
		}
		m.loading = true
		return m.loadWorksCmd(m.listSource, m.page+1)
	}
	if m.page <= 1 {
		m.setStatus("已是第一页")
		return nil
	}
	m.loading = true
	return m.loadWorksCmd(m.listSource, m.page-1)
}

func (m *Model) trackPageBy(delta int) tea.Cmd {
	page := m.trackRows()
	view := m.trackView()
	cursor := m.trackCursor + delta*page
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= len(view) {
		cursor = len(view) - 1
	}
	if cursor < 0 {
		cursor = 0
	}
	m.trackCursor = cursor
	m.trackOffset = clampOffset(cursor, m.trackOffset, page)
	return nil
}

// trackRows 返回详情页音轨面板可同时显示的行数。
func (m *Model) trackRows() int {
	rows := m.bodyHeight() - 4
	if rows < 1 {
		rows = 1
	}
	return rows
}

func (m *Model) updateListKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	rows := m.listRows()
	if m.mode == modeDetail {
		return m.updateDetailKeys(msg)
	}
	if !m.apiReady && listNetworkKeys(key) {
		pending := msg
		return m, m.gateAPI(func() tea.Cmd {
			_, cmd := m.Update(pending)
			return cmd
		})
	}
	switch key {
	case "esc":
		if m.filter != "" {
			m.filter = ""
			m.filterInput.SetValue("")
			m.applyFilter()
			m.setStatus("已清除筛选")
			return m, nil
		}
		switch m.mode {
		case modePlaylistWorks:
			m.mode = modePlaylists
			return m, nil
		case modeRecent, modePopular, modeReviews:
			target := m.tabReturn
			m.resetList(sourceBrowse, "最新收录")
			return m, m.leaveTo(target)
		}
		if m.listSource != sourceBrowse {
			target := m.listReturn
			m.listReturn = modeBrowse
			m.resetList(sourceBrowse, "最新收录")
			return m, m.leaveTo(target)
		}
		return m, nil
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
	case "a", "A", "ctrl+a":
		return m, m.playlistKey(key)
	case "f":
		work, ok := m.currentWork()
		if !ok {
			return m, nil
		}
		if !m.client.HasToken() {
			m.setToast("评分需要先登录（按 9）")
			return m, nil
		}
		m.openPrompt("rating", fmt.Sprintf("给 %s 评分 (1-5)", api.FormatWorkID(work.ID)))
		return m, textinput.Blink
	case "l":
		work, ok := m.currentWork()
		if !ok || !m.client.HasToken() {
			m.setToast("设置收听状态需要先登录（按 9）")
			return m, nil
		}
		return m, m.cycleProgress(work)
	case "s":
		if m.listSource == sourceRecent {
			m.setStatus("最近播放按播放时间排序")
			return m, nil
		}
		if m.listSource == sourceReviews {
			m.setStatus("收藏列表按加入时间倒序")
			return m, nil
		}
		if m.listSource == sourcePlaylist {
			m.setStatus("播放列表按加入时间倒序")
			return m, nil
		}
		return m, m.applySort(m.sortIdx + 1)
	case "F":
		m.filtering = true
		m.filterInput.SetValue(m.filter)
		m.filterInput.CursorEnd()
		m.filterInput.Focus()
		return m, textinput.Blink
	case "J":
		m.openPrompt("jump", "输入编号前缀，如 RJ0123")
		return m, textinput.Blink
	case "S":
		if m.listSource == sourceRecent {
			m.setStatus("最近播放按播放时间排序")
			return m, nil
		}
		if m.listSource == sourceReviews {
			m.setStatus("收藏列表按加入时间倒序")
			return m, nil
		}
		if m.listSource == sourcePlaylist {
			m.setStatus("播放列表按加入时间倒序")
			return m, nil
		}
		if m.query.Sort == api.SortDesc {
			m.query.Sort = api.SortAsc
		} else {
			m.query.Sort = api.SortDesc
		}
		m.loading = true
		return m, m.loadWorksCmd(m.listSource, m.page)
	case "ctrl+right":
		return m, m.pageBy(1)
	case "ctrl+left":
		return m, m.pageBy(-1)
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
		if m.mode == modeRecent {
			return m, m.promptRemoveRecent()
		}
	case "D":
		if m.mode == modeReviews {
			work, ok := m.currentWork()
			if !ok {
				return m, nil
			}
			if !m.client.HasToken() {
				m.setToast("删除评分需要先登录（按 9）")
				return m, nil
			}
			m.openPrompt("delete-review", fmt.Sprintf("删除 %s 的评分？输入 yes 确认", api.FormatWorkID(work.ID)))
			return m, textinput.Blink
		}
		if m.mode == modeRecent {
			return m, m.promptClearRecent()
		}
	}
	return m, nil
}

func (m *Model) updateDetailKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if !m.apiReady {
		switch key {
		case "a", "A", "ctrl+a", "l":
			pending := msg
			return m, m.gateAPI(func() tea.Cmd {
				_, cmd := m.Update(pending)
				return cmd
			})
		}
	}
	rows := m.trackRows()
	view := m.trackView()
	switch key {
	case "esc", "b":
		target := m.prevMode
		if target == modeLogin || target == modeDetail {
			target = modeBrowse
		}
		m.mode = target
		return m, nil
	case "t":
		m.cycleTrackFilter(1)
		return m, nil
	case "T":
		m.cycleTrackFilter(-1)
		return m, nil
	case "j", "down", "ctrl+n":
		if m.trackCursor < len(view)-1 {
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
		m.trackCursor = minInt(m.trackCursor+rows, len(view)-1)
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
	case "a", "A", "ctrl+a":
		return m, m.playlistKey(key)
	case "f":
		if !m.client.HasToken() {
			m.setToast("评分需要先登录（按 9）")
			return m, nil
		}
		m.openPrompt("rating", fmt.Sprintf("给 %s 评分 (1-5)", api.FormatWorkID(m.detail.ID)))
		return m, textinput.Blink
	case "l":
		if !m.client.HasToken() {
			m.setToast("设置收听状态需要先登录（按 9）")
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
		if len(view) > 0 {
			m.trackCursor = len(view) - 1
			m.trackOffset = clampOffset(m.trackCursor, m.trackOffset, rows)
		}
		return m, nil
	}
	return m, nil
}

// updateRadioKeys 处理随心听页按键：j/k 选择音轨、enter 开始或播放选中音轨、N 换一部。
func (m *Model) updateRadioKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	rows := m.radioTrackRows()
	view := m.radioTrackView()
	switch msg.String() {
	case "esc":
		return m, m.leaveTo(m.tabReturn)
	case "t":
		m.cycleRadioTrackFilter(1)
		return m, m.ensureRadioSubtitle()
	case "T":
		m.cycleRadioTrackFilter(-1)
		return m, m.ensureRadioSubtitle()
	case "j", "down", "ctrl+n":
		m.moveRadioCursor(1, rows, view)
		return m, m.ensureRadioSubtitle()
	case "k", "up", "ctrl+p":
		m.moveRadioCursor(-1, rows, view)
		return m, m.ensureRadioSubtitle()
	case "ctrl+d", "pgdown":
		m.moveRadioCursor(rows, rows, view)
		return m, m.ensureRadioSubtitle()
	case "ctrl+u", "pgup":
		m.moveRadioCursor(-rows, rows, view)
		return m, m.ensureRadioSubtitle()
	case "a", "A", "ctrl+a":
		return m, m.playlistKey(msg.String())
	case "N":
		if m.radio {
			return m, m.radioPlayNext()
		}
		return m, nil
	case "enter":
		if m.radioCurrent.ID != 0 && len(m.radioTracks) > 0 {
			return m, m.playRadioTrackAtCursor()
		}
		if m.radio {
			return m, nil
		}
		m.radio = true
		m.radioAutoPlay = false
		m.radioCurrent = api.Work{}
		m.radioTracks = nil
		m.radioSubtitle = nil
		m.radioSubtitleKey = ""
		m.radioSubtitleLoading = false
		m.setStatus("随心听：正在随机挑选作品…")
		start := func() tea.Cmd { return m.radioStartCmd() }
		if cmd := m.gateAPI(start); cmd != nil {
			return m, cmd
		}
		return m, start()
	default:
		return m, nil
	}
}

// moveRadioCursor 在随心听音轨列表中移动光标并保持可见。
func (m *Model) moveRadioCursor(delta, rows int, view []api.TrackFile) {
	if len(view) == 0 {
		return
	}
	cursor := m.radioCursor + delta
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= len(view) {
		cursor = len(view) - 1
	}
	m.radioCursor = cursor
	m.radioOffset = clampOffset(cursor, m.radioOffset, rows)
}

// radioTrackRows 返回随心听页音轨列表可同时显示的行数。
func (m *Model) radioTrackRows() int {
	rows := m.bodyHeight() - 3 - m.radioInfoRows()
	if rows < 1 {
		rows = 1
	}
	return rows
}

// radioInfoRows 返回随心听页音轨列表上方的信息行数。
func (m *Model) radioInfoRows() int {
	if m.radioCurrent.ID == 0 {
		return 0
	}
	rows := 4
	if len(m.radioCurrent.VaNames()) > 0 || len(m.radioCurrent.Tags) > 0 {
		rows++
	}
	return rows
}

func (m *Model) updatePlaylistKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if !m.apiReady {
		switch msg.String() {
		case "enter", "L", "R":
			pending := msg
			return m, m.gateAPI(func() tea.Cmd {
				_, cmd := m.Update(pending)
				return cmd
			})
		}
	}
	switch msg.String() {
	case "esc":
		return m, m.leaveTo(m.tabReturn)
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
			m.setToast("点赞需要先登录（按 9）")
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

// playRadioTrackAtCursor 播放随心听当前作品中选中的音轨。
func (m *Model) playRadioTrackAtCursor() tea.Cmd {
	view := m.radioTrackView()
	if len(m.radioTracks) == 0 {
		m.setToast("音轨仍在加载，请稍候")
		return nil
	}
	if m.radioCursor < 0 || m.radioCursor >= len(view) {
		m.setToast("没有可播放的音轨")
		return nil
	}
	file := view[m.radioCursor]
	if trackCategoryOf(file) != trackCatAudio || file.URL == "" {
		m.setToast("该条目不可播放：" + file.Title)
		return nil
	}
	queue := m.queueFromTracks(m.radioCurrent, m.radioTracks)
	if len(queue) == 0 {
		m.setToast("没有可播放的音轨")
		return nil
	}
	m.queue = queue
	idx := 0
	for i, track := range queue {
		if track.Path == file.Path && track.Title == file.Title {
			idx = i
			break
		}
	}
	start := time.Duration(0)
	if history, ok := m.loadHistory(m.radioCurrent.ID); ok && history.TrackPath == file.Path && history.PositionMS > 0 {
		start = time.Duration(history.PositionMS) * time.Millisecond
	}
	return m.playQueueAt(idx, start)
}

func (m *Model) playTrackAtCursor() tea.Cmd {
	view := m.trackView()
	if m.trackCursor < 0 || m.trackCursor >= len(view) {
		return nil
	}
	file := view[m.trackCursor]
	if trackCategoryOf(file) != trackCatAudio || file.URL == "" {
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
	m.patchWorks(work.ID, func(w *api.Work) {
		p := progress
		w.Progress = &p
	})
	if m.detail.ID == work.ID {
		m.detail.Progress = &progress
	}
	return m.updateReviewCmd(work.ID, nil, nil, &progress)
}

func (m *Model) openPrompt(action, placeholder string) {
	m.prompting = true
	m.promptAction = action
	m.promptWorkID = 0
	m.promptInput.SetValue("")
	m.promptInput.Placeholder = placeholder
	m.promptInput.Focus()
	if promptConfirmActions[action] {
		m.setToast("请输入 yes 后按 enter 确认，按 esc 取消")
	}
}

// promptConfirmActions 列出必须输入 yes 才能执行的破坏性动作。
// 这类动作直接按 enter 不算确认，避免用户不知道要输入 yes 时误以为按键无效。
var promptConfirmActions = map[string]bool{
	"delete-playlist": true,
	"delete-review":   true,
	"clear-recent":    true,
	"remove-recent":   true,
	"uninstall":       true,
}

// promptCancelTexts 为确认类动作提供取消文案，保持各动作提示口径一致。
var promptCancelTexts = map[string]string{
	"delete-playlist": "已取消删除",
	"delete-review":   "已取消删除",
	"clear-recent":    "已取消清空",
	"remove-recent":   "已取消移除",
	"uninstall":       "已取消卸载",
}

// promptConfirmed 判断输入是否构成确认：确认类动作必须以 yes 开头（卸载可带 --all）。
func promptConfirmed(action, value string) bool {
	if !promptConfirmActions[action] {
		return true
	}
	fields := strings.Fields(strings.ToLower(value))
	return len(fields) > 0 && fields[0] == "yes"
}

// promptDeclined 判断输入是否是明确的拒绝（no / n），用于关闭确认框。
func promptDeclined(value string) bool {
	fields := strings.Fields(strings.ToLower(value))
	if len(fields) == 0 {
		return false
	}
	return fields[0] == "no" || fields[0] == "n"
}

// promptNetworkActions 列出提交后会立刻发起 API 请求的输入框动作。
var promptNetworkActions = map[string]bool{
	"rating":          true,
	"pick-create":     true,
	"create-playlist": true,
	"delete-playlist": true,
	"delete-review":   true,
	"goto":            true,
}

func (m *Model) applyPrompt(action, value string) tea.Cmd {
	if cmd, ok := strings.CutPrefix(action, "setting:"); ok {
		return m.runCommand(strings.TrimSpace(cmd + " " + value))
	}
	// 确认类动作先判定再触网：取消时不应白白触发 API 探测。
	if promptConfirmActions[action] && !promptConfirmed(action, value) {
		m.setToast(promptCancelTexts[action])
		return nil
	}
	if promptNetworkActions[action] && !m.apiReady {
		return m.gateAPI(func() tea.Cmd { return m.applyPrompt(action, value) })
	}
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
		m.patchWorks(work.ID, func(w *api.Work) {
			r := rating8
			w.UserRating = &r
		})
		if m.detail.ID == work.ID {
			m.detail.UserRating = &rating8
		}
		m.setStatus(fmt.Sprintf("已给 %s 评分 %d 星", api.FormatWorkID(work.ID), rating))
		m.loading = true
		return m.updateReviewCmd(work.ID, &rating8, nil, nil)
	case "pick-create":
		work := m.pickTarget
		m.pickTarget = api.Work{}
		if value == "" {
			m.setToast("名称不能为空")
			return nil
		}
		if work.ID == 0 {
			m.setToast("没有选中作品")
			return nil
		}
		m.loading = true
		return m.createPlaylistWithWorkCmd(value, work.ID)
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
		work, ok := m.currentWork()
		if !ok {
			return nil
		}
		m.loading = true
		return m.deleteReviewCmd(work.ID)
	case "clear-recent":
		return m.clearRecent()
	case "remove-recent":
		workID := m.promptWorkID
		m.promptWorkID = 0
		if workID == 0 {
			return nil
		}
		return m.removeRecentWork(workID)
	case "uninstall":
		tokens := strings.Fields(strings.ToLower(value))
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
	case "jump":
		prefix := strings.ToLower(strings.TrimSpace(value))
		if prefix == "" {
			return nil
		}
		for i, work := range m.works {
			if strings.Contains(strings.ToLower(api.FormatWorkID(work.ID)), prefix) {
				m.cursor = i
				m.ensureVisible()
				m.refreshCover()
				m.setStatus("已定位到 " + api.FormatWorkID(work.ID))
				return m.maybeLoadCover()
			}
		}
		m.setToast("当前列表中未找到编号包含 " + prefix + " 的作品")
		return nil
	}
	return nil
}

func (m *Model) refreshCurrent() tea.Cmd {
	if m.nowPlaying {
		m.loading = false
		return nil
	}
	switch m.mode {
	case modeDetail:
		m.loading = true
		return m.loadDetailCmd(m.detail.ID)
	case modePlaylists:
		m.loading = true
		return m.loadPlaylistsCmd()
	case modeRadio:
		m.loading = false
		return nil
	case modeSettings:
		m.loading = false
		if size, err := m.player.CacheSize(); err == nil {
			m.cacheBytes = size
		}
		return nil
	case modeTaxonomy:
		m.loading = false
		m.taxLoaded = false
		m.taxLoading = true
		return m.loadTaxonomyCmd()
	}
	m.loading = true
	return m.loadWorksCmd(m.listSource, m.page)
}

// networkCommands 列出会立刻发起 API 请求的命令，用于在连通性未确认前拦截。
var networkCommands = map[string]bool{
	"sort":      true,
	"order":     true,
	"page":      true,
	"tag":       true,
	"circle":    true,
	"va":        true,
	"popular":   true,
	"neighbors": true,
	"radio":     true,
	"similar":   true,
	"vote":      true,
}

func (m *Model) runCommand(line string) tea.Cmd {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return nil
	}
	command := strings.ToLower(fields[0])
	rest := strings.Join(fields[1:], " ")
	if networkCommands[command] && !m.apiReady {
		return m.gateAPI(func() tea.Cmd { return m.runCommand(line) })
	}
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
		return selfUpdateCmd(m.cfg.EffectiveProxy(), checkOnly, force)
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
	case "np", "now", "playing":
		if rest != "" {
			m.setToast("用法：np")
			return nil
		}
		return m.openPlayer()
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
			m.filter = ""
			m.applyFilter()
			m.setStatus("已清除筛选")
			return nil
		}
		m.mode = modeBrowse
		m.loading = true
		return m.startSearch(rest)
	case "theme":
		switch strings.ToLower(rest) {
		case "":
			m.setStatus("当前主题：" + ThemeLabel(m.cfg.Theme) + " · 可选 " + strings.Join(ThemeNames(), " / "))
			return nil
		case "next", "prev":
			delta := 1
			if strings.ToLower(rest) == "prev" {
				delta = -1
			}
			return m.applyTheme(NextTheme(m.cfg.Theme, delta))
		}
		return m.applyTheme(rest)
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
		m.apiReady = false
		m.loading = true
		m.setToast("镜像已切换，正在检测连通性…")
		m.probeAfter = func() tea.Cmd {
			m.page = 1
			m.loading = true
			return m.loadWorksCmd(m.listSource, 1)
		}
		return m.probeAPICmd(false)
	case "proxy":
		proxy := strings.TrimSpace(rest)
		if proxy == "detect" {
			m.loading = true
			m.setToast("正在探测系统代理…")
			return m.detectSysProxyCmd()
		}
		if proxy == "off" || proxy == "none" {
			proxy = ""
		}
		if problem := config.ProxyProblem(proxy); problem != "" {
			m.setToast(problem)
			return nil
		}
		m.cfg.Proxy = proxy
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
		m.apiReady = false
		m.loading = true
		m.setToast("代理已更新，正在检测连通性…")
		m.probeAfter = func() tea.Cmd {
			m.loading = true
			return m.loadWorksCmd(m.listSource, m.page)
		}
		return m.probeAPICmd(false)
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
		return m.openLoginPage()
	case "logout":
		m.cfg.ClearSession()
		m.client.SetToken("")
		m.saveConfig()
		m.user = api.User{}
		m.authPending = true
		m.loading = true
		m.setStatus("已退出登录，正在切换到访客模式…")
		return tea.Batch(m.authBootstrapCmd(), waitAuthEvent(m.authEvents))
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
		m.listReturn = m.tabOrigin()
		m.mode = modeBrowse
		return tagSourceCmd(m, uint32(id), rest)
	case "circle":
		if rest == "" {
			m.setToast("用法：circle <社团 ID>")
			return nil
		}
		m.listReturn = m.tabOrigin()
		m.mode = modeBrowse
		m.circleID = rest
		m.resetList(sourceCircle, "社团："+rest)
		m.loading = true
		return m.loadWorksCmd(sourceCircle, 1)
	case "va":
		if rest == "" {
			m.setToast("用法：va <声优 ID>")
			return nil
		}
		m.listReturn = m.tabOrigin()
		m.mode = modeBrowse
		m.vaID = rest
		m.resetList(sourceVA, "声优："+rest)
		m.loading = true
		return m.loadWorksCmd(sourceVA, 1)
	case "popular":
		m.rememberTab(modePopular)
		m.search.Keyword = rest
		m.resetList(sourcePopular, "热门推荐")
		m.mode = modePopular
		m.loading = true
		return m.loadWorksCmd(sourcePopular, 1)
	case "recent", "history":
		if strings.EqualFold(rest, "clear") || strings.EqualFold(rest, "clean") {
			return m.promptClearRecent()
		}
		if rest != "" {
			m.setToast("用法：recent | recent clear")
			return nil
		}
		m.rememberTab(modeRecent)
		m.mode = modeRecent
		return m.openRecent()
	case "radio":
		if strings.EqualFold(rest, "off") || strings.EqualFold(rest, "stop") {
			m.radioStop()
			return nil
		}
		if rest != "" {
			m.setToast("用法：radio | radio off")
			return nil
		}
		if m.radio {
			m.rememberTab(modeRadio)
			m.mode = modeRadio
			m.setStatus("随心听已在运行")
			return nil
		}
		m.rememberTab(modeRadio)
		m.mode = modeRadio
		m.radioAutoPlay = true
		m.setStatus("正在启动随心听…")
		return m.radioStartCmd()
	case "neighbors", "similar":
		id, err := api.ParseWorkID(rest)
		if err != nil {
			m.setToast("作品编号无效：" + rest)
			return nil
		}
		m.listReturn = m.tabOrigin()
		m.mode = modeBrowse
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
			m.setToast("标签投票需要先登录（按 9）")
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
