package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func observationResolver(t *testing.T) *LANResolver {
	a, _ := fixture(t)
	a.applied = true
	a.cfg["capture_lan"] = true
	a.cfg["lan_dns_intercept"] = true
	a.cfg["dns_direct_servers"] = []any{"192.0.2.1", "192.0.2.2"}
	a.cfg["dns_proxy_servers"] = []any{"198.51.100.1"}
	return a.lanDNS
}

func TestDNSObservationRecordsDecisionAndNXDOMAIN(t *testing.T) {
	d := observationResolver(t)
	d.app.cfg["custom_rules"] = []any{M{"id": "test-rule", "name": "域名直连", "enabled": true, "type": "domain", "targets": []any{"domain:example.cn"}, "network": "tcp,udp", "action": "direct"}}
	d.exchange = func(_ context.Context, _, _ string, raw []byte) ([]byte, error) {
		return dnsErrorReply(raw, 3, false), nil
	}
	ctx := context.WithValue(d.app.ctx, dnsObservationPeerKey{}, "192.0.2.10:42000")
	query := testDNSQuery("www.example.cn", 28)
	reply := d.resolve(ctx, query, "203.0.113.53", "udp")
	rows := d.app.dnsObservations.snapshot(time.Now())
	if len(rows) != 1 {
		t.Fatal("query not recorded exactly once", len(rows))
	}
	r := rows[0]
	if reply[3]&15 != 3 || r.Result != "NXDOMAIN" || r.RuleID != "test-rule" || r.Rule != "P3 · 域名直连" || r.Source != "192.0.2.10" || r.Upstream != "192.0.2.1:53" || r.Type != "AAAA" || r.PolicyVersion == "" || len(r.Attempts) != 1 || r.RuleSnapshot == nil || r.RuleSnapshot.Position != 3 {
		t.Fatalf("incorrect evidence: %+v", r)
	}
	old := r.PolicyVersion
	d.app.cfg["custom_rules"] = nil
	d.invalidate()
	detail := d.app.dnsObservations.detail(r.ID)
	if detail.Rule != "P3 · 域名直连" || r.PolicyVersion != old || detail.RuleSnapshot == nil || detail.RuleSnapshot.Name != "P3 · 域名直连" {
		t.Fatal("historical decision mutated")
	}
}

func TestDNSObservationPrioritySnapshotAndWireRoundTrip(t *testing.T) {
	a, _ := fixture(t)
	a.applied = true
	a.cfg["capture_lan"] = true
	a.cfg["lan_dns_intercept"] = true
	a.cfg["dns_direct_servers"] = []any{"192.0.2.1"}
	a.cfg["dns_proxy_servers"] = []any{"198.51.100.1"}
	a.cfg["dns_private_upstreams"] = []any{M{"suffix": "corp.internal", "servers": []any{"10.0.0.53"}}}
	a.cfg["active_rule_set"] = "rs1"
	a.cfg["rule_sets"] = []any{M{
		"id":                    "rs1",
		"name":                  "测试规则集",
		"explicit_rules":        true,
		"private_domain_bypass": true,
		"default_action":        "direct",
		"rules": []any{
			M{"id": "r-ip", "name": "直连IP", "enabled": true, "type": "ip", "targets": []any{"198.51.100.0/24"}, "network": "tcp,udp", "action": "direct"},
			M{"id": "r-google", "name": "代理Google", "enabled": true, "type": "domain", "targets": []any{"domain:google.com"}, "network": "tcp,udp", "action": "proxy"},
		},
	}}

	wire, err := a.dnsWireSnapshot(false)
	if err != nil {
		t.Fatalf("dnsWireSnapshot failed: %v", err)
	}
	a.registerDNSWireSnapshots(wire)
	rt, err := wire.compile()
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}

	// Simulate worker resolving google.com using compiled wire policy (no snapshot attached on worker side)
	d := a.lanDNS
	d.exchange = func(_ context.Context, _, _ string, raw []byte) ([]byte, error) {
		return dnsErrorReply(raw, 0, false), nil
	}
	baseCtx := context.WithValue(a.ctx, dnsPolicyKey{}, rt)
	d.resolve(baseCtx, testDNSQuery("www.google.com", 1), "1.1.1.1", "udp")
	d.resolve(baseCtx, testDNSQuery("app.corp.internal", 1), "1.1.1.1", "udp")
	d.resolve(baseCtx, testDNSQuery("unknown.example.org", 1), "1.1.1.1", "udp")

	rows := a.dnsObservations.snapshot(time.Now())
	if len(rows) != 3 {
		t.Fatalf("expected 3 observations, got %d", len(rows))
	}
	byDomain := map[string]*dnsQueryObservation{}
	for _, r := range rows {
		byDomain[r.Domain] = r
	}
	g := byDomain["www.google.com"]
	if g == nil || g.Rule != "P4 · 代理Google" || g.RuleID != "r-google" || g.RuleSnapshot == nil || g.RuleSnapshot.Position != 4 {
		t.Fatalf("google rule/priority/snapshot mismatch: %+v snap=%+v", g, g.RuleSnapshot)
	}
	corp := byDomain["app.corp.internal"]
	if corp == nil || corp.Rule != "DNS例外 · 域名指定上游" || corp.RuleID != "dns-private-upstream:corp.internal" || corp.RuleSnapshot == nil {
		t.Fatalf("private upstream rule/snapshot mismatch: %+v snap=%+v", corp, corp.RuleSnapshot)
	}
	def := byDomain["unknown.example.org"]
	if def == nil || def.Rule != "default · 默认直连" || def.RuleID != "dns-default-direct" || def.RuleSnapshot == nil {
		t.Fatalf("default rule/snapshot mismatch: %+v snap=%+v", def, def.RuleSnapshot)
	}

	// Mutate config and recompile: old observations must retain original immutable snapshot
	a.cfg["rule_sets"] = []any{M{"id": "rs1", "name": "测试规则集", "explicit_rules": true, "private_domain_bypass": false, "default_action": "proxy", "rules": []any{}}}
	wire2, err := a.dnsWireSnapshot(false)
	if err != nil {
		t.Fatal(err)
	}
	a.registerDNSWireSnapshots(wire2)
	if got := a.dnsObservations.detail(g.ID); got == nil || got.RuleSnapshot == nil || got.RuleSnapshot.Name != "P4 · 代理Google" {
		t.Fatalf("historical snapshot mutated after policy update: %+v", got)
	}
}

