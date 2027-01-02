package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const dnsObservationCapacity = 10000
const dnsObservationTTL = 10 * time.Minute

type dnsObservationContextKey struct{}
type dnsObservationPeerKey struct{}
type dnsQueryAttempt struct {
	Action     string  `json:"action"`
	Server     string  `json:"server"`
	Transport  string  `json:"transport"`
	DurationMS float64 `json:"duration_ms"`
	Result     string  `json:"result"`
	Error      string  `json:"error,omitempty"`
	LocalAddr  string  `json:"local_addr,omitempty"`
}
type dnsQueryObservation struct {
	DirectCacheHit bool               `json:"direct_cache_hit,omitempty"`
	ID             string             `json:"id"`
	Time           float64            `json:"time"`
	Completed      float64            `json:"completed"`
	Source         string             `json:"source"`
	SourceBasis    string             `json:"source_basis"`
	OriginalDNS    string             `json:"original_dns,omitempty"`
	Domain         string             `json:"domain"`
	Type           string             `json:"type"`
	Transport      string             `json:"transport"`
	Entry          string             `json:"entry"`
	RuleID         string             `json:"rule_id"`
	Rule           string             `json:"rule"`
	RuleNamed      bool               `json:"rule_named,omitempty"`
	PolicyVersion  string             `json:"policy_version"`
	RuleStatus     string             `json:"rule_status,omitempty"`
	RuleNote       string             `json:"rule_note,omitempty"`
	RuleSnapshot   *proxyRuleSnapshot `json:"rule_snapshot,omitempty"`
	InitialAction  string             `json:"initial_action"`
	FinalAction    string             `json:"final_action"`
	Upstream       string             `json:"upstream"`
	ExpectedExit   string             `json:"expected_exit"`
	ExitBasis      string             `json:"exit_basis"`
	Result         string             `json:"result"`
	RCode          int                `json:"rcode"`
	DurationMS     float64            `json:"duration_ms"`
	Failover       bool               `json:"failover"`
	Fallback       bool               `json:"fallback"`
	Diagnostic     bool               `json:"diagnostic"`
	Answers        []string           `json:"answers"`
	Attempts       []dnsQueryAttempt  `json:"attempts"`
	started        time.Time
	generation     uint64
}
type dnsObservationStore struct {
	observationWindow[*dnsQueryObservation]
	ruleVersions    map[string]map[string]*proxyRuleSnapshot
	versionOrder    []string
	quality         M
	qualityRevision uint64
	qualityReady    bool
}

