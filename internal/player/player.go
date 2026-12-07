package player

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gopxl/beep/v2"
	"github.com/gopxl/beep/v2/effects"
	"github.com/gopxl/beep/v2/flac"
	"github.com/gopxl/beep/v2/mp3"
	"github.com/gopxl/beep/v2/speaker"
	"github.com/gopxl/beep/v2/vorbis"
	"github.com/gopxl/beep/v2/wav"

	"github.com/fireinrain/asmroner/internal/api"
)

const outputRate = beep.SampleRate(48000)

type Track struct {
	WorkID   uint32
	Index    int
	Path     string
	Title    string
	URL      string
	Hash     string
	Subtitle string
	Duration float64
}

type State string

const (
	StateIdle    State = "idle"
	StateLoading State = "loading"
	StatePlaying State = "playing"
	StatePaused  State = "paused"
)

type EventKind int

const (
	EventEnded EventKind = iota
	EventError
)

type Event struct {
	Kind  EventKind
	Track Track
	Err   error
}

type Snapshot struct {
	State    State
	Track    Track
	Position time.Duration
	Duration time.Duration
	Volume   float64
	Muted    bool
	Speed    float64
	Buffered float64
	Loading  bool
	Err      string
}

type Player struct {
	mu       sync.Mutex
	client   *api.Client
	cacheDir string
	ctx      context.Context

	cacheLimit int64

	initialized bool
	ctrl        *beep.Ctrl
	vol         *effects.Volume
	decoder     beep.StreamSeekCloser
	format      beep.Format
	file        *os.File
	filePath    string

	track    Track
	state    State
	volume   float64
	muted    bool
	speed    float64
	lastErr  string
	buffered float64
	loading  bool

	events  chan Event
	endOnce sync.Once
}

func New(client *api.Client, cacheDir string) *Player {
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		cacheDir = os.TempDir()
	}
	return &Player{
		client:   client,
		cacheDir: cacheDir,
		ctx:      context.Background(),
		volume:   0.8,
		speed:    1.0,
		state:    StateIdle,
		events:   make(chan Event, 8),
	}
}

func (p *Player) Events() <-chan Event { return p.events }

func (p *Player) SetContext(ctx context.Context) { p.ctx = ctx }

// SetCacheLimit 设置音频缓存体积上限（字节），0 表示不限制。
// 设置后立即按 LRU 策略清理超出部分。
func (p *Player) SetCacheLimit(limit int64) {
	p.mu.Lock()
	p.cacheLimit = limit
	p.mu.Unlock()
	p.pruneCache()
}

func (p *Player) CacheLimit() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cacheLimit
}

func (p *Player) SetClient(client *api.Client) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.client = client
}

func (p *Player) Snapshot() Snapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	snap := Snapshot{
		State:    p.state,
		Track:    p.track,
		Volume:   p.volume,
		Muted:    p.muted,
		Speed:    p.speed,
		Buffered: p.buffered,
		Loading:  p.loading,
		Err:      p.lastErr,
	}
	if p.decoder != nil && p.format.SampleRate > 0 {
		speaker.Lock()
		pos := p.decoder.Position()
		speaker.Unlock()
		if pos >= 0 {
			snap.Position = p.format.SampleRate.D(pos)
		}
	}
	if p.decoder != nil {
		speaker.Lock()
		total := p.decoder.Len()
		speaker.Unlock()
		if total > 0 && p.format.SampleRate > 0 {
			snap.Duration = p.format.SampleRate.D(total)
		}
	}
	if snap.Duration == 0 && p.track.Duration > 0 {
		snap.Duration = time.Duration(p.track.Duration * float64(time.Second))
	}
	return snap
}

func (p *Player) SetVolume(v float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	p.volume = v
	p.muted = false
	if p.vol != nil {
		speaker.Lock()
		p.vol.Volume = volumeToGain(v)
		p.vol.Silent = false
		speaker.Unlock()
	}
}

func (p *Player) Volume() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.volume
}

func (p *Player) ToggleMute() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.muted = !p.muted
	if p.vol != nil {
		speaker.Lock()
		p.vol.Silent = p.muted
		speaker.Unlock()
	}
	return p.muted
}

func volumeToGain(v float64) float64 {
	if v <= 0 {
		return -8
	}
	return math.Log2(v)
}

func (p *Player) SetSpeed(s float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s < 0.5 {
		s = 0.5
	}
	if s > 2.0 {
		s = 2.0
	}
	if math.Abs(s-p.speed) < 0.001 {
		return nil
	}
	p.speed = s
	if p.state != StatePlaying && p.state != StatePaused {
		return nil
	}
	pos := p.positionLocked()
	return p.playLocked(p.track, pos, false)
}

func (p *Player) Speed() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.speed
}

func (p *Player) positionLocked() time.Duration {
	if p.decoder == nil || p.format.SampleRate == 0 {
		return 0
	}
	speaker.Lock()
	pos := p.decoder.Position()
	speaker.Unlock()
	if pos <= 0 {
		return 0
	}
	return p.format.SampleRate.D(pos)
}

