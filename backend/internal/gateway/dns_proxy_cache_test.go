package gateway

import (
	"context"
	"encoding/binary"
	"errors"
	"maps"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestProxyCacheLifetime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, ctx := proxyFixture(t)
		calls := 0
		offline := false
		d.exchange = func(_ context.Context, action, server string, q []byte) ([]byte, error) {
			calls++
			if offline {
				return nil, errors.New("offline")
			}
			return proxyAnswer(q), nil
		}
		q := testDNSQuery("same.test", 1)
		check := func(ttl uint32) {
			t.Helper()
			q[1]++
			r := d.resolve(ctx, q, "", "udp")
			if !validDNSReply(q, r) || len(r) != len(q)+16 || binary.BigEndian.Uint32(r[len(q)+6:]) != ttl || r[len(r)-1] != 9 {
				t.Fatalf("expected ttl %d, got %v", ttl, r)
			}
			r[len(r)-1] = 99
		}
		check(60)
		time.Sleep(25 * time.Second)
		check(35)
		if calls != 1 {
			t.Fatal("cache miss", calls)
		}
		offline = true
		time.Sleep(35 * time.Second)
		for range 4 {
			check(30)
		}
		if calls != 7 || obj(d.status()["proxy_guard"])["open"] != 1 {
			t.Fatal("outage guard", calls)
		}
		time.Sleep(5 * time.Minute)
		if askProxy(d, ctx, "same") != 2 {
			t.Fatal("expired beyond stale window")
		}
	})
}

func TestProxyCacheMerge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, ctx := proxyFixture(t)
		release := make(chan struct{})
		var calls atomic.Int32
		d.exchange = func(_ context.Context, action, server string, q []byte) ([]byte, error) {
			calls.Add(1)
			<-release
			return proxyAnswer(q), nil
		}
		for i := range 24 {
			go func() {
				q := testDNSQuery("proxy.test", 1)
				q[0] = byte(i)
				r := d.resolve(ctx, q, "", "udp")
				if !validDNSReply(q, r) || r[3]&15 != 0 {
					t.Errorf("wrong response %d: %v", i, r)
				}
			}()
		}
		synctest.Wait()
		close(release)
		synctest.Wait()
		if calls.Load() != 1 || obj(d.status()["proxy_guard"])["rejected"] != uint64(0) {
			t.Fatal("identical questions used multiple slots", calls.Load())
		}
	})
}

func TestProxyCacheBoundAndRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, ctx := proxyFixture(t)
		var addr byte = 9
		calls := 0
		d.exchange = func(_ context.Context, _, _ string, q []byte) ([]byte, error) {
			calls++
			r := proxyAnswer(q)
			r[len(r)-1] = addr
			return r, nil
		}
		for i := range proxyCacheLimit + 1 {
			q := testDNSQuery("proxy.test", 1)
			// A distinct wire name for each record, never just a different ID.
			q[13] = byte('a' + i%26)
			q[14] = byte('a' + i/26%26)
			q[15] = byte('a' + i/676)
			d.resolve(ctx, q, "", "udp")
		}
		if len(d.proxyCache.entries) != proxyCacheLimit {
			t.Fatal("entry limit", len(d.proxyCache.entries))
		}
		q := testDNSQuery("same.test", 1)
		d.resolve(ctx, q, "", "udp")
		addr = 11
		time.Sleep(time.Minute)
		for range 2 {
			r := d.resolve(ctx, q, "", "udp")
			if r[len(r)-1] != 11 {
				t.Fatal("refresh not preferred")
			}
		}
		if calls != proxyCacheLimit+3 {
			t.Fatal("unexpected exchange count", calls)
		}
	})
}

func TestProxyCacheFailuresAndExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, ctx := proxyFixture(t)
		phase := 0
		d.exchange = func(child context.Context, _, _ string, q []byte) ([]byte, error) {
			switch phase {
			case 0:
				return proxyAnswer(q), nil
			case 1:
				return dnsErrorReply(q, 2, false), nil
			default:
				<-child.Done()
				return nil, child.Err()
			}
		}
		askProxy(d, ctx, "same")
		time.Sleep(time.Minute)
		for phase = 1; phase <= 2; phase++ {
			if askProxy(d, ctx, "same") != 0 {
				t.Fatal("expected fallback", phase)
			}
		}
		if obj(d.status()["proxy_guard"])["stale_hits"] != uint64(2) {
			t.Fatal("missing stale counter")
		}
		expired, cancel := context.WithCancel(ctx)
		cancel()
		if askProxy(d, expired, "same") != 2 {
			t.Fatal("cancelled request served stale")
		}
	})
}

func TestProxyCachePolicyAndBypass(t *testing.T) {
	d, ctx := proxyFixture(t)
	calls := 0
	d.exchange = func(_ context.Context, action, server string, q []byte) ([]byte, error) {
		calls++
		return proxyAnswer(q), nil
	}
	for range 2 {
		askProxy(d, ctx, "same")
	}
	if calls != 1 {
		t.Fatal("expected node cache hit", calls)
	}
	trace := context.WithValue(ctx, dnsDiagnosticTraceKey{}, &dnsDiagnosticTrace{})
	askProxy(d, trace, "same")
	d.invalidate()
	askProxy(d, ctx, "same")
	for range 2 {
		askProxy(d, ctx, "local")
	}
	if calls != 4 || d.direct.cacheHits != 1 {
		t.Fatal("diagnostic, direct or generation isolation", calls)
	}
	q := testDNSQuery("same.test", 1)
	q[11] = 1
	opt := append(q, 0, 0, 41, 4, 208, 0, 0, 0, 0, 0, 0)
	for range 2 {
		d.resolve(ctx, opt, "", "udp")
	}
	if calls != 5 {
		t.Fatal("plain EDNS must have a separate cache key", calls)
	}
	opt[len(opt)-4] = 128 // DO
	for range 2 {
		d.resolve(ctx, opt, "", "udp")
	}
	opt[len(opt)-4] = 0
	opt[len(opt)-1] = 4
	opt = append(opt, 0, 12, 0, 0)
	for range 2 {
		d.resolve(ctx, opt, "", "udp")
	}
	if calls != 9 {
		t.Fatal("EDNS flags/options reused", calls)
	}
	d.stop()
	if len(d.proxyCache.entries) != 0 || len(d.proxyCache.flights) != 0 {
		t.Fatal("cache survived stop")
	}
}

func TestProxyCachePolicyPublication(t *testing.T) {
	d, ctx := proxyFixture(t)
	calls := 0
	d.exchange = func(_ context.Context, _, _ string, q []byte) ([]byte, error) {
		calls++
		r := proxyAnswer(q)
		r[len(r)-1] = byte(calls)
		return r, nil
	}
	q := testDNSQuery("proxy.test", 1)
	first := d.resolve(ctx, q, "", "udp")
	// workerReconcile publishes the policy before invalidating listeners.
	// A request can arrive between those two operations.
	w := d.app.dnsWorker
	next := *w.policy.Load()
	next.lan = maps.Clone(next.lan)
	next.lan["_dns_proxy_port"] = 16101
	w.policy.Store(&next)
	second := d.resolve(ctx, q, "", "udp")
	if calls != 2 || first[len(first)-1] != 1 || second[len(second)-1] != 2 {
		t.Fatalf("new proxy policy reused the previous exit's answer, upstream calls %d", calls)
	}
}

