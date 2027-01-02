package gateway

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func rewriteRule() M {
	return M{"domain": "Office.Example.", "ipv4": "10.2.3.4", "ipv6": "fd00::4", "enabled": true, "remark": "UI-only note"}
}

func TestDNSRewriteValidation(t *testing.T) {
	for _, bad := range []M{
		{"domain": "*.example"}, {"domain": "*"}, {"domain": "*.*.example.test"}, {"domain": "a*.example.test"}, {"domain": "a.*.example.test"}, {"domain": "*.10.2.3.4"},
		{"domain": "10.2.3.4"}, {"domain": "a..b"}, {"domain": "https://a.example"},
		{"domain": "999.1.2.3"}, {"domain": "010.0.0.1"}, {"domain": "bad_name.test"}, {"domain": "a.example.."},
		{"domain": strings.Repeat("x", 64) + ".test"}, {"remark": strings.Repeat("字", 201)},
		{"domain": "bad.example:80"}, {"ipv4": "999.1.1.1"}, {"ipv4": "::1"}, {"ipv6": "1.1.1.1"},
		{"ipv6": "fe80::1%en0"}, {"ipv6": "::ffff:10.1.1.1"}, {"ipv4": "", "ipv6": ""},
		{"enabled": "true"}, {"remark": 123}, {"extra": "unsafe"},
	} {
		row := rewriteRule()
		for k, v := range bad {
			row[k] = v
		}
		if _, err := normalizeDNSRewrites(M{"dns_rewrites": []any{row}}); err == nil {
			t.Fatal(bad)
		}
	}
	for _, good := range []string{"*.amy2024.top", "*.Lab.Example.Test."} {
		row := rewriteRule()
		row["domain"] = good
		got, err := normalizeDNSRewrites(M{"dns_rewrites": []any{row}})
		if err != nil || len(got) != 1 || got[0].Domain != strings.ToLower(strings.TrimSuffix(good, ".")) {
			t.Fatal(good, got, err)
		}
	}
	if _, err := normalizeDNSRewrites(M{"dns_rewrites": []any{rewriteRule(), M{"domain": "office.example", "ipv4": "10.0.0.1", "enabled": false}}}); err == nil {
		t.Fatal("duplicate accepted")
	}
	if _, err := normalizeDNSRewrites(M{"dns_rewrites": []any{
		M{"domain": "amy2024.top", "ipv4": "192.168.1.2", "enabled": true, "remark": ""},
		M{"domain": "*.amy2024.top", "ipv4": "192.168.1.3", "enabled": true, "remark": ""},
	}}); err != nil {
		t.Fatal("exact and wildcard for same base domain should coexist", err)
	}
	if _, err := normalizeDNSRewrites(M{}); err != nil {
		t.Fatal(err)
	}
	if _, err := normalizeDNSRewrites(M{"dns_rewrites": make([]any, 4097)}); err == nil {
		t.Fatal("over capacity")
	}
}

func TestDNSRewriteQuestionBoundaries(t *testing.T) {
	d := observationResolver(t)
	d.app.cfg["dns_rewrites"] = []any{rewriteRule()}
	d.exchange = func(context.Context, string, string, []byte) ([]byte, error) {
		t.Fatal("unexpected upstream query")
		return nil, nil
	}
	query := testDNSQuery("office.example", 1)
	// Single label containing a literal dot, or a pointer into discarded bytes.
	literal := append(slices.Clone(query[:12]), byte(len("office.example")))
	literal = append(literal, "office.example"...)
	literal = append(literal, 0, 0, 1, 0, 1)
	pointer := append(slices.Clone(query[:12]), 0xc0, 18, 0, 1, 0, 1)
	pointer = append(pointer, query[12:]...)
	for _, raw := range [][]byte{literal, pointer, query[:len(query)-1]} {
		if got := d.resolve(d.app.ctx, raw, "", "udp"); len(got) != 12 || got[3]&15 != 1 || got[5] != 0 {
			t.Fatalf("malformed question echoed: %x", got)
		}
	}
	query[len(query)-1] = 3
	if got := d.resolve(d.app.ctx, query, "", "udp"); got[3]&15 != 5 || got[7] != 0 {
		t.Fatal("non-IN query must not escape to an upstream")
	}
}

