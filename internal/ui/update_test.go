package ui

import (
	"context"
	"errors"
	"image"
	"net"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/fireinrain/asmroner/internal/api"
	"github.com/fireinrain/asmroner/internal/player"
	"github.com/fireinrain/asmroner/internal/store"
	"github.com/fireinrain/asmroner/internal/sysproxy"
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

func TestUpdateThemeCommand(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(keyMsg(":"))
	m.commandInput.SetValue("theme nord")
	if _, cmd := m.Update(keyMsg("enter")); cmd != nil {
		t.Fatal("切换主题不应产生异步命令")
	}
	if m.cfg.Theme != "nord" {
		t.Fatalf("主题 = %q，期望 nord", m.cfg.Theme)
	}
	if m.styles.Theme.Name != "nord" {
		t.Fatalf("样式未应用，得到 %q", m.styles.Theme.Name)
	}
}

func TestUpdateThemeUnknown(t *testing.T) {
	m := loadedBrowseModel(t)
	before := m.cfg.Theme
	m.Update(keyMsg(":"))
	m.commandInput.SetValue("theme neon")
	if _, cmd := m.Update(keyMsg("enter")); cmd != nil {
		t.Fatal("未知主题不应产生异步命令")
	}
	if m.cfg.Theme != before {
		t.Fatalf("未知主题不应改写配置，得到 %q", m.cfg.Theme)
	}
	if !strings.Contains(m.toast, "未知主题") {
		t.Fatalf("toast = %q，期望提示未知主题", m.toast)
	}
}

func TestThemeCycleOrder(t *testing.T) {
	names := ThemeNames()
	if len(names) < 4 {
		t.Fatalf("主题数量 = %d，期望至少 4 个", len(names))
	}
	next := NextTheme("dark", 1)
	if next == "dark" {
		t.Fatal("循环切换应前进到另一个主题")
	}
	if got := NextTheme(next, -1); got != "dark" {
		t.Fatalf("回退一步 = %q，期望 dark", got)
	}
	if got := NextTheme("dark", len(themeOrder)); got != "dark" {
		t.Fatalf("整圈循环 = %q，期望回到 dark", got)
	}
}

func TestThemeDefinitionsComplete(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range themeOrder {
		if seen[name] {
			t.Fatalf("主题 %q 在展示顺序中重复", name)
		}
		seen[name] = true
		th, ok := themes[name]
		if !ok {
			t.Fatalf("展示顺序中的主题 %q 缺少配色定义", name)
		}
		if th.Name != name || th.Label == "" {
			t.Fatalf("主题 %q 元数据不完整：%+v", name, th)
		}
		for field, color := range map[string]lipgloss.Color{
			"Accent": th.Accent, "AccentDim": th.AccentDim, "Muted": th.Muted,
			"Text": th.Text, "Success": th.Success, "Warning": th.Warning,
			"Danger": th.Danger, "Border": th.Border, "BorderFocus": th.BorderFocus,
			"SelectBg": th.SelectBg, "HeaderBg": th.HeaderBg,
		} {
			if color == "" {
				t.Fatalf("主题 %q 缺少 %s 配色", name, field)
			}
		}
	}
	if len(seen) != len(ThemeNames()) {
		t.Fatalf("展示顺序覆盖 %d 个主题，实际定义 %d 个", len(seen), len(ThemeNames()))
	}
}

func TestCoverFitCells(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 300, 300))
	if w, h := coverFitCells(img, 40, 14); w != 28 || h != 14 {
		t.Fatalf("正方形封面 = %dx%d，期望 28x14", w, h)
	}
	wide := image.NewRGBA(image.Rect(0, 0, 600, 200))
	if w, h := coverFitCells(wide, 40, 14); w != 40 || h != 7 {
		t.Fatalf("宽幅封面 = %dx%d，期望 40x7", w, h)
	}
	if w, h := coverFitCells(nil, 40, 14); w != 0 || h != 0 {
		t.Fatalf("空图片 = %dx%d，期望 0x0", w, h)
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
	if m.mode != modeRecent {
		t.Fatalf("tab 后 mode = %v，期望最近播放", m.mode)
	}
	m.Update(keyMsg("shift+tab"))
	if m.mode != modeBrowse {
		t.Fatalf("shift+tab 后 mode = %v，期望浏览页", m.mode)
	}
}

func TestUpdateSettingsCursorNavigation(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.Update(keyMsg("8"))
	if m.mode != modeSettings {
		t.Fatalf("mode = %v，期望设置页", m.mode)
	}
	rows := len(m.settingsRows())
	m.Update(keyMsg("j"))
	if m.settingCursor != 1 {
		t.Fatalf("settingCursor = %d，期望 1", m.settingCursor)
	}
	m.Update(keyMsg("G"))
	if m.settingCursor != rows-1 {
		t.Fatalf("settingCursor = %d，期望 %d", m.settingCursor, rows-1)
	}
	m.Update(keyMsg("g"))
	if m.settingCursor != 0 {
		t.Fatalf("settingCursor = %d，期望 0", m.settingCursor)
	}
}

