package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestUnauthorizedInvalidatesCurrentToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)

	client, err := NewClient(Options{BaseURL: server.URL, MaxRetries: 1})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	client.SetToken("stale")
	notified := 0
	client.SetUnauthorizedHandler(func() { notified++ })

	var out any
	if err := client.Get(context.Background(), "works", NewParams(), &out, true); !IsUnauthorized(err) {
		t.Fatalf("err = %v，期望 401", err)
	}
	if client.HasToken() {
		t.Fatal("当前 token 失效后应被清空")
	}
	if notified != 1 {
		t.Fatalf("通知次数 = %d，期望 1", notified)
	}
}

func TestStaleUnauthorizedKeepsFreshToken(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			// 第一次请求使用旧 token，挂起直到新 token 写入后再返回 401。
			<-release
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	client, err := NewClient(Options{BaseURL: server.URL, MaxRetries: 1, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	client.SetToken("old")
	notified := 0
	client.SetUnauthorizedHandler(func() { notified++ })

	done := make(chan error, 1)
	go func() {
		var out any
		done <- client.Get(context.Background(), "works", NewParams(), &out, true)
	}()

	waitForCalls(t, &mu, &calls, 1)
	client.SetToken("fresh")
	close(release)

	if err := <-done; !IsUnauthorized(err) {
		t.Fatalf("err = %v，期望 401", err)
	}
	if !client.HasToken() || client.Token() != "fresh" {
		t.Fatalf("token = %q，期望保留 fresh", client.Token())
	}
	if notified != 0 {
		t.Fatalf("旧 token 的迟到 401 不应触发通知，实际 %d 次", notified)
	}
}

func waitForCalls(t *testing.T, mu *sync.Mutex, calls *int, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := *calls
		mu.Unlock()
		if n >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("等待请求次数 %d 超时", want)
}

func TestLoginGuestUsesGuestCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"token":"t1","user":{"name":"guest","loggedIn":true}}`))
	}))
	t.Cleanup(server.Close)

	client, err := NewClient(Options{BaseURL: server.URL, MaxRetries: 1})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	result, err := client.LoginGuest(context.Background())
	if err != nil {
		t.Fatalf("LoginGuest: %v", err)
	}
	if result.Token != "t1" {
		t.Fatalf("token = %q，期望 t1", result.Token)
	}
	if result.User.Name != GuestName {
		t.Fatalf("user = %q，期望 %q", result.User.Name, GuestName)
	}
}
