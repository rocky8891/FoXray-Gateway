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
		{"ESTABLISHED", "tcp", nil, "结束未确认"},
		{"TIME_WAIT", "tcp", nil, "Closed"},
		{"LAST_ACK", "tcp", nil, "结束未确认"},
		{"CLOSE", "udp", nil, "结束未确认"},
		{"ESTABLISHED", "tcp", M{"first_seen": 1., "last_packet": 2., "state": "ESTABLISHED"}, "ESTABLISHED"},
		{"近期有流量", "udp", M{"first_seen": 1., "last_packet": 2., "state": "近期有流量"}, "Active"},
		{"ESTABLISHED", "tcp", M{"first_seen": 3., "last_packet": 4., "state": "ESTABLISHED"}, "结束未确认"},
	} {
		got, _ := historyConnectionStatus(M{"state": tt.raw, "protocol": tt.protocol}, tt.live, 1., 2.)
		if got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.raw, got, tt.want)
		}
	}
}
