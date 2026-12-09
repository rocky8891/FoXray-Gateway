package gateway

import (
	"path/filepath"
	"testing"
)

func TestWarpCaptureStartupPreferenceChangesOnlyAfterConfirmation(t *testing.T) {
	app, _ := fixture(t)
	network := app.network
	item := M{"id": "capture", "capture_lan": true, "lan_dns_mode": "force", "interface": "lan0", "lan_cidr": "192.0.2.0/24"}
	plan := &NetworkPlan{ID: id(), Kind: "warp-host", Status: "awaiting_confirmation", Expires: now() + 120, persist: M{"operation": "replace", "item": item}}
	network.plans[plan.ID] = plan
	if err := network.writeSpec(plan, 0); err != nil {
		t.Fatal(err)
	}
	if network.ownedItem("warp-host", "capture") != nil {
		t.Fatal("pending plan saved as startup configuration")
	}
	if err := network.Confirm(plan.ID); err != nil {
		t.Fatal(err)
	}
	var stored M
	if err := readJSON(filepath.Join(app.base, "private", "network-managed.json"), &stored); err != nil {
		t.Fatal(err)
	}
	if got := arr(stored["warp-host"]); len(got) != 1 || fingerprint(got[0]) != fingerprint(item) {
		t.Fatal("confirmed settings not available after restart")
	}
	cancel, err := network.Preview(M{"kind": "warp-host", "operation": "disable"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cancel.steps) != 0 {
		t.Fatal("canceling inactive takeover would modify runtime networking")
	}
	if err := network.Apply(cancel.ID); err != nil {
		t.Fatal(err)
	}
	if network.ownedItem("warp-host", "capture") == nil {
		t.Fatal("pending cancellation removed startup configuration")
	}
	if err := network.Confirm(cancel.ID); err != nil {
		t.Fatal(err)
	}
	if network.ownedItem("warp-host", "capture") != nil {
		t.Fatal("confirmed cancellation retained startup configuration")
	}
}
