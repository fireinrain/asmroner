package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/fireinrain/asmroner/internal/api"
	"github.com/fireinrain/asmroner/internal/config"
)

const (
	repoSlug    = "fireinrain/asmroner"
	latestAPI   = "https://api.github.com/repos/" + repoSlug + "/releases/latest"
	downloadURL = "https://github.com/" + repoSlug + "/releases/download"
)

type releaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

type releaseInfo struct {
	TagName     string         `json:"tag_name"`
	Name        string         `json:"name"`
	PublishedAt time.Time      `json:"published_at"`
	Body        string         `json:"body"`
	Assets      []releaseAsset `json:"assets"`
}

func printVersion() {
	fmt.Printf("asmroner %s\n", version)
	fmt.Printf("构建: %s %s/%s · %s\n", runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.Compiler)
	fmt.Printf("仓库: https://github.com/%s\n", repoSlug)
}

func printUsage() {
	fmt.Printf(`asmroner %s — asmr.one 命令行浏览播放器

用法:
  asmroner [选项]              启动 TUI
  asmroner version             查看版本
  asmroner update [--check]    升级到最新版本（--force 强制重装）
  asmroner uninstall [--all] [--yes]
                               卸载：默认只删除二进制、保留配置与数据，
                               --all 连同 %s 一并删除
  asmroner help                显示本帮助

常用选项:
  --mirror <名称|地址>  镜像：%s
  --theme <dark|light>  界面主题
  --no-cover            关闭封面
  --cache-dir <目录>    覆盖音频缓存目录
  --no-tui              仅输出配置与连通性
  --version             显示版本号

数据目录: %s
`, version, config.HomeDir(), strings.Join(config.MirrorNames(), " / "), config.HomeDir())
}

func newHTTPClient(proxy string) (*http.Client, error) {
	proxyURL, err := api.ParseProxy(proxy)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:          8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	if proxyURL != nil {
		transport.Proxy = http.ProxyURL(proxyURL)
	}
	return &http.Client{Transport: transport, Timeout: 10 * time.Minute}, nil
}

func fetchLatestRelease(ctx context.Context, client *http.Client) (releaseInfo, error) {
	var info releaseInfo
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestAPI, nil)
	if err != nil {
		return info, fmt.Errorf("构造请求: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "asmroner/"+version)
	resp, err := client.Do(req)
	if err != nil {
		return info, fmt.Errorf("查询最新版本: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return info, fmt.Errorf("查询最新版本: HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info); err != nil {
		return info, fmt.Errorf("解析版本信息: %w", err)
	}
	return info, nil
}

func assetName(ver, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("asmroner_%s_%s_%s%s", ver, goos, goarch, ext)
}

func findAsset(info releaseInfo, name string) (releaseAsset, bool) {
	for _, asset := range info.Assets {
		if asset.Name == name {
			return asset, true
		}
	}
	return releaseAsset{}, false
}

func compareVersions(a, b string) int {
	norm := func(v string) []int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if idx := strings.IndexAny(v, "-+"); idx >= 0 {
			v = v[:idx]
		}
		parts := strings.Split(v, ".")
		nums := make([]int, len(parts))
		for i, part := range parts {
			n, _ := strconv.Atoi(part)
			nums[i] = n
		}
		return nums
	}
	av, bv := norm(a), norm(b)
	for i := 0; i < len(av) || i < len(bv); i++ {
		var x, y int
		if i < len(av) {
			x = av[i]
		}
		if i < len(bv) {
			y = bv[i]
		}
		if x != y {
			if x > y {
				return 1
			}
			return -1
		}
	}
	return 0
}

func runUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	checkOnly := fs.Bool("check", false, "仅检查是否有新版本")
	force := fs.Bool("force", false, "即使已是新版也重新安装")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("读取配置: %w", err)
	}
	client, err := newHTTPClient(cfg.Proxy)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	info, err := fetchLatestRelease(ctx, client)
	if err != nil {
		return err
	}
	latest := strings.TrimPrefix(info.TagName, "v")
	fmt.Printf("当前版本 %s，最新版本 %s\n", version, latest)
	if !*force && compareVersions(version, latest) >= 0 {
		fmt.Println("已是最新版本")
		return nil
	}
	if *checkOnly {
		fmt.Printf("可升级到 %s：%s\n", latest, info.TagName)
		return nil
	}

	name := assetName(latest, runtime.GOOS, runtime.GOARCH)
	asset, ok := findAsset(info, name)
	if !ok {
		return fmt.Errorf("发布中未找到适配当前平台的包 %s", name)
	}
	fmt.Printf("下载 %s（%s）…\n", asset.Name, config.FormatSize(asset.Size))
	data, err := downloadAsset(ctx, client, asset)
	if err != nil {
		return err
	}
	if sumAsset, ok := findAsset(info, "checksums.txt"); ok {
		if err := verifyChecksum(ctx, client, sumAsset, asset.Name, data); err != nil {
			return err
		}
		fmt.Println("校验和验证通过")
	}

	binary, err := extractBinary(data, asset.Name)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("定位当前可执行文件: %w", err)
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return fmt.Errorf("解析可执行文件路径: %w", err)
	}
	if err := replaceBinary(exe, binary); err != nil {
		return err
	}
	fmt.Printf("已升级到 %s：%s\n", latest, exe)
	return nil
}

