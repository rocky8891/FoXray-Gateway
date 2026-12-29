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

const proxyNoExit = "无"

// Only public metadata is retained. No outbound configuration or credentials enter the store.
type proxyObservation struct {
	Decision          string             `json:"decision"`
	DecisionTone      string             `json:"decision_tone"`
	RuleNode          string             `json:"rule_node,omitempty"`
	TranslatedSource  string             `json:"translated_source,omitempty"`
	ID                string             `json:"id"`
	Time              float64            `json:"time"`
	Source            string             `json:"source"`
	Destination       string             `json:"destination"`
	Domain            string             `json:"domain"`
	DomainBasis       string             `json:"domain_basis,omitempty"`
	DomainNote        string             `json:"domain_note,omitempty"`
	DomainStatus      string             `json:"domain_status,omitempty"`
	Protocol          string             `json:"protocol"`
	FlowClass         string             `json:"flow_class"`
	Entry             string             `json:"entry"`
	Rule              string             `json:"rule"`
	RuleID            string             `json:"rule_id"`
	PolicyVersion     string             `json:"policy_version"`
	RuleSnapshot      *proxyRuleSnapshot `json:"rule_snapshot,omitempty"`
	Outbound          string             `json:"outbound"`
	OutboundTag       string             `json:"outbound_tag"`
	Exit              string             `json:"exit"`
	ExitExpected      bool               `json:"exit_expected"`
	Result            string             `json:"result"`
	Basis             string             `json:"basis"`
	RuleStatus        string             `json:"rule_status,omitempty"`
	RuleNote          string             `json:"rule_note,omitempty"`
	AssociationStatus string             `json:"association_status,omitempty"`
	AssociationNote   string             `json:"association_note,omitempty"`
	linkedKernelKey   string
	pendingXrayKey    string
	evidence          int
}
type proxyOutboundSnapshot struct{ label, class, iface string }
type kernelVisit struct {
	id, track string
	first     float64
}
type proxyObservationStore struct {
	observationWindow[proxyObservation]
	kernelSeen      map[string]kernelVisit
	warpDNSFlows    map[string]float64
	engineMu        sync.Mutex
	domainMu        sync.Mutex
	domainEnriching bool
	engine          proxyEngineSnapshot
	namesChanged    time.Time
}
type proxyEngineSnapshot struct {
	engineStamp   time.Time
	namesChanged  time.Time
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
	classes := map[string]int{}
	for _, r := range rows {
		classes[r.FlowClass]++
	}
	status["flow_classes"] = classes
	status["quality"] = proxyQuality(rows).view(0, 0)
	linked, translated := 0, 0
	for _, r := range rows {
		if r.linkedKernelKey != "" {
			linked++
		}
		if r.FlowClass == "局域网转发" && r.TranslatedSource != "" {
			translated++
		}
	}
	status["warp_linked"], status["lan_snat"] = linked, translated
	return status
}

func (s *proxyObservationStore) addLocked(row proxyObservation, at time.Time) {
	if s.disabled {
		return
	}
	normalizeProxyObservationStatuses(&row)
	s.sequence++
	row.ID = strconv.FormatInt(at.UnixNano(), 36) + "-" + strconv.FormatUint(s.sequence, 36)
	s.pushLocked(row, at)
}
func (r proxyObservation) observationTimestamp() float64 { return r.Time }

