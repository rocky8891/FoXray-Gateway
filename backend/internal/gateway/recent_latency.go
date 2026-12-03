package gateway

import (
	"context"
	"database/sql"
	"net/url"
	"slices"
)

const recentLatencyLimit = 512

func (a *App) recentLatency(ctx context.Context, q url.Values) M {
	ctx, cancel := context.WithTimeout(ctx, historyQueryTimeout)
	defer cancel()

	table := "samples"
	if q.Get("kind") == "icmp" {
		table = "icmp_samples"
	}
	scope := "1=1"
	if module := q.Get("module"); module != "" {
		scope = monitorScope(module)
		if module == "wireguard" {
			scope += " AND node LIKE '%|icmp'"
		}
	}
	args := []any{}
	if node := q.Get("node"); node != "" {
		scope += " AND node=?"
		args = append(args, node)
	}
	reader := a.historyReader()
	rows, err := reader.QueryContext(ctx, "SELECT DISTINCT node FROM "+table+" WHERE "+scope, args...)
	if err != nil {
		return M{"error": "最近检测记录读取失败"}
	}
	var nodes []string
	for rows.Next() {
		var node string
		if err = rows.Scan(&node); err != nil {
			rows.Close()
			return M{"error": "最近检测记录读取失败"}
		}
		nodes = append(nodes, node)
	}
	rows.Close()
	if rows.Err() != nil {
		return M{"error": "最近检测记录读取失败"}
	}

	series := M{}
	for _, node := range nodes {
		rows, err := reader.QueryContext(ctx, "SELECT t, latency FROM "+table+" WHERE node=? ORDER BY t DESC LIMIT ?", node, recentLatencyLimit)
		if err != nil {
			return M{"error": "最近检测记录读取失败"}
		}
		items := []M{}
		for rows.Next() {
			var stamp float64
			var latency sql.NullFloat64
			if err = rows.Scan(&stamp, &latency); err != nil {
				rows.Close()
				return M{"error": "最近检测记录读取失败"}
			}
			item := M{"time": stamp, "ok": latency.Valid && latency.Float64 >= 0}
			if latency.Valid {
				item["latency"] = latency.Float64
			}
			items = append(items, item)
		}
		rows.Close()
		if rows.Err() != nil {
			return M{"error": "最近检测记录读取失败"}
		}
		slices.Reverse(items)
		series[node] = items
	}
	return M{"series": series}
}
