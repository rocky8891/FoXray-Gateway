package gateway

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const qualitySchema = `CREATE TABLE IF NOT EXISTS warp_quality (
 protocol TEXT NOT NULL, endpoint TEXT NOT NULL, t INTEGER NOT NULL,
 ok INTEGER NOT NULL, latency REAL, tail REAL, jitter REAL, loss REAL, speed REAL,
 PRIMARY KEY(protocol,endpoint,t)) WITHOUT ROWID;
 CREATE INDEX IF NOT EXISTS warp_quality_time ON warp_quality(t)`

// Keep the nine-column schema writable by older binaries on rollback. Bare
// protocol keys belong to the old path and must never score a direct probe.
func warpQualityKey(proto string) string { return proto + "@" + scoutProbeProfile }

func warpLatencyStats(r M, measured M) {
	for _, k := range []string{"first_ms", "reuse_samples", "median_ms", "p95_ms", "jitter_ms", "true_latency_success_pct"} {
		delete(r, k)
	}
	samples := arr(measured["latency_probe_samples"])
	if local, ok := measured["latency_probe_samples"].([]int); ok {
		samples = make([]any, len(local))
		for i, v := range local {
			samples[i] = v
		}
	}
	// Only a reused socket seen by httptrace qualifies as a warm request.
	mask := int(num(measured["latency_reuse_mask"]))
	times := []float64{}
	successes := 0
	for i, v := range samples {
		n := num(v)
		if n <= 0 {
			continue
		}
		successes++
		if i == 0 {
			r["first_ms"] = n
		} else if mask&(1<<i) != 0 {
			times = append(times, n)
		}
	}
	r["https_samples"], r["reuse_samples"] = successes, len(times)
	if len(times) == 0 {
		return
	}
	if len(times) == 2 {
		r["jitter_ms"] = math.Abs(times[1] - times[0])
	}
	sort.Float64s(times)
	r["median_ms"] = (times[len(times)/2] + times[(len(times)-1)/2]) / 2
	r["p95_ms"] = times[int(math.Ceil(float64(len(times))*.95))-1]
}