// Called under App.mu when the active routing configuration changes. A
// rename does not change engine.json, so its mtime alone is insufficient.
func (s *proxyObservationStore) invalidateNames() {
	s.mu.Lock()
	s.namesChanged = time.Now()
	s.mu.Unlock()
}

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
	snapshot, namesChanged := s.engine, s.namesChanged
	s.mu.Unlock()
	enginePath := filepath.Join(a.base, "engine.json")
	stat, statErr := os.Stat(enginePath)
	if statErr != nil {
		snapshot.outbounds = nil
		snapshot.rules = nil
		snapshot.engineVersion = ""
		snapshot.engineStamp = time.Time{}
	}
	if statErr == nil && (!stat.ModTime().Equal(snapshot.engineStamp) || snapshot.namesChanged != namesChanged) {
		snapshot.namesChanged = namesChanged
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
	if !s.disabled && generation == s.generation && namesChanged == s.namesChanged {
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
	if meta.class == "blocked" {
		exit, result = proxyNoExit, "blocked"
	} else if meta.iface != "" {
		exit = meta.iface
		basis += "传输出口为事件时配置绑定，未获得逐报文接口证据。"
	}
	domain, domainBasis, domainNote := "", "", ""
	if domainsEnabled {
		evidence := routeEventDomain(e)
		domain, domainBasis, domainNote = evidence.domain, evidence.basis, evidence.note
		if domain == "" {
			domainNote = "未捕获可靠 Host/SNI，等待同一客户端与目标 IP 的唯一 DNS 映射"
		}
	} else {
		domainNote = "域名识别已关闭"
	}
	rule := "未采集"
	var ruleSnapshot *proxyRuleSnapshot
	if e.RuleID != "" && version != "" {
		rule = "核心规则 " + e.RuleID
		basis += "规则标识与配置版本来自核心事件的专属回调地址。"
		if engine.engineStamp.Unix() <= e.Timestamp && version == engine.engineVersion &&
			engine.namesChanged == s.namesChanged && e.Timestamp >= s.namesChanged.Unix() &&
			(e.receivedAt == 0 || e.receivedAt >= s.namesChanged.UnixNano()) {
			ruleSnapshot = engine.rules[version+"/"+e.RuleID]
		}
		if ruleSnapshot != nil {
			rule = ruleSnapshot.Name
		} else {
			basis += "未取得对应版本的规则快照，不使用当前规则补算。"
		}
	}
	target := eventTarget(e)
	row := proxyObservation{FlowClass: "Xray 接管", Time: float64(e.Timestamp), Source: e.Source, Destination: target, Domain: domain, DomainBasis: domainBasis, DomainNote: domainNote, Protocol: e.Network, Entry: "Xray / tun", Rule: rule, RuleID: e.RuleID, PolicyVersion: version, RuleSnapshot: ruleSnapshot, Outbound: label, OutboundTag: e.Outbound, Exit: exit, ExitExpected: meta.class != "blocked", Result: result, Basis: basis}
	if e.Outbound != "out-warp" || !s.upgradePendingXrayWarpLocked(row, time.Now()) {
		s.addLocked(row, time.Now())
	}
	if domainsEnabled && domain == "" {
		go a.scheduleProxyDomainEnrichment()
	}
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
		if diff <= 15 {
			if bestIdx >= 0 {
				return false
			}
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
	core.ID = existing.ID
	core.TranslatedSource = tunnelSrc
	core.Exit, core.ExitExpected = tunnelExit, tunnelExit == "未确认"
	core.Result = "observed"
	core.linkedKernelKey = tunnelKey
	core.Basis = warpLinkedBasis(core.Basis)
	normalizeProxyObservationStatuses(&core)
	*existing = core
	if core.Time < s.earliest {
		s.earliest = core.Time
	}
	s.invalidateLocked()
	return true
}

func warpLinkedBasis(basis string) string {
	return strings.ReplaceAll(basis, "传输出口为事件时配置绑定，未获得逐报文接口证据。", "") + "已通过 Xray 套接字、协议、目标和时间窗口唯一关联 WARP 隧道实测连接。"
}
func (s *proxyObservationStore) correlateXrayWarpLocked(key, proto, src, dst, iface string, firstSeen, lastPacket float64, at time.Time) (upgraded bool, matched *proxyObservation, conflict bool) {
	s.pruneLocked(at)
	lo, hi := firstSeen-15, firstSeen+15
	if firstSeen <= 0 || lastPacket <= 0 {
		return false, nil, false
	}
	bestUnlinked := -1

	for i := 0; i < s.count; i++ {
		idx := (s.head + i) % len(s.rows)
		row := &s.rows[idx]
		if row.OutboundTag != "out-warp" || row.Entry != "Xray / tun" || row.Protocol != proto || row.Destination != dst || row.linkedKernelKey != "" {
			continue
		}
		if row.Time < lo || row.Time > hi {
			continue
		}
		// A destination and a timestamp cannot distinguish concurrent clients.
		if bestUnlinked >= 0 {
			return false, nil, true
		}
		bestUnlinked = idx
	}
	if bestUnlinked >= 0 {
		row := &s.rows[bestUnlinked]
		row.Exit = iface
		row.ExitExpected = iface == "未确认"
		row.Result = "observed"
		row.linkedKernelKey = key
		row.TranslatedSource = src
		row.Basis = warpLinkedBasis(row.Basis)
		normalizeProxyObservationStatuses(row)
		s.invalidateLocked()
		return true, nil, false
	}
	// A core decision can corroborate only one kernel connection.
	return false, nil, false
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
	s.pruneLocked(at)
	// The ring can move on eviction or expiry. Re-index once per batch and
	// verify slot identity before replacing a retained observation.
	slotHead := s.head
	slots := make(map[string]int, s.count)
	for i := 0; i < s.count; i++ {
		row := &s.rows[(s.head+i)%len(s.rows)]
		slots[row.ID] = i
	}
	remove := map[string]bool{}
	// Multiple Xray sockets to the same destination cannot be assigned
	// to one core callback by their order in the kernel dump.
	candidates := map[string]int{}
	if attr != nil {
		for _, r := range rows {
			if r["module"] == "warp" && !yes(r["_deferred"]) && attr.xraySockets[socketMetadataKey(str(r["protocol"]), normalizeAddrHostPort(str(r["source"])), normalizeAddrHostPort(str(r["destination"])))] {
				candidates[str(r["protocol"])+"|"+str(r["destination"])]++
			}
		}
	}
	seen := make(map[string]kernelVisit, len(rows))
	// A failed or deferred poll is not a disconnect.
	for key, v := range s.kernelSeen {
		module, _, _ := strings.Cut(key, "|")
		if summary := obj(summaries[module]); summary != nil && (yes(summary["_deferred"]) || summary["available"] == false) {
			seen[key] = v
		}
	}
	for _, r := range rows {
		module := str(r["module"])
		if !(module == "warp" && warp || module == "wireguard" && wg) {
			continue
		}
		key := module + "|" + str(r["id"])
		visit, known := s.kernelSeen[key]
		if yes(r["_deferred"]) {
			if known {
				seen[key] = visit
			}
			continue
		}
		track := str(r["_ct"])
		if track != "" && visit.track != "" && track != visit.track {
			known = false
		}
		if !known {
			// Direction sets expire before byte counters. Never replay an idle
			// pre-restart tuple as a new observation without its direction.
			if last := num(r["last_packet"]); last > 0 && stamp-last > 60 {
				continue
			}
			visit = kernelVisit{first: num(r["first_seen"])}
			if visit.first <= 0 {
				visit.first = num(r["last_packet"])
			}
			if visit.first <= 0 || visit.first > stamp {
				visit.first = stamp
			}
		}
		if track != "" {
			visit.track = track
		}
		seen[key] = visit
		var old *proxyObservation
		if known {
			// Ring growth can relocate all rows between two iterations.
			if pos, ok := slots[visit.id]; ok && len(s.rows) > 0 {
				old = &s.rows[(slotHead+pos)%len(s.rows)]
			}
			if old == nil || old.ID != visit.id || old.linkedKernelKey != "" || old.evidence >= proofFinal {
				continue
			}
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
		obs.FlowClass = "待确认"
		if module == "wireguard" {
			classifyWireGuard(&obs, r, iface)
		} else {
			if s.isWarpDNSFlowLocked(proto, src, dst, stamp) {
				if old != nil {
					remove[old.ID] = true
				}
				continue
			}
			if old != nil && old.evidence == proofSocket && !yes(r["system_probe"]) && (attr == nil || !attr.warpHostActive || attr.warpHostSNAT[flowKey(r)].origSrc == "") {
				if old.pendingXrayKey != "" && candidates[proto+"|"+dst] > 1 {
					old.pendingXrayKey = ""
					old.Rule = "多个候选，未确认"
					old.Basis = "同一时间窗内有多个候选套接字，无法唯一关联。"
					normalizeProxyObservationStatuses(old)
					s.invalidateLocked()
				}
				continue
			}
			if s.classifyWarpLocked(&obs, r, attr, key, visit.first, at, candidates[proto+"|"+dst] > 1) {
				if old != nil {
					remove[old.ID] = true
				}
				continue
			}
		}
		if old != nil {
			if obs.evidence > old.evidence && (old.evidence != proofDirect || (old.Source == obs.Source && old.Entry == obs.Entry)) {
				normalizeProxyObservationStatuses(&obs)
				obs.ID, obs.Time = old.ID, old.Time
				*old = obs
				s.invalidateLocked()
			}
			continue
		}
		s.addLocked(obs, at)
		visit.id = s.rows[(s.head+s.count-1)%len(s.rows)].ID
		seen[key] = visit
	}
	if len(remove) > 0 {
		kept := 0
		for i := 0; i < s.count; i++ {
			idx := (s.head + i) % len(s.rows)
			if remove[s.rows[idx].ID] {
				continue
			}
			if kept != i {
				s.rows[(s.head+kept)%len(s.rows)] = s.rows[idx]
			}
			kept++
		}
		for i := kept; i < s.count; i++ {
			s.rows[(s.head+i)%len(s.rows)] = proxyObservation{}
		}
		s.count = kept
		s.invalidateLocked()
	}
	s.kernelSeen = seen
}
func proxyDecision(r proxyObservation) (string, string) {
	switch {
	case r.FlowClass == "局域网转发":
		return "局域网直连", "direct"
	case r.FlowClass == systemService:
		return r.Rule, "neutral"
	case systemFlow(r.FlowClass):
		return r.FlowClass, "neutral"
	case r.Rule == "多个候选，未确认":
		return "无法唯一关联", "warning"
	case r.Rule == "未确认" || r.Rule == "不适用":
		return "归属未确认", "warning"
	}
	action := ""
	if r.Result == "blocked" || r.Outbound == "阻断" {
		if r.RuleID == "" && r.RuleSnapshot == nil {
			return "已确认阻断", "danger"
		}
		action = "block"
	} else if r.OutboundTag == "out-warp" || r.Outbound == "WARP" {
		action = "warp"
	} else if r.Outbound == "直连" {
		action = "direct"
	} else if strings.HasPrefix(r.OutboundTag, "out-") && r.Outbound != "未确认" {
		action = "proxy"
	}
	// A verified editor name may itself include dots or text like 第 N 条.
	var ruleLabel string
	if r.RuleSnapshot != nil && r.RuleSnapshot.nameKey != "" {
		ruleLabel = r.RuleSnapshot.Name
	} else {
		ruleLabel = contextualRuleDecisionLabel(displayRuleDecisionLabel(r.Rule), r.Rule, r.RuleStatus, action, r.Result)
	}
	if r.RuleSnapshot != nil && r.RuleSnapshot.QUICBlock {
		ruleLabel = quicBlockLabel(ruleLabel)
	}
	return ruleLabel, observationRuleTone(r.Rule, r.RuleStatus, r.FlowClass, r.Result, action)
}
func proxyExit(r proxyObservation) string { return strings.TrimSuffix(r.Exit, "（配置绑定）") }

// IDs must refer to the event-time snapshot, even when two rules share a label.
func proxyRuleKey(r *proxyObservation) string {
	if r.RuleID != "" && r.RuleID != "unknown" {
		key := r.PolicyVersion + "|" + r.RuleID
		if r.RuleSnapshot != nil && r.RuleSnapshot.nameKey != "" {
			key += "|" + r.RuleSnapshot.nameKey
		}
		return key
	}
	return r.PolicyVersion + "|" + r.Decision
}
func proxyNodeMatches(r *proxyObservation, kind, value string) bool {
	switch kind {
	case "source":
		return topologySourceLabel(r.Source) == value
	case "entry":
		return r.Entry == value
	case "rule":
		return proxyRuleKey(r) == value
	case "upstream":
		return r.Outbound == value
	case "exit":
		return proxyExit(*r) == value
	}
	return false
}
func proxyObservationPath(r proxyObservation) [5]dnsTopologyNode {
	if r.Decision == "" {
		normalizeProxyObservationStatuses(&r)
	}
	src, exit := topologySourceLabel(r.Source), proxyExit(r)
	action, note := "", ""
	if snapshot := r.RuleSnapshot; snapshot != nil {
		action = snapshot.Action
		if snapshot.QUICBlock {
			note = snapshot.Explanation
		}
	}
	return [5]dnsTopologyNode{
		{Kind: "source", ID: "source:" + src, Label: src},
		{Kind: "entry", ID: "entry:" + r.Entry, Label: r.Entry},
		{Kind: "rule", ID: "rule:" + proxyRuleKey(&r), Label: r.Decision, Tone: r.DecisionTone, Action: action, Note: note},
		{Kind: "upstream", ID: "upstream:" + r.Outbound, Label: r.Outbound},
		{Kind: "exit", ID: "exit:" + exit, Label: exit},
	}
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
		scope := q.Get("scope")
		matched := rows[:0]
		search := strings.ToLower(strings.TrimSpace(q.Get("q")))
		filtered := hasObservationColumnFilters(q)
		state, node := q.Get("domain_state"), q.Get("node")
		kind, value, _ := strings.Cut(node, ":")
		type edgeKey struct {
			from, to *dnsTopologyNode
			expected bool
		}
		nodes := map[string]*dnsTopologyNode{}
		edges := map[edgeKey]*dnsTopologyEdge{}
		for _, row := range rows {
			result.latest = max(result.latest, row.Time)
			if scope != "all" && (scope == "system") != systemFlow(row.FlowClass) {
				continue
			}
			if search != "" && !strings.Contains(strings.ToLower(row.Source+" "+row.Destination+" "+row.Domain+" "+row.Outbound), search) {
				continue
			}
			if result := q.Get("result"); result != "" && result != row.Result {
				continue
			}
			// Resolve the selected node and quick filter before allocating
			// column values, path nodes or edges for unrelated connections.
			if node != "" && !proxyNodeMatches(&row, kind, value) {
				continue
			}
			if state != "" && proxyDomainState(row) != state {
				continue
			}
			if filtered && !observationMatch(q, proxyObservationValues(row)) {
				continue
			}
			result.matchedLatest = max(result.matchedLatest, row.Time)
			path := proxyObservationPath(row)
			// Rule details are fetched on demand, not repeated across every list row.
			listed := row
			if row.RuleSnapshot != nil && row.RuleSnapshot.QUICBlock {
				listed.RuleNote = row.RuleSnapshot.Explanation
			}
			listed.RuleSnapshot = nil
			listed.RuleNode = path[2].ID
			listed.Exit = proxyExit(row)
			if listed.Rule == "不适用" {
				listed.Rule = listed.Decision
			}
			matched = append(matched, listed)
			ruleUnknown := !proxyNoRule(row.FlowClass) && (row.RuleStatus == "missing" || row.Rule == "未采集" || row.Rule == "规则未获取" || strings.HasPrefix(row.Rule, "未采集") || strings.HasPrefix(row.Rule, "WARP 规则 "))
			var previous *dnsTopologyNode
			for i, n := range path {
				cur := nodes[n.ID]
				if cur == nil {
					copy := n
					cur = &copy
					nodes[n.ID] = cur
				}
				cur.Count++
				if i == 4 && n.Label != "未确认" && n.Label != proxyNoExit {
					if row.ExitExpected {
						cur.Configured++
					} else {
						cur.Measured++
					}
				}
				cur.Tone = mergeObservationTone(cur.Tone, n.Tone)
				if previous != nil {
					expected := i == 1 && row.Entry == "未确认" || (i == 2 || i == 3) && ruleUnknown || i == 4 && (row.ExitExpected || row.Outbound == "未确认")
					key := edgeKey{previous, cur, expected}
					edge := edges[key]
					if edge == nil {
						edge = &dnsTopologyEdge{From: previous.ID, To: cur.ID, Expected: expected}
						edges[key] = edge
					}
					edge.Count++
				}
				previous = cur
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
		nodeList, edgeList, nodesLimited, edgesLimited := limitTopology(nodeList, edgeList)
		// Avoid pinning an entire large window for a sparse filtered result.
		if len(matched)*4 < len(rows) {
			matched = append([]proxyObservation{}, matched...)
		} else {
			clear(rows[len(matched):])
		}
		result.quality = proxyQuality(matched).view(result.evicted, result.dropped)
		result.rows, result.nodes, result.edges = matched, nodeList, edgeList
		result.topologyNodesLimited, result.topologyEdgesLimited = nodesLimited, edgesLimited
		s.remember(result)
	}
	matched, nodeList, edgeList := result.rows, result.nodes, result.edges
	size, _ := strconv.Atoi(q.Get("page_size"))
	if size < 1 {
		size = 20
	}
	size = min(size, maxObservationPageSize)
	page, _ := strconv.Atoi(q.Get("page"))
	page = max(1, min(page, max(1, (len(matched)+size-1)/size)))
	start := min((page-1)*size, len(matched))
	items := matched[start:min(start+size, len(matched))]
	return M{"items": items, "total": len(matched), "retained": result.retained, "latest": result.latest, "matched_latest": result.matchedLatest, "page": page, "page_size": size, "nodes": nodeList, "edges": edgeList, "topology_nodes_limited": result.topologyNodesLimited, "topology_edges_limited": result.topologyEdgesLimited, "quality": result.quality, "updated": now(), "revision": strconv.FormatUint(result.revision, 36), "budget": observationBudget(items, len(items), nodeList, edgeList, len(matched)), "enabled": policy.enabled, "refresh_seconds": policy.refresh, "retention_seconds": policy.minutes * 60, "capacity": policy.capacity, "coverage": "最近观测到的核心出站事件与隧道连接，非全机活动连接总数；DNS 另行统计。选择出站不代表访问成功。"}
}
func (s *proxyObservationStore) detail(id string) *proxyObservation {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(time.Now())
	for i := 0; i < s.count; i++ {
		r := s.rows[(s.head+i)%len(s.rows)]
		if r.ID == id {
			if r.Rule == "不适用" {
				r.Rule = r.Decision
			}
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
		s.rows[i].DomainBasis = ""
		s.rows[i].DomainNote = "域名识别已关闭"
		s.rows[i].DomainStatus = "disabled"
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
		if problem := firstNonempty(str(summary["error"]), str(summary["direction_issue"])); problem != "" {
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
