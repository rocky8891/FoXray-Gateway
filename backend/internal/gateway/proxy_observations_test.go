package gateway

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestProxyObservationConcurrentConfigSave(t *testing.T) {
	a, _ := fixture(t)
	var workers sync.WaitGroup
	workers.Add(2)
	go func() {
		defer workers.Done()
		for i := 0; i < 100; i++ {
			a.observeProxyRoute(routeEvent{Timestamp: time.Now().Unix(), Inbound: "tun", Outbound: "out-direct", Source: "192.0.2.1:1234", Original: "198.51.100.1:443", Network: "tcp"})
		}
	}()
	go func() {
		defer workers.Done()
		for i := 0; i < 100; i++ {
			a.mu.Lock()
			a.cfg["domain_identification"] = false
			a.proxyObservations.clearDomains()
			a.mu.Unlock()
		}
	}()
	done := make(chan struct{})
	go func() { workers.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("configuration save and observation callback deadlocked")
	}
}

func TestProxyObservationEventSnapshotAndDiagnosticExclusion(t *testing.T) {
	a, _ := fixture(t)
	enginePath := filepath.Join(a.base, "engine.json")
	write := func(raw string) {
		t.Helper()
		if err := os.WriteFile(enginePath, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Now().Add(-time.Second)
		_ = os.Chtimes(enginePath, stamp, stamp)
	}
	write(`{"outbounds":[{"tag":"out-warp","protocol":"freedom","streamSettings":{"sockopt":{"interface":"CloudflareWARP"}}}]}`)
	e := routeEvent{Timestamp: time.Now().Unix(), Inbound: "tun", Outbound: "out-warp", Network: "tcp", Source: "192.0.2.1:1234", Original: "198.51.100.1:443"}
	a.observeProxyRoute(e)
	rows := a.proxyObservations.snapshot()
	if len(rows) != 1 || rows[0].Outbound != "WARP" || rows[0].Rule != "未采集" || !rows[0].ExitExpected || rows[0].PolicyVersion != "" {
		t.Fatalf("incorrect event snapshot: %+v", rows)
	}
	old := rows[0]
	write(`{"outbounds":[{"tag":"out-warp","protocol":"blackhole"}]}`)
	a.observeProxyRoute(e)
	if got := a.proxyObservations.detail(old.ID); got.Outbound != old.Outbound || got.PolicyVersion != old.PolicyVersion || got.Exit != old.Exit {
		t.Fatal("historical snapshot rewritten")
	}
	e.Inbound = "probe-test"
	a.observeProxyRoute(e)
	e.Inbound = "smartdns-proxy"
	a.observeProxyRoute(e)
	if len(a.proxyObservations.snapshot()) != 2 {
		t.Fatal("diagnostic or DNS counted as business")
	}
}
func TestProxyObservationCapacityExpiryFiltersAndKernelDedup(t *testing.T) {
	a, _ := fixture(t)
	s := &a.proxyObservations
	s.mu.Lock()
	for i := 0; i < 10010; i++ {
		s.addLocked(proxyObservation{Time: now(), Source: "192.0.2.1:1234", Destination: "198.51.100.1:443", Outbound: "直连", Entry: "Xray / tun", Rule: "未采集", Exit: "未确认", Result: "selected"}, time.Now())
	}
	s.mu.Unlock()
	if len(s.snapshot()) != 10000 {
		t.Fatal("capacity not bounded")
	}
	v := s.view(url.Values{"q": {"198.51.100.1"}, "page_size": {"1"}, "page": {"2"}, "node": {"upstream:直连"}})
	if v["total"] != 10000 || len(v["items"].([]proxyObservation)) != 1 || v["page"] != 2 {
		t.Fatal("filter or pagination failed")
	}
	s.mu.Lock()
	for i := range s.rows {
		s.rows[i].Time = now() - 601
	}
	s.mu.Unlock()
	if len(s.snapshot()) != 0 {
		t.Fatal("expired observations retained")
	}
	rows := []M{{"id": "flow", "module": "warp", "interface": "CloudflareWARP", "source": "192.0.2.2:4000", "destination": "198.51.100.1:443", "protocol": "tcp"}}
	a.observeProxyConnections(rows, nil)
	a.observeProxyConnections(rows, nil)
	if got := s.snapshot(); len(got) != 1 || got[0].Exit != "CloudflareWARP" || got[0].ExitExpected || got[0].Entry != "未确认" {
		t.Fatal("kernel duplicate or invented evidence")
	}
	a.observeProxyConnections(nil, nil)
	a.observeProxyConnections(rows, nil)
	if len(s.snapshot()) != 2 {
		t.Fatal("reappearing connection missed")
	}
}
func TestProxyObservationRequiresAuthenticationAndReadOnly(t *testing.T) {
	a, _ := fixture(t)
	guard, err := NewManagementSecurity(a, "127.0.0.1:18880")
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Close()
	for _, path := range []string{"/api/proxy/observations", "/api/proxy/observations/expired"} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "127.0.0.1:42000"
		w := httptest.NewRecorder()
		guard.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatal("observation exposed without login", w.Code)
		}
	}
	// Reading the store never invokes a runner, changes configuration or starts a probe.
	before := dnsPolicyFingerprint(a.cfg)
	a.proxyObservationView(url.Values{})
	a.proxyObservations.detail("expired")
	if dnsPolicyFingerprint(a.cfg) != before {
		t.Fatal("read changed configuration")
	}
}

