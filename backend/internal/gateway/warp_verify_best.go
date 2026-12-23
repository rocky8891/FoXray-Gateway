package gateway

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"
)

func sameWarpBaseline(original, current M) bool {
	for _, k := range []string{"protocol", "masque_options", "override"} {
		if str(original[k]) != str(current[k]) {
			return false
		}
	}
	addr := warpComparisonAddress(original)
	return addr != "" && addr == warpComparisonAddress(current) && scoutProtocol(original) == scoutProtocol(current)
}

func (a *App) measureOfficialWarp(ctx context.Context, j *Job, target, protocol string, policy, baseline M) M {
	r := M{"endpoint": target, "probe_profile": scoutProbeProfile, "measured_at": now()}
	a.stage(j, "实际隧道质量验证 · "+target)
	child, cancel := context.WithTimeout(ctx, 12*time.Second)
	raw, err := a.runner.Run(child, []string{"ip", "netns", "exec", "foxray-warp", "ping", "-n", "-I", "CloudflareWARP", "-c", "5", "-W", "2", "-w", "10", "1.1.1.1"}, "")
	cancel()
	if err == nil {
		for key, value := range parseWarpPing(raw) {
			r[key] = value
		}
	}
	latency := a.warpLatency(ctx)
	applyScoutTrueLatency(r, latency)
	if yes(a.warpMonitorPolicy()["speed_enabled"]) && a.reserveWarpSpeed(5, policy) {
		applyScoutBandwidth(r, a.isolatedWarpProbeMode(ctx, "speed", true, 5))
	}
	a.invalidateWarp()
	current := a.warp()
	match := warpCandidateAddress(current) == target && scoutProtocol(current) == protocol
	if baseline != nil {
		match = sameWarpBaseline(baseline, current)
	}
	r["durable"] = match && r["rtt_ms"] != nil && r["loss_pct"] != nil && fullWarpHTTPS(r) && num(r["reuse_samples"]) == 2 && num(r["loss_pct"]) <= 20
	return r
}

func (a *App) verifyBestWarp(ctx context.Context, j *Job, protocol string, desired ...string) error {
	return a.verifyWarpSelection(ctx, j, protocol, nil, "", desired...)
}

