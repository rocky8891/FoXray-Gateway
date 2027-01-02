package gateway

import (
	"context"
	"encoding/binary"
	"net/netip"
	"strings"
	"time"
)

// All guard state is protected by LANResolver.mu. Per-listener isolation
// keeps the WARP direct dialer separate from the smart DNS bypass dialer.
const directDNSLimit = 24
const directDNSFailures = 2
const directCacheLimit = 2048

// A worker publishes the new policy before invalidating the listeners.
// Scope both the flight group and the answer to that exact snapshot.
type directGroupKey struct {
	policy        *dnsRuntimePolicy
	mode, servers string
}

type directCacheKey struct {
	group directGroupKey
	wire  string
}

type dnsDirectGuard struct {
	lookups, stale                                    uint64
	entries                                           map[directCacheKey]*dnsCachedReply
	cacheHits                                         uint64
	groups                                            map[directGroupKey]*directGroup
	inflight, peak                                    int
	trips, recovered, probes, merged, limited, paused uint64
	lastProbeMS                                       float64
	lastRecovery                                      int64
}
type directGroup struct {
	flights  map[string]*directFlight
	failures int
	cancel   context.CancelFunc
}
type directFlight struct {
	done            chan struct{}
	reply           []byte
	attempts        []dnsQueryAttempt
	retry, fallback bool
}

func (d *LANResolver) clearDirectLocked() {
	for _, g := range d.direct.groups {
		if g.cancel != nil {
			g.cancel()
		}
	}
	d.direct.groups = nil
	d.direct.entries = nil
}
func (s *dnsDirectGuard) statusLocked() M {
	open := 0
	for _, g := range s.groups {
		if g.cancel != nil {
			open++
		}
	}
	return M{"cache_lookups": s.lookups, "stale_hits": s.stale, "cache_hits": s.cacheHits, "cache_entries": len(s.entries),
		"open": open, "inflight": s.inflight, "peak_inflight": s.peak, "trips": s.trips, "probes": s.probes, "recovered": s.recovered, "merged": s.merged, "rejected_limit": s.limited, "rejected_open": s.paused, "last_probe_ms": s.lastProbeMS, "last_recovery_unix": s.lastRecovery}
}

// Never circuit-break local DNS, including a mixed public/private list.
func publicDNSGroup(servers []string) bool {
	if len(servers) == 0 {
		return false
	}
	for _, server := range servers {
		ip, err := netip.ParseAddr(server)
		if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || (ip.Is4() && ip.As4()[0] == 100 && ip.As4()[1]&0xc0 == 64) {
			return false
		}
	}
	return true
}
func (d *LANResolver) directTimeout(mode string) time.Duration {
	if d.warpHost {
		return 2500 * time.Millisecond
	}
	if mode == "tcp_prefer" {
		return 1500 * time.Millisecond
	}
	return 900 * time.Millisecond
}
func (d *LANResolver) exchangeDirect(ctx context.Context, server string, raw []byte) ([]byte, error) {
	if d.warpHost {
		return exchangeWarpDNS(dnsTraceAction(ctx, "direct"), directDialer(), server, raw)
	}
	return d.exchange(ctx, "direct", server, raw)
}

