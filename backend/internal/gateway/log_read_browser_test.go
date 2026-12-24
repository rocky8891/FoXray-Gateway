package gateway

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// Opt-in isolated browser fixture. Never point this at an installed data directory.
func TestLogReadBrowserServer(t *testing.T) {
	if os.Getenv("FOXRAY_LOG_READ_BROWSER") != "1" {
		t.Skip("isolated browser fixture")
	}
	a, _ := fixture(t)
	a.readonly = false
	var err error
	a.ui, err = filepath.Abs("../../../frontend/dist")
	if err != nil {
		t.Fatal(err)
	}
	stamp := now() - 1000
	for i := 0; i < 65; i++ {
		insertReadLog(t, a, fmt.Sprintf("browser-probe-%02d", i), "probe.latency", stamp+float64(i), M{"source": "automatic"})
	}
	insertReadLog(t, a, "browser-switch", "switch.result", stamp, M{"target": "direct", "method": "auto", "source": "fixture"})
	insertReadLog(t, a, "browser-dns", "diagnostic.result", stamp, M{"parameters": M{"kind": "dns"}})
	insertReadLog(t, a, "browser-path", "diagnostic.result", stamp, M{"parameters": M{"kind": "path"}})
	insertReadLog(t, a, "same-exit", "switch.result", stamp+60, M{"source": "same", "target": "same"})
	for i := 0; i < 12; i++ {
		key := fmt.Sprintf("browser-task-%02d", i)
		if err := a.audit("warp.current-test", key, i >= 10, M{"job_id": key, "title": key, "source": "manual"}, testUIAction); err != nil {
			t.Fatal(err)
		}
	}
	rows := a.taskCenterHistory("")["items"].([]M)
	for _, r := range rows {
		if r["id"] == "browser-task-00" {
			saveRead(t, a, M{}, "log:"+str(r["log_id"]))
		}
	}
	listener, err := net.Listen("tcp", "127.0.0.1:19059")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/management/session":
			writeResponse(w, 200, M{"authenticated": true, "initial": false, "username": "isolated-fixture", "mode": "account"})
		case "/__fixture/stop":
			writeResponse(w, 200, M{"ok": true})
			_ = listener.Close()
		case "/__fixture/fail":
			_, err := a.logdb.Exec(`CREATE TRIGGER IF NOT EXISTS reject_fixture_read BEFORE INSERT ON log_read_cutoffs BEGIN SELECT RAISE(ABORT,'fixture failure'); END`)
			writeResponse(w, 200, M{"ok": err == nil})
		case "/__fixture/recover":
			_, err := a.logdb.Exec("DROP TRIGGER IF EXISTS reject_fixture_read")
			writeResponse(w, 200, M{"ok": err == nil})
		case "/__fixture/new":
			insertReadLog(t, a, "browser-new", "probe.speed", now(), M{})
			writeResponse(w, 200, M{"ok": true})
		case "/__fixture/reopen":
			// The browser awaits every pending request before calling this fixture route.
			err := a.logdb.Close()
			if err == nil {
				a.logdb, err = openDB(filepath.Join(a.base, "operation-history.sqlite3"))
			}
			if err == nil {
				err = a.installLogReadState()
			}
			writeResponse(w, 200, M{"ok": err == nil})
		default:
			a.ServeHTTP(w, r)
		}
	})
	fmt.Println("LOG_READ_BROWSER_READY http://127.0.0.1:19059")
	if err = http.Serve(listener, handler); err != nil && !errors.Is(err, net.ErrClosed) {
		t.Fatal(err)
	}
}
