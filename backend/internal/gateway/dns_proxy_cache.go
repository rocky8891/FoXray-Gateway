package gateway

import (
	"context"
	"encoding/binary"
	"slices"
	"strings"
	"time"
)

const (
	proxyCacheLimit  = 2048
	proxyStaleWindow = 5 * time.Minute
	proxyStaleTTL    = 30
)

// One cache per listener, protected by LANResolver.mu. Policy changes and
// listener stops drop both indexes. Only the leader closes its own channel.
type proxyAnswerCache struct {
	entries             map[proxyQueryKey]*proxyCachedReply
	flights             map[proxyQueryKey]*proxyQueryFlight
	hits, stale, merged uint64
}

type proxyQueryKey struct {
	policy                      *dnsRuntimePolicy
	action, mode, servers, wire string
}
type proxyQueryFlight struct {
	key   proxyQueryKey
	done  chan struct{}
	reply []byte
	retry bool
	stale bool
}
type proxyCachedReply struct {
	raw             []byte
	ttls            []int
	stored, expires time.Time
}

// Plain IN questions and empty EDNS(0) only. Never cache client-specific
// EDNS options, TSIG, SIG(0), DNSSEC queries or additional answer data.
func proxyPlainTail(raw []byte, pos int) bool {
	n := binary.BigEndian.Uint16(raw[10:])
	tail := raw[pos:]
	return (n == 0 && len(tail) == 0) || (n == 1 && len(tail) == 11 && tail[0] == 0 &&
		binary.BigEndian.Uint16(tail[1:]) == 41 && binary.BigEndian.Uint32(tail[5:]) == 0 && binary.BigEndian.Uint16(tail[9:]) == 0)
}

func (d *LANResolver) proxyCurrentLocked(ctx context.Context, generation uint64) bool {
	w := d.app.dnsWorker
	return generation == d.policyGeneration && (w == nil || w.policy.Load() == ctx.Value(dnsPolicyKey{}))
}

func noteProxyReuse(ctx context.Context, action, source string) {
	if row := dnsQueryObservationFrom(ctx); row != nil {
		row.FinalAction = action
		row.Fallback = row.Fallback || row.InitialAction != action
		row.Upstream = source
		row.ExpectedExit = source
		row.ExitBasis = "复用同一代理策略下的应答"
	}
}

func (d *LANResolver) beginProxyQuery(ctx context.Context, generation uint64, action string, servers []string, raw []byte, q dnsQuestion) (*proxyQueryFlight, []byte) {
	if ctx.Value(dnsDiagnosticTraceKey{}) != nil || q.class != 1 || q.name == "" || len(raw) > 512 ||
		raw[2]&0xfe != 0 || raw[3]&^byte(0x20) != 0 || binary.BigEndian.Uint32(raw[6:]) != 0 || !proxyPlainTail(raw, q.end) {
		return nil, nil
	}
	// No compressed QNAME in a single-question request. In particular it must
	// not point into the transaction ID, the only bytes omitted from the key.
	for pos := 12; pos < q.end-4; {
		if raw[pos] > 63 {
			return nil, nil
		}
		pos += int(raw[pos]) + 1
	}
	// The worker publishes the new policy before invalidating listeners.
	// Fence both replies and in-flight lookups during that interval.
	policy, _ := ctx.Value(dnsPolicyKey{}).(*dnsRuntimePolicy)
	key := proxyQueryKey{policy, action, dnsTransportModeFromContext(ctx), strings.Join(servers, ","), string(raw[2:])}
	for {
		d.mu.Lock()
		if !d.proxyCurrentLocked(ctx, generation) || ctx.Err() != nil {
			d.mu.Unlock()
			return nil, dnsErrorReply(raw, 2, false)
		}
		c := &d.proxyCache
		now := time.Now()
		if e := c.entries[key]; e != nil {
			if now.Before(e.expires) {
				c.hits++
				d.answers++
				d.mu.Unlock()
				noteProxyReuse(ctx, action, "代理 DNS 缓存")
				return nil, e.answer(raw, now, false)
			}
			if !now.Before(e.expires.Add(proxyStaleWindow)) {
				delete(c.entries, key)
			}
		}
		f := c.flights[key]
		if f == nil {
			if c.flights == nil {
				c.flights = make(map[proxyQueryKey]*proxyQueryFlight)
			}
			f = &proxyQueryFlight{key: key, done: make(chan struct{})}
			c.flights[key] = f
			d.mu.Unlock()
			return f, nil
		}
		c.merged++
		d.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, dnsErrorReply(raw, 2, false)
		case <-f.done:
		}
		// A short-lived leader cannot cancel other clients.
		if f.retry {
			continue
		}
		d.mu.Lock()
		if !d.proxyCurrentLocked(ctx, generation) || ctx.Err() != nil {
			d.mu.Unlock()
			return nil, dnsErrorReply(raw, 2, false)
		}
		if f.reply[3]&15 != 2 {
			d.answers++
		}
		d.mu.Unlock()
		source := "代理 DNS 合并查询"
		if f.stale {
			source = "代理 DNS 合并查询（过期兜底）"
		}
		noteProxyReuse(ctx, action, source)
		out := slices.Clone(f.reply)
		copy(out[:2], raw[:2])
		return nil, out
	}
}