func TestUpdateSettingsThemeArrowCycle(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.Update(keyMsg("8"))
	rows := m.settingsRows()
	themeIdx := -1
	for i, row := range rows {
		if row.label == "主题" {
			themeIdx = i
			break
		}
	}
	if themeIdx < 0 {
		t.Fatal("设置页缺少主题行")
	}
	m.settingCursor = themeIdx
	before := m.cfg.Theme
	m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if m.cfg.Theme == before {
		t.Fatalf("右键应切换主题，仍为 %q", m.cfg.Theme)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if m.cfg.Theme != before {
		t.Fatalf("左键应回到原主题 %q，得到 %q", before, m.cfg.Theme)
	}
}

func TestUpdateSettingsArrowTabsWhenNotOnTheme(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.Update(keyMsg("8"))
	m.settingCursor = 0
	before := m.cfg.Theme
	m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if m.cfg.Theme != before {
		t.Fatalf("非主题行按右键不应改主题，得到 %q", m.cfg.Theme)
	}
	if m.mode != modeSettings {
		t.Fatalf("左右键不再切标签，mode 应为设置页，得到 %v", m.mode)
	}
}

func TestUpdateSettingsEnterOpensPrompt(t *testing.T) {
	t.Setenv("ASMRONER_HOME", t.TempDir())
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.Update(keyMsg("8"))
	m.settingCursor = settingRowIndex(t, m, "代理")
	_, cmd := m.Update(keyMsg("enter"))
	if !m.prompting {
		t.Fatal("enter 应打开输入框")
	}
	if m.promptAction != "setting:proxy" {
		t.Fatalf("promptAction = %q，期望 setting:proxy", m.promptAction)
	}
	if cmd == nil {
		t.Fatal("打开输入框应返回闪烁命令")
	}
	m.promptInput.SetValue("socks5://127.0.0.1:1080")
	m.Update(keyMsg("enter"))
	if m.cfg.Proxy != "socks5://127.0.0.1:1080" {
		t.Fatalf("Proxy = %q，期望写入新值", m.cfg.Proxy)
	}
}

func TestUpdateSettingsToggleShuffle(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.Update(keyMsg("8"))
	before := m.shuffle
	m.settingCursor = settingRowIndex(t, m, "随机播放")
	m.Update(keyMsg("enter"))
	if m.shuffle == before {
		t.Fatal("enter 随机播放应切换开关")
	}
}

func TestUpdateSettingsReadOnlyRowShowsStatus(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.Update(keyMsg("8"))
	m.settingCursor = settingRowIndex(t, m, "API 地址")
	m.Update(keyMsg("enter"))
	if m.prompting {
		t.Fatal("只读项不应打开输入框")
	}
	if !strings.Contains(m.status, "只读") {
		t.Fatalf("status = %q，期望提示只读项", m.status)
	}
}

func settingRowIndex(t *testing.T, m *Model, label string) int {
	t.Helper()
	for i, row := range m.settingsRows() {
		if row.label == label {
			return i
		}
	}
	t.Fatalf("设置页缺少 %q 行", label)
	return -1
}

func TestUpdateAPIProbeFailureFallsBackToSettings(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(apiProbeMsg{first: false, mirror: "asmr-200", err: errors.New("dial tcp: connection refused")})
	if m.mode != modeSettings {
		t.Fatalf("mode = %v，期望回到设置页", m.mode)
	}
	if !m.setupRequired {
		t.Fatal("探测失败应标记为需要重新配置")
	}
	if !strings.Contains(m.toast, "无法连接 API") {
		t.Fatalf("toast = %q，期望提示无法连接 API", m.toast)
	}
}

func TestGateBlocksNetworkUntilProbe(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.apiReady = false
	_, cmd := m.Update(keyMsg("6"))
	if cmd == nil {
		t.Fatal("连通性未确认时按 2 应先探测")
	}
	if m.mode == modePlaylists {
		t.Fatal("探测未完成前不应切换页面")
	}
	if m.probeAfter == nil {
		t.Fatal("应暂存待重放的操作")
	}
}

func TestGateAllowsWhenReady(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	_, cmd := m.Update(keyMsg("6"))
	if m.mode != modePlaylists {
		t.Fatalf("mode = %v，期望直接切到播放列表", m.mode)
	}
	if m.probeAfter != nil {
		t.Fatal("已确认连通性时不应暂存操作")
	}
	if cmd == nil {
		t.Fatal("切换播放列表应返回加载命令")
	}
}

func TestProbeSuccessReplaysPendingAction(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.apiReady = false
	m.Update(keyMsg("6"))
	cmd := m.handleAPIProbe(apiProbeMsg{seq: m.probeSeq, mirror: "asmr-200"})
	if !m.apiReady {
		t.Fatal("探测成功应标记连通")
	}
	if m.setupRequired {
		t.Fatal("探测成功不应要求重新配置")
	}
	if m.mode != modePlaylists {
		t.Fatalf("mode = %v，期望重放打开播放列表", m.mode)
	}
	if cmd == nil {
		t.Fatal("重放操作应返回加载命令")
	}
}

func TestProbeFailureKeepsPendingAction(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.apiReady = false
	m.Update(keyMsg("6"))
	seq := m.probeSeq
	m.handleAPIProbe(apiProbeMsg{seq: seq, err: context.DeadlineExceeded})
	if m.apiReady {
		t.Fatal("探测失败不应标记连通")
	}
	if m.mode != modeSettings {
		t.Fatalf("mode = %v，期望回到设置页", m.mode)
	}
	if m.probeAfter != nil {
		t.Fatal("探测失败应清空暂存操作")
	}
	if !strings.Contains(m.toast, "连接超时") {
		t.Fatalf("toast = %q，期望提示连接超时", m.toast)
	}
}

func TestStaleProbeResultIgnored(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.apiReady = false
	m.Update(keyMsg("6"))
	if cmd := m.handleAPIProbe(apiProbeMsg{seq: m.probeSeq - 1, err: errors.New("stale")}); cmd != nil {
		t.Fatal("过期探测结果应被忽略")
	}
	if m.setupRequired {
		t.Fatal("过期结果不应改变状态")
	}
}

func TestProbeFailureHintTranslatesErrors(t *testing.T) {
	m := newTestModel(t)
	cases := []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, "连接超时"},
		{&net.DNSError{Err: "no such host", Name: "api.asmr-200.com"}, "域名解析失败"},
		{&api.APIError{Status: 503}, "HTTP 503"},
		{&net.OpError{Op: "dial", Err: errors.New("connection refused")}, "无法连接"},
	}
	for _, c := range cases {
		if got := m.probeFailureHint(c.err); !strings.Contains(got, c.want) {
			t.Fatalf("probeFailureHint(%v) = %q，期望包含 %q", c.err, got, c.want)
		}
	}
}