func TestDNSObservationFailoverFallbackAndBlock(t *testing.T) {
	for _, tc := range []struct {
		name            string
		fallback, block bool
	}{{"same-group", false, false}, {"cross-group", true, false}, {"block", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			d := observationResolver(t)
			if tc.block {
				d.app.cfg["custom_rules"] = []any{M{"id": "deny", "enabled": true, "type": "domain", "targets": []any{"domain:example.cn"}, "network": "tcp,udp", "action": "block"}}
			}
			calls := 0
			d.exchange = func(_ context.Context, action, server string, raw []byte) ([]byte, error) {
				calls++
				if !tc.fallback && server == "192.0.2.2" || tc.fallback && action == "proxy" {
					return dnsErrorReply(raw, 0, false), nil
				}
				return nil, errors.New("synthetic failure")
			}
			name := "www.example.cn"
			if tc.fallback {
				name = "unknown.example.com"
			}
			d.resolve(d.app.ctx, testDNSQuery(name, 1), "203.0.113.53", "udp")
			rows := d.app.dnsObservations.snapshot(time.Now())
			if len(rows) != 1 {
				t.Fatal(len(rows))
			}
			r := rows[0]
			if tc.block {
				if calls != 0 || r.Result != "BLOCKED" || r.Upstream != "" || len(r.Attempts) != 0 {
					t.Fatal("block queried upstream", r)
				}
				return
			}
			if r.Result != "NOERROR" || !r.Failover || r.Fallback != tc.fallback {
				t.Fatalf("incorrect switching flags %+v", r)
			}
			if tc.fallback && r.FinalAction != "proxy" {
				t.Fatal("final action missing")
			}
		})
	}
}

func TestDNSObservationInternalForwardingAndDiagnostic(t *testing.T) {
	d := observationResolver(t)
	d.exchange = func(_ context.Context, _, _ string, raw []byte) ([]byte, error) {
		return dnsErrorReply(raw, 0, false), nil
	}
	d.app.systemDNS.systemRouteAt = time.Now()
	ctx := context.WithValue(d.app.ctx, dnsDiagnosticTraceKey{}, &dnsDiagnosticTrace{})
	d.app.systemDNS.resolve(ctx, testDNSQuery("www.example.cn", 1), "127.0.0.1", "udp")
	rows := d.app.dnsObservations.snapshot(time.Now())
	if len(rows) != 1 || rows[0].Entry != "系统 DNS 入口" || !rows[0].Diagnostic || rows[0].SourceBasis != "原始客户端未确认" {
		t.Fatal("forwarding counted twice or lost source", rows)
	}
	if num(d.app.dnsObservations.view(url.Values{})["total"]) != 0 || num(d.app.dnsObservations.view(url.Values{"diagnostic": {"1"}})["total"]) != 1 {
		t.Fatal("diagnostic included in business statistics")
	}
}

