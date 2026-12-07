package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

const (
	DefaultBaseURL = "https://api.asmr-200.com/api"

	maxJSONBodyBytes  = 16 << 20
	maxMediaBodyBytes = 8 << 20
)

type Options struct {
	BaseURL    string
	UserAgent  string
	Proxy      string
	Timeout    time.Duration
	MaxRetries int
}

type Client struct {
	http       *http.Client
	base       string
	media      string
	userAgent  string
	maxRetries int
	token      atomic.Value
}

func NewClient(opts Options) (*Client, error) {
	base := strings.TrimSpace(opts.BaseURL)
	if base == "" {
		base = DefaultBaseURL
	}
	base = strings.TrimRight(base, "/")
	if _, err := url.Parse(base); err != nil {
		return nil, fmt.Errorf("invalid api base url: %w", err)
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	proxyURL, err := ParseProxy(opts.Proxy)
	if err != nil {
		return nil, err
	}
	if proxyURL != nil {
		transport.Proxy = http.ProxyURL(proxyURL)
	}
	ua := strings.TrimSpace(opts.UserAgent)
	if ua == "" {
		ua = "asmroner/0.1 (+https://github.com/fireinrain/asmroner)"
	}
	retries := opts.MaxRetries
	if retries <= 0 {
		retries = 3
	}
	c := &Client{
		http:       &http.Client{Transport: transport, Timeout: timeout},
		base:       base,
		media:      strings.TrimSuffix(base, "/api"),
		userAgent:  ua,
		maxRetries: retries,
	}
	c.token.Store("")
	return c, nil
}

// ParseProxy 解析代理地址，支持 http / https / socks5 / socks5h。
// 缺少协议前缀时按 http 处理；空字符串表示不使用代理。
func ParseProxy(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	proxyURL, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid proxy %q: %w", raw, err)
	}
	switch strings.ToLower(proxyURL.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q (want http/https/socks5)", proxyURL.Scheme)
	}
	if proxyURL.Host == "" {
		return nil, fmt.Errorf("invalid proxy %q: missing host", raw)
	}
	return proxyURL, nil
}

func (c *Client) BaseURL() string { return c.base }

func (c *Client) MediaOrigin() string { return c.media }

func (c *Client) SetToken(token string) { c.token.Store(token) }

func (c *Client) Token() string {
	v, _ := c.token.Load().(string)
	return v
}

func (c *Client) HasToken() bool { return c.Token() != "" }

func (c *Client) HTTPClient() *http.Client { return c.http }

func (c *Client) UserAgent() string { return c.userAgent }

func (c *Client) APIURL(path string) string {
	return c.base + "/" + strings.TrimLeft(path, "/")
}

func (c *Client) Get(ctx context.Context, path string, params Params, out any, auth bool) error {
	u := c.APIURL(path)
	if q := params.Encode(); q != "" {
		u += "?" + q
	}
	_, err := c.request(ctx, http.MethodGet, u, nil, auth, out)
	return err
}

func (c *Client) GetAnonymous(ctx context.Context, path string, params Params, out any) error {
	return c.Get(ctx, path, params, out, false)
}

func (c *Client) Post(ctx context.Context, path string, body any, out any, auth bool) error {
	_, err := c.request(ctx, http.MethodPost, c.APIURL(path), body, auth, out)
	return err
}

func (c *Client) PostAnonymous(ctx context.Context, path string, body any, out any) error {
	return c.Post(ctx, path, body, out, false)
}

func (c *Client) Put(ctx context.Context, path string, params Params, body any, out any, auth bool) error {
	u := c.APIURL(path)
	if q := params.Encode(); q != "" {
		u += "?" + q
	}
	_, err := c.request(ctx, http.MethodPut, u, body, auth, out)
	return err
}

func (c *Client) Delete(ctx context.Context, path string, params Params, out any, auth bool) error {
	u := c.APIURL(path)
	if q := params.Encode(); q != "" {
		u += "?" + q
	}
	_, err := c.request(ctx, http.MethodDelete, u, nil, auth, out)
	return err
}

func (c *Client) GetText(ctx context.Context, path string) (string, error) {
	u := c.APIURL(path)
	resp, err := c.raw(ctx, http.MethodGet, u, nil, false)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := readLimited(resp.Body, maxMediaBodyBytes)
	if err != nil {
		return "", fmt.Errorf("read text response: %w", err)
	}
	return string(data), nil
}

func (c *Client) GetBytes(ctx context.Context, rawURL string) ([]byte, error) {
	resp, err := c.raw(ctx, http.MethodGet, rawURL, nil, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := readLimited(resp.Body, maxMediaBodyBytes)
	if err != nil {
		return nil, fmt.Errorf("read binary response: %w", err)
	}
	return data, nil
}

// ProbeHealth 以单次请求探测 API 是否可达，不做重试。
// 启动前的连通性检查使用它，避免在网络不通时反复重试拖长等待时间。
func (c *Client) ProbeHealth(ctx context.Context) (Health, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.APIURL("health"), nil)
	if err != nil {
		return Health{}, err
	}
	req.Header.Set("Accept", "text/plain")
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return Health{}, err
	}
	defer resp.Body.Close()
	data, err := readLimited(resp.Body, maxMediaBodyBytes)
	if err != nil {
		return Health{}, fmt.Errorf("read health response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Health{}, &APIError{Status: resp.StatusCode, Body: string(data), Method: http.MethodGet, URL: req.URL.String()}
	}
	return Health{Status: strings.TrimSpace(string(data))}, nil
}

func (c *Client) request(ctx context.Context, method, rawURL string, body any, auth bool, out any) (*http.Response, error) {
	resp, err := c.raw(ctx, method, rawURL, body, auth)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := readLimited(resp.Body, maxJSONBodyBytes)
	if err != nil {
		return resp, fmt.Errorf("read response: %w", err)
	}
	if out == nil {
		return resp, nil
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return resp, nil
	}
	if err := json.Unmarshal(trimmed, out); err != nil {
		return resp, fmt.Errorf("decode response: %w", err)
	}
	return resp, nil
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response body exceeds %d bytes", limit)
	}
	return data, nil
}

func (c *Client) raw(ctx context.Context, method, rawURL string, body any, auth bool) (*http.Response, error) {
	var payload []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
		payload = encoded
	}
	var lastErr error
	for attempt := 0; attempt < c.maxRetries; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(attempt) * 400 * time.Millisecond
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		}
		var reader io.Reader
		if payload != nil {
			reader = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.userAgent)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if auth && c.HasToken() {
			req.Header.Set("Authorization", "Bearer "+c.Token())
		}
		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return resp, nil
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		apiErr := &APIError{Status: resp.StatusCode, Body: string(data), Method: method, URL: rawURL}
		if apiErr.Retryable() {
			lastErr = apiErr
			continue
		}
		return nil, apiErr
	}
	if lastErr == nil {
		lastErr = errors.New("request failed")
	}
	return nil, lastErr
}
