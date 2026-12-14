package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

var hostChartFields = []string{"load1", "load5", "load15", "cpu_percent", "cpu_hi", "cpu_si", "cpu_st", "memory_percent", "memory_used", "memory_free", "memory_shared", "memory_buff_cache", "memory_available"}
var hostDiskFields = []string{"read_bps", "write_bps", "read_iops", "write_iops", "total_iops", "await_ms", "busy_percent"}

// Materialize only numeric chart fields. Backfill once; subsequent inserts,
// updates and retention deletes maintain the projection in the same transaction.
func installHostChartHistory(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	columns := func(fields []string) string { return strings.Join(fields, " REAL,") + " REAL" }
	if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS host_chart_metadata(version INTEGER PRIMARY KEY);
CREATE TABLE IF NOT EXISTS host_chart_samples(t REAL PRIMARY KEY,` + columns(hostChartFields) + `);
CREATE TABLE IF NOT EXISTS host_disk_samples(t REAL,name TEXT,physical INTEGER,` + columns(hostDiskFields) + `,PRIMARY KEY(t,name)) WITHOUT ROWID;`); err != nil {
		return err
	}
	projection := func(source, stamp, payload string) string {
		values := []string{stamp}
		for _, field := range hostChartFields {
			values = append(values, "json_extract("+payload+",'$."+field+"')")
		}
		script := "INSERT OR REPLACE INTO host_chart_samples SELECT " + strings.Join(values, ",") + " " + source + ";"
		values = []string{stamp, "json_extract(d.value,'$.name')", "json_extract(d.value,'$.physical')"}
		for _, field := range hostDiskFields {
			values = append(values, "json_extract(d.value,'$."+field+"')")
		}
		if source == "" {
			source = "FROM"
		} else {
			source += " CROSS JOIN"
		}
		return script + "INSERT OR REPLACE INTO host_disk_samples SELECT " + strings.Join(values, ",") + " " + source + " json_each(" + payload + ",'$.disks') d WHERE json_extract(d.value,'$.name') IS NOT NULL;"
	}
	remove := `DELETE FROM host_chart_samples WHERE t=OLD.t; DELETE FROM host_disk_samples WHERE t=OLD.t;`
	for _, event := range []string{"INSERT", "UPDATE", "DELETE"} {
		body := ""
		if event != "INSERT" {
			body = remove
		}
		if event != "DELETE" {
			body += projection("", "NEW.t", "NEW.payload")
		}
		if _, err = tx.Exec("CREATE TRIGGER IF NOT EXISTS host_chart_" + event + " AFTER " + event + " ON host_samples BEGIN " + body + " END"); err != nil {
			return err
		}
	}
	var ready int
	if err = tx.QueryRow(`SELECT COUNT(*) FROM host_chart_metadata WHERE version=1`).Scan(&ready); err != nil {
		return err
	}
	if ready == 0 {
		if _, err = tx.Exec(projection("FROM host_samples h", "h.t", "h.payload") + `INSERT INTO host_chart_metadata VALUES(1)`); err != nil {
			return err
		}
	}
	if err = installHostQuality(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (h *HostMonitor) chartHistory(ctx context.Context, start, end, width float64) ([]M, error) {
	selects := []string{"CAST((h.t-?)/? AS INTEGER)", "MIN(h.t)", "COUNT(*)"}
	for _, field := range hostChartFields {
		weight := "COALESCE(q." + field + "_s,?)"
		selects = append(selects, "SUM(h."+field+"*"+weight+")/NULLIF(SUM(CASE WHEN h."+field+" IS NOT NULL THEN "+weight+" END),0)")
	}
	args := []any{start, width}
	fallback := max(1., h.app.historyInterval("host", "metrics"))
	for range hostChartFields {
		args = append(args, fallback, fallback)
	}
	selects = append(selects, "MAX(COALESCE(q.cpu_peak,h.cpu_percent))", "MIN(COALESCE(q.mem_min,h.memory_available))", "MAX(COALESCE(q.load_peak,h.load1))", "MAX(COALESCE(q.mem_peak,h.memory_percent))", "SUM(q.valid)", "SUM(q.cpu_percent_s)", "MAX(q.missing)", "COUNT(*)-COUNT(q.t)", "MAX(h.t)")
	rows, err := h.app.historyReader().QueryContext(ctx, "SELECT "+strings.Join(selects, ",")+" FROM host_chart_samples h LEFT JOIN host_quality q ON q.t=h.t WHERE h.t>=? AND h.t<=? GROUP BY 1 ORDER BY 1", append(args, start, end)...)
	items := []M{}
	if err != nil {
		return items, err
	}
	byBucket := map[int64]M{}
	var prior float64
	for rows.Next() {
		var bucket, count int64
		var stamp float64
		values := make([]sql.NullFloat64, len(hostChartFields)+9)
		targets := []any{&bucket, &stamp, &count}
		for i := range values {
			targets = append(targets, &values[i])
		}
		if err = rows.Scan(targets...); err != nil {
			break
		}
		row := M{"time": stamp, "sample_count": count, "interfaces": []any{}, "disks": []any{}}
		keys := append(append([]string{}, hostChartFields...), "cpu_percent_peak", "memory_available_min", "load1_peak", "memory_percent_peak", "valid_samples", "coverage_seconds", "missing", "legacy_count", "last_at")
		for i, key := range keys {
			if values[i].Valid {
				row[key] = values[i].Float64
			}
		}
		row["peak_basis"] = "sample"
		if num(row["legacy_count"]) > 0 {
			row["peak_basis"] = "stored_or_mixed"
			row["missing"] = nil
		} else {
			row["missing"] = num(row["missing"]) != 0 || num(row["coverage_seconds"]) <= 0 || num(row["last_at"])-stamp > num(row["coverage_seconds"])+fallback*0.5
		}
		if prior > 0 && stamp-prior > 1.5*fallback && num(row["legacy_count"]) == 0 {
			row["missing"] = true
		}
		prior = num(row["last_at"])
		items = append(items, row)
		byBucket[bucket] = row
	}
	if err == nil {
		err = rows.Err()
	}
	_ = rows.Close()
	if err != nil {
		return items, err
	}
	selects = []string{"CAST((t-?)/? AS INTEGER)", "name", "MAX(physical)"}
	for _, field := range hostDiskFields {
		if field == "await_ms" {
			selects = append(selects, "SUM(await_ms*total_iops)/NULLIF(SUM(CASE WHEN await_ms IS NOT NULL THEN total_iops END),0)")
		} else {
			selects = append(selects, "AVG("+field+")")
		}
	}
	rows, err = h.app.historyReader().QueryContext(ctx, "SELECT "+strings.Join(selects, ",")+" FROM host_disk_samples WHERE t>=? AND t<=? GROUP BY 1,name ORDER BY 1,name", start, width, start, end)
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		var bucket int64
		var name string
		var physical sql.NullInt64
		values := make([]sql.NullFloat64, len(hostDiskFields))
		targets := []any{&bucket, &name, &physical}
		for i := range values {
			targets = append(targets, &values[i])
		}
		if err = rows.Scan(targets...); err != nil {
			return items, err
		}
		disk := M{"name": name, "physical": physical.Valid && physical.Int64 != 0}
		for i, field := range hostDiskFields {
			if values[i].Valid {
				disk[field] = values[i].Float64
			}
		}
		if row := byBucket[bucket]; row != nil {
			row["disks"] = append(arr(row["disks"]), disk)
		}
	}
	return items, rows.Err()
}

// Full-detail callers retain the original payload fields, but aggregate every
// stored observation in each display bucket rather than selecting one row.
func (h *HostMonitor) fullHistory(ctx context.Context, start, end, width float64) ([]M, error) {
	rows, err := h.app.historyReader().QueryContext(ctx, "SELECT t,payload FROM host_samples WHERE t>=? AND t<=? ORDER BY t", start, end)
	items := []M{}
	if err != nil {
		return items, err
	}
	defer rows.Close()
	var window []M
	var previous int64 = -1
	flush := func() {
		if len(window) > 0 {
			items = append(items, hostAggregate(window))
			window = nil
		}
	}
	for rows.Next() {
		var stamp float64
		var raw string
		if err = rows.Scan(&stamp, &raw); err != nil {
			return items, err
		}
		row := M{}
		if err = json.Unmarshal([]byte(raw), &row); err != nil {
			return items, fmt.Errorf("invalid host history: %w", err)
		}
		bucket := int64((stamp - start) / width)
		if bucket != previous {
			flush()
			previous = bucket
		}
		row["time"] = stamp
		window = append(window, row)
	}
	flush()
	return items, rows.Err()
}