func TestSetupNoticeShowsConfigProblems(t *testing.T) {
	m := newTestModel(t)
	m.SetConfigProblems([]string{"API 地址无法解析", "代理协议不支持"})
	m.SetSetupRequired(true)
	notice := m.setupNotice()
	if !strings.Contains(notice, "API 地址无法解析") {
		t.Fatalf("notice = %q，期望包含配置问题", notice)
	}
	if !strings.Contains(notice, "代理协议不支持") {
		t.Fatalf("notice = %q，期望包含全部问题", notice)
	}
}

func TestNetworkFailureRevokesReady(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.handleWorksLoaded(worksLoadedMsg{seq: m.seq, err: context.DeadlineExceeded})
	if m.apiReady {
		t.Fatal("网络失败后应撤销连通标记")
	}
	if !m.setupRequired {
		t.Fatal("网络失败后应要求回到设置页")
	}
	if m.setupReason != setupReasonUnreachable {
		t.Fatalf("setupReason = %q，期望 unreachable", m.setupReason)
	}
	if !strings.Contains(m.toast, "连接超时") {
		t.Fatalf("toast = %q，期望提示连接超时", m.toast)
	}
}

func TestNetworkFailureIgnoredForServerError(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.handleWorksLoaded(worksLoadedMsg{seq: m.seq, err: &api.APIError{Status: 500}})
	if !m.apiReady {
		t.Fatal("服务端错误不应撤销连通标记")
	}
	if m.setupRequired {
		t.Fatal("服务端错误不应要求重新配置")
	}
}

func TestStartupProbeFailureShowsSettings(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.apiReady = false
	m.setupRequired = false
	cmd := m.handleAPIProbe(apiProbeMsg{seq: m.probeSeq, first: true, err: context.DeadlineExceeded})
	if cmd != nil {
		t.Fatal("启动探测失败时不应继续加载列表")
	}
	if m.mode != modeSettings {
		t.Fatalf("mode = %v，期望进入设置页", m.mode)
	}
	if !m.setupRequired {
		t.Fatal("启动探测失败应要求用户处理配置")
	}
	if !strings.Contains(m.setupNotice(), "连接超时") {
		t.Fatalf("notice = %q，期望包含连接超时提示", m.setupNotice())
	}
}

func TestStartupProbeSuccessLoadsWorks(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.apiReady = false
	cmd := m.handleAPIProbe(apiProbeMsg{seq: m.probeSeq, first: true, mirror: "asmr-200"})
	if cmd == nil {
		t.Fatal("启动探测成功应加载列表")
	}
	if !m.apiReady {
		t.Fatal("启动探测成功应标记连通")
	}
	if m.mode != modeBrowse {
		t.Fatalf("mode = %v，期望浏览页", m.mode)
	}
}

func TestUpdateListFilterNarrowsWorks(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(keyMsg("F"))
	if !m.filtering {
		t.Fatal("F 应进入筛选输入态")
	}
	m.filterInput.SetValue("测试社")
	m.filter = "测试社"
	m.applyFilter()
	if len(m.works) != 1 {
		t.Fatalf("筛选后 works = %d，期望 1", len(m.works))
	}
	if m.works[0].ID != 300123456 {
		t.Fatalf("筛选结果 ID = %d，期望 300123456", m.works[0].ID)
	}
	m.Update(keyMsg("esc"))
	if m.filter != "" || len(m.works) != len(m.allWorks) {
		t.Fatalf("esc 应清除筛选，filter = %q，works = %d", m.filter, len(m.works))
	}
}

func TestUpdateListFilterMatchesIDAndTag(t *testing.T) {
	m := loadedBrowseModel(t)
	m.filter = "VJ"
	m.applyFilter()
	if len(m.works) != 1 {
		t.Fatalf("按编号筛选 works = %d，期望 1", len(m.works))
	}
	m.filter = "舔耳"
	m.applyFilter()
	if len(m.works) != 1 {
		t.Fatalf("按标签筛选 works = %d，期望 1", len(m.works))
	}
	m.filter = "不存在的关键词"
	m.applyFilter()
	if len(m.works) != 0 {
		t.Fatalf("无匹配时 works = %d，期望 0", len(m.works))
	}
}

func TestUpdateListJumpToID(t *testing.T) {
	m := loadedBrowseModel(t)
	m.cursor = 0
	m.Update(keyMsg("J"))
	if !m.prompting {
		t.Fatal("J 应打开编号定位输入框")
	}
	m.promptInput.SetValue("vj")
	m.Update(keyMsg("enter"))
	if m.cursor != 1 {
		t.Fatalf("cursor = %d，期望定位到第 2 条", m.cursor)
	}
}

func TestUpdateNoticesStackAndExpire(t *testing.T) {
	m := loadedBrowseModel(t)
	m.setToast("第一条")
	m.setStatus("第二条")
	m.setToast("第三条")
	m.setToast("第四条")
	if len(m.notices) != maxNotices {
		t.Fatalf("notices = %d，期望 %d", len(m.notices), maxNotices)
	}
	if m.notices[len(m.notices)-1].text != "第四条" {
		t.Fatalf("最新通知 = %q，期望第四条", m.notices[len(m.notices)-1].text)
	}
	for i := range m.notices {
		m.notices[i].at = time.Now().Add(-time.Minute)
	}
	m.expireNotices()
	if len(m.notices) != 0 {
		t.Fatalf("过期后 notices = %d，期望 0", len(m.notices))
	}
}

func TestHandleSysProxyUnreachableKeepsConfig(t *testing.T) {
	m := newTestModel(t)
	m.cfg.Proxy = ""
	m.probeSeq = 7
	cmd := m.handleSysProxy(sysProxyMsg{
		seq: 7,
		report: sysproxy.Report{
			Detected: "http://127.0.0.1:7890",
			Err:      errors.New("连接被拒绝"),
		},
	})
	if cmd != nil {
		t.Fatal("系统代理不可用时不应触发后续探测")
	}
	if m.cfg.Proxy != "" {
		t.Fatalf("cfg.Proxy = %q，不可用时不应改写配置", m.cfg.Proxy)
	}
	if m.sysProxy != "http://127.0.0.1:7890" {
		t.Fatalf("sysProxy = %q，应记录探测到的地址", m.sysProxy)
	}
	if !strings.Contains(m.proxyNotice, "无法联通网络") {
		t.Fatalf("proxyNotice = %q，应提示无法联通网络", m.proxyNotice)
	}
}

