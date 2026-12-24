package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

type warpFeed struct {
	URL     string  `json:"url"`
	Content string  `json:"content,omitempty"`
	Updated float64 `json:"updated,omitempty"`
	Error   string  `json:"error,omitempty"`
}
type warpFeedSettings struct {
	Interval    int        `json:"interval_hours"`
	LastAttempt float64    `json:"last_attempt,omitempty"`
	Feeds       []warpFeed `json:"feeds"`
}

func (a *App) warpFeedPath(source string) string {
	name := "warp-candidate-feeds.json"
	if source == "bestcf" {
		name = "warp-bestcf-feed.json"
	}
	return filepath.Join(a.base, name)
}

func (a *App) readWarpFeeds(source string) warpFeedSettings {
	settings := warpFeedSettings{Feeds: []warpFeed{}}
	if source == "bestcf" {
		settings.Feeds = []warpFeed{{URL: bestCFWarpList}, {URL: bestCFWarpAlt}}
	}
	var stored warpFeedSettings
	if readJSON(a.warpFeedPath(source), &stored) == nil {
		return stored
	}
	return settings
}

func (a *App) warpFeedView(source string) warpFeedSettings {
	settings := a.readWarpFeeds(source)
	for i := range settings.Feeds {
		settings.Feeds[i].Content = ""
	}
	return settings
}

var reservedWarpFeedNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("224.0.0.0/3"),
}

func publicWarpFeedIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, prefix := range reservedWarpFeedNetworks {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func warpFeedURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 1024 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") {
		return "", errors.New("请输入公开的 HTTPS 清单 URL（443，无账号或片段）")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", errors.New("清单 URL 的查询参数格式无效")
	}
	for key := range query {
		switch strings.ToLower(key) {
		case "password", "passwd", "token", "access_token", "auth_token", "authorization", "cookie", "api_key", "apikey", "secret", "signature", "sig", "key", "private_key", "x-amz-signature", "x-goog-signature":
			return "", errors.New("请使用无需凭据的公开清单 URL")
		}
	}
	return u.String(), nil
}

// A safe stage error can be shown without exposing the URL or raw transport error.
type warpFeedDownloadError string

func (e warpFeedDownloadError) Error() string { return string(e) }

func downloadWarpFeed(ctx context.Context, rawURL string) (string, error) {
	return downloadPublicFeed(ctx, rawURL, 64)
}

func downloadPublicFeed(ctx context.Context, rawURL string, limitKiB int64) (string, error) {
	return downloadPublicFeedWithTimeout(ctx, rawURL, limitKiB, 8*time.Second, false)
}

func downloadPublicFeedWithTimeout(ctx context.Context, rawURL string, limitKiB int64, timeout time.Duration, redirects bool) (string, error) {
	address, err := warpFeedURL(rawURL)
	if err != nil {
		return "", err
	}
	client := publicFeedHTTPClient(timeout, redirects)
	defer client.CloseIdleConnections()
	return readPublicFeed(ctx, address, limitKiB, client)
}

func publicFeedHTTPClient(timeout time.Duration, redirects bool) *http.Client {
	// A feed is an HTTPS download. Use the host's network path while still
	// dialing only public addresses validated from the DNS lookup.
	connectTimeout := 3 * time.Second
	if timeout > 8*time.Second {
		connectTimeout = 20 * time.Second
	}
	dialer := &net.Dialer{Timeout: connectTimeout}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
		if err != nil {
			return nil, warpFeedDownloadError("清单域名解析失败")
		}
		publicAddress := false
		for _, ip := range ips {
			if publicWarpFeedIP(ip) {
				publicAddress = true
				conn, err := dialer.DialContext(ctx, "tcp4", net.JoinHostPort(ip.Unmap().String(), port))
				if err == nil {
					return conn, nil
				}
			}
		}
		if !publicAddress {
			return nil, warpFeedDownloadError("清单域名没有可用的公网 IPv4 地址")
		}
		return nil, warpFeedDownloadError("无法建立清单服务器的 TCP 连接")
	}}
	if timeout > 8*time.Second {
		transport.TLSHandshakeTimeout = 20 * time.Second
		transport.ResponseHeaderTimeout = 60 * time.Second
	}
	return &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if !redirects {
			return http.ErrUseLastResponse
		}
		if len(via) >= 5 {
			return warpFeedDownloadError("清单重定向次数过多")
		}
		if _, err := warpFeedURL(req.URL.String()); err != nil {
			return warpFeedDownloadError("清单重定向地址无效，需使用公开 HTTPS 地址")
		}
		return nil
	}}
}

