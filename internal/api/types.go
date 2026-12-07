package api

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

type FlexID string

func (f FlexID) String() string { return string(f) }

func (f *FlexID) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*f = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*f = FlexID(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return err
	}
	*f = FlexID(n.String())
	return nil
}

func (f FlexID) MarshalJSON() ([]byte, error) { return json.Marshal(string(f)) }

type TagI18n struct {
	Name     string `json:"name"`
	Censored string `json:"censored"`
}

type Tag struct {
	ID    uint32             `json:"id"`
	Name  string             `json:"name"`
	I18n  map[string]TagI18n `json:"i18n"`
	Count uint64             `json:"count"`
}

func (t Tag) DisplayName(locale string) string {
	if entry, ok := t.I18n[locale]; ok && entry.Name != "" {
		return entry.Name
	}
	return t.Name
}

type Va struct {
	ID    FlexID `json:"id"`
	Name  string `json:"name"`
	Count uint64 `json:"count"`
}

type Circle struct {
	ID    FlexID `json:"id"`
	Name  string `json:"name"`
	Count uint64 `json:"count"`
}

type User struct {
	Name            string `json:"name"`
	LoggedIn        bool   `json:"loggedIn"`
	Email           string `json:"email"`
	RecommenderUUID string `json:"recommenderUuid"`
}

type RateCount struct {
	ReviewPoint uint8  `json:"reviewPoint"`
	Count       uint64 `json:"count"`
}

type Progress string

const (
	ProgressMarked    Progress = "marked"
	ProgressListening Progress = "listening"
	ProgressListened  Progress = "listened"
	ProgressReplay    Progress = "replay"
	ProgressPostponed Progress = "postponed"
)

var AllProgress = []Progress{
	ProgressMarked, ProgressListening, ProgressListened, ProgressReplay, ProgressPostponed,
}

func (p Progress) Label() string {
	switch p {
	case ProgressMarked:
		return "想听"
	case ProgressListening:
		return "在听"
	case ProgressListened:
		return "听过"
	case ProgressReplay:
		return "重听"
	case ProgressPostponed:
		return "搁置"
	}
	return string(p)
}

func (p Progress) Next() Progress {
	for i, item := range AllProgress {
		if item == p {
			return AllProgress[(i+1)%len(AllProgress)]
		}
	}
	return ProgressMarked
}

type Work struct {
	ID              uint32      `json:"id"`
	Title           string      `json:"title"`
	Name            string      `json:"name"`
	Circle          *Circle     `json:"circle"`
	Vas             []Va        `json:"vas"`
	Tags            []Tag       `json:"tags"`
	Release         string      `json:"release"`
	DLCount         uint64      `json:"dl_count"`
	Price           uint32      `json:"price"`
	ReviewCount     uint64      `json:"review_count"`
	RateAverage     float64     `json:"rate_average_2dp"`
	RateCount       uint64      `json:"rate_count"`
	RateDetail      []RateCount `json:"rate_count_detail"`
	Duration        uint32      `json:"duration"`
	SourceURL       string      `json:"source_url"`
	SourceID        string      `json:"source_id"`
	SourceType      string      `json:"source_type"`
	AgeCategory     string      `json:"age_category_string"`
	HasSubtitle     bool        `json:"has_subtitle"`
	MainCoverURL    string      `json:"mainCoverUrl"`
	SamCoverURL     string      `json:"samCoverUrl"`
	ThumbCoverURL   string      `json:"thumbnailCoverUrl"`
	UserRating      *uint8      `json:"userRating"`
	Progress        *Progress   `json:"progress"`
	TranslationInfo interface{} `json:"translationInfo"`
}

func (w Work) DisplayTitle() string {
	if w.Title != "" {
		return w.Title
	}
	return w.Name
}

func (w Work) CircleName() string {
	if w.Circle == nil {
		return ""
	}
	return w.Circle.Name
}

func (w Work) VaNames() []string {
	names := make([]string, 0, len(w.Vas))
	for _, va := range w.Vas {
		names = append(names, va.Name)
	}
	return names
}

func (w Work) DurationTime() time.Duration {
	return time.Duration(w.Duration) * time.Second
}

func (w Work) IsAdult() bool { return w.AgeCategory == "adult" }

func (w Work) Rating() float64 {
	if w.RateAverage > 0 {
		return w.RateAverage
	}
	return 0
}

type Pagination struct {
	CurrentPage uint32 `json:"currentPage"`
	PageSize    uint32 `json:"pageSize"`
	TotalCount  uint64 `json:"totalCount"`
}

func (p Pagination) TotalPages() int {
	if p.PageSize == 0 {
		return 0
	}
	return int((p.TotalCount + uint64(p.PageSize) - 1) / uint64(p.PageSize))
}

func (p Pagination) HasNext() bool {
	return int(p.CurrentPage) < p.TotalPages()
}

