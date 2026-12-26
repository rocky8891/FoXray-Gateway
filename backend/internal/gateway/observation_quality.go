package gateway

import (
	"net"
	"strings"
	"time"
)

// observationQuality is deliberately derived from retained observations. It is
// a diagnostic view only and never participates in routing or DNS decisions.
type observationQuality struct {
	Total                    int
	Eligible                 int
	DomainCore               int
	DomainDNS                int
	DomainUnidentified       int
	DomainDisabled           int
	DomainAmbiguous          int
	RuleConfirmed            int
	RuleMissing              int
	RuleNotApplicable        int
	AssociationConfirmed     int
	AssociationUnconfirmed   int
	AssociationNotApplicable int
	Success                  int
	Failure                  int
	Diagnostics              int
	Failover                 int
	Fallback                 int
}

func percent(part, total int) float64 {
	if total <= 0 {
		return 0
	}
	return float64(part) * 100 / float64(total)
}

func (q observationQuality) view(evicted, dropped uint64) M {
	return M{
		"total":                      q.Total,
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
		return "默认直连"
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

	if row.FlowClass == "访问本机" || row.FlowClass == "系统检测" || row.FlowClass == "隧道自身" || row.Rule == "不适用" {
		row.RuleStatus = "not_applicable"
		row.RuleNote = "该流量无需业务分流规则"
	} else if row.RuleSnapshot != nil || (row.RuleID != "" && row.RuleID != "unknown" && row.Rule != "" && row.Rule != "未采集" && row.Rule != "规则未获取") {
		row.RuleStatus = "confirmed"
		row.RuleNote = "已取得事件时规则标识或不可变规则快照"
	} else {
		row.RuleStatus = "missing"
		row.RuleNote = "已发现连接，但没有取得事件时规则证据"
	}

	if row.FlowClass == "访问本机" || row.FlowClass == "系统检测" || row.FlowClass == "隧道自身" {
		row.AssociationStatus = "not_applicable"
		row.AssociationNote = "该流量不需要关联业务出口"
	} else if row.Rule == "多个候选，未确认" || strings.Contains(row.Basis, "无法唯一关联") || (row.Entry == "未确认" && row.Outbound == "WARP") {
		row.AssociationStatus = "unconfirmed"
		row.AssociationNote = "存在多个候选或缺少唯一套接字证据"
	} else if row.evidence >= proofSocket || row.RuleSnapshot != nil || row.Entry != "未确认" {
		row.AssociationStatus = "confirmed"
		row.AssociationNote = "已有套接字、核心回调或原始方向证据"
	} else {
		row.AssociationStatus = "unconfirmed"
		row.AssociationNote = "尚未取得足够的连接归属证据"
	}
}

func proxyQuality(rows []proxyObservation) observationQuality {
	var q observationQuality
	for _, row := range rows {
		q.Total++
		normalizeProxyObservationStatuses(&row)
		eligible := row.FlowClass != "访问本机" && row.FlowClass != "系统检测" && row.FlowClass != "隧道自身"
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

// Quality is independent of pagination and row filters. Keep one bounded
// snapshot per lane revision so changing pages or a quick filter does not
// rescan the full retained window.
func (s *proxyObservationStore) qualitySnapshot(rows []proxyObservation, evicted, dropped uint64) M {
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
	value := proxyQuality(rows).view(evicted, dropped)
	s.mu.Lock()
	if revision == s.revision {
		s.quality, s.qualityRevision, s.qualityReady = clone(value), revision, true
	}
	s.mu.Unlock()
	return value
}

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
