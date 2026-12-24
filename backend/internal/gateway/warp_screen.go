package gateway

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

var warpV6MASQUE = []netip.Prefix{netip.MustParsePrefix("2606:4700:103::/48"), netip.MustParsePrefix("2606:4700:104::/48")}

func warpIPv6Candidate(ip netip.Addr) bool {
	return ip.Zone() == "" && (warpV6MASQUE[0].Contains(ip) || warpV6MASQUE[1].Contains(ip) || netip.MustParsePrefix("2606:4700:d0::/48").Contains(ip) || netip.MustParsePrefix("2606:4700:d1::/48").Contains(ip))
}
func isWarpV6(target string) bool { return strings.HasPrefix(target, "[") }

// A route in the management namespace does not imply that warp-svc has one.
func (a *App) warpV6Route(ctx context.Context, target string, official bool) bool {
	host, _, err := net.SplitHostPort(target)
	if err != nil || !endpointValid(target) || !isWarpV6(target) {
		return false
	}
	args := []string{"ip", "-6", "route", "get", host}
	if official {
		args = append([]string{"ip", "netns", "exec", "foxray-warp"}, args...)
	} else if dev := uplink(); dev != "" {
		args = append(args, "oif", dev)
	}
	child, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	out, err := a.runner.Run(child, args, "")
	return err == nil && strings.Contains(out, " dev ") && !strings.Contains(out, "dev CloudflareWARP") && !strings.Contains(out, "dev lo ")
}

const warpScreenLimit = 32
const warpCoverageLimit = 512

type warpVisit struct {
	Last   int64 `json:"last"`
	Count  int   `json:"count"`
	Passed bool  `json:"handshake"`
}
type warpCoverage map[string]warpVisit

func (a *App) udpCoverage(at int64) warpCoverage {
	c := warpCoverage{}
	if readJSON(filepath.Join(a.base, "warp-udp-coverage.json"), &c) != nil || c == nil {
		return warpCoverage{}
	}
	c.trim(at)
	return c
}
func (c warpCoverage) trim(at int64) {
	var keys []string
	for k, v := range c {
		if !validWarpUDP(k) || v.Last > at || v.Last <= at-officialWindow {
			delete(c, k)
			continue
		}
		keys = append(keys, k)
	}
	if len(keys) <= warpCoverageLimit {
		return
	}
	sort.Slice(keys, func(i, j int) bool {
		if c[keys[i]].Last == c[keys[j]].Last {
			return keys[i] < keys[j]
		}
		return c[keys[i]].Last > c[keys[j]].Last
	})
	for _, k := range keys[warpCoverageLimit:] {
		delete(c, k)
	}
}

// Extend the verified and learned pool with a small rotating reserve. Avoid
// displacing the current control, recent successes or the seven port trials.
func (p *warpSmartPlan) rotate(c warpCoverage, pool warpRechecks, official M, at int64, seed int, v6 func(string) bool) {
	seen := map[string]bool{}
	next := make([]string, 0, warpScreenLimit)
	add := func(t, source string) bool {
		if seen[t] || !validWarpUDP(t) || len(next) >= warpScreenLimit {
			return false
		}
		seen[t] = true
		if isWarpV6(t) && !v6(t) {
			return false
		}
		if source == "rotation" && (pool[t].cooling(at) || warpCooldownUntil(obj(official["masque:"+t])) > float64(at)) {
			p.skipped++
			return false
		}
		next = append(next, t)
		p.sources[t] = source
		return true
	}
	for _, t := range p.targets {
		if !add(t, p.sources[t]) {
			delete(p.sources, t)
		}
	}
	ports := scoutProtocols["masque"]
	var trials []string
	for offset := range ports {
		for i := range warpDiscoveryNetworks["masque"] {
			cidr := warpDiscoveryNetworks["masque"][(seed+i)%len(warpDiscoveryNetworks["masque"])]
			ip := netip.MustParsePrefix(cidr).Addr()
			trials = append(trials, net.JoinHostPort(ip.String(), strconv.Itoa(ports[(seed+offset)%len(ports)])))
		}
	}
	// Give each family and ingress block a turn at the start of each round.
	sort.SliceStable(trials, func(i, j int) bool { return c[trials[i]].Last < c[trials[j]].Last })
	for _, t := range trials {
		if len(next) >= warpScreenLimit {
			break
		}
		add(t, "rotation")
	}
	// Keep successful controls ahead of trials. Within the latter put new
	// or least recently tried addresses first, even if all slots can fill.
	priority := func(t string) int {
		switch p.sources[t] {
		case "current":
			return 0
		case "official", "history":
			return 1
		}
		return 2
	}
	sort.SliceStable(next, func(i, j int) bool {
		l, r := next[i], next[j]
		if priority(l) != priority(r) {
			return priority(l) < priority(r)
		}
		return priority(l) == 2 && c[l].Last < c[r].Last
	})
	p.targets = next
}

