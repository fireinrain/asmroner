package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(Options{BaseURL: server.URL + "/api", MaxRetries: 1})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	return client
}

func TestRegisterPostsBody(t *testing.T) {
	var body map[string]any
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/auth/reg" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_ = json.NewEncoder(w).Encode(LoginResult{Token: "tk", User: User{Name: "铃"}})
	})
	result, err := client.Register(context.Background(), "铃", "secret", "uuid-1")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if result.Token != "tk" || result.User.Name != "铃" {
		t.Fatalf("result = %+v", result)
	}
	if body["name"] != "铃" || body["password"] != "secret" || body["recommenderUuid"] != "uuid-1" {
		t.Fatalf("body = %+v", body)
	}
}

func TestRegisterOmitsEmptyRecommender(t *testing.T) {
	var body map[string]any
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_ = json.NewEncoder(w).Encode(LoginResult{Token: "tk"})
	})
	if _, err := client.Register(context.Background(), "a", "b", ""); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if _, ok := body["recommenderUuid"]; ok {
		t.Fatalf("body should omit recommenderUuid: %+v", body)
	}
}

func TestPlaylistLikedStatus(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/playlist/get-liked-status" || r.URL.Query().Get("id") != "pl-1" {
			t.Errorf("unexpected request %s", r.URL.String())
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"liked": true})
	})
	liked, err := client.PlaylistLikedStatus(context.Background(), "pl-1")
	if err != nil {
		t.Fatalf("PlaylistLikedStatus: %v", err)
	}
	if !liked {
		t.Fatal("expected liked=true")
	}
}

func TestDefaultMarkTargetPlaylist(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/playlist/get-default-mark-target-playlist" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(Playlist{ID: "pl-9", Name: "想听", Privacy: 1, WorksCount: 3})
	})
	playlist, err := client.DefaultMarkTargetPlaylist(context.Background())
	if err != nil {
		t.Fatalf("DefaultMarkTargetPlaylist: %v", err)
	}
	if playlist.ID != "pl-9" || playlist.Name != "想听" {
		t.Fatalf("playlist = %+v", playlist)
	}
}

func TestWorkExistStatusParams(t *testing.T) {
	var query url.Values
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/playlist/get-work-exist-status-in-my-playlists" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		query = r.URL.Query()
		_ = json.NewEncoder(w).Encode(PlaylistPage{Playlists: []Playlist{{ID: "pl-2"}}})
	})
	page, err := client.WorkExistStatus(context.Background(), 123456, 1, 20)
	if err != nil {
		t.Fatalf("WorkExistStatus: %v", err)
	}
	if len(page.Playlists) != 1 || page.Playlists[0].ID != "pl-2" {
		t.Fatalf("page = %+v", page)
	}
	want := map[string]string{"workID": "123456", "page": "1", "pageSize": "20", "version": "2"}
	for key, value := range want {
		if query.Get(key) != value {
			t.Fatalf("query %s = %q, want %q", key, query.Get(key), value)
		}
	}
}

func TestAttachTagsBody(t *testing.T) {
	var body map[string]any
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/vote/attach-tags-to-work" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	})
	if err := client.AttachTags(context.Background(), 123456, []uint32{1, 2}); err != nil {
		t.Fatalf("AttachTags: %v", err)
	}
	if body["workID"] != float64(123456) {
		t.Fatalf("workID = %v", body["workID"])
	}
	ids, ok := body["tagIDs"].([]any)
	if !ok || len(ids) != 2 {
		t.Fatalf("tagIDs = %v", body["tagIDs"])
	}
}

func TestVoteTagStatus(t *testing.T) {
	cases := []struct {
		up   bool
		want float64
	}{
		{true, 1},
		{false, 2},
	}
	for _, c := range cases {
		var body map[string]any
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/vote/vote-work-tag" {
				t.Errorf("unexpected path %s", r.URL.Path)
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode body: %v", err)
			}
			w.WriteHeader(http.StatusOK)
		})
		if err := client.VoteTag(context.Background(), 1, 2, c.up); err != nil {
			t.Fatalf("VoteTag: %v", err)
		}
		if body["status"] != c.want {
			t.Fatalf("status = %v, want %v", body["status"], c.want)
		}
	}
}

