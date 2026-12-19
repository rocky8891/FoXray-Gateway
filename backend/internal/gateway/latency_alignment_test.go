package gateway

import (
	"net/url"
	"testing"
)

func TestXrayBatchAlignmentAcrossBoundariesAndMissingWindows(t *testing.T) {
	a, _ := fixture(t)
	if err := a.saveHistoryInterval("xray", "latency", 300); err != nil {
		t.Fatal(err)
	}
	put := func(node string, started, completed float64, reuse int) {
		t.Helper()
		row := M{"time": completed, "latency": reuse, "latency_probe_samples": []int{200, reuse}, "latency_reuse_mask": 2}
		if err := a.storeMeasurementAt(node, false, row, started); err != nil {
			t.Fatal(err)
		}
	}
	put("fast", 1198, 1199, 10)
	put("slow", 1198, 1203, 90)
	put("slow", 1198, 1203, 90)
	put("fast", 1205, 1206, 20)
	put("fast", 1290, 1292, 40)
	put("slow", 1500, 1501, -1)
	q := url.Values{"module": {"xray"}, "start": {"900"}, "end": {"1799"}}
	r := a.latencyHistory(q)
	fast := arr(obj(r["series"])["fast"])
	slow := arr(obj(r["series"])["slow"])
	if num(r["bucket_seconds"]) != 300 || len(fast) != 2 || len(slow) != 2 {
		t.Fatal(r)
	}
	for _, point := range []any{fast[0], slow[0]} {
		if num(obj(point)["time"]) != 900 || num(obj(point)["count"]) != 1 {
			t.Fatal(r)
		}
	}
	if num(obj(slow[0])["last_probe_at"]) != 1203 || num(obj(fast[1])["time"]) != 1200 ||
		num(obj(obj(fast[1])["reuse"])["latency"]) != 30 || num(obj(fast[1])["last_probe_at"]) != 1292 ||
		num(obj(slow[1])["time"]) != 1500 || obj(obj(slow[1])["reuse"])["latency"] != nil {
		t.Fatal(r)
	}
	if err := a.saveHistoryInterval("xray", "latency", 600); err != nil {
		t.Fatal(err)
	}
	q.Set("end", "682000")
	broad := a.latencyHistory(q)
	if num(broad["bucket_seconds"]) != 1200 || len(arr(obj(broad["series"])["slow"])) != 2 {
		t.Fatal(broad)
	}
}
