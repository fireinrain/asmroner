package ui

import (
	"errors"
	"testing"

	"github.com/fireinrain/asmroner/internal/api"
	"github.com/fireinrain/asmroner/internal/player"
)

var errTestDetail = errors.New("detail failed")

// detailModelWithTracks 构造一个已进入详情页、带有各类文件的模型。
func detailModelWithTracks(t *testing.T) *Model {
	t.Helper()
	m := loadedBrowseModel(t)
	m.Update(detailLoadedMsg{
		seq:  m.seq,
		work: sampleWorks()[0],
		tracks: []api.TrackFile{
			{Path: "01.mp3", Title: "01 开场", Kind: api.NodeAudio, URL: "https://cdn/01.mp3", Duration: 120},
			{Path: "02.mp3", Title: "02 耳语", Kind: api.NodeAudio, URL: "https://cdn/02.mp3", Duration: 90},
			{Path: "sub/01.vtt", Title: "01.vtt", Kind: api.NodeText, URL: "https://cdn/01.vtt"},
			{Path: "images/cover.jpg", Title: "cover.jpg", Kind: api.NodeImage, URL: "https://cdn/cover.jpg"},
			{Path: "readme.txt", Title: "readme.txt", Kind: api.NodeText, URL: "https://cdn/readme.txt"},
		},
	})
	return m
}

func TestTrackCategoryGrouping(t *testing.T) {
	m := detailModelWithTracks(t)
	if m.mode != modeDetail {
		t.Fatalf("mode = %v，期望详情页", m.mode)
	}
	if m.trackFilter != -1 {
		t.Fatalf("默认分类 = %d，期望全部(-1)", m.trackFilter)
	}
	if got := len(m.trackView()); got != len(m.tracks) {
		t.Fatalf("全部视图 = %d，期望 %d", got, len(m.tracks))
	}
	counts := m.trackCounts()
	if counts[trackCatAudio] != 2 {
		t.Fatalf("音频 = %d，期望 2", counts[trackCatAudio])
	}
	if counts[trackCatSubtitle] != 1 {
		t.Fatalf("字幕 = %d，期望 1", counts[trackCatSubtitle])
	}
	if counts[trackCatImage] != 1 {
		t.Fatalf("图片 = %d，期望 1", counts[trackCatImage])
	}
	if counts[trackCatDocument] != 1 {
		t.Fatalf("文档 = %d，期望 1", counts[trackCatDocument])
	}
}

func TestTrackFilterCycle(t *testing.T) {
	m := detailModelWithTracks(t)
	m.Update(keyMsg("t"))
	if m.trackFilter != trackCatAudio {
		t.Fatalf("t 后分类 = %d，期望音频", m.trackFilter)
	}
	if got := len(m.trackView()); got != 2 {
		t.Fatalf("音频视图 = %d，期望 2", got)
	}
	m.Update(keyMsg("t"))
	if m.trackFilter != trackCatSubtitle {
		t.Fatalf("再按 t 分类 = %d，期望字幕", m.trackFilter)
	}
	m.Update(keyMsg("T"))
	if m.trackFilter != trackCatAudio {
		t.Fatalf("T 回退后分类 = %d，期望音频", m.trackFilter)
	}
	m.Update(keyMsg("T"))
	if m.trackFilter != -1 {
		t.Fatalf("T 回退到全部后分类 = %d，期望 -1", m.trackFilter)
	}
	m.Update(keyMsg("T"))
	if m.trackFilter != trackCatTotal-1 {
		t.Fatalf("全部回退分类 = %d，期望 %d", m.trackFilter, trackCatTotal-1)
	}
}

func TestTrackFilterNonAudioNotPlayable(t *testing.T) {
	m := detailModelWithTracks(t)
	m.trackFilter = trackCatSubtitle
	m.trackCursor = 0
	_, cmd := m.Update(keyMsg("enter"))
	if cmd != nil {
		t.Fatal("字幕文件不应触发播放命令")
	}
	if m.status == "" && m.toast == "" {
		t.Fatal("应提示字幕不可播放")
	}
}

func TestRecentTabUsesLocalHistory(t *testing.T) {
	m := loadedBrowseModel(t)
	_, cmd := m.Update(keyMsg("2"))
	if cmd == nil {
		t.Fatal("最近播放应触发本地加载")
	}
	if m.mode != modeRecent {
		t.Fatalf("mode = %v，期望最近播放", m.mode)
	}
	if m.listSource != sourceRecent {
		t.Fatalf("来源 = %v，期望最近播放", m.listSource)
	}
	m.Update(worksLoadedMsg{
		seq:    m.seq,
		source: sourceRecent,
		works:  sampleWorks(),
	})
	if len(m.works) != 2 {
		t.Fatalf("最近播放列表 = %d，期望 2", len(m.works))
	}
	if _, cmd := m.Update(keyMsg("right")); cmd != nil {
		t.Fatal("最近播放不应翻页")
	}
	if m.status == "" {
		t.Fatal("应提示最近播放不分页")
	}
}

func TestPopularTab(t *testing.T) {
	m := loadedBrowseModel(t)
	_, cmd := m.Update(keyMsg("3"))
	if cmd == nil {
		t.Fatal("热门推荐应触发加载")
	}
	if m.mode != modePopular {
		t.Fatalf("mode = %v，期望热门推荐", m.mode)
	}
	if m.listSource != sourcePopular {
		t.Fatalf("来源 = %v，期望热门推荐", m.listSource)
	}
	if m.listTitle != "热门推荐" {
		t.Fatalf("标题 = %q", m.listTitle)
	}
}

