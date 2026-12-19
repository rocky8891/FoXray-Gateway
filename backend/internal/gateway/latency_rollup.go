package gateway

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Keep the legacy representative rows and primary keys intact. Companion rows
// contain only counters, never request destinations or individual replies.
func installLatencyHistory(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS latency_phases(
 node TEXT NOT NULL,t REAL NOT NULL,phase INTEGER NOT NULL,rounds INTEGER NOT NULL,
 attempts INTEGER NOT NULL,successes INTEGER NOT NULL,total REAL NOT NULL,low REAL,high REAL,latest REAL,
 PRIMARY KEY(node,t,phase)) WITHOUT ROWID;
 CREATE TRIGGER IF NOT EXISTS latency_phases_delete AFTER DELETE ON samples
 BEGIN DELETE FROM latency_phases WHERE node=OLD.node AND t=OLD.t; END;
 CREATE TRIGGER IF NOT EXISTS latency_phases_update AFTER UPDATE ON samples
 BEGIN DELETE FROM latency_phases WHERE node=OLD.node AND t=OLD.t; END;
 CREATE TABLE IF NOT EXISTS latency_stats(
 kind TEXT,node TEXT,t REAL,last REAL,rounds INTEGER,failed INTEGER,attempts INTEGER,successes INTEGER,
 total REAL,weight INTEGER,low REAL,high REAL,unknown INTEGER,
 PRIMARY KEY(kind,node,t)) WITHOUT ROWID;
 CREATE TABLE IF NOT EXISTS latency_rollups(
 kind TEXT,node TEXT,t INTEGER,rounds INTEGER,failed INTEGER,attempts INTEGER,successes INTEGER,
 total REAL,weight INTEGER,low REAL,high REAL,unknown INTEGER,legacy INTEGER,
 PRIMARY KEY(kind,node,t)) WITHOUT ROWID;
 CREATE TABLE IF NOT EXISTS latency_coverage(kind TEXT,node TEXT,since INTEGER,PRIMARY KEY(kind,node)) WITHOUT ROWID;
 CREATE TABLE IF NOT EXISTS latency_dirty(kind TEXT,node TEXT,t INTEGER,PRIMARY KEY(kind,node,t)) WITHOUT ROWID;`); err != nil {
		return err
	}
	for _, table := range []string{"samples", "icmp_samples"} {
		for _, event := range []string{"INSERT", "UPDATE", "DELETE"} {
			var body string
			for _, r := range []string{"OLD", "NEW"} {
				if event == "INSERT" && r == "OLD" || event == "DELETE" && r == "NEW" {
					continue
				}
				body += fmt.Sprintf(`DELETE FROM latency_stats WHERE kind='%[1]s' AND node=%[2]s.node AND t=%[2]s.t;
    INSERT INTO latency_dirty SELECT '%[1]s',%[2]s.node,CAST(%[2]s.t/900 AS INTEGER)*900
    WHERE EXISTS(SELECT 1 FROM latency_coverage WHERE kind='%[1]s' AND node=%[2]s.node AND since<=%[2]s.t)
    ON CONFLICT DO NOTHING;`, table, r)
			}
			if _, err = tx.Exec("CREATE TRIGGER IF NOT EXISTS latency_change_" + table + "_" + event + " AFTER " + event + " ON " + table + " BEGIN " + body + " END"); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// The request count differs from the scheduled count on cancellation. ICMP
// supplies a per-round mean, so only its weighted mean and round extrema are
// available. Unmeasured attempts never become fabricated failed packets.
func storeLatencyStats(tx *sql.Tx, table, node string, t, stamp float64, row M) error {
	var low, high sql.NullFloat64
	var attempts, successes, weight, unknown int
	var total float64
	add := func(v float64, w int) {
		if v < 0 || w < 1 {
			return
		}
		if !low.Valid || v < low.Float64 {
			low = sql.NullFloat64{Float64: v, Valid: true}
		}
		if !high.Valid || v > high.Float64 {
			high = sql.NullFloat64{Float64: v, Valid: true}
		}
		total += v * float64(w)
		weight += w
	}
	if table == "icmp_samples" {
		attempts, successes = int(num(row["icmp_sent"])), int(num(row["icmp_received"]))
		if attempts == 0 {
			unknown = 1
		}
		if row["icmp_average_ms"] != nil {
			add(num(row["icmp_average_ms"]), successes)
		}
	} else {
		response := func(v float64) {
			attempts++
			if v >= 0 {
				successes++
				add(v, 1)
			}
		}
		switch values := row["latency_probe_samples"].(type) {
		case []int:
			for _, v := range values {
				response(float64(v))
			}
		case []any:
			for _, v := range values {
				response(num(v))
			}
		}
		if attempts == 0 {
			attempts = int(num(first(row["attempts_actual"], row["probe_count"])))
			successes = int(num(row["probe_successes"]))
			// A historical or compatibility probe with just a single representative
			// latency has no recoverable per-attempt distribution.
			unknown = 1
			if row["latency"] != nil {
				add(num(row["latency"]), 1)
			}
		}
	}
	failed := 0
	if weight == 0 {
		failed = 1
	}
	result, err := tx.Exec(`INSERT INTO latency_stats VALUES(?,?,?,?,1,?,?,?,?,?,?,?,?)
 ON CONFLICT(kind,node,t) DO UPDATE SET last=excluded.last,
 rounds=rounds+1,failed=failed+excluded.failed,attempts=attempts+excluded.attempts,successes=successes+excluded.successes,
 total=total+excluded.total,weight=weight+excluded.weight,
 low=COALESCE(MIN(low,excluded.low),low,excluded.low),
 high=COALESCE(MAX(high,excluded.high),high,excluded.high),unknown=unknown+excluded.unknown
 WHERE excluded.last>last`, table, node, t, stamp, failed, attempts, successes, total, weight, low, high, unknown)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return nil
	}
	if table == "samples" {
		if err := storeLatencyPhases(tx, node, t, row); err != nil {
			return err
		}
	}
	_, err = tx.Exec(`INSERT INTO latency_dirty SELECT ?,?,CAST(?/900 AS INTEGER)*900
 WHERE EXISTS (SELECT 1 FROM latency_coverage WHERE kind=? AND node=? AND since<=?)
 ON CONFLICT DO NOTHING`, table, node, t, table, node, t)
	return err
}

// The fallback consumes one representative value per legacy HTTP record.
// For old ICMP rows transmitted/received counts remain directly measurable.
func latencyRawSQL(table, from string) string {
	attempts, successes, weight, unknown := "0", "0", "1", "1"
	if table == "icmp_samples" {
		attempts, successes, weight, unknown = "COALESCE(s.sent,0)", "COALESCE(s.received,0)", "MAX(1,COALESCE(s.received,0))", "CASE WHEN s.sent>0 THEN 0 ELSE 1 END"
	}
	return `SELECT s.t AS t,COALESCE(a.rounds,1) rounds,COALESCE(a.failed,CASE WHEN s.latency>=0 THEN 0 ELSE 1 END) failed,
 COALESCE(a.attempts,` + attempts + `) attempts,COALESCE(a.successes,` + successes + `) successes,
 COALESCE(a.total,CASE WHEN s.latency>=0 THEN s.latency*` + weight + ` ELSE 0 END) total,
 COALESCE(a.weight,CASE WHEN s.latency>=0 THEN ` + weight + ` ELSE 0 END) weight,
 CASE WHEN a.t IS NOT NULL THEN a.low WHEN s.latency>=0 THEN s.latency END low,
 CASE WHEN a.t IS NOT NULL THEN a.high WHEN s.latency>=0 THEN s.latency END high,
 COALESCE(a.unknown,` + unknown + `) unknown,(a.t IS NULL) legacy
 FROM ` + from + table + ` s LEFT JOIN latency_stats a ON a.kind='` + table + `' AND a.node=s.node AND a.t=s.t `
}

const latencySums = `SUM(rounds),SUM(failed),SUM(attempts),SUM(successes),SUM(total),SUM(weight),MIN(low),MAX(high),SUM(unknown),SUM(legacy)`

func (a *App) runLatencyRollups() {
	defer close(a.latencyDone)
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-timer.C:
			changed, err := a.backfillLatencyRollup(a.ctx)
			wait := 10 * time.Second
			if changed && err == nil {
				wait = 300 * time.Millisecond
			}
			timer.Reset(wait)
		}
	}
}

// Resolve a small batch of changed windows first. A query replaces dirty
// rollups with indexed raw reads inside one read snapshot until this commits.
func (a *App) backfillLatencyRollup(ctx context.Context) (bool, error) {
	tx, err := a.histdb.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var table, node string
	var lo, hi int64
	err = tx.QueryRowContext(ctx, "SELECT kind,node,t FROM latency_dirty LIMIT 1").Scan(&table, &node, &lo)
	dirty := err == nil
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	if dirty {
		if table != "samples" && table != "icmp_samples" {
			return false, fmt.Errorf("unknown latency kind")
		}
		hi = lo + 900
	} else {
		for _, kind := range []string{"samples", "icmp_samples"} {
			err = tx.QueryRowContext(ctx, latencyNodeSQL(kind)+`
   SELECT n.node,COALESCE(c.since,9223372036854774900) FROM nodes n
   LEFT JOIN latency_coverage c ON c.kind=? AND c.node=n.node
   WHERE n.node IS NOT NULL AND COALESCE(c.since,1)>0 LIMIT 1`, kind).Scan(&node, &hi)
			if err == sql.ErrNoRows {
				continue
			}
			if err != nil {
				return false, err
			}
			table = kind
			break
		}
		if table == "" {
			return false, nil
		}
		// Include the entire last 900s group even when crossing the batch boundary.
		err = tx.QueryRowContext(ctx, `SELECT CAST(t/900 AS INTEGER)*900 FROM `+table+` WHERE node=? AND t<? ORDER BY t DESC LIMIT 1 OFFSET 2047`, node, hi).Scan(&lo)
		if err != nil && err != sql.ErrNoRows {
			return false, err
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM latency_rollups WHERE kind=? AND node=? AND t>=? AND t<?`, table, node, lo, hi); err != nil {
		return false, err
	}
	sqlText := `INSERT INTO latency_rollups SELECT ?,?,CAST(t/900 AS INTEGER)*900,` + latencySums + ` FROM (` + latencyRawSQL(table, "") + ` WHERE s.node=? AND s.t>=? AND s.t<?) GROUP BY 3`
	if _, err = tx.ExecContext(ctx, sqlText, table, node, node, lo, hi); err != nil {
		return false, err
	}
	if dirty {
		_, err = tx.ExecContext(ctx, `DELETE FROM latency_dirty WHERE kind=? AND node=? AND t=?`, table, node, lo)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO latency_coverage VALUES(?,?,?)`, table, node, lo)
	}
	if err != nil {
		return false, err
	}
	return true, tx.Commit()
}
