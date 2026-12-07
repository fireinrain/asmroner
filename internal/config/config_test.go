package config

import (
	"os"
	"strings"
	"testing"
)

func TestAccountDefaultsToGuest(t *testing.T) {
	cfg := Default()
	if got := cfg.AccountName(); got != DefaultAccount {
		t.Fatalf("AccountName() = %q，期望 %q", got, DefaultAccount)
	}
	if !cfg.IsGuest() {
		t.Fatal("空用户名应视为访客模式")
	}

	cfg.UserName = "alice"
	if got := cfg.AccountName(); got != "alice" {
		t.Fatalf("AccountName() = %q，期望 alice", got)
	}
	if cfg.IsGuest() {
		t.Fatal("自定义用户名不应视为访客")
	}

	cfg.UserName = " GUEST "
	if !cfg.IsGuest() {
		t.Fatal("guest 应大小写与空白不敏感地识别为访客")
	}
}

func TestSessionPersistence(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ASMRONER_HOME", dir)

	cfg := Default()
	cfg.SetSession("alice", "token-1")
	if cfg.UserName != "alice" || cfg.Token != "token-1" {
		t.Fatalf("SetSession 后 user=%q token=%q", cfg.UserName, cfg.Token)
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save() 失败：%v", err)
	}
	reloaded, err := Load()
	if err != nil {
		t.Fatalf("Load() 失败：%v", err)
	}
	if reloaded.UserName != "alice" || reloaded.Token != "token-1" {
		t.Fatalf("重载后 user=%q token=%q", reloaded.UserName, reloaded.Token)
	}

	reloaded.ClearSession()
	if reloaded.UserName != "" || reloaded.Token != "" {
		t.Fatalf("ClearSession 后 user=%q token=%q", reloaded.UserName, reloaded.Token)
	}
	if !reloaded.IsGuest() {
		t.Fatal("清除会话后应回到访客模式")
	}
}

func TestConfigNeverStoresPassword(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ASMRONER_HOME", dir)

	cfg := Default()
	cfg.SetSession("alice", "token-1")
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save() 失败：%v", err)
	}
	data, err := os.ReadFile(ConfigPath())
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	text := strings.ToLower(string(data))
	if strings.Contains(text, "password") {
		t.Fatalf("配置文件不应包含密码字段：%s", text)
	}
}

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

func TestValidate(t *testing.T) {
	if problems := Default().Validate(); len(problems) != 0 {
		t.Fatalf("默认配置应通过校验，实际：%v", problems)
	}

	badProxy := Default()
	badProxy.Proxy = "ftp://127.0.0.1:21"
	if problems := badProxy.Validate(); len(problems) == 0 {
		t.Fatal("ftp 代理应被拒绝")
	}

	okProxy := Default()
	okProxy.Proxy = "socks5://127.0.0.1:7890"
	if problems := okProxy.Validate(); len(problems) != 0 {
		t.Fatalf("socks5 代理应通过校验，实际：%v", problems)
	}

	badBase := Default()
	badBase.APIBase = "://missing-host"
	if problems := badBase.Validate(); len(problems) == 0 {
		t.Fatal("非法 API 地址应被拒绝")
	}
}

func TestExists(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ASMRONER_HOME", dir)
	if Exists() {
		t.Fatal("空目录下不应存在配置文件")
	}
	if err := Default().Save(); err != nil {
		t.Fatalf("Save() 失败：%v", err)
	}
	if !Exists() {
		t.Fatal("保存后应检测到配置文件")
	}
}

func TestLoadKeepsInvalidProxyButDisables(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ASMRONER_HOME", dir)
	if err := os.MkdirAll(ConfigDir(), 0o755); err != nil {
		t.Fatalf("创建目录失败：%v", err)
	}
	if err := os.WriteFile(ConfigPath(), []byte("proxy = \"ftp://127.0.0.1:21\"\n"), 0o600); err != nil {
		t.Fatalf("写入配置失败：%v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() 失败：%v", err)
	}
	if cfg.Proxy != "ftp://127.0.0.1:21" {
		t.Fatalf("Proxy = %q，期望原值被保留", cfg.Proxy)
	}
	if cfg.EffectiveProxy() != "" {
		t.Fatalf("EffectiveProxy() = %q，期望非法代理被暂时禁用", cfg.EffectiveProxy())
	}
	problems := strings.Join(cfg.Validate(), "；")
	if !strings.Contains(problems, "已暂时禁用") {
		t.Fatalf("Validate() = %q，期望提示代理已暂时禁用", problems)
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save() 失败：%v", err)
	}
	reloaded, err := Load()
	if err != nil {
		t.Fatalf("二次 Load() 失败：%v", err)
	}
	if reloaded.Proxy != "ftp://127.0.0.1:21" {
		t.Fatalf("重载后 Proxy = %q，期望原值仍被保留", reloaded.Proxy)
	}
	if reloaded.EffectiveProxy() != "" {
		t.Fatalf("重载后 EffectiveProxy() = %q，期望仍被禁用", reloaded.EffectiveProxy())
	}
}
