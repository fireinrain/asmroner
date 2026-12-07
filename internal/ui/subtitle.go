package ui

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
)

type subtitleCue struct {
	Start time.Duration
	End   time.Duration
	Text  string
}

type subtitleTrack struct {
	cues []subtitleCue
}

// IndexAt 返回当前时刻应显示的 cue 下标，位于间隙时返回 -1。
func (s *subtitleTrack) IndexAt(pos time.Duration) int {
	if s == nil || len(s.cues) == 0 {
		return -1
	}
	lo, hi := 0, len(s.cues)-1
	idx := -1
	for lo <= hi {
		mid := (lo + hi) / 2
		if s.cues[mid].Start <= pos {
			idx = mid
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	if idx < 0 {
		return -1
	}
	if s.cues[idx].End > 0 && pos >= s.cues[idx].End {
		return -1
	}
	return idx
}

// parseSubtitle 自动识别 VTT / SRT / LRC / JSON 格式并解析为时间轴。
func parseSubtitle(raw string) *subtitleTrack {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if track := parseJSONSubtitle(trimmed); track != nil {
			return track
		}
	}
	if strings.HasPrefix(strings.ToUpper(trimmed), "WEBVTT") || strings.Contains(raw, "-->") {
		if cues := parseTimedCues(raw); len(cues) > 0 {
			return &subtitleTrack{cues: cues}
		}
	}
	if cues := parseLRCCues(raw); len(cues) > 0 {
		return &subtitleTrack{cues: cues}
	}
	return nil
}

// parseJSONSubtitle 兼容接口返回的 JSON 字幕：既可能是带 data 字段的文本，
// 也可能是 [{from,to,content}] 形式的逐句数组。
func parseJSONSubtitle(raw string) *subtitleTrack {
	var doc any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return nil
	}
	switch data := doc.(type) {
	case []any:
		type rawCue struct {
			from, to float64
			text     string
		}
		var raws []rawCue
		maxValue := 0.0
		for _, item := range data {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			text := jsonText(obj, "content", "text", "value")
			if text == "" {
				continue
			}
			from := jsonNumber(obj, "from", "start", "startTime", "start_time")
			to := jsonNumber(obj, "to", "end", "endTime", "end_time")
			if from > maxValue {
				maxValue = from
			}
			if to > maxValue {
				maxValue = to
			}
			raws = append(raws, rawCue{from: from, to: to, text: text})
		}
		if len(raws) > 0 {
			unit := float64(time.Second)
			if maxValue >= 1000 {
				unit = float64(time.Millisecond)
			}
			cues := make([]subtitleCue, 0, len(raws))
			for _, rc := range raws {
				cues = append(cues, subtitleCue{
					Start: jsonDuration(rc.from, unit),
					End:   jsonDuration(rc.to, unit),
					Text:  cleanSubtitleText(rc.text),
				})
			}
			for i := range cues {
				if cues[i].End <= cues[i].Start {
					if i+1 < len(cues) {
						cues[i].End = cues[i+1].Start
					} else {
						cues[i].End = cues[i].Start + 5*time.Second
					}
				}
			}
			return &subtitleTrack{cues: cues}
		}
	case map[string]any:
		for _, key := range []string{"data", "text", "content", "value", "body", "subtitle"} {
			s, ok := data[key].(string)
			if !ok || strings.TrimSpace(s) == "" {
				continue
			}
			if track := parseSubtitle(s); track != nil {
				return track
			}
		}
	}
	return nil
}

func jsonText(obj map[string]any, keys ...string) string {
	for _, key := range keys {
		if s, ok := obj[key].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func jsonNumber(obj map[string]any, keys ...string) float64 {
	for _, key := range keys {
		switch v := obj[key].(type) {
		case float64:
			return v
		case json.Number:
			if f, err := v.Float64(); err == nil {
				return f
			}
		case string:
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				return f
			}
		}
	}
	return 0
}

func jsonDuration(value float64, unit float64) time.Duration {
	if value <= 0 || unit <= 0 {
		return 0
	}
	return time.Duration(value * unit)
}

func parseTimedCues(raw string) []subtitleCue {
	var cues []subtitleCue
	blocks := strings.Split(raw, "\n\n")
	for _, block := range blocks {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		if len(lines) == 0 {
			continue
		}
		timeLine := -1
		for i, line := range lines {
			if strings.Contains(line, "-->") {
				timeLine = i
				break
			}
		}
		if timeLine < 0 {
			continue
		}
		parts := strings.SplitN(lines[timeLine], "-->", 2)
		start, ok := parseSubtitleTime(parts[0])
		if !ok {
			continue
		}
		end := time.Duration(0)
		if len(parts) == 2 {
			if d, ok := parseSubtitleTime(parts[1]); ok {
				end = d
			}
		}
		text := cleanSubtitleText(strings.Join(lines[timeLine+1:], "\n"))
		if text == "" {
			continue
		}
		cues = append(cues, subtitleCue{Start: start, End: end, Text: text})
	}
	for i := range cues {
		if cues[i].End <= cues[i].Start {
			if i+1 < len(cues) {
				cues[i].End = cues[i+1].Start
			} else {
				cues[i].End = cues[i].Start + 5*time.Second
			}
		}
	}
	return cues
}

func parseLRCCues(raw string) []subtitleCue {
	type entry struct {
		at   time.Duration
		text string
	}
	var entries []entry
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		rest := line
		var stamps []time.Duration
		for strings.HasPrefix(rest, "[") {
			closeIdx := strings.Index(rest, "]")
			if closeIdx < 0 {
				break
			}
			if d, ok := parseSubtitleTime(rest[1:closeIdx]); ok {
				stamps = append(stamps, d)
			}
			rest = rest[closeIdx+1:]
		}
		if len(stamps) == 0 {
			continue
		}
		text := cleanSubtitleText(rest)
		if text == "" {
			continue
		}
		for _, d := range stamps {
			entries = append(entries, entry{at: d, text: text})
		}
	}
	if len(entries) == 0 {
		return nil
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].at < entries[j].at })
	cues := make([]subtitleCue, 0, len(entries))
	for i, e := range entries {
		end := e.at + 5*time.Second
		if i+1 < len(entries) {
			end = entries[i+1].at
		}
		cues = append(cues, subtitleCue{Start: e.at, End: end, Text: e.text})
	}
	return cues
}

func parseSubtitleTime(raw string) (time.Duration, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0, false
	}
	s = strings.ReplaceAll(fields[0], ",", ".")
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	var total float64
	for _, part := range parts {
		v, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return 0, false
		}
		total = total*60 + v
	}
	if total < 0 {
		return 0, false
	}
	return time.Duration(total * float64(time.Second)), true
}

func cleanSubtitleText(raw string) string {
	var b strings.Builder
	for _, line := range strings.Split(raw, "\n") {
		line = stripTags(line)
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(" ")
		}
		b.WriteString(line)
	}
	return strings.TrimSpace(b.String())
}

func stripTags(line string) string {
	var b strings.Builder
	inAngle := false
	inBrace := false
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '<':
			inAngle = true
		case r == '>':
			inAngle = false
		case r == '{':
			inBrace = true
		case r == '}':
			inBrace = false
		case inAngle || inBrace:
		case r == '\\' && i+1 < len(runes) && (runes[i+1] == 'N' || runes[i+1] == 'n'):
			b.WriteByte(' ')
			i++
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