func TestDNSObservationBoundsFiltersAndAPI(t *testing.T) {
	a, _ := fixture(t)
	s := &a.dnsObservations
	at := time.Now()
	for i := 0; i < dnsObservationCapacity+8; i++ {
		s.add(&dnsQueryObservation{Domain: "www.example.cn", Source: "192.0.2.10", Rule: "直连", RuleID: "r", PolicyVersion: "v", Result: "NOERROR", FinalAction: "direct", ExpectedExit: "预计直连"}, at)
	}
	rows := s.snapshot(at)
	if len(rows) != dnsObservationCapacity || rows[0].ID == rows[len(rows)-1].ID {
		t.Fatal("capacity/id bound failed")
	}
	view := s.view(url.Values{"q": {"EXAMPLE.CN"}, "page": {"2"}, "page_size": {"20"}})
	if num(view["total"]) != dnsObservationCapacity || len(view["items"].([]M)) != 20 || num(view["page"]) != 2 || len(view["edges"].([]*dnsTopologyEdge)) != 4 {
		t.Fatal("pagination or topology incorrect")
	}
	node := dnsObservationPath(rows[0])[2].ID
	if num(s.view(url.Values{"node": {node}})["total"]) != dnsObservationCapacity || num(s.view(url.Values{"result": {"NXDOMAIN"}})["total"]) != 0 {
		t.Fatal("filters ignored")
	}
	for _, path := range []string{"/api/network/dns/observations", "/api/network/dns/observations/" + rows[0].ID} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "127.0.0.1:42000"
		a.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal("read API failed", w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/network/dns/observations/expired", nil)
	r.RemoteAddr = "127.0.0.1:42000"
	a.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatal("expired detail missing 404")
	}
	if len(s.snapshot(at.Add(dnsObservationTTL+time.Second))) != 0 {
		t.Fatal("TTL not enforced")
	}
}

func TestDNSObservationOutOfOrderExpiry(t *testing.T) {
	var s dnsObservationStore
	at := time.Now()
	s.add(&dnsQueryObservation{Domain: "fresh.example"}, at)
	s.add(&dnsQueryObservation{Domain: "expired.example"}, at.Add(-dnsObservationTTL-time.Second))
	rows := s.snapshot(at)
	if len(rows) != 1 || rows[0].Domain != "fresh.example" {
		t.Fatal("out-of-order expired query remained visible")
	}
}

func TestDNSObservationConcurrentStore(t *testing.T) {
	var s dnsObservationStore
	var wg sync.WaitGroup
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < dnsObservationCapacity/8+100; i++ {
				s.add(&dnsQueryObservation{Domain: "example.com", Result: "NOERROR"}, time.Now())
			}
		}()
	}
	wg.Wait()
	if len(s.snapshot(time.Now())) != dnsObservationCapacity {
		t.Fatal("concurrent capacity")
	}
}

func TestDNSObservationRequiresManagementAuthentication(t *testing.T) {
	a, _ := fixture(t)
	guard, err := NewManagementSecurity(a, "127.0.0.1:18880")
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Close()
	for _, path := range []string{"/api/network/dns/observations", "/api/network/dns/observations/expired"} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "127.0.0.1:42000"
		w := httptest.NewRecorder()
		guard.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatal("DNS query history exposed without login", w.Code)
		}
	}
}

func TestDNSObservationWarpAndPrivateDecisions(t *testing.T) {
	a, _ := fixture(t)
	for _, mode := range []string{"", "smart", "force"} {
		d := &LANResolver{app: a, warpHost: true, warpLANMode: mode}
		ctx, row := d.observeDNS(a.ctx, testDNSQuery("public.example", 1), "8.8.8.8", "udp")
		dnsObserveDecision(ctx, d.policySnapshot(), nil, "warp", mode == "smart", "WARP 接管策略")
		// A resolver-level valid reply is evidence of an upstream response, not
		// evidence of the tunnel interface or remote proxy node.
		reply := dnsErrorReply(testDNSQuery("public.example", 1), 0, false)
		dnsObserveAttempt(ctx, "warp", "1.1.1.1", "udp", time.Now(), reply, nil, true)
		if mode == "smart" {
			dnsObserveAttempt(ctx, "direct", "192.0.2.1", "udp", time.Now(), reply, nil, true)
		}
		d.finishDNSObservation(row, reply)
		if row.Fallback != (mode == "smart") || row.Failover || !strings.Contains(row.ExitBasis, "未取得") || row.Upstream == "" {
			t.Fatalf("incorrect WARP evidence %+v", row)
		}
		if mode != "" && !strings.Contains(row.Entry, mode) {
			t.Fatal("WARP LAN mode missing")
		}
	}
	d := a.lanDNS
	ctx, row := d.observeDNS(a.ctx, testDNSQuery("corp.example", 1), "192.0.2.53", "tcp")
	dnsObserveDecision(ctx, M{}, nil, "private", false, "域名指定上游")
	reply := dnsErrorReply(testDNSQuery("corp.example", 1), 0, false)
	dnsObserveAttempt(ctx, "private", "192.0.2.53", "udp→tcp", time.Now(), reply, nil, true)
	d.finishDNSObservation(row, reply)
	if row.FinalAction != "private" || row.Upstream != "192.0.2.53:53" || row.Attempts[0].Transport != "udp→tcp" {
		t.Fatal("private upstream evidence lost")
	}
}