func TestTaxonomyPage(t *testing.T) {
	m := loadedBrowseModel(t)
	_, cmd := m.Update(keyMsg("4"))
	if cmd == nil {
		t.Fatal("分类页首次进入应加载数据")
	}
	if m.mode != modeTaxonomy {
		t.Fatalf("mode = %v，期望分类页", m.mode)
	}
	if !m.taxLoading {
		t.Fatal("应处于分类加载状态")
	}
	m.Update(taxonomyLoadedMsg{
		tags:    []api.Tag{{ID: 12, Name: "舔耳", Count: 100}},
		circles: []api.Circle{{ID: "c1", Name: "静音工作室", Count: 50}},
		vas:     []api.Va{{ID: "v1", Name: "小铃", Count: 80}},
	})
	if !m.taxLoaded || m.taxLoading {
		t.Fatal("分类数据加载完成后状态不正确")
	}
	if got := len(m.taxItems()); got != 1 {
		t.Fatalf("标签条目 = %d，期望 1", got)
	}
	m.Update(keyMsg("2"))
	if m.taxKind != 1 {
		t.Fatalf("taxKind = %d，期望社团", m.taxKind)
	}
	if items := m.taxItems(); len(items) != 1 || items[0].name != "静音工作室" {
		t.Fatalf("社团条目 = %+v", items)
	}
	m.Update(keyMsg("3"))
	if m.taxKind != 2 {
		t.Fatalf("taxKind = %d，期望声优", m.taxKind)
	}
	m.Update(keyMsg("tab"))
	if m.taxKind != 0 {
		t.Fatalf("tab 后 taxKind = %d，期望回到标签", m.taxKind)
	}
	m.taxFilter = "舔"
	if got := len(m.taxItems()); got != 1 {
		t.Fatalf("过滤后条目 = %d，期望 1", got)
	}
	m.taxFilter = "不存在"
	if got := len(m.taxItems()); got != 0 {
		t.Fatalf("无匹配条目 = %d，期望 0", got)
	}
	m.taxFilter = ""
	m.taxCursor = 0
	_, cmd = m.Update(keyMsg("enter"))
	if cmd == nil {
		t.Fatal("enter 应打开标签作品列表")
	}
	if m.listSource != sourceTag || m.tagID != 12 {
		t.Fatalf("来源 = %v tagID = %d", m.listSource, m.tagID)
	}
}

func TestRadioLifecycle(t *testing.T) {
	m := loadedBrowseModel(t)
	m.Update(radioReadyMsg{works: sampleWorks()})
	if !m.radio {
		t.Fatal("收到候选后应开启随心听")
	}
	if len(m.radioQueue) != 2 {
		t.Fatalf("候选 = %d，期望 2", len(m.radioQueue))
	}
	m.radioStop()
	if m.radio || m.radioQueue != nil || m.radioIdx != 0 {
		t.Fatal("关闭随心听后状态应复位")
	}
}

func TestRadioContinuesOnEnd(t *testing.T) {
	m := loadedBrowseModel(t)
	m.queue = nil
	m.queueIdx = 0
	m.radio = true
	m.radioQueue = sampleWorks()
	m.radioIdx = 0
	_, cmd := m.Update(playerEventMsg{ev: player.Event{Kind: player.EventEnded}})
	if cmd == nil {
		t.Fatal("随心听开启且队列播完时应继续加载下一部")
	}
	if !m.radioPending {
		t.Fatal("应进入随心听加载中状态")
	}
}

func TestRadioStopsWhenDetailFails(t *testing.T) {
	m := loadedBrowseModel(t)
	m.radio = true
	m.radioPending = true
	m.Update(detailLoadedMsg{seq: m.seq, err: errTestDetail})
	if m.radio || m.radioPending {
		t.Fatal("加载失败后应关闭随心听")
	}
}

func TestNeighborsLoaded(t *testing.T) {
	m := loadedBrowseModel(t)
	m.npNeighborSeq = 3
	m.Update(neighborsLoadedMsg{workID: 123456, seq: 3, works: sampleWorks()})
	if len(m.npNeighbors) != 2 {
		t.Fatalf("相似推荐 = %d，期望 2", len(m.npNeighbors))
	}
	if m.npNeighborsFor != 123456 {
		t.Fatalf("npNeighborsFor = %d", m.npNeighborsFor)
	}
	m.Update(neighborsLoadedMsg{workID: 999, seq: 2, works: sampleWorks()})
	if m.npNeighborsFor != 123456 {
		t.Fatal("过期序号不应覆盖当前相似推荐")
	}
}

func TestRegistrationGatedByServer(t *testing.T) {
	m := newTestModel(t)
	m.mode = modeLogin
	m.Update(registrationStatusMsg{open: false})
	if m.regOpen {
		t.Fatal("服务端关闭注册时 regOpen 应为 false")
	}
	cmd := m.toggleRegisterMode()
	if cmd != nil {
		t.Fatal("服务端关闭注册时不应发起请求")
	}
	if m.registering {
		t.Fatal("服务端关闭注册时不应进入注册模式")
	}
	m.Update(registrationStatusMsg{open: true})
	if !m.regOpen || !m.regChecked {
		t.Fatal("服务端开放注册后状态未更新")
	}
	m.toggleRegisterMode()
	if !m.registering {
		t.Fatal("应进入注册模式")
	}
}
