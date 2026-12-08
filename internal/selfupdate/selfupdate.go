package selfupdate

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

// Version 由构建时的 -ldflags "-X .../internal/selfupdate.Version=..." 注入。
var Version = "0.1.11"

const (
	Repo      = "fireinrain/asmroner"
	latestAPI = "https://api.github.com/repos/" + Repo + "/releases/latest"
)

type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

type Release struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []Asset   `json:"assets"`
}

// NewClient 返回用于访问 GitHub 的 HTTP 客户端，proxy 为空时遵循系统环境变量。
func NewClient(proxy string) (*http.Client, error) {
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

// Latest 查询 GitHub 上的最新发布。
func Latest(ctx context.Context, client *http.Client) (Release, error) {
	var release Release
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestAPI, nil)
	if err != nil {
		return release, fmt.Errorf("构造请求: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "asmroner/"+Version)
	resp, err := client.Do(req)
	if err != nil {
		return release, fmt.Errorf("查询最新版本: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return release, fmt.Errorf("查询最新版本: HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		return release, fmt.Errorf("解析版本信息: %w", err)
	}
	return release, nil
}

// Check 查询最新版本并判断是否高于当前版本。
func Check(ctx context.Context, client *http.Client) (Release, bool, error) {
	release, err := Latest(ctx, client)
	if err != nil {
		return release, false, err
	}
	latest := strings.TrimPrefix(release.TagName, "v")
	return release, Compare(Version, latest) < 0, nil
}

// Apply 下载并安装指定发布的对应平台二进制，返回被替换的可执行文件路径。
func Apply(ctx context.Context, client *http.Client, release Release) (string, error) {
	latest := strings.TrimPrefix(release.TagName, "v")
	name := AssetName(latest, runtime.GOOS, runtime.GOARCH)
	asset, ok := findAsset(release, name)
	if !ok {
		return "", fmt.Errorf("发布中未找到适配当前平台的包 %s", name)
	}
	data, err := downloadAsset(ctx, client, asset)
	if err != nil {
		return "", err
	}
	if sumAsset, ok := findAsset(release, "checksums.txt"); ok {
		if err := verifyChecksum(ctx, client, sumAsset, asset.Name, data); err != nil {
			return "", err
		}
	}
	binary, err := extractBinary(data, asset.Name)
	if err != nil {
		return "", err
	}
	exe, err := ExecutablePath()
	if err != nil {
		return "", err
	}
	if err := replaceBinary(exe, binary); err != nil {
		return "", err
	}
	return exe, nil
}

// ExecutablePath 返回当前二进制的真实路径（已解析软链）。
func ExecutablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("定位当前可执行文件: %w", err)
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("解析可执行文件路径: %w", err)
	}
	return exe, nil
}

// RemoveBinary 删除当前二进制，返回其路径。正在运行的文件在 Linux/macOS 上可直接删除。
func RemoveBinary() (string, error) {
	exe, err := ExecutablePath()
	if err != nil {
		return "", err
	}
	if err := os.Remove(exe); err != nil && !errors.Is(err, os.ErrNotExist) {
		return exe, fmt.Errorf("删除二进制失败（可能需要 sudo 或手动删除）: %w", err)
	}
	return exe, nil
}

// PurgeData 删除统一数据目录（配置、数据库、日志与缓存）。
func PurgeData() error {
	if err := os.RemoveAll(config.HomeDir()); err != nil {
		return fmt.Errorf("删除数据目录失败: %w", err)
	}
	return nil
}

func AssetName(ver, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("asmroner_%s_%s_%s%s", ver, goos, goarch, ext)
}

func findAsset(release Release, name string) (Asset, bool) {
	for _, asset := range release.Assets {
		if asset.Name == name {
			return asset, true
		}
	}
	return Asset{}, false
}

func Compare(a, b string) int {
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

func downloadAsset(ctx context.Context, client *http.Client, asset Asset) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("构造下载请求: %w", err)
	}
	req.Header.Set("User-Agent", "asmroner/"+Version)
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

func verifyChecksum(ctx context.Context, client *http.Client, sumAsset Asset, name string, data []byte) error {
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
		content, err := io.ReadAll(io.LimitReader(rc, 256<<20))
		_ = rc.Close()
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
