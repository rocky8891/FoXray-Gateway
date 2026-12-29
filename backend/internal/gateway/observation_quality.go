package gateway

import (
	"net"
	"strings"
	"time"
)

// observationQuality is deliberately derived from retained observations. It is
// a diagnostic view only and never participates in routing or DNS decisions.
type observationQuality struct {
	Total                                                 int
	Business, EntryConfirmed, ExitEligible, ExitConfirmed int
	Eligible                                              int
	DomainCore                                            int
	DomainDNS                                             int
	DomainUnidentified                                    int
	DomainDisabled                                        int
	DomainAmbiguous                                       int
	RuleConfirmed                                         int
	RuleMissing                                           int
	RuleNotApplicable                                     int
	AssociationConfirmed                                  int
	AssociationUnconfirmed                                int
	AssociationNotApplicable                              int
	Success                                               int
	Failure                                               int
	Diagnostics                                           int
	Failover                                              int
	Fallback                                              int
}

func percent(part, total int) float64 {
	if total <= 0 {
		return 0
	}
	return float64(part) * 100 / float64(total)
}

func (q observationQuality) view(evicted, dropped uint64) M {
	return M{
		"total":    q.Total,
		"business": q.Business, "system": q.Total - q.Business,
		"entry_confirmed": q.EntryConfirmed, "exit_eligible": q.ExitEligible, "exit_confirmed": q.ExitConfirmed,
		"entry_confirmed_rate": percent(q.EntryConfirmed, q.Business), "exit_confirmed_rate": percent(q.ExitConfirmed, q.ExitEligible),
		"eligible":                   q.Eligible,
		"domain_core":                q.DomainCore,
		"domain_dns":                 q.DomainDNS,
		"domain_unidentified":        q.DomainUnidentified,
		"domain_disabled":            q.DomainDisabled,
		"domain_ambiguous":           q.DomainAmbiguous,
		"domain_identified_rate":     percent(q.DomainCore+q.DomainDNS, q.Eligible),
		"rule_confirmed":             q.RuleConfirmed,
		"rule_missing":               q.RuleMissing,
		"rule_not_applicable":        q.RuleNotApplicable,
		"rule_confirmed_rate":        percent(q.RuleConfirmed, q.Eligible),
		"association_confirmed":      q.AssociationConfirmed,
		"association_unconfirmed":    q.AssociationUnconfirmed,
		"association_not_applicable": q.AssociationNotApplicable,
		"association_confirmed_rate": percent(q.AssociationConfirmed, q.Eligible),
		"success":                    q.Success,
		"failure":                    q.Failure,
		"diagnostics":                q.Diagnostics,
		"failover":                   q.Failover,
		"fallback":                   q.Fallback,
		"capacity_evicted":           evicted,
		"collection_dropped":         dropped,
	}
}

func topologySourceLabel(value string) string {
	// A bare IPv6 address contains colons but has no port. Check it before
	// applying the legacy host:port fallback so the topology never truncates
	// an IPv6 source such as 2001:db8::1.
	if parsed := net.ParseIP(strings.Trim(value, "[]")); parsed != nil {
		return strings.Trim(value, "[]")
	}
	host, _, err := net.SplitHostPort(value)
	if err == nil && host != "" {
		return strings.Trim(host, "[]")
	}
	if i := strings.LastIndex(value, ":"); i > 0 && !strings.Contains(value[i+1:], "]") {
		return value[:i]
	}
	return value
}

// Keep the list and topology value compact. The immutable rule snapshot still
// carries the original position and full name for the detail view.
func displayRuleDecisionLabel(value string) string {
	raw := strings.TrimSpace(value)
	switch raw {
	case "", "未采集":
		return "规则未获取"
	case "多个候选，未确认":
		return "无法唯一关联"
	case "未确认":
		return "归属未确认"
	case "不适用":
		return "不适用"
	}
	if strings.HasPrefix(strings.ToLower(raw), "default ·") {
		parts := strings.Split(raw, "·")[1:]
		kept := make([]string, 0, len(parts))
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" || (strings.HasPrefix(part, "第") && strings.HasSuffix(part, "条")) {
				continue
			}
			kept = append(kept, part)
		}
		if len(kept) > 0 {
			return strings.Join(kept, " · ")
		}
		return "默认规则"
	}
	parts := strings.Split(raw, "·")
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || (strings.HasPrefix(part, "第") && strings.HasSuffix(part, "条")) {
			continue
		}
		kept = append(kept, part)
	}
	if len(kept) == 0 {
		return raw
	}
	return strings.Join(kept, " · ")
}

