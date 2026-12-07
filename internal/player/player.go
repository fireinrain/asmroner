package player

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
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

const (
	// downloadMaxAttempts 单次播放内最多尝试的下载次数。
	downloadMaxAttempts = 4
	// downloadRetryDelay 每次重试前的线性退避基准。
	downloadRetryDelay = 800 * time.Millisecond
	// downloadIdleTimeout 连续无数据可读的容忍时长，超时即中断并断点续传。
	downloadIdleTimeout = 30 * time.Second
	// downloadBufferSize 流式写入的缓冲大小。
	downloadBufferSize = 64 * 1024
)

// errDownloadPermanent 表示重试无法恢复的下载错误（如 403/404）。
var errDownloadPermanent = errors.New("下载音频失败")

// errDownloadAuth 表示下载地址的 token 已失效，需要重新登录后再试。
var errDownloadAuth = errors.New("登录已失效")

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
	var lastErr error
	for attempt := 0; attempt < downloadMaxAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-p.ctx.Done():
				return "", p.ctx.Err()
			case <-time.After(time.Duration(attempt) * downloadRetryDelay):
			}
		}
		err := p.downloadOnce(track.URL, tmp)
		if err == nil {
			p.mu.Lock()
			p.buffered = 1
			p.mu.Unlock()
			if err := os.Rename(tmp, dest); err != nil {
				return "", err
			}
			p.pruneCache()
			return dest, nil
		}
		lastErr = err
		if p.ctx.Err() != nil {
			return "", p.ctx.Err()
		}
		if errors.Is(err, errDownloadAuth) {
			break
		}
		if errors.Is(err, errDownloadPermanent) {
			os.Remove(tmp)
			break
		}
	}
	if lastErr == nil {
		lastErr = errDownloadPermanent
	}
	return "", lastErr
}

// downloadOnce 以断点续传方式尝试一次下载：已存在的 .part 会从末尾继续，
// 并通过看护定时器在长时间无数据时中断，交由上层重试。
func (p *Player) downloadOnce(rawURL, tmp string) error {
	var offset int64
	if info, err := os.Stat(tmp); err == nil && info.Size() > 0 {
		offset = info.Size()
	}

	ctx, cancel := context.WithCancel(p.ctx)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", p.client.UserAgent())
	// 关闭压缩，避免编码后的长度与 Range 偏移错位。
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}

	resp, err := p.client.HTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		// 服务端不支持断点续传，丢弃本地进度从头开始。
		if offset > 0 {
			if err := os.Truncate(tmp, 0); err != nil {
				return err
			}
			offset = 0
		}
	case http.StatusPartialContent:
		start, _, ok := parseContentRange(resp.Header.Get("Content-Range"))
		if ok && start != offset {
			if err := os.Truncate(tmp, 0); err != nil {
				return err
			}
			return fmt.Errorf("下载音频失败: 断点区间不匹配（期望 %d，实际 %d）", offset, start)
		}
	case http.StatusRequestedRangeNotSatisfiable:
		// 416 且总长度与本地一致，说明上次已下载完整，只差重命名。
		if _, total, ok := parseContentRange(resp.Header.Get("Content-Range")); ok && total == offset {
			return nil
		}
		if err := os.Truncate(tmp, 0); err != nil {
			return err
		}
		return fmt.Errorf("下载音频失败: HTTP %d", resp.StatusCode)
	case http.StatusUnauthorized, http.StatusForbidden:
		p.client.InvalidateToken()
		return fmt.Errorf("%w: %w", errDownloadAuth, &api.APIError{Status: resp.StatusCode, Body: "token expired", Method: http.MethodGet, URL: rawURL})
	default:
		return fmt.Errorf("%w: HTTP %d", errDownloadPermanent, resp.StatusCode)
	}

	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()

	total := resp.ContentLength
	if resp.StatusCode == http.StatusPartialContent {
		if _, t, ok := parseContentRange(resp.Header.Get("Content-Range")); ok && t > 0 {
			total = t
		}
	}

	written := offset
	watchdog := time.AfterFunc(downloadIdleTimeout, cancel)
	defer watchdog.Stop()

	buf := make([]byte, downloadBufferSize)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			watchdog.Reset(downloadIdleTimeout)
			if _, err := out.Write(buf[:n]); err != nil {
				return err
			}
			written += int64(n)
			if total > 0 {
				p.mu.Lock()
				p.buffered = float64(written) / float64(total)
				p.mu.Unlock()
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return fmt.Errorf("下载音频中断: %w", readErr)
		}
	}
}

// parseContentRange 解析 Content-Range（如 "bytes 100-199/12345" 或 "bytes */12345"），
// total 未知时返回 -1。
func parseContentRange(header string) (start, total int64, ok bool) {
	header = strings.TrimSpace(header)
	if !strings.HasPrefix(header, "bytes ") {
		return 0, -1, false
	}
	rest := strings.TrimPrefix(header, "bytes ")
	slash := strings.Index(rest, "/")
	if slash < 0 {
		return 0, -1, false
	}
	rangePart, sizePart := rest[:slash], rest[slash+1:]
	total = -1
	if sizePart != "*" {
		n, err := strconv.ParseInt(sizePart, 10, 64)
		if err != nil {
			return 0, -1, false
		}
		total = n
	}
	if rangePart == "*" {
		return 0, total, true
	}
	dash := strings.Index(rangePart, "-")
	if dash < 0 {
		return 0, -1, false
	}
	n, err := strconv.ParseInt(rangePart[:dash], 10, 64)
	if err != nil {
		return 0, -1, false
	}
	return n, total, true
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
