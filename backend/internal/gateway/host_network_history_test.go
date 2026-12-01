package gateway

import (
	"encoding/json"
	"net/url"
	"testing"
)

func TestHostNetworkHistoryKeepsWeightedRateAndPeak(t *testing.T) {
	a, _ := fixture(t)
	a.host.window = nil
	stamp := 12000.
	for i, sample := range []M{
		{"name": "eth0", "physical": true, "download_bps": 20., "download_bps_seconds": 10., "download_bps_peak": 30.},
		{"name": "eth0", "physical": true, "download_bps": 10., "download_bps_seconds": 20., "download_bps_peak": 11.},
	} {
		raw, err := json.Marshal(M{"interfaces": []any{sample, M{"name": "wg0", "physical": false, "download_bps": 900.}}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = a.histdb.Exec("INSERT INTO host_samples(t,payload) VALUES(?,?)", stamp+float64(i), string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	result := a.host.networkHistory(stamp, stamp+60, url.Values{"device": {"physical"}, "window": {"60"}})
	raw, _ := json.Marshal(result)
	var decoded struct {
		Complete bool
		Items    []struct {
			ID    string
			Rate  float64 `json:"download_bps"`
			Peak  float64 `json:"download_peak_bps"`
			Bytes float64 `json:"download"`
		}
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !decoded.Complete || len(decoded.Items) != 1 || decoded.Items[0].ID != "eth0" || decoded.Items[0].Peak != 30 || decoded.Items[0].Bytes != 400 || decoded.Items[0].Rate != 400./30 {
		t.Fatal(string(raw))
	}
}
