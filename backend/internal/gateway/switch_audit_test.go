package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSwitchReapplyIsNotExitChange(t *testing.T) {
	a, _ := fixture(t)
	a.active = "direct"
	a.lastSwitch = now() - 200
	last := a.lastSwitch
	if err := a.proxyControl(M{"enabled": false}); err != nil {
		t.Fatal(err)
	}
	if a.lastSwitch != last || len(a.switchLogs()["items"].([]M)) != 0 {
		t.Fatal("same exit restarted hold or recorded switch")
	}
	insertReadLog(t, a, "reapply", "switch.result", now()-20, M{"source": "n1", "target": "n1"})
	insertReadLog(t, a, "changed", "switch.result", now()-30, M{"source": "n1", "target": "n2"})
	insertReadLog(t, a, "failed", "switch.result", now()-10, M{"source": "n2", "target": "n2"})
	if _, err := a.logdb.Exec("UPDATE operations SET status='error' WHERE id='failed'"); err != nil {
		t.Fatal(err)
	}
	if rows := a.switchLogs()["items"].([]M); len(rows) != 2 || rows[0]["id"] != "failed" || rows[1]["id"] != "changed" {
		t.Fatal(rows)
	}
	if row := a.operation("reapply"); row["read"] != true || row["action"] != "proxy.reapplied" {
		t.Fatal(row)
	}
	var raw string
	if err := a.logdb.QueryRow("SELECT action FROM operations WHERE id='reapply'").Scan(&raw); err != nil || raw != "switch.result" {
		t.Fatal("history rewritten")
	}
}

func TestTaskHistoryReadByLogID(t *testing.T) {
	a, _ := fixture(t)
	for _, s := range []string{"a", "b"} {
		insertReadLog(t, a, s, "warp.current-test", now()-10, M{"job_id": s, "ui_action": "same"})
	}
	saveRead(t, a, M{}, "log:a")
	for _, row := range a.taskCenterHistory("")["items"].([]M) {
		if row["read"] != (row["log_id"] == "a") {
			t.Fatal(row)
		}
	}
}

func TestSwitchAuditActualExit(t *testing.T) {
	a, _ := fixture(t)
	a.active = "n1"
	before := now()
	if err := a.proxyControl(M{"enabled": false, "method": "ordered"}); err != nil {
		t.Fatal(err)
	}
	rows := a.switchLogs()["items"].([]M)
	if len(rows) != 1 || rows[0]["source"] != "n1" || rows[0]["target"] != "direct" || rows[0]["method"] != "ordered" || str(rows[0]["reason"]) == "" || a.lastSwitch < before || num(rows[0]["duration"]) <= 0 {
		t.Fatal(rows)
	}
}

func TestDNSOnlySaveNoProxyReapply(t *testing.T) {
	a, _ := fixture(t)
	a.cfg["enabled"] = true
	a.applied = true
	a.active = "unchanged"
	if err := a.saveXraySettings(M{"dns_proxy_servers": []any{"203.0.113.1"}, "dns_private_upstreams": []any{M{"suffix": "private.example", "servers": []any{"203.0.113.2"}}}}); err != nil {
		t.Fatal(err)
	}
	rows := a.operations("", "")["items"].([]M)
	raw, _ := json.Marshal(rows)
	if !strings.Contains(string(raw), "dns_proxy_servers") || strings.Contains(string(raw), "203.0.113.1") || strings.Contains(string(raw), "proxy.updated") {
		t.Fatal(string(raw))
	}
}

func TestLiveTaskAcknowledgementSurvivesHistoryReload(t *testing.T) {
	a, _ := fixture(t)
	identity, err := a.submitUI(testUIAction, "demo", "warp.current-test", func(context.Context, *Job) error { return errors.New("fixture failure") })
	if err != nil {
		t.Fatal(err)
	}
	readTask := func() M {
		w := httptest.NewRecorder()
		request := httptest.NewRequest("GET", "http://127.0.0.1/api/tasks", nil)
		request.RemoteAddr = "127.0.0.1:12345"
		a.ServeHTTP(w, request)
		var live struct{ Tasks []M }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &live) != nil || len(live.Tasks) != 1 {
			t.Fatal(w.Code, w.Body.String())
		}
		return live.Tasks[0]
	}
	live := readTask()
	for deadline := time.Now().Add(3 * time.Second); live["status"] == "running" && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
		live = readTask()
	}
	if live["id"] != identity || live["status"] != "error" || live["read"] != false || str(live["log_id"]) == "" {
		t.Fatal(live)
	}
	saveRead(t, a, M{}, "log:"+str(live["log_id"]))
	history := a.taskCenterHistory("")["items"].([]M)
	if readTask()["read"] != true || len(history) != 1 || history[0]["read"] != true || history[0]["log_id"] != live["log_id"] {
		t.Fatal(history)
	}
}
