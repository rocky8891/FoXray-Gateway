package gateway

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestDirectGuardLossAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, ctx := proxyFixture(t)
		ctx, _ = d.initQueryContext(ctx)
		ctx = withDNSTransportMode(ctx, "udp_only")
		servers := []string{"192.0.2.1", "192.0.2.2", "192.0.2.3", "192.0.2.4", "192.0.2.5"}
		var calls atomic.Int32
		d.exchange = func(ctx context.Context, action, server string, q []byte) ([]byte, error) {
			calls.Add(1)
			if action != "direct" || dnsTransportModeFromContext(ctx) != "udp_only" {
				t.Error("route or mode changed")
			}
			question, _ := parseDNSQuestion(q)
			if question.name == "example.com" {
				if server == servers[0] {
					return dnsErrorReply(q, 2, false), nil
				}
				if server != servers[1] {
					t.Error("probe rotation")
				}
				return proxyAnswer(q), nil
			}
			if calls.Load() > 12 {
				return proxyAnswer(q), nil
			}
			<-ctx.Done()
			return nil, ctx.Err()
		}
		ask := func() []byte { ans, _ := d.queryDirect(ctx, 0, servers, testDNSQuery("local.test", 1)); return ans }
		start := time.Now()
		for range 2 {
			if ask() != nil {
				t.Fatal("unexpected answer")
			}
		}
		first := time.Since(start) / 2
		start = time.Now()
		for range 600 {
			if ask() != nil {
				t.Fatal("open circuit answered")
			}
		}
		if first != 2700*time.Millisecond || calls.Load() != 10 || time.Since(start) > time.Millisecond {
			t.Fatal("retried during outage", calls.Load())
		}
		t.Log("cold failure", first, "next 600 upstream calls", calls.Load()-10)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if calls.Load() != 11 || ask() != nil {
			t.Fatal("SERVFAIL reopened", calls.Load())
		}
		time.Sleep(4 * time.Second)
		synctest.Wait()
		if ask() == nil || calls.Load() != 13 || obj(d.status()["direct_guard"])["recovered"] != uint64(1) {
			t.Fatal("recovery", calls.Load(), d.status())
		}
	})
}

func TestDirectGuardCoalescing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, ctx := proxyFixture(t)
		wait := make(chan struct{})
		count := 0
		d.exchange = func(ctx context.Context, act, s string, q []byte) ([]byte, error) {
			count++
			<-wait
			return proxyAnswer(q), nil
		}
		q := testDNSQuery("local.test", 1)
		q2 := append([]byte(nil), q...)
		q2[1]++
		done := make(chan []byte, 3)
		ask := func(q []byte) { done <- d.resolve(ctx, q, "", "udp") }
		go ask(q)
		synctest.Wait()
		go ask(q2)
		synctest.Wait()
		go ask(testDNSQuery("local.test", 28))
		synctest.Wait()
		if count != 2 {
			t.Fatal("wrong group count", count)
		}
		close(wait)
		got := map[byte]int{}
		for range 3 {
			reply := <-done
			if reply[3]&15 != 0 {
				t.Fatal("resolution failed")
			}
			got[reply[1]]++
		}
		if got[q2[1]] != 1 || obj(d.status()["direct_guard"])["merged"] != uint64(1) {
			t.Fatal("transaction mismatch", got)
		}
	})
}

func TestDirectGuardIsolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, ctx := proxyFixture(t)
		ctx, _ = d.initQueryContext(ctx)
		if publicDNSGroup([]string{"1.1.1.1", "192.168.1.1"}) || publicDNSGroup([]string{"100.64.1.1"}) {
			t.Fatal("local resolver covered")
		}
		servers := []string{"192.0.2.1", "192.0.2.2"}
		q := testDNSQuery("local.test", 1)
		d.exchange = func(ctx context.Context, act, s string, q []byte) ([]byte, error) {
			if s == servers[0] {
				return nil, errors.New("offline")
			}
			time.Sleep(850 * time.Millisecond)
			return proxyAnswer(q), nil
		}
		for range 4 {
			if ans, _ := d.queryDirect(ctx, 0, servers, q); ans == nil {
				t.Fatal("slow alternative suppressed")
			}
		}
		d.exchange = func(ctx context.Context, act, s string, q []byte) ([]byte, error) {
			return dnsErrorReply(q, 5, false), nil
		}
		// Exercise the upstream rather than the still-valid alternative answer.
		q = testDNSQuery("uncached.test", 1)
		for range 4 {
			d.queryDirect(ctx, 0, servers, q)
		}
		if d.direct.trips != 0 {
			t.Fatal("valid transport tripped guard")
		}
		d.exchange = func(ctx context.Context, act, s string, q []byte) ([]byte, error) { return nil, errors.New("offline") }
		for range 2 {
			d.queryDirect(ctx, 0, servers, q)
		}
		if d.direct.trips != 1 {
			t.Fatal("did not trip")
		}
		d.invalidate()
		time.Sleep(20 * time.Second)
		if d.direct.probes != 0 {
			t.Fatal("stale probe")
		}
	})
}

func TestDirectGuardSaturationAndFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, ctx := proxyFixture(t)
		p := d.app.dnsWorker.policy.Load().lan
		p["dns_force_proxy"] = false
		p["dns_direct_fallback"] = true
		wait := make(chan struct{})
		proxies := 0
		d.exchange = func(ctx context.Context, act, s string, q []byte) ([]byte, error) {
			if act == "proxy" {
				proxies++
				return proxyAnswer(q), nil
			}
			<-wait
			return nil, errors.New("offline")
		}
		for i := range directDNSLimit {
			go func() { q := testDNSQuery("local.test", uint16(i+1)); d.resolve(ctx, q, "", "udp") }()
		}
		synctest.Wait()
		if askProxy(d, ctx, "fallback") != 2 || proxies != 0 || d.direct.limited != 1 {
			t.Fatal("load rerouted", d.status())
		}
		close(wait)
		synctest.Wait()
		if askProxy(d, ctx, "fallback") != 0 || proxies != 1 || askProxy(d, ctx, "local") != 2 {
			t.Fatal("fallback policy changed", d.status())
		}
		d.stop()
	})
}

func TestProxyGuardRejectionReason(t *testing.T) {
	d, ctx := proxyFixture(t)
	ctx, _ = d.initQueryContext(ctx)
	for i := range 4 {
		for range proxyDNSLimit {
			if e, _ := d.admitProxy(ctx, M{}, 0, string(rune('a'+i))); e == nil {
				t.Fatal(i)
			}
		}
		if i == 0 {
			d.admitProxy(ctx, M{}, 0, "a")
		}
	}
	d.admitProxy(ctx, M{}, 0, "other")
	s := obj(d.status()["proxy_guard"])
	if s["rejected_exit"] != uint64(1) || s["rejected_total"] != uint64(1) || s["rejected"] != uint64(2) || s["peak_inflight"] != 32 {
		t.Fatal(s)
	}
}
