package gateway

import (
	"errors"
	"time"
)

// topologyDiagnosticState is intentionally in-memory. A temporary diagnostic
// window must never silently become a permanent collection policy after a
// restart.
type topologyDiagnosticState struct {
	started float64
	expires float64
	minutes int
	before  M
	last    M
}

func (a *App) topologyDiagnosticView() M {
	a.topologyDiagnosticMu.Lock()
	defer a.topologyDiagnosticMu.Unlock()
	if a.topologyDiagnostic == nil {
		return M{"active": false, "last": clone(a.topologyDiagnosticLast)}
	}
	s := a.topologyDiagnostic
	return M{"active": true, "started": s.started, "expires": s.expires, "minutes": s.minutes, "last": clone(s.last)}
}

func (a *App) startTopologyDiagnostic(minutes int) (M, error) {
	if a.readonly {
		return nil, errors.New("只读模式不能开启临时排障采集")
	}
	if minutes != 15 && minutes != 30 && minutes != 60 {
		return nil, errors.New("临时排障时长只能是 15、30 或 60 分钟")
	}
	a.topologyDiagnosticMu.Lock()
	if a.topologyDiagnostic != nil {
		a.topologyDiagnosticMu.Unlock()
		return nil, errors.New("已有临时排障采集正在运行")
	}
	before := a.monitorItemsSnapshot()
	a.topologyDiagnosticMu.Unlock()
	view := topologyView(before)
	if _, err := a.saveLiveTopology(M{"revision": view["revision"], "enabled": true, "dns": M{"enabled": true}, "proxy": M{"enabled": true}}); err != nil {
		return nil, err
	}
	started := now()
	state := &topologyDiagnosticState{started: started, expires: started + float64(minutes*60), minutes: minutes, before: before}
	a.topologyDiagnosticMu.Lock()
	// Recheck in case a concurrent request won the small commit window.
	if a.topologyDiagnostic != nil {
		a.topologyDiagnosticMu.Unlock()
		return nil, errors.New("已有临时排障采集正在运行")
	}
	a.topologyDiagnostic = state
	a.topologyDiagnosticMu.Unlock()
	go func() {
		timer := time.NewTimer(time.Duration(minutes) * time.Minute)
		defer timer.Stop()
		select {
		case <-timer.C:
			a.stopTopologyDiagnostic("临时排障时间到期，已恢复原设置")
		case <-a.ctx.Done():
		}
	}()
	return a.topologyDiagnosticView(), nil
}

func (a *App) stopTopologyDiagnostic(reason string) M {
	a.topologyDiagnosticMu.Lock()
	state := a.topologyDiagnostic
	if state == nil {
		a.topologyDiagnosticMu.Unlock()
		return M{"active": false}
	}
	// Remove the active marker before restoring so a reentrant status request
	// cannot report a running window after the policy has been restored.
	a.topologyDiagnostic = nil
	a.topologyDiagnosticMu.Unlock()

	before := topologyView(state.before)
	input := M{"enabled": before["enabled"], "dns": obj(before["dns"]), "proxy": obj(before["proxy"])}
	restoreErr := ""
	if _, err := a.saveLiveTopology(input); err != nil {
		restoreErr = err.Error()
	}
	report := a.topologyDiagnosticReport(state.started, now(), reason, restoreErr)
	a.topologyDiagnosticMu.Lock()
	state.last = report
	a.topologyDiagnosticLast = clone(report)
	a.topologyDiagnosticMu.Unlock()
	return M{"active": false, "report": report}
}

func (a *App) topologyDiagnosticReport(started, stopped float64, reason, restoreErr string) M {
	dns := a.dnsObservations.view(nil)
	proxy := a.proxyObservationView(nil)
	report := M{
		"started": started, "stopped": stopped, "reason": reason,
		"duration_seconds": max(0, stopped-started),
		"dns":              M{"retained": dns["retained"], "quality": dns["quality"], "collection": dns["collection"]},
		"proxy":            M{"retained": proxy["retained"], "quality": proxy["quality"], "collection": proxy["collection"]},
	}
	if restoreErr != "" {
		report["restore_error"] = restoreErr
	}
	return report
}
