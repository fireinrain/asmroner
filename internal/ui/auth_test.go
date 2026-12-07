package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fireinrain/asmroner/internal/api"
	"github.com/fireinrain/asmroner/internal/config"
	"github.com/fireinrain/asmroner/internal/player"
	"github.com/fireinrain/asmroner/internal/store"
)

const (
	guestToken = "token-guest"
	aliceToken = "token-alice"
)

// authServer 模拟 asmr.one 的登录接口：POST /auth/me 换取 token，
// GET /auth/me 校验 token，GET /works 需要有效 token。
func authServer(t *testing.T) *httptest.Server {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/auth/me" && r.Method == http.MethodPost:
			var body struct {
				Name     string `json:"name"`
				Password string `json:"password"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			switch {
			case body.Name == "guest" && body.Password == "guest":
				writeJSON(t, w, map[string]any{
					"token": guestToken,
					"user":  map[string]any{"name": "guest", "loggedIn": true},
				})
			case body.Name == "alice" && body.Password == "secret":
				writeJSON(t, w, map[string]any{
					"token": aliceToken,
					"user":  map[string]any{"name": "alice", "loggedIn": true},
				})
			default:
				w.WriteHeader(http.StatusUnauthorized)
			}
		case r.URL.Path == "/api/auth/me" && r.Method == http.MethodGet:
			var name string
			switch bearer(r) {
			case guestToken:
				name = "guest"
			case aliceToken:
				name = "alice"
			default:
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			writeJSON(t, w, map[string]any{"user": map[string]any{"name": name, "loggedIn": true}})
		case r.URL.Path == "/api/works":
			switch bearer(r) {
			case guestToken, aliceToken:
			default:
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			writeJSON(t, w, map[string]any{"works": []any{}, "pagination": map[string]any{"currentPage": 1}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func bearer(r *http.Request) string {
	value := strings.TrimSpace(r.Header.Get("Authorization"))
	return strings.TrimSpace(strings.TrimPrefix(value, "Bearer"))
}

func writeJSON(t *testing.T, w http.ResponseWriter, payload any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		t.Fatalf("写入响应失败：%v", err)
	}
}

func newAuthModel(t *testing.T, cfg config.Config, baseURL string) *Model {
	t.Helper()
	t.Setenv("ASMRONER_HOME", t.TempDir())
	client, err := api.NewClient(api.Options{BaseURL: baseURL})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	p := player.New(client, filepath.Join(t.TempDir(), "cache"))
	m := New(cfg, client, st, p)
	m.apiReady = true
	return m
}

func TestFirstProbeRunsGuestLogin(t *testing.T) {
	server := authServer(t)
	m := newAuthModel(t, config.Default(), server.URL+"/api")
	m.apiReady = false
	m.authChecked = false

	cmd := m.handleAPIProbe(apiProbeMsg{seq: m.probeSeq, first: true, mirror: "asmr-200"})
	if cmd == nil {
		t.Fatal("首次探测成功应触发登录流程")
	}
	done, ok := cmd().(loginDoneMsg)
	if !ok {
		t.Fatalf("期望 loginDoneMsg，实际 %T", cmd())
	}
	if done.err != nil {
		t.Fatalf("访客登录失败：%v", done.err)
	}
	m.Update(done)
	if !m.client.HasToken() {
		t.Fatal("首次探测后应自动登录访客")
	}
}

func TestPendingActionReplaysAfterLogin(t *testing.T) {
	server := authServer(t)
	m := newAuthModel(t, config.Default(), server.URL+"/api")
	m.apiReady = false
	m.authChecked = false
	m.Update(keyMsg("6"))
	cmd := m.handleAPIProbe(apiProbeMsg{seq: m.probeSeq, mirror: "asmr-200"})
	if cmd == nil {
		t.Fatal("探测成功应触发登录")
	}
	done := cmd().(loginDoneMsg)
	if done.err != nil {
		t.Fatalf("访客登录失败：%v", done.err)
	}
	_, replay := m.Update(done)
	if replay == nil {
		t.Fatal("登录成功后应重放暂存操作")
	}
	if m.mode != modePlaylists {
		t.Fatalf("mode = %v，期望重放后进入播放列表", m.mode)
	}
}

func TestLoginPageReturnsToPreviousMode(t *testing.T) {
	server := authServer(t)
	cfg := config.Default()
	cfg.UserName = "alice"
	cfg.Token = aliceToken
	m := newAuthModel(t, cfg, server.URL+"/api")
	m.mode = modeSettings

	m.client.InvalidateToken()
	m.Update(authExpiredMsg{})
	if m.mode != modeLogin {
		t.Fatalf("登录失效应打开账户页，实际 %v", m.mode)
	}
	m.Update(keyMsg("esc"))
	if m.mode != modeSettings {
		t.Fatalf("esc 应回到设置页，实际 %v", m.mode)
	}

	m.client.InvalidateToken()
	m.Update(authExpiredMsg{})
	m.loginName.SetValue("alice")
	m.loginPass.SetValue("secret")
	_, cmd := m.Update(keyMsg("enter"))
	if cmd == nil {
		t.Fatal("enter 应触发登录请求")
	}
	done := cmd().(loginDoneMsg)
	if done.err != nil {
		t.Fatalf("登录失败：%v", done.err)
	}
	m.Update(done)
	if m.mode != modeSettings {
		t.Fatalf("登录成功后应回到设置页，实际 %v", m.mode)
	}
}

func TestGuestLoginPagePrefillsGuest(t *testing.T) {
	server := authServer(t)
	m := newAuthModel(t, config.Default(), server.URL+"/api")

	m.Update(keyMsg("9"))
	if m.mode != modeLogin {
		t.Fatalf("按 9 应打开账户页，实际 %v", m.mode)
	}
	if got := m.loginName.Value(); got != config.DefaultAccount {
		t.Fatalf("用户名预填 = %q，期望 %q", got, config.DefaultAccount)
	}
	if m.loginPass.Value() != "" {
		t.Fatal("密码框不应被预填")
	}

	_, cmd := m.Update(keyMsg("enter"))
	if cmd == nil {
		t.Fatal("访客模式下留空密码也应能登录")
	}
	done := cmd().(loginDoneMsg)
	if done.err != nil {
		t.Fatalf("访客登录失败：%v", done.err)
	}
	m.Update(done)
	if m.cfg.UserName != "" {
		t.Fatalf("访客登录不应写入用户名，实际 %q", m.cfg.UserName)
	}
	if m.cfg.Token != guestToken {
		t.Fatalf("token = %q，期望 %q", m.cfg.Token, guestToken)
	}
}

func TestGuestBootstrapLogsIn(t *testing.T) {
	server := authServer(t)
	cfg := config.Default()
	m := newAuthModel(t, cfg, server.URL+"/api")

	msg := m.authBootstrapCmd()()
	done, ok := msg.(loginDoneMsg)
	if !ok {
		t.Fatalf("期望 loginDoneMsg，实际 %T", msg)
	}
	if done.err != nil {
		t.Fatalf("访客登录失败：%v", done.err)
	}
	if done.token != guestToken {
		t.Fatalf("token = %q，期望 %q", done.token, guestToken)
	}
	m.Update(done)
	if !m.client.HasToken() {
		t.Fatal("登录成功后客户端应持有 token")
	}
	if m.cfg.UserName != "" {
		t.Fatalf("访客模式不应写入用户名，实际 %q", m.cfg.UserName)
	}
	if m.cfg.Token != guestToken {
		t.Fatalf("配置 token = %q，期望 %q", m.cfg.Token, guestToken)
	}
	if !m.user.LoggedIn {
		t.Fatal("登录成功后应标记为已登录")
	}
}

func TestCustomAccountRestoresToken(t *testing.T) {
	server := authServer(t)
	cfg := config.Default()
	cfg.UserName = "alice"
	cfg.Token = aliceToken
	m := newAuthModel(t, cfg, server.URL+"/api")

	msg := m.authBootstrapCmd()()
	done, ok := msg.(loginDoneMsg)
	if !ok {
		t.Fatalf("期望 loginDoneMsg，实际 %T", msg)
	}
	if done.err != nil {
		t.Fatalf("恢复登录失败：%v", done.err)
	}
	if done.token != aliceToken {
		t.Fatalf("token = %q，期望保留 %q", done.token, aliceToken)
	}
	m.Update(done)
	if m.cfg.UserName != "alice" {
		t.Fatalf("用户名 = %q，期望 alice", m.cfg.UserName)
	}
	if m.mode != modeBrowse {
		t.Fatalf("恢复登录后应停留在浏览页，实际 %v", m.mode)
	}
}

func TestExpiredCustomTokenRequiresPassword(t *testing.T) {
	server := authServer(t)
	cfg := config.Default()
	cfg.UserName = "alice"
	cfg.Token = "stale"
	m := newAuthModel(t, cfg, server.URL+"/api")

	msg := m.authBootstrapCmd()()
	required, ok := msg.(loginRequiredMsg)
	if !ok {
		t.Fatalf("期望 loginRequiredMsg，实际 %T", msg)
	}
	if !required.expired {
		t.Fatal("应标记为 token 失效")
	}
	if required.name != "alice" {
		t.Fatalf("账户名 = %q，期望 alice", required.name)
	}
	m.Update(required)
	if m.mode != modeLogin {
		t.Fatalf("token 失效后应进入登录页，实际 %v", m.mode)
	}
	if m.loginHint == "" {
		t.Fatal("登录页应展示失效提示")
	}
	if m.loginPass.Value() != "" {
		t.Fatal("密码框不应被预填")
	}

	m.loginName.SetValue("alice")
	m.loginPass.SetValue("secret")
	_, cmd := m.Update(keyMsg("enter"))
	if cmd == nil {
		t.Fatal("enter 应触发登录请求")
	}
	msg = cmd()
	done, ok := msg.(loginDoneMsg)
	if !ok {
		t.Fatalf("期望 loginDoneMsg，实际 %T", msg)
	}
	if done.err != nil {
		t.Fatalf("重新登录失败：%v", done.err)
	}
	m.Update(done)
	if m.cfg.UserName != "alice" {
		t.Fatalf("用户名 = %q，期望 alice", m.cfg.UserName)
	}
	if m.cfg.Token != aliceToken {
		t.Fatalf("token = %q，期望 %q", m.cfg.Token, aliceToken)
	}
	if m.mode != modeBrowse {
		t.Fatalf("登录成功后应回到浏览页，实际 %v", m.mode)
	}
}

func TestGuestTokenExpiryTriggersRelogin(t *testing.T) {
	server := authServer(t)
	cfg := config.Default()
	cfg.Token = "stale"
	m := newAuthModel(t, cfg, server.URL+"/api")

	msg := m.authBootstrapCmd()()
	done, ok := msg.(loginDoneMsg)
	if !ok {
		t.Fatalf("访客 token 失效应自动重新登录，实际 %T", msg)
	}
	if done.token != guestToken {
		t.Fatalf("token = %q，期望 %q", done.token, guestToken)
	}
	m.Update(done)
	if m.cfg.Token != guestToken {
		t.Fatalf("配置 token = %q，期望 %q", m.cfg.Token, guestToken)
	}
	if m.cfg.UserName != "" {
		t.Fatalf("访客模式不应写入用户名，实际 %q", m.cfg.UserName)
	}
}

func TestUnauthorizedRequestClearsToken(t *testing.T) {
	server := authServer(t)
	cfg := config.Default()
	cfg.Token = "stale"
	m := newAuthModel(t, cfg, server.URL+"/api")

	var out any
	if err := m.client.Get(context.Background(), "works", api.NewParams(), &out, true); err == nil {
		t.Fatal("失效 token 请求应返回错误")
	}
	if m.client.HasToken() {
		t.Fatal("401 后应清空 token")
	}
	select {
	case <-m.authEvents:
	default:
		t.Fatal("401 后应发出重新登录事件")
	}

	m.Update(worksLoadedMsg{err: &api.APIError{Status: http.StatusUnauthorized}})
	if !m.loading {
		t.Fatal("401 错误应保持加载态等待重新登录")
	}
	if m.toast != "" {
		t.Fatalf("401 不应展示错误提示，实际 %q", m.toast)
	}
}

func TestUnauthorizedWithoutTokenRelogins(t *testing.T) {
	server := authServer(t)
	m := newAuthModel(t, config.Default(), server.URL+"/api")

	_, cmd := m.Update(worksLoadedMsg{err: &api.APIError{Status: http.StatusUnauthorized}})
	if cmd == nil {
		t.Fatal("未持有 token 时的 401 应主动触发访客重新登录")
	}
	if !m.loading {
		t.Fatal("重新登录期间应保持加载态")
	}
	if !m.authPending {
		t.Fatal("应标记为登录进行中，避免重复触发")
	}

	_, again := m.Update(worksLoadedMsg{err: &api.APIError{Status: http.StatusUnauthorized}})
	if again != nil {
		t.Fatal("登录进行中不应重复发起登录请求")
	}
}

func TestLogoutFallsBackToGuest(t *testing.T) {
	server := authServer(t)
	cfg := config.Default()
	cfg.UserName = "alice"
	cfg.Token = aliceToken
	m := newAuthModel(t, cfg, server.URL+"/api")

	cmd := m.runCommand("logout")
	if cmd == nil {
		t.Fatal("logout 应触发访客登录")
	}
	if m.cfg.UserName != "" || m.cfg.Token != "" {
		t.Fatalf("退出后配置应清空，实际 user=%q token=%q", m.cfg.UserName, m.cfg.Token)
	}
	if !m.cfg.IsGuest() {
		t.Fatal("退出后应回到访客模式")
	}
}
