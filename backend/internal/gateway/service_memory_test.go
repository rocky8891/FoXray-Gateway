package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWarpSettingsCacheReducesCLICallsAndInvalidatesSafely(t *testing.T) {
	a, f := fixture(t)
	a.components["warp"] = true
	f.responses = map[string]string{
		"systemctl show warp-svc -p ActiveState -p SubState -p MainPID -p UnitFileState": "ActiveState=active\nSubState=running\nMainPID=1001\nUnitFileState=enabled",
		"warp-cli --accept-tos status":       "Status update: Connected",
		"warp-cli --accept-tos settings":     "WARP tunnel protocol: MASQUE\nHTTP Version: HTTP/3 with HTTP/2 fallback",
		"warp-cli --accept-tos tunnel stats": "Tunnel Protocol: MASQUE (HTTPS via UDP)\nEndpoints: 162.159.198.2:443, ::",
	}
	countSettings := func() int {
		n := 0
		for _, c := range f.calls {
			if strings.Join(c, " ") == "warp-cli --accept-tos settings" {
				n++
			}
		}
		return n
	}
	countStats := func() int {
		n := 0
		for _, c := range f.calls {
			if strings.Join(c, " ") == "warp-cli --accept-tos tunnel stats" {
				n++
			}
		}
		return n
	}

	got1 := a.warp()
	if !yes(got1["connected"]) || str(got1["protocol"]) != "MASQUE" || str(got1["masque_options"]) != "h3-with-h2-fallback" {
		t.Fatalf("unexpected initial warp state: %+v", got1)
	}
	if countSettings() != 1 {
		t.Fatalf("expected 1 settings call, got %d", countSettings())
	}

	// Expire only the 60s status cache while settings cache (5m) stays warm for the same PID.
	a.warpMu.Lock()
	a.warpAt = time.Now().Add(-65 * time.Second)
	a.warpMu.Unlock()
	got2 := a.warp()
	if !yes(got2["connected"]) || str(got2["protocol"]) != "MASQUE" || str(got2["masque_options"]) != "h3-with-h2-fallback" {
		t.Fatalf("settings cache lost fields: %+v", got2)
	}
	if countSettings() != 1 {
		t.Fatalf("settings should be served from 5m cache, got %d calls", countSettings())
	}
	if countStats() != 1 {
		t.Fatalf("tunnel stats should be served from 60s cache, got %d calls", countStats())
	}

	// PID change must force settings refresh.
	f.responses["systemctl show warp-svc -p ActiveState -p SubState -p MainPID -p UnitFileState"] =
		"ActiveState=active\nSubState=running\nMainPID=2002\nUnitFileState=enabled"
	f.responses["warp-cli --accept-tos settings"] = "WARP tunnel protocol: WireGuard"
	a.warpMu.Lock()
	a.warpAt = time.Now().Add(-65 * time.Second)
	a.warpMu.Unlock()
	got3 := a.warp()
	if str(got3["protocol"]) != "WireGuard" || countSettings() != 2 {
		t.Fatalf("PID change did not refresh settings: got=%+v calls=%d", got3, countSettings())
	}
	if countStats() != 2 {
		t.Fatalf("PID change should refresh the tunnel stats cache, got %d calls", countStats())
	}

	// Explicit invalidateWarp must also clear settings cache.
	f.responses["warp-cli --accept-tos settings"] = "WARP tunnel protocol: MASQUE\nHTTP Version: HTTP/2"
	a.invalidateWarp()
	got4 := a.warp()
	if str(got4["protocol"]) != "MASQUE" || str(got4["masque_options"]) != "h2-only" || countSettings() != 3 {
		t.Fatalf("invalidateWarp did not refresh settings: got=%+v calls=%d", got4, countSettings())
	}
}

func TestServiceMemoryParsingHelpers(t *testing.T) {
	rollup := `558b46985000-7ffd3b316000 ---p 00000000 00:00 0 [rollup]
Rss:              458760 kB
Pss:              455870 kB
Pss_Anon:         425700 kB
AnonHugePages:      2048 kB
`
	rss, pss, anon, thp := parseSmapsRollupBytes(rollup)
	if rss != 458760*1024 || pss != 455870*1024 || anon != 425700*1024 || thp != 2048*1024 {
		t.Fatalf("unexpected smaps_rollup parse: %d %d %d %d", rss, pss, anon, thp)
	}
	if hwm := parseProcStatusHWMBytes("Name:\twarp-svc\nVmHWM:\t  558220 kB\n"); hwm != 558220*1024 {
		t.Fatalf("unexpected VmHWM: %d", hwm)
	}
	maps := `558b5240f000-558b54578000 rw-p 00000000 00:00 0 [heap]
7f8704000000-7f8707e59000 rw-p 00000000 00:00 0
7f8707e59000-7f8708000000 ---p 00000000 00:00 0
7f8724000000-7f8727ebe000 rw-p 00000000 00:00 0
7f872c000000-7f872c020000 rw-p 00000000 00:00 0
7f8730000000-7f8733ffd000 rw-p 00000000 00:00 0 /usr/lib64/libfoo.so
`
	if got := count64MAnonArenasFromMaps(maps); got != 2 {
		t.Fatalf("expected 2 64M anon arenas >=1MiB, got %d", got)
	}
}

