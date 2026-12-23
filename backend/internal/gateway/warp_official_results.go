package gateway

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const officialWindow = 30 * 86400

// All updates run under warpOperate. The old {connected,checked_at} entries
// count as one observation, without importing task logs or scout successes.
func (a *App) warpOfficialRecords() (M, error) {
	rows := M{}
	err := readJSON(filepath.Join(a.base, "warp-official-results.json"), &rows)
	if errors.Is(err, os.ErrNotExist) {
		return M{}, nil
	}
	if err != nil || rows == nil {
		return nil, errors.New("无法读取官方连接记录，已暂停端点切换")
	}
	return rows, nil
}

func (a *App) recordWarpOfficial(j *Job, protocol, endpoint string, connected bool) {
	if endpoint == "" {
		return
	}
	rows, err := a.warpOfficialRecords()
	if err == nil {
		key := protocol + ":" + endpoint
		rows[key] = nextWarpOfficial(obj(rows[key]), connected, now())
		err = writeJSON(filepath.Join(a.base, "warp-official-results.json"), rows)
	}
	if err != nil {
		a.jobDetail(j, "官方连接结果未保存，请检查记录文件和磁盘空间")
	}
}

// Only real official attempts go here. Import one explicit legacy result,
// never infer retries from failure counters or from independent probes.
func recentOfficialAttempts(record M, t float64) []any {
	events := arr(record["attempts"])
	if _, ok := record["connected"].(bool); ok && len(events) == 0 {
		events = []any{M{"at": record["checked_at"], "ok": record["connected"]}}
	}
	out := make([]any, 0, min(len(events), 128))
	for _, event := range events {
		row := obj(event)
		at := num(row["at"])
		if _, ok := row["ok"].(bool); ok && at > t-officialWindow && at <= t {
			out = append(out, row)
		}
	}
	return out[max(0, len(out)-128):]
}
func nextWarpOfficial(prev M, connected bool, t float64) M {
	events := append(recentOfficialAttempts(prev, t), M{"at": t, "ok": connected})
	result := M{"connected": connected, "checked_at": t, "attempts": events[max(0, len(events)-128):]}
	if !connected {
		count := 1
		if prev["connected"] == false && t-num(prev["checked_at"]) < officialWindow {
			count += max(1, int(num(prev["failures"])))
		}
		result["failures"] = count
		// Preserve the reset boundary if this same endpoint later fails.
		last := num(prev["last_success_at"])
		if yes(prev["connected"]) {
			last = num(prev["checked_at"])
		}
		if last > t-officialWindow {
			result["last_success_at"] = last
		}
	}
	return result
}

func warpCooldownUntil(result M) float64 {
	if result["connected"] != false {
		return 0
	}
	hours := min(24, 1<<min(5, max(0, int(num(result["failures"]))-1)))
	return num(result["checked_at"]) + float64(hours*3600)
}

// Count distinct endpoints, not retries or failed independent probes.
func warpProtocolGuard(records M, protocol string, t float64) M {
	since := t - officialWindow
	for key, v := range records {
		if strings.HasPrefix(key, protocol+":") {
			r := obj(v)
			since = max(since, num(r["last_success_at"]))
			if yes(r["connected"]) {
				since = max(since, num(r["checked_at"]))
			}
		}
	}
	count, last := 0, 0.
	for key, v := range records {
		r := obj(v)
		if strings.HasPrefix(key, protocol+":") && r["connected"] == false && num(r["checked_at"]) > since {
			count++
			last = max(last, num(r["checked_at"]))
		}
	}
	guard := M{"failed_endpoints": count}
	if count >= 3 && last+6*3600 > t {
		guard["until"] = last + 6*3600
	}
	return guard
}

func applyWarpOfficial(r, result, guard M, t float64) {
	for _, k := range []string{"official_ok", "official_at", "official_count", "official_success", "official_failures", "cooldown_until", "protocol_until", "official_blocked"} {
		delete(r, k)
	}
	events := recentOfficialAttempts(result, t)
	if len(events) > 0 {
		wins := 0
		for _, v := range events {
			if yes(obj(v)["ok"]) {
				wins++
			}
		}
		r["official_count"] = len(events)
		r["official_success"] = float64(wins) * 100 / float64(len(events))
	}
	if yes(r["current"]) {
		return
	}
	if v, ok := result["connected"].(bool); ok {
		r["official_ok"], r["official_at"] = v, result["checked_at"]
		if !v {
			r["official_failures"] = max(1, int(num(result["failures"])))
		}
	}
	if until := warpCooldownUntil(result); until > t {
		r["cooldown_until"] = until
	}
	if until := num(guard["until"]); until > t {
		r["protocol_until"] = until
	}
	r["official_blocked"] = yes(guard["unavailable"]) || r["cooldown_until"] != nil || r["protocol_until"] != nil
}

func officialWarpCoolingDown(row M) bool {
	return yes(row["official_blocked"]) || warpCooldownUntil(M{"connected": row["official_ok"], "checked_at": row["official_at"], "failures": row["official_failures"]}) > now()
}

func warpOfficialPenalty(row M) float64 {
	if row["official_ok"] == false && now()-num(row["official_at"]) < officialWindow {
		return 10 * min(3., max(1., num(row["official_failures"])))
	}
	return 0
}

func (a *App) warpSwitchGuard(protocol, target string) error {
	if target == "" {
		return nil
	}
	records, err := a.warpOfficialRecords()
	if err != nil {
		return err
	}
	t := now()
	if warpCooldownUntil(obj(records[protocol+":"+target])) > t {
		return errors.New("该端点官方连接失败，冷却期间不切换，原隧道未更改")
	}
	if warpProtocolGuard(records, protocol, t)["until"] != nil {
		return errors.New("该协议多个端点官方连接失败，暂停切换，原隧道未更改")
	}
	return nil
}
