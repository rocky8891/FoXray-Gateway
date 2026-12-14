package gateway

import (
	"context"
	"database/sql"
	"math"
	"net/url"
)

// A blank key represents all values of a dimension. Only combinations that
// occur in the current observation are materialized. The original leaf rows
// remain available to older binaries and for legacy history.
const businessPendingLimit = 32768

type businessPeakKey struct {
	module, device, protocol, node string
	stamp                          int64
}
type businessPeak struct {
	count, observations int
	upload, download    sql.NullFloat64
	partial             bool
}

func addBusinessRate(total *sql.NullFloat64, value any) {
	if value != nil {
		total.Valid = true
		total.Float64 += num(value)
	}
}
func mergeBusinessPeak(dst *sql.NullFloat64, src sql.NullFloat64) {
	if src.Valid && (!dst.Valid || src.Float64 > dst.Float64) {
		*dst = src
	}
}

func (m *ConnectionMonitor) stageBusinessPeaks(groups map[string]M, stamp float64) {
	totals := map[businessPeakKey]businessPeak{}
	intervals := map[string]int64{}
	for _, g := range groups {
		module := str(g["module"])
		summary := obj(m.summaries[module])
		if summary["available"] == false || yes(summary["_deferred"]) {
			continue
		}
		if intervals[module] == 0 {
			intervals[module] = max(1, int64(m.app.historyInterval(module, "connections")))
		}
		interval := intervals[module]
		key := businessPeakKey{module: businessSampleModule(module), stamp: int64(stamp) / interval * interval}
		dev, protocol, node := str(g["device"]), str(g["protocol"]), str(g["node"])
		for mask := 0; mask < 8; mask++ {
			k := key
			if mask&1 != 0 {
				if dev == "" {
					continue
				}
				k.device = dev
			}
			if mask&2 != 0 {
				if protocol == "" {
					continue
				}
				k.protocol = protocol
			}
			if mask&4 != 0 {
				if node == "" {
					continue
				}
				k.node = node
			}
			v := totals[k]
			v.count += int(num(g["count"]))
			addBusinessRate(&v.upload, g["upload"])
			addBusinessRate(&v.download, g["download"])
			v.partial = yes(summary["partial"])
			totals[k] = v
		}
	}
	if m.pendingPeaks == nil {
		m.pendingPeaks = map[businessPeakKey]businessPeak{}
	}
	if len(m.pendingPeaks)+len(totals) > businessPendingLimit || len(m.pendingGroups)+len(groups) > businessPendingLimit {
		m.droppedGroups.Add(int64(len(totals)))
		return
	}
	for k, v := range totals {
		old := m.pendingPeaks[k]
		old.count = max(old.count, v.count)
		old.partial = old.partial || v.partial
		old.observations++
		mergeBusinessPeak(&old.upload, v.upload)
		mergeBusinessPeak(&old.download, v.download)
		m.pendingPeaks[k] = old
	}
}

func (m *ConnectionMonitor) persistBusinessPeaks(tx *sql.Tx) error {
	if len(m.pendingPeaks) == 0 {
		return nil
	}
	stmt, err := tx.Prepare(`INSERT INTO business_peaks VALUES(?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(module,device,protocol,node,t) DO UPDATE SET
 count=MAX(count,excluded.count),partial=MAX(partial,excluded.partial),observations=observations+excluded.observations,
 upload=COALESCE(MAX(upload,excluded.upload),upload,excluded.upload),
 download=COALESCE(MAX(download,excluded.download),download,excluded.download)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for k, v := range m.pendingPeaks {
		if _, err = stmt.Exec(k.module, k.stamp, k.device, k.protocol, k.node, v.count, v.upload, v.download, v.partial, v.observations); err != nil {
			return err
		}
	}
	return nil
}

func (m *ConnectionMonitor) connectionPeaks(ctx context.Context, q url.Values, start, end float64) M {
	width := int64(math.Ceil(historyBucketWidth(start, end, m.app.historyInterval(q.Get("module"), "connections"), 1)))
	module := businessSampleModule(q.Get("module"))
	var dims [3]string
	legacy := "module=? AND t>=? AND t<=?"
	args := []any{module, start, end}
	for i, field := range []string{"interface", "protocol", "node"} {
		if v := q.Get(field); v != "" && v != "all" {
			dims[i] = v
			if field == "interface" {
				field = "device"
			}
			legacy += " AND " + field + "=?"
			args = append(args, v)
		}
	}
	// A saved peak for the module marks the whole round as covered, including
	// when the requested dimension is absent. Never reconstruct it by adding
	// asynchronous leaf maxima. Retain legacy-only windows under their own label.
	query := `WITH old AS (
 SELECT t,SUM(count) AS n,SUM(upload) AS u,SUM(download) AS d
 FROM business_samples WHERE ` + legacy + ` GROUP BY t
 ), series AS (
 SELECT t,n,u,d,0 partial,0 observations,1 legacy FROM old
 WHERE NOT EXISTS (SELECT 1 FROM business_peaks p WHERE p.module=? AND p.device='' AND p.protocol='' AND p.node='' AND p.t=old.t)
 UNION ALL SELECT t,count,upload,download,partial,observations,0 FROM business_peaks
 WHERE module=? AND device=? AND protocol=? AND node=? AND t>=? AND t<=?
 ) SELECT CAST(t/? AS INTEGER),MIN(t),MAX(n),MAX(u),MAX(d),MAX(partial),SUM(observations),legacy
 FROM series GROUP BY 1,legacy ORDER BY 2`
	args = append(args, module, module, dims[0], dims[1], dims[2], start, end, width)
	rows, err := m.app.historyReader().QueryContext(ctx, query, args...)
	items := []M{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var bucket, count, observations int64
			var stamp float64
			var u, d *float64
			var partial, old bool
			if err = rows.Scan(&bucket, &stamp, &count, &u, &d, &partial, &observations, &old); err != nil {
				break
			}
			row := M{"time": stamp, "count": count, "upload": nil, "download": nil, "partial": partial, "aggregation": "sample_peak", "sample_count": observations}
			if old {
				row["aggregation"] = "legacy_group_peak_sum"
				row["sample_count"] = nil
			}
			if u != nil {
				row["upload"] = *u
			}
			if d != nil {
				row["download"] = *d
			}
			items = append(items, row)
		}
		if err == nil {
			err = rows.Err()
		}
	}
	out := M{"items": items, "start": start, "end": end, "complete": err == nil, "bucket_seconds": width, "note": "同一轮先合计连接数与速率，再分别取峰值。旧历史为各分组峰值之和，可能高估同时并发。"}
	if err != nil {
		out["error"] = "业务连接历史查询中断或不可用，请缩小查询时间范围"
	}
	return out
}
