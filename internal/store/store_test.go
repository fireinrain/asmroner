package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/fireinrain/asmroner/internal/api"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	return st
}

func sampleWork(id uint32) api.Work {
	return api.Work{
		ID:          id,
		Title:       "测试作品",
		Circle:      &api.Circle{ID: "c1", Name: "测试社团"},
		Vas:         []api.Va{{ID: "v1", Name: "声优A"}},
		Tags:        []api.Tag{{ID: 1, Name: "舔耳"}},
		Release:     "2024-01-01",
		DLCount:     1234,
		RateAverage: 4.5,
		Duration:    3600,
	}
}

func TestOpenIsIdempotent(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "twice.db")
	first, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first: %v", err)
	}
	second, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	if err := second.Close(); err != nil {
		t.Fatalf("close second: %v", err)
	}
}

func TestUpsertAndCache(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	work := sampleWork(1001)
	if err := st.UpsertWorks(ctx, []api.Work{work}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	cached, ok, err := st.CachedWork(ctx, 1001)
	if err != nil || !ok {
		t.Fatalf("cached work: ok=%v err=%v", ok, err)
	}
	if cached.Title != work.Title {
		t.Fatalf("title = %q, want %q", cached.Title, work.Title)
	}
	if cached.Circle == nil || cached.Circle.Name != "测试社团" {
		t.Fatal("circle should be preserved")
	}

	work.Title = "更新后的标题"
	if err := st.UpsertWorks(ctx, []api.Work{work}); err != nil {
		t.Fatalf("upsert update: %v", err)
	}
	cached, ok, err = st.CachedWork(ctx, 1001)
	if err != nil || !ok {
		t.Fatalf("cached work after update: ok=%v err=%v", ok, err)
	}
	if cached.Title != "更新后的标题" {
		t.Fatalf("title after update = %q", cached.Title)
	}

	missing, ok, err := st.CachedWork(ctx, 9999)
	if err != nil || ok || missing.ID != 0 {
		t.Fatalf("missing work: ok=%v err=%v id=%d", ok, err, missing.ID)
	}

	if err := st.UpsertWorks(ctx, nil); err != nil {
		t.Fatalf("upsert empty: %v", err)
	}
}

func TestRecentWorks(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	if err := st.UpsertWorks(ctx, []api.Work{sampleWork(1), sampleWork(2), sampleWork(3)}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	recent, err := st.RecentWorks(ctx, 2)
	if err != nil {
		t.Fatalf("recent works: %v", err)
	}
	if len(recent) != 2 {
		t.Fatalf("recent len = %d, want 2", len(recent))
	}
}

func TestHistoryRoundTrip(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	if _, ok, err := st.LoadHistory(ctx, 2002); ok || err != nil {
		t.Fatalf("expected empty history, ok=%v err=%v", ok, err)
	}
	if err := st.SaveHistory(ctx, History{
		WorkID:     2002,
		TrackIndex: 3,
		TrackPath:  "folder/track.mp3",
		TrackTitle: "第三轨",
		PositionMS: 90000,
		DurationMS: 300000,
	}); err != nil {
		t.Fatalf("save history: %v", err)
	}
	history, ok, err := st.LoadHistory(ctx, 2002)
	if err != nil || !ok {
		t.Fatalf("load history: ok=%v err=%v", ok, err)
	}
	if history.TrackIndex != 3 || history.PositionMS != 90000 {
		t.Fatalf("unexpected history %+v", history)
	}
	if err := st.ClearHistory(ctx, 2002); err != nil {
		t.Fatalf("clear history: %v", err)
	}
	if _, ok, err := st.LoadHistory(ctx, 2002); ok || err != nil {
		t.Fatalf("history should be cleared, ok=%v err=%v", ok, err)
	}
}

func TestPlayedWorksOrder(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	if err := st.UpsertWorks(ctx, []api.Work{sampleWork(3001), sampleWork(3002)}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := st.SaveHistory(ctx, History{WorkID: 3001, TrackIndex: 0, TrackTitle: "第一轨", PositionMS: 1000}); err != nil {
		t.Fatalf("save history 3001: %v", err)
	}
	if err := st.SaveHistory(ctx, History{WorkID: 3002, TrackIndex: 0, TrackTitle: "第二轨", PositionMS: 2000}); err != nil {
		t.Fatalf("save history 3002: %v", err)
	}
	works, err := st.PlayedWorks(ctx, 10)
	if err != nil {
		t.Fatalf("played works: %v", err)
	}
	if len(works) != 2 {
		t.Fatalf("played works len = %d，期望 2", len(works))
	}
	if works[0].ID != 3002 {
		t.Fatalf("最近播放首项 = %d，期望 3002（后播放的排前）", works[0].ID)
	}
	if works[0].Title != sampleWork(3002).Title {
		t.Fatalf("最近播放标题 = %q", works[0].Title)
	}
}

func TestRemovePlayedWorkKeepsResumePoint(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	if err := st.UpsertWorks(ctx, []api.Work{sampleWork(5001), sampleWork(5002)}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := st.SaveHistory(ctx, History{WorkID: 5001, TrackIndex: 1, PositionMS: 30000, DurationMS: 100000}); err != nil {
		t.Fatalf("save history 5001: %v", err)
	}
	if err := st.SaveHistory(ctx, History{WorkID: 5002, PositionMS: 2000}); err != nil {
		t.Fatalf("save history 5002: %v", err)
	}
	removed, err := st.RemovePlayedWork(ctx, 5001)
	if err != nil {
		t.Fatalf("remove played work: %v", err)
	}
	if !removed {
		t.Fatal("已存在的记录应返回 true")
	}
	works, err := st.PlayedWorks(ctx, 10)
	if err != nil {
		t.Fatalf("played works: %v", err)
	}
	if len(works) != 1 || works[0].ID != 5002 {
		t.Fatalf("列表应只剩 5002，实际 %+v", works)
	}
	history, ok, err := st.LoadHistory(ctx, 5001)
	if err != nil || !ok || history.PositionMS != 30000 {
		t.Fatalf("断点应保留，ok=%v err=%v history=%+v", ok, err, history)
	}
	if removed, err := st.RemovePlayedWork(ctx, 5002); err != nil || !removed {
		t.Fatalf("移除带进度的记录应成功，removed=%v err=%v", removed, err)
	}
	if _, ok, err := st.LoadHistory(ctx, 5002); err != nil || !ok {
		t.Fatalf("5002 有进度，断点应转存，ok=%v err=%v", ok, err)
	}
	// 无进度的记录不转存断点，移除后应彻底消失。
	if err := st.SaveHistory(ctx, History{WorkID: 5003, PositionMS: 0}); err != nil {
		t.Fatalf("save history 5003: %v", err)
	}
	if removed, err := st.RemovePlayedWork(ctx, 5003); err != nil || !removed {
		t.Fatalf("移除无进度记录应成功，removed=%v err=%v", removed, err)
	}
	if _, ok, err := st.LoadHistory(ctx, 5003); ok || err != nil {
		t.Fatalf("无进度记录应彻底清掉，ok=%v err=%v", ok, err)
	}
	if removed, err := st.RemovePlayedWork(ctx, 9999); err != nil || removed {
		t.Fatalf("不存在的记录应返回 false，removed=%v err=%v", removed, err)
	}
}

func TestClearPlayedWorksKeepsResumePoint(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	if err := st.UpsertWorks(ctx, []api.Work{sampleWork(4001), sampleWork(4002)}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := st.SaveHistory(ctx, History{WorkID: 4001, TrackIndex: 2, TrackTitle: "有进度", PositionMS: 45000, DurationMS: 200000}); err != nil {
		t.Fatalf("save history 4001: %v", err)
	}
	if err := st.SaveHistory(ctx, History{WorkID: 4002, TrackIndex: 0, TrackTitle: "无进度", PositionMS: 0}); err != nil {
		t.Fatalf("save history 4002: %v", err)
	}
	removed, err := st.ClearPlayedWorks(ctx)
	if err != nil {
		t.Fatalf("clear played works: %v", err)
	}
	if removed != 2 {
		t.Fatalf("cleared = %d, want 2", removed)
	}
	works, err := st.PlayedWorks(ctx, 10)
	if err != nil {
		t.Fatalf("played works: %v", err)
	}
	if len(works) != 0 {
		t.Fatalf("最近播放应为空，实际 %d 条", len(works))
	}
	history, ok, err := st.LoadHistory(ctx, 4001)
	if err != nil || !ok {
		t.Fatalf("有进度的记录应保留断点，ok=%v err=%v", ok, err)
	}
	if history.TrackIndex != 2 || history.PositionMS != 45000 {
		t.Fatalf("断点丢失 %+v", history)
	}
	if _, ok, err := st.LoadHistory(ctx, 4002); ok || err != nil {
		t.Fatalf("无进度的记录应彻底清掉，ok=%v err=%v", ok, err)
	}
	// 再次播放后应重新回到最近播放列表，并覆盖旧的断点记录。
	if err := st.SaveHistory(ctx, History{WorkID: 4001, TrackIndex: 4, PositionMS: 1000}); err != nil {
		t.Fatalf("re-save history: %v", err)
	}
	works, err = st.PlayedWorks(ctx, 10)
	if err != nil {
		t.Fatalf("played works after re-save: %v", err)
	}
	if len(works) != 1 || works[0].ID != 4001 {
		t.Fatalf("重新播放后最近播放 = %+v", works)
	}
	history, ok, err = st.LoadHistory(ctx, 4001)
	if err != nil || !ok || history.TrackIndex != 4 {
		t.Fatalf("断点应更新为最新进度，ok=%v err=%v history=%+v", ok, err, history)
	}
}

func TestPlaylistOperations(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	if err := st.UpsertWorks(ctx, []api.Work{sampleWork(3001), sampleWork(3002)}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := st.CreatePlaylist(ctx, "p1", "我的列表", "", ""); err != nil {
		t.Fatalf("create playlist: %v", err)
	}
	playlists, err := st.Playlists(ctx)
	if err != nil || len(playlists) != 1 {
		t.Fatalf("playlists: %v err=%v", playlists, err)
	}
	if err := st.AddPlaylistWork(ctx, "p1", 3001); err != nil {
		t.Fatalf("add work: %v", err)
	}
	if err := st.AddPlaylistWork(ctx, "p1", 3002); err != nil {
		t.Fatalf("add work: %v", err)
	}
	if err := st.AddPlaylistWork(ctx, "p1", 3001); err != nil {
		t.Fatalf("duplicate add: %v", err)
	}
	ids, err := st.PlaylistWorkIDs(ctx, "p1")
	if err != nil || len(ids) != 2 {
		t.Fatalf("work ids: %v err=%v", ids, err)
	}
	works, err := st.PlaylistWorks(ctx, "p1")
	if err != nil || len(works) != 2 {
		t.Fatalf("playlist works: %v err=%v", works, err)
	}
	if err := st.RemovePlaylistWork(ctx, "p1", 3001); err != nil {
		t.Fatalf("remove work: %v", err)
	}
	ids, err = st.PlaylistWorkIDs(ctx, "p1")
	if err != nil || len(ids) != 1 {
		t.Fatalf("after remove len = %d err=%v", len(ids), err)
	}
	if err := st.RenamePlaylist(ctx, "p1", "新名字"); err != nil {
		t.Fatalf("rename playlist: %v", err)
	}
	playlists, err = st.Playlists(ctx)
	if err != nil || len(playlists) != 1 || playlists[0].Name != "新名字" {
		t.Fatalf("playlists after rename: %+v err=%v", playlists, err)
	}
	if err := st.DeletePlaylist(ctx, "p1"); err != nil {
		t.Fatalf("delete playlist: %v", err)
	}
	playlists, err = st.Playlists(ctx)
	if err != nil || len(playlists) != 0 {
		t.Fatalf("playlist should be deleted: %+v err=%v", playlists, err)
	}
}

func TestListenStatsAndSettings(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	if err := st.BumpListen(ctx, 4001, 120); err != nil {
		t.Fatalf("bump listen: %v", err)
	}
	if err := st.BumpListen(ctx, 4001, 60); err != nil {
		t.Fatalf("bump listen: %v", err)
	}
	stat, ok, err := st.ListenStats(ctx, 4001)
	if err != nil || !ok {
		t.Fatalf("listen stats: ok=%v err=%v", ok, err)
	}
	if stat.TotalSeconds != 180 || stat.PlayCount != 2 {
		t.Fatalf("unexpected stat %+v", stat)
	}
	total, err := st.TotalStats(ctx)
	if err != nil {
		t.Fatalf("total stats: %v", err)
	}
	if total.TotalSeconds != 180 || total.PlayCount != 2 || total.Works != 1 {
		t.Fatalf("unexpected total %+v", total)
	}
	if err := st.SetSetting(ctx, "theme", "light"); err != nil {
		t.Fatalf("set setting: %v", err)
	}
	got, err := st.Setting(ctx, "theme", "dark")
	if err != nil || got != "light" {
		t.Fatalf("setting = %q err=%v", got, err)
	}
	got, err = st.Setting(ctx, "missing", "fallback")
	if err != nil || got != "fallback" {
		t.Fatalf("missing setting = %q err=%v", got, err)
	}
}

func TestSearchHistory(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	if err := st.RecordSearch(ctx, "耳语", 12); err != nil {
		t.Fatalf("record search: %v", err)
	}
	if err := st.RecordSearch(ctx, "耳语", 15); err != nil {
		t.Fatalf("record search again: %v", err)
	}
	entries, err := st.SearchHistory(ctx, 10)
	if err != nil {
		t.Fatalf("search history: %v", err)
	}
	if len(entries) != 1 || entries[0].Hits != 15 {
		t.Fatalf("unexpected entries %+v", entries)
	}
}

func TestContextCancellation(t *testing.T) {
	st := openTestStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := st.CachedWork(ctx, 1); err == nil {
		t.Fatal("expected error from cancelled context")
	}
}
