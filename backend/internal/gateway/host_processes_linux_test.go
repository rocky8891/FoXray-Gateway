//go:build linux

package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHostProcessRankingEndpoint(t *testing.T) {
	app := &App{}
	for _, metric := range []string{"cpu", "memory"} {
		r := httptest.NewRequest(http.MethodGet, "/api/system/processes?metric="+metric, nil)
		w := httptest.NewRecorder()
		app.getAPI(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", metric, w.Code, w.Body.String())
		}
		var result struct{ Items []hostProcess }
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Items) > 5 || (metric == "memory" && len(result.Items) == 0) {
			t.Fatalf("%s: invalid ranking size %d", metric, len(result.Items))
		}
		for i, row := range result.Items {
			if row.PID < 1 || row.Name == "" || row.Percent < 0 || (i > 0 && row.Percent > result.Items[i-1].Percent) {
				t.Fatalf("%s: invalid ranking entry", metric)
			}
		}
	}
	w := httptest.NewRecorder()
	app.getAPI(w, httptest.NewRequest(http.MethodGet, "/api/system/processes?metric=unknown", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid metric: %d", w.Code)
	}
}

func TestHostCPUProcessRowsExcludesDisplayedZero(t *testing.T) {
	rows := hostCPUProcessRows([]hostProcess{
		{PID: 1, start: 100, ticks: 0},
		{PID: 2, start: 100, ticks: 1},
		{PID: 3, start: 100, ticks: 9999},
		{PID: 4, start: 100000, ticks: 1},
	}, 1000, 100)
	if len(rows) != 1 || rows[0].PID != 3 || rows[0].Percent != 100*9999.0/99900.0 {
		t.Fatalf("unexpected CPU rows: %+v", rows)
	}
}
