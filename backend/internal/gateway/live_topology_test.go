package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLiveTopologyDefaultsMigrationAndPersistence(t *testing.T) {
	base := t.TempDir()
	legacy := M{
		"xray":      M{"traffic": true, "latency": true, "connections": true, "connection_details": true},
		"warp":      M{"traffic": true, "latency": true, "connections": true, "order": []any{"latency", "connections", "traffic"}},
		"wireguard": M{"traffic": true, "latency": true, "connections": true},
	}
	if err := writeJSON(filepath.Join(base, "monitoring-items.json"), legacy); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(base, "manager-settings.json"), M{"live_refresh_seconds": 17}); err != nil {
		t.Fatal(err)
	}
	open := func() *App {
		app, err := New(base, t.TempDir(), true)
		if err != nil {
			t.Fatal(err)
		}
		return app
	}
	a := open()
	if !a.monitorEnabled("xray", "connection_details") || a.monitorEnabled("warp", "connection_details") || a.monitorEnabled("wireguard", "connection_details") {
		t.Fatal("explicit or missing details switch changed")
	}
	for _, name := range []string{"dns", "proxy"} {
		if p := topologyConfig(a.monitorItemsSnapshot(), name); p != (topologyLane{true, 17, 10, 10000}) {
			t.Fatal("legacy refresh not inherited", p)
		}
	}
	if err := a.saveDisplayPolicy(M{"live_refresh_seconds": 7}); err != nil {
		t.Fatal(err)
	}
	a.Close()
	a = open()
	if p := topologyConfig(a.monitorItemsSnapshot(), "dns"); p.refresh != 17 {
		t.Fatal("global interval overwrote independent topology refresh", p)
	}
	if err := a.saveMonitorItems("warp", obj(legacy["warp"])); err != nil {
		t.Fatal(err)
	}
	if got := arr(obj(a.monitorItemsSnapshot()["warp"])["order"]); len(got) != 4 || got[3] != "connection_details" {
		t.Fatal(got)
	}
	if err := a.saveMonitorItems("xray", M{"latency": true, "connections": true, "traffic": true}); err != nil || !a.monitorEnabled("xray", "connection_details") {
		t.Fatal("legacy save reset explicit details", err)
	}
	if _, err := a.saveLiveTopology(M{"dns": M{"refresh_seconds": 2, "retention_minutes": 3, "capacity": 8}, "proxy": M{"enabled": false}}); err != nil {
		t.Fatal(err)
	}
	a.Close()
	b := open()
	defer b.Close()
	if p := topologyConfig(b.monitorItemsSnapshot(), "dns"); p != (topologyLane{true, 2, 3, 8}) {
		t.Fatal(p)
	}
	if p := topologyConfig(b.monitorItemsSnapshot(), "proxy"); p != (topologyLane{false, 17, 10, 10000}) {
		t.Fatal(p)
	}
	if b.monitorEnabled("warp", "connection_details") || !b.monitorEnabled("xray", "connection_details") {
		t.Fatal("details choices not retained")
	}
}