// These are TCP connects, not HTTPS requests or proof of WARP reachability.
func warpDirectAlive(ctx context.Context) bool {
	child, cancel := context.WithTimeout(ctx, 1600*time.Millisecond)
	defer cancel()
	d := directDialer()
	alive := make(chan bool, 2)
	for _, addr := range []string{"1.1.1.1:443", "8.8.8.8:443"} {
		go func() {
			c, err := d.DialContext(child, "tcp", addr)
			if err == nil {
				c.Close()
			}
			alive <- err == nil
		}()
	}
	return <-alive || <-alive
}
func warpLikelyOffline(ctx context.Context, check func(context.Context) bool) bool {
	if ctx.Err() != nil || check(ctx) {
		return false
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(350 * time.Millisecond):
	}
	return !check(ctx) && ctx.Err() == nil
}

// A route may block both TCP targets but still carry MASQUE. Keep a control
// from this job only. A fresh handshake may veto an outage, never earn points.
type warpPathGuard struct {
	control string
	direct  func(context.Context) bool
	recheck func(string) bool
	report  func(string)
}

func (g *warpPathGuard) check(ctx context.Context, stage string) error {
	if !warpLikelyOffline(ctx, g.direct) {
		return ctx.Err()
	}
	reason := stage + "，两个直连目标连续两轮 TCP 连接失败"
	if g.control != "" && g.recheck != nil {
		ok := g.recheck(g.control)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if ok {
			g.report(reason + "；本轮已响应端点再次握手成功，继续优选")
			return nil
		}
		reason += "，本轮已响应端点再次握手失败"
	}
	return fmt.Errorf("%s；提前结束，保留原候选与隧道", reason)
}

func warpPassLine(label string, passed, total int) string {
	if total == 0 {
		return label + "：未执行"
	}
	return fmt.Sprintf("%s：%d/%d（%.0f%%）", label, passed, total, float64(passed)*100/float64(total))
}

// WarpScout 0.19.0 binds its private loopback SOCKS listener only after a
// successful tunnel handshake (runSocksCmd). This is a scheduling hint only;
// neither the listener nor an open port is proof that data crosses the tunnel.
func (a *App) warpHandshake(ctx context.Context, env scoutProbeEnvironment, addr string, slow bool) bool {
	budget := 1600 * time.Millisecond
	if slow {
		budget = 4800 * time.Millisecond
	}
	child, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	r := a.scoutSOCKSOnce(child, "masque", addr, env.binary, env.account, env.uid, env.gid, 1, func(context.Context, int) M { return M{"ok": true} })
	return yes(r["ok"]) && child.Err() == nil
}

type udpScreen struct {
	fast, slow, fastOK, slowOK, skipped int
	ports                               map[string]bool
	passed                              map[string]bool
}

