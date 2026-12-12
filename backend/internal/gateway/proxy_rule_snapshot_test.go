package gateway

import (
	"encoding/json"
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
		a.attachExistingRoutingWebhooks(engine)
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
	if len(rows) != 2 || rows[0].RuleSnapshot == nil || rows[0].Rule != "域名直连 · 第 1 条" || rows[1].RuleSnapshot == nil || !rows[1].RuleSnapshot.Unshown {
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
	a.attachExistingRoutingWebhooks(engine)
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
			if len(rows) != 1 || rows[0].RuleSnapshot == nil || rows[0].Rule != "默认直连 · 第 1 条" || !strings.Contains(rows[0].RuleSnapshot.Explanation, "默认兜底") {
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
