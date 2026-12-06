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
	"github.com/fireinrain/asmroner/internal/store"
	"github.com/fireinrain/asmroner/internal/ui"
)

var version = "0.1.0"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "asmroner:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version", "ver":
			printVersion()
			return nil
		case "help", "-h", "--help":
			printUsage()
			return nil
		case "update", "upgrade":
			return runUpdate(os.Args[2:])
		case "uninstall":
			return runUninstall(os.Args[2:])
		}
	}

	var (
		flagMirror  string
		flagTheme   string
		flagNoCover bool
		flagVersion bool
		flagCache   string
		flagNoTUI   bool
	)
	flag.StringVar(&flagMirror, "mirror", "", "镜像站点："+strings.Join(config.MirrorNames(), " / ")+" 或完整 API 地址")
	flag.StringVar(&flagTheme, "theme", "", "界面主题：dark / light")
	flag.BoolVar(&flagNoCover, "no-cover", false, "关闭封面显示")
	flag.BoolVar(&flagVersion, "version", false, "显示版本号")
	flag.StringVar(&flagCache, "cache-dir", "", "音频缓存目录")
	flag.BoolVar(&flagNoTUI, "no-tui", false, "不启动 TUI，仅输出配置与运行状态")
	flag.Parse()

	if flagVersion {
		printVersion()
		return nil
	}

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
	logger.Info("starting", "version", version, "mirror", cfg.BaseURL())

	if flagMirror != "" {
		if _, ok := config.MirrorBase(flagMirror); ok {
			cfg.Mirror = flagMirror
			cfg.APIBase = ""
		} else {
			cfg.APIBase = flagMirror
		}
	}
	if flagTheme != "" {
		cfg.Theme = flagTheme
	}

	client, err := api.NewClient(api.Options{
		BaseURL:   cfg.BaseURL(),
		UserAgent: cfg.UserAgent,
		Proxy:     cfg.Proxy,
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
		printStatus(cfg, client, p, cacheDir, logger)
		return nil
	}

	p.SetContext(ctx)

	model := ui.New(cfg, client, st, p)
	if flagNoCover {
		model.SetCoverEnabled(false)
	}

	program := tea.NewProgram(model, tea.WithAltScreen(), tea.WithContext(ctx))
	if _, err := program.Run(); err != nil {
		p.Stop()
		return fmt.Errorf("运行 TUI: %w", err)
	}
	logger.Info("shutdown")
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

func printStatus(cfg config.Config, client *api.Client, p *player.Player, cacheDir string, logger interface {
	Warn(msg string, args ...any)
}) {
	fmt.Println("asmroner", version)
	fmt.Println("镜像站点:", cfg.MirrorLabel())
	fmt.Println("API 地址:", cfg.BaseURL())
	fmt.Println("数据目录:", config.HomeDir())
	fmt.Println("配置文件:", config.ConfigPath())
	fmt.Println("数据库:", config.DBPath())
	fmt.Println("缓存目录:", cacheDir)
	fmt.Println("缓存上限:", cacheLimitLabel(cfg))
	fmt.Println("代理:", proxyLabel(cfg.Proxy))
	fmt.Println("主题:", cfg.Theme)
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
