package gateway

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Only public metadata is retained. No outbound configuration or credentials enter the store.
type proxyObservation struct {
	ID            string             `json:"id"`
	Time          float64            `json:"time"`
	Source        string             `json:"source"`
	Destination   string             `json:"destination"`
	Domain        string             `json:"domain"`
	Protocol      string             `json:"protocol"`
	Entry         string             `json:"entry"`
	Rule          string             `json:"rule"`
	RuleID        string             `json:"rule_id"`
	PolicyVersion string             `json:"policy_version"`
	RuleSnapshot  *proxyRuleSnapshot `json:"rule_snapshot,omitempty"`
	Outbound      string             `json:"outbound"`
	OutboundTag   string             `json:"outbound_tag"`
	Exit          string             `json:"exit"`
	ExitExpected    bool               `json:"exit_expected"`
	Result          string             `json:"result"`
	Basis           string             `json:"basis"`
	linkedKernelKey string
	pendingXrayKey  string
}
type proxyOutboundSnapshot struct{ label, class, iface string }
type proxyObservationStore struct {
	observationWindow[proxyObservation]
	kernelSeen   map[string]bool
	warpDNSFlows map[string]float64
	engineMu     sync.Mutex
	engine       proxyEngineSnapshot
}
type proxyEngineSnapshot struct {
	engineStamp   time.Time
	engineVersion string
	outbounds     map[string]proxyOutboundSnapshot
	rules         map[string]*proxyRuleSnapshot
}

// Restricted local deployment evidence; no client, target or rule conditions.
func (a *App) proxyObservationStatus() M {
	s := &a.proxyObservations
	s.mu.Lock()
	rows := s.copyLocked(time.Now())
	s.mu.Unlock()
	status := M{"retained": len(rows), "attached": 0, "missing": 0}
	attached, missing := 0, 0
	for _, row := range rows {
		if row.RuleSnapshot != nil {
			attached++
			status["last_name"], status["last_position"] = row.RuleSnapshot.Name, row.RuleSnapshot.Position
		} else if row.RuleID != "" {
			missing++
		}
	}
	status["attached"], status["missing"] = attached, missing
	return status
}

func (s *proxyObservationStore) addLocked(row proxyObservation, at time.Time) {
	if s.disabled {
		return
	}
	s.sequence++
	row.ID = strconv.FormatInt(at.UnixNano(), 36) + "-" + strconv.FormatUint(s.sequence, 36)
	s.pushLocked(row, at)
}
func (r proxyObservation) observationTimestamp() float64 { return r.Time }

