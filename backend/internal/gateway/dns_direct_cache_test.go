package gateway

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// Authoritative NODATA or NXDOMAIN with two compressed names in the SOA.
func directNegative(q []byte, code byte) []byte {
	r := dnsErrorReply(q, code, false)
	r[9] = 1
	r = append(r, 192, 12, 0, 6, 0, 1, 0, 0, 0, 45, 0, 24, 192, 12, 192, 12)
	r = append(r, make([]byte, 16)...)
	return append(r, 0, 0, 0, 12)
}

func TestDirectCacheTTLAndNegative(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, ctx := proxyFixture(t)
		calls := 0
		d.exchange = func(_ context.Context, action, _ string, q []byte) ([]byte, error) {
			calls++
			if action != "direct" {
				t.Fatal("unexpected fallback", action)
			}
			question, _ := parseDNSQuestion(q)
			if question.kind == 28 {
				return directNegative(q, 0), nil
			}
			return proxyAnswer(q), nil
		}
		query := func(kind uint16, id byte) []byte {
			q := testDNSQuery("local.test", kind)
			q[1] = id
			r := d.resolve(ctx, q, "", "udp")
			if !validDNSReply(q, r) || r[3]&15 != 0 {
				t.Fatal("invalid result or transaction ID")
			}
			return r
		}
		a := query(1, 1)
		neg := query(28, 2)
		a[len(a)-1] = 42
		neg[len(neg)-1] = 0
		time.Sleep(7 * time.Second)
		a = query(1, 3)
		if a[len(a)-1] != 9 || a[len(a)-7] != 53 {
			t.Fatal("address cache mutated or TTL wrong", a)
		}
		neg = query(28, 4)
		if neg[len(neg)-27] != 5 || neg[len(neg)-1] != 12 || calls != 2 {
			t.Fatal("SOA TTL must be min(TTL, MINIMUM) minus age", calls, neg)
		}
		time.Sleep(5 * time.Second)
		query(28, 5)
		query(1, 6)
		if calls != 3 || d.direct.cacheHits != 3 {
			t.Fatal("incorrect negative expiry", calls, d.direct.cacheHits)
		}
		time.Sleep(48 * time.Second)
		d.exchange = func(context.Context, string, string, []byte) ([]byte, error) {
			calls++
			return nil, errors.New("offline")
		}
		if r := d.resolve(ctx, testDNSQuery("local.test", 1), "", "udp"); r[3]&15 != 2 || calls != 4 {
			t.Fatal("expired direct answer used during outage", calls)
		}
	})
}

func TestDirectCacheMalformedAndChains(t *testing.T) {
	q := testDNSQuery("local.test", 28)
	now := time.Now()
	r := directNegative(q, 3)
	if e := newDNSCachedReply(q, r, now, true); e == nil || e.answer(q, now, false)[3]&15 != 3 {
		t.Fatal("missing NXDOMAIN")
	}
	if newDNSCachedReply(q, r, now, false) != nil {
		t.Fatal("proxy must not cache NXDOMAIN")
	}
	for n := range len(r) {
		if newDNSCachedReply(q, r[:n], now, true) != nil {
			t.Fatal("truncated SOA", n)
		}
	}
	for _, test := range []struct {
		index int
		value byte
	}{
		{0, 99}, {2, 0x83}, {3, 0x82}, {3, 0x85}, {9, 0}, {9, 2}, {len(q) + 3, 2}, {len(q) + 5, 3}, {len(q) + 9, 0}, {len(q) + 11, 25}, {len(q) + 13, 255}, {len(q) + 15, 255}, {len(r) - 1, 0},
	} {
		bad := slices.Clone(r)
		bad[test.index] = test.value
		if newDNSCachedReply(q, bad, now, true) != nil {
			t.Fatal("invalid SOA cached", test)
		}
	}
	if newDNSCachedReply(q, dnsErrorReply(q, 0, false), now, true) != nil {
		t.Fatal("NODATA without SOA cached")
	}
	alias := append(dnsErrorReply(q, 0, false), 192, 12, 0, 5, 0, 1, 0, 0, 0, 6, 0, 4, 1, 'x', 192, 12)
	alias[7] = 1
	chain := append(slices.Clone(alias), r[len(q):]...)
	chain[9] = 1
	if e := newDNSCachedReply(q, chain, now, true); e == nil || e.expires.Sub(now) != 6*time.Second {
		t.Fatal("CNAME must bound negative expiry")
	}
	ip := append(alias, 1, 'x', 192, 12, 0, 28, 0, 1, 0, 0, 0, 20, 0, 16)
	ip = append(ip, make([]byte, 16)...)
	ip[7] = 2
	if e := newDNSCachedReply(q, ip, now, true); e == nil || e.expires.Sub(now) != 6*time.Second || e.answer(q, now.Add(time.Second), false)[len(ip)-19] != 19 {
		t.Fatal("CNAME/AAAA expiry")
	}
	ip[len(q)+9] = 0
	if newDNSCachedReply(q, ip, now, true) != nil {
		t.Fatal("zero TTL cached")
	}
}