func TestDNSRewriteReadOnlyAPI(t *testing.T) {
	a, f := fixture(t)
	before := fingerprint(a.cfg)
	post := func(path, body string, code int) M {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "http://localhost"+path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:10001"
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		var out M
		if w.Code != code || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(path, w.Code)
		}
		return out
	}
	const check = "/api/network/dns/rewrite-check"
	result := post(check, `{"domains":["test.invalid"]}`, 200)
	if len(result) != 2 || result["incomplete"] == nil || result["conflicts"] == nil {
		t.Fatal("unexpected check output")
	}
	for key := range obj(result["conflicts"]) {
		if key != "test.invalid" {
			t.Fatal("unrequested name")
		}
	}
	post(check, `{"domains":["*.example"]}`, 400)
	post(check, `{"domains":[]}`, 400)
	post("/api/config", `{"dns_rewrites":[]}`, 409)
	if fingerprint(a.cfg) != before || len(f.calls) != 0 {
		t.Fatal("read-only request mutated state")
	}
}

func TestDNSRewriteWarpAddressSync(t *testing.T) {
	a, f := fixture(t)
	a.cfg["route_profile"] = "global"
	r := rewriteRule()
	a.cfg["dns_rewrites"] = []any{r}
	d := a.warpHostDNS
	q := testDNSQuery("office.example", 1)
	if got := d.resolve(a.ctx, q, "", "udp"); got[7] != 1 || len(a.readWarpDNSCache()) != 0 || len(f.calls) > 0 {
		t.Fatal("private IP should not touch WARP sets")
	}
	r["ipv4"] = "203.0.113.8"
	d.invalidate()
	if got := d.resolve(a.ctx, q, "", "udp"); got[7] != 1 || num(obj(a.readWarpDNSCache()["office.example"])["203.0.113.8"]) <= now() {
		t.Fatal("missing WARP address")
	}
	f.fail = "list chain"
	trace := &dnsDiagnosticTrace{}
	ctx := context.WithValue(a.ctx, dnsDiagnosticTraceKey{}, trace)
	got := d.resolve(ctx, q, "", "tcp")
	if got[3]&15 != 2 || got[7] != 0 || !slices.Contains(trace.stages, dnsRewriteWarpFailure) {
		t.Fatal("stale WARP policy did not fail closed")
	}
}

func TestDNSRewriteSyncRollback(t *testing.T) {
	a, f := fixture(t)
	a.cfg["enabled"] = true
	a.applied = true
	a.cfg["route_profile"] = "global"
	save := func(row M) error { return a.saveXraySettings(M{"dns_rewrites": []any{row}}) }
	if err := save(rewriteRule()); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range f.calls {
		if strings.Contains(strings.Join(cmd, " "), "xray") {
			t.Fatal("DNS-only save touched Xray")
		}
	}
	before := fingerprint(a.cfg)
	// Simulate an unavailable independent worker with no IPC endpoint.
	a.dnsControl = &dnsManager{dirty: make(chan struct{}, 1)}
	t.Cleanup(func() { a.dnsControl = nil })
	row := rewriteRule()
	row["ipv4"] = "192.0.2.42"
	if err := save(row); err == nil {
		t.Fatal("DNS synchronization failure ignored")
	}
	var disk M
	if err := readJSON(filepath.Join(a.base, "config.json"), &disk); err != nil || fingerprint(a.cfg) != before || fingerprint(disk["dns_rewrites"]) != fingerprint(a.cfg["dns_rewrites"]) || len(a.dnsControl.dirty) != 1 {
		t.Fatal("old DNS policy was not restored for retry", err)
	}
}

func TestDNSRewriteEmptyDiagnostic(t *testing.T) {
	d := observationResolver(t)
	r := rewriteRule()
	delete(r, "ipv4")
	d.app.cfg["dns_rewrites"] = []any{r}
	result, err := d.app.measureResolverDNS(d.app.ctx, "127.0.0.1", 1053, "office.example", false, d)
	d.app.enrichDNSDiagnosticPath(d.app.ctx, M{"mode": "policy"}, result, time.Now())
	if err == nil || !yes(result["dns_rewrite_nodata"]) || result["dns_forward_action"] != "rewrite" || result["dns_actual_upstream"] != nil || result["upstream_attempts"] != 0 {
		t.Fatal("IPv6-only rule should return a local empty A result", result, err)
	}
}