// Only engine metadata refreshes serialize here. Disk reads and compiling
// immutable rule snapshots do not hold either the application or window lock.
func (a *App) proxyEngineForEvent(generation uint64) proxyEngineSnapshot {
	s := &a.proxyObservations
	s.engineMu.Lock()
	defer s.engineMu.Unlock()
	s.mu.Lock()
	if s.disabled || s.generation != generation {
		s.mu.Unlock()
		return proxyEngineSnapshot{}
	}
	snapshot := s.engine
	s.mu.Unlock()
	enginePath := filepath.Join(a.base, "engine.json")
	stat, statErr := os.Stat(enginePath)
	if statErr != nil {
		snapshot.outbounds = nil
		snapshot.rules = nil
		snapshot.engineVersion = ""
		snapshot.engineStamp = time.Time{}
	}
	if statErr == nil && !stat.ModTime().Equal(snapshot.engineStamp) {
		snapshot.outbounds = nil
		snapshot.rules = nil
		snapshot.engineVersion = ""
		snapshot.engineStamp = time.Time{}
		engine := M{}
		if raw, err := os.ReadFile(enginePath); err == nil && json.Unmarshal(raw, &engine) == nil {
			snapshots := map[string]proxyOutboundSnapshot{}
			all := map[string]M{}
			for _, v := range arr(engine["outbounds"]) {
				o := obj(v)
				all[str(o["tag"])] = o
			}
			for tag, o := range all {
				class := outboundClass(tag, all)
				label := tag
				if class == "direct" {
					label = "直连"
				} else if class == "blocked" {
					label = "阻断"
				} else if tag == "out-warp" {
					label = "WARP"
				}
				snapshots[tag] = proxyOutboundSnapshot{label: label, class: class, iface: str(obj(obj(o["streamSettings"])["sockopt"])["interface"])}
			}
			snapshot.outbounds, snapshot.engineVersion, snapshot.engineStamp = snapshots, routingEventVersion(engine), stat.ModTime()
			snapshot.rules = a.proxyRuleSnapshots(engine, snapshots)
		}
	}

	s.mu.Lock()
	if !s.disabled && generation == s.generation {
		s.engine = snapshot
	}
	s.mu.Unlock()
	return snapshot
}
func (a *App) observeProxyRoute(e routeEvent) {
	if e.Inbound != "tun" || !a.monitorEnabled("xray", "connections") {
		return
	}
	s := &a.proxyObservations
	s.mu.Lock()
	generation, disabled := s.generation, s.disabled
	s.mu.Unlock()
	if disabled || (e.receivedAt > 0 && uint64(e.receivedAt) < generation) {
		return
	}
	engine := a.proxyEngineForEvent(generation)
	// Preserve the existing lock order with domain opt-out. A lane reset
	// during snapshot construction invalidates even a fast off/on transition.
	a.mu.RLock()
	defer a.mu.RUnlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disabled || generation != s.generation {
		return
	}
	meta, known := engine.outbounds[e.Outbound]
	version := e.PolicyVersion
	if engine.engineStamp.Unix() > e.Timestamp || (version != "" && version != engine.engineVersion) {
		meta = proxyOutboundSnapshot{}
		known = false
	}
	label := firstNonempty(meta.label, e.Outbound, "未确认")
	domainsEnabled := yes(a.cfg["domain_identification"])
	if meta.class == "proxy" && e.Outbound != "out-warp" {
		for _, v := range arr(a.native["nodes"]) {
			n := obj(v)
			if "out-"+str(n["id"]) == e.Outbound {
				label = firstNonempty(str(n["name"]), label)
			}
		}
		for _, v := range arr(a.cfg["endpoints"]) {
			n := obj(v)
			if "out-"+str(n["id"]) == e.Outbound {
				label = firstNonempty(str(n["name"]), label)
			}
		}
	}
	exit, basis, result := "未确认", "核心 Webhook 记录的实际出站标签；选择出站不代表访问成功。", "selected"
	if !known {
		basis += "事件时未读取到该出站配置，分类未确认。"
	}
	if meta.iface != "" {
		exit = meta.iface + "（配置绑定）"
		basis += "传输出口为事件时配置绑定，未获得逐报文接口证据。"
	}
	if meta.class == "blocked" {
		exit, result = "不发出", "blocked"
	}
	domain := ""
	if domainsEnabled {
		domain = routeEventDomain(e).domain
	}
	rule := "未采集"
	var ruleSnapshot *proxyRuleSnapshot
	if e.RuleID != "" && version != "" {
		rule = "核心规则 " + e.RuleID
		basis += "规则标识与配置版本来自核心事件的专属回调地址。"
		if engine.engineStamp.Unix() <= e.Timestamp && version == engine.engineVersion {
			ruleSnapshot = engine.rules[version+"/"+e.RuleID]
		}
		if ruleSnapshot != nil {
			rule = ruleSnapshot.Name
		} else {
			basis += "未取得对应版本的规则快照，不使用当前规则补算。"
		}
	}
	target := eventTarget(e)
	row := proxyObservation{Time: float64(e.Timestamp), Source: e.Source, Destination: target, Domain: domain, Protocol: e.Network, Entry: "Xray / tun", Rule: rule, RuleID: e.RuleID, PolicyVersion: version, RuleSnapshot: ruleSnapshot, Outbound: label, OutboundTag: e.Outbound, Exit: exit, ExitExpected: meta.class != "blocked", Result: result, Basis: basis}
	if e.Outbound == "out-warp" && s.upgradePendingXrayWarpLocked(row, time.Now()) {
		return
	}
	s.addLocked(row, time.Now())
}