// The boolean grants permission to continue with an already authorized
// fallback. Local saturation or cancellation must never redirect a query.
func (d *LANResolver) queryDirect(ctx context.Context, generation uint64, servers []string, raw []byte) ([]byte, bool) {
	mode := dnsTransportModeFromContext(ctx)
	policy, _ := ctx.Value(dnsPolicyKey{}).(*dnsRuntimePolicy)
	key := directGroupKey{policy, mode, strings.Join(servers, ",")}
	// Keep flags, question case, QTYPE, EDNS options and any additional data.
	// Only one optional EDNS OPT record is shareable, never TSIG or SIG(0).
	question, err := parseDNSQuestion(raw)
	if err != nil {
		return nil, false
	}
	tail := raw[question.end:]
	additional := binary.BigEndian.Uint16(raw[10:])
	standard := additional == 0 && len(tail) == 0
	opt := additional == 1 && len(tail) >= 11 && tail[0] == 0 && binary.BigEndian.Uint16(tail[1:]) == 41 && int(binary.BigEndian.Uint16(tail[9:])) == len(tail)-11
	share := ctx.Value(dnsDiagnosticTraceKey{}) == nil && question.class == 1 && binary.BigEndian.Uint32(raw[6:]) == 0 && (standard || opt)
	wire := string(raw[2:])
	cacheKey := directCacheKey{key, wire}
	options := d.cacheConfig(d.requestPolicy(ctx)).Direct
	counted := false
	cacheable := options.Enabled && !d.warpHost && (question.kind == 1 || question.kind == 28) && cacheableDNSQuery(ctx, raw, question)
	for {
		d.mu.Lock()
		if !d.policyCurrentLocked(ctx, generation) || ctx.Err() != nil {
			d.mu.Unlock()
			return nil, false
		}
		s := &d.direct
		epoch := d.cacheEpoch
		// Local hits need no upstream slots and cannot close an open circuit.
		if cacheable {
			if !counted {
				s.lookups++
				counted = true
			}
			if entry := s.entries[cacheKey]; entry != nil {
				now := time.Now()
				if now.Before(entry.expires) {
					s.cacheHits++
					d.mu.Unlock()
					if row := dnsQueryObservationFrom(ctx); row != nil {
						row.DirectCacheHit = true
						row.FinalAction = "direct"
						row.Upstream = "直连 DNS 缓存"
					}
					return entry.answer(raw, now, false), false
				}
				if !entry.canServeStale(now) {
					delete(s.entries, cacheKey)
				}
			}
		}
		if s.groups == nil {
			s.groups = map[directGroupKey]*directGroup{}
		}
		g := s.groups[key]
		if g != nil && g.cancel != nil {
			s.paused++
			if cacheable {
				if stale := s.staleAnswer(ctx, cacheKey, raw); stale != nil {
					d.mu.Unlock()
					return stale, false
				}
			}
			d.mu.Unlock()
			dnsTraceStage(ctx, "直连 DNS 上游组暂停，等待恢复探测")
			return nil, true
		}
		if g != nil && share {
			if f := g.flights[wire]; f != nil {
				s.merged++
				d.mu.Unlock()
				select {
				case <-ctx.Done():
					return nil, false
				case <-f.done:
				}
				d.mu.Lock()
				current := d.policyCurrentLocked(ctx, generation)
				d.mu.Unlock()
				if !current || ctx.Err() != nil {
					return nil, false
				}
				if f.retry {
					continue
				}
				if row := dnsQueryObservationFrom(ctx); row != nil {
					row.Attempts = append(row.Attempts, f.attempts...)
					row.FinalAction = "direct"
					if f.reply != nil && len(f.attempts) > 0 {
						row.Upstream = f.attempts[len(f.attempts)-1].Server
					}
				}
				if f.reply == nil {
					return nil, f.fallback
				}
				reply := append([]byte(nil), f.reply...)
				copy(reply[:2], raw[:2])
				return reply, false
			}
		}
		if s.inflight >= directDNSLimit {
			s.limited++
			d.mu.Unlock()
			dnsTraceStage(ctx, "直连 DNS 并发已满")
			return nil, false
		}
		if g == nil {
			g = &directGroup{flights: map[string]*directFlight{}}
			s.groups[key] = g
		}
		f := &directFlight{done: make(chan struct{})}
		if share {
			g.flights[wire] = f
		}
		s.inflight++
		s.peak = max(s.peak, s.inflight)
		ordered := make([]string, 0, len(servers))
		var cooling []string
		now := time.Now()
		for _, server := range servers {
			if now.Before(d.cooldown["direct|"+server]) {
				cooling = append(cooling, server)
			} else {
				ordered = append(ordered, server)
			}
		}
		d.mu.Unlock()
		reply, answered, complete := d.tryDirect(ctx, generation, append(ordered, cooling...), raw, mode)
		var entry *dnsCachedReply
		if cacheable && reply != nil {
			entry = options.prepare(raw, reply, time.Now())
		}
		d.mu.Lock()
		s.inflight--
		if share {
			delete(g.flights, wire)
		}
		current := s.groups[key] == g && d.policyCurrentLocked(ctx, generation)
		if !current || ctx.Err() != nil {
			f.retry = true
			reply = nil
		} else {
			if cacheable && epoch == d.cacheEpoch {
				if entry != nil {
					s.entries = storeDNSReply(s.entries, cacheKey, entry, options.Capacity)
					reply = append([]byte(nil), entry.raw...)
				} else if reply != nil || answered {
					delete(s.entries, cacheKey)
				} else if complete {
					reply = s.staleAnswer(ctx, cacheKey, raw)
				}
			}
			f.fallback = reply == nil
			if row := dnsQueryObservationFrom(ctx); row != nil {
				f.attempts = append([]dnsQueryAttempt(nil), row.Attempts...)
			}
			if share && reply != nil {
				f.reply = append([]byte(nil), reply...)
			}
			if g.cancel == nil {
				if answered {
					g.failures = 0
				} else if complete {
					g.failures++
					if g.failures >= directDNSFailures {
						probe, cancel := context.WithCancel(d.app.ctx)
						g.cancel = cancel
						s.trips++
						go d.probeDirect(probe, key, g, servers, mode)
					}
				}
			}
		}
		close(f.done)
		d.mu.Unlock()
		return reply, f.fallback
	}
}

type directAttempt struct {
	server                         string
	reply                          []byte
	valid, good, timeout, canceled bool
	row                            dnsQueryObservation
}

