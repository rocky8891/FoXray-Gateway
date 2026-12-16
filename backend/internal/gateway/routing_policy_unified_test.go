package gateway

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUnifiedDNSExclusionAndFallback(t *testing.T) {
	a, _ := fixture(t)
	a.cfg["dns_force_proxy"] = true
	a.cfg["vpn_exclusions"] = M{"mode": "custom", "domains": []any{"example.org"}}
	a.cfg["custom_rules"] = []any{M{"type": "domain", "targets": []any{"example.org"}, "action": "block", "enabled": true, "network": "all"}}
	a.cfg["rule_sets"] = []any{}
	a.cfg["dns_direct_fallback"] = false
	p, err := a.dnsWireSnapshot(false)
	if err != nil {
		t.Fatal(err)
	}
	worker, err := p.compile()
	if err != nil {
		t.Fatal(err)
	}
	for _, cfg := range []M{a.lanDNS.policySnapshot(), worker.lan} {
		act, fallback := a.lanDNSDecision(cfg, "www.example.org", "", "udp")
		if act != "direct" || fallback {
			t.Errorf("excluded domain got %s, fallback %t", act, fallback)
		}
		if a.lanDNSAction(cfg, "notexample.org", "", "udp") != "proxy" {
			t.Error("excluded unrelated suffix")
		}
		cfg["dns_force_proxy"] = false
		if _, ok := a.lanDNSDecision(cfg, "unknown.test", "", "udp"); ok {
			t.Error("disabled fallback ignored")
		}
	}
}

func TestWarpNoRuleReuseAcrossSockets(t *testing.T) {
	s := &proxyObservationStore{}
	at := time.Now()
	s.addLocked(proxyObservation{Entry: "Xray / tun", Protocol: "tcp", Destination: "203.0.113.9:443", Time: now(), Rule: "P4", OutboundTag: "out-warp", linkedKernelKey: "warp|first"}, at)
	ok, row, _ := s.correlateXrayWarpLocked("warp|second", "tcp", "10.0.0.1:4000", "203.0.113.9:443", "warp", now(), now(), at)
	if ok || row != nil {
		t.Fatal("a previously linked core event was reused for a different socket")
	}
}

func TestDNSSpecificUpstreamPrecedence(t *testing.T) {
	a, _ := fixture(t)
	c := M{"dns_private_upstreams": []any{M{"suffix": "corp.test", "servers": []any{"10.0.0.1"}}}, "dns_force_proxy": true}
	row := &dnsQueryObservation{}
	ctx := context.WithValue(context.Background(), dnsObservationContextKey{}, row)
	if act, fb := a.lanDNSDecisionContext(ctx, c, "a.corp.test", "", "tcp"); act != "private" || fb || row.RuleID != "dns-private-upstream:corp.test" {
		t.Fatalf("unexpected %s / %s", act, row.RuleID)
	}
}

func TestSimulateRouteDraft(t *testing.T) {
	a, _ := fixture(t)
	a.active = "node1"
	a.cfg["endpoints"] = []any{M{"id": "node1", "enabled": true}}
	before := fingerprint(a.cfg)
	rules := []any{M{"enabled": true, "type": "domain", "targets": []any{"example.org"}, "network": "tcp,udp", "action": "proxy"}, M{"enabled": true, "type": "domain", "targets": []any{"domain:example.org"}, "network": "tcp,udp", "action": "direct"}}
	draft := M{"block_proxy_quic": true, "rule_sets": []any{M{"name": "test", "id": "s", "profile": "gfwlist", "explicit_rules": true, "default_action": "direct", "rules": rules}}, "active_rule_set": "s"}
	d := M{"domain": "www.example.org", "ip": "8.8.8.8", "network": "udp", "protocol": "quic", "port": 443, "draft": draft}
	r, e := a.simulateRoute(d)
	if e != nil {
		t.Fatal(e)
	}
	if r["action"] != "阻断" || r["rule"] != "P3.quic" || len(r["warnings"].([]string)) == 0 || fingerprint(a.cfg) != before {
		t.Fatal(r)
	}
	d["warp"] = true
	r, e = a.simulateRoute(d)
	if e != nil || r["action"] != "WARP" || r["rule"] != "P3" {
		t.Fatal(r, e)
	}
	d["port"] = 0
	if _, e = a.simulateRoute(d); e == nil {
		t.Fatal("accepted port 0")
	}
}

func TestDNSStrictNoCrossGroup(t *testing.T) {
	a, _ := fixture(t)
	a.applied = true
	a.cfg["capture_lan"] = true
	a.cfg["lan_dns_intercept"] = true
	a.cfg["dns_direct_fallback"] = false
	a.cfg["dns_direct_servers"] = []any{"192.0.2.1", "192.0.2.2"}
	trials := 0
	a.lanDNS.exchange = func(_ context.Context, action, server string, q []byte) ([]byte, error) {
		trials++
		if action != "direct" {
			t.Fatal(action)
		}
		return dnsErrorReply(q, 2, false), nil
	}
	reply := a.lanDNS.resolve(a.ctx, testDNSQuery("unknown.example.com", 1), "", "udp")
	if reply[3]&15 != 2 || trials != 2 {
		t.Fatal("unexpected fallback", trials)
	}
}

func TestCooldownDoesNotSkipDirectGroup(t *testing.T) {
	a, _ := fixture(t)
	a.applied = true
	a.cfg["capture_lan"] = true
	a.cfg["lan_dns_intercept"] = true
	a.cfg["dns_direct_servers"] = []any{"192.0.2.1"}
	a.lanDNS.cooldown["direct|192.0.2.1"] = time.Now().Add(time.Minute)
	a.lanDNS.exchange = func(_ context.Context, action, server string, q []byte) ([]byte, error) {
		if action != "direct" {
			t.Fatal(action)
		}
		return dnsErrorReply(q, 0, false), nil
	}
	reply := a.lanDNS.resolve(a.ctx, testDNSQuery("unknown.example.com", 1), "", "udp")
	if reply[3]&15 != 0 {
		t.Fatal("direct retry failed")
	}
}

func TestSimulateRouteHTTPNoControlWrites(t *testing.T) {
	a, runner := fixture(t)
	for _, readonly := range []bool{true, false} {
		a.readonly = readonly
		req := httptest.NewRequest("POST", "http://127.0.0.1/api/rulesets/simulate", strings.NewReader(`{"domain":"example.org","network":"tcp","port":443,"draft":{"route_profile":"global","rule_sets":[],"active_rule_set":"","dns_direct_fallback":false}}`))
		req.RemoteAddr = "127.0.0.1:48002"
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		a.ServeHTTP(rr, req)
		if rr.Code != 200 || !strings.Contains(rr.Body.String(), "action") {
			t.Fatal(rr.Code, rr.Body.String())
		}
		if len(runner.calls) != 0 {
			t.Fatal("preview invoked system commands")
		}
	}
}
