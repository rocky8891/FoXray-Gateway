package gateway

import (
	"context"
	"net/url"
	"testing"
)

func TestRecentLatencyIgnoresChartRangeAndKeepsRawResults(t *testing.T) {
	a, _ := fixture(t)
	const peer = "wg:wg-home|peer|10.24.255.2|icmp"
	for _, sample := range []struct {
		node           string
		stamp, latency float64
	}{
		{peer, 101.3, 7.611}, {peer, 101.7, -1}, {peer, 102.2, 6.125},
		{"wg:wg-home", 102.2, 9}, {"warp", 102.2, 8},
	} {
		if _, err := a.histdb.Exec("INSERT INTO icmp_samples(node,t,latency) VALUES(?,?,?)", sample.node, sample.stamp, sample.latency); err != nil {
			t.Fatal(err)
		}
	}
	q := url.Values{"kind": {"icmp"}, "module": {"wireguard"}, "start": {"1"}, "end": {"2"}}
	series := obj(a.recentLatency(context.Background(), q)["series"])
	items, _ := series[peer].([]M)
	if len(series) != 1 || len(items) != 3 || items[0]["latency"] != 7.611 || items[1]["ok"] != false || items[2]["time"] != 102.2 {
		t.Fatalf("unexpected raw peer history: %v", series)
	}
}
