package gateway

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const maxObservationPageSize = 500
const maxObservationResponseBytes = 200 * 1024

func observationBudget(items any, pageCount int, nodes []*dnsTopologyNode, edges []*dnsTopologyEdge, total int) M {
	payload := M{"items": items, "nodes": nodes, "edges": edges, "total": total}
	raw, _ := json.Marshal(payload)
	return M{
		"max_page_items":           maxObservationPageSize,
		"max_nodes":                200,
		"max_edges":                500,
		"max_total_points":         1200,
		"max_response_bytes":       maxObservationResponseBytes,
		"page_points":              pageCount + len(nodes) + len(edges),
		"total_points":             total + len(nodes) + len(edges),
		"estimated_response_bytes": len(raw),
		"within_response_budget":   len(raw) <= maxObservationResponseBytes,
		"within_point_budget":      total+len(nodes)+len(edges) <= 1200,
	}
}

var proxyObservationFields = strings.Fields("time source destination domain protocol flow_class entry rule outbound exit result domain_basis domain_status rule_status association_status")
var dnsObservationFields = strings.Fields("time source domain type answers entry rule upstream final_action expected_exit result duration_ms failover fallback")

// Shared list semantics: validate before reading, filter the entire window, sort, then paginate.
func validateObservationQuery(q url.Values, fields []string) error {
	allowed := map[string]bool{}
	for _, field := range fields {
		allowed[field] = true
	}
	for key, values := range q {
		field := ""
		switch {
		case key == "sort":
			if len(values) != 1 || !allowed[q.Get(key)] {
				return fmt.Errorf("观测排序字段无效")
			}
		case key == "direction":
			if len(values) != 1 || (q.Get(key) != "asc" && q.Get(key) != "desc") {
				return fmt.Errorf("观测排序方向无效")
			}
		case strings.HasPrefix(key, "f_"):
			field = strings.TrimPrefix(key, "f_")
		case strings.HasPrefix(key, "min_"), strings.HasPrefix(key, "max_"):
			field = key[4:]
			if field != "time" && field != "duration_ms" {
				return fmt.Errorf("观测范围字段无效")
			}
			n, err := strconv.ParseFloat(q.Get(key), 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
				return fmt.Errorf("观测范围值无效")
			}
		}
		if key == "scope" && (len(values) != 1 || !slices.Contains([]string{"business", "system", "all"}, values[0])) {
			return fmt.Errorf("流量范围无效")
		}
		if key == "domain_state" {
			if len(values) != 1 || !slices.Contains([]string{"identified", "dns", "unidentified", "rule_missing", "association_unconfirmed", "default_direct", "blocked", "local", "service", "system", "tunnel", "lan"}, values[0]) {
				return fmt.Errorf("域名状态筛选值无效")
			}
		}
		if field != "" && (!allowed[field] || len(values) != 1) {
			return fmt.Errorf("观测筛选字段无效")
		}
	}
	for _, field := range []string{"time", "duration_ms"} {
		if q.Has("min_"+field) && q.Has("max_"+field) {
			lo, _ := strconv.ParseFloat(q.Get("min_"+field), 64)
			hi, _ := strconv.ParseFloat(q.Get("max_"+field), 64)
			if lo > hi {
				return fmt.Errorf("观测范围起点不能大于终点")
			}
		}
	}
	return nil
}
func observationMatch(q url.Values, row M) bool {
	if state := q.Get("domain_state"); state != "" && row["domain_state"] != state {
		return false
	}
	for key, values := range q {
		if len(values) == 0 {
			continue
		}
		text := strings.ToLower(strings.TrimSpace(values[0]))
		if strings.HasPrefix(key, "f_") && text != "" {
			field := key[2:]
			value := strings.ToLower(fmt.Sprint(row[field]))
			if field == "destination" {
				value += " " + strings.ToLower(str(row["domain"]))
			}
			switch field {
			case "result", "protocol", "flow_class", "type", "final_action", "failover", "fallback":
				if value != text {
					return false
				}
			default:
				if !strings.Contains(value, text) {
					return false
				}
			}
		}
		if strings.HasPrefix(key, "min_") || strings.HasPrefix(key, "max_") {
			n, _ := strconv.ParseFloat(text, 64)
			value := num(row[key[4:]])
			if strings.HasPrefix(key, "min_") && value < n || strings.HasPrefix(key, "max_") && value > n {
				return false
			}
		}
	}
	return true
}
func hasObservationFilters(q url.Values) bool {
	return q.Get("domain_state") != "" || hasObservationColumnFilters(q)
}
func hasObservationColumnFilters(q url.Values) bool {
	for k := range q {
		if strings.HasPrefix(k, "f_") || strings.HasPrefix(k, "min_") || strings.HasPrefix(k, "max_") {
			return true
		}
	}
	return false
}

type observationSortKey struct {
	id, text string
	number   float64
	index    int
}

func limitTopology(nodes []*dnsTopologyNode, edges []*dnsTopologyEdge) ([]*dnsTopologyNode, []*dnsTopologyEdge, bool, bool) {
	const maxNodes, maxEdges = 200, 500
	nodesLimited, edgesLimited := len(nodes) > maxNodes, len(edges) > maxEdges
	if nodesLimited {
		nodes = nodes[:maxNodes]
	}
	if edgesLimited {
		edges = edges[:maxEdges]
	}
	if nodesLimited {
		allowed := make(map[string]bool, len(nodes))
		for _, n := range nodes {
			allowed[n.ID] = true
		}
		kept := edges[:0]
		for _, edge := range edges {
			if allowed[edge.From] && allowed[edge.To] {
				kept = append(kept, edge)
			}
		}
		edges = kept
	}
	return nodes, edges, nodesLimited, edgesLimited
}

