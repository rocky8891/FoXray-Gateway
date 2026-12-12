package gateway

import (
	"context"
	"errors"
)

func warpEngineOutbound() M {
	return M{"tag": "out-warp", "protocol": "freedom", "settings": M{"domainStrategy": "UseIPv4"}, "streamSettings": M{"sockopt": M{"interface": "CloudflareWARP"}}}
}

func validateExitOrder(c M) error {
	raw := c["exit_order"]
	if raw == nil && str(c["mode"]) != "ordered" {
		return nil
	}
	rows, ok := raw.([]any)
	if !ok || len(rows) > 32 || (str(c["mode"]) == "ordered" && len(rows) == 0) {
		return errors.New("请设置 1 至 32 个主备出口")
	}
	seen := map[string]bool{}
	for _, v := range rows {
		id, ok := v.(string)
		if !ok || id == "" || id == "direct" || len(id) > 128 || seen[id] {
			return errors.New("出口排序不能重复或包含直连")
		}
		seen[id] = true
	}
	return nil
}

func orderedExit(c M, active string, available map[string]bool, health map[string]M, lastSwitch, stamp float64) string {
	if active != "" && available[active] && num(health[active]["failures"]) < max(1, num(c["failures"])) {
		if stamp-lastSwitch < num(c["hold"]) {
			return ""
		}
		for _, v := range arr(c["exit_order"]) {
			if str(v) == active {
				break
			}
			if orderedExitReady(c, str(v), available, health, stamp) {
				return str(v)
			}
		}
		return ""
	}
	for _, v := range arr(c["exit_order"]) {
		if str(v) != active && orderedExitReady(c, str(v), available, health, stamp) {
			return str(v)
		}
	}
	return ""
}
func orderedExitReady(c M, id string, available map[string]bool, health map[string]M, stamp float64) bool {
	row := health[id]
	age := stamp - num(row["time"])
	return available[id] && yes(row["ok"]) && age >= 0 && age <= max(180, 3*num(c["interval"])) && num(row["success_streak"]) >= max(1, num(c["confirmations"]))
}
func (a *App) orderedExitLocked() string {
	if !a.applied || !yes(a.components["xray"]) || str(a.cfg["mode"]) != "ordered" || !latencyDetectionEnabled(a.cfg) || num(a.cfg["interval"]) <= 0 {
		return ""
	}
	allowed := map[string]bool{"warp": yes(a.components["warp"]) && !a.warpDisabled}
	for _, item := range arr(a.cfg["endpoints"]) {
		e := obj(item)
		if id := str(e["id"]); id != "warp" && id != "direct" {
			allowed[id] = yes(e["enabled"])
		}
	}
	return orderedExit(a.cfg, a.active, allowed, a.results, a.lastSwitch, now())
}
func (a *App) autoSelectOrdered() {
	if captureMaintenanceActive(a.base) {
		return
	}
	a.mu.RLock()
	if a.recoveryIssue != "" {
		a.mu.RUnlock()
		return
	}
	target := a.orderedExitLocked()
	a.mu.RUnlock()
	if target == "" {
		return
	}
	_, _ = a.submitAutomatic("按优先级切换出口", "node.switch", func(ctx context.Context, j *Job) error {
		a.mutate.Lock()
		defer a.mutate.Unlock()
		a.mu.RLock()
		next := a.orderedExitLocked()
		a.mu.RUnlock()
		if next != target {
			return errors.New("出口健康状态已变化")
		}
		return a.proxyControlLocked(M{"enabled": true, "selected": target, "method": "ordered"})
	})
}
