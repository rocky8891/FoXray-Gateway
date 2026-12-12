package gateway

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCaptureMaintenanceOffTransactionsAndConcurrentChanges(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root-only CLI tested on Linux")
	}
	base := t.TempDir()
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	config := M{"enabled": false, "selected": "saved"}
	writeJSON(filepath.Join(base, "config.json"), config)
	runner := captureRunnerFunc(func(_ context.Context, args []string, _ string) (string, error) {
		if args[0] == "nft" {
			return "", errors.New("no capture table")
		}
		t.Fatalf("off mode changed the system: %v", args)
		return "", nil
	})
	record := filepath.Join(base, "private", "transaction.json")
	call := func(action string) error {
		_, err := captureMaintenanceWithRunner(base, record, action, runner)
		return err
	}
	for _, action := range []string{"checkpoint", "reconcile", "verify", "commit", "commit", "rollback", "rollback"} {
		if err := call(action); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	if captureMaintenanceActive(base) {
		t.Fatal("terminal transaction left writers blocked")
	}
	if err := call("reconcile"); err == nil {
		t.Fatal("ended transaction reused")
	}
	if err := call("checkpoint"); err != nil {
		t.Fatal(err)
	}
	if err := call("checkpoint"); err == nil {
		t.Fatal("overlapping checkpoint accepted")
	}
	config["selected"] = "concurrent"
	writeJSON(filepath.Join(base, "config.json"), config)
	if err := call("verify"); err == nil || !strings.Contains(err.Error(), "配置变化") {
		t.Fatal("concurrent configuration accepted", err)
	}
	if err := call("rollback"); err == nil {
		t.Fatal("rollback overwrote concurrent configuration")
	}
	after := M{}
	readJSON(filepath.Join(base, "config.json"), &after)
	if after["selected"] != "concurrent" {
		t.Fatal("configuration overwritten")
	}
}

func TestCaptureMaintenanceRejectsUntrustedRecord(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root-only CLI tested on Linux")
	}
	base := t.TempDir()
	os.Chmod(base, 0700)
	writeJSON(filepath.Join(base, "config.json"), M{"enabled": false})
	if _, err := CaptureMaintenance(base, filepath.Join(base, "outside.json"), "checkpoint"); err == nil {
		t.Fatal("public checkpoint accepted")
	}
	private := filepath.Join(base, "private")
	os.Mkdir(private, 0700)
	outside := filepath.Join(base, "target")
	os.WriteFile(outside, []byte("private"), 0600)
	path := filepath.Join(private, "link.json")
	os.Symlink(outside, path)
	if _, err := CaptureMaintenance(base, path, "checkpoint"); err == nil {
		t.Fatal("symlink checkpoint accepted")
	}
}