func (r *dnsQueryObservation) observationTimestamp() float64 { return r.Completed }
func (s *dnsObservationStore) add(row *dnsQueryObservation, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.disabled {
		s.addLocked(row, at)
	}
}
func (s *dnsObservationStore) addLocked(row *dnsQueryObservation, at time.Time) {
	s.sequence++
	normalizeDNSObservationStatuses(row)
	row.ID = strconv.FormatInt(at.UnixMilli(), 36) + "-" + strconv.FormatUint(s.sequence, 36)
	row.Completed = float64(at.UnixMilli()) / 1000
	s.pushLocked(row, at)
}
func (s *dnsObservationStore) snapshot(at time.Time) []*dnsQueryObservation {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := s.copyLocked(at)
	slices.Reverse(rows)
	return rows
}
func dnsQueryObservationFrom(ctx context.Context) *dnsQueryObservation {
	row, _ := ctx.Value(dnsObservationContextKey{}).(*dnsQueryObservation)
	return row
}
func dnsPolicyFingerprint(c M) string {
	raw, _ := json.Marshal(c)
	hash := sha256.Sum256(raw)
	return fmt.Sprintf("%x", hash[:8])
}
func dnsObserveDecision(ctx context.Context, c M, rule M, action string, fallback bool, reason string) (string, bool) {
	ruleID := firstNonempty(str(rule["id"]), reason)
	ruleName := firstNonempty(routingRuleName(rule), reason)
	return dnsObserveDecisionWithMeta(ctx, c, ruleID, ruleName, action, fallback, reason)
}
func dnsObserveRule(ctx context.Context, c, r M, id, priority, action, reason string) (string, bool) {
	label, named := dnsRuleDisplayName(r, action, priority)
	if row := dnsQueryObservationFrom(ctx); row != nil {
		row.RuleNamed = named
	}
	return dnsObserveDecisionWithMeta(ctx, c, id, label, action, false, reason)
}
func dnsObserveDecisionWithMeta(ctx context.Context, c M, ruleID, ruleName, action string, fallback bool, reason string) (string, bool) {
	if row := dnsQueryObservationFrom(ctx); row != nil {
		row.InitialAction = action
		row.FinalAction = action
		row.RuleID = firstNonempty(ruleID, reason)
		row.Rule = firstNonempty(ruleName, reason)
		row.PolicyVersion = str(c["_dns_policy_version"])
		if row.PolicyVersion == "" {
			row.PolicyVersion = dnsPolicyFingerprint(M{"direct": c["dns_direct_servers"], "proxy": c["dns_proxy_servers"], "private": c["dns_private_upstreams"], "mode": reason})
		}
	}
	return action, fallback
}
func dnsObserveAttempt(ctx context.Context, action, server, transport string, started time.Time, response []byte, err error, valid bool) {
	dnsObserveAttemptWithLocal(ctx, action, server, transport, "", started, response, err, valid)
}
func dnsObserveAttemptWithLocal(ctx context.Context, action, server, transport, localAddr string, started time.Time, response []byte, err error, valid bool) {
	row := dnsQueryObservationFrom(ctx)
	if row == nil || len(row.Attempts) >= 64 {
		return
	}
	attempt := dnsQueryAttempt{Action: action, Server: net.JoinHostPort(server, "53"), Transport: transport, DurationMS: float64(time.Since(started).Microseconds()) / 1000, Result: "INVALID", LocalAddr: localAddr}
	if err != nil {
		attempt.Result = "ERROR"
		attempt.Error = "连接或传输失败"
		if e, ok := err.(net.Error); ok && e.Timeout() || ctx.Err() != nil {
			attempt.Result = "TIMEOUT"
			attempt.Error = "查询超时"
		}
	} else if valid && len(response) >= 12 {
		attempt.Result = dnsRCode(int(response[3] & 15))
	}
	row.Attempts = append(row.Attempts, attempt)
	row.FinalAction = action
	if valid && err == nil && len(response) >= 12 && response[3]&15 != 2 && response[3]&15 != 5 {
		row.Upstream = attempt.Server
	}
}
func dnsRCode(code int) string {
	if name, ok := map[int]string{0: "NOERROR", 1: "FORMERR", 2: "SERVFAIL", 3: "NXDOMAIN", 4: "NOTIMP", 5: "REFUSED"}[code]; ok {
		return name
	}
	return fmt.Sprintf("RCODE%d", code)
}
func dnsTypeName(kind uint16) string {
	if name, ok := map[uint16]string{1: "A", 2: "NS", 5: "CNAME", 6: "SOA", 12: "PTR", 15: "MX", 16: "TXT", 28: "AAAA", 33: "SRV", 64: "SVCB", 65: "HTTPS"}[kind]; ok {
		return name
	}
	return strconv.Itoa(int(kind))
}
func dnsObservationIPs(answers []string) []string {
	ips := []string{}
	seen := map[string]bool{}
	for _, entry := range answers {
		var ip string
		if rest, ok := strings.CutPrefix(entry, "A "); ok {
			ip = strings.TrimSpace(rest)
		} else if rest, ok := strings.CutPrefix(entry, "AAAA "); ok {
			ip = strings.TrimSpace(rest)
		}
		if ip != "" && !seen[ip] {
			seen[ip] = true
			ips = append(ips, ip)
		}
	}
	return ips
}

func dnsObservationAnswerText(answers []string) string {
	ips := dnsObservationIPs(answers)
	if len(ips) > 0 {
		others := []string{}
		for _, entry := range answers {
			if !strings.HasPrefix(entry, "A ") && !strings.HasPrefix(entry, "AAAA ") {
				others = append(others, entry)
			}
		}
		if len(others) > 0 {
			return strings.Join(ips, ", ") + " (" + strings.Join(others, ", ") + ")"
		}
		return strings.Join(ips, ", ")
	}
	return strings.Join(answers, ", ")
}

