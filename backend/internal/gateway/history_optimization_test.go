package gateway

import (
	"context"
	"net/url"
	"testing"
	"time"
)

func TestHistoryPageSearchAndStableCursor(t *testing.T) {
	app, _ := fixture(t)
	stamp := now()
	app.connections.saveBusinessHistory(nil, stamp)
	for _, id := range []string{"a", "b", "c"} {
		if _, err := app.histdb.Exec("INSERT INTO business_flows VALUES(?,?,?,?,?)", id, "xray", stamp-5, stamp, `{"source":"needle","protocol":"tcp","extra":"detail only"}`); err != nil {
			t.Fatal(err)
		}
	}
	q := url.Values{"module": {"xray"}, "limit": {"2"}, "query": {"needle"}}
	first := app.connections.historicalConnectionPage(context.Background(), q, stamp-10, stamp+10)
	items := first["items"].([]M)
	if len(items) != 2 || items[0]["id"] != "c" || items[1]["id"] != "b" || items[0]["extra"] != nil || first["next_cursor"] == "" || first["total"] != 3 || first["total_pages"] != 2 {
		t.Fatalf("unexpected first page: %v", first)
	}
	q.Set("cursor", str(first["next_cursor"]))
	second := app.connections.historicalConnectionPage(context.Background(), q, stamp-10, stamp+10)
	items = second["items"].([]M)
	if len(items) != 1 || items[0]["id"] != "a" || second["next_cursor"] != "" || second["total"] != 3 {
		t.Fatalf("unexpected second page: %v", second)
	}
	q.Del("cursor")
	q.Set("page", "2")
	jumped := app.connections.historicalConnectionPage(context.Background(), q, stamp-10, stamp+10)
	items = jumped["items"].([]M)
	if len(items) != 1 || items[0]["id"] != "a" || jumped["total"] != 3 || items[0]["first_seen"] != stamp-5 || items[0]["last_packet"] != stamp {
		t.Fatalf("unexpected page jump or observation times: %v", jumped)
	}
	detail := obj(app.connections.historicalConnectionDetail(context.Background(), "xray", "a")["item"])
	if detail["first_seen"] != stamp-5 || detail["last_packet"] != stamp || detail["extra"] != "detail only" {
		t.Fatal("missing full detail")
	}
}

func TestHistoryYouTubeIncludesVideoDomains(t *testing.T) {
	app, _ := fixture(t)
	stamp := now()
	app.connections.saveBusinessHistory(nil, stamp)
	for id, domain := range map[string]string{"web": "accounts.youtube.com", "video": "R1.GOOGLEVIDEO.COM.", "unrelated": "notgooglevideo.com", "unknown": ""} {
		if _, err := app.histdb.Exec("INSERT INTO business_flows VALUES(?,?,?,?,json_object('domain',?))", id, "xray", stamp-5, stamp, domain); err != nil {
			t.Fatal(err)
		}
	}
	q := url.Values{"module": {"xray"}, "limit": {"50"}, "query": {"YouTube"}}
	page := app.connections.historicalConnectionPage(context.Background(), q, stamp-10, stamp+10)
	items := page["items"].([]M)
	if page["total"] != 2 || len(items) != 2 || items[0]["id"] != "web" || items[1]["id"] != "video" {
		t.Fatalf("unexpected YouTube records: %v", page)
	}
}

func TestHistoryTrafficPeakAndAverageHaveDistinctSemantics(t *testing.T) {
	app, _ := fixture(t)
	stamp := (float64(int64(now())/60) * 60) - 120
	for i, peak := range []int{25, 400} {
		if _, err := app.histdb.Exec("INSERT INTO traffic_samples(node,t,up,down,seconds,up_peak,down_peak) VALUES(?,?,?,?,?,?,?)", "peak", stamp+float64(i+1), 100, 200, 10, peak, peak); err != nil {
			t.Fatal(err)
		}
	}
	view := app.traffic.history(url.Values{"node": {"peak"}, "window": {"60"}})
	rows := view["items"].([]M)
	if len(rows) != 1 || num(rows[0]["upload_bps"]) != 10 || num(rows[0]["upload_peak_bps"]) != 400 || num(rows[0]["upload"]) != 200 {
		t.Fatalf("unexpected bucket: %v", view)
	}
}