func (d *LANResolver) directAttempt(ctx context.Context, server string, raw []byte, mode string) directAttempt {
	a := directAttempt{server: server}
	if dnsQueryObservationFrom(ctx) != nil {
		ctx = context.WithValue(ctx, dnsObservationContextKey{}, &a.row)
	}
	child, cancel := context.WithTimeout(ctx, d.directTimeout(mode))
	defer cancel()
	start := time.Now()
	reply, err := d.exchangeDirect(child, server, raw)
	a.valid = err == nil && validDNSReply(raw, reply)
	a.good = a.valid && reply[3]&15 != 2 && reply[3]&15 != 5
	if a.good {
		a.reply = reply
	}
	a.timeout = !a.valid && (child.Err() == context.DeadlineExceeded || time.Since(start) >= d.directTimeout(mode)*9/10)
	a.canceled = ctx.Err() != nil
	if len(a.row.Attempts) == 0 {
		dnsObserveAttempt(child, "direct", server, "udp", start, reply, err, a.valid)
	}
	return a
}

// Keep the primary exclusive. Only after an actual timeout overlap a
// pair of backups. Drain both calls before releasing the group budget.
func (d *LANResolver) directRound(ctx context.Context, servers []string, raw []byte, mode string) []directAttempt {
	if len(servers) == 1 {
		dnsTraceAttempt(ctx, "direct", servers[0])
		return []directAttempt{d.directAttempt(ctx, servers[0], raw, mode)}
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan directAttempt, 2)
	for _, s := range servers {
		go func() { done <- d.directAttempt(child, s, raw, mode) }()
	}
	first := <-done
	if first.good {
		cancel()
	}
	return []directAttempt{first, <-done}
}

func (d *LANResolver) tryDirect(ctx context.Context, generation uint64, servers []string, raw []byte, mode string) ([]byte, bool, bool) {
	answered := false
	width := 1
	for i := 0; i < len(servers); {
		if ctx.Err() != nil {
			return nil, answered, false
		}
		end := min(i+width, len(servers))
		results := d.directRound(ctx, servers[i:end], raw, mode)
		for _, a := range results {
			if a.canceled {
				continue
			}
			if row := dnsQueryObservationFrom(ctx); row != nil {
				row.Attempts = append(row.Attempts, a.row.Attempts...)
				row.FinalAction = "direct"
				if a.good {
					row.Upstream = a.row.Upstream
				}
			}
			answered = answered || a.valid
			d.mu.Lock()
			if generation != d.policyGeneration || ctx.Err() != nil {
				d.mu.Unlock()
				return nil, answered, false
			}
			if a.good {
				delete(d.cooldown, "direct|"+a.server)
				if i > 0 {
					d.failovers++
				}
			} else {
				d.cooldown["direct|"+a.server] = time.Now().Add(30 * time.Second)
			}
			d.mu.Unlock()
			if a.good {
				if trace, ok := ctx.Value(dnsDiagnosticTraceKey{}).(*dnsDiagnosticTrace); ok {
					trace.mu.Lock()
					trace.success = len(trace.flows) - 1
					trace.mu.Unlock()
				}
				return a.reply, true, true
			}
			if a.timeout && ctx.Value(dnsDiagnosticTraceKey{}) == nil {
				width = 2
			}
		}
		i = end
	}
	return nil, answered, true
}
func (d *LANResolver) probeDirect(ctx context.Context, key directGroupKey, g *directGroup, servers []string, mode string) {
	delay := 2 * time.Second
	next := 0
	for {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		d.mu.Lock()
		s := &d.direct
		if ctx.Err() != nil || s.groups[key] != g {
			d.mu.Unlock()
			return
		}
		if s.inflight >= directDNSLimit {
			d.mu.Unlock()
			continue
		}
		s.inflight++
		s.peak = max(s.peak, s.inflight)
		s.probes++
		d.mu.Unlock()
		q := dnsRecoveryQuestion()
		server := servers[next]
		start := time.Now()
		child, cancel := context.WithTimeout(withDNSTransportMode(ctx, mode), d.directTimeout(mode))
		reply, err := d.exchangeDirect(child, server, q)
		healthy := err == nil && child.Err() == nil && validProxyProbe(q, reply)
		cancel()
		d.mu.Lock()
		s.inflight--
		if ctx.Err() != nil || s.groups[key] != g {
			d.mu.Unlock()
			return
		}
		s.lastProbeMS = float64(time.Since(start).Microseconds()) / 1000
		if healthy {
			g.cancel()
			delete(s.groups, key)
			delete(d.cooldown, "direct|"+server)
			s.recovered++
			s.lastRecovery = time.Now().Unix()
			d.mu.Unlock()
			return
		}
		d.mu.Unlock()
		next = (next + 1) % len(servers)
		delay = min(2*delay, 12*time.Second)
	}
}
