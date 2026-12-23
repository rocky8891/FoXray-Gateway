package gateway

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestWarpSmartProtocols(t *testing.T) {
	a := smartUDP("162.159.198.2:443")
	if len(a) != 14 || a[0] != "162.159.198.2:443" || len(uniq(a)) != 14 {
		t.Fatal(a)
	}
	for _, s := range a {
		if !strings.HasPrefix(s, "162.159.198.1:") && !strings.HasPrefix(s, "162.159.198.2:") {
			t.Fatal(s)
		}
	}
	raw := `{"version":1,"proto":"masque","working":[{"endpoint":"162.159.198.2:443","tun_ping_ms":37.1,"loss_pct":0,"torn":false}]}`
	if !yes(parseScoutJSON(raw, "masque", a[0])["durable"]) || yes(parseScoutJSON(raw, "wg", a[0])["durable"]) || yes(parseScoutJSON(raw, "masque", a[1])["durable"]) || yes(parseScoutJSON(strings.Replace(raw, "false", "true", 1), "masque", a[0])["durable"]) {
		t.Fatal("protocol, target and tunnel must match")
	}
}
func TestWarpSelectionEvidence(t *testing.T) {
	base := M{"durable": true, "endpoint": "162.159.198.1:443", "probe_profile": scoutProbeProfile, "rtt_ms": 38., "loss_pct": 0., "tested_at": now()}
	applyScoutTrueLatency(base, M{"ok": true, "time": now(), "probe_successes": 3, "probe_count": 3, "latency": 32, "latency_reuse_mask": 6, "latency_probe_samples": []int{32, 67, 58}})
	if !warpEligible(base) || num(base["true_latency_ms"]) != 62.5 || num(base["first_ms"]) != 32 || num(base["jitter_ms"]) != 9 || num(base["p95_ms"]) != 67 {
		t.Fatal(base)
	}
	one := clone(base)
	applyScoutTrueLatency(one, M{"ok": true, "time": now(), "probe_count": 1, "probe_successes": 1, "latency_reuse_mask": 6, "latency_probe_samples": []int{10}})
	if warpEligible(one) {
		t.Fatal("single successful sample accepted")
	}
	measured := clone(base)
	applyScoutBandwidth(measured, M{"ok": true, "time": now(), "speed": 512.})
	if warpScore(base, "balanced", true) >= warpScore(measured, "balanced", true) {
		t.Fatal("unmeasured speed beats measured speed")
	}
	slow := clone(base)
	applyScoutTrueLatency(slow, M{"ok": true, "time": now(), "probe_successes": 3, "probe_count": 3, "latency": 132, "latency_reuse_mask": 6, "latency_probe_samples": []any{132., 167., 158.}})
	if scoutQuality(base) <= scoutQuality(slow) {
		t.Fatal("flat latency range")
	}
	partial := clone(base)
	applyScoutTrueLatency(partial, M{"ok": true, "time": now(), "probe_successes": 1, "probe_count": 3, "latency": 12, "latency_reuse_mask": 6, "latency_probe_samples": []any{12., -1., -1.}})
	if warpEligible(partial) || scoutQuality(partial) >= scoutQuality(base) {
		t.Fatal("partial beats reliable", partial)
	}
	if warpImprovement(90, 95, 10) || !warpImprovement(50, 55, 10) {
		t.Fatal("threshold is relative")
	}
	stale := clone(base)
	stale["true_latency_attempt_at"] = now() - 1801
	if warpEligible(stale) {
		t.Fatal("stale")
	}
	a, _ := fixture(t)
	a.readonly = false
	if err := a.saveWarpQuality("masque", []M{base}); err != nil {
		t.Fatal(err)
	}
	history, err := a.warpHistory("masque", str(base["endpoint"]))
	if err != nil || len(arr(history["rows"])) != 1 || num(obj(arr(history["rows"])[0])["latency"]) != 62.5 {
		t.Fatal(err, history)
	}
	if err := a.saveWarpQuality("masque", []M{{"endpoint": base["endpoint"], "true_latency_attempt_ok": false}}); err != nil {
		t.Fatal(err)
	}
	a.rankWarp("masque", []any{base}, M{})
	if num(base["history_success"]) != 100 || yes(base["recommended"]) || num(base["verified_rounds"]) != 1 {
		t.Fatal(base)
	}
	if !a.reserveWarpSpeed(5, M{"daily_mib": 5}) || a.reserveWarpSpeed(1, M{"daily_mib": 5}) {
		t.Fatal("budget not enforced")
	}
}

func TestWarpChangeCancelsConfirmation(t *testing.T) {
	a, _ := fixture(t)
	a.components["warp"] = true
	streak := filepath.Join(a.base, "private", "warp-auto.json")
	for _, cancelled := range []bool{false, true} {
		if err := writeJSON(streak, M{"streak": 1, "last_switch": 123}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		if cancelled {
			cancel()
		}
		if err := a.chooseWarp(ctx, &Job{Source: "automatic"}, "masque", M{"auto": true}); err != nil {
			t.Fatal(err)
		}
		cancel()
		s := M{}
		if readJSON(streak, &s) != nil || num(s["streak"]) != 0 || num(s["last_switch"]) != 123 {
			t.Fatal("confirmation not cleared", s)
		}
	}
}
