package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestOperationLogsAutoReadKeepsOutcomeAndIdentity(t *testing.T) {
	a, _ := fixture(t)
	stamp := now() - 5*86400
	if _, err := a.logdb.Exec("INSERT INTO operations VALUES(?,?,?,?,?,?,?)", "legacy-op", stamp, "error", "proxy.startup", "error", "legacy failure", "{}"); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"config.save", "network.reconcile", "version.upgrade.foxray", "probe.latency", "switch.result", "diagnostic.result"} {
		if err := a.audit(action, "recorded failure", false, M{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"/api/operations", "/api/detection-logs"} {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "127.0.0.1:12345"
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		var response struct{ Items []M }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Items) == 0 {
			t.Fatal(w.Code, w.Body.String())
		}
		for _, row := range response.Items {
			expected := path == "/api/operations"
			if row["read"] != expected || row["status"] != "error" {
				t.Fatal(path, row)
			}
			before := a.operation(str(row["id"]))
			after := a.operation(str(row["id"]))
			if before["read"] != expected || after["read"] != expected || before["time"] != after["time"] {
				t.Fatal(before, after)
			}
		}
	}
	legacy := a.operation("legacy-op")
	if legacy["read"] != true || legacy["time"] != stamp || legacy["status"] != "error" {
		t.Fatal(legacy)
	}
	if err := a.audit("config.save", "partial operation", true, M{"result_status": "partial"}); err != nil {
		t.Fatal(err)
	}
	foundPartial := false
	for _, row := range a.operations("", "")["items"].([]M) {
		if row["message"] == "partial operation" {
			foundPartial = true
			if row["read"] != true || row["status"] != "partial" {
				t.Fatal(row)
			}
		}
	}
	if !foundPartial {
		t.Fatal("partial operation missing")
	}

	for _, action := range []string{"probe.latency", "probe.speed", "switch.result", "diagnostic.result"} {
		if operationLogAutoRead(action) {
			t.Fatal(action)
		}
	}
}
