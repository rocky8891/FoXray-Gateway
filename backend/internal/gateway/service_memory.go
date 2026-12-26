package gateway

import (
	"context"
	"database/sql"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	serviceMemorySampleInterval    = 5 * time.Minute
	serviceMemoryElevatedPSSMiB    = 384.0
	serviceMemoryHighPSSMiB        = 512.0
	serviceMemoryHighCgroupPeakMiB = 768.0
	serviceMemorySlopeWarnMiBDay   = 40.0
	serviceMemorySlopeMinHours     = 6.0
	serviceMemorySlopeWarnHours    = 72.0
	mibBytes                       = 1024.0 * 1024.0
)

var trackedMemoryServices = []string{
	"warp-svc",
	"foxray-engine",
	"foxray",
	"foxray-dns",
	"dnsmasq",
}

type serviceMemorySample struct {
	Time            float64 `json:"t"`
	Service         string  `json:"service"`
	PID             int     `json:"pid"`
	StartedUS       int64   `json:"started_us"`
	RSSBytes        int64   `json:"rss_bytes"`
	PSSBytes        int64   `json:"pss_bytes"`
	AnonBytes       int64   `json:"anon_bytes"`
	THPBytes        int64   `json:"thp_bytes"`
	HWMBytes        int64   `json:"hwm_bytes"`
	CgroupBytes     int64   `json:"cgroup_bytes"`
	CgroupPeakBytes int64   `json:"cgroup_peak_bytes"`
	UDPSockets      int     `json:"udp_sockets"`
	Arena64MCount   int     `json:"arena_64m_count"`
}

