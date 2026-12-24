package gateway

import (
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const warpSmartLimit = 24
const warpLearnedFile = "warp-udp-seeds.json"

// A hint reserves a test, never an official verification, switch or metric key.
func warpUDPSeed(m M) string {
	if !yes(m["connected"]) || scoutProtocol(m) != "masque" || str(m["transport"]) != "MASQUE UDP" {
		return ""
	}
	return firstNonempty(str(m["endpoint_address"]), str(m["observed_endpoint_address"]))
}

func validWarpUDP(address string) bool {
	return (&warpDiscoveryOptions{allowedPorts: scoutProtocols["masque"]}).matches(address, 0)
}

func recentWarpSeeds(seeds map[string]int64, at int64) []string {
	var addrs []string
	for addr, t := range seeds {
		if t <= at && t > at-officialWindow && validWarpUDP(addr) {
			addrs = append(addrs, addr)
		}
	}
	sort.Slice(addrs, func(i, j int) bool {
		a, b := addrs[i], addrs[j]
		if seeds[a] != seeds[b] {
			return seeds[a] > seeds[b]
		}
		return a < b
	})
	return addrs[:min(len(addrs), 64)]
}

// Single writer: the existing successful latency monitor round. No new timer.
func (a *App) rememberWarpUDP(addr string, at int64) {
	if a.readonly || !validWarpUDP(addr) {
		return
	}
	path := filepath.Join(a.base, warpLearnedFile)
	seeds := map[string]int64{}
	if err := readJSON(path, &seeds); (err != nil && !os.IsNotExist(err)) || seeds == nil {
		return
	}
	if last := seeds[addr]; last <= at && last > at-86400 {
		return
	}
	seeds[addr] = at
	fresh := map[string]int64{}
	for _, k := range recentWarpSeeds(seeds, at) {
		fresh[k] = seeds[k]
	}
	_ = writeJSON(path, fresh)
}

type warpSmartPlan struct {
	targets []string
	sources map[string]string
	skipped int
}

func (a *App) planSmartUDP(pool warpRechecks, current, official M, pinned string, at int64, seed int) warpSmartPlan {
	learned := map[string]int64{}
	if readJSON(filepath.Join(a.base, warpLearnedFile), &learned) != nil || learned == nil {
		learned = map[string]int64{}
	}
	for k, row := range official {
		if strings.HasPrefix(k, "masque:") && yes(obj(row)["connected"]) {
			addr := strings.TrimPrefix(k, "masque:")
			learned[addr] = max(learned[addr], int64(num(obj(row)["checked_at"])))
		}
	}
	var history []string
	for addr, h := range pool {
		if h.lastGood > at-officialWindow && h.lastGood <= at && !h.legacy && h.failures == 0 && validWarpUDP(addr) {
			history = append(history, addr)
		}
	}
	sort.Slice(history, func(i, j int) bool {
		a, b := pool[history[i]], pool[history[j]]
		if a.success != b.success {
			return a.success > b.success
		}
		if a.latency != b.latency {
			return a.latency < b.latency
		}
		if a.lastGood != b.lastGood {
			return a.lastGood > b.lastGood
		}
		return history[i] < history[j]
	})
	// Only cached public MASQUE ingress candidates from subscriptions. Custom
	// discovery can still test other public addresses when explicitly selected.
	type group struct {
		name    string
		entries []string
		quota   int
	}
	officialPeers := append([]string{warpUDPSeed(current)}, recentWarpSeeds(learned, at)...)
	// This address passed a direct MASQUE UDP 443 test. Other ports are trials.
	base := append([]string{"162.159.199.1:443"}, smartUDP("")...)
	var feeds [][]string
	opts := warpDiscoveryOptions{allowedPorts: scoutProtocols["masque"], networks: []netip.Prefix{
		netip.MustParsePrefix("162.159.197.0/24"), netip.MustParsePrefix("162.159.198.0/24"), netip.MustParsePrefix("162.159.199.0/24"), warpV6MASQUE[0], warpV6MASQUE[1],
	}}
	for _, s := range []string{"bestcf", "online"} {
		for _, f := range a.readWarpFeeds(s).Feeds {
			if f.Updated <= float64(at+1) && f.Updated > float64(at-7*86400) {
				rows := opts.listTargets(f.Content, 0)
				if len(rows) > 0 {
					feeds = append(feeds, rows)
				}
			}
		}
	}
	var subscribed []string
	for n := 0; n < 64; n++ {
		for _, feed := range feeds {
			if n < len(feed) {
				subscribed = append(subscribed, feed[(n+seed)%len(feed)])
			}
		}
	}
	// Limit expansion to known ingress or independently successful IPs, never
	// expand a subscription alone. Rotate other ports to avoid a fixed tail.
	var explore []string
	ips := []string{"162.159.199.1"}
	seenIP := map[string]bool{"162.159.199.1": true}
	for _, addr := range history {
		host, _, _ := net.SplitHostPort(addr)
		if !seenIP[host] && len(ips) < 24 {
			ips = append(ips, host)
			seenIP[host] = true
		}
	}
	ports := scoutProtocols["masque"]
	for n := range ports {
		for _, host := range ips {
			explore = append(explore, net.JoinHostPort(host, strconv.Itoa(ports[(seed+n)%len(ports)])))
		}
	}
	plan := warpSmartPlan{sources: map[string]string{}}
	seen := map[string]bool{}
	add := func(addr, source string) bool {
		if len(plan.targets) >= warpSmartLimit || seen[addr] || !validWarpUDP(addr) {
			return false
		}
		seen[addr] = true
		if addr != pinned && (pool[addr].cooling(at) || warpCooldownUntil(obj(official["masque:"+addr])) > float64(at)) {
			plan.skipped++
			return false
		}
		plan.targets = append(plan.targets, addr)
		plan.sources[addr] = source
		return true
	}
	add(pinned, "current")
	groups := []group{{"official", officialPeers, 2}, {"history", history, 10}, {"builtin", base, 7}, {"feed", subscribed, 5}, {"explore", explore, 2}}
	// Current, observed and built-in peers share seven slots. A deficit in any
	// group is backfilled, prioritizing the full built-in control set.
	for _, g := range groups {
		limit := g.quota
		if g.name == "builtin" {
			limit -= countSources(plan.sources, "current", "official")
		}
		for _, addr := range g.entries {
			if limit == 0 {
				break
			}
			if add(addr, g.name) {
				limit--
			}
		}
	}
	for _, i := range []int{2, 0, 1, 4, 3} {
		for _, addr := range groups[i].entries {
			if len(plan.targets) == warpSmartLimit {
				return plan
			}
			add(addr, groups[i].name)
		}
	}
	return plan
}

func countSources(sources map[string]string, names ...string) int {
	n := 0
	for _, source := range sources {
		if slices.Contains(names, source) {
			n++
		}
	}
	return n
}