func (s *proxyObservationStore) recordWarpDNSFlow(proto, localAddr, remoteAddr string, at float64) {
	local := normalizeAddrHostPort(localAddr)
	remote := normalizeAddrHostPort(remoteAddr)
	proto = strings.ToLower(strings.TrimSpace(proto))
	if local == "" || remote == "" || (proto != "tcp" && proto != "udp") {
		return
	}
	key := socketMetadataKey(proto, local, remote)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disabled {
		return
	}
	if s.warpDNSFlows == nil {
		s.warpDNSFlows = map[string]float64{}
	}
	cutoff := at - 600
	if len(s.warpDNSFlows) >= 4096 {
		for k, ts := range s.warpDNSFlows {
			if ts < cutoff {
				delete(s.warpDNSFlows, k)
			}
		}
	}
	s.warpDNSFlows[key] = at
}

func (s *proxyObservationStore) isWarpDNSFlowLocked(proto, src, dst string, stamp float64) bool {
	if len(s.warpDNSFlows) == 0 {
		return false
	}
	local := normalizeAddrHostPort(src)
	remote := normalizeAddrHostPort(dst)
	if local == "" || remote == "" {
		return false
	}
	ts, ok := s.warpDNSFlows[socketMetadataKey(proto, local, remote)]
	return ok && stamp-ts <= 600
}

func (s *proxyObservationStore) upgradePendingXrayWarpLocked(core proxyObservation, at time.Time) bool {
	s.pruneLocked(at)
	bestIdx := -1
	bestDiff := 16.0
	for i := 0; i < s.count; i++ {
		idx := (s.head + i) % len(s.rows)
		existing := &s.rows[idx]
		if existing.pendingXrayKey == "" || existing.Protocol != core.Protocol || existing.Destination != core.Destination {
			continue
		}
		diff := core.Time - existing.Time
		if diff < 0 {
			diff = -diff
		}
		if diff <= 15 && diff < bestDiff {
			bestDiff = diff
			bestIdx = idx
		}
	}
	if bestIdx < 0 {
		return false
	}
	existing := &s.rows[bestIdx]
	tunnelKey := existing.pendingXrayKey
	tunnelSrc := existing.Source
	tunnelExit := existing.Exit
	existing.Time = core.Time
	existing.Source = core.Source
	existing.Domain = core.Domain
	existing.Entry = core.Entry
	existing.Rule = core.Rule
	existing.RuleID = core.RuleID
	existing.PolicyVersion = core.PolicyVersion
	existing.RuleSnapshot = core.RuleSnapshot
	existing.Outbound = core.Outbound
	existing.OutboundTag = core.OutboundTag
	existing.Exit = tunnelExit
	existing.ExitExpected = tunnelExit == "未确认"
	existing.Result = "observed"
	existing.Basis = core.Basis + "已关联 WARP 隧道实测连接（" + tunnelSrc + " → " + core.Destination + "，出口 " + tunnelExit + "）。"
	existing.linkedKernelKey = tunnelKey
	existing.pendingXrayKey = ""
	s.invalidateLocked()
	return true
}

