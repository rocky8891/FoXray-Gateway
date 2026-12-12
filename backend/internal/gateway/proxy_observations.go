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
	ExitExpected  bool               `json:"exit_expected"`
	Result        string             `json:"result"`
	Basis         string             `json:"basis"`
}
type proxyOutboundSnapshot struct{ label, class, iface string }
type proxyObservationStore struct {
	mu            sync.Mutex
	rows          []proxyObservation
	sequence      uint64
	kernelSeen    map[string]bool
	engineStamp   time.Time
	engineVersion string
	outbounds     map[string]proxyOutboundSnapshot
	rules         map[string]*proxyRuleSnapshot
}

// Restricted local deployment evidence; no client, target or rule conditions.
func (a *App) proxyObservationStatus() M {
	s := &a.proxyObservations
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(time.Now())
	status := M{"retained": len(s.rows), "attached": 0, "missing": 0}
	attached, missing := 0, 0
	for _, row := range s.rows {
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
	s.sequence++
	row.ID = strconv.FormatInt(at.UnixNano(), 36) + "-" + strconv.FormatUint(s.sequence, 36)
	s.rows = append(s.rows, row)
	s.pruneLocked(at)
}
func (s *proxyObservationStore) pruneLocked(at time.Time) {
	cutoff := float64(at.Add(-dnsObservationTTL).UnixMilli()) / 1000
	kept := s.rows[:0]
	for _, row := range s.rows {
		if row.Time >= cutoff {
			kept = append(kept, row)
		}
	}
	if len(kept) > dnsObservationCapacity {
		kept = kept[len(kept)-dnsObservationCapacity:]
	}
	s.rows = kept
}
func (a *App) observeProxyRoute(e routeEvent) {
	if e.Inbound != "tun" {
		return
	} // DNS and diagnostic traffic have separate accounting.
	if !a.monitorEnabled("xray", "connections") {
		return
	}
	// Configuration saves take a.mu before clearing the observation store.
	// Keep that lock order and serialize domain opt-out with in-flight events.
	a.mu.RLock()
	defer a.mu.RUnlock()
	s := &a.proxyObservations
	s.mu.Lock()
	defer s.mu.Unlock()
	enginePath := filepath.Join(a.base, "engine.json")
	stat, statErr := os.Stat(enginePath)
	if statErr != nil {
		s.outbounds = nil
		s.rules = nil
		s.engineVersion = ""
		s.engineStamp = time.Time{}
	}
	if statErr == nil && !stat.ModTime().Equal(s.engineStamp) {
		s.outbounds = nil
		s.rules = nil
		s.engineVersion = ""
		s.engineStamp = time.Time{}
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
			s.outbounds, s.engineVersion, s.engineStamp = snapshots, routingEventVersion(engine), stat.ModTime()
			s.rules = a.proxyRuleSnapshots(engine, snapshots)
		}
	}
	meta, known := s.outbounds[e.Outbound]
	version := e.PolicyVersion
	if s.engineStamp.Unix() > e.Timestamp || (version != "" && version != s.engineVersion) {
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
		if s.engineStamp.Unix() <= e.Timestamp && version == s.engineVersion {
			ruleSnapshot = s.rules[version+"/"+e.RuleID]
		}
		if ruleSnapshot != nil {
			rule = ruleSnapshot.Name
		} else {
			basis += "未取得对应版本的规则快照，不使用当前规则补算。"
		}
	}
	s.addLocked(proxyObservation{Time: float64(e.Timestamp), Source: e.Source, Destination: eventTarget(e), Domain: domain, Protocol: e.Network, Entry: "Xray / tun", Rule: rule, RuleID: e.RuleID, PolicyVersion: version, RuleSnapshot: ruleSnapshot, Outbound: label, OutboundTag: e.Outbound, Exit: exit, ExitExpected: meta.class != "blocked", Result: result, Basis: basis}, time.Now())
}

// Feed from the existing kernel connection collector; no second polling loop.
func (a *App) observeProxyConnections(rows []M, summaries M) {
	s := &a.proxyObservations
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	for _, r := range rows {
		module := str(r["module"])
		if module != "warp" && module != "wireguard" {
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
		s.addLocked(proxyObservation{Time: now(), Source: str(r["source"]), Destination: str(r["destination"]), Protocol: str(r["protocol"]), Entry: "未确认", Rule: "未采集", Outbound: map[string]string{"warp": "WARP", "wireguard": "WireGuard"}[module], Exit: iface, ExitExpected: iface == "未确认", Result: "observed", Basis: "已有内核连接采集器观测到的隧道业务连接；没有核心规则、入口或业务应答证据，不与 DNS 按域名合并。"}, time.Now())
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
	defer s.mu.Unlock()
	s.pruneLocked(time.Now())
	rows := append([]proxyObservation{}, s.rows...)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Time > rows[j].Time })
	return rows
}
func (s *proxyObservationStore) view(q url.Values) M {
	rows := s.snapshot()
	matched := []proxyObservation{}
	nodes := map[string]*dnsTopologyNode{}
	edges := map[string]*dnsTopologyEdge{}
	for _, row := range rows {
		if search := strings.ToLower(strings.TrimSpace(q.Get("q"))); search != "" && !strings.Contains(strings.ToLower(row.Source+" "+row.Destination+" "+row.Domain+" "+row.Outbound), search) {
			continue
		}
		if result := q.Get("result"); result != "" && result != row.Result {
			continue
		}
		if !observationMatch(q, proxyObservationValues(row)) {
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
				expected := i == 1 && row.Entry == "未确认" || i == 2 || i == 3 && row.Rule == "未采集" || i == 4 && row.ExitExpected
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
		return edgeList[i].From+edgeList[i].To+strconv.FormatBool(edgeList[i].Expected) < edgeList[j].From+edgeList[j].To+strconv.FormatBool(edgeList[j].Expected)
	})
	sort.SliceStable(matched, func(i, j int) bool {
		return observationLess(q, proxyObservationValues(matched[i]), proxyObservationValues(matched[j]))
	})
	size, _ := strconv.Atoi(q.Get("page_size"))
	if size < 1 {
		size = 20
	}
	size = min(size, 2000)
	page, _ := strconv.Atoi(q.Get("page"))
	page = max(1, min(page, max(1, (len(matched)+size-1)/size)))
	start := min((page-1)*size, len(matched))
	return M{"items": matched[start:min(start+size, len(matched))], "total": len(matched), "retained": len(rows), "page": page, "page_size": size, "nodes": nodeList, "edges": edgeList, "updated": now(), "capacity": 2000, "retention_seconds": 600, "coverage": "最近观测到的核心出站事件与隧道连接，非全机活动连接总数；DNS 另行统计。选择出站不代表访问成功。"}
}
func (s *proxyObservationStore) detail(id string) *proxyObservation {
	for _, r := range s.snapshot() {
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
}
func (a *App) proxyObservationView(q url.Values) M {
	result := a.proxyObservations.view(q)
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
	if rows := a.proxyObservations.snapshot(); len(rows) > 0 && rows[0].Time > num(status["updated"]) {
		status["updated"] = rows[0].Time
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