func dnsObservationAnswers(raw []byte) []string {
	out := []string{}
	q, e := parseDNSQuestion(raw)
	if e != nil {
		return out
	}
	offset := q.end
	for i := 0; i < int(binary.BigEndian.Uint16(raw[6:8])) && i < 32 && len(out) < 16; i++ {
		_, end, err := dnsName(raw, offset)
		if err != nil || end+10 > len(raw) {
			break
		}
		kind := binary.BigEndian.Uint16(raw[end : end+2])
		size := int(binary.BigEndian.Uint16(raw[end+8 : end+10]))
		start := end + 10
		offset = start + size
		if offset > len(raw) {
			break
		}
		value := ""
		switch {
		case kind == 1 && size == 4, kind == 28 && size == 16:
			value = net.IP(raw[start:offset]).String()
		case kind == 2 || kind == 5 || kind == 12:
			value, _, _ = dnsName(raw, start)
		case kind == 15 && size >= 3:
			host, _, _ := dnsName(raw, start+2)
			value = fmt.Sprintf("%d %s", binary.BigEndian.Uint16(raw[start:start+2]), host)
		case kind == 16:
			for p := start; p < offset && len(value) < 256; {
				n := int(raw[p])
				p++
				if p+n > offset {
					break
				}
				value += string(raw[p : p+n])
				p += n
			}
		}
		if value != "" {
			if len(value) > 256 {
				value = value[:256]
			}
			out = append(out, dnsTypeName(kind)+" "+value)
		}
	}
	return out
}
func (d *LANResolver) observeDNS(ctx context.Context, raw []byte, original, network string) (context.Context, *dnsQueryObservation) {
	if d.app == nil || dnsQueryObservationFrom(ctx) != nil {
		return ctx, nil
	}
	enabled, generation := d.app.effectiveDNSObservationMode()
	if !enabled {
		return ctx, nil
	}
	q, err := parseDNSQuestion(raw)
	if err != nil || raw[2]&0x80 != 0 {
		return ctx, nil
	}
	entry := "Xray 智能 DNS"
	if d.systemDNS {
		entry = "系统 DNS 入口"
	} else if d.warpHost {
		entry = "WARP 本机 DNS"
		if d.warpLANMode != "" {
			entry = "WARP LAN DNS · " + d.warpLANMode
		}
	}
	source, _ := ctx.Value(dnsObservationPeerKey{}).(string)
	ip := endpointAddress(source)
	basis := "解析器入站连接"
	if !ip.IsValid() || ip.IsLoopback() {
		source = "本机转发入口"
		basis = "原始客户端未确认"
	} else {
		source = ip.String()
	}
	_, diagnostic := ctx.Value(dnsDiagnosticTraceKey{}).(*dnsDiagnosticTrace)
	row := &dnsQueryObservation{Time: float64(time.Now().UnixMilli()) / 1000, started: time.Now(), Source: source, SourceBasis: basis, OriginalDNS: original, Domain: q.name, Type: dnsTypeName(q.kind), Transport: network, Entry: entry, Diagnostic: diagnostic, Rule: "未确认", RuleID: "unknown", ExpectedExit: "未确认", ExitBasis: "未取得实际接口或节点证据", Attempts: []dnsQueryAttempt{}, Answers: []string{}}
	row.generation = generation
	return context.WithValue(ctx, dnsObservationContextKey{}, row), row
}
func (d *LANResolver) finishDNSObservation(row *dnsQueryObservation, response []byte) {
	row.DurationMS = float64(time.Since(row.started).Microseconds()) / 1000
	row.RCode = -1
	row.Result = "NO_RESPONSE"
	if len(response) >= 12 {
		row.RCode = int(response[3] & 15)
		row.Result = dnsRCode(row.RCode)
		row.Answers = dnsObservationAnswers(response)
	}
	if row.InitialAction == "block" {
		row.Result = "BLOCKED"
	}
	if row.Result == "SERVFAIL" && len(row.Attempts) > 0 {
		allTimeout := true
		for _, attempt := range row.Attempts {
			allTimeout = allTimeout && attempt.Result == "TIMEOUT"
		}
		if allTimeout {
			row.Result = "TIMEOUT"
		}
	}
	for i, attempt := range row.Attempts {
		if i > 0 && attempt.Action == row.Attempts[i-1].Action {
			row.Failover = true
		}
		if attempt.Action != row.InitialAction {
			row.Fallback = true
		}
	}
	switch {
	case row.FinalAction == "rewrite":
		row.Upstream = "未请求上游"
		row.ExpectedExit = "本地应答"
		row.ExitBasis = "精确命中 DNS 改写，未发起上游查询"
		if row.Result == "SERVFAIL" {
			row.ExpectedExit = "本地处理失败"
		}
	case row.FinalAction == "block":
		row.ExpectedExit = "本地阻断"
		row.ExitBasis = "解析器已拒绝查询"
	case row.DirectCacheHit:
		row.ExpectedExit = "本地应答"
		row.ExitBasis = "直连 DNS 缓存命中，本次未请求上游"
		if row.Upstream == "直连 DNS 过期兜底" {
			row.ExitBasis = "直连上游不可用，复用保留期内的过期地址"
		}
	case row.FinalAction == "direct":
		row.ExpectedExit = "物理网络 · 预计直连"
	case row.FinalAction == "private":
		row.ExpectedExit = "系统路由 · 实际接口未确认"
	case row.FinalAction == "warp":
		row.ExpectedExit = "WARP 隧道 · 预计"
	case strings.HasPrefix(row.FinalAction, "proxy"):
		if row.ExpectedExit == "未确认" {
			row.ExpectedExit = "Xray 转发入口 · 节点未确认"
		}
	}
	d.app.publishDNSObservation(row, time.Now())
}

