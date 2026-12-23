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
	times := []float64{}
	var last, jitter float64
	samples := arr(measured["latency_probe_samples"])
	if local, ok := measured["latency_probe_samples"].([]int); ok {
		for _, v := range local {
			samples = append(samples, v)
		}
	}
	for _, v := range samples {
		n := num(v)
		if n <= 0 {
			continue
		}
		if last > 0 {
			jitter += math.Abs(last - n)
		}
		last = n
		times = append(times, n)
	}
	r["https_samples"] = len(times)
	for _, k := range []string{"median_ms", "p95_ms", "jitter_ms", "true_latency_success_pct"} {
		delete(r, k)
	}
	if len(times) == 0 {
		return
	}
	sort.Float64s(times)
	r["median_ms"] = (times[len(times)/2] + times[(len(times)-1)/2]) / 2
	r["p95_ms"] = times[int(math.Ceil(float64(len(times))*.95))-1]
	if len(times) > 1 {
		r["jitter_ms"] = jitter / float64(len(times)-1)
	}
}

func warpScore(r M, mode string, speed bool) float64 {
	if officialWarpCoolingDown(r) {
		return -2
	}
	if !yes(r["durable"]) || str(r["probe_profile"]) != scoutProbeProfile || r["rtt_ms"] == nil || r["loss_pct"] == nil || yes(r["discovery_unconfirmed"]) {
		return -1
	}
	weights := [7]float64{25, 20, 15, 10, 10, 10, 10}
	switch mode {
	case "stable":
		weights = [7]float64{30, 5, 10, 15, 15, 10, 15}
	case "speed":
		weights = [7]float64{20, 40, 10, 5, 5, 10, 10}
	}
	sum, total := 0., 0.
	add := func(i int, v float64) { sum += weights[i] * math.Max(0, math.Min(1, v)); total += weights[i] }
	latency := num(r["rtt_ms"])
	if yes(r["true_latency_attempt_ok"]) {
		latency = num(first(r["median_ms"], first(r["true_latency_ms"], latency)))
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
	if num(r["history_count"]) >= 3 {
		add(6, num(r["history_success"])/100)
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
	if warpOfficialPenalty(r) > 0 {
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
	return scoutQuality(r) >= 0 && fullWarpHTTPS(r) && num(r["loss_pct"]) <= 20 && r["latency_attempt_ok"] != false && r["loss_attempt_ok"] != false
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
		if _, e = tx.ExecContext(ctx, `INSERT OR REPLACE INTO warp_quality VALUES (?,?,?,?,?,?,?,?,?)`, warpQualityKey(proto), str(r["endpoint"]), stamp, fullWarpHTTPS(r), r["median_ms"], r["p95_ms"], r["jitter_ms"], r["loss_pct"], speed); e != nil {
			return e
		}
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM warp_quality WHERE t < ? OR t < coalesce((SELECT t FROM warp_quality ORDER BY t DESC LIMIT 1 OFFSET 49999),0)`, stamp-30*86400); e != nil {
		return e
	}
	return tx.Commit()
}
func (a *App) rankWarp(proto string, rows []any, policy M) {
	if len(rows) == 0 {
		return
	}
	mode := warpMode(policy)
	useSpeed := false
	for _, item := range rows {
		if r := obj(item); warpFreshSpeed(r) && warpEligible(r) {
			useSpeed = true
			break
		}
	}
	ctx, cancel := context.WithTimeout(a.ctx, 1200*time.Millisecond)
	defer cancel()
	at := time.Now().Unix()
	for _, item := range rows {
		r := obj(item)
		delete(r, "history_count")
		delete(r, "history_success")
		if a.histdb != nil {
			var count int
			var pct float64
			if err := a.historyReader().QueryRowContext(ctx, "SELECT count(*),coalesce(round(avg(ok)*100,1),0) FROM warp_quality WHERE protocol=? AND endpoint=? AND t BETWEEN ? AND ?", warpQualityKey(proto), str(r["endpoint"]), at-30*86400, at).Scan(&count, &pct); err == nil && count > 0 {
				r["history_count"] = count
				r["history_success"] = pct
			}
		}
		r["quality_score"] = warpScore(r, mode, useSpeed)
		r["eligible"] = warpEligible(r) && (mode != "speed" || warpFreshSpeed(r))
		r["recommended"] = false
	}
	sort.SliceStable(rows, func(i, j int) bool {
		l, r := obj(rows[i]), obj(rows[j])
		if yes(l["eligible"]) != yes(r["eligible"]) {
			return yes(l["eligible"])
		}
		return num(l["quality_score"]) > num(r["quality_score"])
	})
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
 FROM warp_quality WHERE protocol IN (?,?) AND endpoint=? AND t BETWEEN ? AND ?
 GROUP BY h,protocol ORDER BY h,protocol`, proto, warpQualityKey(proto), target, at-30*86400, at)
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
		r := M{"time": t, "count": n, "success": pct, "legacy": key == proto}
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