func TestDNSRewriteQueriesAndObservations(t *testing.T) {
	d := observationResolver(t)
	a := d.app
	a.cfg["dns_force_proxy"] = true
	a.cfg["dns_private_upstreams"] = []any{M{"suffix": "example", "servers": []any{"127.0.0.1"}}}
	a.cfg["dns_rewrites"] = []any{rewriteRule()}
	calls := 0
	d.exchange = func(_ context.Context, action, server string, q []byte) ([]byte, error) {
		calls++
		if action != "private" || server != "127.0.0.1" {
			t.Fatal(action, server)
		}
		return dnsErrorReply(q, 3, false), nil
	}
	for _, network := range []string{"tcp", "udp"} {
		for _, port := range []int{1053, 1054, 1055, 1056, 1057} {
			a.systemDNS.systemRouteAt = time.Now()
			resolver := a.resolverAt(port)
			for _, kind := range []uint16{1, 28, 16, 64, 65, 255} {
				q := testDNSQuery("OFFICE.Example", kind)
				ctx := context.WithValue(a.ctx, dnsDiagnosticTraceKey{}, &dnsDiagnosticTrace{})
				response := resolver.resolve(ctx, q, "192.0.2.53", network)
				if !validDNSReply(q, response) || response[3]&15 != 0 || calls != 0 {
					t.Fatal(network, port, kind, response)
				}
				ip := map[uint16]string{1: "10.2.3.4", 28: "fd00::4"}[kind]
				if ip == "" {
					if response[7] != 0 || len(response) != len(q) {
						t.Fatal("expected NODATA", kind, response)
					}
				} else {
					rr := response[len(q):]
					if len(rr) < 12 || response[7] != 1 || binary.BigEndian.Uint32(rr[6:10]) != 60 || binary.BigEndian.Uint16(rr[2:4]) != kind || !slices.Equal(rr[12:], netip.MustParseAddr(ip).AsSlice()) {
						t.Fatal(rr)
					}
				}
			}
		}
	}
	q := testDNSQuery("office.example", 1)
	d.resolve(a.ctx, q, "192.0.2.53", "udp")
	row := a.dnsObservations.snapshot(time.Now())[0]
	if row.InitialAction != "rewrite" || row.RuleSnapshot == nil || row.RuleSnapshot.Name != "DNS 改写" || len(row.Attempts) != 0 || row.ExpectedExit != "本地应答" || row.Upstream != "未请求上游" || !slices.Contains(dnsObservationIPs(row.Answers), "10.2.3.4") {
		t.Fatalf("%+v", row)
	}
	if d.resolve(a.ctx, testDNSQuery("sub.office.example", 1), "192.0.2.53", "udp")[3]&15 != 3 || calls != 1 {
		t.Fatal("subdomain must keep upstream policy")
	}
	rule := rewriteRule()
	rule["enabled"] = false
	a.cfg["dns_rewrites"] = []any{rule}
	d.invalidate()
	if d.resolve(a.ctx, q, "192.0.2.53", "tcp")[3]&15 != 3 || calls != 2 {
		t.Fatal("disabled should use previous policy")
	}
}