func warpScore(r M, mode string, speed bool) float64 {
	if officialWarpCoolingDown(r) {
		return -2
	}
	if !yes(r["durable"]) || str(r["probe_profile"]) != scoutProbeProfile || r["rtt_ms"] == nil || r["loss_pct"] == nil || yes(r["discovery_unconfirmed"]) {
		return -1
	}
	// Request success, throughput, reuse latency, tail, jitter, loss, independent and official history.
	weights := [8]float64{22, 3, 18, 10, 10, 10, 12, 15}
	switch mode {
	case "stable":
		weights = [8]float64{22, 0, 12, 12, 12, 10, 14, 18}
	case "speed":
		weights = [8]float64{20, 12, 15, 8, 8, 10, 12, 15}
	}
	sum, total := 0., 0.
	add := func(i int, v float64) { sum += weights[i] * math.Max(0, math.Min(1, v)); total += weights[i] }
	latency := num(r["rtt_ms"])
	if yes(r["true_latency_attempt_ok"]) {
		latency = num(r["median_ms"])
		if latency <= 0 {
			latency = math.Inf(1)
		}
		add(0, num(r["true_latency_success_pct"])/100)
		if r["p95_ms"] != nil {
			add(3, 180/(180+num(r["p95_ms"])))
		}
		if r["jitter_ms"] != nil {
			add(4, 30/(30+num(r["jitter_ms"])))
		}
	} else if r["true_latency_attempt_ok"] != nil {
		add(0, 0)
	}
	if speed {
		// Keep a common denominator when some peers have bandwidth evidence.
		// No measurement earns no speed points, not a higher normalized score.
		v := 0.
		if warpFreshSpeed(r) {
			v = num(r["speed_kib_s"])
		}
		add(1, v/(v+2048))
	}
	add(2, 100/(100+latency))
	add(5, 1-num(r["loss_pct"])/100)
	// Two neutral prior observations prevent one success from implying certainty.
	for i, k := range []string{"history", "official"} {
		n := num(r[k+"_count"])
		add(6+i, (1+n*num(r[k+"_success"])/100)/(n+2))
	}
	score := sum / total * 100
	// Failed official connections remain below equivalent independent candidates
	// after the hard cooldown. A successful official retry clears the penalty.
	score = max(0., score-warpOfficialPenalty(r))
	return math.Round(score*10) / 10
}
func warpFreshSpeed(r M) bool {
	age := now() - num(r["speed_at"])
	return yes(r["speed_attempt_ok"]) && num(r["speed_kib_s"]) > 0 && age >= -1 && age < 21600
}
func fullWarpHTTPS(r M) bool {
	return yes(r["true_latency_attempt_ok"]) && num(r["https_samples"]) >= 3 && num(r["true_latency_success_pct"]) >= 99.99
}
func warpEligible(r M) bool {
	if yes(r["independent_only"]) || warpOfficialPenalty(r) > 0 {
		return false
	}
	t := now()
	for _, k := range []string{"tested_at", "true_latency_attempt_at", "rtt_at", "loss_at"} {
		if k == "rtt_at" || k == "loss_at" {
			if r[k] == nil {
				continue
			}
		}
		if age := t - num(r[k]); age < -1 || age >= 1800 {
			return false
		}
	}
	return scoutQuality(r) >= 0 && fullWarpHTTPS(r) && num(r["reuse_samples"]) == 2 && num(r["loss_pct"]) <= 20 && r["latency_attempt_ok"] != false && r["loss_attempt_ok"] != false
}
func warpImprovement(base, candidate, threshold float64) bool {
	return base > 0 && candidate > base && (candidate-base)*100 >= threshold*base
}
func warpMode(p M) string {
	switch str(p["quality_mode"]) {
	case "stable", "speed":
		return str(p["quality_mode"])
	}
	return "balanced"
}
func (a *App) saveWarpQuality(proto string, rows []M) error {
	if a.histdb == nil || a.readonly || len(rows) == 0 {
		return nil
	}
	// Entirely failed rounds are inconclusive; don't punish every route for a WAN outage.
	anyOK := false
	for _, r := range rows {
		anyOK = anyOK || fullWarpHTTPS(r)
	}
	if !anyOK {
		return nil
	}
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Second)
	defer cancel()
	tx, e := a.histdb.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	stamp := time.Now().Unix()
	for _, r := range rows {
		var speed any
		if warpFreshSpeed(r) && num(r["speed_at"]) >= num(r["tested_at"])-1 {
			speed = r["speed_kib_s"]
		}
		sample := int64(num(r["true_latency_attempt_at"]))
		if sample <= 0 || sample > stamp {
			sample = stamp
		}
		if _, e = tx.ExecContext(ctx, `INSERT OR REPLACE INTO warp_quality VALUES (?,?,?,?,?,?,?,?,?)`, warpQualityKey(proto), str(r["endpoint"]), sample, fullWarpHTTPS(r), r["median_ms"], r["p95_ms"], r["jitter_ms"], r["loss_pct"], speed); e != nil {
			return e
		}
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM warp_quality WHERE t < ? OR t < coalesce((SELECT t FROM warp_quality ORDER BY t DESC LIMIT 1 OFFSET 49999),0)`, stamp-30*86400); e != nil {
		return e
	}
	return tx.Commit()
}

const warpRequiredRounds = 3
const warpRoundGap = 300

// Newest first: the most recent pass must participate. Ignore quick repeats,
// but never step over a failed or incomplete observation to reach an older pass.
func (a *App) warpRoundEvidence(ctx context.Context, proto string, r M, at int64) {
	for _, k := range []string{"history_count", "history_success", "verified_rounds", "next_round_at", "history_error", "rounds_stale"} {
		delete(r, k)
	}
	if a.histdb == nil {
		r["history_error"] = true
		return
	}
	// Return one row per candidate even with a full 30-day history. Find the
	// latest failure and use indexed seeks for the two preceding spaced passes.
	var total, rounds int
	var pct float64
	var newest int64
	err := a.historyReader().QueryRowContext(ctx, `
	WITH summary AS (
	 SELECT count(*) n,coalesce(round(100*avg(ok),1),0) pct,coalesce(max(t),0) latest,
	 coalesce(max(CASE WHEN ok<>1 OR loss IS NULL OR loss NOT BETWEEN 0 AND 20
	     OR latency IS NULL OR jitter IS NULL THEN t END),?3-1) failed
	 FROM warp_quality WHERE protocol=?1 AND endpoint=?2 AND t BETWEEN ?3 AND ?4
	), previous AS (
	 SELECT *, (SELECT max(t) FROM warp_quality WHERE protocol=?1 AND endpoint=?2
	      AND t>failed AND t<=latest-?5) prior FROM summary
	)
	SELECT n,pct,latest, CASE WHEN latest<=failed THEN 0 WHEN prior IS NULL THEN 1
	  WHEN EXISTS(SELECT 1 FROM warp_quality WHERE protocol=?1 AND endpoint=?2
	      AND t>failed AND t<=prior-?5) THEN 3 ELSE 2 END FROM previous`,
		warpQualityKey(proto), str(r["endpoint"]), at-officialWindow, at, warpRoundGap).Scan(&total, &pct, &newest, &rounds)
	if err != nil {
		r["history_error"] = true
		return
	}
	if total > 0 {
		r["history_count"], r["history_success"] = total, pct
	} else {
		rounds = 0
	}
	r["verified_rounds"] = rounds
	if rounds > 0 && rounds < warpRequiredRounds {
		r["next_round_at"] = newest + warpRoundGap
	}
	if rounds == warpRequiredRounds && at-newest >= 1800 {
		r["rounds_stale"] = true
	}
}

func (a *App) rankWarp(proto string, rows []any, policy M) {
	if len(rows) == 0 {
		return
	}
	mode := warpMode(policy)
	ctx, cancel := context.WithTimeout(a.ctx, 1200*time.Millisecond)
	defer cancel()
	at := time.Now().Unix()
	useSpeed := false
	for _, item := range rows {
		r := obj(item)
		a.warpRoundEvidence(ctx, proto, r, at)
		r["eligible"] = warpEligible(r) && !yes(r["rounds_stale"]) && num(r["verified_rounds"]) >= warpRequiredRounds && (mode != "speed" || warpFreshSpeed(r))
		useSpeed = useSpeed || yes(r["eligible"]) && warpFreshSpeed(r)
	}
	for _, item := range rows {
		r := obj(item)
		r["quality_score"] = warpScore(r, mode, useSpeed)
		r["recommended"] = false
	}
	sort.SliceStable(rows, func(i, j int) bool {
		l, r := obj(rows[i]), obj(rows[j])
		if yes(l["eligible"]) != yes(r["eligible"]) {
			return yes(l["eligible"])
		}
		return num(l["quality_score"]) > num(r["quality_score"])
	})
	orderWarpChoices(rows, policy)
	if r := obj(rows[0]); yes(r["eligible"]) {
		r["recommended"] = true
	}
}

func (a *App) warpHistory(proto, target string) (M, error) {
	if _, ok := scoutProtocols[proto]; !ok || !endpointValid(target) {
		return nil, errors.New("端点或协议无效")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Second)
	defer cancel()
	at := time.Now().Unix()
	rows, err := a.historyReader().QueryContext(ctx, `SELECT (t/3600)*3600 h,protocol,count(*),round(100*avg(ok),1),round(avg(latency),1),round(max(tail),1),round(avg(jitter),1),round(avg(speed),1)
 FROM warp_quality WHERE protocol IN (?,?,?) AND endpoint=? AND t BETWEEN ? AND ?
 GROUP BY h,protocol ORDER BY h,protocol`, proto, proto+"@official-sni-direct-v2", warpQualityKey(proto), target, at-30*86400, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []any{}
	for rows.Next() {
		var t, n int64
		var key string
		var pct float64
		var latency, tail, jitter, speed sql.NullFloat64
		if err = rows.Scan(&t, &key, &n, &pct, &latency, &tail, &jitter, &speed); err != nil {
			return nil, err
		}
		r := M{"time": t, "count": n, "success": pct, "legacy": key != warpQualityKey(proto), "profile": key}
		for k, v := range map[string]sql.NullFloat64{"latency": latency, "tail": tail, "jitter": jitter, "speed": speed} {
			if v.Valid {
				r[k] = v.Float64
			}
		}
		out = append(out, r)
	}
	return M{"rows": out}, rows.Err()
}

func (a *App) reserveWarpSpeed(mib int, policy M) bool {
	a.scoutBudgetMu.Lock()
	defer a.scoutBudgetMu.Unlock()
	path := filepath.Join(a.base, "private", "warp-speed-budget.json")
	d := M{}
	if err := readJSON(path, &d); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false
	}
	day := time.Now().UTC().Add(8 * time.Hour).Format("2006-01-02")
	if d["day"] != day {
		d = M{"day": day}
	}
	limit := int(num(first(policy["daily_mib"], 120)))
	if int(num(d["reserved"]))+mib > limit {
		return false
	}
	d["reserved"] = int(num(d["reserved"])) + mib
	return writeJSON(path, d) == nil
}
