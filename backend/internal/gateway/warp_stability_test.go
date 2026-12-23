package gateway

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func seedWarpRounds(t *testing.T, a *App, r M, ages []int) {
	t.Helper()
	at := time.Now().Unix()
	for _, age := range ages {
		ok := age >= 0
		if !ok {
			age = -age
		}
		if _, err := a.histdb.Exec("INSERT OR REPLACE INTO warp_quality(protocol,endpoint,t,ok,loss,latency,jitter) VALUES(?,?,?,?,0,280,4)", warpQualityKey("masque"), r["endpoint"], at-int64(age), ok); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWarpPreflightRequiresThreeRealRequests(t *testing.T) {
	for _, tc := range []struct {
		count int
		err   error
		want  bool
	}{{2, nil, false}, {3, context.DeadlineExceeded, false}, {3, nil, true}} {
		r := M{"durable": true}
		samples := []int{2100, 280, 282}
		if tc.count == 2 {
			samples[1] = -1
		}
		applyScoutTrueLatency(r, M{"ok": true, "probe_count": 3, "probe_successes": tc.count, "latency_probe_samples": samples, "latency_reuse_mask": 6})
		if (verifyWarpPreflightHTTPS(r, tc.err) == nil) != tc.want {
			t.Fatal(tc, r)
		}
	}
}

func TestWarpFailureQueryKeepsChronologicalOrder(t *testing.T) {
	a, _ := fixture(t)
	a.runner = warpProbeTestRunner(func(ctx context.Context, args []string, in string) (string, error) {
		if !strings.HasSuffix(strings.Join(args, " "), " -n +160") {
			t.Fatal("journalctl --grep with -n reverses timeline", args)
		}
		return "PerformingHappyEyeballs(162.159.198.1:4443, [::]:0)\nPerformingConnectivityChecks\nTunnel trace failed\nBrokenPipe\nAllChecksTimedOut", nil
	})
	err := a.warpFailureReason(context.Background(), time.Now(), "162.159.198.1:4443", errors.New("timeout"))
	if !strings.Contains(err.Error(), "连通性检查失败，随后连接中断") {
		t.Fatal(err)
	}
}
func TestWarpSpacedRecommendation(t *testing.T) {
	for _, tc := range []struct {
		name string
		ages []int
		want int
	}{
		{"empty", nil, 0}, {"just failed", []int{765, 405, -1}, 0}, {"burst", []int{35, 20, 0}, 1}, {"spaced", []int{650, 330, 0}, 3}, {"failure", []int{1100, 700, -400, 320, 0}, 2}, {"partial", []int{630, 400, 0}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := fixture(t)
			r := M{"endpoint": "162.159.198.1:4443", "probe_profile": scoutProbeProfile, "durable": true, "rtt_ms": 36, "loss_pct": 0, "tested_at": now(), "verified_rounds": 3, "recommended": true}
			applyScoutTrueLatency(r, M{"ok": true, "probe_count": 3, "probe_successes": 3, "latency_probe_samples": []int{2141, 284, 286}, "latency_reuse_mask": 6})
			seedWarpRounds(t, a, r, tc.ages)
			a.rankWarp("masque", []any{r}, M{})
			if num(r["verified_rounds"]) != float64(tc.want) || yes(r["recommended"]) != (tc.want == 3) || num(r["median_ms"]) != 285 || num(r["jitter_ms"]) != 2 || num(r["p95_ms"]) != 286 {
				t.Fatal(r)
			}
			applyScoutTrueLatency(r, M{"ok": true, "probe_count": 3, "probe_successes": 3, "latency_probe_samples": []int{2200, 55, 420}, "latency_reuse_mask": 2})
			if warpEligible(r) || r["jitter_ms"] != nil || num(r["median_ms"]) != 55 {
				t.Fatal("reconnect counted as reuse", r)
			}
		})
	}
}
func TestWarpOfficialEvidenceAndWeight(t *testing.T) {
	ts := now()
	old := M{"checked_at": ts - officialWindow - 10, "connected": false, "failures": 12}
	record := nextWarpOfficial(nextWarpOfficial(old, false, ts-7200), true, ts)
	r := M{"probe_profile": scoutProbeProfile, "durable": true, "rtt_ms": 20, "loss_pct": 0}
	applyWarpOfficial(r, record, nil, ts)
	if num(r["official_count"]) != 2 || num(r["official_success"]) != 50 {
		t.Fatal(r)
	}
	fast := clone(r)
	applyScoutBandwidth(fast, M{"ok": true, "speed": 100000, "time": ts})
	for i := 0; i < 5; i++ {
		record = nextWarpOfficial(record, true, ts)
	}
	applyWarpOfficial(r, record, nil, ts)
	if warpScore(fast, "balanced", true) >= warpScore(r, "balanced", true) {
		t.Fatal("speed outweighed repeated official success")
	}
	applyWarpOfficial(r, record, nil, ts+officialWindow+1)
	if r["official_count"] != nil {
		t.Fatal("expired attempts survived")
	}
}
func TestWarpFailureStages(t *testing.T) {
	const target = "162.159.198.1:4443"
	const start = "Connecting(PerformingHappyEyeballs(" + target + ", [::]:0))\n"
	fallback := errors.New("unknown")
	for input, want := range map[string]string{
		start + "AllChecksTimedOut": "握手失败",
		start + "PerformingConnectivityChecks\nTunnel trace failed\nBrokenPipe\nAllChecksTimedOut": "连通性检查失败，随后连接中断",
		start + "BrokenPipe": "连接中断",
		"PerformingHappyEyeballs(162.159.198.1:44430, [::]:0)\nAllChecksTimedOut": "unknown",
		"Tunnel trace failed": "unknown",
	} {
		if err := classifyWarpFailure(input, target, fallback); !strings.Contains(err.Error(), want) {
			t.Fatal(err, want)
		}
	}
}
func TestWarpUDPPreflightMissingToolPreservesConnection(t *testing.T) {
	a, f := fixture(t)
	if err := a.preflightWarpCandidate(context.Background(), "masque", "162.159.198.1:4443"); err == nil || len(f.calls) != 0 {
		t.Fatal(err, f.calls)
	}
}
