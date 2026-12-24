package gateway

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func testResource(t *testing.T, a *App, id, kind, text string) M {
	t.Helper()
	h := resourceHash([]byte(text))
	if err := atomicFile(a.resourcePath(h), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return M{"id": id, "name": "List " + id, "source": "https://example.org/" + id, "sha256": h, "kind": kind, "hours": 24}
}
func TestSharedSelectorLifecycle(t *testing.T) {
	a, _ := fixture(t)
	old := testResource(t, a, "demo", "domain", "domain:old.example")
	current := testResource(t, a, "demo", "domain", "domain:new.example")
	current["previous"] = old
	a.cfg["geo_library"] = M{"resources": M{"demo": current}}
	if task := a.nextFeed(); task == nil || task.key != "@resource" || task.slot != "demo" {
		t.Fatal("missing scheduled refresh")
	}
	update := func(op string, entry M) error {
		_, err := a.updateResource(context.Background(), M{"id": "demo", "operation": op, "revision": fingerprint(entry), "hours": 0}, false, "")
		return err
	}
	if e := update("schedule", current); e != nil || a.nextFeed() != nil {
		t.Fatal("offline pause", e)
	}
	if update("rollback", current) == nil {
		t.Fatal("stale revision")
	}
	if e := update("rollback", obj(resources(a.cfg)["demo"])); e != nil {
		t.Fatal(e)
	}
	entry := obj(resources(a.cfg)["demo"])
	if num(entry["hours"]) != 0 || entry["sha256"] != old["sha256"] || obj(entry["previous"])["sha256"] != current["sha256"] {
		t.Fatal("rollback")
	}
	if err := writeJSON(filepath.Join(a.base, "config.json"), a.cfg); err != nil {
		t.Fatal(err)
	}
	other := testResource(t, a, "other", "domain", "domain:orphan.example")
	archive, e := buildConfigArchive(a.base, t.TempDir(), nil)
	if e != nil {
		t.Fatal(e)
	}
	stage := filepath.Join(t.TempDir(), "backup")
	if e = extractConfigBackup(archive, stage); e != nil {
		t.Fatal(e)
	}
	restored := &App{base: filepath.Join(stage, "app")}
	for _, v := range []M{old, current} {
		if _, e = restored.resourceTargets(v); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = restored.resourceTargets(other); e == nil {
		t.Fatal("orphan file in backup")
	}
	a.cfg["custom_rules"] = []any{M{"type": "subscription", "targets": []any{"demo"}}}
	if update("delete", entry) == nil {
		t.Fatal("broken reference")
	}
	if err := os.WriteFile(a.resourcePath(str(entry["sha256"])), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, e = buildConfigArchive(a.base, t.TempDir(), nil); e == nil {
		t.Fatal("corrupt backup accepted")
	}
	if e = a.validateGeoReferences(a.cfg); e == nil {
		t.Fatal("corrupt selector accepted")
	}
	if !yes(resourceDiff([]string{"a", "b", "c"}, []string{"a", "b"})["abnormal"]) {
		t.Fatal("abnormal deletion")
	}
}
func TestSharedRoutingAndDNS(t *testing.T) {
	a, _ := fixture(t)
	db := M{"one": testResource(t, a, "one", "domain", "domain:foo.example\nfull:bar.example"), "two": testResource(t, a, "two", "domain", "domain:foo.example\nkeyword:suffix"), "ip": testResource(t, a, "ip", "ip", "203.0.113.0/24")}
	row := M{"enabled": true, "name": "first", "type": "subscription", "targets": []any{"one", "two"}, "action": "block", "network": "tcp,udp", "layer": "builtin"}
	late := M{"enabled": true, "name": "late", "type": "domain", "targets": []any{"foo.example"}, "action": "direct", "network": "tcp,udp"}
	cfg := a.cfg
	cfg["geo_library"] = M{"resources": db}
	cfg["active_rule_set"] = "s"
	cfg["rule_sets"] = []any{M{"id": "s", "name": "sample", "profile": "bypass_cn", "explicit_rules": true, "private_domain_bypass": false, "manual_order": true, "rules": []any{row, late}, "default_action": "direct"}}
	plan := compileRoutingPlan(cfg)
	resolved, e := a.resolveGeoRules(cfg, plan.rows)
	if e != nil || len(arr(obj(resolved[0])["targets"])) != 3 {
		t.Fatal("dedup", e)
	}
	if s := a.explainSelector(cfg, plan, resolved, rulePriority(row, 0, plan.first), "www.foo.example", ""); s != "List one · domain:foo.example" {
		t.Fatal(s)
	}
	wire, e := a.dnsWireSnapshot(true)
	if e != nil {
		t.Fatal(e)
	}
	runtime, e := wire.compile()
	if e != nil {
		t.Fatal(e)
	}
	if act := a.lanDNSAction(runtime.lan, "www.foo.example", "", "udp"); act != "block" {
		t.Fatal(act)
	}
	if act, _, _, e := warpDNSDecisionIndexed(runtime.warp, "www.foo.example"); e != nil || act != "block" {
		t.Fatal(act, e)
	}
	before := fingerprint(routingComparable(cfg))
	obj(db["ip"])["sha256"] = "unreferenced"
	if fingerprint(routingComparable(cfg)) != before {
		t.Fatal("unrelated reload")
	}
	obj(db["one"])["name"] = "renamed"
	if fingerprint(routingComparable(cfg)) != before {
		t.Fatal("metadata reload")
	}
	row["targets"] = []any{"one", "ip"}
	if _, e = a.resolveGeoRules(cfg, plan.rows); e == nil || !strings.Contains(e.Error(), "混合") {
		t.Fatal("mixed kinds", e)
	}
	row["targets"] = []any{"invalid"}
	if e = a.validateGeoReferences(cfg); e == nil {
		t.Fatal("missing reference")
	}
}
func TestIndexedRulePriority(t *testing.T) {
	row := func(k, act string, targets ...any) M {
		return M{"type": k, "action": act, "targets": targets, "enabled": true}
	}
	rows := []any{row("domain", "direct", "domain:example.org", "regexp:^x[0-9]+[.]test$", "keyword:mail"), row("domain", "proxy", "domain:a.example.org"), row("domain", "proxy", "full:a.example.org"), row("ip", "direct", "2001:db8::/32"), row("ip", "proxy", "2001:db8:1::/64")}
	notes := (routingPlan{first: 2}).coverage(rows)
	if len(notes) != 3 || !strings.Contains(notes[1], "P2") || !strings.Contains(notes[1], "出口冲突") || !strings.Contains(notes[2], "P5") {
		t.Fatal(notes)
	}
	indexes := buildSelectors(rows, nil)
	for _, s := range []string{"a.example.org", "x1.test", "mailserver.example", "notexample.org", "foo.a.example.org"} {
		for i, v := range rows {
			if selectorHit(indexes, i, obj(v), s, "") != selectorHit(nil, i, obj(v), s, "") {
				t.Fatal(i, s)
			}
		}
	}
	if indexes[3].find("", "2001:db8::1") == "" || indexes[3].find("", "2001:db9::1") != "" {
		t.Fatal("IPv6 prefix")
	}
	if !slices.Equal(feedItems(M{"rules": rows}, "main"), []string{"domain:example.org", "regexp:^x[0-9]+[.]test$", "keyword:mail", "domain:a.example.org", "full:a.example.org", "2001:db8::/32", "2001:db8:1::/64"}) {
		t.Fatal("feed diff order")
	}
}

func TestPresetMigrationPreservesExceptions(t *testing.T) {
	builtin := func(name, kind, act string, targets ...any) M {
		return M{"name": name, "layer": "builtin", "type": kind, "action": act, "network": "tcp,udp", "targets": targets, "enabled": true}
	}
	public := func(act string, targets ...any) M {
		r := builtin("公共域名列表", "domain", act, targets...)
		r["layer"] = "public_list"
		return r
	}
	custom := M{"type": "domain", "action": "proxy", "node_id": "custom", "network": "tcp,udp", "targets": []any{"special.example"}, "enabled": true}
	svc := builtin("代理IP", "geoip", "proxy", "facebook", "fastly", "google", "netflix", "telegram", "twitter")
	tail := builtin("代理GFW", "geosite", "proxy", "gfw", "greatfire")
	gfw := M{"id": "preset_gfwlist", "profile": "gfwlist", "predefined": true, "manual_order": true, "explicit_rules": true, "source": communityProxy, "source_format": "domain-list", "rules": []any{custom, svc, tail, public("proxy", "domain:outside.example", "full:extra.example")}}
	block := builtin("阻断udp443", "any", "block")
	block["port"], block["network"] = "443", "udp"
	rules := []any{block, builtin("代理Google", "geosite", "proxy", "google"), builtin("绕过局域网IP", "geoip", "direct", "private"), builtin("绕过局域网域名", "geosite", "direct", "private"), builtin("绕过中国公共DNSIP", "ip", "direct", "192.0.2.1"), builtin("绕过中国公共DNS域名", "domain", "direct", "example.cn"), builtin("绕过中国IP", "geoip", "direct", "cn"), builtin("绕过中国域名", "geosite", "direct", "cn"), public("direct", "domain:example.cn")}
	cn := M{"id": "preset_bypass_cn", "profile": "bypass_cn", "predefined": true, "explicit_rules": true, "source": communityDirect, "source_format": "domain-list", "rules": rules}
	c := M{"rule_sets": []any{gfw, cn}}
	groups := map[string][]string{"cn": {"domain:example.cn"}, "geolocation-!cn": {"domain:outside.example"}}
	changed := clone(c)
	obj(arr(ruleSetByID(changed, "preset_gfwlist")["rules"])[3])["node_id"] = "bound"
	if _, err := migrateDefaultLists(changed, groups); err == nil {
		t.Fatal("lost binding")
	}
	report, err := migrateDefaultLists(c, groups)
	if err != nil || num(obj(report["gfwlist"])["extra"]) != 1 {
		t.Fatal(report, err)
	}
	after := setRules(gfw)
	if len(after) != 6 || obj(after[0])["node_id"] != "custom" || arr(obj(after[3])["targets"])[0] != "full:extra.example" || yes(obj(after[5])["enabled"]) {
		t.Fatal(after)
	}
	if len(setRules(cn)) != 8 || obj(setRules(cn)[4])["action"] != "direct" || obj(setRules(cn)[5])["action"] != "proxy" {
		t.Fatal(setRules(cn))
	}
}
