package gateway

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func roundSample(addr string) M {
	r := M{"endpoint": addr, "probe_profile": scoutProbeProfile, "tested_at": now(), "durable": true, "rtt_ms": 30, "loss_pct": 0}
	applyScoutTrueLatency(r, M{"ok": true, "probe_count": 3, "probe_successes": 3, "latency_probe_samples": []int{750, 155, 160}, "latency_reuse_mask": 6})
	return r
}

func TestWarpRoundChoiceAndBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const choice = "162.159.198.2:4500"
		a := roundFixture(t, "162.159.198.1:443", "162.159.198.1:500", "162.159.198.2:443", choice)
		start := time.Now()
		if plan := warpRoundPlan(a.warpScoutView(), "masque", "", now(), nil); len(plan) != 3 {
			t.Fatal(plan)
		}
		seedWarpRounds(t, a, M{"endpoint": choice}, []int{310})
		calls := 0
		err := a.completeWarpRounds(a.ctx, &Job{Started: now()}, "masque", choice, func(ctx context.Context, j *Job, targets []warpScanTarget, metrics []string) error {
			calls++
			if len(targets) != 1 || targets[0].endpoint != choice || time.Since(start) < 5*time.Minute {
				t.Fatal(targets, time.Since(start))
			}
			persistRound(t, a, []M{roundSample(choice)})
			return nil
		})
		if calls != 1 || err != nil {
			t.Fatal(calls, err)
		}
	})
}

func TestWarpSmartDiscoveryUsesServerMonitorSwitch(t *testing.T) {
	for _, tc := range []struct{ smart, enabled, rounds bool }{
		{true, true, true}, {true, false, false}, {false, true, false},
	} {
		synctest.Test(t, func(t *testing.T) {
			a := roundFixture(t, "162.159.198.1:443")
			a.monitorMu.Lock()
			obj(a.monitoringItems["warp"])["latency"] = tc.enabled
			a.updateWarpMonitorContextLocked()
			a.monitorMu.Unlock()
			// Same request as a page opened before server-side scheduling.
			req := M{"operation": "discover", "protocol": "masque", "smart": tc.smart, "deep": true, "candidate_source": "builtin"}
			result, err := a.warpAction("/api/warp/scout", req)
			if err != nil || yes(result["round_task"]) != tc.rounds {
				t.Fatal(tc, result, err)
			}
			synctest.Wait()
		})
	}
}

func TestWarpRoundCancelAndMonitorOff(t *testing.T) {
	for _, off := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			const addr = "162.159.198.1:443"
			a := roundFixture(t, addr)
			req := M{"operation": "complete-rounds", "endpoint": addr, "protocol": "masque"}
			job, err := a.warpAction("/api/warp/scout", req)
			if err != nil || job["id"] == nil {
				t.Fatal(job, err)
			}
			synctest.Wait()
			view := a.warpScoutView()
			status := obj(view["round_task"])
			row := obj(arr(obj(view["collections"])["masque"])[0])
			if num(row["scheduled_round_at"]) != now()+warpRoundGap {
				t.Fatal("missing planned time", row)
			}
			if status["id"] != job["id"] || !strings.Contains(str(status["message"]), "1/3") {
				t.Fatal(status)
			}
			if _, err = a.warpAction("/api/warp/scout", req); err == nil {
				t.Fatal("duplicate accepted")
			}
			if !a.scoutOperate.TryLock() {
				t.Fatal("probe lock held during wait")
			}
			a.scoutOperate.Unlock()
			if off {
				a.monitorMu.Lock()
				obj(a.monitoringItems["warp"])["latency"] = false
				a.updateWarpMonitorContextLocked()
				a.monitorMu.Unlock()
			} else {
				a.jobs.mu.Lock()
				a.jobs.items[0].cancel()
				a.jobs.mu.Unlock()
			}
			synctest.Wait()
			view = a.warpScoutView()
			if obj(arr(obj(view["collections"])["masque"])[0])["scheduled_round_at"] != nil ||
				view["round_task"] != nil || len(a.jobs.gate) != 0 || !a.warpEvaluation.TryLock() {
				t.Fatal("task not released")
			}
			a.warpEvaluation.Unlock()
			if off {
				if _, err = a.warpAction("/api/warp/scout", req); err == nil {
					t.Fatal("monitor is off")
				}
			}
		})
	}
}
func roundFixture(t *testing.T, addrs ...string) *App {
	t.Helper()
	a, _ := fixture(t)
	a.readonly = false
	a.components["warp"] = true
	a.warpAt = time.Now()
	a.warpCache = M{"connected": true, "protocol": "MASQUE"}
	rows := []M{}
	for _, addr := range addrs {
		rows = append(rows, roundSample(addr))
	}
	persistRound(t, a, rows)
	return a
}
func persistRound(t *testing.T, a *App, rows []M) {
	t.Helper()
	if err := a.saveWarpQuality("masque", rows); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(a.base, "warp-scout-results.json"), M{"collections": M{"masque": rows}}); err != nil {
		t.Fatal(err)
	}
}

func TestWarpRoundCompletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const first = "162.159.198.1:443"
		const second = "162.159.198.2:443"
		a := roundFixture(t, first, second)
		start := time.Now()
		calls := 0
		probe := func(ctx context.Context, j *Job, targets []warpScanTarget, metrics []string) error {
			calls++
			if time.Since(start) < time.Duration(calls)*5*time.Minute || calls > 2 || !slices.Equal(metrics, []string{"latency", "loss", "true_latency"}) {
				t.Fatal(time.Since(start), calls, metrics)
			}
			if len(targets) != 3-calls || targets[0].endpoint != first {
				t.Fatalf("unexpected targets: %v", targets)
			}
			rejected := roundSample(second)
			rejected["loss_pct"] = 50
			persistRound(t, a, []M{roundSample(first), rejected})
			return nil
		}
		err := a.completeWarpRounds(a.ctx, &Job{Started: now()}, "masque", "", probe)
		if calls != 2 || err == nil || !strings.Contains(err.Error(), "1/2") {
			t.Fatal(calls, err)
		}
		rows := arr(obj(a.warpScoutView()["collections"])["masque"])
		if len(rows) != 2 || !yes(obj(rows[0])["recommended"]) || yes(obj(rows[1])["eligible"]) {
			t.Fatal(rows)
		}
	})
}
