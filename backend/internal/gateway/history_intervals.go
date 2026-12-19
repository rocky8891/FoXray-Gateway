package gateway

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
)

func (a *App) historyIntervalsView(module string) M {
	a.dataMu.RLock()
	defer a.dataMu.RUnlock()
	values := M{}
	for _, kind := range []string{"traffic", "latency", "connections"} {
		values[kind] = a.historyIntervalLocked(module, kind)
	}
	return M{"intervals": values}
}

func (a *App) saveHistoryIntervals(module string, values M) error {
	if module != "xray" && module != "warp" && module != "wireguard" {
		return errors.New("历史记录服务无效")
	}
	if len(values) != 3 {
		return errors.New("请提供流量、延迟和活动连接的历史记录间隔")
	}
	for _, kind := range []string{"traffic", "latency", "connections"} {
		if _, err := integer(values[kind], 1, 3600); err != nil {
			return errors.New("历史记录间隔（秒）允许范围：1～3600，且必须为整数")
		}
	}
	a.dataMu.Lock()
	defer a.dataMu.Unlock()
	next := clone(a.monitorData)
	history := obj(next["history_intervals"])
	for kind, value := range values {
		history[module+":"+kind] = value
	}
	next["history_intervals"] = history
	if err := writeJSON(filepath.Join(a.base, "monitor-data-policy.json"), next); err != nil {
		return err
	}
	a.monitorData = next
	return nil
}

func defaultHistoryInterval(kind string) float64 {
	if kind == "latency" {
		return 1
	}
	return 60
}
func (a *App) historyIntervalLocked(module, kind string) float64 {
	n := num(obj(a.monitorData["history_intervals"])[module+":"+kind])
	if n >= 1 && n <= 3600 {
		return n
	}
	return a.moduleHistoryDefaultLocked(module, kind)
}
func (a *App) moduleHistoryDefaultLocked(module, kind string) float64 {
	if module == "xray" || module == "warp" || module == "wireguard" {
		if kind == "latency" {
			return 300
		}
		if kind == "traffic" || kind == "connections" {
			return 60
		}
	}
	return a.defaultHistoryIntervalLocked(kind)
}
func (a *App) defaultHistoryIntervalLocked(kind string) float64 {
	if value := num(a.monitorData["history_default"]); value >= 1 && value <= 3600 {
		if kind == "metrics" {
			return max(10, value)
		}
		return value
	}
	return defaultHistoryInterval(kind)
}
func (a *App) historyInterval(module, kind string) float64 {
	a.dataMu.RLock()
	defer a.dataMu.RUnlock()
	return a.historyIntervalLocked(module, kind)
}
func (a *App) saveHistoryInterval(module, kind string, value any) error {
	if !validMonitorData(module, kind) {
		return errors.New("历史记录类型无效")
	}
	return a.saveMonitorData(module, kind, M{"independent": a.monitorDataView(module, kind)["independent"], "storage_interval": value, "history_only": true})
}

// History throttling never schedules an active probe. Each protocol/node keeps
// its own timestamp and live measurements continue to update at their old rate.
func (a *App) storeMeasurement(node string, icmp bool, row M) error {
	return a.storeMeasurementAt(node, icmp, row, 0)
}

func (a *App) storeMeasurementAt(node string, icmp bool, row M, batchStart float64) error {
	table := "samples"
	stamp := num(row["time"])
	if icmp {
		table = "icmp_samples"
		stamp = num(row["packet_loss_at"])
	}
	if stamp <= 0 {
		return nil
	}
	module := "xray"
	if node == "warp" {
		module = "warp"
	} else if strings.HasPrefix(node, "wg:") {
		module = "wireguard"
	}
	if !a.monitorModuleEnabled(module) || !icmp && !a.recordHTTPHistory(module) {
		return nil
	}
	interval := a.historyInterval(module, "latency")
	aligned := module == "xray" && !icmp
	anchor := stamp
	if aligned && batchStart > 0 && batchStart <= stamp {
		anchor = batchStart
	}
	a.measurementMu.Lock()
	defer a.measurementMu.Unlock()
	tx, err := a.histdb.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var last sql.NullFloat64
	if err = tx.QueryRow("SELECT MAX(t) FROM "+table+" WHERE node=?", node).Scan(&last); err != nil {
		return err
	}
	if last.Valid && (stamp <= last.Float64 || anchor < last.Float64) {
		return nil
	}
	current := !last.Valid || stamp-last.Float64 >= interval
	if aligned && last.Valid {
		// Keep the real first batch timestamp as the primary key. Only the
		// window comparison is quantized; latency_stats.last is the actual finish.
		current = int64(anchor)/int64(interval) != int64(last.Float64)/int64(interval)
	}
	if !current {
		var exists bool
		query := "SELECT EXISTS(SELECT 1 FROM latency_stats WHERE kind=? AND node=? AND t=?)"
		if !icmp {
			// Don't merge new first visits into an older all-requests-only window.
			query += " AND EXISTS(SELECT 1 FROM latency_phases WHERE node=?2 AND t=?3 AND phase=0)"
		}
		if err = tx.QueryRow(query, table, node, last.Float64).Scan(&exists); err != nil {
			return err
		}
		// Preserve the old representative point when migrating mid-window.
		current = !exists
	}
	if current {
		if icmp {
			_, err = tx.Exec("INSERT INTO icmp_samples(node,t,latency,success,sent,received,status) VALUES(?,?,?,?,?,?,?)", node, stamp, first(row["icmp_average_ms"], -1), row["icmp_success_pct"], row["icmp_sent"], row["icmp_received"], row["packet_loss_status"])
		} else {
			_, err = tx.Exec("INSERT INTO samples(node,t,latency) VALUES(?,?,?)", node, anchor, row["latency"])
		}
		if err != nil {
			return err
		}
		last.Float64 = anchor
	}
	if err = storeLatencyStats(tx, table, node, last.Float64, stamp, row); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil && (current || !icmp) {
		a.historyChanged("latency", stamp)
	}
	return err
}
