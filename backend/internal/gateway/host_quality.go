package gateway

import (
	"database/sql"
	"strings"
)

// Preserve the time denominator per field. A missing counter is not idle time.
// Older payloads have no observation duration and retain their original means.
func aggregateHostFields(window []M, latest M) {
	observed := false
	missing := false
	valid := 0.
	legacy := 0
	for _, r := range window {
		if r["_observed_seconds"] != nil || r["valid_samples"] != nil {
			observed = true
		} else {
			legacy++
		}
		if yes(r["_gap"]) || yes(r["missing"]) || r["cpu_percent"] == nil {
			missing = true
		}
		if r["valid_samples"] != nil {
			valid += num(r["valid_samples"])
		} else if r["cpu_percent"] != nil {
			valid++
		}
	}
	delete(latest, "_observed_seconds")
	delete(latest, "_gap")
	for _, field := range hostChartFields {
		sum, weight := 0., 0.
		var peak, minimum any
		for _, s := range window {
			if s[field] == nil {
				continue
			}
			w := num(first(s[field+"_s"], first(s["_observed_seconds"], 1.)))
			if w <= 0 {
				continue
			}
			sum += num(s[field]) * w
			weight += w
			v := first(s[field+"_peak"], s[field])
			if peak == nil || num(v) > num(peak) {
				peak = v
			}
			v = first(s[field+"_min"], s[field])
			if minimum == nil || num(v) < num(minimum) {
				minimum = v
			}
		}
		if weight > 0 {
			latest[field] = sum / weight
		} else {
			delete(latest, field)
		}
		if observed {
			latest[field+"_s"] = weight
		}
		if field == "cpu_percent" || field == "load1" || field == "memory_percent" {
			latest[field+"_peak"] = peak
		}
		if field == "memory_available" {
			latest[field+"_min"] = minimum
		}
	}
	latest["sample_count"] = len(window)
	latest["legacy_count"] = legacy
	latest["peak_basis"] = "stored_or_mixed"
	if observed {
		latest["valid_samples"] = valid
		latest["coverage_seconds"] = latest["cpu_percent_s"]
		latest["missing"] = missing
		if legacy == 0 {
			latest["peak_basis"] = "sample"
		}
	}
}
func installHostQuality(tx *sql.Tx) error {
	defs := []string{"t REAL PRIMARY KEY", "cpu_peak REAL", "mem_min REAL", "load_peak REAL", "mem_peak REAL", "valid INTEGER", "missing INTEGER"}
	values := []string{"NEW.t", "json_extract(NEW.payload,'$.cpu_percent_peak')", "json_extract(NEW.payload,'$.memory_available_min')", "json_extract(NEW.payload,'$.load1_peak')", "json_extract(NEW.payload,'$.memory_percent_peak')", "json_extract(NEW.payload,'$.valid_samples')", "json_extract(NEW.payload,'$.missing')"}
	for _, k := range hostChartFields {
		defs = append(defs, k+"_s REAL")
		values = append(values, "json_extract(NEW.payload,'$."+k+"_s')")
	}
	insert := "DELETE FROM host_quality WHERE t=NEW.t; INSERT INTO host_quality SELECT " + strings.Join(values, ",") + " WHERE json_extract(NEW.payload,'$.valid_samples') IS NOT NULL;"
	_, err := tx.Exec("CREATE TABLE IF NOT EXISTS host_quality(" + strings.Join(defs, ",") + `);
 DROP TRIGGER IF EXISTS host_quality_i; DROP TRIGGER IF EXISTS host_quality_u;
 CREATE TRIGGER host_quality_i AFTER INSERT ON host_samples BEGIN ` + insert + ` END;
 CREATE TRIGGER host_quality_u AFTER UPDATE ON host_samples BEGIN DELETE FROM host_quality WHERE t=OLD.t;` + insert + ` END;
 CREATE TRIGGER IF NOT EXISTS host_quality_d AFTER DELETE ON host_samples BEGIN DELETE FROM host_quality WHERE t=OLD.t; END;`)
	return err
}
