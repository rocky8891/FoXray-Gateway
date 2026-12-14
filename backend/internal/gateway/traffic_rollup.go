package gateway

import (
	"database/sql"
	"fmt"
	"math"
	"time"
)

func installTrafficRollups(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS traffic_dirty(width INTEGER,t INTEGER,node TEXT,PRIMARY KEY(width,t,node)) WITHOUT ROWID;
 CREATE TABLE IF NOT EXISTS traffic_batch(active INTEGER PRIMARY KEY);
 CREATE TABLE IF NOT EXISTS traffic_rollup_cursor (width INTEGER PRIMARY KEY, since INTEGER NOT NULL); CREATE TABLE IF NOT EXISTS traffic_rollups (width INTEGER,t INTEGER,node TEXT,first REAL,up INTEGER,down INTEGER,seconds REAL,up_peak REAL,down_peak REAL,n INTEGER,PRIMARY KEY(width,t,node)) WITHOUT ROWID`); err != nil {
		return err
	}
	for _, width := range []int{60, 900} {
		boundary := time.Now().Unix()/int64(width)*int64(width) + int64(width)
		if _, err := tx.Exec(`INSERT OR IGNORE INTO traffic_rollup_cursor VALUES(?,?)`, width, boundary); err != nil {
			return err
		}
		for _, event := range []string{"INSERT", "UPDATE", "DELETE"} {
			var body string
			if event == "INSERT" {
				body = fmt.Sprintf(`INSERT INTO traffic_rollups SELECT %d,CAST(NEW.t/%d AS INTEGER)*%d,NEW.node,NEW.t,NEW.up,NEW.down,NEW.seconds,NEW.up_peak,NEW.down_peak,1 WHERE NEW.t>=(SELECT since FROM traffic_rollup_cursor WHERE width=%d)
ON CONFLICT(width,t,node) DO UPDATE SET first=MIN(first,excluded.first),up=up+excluded.up,down=down+excluded.down,seconds=seconds+excluded.seconds,
up_peak=CASE WHEN excluded.up_peak IS NULL THEN up_peak WHEN up_peak IS NULL THEN excluded.up_peak ELSE MAX(up_peak,excluded.up_peak) END,
down_peak=CASE WHEN excluded.down_peak IS NULL THEN down_peak WHEN down_peak IS NULL THEN excluded.down_peak ELSE MAX(down_peak,excluded.down_peak) END,n=n+1;`, width, width, width, width)
			} else {
				body = trafficRollupRebuildBucket("OLD", width, "")
				if event == "UPDATE" {
					body += trafficRollupRebuildBucket("NEW", width, fmt.Sprintf("OLD.node IS NOT NEW.node OR CAST(OLD.t/%d AS INTEGER)<>CAST(NEW.t/%d AS INTEGER)", width, width))
				}
			}
			name := fmt.Sprintf("traffic_rollup_%d_%s", width, event)
			// Replace the previous rebuild-on-insert implementation atomically.
			when := ""
			if event == "DELETE" {
				when = " WHEN NOT EXISTS(SELECT 1 FROM traffic_batch)"
				dirty := fmt.Sprintf("CREATE TRIGGER IF NOT EXISTS batch_%s AFTER DELETE ON traffic_samples WHEN EXISTS(SELECT 1 FROM traffic_batch) BEGIN INSERT OR IGNORE INTO traffic_dirty VALUES(%d,CAST(OLD.t/%d AS INTEGER)*%d,OLD.node); END", name, width, width, width)
				if _, err := tx.Exec(dirty); err != nil {
					return err
				}
			}
			if _, err := tx.Exec("DROP TRIGGER IF EXISTS " + name + "; CREATE TRIGGER " + name + " AFTER " + event + " ON traffic_samples" + when + " BEGIN " + body + " END"); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func trafficRollupRebuildBucket(record string, width int, guard string) string {
	bucket := fmt.Sprintf(`(CAST(%s.t/%d AS INTEGER)*%d)`, record, width, width)
	key := fmt.Sprintf(`width=%d AND t=%s AND node=%s.node`, width, bucket, record)
	extra := ""
	if guard != "" {
		extra = " AND (" + guard + ")"
	}
	key += extra
	return fmt.Sprintf(`DELETE FROM traffic_rollups WHERE %s;
      INSERT INTO traffic_rollups SELECT %d,%s,node,MIN(t),SUM(up),SUM(down),SUM(seconds),MAX(up_peak),MAX(down_peak),COUNT(*) FROM traffic_samples
      WHERE node=%s.node AND t>=%s AND t<%s+%d AND t>=(SELECT since FROM traffic_rollup_cursor WHERE width=%d)%s GROUP BY node;`, key, width, bucket, record, bucket, bucket, width, width, extra)
}

// Backfill one aligned hour per transaction. Queries use original rows until
// the transaction advances the coverage boundary, including after rollback.
func (t *Traffic) backfillTrafficRollups() error {
	for _, width := range []int{60, 900} {
		if err := t.backfillTrafficRollup(width); err != nil {
			return err
		}
	}
	return nil
}

func (t *Traffic) backfillTrafficRollup(width int) error {
	tx, err := t.app.histdb.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var since int64
	if err := tx.QueryRow(`SELECT since FROM traffic_rollup_cursor WHERE width=?`, width).Scan(&since); err != nil {
		return err
	}
	var earliest sql.NullFloat64
	if err := tx.QueryRow(`SELECT MIN(t) FROM traffic_samples`).Scan(&earliest); err != nil {
		return err
	}
	if !earliest.Valid || earliest.Float64 >= float64(since) {
		return nil
	}
	start := max(since-3600, int64(earliest.Float64)/int64(width)*int64(width))
	if _, err := tx.Exec(`INSERT OR REPLACE INTO traffic_rollups SELECT ?,CAST(t/? AS INTEGER)*?,node,MIN(t),SUM(up),SUM(down),SUM(seconds),MAX(up_peak),MAX(down_peak),COUNT(*) FROM traffic_samples WHERE t>=? AND t<? GROUP BY 2,node`, width, width, width, start, since); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE traffic_rollup_cursor SET since=? WHERE width=?`, start, width); err != nil {
		return err
	}
	return tx.Commit()
}

