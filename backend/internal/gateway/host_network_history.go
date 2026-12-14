package gateway

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strconv"
	"time"
)

func installHostNetworkSeries(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS host_link_events(name TEXT,t REAL,state TEXT,physical INTEGER,PRIMARY KEY(name,t)) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS host_link_event_time ON host_link_events(t);
CREATE TABLE IF NOT EXISTS host_network_sequence_index(t REAL PRIMARY KEY);
CREATE TABLE IF NOT EXISTS host_network_sequences(t REAL,name TEXT,physical INTEGER,up REAL,down REAL,up_s REAL,down_s REAL,up_peak REAL,down_peak REAL,PRIMARY KEY(t,name)) WITHOUT ROWID;
CREATE TRIGGER IF NOT EXISTS host_network_sequence_insert AFTER INSERT ON host_samples BEGIN
  DELETE FROM host_network_sequences WHERE t=NEW.t;
  INSERT OR IGNORE INTO host_network_sequence_index VALUES(NEW.t);
  INSERT OR REPLACE INTO host_network_sequences SELECT NEW.t,json_extract(i.value,'$.name'),json_extract(i.value,'$.physical'),json_extract(i.value,'$.upload_bps'),json_extract(i.value,'$.download_bps'),json_extract(i.value,'$.upload_bps_seconds'),json_extract(i.value,'$.download_bps_seconds'),json_extract(i.value,'$.upload_bps_peak'),json_extract(i.value,'$.download_bps_peak') FROM json_each(NEW.payload,'$.interfaces') i WHERE json_extract(i.value,'$.name') IS NOT NULL;
END;
CREATE TRIGGER IF NOT EXISTS host_network_sequence_update AFTER UPDATE ON host_samples BEGIN
 DELETE FROM host_network_sequences WHERE t=OLD.t OR t=NEW.t;
 DELETE FROM host_network_sequence_index WHERE t=OLD.t;
 INSERT OR IGNORE INTO host_network_sequence_index VALUES(NEW.t);
  INSERT OR REPLACE INTO host_network_sequences SELECT NEW.t,json_extract(i.value,'$.name'),json_extract(i.value,'$.physical'),json_extract(i.value,'$.upload_bps'),json_extract(i.value,'$.download_bps'),json_extract(i.value,'$.upload_bps_seconds'),json_extract(i.value,'$.download_bps_seconds'),json_extract(i.value,'$.upload_bps_peak'),json_extract(i.value,'$.download_bps_peak') FROM json_each(NEW.payload,'$.interfaces') i WHERE json_extract(i.value,'$.name') IS NOT NULL;
END;
CREATE TRIGGER IF NOT EXISTS host_network_sequence_delete AFTER DELETE ON host_samples BEGIN
  DELETE FROM host_network_sequences WHERE t=OLD.t;
  DELETE FROM host_network_sequence_index WHERE t=OLD.t;
END;`)
	return err
}

// Return only the selected interfaces' rate data. Legacy rows have no stored
// peaks or exact coverage, so they contribute to the mean only.
func (h *HostMonitor) networkHistory(start, end float64, q url.Values) M {
	return h.networkHistoryContext(context.Background(), start, end, q)
}
func (h *HostMonitor) networkHistoryContext(ctx context.Context, start, end float64, q url.Values) M {
	interval := max(1, h.app.historyInterval("host", "metrics"))
	width := historyBucketWidth(start, end, interval, 1)
	if requested, err := strconv.Atoi(q.Get("window")); err == nil && requested > 0 && requested <= 86400 {
		width = max(width, float64(requested))
	}
	ctx, cancel := context.WithTimeout(ctx, historyQueryTimeout)
	defer cancel()
	const query = `WITH rates AS (
  SELECT CAST(t/? AS INTEGER) AS bucket,name,up,down,up_s,down_s,up_peak,down_peak
  FROM host_network_sequences WHERE t BETWEEN ? AND ? AND (?='all' OR (?='physical' AND physical=1) OR name=?)
  UNION ALL
  SELECT CAST(h.t/? AS INTEGER) AS bucket, json_extract(i.value,'$.name') AS name,
   json_extract(i.value,'$.upload_bps') AS up, json_extract(i.value,'$.download_bps') AS down,
   json_extract(i.value,'$.upload_bps_seconds') AS up_s, json_extract(i.value,'$.download_bps_seconds') AS down_s,
   json_extract(i.value,'$.upload_bps_peak') AS up_peak, json_extract(i.value,'$.download_bps_peak') AS down_peak
  FROM host_samples h CROSS JOIN json_each(h.payload,'$.interfaces') i
  WHERE h.t BETWEEN ? AND ? AND NOT EXISTS(SELECT 1 FROM host_network_sequence_index s WHERE s.t=h.t) AND (?='all' OR (?='physical' AND json_extract(i.value,'$.physical')=1) OR json_extract(i.value,'$.name')=?)
 ) SELECT bucket,name,
 1.0*SUM(up*COALESCE(up_s,?))/SUM(CASE WHEN up IS NOT NULL THEN COALESCE(up_s,?) END),
 1.0*SUM(down*COALESCE(down_s,?))/SUM(CASE WHEN down IS NOT NULL THEN COALESCE(down_s,?) END),
 MAX(up_peak),MAX(down_peak),
 CASE WHEN COUNT(up)=COUNT(up_s) THEN SUM(up*up_s) END,
 CASE WHEN COUNT(down)=COUNT(down_s) THEN SUM(down*down_s) END,
 CASE WHEN COUNT(up)=COUNT(up_s) AND COUNT(down)=COUNT(down_s) THEN MIN(SUM(up_s),SUM(down_s)) END
 FROM rates WHERE up IS NOT NULL OR down IS NOT NULL GROUP BY bucket,name ORDER BY bucket,name LIMIT 12001`
	device := q.Get("device")
	if device == "" {
		device = "physical"
	}
	if device == "physical" || device == "all" {
		var n int
		if err := h.app.historyReader().QueryRowContext(ctx, "SELECT COUNT(DISTINCT name) FROM host_network_sequences WHERE t BETWEEN ? AND ? AND (?='all' OR physical=1)", start, end, device).Scan(&n); err != nil {
			return M{"items": []M{}, "complete": false, "error": "网络历史查询中断"}
		}
		width = historyBucketWidth(start, end, width, n)
	}
	rows, err := h.app.historyReader().QueryContext(ctx, query, width, start, end, device, device, device, width, start, end, device, device, device, interval, interval, interval, interval)
	items := []M{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			if len(items) >= historyPointLimit {
				err = errors.New("网络序列超出限制")
				break
			}
			var bucket int64
			var name string
			var up, down, upPeak, downPeak, upBytes, downBytes, seconds *float64
			err = rows.Scan(&bucket, &name, &up, &down, &upPeak, &downPeak, &upBytes, &downBytes, &seconds)
			if err != nil {
				break
			}
			stamp := float64(bucket) * width
			items = append(items, M{"id": name, "time": max(start, stamp), "bucket_time": stamp, "upload_bps": up, "download_bps": down, "upload_peak_bps": upPeak, "download_peak_bps": downPeak, "upload": upBytes, "download": downBytes, "seconds": seconds})
		}
		if err == nil {
			err = rows.Err()
		}
		rows.Close()
	}
	events := []M{}
	if err == nil {
		changes, e := h.app.historyReader().QueryContext(ctx, `SELECT name,t,state FROM host_link_events WHERE t BETWEEN ? AND ? AND (?='all' OR (?='physical' AND physical=1) OR name=?) ORDER BY t DESC LIMIT 300`, start, end, device, device, device)
		if e == nil {
			defer changes.Close()
			for changes.Next() {
				var name, state string
				var stamp float64
				if e = changes.Scan(&name, &stamp, &state); e != nil {
					break
				}
				events = append(events, M{"name": name, "time": stamp, "state": state})
			}
			if e == nil {
				e = changes.Err()
			}
		}
		if e != nil {
			err = e
		}
	}
	res := M{"items": items, "link_events": events, "start": start, "end": end, "bucket_seconds": width, "complete": err == nil}
	if err != nil {
		res["error"] = "网络历史不完整，请减少接口或缩小范围"
	}
	return res
}

// The completion marker includes snapshots without interfaces. A transaction
// either projects the entire batch or leaves it available to the JSON reader.
func backfillHostNetwork(db *sql.DB) (int64, error) {
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`CREATE TEMP TABLE IF NOT EXISTS network_batch(t REAL PRIMARY KEY);
 DELETE FROM network_batch;
 INSERT INTO network_batch SELECT h.t FROM host_samples h WHERE NOT EXISTS(SELECT 1 FROM host_network_sequence_index x WHERE x.t=h.t) ORDER BY h.t LIMIT 500;`); err != nil {
		return 0, err
	}
	var n int64
	if err = tx.QueryRow("SELECT COUNT(*) FROM network_batch").Scan(&n); err != nil || n == 0 {
		return 0, err
	}
	if _, err = tx.Exec(`  INSERT OR REPLACE INTO host_network_sequences SELECT h.t,json_extract(i.value,'$.name'),json_extract(i.value,'$.physical'),json_extract(i.value,'$.upload_bps'),json_extract(i.value,'$.download_bps'),json_extract(i.value,'$.upload_bps_seconds'),json_extract(i.value,'$.download_bps_seconds'),json_extract(i.value,'$.upload_bps_peak'),json_extract(i.value,'$.download_bps_peak') FROM network_batch b JOIN host_samples h ON h.t=b.t CROSS JOIN json_each(h.payload,'$.interfaces') i WHERE json_extract(i.value,'$.name') IS NOT NULL;
 INSERT OR IGNORE INTO host_network_sequence_index SELECT t FROM network_batch;`); err != nil {
		return 0, err
	}
	return n, tx.Commit()
}
func (a *App) runNetworkBackfill() {
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(150 * time.Millisecond):
			n, err := backfillHostNetwork(a.histdb)
			if err != nil {
				_ = a.audit("monitor.history.backfill", "网络历史索引回填暂停，保留原始数据查询", false, nil)
				return
			}
			if n == 0 {
				return
			}
		}
	}
}
