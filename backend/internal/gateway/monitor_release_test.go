package gateway

import (
	"encoding/binary"
	"net/netip"
	"reflect"
	"testing"
	"time"
)

func TestMonitorDNSInferenceRequiresUniqueValidClientAnswer(t *testing.T) {
	var cache dnsConnectionCache
	now := time.Now()
	client := netip.MustParseAddr("192.0.2.10")
	response := func(domain string) []byte {
		raw := testDNSQuery(domain, 1)
		raw[2] |= 0x80
		binary.BigEndian.PutUint16(raw[6:8], 1)
		return append(raw, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 30, 0, 4, 198, 51, 100, 20)
	}
	cache.remember(client, response("video.example"), now)
	target := "198.51.100.20:443"
	if got := cache.infer("192.0.2.10:1234", target, now.Add(time.Second)); got != "video.example" {
		t.Fatal(got)
	}
	if cache.infer("192.0.2.11:1234", target, now.Add(time.Second)) != "" || cache.infer("192.0.2.10:1234", target, now.Add(-time.Second)) != "" || cache.infer("192.0.2.10:1234", target, now.Add(time.Minute)) != "" {
		t.Fatal("accepted unrelated, future or expired answer")
	}
	cache.remember(client, response("other.example"), now.Add(time.Second))
	if cache.infer("192.0.2.10:1234", target, now.Add(2*time.Second)) != "" {
		t.Fatal("accepted ambiguous answer")
	}
}

func TestTrafficRollupsMatchRawHistoryWithPartialEdges(t *testing.T) {
	a, _ := fixture(t)
	start := float64(time.Now().Unix()/900*900 - 3600)
	for i, stamp := range []float64{start + 2, start + 58, start + 60, start + 119, start + 900, start + 901, start + 1801, start + 2700, start + 2701} {
		if _, err := a.histdb.Exec(`INSERT INTO traffic_samples VALUES('n',?,?,?,?,?,?)`, stamp, 100+i, 200+i, 10., 30+i, 40+i); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.traffic.backfillTrafficRollups(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.histdb.Exec("DELETE FROM traffic_samples WHERE t=?", start+901); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{60, 900} {
		var boundary int64
		if err := a.histdb.QueryRow("SELECT since FROM traffic_rollup_cursor WHERE width=?", width).Scan(&boundary); err != nil {
			t.Fatal(err)
		}
		fetch := func(resolution int) [][]any {
			q, args, _ := trafficHistoryQuery(float64(width), start+3, start+2700, " AND node=?", []any{"n"}, resolution, boundary)
			rows, err := a.histdb.Query(q, args...)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var output [][]any
			for rows.Next() {
				row := make([]any, 8)
				pointers := make([]any, 8)
				for i := range row {
					pointers[i] = &row[i]
				}
				if err := rows.Scan(pointers...); err != nil {
					t.Fatal(err)
				}
				output = append(output, row)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			return output
		}
		if raw, rolled := fetch(0), fetch(width); !reflect.DeepEqual(raw, rolled) {
			t.Fatalf("width %d: %v != %v", width, raw, rolled)
		}
	}
}

func TestXrayDisabledDetailsPreserveHistoryAndTrend(t *testing.T) {
	a, _ := fixture(t)
	if err := a.saveMonitorItems("xray", M{"traffic": true, "latency": true, "connections": true, "connection_details": true}); err != nil {
		t.Fatal(err)
	}
	t0 := now()
	item := M{"id": "old", "module": "xray", "first_seen": t0 - 60, "last_packet": t0 - 60, "active": true}
	a.connections.saveBusinessHistory([]M{item}, t0-60)
	if err := a.saveMonitorItems("xray", M{"traffic": true, "latency": true, "connections": true, "connection_details": false}); err != nil {
		t.Fatal(err)
	}
	item["last_packet"] = t0
	a.connections.saveBusinessHistory([]M{item, {"id": "new", "module": "xray", "first_seen": t0, "last_packet": t0, "active": true, "routing_classification": "proxy", "proxy_counted": true}}, t0)
	var count, trend int
	var last float64
	if err := a.histdb.QueryRow("SELECT COUNT(*),MAX(last) FROM business_flows").Scan(&count, &last); err != nil {
		t.Fatal(err)
	}
	if err := a.histdb.QueryRow("SELECT COUNT(*) FROM business_samples WHERE module='xray-proxy-v2'").Scan(&trend); err != nil {
		t.Fatal(err)
	}
	if count != 1 || last != t0-60 || trend == 0 {
		t.Fatalf("count=%d last=%f trend=%d", count, last, trend)
	}
}
