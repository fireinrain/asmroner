package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

const AppName = "asmroner"

const DefaultAccount = "guest"

type Config struct {
	Mirror      string  `toml:"mirror"`
	APIBase     string  `toml:"api_base"`
	Token       string  `toml:"token"`
	UserName    string  `toml:"user_name"`
	Volume      float64 `toml:"volume"`
	Speed       float64 `toml:"speed"`
	Theme       string  `toml:"theme"`
	Proxy       string  `toml:"proxy"`
	UserAgent   string  `toml:"user_agent"`
	Locale      string  `toml:"locale"`
	PageSize    int     `toml:"page_size"`
	DownloadDir string  `toml:"download_dir"`
	CacheMax    string  `toml:"cache_max_size"`
}

func Default() Config {
	return Config{
		Mirror:   "asmr-200",
		Volume:   0.8,
		Speed:    1.0,
		Theme:    "dark",
		Locale:   "zh-CN",
		PageSize: 24,
		CacheMax: DefaultCacheMax,
	}
}

const (
	DefaultCacheMax = "2GB"
	// CacheUnlimited 表示不限制缓存体积。
	CacheUnlimited = "0"
)

const defaultMirror = "asmr-200"

func MirrorNames() []string {
	return []string{"asmr-200", "asmr-one", "asmr-100", "asmr-300"}
}

func MirrorBase(name string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "asmr-200":
		return "https://api.asmr-200.com/api", true
	case "asmr-one":
		return "https://api.asmr.one/api", true
	case "asmr-100":
		return "https://api.asmr-100.com/api", true
	case "asmr-300":
		return "https://api.asmr-300.com/api", true
	}
	return "", false
}

func (c Config) BaseURL() string {
	if strings.TrimSpace(c.APIBase) != "" {
		return strings.TrimRight(strings.TrimSpace(c.APIBase), "/")
	}
	if base, ok := MirrorBase(c.Mirror); ok {
		return base
	}
	base, _ := MirrorBase(defaultMirror)
	return base
}

func (c Config) MirrorLabel() string {
	if strings.TrimSpace(c.APIBase) != "" {
		return c.APIBase
	}
	if base, ok := MirrorBase(c.Mirror); ok {
		return strings.TrimSuffix(strings.TrimPrefix(base, "https://"), "/api")
	}
	return c.Mirror
}

func (c Config) AccountName() string {
	name := strings.TrimSpace(c.UserName)
	if name == "" {
		return DefaultAccount
	}
	return name
}

func (c Config) IsGuest() bool {
	return strings.EqualFold(c.AccountName(), DefaultAccount)
}

func (c *Config) SetSession(name, token string) {
	c.UserName = strings.TrimSpace(name)
	c.Token = strings.TrimSpace(token)
}

func (c *Config) ClearSession() {
	c.UserName = ""
	c.Token = ""
}

// HomeDir 返回 asmroner 的统一数据目录，默认是 ~/.asmroner。
// 可通过环境变量 ASMRONER_HOME 覆盖（便于测试与便携部署）。
func HomeDir() string {
	if dir := strings.TrimSpace(os.Getenv("ASMRONER_HOME")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "." + string(os.PathSeparator) + "." + AppName
	}
	return filepath.Join(home, "."+AppName)
}

func ConfigDir() string { return HomeDir() }

func DataDir() string { return HomeDir() }

func StateDir() string { return HomeDir() }

func CacheDir() string { return filepath.Join(HomeDir(), "cache") }

func ConfigPath() string { return filepath.Join(ConfigDir(), "config.toml") }

// Exists 报告配置文件是否已经创建（用于判断是否首次运行）。
func Exists() bool {
	_, err := os.Stat(ConfigPath())
	return err == nil
}

func DBPath() string { return filepath.Join(DataDir(), "asmroner.db") }

func LogPath() string { return filepath.Join(StateDir(), "asmroner.log") }

func Load() (Config, error) {
	cfg := Default()
	path := ConfigPath()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("read config %s: %w", path, err)
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config %s: %w", path, err)
	}
	cfg.normalize()
	cfg.normalizeProxy()
	return cfg, nil
}

func (c *Config) normalize() {
	if c.Volume <= 0 || c.Volume > 1 {
		c.Volume = 0.8
	}
	if c.Speed < 0.5 || c.Speed > 2 {
		c.Speed = 1.0
	}
	if c.PageSize <= 0 || c.PageSize > 100 {
		c.PageSize = 24
	}
	if c.Locale == "" {
		c.Locale = "zh-CN"
	}
	if c.Theme == "" {
		c.Theme = "dark"
	}
	if c.CacheMax == "" {
		c.CacheMax = DefaultCacheMax
	}
	if _, ok := ParseSize(c.CacheMax); !ok {
		c.CacheMax = DefaultCacheMax
	}
}

