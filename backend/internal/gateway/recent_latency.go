package gateway

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
)

const recentLatencyLimit = 512

func latencyTable(q url.Values) string {
	if q.Get("kind") == "icmp" {
		return "icmp_samples"
	}
	return "samples"
}

// Skip to the next distinct primary-key prefix. DISTINCT over the complete
// history used to walk every record even when only the latest 512 were needed.
func latencyNodeSQL(table string) string {
	return `WITH RECURSIVE nodes(node) AS (
 SELECT MIN(node) FROM ` + table + ` UNION ALL
 SELECT (SELECT MIN(node) FROM ` + table + ` WHERE node>nodes.node) FROM nodes WHERE node IS NOT NULL)`
}

func latencyNodes(ctx context.Context, tx *sql.Tx, q url.Values, table string, start, end float64, recent bool) ([]string, error) {
	scope := "node IS NOT NULL"
	if module := q.Get("module"); module != "" {
		scope += " AND (" + monitorScope(module) + ")"
		if recent && module == "wireguard" {
			scope += " AND node LIKE '%|icmp'"
		}
	}
	var args []any
	source := latencyNodeSQL(table)
	if node := q.Get("node"); node != "" {
		source = "WITH nodes(node) AS (SELECT ?)"
		args = append(args, node)
	}
	if !recent {
		scope += " AND EXISTS(SELECT 1 FROM " + table + " s WHERE s.node=nodes.node AND s.t>=? AND s.t<=?)"
		args = append(args, start, end)
	}
	rows, err := tx.QueryContext(ctx, source+" SELECT node FROM nodes WHERE "+scope+" LIMIT ?", append(args, historyPointLimit+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var nodes []string
	for rows.Next() {
		var node string
		if err = rows.Scan(&node); err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
	return nodes, rows.Err()
}

func (a *App) recentLatency(ctx context.Context, q url.Values) M {
	ctx, cancel := context.WithTimeout(ctx, historyQueryTimeout)
	defer cancel()
	failure := M{"error": "最近检测记录读取失败", "complete": false}
	tx, err := a.historyReader().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return failure
	}
	defer tx.Rollback()
	table := latencyTable(q)
	nodes, err := latencyNodes(ctx, tx, q, table, 0, 0, true)
	if err != nil {
		return failure
	}
	if len(nodes) > historyPointLimit {
		return M{"error": "序列过多，请选择单个节点", "complete": false}
	}
	series := M{}
	limit := min(recentLatencyLimit, historyPointLimit/max(1, len(nodes)))
	for first := 0; first < len(nodes); first += 64 {
		batch := nodes[first:min(first+64, len(nodes))]
		var parts []string
		var args []any
		for _, node := range batch {
			if table == "samples" {
				parts = append(parts, `SELECT * FROM (SELECT s.node,COALESCE(a.last,s.t) AS t,
 CASE WHEN f.t IS NULL THEN s.latency ELSE f.latest END AS latency, f.t IS NOT NULL,
 r.total*1.0/NULLIF(r.successes,0),r.attempts,r.successes,a.attempts,a.successes
 FROM samples s LEFT JOIN latency_phases f ON f.node=s.node AND f.t=s.t AND f.phase=0
 LEFT JOIN latency_phases r ON r.node=s.node AND r.t=s.t AND r.phase=1
 LEFT JOIN latency_stats a ON a.kind='samples' AND a.node=s.node AND a.t=f.t
 WHERE s.node=? ORDER BY s.t DESC LIMIT ?)`)
			} else {
				parts = append(parts, "SELECT * FROM (SELECT node,t,latency,0,NULL,NULL,NULL,NULL,NULL FROM "+table+" WHERE node=? ORDER BY t DESC LIMIT ?)")
			}
			args = append(args, node, limit)
		}
		rows, err := tx.QueryContext(ctx, strings.Join(parts, " UNION ALL ")+" ORDER BY node,t", args...)
		if err != nil {
			return failure
		}
		for rows.Next() {
			var node string
			var stamp float64
			var latency sql.NullFloat64
			var initial bool
			var reuse sql.NullFloat64
			var tried, ok, total, success sql.NullInt64
			if err = rows.Scan(&node, &stamp, &latency, &initial, &reuse, &tried, &ok, &total, &success); err != nil {
				rows.Close()
				return failure
			}
			item := M{"time": stamp, "ok": latency.Valid && latency.Float64 >= 0}
			if initial {
				item["first_request"] = true
				item["reuse_attempts"], item["reuse_successes"] = tried.Int64, ok.Int64
				item["attempts"], item["successes"] = total.Int64, success.Int64
				if reuse.Valid {
					item["reuse_ms"] = reuse.Float64
				}
			}
			if latency.Valid {
				item["latency"] = latency.Float64
			}
			items, _ := series[node].([]M)
			series[node] = append(items, item)
		}
		rows.Close()
		if rows.Err() != nil {
			return failure
		}
	}
	return M{"series": series, "complete": true, "per_series_limit": limit, "aggregation": "stored_representative"}
}

func (a *App) queryLatencyHistory(ctx context.Context, q url.Values, start, end float64) M {
	ctx, cancel := context.WithTimeout(ctx, historyQueryTimeout)
	defer cancel()
	failure := M{"error": "延迟历史查询中断或不可用，请缩小时间范围", "complete": false, "start": start, "end": end}
	tx, err := a.historyReader().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return failure
	}
	defer tx.Rollback()
	table := latencyTable(q)
	nodes, err := latencyNodes(ctx, tx, q, table, start, end, false)
	if err != nil {
		return failure
	}
	if len(nodes) > historyPointLimit {
		return M{"error": "序列过多，请选择单个节点", "complete": false}
	}
	width := int64(historyBucketWidth(start, end, 1, len(nodes)))
	step := int64(1)
	if table == "samples" && q.Get("module") == "xray" {
		step = int64(a.historyInterval("xray", "latency"))
	}
	width = (width + step - 1) / step * step
	if width >= 900 && 900%step == 0 {
		width = (width + 899) / 900 * 900
	}
	series := M{}
	points := 0
	for _, node := range nodes {
		var phases map[int64][2]M
		if table == "samples" {
			phases, err = queryLatencyPhases(ctx, tx, node, start, end, width)
			if err != nil {
				return failure
			}
		}
		query, args, err := latencyHistorySQL(ctx, tx, table, node, start, end, width)
		if err != nil {
			return failure
		}
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return failure
		}
		var items []any
		for rows.Next() {
			var bucket, rounds, failed, attempts, successes, weight, unknown, legacy int64
			var total float64
			var low, high *float64
			if err = rows.Scan(&bucket, &rounds, &failed, &attempts, &successes, &total, &weight, &low, &high, &unknown, &legacy); err != nil {
				break
			}
			points++
			if points > historyPointLimit {
				err = fmt.Errorf("latency point limit")
				break
			}
			row := M{"time": max(start, float64(bucket*width)), "count": rounds, "failed": failed, "latency": -1., "attempts": attempts, "successes": successes, "unknown_rounds": unknown, "legacy_count": legacy}
			row["aggregation"] = "attempt_weighted"
			if legacy == rounds {
				row["aggregation"] = "legacy_representative"
			} else if legacy > 0 {
				row["aggregation"] = "mixed"
			}
			row["latency_samples"] = weight
			if weight > 0 {
				row["latency"] = total / float64(weight)
			}
			if low != nil {
				row["latency_min_ms"] = *low
			}
			if high != nil {
				row["latency_max_ms"] = *high
			}
			if attempts > 0 {
				row["success_pct"] = 100 * float64(successes) / float64(attempts)
			}
			if pair, ok := phases[bucket]; ok {
				row["first"], row["reuse"] = pair[0], pair[1]
				if pair[0] != nil {
					row["last_probe_at"] = pair[0]["last_probe_at"]
					delete(pair[0], "last_probe_at")
				}
			}
			items = append(items, row)
		}
		rows.Close()
		if err != nil || rows.Err() != nil {
			return failure
		}
		series[node] = items
	}
	return M{"series": series, "start": start, "end": end, "complete": true, "bucket_seconds": width, "aggregation": "attempt_weighted", "note": "HTTP 按成功尝试、ICMP 按收到的包加权；ICMP 极值为各轮均值。旧历史仅保留代表值，未记录的尝试不计入成功率。"}
}

