package config

import (
	"testing"
)

func TestParseSize(t *testing.T) {
	cases := []struct {
		in   string
		want int64
		ok   bool
	}{
		{"1GB", 1 << 30, true},
		{"2gb", 2 << 30, true},
		{"1g", 1 << 30, true},
		{"512MB", 512 << 20, true},
		{"100m", 100 << 20, true},
		{"64KB", 64 << 10, true},
		{"1024", 1024, true},
		{"0", 0, true},
		{"1.5GB", int64(1.5 * (1 << 30)), true},
		{"", 0, false},
		{"abc", 0, false},
		{"-1GB", 0, false},
	}
	for _, c := range cases {
		got, ok := ParseSize(c.in)
		if ok != c.ok {
			t.Fatalf("ParseSize(%q) ok = %v，期望 %v", c.in, ok, c.ok)
		}
		if ok && got != c.want {
			t.Fatalf("ParseSize(%q) = %d，期望 %d", c.in, got, c.want)
		}
	}
}

func TestFormatSize(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{2 << 10, "2.0 KB"},
		{5 << 20, "5.0 MB"},
		{2 << 30, "2.0 GB"},
	}
	for _, c := range cases {
		if got := FormatSize(c.in); got != c.want {
			t.Fatalf("FormatSize(%d) = %q，期望 %q", c.in, got, c.want)
		}
	}
}

func TestHomeDirOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ASMRONER_HOME", dir)
	if got := HomeDir(); got != dir {
		t.Fatalf("HomeDir() = %q，期望 %q", got, dir)
	}
	if got := DBPath(); got != dir+"/asmroner.db" {
		t.Fatalf("DBPath() = %q", got)
	}
	if got := CacheDir(); got != dir+"/cache" {
		t.Fatalf("CacheDir() = %q", got)
	}
}

func TestConfigNormalizeCacheMax(t *testing.T) {
	cfg := Config{CacheMax: "bad"}
	cfg.normalize()
	if cfg.CacheMax != DefaultCacheMax {
		t.Fatalf("CacheMax = %q，期望回落到默认值", cfg.CacheMax)
	}
	if got := cfg.CacheMaxBytes(); got != 2<<30 {
		t.Fatalf("CacheMaxBytes() = %d", got)
	}
}