// Validate 检查配置是否足以发起 API 请求，返回问题列表（为空表示通过）。
// 只做“最小可用性”校验：API 地址可解析、代理协议受支持。
func (c Config) Validate() []string {
	var problems []string
	base := strings.TrimSpace(c.BaseURL())
	if base == "" {
		problems = append(problems, "API 地址为空")
	} else if u, err := url.Parse(base); err != nil {
		problems = append(problems, "API 地址无法解析："+base)
	} else if u.Host == "" {
		problems = append(problems, "API 地址缺少主机名："+base)
	} else if u.Scheme != "http" && u.Scheme != "https" {
		problems = append(problems, "API 地址协议仅支持 http/https："+base)
	}
	if warning := c.ProxyWarning(); warning != "" {
		problems = append(problems, warning)
	}
	return problems
}

// ProxyProblem 返回代理地址的问题描述，空字符串表示可用。
func ProxyProblem(proxy string) string {
	proxy = strings.TrimSpace(proxy)
	if proxy == "" {
		return ""
	}
	raw := proxy
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "代理地址无效：" + proxy
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
		return ""
	}
	return "代理协议仅支持 http/https/socks5/socks5h：" + proxy
}

// normalizeProxy 只做空白清理：非法代理保留原值，运行时由 EffectiveProxy 暂时禁用。
// 这样用户的一次协议笔误不会把配置永久清空，修正后即可自动恢复。
func (c *Config) normalizeProxy() {
	c.Proxy = strings.TrimSpace(c.Proxy)
}

// EffectiveProxy 返回真正用于建连的代理地址：非法代理返回空值（暂时禁用），
// 但配置里的原始文本保持不变，避免用户输入丢失。
func (c Config) EffectiveProxy() string {
	if ProxyProblem(c.Proxy) != "" {
		return ""
	}
	return strings.TrimSpace(c.Proxy)
}

// ProxyWarning 返回被暂时禁用的非法代理提示，供启动日志与设置页展示。
func (c Config) ProxyWarning() string {
	if ProxyProblem(c.Proxy) == "" {
		return ""
	}
	return "代理配置无效，已暂时禁用：" + strings.TrimSpace(c.Proxy) + "（原值已保留，修正后自动恢复）"
}

// CacheMaxBytes 返回缓存体积上限（字节）。0 表示不限制。
func (c Config) CacheMaxBytes() int64 {
	n, ok := ParseSize(c.CacheMax)
	if !ok {
		n, _ = ParseSize(DefaultCacheMax)
	}
	return n
}

// ParseSize 解析 "512MB"、"1GB"、"2g"、"1024"（字节）等体积写法。
func ParseSize(raw string) (int64, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return 0, false
	}
	s = strings.ReplaceAll(s, " ", "")
	units := []struct {
		suffix string
		mul    float64
	}{
		{"tib", 1 << 40}, {"tb", 1 << 40}, {"t", 1 << 40},
		{"gib", 1 << 30}, {"gb", 1 << 30}, {"g", 1 << 30},
		{"mib", 1 << 20}, {"mb", 1 << 20}, {"m", 1 << 20},
		{"kib", 1 << 10}, {"kb", 1 << 10}, {"k", 1 << 10},
		{"b", 1},
	}
	mul := float64(1)
	num := s
	for _, unit := range units {
		if strings.HasSuffix(s, unit.suffix) {
			mul = unit.mul
			num = strings.TrimSuffix(s, unit.suffix)
			break
		}
	}
	if num == "" {
		return 0, false
	}
	value, err := strconv.ParseFloat(num, 64)
	if err != nil || value < 0 {
		return 0, false
	}
	return int64(value * mul), true
}

// FormatSize 把字节数格式化为便于阅读的写法。
func FormatSize(bytes int64) string {
	switch {
	case bytes <= 0:
		return "0 B"
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(bytes)/(1<<10))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

func (c Config) Save() error {
	dir := ConfigDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	var buf strings.Builder
	if err := toml.NewEncoder(&buf).Encode(c); err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := writePrivate(filepath.Join(dir, "config.toml"), []byte(buf.String())); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

func writePrivate(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func EnsureDirs() error {
	for _, dir := range []string{ConfigDir(), CacheDir()} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create dir %s: %w", dir, err)
		}
	}
	return nil
}
