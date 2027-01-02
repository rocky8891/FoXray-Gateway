package gateway

import (
	"context"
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
	lookups             uint64
	entries             map[proxyQueryKey]*dnsCachedReply
	flights             map[proxyQueryKey]*proxyQueryFlight
	hits, stale, merged uint64
}

type proxyQueryKey struct {
	policy                      *dnsRuntimePolicy
	action, mode, servers, wire string
}
type proxyQueryFlight struct {
	options dnsCacheOptions
	epoch   uint64
	key     proxyQueryKey
	done    chan struct{}
	reply   []byte
	retry   bool
	stale   bool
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
	if !cacheableDNSQuery(ctx, raw, q) {
		return nil, nil
	}
	// The worker publishes the new policy before invalidating listeners.
	// Fence both replies and in-flight lookups during that interval.
	policy, _ := ctx.Value(dnsPolicyKey{}).(*dnsRuntimePolicy)
	options := d.cacheConfig(d.requestPolicy(ctx)).Proxy
	if q.kind != 1 && q.kind != 28 {
		options.Enabled = false
	}
	counted := false
	key := proxyQueryKey{policy, action, dnsTransportModeFromContext(ctx), strings.Join(servers, ","), string(raw[2:])}
	for {
		d.mu.Lock()
		if !d.policyCurrentLocked(ctx, generation) || ctx.Err() != nil {
			d.mu.Unlock()
			return nil, dnsErrorReply(raw, 2, false)
		}
		c := &d.proxyCache
		now := time.Now()
		if options.Enabled && !counted {
			c.lookups++
			counted = true
		}
		if e := c.entries[key]; options.Enabled && e != nil {
			if now.Before(e.expires) {
				c.hits++
				d.answers++
				d.mu.Unlock()
				noteProxyReuse(ctx, action, "代理 DNS 缓存")
				return nil, e.answer(raw, now, false)
			}
			if !e.canServeStale(now) {
				delete(c.entries, key)
			}
		}
		f := c.flights[key]
		if f == nil {
			if c.flights == nil {
				c.flights = make(map[proxyQueryKey]*proxyQueryFlight)
			}
			f = &proxyQueryFlight{options: options, epoch: d.cacheEpoch, key: key, done: make(chan struct{})}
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
		if !d.policyCurrentLocked(ctx, generation) || ctx.Err() != nil {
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
	entry := f.options.prepare(raw, reply, now)
	d.mu.Lock()
	defer d.mu.Unlock()
	defer close(f.done)
	c := &d.proxyCache
	if c.flights[f.key] != f || !d.policyCurrentLocked(ctx, generation) {
		f.retry = true
		return dnsErrorReply(raw, 2, false)
	}
	delete(c.flights, f.key)
	if (ctx.Err() != nil && context.Cause(ctx) != errSystemDNSBudget) || len(reply) < 12 {
		f.retry = true
		return dnsErrorReply(raw, 2, false)
	}
	switch {
	case !f.options.Enabled || f.epoch != d.cacheEpoch:
	// Keep in-flight replies for their callers without restoring cleared entries.
	case entry != nil:
		reply = slices.Clone(entry.raw)
		c.entries = storeDNSReply(c.entries, f.key, entry, f.options.Capacity)
	case refused || reply[3]&15 != 2:
		// Never resurrect a deleted, refused or newly uncacheable answer.
		delete(c.entries, f.key)
	default:
		if e := c.entries[f.key]; e.canServeStale(now) {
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
