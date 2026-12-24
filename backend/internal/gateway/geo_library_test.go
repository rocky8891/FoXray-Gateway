package gateway

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeoPublishedLibraries(t *testing.T) {
	dir := os.Getenv("FOXRAY_GEO_TEST_DATA")
	if dir == "" {
		t.Skip("published Geo data fixtures not configured")
	}
	a, _ := fixture(t)
	lib := M{}
	for _, kind := range []string{"geoip", "geosite"} {
		raw, err := os.ReadFile(filepath.Join(dir, kind+".dat"))
		if err != nil {
			t.Fatal(err)
		}
		hash := fmt.Sprintf("%x", sha256.Sum256(raw))
		if err := atomicFile(a.geoPath(hash), raw, 0600); err != nil {
			t.Fatal(err)
		}
		lib[kind] = M{"sha256": hash}
		tags, err := a.geoRead(kind, obj(lib[kind]))
		if err != nil || len(tags["cn"]) == 0 || len(tags["private"]) == 0 {
			t.Fatalf("%s: %v, %d tags", kind, err, len(tags))
		}
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "frontend", "src", "v2rayng_presets.json"))
	if err != nil {
		t.Fatal(err)
	}
	var presets map[string][]any
	if err = json.Unmarshal(data, &presets); err != nil {
		t.Fatal(err)
	}
	for profile, rules := range presets {
		if profile == "gfwlist" {
			rules[2] = M{"enabled": true, "type": "domain", "network": "tcp,udp", "action": "direct", "targets": []any{"example.org"}, "layer": "direct_exception"}
			rules[8] = M{"enabled": true, "type": "geosite", "network": "tcp,udp", "action": "proxy", "targets": []any{"geolocation-!cn"}, "layer": "builtin"}
		}
		cfg := M{"geo_library": lib, "route_profile": profile, "active_rule_set": "preset", "rule_sets": []any{M{"id": "preset", "explicit_rules": true, "private_domain_bypass": false, "rules": rules}}, "endpoints": []any{M{"id": "n1", "kind": "socks", "port": 1080, "enabled": true}}}
		engine, err := a.buildEngine(cfg, M{}, "n1")
		if err != nil {
			t.Fatalf("%s: %v", profile, err)
		}
		block443 := false
		for _, raw := range arr(obj(engine["routing"])["rules"]) {
			r := obj(raw)
			if r["outboundTag"] == "out-block" && r["port"] == "443" && r["network"] == "udp" && r["domain"] == nil && r["ip"] == nil {
				block443 = true
			}
		}
		if block443 != (profile == "global") {
			t.Errorf("%s unexpected unconditional UDP 443 policy: %v", profile, block443)
		}
	}
	cfg := clone(a.cfg)
	cfg["geo_library"] = lib
	cfg["route_profile"] = "global"
	cfg["endpoints"] = []any{M{"id": "n1", "kind": "socks", "port": 1080, "enabled": true}}
	row := func(kind, tag, action string) M {
		return M{"enabled": true, "type": kind, "targets": []any{tag}, "network": "tcp,udp", "action": action}
	}
	set := M{"id": "test", "name": "test", "profile": "global", "explicit_rules": true, "default_action": "proxy", "geo_strategy": "IPOnDemand", "rules": []any{row("geosite", "google", "block"), row("geoip", "cn", "direct")}}
	cfg["rule_sets"], cfg["active_rule_set"] = []any{set}, "test"
	if err := a.validateGeoReferences(cfg); err != nil {
		t.Fatal(err)
	}
	engine, err := a.buildEngine(cfg, M{}, "n1")
	if err != nil {
		t.Fatal(err)
	}
	routing := obj(clone(engine)["routing"])
	if routing["domainStrategy"] != "IPOnDemand" {
		t.Fatal("opt-in strategy was lost")
	}
	gotIP, gotDomain := false, false
	for _, v := range arr(routing["rules"]) {
		r := obj(v)
		gotIP = gotIP || r["outboundTag"] == "out-direct" && len(arr(r["ip"])) > 100
		gotDomain = gotDomain || r["outboundTag"] == "out-block" && len(arr(r["domain"])) > 10
	}
	if !gotIP || !gotDomain {
		t.Fatal("published tags did not compile into engine rules")
	}
	a.cfg = cfg
	a.lanDNS.invalidate()
	if got := a.lanDNSAction(a.lanDNS.policySnapshot(), "www.google.com", "", "udp"); got != "block" {
		t.Fatalf("GeoSite DNS decision = %s", got)
	}
	set["geo_strategy"], set["default_action"] = "IPIfNonMatch", "direct"
	engine, err = a.buildEngine(cfg, M{}, "n1")
	if err != nil {
		t.Fatal(err)
	}
	routing = obj(clone(engine)["routing"])
	rules := arr(routing["rules"])
	fallback := obj(rules[len(rules)-1])
	if routing["domainStrategy"] != "IPIfNonMatch" || fallback["outboundTag"] != "out-direct" || len(arr(fallback["ip"])) != 2 || obj(arr(engine["outbounds"])[0])["tag"] != "out-direct" {
		t.Fatal("fallback must allow the IP matching pass and keep the configured egress when DNS fails")
	}
	delete(set, "geo_strategy")
	if activeGeoStrategy(cfg) != "AsIs" {
		t.Fatal("unexpected default DNS lookup")
	}
	set["rules"] = []any{row("geoip", "missing-tag-12345", "direct")}
	if err := a.validateGeoReferences(cfg); err == nil || !strings.Contains(err.Error(), "missing-tag-12345") {
		t.Fatalf("missing reference accepted: %v", err)
	}
}

func TestGeoSharedStrategyOverridesLegacyModes(t *testing.T) {
	row := M{"type": "geoip", "enabled": true}
	first := M{"id": "first", "geo_strategy": "IPOnDemand", "rules": []any{row}}
	second := M{"id": "second", "geo_strategy": "AsIs", "rules": []any{row}}
	cfg := M{"active_rule_set": "first", "rule_sets": []any{first, second}}
	if activeGeoStrategy(cfg) != "IPOnDemand" {
		t.Fatal("legacy strategy lost before first shared save")
	}
	cfg["geo_strategy"] = "IPIfNonMatch"
	for _, id := range []string{"first", "second"} {
		cfg["active_rule_set"] = id
		if activeGeoStrategy(cfg) != "IPIfNonMatch" {
			t.Fatal("legacy rule set overrode shared strategy", id)
		}
	}
	row["enabled"] = false
	if activeGeoStrategy(cfg) != "AsIs" {
		t.Fatal("disabled GeoIP rule must not trigger extra resolution")
	}
}