// observationRuleTone is shared by DNS and proxy topology nodes. It combines
// evidence quality with the confirmed transport action so the same rule node
// has the same meaning in both topology views.
func observationRuleTone(rule, status, flowClass, result, finalAction string) string {
	if flowClass == "访问本机" || flowClass == "系统检测" || flowClass == "隧道自身" || rule == "不适用" {
		return "neutral"
	}
	action := strings.ToLower(strings.TrimSpace(finalAction))
	if strings.EqualFold(result, "blocked") || strings.EqualFold(result, "BLOCKED") || action == "block" || rule == "阻断" {
		return "danger"
	}
	if status == "missing" || rule == "" || rule == "未采集" || rule == "规则未获取" || strings.HasPrefix(rule, "核心规则 ") || strings.HasPrefix(rule, "WARP 规则 ") {
		return "warning"
	}
	// A confirmed action is more useful than a generic success color: proxy and
	// WARP are blue, direct is green. This applies to both concrete rules and
	// default policies; the label itself still decides whether a rule name is
	// shown.
	switch {
	case action == "warp", action == "proxy", strings.HasPrefix(action, "proxy-node:"):
		return "proxy"
	case action == "direct":
		return "direct"
	}
	if status == "confirmed" || strings.Contains(rule, " · ") || rule != "未确认" {
		return "confirmed"
	}
	return "neutral"
}

func mergeObservationTone(current, next string) string {
	rank := map[string]int{"": 0, "neutral": 1, "confirmed": 2, "proxy": 3, "direct": 3, "warning": 4, "danger": 5}
	if rank[next] > rank[current] {
		return next
	}
	return current
}

func contextualRuleDecisionLabel(label, rawRule, status, action, result string) string {
	rawRule = strings.TrimSpace(rawRule)
	normalizedAction := strings.ToLower(strings.TrimSpace(action))
	if strings.HasPrefix(rawRule, "WARP 规则 ") {
		return "WARP · 规则快照缺失"
	}
	if strings.HasPrefix(rawRule, "核心规则 ") {
		if strings.HasPrefix(normalizedAction, "proxy") {
			return "代理 · 规则快照缺失"
		}
		switch normalizedAction {
		case "warp":
			return "WARP · 规则快照缺失"
		case "proxy":
			return "代理 · 规则快照缺失"
		case "direct":
			return "直连 · 规则快照缺失"
		default:
			return "规则快照缺失"
		}
	}
	missing := status == "missing" || rawRule == "" || rawRule == "未采集" || rawRule == "规则未获取"
	if !missing {
		return label
	}
	if strings.EqualFold(result, "blocked") || strings.EqualFold(result, "BLOCKED") || action == "block" {
		return "阻断 · " + label
	}
	if strings.HasPrefix(normalizedAction, "proxy") {
		return "代理 · " + label
	}
	switch normalizedAction {
	case "warp":
		return "WARP · " + label
	case "direct":
		return "直连 · " + label
	}
	return label
}

func systemFlow(flow string) bool {
	switch flow {
	case systemService, "访问本机", "系统检测", "延迟检测", "速度检测", "域名解析", "时间同步", "后台通信", "隧道自身":
		return true
	}
	return false
}
func proxyNoRule(flow string) bool {
	return flow == "局域网转发" || systemFlow(flow)
}
func proxyKnown(value string) bool { return value != "" && value != "未确认" }
func proxyMeasured(r proxyObservation) bool {
	return proxyKnown(r.Exit) && r.Exit != proxyNoExit && !r.ExitExpected && !strings.HasSuffix(r.Exit, "（配置绑定）")
}
func normalizeProxyObservationStatuses(row *proxyObservation) {
	if row == nil {
		return
	}
	switch {
	case row.Domain != "" && row.DomainBasis == "DNS 推断":
		row.DomainStatus = "dns_inferred"
	case row.Domain != "":
		row.DomainStatus = "core"
	case strings.Contains(row.DomainNote, "关闭"):
		row.DomainStatus = "disabled"
	case strings.Contains(row.DomainNote, "歧义") || strings.Contains(row.DomainNote, "多域名"):
		row.DomainStatus = "ambiguous"
	default:
		row.DomainStatus = "unidentified"
	}

	if proxyNoRule(row.FlowClass) || row.Rule == "不适用" {
		row.RuleStatus = "not_applicable"
		row.RuleNote = "该流量无需业务分流规则"
	} else if strings.HasPrefix(row.Rule, "核心规则 ") || strings.HasPrefix(row.Rule, "WARP 规则 ") {
		row.RuleStatus = "missing"
		row.RuleNote = "仅取得事件时的规则标识，缺少同版本规则快照。"
	} else if row.RuleSnapshot != nil || (row.RuleID != "" && row.RuleID != "unknown" && row.Rule != "" && row.Rule != "未采集" && row.Rule != "规则未获取") {
		row.RuleStatus = "confirmed"
		row.RuleNote = "已取得事件时规则标识或不可变规则快照"
	} else {
		row.RuleStatus = "missing"
		if (row.Outbound == "WARP" || row.OutboundTag == "out-warp") && !proxyMeasured(*row) {
			row.RuleNote = "核心选择 WARP，缺少事件时规则和实际出口证据"
		} else if row.Outbound == "WARP" || row.OutboundTag == "out-warp" {
			switch {
			case strings.Contains(row.Basis, "foxray_warp_host 表尚未启用"):
				row.RuleNote = "已确认实际走 WARP，但 foxray_warp_host 尚未提供逐连接规则记录"
			case strings.Contains(row.Basis, "未在内核规则集合中匹配"):
				row.RuleNote = "已确认实际走 WARP，但未在内核规则集合中匹配到逐连接规则记录"
			case strings.Contains(row.Basis, "未取得对应版本的规则快照"):
				row.RuleNote = "已确认实际走 WARP，但缺少事件对应版本的规则快照"
			default:
				row.RuleNote = "已确认实际走 WARP，但没有取得事件时规则证据"
			}
		} else {
			row.RuleNote = "已发现连接，但没有取得事件时规则证据"
		}
	}

	switch {
	case systemFlow(row.FlowClass):
		row.AssociationStatus, row.AssociationNote = "not_applicable", "无需关联业务出口"
	case row.Rule == "多个候选，未确认" || strings.Contains(row.Basis, "无法唯一关联"):
		row.AssociationStatus, row.AssociationNote = "unconfirmed", "存在多个候选连接，无法唯一关联"
	case !proxyKnown(row.Entry):
		row.AssociationStatus, row.AssociationNote = "unconfirmed", "接管入口未确认"
	case row.Result != "blocked" && !proxyMeasured(*row):
		row.AssociationStatus, row.AssociationNote = "unconfirmed", "已知入口，尚未取得实际传输出口证据"
	default:
		row.AssociationStatus, row.AssociationNote = "confirmed", "已观测入口和实际出口，或已确认阻断"
	}
	row.Decision, row.DecisionTone = proxyDecision(*row)
}

