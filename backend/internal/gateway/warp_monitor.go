package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"time"
)

// Migrate in memory only. The next monitoring save persists a single switch.
func (a *App) initWarpMonitoring(unreadable bool) {
	if _, migrated := a.monitoringItems["_warp_probe"]; !migrated {
		old := clone(obj(a.settings["warp_monitor"]))
		if unreadable || old["enabled"] == false {
			obj(a.monitoringItems["warp"])["latency"] = false
		}
		delete(old, "enabled")
		a.monitoringItems["_warp_probe"] = old
	}
	a.updateWarpMonitorContextLocked()
}

func (a *App) updateWarpMonitorContextLocked() {
	on := obj(a.monitoringItems["_modules"])["warp"] != false && obj(a.monitoringItems["warp"])["latency"] != false
	if !on && a.stopWarpMonitor != nil {
		a.stopWarpMonitor()
		a.warpMonitorCtx, a.stopWarpMonitor = nil, nil
	} else if on && a.warpMonitorCtx == nil && a.ctx != nil {
		a.warpMonitorCtx, a.stopWarpMonitor = context.WithCancel(a.ctx)
	}
}

func (a *App) warpBackground() context.Context {
	a.monitorMu.RLock()
	defer a.monitorMu.RUnlock()
	return a.warpMonitorCtx
}

// Call with monitorWriteMu held so saving the switch cannot race publication.
func (a *App) warpRecordingActive(origin context.Context) bool {
	return origin != nil && origin.Err() == nil && origin == a.warpBackground()
}

func (a *App) warpMonitorPolicy() M {
	p := M{"enabled": true, "health_only": false, "speed_enabled": true, "interval": 60, "timeout": 10, "latency_url": "https://www.google.com/generate_204", "speed_url": "https://speed.cloudflare.com/__down?bytes=10000000", "speed_timeout": 15, "speed_size_mb": 50}
	a.mu.RLock()
	for k, v := range obj(a.settings["warp_monitor"]) {
		p[k] = v
	}
	a.mu.RUnlock()
	a.monitorMu.RLock()
	defer a.monitorMu.RUnlock()
	for k, v := range obj(a.monitoringItems["_warp_probe"]) {
		p[k] = v
	}
	if a.monitoringItems != nil {
		p["enabled"] = obj(a.monitoringItems["warp"])["latency"] != false
	}
	return p
}
func (a *App) saveWarpMonitor(input M) error {
	a.monitorWriteMu.Lock()
	defer a.monitorWriteMu.Unlock()
	return a.saveWarpMonitorLocked(input)
}
func (a *App) saveWarpMonitorLocked(input M) error {
	p := a.warpMonitorPolicy()
	for k, v := range input {
		if _, ok := p[k]; !ok {
			return errors.New("隧道检测设置包含未知字段")
		}
		p[k] = v
	}
	if _, ok := p["speed_enabled"].(bool); !ok {
		return errors.New("速度检测启用状态无效")
	}
	if _, ok := p["health_only"].(bool); !ok {
		return errors.New("仅健康检测必须是开关值")
	}
	if _, ok := p["enabled"].(bool); !ok {
		return errors.New("探测启用状态无效")
	}
	for _, f := range []struct {
		k        string
		min, max int
	}{{"interval", 10, 3600}, {"timeout", 1, 60}, {"speed_timeout", 1, 120}, {"speed_size_mb", 1, 500}} {
		if _, e := integer(p[f.k], f.min, f.max); e != nil {
			return e
		}
	}
	for _, k := range []string{"latency_url", "speed_url"} {
		u, e := url.Parse(str(p[k]))
		if e != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return errors.New("检测地址须为 HTTP(S)")
		}
	}
	next := a.monitorItemsSnapshot()
	obj(next["warp"])["latency"] = p["enabled"]
	delete(p, "enabled")
	next["_warp_probe"] = p
	return a.commitMonitorSettings(next, false)
}

