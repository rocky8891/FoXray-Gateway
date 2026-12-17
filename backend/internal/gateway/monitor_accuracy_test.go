package gateway

import (
	"net/url"
	"strconv"
	"testing"
	"time"
)

func TestRouteLifetimeRequiresContinuity(t *testing.T) {
	m := &ConnectionMonitor{}
	observer := newRouteObserver()
	key := flowKey(routeTestRow())
	evidence := func(stamp int64, out string) {
		observer.events[key] = append(observer.events[key], routeEvent{Timestamp: stamp, Inbound: "tun", Outbound: out})
	}
	check := func(stamp int64, id string, active bool, want string) string {
		t.Helper()
		row := routeTestRow()
		row["_ct"], row["active"] = id, active
		routes := m.bindRoutes([]M{row}, float64(stamp), 10, "v", observer)
		class, _, _ := classifyXrayRoute(row, routeTestEngine(), routes)
		if class != want {
			t.Fatalf("at %d got %s want %s", stamp, class, want)
		}
		return str(row["id"])
	}
	evidence(999, "out-n1")
	first := check(1000, "1", true, "proxy")
	for stamp := int64(1010); stamp <= 1610; stamp += 10 {
		if check(stamp, "1", true, "proxy") != first {
			t.Fatal("lost continuous lifetime")
		}
	}
	evidence(1611, "out-n1")
	check(1620, "1", true, "proxy")
	if check(1630, "2", true, "unconfirmed") == first {
		t.Fatal("port reuse joined historical rows")
	}
	evidence(1629, "out-direct")
	check(1640, "2", true, "direct")
	evidence(1641, "out-n1")
	check(1650, "2", true, "unconfirmed")
	check(1660, "2", false, "unconfirmed")
	check(1670, "2", true, "unconfirmed")
	evidence(1672, "out-n1")
	check(1680, "2", true, "proxy")
	check(1740, "2", true, "unconfirmed")
	evidence(1742, "out-n1")
	check(1750, "", true, "proxy")
	check(1760, "", true, "unconfirmed")
	line := "ipv4 2 tcp 6 80 ESTABLISHED src=192.0.2.2 dst=198.51.100.5 sport=12345 dport=443 zone=4 id=66"
	if businessStates(line)[key].id != "4/66" || businessStates(line + "\n" + line)[key].id != "" {
		t.Fatal("ambiguous conntrack identity")
	}
}

func TestMonitorSlotSkipsBacklog(t *testing.T) {
	start := time.Now()
	slot := start
	for i := 1; i <= 100; i++ {
		slot = nextMonitorSlot(slot, slot.Add(3*time.Second), time.Minute)
		if slot != start.Add(time.Duration(i)*time.Minute) {
			t.Fatal("period accumulated delay")
		}
	}
	if nextMonitorSlot(slot, slot.Add(125*time.Second), time.Minute) != slot.Add(3*time.Minute) {
		t.Fatal("missed slots replayed")
	}
}

func TestMonitorQualityAndLegacy(t *testing.T) {
	a, _ := fixture(t)
	m := a.connections
	sum := M{"available": true, "sampling_interval": 10, "partial": true, "unclassified_count": 2}
	m.summaries = M{"xray": sum}
	m.saveBusinessHistory([]M{routeTestRow()}, 1201)
	sum["unclassified_count"], sum["limited"] = 0, true
	m.saveBusinessHistory(nil, 1211)
	sum["available"] = false
	m.saveBusinessHistory(nil, 1221)
	m.saveBusinessHistory(nil, 1261)
	if _, err := a.histdb.Exec("INSERT INTO business_peaks VALUES('xray-proxy-v2',1140,'','','',4,NULL,NULL,1,6)"); err != nil {
		t.Fatal(err)
	}
	view := m.businessHistory(url.Values{"module": {"xray"}, "start": {"1100"}, "end": {"1300"}})
	items := view["items"].([]M)
	if !yes(view["complete"]) || len(items) != 3 || items[0]["mean"] != nil || items[2]["count"] != nil || num(items[2]["failed_rounds"]) != 1 {
		t.Fatal(view)
	}
	row := items[1]
	for key, want := range map[string]float64{"count": 1, "latest": 0, "mean": 0.5, "failed_rounds": 1, "pending_peak": 2, "pending_rounds": 1, "limited_rounds": 1, "sample_count": 2, "peak_at": 1201} {
		if row[key] == nil || num(row[key]) != want {
			t.Fatalf("%s: %v", key, row)
		}
	}
	if err := m.pruneBusinessHistory(a.histdb, now()); err != nil {
		t.Fatal(err)
	}
	if _, count, err := historyUsage(a.histdb, "business_quality", "xray"); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}

func TestWarpProbeFilteringDoesNotChangeHistory(t *testing.T) {
	a, _ := fixture(t)
	m := a.connections
	if err := a.saveMonitorItems("warp", M{"traffic": true, "latency": true, "connections": true, "connection_details": true}); err != nil {
		t.Fatal(err)
	}
	stamp := now() - 10
	row := routeTestRow()
	row["module"], row["interface"], row["first_seen"], row["last_packet"], row["upload"] = "warp", "CloudflareWARP", stamp-1, stamp, 30
	other := clone(row)
	other["id"], other["source"], other["upload"] = "other", "192.0.2.2:42", 70
	helper := M{"_probe_flows": []any{M{"source": row["source"], "destination": row["destination"], "at": stamp - 1}}}
	a.probeFlows.take(helper, stamp)
	a.probeFlows.annotate([]M{row, other}, stamp)
	if helper["_probe_flows"] != nil || !yes(row["system_probe"]) || yes(other["system_probe"]) {
		t.Fatal("invalid evidence scope")
	}
	m.summaries = M{"warp": M{"available": true}}
	m.saveBusinessHistory([]M{row, other}, stamp)
	q := url.Values{"module": {"warp"}, "scope": {"business"}, "limit": {"10"}, "start": {strconv.Itoa(int(stamp) - 120)}}
	view := m.query(q)
	if num(view["total"]) != 2 || num(obj(view["totals"])["upload"]) != 100 {
		t.Fatal(view)
	}
	marked := 0
	for _, r := range view["items"].([]M) {
		if yes(r["system_probe"]) {
			marked++
		}
	}
	if marked != 1 {
		t.Fatal(view)
	}
	q.Set("exclude_probes", "1")
	view = m.query(q)
	if num(view["total"]) != 1 || num(obj(view["totals"])["upload"]) != 70 {
		t.Fatal(view)
	}
	if num(m.businessHistory(q)["items"].([]M)[0]["count"]) != 2 {
		t.Fatal("filter changed connection trend")
	}
}
