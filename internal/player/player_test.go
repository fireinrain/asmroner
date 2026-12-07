package player

import (
	"bytes"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/fireinrain/asmroner/internal/api"
)

func newTestPlayer(t *testing.T) *Player {
	t.Helper()
	client, err := api.NewClient(api.Options{BaseURL: "http://127.0.0.1"})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	p := New(client, t.TempDir())
	t.Cleanup(p.Stop)
	return p
}

func TestNewDefaults(t *testing.T) {
	p := newTestPlayer(t)
	snap := p.Snapshot()
	if snap.State != StateIdle {
		t.Fatalf("state = %q, want idle", snap.State)
	}
	if math.Abs(snap.Volume-0.8) > 1e-9 {
		t.Fatalf("volume = %v, want 0.8", snap.Volume)
	}
	if math.Abs(snap.Speed-1.0) > 1e-9 {
		t.Fatalf("speed = %v, want 1.0", snap.Speed)
	}
	if snap.Muted {
		t.Fatal("new player should not be muted")
	}
}

func TestSetCacheLimitPrunesLRU(t *testing.T) {
	client, err := api.NewClient(api.Options{BaseURL: "http://127.0.0.1"})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	dir := t.TempDir()
	p := New(client, dir)
	t.Cleanup(p.Stop)

	names := []string{"old.mp3", "mid.mp3", "new.mp3"}
	for i, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, make([]byte, 1024), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		stamp := time.Now().Add(time.Duration(i-3) * time.Hour)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatalf("chtimes %s: %v", name, err)
		}
	}

	p.SetCacheLimit(2 << 10)
	for _, name := range names[:1] {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("%s 应被 LRU 淘汰", name)
		}
	}
	for _, name := range names[1:] {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s 应保留: %v", name, err)
		}
	}

	p.SetCacheLimit(0)
	if _, err := os.Stat(filepath.Join(dir, "old.mp3")); !os.IsNotExist(err) {
		t.Fatal("0 表示不限制，不应继续清理")
	}
}

func TestSetVolumeClamp(t *testing.T) {
	p := newTestPlayer(t)
	p.SetVolume(-0.5)
	if got := p.Volume(); got != 0 {
		t.Fatalf("volume = %v, want 0", got)
	}
	p.SetVolume(1.5)
	if got := p.Volume(); got != 1 {
		t.Fatalf("volume = %v, want 1", got)
	}
	p.SetVolume(0.42)
	if got := p.Volume(); math.Abs(got-0.42) > 1e-9 {
		t.Fatalf("volume = %v, want 0.42", got)
	}
}

func TestToggleMuteKeepsVolume(t *testing.T) {
	p := newTestPlayer(t)
	p.SetVolume(0.33)
	if muted := p.ToggleMute(); !muted {
		t.Fatal("first toggle should mute")
	}
	if muted := p.ToggleMute(); muted {
		t.Fatal("second toggle should unmute")
	}
	if got := p.Volume(); math.Abs(got-0.33) > 1e-9 {
		t.Fatalf("volume changed after mute toggle: %v", got)
	}
	p.ToggleMute()
	p.SetVolume(0.5)
	if p.Snapshot().Muted {
		t.Fatal("SetVolume should clear mute")
	}
}

func TestSetSpeedClamp(t *testing.T) {
	p := newTestPlayer(t)
	if err := p.SetSpeed(0.2); err != nil {
		t.Fatalf("SetSpeed: %v", err)
	}
	if got := p.Speed(); math.Abs(got-0.5) > 1e-9 {
		t.Fatalf("speed = %v, want 0.5", got)
	}
	if err := p.SetSpeed(3); err != nil {
		t.Fatalf("SetSpeed: %v", err)
	}
	if got := p.Speed(); math.Abs(got-2) > 1e-9 {
		t.Fatalf("speed = %v, want 2", got)
	}
	if err := p.SetSpeed(1.5); err != nil {
		t.Fatalf("SetSpeed: %v", err)
	}
	if got := p.Speed(); math.Abs(got-1.5) > 1e-9 {
		t.Fatalf("speed = %v, want 1.5", got)
	}
}

func TestClearCache(t *testing.T) {
	dir := t.TempDir()
	client, err := api.NewClient(api.Options{BaseURL: "http://127.0.0.1"})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	p := New(client, dir)
	t.Cleanup(p.Stop)
	file := filepath.Join(dir, "track.mp3")
	if err := os.WriteFile(file, []byte("demo"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := p.ClearCache(); err != nil {
		t.Fatalf("ClearCache: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("cache dir still has %d entries", len(entries))
	}
}

func TestSeekWithoutTrackIsNoop(t *testing.T) {
	p := newTestPlayer(t)
	if err := p.Seek(time.Second); err != nil {
		t.Fatalf("Seek on idle player: %v", err)
	}
	if err := p.SeekTo(5 * time.Second); err != nil {
		t.Fatalf("SeekTo on idle player: %v", err)
	}
	if snap := p.Snapshot(); snap.State != StateIdle {
		t.Fatalf("state = %q, want idle", snap.State)
	}
}

func newDownloadPlayer(t *testing.T) *Player {
	t.Helper()
	client, err := api.NewClient(api.Options{BaseURL: "http://127.0.0.1"})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	p := New(client, t.TempDir())
	t.Cleanup(p.Stop)
	return p
}

func TestEnsureFileResumesPartialDownload(t *testing.T) {
	payload := bytes.Repeat([]byte("a"), 4096)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "track.mp3", time.Time{}, bytes.NewReader(payload))
	}))
	t.Cleanup(server.Close)

	p := newDownloadPlayer(t)
	tmp := filepath.Join(p.cacheDir, "hash.mp3.part")
	if err := os.WriteFile(tmp, payload[:1024], 0o644); err != nil {
		t.Fatalf("写入半成品失败: %v", err)
	}

	path, err := p.ensureFile(Track{Hash: "hash", URL: server.URL + "/track.mp3", Title: "demo"})
	if err != nil {
		t.Fatalf("ensureFile: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取下载结果失败: %v", err)
	}
	if !bytes.Equal(data, payload) {
		t.Fatalf("下载内容长度 %d，期望 %d", len(data), len(payload))
	}
}