func TestHandleSysProxyMissing(t *testing.T) {
	m := newTestModel(t)
	m.probeSeq = 2
	if cmd := m.handleSysProxy(sysProxyMsg{seq: 2}); cmd != nil {
		t.Fatal("未探测到代理时不应触发后续动作")
	}
	if m.sysProxy != "" || m.proxyNotice != "" {
		t.Fatalf("sysProxy = %q，proxyNotice = %q，均应为空", m.sysProxy, m.proxyNotice)
	}
}

func TestHandleSysProxyStaleSeqIgnored(t *testing.T) {
	m := newTestModel(t)
	m.probeSeq = 9
	if cmd := m.handleSysProxy(sysProxyMsg{seq: 8, report: sysproxy.Report{Detected: "http://127.0.0.1:7890"}}); cmd != nil {
		t.Fatal("过期结果应被忽略")
	}
	if m.sysProxy != "" {
		t.Fatalf("sysProxy = %q，过期结果不应写入", m.sysProxy)
	}
}

func TestMouseClickTabSwitchesMode(t *testing.T) {
	m := loadedBrowseModel(t)
	if _, ok := m.tabAtX(0); ok {
		t.Fatal("最左侧位置不应命中标签")
	}
	clickX := 0
	for x := 1; x < 40; x++ {
		if target, hit := m.tabAtX(x); hit {
			clickX = x
			if target != modeBrowse {
				t.Fatalf("首个标签应为浏览页，得到 %v", target)
			}
			break
		}
	}
	if clickX == 0 {
		t.Fatal("未能在顶栏找到标签命中区域")
	}
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: clickX, Y: 0})
	if m.mode != modeBrowse {
		t.Fatalf("点击第一个标签后 mode = %v，期望浏览页", m.mode)
	}
}

func TestMouseClickListSelectsWork(t *testing.T) {
	m := loadedBrowseModel(t)
	m.cursor = 0
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 4, Y: 3 + m.rowHeight()})
	if m.cursor != 1 {
		t.Fatalf("cursor = %d，期望点击后选中第 2 条", m.cursor)
	}
}

func TestMouseWheelScrollsSettings(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.Update(keyMsg("8"))
	m.settingCursor = 0
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	if m.settingCursor != 1 {
		t.Fatalf("settingCursor = %d，期望 1", m.settingCursor)
	}
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
	if m.settingCursor != 0 {
		t.Fatalf("settingCursor = %d，期望回到 0", m.settingCursor)
	}
}

func TestSettingsDisplayHasGroupHeaders(t *testing.T) {
	m := newTestModel(t)
	entries := m.settingsDisplay(m.settingsRows())
	headers := 0
	for _, entry := range entries {
		if entry.row < 0 {
			headers++
		}
	}
	if headers < 5 {
		t.Fatalf("分组标题 = %d，期望至少 5 个", headers)
	}
	if len(entries) != len(m.settingsRows())+headers {
		t.Fatalf("展示条目 = %d，期望 %d", len(entries), len(m.settingsRows())+headers)
	}
}

func TestSettingsGroupCollapseHidesRows(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.Update(keyMsg("8"))
	rows := m.settingsRows()
	m.settingCursor = settingRowIndex(t, m, "代理")
	group := rows[m.settingCursor].group
	before := len(m.settingsDisplay(rows))
	m.Update(keyMsg("z"))
	if !m.collapsed[group] {
		t.Fatalf("z 应折叠分组 %q", group)
	}
	after := len(m.settingsDisplay(rows))
	if after >= before {
		t.Fatalf("折叠后条目 = %d，期望少于 %d", after, before)
	}
	entries := m.settingsDisplay(rows)
	if m.displayIndexOf(entries, m.settingCursor) < 0 {
		t.Fatal("折叠后光标应退回到可见行")
	}
	m.Update(keyMsg("z"))
	if len(m.collapsed) < 2 {
		t.Fatal("第二次 z 应折叠光标所在分组")
	}
	m.Update(keyMsg("Z"))
	if len(m.collapsed) != 0 {
		t.Fatal("Z 应展开所有分组")
	}
	if len(m.settingsDisplay(rows)) != before {
		t.Fatal("展开后条目数应恢复")
	}
}

func TestSettingsNavigationSkipsCollapsedRows(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m.Update(keyMsg("8"))
	rows := m.settingsRows()
	m.collapsed["外观"] = true
	m.settingCursor = settingRowIndex(t, m, "测试连通性")
	m.Update(keyMsg("j"))
	if rows[m.settingCursor].group == "外观" {
		t.Fatalf("j 不应跳到已折叠分组，cursor = %d", m.settingCursor)
	}
}

func TestDetailArrowKeysPageTracks(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 24})
	m.mode = modeDetail
	m.detail = sampleWorks()[0]
	tracks := make([]api.TrackFile, 0, 40)
	for i := 0; i < 40; i++ {
		tracks = append(tracks, api.TrackFile{Path: "track.mp3", Title: "音轨"})
	}
	m.tracks = tracks
	m.trackCursor = 0
	m.trackOffset = 0
	rows := m.trackRows()
	m.Update(keyMsg("right"))
	if m.trackCursor != rows {
		t.Fatalf("trackCursor = %d，期望翻页到 %d", m.trackCursor, rows)
	}
	m.Update(keyMsg("left"))
	if m.trackCursor != 0 {
		t.Fatalf("trackCursor = %d，期望翻回 0", m.trackCursor)
	}
	m.Update(keyMsg("left"))
	if m.trackCursor != 0 {
		t.Fatalf("首屏再翻页应停在 0，实际 %d", m.trackCursor)
	}
}