func TestDirectCachePolicyAndBypass(t *testing.T) {
	d, ctx := proxyFixture(t)
	calls := 0
	d.exchange = func(_ context.Context, _, _ string, q []byte) ([]byte, error) {
		calls++
		r := proxyAnswer(q)
		r[len(r)-1] = byte(calls)
		return r, nil
	}
	q := testDNSQuery("local.test", 1)
	ask := func(ctx context.Context, q []byte) byte {
		r := d.resolve(ctx, q, "", "tcp")
		return r[len(r)-1]
	}
	if ask(ctx, q) != 1 || ask(ctx, q) != 1 {
		t.Fatal("missing cache hit")
	}
	trace := context.WithValue(ctx, dnsDiagnosticTraceKey{}, &dnsDiagnosticTrace{})
	if ask(trace, q) != 2 || ask(ctx, q) != 1 {
		t.Fatal("diagnostic read or replaced cache")
	}
	w := d.app.dnsWorker
	next := *w.policy.Load()
	w.policy.Store(&next)
	if ask(ctx, q) != 3 {
		t.Fatal("reused previous policy before invalidation")
	}
	d.invalidate()
	if len(d.direct.entries) != 0 || ask(ctx, q) != 4 {
		t.Fatal("cache survived invalidate")
	}
	opt := append(slices.Clone(q), 0, 0, 41, 4, 208, 0, 0, 0, 0, 0, 0)
	opt[11] = 1
	if ask(ctx, opt) != 5 || ask(ctx, opt) != 5 {
		t.Fatal("EDNS key mismatch")
	}
	opt[len(opt)-4] = 128
	if ask(ctx, opt) == ask(ctx, opt) {
		t.Fatal("DNSSEC reused")
	}
	opt[len(opt)-4] = 0
	opt[len(opt)-1] = 4
	opt = append(opt, 0, 12, 0, 0)
	if ask(ctx, opt) == ask(ctx, opt) {
		t.Fatal("EDNS options reused")
	}
	d.stop()
	if len(d.direct.entries) != 0 {
		t.Fatal("cache survived stop")
	}
}

func TestDirectCacheBoundAndRouting(t *testing.T) {
	d, ctx := proxyFixture(t)
	ctx, _ = d.initQueryContext(ctx)
	calls := 0
	d.exchange = func(_ context.Context, _, _ string, q []byte) ([]byte, error) { calls++; return proxyAnswer(q), nil }
	s1, s2 := []string{"192.0.2.1"}, []string{"192.0.2.2"}
	q := testDNSQuery("local.test", 1)
	d.queryDirect(ctx, 0, s1, q)
	d.queryDirect(ctx, 0, s2, q)
	d.queryDirect(withDNSTransportMode(ctx, "tcp_prefer"), 0, s1, q)
	if calls != 3 {
		t.Fatal("server/transport isolation", calls)
	}
	for i := range directCacheLimit + 1 {
		d.queryDirect(ctx, 0, s1, testDNSQuery(fmt.Sprintf("%d.test", i), 1))
	}
	if len(d.direct.entries) != directCacheLimit {
		t.Fatal("unbounded direct cache", len(d.direct.entries))
	}
}

func TestDirectCacheObservation(t *testing.T) {
	d := observationResolver(t)
	d.app.cfg["custom_rules"] = []any{M{"id": "direct-test", "type": "domain", "targets": []any{"domain:example.cn"}, "network": "tcp,udp", "action": "direct", "enabled": true}}
	calls := 0
	d.exchange = func(_ context.Context, _, _ string, q []byte) ([]byte, error) { calls++; return proxyAnswer(q), nil }
	ctx := context.WithValue(d.app.ctx, dnsObservationPeerKey{}, "192.0.2.1:49100")
	for i := range 26 {
		q := testDNSQuery("cdn.example.cn", 1)
		binary.BigEndian.PutUint16(q, uint16(i))
		if r := d.resolve(ctx, q, "", "udp"); !validDNSReply(q, r) {
			t.Fatal("bad answer", i)
		}
	}
	store := &d.app.dnsObservations
	v := store.view(url.Values{"node": {"upstream:直连 DNS 缓存"}})
	if calls != 1 || num(v["total"]) != 25 || len(store.snapshot(time.Now())) != 26 {
		t.Fatal("wrong client or cache count", calls, v["total"])
	}
	for _, row := range store.snapshot(time.Now()) {
		if row.DirectCacheHit && (row.ExpectedExit != "本地应答" || len(row.Attempts) != 0 || row.FinalAction != "direct") {
			t.Fatal("cache hit shown as external attempt")
		}
	}
	for _, edge := range v["edges"].([]*dnsTopologyEdge) {
		if edge.Expected {
			t.Fatal("cache edge shown as inferred")
		}
	}
}
