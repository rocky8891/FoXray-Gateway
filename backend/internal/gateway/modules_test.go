package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEnsureWarpJournalFilterIsIdempotentAndKeepsServiceSection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "warp-svc.service.d", "90-log-info.conf")
	if err := ensureWarpJournalFilterAt(path); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != "[Service]\nLogFilterPatterns=~network_info::linux::power_notifier.*dbus connection failed, trying again in\n" {
		t.Fatalf("unexpected initial drop-in: %q", first)
	}
	if err := ensureWarpJournalFilterAt(path); err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(second) != string(first) {
		t.Fatal("repeated filter installation changed the drop-in")
	}
	if err := os.WriteFile(path, []byte("[Unit]\nAfter=network.target\n\n[Service]\nEnvironment=FOO=bar\n\n[Install]\nWantedBy=multi-user.target\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := ensureWarpJournalFilterAt(path); err != nil {
		t.Fatal(err)
	}
	updated, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(updated)
	if strings.Count(text, "[Service]") != 1 || !strings.Contains(text, "Environment=FOO=bar") || !strings.Contains(text, "LogFilterPatterns=") || strings.Contains(text, "[Install]\nLogFilterPatterns=") {
		t.Fatalf("filter was not inserted into the existing service section: %q", text)
	}
}

func TestDisableModulesDoesNotStopServicesOrModifyProxy(t *testing.T) {
	a, f := fixture(t)
	a.readonly = false
	a.components["xray"], a.components["warp"], a.components["wireguard"] = true, true, true
	before := fingerprint(a.cfg)
	for _, name := range []string{"xray", "warp", "wireguard"} {
		if err := a.changeModule(context.Background(), &Job{}, M{"module": name, "enabled": false}); err != nil {
			t.Fatal(err)
		}
	}
	if fingerprint(a.cfg) != before || !slices.EqualFunc(f.calls, [][]string{{"nft", "list", "tables"}}, slices.Equal[[]string]) {
		t.Fatal("hiding modules modified forwarding or services")
	}
	for _, p := range []struct {
		path string
		data M
	}{{"/api/proxy", M{}}, {"/api/warp/policy", M{}}, {"/api/network/preview", M{"kind": "wireguard"}}} {
		if a.moduleRequestAllowed(p.path, p.data) == nil {
			t.Fatal("disabled module write allowed", p.path)
		}
	}
}
func TestFreshModuleDefaultsAndKomariManualOnly(t *testing.T) {
	base := t.TempDir()
	if e := InitializeModules(base, false, false, false, false); e != nil {
		t.Fatal(e)
	}
	c := M{}
	if readJSON(filepath.Join(base, "components.json"), &c) != nil {
		t.Fatal("manifest missing")
	}
	for _, name := range []string{"xray", "warp", "wireguard", "komari"} {
		if yes(c[name]) {
			t.Fatal("unselected module enabled", name)
		}
	}
	for _, address := range []string{"file:///tmp/test", "http://name:secret@example.invalid/", "https://example.invalid/#fragment", "javascript:alert(1)"} {
		if _, err := normalizeKomariURL(address); err == nil {
			t.Fatal("unsafe URL accepted")
		}
	}
}
func TestKomariProbeRecognizesVersionWithoutInstallingService(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","data":{"version":"test","hash":"test"}}`))
	}))
	defer server.Close()
	row, err := probeKomari(context.Background(), server.URL)
	if err != nil || !yes(row["recognized"]) || !yes(row["reachable"]) {
		t.Fatal("Komari probe failed", err)
	}
}
func TestCPUBreakdownAndMemoryHistoryPreserveMissingValues(t *testing.T) {
	before := M{"_cpu_total": 1000, "_cpu_idle": 800, "_cpu_hi": 5, "_cpu_si": 20, "_cpu_st": 8}
	current := M{"_cpu_total": 1100, "_cpu_idle": 880, "_cpu_hi": 6, "_cpu_si": 24, "_cpu_st": 10}
	hostRates(before, current, 2)
	for key, value := range map[string]float64{"cpu_percent": 20, "cpu_hi": 1, "cpu_si": 4, "cpu_st": 2} {
		if num(current[key]) != value {
			t.Fatalf("%s incorrect", key)
		}
	}
	old := M{"_cpu_total": 1000, "_cpu_idle": 800}
	next := M{"_cpu_total": 1100, "_cpu_idle": 880}
	hostRates(old, next, 2)
	if next["cpu_hi"] != nil {
		t.Fatal("old sample fabricated interrupt data")
	}
	aggregate := hostAggregate([]M{{"memory_used": 100, "cpu_hi": 2}, {"memory_used": 200, "cpu_hi": 4}})
	if num(aggregate["memory_used"]) != 150 || num(aggregate["cpu_hi"]) != 3 {
		t.Fatal("new metrics not aggregated")
	}
}

func TestKomariQueryURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/entry" || r.URL.Query().Get("temp_key") != "fixture value" {
			http.Error(w, "denied", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte("<title>Komari</title>"))
	}))
	defer srv.Close()
	address := srv.URL + "/entry?temp_key=fixture%20value"
	row, err := probeKomari(context.Background(), address)
	if err != nil || !yes(row["recognized"]) || row["url"] != address {
		t.Fatal("query link was not verified and preserved")
	}
	a, _ := fixture(t)
	a.readonly = false
	if err := a.changeModule(context.Background(), &Job{}, M{"module": "komari", "enabled": true, "url": address}); err != nil {
		t.Fatal("failed to save authenticated Komari link", err)
	}
	var stored M
	if readJSON(filepath.Join(a.base, "components.json"), &stored) != nil || stored["komari_url"] != address {
		t.Fatal("saved Komari link lost its authentication query")
	}
	state := obj(a.state()["components"])
	inventory := obj(obj(a.moduleInventory()["modules"])["komari"])
	if state["komari_url"] != srv.URL+"/entry" || !yes(state["komari_url_has_query"]) || inventory["url"] != srv.URL+"/entry" {
		t.Fatal("Komari summaries exposed the private query or lost its marker")
	}
}

func TestKomariQueryRedirect(t *testing.T) {
	const value = "example-value"
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("authentication probe followed a cross-origin redirect")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/external":
			http.Redirect(w, r, other.URL+r.URL.RequestURI(), http.StatusFound)
		case "/entry":
			if r.URL.Query().Get("temp_key") != value {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "fixture_session", Value: "passed", Path: "/"})
			http.Redirect(w, r, "/dashboard", http.StatusFound)
		case "/dashboard":
			cookie, err := r.Cookie("fixture_session")
			if err != nil || cookie.Value != "passed" || r.Referer() != "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte("<title>Komari dashboard</title>"))
		}
	}))
	defer srv.Close()
	row, err := probeKomari(context.Background(), srv.URL+"/entry?temp_key="+value)
	if err != nil || !yes(row["recognized"]) {
		t.Fatal("same-origin authentication redirect failed")
	}
	if _, err := probeKomari(context.Background(), srv.URL+"/external?temp_key="+value); err == nil {
		t.Fatal("cross-origin authentication redirect was accepted")
	}
}
