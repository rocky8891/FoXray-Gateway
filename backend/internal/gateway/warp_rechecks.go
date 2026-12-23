package gateway

import (
	"context"
	"slices"
	"sort"
	"time"
)

// A historical result can reserve a fresh test, never authorize a switch.
// warp_quality only records rounds in which some endpoint passed all HTTPS probes.
type warpRecheck struct {
	lastGood, lastTest int64
	failures           int
	legacy             bool
	success, latency   float64
}

type warpRechecks map[string]warpRecheck

func (a *App) warpRechecks(ctx context.Context, protocol string, at int64) (warpRechecks, error) {
	db := a.historyReader()
	if db == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	// Read one summary per target. The primary key covers the lookup of the
	// latest sample and the count of failures since the last complete round.
	rows, err := db.QueryContext(ctx, `
 WITH recent AS (
   SELECT protocol,endpoint,max(t) AS last_test,max(CASE WHEN ok=1 THEN t END) AS last_ok,
          avg(ok) AS success,coalesce(avg(CASE WHEN ok=1 AND latency>0 THEN latency END),1e9) AS latency
   FROM warp_quality WHERE protocol IN (?1,?2,?5) AND t BETWEEN ?3 AND ?4
   GROUP BY protocol,endpoint
 )
 SELECT r.endpoint,r.last_test,r.protocol<>?2,coalesce(q.ok=1 AND q.loss BETWEEN 0 AND 20,0),
   CASE WHEN r.protocol<>?2 OR q.ok=1 THEN 0 ELSE (
     SELECT count(*) FROM warp_quality f WHERE f.protocol=r.protocol AND f.endpoint=r.endpoint
       AND f.t>coalesce(r.last_ok,?3-1) AND f.t<=r.last_test
   ) END, r.success, r.latency
 FROM recent r JOIN warp_quality q ON q.protocol=r.protocol AND q.endpoint=r.endpoint AND q.t=r.last_test`,
		protocol, warpQualityKey(protocol), at-30*86400, at, protocol+"@official-sni-direct-v2")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	pool := warpRechecks{}
	for rows.Next() {
		var endpoint string
		var entry warpRecheck
		var good bool
		if err := rows.Scan(&endpoint, &entry.lastTest, &entry.legacy, &good, &entry.failures, &entry.success, &entry.latency); err != nil {
			return nil, err
		}
		if entry.legacy && (!good || pool[endpoint].lastTest != 0) {
			continue
		}
		if good {
			entry.lastGood = entry.lastTest
		}
		pool[endpoint] = entry
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return pool, nil
}

func (r warpRecheck) cooling(at int64) bool {
	if r.failures == 0 {
		return false
	}
	return at-r.lastTest < min(86400, int64(1800)<<min(6, r.failures-1))
}

// Preserve the active control, the user-selected scope and the discovery budget.
// Do not resurrect a removed feed entry or expand smart UDP to a whole /24.
func (pool warpRechecks) plan(opts *warpDiscoveryOptions, proto string, port int, targets []string, pinned string, previous []any, official M, at int64) (preferred, scheduled []string, skipped int) {
	allowed := func(addr string) bool {
		if opts.smart && proto == "masque" {
			return slices.Contains(targets, addr)
		}
		return opts.matches(addr, port)
	}
	cooling := func(addr string) bool {
		return opts.smart && addr != pinned && (pool[addr].cooling(at) || warpCooldownUntil(obj(official[proto+":"+addr])) > float64(at))
	}
	for addr, h := range pool {
		if addr != pinned && h.lastGood != 0 && h.failures == 0 && allowed(addr) && !cooling(addr) {
			preferred = append(preferred, addr)
		}
	}
	sort.Slice(preferred, func(i, j int) bool {
		left, right := pool[preferred[i]], pool[preferred[j]]
		if left.legacy != right.legacy {
			return !left.legacy
		}
		if left.lastGood != right.lastGood {
			return left.lastGood > right.lastGood
		}
		return preferred[i] < preferred[j]
	})
	if len(preferred) > 3 {
		preferred = preferred[:3]
	}
	for _, v := range previous {
		if len(preferred) >= 3 {
			break
		}
		row := obj(v)
		addr := str(row["endpoint"])
		age := float64(at) - num(row["tested_at"])
		if row["probe_profile"] != scoutProbeProfile || yes(row["discovery_unconfirmed"]) || pool[addr].lastTest != 0 {
			continue
		}
		if addr != pinned && age >= -1 && age < 30*86400 && yes(row["durable"]) && fullWarpHTTPS(row) && row["loss_pct"] != nil && num(row["loss_pct"]) <= 20 && allowed(addr) && !cooling(addr) && !slices.Contains(preferred, addr) {
			preferred = append(preferred, addr)
		}
	}
	for _, addr := range targets {
		if cooling(addr) {
			skipped++
			continue
		}
		if addr != pinned && !slices.Contains(preferred, addr) {
			scheduled = append(scheduled, addr)
		}
	}
	remaining := 64 - len(preferred)
	if pinned != "" {
		remaining--
	}
	scheduled = scheduled[:min(remaining, len(scheduled))]
	return
}
