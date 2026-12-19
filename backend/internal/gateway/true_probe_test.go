package gateway

import (
	"path/filepath"
	"testing"
)

func TestTrueProbeModesAndPartialWrites(t *testing.T) {
	for _, m := range []string{"xray", "warp"} {
		t.Run(m, func(t *testing.T) {
			a, f := fixture(t)
			save := func(changes, expected M) error {
				return a.saveProbeIntervals(m, M{"changes": changes, "expected": expected})
			}
			first := a.probeIntervals(m)
			if first["mode"] != "full" {
				t.Fatal(first)
			}
			old := a.xrayBackground()
			if m == "warp" {
				old = a.warpBackground()
			}
			if e := save(M{"mode": "health"}, M{"mode": "full"}); e != nil {
				t.Fatal(e)
			}
			if e := save(M{"timeout": 17}, M{"timeout": first["timeout"]}); e != nil {
				t.Fatal(e)
			}
			if e := save(M{"timeout": 42, "interval": 150}, M{"timeout": 10, "interval": 60}); e == nil {
				t.Fatal("stale update")
			}
			if e := save(M{"latency_url": "file:///tmp"}, M{"latency_url": first["latency_url"]}); e == nil {
				t.Fatal("invalid target")
			}
			if e := save(M{"mode": "wrong"}, M{"mode": "health"}); e == nil {
				t.Fatal("unknown mode")
			}
			got := a.probeIntervals(m)
			if got["mode"] != "health" || !yes(got["enabled"]) || num(got["timeout"]) != 17 || num(got["interval"]) != 60 {
				t.Fatal(got)
			}
			if m == "warp" && a.warpBackground() == nil || m == "xray" && a.xrayBackground() == nil {
				t.Fatal("health stopped")
			}
			if m == "warp" {
				ui := a.monitorStateSnapshot()
				if ui["_warp_health_only"] != true || ui["_warp_probe"] != nil {
					t.Fatal("chart must distinguish health-only without exposing private settings")
				}
			}
			var count int
			record := func(stamp float64, want int) {
				t.Helper()
				if err := a.storeMeasurement(m, false, M{"time": stamp, "latency": 33, "latency_probe_samples": []int{125, 33, 34}}); err != nil {
					t.Fatal(err)
				}
				if err := a.histdb.QueryRow("SELECT COUNT(*) FROM samples WHERE node=?", m).Scan(&count); err != nil || count != want {
					t.Fatal("history", count, err)
				}
			}
			record(1000, 0)
			if e := save(M{"mode": "full"}, M{"mode": "health"}); e != nil {
				t.Fatal(e)
			}
			record(2000, 1)
			if e := save(M{"mode": "off"}, M{"mode": "full"}); e != nil {
				t.Fatal(e)
			}
			record(3000, 1)
			if old.Err() == nil || yes(a.probeIntervals(m)["enabled"]) {
				t.Fatal("still running")
			}
			if e := save(M{"interval": 120}, M{"interval": 60}); e != nil {
				t.Fatal(e)
			}
			if a.probeIntervals(m)["mode"] != "off" {
				t.Fatal("unwanted resume")
			}
			row := clone(obj(a.monitorItemsSnapshot()[m]))
			delete(row, "latency")
			row["traffic"] = false
			if err := a.saveMonitorItems(m, row); err != nil || a.probeIntervals(m)["mode"] != "off" {
				t.Fatal("items reset mode", err)
			}
			file := "config.json"
			if m == "warp" {
				file = "monitoring-items.json"
			}
			var saved M
			if e := readJSON(filepath.Join(a.base, file), &saved); e != nil {
				t.Fatal(e)
			}
			if m == "warp" && obj(saved["warp"])["latency"] != false || m == "xray" && saved["latency_enabled"] != false {
				t.Fatal("not persisted")
			}
			if len(f.calls) != 0 {
				t.Fatal("unexpected service operation")
			}
		})
	}
}

func TestXrayZeroIntervalStaysPaused(t *testing.T) {
	a, _ := fixture(t)
	a.cfg["interval"] = 0
	if a.trueProbeView("xray")["mode"] != "off" {
		t.Fatal("zero interval")
	}
	if err := a.saveProbeIntervals("xray", M{"changes": M{"interval": 60}, "expected": M{"interval": 0}}); err != nil || a.xrayBackground() != nil {
		t.Fatal("resumed by parameter edit", err)
	}
}

func TestSharedLatencyHistoryStaleEdit(t *testing.T) {
	a, _ := fixture(t)
	save := func(old, interval any) error {
		return a.saveMonitorData("warp", "latency", M{
			"history_only": true, "independent": false, "storage_interval": interval, "expected_storage_interval": old,
		})
	}
	if err := save(nil, 180); err != nil {
		t.Fatal(err)
	}
	if err := save(nil, 60); err == nil || a.historyInterval("warp", "latency") != 180 {
		t.Fatal("stale service view replaced the monitoring edit")
	}
	if err := save(180, nil); err != nil {
		t.Fatal(err)
	}
}