func TestDNSRewriteWorkerAndSave(t *testing.T) {
	a, _ := fixture(t)
	a.cfg["route_profile"] = "global"
	row := rewriteRule()
	delete(row, "ipv6")
	data := M{"dns_rewrites": []any{row}}
	for _, warp := range []bool{false, true} {
		sim, err := a.simulateRoute(M{"domain": "office.example", "network": "tcp", "port": 443, "draft": data, "warp": warp})
		if err != nil || !strings.Contains(str(sim["dns"]), "10.2.3.4") || len(arr(a.cfg["dns_rewrites"])) != 0 {
			t.Fatal(sim, err)
		}
	}
	if err := a.saveXraySettings(data); err != nil {
		t.Fatal(err)
	}
	disk := M{}
	if err := readJSON(filepath.Join(a.base, "config.json"), &disk); err != nil || obj(arr(disk["dns_rewrites"])[0])["domain"] != "office.example" {
		t.Fatal("not persisted", err)
	}
	wire, err := a.dnsWireSnapshot(false)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(wire)
	if strings.Contains(string(raw), "UI-only") || len(wire.Rewrites) != 1 {
		t.Fatal("bad worker projection")
	}
	rt, err := wire.compile()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(a.ctx, dnsPolicyKey{}, rt)
	a.systemDNS.systemRouteAt = time.Now()
	q := testDNSQuery("office.example", 28)
	if reply := a.systemDNS.resolve(ctx, q, "", "udp"); !validDNSReply(q, reply) || reply[7] != 0 || reply[3]&15 != 0 {
		t.Fatal("AAAA leaked", reply)
	}
	if err := a.saveXraySettings(M{"dns_rewrites": []any{row, row}}); err == nil {
		t.Fatal("invalid edit accepted")
	}
	if fingerprint(a.cfg["dns_rewrites"]) != fingerprint(disk["dns_rewrites"]) {
		t.Fatal("invalid update changed config")
	}
	if err := a.saveXraySettings(M{"dns_rewrites": []any{}}); err != nil {
		t.Fatal(err)
	}
	newer, err := a.dnsWireSnapshot(false)
	if err != nil || len(newer.Rewrites) > 0 || fingerprint(wire) == fingerprint(newer) {
		t.Fatal("stale rewrite after delete", err)
	}
	if rec, ok := dnsRewriteMatch(rt.lan, "office.example"); !ok || rec.IPv4 != "10.2.3.4" {
		t.Fatal("in-flight snapshot changed")
	}
}

func TestDNSRewriteLegacyAndTrace(t *testing.T) {
	s := newDNSRewriteSources()
	s.scan([]byte("10.2.3.4 lab OFFICE.example # tag\n"), true)
	s.scan([]byte("local=/example/\nhost-record=office.example,10.2.3.4\naddress=/other.example/10.0.0.1\n"), false)
	if len(s.lookup("office.example")) != 3 || len(s.lookup("sub.office.example")) != 1 || len(s.lookup("notexample")) != 0 {
		t.Fatal(s)
	}
	a, _ := fixture(t)
	trace := &dnsDiagnosticTrace{}
	ctx := context.WithValue(a.ctx, dnsDiagnosticTraceKey{}, trace)
	dnsTraceStage(ctx, dnsRewriteStage)
	result := M{}
	dnsTraceResult(result, trace)
	a.enrichDNSDiagnosticPath(ctx, M{}, result, time.Now())
	if result["dns_forward_action"] != "rewrite" || result["dns_actual_upstream"] != nil || result["upstream_attempts"] != 0 {
		t.Fatal(result)
	}
}