func TestTabOrderFollowsUsageFrequency(t *testing.T) {
	want := []mode{modeBrowse, modeRecent, modePopular, modeRadio, modeTaxonomy, modePlaylists, modeReviews, modeSettings, modeLogin}
	tabs := appTabs()
	if len(tabs) != len(want) {
		t.Fatalf("标签数 = %d，期望 %d", len(tabs), len(want))
	}
	for i, tab := range tabs {
		if tab.mode != want[i] {
			t.Fatalf("第 %d 个标签 = %v，期望 %v", i+1, tab.mode, want[i])
		}
	}
}

func TestEscReturnsToPreviousTab(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(keyMsg("8"))
	if m.mode != modeSettings {
		t.Fatalf("按 8 应进入设置页，实际 %v", m.mode)
	}
	m.Update(keyMsg("esc"))
	if m.mode != modeBrowse {
		t.Fatalf("设置页 esc 应回到浏览页，实际 %v", m.mode)
	}

	m.Update(keyMsg("7"))
	if m.mode != modeReviews {
		t.Fatalf("按 7 应进入收藏页，实际 %v", m.mode)
	}
	m.Update(keyMsg("8"))
	m.Update(keyMsg("esc"))
	if m.mode != modeReviews {
		t.Fatalf("设置页 esc 应回到收藏页，实际 %v", m.mode)
	}

	m.Update(keyMsg("9"))
	if m.mode != modeLogin {
		t.Fatalf("按 9 应进入账户页，实际 %v", m.mode)
	}
	m.Update(keyMsg("esc"))
	if m.mode != modeReviews {
		t.Fatalf("账户页 esc 应回到收藏页，实际 %v", m.mode)
	}
}

func TestTaxonomyEscReturnsToOriginTab(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(keyMsg("7"))
	m.Update(keyMsg("5"))
	if m.mode != modeTaxonomy {
		t.Fatalf("按 5 应进入分类页，实际 %v", m.mode)
	}
	m.Update(keyMsg("esc"))
	if m.mode != modeReviews {
		t.Fatalf("分类页 esc 应回到收藏页，实际 %v", m.mode)
	}
}

func TestTaxonomySourceListEscReturnsToTaxonomy(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(keyMsg("5"))
	m.openTagSource(12, "舔耳")
	if m.mode != modeBrowse || m.listSource != sourceTag {
		t.Fatalf("标签列表 mode = %v source = %v", m.mode, m.listSource)
	}
	m.Update(keyMsg("esc"))
	if m.mode != modeTaxonomy {
		t.Fatalf("标签列表 esc 应回到分类页，实际 %v", m.mode)
	}
	if m.listSource != sourceBrowse {
		t.Fatalf("esc 后应恢复浏览来源，实际 %v", m.listSource)
	}
}

func TestPlaylistWorksEscReturnsToPlaylists(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(keyMsg("6"))
	m.playlists = []api.Playlist{{ID: "p1", Name: "睡前合集"}}
	m.playlistCursor = 0
	m.Update(keyMsg("enter"))
	if m.mode != modePlaylistWorks {
		t.Fatalf("enter 应打开播放列表内容，实际 %v", m.mode)
	}
	m.Update(keyMsg("esc"))
	if m.mode != modePlaylists {
		t.Fatalf("esc 应回到播放列表页，实际 %v", m.mode)
	}
}

func taxonomyModel(t *testing.T) *Model {
	t.Helper()
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	m.mode = modeTaxonomy
	m.taxLoaded = true
	m.taxTags = []api.Tag{{ID: 1, Name: "舔耳"}, {ID: 2, Name: "耳语"}}
	return m
}

func TestTaxonomyEscClearsFilterBeforeLeaving(t *testing.T) {
	m := taxonomyModel(t)
	m.Update(keyMsg("F"))
	m.Update(keyMsg("舔"))
	if m.taxFilter != "舔" {
		t.Fatalf("输入应即时过滤，实际 %q", m.taxFilter)
	}
	m.Update(keyMsg("enter"))
	if m.taxFiltering || m.taxFilter != "舔" {
		t.Fatalf("enter 应保留过滤并退出输入，filtering = %v filter = %q", m.taxFiltering, m.taxFilter)
	}
	m.Update(keyMsg("esc"))
	if m.mode != modeTaxonomy || m.taxFilter != "" {
		t.Fatalf("esc 应先清除筛选并留在分类页，实际 mode = %v filter = %q", m.mode, m.taxFilter)
	}
	if len(m.taxItems()) != 2 {
		t.Fatalf("清除后应显示全部条目，实际 %d", len(m.taxItems()))
	}
	m.Update(keyMsg("esc"))
	if m.mode == modeTaxonomy {
		t.Fatalf("再次 esc 应退出分类页，实际仍为 %v", m.mode)
	}
}

func TestTaxonomyFilterEscRestoresPreviousKeyword(t *testing.T) {
	m := taxonomyModel(t)
	m.taxFilter = "舔耳"
	m.Update(keyMsg("F"))
	m.Update(keyMsg("语"))
	if m.taxFilter != "舔耳语" {
		t.Fatalf("编辑时应即时过滤，实际 %q", m.taxFilter)
	}
	m.Update(keyMsg("esc"))
	if m.taxFilter != "舔耳" {
		t.Fatalf("esc 应恢复进入编辑前的关键词，实际 %q", m.taxFilter)
	}
	if m.taxFilterInput.Value() != "舔耳" {
		t.Fatalf("输入框应恢复为原关键词，实际 %q", m.taxFilterInput.Value())
	}
}

func TestTabCyclesThroughAllTabs(t *testing.T) {
	m := loadedBrowseModel(t)
	want := appTabs()
	m.Update(keyMsg("2"))
	for i := 1; i <= len(want); i++ {
		idx := (i + 1) % len(want)
		m.Update(keyMsg("tab"))
		if m.mode != want[idx].mode {
			t.Fatalf("第 %d 次 tab 后 mode = %v，期望 %v", i, m.mode, want[idx].mode)
		}
	}
	if m.mode != modeRecent {
		t.Fatalf("循环一圈应回到最近播放，实际 %v", m.mode)
	}
	m.Update(keyMsg("shift+tab"))
	if m.mode != modeBrowse {
		t.Fatalf("shift+tab 应回退到浏览页，实际 %v", m.mode)
	}
}

