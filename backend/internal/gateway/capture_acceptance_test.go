package gateway

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Explicitly invoked on a backed-up production installation while its manager
// is stopped. No HTTP authentication bypass or extra management listener.
func TestProductionCaptureModes(t *testing.T) {
	base := os.Getenv("FOXRAY_CAPTURE_ACCEPTANCE_BASE")
	if base == "" {
		t.Skip("explicit production acceptance only")
	}
	if os.Geteuid() != 0 {
		t.Fatal("root required")
	}
	if captureMaintenanceActive(base) {
		t.Fatal("maintenance still active")
	}
	a, err := New(base, filepath.Join(base, "web"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.runner = captureRunnerFunc(func(ctx context.Context, args []string, input string) (string, error) {
		copyArgs := append([]string(nil), args...)
		if args[0] == "systemd-run" {
			for i, arg := range copyArgs {
				if arg == "--rollback-plan" && i > 0 {
					copyArgs[i-1] = filepath.Join(base, "foxray")
				}
			}
		}
		return (SystemRunner{}).Run(ctx, copyArgs, input)
	})
	if err = a.systemDNS.start(); err != nil {
		t.Fatal(err)
	}
	if active, e := a.warpHostTableExists(); e != nil {
		t.Fatal(e)
	} else if active {
		p, e := a.network.Preview(M{"kind": "warp-host", "operation": "disable"})
		if e != nil {
			t.Fatal(e)
		}
		if e = a.network.Apply(p.ID); e != nil {
			t.Fatal(e)
		}
		if e = a.network.Confirm(p.ID); e != nil {
			t.Fatal(e)
		}
	}
	if err = a.proxyControl(M{"enabled": false}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		lan      bool
		mode     string
		rollback bool
	}{
		{false, "client", true}, {false, "client", false}, {true, "smart", false}, {true, "force", true}, {true, "force", false},
	} {
		p, err := a.network.Preview(M{"kind": "warp-host", "operation": "enable", "capture_lan": test.lan, "lan_dns_mode": test.mode})
		if err != nil {
			t.Fatal(err)
		}
		if err = a.network.ApplyProgress(context.Background(), p.ID, nil); err != nil {
			t.Fatalf("apply lan=%v dns=%s: %v details=%v", test.lan, test.mode, err, p.Details)
		}
		if p.Status != "awaiting_confirmation" {
			t.Fatal("confirmation missing")
		}
		if err = verifyCaptureBusiness(base, a.runner); err != nil {
			a.network.rollback(p)
			t.Fatal(err)
		}
		if _, err = a.command(20, "", "curl", "--noproxy", "*", "-4", "--connect-timeout", "5", "--max-time", "15", "--fail", "--silent", "--output", "/dev/null", "https://www.google.com/generate_204"); err != nil {
			a.network.rollback(p)
			t.Fatal("ordinary WARP capture Google failed")
		}
		t.Logf("WARP mode verified lan=%v dns=%s; listener/upstream/sets/HTTPS passed", test.lan, test.mode)
		if test.rollback {
			a.network.rollback(p)
			if p.Status != "rolled_back" {
				t.Fatal("rollback not verified")
			}
		} else {
			if err = a.network.Confirm(p.ID); err != nil {
				t.Fatal(err)
			}
			p, err = a.network.Preview(M{"kind": "warp-host", "operation": "disable"})
			if err != nil {
				t.Fatal(err)
			}
			if err = a.network.Apply(p.ID); err != nil {
				t.Fatal(err)
			}
			if err = a.network.Confirm(p.ID); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Explicit final-state restoration after the guarded WARP acceptance run.
func TestProductionRestoreXray(t *testing.T) {
	base := os.Getenv("FOXRAY_CAPTURE_ACCEPTANCE_BASE")
	if base == "" {
		t.Skip("explicit production acceptance only")
	}
	if os.Geteuid() != 0 || captureMaintenanceActive(base) {
		t.Fatal("root and no active maintenance required")
	}
	a, err := New(base, filepath.Join(base, "web"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err = a.systemDNS.start(); err != nil {
		t.Fatal(err)
	}
	if active, e := a.warpHostTableExists(); e != nil {
		t.Fatal(e)
	} else if active {
		p, e := a.network.Preview(M{"kind": "warp-host", "operation": "disable"})
		if e != nil {
			t.Fatal(e)
		}
		if e = a.network.Apply(p.ID); e != nil {
			t.Fatal(e)
		}
		if e = a.network.Confirm(p.ID); e != nil {
			t.Fatal(e)
		}
	}
	if err = a.proxyControl(M{"enabled": true, "capture_host": true, "capture_lan": true, "selected": "warp"}); err != nil {
		t.Fatal(err)
	}
	if _, err = a.captureSnapshot(); err != nil {
		t.Fatal(err)
	}
	a.maintainControlState()
	control := M{}
	if err = readJSON(filepath.Join(base, "private", "control-state.json"), &control); err != nil || !yes(control["applied"]) {
		t.Fatal("final control snapshot was not persisted", err)
	}
	if err = verifyCaptureBusiness(base, a.runner); err != nil {
		t.Fatal(err)
	}
}
