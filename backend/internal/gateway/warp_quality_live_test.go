package gateway

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Explicitly opt-in only. No official client commands, no reading live FoXray config.
func TestWarpQualityIsolatedLive(t *testing.T) {
	if os.Getenv("FOXRAY_SCOUT_SMOKE") != "1" {
		t.Skip("requires dedicated Linux test host")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 95*time.Second)
	defer cancel()
	base, err := os.MkdirTemp("/var/tmp", "foxray-warp-quality-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)
	if os.Chmod(base, 0755) != nil || os.Mkdir(filepath.Join(base, "probe-tools"), 0755) != nil {
		t.Fatal("test directory")
	}
	bin, err := os.ReadFile("warpscout-019")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(base, "probe-tools", "warpscout"), bin, 0755); err != nil {
		t.Fatal(err)
	}
	a := &App{base: base, ctx: ctx, runner: SystemRunner{}, settings: M{"warp_monitor": M{"timeout": 7, "speed_timeout": 7, "speed_size_mb": 1}}}
	env, cleanup, err := a.prepareScoutProbe()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if !env.jsonReport {
		t.Fatal("JSON not enabled")
	}
	for _, pair := range [][2]string{{"masque", "162.159.198.1:443"}, {"masque-h2", "162.159.198.87:443"}, {"masque", "162.159.198.2:443"}, {"masque", "162.159.198.1:8443"}, {"masque", "162.159.198.2:500"}} {
		proto, addr := pair[0], pair[1]
		child, stop := context.WithTimeout(ctx, 20*time.Second)
		r := a.probeScoutCandidate(child, env, proto, addr, true)
		stop()
		if !yes(r["durable"]) {
			t.Log(proto, str(r["probe_error"]))
			continue
		}
		applyScoutTrueLatency(r, a.scoutTrueLatency(ctx, proto, addr, env))
		t.Logf("%s %s RTT %.1f ms HTTPS %.0f%% median %.1f ms eligible=%v", proto, addr, num(r["rtt_ms"]), num(r["true_latency_success_pct"]), num(r["median_ms"]), warpEligible(r))
		if !warpEligible(r) {
			continue
		}
		speed := a.candidateSpeed(ctx, proto, addr, env, a.warpMonitorPolicy())
		t.Logf("download ok=%v bytes=%.0f failure=%s", yes(speed["ok"]), num(speed["bytes"]), str(speed["error"]))
		return
	}
	t.Fatal("no eligible real tunnel")
}
