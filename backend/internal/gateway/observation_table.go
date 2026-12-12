package gateway

import (
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
)

var proxyObservationFields = strings.Fields("time source destination domain protocol entry rule outbound exit result")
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
			case "result", "protocol", "type", "final_action", "failover", "fallback":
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
func observationLess(q url.Values, a, b M) bool {
	key := q.Get("sort")
	if key == "" {
		key = "time"
	}
	direction := q.Get("direction")
	if direction == "" {
		direction = "desc"
	}
	compared := 0
	if key == "time" || key == "duration_ms" {
		if num(a[key]) < num(b[key]) {
			compared = -1
		}
		if num(a[key]) > num(b[key]) {
			compared = 1
		}
	} else {
		compared = strings.Compare(strings.ToLower(fmt.Sprint(a[key])), strings.ToLower(fmt.Sprint(b[key])))
	}
	if compared == 0 {
		return str(a["id"]) < str(b["id"])
	}
	if direction == "desc" {
		return compared > 0
	}
	return compared < 0
}
func proxyObservationValues(r proxyObservation) M {
	return M{"id": r.ID, "time": r.Time, "source": r.Source, "destination": r.Destination, "domain": r.Domain, "protocol": r.Protocol, "entry": r.Entry, "rule": r.Rule, "outbound": r.Outbound, "exit": r.Exit, "result": r.Result}
}
func dnsObservationValues(r *dnsQueryObservation) M {
	return M{"id": r.ID, "time": r.Time, "source": r.Source, "domain": r.Domain, "type": r.Type, "answers": dnsObservationAnswerText(r.Answers), "entry": r.Entry, "rule": r.Rule, "upstream": r.Upstream, "final_action": r.FinalAction, "expected_exit": r.ExpectedExit, "result": r.Result, "duration_ms": r.DurationMS, "failover": r.Failover, "fallback": r.Fallback}
}
