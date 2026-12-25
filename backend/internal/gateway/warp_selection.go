package gateway

import (
	"errors"
	"fmt"
	"net"
	"path/filepath"
)

const (
	warpScanBatch      = 10
	warpSelectionLimit = 100
)

func warpSelectionPresent(collections M, targets []warpScanTarget) bool {
	present := make(map[warpScanTarget]bool)
	for proto, rows := range collections {
		for _, v := range arr(rows) {
			present[warpScanTarget{proto, str(obj(v)["endpoint"])}] = true
		}
	}
	for _, target := range targets {
		if !present[target] {
			return false
		}
	}
	return true
}

// Use the same predicate for display and commit. A stale probe profile alone
// says nothing about whether the row still has useful measurements.
func warpCandidatePrunable(row, current M) bool {
	addr := str(row["endpoint"])
	if !endpointValid(addr) || !yes(row["tested"]) || num(row["tested_at"]) <= 0 ||
		row["durable"] != false || yes(row["handshake"]) || yes(row["discovery_unconfirmed"]) ||
		yes(row["current"]) || yes(row["history_error"]) || num(row["history_success"]) > 0 {
		return false
	}
	// An official failure is not useful evidence by itself. Keep successful
	// official history protected, but allow a candidate with only failed
	// official attempts to be removed from the candidate list.
	if yes(row["official_ok"]) || num(row["official_success"]) > 0 {
		return false
	}
	for _, field := range []string{"rtt_ms", "loss_pct", "speed_kib_s", "true_latency_ms", "first_ms", "median_ms"} {
		if row[field] != nil {
			return false
		}
	}
	if addr == str(current["override"]) || addr == str(current["endpoint_address"]) || addr == str(current["observed_endpoint_address"]) {
		return false
	}
	// With only an IP from the client, protect every port on that IP.
	if yes(current["connected"]) && scoutProtocol(current) == str(row["protocol"]) {
		host, _, _ := net.SplitHostPort(addr)
		if str(current["endpoint"]) == host || str(current["endpoint"]) == "" && str(current["endpoint_address"]) == "" {
			return false
		}
	}
	return true
}

func (a *App) pruneWarpSelection(d M) (M, error) {
	items := arr(d["items"])
	if !yes(d["confirmed"]) || len(items) == 0 || len(items) > warpSelectionLimit {
		return nil, errors.New("请确认要清理的无数据端点及数量")
	}
	remove := make(map[warpScanTarget]float64, len(items))
	for _, v := range items {
		r := obj(v)
		key := warpScanTarget{str(r["protocol"]), str(r["endpoint"])}
		if _, ok := scoutProtocols[key.protocol]; !ok || !endpointValid(key.endpoint) || num(r["tested_at"]) <= 0 || remove[key] != 0 {
			return nil, errors.New("待清理的候选端点无效或重复")
		}
		remove[key] = num(r["tested_at"])
	}
	if !a.warpEvaluation.TryLock() {
		return nil, errors.New("优选或自动复测中，请稍后清理")
	}
	defer a.warpEvaluation.Unlock()
	if !a.warpOperate.TryLock() {
		return nil, errors.New("WARP 连接操作中，请稍后清理")
	}
	defer a.warpOperate.Unlock()
	if !a.scoutOperate.TryLock() {
		return nil, errors.New("候选检测中，请稍后清理")
	}
	defer a.scoutOperate.Unlock()
	// Enrich a copy for validation; persist only the original lists and never
	// replace the previous discovery snapshot, official records or quality DB.
	path := filepath.Join(a.base, "warp-scout-results.json")
	state := M{}
	if err := readJSON(path, &state); err != nil || state == nil {
		return nil, errors.New("候选列表读取失败，未清理")
	}
	a.invalidateWarp()
	view := a.enrichScoutStatus(clone(state))
	current := obj(view["current"])
	changed := errors.New("候选列表或检测结果已变化，未清理，请刷新后重新选择")
	approved := make(map[warpScanTarget]bool)
	for proto, rows := range obj(view["collections"]) {
		for _, v := range arr(rows) {
			r := obj(v)
			key := warpScanTarget{proto, str(r["endpoint"])}
			if stamp, ok := remove[key]; ok {
				if approved[key] || stamp != num(r["tested_at"]) || !warpCandidatePrunable(r, current) {
					return nil, changed
				}
				approved[key] = true
			}
		}
	}
	if len(approved) != len(remove) {
		return nil, changed
	}
	filter := func(proto string, rows []any) []any {
		kept := rows[:0]
		for _, v := range rows {
			r := obj(v)
			if !approved[warpScanTarget{firstNonempty(proto, str(r["protocol"])), str(r["endpoint"])}] {
				kept = append(kept, v)
			}
		}
		return kept
	}
	collections := obj(state["collections"])
	for proto, rows := range collections {
		if list, ok := rows.([]any); ok {
			collections[proto] = filter(proto, list)
		}
	}
	if rows, ok := state["items"].([]any); ok {
		state["items"] = filter("", rows)
	}
	if err := writeJSON(path, state); err != nil {
		return nil, errors.New("候选列表保存失败")
	}
	return M{"ok": true, "removed": len(remove), "message": fmt.Sprintf("已移除 %d 个无有效数据的候选端点", len(remove))}, nil
}