func TestDNSObservationAnswersAndTimeout(t *testing.T) {
	query := testDNSQuery("www.example.com", 1)
	reply := dnsErrorReply(query, 0, false)
	reply[7] = 1
	reply = append(reply, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 192, 0, 2, 9)
	if values := dnsObservationAnswers(reply); len(values) != 1 || values[0] != "A 192.0.2.9" {
		t.Fatal(values)
	}
	for i := 0; i < len(reply); i++ {
		dnsObservationAnswers(reply[:i])
	}
	d := observationResolver(t)
	ctx, row := d.observeDNS(d.app.ctx, query, "1.1.1.1", "udp")
	dnsObserveDecision(ctx, M{}, nil, "direct", false, "default")
	expired, cancel := context.WithCancel(ctx)
	cancel()
	dnsObserveAttempt(expired, "direct", "192.0.2.1", "tcp", time.Now(), nil, context.DeadlineExceeded, false)
	d.finishDNSObservation(row, dnsErrorReply(query, 2, false))
	if row.Result != "TIMEOUT" || !strings.Contains(row.Attempts[0].Error, "超时") {
		t.Fatal(row)
	}
}

func TestDNSObservationViewExposesAnswerIPsAndFilterSort(t *testing.T) {
	a, _ := fixture(t)
	s := &a.dnsObservations
	at := time.Now()
	s.add(&dnsQueryObservation{Domain: "baidu.com", Type: "A", Source: "172.20.18.96", Rule: "直连", RuleID: "r1", PolicyVersion: "v1", Result: "NOERROR", FinalAction: "direct", ExpectedExit: "预计直连", Answers: []string{"CNAME www.a.shifen.com", "A 110.242.74.102", "A 111.63.65.247"}}, at)
	s.add(&dnsQueryObservation{Domain: "google.com", Type: "A", Source: "172.20.18.96", Rule: "代理", RuleID: "r2", PolicyVersion: "v1", Result: "NOERROR", FinalAction: "warp", ExpectedExit: "WARP", Answers: []string{"A 142.250.190.78"}}, at.Add(time.Second))
	if err := validateObservationQuery(url.Values{"f_answers": {"111.63.65.247"}, "sort": {"answers"}, "direction": {"asc"}}, dnsObservationFields); err != nil {
		t.Fatalf("answers filter/sort rejected: %v", err)
	}
	filtered := s.view(url.Values{"f_answers": {"111.63.65.247"}})
	items := filtered["items"].([]M)
	if num(filtered["total"]) != 1 || len(items) != 1 || items[0]["domain"] != "baidu.com" {
		t.Fatalf("expected baidu.com filtered by answer IP, got %+v", filtered)
	}
	ips, ok := items[0]["answer_ips"].([]string)
	if !ok || len(ips) != 2 || ips[0] != "110.242.74.102" || ips[1] != "111.63.65.247" {
		t.Fatalf("expected answer_ips exposed in list view, got %#v", items[0]["answer_ips"])
	}
	sorted := s.view(url.Values{"sort": {"answers"}, "direction": {"asc"}})["items"].([]M)
	if len(sorted) != 2 || sorted[0]["domain"] != "baidu.com" || sorted[1]["domain"] != "google.com" {
		t.Fatalf("unexpected answers sort order: %+v", sorted)
	}
}

func BenchmarkDNSObservation(b *testing.B) {
	query := testDNSQuery("www.example.com", 1)
	reply := dnsErrorReply(query, 0, false)
	b.Run("parse-baseline", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			parseDNSQuestion(query)
		}
	})
	b.Run("record", func(b *testing.B) {
		d := &LANResolver{app: &App{}}
		b.ReportAllocs()
		for b.Loop() {
			ctx, row := d.observeDNS(context.Background(), query, "1.1.1.1", "udp")
			dnsObserveDecision(ctx, M{"_dns_policy_version": "v"}, nil, "direct", false, "default")
			dnsObserveAttempt(ctx, "direct", "192.0.2.1", "tcp", time.Now(), reply, nil, true)
			d.finishDNSObservation(row, reply)
		}
	})
	b.Run("view-full-window", func(b *testing.B) {
		var s dnsObservationStore
		for i := 0; i < dnsObservationCapacity; i++ {
			s.add(&dnsQueryObservation{Domain: "example.com", Source: "192.0.2.10", Rule: "直连", RuleID: "r", Result: "NOERROR"}, time.Now())
		}
		b.ReportAllocs()
		for b.Loop() {
			s.view(url.Values{})
		}
	})
}
