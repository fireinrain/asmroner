package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/fireinrain/asmroner/internal/config"
)

func TestRunCommandSwitchesListSource(t *testing.T) {
	cases := []struct {
		line   string
		source listSource
		title  string
	}{
		{"circle circle-1", sourceCircle, "社团：circle-1"},
		{"va va-1", sourceVA, "声优：va-1"},
		{"popular", sourcePopular, "热门推荐"},
		{"neighbors RJ123456", sourceNeighbors, "相似作品：RJ123456"},
	}
	for _, c := range cases {
		m := newTestModel(t)
		cmd := m.runCommand(c.line)
		if cmd == nil {
			t.Fatalf("%q 应返回加载命令", c.line)
		}
		if m.listSource != c.source {
			t.Fatalf("%q 列表来源 = %v，期望 %v", c.line, m.listSource, c.source)
		}
		if m.listTitle != c.title {
			t.Fatalf("%q 标题 = %q，期望 %q", c.line, m.listTitle, c.title)
		}
		if !m.loading {
			t.Fatalf("%q 应进入加载状态", c.line)
		}
	}
}

func TestRunCommandSourceValidation(t *testing.T) {
	m := newTestModel(t)
	if cmd := m.runCommand("circle"); cmd != nil {
		t.Fatal("circle 缺少参数时不应发起请求")
	}
	if !strings.Contains(m.toast, "社团") {
		t.Fatalf("toast = %q，期望提示用法", m.toast)
	}
	if cmd := m.runCommand("neighbors RJ0"); cmd != nil {
		t.Fatal("非法编号不应发起请求")
	}
}

func TestRunCommandSleepTimer(t *testing.T) {
	m := newTestModel(t)
	if cmd := m.runCommand("sleep 30"); cmd != nil {
		t.Fatal("sleep 命令不需要异步任务")
	}
	if m.sleepAt.IsZero() {
		t.Fatal("sleepAt 未设置")
	}
	if d := time.Until(m.sleepAt); d < 29*time.Minute || d > 31*time.Minute {
		t.Fatalf("睡眠剩余时间异常：%v", d)
	}
	if !strings.Contains(m.status, "睡眠") {
		t.Fatalf("status = %q，期望提示睡眠定时", m.status)
	}

	m.runCommand("sleep off")
	if !m.sleepAt.IsZero() {
		t.Fatal("sleep off 未清除定时")
	}

	m.runCommand("sleep abc")
	if !m.sleepAt.IsZero() {
		t.Fatal("非法参数不应设置定时")
	}
	if !strings.Contains(m.toast, "sleep") {
		t.Fatalf("toast = %q，期望提示用法", m.toast)
	}
}

func TestRunCommandVoteRequiresLogin(t *testing.T) {
	m := newTestModel(t)
	if cmd := m.runCommand("vote 12 up"); cmd != nil {
		t.Fatal("未登录时不应发起投票请求")
	}
	if !strings.Contains(m.toast, "登录") {
		t.Fatalf("toast = %q，期望提示登录", m.toast)
	}
	if cmd := m.runCommand("vote 12"); cmd != nil {
		t.Fatal("参数不足时不应发起投票请求")
	}
}

func TestRunCommandUnknown(t *testing.T) {
	m := newTestModel(t)
	if cmd := m.runCommand("nonsense"); cmd != nil {
		t.Fatal("未知命令不应返回命令")
	}
	if !strings.Contains(m.toast, "未知命令") {
		t.Fatalf("toast = %q，期望提示未知命令", m.toast)
	}
}

func TestRunCommandMirror(t *testing.T) {
	t.Setenv("ASMRONER_HOME", t.TempDir())
	m := newTestModel(t)
	if cmd := m.runCommand("mirror unknown-mirror"); cmd != nil {
		t.Fatal("未知镜像不应发起请求")
	}
	if !strings.Contains(m.toast, "未知镜像") {
		t.Fatalf("toast = %q，期望提示未知镜像", m.toast)
	}

	cmd := m.runCommand("mirror asmr-one")
	if cmd == nil {
		t.Fatal("切换镜像后应重新加载列表")
	}
	if m.cfg.Mirror != "asmr-one" {
		t.Fatalf("mirror = %q，期望 asmr-one", m.cfg.Mirror)
	}
	if !strings.Contains(m.client.BaseURL(), "asmr.one") {
		t.Fatalf("client base = %q，期望 asmr.one", m.client.BaseURL())
	}
	if !strings.Contains(m.status, "镜像") {
		t.Fatalf("status = %q，期望提示镜像切换", m.status)
	}
}

func TestRunCommandProxy(t *testing.T) {
	t.Setenv("ASMRONER_HOME", t.TempDir())
	m := newTestModel(t)
	m.runCommand("proxy http://127.0.0.1:7890")
	if m.cfg.Proxy != "http://127.0.0.1:7890" {
		t.Fatalf("proxy = %q", m.cfg.Proxy)
	}
	if !strings.Contains(m.status, "代理") {
		t.Fatalf("status = %q，期望提示代理设置", m.status)
	}
	m.runCommand("proxy off")
	if m.cfg.Proxy != "" {
		t.Fatalf("proxy = %q，期望已清空", m.cfg.Proxy)
	}
	if !strings.Contains(m.status, "关闭代理") {
		t.Fatalf("status = %q，期望提示关闭代理", m.status)
	}
}

func TestRunCommandStatsEmpty(t *testing.T) {
	m := newTestModel(t)
	if cmd := m.runCommand("stats"); cmd != nil {
		t.Fatal("stats 命令不需要异步任务")
	}
	if !strings.Contains(m.status, "暂无") {
		t.Fatalf("status = %q，期望提示暂无统计", m.status)
	}
}

func TestRunCommandGotoOpensPrompt(t *testing.T) {
	m := newTestModel(t)
	cmd := m.runCommand("goto")
	if cmd == nil {
		t.Fatal("goto 应返回光标闪烁命令")
	}
	if !m.prompting || m.promptAction != "goto" {
		t.Fatalf("prompting=%v action=%q，期望打开 goto 输入框", m.prompting, m.promptAction)
	}
}

func TestRunCommandProxyRejectsInvalid(t *testing.T) {
	t.Setenv("ASMRONER_HOME", t.TempDir())
	m := newTestModel(t)
	if cmd := m.runCommand("proxy ftp://127.0.0.1:21"); cmd != nil {
		t.Fatal("非法代理不应发起连通性检测")
	}
	if m.cfg.Proxy != "" {
		t.Fatalf("proxy = %q，期望未被写入", m.cfg.Proxy)
	}
	if !strings.Contains(m.toast, "代理") {
		t.Fatalf("toast = %q，期望提示代理无效", m.toast)
	}
	if config.Exists() {
		t.Fatal("非法代理不应写入配置文件")
	}
}
