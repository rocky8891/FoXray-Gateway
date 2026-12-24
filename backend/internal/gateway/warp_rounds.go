package gateway

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"
)

type warpRoundSchedule struct {
	protocol string
	plan     []warpRoundCandidate
	at       float64
}

// A finite manual job, not another automatic switching policy. Only small
// snapshots of the task are exposed via GET, never persisted with scout results.
func (a *App) warpScoutView() M {
	state := a.scoutStatus()
	delete(state, "round_task")
	mode := warpMode(obj(state["policy"]))
	for _, rows := range obj(state["collections"]) {
		for _, v := range arr(rows) {
			r := obj(v)
			r["can_complete_rounds"] = yes(state["latency_enabled"]) && pendingWarpRound(r, mode)
			r["prunable"] = warpCandidatePrunable(r, obj(state["current"]))
		}
	}
	a.jobs.mu.RLock()
	defer a.jobs.mu.RUnlock()
	for _, j := range a.jobs.items {
		if j.Group == "warp.rounds" && j.Status == "running" {
			state["round_task"] = M{"id": j.ID, "message": j.Message, "title": j.Title}
			if s := j.warpSchedule; s != nil {
				for _, v := range arr(obj(state["collections"])[s.protocol]) {
					r := obj(v)
					for _, c := range s.plan {
						if c.addr == r["endpoint"] && c.sample == num(r["true_latency_attempt_at"]) && c.tested == num(r["tested_at"]) {
							r["scheduled_round_at"] = s.at
						}
					}
				}
			}
			break
		}
	}
	return state
}

func (a *App) submitWarpRounds(action, protocol, target string, port int, options *warpDiscoveryOptions) (M, error) {
	background := a.warpBackground()
	if background == nil {
		return nil, errors.New("真连接延迟已关闭，仅支持手动单次检测")
	}
	if !a.warpEvaluation.TryLock() {
		return nil, errors.New("已有 WARP 优选或自动复测任务，请等待完成或取消后再试")
	}
	title := "WARP 智能优选与自动复测"
	if target != "" {
		title = "WARP 自动复测 · " + target
	}
	job, err := a.submitUI(action, title, "warp.rounds", func(parent context.Context, j *Job) error {
		defer a.warpEvaluation.Unlock()
		ctx, cancel := context.WithCancel(parent)
		defer cancel()
		stop := context.AfterFunc(background, cancel)
		defer stop()
		if background.Err() != nil {
			return errors.New("已关闭 WARP 延迟监控，自动复测已停止")
		}
		var err error
		if options != nil {
			err = a.discoverWarp(ctx, j, protocol, port, options)
		}
		if err == nil {
			err = a.completeWarpRounds(ctx, j, protocol, target, a.scanWarpTargetsLocked)
		}
		if background.Err() != nil {
			return errors.New("已关闭 WARP 延迟监控，自动复测已停止")
		}
		if parent.Err() != nil {
			return errors.New("已取消自动复测，保留已完成的检测结果")
		}
		return err
	})
	if err != nil {
		a.warpEvaluation.Unlock()
		return nil, err
	}
	return M{"ok": true, "id": job, "round_task": true}, nil
}

type warpRoundScan func(context.Context, *Job, []warpScanTarget, []string) error

type warpRoundCandidate struct {
	addr   string
	sample float64
	tested float64
	rounds int
	due    float64
}

func pendingWarpRound(r M, mode string) bool {
	rounds := int(num(r["verified_rounds"]))
	return !yes(r["current"]) && !yes(r["history_error"]) && rounds > 0 && rounds < warpRequiredRounds &&
		num(r["next_round_at"]) > 0 && endpointValid(str(r["endpoint"])) && warpEligible(r) && (mode != "speed" || warpFreshSpeed(r))
}

// The first selection is ranked; subsequent rounds can only shrink it.
// Refuse to revive a removed, replaced or failed candidate after waiting.
func warpRoundPlan(state M, protocol, target string, since float64, previous []warpRoundCandidate) []warpRoundCandidate {
	mode := warpMode(obj(state["policy"]))
	var plan []warpRoundCandidate
	rows := arr(obj(state["collections"])[protocol])
	if target == "" && previous == nil {
		pool := []any{}
		for _, v := range rows {
			r := obj(v)
			if num(r["true_latency_attempt_at"]) >= since && pendingWarpRound(r, mode) {
				pool = append(pool, v)
			}
		}
		sort.SliceStable(pool, func(i, j int) bool { return num(obj(pool[i])["quality_score"]) > num(obj(pool[j])["quality_score"]) })
		orderWarpChoices(pool, obj(state["policy"]))
		rows = pool
	}
	for _, v := range rows {
		r := obj(v)
		addr := str(r["endpoint"])
		sample := num(r["true_latency_attempt_at"])
		if target != "" && addr != target || sample < since || !pendingWarpRound(r, mode) {
			continue
		}
		rounds := int(num(r["verified_rounds"]))
		if previous != nil {
			progressed := false
			for _, old := range previous {
				if old.addr == addr && sample > old.sample && rounds > old.rounds {
					progressed = true
					break
				}
			}
			if !progressed {
				continue
			}
		}
		plan = append(plan, warpRoundCandidate{addr: addr, sample: sample, tested: num(r["tested_at"]), rounds: rounds, due: max(num(r["next_round_at"]), sample+warpRoundGap)})
		if len(plan) == 3 || target != "" {
			break
		}
	}
	return plan
}