// RunWarpProbe is a short-lived helper executed inside the WARP network namespace.
// It never initializes the manager, core, services or routing.
func RunWarpProbe(kind string, p M) M {
	ctx, finish := traceProbe(context.Background(), kind)
	if kind == "speed" {
		if value, exists := p["speed_enabled"]; exists && !yes(value) {
			return M{"ok": false, "error": "WARP 速度检测已关闭"}
		}
		return finish(warpSpeedTest(ctx, 0, "warp", p))
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = warpDialer().DialContext
	defer t.CloseIdleConnections()
	return finish(latencyWithClient(ctx, &http.Client{Transport: t, Timeout: time.Duration(num(p["timeout"])) * time.Second}, str(p["latency_url"])))
}
func warpSpeedTest(ctx context.Context, p int, scheme string, policy M) M {
	r := bandwidthWithPolicy(ctx, p, scheme, policy)
	// Do not silently replace user-specified measurement destinations.
	if yes(r["rate_limited"]) && str(policy["speed_url"]) == "https://speed.cloudflare.com/__down?bytes=10000000" && ctx.Err() == nil {
		other := clone(policy)
		other["speed_url"] = "https://proof.ovh.net/files/10Mb.dat"
		fallback := bandwidthWithPolicy(ctx, p, scheme, other)
		if yes(fallback["ok"]) {
			fallback["source"] = "OVH（主测速源限流）"
			return fallback
		}
		r["error"] = "主测速源 HTTP 429；备用源：" + str(fallback["error"])
	}
	return r
}
func (a *App) isolatedWarpProbe(ctx context.Context, kind string) M {
	return a.isolatedWarpProbeMode(ctx, kind, true)
}
func (a *App) isolatedWarpProbeMode(ctx context.Context, kind string, wait bool, budget ...int) M {
	for !a.warpProbeMu.TryLock() {
		if !wait {
			return M{"busy": true}
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return M{"ok": false, "time": now(), "error": "WARP 检测等待已取消"}
		case <-timer.C:
		}
	}
	defer a.warpProbeMu.Unlock()
	if ctx.Err() != nil {
		return M{"ok": false, "time": now(), "error": "WARP 检测已取消"}
	}

	p := a.warpMonitorPolicy()
	if len(budget) > 0 {
		p["speed_size_mb"] = budget[0]
		p["speed_timeout"] = min(6., num(p["speed_timeout"]))
	}
	if kind == "speed" && !yes(p["speed_enabled"]) {
		return M{"ok": false, "error": "WARP 速度检测已关闭", "time": now()}
	}
	executable, e := os.Executable()
	if e != nil {
		return M{"ok": false, "latency": -1, "time": now(), "error": "无法定位 WARP 探测程序"}
	}
	input, _ := json.Marshal(p)
	seconds := num(p["timeout"])*3 + 2
	if kind == "speed" {
		seconds = num(p["speed_timeout"]) + 3
	}
	child, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	raw, e := a.runner.Run(child, []string{"ip", "netns", "exec", "foxray-warp", executable, "--warp-probe", kind}, string(input))
	r := M{}
	if e != nil || json.Unmarshal([]byte(raw), &r) != nil {
		return M{"ok": false, "latency": -1, "speed": 0, "time": now(), "error": "WARP 独立探测失败或超时"}
	}
	a.probeFlows.take(r, now())
	return r
}
func (a *App) warpLatency(ctx context.Context) M   { return a.isolatedWarpProbe(ctx, "latency") }
func (a *App) warpBandwidth(ctx context.Context) M { return a.isolatedWarpProbe(ctx, "speed") }
func (a *App) warpMonitorLoop() {
	timer := time.NewTicker(5 * time.Second)
	defer timer.Stop()
	next := time.Now().Add(15 * time.Second)
	lastInterval := -1.
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-timer.C:
			p := a.warpMonitorPolicy()
			interval := num(p["interval"])
			if lastInterval >= 0 && lastInterval != interval {
				next = time.Now().Add(time.Duration(max(1., interval)) * time.Second)
			}
			lastInterval = interval
			ctx := a.warpBackground()
			if ctx == nil || !a.moduleEnabled("warp") || time.Now().Before(next) {
				continue
			}
			next = nextMonitorSlot(next, time.Now(), time.Duration(num(p["interval"]))*time.Second)
			a.mu.RLock()
			stopped := a.warpDisabled
			a.mu.RUnlock()
			if stopped {
				continue
			}
			r := M{"ok": false, "latency": -1, "time": now(), "error": "WARP 隧道未连接"}
			current := a.warp()
			if yes(current["connected"]) {
				r = a.isolatedWarpProbeMode(ctx, "latency", false)
				if yes(r["busy"]) {
					continue
				}
				if yes(r["ok"]) && ctx.Err() == nil && warpUDPSeed(current) != "" {
					if after := a.warp(); warpUDPSeed(after) == warpUDPSeed(current) && after["connected_since"] == current["connected_since"] {
						a.rememberWarpUDP(warpUDPSeed(current), time.Now().Unix())
					}
				}
			}
			a.recordWarpRound(ctx, r)
		}
	}
}

func (a *App) recordWarpRound(ctx context.Context, r M) {
	// Serialize publication, not network I/O, with saving the switch. An old
	// probe cannot commit after a fast off/on cycle.
	a.monitorWriteMu.Lock()
	defer a.monitorWriteMu.Unlock()
	if !a.warpRecordingActive(ctx) {
		return
	}
	a.mu.Lock()
	old := a.results["warp"]
	if old == nil {
		old = M{}
	}
	if yes(r["ok"]) {
		old["failures"] = 0
	} else {
		old["failures"] = num(old["failures"]) + 1
	}
	for k, v := range r {
		old[k] = v
	}
	a.results["warp"] = old
	a.history["warp"] = append(a.history["warp"], clone(r))
	if len(a.history["warp"]) > 120 {
		a.history["warp"] = a.history["warp"][len(a.history["warp"])-120:]
	}
	a.mu.Unlock()
	_ = a.storeMeasurement("warp", false, r)
	a.saveMetrics()
}