func downloadAsset(ctx context.Context, client *http.Client, asset releaseAsset) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("构造下载请求: %w", err)
	}
	req.Header.Set("User-Agent", "asmroner/"+version)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载 %s: %w", asset.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载 %s: HTTP %d", asset.Name, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return nil, fmt.Errorf("读取 %s: %w", asset.Name, err)
	}
	return data, nil
}

func verifyChecksum(ctx context.Context, client *http.Client, sumAsset releaseAsset, name string, data []byte) error {
	body, err := downloadAsset(ctx, client, sumAsset)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	want := ""
	scanner := bufio.NewScanner(strings.NewReader(string(body)))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == name {
			want = strings.ToLower(fields[0])
			break
		}
	}
	if want == "" {
		return fmt.Errorf("校验和文件中缺少 %s", name)
	}
	if got := hex.EncodeToString(sum[:]); got != want {
		return fmt.Errorf("校验和不匹配：期望 %s，实际 %s", want, got)
	}
	return nil
}

func extractBinary(data []byte, name string) ([]byte, error) {
	if strings.HasSuffix(name, ".zip") {
		return extractZip(data)
	}
	return extractTarGz(data)
}

func extractTarGz(data []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("解压归档: %w", err)
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("读取归档: %w", err)
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		if isBinaryName(filepath.Base(header.Name)) {
			content, err := io.ReadAll(io.LimitReader(reader, 256<<20))
			if err != nil {
				return nil, fmt.Errorf("读取二进制: %w", err)
			}
			return content, nil
		}
	}
	return nil, fmt.Errorf("归档中未找到可执行文件")
}

func extractZip(data []byte) ([]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("解压归档: %w", err)
	}
	for _, file := range reader.File {
		if !isBinaryName(filepath.Base(file.Name)) {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			return nil, fmt.Errorf("读取压缩包条目: %w", err)
		}
		defer rc.Close()
		content, err := io.ReadAll(io.LimitReader(rc, 256<<20))
		if err != nil {
			return nil, fmt.Errorf("读取二进制: %w", err)
		}
		return content, nil
	}
	return nil, fmt.Errorf("压缩包中未找到可执行文件")
}

func isBinaryName(base string) bool {
	return base == "asmroner" || base == "asmroner.exe"
}

func replaceBinary(dest string, data []byte) error {
	dir := filepath.Dir(dest)
	tmp := filepath.Join(dir, ".asmroner.new")
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return fmt.Errorf("写入新版本: %w", err)
	}
	backup := dest + ".old"
	_ = os.Remove(backup)
	if err := os.Rename(dest, backup); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("替换二进制（可能需要 sudo）: %w", err)
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Rename(backup, dest)
		return fmt.Errorf("安装新版本: %w", err)
	}
	_ = os.Remove(backup)
	return nil
}

func runUninstall(args []string) error {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	purge := fs.Bool("all", false, "同时删除配置、数据库与缓存目录")
	fs.BoolVar(purge, "purge", false, "同 --all")
	keepData := fs.Bool("keep-data", false, "仅卸载二进制，保留配置与数据（默认行为）")
	yes := fs.Bool("yes", false, "跳过确认")
	fs.BoolVar(yes, "y", false, "跳过确认（简写）")
	if err := fs.Parse(args); err != nil {
		return err
	}

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("定位当前可执行文件: %w", err)
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return fmt.Errorf("解析可执行文件路径: %w", err)
	}
	home := config.HomeDir()

	fmt.Println("将执行卸载：")
	fmt.Println("  二进制:", exe)
	if *purge && !*keepData {
		fmt.Println("  数据目录:", home, "（将一并删除）")
	} else {
		fmt.Println("  数据目录: 保留（如需彻底删除请加 --all）")
	}
	if !*yes {
		fmt.Print("确认继续？输入 yes 回车：")
		reader := bufio.NewReader(os.Stdin)
		line, _ := reader.ReadString('\n')
		if strings.ToLower(strings.TrimSpace(line)) != "yes" {
			fmt.Println("已取消卸载")
			return nil
		}
	}

	if err := os.Remove(exe); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("删除二进制失败（可能需要 sudo）: %w", err)
	}
	fmt.Println("已删除二进制:", exe)
	if *purge && !*keepData {
		if err := os.RemoveAll(home); err != nil {
			return fmt.Errorf("删除数据目录失败: %w", err)
		}
		fmt.Println("已删除数据目录:", home)
	}
	fmt.Println("卸载完成")
	return nil
}