func (a *App) waitWarpRound(ctx context.Context, j *Job, protocol string, plan []warpRoundCandidate) error {
	due := 0.
	round := warpRequiredRounds
	for _, r := range plan {
		due = max(due, r.due)
		round = min(round, r.rounds)
	}
	at := time.UnixMilli(int64(due*1000) + 1)
	label := fmt.Sprintf("%d 个候选", len(plan))
	if len(plan) == 1 {
		label = plan[0].addr
	}
	msg := fmt.Sprintf("%s · 分时验证 %d/%d · %s · %s 自动复测（北京时间）", warpProtocolTransport(protocol), round, warpRequiredRounds, label, at.In(time.FixedZone("CST", 8*3600)).Format("15:04:05"))
	a.jobs.mu.Lock()
	j.Message = msg
	j.warpSchedule = &warpRoundSchedule{protocol: protocol, plan: plan, at: due}
	a.jobs.mu.Unlock()
	defer func() {
		a.jobs.mu.Lock()
		j.warpSchedule = nil
		a.jobs.mu.Unlock()
	}()
	a.jobDetail(j, msg)
	timer := time.NewTimer(time.Until(at))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

func (a *App) runWarpRound(ctx context.Context, j *Job, protocol string, plan []warpRoundCandidate, scan warpRoundScan) ([]warpRoundCandidate, M, error) {
	if !a.scoutOperate.TryLock() {
		return nil, nil, errors.New("已有独立检测进行中，自动复测已停止")
	}
	defer a.scoutOperate.Unlock()
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	a.mu.RLock()
	stopped := a.warpDisabled
	a.mu.RUnlock()
	if stopped || !a.moduleEnabled("warp") || !a.monitorEnabled("warp", "latency") || captureMaintenanceActive(a.base) {
		return nil, nil, errors.New("WARP 已停用、暂停监控或正在维护，自动复测已停止")
	}
	state := a.scoutStatus()
	mode := warpMode(obj(state["policy"]))
	var targets []warpScanTarget
	var active []warpRoundCandidate
	for _, candidate := range plan {
		for _, v := range arr(obj(state["collections"])[protocol]) {
			r := obj(v)
			if str(r["endpoint"]) != candidate.addr || !pendingWarpRound(r, mode) || num(r["true_latency_attempt_at"]) != candidate.sample || num(r["tested_at"]) != candidate.tested ||
				num(r["verified_rounds"]) != float64(candidate.rounds) || max(num(r["next_round_at"]), candidate.due) > now() {
				continue
			}
			targets = append(targets, warpScanTarget{protocol: protocol, endpoint: candidate.addr})
			active = append(active, candidate)
			break
		}
	}
	if len(targets) == 0 {
		return nil, nil, errors.New("候选已变化或不再符合条件，已停止自动复测")
	}
	err := scan(ctx, j, targets, []string{"latency", "loss", "true_latency"})
	var partial *partialTaskError
	if err != nil && !errors.As(err, &partial) {
		return nil, nil, err
	}
	return active, a.scoutStatus(), nil
}

func (a *App) completeWarpRounds(ctx context.Context, j *Job, protocol, target string, scan warpRoundScan) error {
	since := j.Started
	if target != "" {
		since = 0
	}
	state := a.scoutStatus()
	plan := warpRoundPlan(state, protocol, target, since, nil)
	if len(plan) == 0 {
		if target != "" {
			return errors.New("该端点暂无可补齐的有效轮次，请先完成一次独立检测")
		}
		a.stage(j, "智能优选完成，无需补测或暂无符合自动复测条件的候选")
		return nil
	}
	total, passed := len(plan), 0
	for i := 1; i < warpRequiredRounds && len(plan) > 0; i++ {
		if err := a.waitWarpRound(ctx, j, protocol, plan); err != nil {
			return err
		}
		active, state, err := a.runWarpRound(ctx, j, protocol, plan, scan)
		if err != nil {
			return err
		}
		for _, v := range arr(obj(state["collections"])[protocol]) {
			r := obj(v)
			for _, old := range active {
				if str(r["endpoint"]) == old.addr && num(r["true_latency_attempt_at"]) > old.sample && yes(r["eligible"]) {
					passed++
					break
				}
			}
		}
		plan = warpRoundPlan(state, protocol, target, since, active)
	}
	message := fmt.Sprintf("自动复测完成，%d/%d 个候选达到三轮要求，未切换隧道", passed, total)
	a.stage(j, message)
	return taskCompletionError(passed, total, message)
}
