package gateway

import (
	"context"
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

type probeEvidence struct {
	mu    sync.Mutex
	flows map[string][2]float64
}

// The helper runs inside the WARP namespace. Only export the transport
// endpoints to the parent. No URL, request data or credentials are recorded.
func traceProbe(ctx context.Context) (context.Context, func(M) M) {
	var mu sync.Mutex
	sockets := []M{}
	trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
		mu.Lock()
		defer mu.Unlock()
		if len(sockets) < 16 && info.Conn.LocalAddr().Network() == "tcp" {
			sockets = append(sockets, M{"source": info.Conn.LocalAddr().String(), "destination": info.Conn.RemoteAddr().String(), "at": now()})
		}
	}}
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
		p.flows = make(map[string][2]float64)
	}
	for k, v := range p.flows {
		if stamp-v[1] > 65 {
			delete(p.flows, k)
		}
	}
	for _, item := range arr(r["_probe_flows"]) {
		v := obj(item)
		start := num(v["at"])
		if start > stamp || stamp-start > 190 || len(p.flows) >= 256 {
			continue
		}
		key := socketMetadataKey("tcp", str(v["source"]), str(v["destination"]))
		p.flows[key] = [2]float64{start, stamp}
	}
	delete(r, "_probe_flows")
}
func (p *probeEvidence) annotate(rows []M, stamp float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range rows {
		if r["module"] != "warp" || r["protocol"] != "tcp" || yes(r["_deferred"]) {
			continue
		}
		key := flowKey(r)
		window, ok := p.flows[key]
		if !ok {
			continue
		}
		last := num(r["last_packet"])
		if stamp-window[1] > 65 || last > window[1]+1 {
			delete(p.flows, key)
			continue
		}
		if last >= window[0]-1 {
			r["system_probe"] = true
		}
	}
}
