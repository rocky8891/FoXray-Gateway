package gateway

import (
	"context"
	"errors"
	"testing"
)

func sampleFeed(layer, name, domain string) M {
	return M{"name": name, "layer": layer, "enabled": false, "node_id": "local", "type": "domain", "action": "proxy", "network": "tcp", "port": "443", "targets": []any{domain}}
}
func TestFeedMergePreservesManualPriority(t *testing.T) {
	public := sampleFeed("public_list", "list", "old.example")
	local := sampleFeed("", "local", "local.example")
	set := M{"explicit_rules": true, "manual_order": true, "source_format": "domain-list", "rules": []any{public, local}}
	rows, err := decodeRuleSource([]byte("new.example\nnew.example"), set)
	if err != nil {
		t.Fatal(err)
	}
	if err = mergeFeed(set, "main", rows, 15); err != nil {
		t.Fatal(err)
	}
	got := obj(setRules(set)[0])
	if feedPolicy(got) != feedPolicy(public) || arr(got["targets"])[0] != "domain:new.example" || len(arr(got["targets"])) != 1 {
		t.Fatal(got)
	}
	delete(set, "manual_order")
	if obj(setRules(set)[0])["name"] != "local" {
		t.Fatal("legacy priority changed")
	}
	split := clone(public)
	split["node_id"] = "other"
	set["rules"] = []any{public, split}
	before := fingerprint(set)
	if mergeFeed(set, "main", rows, 16) == nil || fingerprint(set) != before {
		t.Fatal("mixed policies lost")
	}
}
func TestFeedJSONByIDAndInvalidInput(t *testing.T) {
	x, y := sampleFeed("public_list", "x", "old.example"), sampleFeed("public_list", "y", "old2.example")
	x["id"], y["id"] = "first", "second"
	p, q := clone(x), clone(y)
	p["action"], p["name"], p["targets"], p["feed_url"] = "block", "renamed", []any{"new.example"}, "https://example.org/feed"
	delete(p, "node_id")
	result, err := bindData([]any{x, y}, []any{q, p}, false)
	if err != nil || feedPolicy(obj(result[0])) != feedPolicy(x) || arr(obj(result[0])["targets"])[0] != "new.example" {
		t.Fatal(err, result)
	}
	for _, v := range []struct{ format, raw string }{{"json", "[]"}, {"domain-list", "<html>bad"}, {"ip-list", "192.0.2.0/50"}, {"ip-list", "#empty"}} {
		if _, e := decodeRuleSource([]byte(v.raw), M{"source_format": v.format}); e == nil {
			t.Fatal("invalid payload accepted", v.format)
		}
	}
	if _, e := decodeRuleSource([]byte("192.0.2.0/24\n2001:db8::1"), M{"source_format": "ip-list"}); e != nil {
		t.Fatal(e)
	}
	rows, e := decodeRuleSource([]byte(`[{"name":"x","enabled":true,"network":"tcp","action":"proxy","node_id":"attacker","type":"domain","feed_url":"https://example.org","targets":["example.org"],"layer":"fallback"}]`), M{"source_format": "json", "profile": "bypass_cn"})
	if e != nil {
		t.Fatal(e)
	}
	imported := obj(rows[0])
	if imported["feed_url"] != nil || imported["node_id"] != nil || imported["action"] != "direct" || imported["layer"] != nil {
		t.Fatal(imported)
	}
}
func TestFeedRollbackRetainsLocalChanges(t *testing.T) {
	a, _ := fixture(t)
	row := sampleFeed("builtin", "example", "before.example")
	row["feed_id"], row["feed_url"] = "abc", "https://example.org/list"
	local := sampleFeed("", "other", "local.example")
	set := M{"id": "list", "profile": "global", "explicit_rules": true, "manual_order": true, "rules": []any{row, local}}
	a.cfg["rule_sets"] = []any{set}
	current := clone(set)
	if err := mergeFeed(current, "row-abc", []any{sampleFeed("", "", "after.example")}, 123); err != nil {
		t.Fatal(err)
	}
	next := M{"rule_sets": []any{current}}
	if err := a.checkpointFeeds(a.cfg, next); err != nil {
		t.Fatal(err)
	}
	a.cfg["rule_sets"] = next["rule_sets"]
	entry := feedOwner(current, "row-abc")
	entry["node_id"] = "changed"
	draft := clone(current)
	draft["rules"] = compactRuleRows(current["rules"])
	resp, err := a.previewFeed(context.Background(), M{"set": draft, "slot": "row-abc", "rollback": true})
	if err != nil {
		t.Fatal(err)
	}
	restored := obj(arr(resp["rules"])[0])
	if arr(restored["targets"])[0] != "before.example" || restored["node_id"] != "changed" || obj(arr(resp["rules"])[1])["targets_ref"] == nil || arr(entry["targets"])[0] != "after.example" {
		t.Fatal(resp)
	}
	if _, e := a.previousFeed("other", "row-abc"); e == nil {
		t.Fatal("cross-set rollback")
	}
	if err = a.checkpointFeeds(a.cfg, M{"rule_sets": []any{set}}); err == nil {
		t.Fatal("stale draft overwrote remote refresh")
	}
}
func TestFeedTimerAndMetadata(t *testing.T) {
	a, _ := fixture(t)
	row := sampleFeed("builtin", "entry", "a.example")
	row["feed_id"], row["feed_url"] = "abc", "https://example.org/list"
	key := "one:row-abc"
	set := M{"id": "one", "profile": "global", "explicit_rules": true, "rules": []any{row}}
	a.cfg["rule_sets"], a.cfg["active_rule_set"] = []any{set}, "one"
	if a.nextFeed() != nil {
		t.Fatal("auto enabled by default")
	}
	before := fingerprint(routingComparable(a.cfg))
	row["feed_hours"] = 1
	if before != fingerprint(routingComparable(a.cfg)) || row["feed_url"] == nil {
		t.Fatal("schedule affects active routing")
	}
	if task := a.nextFeed(); task == nil || task.slot != "row-abc" {
		t.Fatal(task)
	}
	if e := a.runFeed(key, func() error { return errors.New("bad data") }); e == nil || a.nextFeed() != nil {
		t.Fatal("failure retried without interval")
	}
	if obj(a.feedStatus()[key])["status"] != "更新失败，保留原数据" {
		t.Fatal(a.feedStatus())
	}
}
func TestFeedGeoProtectReferences(t *testing.T) {
	a, _ := fixture(t)
	k := "geosite"
	preview, e := a.geoStage(k, "https://example.org/data.dat", "", geoTestSite("google"), "")
	if e != nil {
		t.Fatal(e)
	}
	if err := a.geoApply(M{"kind": k, "token": preview["token"]}, ""); err != nil {
		t.Fatal(err)
	}
	hash := obj(a.geoLibrary()[k])["sha256"]
	for _, bad := range []any{169, -1, 1.5, "xyz", nil} {
		if a.setGeoHours(M{"kind": k, "hours": bad, "sha256": hash}, "") == nil {
			t.Fatal(bad)
		}
	}
	if e = a.setGeoHours(M{"kind": k, "hours": 24, "sha256": hash}, ""); e != nil {
		t.Fatal(e)
	}
	base := a.geoLibrary()
	row := sampleFeed("builtin", "google", "google")
	row["type"], row["enabled"] = "geosite", true
	a.cfg["rule_sets"] = []any{M{"id": "one", "name": "Example", "explicit_rules": true, "profile": "global", "rules": []any{row}}}
	if e = a.installGeoFeed(context.Background(), k, base, geoTestSite("other")); e == nil || fingerprint(a.geoLibrary()) != fingerprint(base) {
		t.Fatal("referenced tag vanished")
	}
	if e = a.setGeoHours(M{"kind": k, "hours": 0, "sha256": hash}, ""); e != nil {
		t.Fatal(e)
	}
	if a.installGeoFeed(context.Background(), k, base, geoTestSite("google")) == nil {
		t.Fatal("stale install accepted")
	}
}