func TestHealth(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte("OK\n"))
	})
	health, err := client.Health(context.Background())
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if health.Status != "OK" {
		t.Fatalf("status = %q", health.Status)
	}
}

func TestProbeHealthSingleAttempt(t *testing.T) {
	var calls int
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusInternalServerError)
	})
	_, err := client.ProbeHealth(context.Background())
	if err == nil {
		t.Fatal("探测失败应返回错误")
	}
	if calls != 1 {
		t.Fatalf("calls = %d，期望只尝试一次", calls)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusInternalServerError {
		t.Fatalf("err = %v，期望 APIError 500", err)
	}
}

func TestRetryOnTransientServerError(t *testing.T) {
	var calls int
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
	})
	var out map[string]any
	if err := client.GetAnonymous(context.Background(), "tags", NewParams(), &out); err != nil {
		t.Fatalf("GetAnonymous: %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d，期望重试一次后成功", calls)
	}
	if out["status"] != "ok" {
		t.Fatalf("out = %v", out)
	}
}

func TestNonRetryableErrorKeepsResponseBody(t *testing.T) {
	var calls int
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("track not found"))
	})
	var out map[string]any
	err := client.GetAnonymous(context.Background(), "works", NewParams(), &out)
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v，期望 APIError", err)
	}
	if apiErr.Status != http.StatusNotFound || !strings.Contains(apiErr.Body, "track not found") {
		t.Fatalf("apiErr = %+v，期望保留 404 响应体", apiErr)
	}
	if calls != 1 {
		t.Fatalf("calls = %d，4xx 不应重试", calls)
	}
}

func TestHTTPClientHasNoGlobalTimeout(t *testing.T) {
	client, err := NewClient(Options{BaseURL: "http://127.0.0.1"})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if got := client.HTTPClient().Timeout; got != 0 {
		t.Fatalf("HTTPClient().Timeout = %v，全局超时会中断流式下载", got)
	}
}

func TestHTTPClientStreamsSlowBody(t *testing.T) {
	client, err := NewClient(Options{BaseURL: "http://127.0.0.1", Timeout: 80 * time.Millisecond})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("响应不支持 Flush")
			return
		}
		for i := 0; i < 4; i++ {
			_, _ = w.Write([]byte("chunk"))
			flusher.Flush()
			time.Sleep(40 * time.Millisecond)
		}
	}))
	t.Cleanup(server.Close)

	resp, err := client.HTTPClient().Get(server.URL)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读取响应体失败: %v", err)
	}
	if len(data) != 20 {
		t.Fatalf("读取 %d 字节，期望 20", len(data))
	}
}

func TestPlaylistWorksParsesPageKey(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/playlist/get-playlist-works" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"works":[{"id":1}],"pagination":{"page":2,"pageSize":24,"totalCount":100}}`))
	})
	result, err := client.PlaylistWorks(context.Background(), "pl-1", 2, 24)
	if err != nil {
		t.Fatalf("PlaylistWorks: %v", err)
	}
	if len(result.Works) != 1 || result.Works[0].ID != 1 {
		t.Fatalf("works = %+v", result.Works)
	}
	if result.Pagination.CurrentPage != 2 {
		t.Fatalf("currentPage = %d, want 2", result.Pagination.CurrentPage)
	}
	if !result.Pagination.HasNext() {
		t.Fatal("应存在下一页")
	}
}

func TestReviewsRequestsNewestFirst(t *testing.T) {
	var query url.Values
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/review" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		query = r.URL.Query()
		_, _ = w.Write([]byte(`{"works":[],"pagination":{"currentPage":1,"pageSize":24,"totalCount":0}}`))
	})
	if _, err := client.Reviews(context.Background(), 1, 24, ""); err != nil {
		t.Fatalf("Reviews: %v", err)
	}
	if query.Get("order") != "updated_at" || query.Get("sort") != "desc" {
		t.Fatalf("order=%q sort=%q，期望按加入时间倒序", query.Get("order"), query.Get("sort"))
	}
}
