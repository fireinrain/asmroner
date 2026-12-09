package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fireinrain/asmroner/internal/api"
	"github.com/fireinrain/asmroner/internal/config"
	"github.com/fireinrain/asmroner/internal/logx"
	"github.com/fireinrain/asmroner/internal/player"
	"github.com/fireinrain/asmroner/internal/selfupdate"
	"github.com/fireinrain/asmroner/internal/store"
	"github.com/fireinrain/asmroner/internal/sysproxy"
	"github.com/fireinrain/asmroner/internal/ui"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "asmroner:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		flagMirror  string
		flagTheme   string
		flagNoCover bool
		flagCache   string
		flagNoTUI   bool
	)
	flag.StringVar(&flagMirror, "mirror", "", "镜像站点："+strings.Join(config.MirrorNames(), " / ")+" 或完整 API 地址")
	flag.StringVar(&flagTheme, "theme", "", "界面主题："+strings.Join(ui.ThemeNames(), " / "))
	flag.BoolVar(&flagNoCover, "no-cover", false, "关闭封面显示")
	flag.StringVar(&flagCache, "cache-dir", "", "音频缓存目录")
	flag.BoolVar(&flagNoTUI, "no-tui", false, "不启动 TUI，仅输出配置与运行状态")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "用法: asmroner [选项]")
		fmt.Fprintln(os.Stderr, "启动后使用 :help 查看版本、更新与卸载等内置命令。")
		flag.PrintDefaults()
	}
	flag.Parse()

	if err := config.EnsureDirs(); err != nil {
		return fmt.Errorf("准备目录: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("读取配置: %w", err)
	}

	logger, closer, logErr := logx.New(config.LogPath())
	if logErr != nil {
		fmt.Fprintln(os.Stderr, "日志不可用，将以默认配置运行:", logErr)
		logger = logx.Discard()
	} else {
		defer func() { _ = closer.Close() }()
	}
	logger.Info("starting", "version", selfupdate.Version, "mirror", cfg.BaseURL())

	if flagMirror != "" {
		if _, ok := config.MirrorBase(flagMirror); ok {
			cfg.Mirror = flagMirror
			cfg.APIBase = ""
		} else {
			cfg.APIBase = flagMirror
		}
	}
	if flagTheme != "" {
		if !ui.IsValidTheme(flagTheme) {
			return fmt.Errorf("未知主题 %q，可选：%s", flagTheme, strings.Join(ui.ThemeNames(), " / "))
		}
		cfg.Theme = strings.ToLower(flagTheme)
	}

	configProblems := cfg.Validate()
	firstRun := !config.Exists()
	if warning := cfg.ProxyWarning(); warning != "" {
		logger.Warn("config", "proxy", warning)
	}

	// 未配置代理时自动探测系统代理：联通则写入配置并启用，否则保留直连并提示原因。
	proxyReport := sysproxy.AutoDetect(ctx, &cfg)
	switch {
	case proxyReport.Adopted:
		logger.Info("system proxy adopted", "proxy", proxyReport.Detected, "persisted", proxyReport.Persisted)
	case proxyReport.Err != nil:
		logger.Warn("system proxy unusable", "proxy", proxyReport.Detected, "err", proxyReport.Err)
	}

	client, err := api.NewClient(api.Options{
		BaseURL:   cfg.BaseURL(),
		UserAgent: cfg.UserAgent,
		Proxy:     cfg.EffectiveProxy(),
	})
	if err != nil {
		return fmt.Errorf("初始化 API 客户端: %w", err)
	}
	if cfg.Token != "" {
		client.SetToken(cfg.Token)
	}

	st, err := store.Open(ctx, config.DBPath())
	if err != nil {
		return fmt.Errorf("打开本地数据库: %w", err)
	}
	defer func() {
		if closeErr := st.Close(); closeErr != nil {
			logger.Warn("close store failed", "err", closeErr)
		}
	}()

	cacheDir := flagCache
	if cacheDir == "" {
		cacheDir = config.CacheDir()
	}
	p := player.New(client, cacheDir)
	p.SetVolume(cfg.Volume)
	p.SetCacheLimit(cfg.CacheMaxBytes())
	if err := p.SetSpeed(cfg.Speed); err != nil {
		logger.Warn("set speed failed", "err", err)
	}

	if flagNoTUI {
		printStatus(cfg, client, p, cacheDir, logger, configProblems, proxyReport)
		return nil
	}

	p.SetContext(ctx)

	model := ui.New(cfg, client, st, p)
	if flagNoCover {
		model.SetCoverEnabled(false)
	}
	model.SetConfigProblems(configProblems)
	model.SetSetupRequired(firstRun || len(configProblems) > 0)
	model.SetSysProxy(proxyReport.Detected)
	if notice := proxyReport.Notice(); notice != "" {
		if proxyReport.Adopted {
			model.SetStartupNotice(notice)
		} else {
			model.SetProxyNotice(notice)
		}
	}

	program := tea.NewProgram(model, tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithContext(ctx))
	if _, err := program.Run(); err != nil {
		p.Stop()
		return fmt.Errorf("运行 TUI: %w", err)
	}
	logger.Info("shutdown")
	model.PersistConfig()
	if err := st.Checkpoint(context.Background()); err != nil {
		logger.Warn("checkpoint store failed", "err", err)
	}
	p.Stop()
	return nil
}