func TestDNSRewriteWildcardAndPrivateUpstreams(t *testing.T) {
	d := observationResolver(t)
	a := d.app
	a.cfg["dns_private_upstreams"] = []any{
		M{"suffix": "amy2024.top", "servers": []any{"127.0.0.1"}, "enabled": true, "remark": "内网 DNS"},
		M{"suffix": "disabled.test", "servers": []any{"127.0.0.2"}, "enabled": false, "remark": "停用项"},
	}
	a.cfg["dns_rewrites"] = []any{
		M{"domain": "*.amy2024.top", "ipv4": "192.168.1.3", "ipv6": "", "enabled": true, "remark": "泛域名"},
		M{"domain": "*.lab.amy2024.top", "ipv4": "192.168.1.4", "ipv6": "", "enabled": true, "remark": "更长通配"},
		M{"domain": "kettu.amy2024.top", "ipv4": "192.168.1.9", "ipv6": "", "enabled": true, "remark": "精确覆盖"},
	}
	if err := validateDNSPrivateUpstreams(a.cfg); err != nil {
		t.Fatal(err)
	}
	if _, servers := dnsPrivateMatch(a.cfg, "x.disabled.test"); len(servers) != 0 {
		t.Fatal("disabled private upstream matched")
	}
	if err := validateDNSPrivateUpstreams(M{"dns_private_upstreams": []any{M{"suffix": "bad.test", "servers": []any{"10.0.0.1"}, "enabled": "yes"}}}); err == nil {
		t.Fatal("invalid enabled accepted")
	}
	if err := validateDNSPrivateUpstreams(M{"dns_private_upstreams": []any{M{"suffix": "bad.test", "servers": []any{"10.0.0.1"}, "remark": strings.Repeat("字", 201)}}}); err == nil {
		t.Fatal("overlong remark accepted")
	}
	calls := 0
	d.exchange = func(_ context.Context, action, server string, q []byte) ([]byte, error) {
		calls++
		return dnsErrorReply(q, 3, false), nil
	}
	expectIP := func(domain, want string) {
		t.Helper()
		q := testDNSQuery(domain, 1)
		resp := d.resolve(a.ctx, q, "192.0.2.53", "udp")
		if !validDNSReply(q, resp) || resp[3]&15 != 0 || resp[7] != 1 {
			t.Fatalf("%s: unexpected reply %x", domain, resp)
		}
		rr := resp[len(q):]
		if !slices.Equal(rr[12:], netip.MustParseAddr(want).AsSlice()) {
			t.Fatalf("%s: got %v want %s", domain, rr[12:], want)
		}
	}
	// Exact beats wildcard; longer wildcard beats shorter; multi-level subdomain matches.
	expectIP("kettu.amy2024.top", "192.168.1.9")
	expectIP("nas.amy2024.top", "192.168.1.3")
	expectIP("a.b.amy2024.top", "192.168.1.3")
	expectIP("x.lab.amy2024.top", "192.168.1.4")
	if calls != 0 {
		t.Fatalf("unexpected upstream calls: %d", calls)
	}
	// Bare domain must NOT be matched by *.amy2024.top; falls through to private upstream.
	if resp := d.resolve(a.ctx, testDNSQuery("amy2024.top", 1), "192.0.2.53", "udp"); resp[3]&15 != 3 || calls != 1 {
		t.Fatalf("bare domain should not match wildcard: rcode=%d calls=%d", resp[3]&15, calls)
	}
	// Wildcard observation carries rule name.
	var foundWild bool
	for _, row := range a.dnsObservations.snapshot(time.Now()) {
		if row.Domain == "a.b.amy2024.top" && row.RuleSnapshot != nil && row.RuleSnapshot.Name == "DNS 改写 · *.amy2024.top" {
			foundWild = true
		}
	}
	if !foundWild {
		t.Fatal("missing wildcard observation metadata")
	}
	// Wildcard conflict scan detects both parent dnsmasq and subdomain hosts entries.
	src := newDNSRewriteSources()
	src.requested = map[string]bool{"amy2024.top": true, "top": true}
	src.wildcardRequested = map[string]bool{"amy2024.top": true}
	src.scan([]byte("192.168.1.3 sub.amy2024.top\n192.168.1.9 other.test\n"), true)
	src.scan([]byte("local=/amy2024.top/\n"), false)
	if hits := src.lookup("*.amy2024.top"); len(hits) != 2 {
		t.Fatalf("unexpected wildcard conflict hits: %v", hits)
	}
	// Worker projection omits disabled private upstreams and UI remarks.
	wire, err := a.dnsWireSnapshot(false)
	if err != nil || len(wire.Private) != 1 || wire.Private[0].Suffix != "amy2024.top" {
		t.Fatalf("bad private projection: %+v err=%v", wire, err)
	}
	// Simulation resolves wildcard multi-level subdomain and leaves bare domain to private upstream.
	simSub, err := a.simulateRoute(M{"domain": "a.b.amy2024.top", "network": "tcp", "port": 443, "draft": a.cfg})
	if err != nil || !strings.Contains(str(simSub["dns"]), "192.168.1.3") || !strings.Contains(str(simSub["dns_source"]), "*.amy2024.top") {
		t.Fatalf("bad wildcard simulation: %+v err=%v", simSub, err)
	}
	simBare, err := a.simulateRoute(M{"domain": "amy2024.top", "network": "tcp", "port": 443, "draft": a.cfg})
	if err != nil || strings.Contains(str(simBare["dns"]), "DNS 改写") {
		t.Fatalf("bare domain matched wildcard in simulation: %+v err=%v", simBare, err)
	}
}