func TestProxyCacheCNAMEAndAAAA(t *testing.T) {
	q := testDNSQuery("alias.test", 28)
	r := dnsErrorReply(q, 0, false)
	r[7] = 2
	r[11] = 1
	r[3] |= 32
	r = append(r, 192, 12, 0, 5, 0, 1, 0, 0, 0, 12, 0, 3, 1, 'x', 0)
	r = append(r, 1, 'x', 0, 0, 28, 0, 1, 0, 0, 0, 60, 0, 16)
	r = append(r, make([]byte, 16)...)
	r[len(r)-1] = 1
	r = append(r, 0, 0, 41, 4, 208, 0, 0, 0, 0, 0, 0)
	now := time.Now()
	e := newDNSCachedReply(q, r, now, false)
	if e == nil || e.expires.Sub(now) != 12*time.Second {
		t.Fatal("missing alias TTL")
	}
	fresh := e.answer(q, now.Add(7*time.Second), false)
	if fresh[len(q)+9] != 5 || fresh[len(q)+25] != 53 || fresh[len(fresh)-4] != 0 {
		t.Fatal("incorrect TTL or OPT", fresh)
	}
	stale := e.answer(q, now.Add(12*time.Second+proxyStaleWindow-2*time.Second), true)
	if stale[len(q)+9] != 2 || stale[len(q)+25] != 2 || stale[3]&32 != 0 {
		t.Fatal("stale TTL or AD", stale)
	}
	for _, i := range []int{len(q) + 9, len(q) + 13, len(q) + 27} {
		invalid := append([]byte(nil), r...)
		invalid[i] = 0
		if newDNSCachedReply(q, invalid, now, false) != nil {
			t.Fatal("bad chain", i)
		}
	}
	for n := range len(r) {
		if newDNSCachedReply(q, r[:n], now, false) != nil {
			t.Fatal("incomplete response", n)
		}
	}
}

func TestProxyCacheInvalidationAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, ctx := proxyFixture(t)
		leader, cancel := context.WithCancel(ctx)
		calls := 0
		d.exchange = func(child context.Context, action, server string, q []byte) ([]byte, error) {
			calls++
			if calls == 1 {
				<-child.Done()
				return nil, child.Err()
			}
			return proxyAnswer(q), nil
		}
		first := make(chan byte, 1)
		second := make(chan byte, 1)
		go func() { first <- askProxy(d, leader, "same") }()
		synctest.Wait()
		go func() { second <- askProxy(d, ctx, "same") }()
		synctest.Wait()
		cancel()
		if <-first != 2 || <-second != 0 || calls != 2 {
			t.Fatal("leader cancellation leaked")
		}
		release := make(chan struct{})
		d.exchange = func(_ context.Context, action, server string, q []byte) ([]byte, error) {
			<-release
			return proxyAnswer(q), nil
		}
		go func() { first <- askProxy(d, ctx, "other") }()
		synctest.Wait()
		go func() { second <- askProxy(d, ctx, "other") }()
		synctest.Wait()
		d.invalidate()
		close(release)
		if <-first != 2 || <-second != 2 || len(d.proxyCache.entries) != 0 {
			t.Fatal("late answer crossed policy change")
		}
	})
}

func TestProxyCacheDoNotMaskNegative(t *testing.T) {
	for _, code := range []byte{0, 3, 5} {
		synctest.Test(t, func(t *testing.T) {
			d, ctx := proxyFixture(t)
			phase := 0
			d.exchange = func(_ context.Context, action, server string, q []byte) ([]byte, error) {
				switch phase {
				case 0:
					return proxyAnswer(q), nil
				case 1:
					return dnsErrorReply(q, code, false), nil
				default:
					return nil, errors.New("offline")
				}
			}
			askProxy(d, ctx, "same")
			time.Sleep(time.Minute)
			phase = 1
			r := d.resolve(ctx, testDNSQuery("same.test", 1), "", "udp")
			if r[7] != 0 || len(d.proxyCache.entries) != 0 {
				t.Fatal("masked negative", code)
			}
			phase = 2
			if askProxy(d, ctx, "same") != 2 {
				t.Fatal("stale entry resurrected", code)
			}
		})
	}
}