func (s *udpScreen) summary() string {
	var ports []string
	for _, v := range scoutProtocols["masque"] {
		if s.ports[strconv.Itoa(v)] {
			ports = append(ports, strconv.Itoa(v))
		}
	}
	return fmt.Sprintf("%s；%s；握手有响应端口：%s；同端口暂缓 %d 个。未通过表示本次未确认握手，不等于永久不可用", warpPassLine("快速握手", s.fastOK, s.fast), warpPassLine("慢速补测", s.slowOK, s.slow), firstNonempty(strings.Join(ports, "、"), "无"), s.skipped)
}
func (s *udpScreen) run(ctx context.Context, targets []string, sources map[string]string, pinned string,
	attempt func(string, bool) bool, path *warpPathGuard) ([]string, error) {
	s.ports = map[string]bool{}
	tries := map[string]int{}
	s.passed = map[string]bool{}
	// Give each port one control before spending the budget on alternatives.
	var first, rest, retries []string
	known := map[string]bool{}
	for _, t := range targets {
		_, port, _ := net.SplitHostPort(t)
		if !known[port] {
			first = append(first, t)
			known[port] = true
		} else {
			rest = append(rest, t)
		}
	}
	streak := 0
	for _, t := range append(first, rest...) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		_, port, _ := net.SplitHostPort(t)
		familyPort := "v4:" + port
		if isWarpV6(t) {
			familyPort = "v6:" + port
		}
		if tries[familyPort] >= 2 && !s.ports[familyPort] && sources[t] != "history" && sources[t] != "official" && t != pinned {
			s.skipped++
			continue
		}

		s.fast++
		ok := attempt(t, false)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if ok {
			s.fastOK++
			path.control = t
			s.ports[port] = true
			s.ports[familyPort] = true
			s.passed[t] = true
			streak = 0
		} else {
			if tries[familyPort] == 0 || t == pinned || sources[t] == "history" || sources[t] == "official" {
				retries = append(retries, t)
			}
			streak++
			if streak%4 == 0 {
				if err := path.check(ctx, "快速握手连续 4 次未响应"); err != nil {
					return nil, err
				}
			}
		}
		tries[familyPort]++
	}
	for _, t := range retries {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		_, port, _ := net.SplitHostPort(t)
		if s.slow >= 8 {
			break
		}
		familyPort := "v4:" + port
		if isWarpV6(t) {
			familyPort = "v6:" + port
		}
		if s.ports[familyPort] && t != pinned && sources[t] != "history" && sources[t] != "official" {
			continue
		}
		s.slow++
		if attempt(t, true) {
			s.slowOK++
			path.control = t
			s.ports[port] = true
			s.ports[familyPort] = true
			s.passed[t] = true
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// Do not deprive a live control or a previously proven peer of full verification.
	var result []string
	for _, t := range targets {
		if t == pinned || s.passed[t] || sources[t] == "history" || sources[t] == "official" {
			result = append(result, t)
		}
	}
	return result, nil
}

func (a *App) screenSmartUDP(ctx context.Context, j *Job, env scoutProbeEnvironment, plan warpSmartPlan, pool warpRechecks, official M, pinned string, at int64, seed int, path *warpPathGuard) ([]string, int, error) {
	visits := a.udpCoverage(at)
	routes := map[string]bool{}
	plan.rotate(visits, pool, official, at, seed, func(t string) bool {
		if !env.jsonReport {
			return false
		}
		host, _, _ := net.SplitHostPort(t)
		if _, ok := routes[host]; !ok {
			routes[host] = a.warpV6Route(ctx, t, false)
		}
		return routes[host]
	})
	if len(routes) > 0 && !slices.ContainsFunc(plan.targets, isWarpV6) {
		a.jobDetail(j, "IPv6 入口无可用上联路由，已跳过")
	}
	if len(plan.targets) == 0 {
		return nil, 0, fmt.Errorf("没有可用候选：检查冷却和上联路由，原候选保留")
	}
	a.jobDetail(j, fmt.Sprintf("端点池 %d · 历史 %d，官方与内置 %d，订阅 %d，扩展端口 %d，轮换 %d，冷却跳过 %d", len(plan.targets), countSources(plan.sources, "history"), countSources(plan.sources, "current", "official", "builtin"), countSources(plan.sources, "feed"), countSources(plan.sources, "explore"), countSources(plan.sources, "rotation"), plan.skipped))
	if !env.jsonReport {
		a.jobDetail(j, "旧版 WarpScout 不支持握手分段，直接执行完整验证")
		return plan.targets, len(plan.targets), nil
	}
	var s udpScreen
	passed, n := map[string]bool{}, 0
	targets, err := s.run(ctx, plan.targets, plan.sources, pinned, func(t string, slow bool) bool {
		if slow {
			a.stage(j, fmt.Sprintf("慢速补测 · 第 %d 个", s.slow))
		} else {
			a.stage(j, fmt.Sprintf("快速握手 · %d/%d", s.fast+s.skipped, len(plan.targets)))
		}
		ok := a.warpHandshake(ctx, env, t, slow)
		if _, seen := passed[t]; !seen && visits[t].Last == 0 {
			n++
		}
		passed[t] = ok
		return ok
	}, path)
	a.jobDetail(j, s.summary())
	if err != nil {
		return nil, len(plan.targets), err
	}
	for t, ok := range passed {
		visits[t] = warpVisit{Last: at, Count: visits[t].Count + 1, Passed: ok}
	}
	visits.trim(at)
	if !a.readonly {
		if e := writeJSON(filepath.Join(a.base, "warp-udp-coverage.json"), visits); e != nil {
			a.jobDetail(j, "覆盖记录未写入，本次结果仍可用")
		}
	}
	a.jobDetail(j, fmt.Sprintf("本轮覆盖 %d 个地址端口，新增 %d 个，近 30 天保留 %d 个；初筛不计入质量与推荐", len(passed), n, len(visits)))
	if len(targets) == 0 {
		return nil, len(plan.targets), fmt.Errorf("初筛未取得握手响应，保留原候选及当前隧道")
	}
	return targets, len(plan.targets), nil
}