func TestLiveTopologySwitchesClearStoresAndIgnoreInFlight(t *testing.T) {
	a, _ := fixture(t)
	before := fingerprint(a.cfg)
	d := &a.dnsObservations
	p := &a.proxyObservations
	at := time.Now()
	d.add(&dnsQueryObservation{Time: now(), Domain: "one.example"}, at)
	d.add(&dnsQueryObservation{Time: now(), Domain: "two.example"}, at)
	a.observeProxyConnections([]M{{"module": "warp", "id": "one"}}, nil)
	oldDNS := d.snapshot(at)[0]
	oldProxy := p.snapshot()[0]
	oldEpochs := obj(a.monitorStateSnapshot()["_topology_epochs"])
	_, gen := a.dnsObservationMode()
	_, inFlight := a.lanDNS.observeDNS(a.ctx, testDNSQuery("example.com", 1), "", "udp")
	if inFlight == nil {
		t.Fatal("uninitialized observation")
	}
	d.view(url.Values{})
	p.view(url.Values{})
	if _, err := a.saveLiveTopology(M{"dns": M{"capacity": 1}, "proxy": M{"enabled": false}}); err != nil {
		t.Fatal(err)
	}
	if p.detail(oldProxy.ID) != nil || p.cached != nil || p.kernelSeen != nil || p.rows != nil || d.count != 1 || d.detail(oldDNS.ID) == nil {
		t.Fatal("lane-specific clear or shrink failed")
	}
	a.observeProxyConnections([]M{{"module": "warp", "id": "two"}}, nil)
	a.observeProxyRoute(routeEvent{Inbound: "tun", Timestamp: at.Unix()})
	if p.count != 0 || p.kernelSeen != nil {
		t.Fatal("disabled proxy kept collecting")
	}
	switches := a.monitorModules()
	switches["live_topology"] = false
	if err := a.saveMonitorModules(switches); err != nil {
		t.Fatal(err)
	}
	if d.rows != nil || d.cached != nil || d.detail(oldDNS.ID) != nil || p.detail(oldProxy.ID) != nil {
		t.Fatal("master failed to clear")
	}
	if _, r := a.lanDNS.observeDNS(a.ctx, testDNSQuery("example.com", 1), "", "udp"); r != nil {
		t.Fatal("disabled DNS still allocating observations")
	}
	if !a.monitorEnabled("warp", "connections") || !a.monitorEnabled("xray", "connections") || fingerprint(a.cfg) != before {
		t.Fatal("business policy changed")
	}
	delete(switches, "live_topology")
	if err := a.saveMonitorModules(switches); err != nil || yes(a.monitorModules()["live_topology"]) {
		t.Fatal("legacy master changed new flag", err)
	}
	if _, err := a.saveLiveTopology(M{"enabled": true}); err != nil {
		t.Fatal(err)
	}
	a.lanDNS.finishDNSObservation(inFlight, nil)
	a.receiveDNSObservation(&dnsQueryObservation{Completed: now()}, gen)
	if enabled, newGen := a.dnsObservationMode(); !enabled || newGen == gen || d.count != 0 || !p.disabled {
		t.Fatal("stale work reintroduced records or reset per-lane switch")
	}
	if _, err := a.saveLiveTopology(M{"proxy": M{"enabled": true}}); err != nil {
		t.Fatal(err)
	}
	epochs := obj(a.monitorStateSnapshot()["_topology_epochs"])
	if oldEpochs["dns"] == epochs["dns"] || oldEpochs["proxy"] == epochs["proxy"] {
		t.Fatal("frozen view not invalidated")
	}
	a.observeProxyRoute(routeEvent{Inbound: "tun", Timestamp: at.Unix(), receivedAt: at.UnixNano()})
	if p.count != 0 {
		t.Fatal("old proxy callback admitted after re-enabling")
	}
	a.observeProxyConnections([]M{{"module": "warp", "id": "one"}}, nil)
	if len(p.snapshot()) != 1 {
		t.Fatal("kernel dedupe stale on resume")
	}
}

