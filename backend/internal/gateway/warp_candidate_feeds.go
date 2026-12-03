package gateway

import (
	"context"
	"errors"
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

func (a *App) warpFeedPath() string { return filepath.Join(a.base, "warp-candidate-feeds.json") }
func (a *App) readWarpFeeds() warpFeedSettings {
	settings := warpFeedSettings{Feeds: []warpFeed{}}
	_ = readJSON(a.warpFeedPath(), &settings)
	return settings
}
func (a *App) warpFeedView() warpFeedSettings {
	settings := a.readWarpFeeds()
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
	if err != nil || len(raw) > 1024 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || (u.Port() != "" && u.Port() != "443") {
		return "", errors.New("请输入公开的 HTTPS 清单 URL（443，无账号或查询参数）")
	}
	return u.String(), nil
}

func downloadWarpFeed(ctx context.Context, rawURL string) (string, error) {
	address, err := warpFeedURL(rawURL)
	if err != nil {
		return "", err
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := directResolver().LookupNetIP(ctx, "ip4", host)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			if publicWarpFeedIP(ip) {
				conn, err := directDialer().DialContext(ctx, "tcp4", net.JoinHostPort(ip.Unmap().String(), port))
				if err == nil {
					return conn, nil
				}
			}
		}
		return nil, errors.New("无法连接到公网清单")
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}
	response, err := client.Do(req)
	if err != nil {
		return "", errors.New("清单下载失败")
	}
	defer response.Body.Close()
	const limit = 64 << 10
	b, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if response.StatusCode != http.StatusOK || err != nil || len(b) > limit || len(b) == 0 {
		return "", errors.New("清单响应无效")
	}
	return string(b), nil
}

func (a *App) saveWarpFeeds(d M) error {
	interval, err := integer(d["interval_hours"], 0, 168)
	if err != nil {
		return errors.New("更新间隔须为 0～168 小时")
	}
	raw := strings.Fields(str(d["urls"]))
	if len(raw) > 4 {
		return errors.New("最多支持 4 个在线清单")
	}
	a.warpFeedMu.Lock()
	defer a.warpFeedMu.Unlock()
	current := a.readWarpFeeds()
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
	return writeJSON(a.warpFeedPath(), updated)
}

func (a *App) refreshWarpFeeds(ctx context.Context, automatic bool) error {
	if !a.warpFeedMu.TryLock() {
		return errors.New("在线清单正在更新")
	}
	defer a.warpFeedMu.Unlock()
	settings := a.readWarpFeeds()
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
			err = errors.New("清单没有可识别的 WARP IPv4 候选")
		}
		if err != nil {
			feed.Error = err.Error()
			failed = true
			continue
		}
		feed.Content, feed.Updated, feed.Error = content, now(), ""
	}
	if err := writeJSON(a.warpFeedPath(), settings); err != nil {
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
				_ = a.refreshWarpFeeds(a.ctx, true)
			}
		}
	}
}

func warpFeedHasCandidates(content string) bool {
	for protocol, ranges := range warpDiscoveryNetworks {
		options := warpDiscoveryOptions{}
		for _, raw := range ranges {
			options.networks = append(options.networks, netip.MustParsePrefix(raw))
		}
		for _, port := range scoutProtocols[protocol] {
			if len(options.listTargets(content, port)) > 0 {
				return true
			}
		}
	}
	return false
}
