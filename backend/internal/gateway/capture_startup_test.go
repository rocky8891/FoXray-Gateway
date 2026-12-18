package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func startupFixture(t *testing.T) (*App, *fakeRunner) {
	t.Helper()
	a, f := fixture(t)
	a.readonly = false
	a.cfg = M{"enabled": true, "selected": "demo", "capture_host": true}
	a.components["xray"] = true
	a.recoveryIssue = "not ready"
	for file, content := range map[string]string{"config.json": "{}", "engine.json": "{}", "xray": "mock"} {
		if err := os.WriteFile(filepath.Join(a.base, file), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	record := M{"active": "demo", "engine_pid": "41", "applied": true, "config_hash": fingerprint("{}"), "engine_hash": fingerprint("{}")}
	if err := writeJSON(filepath.Join(a.base, "private", "control-state.json"), record); err != nil {
		t.Fatal(err)
	}
	a.startupControlID = fingerprint(record)
	f.responses = map[string]string{
		"systemctl show foxray-engine -p MainPID --value": "0",
		"readlink -f /proc/42/exe":                        filepath.Join(a.base, "xray"),
		"cat /proc/42/cmdline":                            "xray\x00-c\x00" + filepath.Join(a.base, "engine.json") + "\x00",
		"nft -j list table inet vpm":                      `{"nftables":[{"rule":{"table":"vpm","chain":"output","expr":[{"mangle":"dscp"}]}}]}`,
	}
	return a, f
}

func TestStartupCaptureDelayedCore(t *testing.T) {
	a, f := startupFixture(t)
	if !a.retryStartupCaptureOnce() || a.applied {
		t.Fatal("startup with no core")
	}
	f.responses["systemctl show foxray-engine -p MainPID --value"] = "42"
	if a.retryStartupCaptureOnce() || !a.applied || a.active != "demo" || a.recoveryIssue != "" || a.verifiedCorePID != "42" {
		t.Fatal("failed to adopt verified replacement")
	}
	if verifiedControlRecord(a.base)["engine_pid"] != "42" {
		t.Fatal("new pid not durable")
	}
	for _, call := range f.calls {
		if strings.Contains(strings.Join(call, " "), "restart") || call[0] == "nft" && call[1] == "-f" {
			t.Fatal("unnecessary restart or rewrite")
		}
	}
}

func TestStartupCaptureFences(t *testing.T) {
	for _, scenario := range []string{"maintenance", "disabled", "readonly", "changed-engine", "changed-exit", "paused", "changed-record", "busy"} {
		t.Run(scenario, func(t *testing.T) {
			a, f := startupFixture(t)
			switch scenario {
			case "maintenance":
				if err := writeJSON(filepath.Join(a.base, "private", "capture-maintenance.json"), M{"status": "armed"}); err != nil {
					t.Fatal(err)
				}
			case "disabled":
				a.components["xray"] = false
			case "readonly":
				a.readonly = true
			case "changed-engine":
				if err := os.WriteFile(filepath.Join(a.base, "engine.json"), []byte("{ }"), 0600); err != nil {
					t.Fatal(err)
				}
			case "changed-exit":
				a.cfg["selected"] = "other"
			case "paused":
				a.cfg["enabled"] = false
			case "changed-record":
				r := verifiedControlRecord(a.base)
				r["applied"] = false
				if err := writeJSON(filepath.Join(a.base, "private", "control-state.json"), r); err != nil {
					t.Fatal(err)
				}
			case "busy":
				a.mutate.Lock()
				defer a.mutate.Unlock()
			}
			if a.retryStartupCaptureOnce() != (scenario == "busy") || len(f.calls) > 0 || a.applied {
				t.Fatal("recovery crossed guard")
			}
		})
	}
}
