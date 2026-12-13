package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestHistoryFiltersHaveStableSummaryCacheKeys(t *testing.T) {
	q := url.Values{"f_source": {"example"}, "f_protocol": {"tcp"}, "min_download": {"1"}, "max_download": {"100"}}
	wantPredicates, wantArgs, _, _ := historyTableClauses(q)
	for i := 0; i < 50; i++ {
		predicates, args, _, ok := historyTableClauses(q)
		if !ok || !reflect.DeepEqual(predicates, wantPredicates) || !reflect.DeepEqual(args, wantArgs) {
			t.Fatal("equivalent filters must produce the same summary cache key")
		}
	}
}

func TestConnectionSummaryConcurrentRequestsReleaseReadPool(t *testing.T) {
	a, _ := fixture(t)
	// A single reader also catches a summary waiting on a page transaction.
	a.historyReadDB.SetMaxOpenConns(1)
	stamp := now() - 600
	if _, err := a.histdb.Exec(`INSERT INTO business_flows VALUES('one','xray',?,?,'{"upload":3,"download":7}')`, stamp-1, stamp); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			q := url.Values{"module": {"xray"}, "limit": {"1"}}
			result := a.connections.historicalConnectionPage(ctx, q, stamp-10, stamp+10)
			if result["error"] != nil || result["total"] != 1 || num(obj(result["totals"])["download"]) != 7 {
				t.Errorf("concurrent summary failed: %v", result)
			}
		}()
	}
	wg.Wait()
}

func TestTrafficRoundedBucketsStayInRange(t *testing.T) {
	for _, days := range []int{1, 7, 30} {
		t.Run(fmt.Sprint(days), func(t *testing.T) {
			a, _ := fixture(t)
			end := float64(time.Now().Unix() / 900 * 900)
			start := end - float64(days*86400)
			if _, err := a.histdb.Exec(`UPDATE traffic_rollup_cursor SET since=?`, int64(start)-900); err != nil {
				t.Fatal(err)
			}
			stamp := end - 3600 + 1
			for i := 0; i < 2; i++ {
				if _, err := a.histdb.Exec(`INSERT INTO traffic_samples(node,t,up,down,seconds) VALUES('test',?,?,?,?)`, stamp+float64(i), 10, 20, 30); err != nil {
					t.Fatal(err)
				}
			}
			q := url.Values{"start": {fmt.Sprint(start)}, "end": {fmt.Sprint(end)}, "live": {"0"}, "node": {"test"}}
			result := a.traffic.historyContext(context.Background(), q)
			rows := result["items"].([]M)
			if !yes(result["complete"]) || len(rows) != 1 {
				t.Fatalf("unexpected history: %v", result)
			}
			width := num(result["bucket_seconds"])
			want := math.Floor(stamp/width) * width
			if num(rows[0]["bucket_time"]) != want || want < start-width || want > end || num(rows[0]["upload"]) != 20 {
				t.Fatalf("rounded bucket or totals incorrect: %v", result)
			}
		})
	}
}

func TestHostChartAggregatesEveryStoredSample(t *testing.T) {
	a, _ := fixture(t)
	end := float64(time.Now().Unix()/60*60 - 60)
	start := end - 3600
	for i, cpu := range []int{10, 90} {
		payload, _ := json.Marshal(M{"cpu_percent": cpu, "memory_available": 100 - i*80, "disks": []any{M{"name": "sda", "physical": true, "read_bps": 100 + i*200, "total_iops": 1 + i*2, "await_ms": 1 + i*8}}})
		if _, err := a.histdb.Exec(`INSERT INTO host_samples VALUES(?,?)`, start+2+float64(i*20), string(payload)); err != nil {
			t.Fatal(err)
		}
	}
	q := url.Values{"view": {"charts"}, "start": {fmt.Sprint(start)}, "end": {fmt.Sprint(end)}}
	result := a.host.historyContext(context.Background(), q)
	rows := result["items"].([]M)
	if !yes(result["complete"]) || len(rows) != 1 {
		t.Fatalf("unexpected chart: %v", result)
	}
	row := rows[0]
	if num(row["cpu_percent"]) != 50 || num(row["cpu_percent_peak"]) != 90 || num(row["memory_available"]) != 60 || num(row["memory_available_min"]) != 20 || num(row["sample_count"]) != 2 {
		t.Fatalf("sample aggregation lost observations: %v", row)
	}
	disk := obj(arr(row["disks"])[0])
	if num(disk["read_bps"]) != 200 || num(disk["await_ms"]) != 7 {
		t.Fatalf("disk mean/weighted wait incorrect: %v", disk)
	}
	// A changed or deleted source row must update both projections atomically.
	if _, err := a.histdb.Exec(`UPDATE host_samples SET payload='{"cpu_percent":30}' WHERE t=?`, start+2); err != nil {
		t.Fatal(err)
	}
	if _, err := a.histdb.Exec(`DELETE FROM host_samples WHERE t=?`, start+22); err != nil {
		t.Fatal(err)
	}
	result = a.host.historyContext(context.Background(), q)
	row = result["items"].([]M)[0]
	if num(row["cpu_percent"]) != 30 || len(arr(row["disks"])) != 0 {
		t.Fatalf("stale derived rows: %v", result)
	}
}

