package gateway

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestWarpIPOnlyMetricsAndReconnect(t *testing.T) {
	a, f := fixture(t)
	a.components["warp"] = true
	const stats = "warp-cli --accept-tos tunnel stats"
	f.responses = map[string]string{"warp-cli --accept-tos status": "Status update: Connected", stats: "Tunnel Protocol: MASQUE (HTTPS via UDP)\nEndpoints: 162.159.198.2, ::"}
	changed := false
	a.runner = warpProbeTestRunner(func(ctx context.Context, args []string, in string) (string, error) {
		if strings.Contains(strings.Join(args, " "), " ping ") {
			if changed {
				f.responses[stats] = "Tunnel Protocol: MASQUE (HTTPS via TCP)\nEndpoints: 162.159.198.2, ::"
			}
			return "5 packets transmitted, 5 received, 0% packet loss\nrtt min/avg/max/mdev = 10/12/14/1 ms", nil
		}
		return f.Run(ctx, args, in)
	})
	run := func() error { return a.testCurrentWarp(context.Background(), &Job{}, []string{"latency", "loss"}) }
	if err := run(); err != nil {
		t.Fatal(err)
	}
	s := a.scoutStatus()
	if !yes(s["tunnel_only"]) || num(obj(s["current_metrics"])["rtt_ms"]) != 12 || len(arr(obj(s["collections"])["masque"])) != 0 {
		t.Fatal("IP-only measurement lost or promoted to port")
	}
	changed = true
	if run() == nil {
		t.Fatal("protocol changed during measurement")
	}
	rows := M{}
	if err := readJSON(filepath.Join(a.base, "warp-endpoint-results.json"), &rows); err != nil || len(rows) != 1 || rows["tunnel:masque:162.159.198.2"] == nil || len(obj(a.scoutStatus()["current_metrics"])) != 0 {
		t.Fatal(err, rows)
	}
}

func TestWarpFailureHistoryAndManualGuard(t *testing.T) {
	a, f := fixture(t)
	ts := now()
	const addr = "162.159.198.150:443"
	old := M{"connected": false, "checked_at": ts - 1200}
	if warpCooldownUntil(old) <= ts {
		t.Fatal("legacy failure expired after 15 min")
	}
	records := M{"masque-h2:" + addr: old}
	for _, v := range []string{"162.159.198.11:443", "162.159.199.11:443"} {
		records["masque-h2:"+v] = nextWarpOfficial(nil, false, ts-3605)
	}
	if err := writeJSON(filepath.Join(a.base, "warp-official-results.json"), records); err != nil {
		t.Fatal(err)
	}
	check := func(target string) {
		err := a.activateWarp(context.Background(), &Job{}, "masque-h2", target)
		if err == nil || !strings.Contains(err.Error(), "原隧道未更改") || len(f.calls) != 0 {
			t.Fatal(err, f.calls)
		}
	}
	check(addr)
	check("162.159.198.9:443")
	if a.warpSwitchGuard("masque", addr) != nil || warpProtocolGuard(records, "masque-h2", ts+21601)["until"] != nil {
		t.Fatal("guard leaked across protocols or time")
	}
	j := &Job{}
	a.recordWarpOfficial(j, "masque-h2", addr, false)
	saved, _ := a.warpOfficialRecords()
	r := obj(saved["masque-h2:"+addr])
	if warpCooldownUntil(r)-num(r["checked_at"]) != 7200 {
		t.Fatal(r)
	}
	a.recordWarpOfficial(j, "masque-h2", addr, true)
	if err := a.warpSwitchGuard("masque-h2", addr); err != nil {
		t.Fatal(err)
	}
}

func TestWarpColdCandidateAndGuardReset(t *testing.T) {
	a, _ := fixture(t)
	ts := now()
	r := M{"endpoint": "162.159.198.2:443", "durable": true, "probe_profile": scoutProbeProfile, "tested_at": ts, "rtt_ms": 12., "loss_pct": 0.}
	applyScoutTrueLatency(r, M{"ok": true, "probe_count": 3, "probe_successes": 3, "latency_reuse_mask": 6, "latency_probe_samples": []int{15, 15, 15}})
	seedWarpRounds(t, a, r, []int{610, 305, 0})
	a.rankWarp("masque", []any{r}, M{})
	original := warpScore(r, "balanced", false)
	applyWarpOfficial(r, nextWarpOfficial(nil, false, ts-4000), nil, ts)
	a.rankWarp("masque", []any{r}, M{})
	if yes(r["official_blocked"]) || yes(r["recommended"]) || num(r["quality_score"]) >= original {
		t.Fatal("expired cooldown should allow only manual retry", r)
	}
	applyWarpOfficial(r, nextWarpOfficial(nil, true, ts), nil, ts)
	a.rankWarp("masque", []any{r}, M{})
	if !yes(r["recommended"]) || num(r["quality_score"]) <= original {
		t.Fatal("official recovery did not restore ranking", r)
	}
	records := M{"masque:a": nextWarpOfficial(nil, false, ts-70), "masque:b": nextWarpOfficial(nil, false, ts-60),
		"masque:c": nextWarpOfficial(nextWarpOfficial(nil, true, ts-50), false, ts-10)}
	if num(warpProtocolGuard(records, "masque", ts)["failed_endpoints"]) != 1 {
		t.Fatal("counted failures before the last official success")
	}
}