func (p *Pagination) UnmarshalJSON(data []byte) error {
	var raw struct {
		CurrentPage *uint32 `json:"currentPage"`
		Page        *uint32 `json:"page"`
		PageSize    uint32  `json:"pageSize"`
		TotalCount  uint64  `json:"totalCount"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	p.CurrentPage = 0
	if raw.CurrentPage != nil {
		p.CurrentPage = *raw.CurrentPage
	} else if raw.Page != nil {
		p.CurrentPage = *raw.Page
	}
	p.PageSize = raw.PageSize
	p.TotalCount = raw.TotalCount
	return nil
}

type WorkPage struct {
	Works      []Work     `json:"works"`
	Pagination Pagination `json:"pagination"`
}

type NodeKind string

const (
	NodeAudio  NodeKind = "audio"
	NodeFolder NodeKind = "folder"
	NodeImage  NodeKind = "image"
	NodeText   NodeKind = "text"
	NodeVideo  NodeKind = "video"
	NodeOther  NodeKind = "other"
)

type TrackNode struct {
	Kind             NodeKind    `json:"type"`
	Title            string      `json:"title"`
	Children         []TrackNode `json:"children"`
	MediaDownloadURL string      `json:"mediaDownloadUrl"`
	MediaStreamURL   string      `json:"mediaStreamUrl"`
	Duration         float64     `json:"duration"`
	Size             uint64      `json:"size"`
	Hash             string      `json:"hash"`
	WorkTitle        string      `json:"workTitle"`
	Subtitle         SubtitleRef `json:"subtitle"`
}

// SubtitleRef 兼容字幕字段的多种返回形态：可能是纯文本、URL，
// 也可能是内嵌字幕数据的 JSON 对象或数组。
type SubtitleRef string

func (s *SubtitleRef) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*s = ""
		return nil
	}
	switch trimmed[0] {
	case '"':
		var str string
		if err := json.Unmarshal(data, &str); err != nil {
			return err
		}
		*s = SubtitleRef(str)
		return nil
	case '{', '[':
		*s = SubtitleRef(trimmed)
		return nil
	}
	*s = ""
	return nil
}

func (s SubtitleRef) String() string { return string(s) }

func (n TrackNode) IsFolder() bool {
	return n.Kind == NodeFolder || len(n.Children) > 0
}

func (n TrackNode) PlayableURL() string {
	if strings.HasPrefix(n.MediaStreamURL, "http") {
		return n.MediaStreamURL
	}
	if strings.HasPrefix(n.MediaDownloadURL, "http") {
		return n.MediaDownloadURL
	}
	return ""
}

type TrackFile struct {
	Path     string
	Title    string
	Kind     NodeKind
	URL      string
	Hash     string
	Subtitle string
	Duration float64
	Size     uint64
}

func FlattenTracks(nodes []TrackNode) []TrackFile {
	var out []TrackFile
	var walk func(items []TrackNode, prefix string)
	walk = func(items []TrackNode, prefix string) {
		for _, node := range items {
			title := sanitizeSegment(node.Title)
			path := title
			if prefix != "" {
				path = prefix + "/" + title
			}
			if node.IsFolder() {
				walk(node.Children, path)
				continue
			}
			out = append(out, TrackFile{
				Path:     path,
				Title:    node.Title,
				Kind:     node.Kind,
				URL:      node.PlayableURL(),
				Hash:     node.Hash,
				Subtitle: string(node.Subtitle),
				Duration: node.Duration,
				Size:     node.Size,
			})
		}
	}
	walk(nodes, "")
	return out
}

func sanitizeSegment(raw string) string {
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', 0:
			return '_'
		}
		if r < 32 || r == 127 {
			return '_'
		}
		return r
	}, raw)
	cleaned = strings.Trim(strings.TrimSpace(cleaned), ".")
	if cleaned == "" {
		return "_"
	}
	return cleaned
}

type Playlist struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Description  string  `json:"description"`
	Privacy      uint8   `json:"privacy"`
	WorksCount   uint64  `json:"worksCount"`
	LikedCount   uint64  `json:"likedCount"`
	UserName     string  `json:"userName"`
	LatestWorkID *uint32 `json:"latestWorkId"`
}

func (p Playlist) PrivacyLabel() string {
	switch p.Privacy {
	case 1:
		return "共享"
	case 2:
		return "公开"
	}
	return "私有"
}

type PlaylistPage struct {
	Playlists  []Playlist `json:"playlists"`
	Pagination Pagination `json:"pagination"`
}

type PlaylistWorks struct {
	Works      []Work     `json:"works"`
	Pagination Pagination `json:"pagination"`
}

type PlaylistMetadata struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Privacy     uint8  `json:"privacy"`
	WorksCount  uint64 `json:"worksCount"`
	LikedCount  uint64 `json:"likedCount"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
	CreatedByMe bool   `json:"createdByMe"`
}

type LoginResult struct {
	Token string `json:"token"`
	User  User   `json:"user"`
}

type Ack struct {
	Message string `json:"message"`
}

type Health struct {
	Status string
}

func FormatID(id uint32) string {
	return "RJ" + strconv.FormatUint(uint64(id), 10)
}
