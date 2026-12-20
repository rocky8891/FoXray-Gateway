package gateway

import (
	"context"
	"errors"
	"net/url"
	"path/filepath"
)

// The stored switch is a preference; the module master masks it without
// overwriting it. Existing deployments without health_only keep recording.
func (a *App) trueProbeView(module string) M {
	var p M
	var on, health bool
	if module == "warp" {
		w := a.warpMonitorPolicy()
		on, health = w["enabled"] != false, yes(w["health_only"])
		p = M{"interval": w["interval"], "timeout": w["timeout"], "latency_url": w["latency_url"], "min": 10, "max": 3600}
	} else {
		a.mu.RLock()
		on, health = latencyDetectionEnabled(a.cfg) && num(a.cfg["interval"]) > 0, yes(a.cfg["latency_health_only"])
		p = M{"interval": a.cfg["interval"], "timeout": a.cfg["timeout"], "latency_url": a.cfg["latency_url"], "latency_concurrency": a.cfg["latency_concurrency"], "min": 0, "max": 3600,
			"icmp_interval": a.icmp["interval"], "icmp_enabled": a.icmp["enabled"]}
		a.mu.RUnlock()
	}
	p["probe_enabled"] = on
	p["preferred_mode"] = probeMode(true, health)
	p["mode"] = probeMode(on, health) // Older clients use a single three-state field.
	p["module_enabled"] = a.monitorModuleEnabled(module)
	p["enabled"] = yes(p["module_enabled"]) && p["mode"] != "off"
	return p
}
func probeMode(enabled, health bool) string {
	if !enabled {
		return "off"
	}
	if health {
		return "health"
	}
	return "full"
}
func (a *App) recordHTTPHistory(module string) bool {
	if module == "warp" {
		a.monitorMu.RLock()
		defer a.monitorMu.RUnlock()
		return obj(a.monitoringItems["warp"])["latency"] != false && !yes(obj(a.monitoringItems["_warp_probe"])["health_only"])
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return latencyDetectionEnabled(a.cfg) && num(a.cfg["interval"]) > 0 && !yes(a.cfg["latency_health_only"])
}

// A mode transition cancels the old batch, including jobs waiting to start.
func (a *App) xrayBackground() context.Context {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.xrayDetectionLocked() {
		return nil
	}
	if a.xrayProbeCtx == nil {
		a.xrayProbeCtx, a.stopXrayProbe = context.WithCancel(a.ctx)
	}
	return a.xrayProbeCtx
}
func (a *App) resetXrayProbeLocked() {
	if a.stopXrayProbe != nil {
		a.stopXrayProbe()
		a.stopXrayProbe = nil
		a.xrayProbeCtx = nil
	}
	a.lastCandidate = ""
	a.candidateStreak = 0
}
func (a *App) xrayDetectionLocked() bool {
	return latencyDetectionEnabled(a.cfg) && num(a.cfg["interval"]) > 0 && a.monitorModuleEnabled("xray")
}

// Both views send only edited fields with their original values. Reconcile
// under the same writer locks as the legacy settings and speed endpoints.
func (a *App) saveTrueProbe(module string, data M, uiAction ...string) error {
	changes, expected := obj(data["changes"]), obj(data["expected"])
	if len(data) != 2 || len(changes) == 0 || len(changes) != len(expected) || (module != "warp" && module != "xray") {
		return errors.New("真连接检测修改无效")
	}
	if module == "xray" {
		a.mutate.Lock()
		defer a.mutate.Unlock()
		if captureMaintenanceActive(a.base) {
			return errors.New("接管维护中，请稍后重试")
		}
	}
	a.monitorWriteMu.Lock()
	defer a.monitorWriteMu.Unlock()
	current := a.trueProbeView(module)
	patch := M{}
	switchKey, healthKey := "latency_enabled", "latency_health_only"
	if module == "warp" {
		switchKey, healthKey = "enabled", "health_only"
	}
	for k, v := range changes {
		switch k {
		case "probe_enabled":
			if _, ok := v.(bool); !ok {
				return errors.New("延迟检测开关无效")
			}
			patch[switchKey] = v
		case "preferred_mode":
			if v != "full" && v != "health" {
				return errors.New("检测模式无效")
			}
			patch[healthKey] = v == "health"
		case "mode":
			if changes["probe_enabled"] != nil || changes["preferred_mode"] != nil || (v != "off" && v != "full" && v != "health") {
				return errors.New("检测模式无效")
			}
			patch[switchKey] = v != "off"
			if v != "off" {
				patch[healthKey] = v == "health"
			}
		case "interval", "timeout", "latency_concurrency":
			lo, hi := 1, 3600
			if k == "timeout" {
				hi = 60
			}
			if k == "interval" && module == "warp" {
				lo = 10
			}
			if k == "latency_concurrency" {
				if module != "xray" {
					return errors.New("仅 Xray 支持检测并发数")
				}
				hi = 10
			}
			n, err := integer(v, lo, hi)
			if err != nil {
				return err
			}
			patch[k] = n
		case "latency_url":
			u, err := url.Parse(str(v))
			if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
				return errors.New("检测地址须为不含认证信息的 HTTP(S) 地址")
			}
			patch[k] = v
		default:
			return errors.New("真连接检测包含未知字段")
		}
		if old, ok := expected[k]; !ok || fingerprint(old) != fingerprint(current[k]) && fingerprint(v) != fingerprint(current[k]) {
			return errors.New("该检测参数已在其他入口修改，请放弃草稿并重新核对")
		}
	}
	if module == "warp" {
		return a.saveWarpMonitorLocked(patch)
	}
	// A legacy zero interval is paused. Editing parameters must not resume it.
	if num(current["interval"]) == 0 {
		if changes["probe_enabled"] == true && patch["interval"] == nil {
			patch["interval"] = 60
		}
		if _, explicit := patch["latency_enabled"]; !explicit {
			patch["latency_enabled"] = false
		}
		if patch["latency_enabled"] == true && patch["interval"] == nil {
			return errors.New("请先填写大于 0 的检测间隔")
		}
	}
	a.mu.Lock()
	next := clone(a.cfg)
	for k, v := range patch {
		next[k] = v
	}
	err := writeJSON(filepath.Join(a.base, "config.json"), next)
	if err == nil {
		a.cfg = next
		a.resetXrayProbeLocked()
	}
	a.mu.Unlock()
	if err != nil {
		return err
	}
	a.refreshSnapshot()
	a.audit("policy.save", "Xray 真连接检测设置已更新", true, M{"fields": len(changes)}, uiAction...)
	return nil
}
