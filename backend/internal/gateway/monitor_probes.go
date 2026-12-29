package gateway

import (
	"context"
	"net"
	"net/http/httptrace"
	"sync"
	"time"
)

// Advance on the planned grid. Skip missed slots rather than dispatching a burst.
func nextMonitorSlot(planned, at time.Time, period time.Duration) time.Time {
	if period <= 0 {
		period = time.Second
	}
	if planned.IsZero() {
		return at.Add(period)
	}
	if planned.After(at) {
		return planned
	}
	return planned.Add((at.Sub(planned)/period + 1) * period)
}

type probeSocket struct {
	start, end float64
	kind       string
}
type probeTraceKey struct{}
type probeEvidence struct {
	mu    sync.Mutex
	flows map[string]probeSocket
}

// The helper runs inside the WARP namespace. Only export the transport
// endpoints to the parent. No URL, request data or credentials are recorded.
func traceProbe(ctx context.Context, kinds ...string) (context.Context, func(M) M) {
	var mu sync.Mutex
	sockets := []M{}
	kind := "延迟检测"
	if len(kinds) > 0 && kinds[0] == "speed" {
		kind = "速度检测"
	}
	record := func(c net.Conn, purpose string) {
		mu.Lock()
		defer mu.Unlock()
		if len(sockets) < 16 {
			sockets = append(sockets, M{"protocol": c.LocalAddr().Network(), "source": c.LocalAddr().String(), "destination": c.RemoteAddr().String(), "at": now(), "kind": purpose})
		}
	}
	ctx = context.WithValue(ctx, probeTraceKey{}, func(c net.Conn) { record(c, "域名解析") })
	trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) { record(info.Conn, kind) }}
	return httptrace.WithClientTrace(ctx, trace), func(r M) M {
		mu.Lock()
		defer mu.Unlock()
		r["_probe_flows"] = sockets
		return r
	}
}

func (p *probeEvidence) take(r M, stamp float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.flows == nil {
		p.flows = make(map[string]probeSocket)
	}
	for k, v := range p.flows {
		if stamp-v.end > 65 {
			delete(p.flows, k)
		}
	}
	for _, item := range arr(r["_probe_flows"]) {
		v := obj(item)
		start := num(v["at"])
		if start > stamp || stamp-start > 190 || len(p.flows) >= 256 {
			continue
		}
		proto := firstNonempty(str(v["protocol"]), "tcp")
		kind := firstNonempty(str(v["kind"]), "延迟检测")
		if (proto != "tcp" && proto != "udp") || (proto == "udp" && kind != "域名解析") || (kind != "延迟检测" && kind != "速度检测" && kind != "域名解析") {
			continue
		}
		key := socketMetadataKey(proto, str(v["source"]), str(v["destination"]))
		if prior, ok := p.flows[key]; ok && prior.kind == kind && prior.end == stamp {
			start = min(start, prior.start)
		}
		p.flows[key] = probeSocket{start, stamp, kind}
	}
	delete(r, "_probe_flows")
}
func (p *probeEvidence) annotate(rows []M, stamp float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range rows {
		if r["module"] != "warp" || yes(r["_deferred"]) {
			continue
		}
		key := flowKey(r)
		window, ok := p.flows[key]
		if !ok {
			continue
		}
		last := num(r["last_packet"])
		if stamp-window.end > 65 || last > window.end+1 {
			delete(p.flows, key)
			continue
		}
		if last >= window.start-1 {
			r["system_probe"], r["probe_kind"] = true, window.kind
		}
	}
}