func (p *Player) Play(track Track, start time.Duration) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.playLocked(track, start, true)
}

func (p *Player) Resume() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ctrl == nil {
		return nil
	}
	speaker.Lock()
	p.ctrl.Paused = false
	speaker.Unlock()
	p.state = StatePlaying
	return nil
}

func (p *Player) Pause() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ctrl == nil {
		return
	}
	speaker.Lock()
	p.ctrl.Paused = true
	speaker.Unlock()
	p.state = StatePaused
}

func (p *Player) Toggle() {
	p.mu.Lock()
	if p.state == StatePlaying {
		if p.ctrl != nil {
			speaker.Lock()
			p.ctrl.Paused = true
			speaker.Unlock()
		}
		p.state = StatePaused
		p.mu.Unlock()
		return
	}
	if p.state == StatePaused && p.ctrl != nil {
		speaker.Lock()
		p.ctrl.Paused = false
		speaker.Unlock()
		p.state = StatePlaying
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
}

func (p *Player) Seek(delta time.Duration) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.decoder == nil {
		return nil
	}
	pos := p.positionLocked() + delta
	if pos < 0 {
		pos = 0
	}
	dur := p.track.Duration
	if dur > 0 {
		max := time.Duration(dur * float64(time.Second))
		if pos > max {
			pos = max
		}
	}
	wasPaused := p.state == StatePaused
	if err := p.playLocked(p.track, pos, false); err != nil {
		return err
	}
	if wasPaused {
		speaker.Lock()
		if p.ctrl != nil {
			p.ctrl.Paused = true
		}
		speaker.Unlock()
		p.state = StatePaused
	}
	return nil
}

func (p *Player) SeekTo(pos time.Duration) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.decoder == nil {
		return nil
	}
	if pos < 0 {
		pos = 0
	}
	wasPaused := p.state == StatePaused
	if err := p.playLocked(p.track, pos, false); err != nil {
		return err
	}
	if wasPaused {
		speaker.Lock()
		if p.ctrl != nil {
			p.ctrl.Paused = true
		}
		speaker.Unlock()
		p.state = StatePaused
	}
	return nil
}

func (p *Player) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopLocked()
	p.state = StateIdle
	p.track = Track{}
}

func (p *Player) stopLocked() {
	if p.ctrl != nil {
		speaker.Lock()
		p.ctrl.Streamer = nil
		speaker.Unlock()
		p.ctrl = nil
	}
	speaker.Clear()
	if p.decoder != nil {
		p.decoder.Close()
		p.decoder = nil
	}
	if p.file != nil {
		p.file.Close()
		p.file = nil
	}
	p.vol = nil
}

func (p *Player) ensureInitialized() error {
	if p.initialized {
		return nil
	}
	if err := speaker.Init(outputRate, outputRate.N(500*time.Millisecond)); err != nil {
		return fmt.Errorf("初始化音频输出失败: %w", err)
	}
	p.initialized = true
	return nil
}

func (p *Player) playLocked(track Track, start time.Duration, announce bool) error {
	if err := p.ensureInitialized(); err != nil {
		return err
	}
	p.state = StateLoading
	p.loading = true
	p.buffered = 0
	p.lastErr = ""
	p.track = track
	p.mu.Unlock()
	path, err := p.ensureFile(track)
	p.mu.Lock()
	p.loading = false
	if err != nil {
		p.state = StateIdle
		p.lastErr = err.Error()
		return err
	}
	p.stopLocked()
	file, err := os.Open(path)
	if err != nil {
		p.state = StateIdle
		p.lastErr = err.Error()
		return err
	}
	decoder, format, err := decodeAudio(file, path)
	if err != nil {
		file.Close()
		p.state = StateIdle
		p.lastErr = err.Error()
		return err
	}
	p.file = file
	p.filePath = path
	p.decoder = decoder
	p.format = format
	p.state = StatePlaying

	if start > 0 && format.SampleRate > 0 {
		samples := int(start.Seconds() * float64(format.SampleRate))
		if samples < decoder.Len() {
			if err := decoder.Seek(samples); err != nil {
				p.lastErr = err.Error()
			}
		}
	}
	p.buildChainLocked(announce)
	return nil
}

func (p *Player) buildChainLocked(announce bool) {
	ratio := float64(p.format.SampleRate) / float64(outputRate) * p.speed
	resampled := beep.ResampleRatio(4, ratio, p.decoder)
	p.vol = &effects.Volume{
		Streamer: resampled,
		Base:     2,
		Volume:   volumeToGain(p.volume),
		Silent:   p.muted,
	}
	ctrl := &beep.Ctrl{Streamer: p.vol}
	p.ctrl = ctrl
	track := p.track
	ended := beep.Callback(func() {
		p.mu.Lock()
		if p.ctrl != ctrl {
			p.mu.Unlock()
			return
		}
		p.state = StateIdle
		p.mu.Unlock()
		p.events <- Event{Kind: EventEnded, Track: track}
	})
	speaker.Clear()
	speaker.Play(beep.Seq(ctrl, ended))
}

