package api

import "testing"

func TestParseProxy(t *testing.T) {
	cases := []struct {
		in      string
		scheme  string
		host    string
		wantErr bool
	}{
		{"", "", "", false},
		{"http://127.0.0.1:7890", "http", "127.0.0.1:7890", false},
		{"https://proxy.example.com:8443", "https", "proxy.example.com:8443", false},
		{"socks5://127.0.0.1:1080", "socks5", "127.0.0.1:1080", false},
		{"socks5h://127.0.0.1:1080", "socks5h", "127.0.0.1:1080", false},
		{"127.0.0.1:7890", "http", "127.0.0.1:7890", false},
		{"ftp://127.0.0.1:21", "", "", true},
		{"http://", "", "", true},
	}
	for _, c := range cases {
		proxyURL, err := ParseProxy(c.in)
		if c.wantErr {
			if err == nil {
				t.Fatalf("ParseProxy(%q) 期望报错", c.in)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseProxy(%q) 出错: %v", c.in, err)
		}
		if c.in == "" {
			if proxyURL != nil {
				t.Fatalf("空代理应返回 nil")
			}
			continue
		}
		if proxyURL.Scheme != c.scheme {
			t.Fatalf("ParseProxy(%q) scheme = %q，期望 %q", c.in, proxyURL.Scheme, c.scheme)
		}
		if proxyURL.Host != c.host {
			t.Fatalf("ParseProxy(%q) host = %q，期望 %q", c.in, proxyURL.Host, c.host)
		}
	}
}

func TestNewClientRejectsBadProxy(t *testing.T) {
	if _, err := NewClient(Options{Proxy: "ftp://127.0.0.1:21"}); err == nil {
		t.Fatal("不支持的代理协议应返回错误")
	}
	if _, err := NewClient(Options{Proxy: "socks5://127.0.0.1:1080"}); err != nil {
		t.Fatalf("socks5 代理应可用: %v", err)
	}
}