func readPublicFeed(ctx context.Context, address string, limitKiB int64, client *http.Client) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}
	if req.URL.Hostname() == "bestcf.pages.dev" {
		req.Header.Set("User-Agent", "FoXray-Gateway/"+Version)
	}
	response, err := client.Do(req)
	if err != nil {
		var stage warpFeedDownloadError
		if errors.As(err, &stage) {
			return "", stage
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return "", errors.New("等待清单 HTTPS 响应超时")
		}
		return "", errors.New("清单 HTTPS 请求失败，请检查 TLS 和服务器连通性")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("清单服务器返回 HTTP %d", response.StatusCode)
	}
	limit := limitKiB << 10
	b, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", errors.New("下载清单内容超时")
		}
		return "", errors.New("读取清单响应失败")
	}
	if int64(len(b)) > limit || len(b) == 0 {
		return "", fmt.Errorf("清单为空或超过 %d KiB", limitKiB)
	}
	return string(b), nil
}

func (a *App) saveWarpFeeds(source string, d M) error {
	interval, err := integer(d["interval_hours"], 0, 168)
	if err != nil {
		return errors.New("更新间隔须为 0～168 小时")
	}
	raw := strings.Fields(str(d["urls"]))
	if source == "bestcf" && len(raw) == 0 {
		return errors.New("BestCF 至少填写一个清单 URL")
	}
	if len(raw) > 4 {
		return errors.New("最多支持 4 个在线清单")
	}
	a.warpFeedMu.Lock()
	defer a.warpFeedMu.Unlock()
	current := a.readWarpFeeds(source)
	updated := warpFeedSettings{Interval: interval, Feeds: []warpFeed{}}
	if interval == current.Interval && len(raw) == len(current.Feeds) {
		updated.LastAttempt = current.LastAttempt
		for i, address := range raw {
			if address != current.Feeds[i].URL {
				updated.LastAttempt = 0
				break
			}
		}
	}
	previous := map[string]warpFeed{}
	for _, feed := range current.Feeds {
		previous[feed.URL] = feed
	}
	seen := map[string]bool{}
	for _, value := range raw {
		address, err := warpFeedURL(value)
		if err != nil {
			return err
		}
		if seen[address] {
			continue
		}
		seen[address] = true
		feed := previous[address]
		feed.URL = address
		updated.Feeds = append(updated.Feeds, feed)
	}
	return writeJSON(a.warpFeedPath(source), updated)
}

func (a *App) refreshWarpFeeds(ctx context.Context, source string, automatic bool) error {
	if !a.warpFeedMu.TryLock() {
		return errors.New("在线清单正在更新")
	}
	defer a.warpFeedMu.Unlock()
	settings := a.readWarpFeeds(source)
	if automatic && (settings.Interval == 0 || now()-settings.LastAttempt < float64(settings.Interval)*3600) {
		return nil
	}
	if len(settings.Feeds) == 0 {
		return nil
	}
	settings.LastAttempt = now()
	failed := false
	for i := range settings.Feeds {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		feed := &settings.Feeds[i]
		content, err := downloadWarpFeed(ctx, feed.URL)
		if err == nil && !warpFeedHasCandidates(content) {
			err = errors.New("清单已下载，但没有可识别的公网 IPv4 或 WARP IPv6 候选")
		}
		if err != nil {
			feed.Error = err.Error()
			failed = true
			continue
		}
		feed.Content, feed.Updated, feed.Error = content, now(), ""
	}
	if err := writeJSON(a.warpFeedPath(source), settings); err != nil {
		return err
	}
	if failed {
		return errors.New("部分或全部在线清单更新失败，已保留各自上次成功的数据")
	}
	return nil
}

func (a *App) warpFeedLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			if a.moduleEnabled("warp") {
				_ = a.refreshWarpFeeds(a.ctx, "online", true)
				_ = a.refreshWarpFeeds(a.ctx, "bestcf", true)
			}
		}
	}
}

func warpFeedHasCandidates(content string) bool {
	options := warpDiscoveryOptions{}
	// Check syntax and public address scope here. Discovery filters by the selected port.
	return len(options.listTargets(content, 0)) > 0 || len(options.listTargets(content, 443)) > 0
}