// Runs after finishProxy, so a stale reply never masquerades as recovery.
func (d *LANResolver) endProxyQuery(ctx context.Context, generation uint64, f *proxyQueryFlight, raw, reply []byte, refused bool) []byte {
	now := time.Now()
	entry := newProxyCachedReply(raw, reply, now)
	d.mu.Lock()
	defer d.mu.Unlock()
	defer close(f.done)
	c := &d.proxyCache
	if c.flights[f.key] != f || !d.proxyCurrentLocked(ctx, generation) {
		f.retry = true
		return dnsErrorReply(raw, 2, false)
	}
	delete(c.flights, f.key)
	if (ctx.Err() != nil && context.Cause(ctx) != errSystemDNSBudget) || len(reply) < 12 {
		f.retry = true
		return dnsErrorReply(raw, 2, false)
	}
	switch {
	case entry != nil:
		if c.entries == nil {
			c.entries = make(map[proxyQueryKey]*proxyCachedReply)
		}
		if len(c.entries) >= proxyCacheLimit && c.entries[f.key] == nil {
			// Bounded eviction without a scan or background timer.
			for k := range c.entries {
				delete(c.entries, k)
				break
			}
		}
		c.entries[f.key] = entry
	case refused || reply[3]&15 != 2:
		// Never resurrect a deleted, refused or newly uncacheable answer.
		delete(c.entries, f.key)
	default:
		if e := c.entries[f.key]; e != nil && !now.Before(e.expires) && now.Before(e.expires.Add(proxyStaleWindow)) {
			reply = e.answer(raw, now, true)
			c.stale++
			d.answers++
			f.stale = true
			noteProxyReuse(ctx, f.key.action, "代理 DNS 过期兜底")
		}
	}
	f.reply = slices.Clone(reply)
	return reply
}

// Accept a complete, ordered CNAME chain ending in the requested A or
// AAAA records. Track every TTL, never the OPT flags. No authority section.
func newProxyCachedReply(query, reply []byte, now time.Time) *proxyCachedReply {
	if len(reply) > 4096 || !validDNSReply(query, reply) || reply[2]&2 != 0 || reply[3]&0x4f != 0 ||
		binary.BigEndian.Uint16(reply[8:]) != 0 {
		return nil
	}
	q, _ := parseDNSQuestion(reply)
	if q.end > len(query) || !slices.Equal(query[12:q.end], reply[12:q.end]) {
		return nil
	}
	count := int(binary.BigEndian.Uint16(reply[6:]))
	if count == 0 || count > 128 || (q.kind != 1 && q.kind != 28) || q.class != 1 {
		return nil
	}
	pos := q.end
	owner := q.name
	seen := map[string]bool{owner: true}
	hasIP := false
	ttl := uint32(1<<31 - 1)
	offsets := make([]int, 0, count)
	for range count {
		name, end, err := dnsName(reply, pos)
		if err != nil || name != owner || end+10 > len(reply) || binary.BigEndian.Uint16(reply[end+2:]) != 1 {
			return nil
		}
		length := int(binary.BigEndian.Uint16(reply[end+8:]))
		pos = end + 10 + length
		if pos > len(reply) {
			return nil
		}
		value := binary.BigEndian.Uint32(reply[end+4:])
		if value == 0 || value >= 1<<31 {
			return nil
		}
		ttl = min(ttl, value)
		offsets = append(offsets, end+4)
		switch binary.BigEndian.Uint16(reply[end:]) {
		case 5:
			target, next, err := dnsName(reply, end+10)
			if hasIP || err != nil || next != pos || target == "" || seen[target] {
				return nil
			}
			owner = target
			seen[target] = true
		case q.kind:
			if (q.kind == 1 && length != 4) || (q.kind == 28 && length != 16) {
				return nil
			}
			hasIP = true
		default:
			return nil
		}
	}
	if !hasIP || !proxyPlainTail(reply, pos) {
		return nil
	}
	return &proxyCachedReply{slices.Clone(reply), offsets, now, now.Add(time.Duration(ttl) * time.Second)}
}

func (e *proxyCachedReply) answer(query []byte, now time.Time, stale bool) []byte {
	out := slices.Clone(e.raw)
	copy(out[:2], query[:2])
	age := uint32(now.Sub(e.stored) / time.Second)
	for _, offset := range e.ttls {
		ttl := binary.BigEndian.Uint32(out[offset:])
		if stale {
			out[3] &^= 0x20 // AD cannot be asserted for stale data.
			ttl = min(proxyStaleTTL, uint32((e.expires.Add(proxyStaleWindow).Sub(now))/time.Second))
		} else {
			ttl -= age
		}
		binary.BigEndian.PutUint32(out[offset:], ttl)
	}
	return out
}
