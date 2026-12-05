package gateway

import (
	"crypto/sha256"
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
	delete(set, "geo_strategy")
	if activeGeoStrategy(cfg) != "AsIs" {
		t.Fatal("unexpected default DNS lookup")
	}
	set["rules"] = []any{row("geoip", "missing-tag-12345", "direct")}
	if err := a.validateGeoReferences(cfg); err == nil || !strings.Contains(err.Error(), "missing-tag-12345") {
		t.Fatalf("missing reference accepted: %v", err)
	}
}
