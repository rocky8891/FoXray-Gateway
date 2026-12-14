package gateway

import (
	"context"
	"fmt"
	"net/url"
	"reflect"
	"testing"
)

func TestSameRoundPeaksRespectFiltersAndCleanup(t *testing.T) {
	a, _ := fixture(t)
	m := a.connections
	m.summaries = M{"wireguard": M{"available": true}}
	mk := func(node, protocol string) M {
		return M{"id": node + protocol, "module": "wireguard", "node_id": "wg:" + node, "interface": node, "protocol": protocol, "active": true, "upload_bps": 10}
	}
	a1, b1, b2 := mk("one", "tcp"), mk("two", "tcp"), mk("two", "udp")
	m.saveBusinessHistory([]M{a1, b1}, 1201)
	m.saveBusinessHistory([]M{b2}, 1210)
	for mask := 0; mask < 8; mask++ {
		q := url.Values{"module": {"wireguard"}, "start": {"1100"}, "end": {"1300"}}
		want := 2
		if mask&1 != 0 {
			q.Set("interface", "two")
			want = 1
		}
		if mask&2 != 0 {
			q.Set("node", "wg:two")
			want = 1
		}
		if mask&4 != 0 {
			q.Set("protocol", "udp")
			want = 1
		}
		view := m.businessHistory(q)
		items := view["items"].([]M)
		if !yes(view["complete"]) || len(items) != 1 || num(items[0]["count"]) != float64(want) || num(items[0]["upload"]) != float64(10*want) || items[0]["download"] != nil || items[0]["aggregation"] != "sample_peak" {
			t.Fatalf("mask %d: %v", mask, view)
		}
	}
	if _, err := a.histdb.Exec("INSERT INTO business_samples VALUES(1140,'wireguard','one','tcp','wg:one',9,NULL,NULL)"); err != nil {
		t.Fatal(err)
	}
	view := m.businessHistory(url.Values{"module": {"wireguard"}, "start": {"1100"}, "end": {"1300"}})
	items := view["items"].([]M)
	if len(items) != 2 || items[0]["aggregation"] != "legacy_group_peak_sum" || num(items[1]["sample_count"]) != 2 {
		t.Fatal(view)
	}
	if err := m.pruneBusinessHistory(a.histdb, now()); err != nil {
		t.Fatal(err)
	}
	if _, count, err := historyUsage(a.histdb, "business_peaks", "wireguard"); err != nil || count != 0 {
		t.Fatal("orphan peaks", count, err)
	}
}

func TestServiceDetailsIndependentOfPeakCollection(t *testing.T) {
	a, _ := fixture(t)
	for _, module := range []string{"xray", "warp", "wireguard"} {
		m := a.connections
		m.lastPersist = 0
		row := M{"id": module, "module": module, "first_seen": 1000., "last_packet": 1001., "active": true, "proxy_counted": true, "protocol": "udp", "interface": "test", "node_id": "test"}
		m.summaries = M{module: M{"available": true}}
		for i, on := range []bool{false, true, false} {
			if err := a.saveMonitorItems(module, M{"traffic": true, "latency": true, "connections": true, "connection_details": on}); err != nil {
				t.Fatal(module, err)
			}
			row["last_packet"] = 1001. + float64(i*60)
			m.saveBusinessHistory([]M{row}, num(row["last_packet"]))
			var n, last int
			if err := a.histdb.QueryRow("SELECT COUNT(*),COALESCE(MAX(last),0) FROM business_flows WHERE module=?", module).Scan(&n, &last); err != nil {
				t.Fatal(err)
			}
			if i == 0 && n != 0 || i > 0 && (n != 1 || last != 1061) {
				t.Fatal(module, "disabled details updated", n, last)
			}
		}
		if _, count, err := historyUsage(a.histdb, "business_peaks", module); err != nil || count < 3 {
			t.Fatal(module, count, err)
		}
	}
}

func TestConnectionMetadataAndPagesCacheIndependently(t *testing.T) {
	a, _ := fixture(t)
	m := a.connections
	if _, err := a.histdb.Exec(`INSERT INTO business_flows VALUES('a','warp',100,200,'{"upload":11,"protocol":"tcp"}')`); err != nil {
		t.Fatal(err)
	}
	for _, page := range []string{"1", "2", "1"} {
		q := url.Values{"module": {"warp"}, "limit": {"1"}, "page": {page}}
		if result := m.historicalConnectionPage(a.ctx, q, 1, 300); !yes(result["complete"]) || result["total"] != 1 {
			t.Fatal(result)
		}
	}
	seen := func(c *monitorHistoryCache) int { c.mu.Lock(); defer c.mu.Unlock(); return len(c.entries) }
	if seen(&m.pageCache) != 2 || seen(&m.summaryCache) != 1 || seen(&m.optionsCache) != 1 {
		t.Fatal("page or shared cache key mismatch")
	}
	q := url.Values{"module": {"warp"}, "limit": {"1"}, "protocol": {"udp"}}
	result := m.historicalConnectionPage(a.ctx, q, 1, 300)
	if result["total"] != 0 || seen(&m.summaryCache) != 2 || seen(&m.optionsCache) != 1 {
		t.Fatal("filter options must not depend on the selected filter", result)
	}
}

