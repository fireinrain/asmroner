package player

import (
	"math"
	"os"
	"path/filepath"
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