func (p *Player) ensureFile(track Track) (string, error) {
	name := track.Hash
	if name == "" {
		name = fmt.Sprintf("w%d-%d", track.WorkID, track.Index)
	}
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' {
			return '_'
		}
		return r
	}, name)
	ext := extensionOf(track.URL)
	dest := filepath.Join(p.cacheDir, name+ext)
	if info, err := os.Stat(dest); err == nil && info.Size() > 0 {
		touchFile(dest)
		return dest, nil
	}
	if track.URL == "" {
		return "", fmt.Errorf("音轨 %q 没有可用的播放地址", track.Title)
	}
	tmp := dest + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(p.ctx, http.MethodGet, track.URL, nil)
	if err != nil {
		out.Close()
		os.Remove(tmp)
		return "", err
	}
	req.Header.Set("User-Agent", p.client.UserAgent())
	resp, err := p.client.HTTPClient().Do(req)
	if err != nil {
		out.Close()
		os.Remove(tmp)
		return "", fmt.Errorf("下载音频失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		out.Close()
		os.Remove(tmp)
		return "", fmt.Errorf("下载音频失败: HTTP %d", resp.StatusCode)
	}
	total := resp.ContentLength
	var written int64
	buf := make([]byte, 64*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				out.Close()
				os.Remove(tmp)
				return "", err
			}
			written += int64(n)
			if total > 0 {
				p.mu.Lock()
				p.buffered = float64(written) / float64(total)
				p.mu.Unlock()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			out.Close()
			os.Remove(tmp)
			return "", fmt.Errorf("下载音频中断: %w", readErr)
		}
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	p.mu.Lock()
	p.buffered = 1
	p.mu.Unlock()
	if err := os.Rename(tmp, dest); err != nil {
		return "", err
	}
	p.pruneCache()
	return dest, nil
}

func extensionOf(rawURL string) string {
	clean := rawURL
	if idx := strings.Index(clean, "?"); idx >= 0 {
		clean = clean[:idx]
	}
	ext := strings.ToLower(filepath.Ext(clean))
	switch ext {
	case ".mp3", ".flac", ".wav", ".ogg", ".oga":
		return ext
	}
	return ".audio"
}

func decodeAudio(file *os.File, path string) (beep.StreamSeekCloser, beep.Format, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".mp3":
		return mp3.Decode(file)
	case ".flac":
		return flac.Decode(file)
	case ".wav":
		return wav.Decode(file)
	case ".ogg", ".oga":
		return vorbis.Decode(file)
	}
	head := make([]byte, 12)
	n, _ := file.Read(head)
	file.Seek(0, io.SeekStart)
	switch {
	case n >= 4 && string(head[:4]) == "fLaC":
		return flac.Decode(file)
	case n >= 4 && string(head[:4]) == "OggS":
		return vorbis.Decode(file)
	case n >= 4 && string(head[:4]) == "RIFF":
		return wav.Decode(file)
	default:
		return mp3.Decode(file)
	}
}

func (p *Player) CacheSize() (int64, error) {
	var total int64
	entries, err := os.ReadDir(p.cacheDir)
	if err != nil {
		return 0, err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		total += info.Size()
	}
	return total, nil
}

func (p *Player) ClearCache() error {
	entries, err := os.ReadDir(p.cacheDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		os.Remove(filepath.Join(p.cacheDir, entry.Name()))
	}
	return nil
}

// touchFile 更新文件的访问时间，作为 LRU 淘汰依据。
func touchFile(path string) {
	now := time.Now()
	_ = os.Chtimes(path, now, now)
}

type cacheEntry struct {
	path    string
	size    int64
	modTime time.Time
}

// pruneCache 按最近访问时间淘汰缓存文件，直到体积回落到上限以内。
// 正在播放的文件、以及 24 小时内的下载临时文件不会被删除。
func (p *Player) pruneCache() {
	p.mu.Lock()
	limit := p.cacheLimit
	playing := p.filePath
	p.mu.Unlock()
	if limit <= 0 {
		return
	}
	entries, err := os.ReadDir(p.cacheDir)
	if err != nil {
		return
	}
	files := make([]cacheEntry, 0, len(entries))
	var total int64
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		path := filepath.Join(p.cacheDir, entry.Name())
		if strings.HasSuffix(entry.Name(), ".part") {
			if time.Since(info.ModTime()) > 24*time.Hour {
				_ = os.Remove(path)
			}
			continue
		}
		if path == playing {
			total += info.Size()
			continue
		}
		files = append(files, cacheEntry{path: path, size: info.Size(), modTime: info.ModTime()})
		total += info.Size()
	}
	if total <= limit {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].modTime.Before(files[j].modTime) })
	for _, file := range files {
		if total <= limit {
			break
		}
		if err := os.Remove(file.path); err != nil {
			continue
		}
		total -= file.size
	}
}