func TestTrafficFlushPersistsObservedPeaks(t *testing.T) {
	app, _ := fixture(t)
	app.traffic.rows["test-peak"] = &trafficReading{ID: "test-peak", pendingUp: 100, pendingDown: 200, pendingSeconds: 10, pendingUploadPeak: 999, pendingDownloadPeak: 888, lastStoredAt: time.Now().Add(-time.Minute)}
	if err := app.traffic.flushLocked(); err != nil {
		t.Fatal(err)
	}
	var up, down float64
	if err := app.histdb.QueryRow("SELECT up_peak,down_peak FROM traffic_samples WHERE node='test-peak'").Scan(&up, &down); err != nil || up != 999 || down != 888 {
		t.Fatalf("peak persisted as %v/%v: %v", up, down, err)
	}
}

func TestHistoryConnectionStatusRequiresEvidence(t *testing.T) {
	for _, tt := range []struct {
		raw, protocol string
		live          M
		want          string
	}{
		{"ESTABLISHED", "tcp", nil, "未知"},
		{"TIME_WAIT", "tcp", nil, "Closed"},
		{"LAST_ACK", "tcp", nil, "未知"},
		{"CLOSE", "udp", nil, "未知"},
		{"ESTABLISHED", "tcp", M{"first_seen": 1., "last_packet": 2., "state": "ESTABLISHED"}, "ESTABLISHED"},
		{"近期有流量", "udp", M{"first_seen": 1., "last_packet": 2., "state": "近期有流量"}, "Active"},
		{"ESTABLISHED", "tcp", M{"first_seen": 3., "last_packet": 4., "state": "ESTABLISHED"}, "未知"},
	} {
		got, _ := historyConnectionStatus(M{"state": tt.raw, "protocol": tt.protocol}, tt.live, 1., 2.)
		if got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.raw, got, tt.want)
		}
	}
}

func TestHistorySortFilterAndTotalsAcrossPages(t *testing.T) {
	app, _ := fixture(t)
	stamp := now()
	app.connections.saveBusinessHistory(nil, stamp)
	for _, module := range []string{"xray", "warp", "wireguard"} {
		for i, row := range []struct {
			id, proto, state string
			up, down         int
			age              float64
		}{
			{"largest", "tcp", "TIME_WAIT", 7, 900, 40}, {"second", "tcp", "CLOSE", 3, 100, 15}, {"udp", "udp", "", 2, 2000, 5}, {"outside", "tcp", "CLOSE", 8, 8000, 120},
		} {
			last := stamp - row.age
			if _, err := app.histdb.Exec(`INSERT INTO business_flows VALUES(?,?,?,?,json_object('protocol',?,'state',?,'upload',?,'download',?,'interface','test0'))`, module+row.id, module, last-1, last, row.proto, row.state, row.up, row.down); err != nil {
				t.Fatalf("insert %d: %v", i, err)
			}
		}
		q := url.Values{"module": {module}, "limit": {"1"}, "page": {"1"}, "query": {"tcp"}, "status": {"Closed"}, "sort": {"download"}, "direction": {"desc"}}
		for i, id := range []string{"largest", "second"} {
			if i == 1 {
				q.Set("page", "2")
			}
			result := app.connections.historicalConnectionPage(context.Background(), q, stamp-60, stamp)
			items := result["items"].([]M)
			if result["total"] != 2 || len(items) != 1 || items[0]["id"] != module+id || num(obj(result["totals"])["download"]) != 1000 || num(obj(result["totals"])["upload"]) != 10 {
				t.Fatalf("unexpected page: %v", result)
			}
		}
		q.Set("page", "1")
		q.Set("min_download", "101")
		result := app.connections.historicalConnectionPage(context.Background(), q, stamp-60, stamp)
		if result["total"] != 1 || num(obj(result["totals"])["download"]) != 900 {
			t.Fatalf("unexpected filtered totals: %v", result)
		}
	}
}