func installServiceMemoryHistory(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS service_memory_samples(
		t REAL NOT NULL,
		service TEXT NOT NULL,
		pid INTEGER NOT NULL,
		started_us INTEGER NOT NULL DEFAULT 0,
		rss_bytes INTEGER NOT NULL DEFAULT 0,
		pss_bytes INTEGER NOT NULL DEFAULT 0,
		anon_bytes INTEGER NOT NULL DEFAULT 0,
		thp_bytes INTEGER NOT NULL DEFAULT 0,
		hwm_bytes INTEGER NOT NULL DEFAULT 0,
		cgroup_bytes INTEGER NOT NULL DEFAULT 0,
		cgroup_peak_bytes INTEGER NOT NULL DEFAULT 0,
		udp_sockets INTEGER NOT NULL DEFAULT 0,
		arena_64m_count INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY(service,t)
	) WITHOUT ROWID;
	CREATE INDEX IF NOT EXISTS service_memory_time ON service_memory_samples(t);`)
	return err
}

func (h *HostMonitor) maybeRecordServiceMemory(stamp float64) {
	if h == nil || h.app == nil || h.app.histdb == nil || h.app.readonly {
		return
	}
	if !h.lastServiceMemory.IsZero() && time.Since(h.lastServiceMemory) < serviceMemorySampleInterval {
		return
	}
	collector := h.serviceMemoryCollector
	if collector == nil {
		collector = collectSystemdServiceMemory
	}
	ctx, cancel := context.WithTimeout(h.app.ctx, 8*time.Second)
	defer cancel()
	samples := collector(ctx, trackedMemoryServices)
	h.lastServiceMemory = time.Now()
	if len(samples) == 0 {
		return
	}
	if stamp <= 0 {
		stamp = now()
	}
	_ = h.storeServiceMemorySamples(stamp, samples)
}

func (h *HostMonitor) storeServiceMemorySamples(stamp float64, samples []serviceMemorySample) error {
	if h == nil || h.app == nil || h.app.histdb == nil || len(samples) == 0 {
		return nil
	}
	tx, err := h.app.histdb.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`INSERT OR REPLACE INTO service_memory_samples(
		t,service,pid,started_us,rss_bytes,pss_bytes,anon_bytes,thp_bytes,hwm_bytes,cgroup_bytes,cgroup_peak_bytes,udp_sockets,arena_64m_count
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, s := range samples {
		ts := s.Time
		if ts <= 0 {
			ts = stamp
		}
		if _, err := stmt.Exec(
			ts, s.Service, s.PID, s.StartedUS,
			s.RSSBytes, s.PSSBytes, s.AnonBytes, s.THPBytes, s.HWMBytes,
			s.CgroupBytes, s.CgroupPeakBytes, s.UDPSockets, s.Arena64MCount,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (h *HostMonitor) serviceMemoryReport(ctx context.Context, hours float64) (M, error) {
	if h == nil || h.app == nil || h.app.histdb == nil {
		return M{"supported": false, "hours": hours, "services": []any{}}, nil
	}
	end := now()
	start := end - hours*3600
	ctx, cancel := context.WithTimeout(ctx, historyQueryTimeout)
	defer cancel()
	rows, err := h.app.historyReader().QueryContext(ctx, `SELECT
		t,service,pid,started_us,rss_bytes,pss_bytes,anon_bytes,thp_bytes,hwm_bytes,cgroup_bytes,cgroup_peak_bytes,udp_sockets,arena_64m_count
		FROM service_memory_samples WHERE t>=? AND t<=? ORDER BY service,t`, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byService := map[string][]serviceMemorySample{}
	for rows.Next() {
		var s serviceMemorySample
		if err := rows.Scan(
			&s.Time, &s.Service, &s.PID, &s.StartedUS,
			&s.RSSBytes, &s.PSSBytes, &s.AnonBytes, &s.THPBytes, &s.HWMBytes,
			&s.CgroupBytes, &s.CgroupPeakBytes, &s.UDPSockets, &s.Arena64MCount,
		); err != nil {
			return nil, err
		}
		byService[s.Service] = append(byService[s.Service], s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	items := make([]any, 0, len(trackedMemoryServices))
	seen := map[string]bool{}
	for _, svc := range trackedMemoryServices {
		seen[svc] = true
		if list := byService[svc]; len(list) > 0 {
			items = append(items, summarizeServiceMemorySeries(svc, list))
		}
	}
	for svc, list := range byService {
		if !seen[svc] && len(list) > 0 {
			items = append(items, summarizeServiceMemorySeries(svc, list))
		}
	}
	return M{
		"supported": true,
		"start":     start,
		"end":       end,
		"hours":     hours,
		"thresholds": M{
			"elevated_pss_mib":      serviceMemoryElevatedPSSMiB,
			"high_pss_mib":          serviceMemoryHighPSSMiB,
			"high_cgroup_peak_mib":  serviceMemoryHighCgroupPeakMiB,
			"slope_warn_mib_day":    serviceMemorySlopeWarnMiBDay,
			"slope_warn_min_hours":  serviceMemorySlopeWarnHours,
			"sample_interval_sec":   int(serviceMemorySampleInterval.Seconds()),
			"auto_kill_enabled":     false,
		},
		"services": items,
	}, nil
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func summarizeServiceMemorySeries(service string, samples []serviceMemorySample) M {
	latest := samples[len(samples)-1]
	// Restrict slope and deltas strictly to the latest (PID, StartedUS) generation.
	gen := make([]serviceMemorySample, 0, len(samples))
	for _, s := range samples {
		if s.PID == latest.PID && s.StartedUS == latest.StartedUS {
			gen = append(gen, s)
		}
	}
	first := gen[0]
	observedHours := max(0., (latest.Time-first.Time)/3600.0)
	pssMiB := float64(latest.PSSBytes) / mibBytes
	rssMiB := float64(latest.RSSBytes) / mibBytes
	anonMiB := float64(latest.AnonBytes) / mibBytes
	thpMiB := float64(latest.THPBytes) / mibBytes
	hwmMiB := float64(latest.HWMBytes) / mibBytes
	cgMiB := float64(latest.CgroupBytes) / mibBytes
	cgPeakMiB := float64(latest.CgroupPeakBytes) / mibBytes

	var slopeMiBDay *float64
	if observedHours >= serviceMemorySlopeMinHours {
		v := round2((float64(latest.PSSBytes-first.PSSBytes) / mibBytes) / (observedHours / 24.0))
		slopeMiBDay = &v
	}

	windowDelta := func(windowHours float64) any {
		cutoff := latest.Time - windowHours*3600
		if first.Time > latest.Time-(windowHours*0.5)*3600 {
			return nil
		}
		ref := first
		for _, s := range gen {
			if s.Time >= cutoff {
				ref = s
				break
			}
		}
		if latest.Time-ref.Time < 3600 {
			return nil
		}
		return round2(float64(latest.PSSBytes-ref.PSSBytes) / mibBytes)
	}

	status := "normal"
	reasons := []string{}
	if pssMiB >= serviceMemoryHighPSSMiB {
		status = "high"
		reasons = append(reasons, "PSS 达到维护高水位阈值")
	}
	if cgPeakMiB >= serviceMemoryHighCgroupPeakMiB {
		status = "high"
		reasons = append(reasons, "cgroup 历史峰值达到高水位阈值")
	}
	if status != "high" {
		if pssMiB >= serviceMemoryElevatedPSSMiB {
			status = "elevated"
			reasons = append(reasons, "PSS 偏高，建议持续观察")
		}
		if slopeMiBDay != nil && observedHours >= serviceMemorySlopeWarnHours && *slopeMiBDay >= serviceMemorySlopeWarnMiBDay {
			status = "elevated"
			reasons = append(reasons, "同进程连续 72 小时以上日均 PSS 增速偏高")
		}
	}

	out := M{
		"service":           service,
		"pid":               latest.PID,
		"started_us":        latest.StartedUS,
		"latest_at":         latest.Time,
		"sample_count":      len(gen),
		"observed_hours":    round2(observedHours),
		"rss_mib":           round2(rssMiB),
		"pss_mib":           round2(pssMiB),
		"anon_mib":          round2(anonMiB),
		"thp_mib":           round2(thpMiB),
		"hwm_mib":           round2(hwmMiB),
		"cgroup_mib":        round2(cgMiB),
		"cgroup_peak_mib":   round2(cgPeakMiB),
		"udp_sockets":       latest.UDPSockets,
		"arena_64m_count":   latest.Arena64MCount,
		"delta_24h_mib":     windowDelta(24),
		"delta_72h_mib":     windowDelta(72),
		"delta_7d_mib":      windowDelta(168),
		"status":            status,
		"reasons":           reasons,
		"generation_start":  first.Time,
		"generation_pss_mb": round2(float64(first.PSSBytes) / mibBytes),
	}
	if slopeMiBDay != nil {
		out["slope_mib_per_day"] = *slopeMiBDay
	} else {
		out["slope_mib_per_day"] = nil
	}
	return out
}

func parseSmapsRollupBytes(raw string) (rss, pss, anon, thp int64) {
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		kib, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "Rss:":
			rss = kib * 1024
		case "Pss:":
			pss = kib * 1024
		case "Pss_Anon:":
			anon = kib * 1024
		case "AnonHugePages:":
			thp = kib * 1024
		}
	}
	return
}

func parseProcStatusHWMBytes(raw string) int64 {
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "VmHWM:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kib, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
					return kib * 1024
				}
			}
		}
	}
	return 0
}

func count64MAnonArenasFromMaps(raw string) int {
	const align64M = uint64(64 * 1024 * 1024)
	seen := map[uint64]bool{}
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[1] != "rw-p" {
			continue
		}
		// Anonymous mappings have 5 fields (no pathname) or explicit [anon].
		if len(fields) >= 6 && fields[5] != "[anon]" {
			continue
		}
		bounds := strings.SplitN(fields[0], "-", 2)
		if len(bounds) != 2 {
			continue
		}
		start, err1 := strconv.ParseUint(bounds[0], 16, 64)
		end, err2 := strconv.ParseUint(bounds[1], 16, 64)
		if err1 != nil || err2 != nil || end <= start {
			continue
		}
		if start%align64M == 0 && end-start >= 1024*1024 {
			seen[start] = true
		}
	}
	return len(seen)
}
