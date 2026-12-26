package gateway

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Bootstrap each counter only when its table or maintenance triggers changed.
// The triggers remain active on rollback, including in older management builds.
func installHistoryUsage(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS history_usage(kind TEXT, scope TEXT, bytes INTEGER NOT NULL, rows INTEGER NOT NULL, PRIMARY KEY(kind,scope)) WITHOUT ROWID; CREATE TABLE IF NOT EXISTS usage_ready(kind TEXT PRIMARY KEY); CREATE INDEX IF NOT EXISTS business_node_sample_time ON business_node_samples(t)`); err != nil {
		return err
	}
	for _, s := range []struct{ table, scope, bytes string }{
		{"host_samples", "'host'", "COALESCE(length(@payload),0)+64"},
		{"business_flows", "@module", "COALESCE(length(@payload),0)+128"},
		{"business_peaks", "CASE @module WHEN 'xray-proxy-v2' THEN 'xray' ELSE @module END", "160"},
		{"business_quality", "CASE @module WHEN 'xray-proxy-v2' THEN 'xray' ELSE @module END", "160"},
		{"business_samples", "CASE @module WHEN 'xray-proxy-v2' THEN 'xray' ELSE @module END", "160"},
		{"traffic_samples", "CASE WHEN @node='warp' THEN 'warp' WHEN @node LIKE 'wg:%' THEN 'wireguard' ELSE 'xray' END", "256"},
		{"samples", "CASE WHEN @node='warp' THEN 'warp' WHEN @node LIKE 'wg:%' THEN 'wireguard' ELSE 'xray' END", "256"},
		{"icmp_samples", "CASE WHEN @node='warp' THEN 'warp' WHEN @node LIKE 'wg:%' THEN 'wireguard' ELSE 'xray' END", "256"},
		{"business_node_samples", "CASE WHEN @node='warp' THEN 'warp' WHEN @node LIKE 'wg:%' THEN 'wireguard' ELSE 'xray' END", "96"},
	} {
		var ready int
		if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM usage_ready WHERE kind=?) AND (SELECT COUNT(*) FROM sqlite_schema WHERE type='trigger' AND name GLOB ?) = 3 AND EXISTS(SELECT 1 FROM history_usage WHERE kind=?)", s.table, "usage_"+s.table+"_*", s.table).Scan(&ready); err != nil {
			return err
		}
		if ready == 1 {
			continue
		}
		if _, err = tx.Exec("DELETE FROM history_usage WHERE kind=?", s.table); err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT OR IGNORE INTO usage_ready VALUES(?)", s.table); err != nil {
			return err
		}
		scope, size := sqlRow(s.scope, ""), sqlRow(s.bytes, "")
		if _, err = tx.Exec(fmt.Sprintf(`INSERT INTO history_usage SELECT '%s',%s,SUM(%s),COUNT(*) FROM %s GROUP BY 2`, s.table, scope, size, s.table)); err != nil {
			return err
		}
		adjustment := func(row string, sign int) string {
			return fmt.Sprintf(`INSERT INTO history_usage VALUES('%s',%s,%d*(%s),%d) ON CONFLICT(kind,scope) DO UPDATE SET bytes=bytes+excluded.bytes,rows=rows+excluded.rows;`, s.table, sqlRow(s.scope, row+"."), sign, sqlRow(s.bytes, row+"."), sign)
		}
		for event, body := range map[string]string{"INSERT": adjustment("NEW", 1), "DELETE": adjustment("OLD", -1), "UPDATE": adjustment("OLD", -1) + adjustment("NEW", 1)} {
			if _, err = tx.Exec(fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS usage_%s_%s AFTER %s ON %s BEGIN %s END`, s.table, event, event, s.table, body)); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func sqlRow(expression, prefix string) string { return strings.ReplaceAll(expression, "@", prefix) }

func historyUsage(db *sql.DB, kind, scope string) (bytes, rows int64, err error) {
	err = db.QueryRow(`SELECT bytes,rows FROM history_usage WHERE kind=? AND scope=?`, kind, scope).Scan(&bytes, &rows)
	if err == sql.ErrNoRows {
		err = nil
	}
	return
}

func (a *App) pruneHostHistory(stamp float64) error {
	policy := a.monitorDataPolicy("host", "metrics")
	cutoff := stamp - num(policy["retention_days"])*86400
	if _, err := a.histdb.Exec(`DELETE FROM host_samples WHERE t IN (SELECT t FROM host_samples WHERE t<? ORDER BY t LIMIT 2000)`, cutoff); err != nil {
		return err
	}
	if _, err := a.histdb.Exec(`DELETE FROM host_link_events WHERE (name,t) IN (SELECT name,t FROM host_link_events WHERE t<? ORDER BY t LIMIT 2000)`, cutoff); err != nil {
		return err
	}
	if _, err := a.histdb.Exec(`DELETE FROM service_memory_samples WHERE (service,t) IN (SELECT service,t FROM service_memory_samples WHERE t<? ORDER BY t LIMIT 2000)`, cutoff); err != nil {
		return err
	}
	bytes, rows, err := historyUsage(a.histdb, "host_samples", "host")
	if err != nil {
		return err
	}
	budget := int64(num(policy["max_storage_mb"]) * 1048576)
	if bytes > budget && rows > 0 {
		_, err = a.histdb.Exec(`DELETE FROM host_samples WHERE t IN (SELECT t FROM host_samples ORDER BY t LIMIT ?)`, min(int64(2000), (bytes-budget)*rows/bytes+1))
	}
	return err
}

func (a *App) runHistoryCleanup() {
	defer close(a.historyCleanupDone)
	a.runNetworkBackfill()
	timer := time.NewTicker(5 * time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case stamp := <-timer.C:
			started := time.Now()
			a.cleanupLatencySize()
			errHost := a.pruneHostHistory(float64(stamp.Unix()))
			errConnections := a.connections.pruneBusinessHistory(a.histdb, float64(stamp.Unix()))
			a.historyCleanupTime.observe(time.Since(started))
			if errHost != nil || errConnections != nil {
				_ = a.audit("monitor.history.cleanup", "监控历史清理失败", false, nil)
			}
		}
	}
}
