package gateway

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWarpSmartUDPDefaultAndSources(t *testing.T) {
	a, _ := fixture(t)
	at := time.Now().Unix()
	base := a.planSmartUDP(nil, nil, nil, "", at, 3)
	if len(base.targets) != 21 || len(uniq(base.targets)) != 21 {
		t.Fatal(base.targets)
	}
	for _, ip := range []string{"162.159.198.1", "162.159.198.2", "162.159.199.1"} {
		for _, p := range scoutProtocols["masque"] {
			if !slices.Contains(base.targets, fmt.Sprintf("%s:%d", ip, p)) {
				t.Fatal("missing trial", ip, p)
			}
		}
	}
	const pinned = "162.159.198.1:500"
	const bad = "162.159.198.2:443"
	const stale = "162.159.199.34:443"
	const live = "162.159.199.35:500"
	const ok = "162.159.199.39:8443"
	const wrong = "162.159.199.42:8443"
	feeds := warpFeedSettings{Feeds: []warpFeed{{Content: stale, Updated: float64(at - 8*86400)}, {Content: ok + "\n127.0.0.1:443\n162.159.199.4:9999\n104.16.0.1:443\n" + bad, Updated: float64(at - 5)}}}
	if err := writeJSON(a.warpFeedPath("online"), feeds); err != nil {
		t.Fatal(err)
	}
	const success = "162.159.199.38:443"
	pool := warpRechecks{success: {lastGood: at - 10}, pinned: {failures: 1, lastTest: at}, bad: {failures: 1, lastTest: at}, "162.159.198.1:443": {failures: 1, lastTest: at}}
	official := M{"masque:162.159.199.1:443": nextWarpOfficial(nil, false, float64(at-3)), "wg:" + wrong: nextWarpOfficial(nil, true, float64(at))}
	current := M{"connected": true, "transport": "MASQUE UDP", "observed_endpoint_address": live}
	plan := a.planSmartUDP(pool, current, official, pinned, at, 0)
	if plan.targets[0] != pinned || plan.sources[live] != "official" || plan.sources[success] != "history" || plan.sources[ok] != "feed" || plan.skipped != 3 || len(plan.targets) > 24 || len(uniq(plan.targets)) != len(plan.targets) {
		t.Fatal(plan)
	}
	for _, addr := range []string{bad, stale, wrong, "162.159.199.1:443", "162.159.199.4:9999", "127.0.0.1:443", "104.16.0.1:443"} {
		if slices.Contains(plan.targets, addr) {
			t.Fatal("invalid or cooling", addr)
		}
	}
}

func TestWarpSmartUDPBudgetAndLearning(t *testing.T) {
	a, _ := fixture(t)
	a.readonly = false
	at := time.Now().Unix()
	pool := warpRechecks{}
	var entries []string
	for i := 10; i < 100; i++ {
		addr := fmt.Sprintf("162.159.198.%d:443", i)
		pool[addr] = warpRecheck{lastGood: at - 10, success: 1, latency: float64(i)}
		entries = append(entries, fmt.Sprintf("162.159.197.%d:443", i))
		a.rememberWarpUDP(fmt.Sprintf("162.159.199.%d:500", i), at+int64(i)-100)
	}
	var learned map[string]int64
	if err := readJSON(filepath.Join(a.base, warpLearnedFile), &learned); err != nil || len(learned) != 64 || learned["162.159.199.99:500"] != at-1 {
		t.Fatal(err, len(learned))
	}
	if len(recentWarpSeeds(learned, at+officialWindow)) != 0 {
		t.Fatal("expired seeds")
	}
	feeds := warpFeedSettings{Feeds: []warpFeed{{Content: strings.Join(entries, "\n"), Updated: float64(at - 1)}}}
	if err := writeJSON(a.warpFeedPath("bestcf"), feeds); err != nil {
		t.Fatal(err)
	}
	p := a.planSmartUDP(pool, nil, nil, "162.159.198.2:443", at, 1)
	if len(p.targets) != 24 || countSources(p.sources, "current", "official", "builtin") != 7 || countSources(p.sources, "feed") != 5 || countSources(p.sources, "history") != 10 || countSources(p.sources, "explore") != 2 || p.sources["162.159.198.10:443"] != "history" || p.sources["162.159.199.99:500"] != "official" {
		t.Fatal(p)
	}
}