func cacheLimitLabel(cfg config.Config) string {
	bytes := cfg.CacheMaxBytes()
	if bytes <= 0 {
		return "不限制"
	}
	return config.FormatSize(bytes)
}

func proxyLabel(proxy string) string {
	if strings.TrimSpace(proxy) == "" {
		return "未设置（遵循系统环境变量）"
	}
	return proxy
}

func sysProxyLabel(report sysproxy.Report) string {
	switch {
	case report.Detected == "":
		return "未检测到"
	case report.Adopted:
		return report.Detected + "（已启用）"
	case report.Err != nil:
		return report.Detected + "（不可用：" + report.Err.Error() + "）"
	default:
		return report.Detected
	}
}

func printStatus(cfg config.Config, client *api.Client, p *player.Player, cacheDir string, logger interface {
	Warn(msg string, args ...any)
}, configProblems []string, proxyReport sysproxy.Report) {
	fmt.Println("asmroner", selfupdate.Version)
	fmt.Println("镜像站点:", cfg.MirrorLabel())
	fmt.Println("API 地址:", cfg.BaseURL())
	fmt.Println("数据目录:", config.HomeDir())
	fmt.Println("配置文件:", config.ConfigPath())
	fmt.Println("数据库:", config.DBPath())
	fmt.Println("缓存目录:", cacheDir)
	fmt.Println("缓存上限:", cacheLimitLabel(cfg))
	fmt.Println("代理:", proxyLabel(cfg.Proxy))
	fmt.Println("系统代理:", sysProxyLabel(proxyReport))
	fmt.Println("主题:", cfg.Theme)
	if len(configProblems) > 0 {
		fmt.Println("配置问题:", strings.Join(configProblems, "；"))
	} else {
		fmt.Println("配置检查: 通过")
	}
	fmt.Printf("音量: %.0f%%  倍速: %.1fx\n", p.Volume()*100, p.Speed())
	if client.HasToken() {
		fmt.Println("登录状态: 已登录")
	} else {
		fmt.Println("登录状态: 未登录")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	health, err := client.Health(ctx)
	switch {
	case err != nil && errors.Is(err, context.DeadlineExceeded):
		fmt.Println("连通性: 超时")
		logger.Warn("health check timeout")
	case err != nil:
		fmt.Println("连通性: 不可用 -", err)
		logger.Warn("health check failed", "err", err)
	case strings.TrimSpace(health.Status) == "":
		fmt.Println("连通性: 正常")
	default:
		fmt.Println("连通性:", health.Status)
	}
}
