package sysproxy

import (
	"context"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestNormalizeFillsSchemeAndPort(t *testing.T) {
	cases := []struct {
		raw      string
		fallback string
		want     string
	}{
		{"127.0.0.1:7890", "http", "http://127.0.0.1:7890"},
		{"127.0.0.1", "http", "http://127.0.0.1:80"},
		{"127.0.0.1", "socks5", "socks5://127.0.0.1:1080"},
		{"socks5://10.0.0.2:1086", "http", "socks5://10.0.0.2:1086"},
		{"socks://10.0.0.2:1086", "http", "socks5://10.0.0.2:1086"},
		{"https://127.0.0.1:7890", "http", "http://127.0.0.1:7890"},
		{"http://proxy.lan:8080", "http", "http://proxy.lan:8080"},
		{"http://user:pass@proxy.lan:8080", "http", "http://user:pass@proxy.lan:8080"},
	}
	for _, c := range cases {
		raw := c.raw
		if !strings.Contains(raw, "://") {
			// 与探测库一致：没有协议前缀时按 //host 解析，避免被误判成 scheme。
			raw = "//" + raw
		}
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("解析 %q: %v", c.raw, err)
		}
		if got := normalize(u, c.fallback); got != c.want {
			t.Errorf("normalize(%q, %q) = %q，期望 %q", c.raw, c.fallback, got, c.want)
		}
	}
}

func TestNormalizeRejectsEmptyHost(t *testing.T) {
	if got := normalize(nil, "http"); got != "" {
		t.Errorf("nil URL 应返回空字符串，实际 %q", got)
	}
}

func TestEndpoint(t *testing.T) {
	cases := []struct {
		proxy string
		want  string
	}{
		{"http://127.0.0.1:7890", "127.0.0.1:7890"},
		{"socks5://proxy.lan:1086", "proxy.lan:1086"},
		{"http://proxy.lan", "proxy.lan:80"},
		{"socks5://proxy.lan", "proxy.lan:1080"},
	}
	for _, c := range cases {
		got, err := Endpoint(c.proxy)
		if err != nil {
			t.Fatalf("Endpoint(%q): %v", c.proxy, err)
		}
		if got != c.want {
			t.Errorf("Endpoint(%q) = %q，期望 %q", c.proxy, got, c.want)
		}
	}
	if _, err := Endpoint("http:///nohost"); err == nil {
		t.Error("缺少主机名时应返回错误")
	}
}

func TestReachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	defer ln.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	addr := ln.Addr().(*net.TCPAddr)
	if err := Reachable(ctx, "http://"+addr.String()); err != nil {
		t.Fatalf("本机监听端口应可达: %v", err)
	}

	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	closedAddr := closed.Addr().(*net.TCPAddr)
	_ = closed.Close()
	if err := Reachable(ctx, "http://"+closedAddr.String()); err == nil {
		t.Error("已关闭的端口应判定为不可达")
	}
}

func TestReportNotice(t *testing.T) {
	if got := (Report{}).Notice(); got != "" {
		t.Errorf("未探测到代理时不应提示，实际 %q", got)
	}
	adopted := Report{Detected: "http://127.0.0.1:7890", Adopted: true, Persisted: true}
	if got := adopted.Notice(); got != "已自动启用系统代理 http://127.0.0.1:7890（已写入配置）" {
		t.Errorf("启用提示 = %q", got)
	}
	failed := Report{Detected: "http://127.0.0.1:7890", Err: errStub("连接被拒绝")}
	if got := failed.Notice(); got == "" || !strings.Contains(got, "无法联通网络") {
		t.Errorf("失败提示 = %q，应包含「无法联通网络」", got)
	}
}

type errStub string

func (e errStub) Error() string { return string(e) }
