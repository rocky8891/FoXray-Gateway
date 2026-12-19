package gateway

import (
	"context"
	"database/sql"
	"errors"
)

// Store two bounded aggregates per HTTP window. First means attempt zero,
// even on failure. Subsequent attempts need explicit transport evidence.
func storeLatencyPhases(tx *sql.Tx, node string, t float64, row M) error {
	mask := int(num(row["latency_reuse_mask"]))
	var samples []int
	switch v := row["latency_probe_samples"].(type) {
	case []int:
		samples = v
	case []any:
		for _, x := range v {
			samples = append(samples, int(num(x)))
		}
	}
	for phase := 0; phase < 2; phase++ {
		n, ok, total := 0, 0, 0
		var low, high, latest sql.NullInt64
		for i, ms := range samples {
			if phase == 0 && i != 0 || phase == 1 && (i == 0 || mask&(1<<i) == 0) {
				continue
			}
			n++
			latest = sql.NullInt64{Int64: int64(ms), Valid: true}
			if ms < 0 {
				continue
			}
			ok++
			total += ms
			if !low.Valid || latest.Int64 < low.Int64 {
				low = latest
			}
			if !high.Valid || latest.Int64 > high.Int64 {
				high = latest
			}
		}
		_, err := tx.Exec(`INSERT INTO latency_phases VALUES(?,?,?,1,?,?,?,?,?,?)
   ON CONFLICT(node,t,phase) DO UPDATE SET rounds=rounds+1,attempts=attempts+excluded.attempts,
   successes=successes+excluded.successes,total=total+excluded.total,
   low=COALESCE(MIN(low,excluded.low),low,excluded.low),
   high=COALESCE(MAX(high,excluded.high),high,excluded.high),latest=excluded.latest`,
			node, t, phase, n, ok, total, low, high, latest)
		if err != nil {
			return err
		}
	}
	return nil
}

// Use the original query's snapshot, bounds and bucket width. No attempt
// ordering can be inferred from legacy totals, so leave those points alone.
func queryLatencyPhases(ctx context.Context, tx *sql.Tx, node string, start, end float64, width int64) (map[int64][2]M, error) {
	rows, err := tx.QueryContext(ctx, `WITH grouped AS (
 SELECT CAST(t/? AS INTEGER) bucket,phase,SUM(rounds) rounds,SUM(attempts) attempts,SUM(successes) successes,
 SUM(total) total,MIN(low) low,MAX(high) high,MAX(t) latest
 FROM latency_phases WHERE node=? AND t>=? AND t<=? GROUP BY 1,2)
 SELECT g.bucket,g.phase,g.rounds,g.attempts,g.successes,g.total,g.low,g.high,s.last
 FROM grouped g LEFT JOIN latency_stats s ON g.phase=0 AND s.kind='samples' AND s.node=? AND s.t=g.latest`, width, node, start, end, node)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][2]M{}
	for rows.Next() {
		var bucket, phase, rounds, attempts, successes int64
		var total float64
		var low, high sql.NullFloat64
		var last sql.NullFloat64
		if err := rows.Scan(&bucket, &phase, &rounds, &attempts, &successes, &total, &low, &high, &last); err != nil {
			return nil, err
		}
		if phase < 0 || phase > 1 || len(out) > historyPointLimit {
			return nil, errors.New("invalid latency phase history")
		}
		item := M{"rounds": rounds, "attempts": attempts, "successes": successes}
		if last.Valid {
			item["last_probe_at"] = last.Float64
		}
		if successes > 0 && low.Valid && high.Valid {
			item["latency"] = total / float64(successes)
			item["min_ms"], item["max_ms"] = low.Float64, high.Float64
		}
		pair := out[bucket]
		pair[phase] = item
		out[bucket] = pair
	}
	return out, rows.Err()
}