func trafficHistoryQuery(width, start, end float64, scope string, filters []any, resolution int, covered int64) (string, []any, float64) {
	const aggregate = `SELECT node,CAST(t/? AS INTEGER),MIN(first),SUM(up),SUM(down),SUM(seconds),MAX(up_peak),MAX(down_peak) FROM (`
	const raw = `SELECT t,node,t AS first,up,down,seconds,up_peak,down_peak FROM traffic_samples WHERE t>=? AND t<=?`
	suffix := `) GROUP BY node,2 ORDER BY node,2`
	if resolution > 0 {
		step := float64(resolution)
		lo := max(float64(covered), math.Ceil(start/step)*step)
		hi := math.Floor(end/step) * step
		if hi-lo >= step {
			width = math.Ceil(width/step) * step
			query := aggregate + raw + ` AND t<?` + scope + ` UNION ALL ` + raw + scope + ` UNION ALL SELECT t,node,first,up,down,seconds,up_peak,down_peak FROM traffic_rollups WHERE width=? AND t>=? AND t<?` + scope + suffix
			args := []any{width, start, end, lo}
			args = append(args, filters...)
			args = append(args, hi, end)
			args = append(args, filters...)
			args = append(args, resolution, lo, hi)
			return query, append(args, filters...), width
		}
	}
	return aggregate + raw + scope + suffix, append([]any{width, start, end}, filters...), width
}

// The batch marker lives only inside this writer transaction. Normal SQL
// outside retention still has immediate trigger semantics, including rollback.
func (t *Traffic) pruneBatch(statement string, args ...any) error {
	tx, err := t.app.histdb.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT INTO traffic_batch VALUES(1)"); err != nil {
		return err
	}
	if _, err = tx.Exec(statement, args...); err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM traffic_rollups WHERE (width,t,node) IN (SELECT width,t,node FROM traffic_dirty);
 INSERT INTO traffic_rollups
 SELECT d.width,d.t,d.node,MIN(s.t),SUM(s.up),SUM(s.down),SUM(s.seconds),MAX(s.up_peak),MAX(s.down_peak),COUNT(*)
 FROM traffic_dirty d CROSS JOIN traffic_samples s ON s.node=d.node AND s.t>=d.t AND s.t<d.t+d.width
 WHERE d.t>=(SELECT since FROM traffic_rollup_cursor WHERE width=d.width)
 GROUP BY d.width,d.t,d.node;
 DELETE FROM traffic_dirty; DELETE FROM traffic_batch;`); err != nil {
		return err
	}
	return tx.Commit()
}
