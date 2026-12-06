package ui

import (
	"testing"
	"time"

	"github.com/fireinrain/asmroner/internal/api"
	"github.com/fireinrain/asmroner/internal/player"
)

func TestQueueFromTracksSkipsNonAudio(t *testing.T) {
	work := api.Work{ID: 123456, Title: "测试"}
	files := []api.TrackFile{
		{Path: "01.mp3", Title: "01", Kind: api.NodeAudio, Duration: 60},
		{Path: "cover.jpg", Title: "封面", Kind: "image"},
		{Path: "02.mp3", Title: "02", Kind: "", Duration: 90},
	}
	queue := (&Model{}).queueFromTracks(work, files)
	if len(queue) != 2 {
		t.Fatalf("queue = %d，期望 2", len(queue))
	}
	if queue[0].Index != 0 || queue[1].Index != 2 {
		t.Fatalf("index = %d/%d，期望 0/2", queue[0].Index, queue[1].Index)
	}
	if queue[0].WorkID != 123456 || queue[1].Path != "02.mp3" {
		t.Fatalf("queue = %+v", queue)
	}
}

func TestQueueTrackIndex(t *testing.T) {
	m := &Model{queue: []player.Track{
		{WorkID: 1, Index: 0},
		{WorkID: 1, Index: 1},
		{WorkID: 2, Index: 0},
	}}
	if idx := m.queueTrackIndex(1, 1); idx != 1 {
		t.Fatalf("index = %d，期望 1", idx)
	}
	if idx := m.queueTrackIndex(2, 0); idx != 2 {
		t.Fatalf("index = %d，期望 2", idx)
	}
	if idx := m.queueTrackIndex(9, 9); idx != -1 {
		t.Fatalf("index = %d，期望 -1", idx)
	}
}

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{-time.Second, "00:00"},
		{0, "00:00"},
		{65 * time.Second, "01:05"},
		{time.Hour + 2*time.Minute + 3*time.Second, "1:02:03"},
	}
	for _, c := range cases {
		if got := formatDuration(c.d); got != c.want {
			t.Fatalf("formatDuration(%v) = %q，期望 %q", c.d, got, c.want)
		}
	}
}