func TestProxyObservationClassesPrivacyAndCollectionFailure(t *testing.T) {
	a, _ := fixture(t)
	raw := []byte(`{"outbounds":[{"tag":"out-direct","protocol":"freedom"},{"tag":"out-block","protocol":"blackhole"},{"tag":"out-node","protocol":"vless"}]}`)
	if err := os.WriteFile(filepath.Join(a.base, "engine.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	e := routeEvent{Timestamp: time.Now().Unix(), Inbound: "tun", Network: "tcp", Source: "192.0.2.1:1234", Original: "198.51.100.1:443", Target: "example.com:443"}
	for _, tag := range []string{"out-direct", "out-block", "out-node", "unknown"} {
		e.Outbound = tag
		a.observeProxyRoute(e)
	}
	rows := a.proxyObservations.snapshot()
	if len(rows) != 4 || rows[0].Outbound != "直连" || rows[1].Result != "blocked" || rows[1].Exit != "无" || rows[1].ExitExpected || rows[3].Exit != "未确认" {
		t.Fatalf("classes: %+v", rows)
	}
	a.proxyObservations.clearDomains()
	for _, r := range a.proxyObservations.snapshot() {
		if r.Domain != "" {
			t.Fatal("domain retained after disabling")
		}
	}
	a.monitorMu.Lock()
	a.monitoringItems["_modules"] = M{"xray": false, "warp": false, "wireguard": false}
	a.monitorMu.Unlock()
	e.Outbound = "out-direct"
	a.observeProxyRoute(e)
	if len(a.proxyObservations.snapshot()) != 4 || obj(a.proxyObservationView(url.Values{})["collection"])["state"] != "disabled" {
		t.Fatal("disabled collection continued")
	}
	a.monitorMu.Lock()
	a.monitoringItems["_modules"] = M{"xray": true, "warp": false, "wireguard": false}
	a.monitorMu.Unlock()
	a.mu.Lock()
	a.components["xray"] = true
	a.mu.Unlock()
	a.connections.mu.Lock()
	a.connections.at = now()
	a.connections.summaries = M{"xray": M{"available": false, "error": "test read failure"}}
	a.connections.mu.Unlock()
	status := obj(a.proxyObservationView(url.Values{})["collection"])
	if status["state"] != "unavailable" || status["note"] == "" {
		t.Fatalf("read failure hidden: %+v", status)
	}
}
