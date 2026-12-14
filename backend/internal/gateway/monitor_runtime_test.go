package gateway

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHostQualityRepairsOlderSQLiteCompatibility(t *testing.T) {
	a, _ := fixture(t)
	if _, err := a.histdb.Exec(`DROP TRIGGER host_quality_i; CREATE TRIGGER host_quality_i AFTER INSERT ON host_samples BEGIN SELECT NEW.payload->>'$.valid_samples'; END;`); err != nil {
		t.Fatal(err)
	}
	if err := installHostChartHistory(a.histdb); err != nil {
		t.Fatal(err)
	}
	var bad int
	if err := a.histdb.QueryRow("SELECT count(*) FROM sqlite_schema WHERE type='trigger' AND instr(sql,'->>')>0").Scan(&bad); err != nil || bad != 0 {
		t.Fatal(bad, err)
	}
}
func TestHostQualityRoundTrip(t *testing.T) {
	a, _ := fixture(t)
	h := a.host
	h.window = []M{{"time": 100., "cpu_percent": 10., "memory_available": 90., "_observed_seconds": 1.}, {"time": 103., "cpu_percent": 90., "memory_available": 10., "_observed_seconds": 3.}}
	if err := h.flush(); err != nil {
		t.Fatal(err)
	}
	h.window = []M{{"time": 107., "cpu_percent": 30., "memory_available": 40., "_observed_seconds": 4.}, {"time": 108., "_observed_seconds": 1., "_gap": true}}
	if err := h.flush(); err != nil {
		t.Fatal(err)
	}
	rows, err := h.chartHistory(context.Background(), 90, 120, 60)
	if err != nil || len(rows) != 1 {
		t.Fatal(err, rows)
	}
	r := rows[0]
	if num(r["cpu_percent"]) != 50 || num(r["cpu_percent_peak"]) != 90 || num(r["memory_available_min"]) != 10 || num(r["valid_samples"]) != 3 || num(r["coverage_seconds"]) != 8 || !yes(r["missing"]) || r["peak_basis"] != "sample" {
		t.Fatalf("%+v", r)
	}
	if _, err = a.histdb.Exec("UPDATE host_samples SET payload='{}' WHERE t=103; DELETE FROM host_samples WHERE t=108"); err != nil {
		t.Fatal(err)
	}
	rows, err = h.chartHistory(context.Background(), 90, 120, 60)
	if err != nil || len(rows) != 1 || num(rows[0]["legacy_count"]) != 1 || rows[0]["missing"] != nil {
		t.Fatal(rows, err)
	}
}
func TestNetworkProjectionBackfillResumesAndReplaces(t *testing.T) {
	a, _ := fixture(t)
	db := a.histdb
	if _, err := db.Exec(`WITH RECURSIVE a(t) AS (SELECT 1 UNION ALL SELECT t+1 FROM a WHERE t<503)
 INSERT INTO host_samples SELECT t,CASE WHEN t%2=0 THEN '{}' ELSE '{"interfaces":[{"name":"en","upload_bps":20}]}' END FROM a;
 DELETE FROM host_network_sequences; DELETE FROM host_network_sequence_index;`); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int64{500, 3, 0} {
		if n, err := backfillHostNetwork(db); n != want || err != nil {
			t.Fatal(n, err)
		}
	}
	if _, err := db.Exec(`UPDATE host_samples SET t=700,payload='{"interfaces":[{"name":"lan","upload_bps":15}]}' WHERE t=1;DELETE FROM host_samples WHERE t=3`); err != nil {
		t.Fatal(err)
	}
	var n, m, old int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM host_network_sequences),(SELECT COUNT(*) FROM host_network_sequence_index),(SELECT COUNT(*) FROM host_network_sequences WHERE t IN (1,3))`).Scan(&n, &m, &old); err != nil || n != 251 || m != 502 || old != 0 {
		t.Fatal(n, m, old, err)
	}
}
func TestTrafficRetentionBatchAndRollback(t *testing.T) {
	a, _ := fixture(t)
	if _, err := a.histdb.Exec("UPDATE traffic_rollup_cursor SET since=0; INSERT INTO traffic_samples VALUES('a',1,5,2,1,5,2),('a',2,10,2,1,10,2),('a',3,11,5,1,11,5),('b',3,10,2,1,10,2)"); err != nil {
		t.Fatal(err)
	}
	if err := a.traffic.pruneBatch("DELETE FROM traffic_samples WHERE t<3"); err != nil {
		t.Fatal(err)
	}
	if err := a.traffic.pruneBatch("DELETE FROM unknown_table"); err == nil {
		t.Fatal("missing rollback")
	}
	var n, up, batch int
	if err := a.histdb.QueryRow("SELECT SUM(n),SUM(up),(SELECT COUNT(*) FROM traffic_batch)+(SELECT COUNT(*) FROM traffic_dirty) FROM traffic_rollups").Scan(&n, &up, &batch); err != nil || n != 4 || up != 42 || batch != 0 {
		t.Fatal(n, up, batch, err)
	}
}
func TestHistoryBudgetsAndGate(t *testing.T) {
	a, _ := fixture(t)
	for _, data := range []M{{"items": make([]M, 12001)}, {"series": M{"a": make([]M, 6000), "b": make([]M, 6001)}}, {"message": strings.Repeat("x", 8<<20)}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/system/history", nil)
		writeHistoryResponse(w, r, data)
		if w.Code != 422 || !strings.Contains(w.Body.String(), "complete") {
			t.Fatal(w.Code)
		}
	}
	a.queryGate <- struct{}{}
	a.queryGate <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for path, want := range map[string]int{"/api/health": 200, "/api/system/history": 503, "/api/monitoring/revisions": 200} {
		w := httptest.NewRecorder()
		a.getAPI(w, httptest.NewRequest("GET", path, nil).WithContext(ctx))
		if w.Code != want {
			t.Fatal(path, w.Code)
		}
	}
	for n := 1; n <= 512; n++ {
		if width := historyBucketWidth(0, 30*86400, 1, n); int(30*86400/width+2)*n > 12000 {
			t.Fatal(n, width)
		}
	}
}
func TestDisplayFetchSharedAndInvalidated(t *testing.T) {
	var cache displayCache
	var calls atomic.Int64
	var wg sync.WaitGroup
	fetch := func() M { time.Sleep(time.Millisecond); return M{"id": fmt.Sprint(calls.Add(1))} }
	for range 10 {
		wg.Go(func() {
			if cache.get("x", time.Minute, fetch)["id"] != "1" {
				t.Error("stale result")
			}
		})
	}
	wg.Wait()
	cache.invalidate()
	if cache.get("x", time.Minute, fetch)["id"] != "2" {
		t.Fatal(calls.Load())
	}
}