func TestLatencyWindowAggregatesAttemptsAndDeduplicates(t *testing.T) {
	a, _ := fixture(t)
	if err := a.saveHistoryInterval("xray", "latency", 300); err != nil {
		t.Fatal(err)
	}
	for _, sample := range []M{
		{"time": 1000., "latency": 10, "latency_probe_samples": []int{10, -1, 20}},
		{"time": 1060., "latency": 60, "latency_probe_samples": []any{60., -1., -1.}},
		{"time": 1060., "latency": 60, "latency_probe_samples": []int{60, -1, -1}},
		{"time": 1120., "latency": -1, "latency_probe_samples": []int{-1, -1, -1}},
	} {
		if err := a.storeMeasurement("n", false, sample); err != nil {
			t.Fatal(err)
		}
	}
	for i, sample := range []M{
		{"packet_loss_at": 1000., "icmp_average_ms": 10, "icmp_sent": 5, "icmp_received": 3},
		{"packet_loss_at": 1060., "icmp_average_ms": 30, "icmp_sent": 3, "icmp_received": 1},
	} {
		if err := a.storeMeasurement("n", true, sample); err != nil {
			t.Fatal(i, err)
		}
	}
	for _, kind := range []string{"https", "icmp"} {
		q := url.Values{"node": {"n"}, "kind": {kind}, "start": {"900"}, "end": {"1800"}}
		result := a.latencyHistory(q)
		points := arr(obj(result["series"])["n"])
		if len(points) != 1 || !yes(result["complete"]) {
			t.Fatal(result)
		}
		row := obj(points[0])
		if kind == "https" && (num(row["latency"]) != 30 || num(row["count"]) != 3 || num(row["failed"]) != 1 || num(row["successes"]) != 3 || num(row["attempts"]) != 9 || num(row["latency_max_ms"]) != 60) {
			t.Fatal(row)
		}
		if kind == "icmp" && (num(row["latency"]) != 15 || num(row["success_pct"]) != 50) {
			t.Fatal(row)
		}
	}
}

func TestLatencyRollupsBackfillEdgesAndMutations(t *testing.T) {
	a, _ := fixture(t)
	tx, err := a.histdb.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2250; i++ {
		if _, err := tx.Exec("INSERT INTO samples VALUES('s',?,?)", 1001+i*300, i%12-1); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := a.storeMeasurement("s", false, M{"time": 680001., "latency": 10, "latency_probe_samples": []int{10, 50, -1}}); err != nil {
		t.Fatal(err)
	}
	q := url.Values{"start": {"1050"}, "end": {"680405"}, "module": {"xray"}}
	read := func() M {
		r := a.latencyHistory(q)
		if !yes(r["complete"]) || len(arr(obj(r["series"])["s"])) == 0 {
			t.Fatal(r)
		}
		return r
	}
	wanted := read()
	for i := 0; i < 5; i++ {
		changed, err := a.backfillLatencyRollup(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got := read(); !reflect.DeepEqual(got, wanted) {
			t.Fatal("rollups changed raw results", i)
		}
		if !changed {
			break
		}
	}
	var n int
	if err := a.histdb.QueryRow("SELECT COUNT(*) FROM latency_rollups").Scan(&n); err != nil || n == 0 {
		t.Fatal(n, err)
	}
	for _, statement := range []string{
		"UPDATE samples SET latency=999 WHERE t=2201",
		"DELETE FROM samples WHERE t=2201",
		"INSERT INTO samples VALUES('s',2201,700)",
	} {
		if _, err := a.histdb.Exec(statement); err != nil {
			t.Fatal(err)
		}
		raw := read()
		if reflect.DeepEqual(raw, wanted) {
			t.Fatal("dirty change invisible", statement)
		}
		if changed, err := a.backfillLatencyRollup(context.Background()); err != nil || !changed {
			t.Fatal(changed, err)
		}
		if !reflect.DeepEqual(raw, read()) {
			t.Fatal("rollup mismatch", statement)
		}
		wanted = raw
	}
	if err := installLatencyHistory(a.histdb); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(wanted, read()) {
		t.Fatal("reinstall changed results")
	}
}

func TestLatencyRecentBatchUsesManySeries(t *testing.T) {
	a, _ := fixture(t)
	for i := 0; i < 70; i++ {
		if _, err := a.histdb.Exec("INSERT INTO samples VALUES(?,100,5)", fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	view := a.recentLatency(context.Background(), url.Values{})
	if len(obj(view["series"])) != 70 || !yes(view["complete"]) {
		t.Fatal(view)
	}
}