func TestTabEscapesInputPages(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(keyMsg("5"))
	if m.mode != modeTaxonomy {
		t.Fatalf("按 5 应进入分类页，实际 %v", m.mode)
	}
	m.Update(keyMsg("tab"))
	if m.mode != modePlaylists {
		t.Fatalf("分类页 tab 应切到播放列表，实际 %v", m.mode)
	}

	m.Update(keyMsg("9"))
	if m.mode != modeLogin {
		t.Fatalf("按 9 应进入账户页，实际 %v", m.mode)
	}
	m.Update(keyMsg("tab"))
	if m.mode != modeBrowse {
		t.Fatalf("账户页 tab 应回到浏览页，实际 %v", m.mode)
	}
	m.Update(keyMsg("shift+tab"))
	if m.mode != modeLogin {
		t.Fatalf("shift+tab 应从浏览页回到账户页，实际 %v", m.mode)
	}
}

func TestLoginUpDownMovesFieldFocus(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(keyMsg("9"))
	m.Update(keyMsg("down"))
	if m.loginFocus != 1 {
		t.Fatalf("down 后焦点 = %d，期望密码字段", m.loginFocus)
	}
	m.Update(keyMsg("up"))
	if m.loginFocus != 0 {
		t.Fatalf("up 后焦点 = %d，期望用户名字段", m.loginFocus)
	}
}

func TestTaxonomyFilterTabCyclesTabs(t *testing.T) {
	m := taxonomyModel(t)
	m.Update(keyMsg("F"))
	m.Update(keyMsg("舔"))
	m.Update(keyMsg("tab"))
	if m.mode != modePlaylists {
		t.Fatalf("过滤中 tab 应切到播放列表，实际 %v", m.mode)
	}
	if m.taxFiltering {
		t.Fatal("离开分类页后应退出过滤输入态")
	}
	if m.taxFilter != "舔" {
		t.Fatalf("过滤词应保留，实际 %q", m.taxFilter)
	}
}

func TestNowPlayingTabClosesOverlayAndSwitches(t *testing.T) {
	m := loadedBrowseModel(t)
	m.nowPlaying = true
	m.Update(keyMsg("tab"))
	if m.nowPlaying {
		t.Fatal("tab 应关闭播放页")
	}
	if m.mode != modeRecent {
		t.Fatalf("tab 后 mode = %v，期望最近播放", m.mode)
	}
}

// TestReturnToPlayerFromAnyPage 覆盖「esc 退出播放页 → tab 切到其他页面 → 再回播放页」的完整路径。
func TestReturnToPlayerFromAnyPage(t *testing.T) {
	m := loadedBrowseModel(t)
	track := player.Track{WorkID: 123456, Title: "第一轨", Path: "track.mp3", URL: "http://127.0.0.1:1/track.mp3"}
	m.queue = []player.Track{track}
	if cmd := m.playQueueAt(0, 0); cmd == nil {
		t.Fatal("点播应返回后台加载命令")
	}
	m.Update(keyMsg("esc"))
	if m.nowPlaying {
		t.Fatal("esc 应关闭播放页")
	}

	m.Update(keyMsg("tab"))
	page := m.mode
	if page == modeBrowse {
		t.Fatalf("tab 应切到其他标签，实际仍是 %v", page)
	}

	m.Update(keyMsg("v"))
	if !m.nowPlaying {
		t.Fatal("有播放内容时按 v 应回到播放页")
	}
	if m.mode != page {
		t.Fatalf("打开播放页不应改变底层页面，mode = %v，期望 %v", m.mode, page)
	}

	m.Update(keyMsg("esc"))
	if m.nowPlaying {
		t.Fatal("esc 应关闭播放页")
	}
	if m.mode != page {
		t.Fatalf("关闭播放页后应回到原页面 %v，实际 %v", page, m.mode)
	}
}

// TestOpenPlayerWithoutPlayback 没有在播放的内容时不应打开空白播放页。
func TestOpenPlayerWithoutPlayback(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(keyMsg("v"))
	if m.nowPlaying {
		t.Fatal("没有播放内容时按 v 不应进入播放页")
	}
	if !strings.Contains(m.toast, "没有正在播放") {
		t.Fatalf("toast = %q，期望提示没有正在播放的内容", m.toast)
	}
}

// TestMouseClickPlayerLineOpensPlayer 点击底栏播放信息一行等同于按 v。
func TestMouseClickPlayerLineOpensPlayer(t *testing.T) {
	m := loadedBrowseModel(t)
	track := player.Track{WorkID: 123456, Title: "第一轨", Path: "track.mp3", URL: "http://127.0.0.1:1/track.mp3"}
	m.queue = []player.Track{track}
	m.playQueueAt(0, 0)
	m.Update(keyMsg("esc"))

	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 4, Y: m.bodyHeight() + 1})
	if !m.nowPlaying {
		t.Fatal("点击底栏播放信息应进入播放页")
	}
}

// TestOpenPlayerKeepsRadioPage 从非随心听页面进入播放页时，esc 应回到原页面而不是跳去随心听。
func TestOpenPlayerKeepsRadioPage(t *testing.T) {
	m := loadedBrowseModel(t)
	m.radio = true
	m.radioCurrent = sampleWorks()[0]
	m.npTitle = "第一轨"
	m.mode = modeSettings

	m.Update(keyMsg("v"))
	if !m.nowPlaying {
		t.Fatal("随心听播放中按 v 应进入播放页")
	}
	m.Update(keyMsg("esc"))
	if m.nowPlaying {
		t.Fatal("esc 应关闭播放页")
	}
	if m.mode != modeSettings {
		t.Fatalf("esc 后 mode = %v，期望回到设置页", m.mode)
	}
}