func TestDNSRewriteAndPrivateMultiDomainAggregation(t *testing.T) {
	d := observationResolver(t)
	a := d.app
	a.cfg["dns_rewrites"] = []any{
		M{
			"domains": []any{"Kettu.Amy2024.top.", "nas.amy2024.top", "*.lab.amy2024.top"},
			"ipv4":    "192.168.1.3",
			"ipv6":    "fd00::3",
			"enabled": true,
			"remark":  "同机反代组",
		},
	}
	a.cfg["dns_private_upstreams"] = []any{
		M{
			"suffixes": []any{"corp.internal", "dev.internal"},
			"servers":  []any{"10.0.0.53"},
			"enabled":  true,
			"remark":   "内网多后缀",
		},
	}
	// Duplicate inside same multi-domain row or empty domains list must fail.
	if _, err := normalizeDNSRewrites(M{"dns_rewrites": []any{M{"domains": []any{"a.example.test", "A.example.test."}, "ipv4": "10.0.0.1", "enabled": true}}}); err == nil {
		t.Fatal("duplicate inside row accepted")
	}
	if _, err := normalizeDNSRewrites(M{"dns_rewrites": []any{M{"domains": []any{}, "ipv4": "10.0.0.1", "enabled": true}}}); err == nil {
		t.Fatal("empty domains accepted")
	}
	if err := validateDNSPrivateUpstreams(M{"dns_private_upstreams": []any{M{"suffixes": []any{"dup.test", "dup.test"}, "servers": []any{"10.0.0.53"}}}}); err == nil {
		t.Fatal("duplicate suffix inside row accepted")
	}
	if err := validateDNSPrivateUpstreams(a.cfg); err != nil {
		t.Fatal(err)
	}
	enabled, err := normalizeDNSRewrites(a.cfg)
	if err != nil || len(enabled) != 3 {
		t.Fatalf("expected 3 enabled rewrite wires, got %d err=%v", len(enabled), err)
	}
	stored := obj(arr(a.cfg["dns_rewrites"])[0])
	if str(stored["domain"]) != "kettu.amy2024.top" || len(arr(stored["domains"])) != 3 {
		t.Fatalf("bad normalized multi-domain rewrite: %+v", stored)
	}
	d.invalidate()
	for _, queryName := range []string{"kettu.amy2024.top", "nas.amy2024.top", "app.lab.amy2024.top"} {
		q := testDNSQuery(queryName, 1)
		resp := d.resolve(a.ctx, q, "192.0.2.53", "udp")
		if !validDNSReply(q, resp) || resp[3]&15 != 0 || resp[7] != 1 {
			t.Fatalf("%s: unexpected reply %x", queryName, resp)
		}
		rr := resp[len(q):]
		if !slices.Equal(rr[12:], netip.MustParseAddr("192.168.1.3").AsSlice()) {
			t.Fatalf("%s: wrong ip %v", queryName, rr[12:])
		}
	}
	for _, suffixQuery := range []string{"a.corp.internal", "b.dev.internal"} {
		if _, servers := dnsPrivateMatch(a.cfg, suffixQuery); len(servers) != 1 || servers[0] != "10.0.0.53" {
			t.Fatalf("%s: multi-suffix upstream did not match: %v", suffixQuery, servers)
		}
	}
	wire, err := a.dnsWireSnapshot(false)
	if err != nil || len(wire.Rewrites) != 3 || len(wire.Private) != 2 {
		t.Fatalf("bad wire projection: rewrites=%d private=%d err=%v", len(wire.Rewrites), len(wire.Private), err)
	}
	sim, err := a.simulateRoute(M{"domain": "nas.amy2024.top", "network": "tcp", "port": 443, "draft": a.cfg})
	if err != nil || !strings.Contains(str(sim["dns"]), "192.168.1.3") {
		t.Fatalf("bad multi-domain simulation: %+v err=%v", sim, err)
	}
}