func TestServiceMemoryStorageSlopeGenerationsAndAPI(t *testing.T) {
	a, _ := fixture(t)
	ts := now()
	mib := int64(1024 * 1024)

	// Old generation (PID 100) had 480 MiB; new generation (PID 200) grew 110 -> 270 MiB over 80h (~48 MiB/day -> elevated).
	samples := []serviceMemorySample{
		{Time: ts - 96*3600, Service: "warp-svc", PID: 100, StartedUS: 1000, PSSBytes: 480 * mib, RSSBytes: 485 * mib, CgroupPeakBytes: 560 * mib},
		{Time: ts - 80*3600, Service: "warp-svc", PID: 200, StartedUS: 9000, PSSBytes: 110 * mib, RSSBytes: 112 * mib, AnonBytes: 70 * mib, HWMBytes: 120 * mib, CgroupBytes: 130 * mib, CgroupPeakBytes: 140 * mib, UDPSockets: 2, Arena64MCount: 1},
		{Time: ts - 24*3600, Service: "warp-svc", PID: 200, StartedUS: 9000, PSSBytes: 222 * mib, RSSBytes: 225 * mib, AnonBytes: 180 * mib, HWMBytes: 250 * mib, CgroupBytes: 245 * mib, CgroupPeakBytes: 280 * mib, UDPSockets: 4, Arena64MCount: 2},
		{Time: ts - 60, Service: "warp-svc", PID: 200, StartedUS: 9000, PSSBytes: 270 * mib, RSSBytes: 274 * mib, AnonBytes: 230 * mib, HWMBytes: 330 * mib, CgroupBytes: 295 * mib, CgroupPeakBytes: 340 * mib, UDPSockets: 4, Arena64MCount: 2},
		// High watermark service
		{Time: ts - 60, Service: "foxray-engine", PID: 300, StartedUS: 5000, PSSBytes: 530 * mib, RSSBytes: 535 * mib, CgroupPeakBytes: 800 * mib},
	}
	if err := a.host.storeServiceMemorySamples(ts, samples); err != nil {
		t.Fatal(err)
	}

	r := httptest.NewRequest(http.MethodGet, "/api/system/service-memory?hours=168", nil)
	w := httptest.NewRecorder()
	a.getAPI(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp M
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !yes(resp["supported"]) {
		t.Fatalf("expected supported=true: %+v", resp)
	}
	byName := map[string]M{}
	for _, item := range arr(resp["services"]) {
		row := obj(item)
		byName[str(row["service"])] = row
	}
	warp := byName["warp-svc"]
	if warp == nil {
		t.Fatalf("missing warp-svc in response: %+v", resp)
	}
	if int(num(warp["pid"])) != 200 || int(num(warp["sample_count"])) != 3 {
		t.Fatalf("old generation leaked into warp-svc summary: %+v", warp)
	}
	if str(warp["status"]) != "elevated" {
		t.Fatalf("expected elevated slope status for 48 MiB/day over 80h, got %+v", warp)
	}
	if slope := num(warp["slope_mib_per_day"]); slope < 47.0 || slope > 49.0 {
		t.Fatalf("unexpected slope_mib_per_day=%v", slope)
	}
	if eng := byName["foxray-engine"]; str(eng["status"]) != "high" {
		t.Fatalf("expected high status for 530 MiB PSS / 800 MiB cgroup peak, got %+v", eng)
	}

	// Bad hours parameter rejected.
	wBad := httptest.NewRecorder()
	a.getAPI(wBad, httptest.NewRequest(http.MethodGet, "/api/system/service-memory?hours=9999", nil))
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for out-of-range hours, got %d", wBad.Code)
	}

	// Retention prune removes expired rows cleanly.
	if err := a.pruneHostHistory(ts + 40*86400); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := a.histdb.QueryRow(`SELECT COUNT(*) FROM service_memory_samples`).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("expected all expired service_memory_samples pruned, remaining=%d", remaining)
	}

	// maybeRecordServiceMemory skips when readonly and throttles by 5m when active.
	calls := 0
	a.host.serviceMemoryCollector = func(ctx context.Context, services []string) []serviceMemorySample {
		calls++
		return []serviceMemorySample{{Time: ts, Service: "warp-svc", PID: 200, StartedUS: 9000, PSSBytes: 120 * mib}}
	}
	a.readonly = true
	a.host.maybeRecordServiceMemory(ts)
	if calls != 0 {
		t.Fatalf("expected readonly mode to skip recording, got %d calls", calls)
	}
	a.readonly = false
	a.host.maybeRecordServiceMemory(ts)
	a.host.maybeRecordServiceMemory(ts + 60)
	if calls != 1 {
		t.Fatalf("expected 5m throttle to allow only 1 call, got %d", calls)
	}
}
