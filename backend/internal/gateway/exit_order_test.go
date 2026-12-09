package gateway

import "testing"

func TestOrderedExitFailoverAndReturn(t *testing.T) {
	c := M{"exit_order": []any{"main", "warp", "other"}, "failures": 3, "confirmations": 2, "hold": 30, "interval": 10}
	enabled := map[string]bool{"main": true, "warp": true, "other": true}
	healthy := func(streak int) M { return M{"ok": true, "time": 100, "success_streak": streak} }
	health := map[string]M{"main": {"failures": 3}, "warp": healthy(2), "other": healthy(4)}
	if got := orderedExit(c, "main", enabled, health, 99, 100); got != "warp" {
		t.Fatalf("failover: %q", got)
	}
	health["main"] = healthy(1)
	if got := orderedExit(c, "warp", enabled, health, 50, 100); got != "" {
		t.Fatalf("premature return: %q", got)
	}
	health["main"] = healthy(2)
	if got := orderedExit(c, "warp", enabled, health, 95, 100); got != "" {
		t.Fatalf("ignored hold time: %q", got)
	}
	if got := orderedExit(c, "warp", enabled, health, 50, 100); got != "main" {
		t.Fatalf("return: %q", got)
	}
	if got := orderedExit(c, "warp", enabled, health, 100, 500); got != "" {
		t.Fatalf("stale sample: %q", got)
	}
	if err := validateExitOrder(M{"mode": "ordered", "exit_order": []any{"warp", "direct"}}); err == nil {
		t.Fatal("implicit direct exit was allowed")
	}
}

func TestWarpHostDNSPrivateNames(t *testing.T) {
	for _, n := range []string{"printer", "app.corp.internal", "host.home.arpa", "1.168.192.in-addr.arpa"} {
		if !warpPrivateName(M{}, n) {
			t.Errorf("private name would go to WARP: %s", n)
		}
	}
	for _, n := range []string{"www.google.com", "google.com.hk", "notinternal.example.com"} {
		if warpPrivateName(M{}, n) {
			t.Errorf("public name would go to local DNS: %s", n)
		}
	}
}