// TestHintLineShowsPlayerEntry 有播放时底栏提示应给出回播放页的入口。
func TestHintLineShowsPlayerEntry(t *testing.T) {
	m := loadedBrowseModel(t)
	track := player.Track{WorkID: 123456, Title: "第一轨", Path: "track.mp3", URL: "http://127.0.0.1:1/track.mp3"}
	m.queue = []player.Track{track}
	m.playQueueAt(0, 0)
	m.Update(keyMsg("esc"))

	view := m.View()
	if !strings.Contains(view, "v 播放页") {
		t.Fatal("有播放内容时底栏应提示 v 播放页")
	}
}

// TestCommandNpOpensPlayer 命令面板的 np 与按键 v 行为一致。
func TestCommandNpOpensPlayer(t *testing.T) {
	m := loadedBrowseModel(t)
	track := player.Track{WorkID: 123456, Title: "第一轨", Path: "track.mp3", URL: "http://127.0.0.1:1/track.mp3"}
	m.queue = []player.Track{track}
	m.playQueueAt(0, 0)
	m.Update(keyMsg("esc"))
	m.mode = modePlaylists

	m.runCommand("np")
	if !m.nowPlaying {
		t.Fatal("np 命令应进入播放页")
	}
	if m.mode != modePlaylists {
		t.Fatalf("np 命令不应改变底层页面，mode = %v", m.mode)
	}
}

// drainCmd 同步执行命令并把列表加载结果回灌给模型，便于断言清空后的页面状态。
func drainCmd(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, sub := range msg {
			drainCmd(t, m, sub)
		}
	case worksLoadedMsg:
		m.Update(msg)
	}
}

func seedRecent(t *testing.T, m *Model) []api.Work {
	t.Helper()
	// 关掉封面加载，避免测试真的去请求远端图片。
	m.coverOn = false
	works := sampleWorks()
	ctx := context.Background()
	if err := m.store.UpsertWorks(ctx, works); err != nil {
		t.Fatalf("upsert works: %v", err)
	}
	if err := m.store.SaveHistory(ctx, store.History{WorkID: works[0].ID, TrackIndex: 1, PositionMS: 30000, DurationMS: 100000}); err != nil {
		t.Fatalf("save history: %v", err)
	}
	if err := m.store.SaveHistory(ctx, store.History{WorkID: works[1].ID, TrackIndex: 0, PositionMS: 5000}); err != nil {
		t.Fatalf("save history: %v", err)
	}
	return works
}

// TestRecentClearByKey D 键应弹出确认框，输入 yes 后清空最近播放列表。
func TestRecentClearByKey(t *testing.T) {
	m := newTestModel(t)
	works := seedRecent(t, m)
	drainCmd(t, m, m.openRecent())
	if len(m.works) != 2 {
		t.Fatalf("最近播放应有 2 条，实际 %d", len(m.works))
	}

	m.Update(keyMsg("D"))
	if !m.prompting || m.promptAction != "clear-recent" {
		t.Fatalf("D 键应弹出清空确认框，prompting=%v action=%q", m.prompting, m.promptAction)
	}
	for _, r := range "yes" {
		m.Update(keyMsg(string(r)))
	}
	_, cmd := m.Update(keyMsg("enter"))
	drainCmd(t, m, cmd)

	if m.mode != modeRecent {
		t.Fatalf("清空后应停留在最近播放页，实际 %v", m.mode)
	}
	if len(m.works) != 0 {
		t.Fatalf("清空后列表应为空，实际 %d 条", len(m.works))
	}
	played, err := m.store.PlayedWorks(context.Background(), 10)
	if err != nil {
		t.Fatalf("played works: %v", err)
	}
	if len(played) != 0 {
		t.Fatalf("清空后最近播放记录应为空，实际 %d 条", len(played))
	}
	history, ok, err := m.store.LoadHistory(context.Background(), works[0].ID)
	if err != nil || !ok || history.PositionMS != 30000 {
		t.Fatalf("清空列表不应丢掉播放断点，ok=%v err=%v history=%+v", ok, err, history)
	}
}

// TestRecentConfirmEnterWithoutYesKeepsPrompt 直接回车不算确认：确认框保留并提示需要输入 yes。
func TestRecentConfirmEnterWithoutYesKeepsPrompt(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	seedRecent(t, m)
	drainCmd(t, m, m.openRecent())

	m.Update(keyMsg("D"))
	if !m.prompting {
		t.Fatal("D 键应弹出确认框")
	}
	// 打开确认框时就应明确告知要输入 yes，而不是只写 enter 确认。
	if !strings.Contains(m.toast, "yes") {
		t.Fatalf("打开确认框应提示输入 yes，实际 toast = %q", m.toast)
	}
	if view := m.View(); !strings.Contains(view, "输入 yes") {
		t.Fatalf("底栏应提示输入 yes，实际视图：\n%s", view)
	}

	m.Update(keyMsg("enter"))
	if !m.prompting || m.promptAction != "clear-recent" {
		t.Fatalf("未输入 yes 回车不应关闭确认框，prompting=%v action=%q", m.prompting, m.promptAction)
	}
	if !strings.Contains(m.toast, "需要输入 yes") {
		t.Fatalf("toast = %q，期望提示需要输入 yes", m.toast)
	}
	if len(m.works) != 2 {
		t.Fatalf("未确认时不应改动列表，实际 %d 条", len(m.works))
	}

	// 错拼也不应放行，且不应关闭确认框。
	for _, r := range "yess" {
		m.Update(keyMsg(string(r)))
	}
	m.Update(keyMsg("enter"))
	if !m.prompting {
		t.Fatal("错拼输入不应关闭确认框")
	}
	if len(m.works) != 2 {
		t.Fatalf("错拼输入不应改动列表，实际 %d 条", len(m.works))
	}
}

// TestRecentClearCancelled 确认框输入非 yes 时保留记录。
func TestRecentClearCancelled(t *testing.T) {
	m := newTestModel(t)
	seedRecent(t, m)
	drainCmd(t, m, m.openRecent())

	m.Update(keyMsg("D"))
	for _, r := range "no" {
		m.Update(keyMsg(string(r)))
	}
	_, cmd := m.Update(keyMsg("enter"))
	drainCmd(t, m, cmd)

	if len(m.works) != 2 {
		t.Fatalf("取消后记录应保留，实际 %d 条", len(m.works))
	}
	if !strings.Contains(m.toast, "已取消清空") {
		t.Fatalf("toast = %q，期望提示已取消清空", m.toast)
	}
}