type dnsTopologyNode struct {
	Action     string `json:"action,omitempty"`
	Note       string `json:"note,omitempty"`
	Configured int    `json:"configured,omitempty"`
	Measured   int    `json:"measured,omitempty"`
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Label      string `json:"label"`
	Count      int    `json:"count"`
	Tone       string `json:"tone,omitempty"`
}
type dnsTopologyEdge struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Count    int    `json:"count"`
	Expected bool   `json:"expected"`
}

func dnsObservationPath(row *dnsQueryObservation) []dnsTopologyNode {
	upstream := row.Upstream
	if upstream == "" {
		upstream = "未获有效上游应答"
	}
	if row.InitialAction == "block" {
		upstream = "不查询上游"
	}
	kinds := []string{"source", "entry", "rule", "upstream", "exit"}
	ruleLabel := row.Rule
	if !row.RuleNamed {
		ruleLabel = contextualRuleDecisionLabel(displayRuleDecisionLabel(row.Rule), row.Rule, row.RuleStatus, row.FinalAction, row.Result)
	}
	labels := []string{row.Source, row.Entry, ruleLabel, upstream, row.ExpectedExit}
	path := make([]dnsTopologyNode, 0, 5)
	for i, kind := range kinds {
		key := labels[i]
		tone := ""
		if kind == "rule" {
			key = row.PolicyVersion + "|" + row.RuleID + "|" + row.Rule
			tone = observationRuleTone(row.Rule, row.RuleStatus, "", row.Result, row.FinalAction)
		}
		path = append(path, dnsTopologyNode{ID: kind + ":" + key, Kind: kind, Label: labels[i], Tone: tone})
	}
	return path
}
func (s *dnsObservationStore) view(q url.Values) M {
	policy, result, rows := s.prepare(q)
	if rows != nil {
		result.quality = s.qualitySnapshot(rows, result.evicted, result.dropped)
		matched := rows[:0]
		filtered := hasObservationFilters(q)
		nodes := map[string]*dnsTopologyNode{}
		edges := map[string]*dnsTopologyEdge{}
		search := strings.ToLower(strings.TrimSpace(q.Get("q")))
		selected := q.Get("node")
		for _, row := range rows {
			if row.Diagnostic && q.Get("diagnostic") != "1" {
				continue
			}
			if search != "" && !strings.Contains(strings.ToLower(row.Domain+" "+row.Source+" "+row.Upstream+" "+strings.Join(row.Answers, " ")), search) {
				continue
			}
			if result := q.Get("result"); result != "" && row.Result != result {
				continue
			}
			if filtered && !observationMatch(q, dnsObservationValues(row)) {
				continue
			}
			path := dnsObservationPath(row)
			found := selected == ""
			for _, n := range path {
				found = found || n.ID == selected
			}
			if !found {
				continue
			}
			result.matchedLatest = max(result.matchedLatest, row.Time)
			matched = append(matched, row)
			for i, n := range path {
				if nodes[n.ID] == nil {
					copy := n
					nodes[n.ID] = &copy
				}
				nodes[n.ID].Count++
				nodes[n.ID].Tone = mergeObservationTone(nodes[n.ID].Tone, n.Tone)
				if i > 0 {
					key := path[i-1].ID + "\x00" + n.ID
					if edges[key] == nil {
						edges[key] = &dnsTopologyEdge{From: path[i-1].ID, To: n.ID, Expected: i == 4 && !row.DirectCacheHit && row.FinalAction != "block" && row.FinalAction != "rewrite"}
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
			if edgeList[i].From == edgeList[j].From {
				return edgeList[i].To < edgeList[j].To
			}
			return edgeList[i].From < edgeList[j].From
		})
		sortObservationRows(q, matched)
		nodeList, edgeList, nodesLimited, edgesLimited := limitTopology(nodeList, edgeList)
		clear(rows[len(matched):])
		result.rows, result.nodes, result.edges = matched, nodeList, edgeList
		result.topologyNodesLimited, result.topologyEdgesLimited = nodesLimited, edgesLimited
		s.remember(result)
	}
	if result.quality == nil {
		result.quality = s.qualitySnapshot(nil, result.evicted, result.dropped)
	}
	matched, nodeList, edgeList := result.rows, result.nodes, result.edges
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	size, _ := strconv.Atoi(q.Get("page_size"))
	if size < 1 {
		size = 20
	}
	if size > maxObservationPageSize {
		size = maxObservationPageSize
	}
	pages := max(1, (len(matched)+size-1)/size)
	page = min(page, pages)
	start := min((page-1)*size, len(matched))
	end := min(start+size, len(matched))
	items := make([]M, 0, end-start)
	for _, row := range matched[start:end] {
		items = append(items, M{"id": row.ID, "time": row.Time, "source": row.Source, "source_basis": row.SourceBasis, "domain": row.Domain, "type": row.Type, "answers": row.Answers, "answer_ips": dnsObservationIPs(row.Answers), "entry": row.Entry, "rule": row.Rule, "rule_id": row.RuleID, "policy_version": row.PolicyVersion, "rule_status": row.RuleStatus, "rule_note": row.RuleNote, "initial_action": row.InitialAction, "final_action": row.FinalAction, "upstream": row.Upstream, "direct_cache_hit": row.DirectCacheHit, "expected_exit": row.ExpectedExit, "result": row.Result, "duration_ms": row.DurationMS, "failover": row.Failover, "fallback": row.Fallback})
		if row.RuleNamed {
			items[len(items)-1]["rule_named"] = true
		}
	}
	return M{"items": items, "total": len(matched), "matched_latest": result.matchedLatest, "retained": result.retained, "page": page, "page_size": size, "nodes": nodeList, "edges": edgeList, "topology_nodes_limited": result.topologyNodesLimited, "topology_edges_limited": result.topologyEdgesLimited, "quality": result.quality, "updated": now(), "revision": strconv.FormatUint(result.revision, 36), "budget": observationBudget(items, len(items), nodeList, edgeList, len(matched)), "enabled": policy.enabled, "refresh_seconds": policy.refresh, "retention_seconds": policy.minutes * 60, "capacity": policy.capacity, "coverage": "仅统计进入 FoXray 解析器的查询；不含 dnsmasq 或客户端缓存、DoH/DoT 与外部绕过路径。转发入口无法还原的原始客户端、实际接口和代理节点不作实测展示。"}
}
func (s *dnsObservationStore) detail(id string) *dnsQueryObservation {
	for _, row := range s.snapshot(time.Now()) {
		if row.ID == id {
			return row
		}
	}
	return nil
}
