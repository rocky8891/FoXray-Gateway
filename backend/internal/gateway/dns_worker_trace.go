package gateway

import (
	"strconv"
	"time"
)

type dnsTraceWire struct {
	Stages          []string
	Flows, Attempts []any
	Success         int
}

func (t *dnsDiagnosticTrace) expect(network, source, target string) {
	if t.routes != nil {
		t.routes.expectProbe(network, source, target)
	}
	if t.remote != nil {
		_, _ = dnsCall(t.remote.ctx, t.remote.base, true, dnsMessage{Action: "expect", Network: network, Source: source, Target: target}, 200*time.Millisecond)
	}
}
func (t *dnsDiagnosticTrace) identity() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.traceID == "" {
		t.traceID = strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return t.traceID
}
func (t *dnsDiagnosticTrace) wire() *dnsTraceWire {
	t.mu.Lock()
	defer t.mu.Unlock()
	return &dnsTraceWire{append([]string(nil), t.stages...), append([]any(nil), t.flows...), append([]any(nil), t.attempts...), t.success}
}
func (t *dnsDiagnosticTrace) merge(x *dnsTraceWire) {
	if x == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if x.Success >= 0 && x.Success < len(x.Flows) {
		t.success = len(t.flows) + x.Success
	}
	t.stages = append(t.stages, x.Stages...)
	t.attempts = append(t.attempts, x.Attempts...)
	t.flows = append(t.flows, x.Flows...)
}
func (a *App) finishRemoteTrace(t *dnsDiagnosticTrace, action string) {
	if a.dnsControl == nil {
		return
	}
	t.mu.Lock()
	id := t.traceID
	t.mu.Unlock()
	if id == "" {
		return
	}
	r, e := dnsCall(a.ctx, a.base, false, dnsMessage{Action: action, TraceID: id}, time.Second)
	if e == nil && action == "trace-result" {
		t.merge(r.Trace)
	}
}
func (a *App) expireDNSTraces() {
	a.dnsProbeMu.Lock()
	defer a.dnsProbeMu.Unlock()
	for k, t := range a.dnsProbes {
		if time.Now().After(t.expires) {
			delete(a.dnsProbes, k)
		}
	}
}
func (a *App) workerTrace(m dnsMessage) dnsResult {
	if m.TraceID == "" || len(m.TraceID) > 64 || len(m.TraceKey) > 1024 {
		return dnsResult{}
	}
	a.dnsProbeMu.Lock()
	defer a.dnsProbeMu.Unlock()
	var found *dnsDiagnosticTrace
	for k, t := range a.dnsProbes {
		if t.traceID == m.TraceID {
			found = t
			if m.Action == "trace-end" {
				delete(a.dnsProbes, k)
			}
		}
	}
	if m.Action == "trace-start" {
		if len(a.dnsProbes) >= 128 || m.TraceKey == "" {
			return dnsResult{}
		}
		if a.dnsProbes == nil {
			a.dnsProbes = map[string]*dnsDiagnosticTrace{}
		}
		if found == nil {
			found = &dnsDiagnosticTrace{remote: a, traceID: m.TraceID, success: -1, expires: time.Now().Add(30 * time.Second)}
		}
		a.dnsProbes[m.TraceKey] = found
	}
	if found != nil && m.Action == "trace-result" {
		return dnsResult{OK: true, Trace: found.wire()}
	}
	return dnsResult{OK: true}
}
