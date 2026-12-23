package gateway

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

func (a *App) warpAutomatic() {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	due := time.Now().Add(time.Minute)
	var discoverAt time.Time
	var failures int
	previous := a.warpBackground()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			background := a.warpBackground()
			if previous != background {
				previous = background
				failures = 0
				due = time.Now().Add(time.Minute)
				a.resetWarpStreak()
			}
			if background == nil || captureMaintenanceActive(a.base) || !a.moduleEnabled("warp") {
				continue
			}
			policy := M{}
			if readJSON(filepath.Join(a.base, "warp-endpoints.json"), &policy) != nil || !yes(policy["auto"]) || time.Now().Before(due) {
				continue
			}
			if !a.scoutOperate.TryLock() {
				continue
			}
			a.scoutOperate.Unlock()
			if !a.warpOperate.TryLock() {
				continue
			}
			a.warpOperate.Unlock()
			current := a.warp()
			if !yes(current["connected"]) {
				a.resetWarpStreak()
				due = time.Now().Add(time.Minute)
				continue
			}
			protocol := scoutProtocol(current)
			state := a.scoutStatus()
			rows := arr(obj(state["collections"])[protocol])
			if background.Err() != nil {
				continue
			}
			if !a.warpEvaluation.TryLock() {
				continue
			}
			// Existing operator settings continue to gate all automatic work.
			interval := time.Duration(math.Max(60, num(policy["interval"]))) * time.Second
			due = time.Now().Add(interval)
			runDiscovery := !time.Now().Before(discoverAt)
			finished := make(chan error, 1)
			_, err := a.submitAutomatic("WARP 自动端点评估", "warp.auto", func(ctx context.Context, j *Job) (err error) {
				defer func() { a.warpEvaluation.Unlock(); finished <- err }()
				ctx, stop := context.WithTimeout(ctx, 8*time.Minute)
				defer stop()
				unregister := context.AfterFunc(background, stop)
				defer unregister()
				if background.Err() != nil {
					return background.Err()
				}
				if runDiscovery {
					port := scoutProtocols[protocol][0]
					opts, _ := parseWarpDiscoveryOptions(M{"candidate_source": "builtin"}, protocol, port)
					opts.smart = true
					if err = a.discoverWarp(ctx, j, protocol, port, opts); err != nil {
						return err
					}
				} else {
					at := time.Now().Unix()
					pool, readErr := a.warpRechecks(ctx, protocol, at)
					if readErr != nil {
						a.jobDetail(j, "质量历史暂不可用，沿用现有候选与官方冷却记录")
					}
					targets := []string{}
					for _, v := range rows {
						row := obj(v)
						target := str(row["endpoint"])
						if endpointValid(target) && yes(row["current"]) {
							targets = append(targets, target)
							break
						}
					}
					for _, v := range rows {
						row := obj(v)
						target := str(row["endpoint"])
						if endpointValid(target) && !yes(row["current"]) && !officialWarpCoolingDown(row) && !pool[target].cooling(at) {
							targets = append(targets, target)
						}
						if len(targets) >= 5 {
							break
						}
					}
					if len(targets) == 0 {
						return errors.New("暂时没有可复测的候选")
					}
					if err = a.scanWarp(ctx, j, protocol, targets, []string{"latency", "loss", "true_latency"}); err != nil {
						var partial *partialTaskError
						if !errors.As(err, &partial) {
							return err
						}
					}
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return a.chooseWarp(ctx, j, protocol, policy)
			})
			if err != nil {
				a.warpEvaluation.Unlock()
				continue
			}
			select {
			case <-a.ctx.Done():
				return
			case err = <-finished:
			}
			if background.Err() != nil {
				failures = 0
				due = time.Time{}
				a.resetWarpStreak()
			} else if err != nil {
				failures = min(failures+1, 5)
				due = time.Now().Add(max(interval, time.Minute*time.Duration(1<<failures)))
				a.resetWarpStreak()
			} else {
				failures = 0
				due = time.Now().Add(interval)
				if runDiscovery {
					discoverAt = time.Now().Add(6 * time.Hour)
				}
			}
		}
	}
}

func (a *App) resetWarpStreak() {
	path := filepath.Join(a.base, "private", "warp-auto.json")
	state := M{}
	if readJSON(path, &state) == nil && num(state["streak"]) > 0 {
		state["streak"] = 0
		_ = writeJSON(path, state)
	}
}