func (s *proxyObservationStore) correlateXrayWarpLocked(key, proto, src, dst, iface string, firstSeen, lastPacket float64, at time.Time) (upgraded bool, matched *proxyObservation, conflict bool) {
	s.pruneLocked(at)
	lo, hi := firstSeen-30, lastPacket+15
	if firstSeen <= 0 || lastPacket <= 0 {
		stamp := now()
		lo, hi = stamp-600, stamp+15
	}
	bestUnlinked := -1
	bestDiff := 1e18
	for i := 0; i < s.count; i++ {
		idx := (s.head + i) % len(s.rows)
		row := &s.rows[idx]
		if row.OutboundTag != "out-warp" || row.Entry != "Xray / tun" || row.Protocol != proto || row.Destination != dst || row.linkedKernelKey != "" {
			continue
		}
		if row.Time < lo || row.Time > hi {
			continue
		}
		ref := firstSeen
		if ref <= 0 {
			ref = row.Time
		}
		diff := row.Time - ref
		if diff < 0 {
			diff = -diff
		}
		if diff < bestDiff {
			bestDiff = diff
			bestUnlinked = idx
		}
	}
	if bestUnlinked >= 0 {
		row := &s.rows[bestUnlinked]
		row.Exit = iface
		row.ExitExpected = iface == "未确认"
		row.Result = "observed"
		row.linkedKernelKey = key
		row.Basis += "已关联 WARP 隧道实测连接（" + src + " → " + dst + "，出口 " + iface + "）。"
		s.invalidateLocked()
		return true, nil, false
	}
	// Check already-linked Xray out-warp rows for concurrent/multiplexed sockets to the exact same (proto, dst).
	var candidate *proxyObservation
	ruleKey := ""
	for i := 0; i < s.count; i++ {
		idx := (s.head + i) % len(s.rows)
		row := &s.rows[idx]
		if row.OutboundTag != "out-warp" || row.Entry != "Xray / tun" || row.Protocol != proto || row.Destination != dst {
			continue
		}
		if row.Time < lo-30 || row.Time > hi {
			continue
		}
		rk := row.PolicyVersion + "|" + row.RuleID + "|" + row.Rule
		if candidate == nil {
			copyRow := *row
			candidate = &copyRow
			ruleKey = rk
		} else if rk != ruleKey {
			return false, nil, true
		}
	}
	return false, candidate, false
}

// Feed from the existing kernel connection collector; no second polling loop.
func (a *App) observeProxyConnections(rows []M, summaries M) {
	a.observeProxyConnectionsWithAttribution(rows, summaries, nil)
}

