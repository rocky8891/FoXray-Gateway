package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func insertReadLog(t *testing.T, a *App, identity, action string, stamp float64, details M) {
	t.Helper()
	raw, _ := json.Marshal(details)
	if _, err := a.logdb.Exec("INSERT INTO operations VALUES(?,?,?,?,?,?,?)", identity, stamp, "info", action, "success", "fixture", string(raw)); err != nil {
		t.Fatal(err)
	}
}

func saveRead(t *testing.T, a *App, groups M, keys ...string) {
	t.Helper()
	values := []any{}
	for _, key := range keys {
		values = append(values, key)
	}
	if _, err := a.saveLogReadState(context.Background(), M{"groups": groups, "keys": values}); err != nil {
		t.Fatal(err)
	}
}

func TestLogReadPersistsAcrossDatabaseReopenAndDoesNotReadNeighbours(t *testing.T) {
	a, _ := fixture(t)
	stamp := now() - 100
	insertReadLog(t, a, "read-one", "probe.latency", stamp, M{})
	insertReadLog(t, a, "unread-one", "probe.speed", stamp+1, M{})
	saveRead(t, a, M{}, "log:read-one")
	if err := a.logdb.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	a.logdb, err = openDB(filepath.Join(a.base, "operation-history.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	if err = a.installLogReadState(); err != nil {
		t.Fatal(err)
	}
	if !yes(a.operation("read-one")["read"]) || yes(a.operation("unread-one")["read"]) {
		t.Fatal("single acknowledgement lost or spread")
	}
	for _, row := range a.operations("", "probe.")["items"].([]M) {
		if yes(row["read"]) != (row["id"] == "read-one") {
			t.Fatal(row)
		}
	}
}

func TestLogReadCutoffsCoverUnloadedPagesAndIsolateScopes(t *testing.T) {
	a, _ := fixture(t)
	stamp := now() - 1000
	for i := 0; i < 75; i++ {
		insertReadLog(t, a, fmt.Sprint("probe-", i), "probe.latency", stamp+float64(i), M{})
	}
	insertReadLog(t, a, "dns", "diagnostic.result", stamp, M{"parameters": M{"kind": "dns"}})
	insertReadLog(t, a, "firewall", "diagnostic.result", stamp, M{"parameters": M{"kind": "firewall"}})
	insertReadLog(t, a, "path", "diagnostic.finished", stamp, M{})
	insertReadLog(t, a, "switch", "switch.result", stamp, M{"target": "direct"})
	saveRead(t, a, M{"probes": stamp + 74, "diagnostics-dns": stamp})
	saveRead(t, a, M{"probes": stamp + 10})
	if !yes(a.operation("probe-0")["read"]) || !yes(a.operation("probe-74")["read"]) || !yes(a.operation("dns")["read"]) {
		t.Fatal("cutoff failed")
	}
	for _, identity := range []string{"firewall", "path", "switch"} {
		if yes(a.operation(identity)["read"]) {
			t.Fatal("scope leaked", identity)
		}
	}
	insertReadLog(t, a, "new", "probe.latency", stamp+75, M{})
	if yes(a.operation("new")["read"]) {
		t.Fatal("new result swallowed")
	}
	state, err := a.logReadState(context.Background())
	if err != nil || num(obj(state["groups"])["probes"]) != stamp+74 {
		t.Fatal(state, err)
	}
}

func TestLogReadLegacyImportAndRetentionCleanup(t *testing.T) {
	a, _ := fixture(t)
	stamp := now() - 100
	insertReadLog(t, a, "by-task", "probe.speed", stamp, M{"job_id": "old-task"})
	insertReadLog(t, a, "by-ui", "diagnostic.result", stamp, M{"ui_action": "old-action"})
	insertReadLog(t, a, "by-switch", "switch.result", stamp, M{"target": "direct:fixture"})
	for i := 0; i < 2; i++ {
		saveRead(t, a, M{}, "task:old-task", "ui:old-action", "switch:"+fmt.Sprint(stamp)+":direct:fixture", "log:expired")
	}
	for _, identity := range []string{"by-task", "by-ui", "by-switch"} {
		if !yes(a.operation(identity)["read"]) {
			t.Fatal(identity)
		}
	}
	rows := a.switchLogs()["items"].([]M)
	if len(rows) != 1 || rows[0]["id"] != "by-switch" || !yes(rows[0]["read"]) {
		t.Fatal(rows)
	}
	if _, err := a.logdb.Exec("DELETE FROM operations WHERE id='by-task'"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := a.logdb.QueryRow("SELECT COUNT(*) FROM log_read_entries").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

func TestLogReadRollbackInvalidInputAndConcurrentMonotonicWrites(t *testing.T) {
	a, _ := fixture(t)
	stamp := now() - 100
	insertReadLog(t, a, "one", "probe.speed", stamp, M{})
	if _, err := a.logdb.Exec(`CREATE TRIGGER reject_read BEFORE INSERT ON log_read_entries BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	_, err := a.saveLogReadState(context.Background(), M{"groups": M{"probes": stamp}, "keys": []any{"log:one"}})
	if err == nil || yes(a.operation("one")["read"]) {
		t.Fatal("partial write acknowledged")
	}
	if _, err = a.logdb.Exec("DROP TRIGGER reject_read"); err != nil {
		t.Fatal(err)
	}
	for _, input := range []M{
		{"groups": M{"invalid": stamp}}, {"groups": M{"probes": now() + 3600}}, {"groups": M{"probes": -1.0}},
		{"groups": "bad"}, {"keys": "bad"}, {"keys": []any{"unknown:key"}}, {"keys": []any{3.0}},
		{"groups": M{"probes": stamp}, "keys": []any{"switch:NaN:direct"}},
	} {
		if _, err = a.saveLogReadState(context.Background(), input); err == nil {
			t.Fatal("invalid input accepted", input)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := a.saveLogReadState(context.Background(), M{"groups": M{"probes": stamp + float64(i)}})
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	state, err := a.logReadState(context.Background())
	if err != nil || num(obj(state["groups"])["probes"]) != stamp+7 {
		t.Fatal(state, err)
	}
}

func TestLogReadHTTPBoundaryAndAuthentication(t *testing.T) {
	a, _ := fixture(t)
	// The normal App boundary rejects read-only writes and foreign origins.
	for _, test := range []struct {
		readonly bool
		origin   string
		want     int
	}{{true, "http://127.0.0.1", 409}, {false, "http://foreign.invalid", 403}, {false, "http://127.0.0.1", 200}} {
		a.readonly = test.readonly
		r := httptest.NewRequest("POST", "http://127.0.0.1/api/logs/read-state", strings.NewReader(`{"groups":{},"keys":[]}`))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", test.origin)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != test.want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	guard, err := NewManagementSecurity(a, "127.0.0.1:18880")
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Close()
	r := httptest.NewRequest("GET", "http://127.0.0.1/api/logs/read-state", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	w := httptest.NewRecorder()
	guard.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("read state escaped authentication", w.Code)
	}
}
