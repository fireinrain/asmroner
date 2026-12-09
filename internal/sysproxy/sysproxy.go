package sysproxy

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	getproxied "github.com/rapid7/go-get-proxied/proxy"

	"github.com/fireinrain/asmroner/internal/api"
	"github.com/fireinrain/asmroner/internal/config"
)

const (
	dialTimeout   = 2 * time.Second
	probeTimeout  = 6 * time.Second
	resolveMillis = 2000
)

var detectMu sync.Mutex

// Detect 返回系统为 target 配置的代理地址，未配置时返回空字符串。
// 依次尝试 HTTPS / HTTP / SOCKS：系统的三套设置通常指向同一个代理程序，
// 优先取 HTTPS 是因为 API 请求基本都是 https。
func Detect(target string) string {
	detectMu.Lock()
	defer detectMu.Unlock()
	// 第三方库会把调试日志直接写到标准错误，TUI 运行期间会破坏画面，这里临时静音。
	prev := log.Writer()
	log.SetOutput(io.Discard)
	defer log.SetOutput(prev)

	provider := getproxied.NewProvider("")
	provider.SetTimeouts(resolveMillis, resolveMillis, resolveMillis*2, resolveMillis*2)
	if p := provider.GetHTTPSProxy(target); p != nil {
		return normalize(p.URL(), "http")
	}
	if p := provider.GetHTTPProxy(target); p != nil {
		return normalize(p.URL(), "http")
	}
	if p := provider.GetSOCKSProxy(target); p != nil {
		return normalize(p.URL(), "socks5")
	}
	return ""
}

// normalize 补齐系统代理缺省的部分。
// 探测库返回的 Scheme 是「请求所用协议」而不是代理自身协议：
// https 条目实际指向明文 HTTP 代理，socks 条目才是 SOCKS5，这里统一纠正。
func normalize(u *url.URL, fallbackScheme string) string {
	if u == nil {
		return ""
	}
	out := *u
	out.Path = ""
	out.Opaque = ""
	out.RawQuery = ""
	out.ForceQuery = false
	out.Fragment = ""
	if out.Host == "" {
		return ""
	}
	out.Scheme = proxyScheme(out.Scheme, fallbackScheme)
	if out.Port() == "" {
		out.Host = net.JoinHostPort(out.Hostname(), defaultPort(out.Scheme))
	}
	return out.String()
}

func proxyScheme(raw, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "socks", "socks4", "socks4a", "socks5", "socks5h":
		return "socks5"
	case "":
		if fallback == "socks5" {
			return "socks5"
		}
		return "http"
	default:
		// http / https 条目都表示「用于 http(s) 请求的代理」，代理本身走明文 HTTP。
		return "http"
	}
}

func defaultPort(scheme string) string {
	switch scheme {
	case "https":
		return "443"
	case "socks5", "socks5h":
		return "1080"
	default:
		return "80"
	}
}

// Endpoint 返回代理的 host:port，用于 TCP 可达性检查。
func Endpoint(proxy string) (string, error) {
	u, err := api.ParseProxy(proxy)
	if err != nil {
		return "", err
	}
	if u.Hostname() == "" {
		return "", fmt.Errorf("代理地址缺少主机名：%s", proxy)
	}
	if u.Port() != "" {
		return u.Host, nil
	}
	return net.JoinHostPort(u.Hostname(), defaultPort(strings.ToLower(u.Scheme))), nil
}

// Reachable 检查代理端口能否建立 TCP 连接。
// 代理不一定在本机（也可能是局域网内的另一台机器），因此只做一次短超时拨号。
func Reachable(ctx context.Context, proxy string) error {
	endpoint, err := Endpoint(proxy)
	if err != nil {
		return err
	}
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(dialCtx, "tcp", endpoint)
	if err != nil {
		return fmt.Errorf("代理端口 %s 无法连接：%w", endpoint, err)
	}
	_ = conn.Close()
	return nil
}

// Check 验证代理不只是端口开着，还能把请求真正带到 API。
func Check(ctx context.Context, proxyAddr, apiBase string) error {
	if err := Reachable(ctx, proxyAddr); err != nil {
		return err
	}
	client, err := api.NewClient(api.Options{
		BaseURL: apiBase,
		Proxy:   proxyAddr,
		Timeout: probeTimeout,
	})
	if err != nil {
		return err
	}
	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	if _, err := client.ProbeHealth(probeCtx); err != nil {
		return fmt.Errorf("经代理 %s 访问 API 失败：%w", proxyAddr, err)
	}
	return nil
}

// Report 描述一次系统代理自动探测的结果。
type Report struct {
	Detected  string // 探测到的系统代理；空字符串表示系统未配置代理
	Adopted   bool   // 是否已采用（内存配置已更新）
	Persisted bool   // 是否已写入配置文件
	SaveErr   error  // 写入配置文件失败的原因
	Err       error  // 探测到但不可用的原因
}

// Notice 返回适合展示给用户的一句话说明。
func (r Report) Notice() string {
	switch {
	case r.Detected == "":
		return ""
	case r.Adopted:
		text := "已自动启用系统代理 " + r.Detected
		switch {
		case r.Persisted:
			text += "（已写入配置）"
		case r.SaveErr != nil:
			text += "（配置写入失败：" + r.SaveErr.Error() + "）"
		}
		return text
	case r.Err != nil:
		return "检测到系统代理 " + r.Detected + "，但无法联通网络：" + r.Err.Error() + "；可在设置页手动填写代理地址"
	}
	return ""
}

// AutoDetect 在用户尚未配置代理时探测系统代理：联通则写入配置并启用，
// 不联通则保持配置不变，由调用方把原因提示给用户。
func AutoDetect(ctx context.Context, cfg *config.Config) Report {
	if cfg == nil || strings.TrimSpace(cfg.Proxy) != "" {
		return Report{}
	}
	detected := Detect(cfg.BaseURL())
	if detected == "" {
		return Report{}
	}
	report := Report{Detected: detected}
	if err := Check(ctx, detected, cfg.BaseURL()); err != nil {
		report.Err = err
		return report
	}
	cfg.Proxy = detected
	report.Adopted = true
	if err := cfg.Save(); err != nil {
		report.SaveErr = err
	} else {
		report.Persisted = true
	}
	return report
}
