package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

func TestHTTPLatencyRealConnectionReuse(t *testing.T) {
	var n atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch n.Add(1) {
		case 1:
			w.Header().Set("Connection", "close")
		case 3:
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	ctx, finish := traceProbe(context.Background())
	r := finish(latencyWithClient(ctx, server.Client(), server.URL))
	if n.Load() != 3 || num(r["latency_reuse_mask"]) != 4 || num(r["probe_successes"]) != 2 || len(r["_probe_flows"].([]M)) != 3 {
		t.Fatal(r)
	}
	a, _ := fixture(t)
	r["time"] = 1000.
	if err := a.saveHistoryInterval("xray", "latency", 300); err != nil {
		t.Fatal(err)
	}
	for _, row := range []M{r, {"time": 1050., "latency": 10, "latency_probe_samples": []any{-1., 10., 20.}, "latency_reuse_mask": 6.}, {"time": 1100., "latency": 40, "latency_probe_samples": []int{200, 40, 55}, "latency_reuse_mask": 2}} {
		if err := a.storeMeasurement("test", false, row); err != nil {
			t.Fatal(err)
		}
	}
	q := url.Values{"module": {"xray"}, "node": {"test"}, "start": {"900"}, "end": {"1900"}}
	res := a.latencyHistory(q)
	points := arr(obj(res["series"])["test"])
	if len(points) != 1 {
		t.Fatal(res)
	}
	p := obj(points[0])
	first, reuse := obj(p["first"]), obj(p["reuse"])
	if num(first["successes"]) != 2 || num(first["attempts"]) != 3 || num(reuse["attempts"]) != 4 || num(reuse["successes"]) != 3 || num(reuse["min_ms"]) != 10 || num(reuse["max_ms"]) != 40 || num(reuse["latency"]) != 70./3 || num(p["attempts"]) != 9 || num(p["successes"]) != 7 {
		t.Fatal(res)
	}
}