// Read complete aligned 15-minute groups only, and use raw rows at both
// edges, for uncovered data and for recently changed groups.
func latencyHistorySQL(ctx context.Context, tx *sql.Tx, table, node string, start, end float64, width int64) (string, []any, error) {
	head := "SELECT CAST(t/? AS INTEGER)," + latencySums + " FROM ("
	tail := ") GROUP BY 1 ORDER BY 1"
	raw := latencyRawSQL(table, "") + " WHERE s.node=? AND s.t>=? AND s.t<=?"
	args := []any{width, node, start, end}
	if width%900 != 0 {
		return head + raw + tail, args, nil
	}
	var since int64
	err := tx.QueryRowContext(ctx, "SELECT since FROM latency_coverage WHERE kind=? AND node=?", table, node).Scan(&since)
	if err == sql.ErrNoRows {
		return head + raw + tail, args, nil
	}
	if err != nil {
		return "", nil, err
	}
	lo := max(float64(since), float64(int64(start)/900*900))
	if lo < start {
		lo += 900
	}
	hi := float64(int64(end) / 900 * 900)
	if hi <= lo {
		return head + raw + tail, args, nil
	}
	left := raw + " AND s.t<?"
	right := raw
	dirty := latencyRawSQL(table, "latency_dirty d CROSS JOIN ") + " WHERE d.kind=? AND d.node=? AND d.t>=? AND d.t<? AND s.node=d.node AND s.t>=d.t AND s.t<d.t+900"
	rolled := `SELECT t,rounds,failed,attempts,successes,total,weight,low,high,unknown,legacy FROM latency_rollups r WHERE kind=? AND node=? AND t>=? AND t<? AND NOT EXISTS(SELECT 1 FROM latency_dirty d WHERE d.kind=r.kind AND d.node=r.node AND d.t=r.t)`
	args = append(args, lo, node, hi, end, table, node, lo, hi, table, node, lo, hi)
	return head + strings.Join([]string{left, right, dirty, rolled}, " UNION ALL ") + tail, args, nil
}