// TestRecentClearEmptyShowsStatus 列表已空时按 D 只给提示，不弹确认框。
func TestRecentClearEmptyShowsStatus(t *testing.T) {
	m := newTestModel(t)
	drainCmd(t, m, m.openRecent())
	m.Update(keyMsg("D"))
	if m.prompting {
		t.Fatal("列表为空时不应弹出确认框")
	}
	if !strings.Contains(m.toast, "已经是空的") {
		t.Fatalf("toast = %q，期望提示列表已空", m.toast)
	}
}

// TestRecentRemoveByLowercaseD 小写 d 移除光标所在的作品，其余记录保留。
func TestRecentRemoveByLowercaseD(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 32})
	works := seedRecent(t, m)
	drainCmd(t, m, m.openRecent())
	if len(m.works) != 2 {
		t.Fatalf("最近播放应有 2 条，实际 %d", len(m.works))
	}

	m.Update(keyMsg("d"))
	if !m.prompting || m.promptAction != "remove-recent" {
		t.Fatalf("小写 d 应弹出移除确认框，prompting=%v action=%q", m.prompting, m.promptAction)
	}
	target := m.works[m.cursor].ID
	removedTitle := m.works[m.cursor].Title
	if !strings.Contains(m.promptInput.Placeholder, api.FormatWorkID(target)) {
		t.Fatalf("确认框应带上目标编号，实际 %q", m.promptInput.Placeholder)
	}
	for _, r := range "yes" {
		m.Update(keyMsg(string(r)))
	}
	_, cmd := m.Update(keyMsg("enter"))
	drainCmd(t, m, cmd)

	if m.mode != modeRecent {
		t.Fatalf("移除后应停留在最近播放页，实际 %v", m.mode)
	}
	if len(m.works) != 1 {
		t.Fatalf("移除后应剩 1 条，实际 %d", len(m.works))
	}
	for _, w := range m.works {
		if w.ID == target {
			t.Fatalf("被移除的作品 %s 不应还在列表里", api.FormatWorkID(target))
		}
	}
	// 视图必须跟着刷新，被移除的作品不应再被渲染出来。
	if view := m.View(); strings.Contains(view, removedTitle) {
		t.Fatalf("视图仍在渲染被移除的作品 %q", removedTitle)
	}
	played, err := m.store.PlayedWorks(context.Background(), 10)
	if err != nil {
		t.Fatalf("played works: %v", err)
	}
	if len(played) != 1 || played[0].ID == target {
		t.Fatalf("库中应只剩另一条记录，实际 %+v", played)
	}
	history, ok, err := m.store.LoadHistory(context.Background(), works[0].ID)
	if err != nil || !ok || history.PositionMS != 30000 {
		t.Fatalf("单条移除不应丢掉播放断点，ok=%v err=%v history=%+v", ok, err, history)
	}
}

// TestRecentRemoveCancelled 取消移除时列表保持不变。
func TestRecentRemoveCancelled(t *testing.T) {
	m := newTestModel(t)
	seedRecent(t, m)
	drainCmd(t, m, m.openRecent())

	m.Update(keyMsg("d"))
	for _, r := range "no" {
		m.Update(keyMsg(string(r)))
	}
	_, cmd := m.Update(keyMsg("enter"))
	drainCmd(t, m, cmd)

	if len(m.works) != 2 {
		t.Fatalf("取消后记录应保留，实际 %d 条", len(m.works))
	}
	if !strings.Contains(m.toast, "已取消移除") {
		t.Fatalf("toast = %q，期望提示已取消移除", m.toast)
	}
}

// TestRecentRemoveLastItemKeepsCursorValid 移除最后一条后光标应回落到有效位置。
func TestRecentRemoveLastItemKeepsCursorValid(t *testing.T) {
	m := newTestModel(t)
	m.coverOn = false
	works := sampleWorks()
	ctx := context.Background()
	if err := m.store.UpsertWorks(ctx, works); err != nil {
		t.Fatalf("upsert works: %v", err)
	}
	if err := m.store.SaveHistory(ctx, store.History{WorkID: works[0].ID, PositionMS: 1000}); err != nil {
		t.Fatalf("save history: %v", err)
	}
	drainCmd(t, m, m.openRecent())

	m.Update(keyMsg("d"))
	for _, r := range "yes" {
		m.Update(keyMsg(string(r)))
	}
	_, cmd := m.Update(keyMsg("enter"))
	drainCmd(t, m, cmd)

	if len(m.works) != 0 {
		t.Fatalf("应清空列表，实际 %d 条", len(m.works))
	}
	if m.cursor != 0 {
		t.Fatalf("空列表光标应为 0，实际 %d", m.cursor)
	}
}

// TestCommandRecentClear 命令行 :recent clear 与 D 键共用确认流程。
func TestCommandRecentClear(t *testing.T) {
	m := loadedBrowseModel(t)
	seedRecent(t, m)
	m.runCommand("recent clear")
	if !m.prompting || m.promptAction != "clear-recent" {
		t.Fatalf("命令应弹出清空确认框，prompting=%v action=%q", m.prompting, m.promptAction)
	}
	for _, r := range "yes" {
		m.Update(keyMsg(string(r)))
	}
	_, cmd := m.Update(keyMsg("enter"))
	drainCmd(t, m, cmd)

	if m.mode != modeBrowse {
		t.Fatalf("在其他页面清空不应切换页面，mode = %v", m.mode)
	}
	if len(m.works) != len(sampleWorks()) {
		t.Fatalf("在其他页面清空不应替换当前列表，实际 %d 条", len(m.works))
	}
	played, err := m.store.PlayedWorks(context.Background(), 10)
	if err != nil {
		t.Fatalf("played works: %v", err)
	}
	if len(played) != 0 {
		t.Fatalf("记录应被清空，实际 %d 条", len(played))
	}
}