func TestHostChartMigrationBackfillsOnceAndSurvivesReinstall(t *testing.T) {
	a, _ := fixture(t)
	if _, err := a.histdb.Exec(`INSERT INTO host_samples VALUES(100,'{"cpu_percent":42}'); DELETE FROM host_chart_samples; DELETE FROM host_chart_metadata`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := installHostChartHistory(a.histdb); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	var value float64
	if err := a.histdb.QueryRow(`SELECT COUNT(*),AVG(cpu_percent) FROM host_chart_samples`).Scan(&count, &value); err != nil || count != 1 || value != 42 {
		t.Fatalf("backfill mismatch: %d %v %v", count, value, err)
	}
}

func TestCanceledMonitoringQueriesCannotClaimComplete(t *testing.T) {
	a, _ := fixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, view := range []string{"charts", "network", ""} {
		if r := a.host.historyContext(ctx, url.Values{"view": {view}}); yes(r["complete"]) {
			t.Fatalf("canceled host query %q claimed complete", view)
		}
	}
	if r := a.latencyHistoryContext(ctx, url.Values{}); yes(r["complete"]) || r["error"] == nil {
		t.Fatalf("canceled latency query claimed complete: %v", r)
	}
}

func TestHostSnapshotDoesNotWaitForDatabaseWriter(t *testing.T) {
	a, _ := fixture(t)
	conn, err := a.histdb.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	a.host.mu.Lock()
	a.host.window = []M{{"time": now(), "cpu_percent": 1}}
	a.host.mu.Unlock()
	done := make(chan error, 1)
	go func() { done <- a.host.flush() }()
	deadline := time.Now().Add(time.Second)
	for {
		a.host.mu.Lock()
		detached := len(a.host.window) == 0
		a.host.mu.Unlock()
		if detached {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("flush did not detach samples")
		}
		time.Sleep(time.Millisecond)
	}
	snapshot := make(chan struct{})
	go func() { a.host.snapshot(); close(snapshot) }()
	select {
	case <-snapshot:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("snapshot blocked behind DB writer")
	}
	_ = conn.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestTrafficUsageAndBoundedRetention(t *testing.T) {
	a, _ := fixture(t)
	tx, err := a.histdb.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2500; i++ {
		if _, err = tx.Exec(`INSERT INTO traffic_samples(node,t,up,down,seconds) VALUES('old',?,1,2,1)`, now()-40*86400+float64(i)); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int64{1500, 500, 0} {
		if err = a.traffic.pruneModulesLocked(); err != nil {
			t.Fatal(err)
		}
		bytes, rows, e := historyUsage(a.histdb, "traffic_samples", "xray")
		if e != nil || rows != want || bytes != want*256 {
			t.Fatalf("retention/counter mismatch: %d %d %v", bytes, rows, e)
		}
	}
}

func TestTrafficRollupsHandleUpdatesMovesDeletesAndNullPeaks(t *testing.T) {
	a, _ := fixture(t)
	stamp := float64(time.Now().Unix()/900*900 - 1800)
	if _, err := a.histdb.Exec(`UPDATE traffic_rollup_cursor SET since=?;`, int64(stamp)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := a.histdb.Exec(`INSERT INTO traffic_samples(node,t,up,down,seconds,up_peak) VALUES('a',?,?,2,1,?)`, stamp+float64(i), 10+i, []any{nil, 99}[i]); err != nil {
			t.Fatal(err)
		}
	}
	check := func(node string, want int, wantPeak float64) {
		t.Helper()
		for _, width := range []int{60, 900} {
			var up, n int
			var peak float64
			if err := a.histdb.QueryRow(`SELECT SUM(up),SUM(n),MAX(up_peak) FROM traffic_rollups WHERE width=? AND node=?`, width, node).Scan(&up, &n, &peak); err != nil || up != want || peak != wantPeak {
				t.Fatalf("rollup %s/%d: up=%d n=%d peak=%v err=%v", node, width, up, n, peak, err)
			}
		}
	}
	check("a", 21, 99)
	if _, err := a.histdb.Exec(`UPDATE traffic_samples SET up=20,up_peak=100 WHERE node='a' AND t=?`, stamp); err != nil {
		t.Fatal(err)
	}
	check("a", 31, 100)
	if _, err := a.histdb.Exec(`UPDATE traffic_samples SET node='b',t=t+900 WHERE node='a' AND t=?`, stamp); err != nil {
		t.Fatal(err)
	}
	check("a", 11, 99)
	check("b", 20, 100)
	if _, err := a.histdb.Exec(`DELETE FROM traffic_samples`); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := a.histdb.QueryRow(`SELECT COUNT(*) FROM traffic_rollups`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("orphan rollups: %d %v", count, err)
	}
}
