package gateway

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestWarpFirstLatencyWindows(t *testing.T) {
	a, _ := fixture(t)
	if err := a.saveHistoryInterval("warp", "latency", 300); err != nil {
		t.Fatal(err)
	}
	if _, err := a.histdb.Exec("INSERT INTO samples VALUES ('warp',800,111); INSERT INTO latency_stats VALUES ('samples','warp',800,800,1,0,3,3,333,3,111,111,0)"); err != nil {
		t.Fatal(err)
	}
	put := func(stamp float64, samples any) {
		t.Helper()
		if err := a.storeMeasurement("warp", false, M{"time": stamp, "latency": 337, "latency_probe_samples": samples}); err != nil {
			t.Fatal(err)
		}
	}
	for i, v := range [][]int{{-1, 459, 401}, {2040, 415, 415}, {-1, 3889, 454}, {-1, 1484, 416}, {9073, 453, 471}, {2252, 404, 337}} {
		put(1000+float64(i)*55, v)
	}
	put(1275, []int{9000, 1, 2}) // duplicate
	put(1360, []any{-1., 100., 90.})
	put(1690, nil)
	q := url.Values{"module": {"warp"}, "start": {"100"}, "end": {"1800"}}
	read := func() []any {
		r := a.latencyHistory(q)
		rows := arr(obj(r["series"])["warp"])
		if !yes(r["complete"]) || len(rows) != 4 {
			t.Fatal(r)
		}
		return rows
	}
	rows := read()
	row := obj(rows[1])
	f := obj(row["first"])
	if obj(rows[0])["first"] != nil || num(row["latency"]) != 22963./15 || num(f["latency"]) != 4455 || num(f["successes"]) != 3 || num(f["attempts"]) != 6 || num(f["max_ms"]) != 9073 {
		t.Fatal(rows)
	}
	if z := obj(obj(rows[2])["first"]); z["latency"] != nil || num(z["attempts"]) != 1 || num(obj(obj(rows[3])["first"])["attempts"]) != 0 {
		t.Fatal(rows)
	}
	recent := obj(a.recentLatency(context.Background(), q)["series"])["warp"].([]M)
	if len(recent) != 4 || recent[1]["time"] != 1275. || recent[1]["latency"] != 2252. || recent[2]["ok"] != false || recent[3]["latency"] != nil {
		t.Fatal(recent)
	}
	if _, err := a.backfillLatencyRollup(context.Background()); err != nil {
		t.Fatal(err)
	}
	q.Set("end", "16000000")
	result := a.latencyHistory(q)
	merged := arr(obj(result["series"])["warp"])
	if len(merged) != 1 || num(obj(obj(merged[0])["first"])["attempts"]) != 7 || num(obj(obj(merged[0])["first"])["latency"]) != 4455 {
		t.Fatal(result)
	}
	if _, err := a.histdb.Exec("DELETE FROM samples WHERE node='warp'"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := a.histdb.QueryRow("SELECT COUNT(*) FROM latency_phases WHERE node='warp'").Scan(&n); err != nil || n != 0 {
		t.Fatal("orphaned first requests", n, err)
	}
}

func TestWarpMonitorDisabledAllowsOnlyManual(t *testing.T) {
	a, fake := fixture(t)
	a.components["warp"] = true
	previous := a.warpBackground()
	items := clone(obj(a.monitorItemsSnapshot()["warp"]))
	items["latency"] = false
	if err := a.saveMonitorItems("warp", items); err != nil {
		t.Fatal(err)
	}
	if previous.Err() == nil || a.warpBackground() != nil || yes(a.probeIntervals("warp")["enabled"]) {
		t.Fatal("background work still enabled")
	}
	metrics, err := validateWarpMetrics(M{"metrics": []any{"true_latency"}}, a.warpMonitorPolicy())
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	fake.responses = map[string]string{"warp-cli --accept-tos status": "Status update: Connected", "warp-cli --accept-tos tunnel stats": "Endpoints: 162.159.198.87:443"}
	a.runner = warpProbeTestRunner(func(ctx context.Context, args []string, input string) (string, error) {
		if strings.Contains(strings.Join(args, " "), "--warp-probe latency") {
			calls++
			return `{"time":1234,"ok":true,"latency":50,"latency_probe_samples":[370,50,60]}`, nil
		}
		return fake.Run(ctx, args, input)
	})
	if err = a.testCurrentWarp(context.Background(), &Job{}, metrics); err != nil {
		t.Fatal(err)
	}
	if err = a.detect(context.Background(), &Job{}, false, []string{"warp"}); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(a.history["warp"]) != 0 {
		t.Fatal("manual test blocked or recorded")
	}
	items["latency"] = true
	if err = a.saveMonitorItems("warp", items); err != nil {
		t.Fatal(err)
	}
	a.recordWarpRound(previous, M{"time": 1300., "latency": 20})
	a.recordWarpMetrics(previous, M{"time": 1301., "latency": 20}, nil)
	a.recordProbeResult(nil, "warp", false, M{"time": 1302., "latency": 20}, 1300)
	var count int
	if err = a.histdb.QueryRow("SELECT COUNT(*) FROM samples WHERE node='warp'").Scan(&count); err != nil || count != 0 || len(a.history["warp"]) != 0 {
		t.Fatal("obsolete measurement", err, count)
	}
	if err = a.saveMonitorModules(M{"host": true, "xray": true, "warp": false, "wireguard": true}); err != nil {
		t.Fatal(err)
	}
	if a.warpBackground() != nil || !yes(obj(a.monitorItemsSnapshot()["warp"])["latency"]) {
		t.Fatal("master must pause without resetting preference")
	}
}

func TestWarpLegacyDisabledSurvivesMigration(t *testing.T) {
	base := t.TempDir()
	if err := writeJSON(filepath.Join(base, "manager-settings.json"), M{"warp_monitor": M{"enabled": false, "interval": 80, "speed_enabled": false}}); err != nil {
		t.Fatal(err)
	}
	a, err := New(base, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	if a.warpBackground() != nil || a.monitorEnabled("warp", "latency") {
		t.Fatal("legacy opt-out lost")
	}
	p := obj(a.monitorItemsSnapshot()["warp"])
	p["latency"] = true
	if err = a.saveMonitorItems("warp", p); err != nil {
		t.Fatal(err)
	}
	if err = a.saveProbeIntervals("warp", M{"interval": 75, "timeout": 5, "latency_url": "https://example.invalid/check"}); err != nil {
		t.Fatal(err)
	}
	if err = a.saveWarpMonitor(M{"speed_timeout": 30}); err != nil {
		t.Fatal(err)
	}
	a.Close()
	b, err := New(base, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	cfg := b.warpMonitorPolicy()
	if b.publicMonitorItems()["_warp_probe"] != nil || b.monitorStateSnapshot()["_warp_probe"] != nil {
		t.Fatal("internal probe policy exposed in monitoring state")
	}
	if b.warpBackground() == nil || num(cfg["interval"]) != 75 || num(cfg["speed_timeout"]) != 30 || cfg["speed_enabled"] != false || cfg["latency_url"] != "https://example.invalid/check" {
		t.Fatal(cfg)
	}
}