func TestEnsureFileRetriesAfterStreamInterruption(t *testing.T) {
	payload := bytes.Repeat([]byte("b"), 8192)
	var mu sync.Mutex
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload[:2048])
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			panic(http.ErrAbortHandler)
		}
		http.ServeContent(w, r, "track.mp3", time.Time{}, bytes.NewReader(payload))
	}))
	t.Cleanup(server.Close)

	p := newDownloadPlayer(t)
	path, err := p.ensureFile(Track{Hash: "hash", URL: server.URL + "/track.mp3", Title: "demo"})
	if err != nil {
		t.Fatalf("ensureFile: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取下载结果失败: %v", err)
	}
	if !bytes.Equal(data, payload) {
		t.Fatalf("下载内容长度 %d，期望 %d", len(data), len(payload))
	}
}

func TestEnsureFileFailsOnPermanentStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)

	p := newDownloadPlayer(t)
	_, err := p.ensureFile(Track{Hash: "hash", URL: server.URL + "/track.mp3", Title: "demo"})
	if err == nil {
		t.Fatal("404 应返回错误")
	}
	if _, statErr := os.Stat(filepath.Join(p.cacheDir, "hash.mp3.part")); !os.IsNotExist(statErr) {
		t.Fatal("永久失败应清理 .part 文件")
	}
}

func TestEnsureFileStopsOnUnauthorized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)

	p := newDownloadPlayer(t)
	p.client.SetToken("stale")
	notified := false
	p.client.SetUnauthorizedHandler(func() { notified = true })

	_, err := p.ensureFile(Track{Hash: "hash", URL: server.URL + "/track.mp3", Title: "demo"})
	if err == nil {
		t.Fatal("401 应返回错误")
	}
	if !errors.Is(err, errDownloadAuth) {
		t.Fatalf("err = %v，期望包含 errDownloadAuth", err)
	}
	if !api.IsUnauthorized(err) {
		t.Fatalf("err = %v，期望可被识别为 401", err)
	}
	if !notified {
		t.Fatal("401 应触发重新登录通知")
	}
	if p.client.HasToken() {
		t.Fatal("401 后应清空 token")
	}
	if _, statErr := os.Stat(filepath.Join(p.cacheDir, "hash.mp3.part")); !os.IsNotExist(statErr) {
		t.Fatal("登录失效不应留下半成品文件")
	}
}

func TestEnsureFileAbortsWhenSuperseded(t *testing.T) {
	payload := bytes.Repeat([]byte("c"), 256<<10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		for i := 0; i < len(payload); i += 1024 {
			select {
			case <-r.Context().Done():
				return
			default:
			}
			if _, err := w.Write(payload[i : i+1024]); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(3 * time.Millisecond)
		}
	}))
	t.Cleanup(server.Close)

	p := newDownloadPlayer(t)
	done := make(chan error, 1)
	go func() {
		_, err := p.ensureFileWithSeq(Track{Hash: "hash", URL: server.URL + "/track.mp3", Title: "demo"}, 0)
		done <- err
	}()

	deadline := time.Now().Add(3 * time.Second)
	for p.Snapshot().Buffered <= 0 {
		if time.Now().After(deadline) {
			t.Fatal("下载没有开始")
		}
		time.Sleep(2 * time.Millisecond)
	}

	// 模拟新的点播请求接管：递增序号并取消正在进行的下载。
	p.mu.Lock()
	p.loadSeq = 1
	cancel := p.loadCancel
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}

	select {
	case err := <-done:
		if !errors.Is(err, ErrPlaySuperseded) {
			t.Fatalf("err = %v，期望 ErrPlaySuperseded", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("被取代的下载没有及时退出")
	}
}

func TestParseContentRange(t *testing.T) {
	cases := []struct {
		in           string
		start, total int64
		ok           bool
	}{
		{"bytes 0-99/200", 0, 200, true},
		{"bytes 100-199/200", 100, 200, true},
		{"bytes 0-99/*", 0, -1, true},
		{"bytes */200", 0, 200, true},
		{"", 0, -1, false},
		{"garbage", 0, -1, false},
		{"bytes 5-", 0, -1, false},
	}
	for _, c := range cases {
		start, total, ok := parseContentRange(c.in)
		if start != c.start || total != c.total || ok != c.ok {
			t.Fatalf("parseContentRange(%q) = (%d,%d,%v)，期望 (%d,%d,%v)",
				c.in, start, total, ok, c.start, c.total, c.ok)
		}
	}
}