func TestBusinessConnectionViewMergesBeforeFilteringAndPaging(t *testing.T) {
	app, _ := fixture(t)
	stamp := now()
	app.connections.saveBusinessHistory(nil, stamp)
	for _, module := range []string{"xray", "warp", "wireguard"} {
		for _, row := range []struct {
			id, state   string
			first, last float64
			down        int
		}{
			{"shared", "ESTABLISHED", stamp - 60, stamp - 30, 1},
			{"reused", "CLOSE", stamp - 60, stamp - 45, 800},
			{"quiet", "ESTABLISHED", stamp - 50, stamp - 20, 200},
			{"ended", "TIME_WAIT", stamp - 20, stamp - 1, 1000},
		} {
			if _, err := app.histdb.Exec(`INSERT INTO business_flows VALUES(?,?,?,?,json_object('domain','www.example.org','protocol','tcp','state',?,'download',?))`, module+row.id, module, row.first, row.last, row.state, row.down); err != nil {
				t.Fatal(err)
			}
		}
		m := app.connections
		m.mu.Lock()
		m.summaries[module] = M{"available": true, "time": stamp}
		m.rows = []M{
			{"id": module + "shared", "module": module, "first_seen": stamp - 60, "last_packet": stamp - 15, "state": "ESTABLISHED", "domain": "www.example.org", "download": 30},
			{"id": module + "reused", "module": module, "first_seen": stamp - 10, "last_packet": stamp - 5, "domain": "www.example.org", "download": 40},
			{"id": module + "live", "module": module, "first_seen": stamp - 20, "last_packet": stamp - 10, "domain": "www.example.org", "download": 50, "interface": "live-only"},
			{"id": module + "outside", "module": module, "first_seen": stamp - 100, "last_packet": stamp - 90, "domain": "www.example.org", "download": 5000},
		}
		m.mu.Unlock()
		q := url.Values{"scope": {"business"}, "module": {module}, "page": {"1"}, "limit": {"3"}, "query": {"example.org"}, "hours": {"0.02"}}
		result := m.query(q)
		items := result["items"].([]M)
		if result["total"] != 6 || num(obj(result["totals"])["download"]) != 2120 || len(items) != 3 || items[0]["id"] != module+"reused" || items[1]["id"] != module+"live" || items[2]["state"] != "ESTABLISHED" || items[1]["live_snapshot"] != true {
			t.Fatalf("unexpected merged page: %v", result)
		}
		q.Set("page", "2")
		result = m.query(q)
		items = result["items"].([]M)
		if result["total"] != 6 || num(obj(result["totals"])["download"]) != 2120 || len(items) != 3 || items[0]["state"] != "未知" || items[1]["id"] != module+"ended" || items[2]["id"] != module+"reused" || items[2]["state"] != "Closed" {
			t.Fatalf("unexpected merged page 2: %v", result)
		}
		q.Set("page", "1")
		q.Set("sort", "download")
		q.Set("direction", "desc")
		q.Set("status", "Closed")
		result = m.query(q)
		items = result["items"].([]M)
		if result["total"] != 2 || len(items) != 2 || items[0]["id"] != module+"ended" || num(obj(result["totals"])["download"]) != 1800 {
			t.Fatalf("unexpected explicit sort: %v", result)
		}
	}
}

func TestHistoryFiltersDestinationPortAndApplicationProtocol(t *testing.T) {
	app, _ := fixture(t)
	stamp := now()
	app.connections.saveBusinessHistory(nil, stamp)
	for _, row := range []struct{ id, proto, address, application string }{
		{"tls", "tcp", "198.51.100.2:443", "tls"},
		{"unknown", "udp", "[2001:db8::2]:443", ""},
		{"http", "tcp", "198.51.100.3:80", "http"},
	} {
		_, err := app.histdb.Exec(`INSERT INTO business_flows VALUES(?,?,?,?,json_object('protocol',?,'destination',?,'application_protocol',?))`, row.id, "xray", stamp-10, stamp-5, row.proto, row.address, row.application)
		if err != nil {
			t.Fatal(err)
		}
	}
	q := url.Values{"scope": {"business"}, "module": {"xray"}, "page": {"1"}, "limit": {"1"}, "min_destination_port": {"443"}, "max_destination_port": {"443"}, "f_application_protocol": {"未识别"}}
	result := app.connections.query(q)
	rows := result["items"].([]M)
	if result["total"] != 1 || len(rows) != 1 || rows[0]["id"] != "unknown" || num(rows[0]["destination_port"]) != 443 {
		t.Fatalf("unexpected result: %v", result)
	}
	q.Set("f_application_protocol", "TLS")
	result = app.connections.query(q)
	rows = result["items"].([]M)
	if result["total"] != 1 || len(rows) != 1 || rows[0]["id"] != "tls" {
		t.Fatalf("unexpected TLS result: %v", result)
	}
}
