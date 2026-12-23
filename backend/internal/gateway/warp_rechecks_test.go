package gateway

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestWarpPoolRecoversAfterListReplacementAndRespectsScope(t *testing.T) {
	a, _ := fixture(t)
	t0 := time.Now().Unix()
	const good = "162.159.198.87:443"
	for _, row := range [][]any{
		{"masque-h2", good, t0 - 60, 1, 0},
		{"masque", good, t0 - 1, 0, nil},
		{"masque-h2", "162.159.198.14:443", t0 - 30*86400 - 1, 1, 0},
		{"masque-h2", "162.159.198.45:443", t0 - 20, 1, 55},
		{"masque-h2", "162.159.198.33:443", t0 + 20, 1, 0},
		{"masque-h2", "162.159.199.42:443", t0 - 15, 1, 0},
		{"masque-h2", "162.159.198.1:8443", t0 - 12, 1, 0},
	} {
		if _, err := a.histdb.Exec("INSERT INTO warp_quality(protocol,endpoint,t,ok,loss) VALUES(?,?,?,?,?)", row...); err != nil {
			t.Fatal(err)
		}
	}
	pool, err := a.warpRechecks(context.Background(), "masque-h2", t0)
	if err != nil {
		t.Fatal(err)
	}
	opts, err := parseWarpDiscoveryOptions(M{"candidate_source": "builtin", "candidate_ranges": "162.159.198.0/24"}, "masque-h2", 443)
	if err != nil {
		t.Fatal(err)
	}
	first, rest, skipped := pool.plan(opts, "masque-h2", 443, []string{"162.159.198.1:443"}, "", nil, nil, t0)
	if !slices.Equal(first, []string{good}) || !slices.Equal(rest, []string{"162.159.198.1:443"}) || skipped != 0 {
		t.Fatal(first, rest, skipped)
	}
}

func TestWarpPoolBackoffAndControl(t *testing.T) {
	a, _ := fixture(t)
	at := time.Now().Unix()
	const bad = "162.159.198.1:500"
	const pinned = "162.159.198.2:500"
	const blocked = "162.159.198.1:443"
	const other = "162.159.198.2:443"
	for _, row := range [][]any{
		{bad, at - 7300, 1}, {bad, at - 3700, 0}, {bad, at - 60, 0}, {pinned, at - 60, 0}, {other, at - 80, 0}, {other, at - 1, 1}, {"162.159.199.1:443", at - 12, 1},
	} {
		if _, err := a.histdb.Exec("INSERT INTO warp_quality(protocol,endpoint,t,ok,loss) VALUES(?,?,?,?,0)", warpQualityKey("masque"), row[0], row[1], row[2]); err != nil {
			t.Fatal(err)
		}
	}
	pool, err := a.warpRechecks(context.Background(), "masque", at)
	if err != nil {
		t.Fatal(err)
	}
	if !pool[bad].cooling(at+1800) || pool[bad].cooling(at+3540) || pool[other].cooling(at) {
		t.Fatal(pool)
	}
	opts := &warpDiscoveryOptions{smart: true, source: "builtin"}
	off := M{"masque:" + blocked: nextWarpOfficial(nil, false, float64(at-20))}
	first, rest, n := pool.plan(opts, "masque", 443, smartUDP(pinned), pinned, nil, off, at)
	if !slices.Equal(first, []string{other}) || n != 2 || len(rest) != 10 {
		t.Fatal(first, rest, n)
	}
	for _, addr := range []string{pinned, bad, blocked, other} {
		if slices.Contains(rest, addr) {
			t.Fatal("duplicate or excluded", addr)
		}
	}
	// Custom discovery remains explicitly operator-directed.
	opts.smart = false
	_, rest, n = pool.plan(opts, "masque", 500, []string{bad}, "", nil, nil, at)
	if !slices.Equal(rest, []string{bad}) || n != 0 {
		t.Fatal(rest, n)
	}
}

func TestScoutDirectProfileDoesNotInheritProxiedMeasurements(t *testing.T) {
	old := M{"endpoint": "162.159.198.1:443", "probe_profile": "official-sni-v1", "rtt_at": now(), "rtt_ms": 1., "loss_pct": 0., "true_latency_attempt_at": now(), "true_latency_attempt_ok": true, "https_samples": 3, "true_latency_success_pct": 100.}
	row := mergeScoutMetrics(old, M{"endpoint": old["endpoint"], "durable": true, "tested_at": now(), "probe_profile": scoutProbeProfile, "rtt_ms": 50.}, []string{"latency"})
	if warpEligible(row) || row["true_latency_attempt_ok"] != nil || num(row["rtt_ms"]) != 50 {
		t.Fatal(row)
	}
}

func TestWarpLegacyQualitySeparateFromDirectScores(t *testing.T) {
	a, _ := fixture(t)
	a.readonly = false
	const proto = "masque"
	const addr = "162.159.198.1:500"
	const control = "162.159.198.2:500"
	at := time.Now().Unix()
	if _, err := a.histdb.Exec("INSERT INTO warp_quality(protocol,endpoint,t,ok,loss) VALUES(?,?,?,1,0),(?,?,?,0,0)", proto, addr, at, proto, control, at); err != nil {
		t.Fatal(err)
	}
	row := M{"endpoint": addr, "probe_profile": scoutProbeProfile}
	good := M{"endpoint": control, "probe_profile": scoutProbeProfile, "true_latency_attempt_ok": true, "https_samples": 3, "true_latency_success_pct": 100., "loss_pct": 0.}
	if err := a.saveWarpQuality(proto, []M{row, good}); err != nil {
		t.Fatal(err)
	}
	a.rankWarp(proto, []any{row, good}, M{})
	if num(row["history_count"]) != 1 || num(row["history_success"]) != 0 || num(good["history_success"]) != 100 {
		t.Fatal("legacy scores affected ranking", row, good)
	}
	history, err := a.warpHistory(proto, addr)
	hours := arr(history["rows"])
	if err != nil || len(hours) != 2 || !yes(obj(hours[0])["legacy"]) || yes(obj(hours[1])["legacy"]) {
		t.Fatal("split history", history, err)
	}
	pool, err := a.warpRechecks(context.Background(), proto, time.Now().Unix())
	if err != nil || !pool[addr].cooling(at) || pool[control].cooling(at) || pool[control].lastGood == 0 {
		t.Fatal("legacy results affected cooldown", pool, err)
	}
}

func TestWarpPoolReservesThreeWithinBudget(t *testing.T) {
	opts, err := parseWarpDiscoveryOptions(M{"candidate_source": "builtin"}, "masque-h2", 443)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := opts.targets(context.Background(), 443, 0)
	if err != nil {
		t.Fatal(err)
	}
	pool := warpRechecks{
		"162.159.198.200:443": {lastGood: 10},
		"162.159.198.201:443": {lastGood: 20},
		"162.159.198.202:443": {lastGood: 30},
		"162.159.198.203:443": {lastGood: 40, legacy: true},
	}
	first, rest, _ := pool.plan(opts, "masque-h2", 443, targets, targets[0], nil, nil, 50)
	if !slices.Equal(first, []string{"162.159.198.202:443", "162.159.198.201:443", "162.159.198.200:443"}) || len(rest) != 60 || slices.Contains(rest, targets[0]) {
		t.Fatal(first, len(rest))
	}
}
