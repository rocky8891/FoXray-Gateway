package gateway

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProxyRuleSnapshotsAreExactImmutableAndPublic(t *testing.T) {
	a, _ := fixture(t)
	engine := M{"outbounds": []any{M{"tag": "out-direct", "protocol": "freedom", "settings": M{"password": "test-secret-outbound"}}}, "routing": M{"rules": []any{
		M{"type": "field", "inboundTag": []string{"tun"}, "domain": []string{"domain:example.com"}, "port": "443", "outboundTag": "out-direct"},
		M{"type": "field", "inboundTag": []string{"tun"}, "ip": []string{"198.51.100.0/24"}, "outboundTag": "out-direct", "user": []string{"test-secret-user"}},
	}}}
	write := func() {
		t.Helper()
		a.attachRoutingWebhooks(engine)
		raw, _ := json.Marshal(engine)
		if err := os.WriteFile(filepath.Join(a.base, "engine.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Now().Add(-time.Second)
		_ = os.Chtimes(filepath.Join(a.base, "engine.json"), stamp, stamp)
	}
	write()
	rules := arr(obj(engine["routing"])["rules"])
	event := routeEvent{Timestamp: time.Now().Unix(), Inbound: "tun", Outbound: "out-direct", Network: "tcp", Source: "192.0.2.1:1234", Original: "198.51.100.1:443", PolicyVersion: routingEventVersion(engine)}
	for _, r := range rules {
		callback := str(obj(obj(r)["webhook"])["url"])
		event.RuleID = callback[len(callback)-16:]
		a.observeProxyRoute(event)
	}
	rows := a.proxyObservations.snapshot()
	if len(rows) != 2 || rows[0].RuleSnapshot == nil || rows[0].Rule != "域名直连" || rows[1].RuleSnapshot == nil || !rows[1].RuleSnapshot.Unshown {
		t.Fatalf("incorrect exact snapshots: %+v", rows)
	}
	if proxyObservationPath(rows[0])[2].ID == proxyObservationPath(rows[1])[2].ID {
		t.Fatal("different rules with same outbound merged")
	}
	raw, _ := json.Marshal(rows)
	if strings.Contains(string(raw), "test-secret") || strings.Contains(string(raw), "webhook") {
		t.Fatal("private configuration entered public snapshot")
	}
	list := a.proxyObservations.view(url.Values{})["items"].([]proxyObservation)
	if list[0].RuleSnapshot != nil {
		t.Fatal("large selectors duplicated in observation list")
	}
	old := rows[0]
	obj(rules[0])["domain"] = []string{"domain:changed.example"}
	write()
	// An old callback arriving after configuration replacement must not get a new snapshot.
	a.observeProxyRoute(event)
	newest := a.proxyObservations.snapshot()[2]
	if newest.RuleSnapshot != nil || !strings.Contains(newest.Basis, "不使用当前规则补算") {
		t.Fatal("old event mapped to current policy")
	}
	saved := a.proxyObservations.detail(old.ID)
	if saved == nil || saved.RuleSnapshot.Conditions[1].Values[0] != "domain:example.com" {
		t.Fatal("historical rule snapshot rewritten")
	}
	// Unknown IDs and mismatched selector hashes stay explicit rather than guessed.
	event.PolicyVersion = routingEventVersion(engine)
	event.RuleID = strings.Repeat("a", 16)
	a.observeProxyRoute(event)
	if a.proxyObservations.snapshot()[3].RuleSnapshot != nil {
		t.Fatal("unknown rule invented")
	}
}

func TestProxyRuleSnapshotBoundsAndCallbackValidation(t *testing.T) {
	a, _ := fixture(t)
	domains := make([]string, 250)
	for i := range domains {
		domains[i] = "domain:example.com"
	}
	engine := M{"routing": M{"rules": []any{M{"type": "field", "domain": domains, "outboundTag": "out-direct"}}}}
	a.attachRoutingWebhooks(engine)
	snapshots := a.proxyRuleSnapshots(engine, map[string]proxyOutboundSnapshot{"out-direct": {class: "direct"}})
	for _, snapshot := range snapshots {
		if snapshot.Conditions[0].Total != 250 || len(snapshot.Conditions[0].Values) != 200 {
			t.Fatal("unbounded snapshot")
		}
	}
	if len(snapshots) != 1 {
		t.Fatal("snapshot missing")
	}
	obj(arr(obj(engine["routing"])["rules"])[0])["port"] = "8443"
	if len(a.proxyRuleSnapshots(engine, nil)) != 0 {
		t.Fatal("stale callback accepted for changed selector")
	}
}

func TestStatisticsRuleIdentityAndLegacySnapshots(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(map[bool]string{false: "final-engine", true: "legacy-pre-statistics"}[legacy], func(t *testing.T) {
			a, _ := fixture(t)
			if err := writeJSON(filepath.Join(a.base, "private", "traffic-policy.json"), M{"enabled": true}); err != nil {
				t.Fatal(err)
			}
			engine := M{"outbounds": []any{M{"tag": "out-direct", "protocol": "freedom"}}, "routing": M{"rules": []any{M{"type": "field", "inboundTag": []string{"tun"}, "outboundTag": "out-direct"}}}}
			if legacy {
				a.attachRoutingWebhooks(engine)
			}
			old := clone(engine)
			a.engineTelemetry(engine)
			if !legacy {
				final := clone(engine)
				for _, value := range arr(obj(final["routing"])["rules"]) {
					delete(obj(value), "webhook")
				}
				if routingEventVersion(engine) != dnsPolicyFingerprint(final) {
					t.Fatal("callback version excludes final statistics fields")
				}
			}
			if legacy {
				engine["routing"] = old["routing"]
			}
			path := filepath.Join(a.base, "engine.json")
			if err := writeJSON(path, engine); err != nil {
				t.Fatal(err)
			}
			stamp := time.Now().Add(-time.Second)
			_ = os.Chtimes(path, stamp, stamp)
			callback := str(obj(obj(arr(obj(engine["routing"])["rules"])[0])["webhook"])["url"])
			event := routeEvent{Timestamp: time.Now().Unix(), Inbound: "tun", Outbound: "out-direct", Network: "tcp", Source: "192.0.2.1:1234", Original: "198.51.100.1:443", PolicyVersion: routingEventVersion(engine), RuleID: callback[len(callback)-16:]}
			a.observeProxyRoute(event)
			rows := a.proxyObservations.snapshot()
			if len(rows) != 1 || rows[0].RuleSnapshot == nil || rows[0].Rule != "default · 默认直连" || !strings.Contains(rows[0].RuleSnapshot.Explanation, "默认兜底") {
				t.Fatalf("statistics snapshot missing: %+v", rows)
			}
			if a.proxyObservationStatus()["attached"] != 1 {
				t.Fatal("status missing real association")
			}
			if legacy {
				obj(engine["metrics"])["listen"] = "127.0.0.1:12345"
				if len(a.proxyRuleSnapshots(engine, nil)) != 0 {
					t.Fatal("nonstandard legacy telemetry trusted")
				}
			}
		})
	}
}

func TestProxyRuleSnapshotPriorityTagsAndLegacyInference(t *testing.T) {
	a, _ := fixture(t)
	cfg := clone(a.cfg)
	cfg["route_profile"] = "gfwlist"
	cfg["active_rule_set"] = "preset_gfwlist"
	cfg["block_proxy_quic"] = true
	cfg["dns_direct_servers"] = []any{"114.114.114.114"}
	cfg["endpoints"] = []any{M{"id": "n1", "kind": "socks", "port": 1080, "enabled": true}}
	cfg["rule_sets"] = []any{M{
		"id":                    "preset_gfwlist",
		"name":                  "GFW 分流",
		"profile":               "gfwlist",
		"explicit_rules":        true,
		"default_action":        "direct",
		"private_domain_bypass": false,
		"rules": []any{
			M{"name": "youtube", "enabled": true, "action": "warp", "type": "domain", "network": "tcp,udp", "targets": []any{"domain:youtube.com"}},
			M{"name": "disabled-rule", "enabled": false, "action": "proxy", "type": "domain", "network": "tcp,udp", "targets": []any{"domain:disabled.example"}},
			M{"name": "google", "enabled": true, "action": "proxy", "type": "domain", "network": "tcp,udp", "targets": []any{"domain:google.com"}},
		},
	}}
	a.cfg = clone(cfg)
	a.active = "n1"

	engine, err := a.buildEngine(cfg, M{}, "n1")
	if err != nil {
		t.Fatal(err)
	}
	outbounds := map[string]proxyOutboundSnapshot{
		"out-n1":     {class: "proxy", label: "n1"},
		"out-warp":   {class: "proxy", label: "WARP"},
		"out-direct": {class: "direct", label: "直连"},
		"out-block":  {class: "blocked", label: "阻断"},
	}
	snaps := a.proxyRuleSnapshots(engine, outbounds)
	byPos := map[int]*proxyRuleSnapshot{}
	for _, s := range snaps {
		if s.Unshown {
			t.Fatalf("ruleTag must not mark Unshown=true: %+v", s)
		}
		byPos[s.Position] = s
	}
	// private_domain_bypass=false -> P1=私网IP排除, P2=youtube, P3=disabled-rule(skipped), P4=google, default=默认直连.
	// Note: #1=smartdns-direct, #2=smartdns-proxy (not tun, must NOT get "default" tag).
	// #3=P2 QUIC block, #4=P2 WARP, #5=P4 QUIC block, #6=P4 proxy, #7=probe-n1, #8=DNS, #9=default direct. Telemetry never adds a fallback.
	if byPos[2] == nil || strings.HasPrefix(byPos[2].Name, "default") {
		t.Fatalf("smartdns-proxy rule must not get default tag: %+v", byPos[2])
	}
	if byPos[3] == nil || byPos[3].Name != "P2 · 域名WARP" || byPos[3].Action != "阻断" || !byPos[3].QUICBlock || !strings.Contains(byPos[3].Explanation, "屏蔽代理 QUIC") {
		t.Fatalf("derived QUIC block must retain concrete rule name: %+v", byPos[3])
	}
	if byPos[4] == nil || byPos[4].Name != "P2 · 域名WARP" || byPos[4].QUICBlock {
		t.Fatalf("unexpected P2 snapshot: %+v", byPos[4])
	}
	if byPos[6] == nil || byPos[6].Name != "P4 · 域名代理" {
		t.Fatalf("unexpected P4 snapshot: %+v", byPos[6])
	}
	if len(byPos) != 9 || byPos[9] == nil || byPos[9].Name != "default · 默认直连" {
		t.Fatalf("unexpected default snapshot: %+v", byPos[9])
	}

	// A single configured rule can yield two distinct actions. Filter by
	// snapshot id, not by the shared label or the current configuration.
	var store proxyObservationStore
	for _, pos := range []int{5, 6} {
		snap := byPos[pos]
		row := proxyObservation{Time: now(), RuleSnapshot: snap, Rule: snap.Name, RuleID: fmt.Sprint(pos), PolicyVersion: "v1", OutboundTag: snap.OutboundTag, Outbound: snap.Action, Result: "selected"}
		if pos == 5 {
			row.Result = "blocked"
		}
		store.addLocked(row, time.Now())
	}
	for id, want := range map[string]string{"rule:v1|5": "阻断 · 屏蔽代理 QUIC", "rule:v1|6": "代理"} {
		view := store.view(url.Values{"node": {id}})
		if view["total"] != 1 {
			t.Fatalf("filter %s returned %v", id, view["total"])
		}
		found := false
		for _, n := range view["nodes"].([]*dnsTopologyNode) {
			if n.ID == id {
				found = n.Action == want && n.Label == "P4 · 域名代理"
			}
		}
		if !found {
			t.Fatalf("action not preserved for %s", id)
		}
	}

	// Simulate pre-v0.9.268 legacy engine.json (no ruleTag field) -> must infer exact P2/P4/default when cfg matches 100%.
	legacyEngine := clone(engine)
	for _, v := range arr(obj(legacyEngine["routing"])["rules"]) {
		delete(obj(v), "ruleTag")
		delete(obj(v), "webhook")
	}
	a.attachRoutingWebhooks(legacyEngine)
	legacySnaps := a.proxyRuleSnapshots(legacyEngine, outbounds)
	legacyByPos := map[int]*proxyRuleSnapshot{}
	for _, s := range legacySnaps {
		legacyByPos[s.Position] = s
	}
	if legacyByPos[4] == nil || legacyByPos[4].Name != "P2 · 域名WARP" {
		t.Fatalf("legacy exact inference failed for P2: %+v", legacyByPos[4])
	}
	if legacyByPos[6] == nil || legacyByPos[6].Name != "P4 · 域名代理" {
		t.Fatalf("legacy exact inference failed for P4: %+v", legacyByPos[6])
	}
	if legacyByPos[9] == nil || legacyByPos[9].Name != "default · 默认直连" {
		t.Fatalf("legacy exact inference failed for default: %+v", legacyByPos[9])
	}

	// If config drifts from legacy engine.json, never guess P<n> (only default remains labeled).
	obj(arr(obj(arr(a.cfg["rule_sets"])[0])["rules"])[2])["targets"] = []any{"domain:changed.example"}
	driftedSnaps := a.proxyRuleSnapshots(legacyEngine, outbounds)
	driftedByPos := map[int]*proxyRuleSnapshot{}
	for _, s := range driftedSnaps {
		driftedByPos[s.Position] = s
	}
	if driftedByPos[6] == nil || driftedByPos[6].Name != "域名代理" {
		t.Fatalf("drifted legacy engine must not invent priority tag: %+v", driftedByPos[6])
	}
	if driftedByPos[9] == nil || driftedByPos[9].Name != "default · 默认直连" {
		t.Fatalf("default fallback should still be labeled default: %+v", driftedByPos[9])
	}
}
