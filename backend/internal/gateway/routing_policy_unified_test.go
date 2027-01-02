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
	s.addLocked(proxyObservation{Time: now(), Protocol: "tcp", Source: "10.0.0.1:4000", Destination: "203.0.113.9:443", evidence: proofSocket, warpSample: &warpSample{"warp|second", now()}}, at)
	if rows := s.snapshot(); len(rows) != 2 {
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
	obj(rules[0])["name"] = "公共域名列表"
	obj(rules[0])["layer"] = "public_list"
	draft := M{"block_proxy_quic": true, "rule_sets": []any{M{"name": "test", "id": "s", "profile": "gfwlist", "explicit_rules": true, "manual_order": true, "default_action": "direct", "rules": rules}}, "active_rule_set": "s"}
	d := M{"domain": "www.example.org", "ip": "8.8.8.8", "network": "udp", "protocol": "quic", "port": 443, "draft": draft}
	r, e := a.simulateRoute(d)
	if e != nil {
		t.Fatal(e)
	}
	if r["action"] != "阻断" || r["rule"] != "P3.quic" || r["rule_label"] != "P3 · 代理域名列表（QUIC）" || r["rule_note"] != quicBlockExplanation || len(r["warnings"].([]string)) == 0 || fingerprint(a.cfg) != before {
		t.Fatal(r)
	}
	d["protocol"] = ""
	r, e = a.simulateRoute(d)
	if e != nil || r["rule"] != "P3" || r["rule_label"] != "P3 · 代理域名列表" || r["rule_note"] != nil {
		t.Fatal("unidentified UDP 443 is not QUIC", r, e)
	}
	d["protocol"] = "quic"
	d["warp"] = true
	r, e = a.simulateRoute(d)
	if e != nil || r["action"] != "WARP" || r["rule"] != "P3" || r["rule_label"] != "P3 · 代理域名列表" || r["dns"] != "P3 · 代理域名列表 · WARP" || !strings.Contains(str(r["source"]), "代理域名列表") {
		t.Fatal(r, e)
	}
	d["port"] = 0
	if _, e = a.simulateRoute(d); e == nil {
		t.Fatal("accepted port 0")
	}
}

func TestSubscriptionNamesAcrossRoutingDecisions(t *testing.T) {
	a, _ := fixture(t)
	cfg := a.cfg
	a.active = "n1"
	cfg["selected"], cfg["route_profile"], cfg["active_rule_set"] = "n1", "gfwlist", "test"
	cfg["endpoints"] = []any{M{"id": "n1", "kind": "socks", "port": 1080, "enabled": true}}
	rows := []any{
		M{"name": "GFWList 直连例外", "type": "domain", "targets": []any{"own.example.org"}, "action": "direct", "network": "tcp,udp", "enabled": true},
		M{"name": "专用 · 第2条", "layer": "direct_exception", "source_kind": "gfwlist_exceptions", "type": "domain", "targets": []any{"custom.example.org"}, "action": "direct", "network": "tcp,udp", "enabled": true},
		M{"name": "GFWList 直连例外", "layer": "direct_exception", "type": "domain", "targets": []any{"list.example.org"}, "action": "direct", "network": "tcp,udp", "enabled": true},
		M{"name": "公共域名列表", "layer": "public_list", "type": "domain", "targets": []any{"proxy.example.org"}, "action": "proxy", "network": "tcp,udp", "enabled": true},
	}
	cfg["rule_sets"] = []any{M{"id": "test", "name": "test", "profile": "gfwlist", "explicit_rules": true, "manual_order": true, "rules": rows}}
	before := fingerprint(rows)
	engine, err := a.buildEngine(cfg, M{}, a.active)
	if err != nil {
		t.Fatal(err)
	}
	snaps := a.proxyRuleSnapshots(engine, map[string]proxyOutboundSnapshot{"out-direct": {class: "direct"}})
	wire, err := a.dnsWireSnapshot(true)
	if err != nil {
		t.Fatal(err)
	}
	worker, err := wire.compile()
	if err != nil {
		t.Fatal(err)
	}
	lan := a.lanDNS.policySnapshot()
	for i, want := range []string{"P3 · GFWList 直连例外", "P4 · 专用 · 第2条", "P5 · 直连域名列表", "P6 · 代理域名列表"} {
		domain := str(arr(obj(rows[i])["targets"])[0])
		found := false
		for _, snap := range snaps {
			found = found || snap.Name == want
		}
		if !found {
			t.Fatalf("missing Xray name %q", want)
		}
		for _, c := range []M{lan, worker.lan} {
			row := &dnsQueryObservation{}
			ctx := context.WithValue(context.Background(), dnsObservationContextKey{}, row)
			a.lanDNSDecisionContext(ctx, c, domain, "", "udp")
			normalizeDNSObservationStatuses(row)
			snap := buildDNSRuleSnapshots(c, false)[row.RuleID]
			if snap == nil || snap.Name != want || row.Rule != want || dnsObservationPath(row)[2].Label != want {
				t.Fatalf("DNS mismatch: want %q, got %q, snapshot %+v", want, row.Rule, snap)
			}
		}
	}
	p := worker.warp["_warp_policy"].(*warpRoutingPolicy)
	warp, dns := warpPolicyRuleSnapshots(p), buildDNSRuleSnapshots(worker.warp, true)
	for _, pair := range []struct{ domain, want string }{{"list.example.org", "P5 · 直连域名列表"}, {"proxy.example.org", "P6 · 代理域名列表"}} {
		act, rule, idx, err := warpDNSDecisionIndexed(worker.warp, pair.domain)
		if err != nil || idx < 0 {
			t.Fatalf("WARP DNS failed: %v, %d", err, idx)
		}
		snap := dns[dnsRuleSnapshotID(rule, "warp-dns-rule-", idx+1)]
		if snap == nil || snap.Name != pair.want {
			t.Fatalf("WARP DNS snapshot %+v", snap)
		}
		if act == "warp" {
			key := p.version + "/" + dnsRuleSnapshotID(nil, "rule-", idx+1)
			if warp[key] == nil || warp[key].Name != pair.want {
				t.Fatalf("WARP packet snapshot %+v", warp[key])
			}
		}
	}
	if fingerprint(rows) != before {
		t.Fatal("display aliases modified persisted rule definitions")
	}
}

func TestPrivateDomainDecisionRequiresEnabledListHit(t *testing.T) {
	c := M{"route_profile": "gfwlist", "_private_domain_targets": []string{"domain:office.example.org"}}
	snaps := buildDNSRuleSnapshots(c, true)
	for _, test := range []struct {
		domain, label string
		enabled       bool
	}{
		{"vpn.office.example.org", "P2 · 私有域名直连", true},
		{"vpn.office.example.org", "WARP 本地域名直连", false},
		{"printer", "WARP 本地域名直连", true},
	} {
		c["_private_domain_bypass"] = test.enabled
		id, label := warpPrivateDecision(c, test.domain)
		if label != test.label || snaps[id] == nil || snaps[id].Name != test.label {
			t.Fatalf("%s: wrong private rule %q / %s", test.domain, label, id)
		}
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