func (a *App) verifyWarpSelection(ctx context.Context, j *Job, protocol string, expected M, originalEndpoint string, desired ...string) (result error) {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !a.warpOperate.TryLock() {
		return errors.New("已有 WARP 连接操作进行中，请稍后再验证")
	}
	defer a.warpOperate.Unlock()
	if err := a.verifyWarp(); err != nil {
		return err
	}
	a.invalidateWarp()
	original := a.warp()
	if !yes(original["connected"]) || scoutProtocol(original) != protocol {
		return errors.New("请先连接当前协议的隧道，再验证优选")
	}
	originalTarget := warpCandidateAddress(original)
	if expected == nil && j.Source != "automatic" {
		originalTarget = warpComparisonAddress(original)
	}
	if !endpointValid(originalTarget) {
		return errors.New("无法确认原端点，未进行切换")
	}
	fresh := a.scoutStatus()
	policy := obj(fresh["policy"])
	if expected != nil && (originalTarget != originalEndpoint || !reflect.DeepEqual(expected, policy)) {
		return errors.New("端点或策略已改变，未执行自动切换")
	}
	monitor := a.warpMonitorPolicy()
	mode := warpMode(policy)
	threshold := num(first(policy["improvement"], 10))
	canSwitch := func() bool {
		if ctx.Err() != nil || captureMaintenanceActive(a.base) || !reflect.DeepEqual(monitor, a.warpMonitorPolicy()) {
			return false
		}
		if j.Source != "automatic" {
			return true
		}
		live := obj(a.scoutStatus()["policy"])
		return a.monitorEnabled("warp", "latency") && yes(live["auto"]) && reflect.DeepEqual(policy, live) && a.moduleEnabled("warp")
	}
	if !canSwitch() {
		return errors.New("已取消自动切换")
	}
	candidates := []M{}
	for _, value := range arr(obj(fresh["collections"])[protocol]) {
		r := obj(value)
		if len(desired) > 0 && desired[0] != "" && str(r["endpoint"]) != desired[0] {
			continue
		}
		if str(r["endpoint"]) != originalTarget && warpEligible(r) && yes(r["eligible"]) {
			candidates = append(candidates, r)
		}
	}

	if len(candidates) > 3 {
		candidates = candidates[:3]
	}
	if len(candidates) == 0 {
		a.stage(j, "暂无分时验证达标的候选，原端点保持；请间隔至少 5 分钟复测")
		return nil
	}
	baseline := a.measureOfficialWarp(ctx, j, originalTarget, protocol, policy, original)
	useSpeed := mode != "stable" && warpFreshSpeed(baseline)
	if mode == "speed" && !useSpeed {
		return errors.New("当前端点没有有效带宽基线，保留原隧道")
	}
	scoreOf := func(m M) float64 {
		if useSpeed && !warpFreshSpeed(m) {
			return -1
		}
		return warpScore(m, mode, useSpeed)
	}
	if !yes(baseline["durable"]) {
		return errors.New("原隧道质量基线不完整，未开始切换；请先检查当前隧道")
	}

	bestTarget, bestScore := originalTarget, scoreOf(baseline)
	initialScore := bestScore
	a.jobDetail(j, fmt.Sprintf("原端点 %s；实际质量评分 %.1f", originalTarget, bestScore))

	keepBest, restoreNeeded := false, false
	beforeChange := func(old M) bool {
		if !canSwitch() || !sameWarpBaseline(original, old) {
			return false
		}
		restoreNeeded = true
		return true
	}
	defer func() {
		if keepBest || !restoreNeeded {
			return
		}
		restore, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		a.jobs.mu.RLock()
		message := j.Message
		a.jobs.mu.RUnlock()
		if err := a.restoreWarpConnection(restore, j, original); err != nil {
			a.jobDetail(j, "原隧道回退未确认："+err.Error())
			result = errors.New("优选已停止，原隧道恢复尚未确认，请检查实际 WARP 状态")
		} else {
			a.stage(j, message)
		}
	}()
	verified, attempted := 0, 0
	for i, candidate := range candidates {
		if !canSwitch() {
			return errors.New("优选已取消，正在恢复原隧道")
		}
		target := str(candidate["endpoint"])
		attempted++
		a.stage(j, fmt.Sprintf("验证官方端点 %d / %d · %s", i+1, len(candidates), target))
		if err := a.activateWarpLocked(ctx, j, protocol, target, beforeChange); err != nil {
			a.jobDetail(j, target+"："+err.Error())
			if !restoreNeeded {
				continue
			}
		} else {
			measured := a.measureOfficialWarp(ctx, j, target, protocol, policy, nil)
			if yes(measured["durable"]) {
				a.recordWarpOfficial(j, protocol, target, true)
				verified++
				score := scoreOf(measured)
				a.jobDetail(j, fmt.Sprintf("候选 %s；实际评分 %.1f", target, score))
				if score > bestScore {
					bestTarget, bestScore = target, score
				}
			} else {
				if ctx.Err() == nil {
					a.recordWarpOfficial(j, protocol, target, false)
				}
				a.jobDetail(j, "候选连接后质量校验未通过："+target)
			}
		}
		restore, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		err := a.restoreWarpConnection(restore, j, original)
		cancel()
		if err != nil {
			return errors.New("原隧道回退未确认，已停止后续候选测试")
		}
		restoreNeeded = false
		if !sameWarpBaseline(original, a.warp()) {
			return errors.New("已恢复原设置，但当前端点已变化或无法确认，已停止比较，请重新验证")
		}
		a.jobDetail(j, "本轮验证后已确认原端点连接恢复")
	}
	if attempted > 0 && verified == 0 {
		return errors.New("所有候选均未通过切换前预检或正式验证，原隧道保持")
	}
	if bestTarget != originalTarget && warpImprovement(initialScore, bestScore, threshold) && canSwitch() {
		if err := a.activateWarpLocked(ctx, j, protocol, bestTarget, beforeChange); err != nil {
			return err
		}
		confirmed := a.measureOfficialWarp(ctx, j, bestTarget, protocol, policy, nil)
		if yes(confirmed["durable"]) && warpImprovement(initialScore, scoreOf(confirmed), threshold) && canSwitch() {
			a.recordWarpOfficial(j, protocol, bestTarget, true)
			keepBest = true
			a.stage(j, fmt.Sprintf("已保留更优端点 %s；原评分 %.1f，新评分 %.1f", bestTarget, initialScore, scoreOf(confirmed)))
			return nil
		}
		if ctx.Err() == nil {
			a.recordWarpOfficial(j, protocol, bestTarget, yes(confirmed["durable"]))
		}
		a.jobDetail(j, "最终复测改善不足，恢复原设置")
	}
	a.stage(j, fmt.Sprintf("实际验证%d个候选，连接质量通过%d个；未达到设定的稳定改善比例，保留原设置", attempted, verified))
	return nil
}