func (a *App) chooseWarp(ctx context.Context, j *Job, protocol string, policy M) error {
	if ctx.Err() != nil || captureMaintenanceActive(a.base) || !a.moduleEnabled("warp") || !a.monitorEnabled("warp", "latency") {
		a.resetWarpStreak()
		return nil
	}
	fresh := a.scoutStatus()
	if !yes(obj(fresh["policy"])["auto"]) || !reflect.DeepEqual(policy, obj(fresh["policy"])) {
		a.resetWarpStreak()
		return nil
	}
	current := obj(fresh["current"])
	if !yes(current["connected"]) || scoutProtocol(current) != protocol {
		a.resetWarpStreak()
		return nil
	}
	endpoint := warpCandidateAddress(current)
	var active, best M
	collecting := false
	for _, v := range arr(obj(fresh["collections"])[protocol]) {
		r := obj(v)
		if num(r["tested_at"]) >= j.Started-1 && warpEligible(r) && num(r["verified_rounds"]) < warpRequiredRounds && !yes(r["history_error"]) {
			collecting = true
		}
		if !yes(r["eligible"]) || num(r["tested_at"]) < j.Started-1 {
			continue
		}
		if r["endpoint"] == endpoint {
			active = r
		} else if best == nil {
			best = r
		}
	}
	if active == nil || best == nil {
		a.resetWarpStreak()
		if collecting {
			a.jobDetail(j, "正在积累分时段检测，至少三轮通过后才推荐，当前隧道保持")
			return nil
		}
		if active == nil && best == nil {
			return errors.New("本轮无可比较的完整采样，保留原端点并退避")
		}
		return nil
	}
	path := filepath.Join(a.base, "private", "warp-auto.json")
	state := M{}
	_ = readJSON(path, &state)
	speed := warpFreshSpeed(active) && warpFreshSpeed(best)
	mode := warpMode(policy)
	if now()-num(state["last_switch"]) < num(first(policy["hold"], 600)) || !warpImprovement(warpScore(active, mode, speed), warpScore(best, mode, speed), num(first(policy["improvement"], 10))) {
		a.resetWarpStreak()
		return nil
	}
	streak := 1.
	if reflect.DeepEqual(obj(state["policy"]), policy) && state["candidate"] == best["endpoint"] && state["active"] == endpoint && state["protocol"] == protocol && now()-num(state["updated"]) < num(policy["interval"])*2+480 {
		streak += num(state["streak"])
	}
	state["policy"] = policy
	state["active"], state["protocol"], state["candidate"], state["updated"], state["streak"] = endpoint, protocol, best["endpoint"], now(), streak
	if err := writeJSON(path, state); err != nil {
		return err
	}
	if streak < num(first(policy["confirmations"], 2)) {
		a.jobDetail(j, "候选更优，等待下一轮确认")
		return nil
	}
	if err := a.verifyWarpSelection(ctx, j, protocol, policy, endpoint, str(best["endpoint"])); err != nil {
		return err
	}
	a.invalidateWarp()
	after := a.warp()
	if warpCandidateAddress(after) != endpoint {
		state["last_switch"] = now()
	}
	state["streak"] = 0
	return writeJSON(path, state)
}
func recordMap(v any) M { return obj(v) }
func (a *App) icmpAutomatic() {
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	next := time.Now().Add(20 * time.Second)
	lastInterval := -1.
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-timer.C:
			a.mu.RLock()
			policy := clone(a.icmp)
			a.mu.RUnlock()
			interval := num(policy["interval"])
			if lastInterval >= 0 && lastInterval != interval {
				next = time.Now().Add(time.Duration(max(1., interval)) * time.Second)
			}
			lastInterval = interval
			if !yes(policy["enabled"]) || num(policy["interval"]) == 0 || time.Now().Before(next) {
				continue
			}
			next = time.Now().Add(time.Duration(num(policy["interval"])) * time.Second)
			a.mu.RLock()
			native := clone(a.native)
			cfg := M{"endpoints": clone(a.cfg["endpoints"])}
			a.mu.RUnlock()
			for _, value := range arr(cfg["endpoints"]) {
				endpoint := obj(value)
				if !yes(endpoint["enabled"]) || str(endpoint["id"]) == "warp" {
					continue
				}
				identity := str(endpoint["id"])
				if identity == "warp" && !a.moduleEnabled("warp") || identity != "warp" && !a.moduleEnabled("xray") {
					continue
				}
				a.mu.RLock()
				old := clone(a.results[identity])
				disabled := identity == "warp" && a.warpDisabled
				a.mu.RUnlock()
				if disabled || now()-num(old["packet_loss_at"]) < num(policy["interval"]) {
					continue
				}
				host := ""
				if identity == "warp" {
					host = str(a.warp()["endpoint"])
				} else {
					for _, v := range arr(native["nodes"]) {
						n := obj(v)
						if n["id"] == identity {
							host = str(obj(n["outbound"])["server"])
						}
					}
				}
				if host == "" {
					continue
				}
				r := a.measureICMP(a.ctx, host)
				a.mu.Lock()
				latest := a.results[identity]
				if latest == nil {
					latest = M{}
				}
				for k, v := range r {
					latest[k] = v
				}
				a.results[identity] = latest
				a.mu.Unlock()
				if r["packet_loss_at"] != nil {
					_ = a.storeMeasurement(identity, true, r)
				}
				if a.ctx.Err() != nil {
					return
				}
			}
			a.saveMetrics()
		}
	}
}

var _ = strings.TrimSpace