func TestLiveTopologyValidationAndAPI(t *testing.T) {
	a, _ := fixture(t)
	a.readonly = false
	call := func(method string, body M) (int, M) {
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "http://127.0.0.1/api/monitoring/topology", bytes.NewReader(b))
		req.RemoteAddr = "127.0.0.1:42000"
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		a.ServeHTTP(out, req)
		var data M
		if err := json.Unmarshal(out.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return out.Code, data
	}
	status, old := call(http.MethodGet, nil)
	if status != 200 || old["enabled"] != true || old["revision"] == nil {
		t.Fatal(status, old)
	}
	for _, input := range []M{{"dns": M{"refresh_seconds": 0}}, {"dns": M{"retention_minutes": 61}}, {"proxy": M{"capacity": 100001}}, {"enabled": 1}, {"proxy": M{"refresh_seconds": 2.5}}, {"proxy": M{"capacity": "500"}}, {"other": 1}, {"dns": M{"enabled": nil}}} {
		if code, _ := call(http.MethodPost, input); code != 400 {
			t.Fatalf("bad input accepted %v (%v)", input, code)
		}
	}
	code, updated := call(http.MethodPost, M{"revision": old["revision"], "dns": M{"capacity": 5000, "retention_minutes": 60, "refresh_seconds": 3600}})
	if code != 200 || num(obj(updated["dns"])["refresh_seconds"]) != 3600 || updated["revision"] == old["revision"] {
		t.Fatal(updated, code)
	}
	if code, _ := call(http.MethodPost, old); code != 409 {
		t.Fatal("stale POST accepted", code)
	}
	if err := a.saveMonitorModules(M{"host": true, "xray": true, "warp": true, "wireguard": true, "_expected_live_topology": false, "live_topology": false}); !errors.Is(err, errTopologyConflict) {
		t.Fatal("stale master accepted")
	}
	if value := a.dnsObservations.view(url.Values{}); num(value["capacity"]) != 5000 || num(value["retention_seconds"]) != 3600 {
		t.Fatal(value)
	}
}

func TestTemporaryTopologyDiagnosticRestoresSettings(t *testing.T) {
	a, _ := fixture(t)
	a.readonly = false
	before := topologyView(a.monitorItemsSnapshot())
	started, err := a.startTopologyDiagnostic(15)
	if err != nil || !yes(started["active"]) {
		t.Fatalf("diagnostic did not start: %v %v", started, err)
	}
	if !yes(topologyView(a.monitorItemsSnapshot())["enabled"]) {
		t.Fatal("diagnostic did not enable the master switch")
	}
	stopped := a.stopTopologyDiagnostic("test")
	if yes(stopped["active"]) || obj(stopped["report"]) == nil {
		t.Fatalf("diagnostic did not stop cleanly: %v", stopped)
	}
	if fingerprint(before) != fingerprint(topologyView(a.monitorItemsSnapshot())) {
		t.Fatal("diagnostic did not restore the original topology settings")
	}
}

func TestLiveTopologyConcurrentResizeAndCache(t *testing.T) {
	a, _ := fixture(t)
	s := &a.proxyObservations
	at := time.Now()
	s.mu.Lock()
	for i := range 20 {
		stamp := now()
		if i == 18 {
			stamp -= 120
		}
		s.addLocked(proxyObservation{Time: stamp, Domain: "domain.example", Rule: fmt.Sprint(i)}, at)
	}
	s.mu.Unlock()
	s.view(url.Values{"page_size": {"5"}})
	cached := s.cached
	s.view(url.Values{"page": {"2"}, "page_size": {"5"}})
	if cached == nil || cached != s.cached {
		t.Fatal("page did not reuse topology")
	}
	s.clearDomains()
	if s.cached != nil {
		t.Fatal("stale private cache")
	}
	if _, err := a.saveLiveTopology(M{"proxy": M{"retention_minutes": 1}}); err != nil {
		t.Fatal(err)
	}
	if s.count != 19 {
		t.Fatal("out-of-order timestamp survived TTL shrink", s.count)
	}
	var group sync.WaitGroup
	for i := 0; i < 3; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for j := 0; j < 40; j++ {
				a.observeProxyConnections([]M{{"module": "warp", "id": fmt.Sprint(j)}}, nil)
				a.proxyObservationView(url.Values{})
				a.dnsObservations.add(&dnsQueryObservation{Domain: "a.example"}, time.Now())
				a.dnsObservations.view(url.Values{})
			}
		}()
	}
	for n := 1; n < 10; n++ {
		if _, err := a.saveLiveTopology(M{"dns": M{"capacity": n}, "proxy": M{"enabled": n%2 == 0}}); err != nil {
			t.Fatal(err)
		}
	}
	group.Wait()
	if s.cached != nil || len(s.rows) != 0 || a.dnsObservations.count > 9 {
		t.Fatal("new limits lost")
	}
}