func proxyQuality(rows []proxyObservation) observationQuality {
	var q observationQuality
	for _, row := range rows {
		q.Total++
		if row.RuleStatus == "" {
			normalizeProxyObservationStatuses(&row)
		}
		if !systemFlow(row.FlowClass) {
			q.Business++
			if proxyKnown(row.Entry) {
				q.EntryConfirmed++
			}
			if row.Result != "blocked" {
				q.ExitEligible++
				if proxyMeasured(row) {
					q.ExitConfirmed++
				}
			}
		}
		eligible := !proxyNoRule(row.FlowClass)
		if eligible {
			q.Eligible++
			switch row.DomainStatus {
			case "core":
				q.DomainCore++
			case "dns_inferred":
				q.DomainDNS++
			case "disabled":
				q.DomainDisabled++
			case "ambiguous":
				q.DomainAmbiguous++
			default:
				q.DomainUnidentified++
			}
			switch row.RuleStatus {
			case "confirmed":
				q.RuleConfirmed++
			case "not_applicable":
				q.RuleNotApplicable++
			default:
				q.RuleMissing++
			}
			switch row.AssociationStatus {
			case "confirmed":
				q.AssociationConfirmed++
			case "not_applicable":
				q.AssociationNotApplicable++
			default:
				q.AssociationUnconfirmed++
			}
		}
		if row.Result == "blocked" || row.Result == "error" {
			q.Failure++
		} else {
			q.Success++
		}
	}
	return q
}

func normalizeDNSObservationStatuses(row *dnsQueryObservation) {
	if row == nil {
		return
	}
	if row.RuleSnapshot != nil || (row.RuleID != "" && row.RuleID != "unknown" && row.Rule != "" && row.Rule != "未确认") {
		row.RuleStatus = "confirmed"
		row.RuleNote = "已取得事件时 DNS 规则标识或不可变规则快照"
	} else {
		row.RuleStatus = "missing"
		row.RuleNote = "解析已完成，但没有取得事件时 DNS 规则证据"
	}
}

func dnsQuality(rows []*dnsQueryObservation) observationQuality {
	var q observationQuality
	for _, row := range rows {
		if row == nil {
			continue
		}
		if row.Diagnostic {
			q.Diagnostics++
			continue
		}
		q.Total++
		q.Business++
		q.Eligible++
		normalizeDNSObservationStatuses(row)
		if row.RuleStatus == "confirmed" {
			q.RuleConfirmed++
		} else {
			q.RuleMissing++
		}
		if row.Failover {
			q.Failover++
		}
		if row.Fallback {
			q.Fallback++
		}
		if row.Result == "NOERROR" || row.Result == "NXDOMAIN" {
			q.Success++
		} else {
			q.Failure++
		}
	}
	return q
}

// DNS quality is independent of pagination and row filters. Keep one bounded
// snapshot per lane revision so changing pages or a quick filter does not
// rescan the full retained window.
func (s *dnsObservationStore) qualitySnapshot(rows []*dnsQueryObservation, evicted, dropped uint64) M {
	s.mu.Lock()
	if s.qualityReady && s.qualityRevision == s.revision {
		out := clone(s.quality)
		s.mu.Unlock()
		return out
	}
	if rows == nil {
		rows = s.copyLocked(time.Now())
	}
	revision := s.revision
	s.mu.Unlock()
	value := dnsQuality(rows).view(evicted, dropped)
	s.mu.Lock()
	if revision == s.revision {
		s.quality, s.qualityRevision, s.qualityReady = clone(value), revision, true
	}
	s.mu.Unlock()
	return value
}
