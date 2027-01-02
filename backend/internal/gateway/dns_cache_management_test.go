package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestDNSCacheSettingsAndRollback(t *testing.T) {
	a, f := fixture(t)
	a.cfg["enabled"] = true
	a.applied = true
	a.cfg["route_profile"] = "global"
	before, err := a.dnsWireSnapshot(false)
	if err != nil || before.Cache != nil {
		t.Fatal("unexpected defaults", err)
	}
	for _, bad := range []any{nil, M{"unknown": 1}, M{"proxy": M{"capacity": 0}}, M{"direct": M{"min_ttl": 60, "max_ttl": 20}}, M{"direct": M{"enabled": "yes"}}, M{"proxy": M{"stale_seconds": 86401}}} {
		if a.saveXraySettings(M{"dns_cache": bad}) == nil {
			t.Fatal("invalid cache accepted", bad)
		}
	}
	if err := a.saveXraySettings(M{"dns_cache": M{"direct": M{"capacity": 31}, "proxy": M{"enabled": false}}}); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range f.calls {
		if strings.Contains(strings.Join(cmd, " "), "xray") {
			t.Fatal("cache save restarted engine")
		}
	}
	w, err := a.dnsWireSnapshot(false)
	if err != nil || w.Cache == nil {
		t.Fatal("missing cache policy", err)
	}
	raw, _ := json.Marshal(w)
	var loaded dnsPolicyWire
	if err = json.Unmarshal(raw, &loaded); err != nil {
		t.Fatal(err)
	}
	rt, err := loaded.compile()
	if err != nil {
		t.Fatal(err)
	}
	cfg := a.lanDNS.cacheConfig(rt.lan)
	if cfg.Direct.Capacity != 31 || cfg.Proxy.Enabled || !cfg.Direct.Negative {
		t.Fatal(cfg)
	}
	a.dnsControl = &dnsManager{dirty: make(chan struct{}, 1)}
	t.Cleanup(func() { a.dnsControl = nil })
	if a.saveXraySettings(M{"dns_cache": M{}}) == nil {
		t.Fatal("lost IPC failure")
	}
	var disk M
	if err = readJSON(a.base+"/config.json", &disk); err != nil {
		t.Fatal(err)
	}
	if saved, err := parseDNSCache(disk); err != nil || saved != cfg {
		t.Fatal("rollback", err, saved)
	}
}

func TestDNSCacheSettingsRuntime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, ctx := proxyFixture(t)
		cfg := defaultDNSCache()
		cfg.Direct.MaxTTL = 5
		cfg.Direct.StaleSeconds = 12
		cfg.Direct.StaleTTL = 3
		cfg.Direct.NegativeTTL = 2
		cfg.Proxy.Enabled = false
		d.app.dnsWorker.policy.Load().lan["_dns_cache"] = cfg
		calls := 0
		d.exchange = func(ctx context.Context, action, s string, q []byte) ([]byte, error) {
			calls++
			return proxyAnswer(q), nil
		}
		for range 2 {
			askProxy(d, ctx, "same")
		}
		if calls != 2 || len(d.proxyCache.entries) > 0 {
			t.Fatal("disabled cache")
		}
		q := testDNSQuery("local.test", 1)
		run := func() byte { r := d.resolve(ctx, q, "", "udp"); return r[len(r)-7] }
		if run() != 5 || run() != 5 || calls != 3 {
			t.Fatal("cap or lookup", calls)
		}
		time.Sleep(6 * time.Second)
		d.exchange = func(context.Context, string, string, []byte) ([]byte, error) { return nil, errors.New("offline") }
		if run() != 3 || d.direct.stale != 1 {
			t.Fatal("stale answer")
		}
		time.Sleep(12 * time.Second)
		if r := d.resolve(ctx, q, "", "udp"); r[3]&15 != 2 {
			t.Fatal("served expired stale")
		}
		cfg.Direct.MinTTL = 90
		cfg.Direct.MaxTTL = 0
		e := cfg.Direct.prepare(q, proxyAnswer(q), time.Now())
		if e.expires.Sub(e.stored) != 90*time.Second {
			t.Fatal("floor")
		}
		e = cfg.Direct.prepare(q, directNegative(q, 3), time.Now())
		if e.expires.Sub(e.stored) != 2*time.Second || e.canServeStale(e.expires) {
			t.Fatal("negative floor/stale")
		}
		cfg.Direct.Negative = false
		if cfg.Direct.prepare(q, directNegative(q, 3), time.Now()) != nil {
			t.Fatal("negative disabled")
		}
	})
}

func TestDNSCacheManagement(t *testing.T) {
	d, ctx := proxyFixture(t)
	cfg := defaultDNSCache()
	cfg.Direct.Capacity = 24
	d.app.dnsWorker.policy.Load().lan["_dns_cache"] = cfg
	d.exchange = func(ctx context.Context, action, s string, q []byte) ([]byte, error) { return proxyAnswer(q), nil }
	ctx, _ = d.initQueryContext(ctx)
	for i := range 27 {
		d.queryDirect(ctx, 0, []string{"192.0.2.1"}, testDNSQuery(fmt.Sprintf("a%d.test", i), 1))
	}
	askProxy(d, ctx, "same")
	list := d.manageCache(dnsCacheRequest{Action: "list", Scope: "direct", Search: "TEST", Page: 2})
	items := list["items"].([]M)
	if len(items) != 4 || list["total"] != 24 {
		t.Fatal("page", len(items), list["total"])
	}
	del := dnsCacheRequest{Action: "delete", Scope: "direct", ID: str(items[0]["id"])}
	if _, err := d.app.cacheOperation(ctx, del); err != nil {
		t.Fatal(err)
	}
	if _, err := d.app.cacheOperation(ctx, del); err == nil {
		t.Fatal("stale delete")
	}
	if _, err := d.app.cacheOperation(ctx, dnsCacheRequest{Action: "clear"}); err == nil {
		t.Fatal("missing scope")
	}
	d.manageCache(dnsCacheRequest{Action: "clear", Scope: "direct"})
	if len(d.direct.entries) != 0 || len(d.proxyCache.entries) != 1 {
		t.Fatal("scope crossed")
	}
	a, _ := fixture(t)
	a.readonly = true
	req := httptest.NewRequest("POST", "http://localhost/api/network/dns/cache", strings.NewReader(`{"action":"clear","scope":"proxy"}`))
	req.RemoteAddr = "127.0.0.1:42222"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, req)
	if w.Code != 409 {
		t.Fatal("read-only", w.Code)
	}
}