func TestLiveTopologySortKeys(t *testing.T) {
	for _, desc := range []bool{false, true} {
		direction := "asc"
		if desc {
			direction = "desc"
		}
		dns := []*dnsQueryObservation{}
		proxy := []proxyObservation{}
		for i := range 81 {
			value := fmt.Sprintf("%03d", (i*37)%81)
			dns = append(dns, &dnsQueryObservation{ID: value, Rule: strings.Repeat("A", i%4) + value, DurationMS: float64((i * 37) % 81)})
			proxy = append(proxy, proxyObservation{ID: value, Rule: strings.Repeat("B", i%4) + value, Time: float64((i * 37) % 81)})
		}
		q := url.Values{"sort": {"rule"}, "direction": {direction}}
		sortObservationRows(q, dns)
		sortObservationRows(q, proxy)
		for i := 1; i < len(dns); i++ {
			if (dns[i].Rule < dns[i-1].Rule) != desc || (proxy[i].Rule < proxy[i-1].Rule) != desc {
				t.Fatal("wrong lexicographic order")
			}
		}
		q.Set("sort", "time")
		sortObservationRows(q, proxy)
		q.Set("sort", "duration_ms")
		sortObservationRows(q, dns)
		for i := range dns {
			want := i
			if desc {
				want = len(dns) - 1 - i
			}
			if int(proxy[i].Time) != want || int(dns[i].DurationMS) != want {
				t.Fatal("wrong numeric order")
			}
		}
	}
}

func BenchmarkTopologyViewCold(b *testing.B) {
	var dns dnsObservationStore
	var proxy proxyObservationStore
	at := time.Now()
	stamp := float64(at.UnixMilli()) / 1000
	for i := range 2000 {
		name := fmt.Sprintf("rule-%03d", i*37%141)
		client := fmt.Sprintf("192.0.2.%d", i%100)
		dns.add(&dnsQueryObservation{Source: client, Domain: "example.net", Time: stamp, Entry: "DNS", Rule: name, RuleID: name, Upstream: "192.0.2.1", ExpectedExit: "direct", Result: "NOERROR"}, at)
		proxy.addLocked(proxyObservation{Source: client, Time: stamp, Entry: "Xray", Rule: name, RuleID: name, Destination: "192.0.2.1:443", Outbound: "out", Exit: "direct", Result: "observed"}, at)
	}
	for _, field := range []string{"time", "rule"} {
		q := url.Values{"sort": {field}, "page_size": {"20"}}
		b.Run("dns/"+field, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				dns.invalidateLocked()
				_ = dns.view(q)
			}
		})
		b.Run("proxy/"+field, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				proxy.invalidateLocked()
				_ = proxy.view(q)
			}
		})
	}
}

// Match the default list page, a selected path, and the quick filter.
// Invalidate all cached views between polls, as a new connection would.
func BenchmarkProxyTopologyRefresh(b *testing.B) {
	for _, count := range []int{250, 10000, 100000} {
		var proxy proxyObservationStore
		proxy.policy = topologyLane{true, 5, 10, count}
		at := time.Now()
		for i := range count {
			rule, id := "P8 · 域名规则", "P8"
			if i%25 == 0 {
				rule, id = "未采集", ""
			}
			proxy.addLocked(proxyObservation{Source: fmt.Sprintf("192.0.2.%d:%d", i%17+1, i%32768+2048), Time: now() - float64(i%580), Entry: "Xray / tun", Rule: rule, RuleID: id, Destination: "198.51.100.1:443", Outbound: "直连", Exit: "ens16", Result: "selected"}, at)
		}
		for _, mode := range []string{"all", "path", "quick"} {
			q := url.Values{"scope": {"business"}, "sort": {"time"}, "direction": {"desc"}, "page_size": {"20"}}
			if mode == "path" {
				q.Set("node", "rule:|直连 · 规则未获取")
			}
			if mode == "quick" {
				q.Set("domain_state", "rule_missing")
			}
			b.Run(fmt.Sprintf("%d/%s", count, mode), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					proxy.invalidateLocked()
					if proxy.view(q)["total"].(int) == 0 {
						b.Fatal("unexpected empty view")
					}
				}
			})
		}
	}
}
