package gateway

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWarpPruneSelection(t *testing.T) {
	a, f := fixture(t)
	a.readonly = false
	a.components["warp"] = true
	const addr = "162.159.192.1:2408"
	const other = "162.159.192.2:2408"
	row := M{"protocol": "wg", "endpoint": addr, "tested": true, "tested_at": 100, "durable": false,
		"official_ok": false, "official_count": 3, "official_success": 0, "official_blocked": true}
	measured := M{"protocol": "wg", "endpoint": other, "tested": true, "tested_at": 100, "durable": false, "loss_pct": 0}
	tcp := M{"protocol": "masque-h2", "endpoint": addr, "tested": true, "tested_at": 100, "durable": false}
	path := filepath.Join(a.base, "warp-scout-results.json")
	state := M{"collections": M{"wg": []any{row, measured}, "masque-h2": []any{tcp}}, "items": []any{row, tcp}, "previous": M{"wg": []any{row}}, "other": "kept"}
	if err := writeJSON(path, state); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(path)
	request := M{"operation": "prune", "items": []any{row}}
	reject := func() {
		t.Helper()
		if _, err := a.warpAction("/api/warp/scout", request); err == nil {
			t.Fatal("accepted unsafe removal")
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != string(original) {
			t.Fatal("changed on rejection", err)
		}
	}
	reject()
	request["confirmed"] = true
	request["items"] = []any{row, measured}
	reject()
	request["items"] = []any{M{"protocol": "wg", "endpoint": addr, "tested_at": 99}}
	reject()
	request["items"] = []any{row}
	a.scoutOperate.Lock()
	reject()
	a.scoutOperate.Unlock()
	f.responses = map[string]string{
		"warp-cli --accept-tos status":       "Status update: Connected",
		"warp-cli --accept-tos settings":     "WARP tunnel protocol: WireGuard",
		"warp-cli --accept-tos tunnel stats": "Endpoints: 162.159.192.1",
	}
	reject()
	f.responses = nil
	result, err := a.warpAction("/api/warp/scout", request)
	if err != nil || num(result["removed"]) != 1 {
		t.Fatal(result, err)
	}
	saved := M{}
	if err = readJSON(path, &saved); err != nil {
		t.Fatal(err)
	}
	lists := obj(saved["collections"])
	if len(arr(lists["wg"])) != 1 || obj(arr(lists["wg"])[0])["endpoint"] != other || len(arr(lists["masque-h2"])) != 1 ||
		len(arr(saved["items"])) != 1 || len(arr(obj(saved["previous"])["wg"])) != 1 || saved["current"] != nil || saved["other"] != "kept" {
		t.Fatal(saved)
	}
}

func TestWarpPruneProtectsEvidence(t *testing.T) {
	r := M{"protocol": "wg", "endpoint": "162.159.192.2:2408", "tested": true, "tested_at": 100, "durable": false}
	if !warpCandidatePrunable(r, M{}) {
		t.Fatal("failed candidate was not listed")
	}
	// Failed official attempts do not count as successful evidence and remain
	// removable when no other usable measurements exist.
	failedOfficial := clone(r)
	failedOfficial["official_ok"] = false
	failedOfficial["official_count"] = 3
	failedOfficial["official_success"] = 0
	failedOfficial["official_blocked"] = true
	if !warpCandidatePrunable(failedOfficial, M{}) {
		t.Fatal("official-only failure should remain removable")
	}
	for k, v := range (M{"handshake": true, "tested": false, "durable": true, "history_success": 50, "official_ok": true,
		"official_success": 100., "history_error": true, "current": true, "speed_kib_s": 10, "first_ms": 150, "rtt_ms": 0, "discovery_unconfirmed": true}) {
		row := clone(r)
		row[k] = v
		if warpCandidatePrunable(row, M{}) {
			t.Fatal(k)
		}
	}
}

func TestWarpBatchRequiresExistingSelection(t *testing.T) {
	a, _ := fixture(t)
	a.components["warp"] = true
	const addr = "162.159.198.1:443"
	if err := writeJSON(filepath.Join(a.base, "warp-scout-results.json"), M{"collections": M{"masque": []any{M{"endpoint": addr}}}}); err != nil {
		t.Fatal(err)
	}
	targets := []warpScanTarget{{"masque", addr}, {"masque-h2", addr}}
	if err := a.scanWarpTargets(context.Background(), &Job{}, targets, []string{"latency"}, true); err == nil || !strings.Contains(err.Error(), "重新选择") {
		t.Fatal(err)
	}
	request := M{"operation": "scan", "selected_only": true, "items": make([]any, warpSelectionLimit+1), "metrics": []any{"latency"}}
	if _, err := a.warpAction("/api/warp/scout", request); err == nil || !strings.Contains(err.Error(), "最多") {
		t.Fatal(err)
	}
}
