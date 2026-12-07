package gateway

import (
	"net/url"
	"testing"
)

func TestHostHistoryFiltersInterfacesAndResetsAfterLinkDown(t *testing.T) {
	a, _ := fixture(t)
	h := a.host
	h.policy["history_extra_interfaces"] = []any{"bond0"}
	var previous M
	collect := func(stamp float64, state string, total float64) M {
		row := M{"time": stamp, "interfaces": []any{
			M{"name": "eth0", "physical": true, "link_state": state, "ifindex": "2", "send_total": total, "receive_total": total},
			M{"name": "bond0", "link_state": "up", "send_total": 100, "receive_total": 100},
			M{"name": "wg0", "link_state": "up", "send_total": 100, "receive_total": 100},
		}}
		hostRates(previous, row, 5)
		previous = clone(row)
		h.filterNetworkHistory(row, true)
		return row
	}
	collect(100, "up", 100)
	idle := collect(105, "up", 100)
	if rows := arr(idle["interfaces"]); len(rows) != 2 || obj(rows[0])["download_bps"] != 0. || obj(rows[1])["name"] != "bond0" {
		t.Fatalf("unexpected online samples: %v", rows)
	}
	down := collect(110, "down", 120)
	for _, sample := range []M{down, collect(115, "down", 140), collect(120, "up", 9000)} {
		if rows := arr(sample["interfaces"]); len(rows) != 1 || obj(rows[0])["name"] != "bond0" {
			t.Fatalf("offline or baseline sample persisted: %v", rows)
		}
	}
	lastOnline := obj(arr(hostAggregate([]M{idle, down})["interfaces"])[0])
	if lastOnline["name"] != "eth0" || num(lastOnline["download_bps_seconds"]) != 5 {
		t.Fatalf("aggregation lost online coverage before the link went down: %v", lastOnline)
	}
	after := collect(125, "up", 9050)
	if rate := num(obj(arr(after["interfaces"])[0])["download_bps"]); rate != 10 {
		t.Fatalf("unexpected recovery rate: %v", rate)
	}
	h.window = []M{after}
	if err := h.flushLocked(); err != nil {
		t.Fatal(err)
	}
	history := h.networkHistory(100, 130, url.Values{"device": {"eth0"}})
	events := history["link_events"].([]M)
	if !yes(history["complete"]) || len(events) != 2 || events[0]["state"] != "up" || events[1]["state"] != "down" {
		t.Fatalf("unexpected persisted events: %v", history)
	}
}

func TestHistoryUsageReconcilesAndTracksUpdates(t *testing.T) {
	a, _ := fixture(t)
	db := a.histdb
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	check := func(kind, scope string, wantBytes, wantRows int64) {
		t.Helper()
		bytes, rows, err := historyUsage(db, kind, scope)
		if err != nil || bytes != wantBytes || rows != wantRows {
			t.Fatalf("%s/%s: got %d bytes, %d rows, %v", kind, scope, bytes, rows, err)
		}
	}
	exec(`INSERT INTO host_samples VALUES(100,'{}'); INSERT INTO business_flows VALUES('1','wireguard',1,2,'{}'); INSERT INTO business_samples VALUES(1,'xray-proxy-v2','','','',0,0,0)`)
	exec(`INSERT INTO business_node_samples VALUES('wg:demo',1,2) ON CONFLICT(node,t) DO UPDATE SET count=excluded.count`)
	exec(`INSERT INTO business_node_samples VALUES('wg:demo',1,3) ON CONFLICT(node,t) DO UPDATE SET count=excluded.count`)
	check("host_samples", "host", 66, 1)
	check("business_samples", "xray", 160, 1)
	check("business_node_samples", "wireguard", 96, 1)
	exec(`UPDATE business_flows SET payload='{"x":1}',module='warp' WHERE id='1'`)
	check("business_flows", "wireguard", 0, 0)
	check("business_flows", "warp", 135, 1)
	if err := installHistoryUsage(db); err != nil {
		t.Fatal(err)
	}
	check("business_flows", "warp", 135, 1)
	exec(`DELETE FROM host_samples; DELETE FROM business_flows; DELETE FROM business_samples; DELETE FROM business_node_samples`)
	check("host_samples", "host", 0, 0)
	check("business_flows", "warp", 0, 0)
	check("business_samples", "xray", 0, 0)
	check("business_node_samples", "wireguard", 0, 0)
}

func TestHistoryCleanupKeepsRecentSamples(t *testing.T) {
	a, _ := fixture(t)
	stamp := now()
	for _, ts := range []float64{stamp - 40*86400, stamp - 1} {
		if _, err := a.histdb.Exec(`INSERT INTO host_samples VALUES(?,'{}')`, ts); err != nil {
			t.Fatal(err)
		}
		if _, err := a.histdb.Exec(`INSERT INTO business_node_samples VALUES('wg:demo',?,0)`, int64(ts)); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.pruneHostHistory(stamp); err != nil {
		t.Fatal(err)
	}
	if err := a.connections.pruneBusinessHistory(a.histdb, stamp); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"host_samples", "business_node_samples"} {
		var count int
		if err := a.histdb.QueryRow(`SELECT COUNT(*) FROM `+table+` HAVING MIN(t)>?`, stamp-60).Scan(&count); err != nil || count != 1 {
			t.Fatalf("%s: expected only the recent row, got %d, %v", table, count, err)
		}
	}
}