// Compute the selected key once per matched event. In particular, avoid
// formatting every field or parsing answers inside the O(n log n) comparator.
func sortObservationRows[T *dnsQueryObservation | proxyObservation](q url.Values, rows []T) {
	key := q.Get("sort")
	asc := q.Get("direction") == "asc"
	order := make([]observationSortKey, len(rows))
	for i := range rows {
		v := &order[i]
		v.index = i
		switch row := any(rows[i]).(type) {
		case *dnsQueryObservation:
			v.id = row.ID
			switch key {
			case "", "time":
				v.number = row.Time
			case "duration_ms":
				v.number = row.DurationMS
			case "source":
				v.text = row.Source
			case "domain":
				v.text = row.Domain
			case "type":
				v.text = row.Type
			case "answers":
				v.text = dnsObservationAnswerText(row.Answers)
			case "entry":
				v.text = row.Entry
			case "rule":
				v.text = row.Rule
			case "upstream":
				v.text = row.Upstream
			case "final_action":
				v.text = row.FinalAction
			case "expected_exit":
				v.text = row.ExpectedExit
			case "result":
				v.text = row.Result
			case "failover":
				v.text = strconv.FormatBool(row.Failover)
			case "fallback":
				v.text = strconv.FormatBool(row.Fallback)
			}
		case proxyObservation:
			v.id = row.ID
			switch key {
			case "", "time":
				v.number = row.Time
			case "source":
				v.text = row.Source
			case "destination":
				v.text = row.Destination
			case "domain":
				v.text = row.Domain
			case "protocol":
				v.text = row.Protocol
			case "flow_class":
				v.text = row.FlowClass
			case "entry":
				v.text = row.Entry
			case "rule":
				v.text = firstNonempty(row.Decision, row.Rule)
			case "outbound":
				v.text = row.Outbound
			case "exit":
				v.text = row.Exit
			case "result":
				v.text = row.Result
			}
		}
		v.text = strings.ToLower(v.text)
	}
	slices.SortFunc(order, func(a, b observationSortKey) int {
		comparison := cmp.Or(cmp.Compare(a.number, b.number), strings.Compare(a.text, b.text))
		if comparison == 0 {
			return strings.Compare(a.id, b.id)
		}
		if asc {
			return comparison
		}
		return -comparison
	})
	// Permute in-place by cycles, avoiding a second full proxy row buffer.
	for i := range rows {
		if order[i].index == i {
			continue
		}
		saved := rows[i]
		j := i
		for order[j].index != i {
			from := order[j].index
			rows[j] = rows[from]
			order[j].index = j
			j = from
		}
		rows[j] = saved
		order[j].index = j
	}
}
func proxyObservationValues(r proxyObservation) M {
	if r.Decision == "" {
		normalizeProxyObservationStatuses(&r)
	}
	return M{"id": r.ID, "time": r.Time, "source": r.Source, "destination": r.Destination, "domain": r.Domain, "domain_basis": r.DomainBasis, "domain_state": proxyDomainState(r), "domain_status": r.DomainStatus, "rule_status": r.RuleStatus, "association_status": r.AssociationStatus, "protocol": r.Protocol, "flow_class": r.FlowClass, "entry": r.Entry, "rule": r.Decision, "outbound": r.Outbound, "exit": proxyExit(r), "result": r.Result}
}

func proxyDomainState(r proxyObservation) string {
	switch {
	case r.FlowClass == systemService:
		return "service"
	case r.FlowClass == "访问本机":
		return "local"
	case r.FlowClass == "局域网转发":
		return "lan"
	case r.FlowClass == "延迟检测" || r.FlowClass == "速度检测" || r.FlowClass == "域名解析" || r.FlowClass == "系统检测":
		return "system"
	case systemFlow(r.FlowClass):
		return "tunnel"
	case r.Result == "blocked" || r.Outbound == "阻断":
		return "blocked"
	case r.Rule == "多个候选，未确认" || strings.Contains(r.Basis, "无法唯一关联"):
		return "association_unconfirmed"
	case r.RuleStatus == "missing" || r.Rule == "未采集" || r.Rule == "规则未获取" || strings.Contains(r.Basis, "未取得对应版本的规则快照"):
		return "rule_missing"
	case r.Outbound == "直连" && (strings.HasPrefix(strings.ToLower(r.Rule), "default") || r.Rule == "默认直连"):
		return "default_direct"
	case r.Domain == "":
		return "unidentified"
	case r.DomainBasis == "DNS 推断":
		return "dns"

	default:
		return "identified"
	}
}
func dnsObservationValues(r *dnsQueryObservation) M {
	return M{"id": r.ID, "time": r.Time, "source": r.Source, "domain": r.Domain, "domain_state": dnsDomainState(r), "type": r.Type, "answers": dnsObservationAnswerText(r.Answers), "entry": r.Entry, "rule": r.Rule, "upstream": r.Upstream, "final_action": r.FinalAction, "expected_exit": r.ExpectedExit, "result": r.Result, "duration_ms": r.DurationMS, "failover": r.Failover, "fallback": r.Fallback}
}

func dnsDomainState(r *dnsQueryObservation) string {
	if r == nil {
		return "unidentified"
	}
	if r.Result == "BLOCKED" || r.FinalAction == "block" {
		return "blocked"
	}
	if r.RuleStatus == "missing" || r.Rule == "未采集" || r.Rule == "规则未获取" {
		return "rule_missing"
	}
	if r.FinalAction == "direct" && (strings.Contains(strings.ToLower(r.Rule), "default") || r.Rule == "默认直连") {
		return "default_direct"
	}
	return "identified"
}
