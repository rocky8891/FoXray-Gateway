package gateway

import (
	"math"
	"sort"
	"strings"
)

type warpSample struct {
	key   string
	first float64
}

const warpWindow = 15

func warpTime(r *proxyObservation) float64 {
	if r.warpSample != nil {
		return r.warpSample.first
	}
	return r.Time
}

// Project only private copies. Neither a late webhook nor a different page/filter
// may make an ambiguous tuple permanently claim the first matching socket.
func projectWarp(rows []proxyObservation) []proxyObservation {
	type target struct{ proto, dst string }
	groups := map[target][]*proxyObservation{}
	for i := range rows {
		r := &rows[i]
		if r.warpSample == nil && (r.Entry != "Xray / tun" || r.OutboundTag != "out-warp" || r.linkedKernelKey != "") {
			continue
		}
		k := target{r.Protocol, r.Destination}
		groups[k] = append(groups[k], r)
	}
	hidden := map[*proxyObservation]bool{}
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		sort.Slice(g, func(i, j int) bool { return warpTime(g[i]) < warpTime(g[j]) })
		for len(g) > 0 {
			n := 1
			for n < len(g) && warpTime(g[n])-warpTime(g[n-1]) <= warpWindow {
				n++
			}
			projectWarpCluster(g[:n], hidden)
			g = g[n:]
		}
	}
	if len(hidden) == 0 {
		return rows
	}
	kept := rows[:0]
	for i := range rows {
		if !hidden[&rows[i]] {
			kept = append(kept, rows[i])
		}
	}
	clear(rows[len(kept):])
	return kept
}

func linkWarp(core, tunnel *proxyObservation, basis string) {
	core.TranslatedSource = tunnel.Source
	core.Exit, core.ExitExpected = tunnel.Exit, tunnel.Exit == "未确认"
	core.Result, core.linkedKernelKey = "observed", tunnel.warpSample.key
	core.Basis = strings.ReplaceAll(core.Basis, "传输出口为事件时配置绑定，未获得逐报文接口证据。", "") + basis
	normalizeProxyObservationStatuses(core)
}

func sameWarpRule(a, b *proxyObservation) bool {
	return a.RuleSnapshot != nil && b.RuleSnapshot != nil && a.PolicyVersion != "" &&
		a.RuleID != "" && a.RuleID != "unknown" && a.RuleID == b.RuleID && a.PolicyVersion == b.PolicyVersion &&
		a.RuleSnapshot.nameKey == b.RuleSnapshot.nameKey && a.RuleSnapshot.Name == b.RuleSnapshot.Name &&
		a.RuleSnapshot.Action == b.RuleSnapshot.Action && a.RuleSnapshot.OutboundTag == "out-warp" &&
		b.RuleSnapshot.OutboundTag == "out-warp" && !a.RuleSnapshot.QUICBlock && !b.RuleSnapshot.QUICBlock
}

func projectWarpCluster(g []*proxyObservation, hidden map[*proxyObservation]bool) {
	// Within a protocol/target cluster the translated endpoint completes the
	// five-tuple. Reused ports or conflicting dials are never resolved by order.
	dials := map[string]*proxyObservation{}
	samples := map[string]*proxyObservation{}
	unique := func(m map[string]*proxyObservation, k string, r *proxyObservation) {
		if _, seen := m[k]; seen {
			m[k] = nil
		} else {
			m[k] = r
		}
	}
	for _, r := range g {
		if r.warpSample != nil {
			unique(samples, r.Source, r)
		} else if r.warpDial != nil {
			unique(dials, r.warpDial.local, r)
		}
	}
	for local, core := range dials {
		t := samples[local]
		if core != nil && t != nil && math.Abs(core.warpDial.opened-t.warpSample.first) <= warpWindow {
			linkWarp(core, t, "已用同一核心会话的入口、规则标识、拨号本地端口和远端地址核对 WARP 隧道五元组。")
			hidden[t] = true
		}
	}
	var cores, tunnels []*proxyObservation
	for _, r := range g {
		if hidden[r] || r.linkedKernelKey != "" {
			continue
		}
		if r.warpSample == nil {
			cores = append(cores, r)
		} else {
			tunnels = append(tunnels, r)
		}
	}
	if len(tunnels) == 0 || len(cores) == 0 && (len(tunnels) == 1 || tunnels[0].evidence != proofSocket) {
		return
	}
	// Never infer a different port for a known dial. A chain of overlapping
	// windows is not a single group if its endpoints exceed the time limit.
	same := len(cores) > 0 && warpTime(g[len(g)-1])-warpTime(g[0]) <= warpWindow
	for _, c := range cores {
		same = same && c.warpDial == nil && sameWarpRule(cores[0], c)
	}
	if len(cores) == 1 && len(tunnels) == 1 && cores[0].warpDial == nil &&
		tunnels[0].evidence == proofSocket && math.Abs(cores[0].Time-warpTime(tunnels[0])) <= warpWindow {
		linkWarp(cores[0], tunnels[0], "已通过 Xray 套接字、协议、目标和时间窗口唯一关联 WARP 隧道实测连接。")
		hidden[tunnels[0]] = true
		return
	}
	if same && len(cores) == len(tunnels) {
		for _, c := range cores {
			c.AssociationStatus = "group"
			c.AssociationNote = "按组确认：同协议、同目标、同时间窗的核心决策与隧道记录数量相等，策略版本和规则一致；未逐条配对。"
			c.Basis += "已合并本组重复的隧道观测，不推断单条连接的中转端口。"
		}
		for _, t := range tunnels {
			hidden[t] = true
		}
		return
	}
	for _, t := range tunnels {
		if same && len(cores) > len(tunnels) && t.evidence == proofSocket {
			c := cores[0]
			t.Rule, t.RuleID, t.PolicyVersion, t.RuleSnapshot = c.Rule, c.RuleID, c.PolicyVersion, c.RuleSnapshot
			t.Basis = "Xray 套接字的候选决策均命中相同规则，但两侧数量不等，单独保留隧道观测。"
			normalizeProxyObservationStatuses(t)
			t.AssociationStatus, t.AssociationNote = "group", "按组确认规则，未逐条配对。"
		} else if len(cores) > 1 || len(tunnels) > 1 {
			t.Rule = "多个候选，未确认"
			t.Basis = "同一观测窗口内候选规则、数量或端口无法唯一关联，保留原始隧道记录。"
			normalizeProxyObservationStatuses(t)
		}
	}
}