func (a *App) observeProxyConnectionsWithAttribution(rows []M, summaries M, attr *warpAttributionContext) {
	s := &a.proxyObservations
	warp, wg := a.monitorEnabled("warp", "connections"), a.monitorEnabled("wireguard", "connections")
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disabled {
		return
	}
	at := time.Now()
	stamp := now()
	seen := map[string]bool{}
	for _, r := range rows {
		module := str(r["module"])
		if !(module == "warp" && warp || module == "wireguard" && wg) {
			continue
		}
		key := module + "|" + str(r["id"])
		seen[key] = true
		if yes(r["_deferred"]) {
			continue
		}
		if s.kernelSeen[key] {
			continue
		}
		iface := firstNonempty(str(r["interface"]), str(r["device"]), "未确认")
		src := str(r["source"])
		dst := str(r["destination"])
		proto := strings.ToLower(str(r["protocol"]))
		obs := proxyObservation{
			Time:         stamp,
			Source:       src,
			Destination:  dst,
			Protocol:     proto,
			Entry:        "未确认",
			Rule:         "未采集",
			Outbound:     map[string]string{"warp": "WARP", "wireguard": "WireGuard"}[module],
			Exit:         iface,
			ExitExpected: iface == "未确认",
			Result:       "observed",
			Basis:        "已有内核连接采集器观测到的隧道业务连接；没有核心规则、入口或业务应答证据，不与 DNS 按域名合并。",
		}
		if module == "warp" {
			// 1. Tunnel-internal traffic (probes, NTP, daemon health checks inside foxray-warp).
			if attr != nil && len(attr.warpLocalIPs) > 0 {
				srcIP, dstIP := extractAddrIP(src), extractAddrIP(dst)
				if attr.warpLocalIPs[srcIP] || attr.warpLocalIPs[dstIP] {
					obs.Entry = warpInternalEntry
					obs.Rule = warpInternalRule
					obs.OutboundTag = "out-warp"
					obs.Basis = "源地址或本端目标地址属于 foxray-warp 网络空间接口地址，属于隧道内部自发的探测、校时或守护进程连接，接管规则不适用。"
					s.addLocked(obs, at)
					continue
				}
			}
			// 2. Exclude FoXray's own DNS worker upstream queries over CloudflareWARP (tracked in DNS topology).
			if s.isWarpDNSFlowLocked(proto, src, dst, stamp) {
				continue
			}
			// 3. WARP direct takeover (foxray_warp_host obs_snat + obs_rule, or conntrack 0x40000000 fallback).
			flowKey := socketMetadataKey(proto, normalizeAddrHostPort(src), normalizeAddrHostPort(dst))
			if attr != nil && attr.warpHostActive {
				if snatRec, ok := attr.warpHostSNAT[flowKey]; ok {
					obs.Source = snatRec.origSrc
					obs.OutboundTag = "out-warp"
					if snatRec.entryCode == warpEntryLANCode {
						if snatRec.lanIface != "" {
							obs.Entry = "WARP / LAN (" + snatRec.lanIface + ")"
						} else {
							obs.Entry = "WARP / LAN 接管"
						}
					} else {
						obs.Entry = "WARP / 本机接管"
					}
					origKey := socketMetadataKey(proto, snatRec.origSrc, snatRec.origDst)
					if code, hasRule := attr.warpHostRules[origKey]; hasRule {
						ruleID := "rule-" + strconv.FormatUint(uint64(code), 10)
						if code == warpRuleDefaultCode {
							ruleID = "default-proxy"
						}
						obs.RuleID = ruleID
						obs.PolicyVersion = attr.warpHostVersion
						if snap := attr.warpRuleSnapshots[attr.warpHostVersion+"/"+ruleID]; snap != nil {
							obs.RuleSnapshot = snap
							obs.Rule = snap.Name
							obs.Basis = "已通过 foxray_warp_host 逐连接记录还原原始客户端来源、接管入口与命中规则（策略版本 " + attr.warpHostVersion + "）。"
						} else {
							obs.Rule = "WARP 规则 " + ruleID
							obs.Basis = "已通过 foxray_warp_host 逐连接记录还原原始来源、入口与规则标识（策略版本 " + firstNonempty(attr.warpHostVersion, "未确认") + "）；未匹配到同版本规则快照，不使用当前配置补算。"
						}
					} else if snatRec.fromConntrack {
						obs.Basis = "已通过主机 conntrack（mark 0x40000000）还原原始来源与接管入口；当前 foxray_warp_host 表尚未启用逐连接规则记录，不使用当前配置推测规则。"
					} else {
						obs.Basis = "已通过 foxray_warp_host 还原原始来源与接管入口；未在内核规则集合中匹配到逐连接规则记录，不使用当前配置推测规则。"
					}
					s.addLocked(obs, at)
					continue
				}
			}
			// 4. Traffic forwarded by Xray (out-warp) via host CloudflareWARP veth.
			srcIP := extractAddrIP(src)
			xrayOwned := attr != nil && attr.xraySockets[flowKey]
			fromWarpHostVeth := attr != nil && attr.warpHostIPs[srcIP]
			if xrayOwned || (fromWarpHostVeth && (attr == nil || !attr.warpHostActive)) {
				firstSeen := num(r["first_seen"])
				lastPacket := num(r["last_packet"])
				upgraded, matched, conflict := s.correlateXrayWarpLocked(key, proto, src, dst, iface, firstSeen, lastPacket, at)
				if upgraded {
					continue
				}
				if matched != nil {
					obs.Entry = matched.Entry
					obs.Rule = matched.Rule
					obs.RuleID = matched.RuleID
					obs.PolicyVersion = matched.PolicyVersion
					obs.RuleSnapshot = matched.RuleSnapshot
					obs.Domain = matched.Domain
					obs.OutboundTag = "out-warp"
					obs.Basis = "经 Xray 转给 WARP 的隧道连接；已按 (协议, 目标地址) 关联到同规则核心事件（多连接复用或并发）。"
					s.addLocked(obs, at)
					continue
				}
				if conflict && xrayOwned {
					obs.Entry = "Xray / tun"
					obs.Rule = "未采集（同目标并发命中多条核心规则，无法唯一归因）"
					obs.OutboundTag = "out-warp"
					obs.Basis = "主机套接字表确认该 WARP 连接由 Xray 进程发起，但同目标在观测窗口内并发命中了多条不同核心规则，无法单条唯一关联。"
					s.addLocked(obs, at)
					continue
				}
				if xrayOwned {
					obs.Entry = "Xray 出站套接字"
					obs.Rule = "未采集（未匹配到对应核心规则事件）"
					obs.OutboundTag = "out-warp"
					obs.pendingXrayKey = key
					obs.Basis = "主机套接字表确认该 WARP 连接由 Xray 进程发起，但观测窗口内未匹配到对应的核心规则回调事件，不使用当前配置推测规则。"
					s.addLocked(obs, at)
					continue
				}
			}
		}
		s.addLocked(obs, at)
	}
	s.kernelSeen = seen
}
func proxyObservationPath(r proxyObservation) []dnsTopologyNode {
	kinds := []string{"source", "entry", "rule", "upstream", "exit"}
	labels := []string{r.Source, r.Entry, r.Rule, r.Outbound, r.Exit}
	path := make([]dnsTopologyNode, 5)
	for i, k := range kinds {
		key := labels[i]
		if k == "rule" {
			key = r.PolicyVersion + "|" + r.Rule
			if r.RuleID != "" {
				key = r.PolicyVersion + "|" + r.RuleID
			}
		}
		path[i] = dnsTopologyNode{ID: k + ":" + key, Kind: k, Label: labels[i]}
	}
	return path
}
func (s *proxyObservationStore) snapshot() []proxyObservation {
	s.mu.Lock()
	rows := s.copyLocked(time.Now())
	s.mu.Unlock()
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Time > rows[j].Time })
	return rows
}
func (s *proxyObservationStore) view(q url.Values) M {
	policy, result, rows := s.prepare(q)
	if rows != nil {
		matched := rows[:0]
		search := strings.ToLower(strings.TrimSpace(q.Get("q")))
		filtered := hasObservationFilters(q)
		nodes := map[string]*dnsTopologyNode{}
		edges := map[string]*dnsTopologyEdge{}
		for _, row := range rows {
			result.latest = max(result.latest, row.Time)
			if search != "" && !strings.Contains(strings.ToLower(row.Source+" "+row.Destination+" "+row.Domain+" "+row.Outbound), search) {
				continue
			}
			if result := q.Get("result"); result != "" && result != row.Result {
				continue
			}
			if filtered && !observationMatch(q, proxyObservationValues(row)) {
				continue
			}
			path := proxyObservationPath(row)
			found := q.Get("node") == ""
			for _, n := range path {
				found = found || n.ID == q.Get("node")
			}
			if !found {
				continue
			}
			// Rule details are fetched on demand, not repeated across every list row.
			listed := row
			listed.RuleSnapshot = nil
			matched = append(matched, listed)
			for i, n := range path {
				if nodes[n.ID] == nil {
					copy := n
					nodes[n.ID] = &copy
				}
				nodes[n.ID].Count++
				if i > 0 {
					ruleUnknown := row.Rule == "未采集" || strings.HasPrefix(row.Rule, "未采集")
					expected := i == 1 && row.Entry == "未确认" || i == 2 && ruleUnknown || i == 3 && ruleUnknown || i == 4 && row.ExitExpected
					key := path[i-1].ID + "|" + n.ID + strconv.FormatBool(expected)
					if edges[key] == nil {
						edges[key] = &dnsTopologyEdge{From: path[i-1].ID, To: n.ID, Expected: expected}
					}
					edges[key].Count++
				}
			}
		}
		nodeList := []*dnsTopologyNode{}
		edgeList := []*dnsTopologyEdge{}
		for _, n := range nodes {
			nodeList = append(nodeList, n)
		}
		for _, e := range edges {
			edgeList = append(edgeList, e)
		}
		sort.Slice(nodeList, func(i, j int) bool {
			if nodeList[i].Count != nodeList[j].Count {
				return nodeList[i].Count > nodeList[j].Count
			}
			return nodeList[i].ID < nodeList[j].ID
		})
		sort.Slice(edgeList, func(i, j int) bool {
			a, b := edgeList[i], edgeList[j]
			if a.From != b.From {
				return a.From < b.From
			}
			if a.To != b.To {
				return a.To < b.To
			}
			return !a.Expected && b.Expected
		})
		sortObservationRows(q, matched)
		clear(rows[len(matched):])
		result.rows, result.nodes, result.edges = matched, nodeList, edgeList
		s.remember(result)
	}
	matched, nodeList, edgeList := result.rows, result.nodes, result.edges
	size, _ := strconv.Atoi(q.Get("page_size"))
	if size < 1 {
		size = 20
	}
	size = min(size, 2000)
	page, _ := strconv.Atoi(q.Get("page"))
	page = max(1, min(page, max(1, (len(matched)+size-1)/size)))
	start := min((page-1)*size, len(matched))
	return M{"items": matched[start:min(start+size, len(matched))], "total": len(matched), "retained": result.retained, "latest": result.latest, "page": page, "page_size": size, "nodes": nodeList, "edges": edgeList, "updated": now(), "enabled": policy.enabled, "refresh_seconds": policy.refresh, "retention_seconds": policy.minutes * 60, "capacity": policy.capacity, "coverage": "最近观测到的核心出站事件与隧道连接，非全机活动连接总数；DNS 另行统计。选择出站不代表访问成功。"}
}
func (s *proxyObservationStore) detail(id string) *proxyObservation {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(time.Now())
	for i := 0; i < s.count; i++ {
		r := s.rows[(s.head+i)%len(s.rows)]
		if r.ID == id {
			return &r
		}
	}
	return nil
}
func (s *proxyObservationStore) clearDomains() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.rows {
		s.rows[i].Domain = ""
	}
	s.invalidateLocked()
}
func (a *App) proxyObservationView(q url.Values) M {
	result := a.proxyObservations.view(q)
	if result["enabled"] == false {
		result["collection"] = M{"state": "disabled", "note": "代理实时拓扑已关闭"}
		return result
	}
	status := M{"state": "unavailable", "note": "采集器尚未就绪"}
	if a.connections != nil {
		a.connections.mu.RLock()
		status = M{"state": "ready", "updated": a.connections.at, "modules": clone(a.connections.summaries)}
		if a.connections.at == 0 {
			status["state"] = "waiting"
		}
		a.connections.mu.RUnlock()
	}
	a.mu.RLock()
	components := clone(a.components)
	a.mu.RUnlock()
	enabled, available := false, false
	issues := []string{}
	for _, module := range []string{"xray", "warp", "wireguard"} {
		if !yes(components[module]) || !a.monitorEnabled(module, "connections") {
			continue
		}
		enabled = true
		summary := obj(obj(status["modules"])[module])
		available = available || yes(summary["available"])
		if problem := str(summary["error"]); problem != "" {
			issues = append(issues, module+": "+problem)
		}
	}
	if enabled && num(status["updated"]) > 0 && !available {
		status["state"] = "unavailable"
	}
	if len(issues) > 0 {
		status["note"] = strings.Join(issues, "；")
	}
	if !enabled {
		status["state"] = "disabled"
	}
	if latest := num(result["latest"]); latest > num(status["updated"]) {
		status["updated"] = latest
	}
	if a.routes != nil {
		a.routes.mu.RLock()
		status["core_ready"], status["core_issue"] = a.routes.ready, a.routes.issue
		if enabled && a.routes.ready && yes(components["xray"]) && a.monitorEnabled("xray", "connections") {
			status["state"] = "ready"
		}
		a.routes.mu.RUnlock()
	}
	result["collection"] = status
	return result
}
