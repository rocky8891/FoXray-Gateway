package gateway

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

func discoveryTargets(protocol string, port int, current string, previous []any, start int) []string {
	seen := map[string]bool{}
	rows := []string{}
	add := func(target string) {
		if !endpointValid(target) || seen[target] {
			return
		}
		_, p, _ := net.SplitHostPort(target)
		if p != strconv.Itoa(port) {
			return
		}
		seen[target] = true
		rows = append(rows, target)
	}
	add(current)
	for index, row := range previous {
		if index >= 3 {
			break
		}
		add(str(obj(row)["endpoint"]))
	}
	pool := "162.159.198."
	if protocol == "wg" {
		pool = "162.159.192."
	}
	// 73 and 254 are coprime, so each run spreads samples over the entire pool.
	for i := 0; i < 254 && len(rows) < 64; i++ {
		add(pool + strconv.Itoa((start+i*73)%254+1) + ":" + strconv.Itoa(port))
	}
	if len(rows) > 64 {
		rows = rows[:64]
	}
	return rows
}

func scoutQuality(r M) float64 { return warpScore(r, "balanced", true) }

func (a *App) discoverWarp(ctx context.Context, j *Job, protocol string, port int, selected ...*warpDiscoveryOptions) error {
	if !a.scoutOperate.TryLock() {
		return errors.New("已有候选发现或检测进行中")
	}
	defer a.scoutOperate.Unlock()
	env, cleanup, err := a.prepareScoutProbe()
	if err != nil {
		return err
	}
	defer cleanup()
	state := a.scoutStatus()
	collections := obj(state["collections"])
	previous := arr(collections[protocol])
	current := obj(state["current"])
	pinned := ""
	if scoutProtocol(current) == protocol {
		pinned = firstNonempty(str(current["endpoint_address"]), str(current["override"]))
	}
	seed, err := rand.Int(rand.Reader, big.NewInt(254))
	if err != nil {
		return err
	}
	var targets []string
	if len(selected) == 0 || selected[0] == nil {
		options, e := parseWarpDiscoveryOptions(M{"candidate_source": "builtin"}, protocol, port)
		if e != nil {
			return e
		}
		selected = []*warpDiscoveryOptions{options}
	}
	if port != 0 {
		targets = discoveryTargets(protocol, port, pinned, previous, int(seed.Int64()))
	}
	source := "builtin"
	limitChecks := 10
	smart := false
	mode := warpMode(obj(state["policy"]))
	score := func(r M) float64 { return warpScore(r, mode, false) }

	if len(selected) > 0 && selected[0] != nil {
		options := selected[0]
		source = options.source
		smart = options.smart
		if options.deep {
			limitChecks = 24
		}
		if source == "online" || source == "bestcf" {
			var lists []string
			for _, feed := range a.readWarpFeeds(source).Feeds {
				content := feed.Content
				if source == "bestcf" && content == "" {
					content, err = downloadWarpFeed(ctx, feed.URL)
					if err != nil {
						return fmt.Errorf("BestCF：%w", err)
					}
				}
				lists = append(lists, content)
			}
			targets = options.listTargets(strings.Join(lists, "\n"), port)
		} else {
			targets, err = options.targets(ctx, port, int(seed.Int64()))
		}
		if err != nil {
			return err
		}
		if smart && protocol == "masque" {
			targets = smartUDP(pinned)
			limitChecks = len(targets)
		}
		if len(targets) == 0 {
			if port == 0 {
				return errors.New("清单没有符合网段条件且带端口的公网 IPv4 候选，原候选保留")
			}
			return errors.New("所选来源没有符合协议、端口和网段的候选，原候选保留")
		}
		if !smart && (!options.matches(pinned, port) || (port == 0 && !slices.Contains(targets, pinned))) {
			pinned = ""
		}
	}
	a.jobDetail(j, fmt.Sprintf("扩大采样 %d 个端点；使用官方同域名口径，原隧道保持连接", len(targets)))
	type reachable struct {
		target string
		ms     float64
	}
	ready := []reachable{}
	if protocol == "masque-h2" {
		a.stage(j, "初筛候选 TCP 连通性；随后验证真实隧道")
		var mu sync.Mutex
		var wg sync.WaitGroup
		limit := make(chan struct{}, 8)
		for _, target := range targets {
			if ctx.Err() != nil {
				break
			}
			target := target
			select {
			case limit <- struct{}{}:
			case <-ctx.Done():
				wg.Wait()
				return ctx.Err()
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-limit }()
				child, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
				defer cancel()
				start := time.Now()
				conn, err := directDialer().DialContext(child, "tcp", target)
				if err == nil {
					conn.Close()
					mu.Lock()
					ready = append(ready, reachable{target, float64(time.Since(start).Microseconds()) / 1000})
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		sort.Slice(ready, func(i, k int) bool { return ready[i].ms < ready[k].ms })
	} else {
		for _, target := range targets {
			ready = append(ready, reachable{target, 0})
		}
	}
	// Keep a control sample of the currently connected endpoint in the shortlist.
	short := []reachable{}
	if endpointValid(pinned) {
		short = append(short, reachable{pinned, 0})
	}
	// Recheck recently verified endpoints in the selected built-in scope before sampling new ones.
	if source == "builtin" && !(smart && protocol == "masque") {
		for _, value := range previous {
			row := obj(value)
			target := str(row["endpoint"])
			_, candidatePort, _ := net.SplitHostPort(target)
			if len(short) >= 3 {
				break
			}
			if target != pinned && yes(row["durable"]) && endpointValid(target) && candidatePort == strconv.Itoa(port) && (len(selected) == 0 || selected[0] == nil || selected[0].matches(target, port)) && !slices.ContainsFunc(short, func(r reachable) bool { return r.target == target }) {
				short = append(short, reachable{target: target})
			}
		}
	}
	for _, r := range ready {
		if len(short) < limitChecks && !slices.ContainsFunc(short, func(existing reachable) bool { return existing.target == r.target }) {
			short = append(short, r)
		}
	}
	rows := []any{}
	var history []M
	passed, timedOut, tested := 0, 0, 0
	failedPreviouslyVerified := map[string]bool{}
	portLabel := strconv.Itoa(port)
	if port == 0 {
		portLabel = "清单端口"
	}
	a.stage(j, fmt.Sprintf("%s · %s · 准备验证 %d 个候选", protocol, portLabel, len(short)))
	for i := 0; i < len(short); i++ {
		candidate := short[i]
		if ctx.Err() != nil {
			return errors.New("端点发现已取消，原候选列表保留")
		}
		a.stage(j, fmt.Sprintf("检测端点 %d / %d · 官方同域名隧道验证", i+1, len(short)))
		child, cancel := context.WithTimeout(ctx, 20*time.Second)
		r := a.probeScoutCandidate(child, env, protocol, candidate.target, true)
		cancel()
		tested++
		if yes(r["probe_timeout"]) {
			timedOut++
		}
		wasVerified := slices.ContainsFunc(previous, func(value any) bool {
			old := obj(value)
			return old["endpoint"] == candidate.target && yes(old["durable"])
		})
		if wasVerified && !yes(r["durable"]) && ctx.Err() == nil {
			a.stage(j, "补测上次通过的端点 · "+candidate.target)
			retry, stop := context.WithTimeout(ctx, 20*time.Second)
			r = a.probeScoutCandidate(retry, env, protocol, candidate.target, true)
			stop()
			tested++
			if yes(r["probe_timeout"]) {
				timedOut++
			}
			failedPreviouslyVerified[candidate.target] = !yes(r["durable"])
		}
		history = append(history, r)
		r["tcp_connect_ms"] = candidate.ms
		for _, oldValue := range previous {
			old := obj(oldValue)
			if str(old["endpoint"]) == candidate.target {
				for _, key := range []string{"official_ok", "official_at"} {
					if value, ok := old[key]; ok {
						r[key] = value
					}
				}
			}
		}
		if yes(r["durable"]) {
			r["rtt_at"], r["loss_at"] = r["tested_at"], r["tested_at"]
			passed++
			child, cancel = context.WithTimeout(ctx, 24*time.Second)
			applyScoutTrueLatency(r, a.scoutTrueLatency(child, protocol, candidate.target, env))
			cancel()
			rows = append(rows, r)
		} else if candidate.target == pinned {
			r["pinned"], r["current"], r["official_connected"] = true, true, yes(current["connected"])
			rows = append(rows, r)
		}
		a.jobDetail(j, scoutResultSummary(candidate.target, mergeScoutMetrics(nil, r, []string{"latency", "loss"}), []string{"latency", "loss"}))
	}
	if ctx.Err() != nil {
		return errors.New("端点发现已取消，原候选列表保留")
	}
	sort.SliceStable(rows, func(i, k int) bool { return score(obj(rows[i])) > score(obj(rows[k])) })
	// Bound automatic bandwidth checks to the three best verified tunnels, 5 MiB each.
	policy := a.warpMonitorPolicy()
	if yes(policy["speed_enabled"]) {
		policy = clone(policy)
		policy["speed_timeout"], policy["speed_size_mb"] = 5, 5
		for i := 0; i < len(rows) && i < 3; i++ {
			r := obj(rows[i])
			if !warpEligible(r) {
				continue
			}
			if !a.reserveWarpSpeed(5, obj(state["policy"])) {
				a.jobDetail(j, "下载预算已用完，跳过测速")
				break
			}
			a.stage(j, fmt.Sprintf("下载测速 %d / %d · 优选候选抽样", i+1, min(3, len(rows))))
			measured := a.candidateSpeed(ctx, protocol, str(r["endpoint"]), env, policy)
			applyScoutBandwidth(r, measured)
		}
	}
	if ctx.Err() != nil {
		return errors.New("端点发现已取消，原候选列表保留")
	}
	if err := a.saveWarpQuality(protocol, history); err != nil {
		return err
	}
	a.rankWarp(protocol, rows, obj(state["policy"]))
	hasHTTPS := false
	for _, r := range history {
		hasHTTPS = hasHTTPS || fullWarpHTTPS(r)
	}
	if passed == 0 || !hasHTTPS {
		for _, value := range previous {
			row := obj(value)
			if failedPreviouslyVerified[str(row["endpoint"])] {
				row["discovery_unconfirmed"] = true
			}
		}
		if len(failedPreviouslyVerified) > 0 {
			if err := writeJSON(filepath.Join(a.base, "warp-scout-results.json"), state); err != nil {
				return errors.New("复测状态保存失败，原候选保留")
			}
		}
		return fmt.Errorf("%s · %s：验证 %d 次，超时 %d 次，没有通过完整连接检测的候选；保留原列表和原隧道", protocol, portLabel, tested, timedOut)
	}
	backup := obj(state["previous"])
	backup[protocol] = clone(previous)
	collections[protocol] = rows
	state["collections"], state["previous"] = collections, backup
	state["discovery"] = M{"sampled": len(targets), "reachable": len(ready), "verified": passed, "attempts": tested, "timeouts": timedOut, "protocol": protocol, "port": port, "finished": now(), "profile": scoutProbeProfile, "source": source}
	if err := writeJSON(filepath.Join(a.base, "warp-scout-results.json"), state); err != nil {
		return err
	}
	a.stage(j, fmt.Sprintf("%s · %s：验证 %d 次，超时 %d 次，通过 %d 个；候选已按质量排序，当前端点未切换", protocol, portLabel, tested, timedOut, passed))
	return nil
}
