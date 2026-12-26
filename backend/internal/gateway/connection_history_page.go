package gateway

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type connectionHistoryCursor struct {
	Last float64 `json:"last"`
	ID   string  `json:"id"`
}

func (m *ConnectionMonitor) historyLiveRows(module string) map[string]M {
	m.mu.RLock()
	defer m.mu.RUnlock()
	summary := obj(m.summaries[module])
	result := map[string]M{}
	if !yes(summary["available"]) || now()-num(summary["time"]) > max(15., num(summary["stale_after"])) {
		return result
	}
	for _, row := range m.rows {
		if str(row["module"]) == module {
			result[str(row["id"])] = row
		}
	}
	return result
}

func historyConnectionStatus(saved, live M, first, last float64) (string, string) {
	raw := str(saved["state"])
	if strings.EqualFold(str(saved["protocol"]), "tcp") {
		switch raw {
		case "CLOSE", "CLOSED", "TIME_WAIT":
			return "Closed", "已观测到 TCP 终止状态：" + raw
		}
	}
	if live != nil && first > 0 && num(live["first_seen"]) == first && num(live["last_packet"]) >= last {
		state := str(live["state"])
		if state == "ESTABLISHED" {
			return "ESTABLISHED", "当前采集确认已建立连接"
		}
		return "Active", "当前采集仍观测到活动流量" + " · " + state
	}
	return "未知", "当前未观测到该连接，也未确认其已关闭"
}

func (m *ConnectionMonitor) historySummaries() M {
	m.mu.RLock()
	defer m.mu.RUnlock()
	summaries := m.currentSummaries()
	summaries["performance"] = M{"collection": m.collectTime.snapshot(), "write_wait": m.writeWait.snapshot(), "cleanup": m.app.historyCleanupTime.snapshot(), "write_failures": m.historyWriteFailures.Load(), "rows": m.collectRows.Load(), "dropped_groups": m.droppedGroups.Load()}
	return summaries
}

func (m *ConnectionMonitor) historicalConnectionPage(ctx context.Context, q url.Values, start, end float64) M {
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit < 1 || limit > 100 {
		return M{"items": []M{}, "complete": false, "error": "分页大小必须为 1～100"}
	}
	business := q.Get("scope") == "business"
	live := m.historyLiveRows(q.Get("module"))
	source := "business_flows"
	prefix := "WITH "
	var sourceArgs []any
	if business {
		encoded, err := json.Marshal(live)
		if err != nil {
			return M{"items": []M{}, "complete": false, "error": "无法读取实时连接快照"}
		}
		prefix += `live_flows AS MATERIALIZED (
			SELECT key AS id, ? AS module, json_extract(value,'$.first_seen') AS first,
			json_extract(value,'$.last_packet') AS last, value AS payload FROM json_each(?)
		), combined AS (
			SELECT id,module,first,last,payload FROM business_flows AS saved
			WHERE module=? AND last>=? AND first<=? AND NOT EXISTS (
				SELECT 1 FROM live_flows AS live WHERE live.id=saved.id AND live.first=saved.first AND live.last>=saved.last
			)
			UNION ALL SELECT id,module,first,last,payload FROM live_flows AS live
			WHERE NOT EXISTS (SELECT 1 FROM business_flows AS saved WHERE saved.id=live.id
				AND saved.module=live.module AND saved.first=live.first AND saved.last>live.last AND json_valid(saved.payload))
		), `
		source = "combined"
		sourceArgs = []any{q.Get("module"), string(encoded), q.Get("module"), start, end}
	}
	where := "module=? AND last>=? AND first<=? AND json_valid(payload)"
	rangeArgs := append(append([]any(nil), sourceArgs...), q.Get("module"), start, end)
	args := append([]any(nil), rangeArgs...)
	if q.Get("exclude_probes") == "1" {
		where += " AND COALESCE(json_extract(payload,'$.system_probe'),0)=0"
	}
	for _, key := range []string{"protocol", "interface", "node"} {
		field := key
		if key == "node" {
			field = "node_id"
		}
		if value := q.Get(key); value != "" && value != "all" {
			where += " AND json_extract(payload,'$." + field + "')=?"
			args = append(args, value)
		}
	}
	if query := strings.ToLower(strings.TrimSpace(q.Get("query"))); query != "" {
		const keywordMatch = "instr(lower(COALESCE(json_extract(payload,'$.source'),'') || ' ' || COALESCE(json_extract(payload,'$.destination'),'') || ' ' || COALESCE(json_extract(payload,'$.node_name'),'') || ' ' || COALESCE(json_extract(payload,'$.node_id'),'') || ' ' || COALESCE(json_extract(payload,'$.interface'),'') || ' ' || COALESCE(json_extract(payload,'$.domain'),'') || ' ' || COALESCE(json_extract(payload,'$.application'),'') || ' ' || COALESCE(json_extract(payload,'$.application_protocol'),'') || ' ' || COALESCE(json_extract(payload,'$.protocol'),'')), ?) > 0"
		match := keywordMatch
		if q.Get("module") == "xray" && query == "youtube" {
			const domain = "lower(rtrim(json_extract(payload,'$.domain'),'.'))"
			match = "(" + match + " OR " + domain + " LIKE '%.googlevideo.com' OR " + domain + "='googlevideo.com')"
		}
		where += " AND " + match
		args = append(args, query)
	}
	const closed = "lower(json_extract(flows.payload,'$.protocol'))='tcp' AND json_extract(flows.payload,'$.state') IN ('CLOSE','CLOSED','TIME_WAIT')"
	cte := prefix + "ranged AS (SELECT * FROM " + source + " WHERE " + where + "), matched AS (SELECT * FROM ranged"
	if business || (q.Get("status") != "" && q.Get("status") != "all") || q.Get("sort") == "state" || q.Get("f_state") != "" {
		join, first, last, state := "", "live.first", "live.last", "json_extract(live.payload,'$.state')"
		if business {
			join = " LEFT JOIN live_flows AS live USING(id)"
		} else {
			encodedLive, _ := json.Marshal(live)
			prefix += "live AS MATERIALIZED (SELECT key AS id, value AS payload FROM json_each(?)), "
			join, first, last = " LEFT JOIN live USING(id)", "json_extract(live.payload,'$.first_seen')", "json_extract(live.payload,'$.last_packet')"
			args = append([]any{string(encodedLive)}, args...)
		}
		cte = prefix + "ranged AS (SELECT flows.*, CASE WHEN " + closed + " THEN 'Closed' " +
			"WHEN flows.first>0 AND " + first + "=flows.first AND " + last + ">=flows.last THEN CASE WHEN " + state + "='ESTABLISHED' THEN 'ESTABLISHED' ELSE 'Active' END " +
			"ELSE '未知' END AS display_state FROM (SELECT * FROM " + source + " WHERE " + where + ") AS flows" + join + "), matched AS (SELECT * FROM ranged"
	}

	predicates, filterArgs, order, valid := historyTableClauses(q)
	if !valid {
		return M{"items": []M{}, "complete": false, "error": "历史连接筛选或排序参数无效"}
	}
	if len(predicates) > 0 {
		cte += " WHERE " + strings.Join(predicates, " AND ")
	}
	cte += ") "
	args = append(args, filterArgs...)
	countArgs := append([]any(nil), args...)
	where = "1=1"
	var page int64
	if q.Has("page") {
		page, err = strconv.ParseInt(q.Get("page"), 10, 32)
		if err != nil || page < 1 || q.Get("cursor") != "" {
			return M{"items": []M{}, "complete": false, "error": "分页参数无效"}
		}
	}
	if encoded := q.Get("cursor"); encoded != "" {
		if business || q.Get("sort") != "" {
			return M{"items": []M{}, "complete": false, "error": "自定义排序请使用页码"}
		}
		raw, err := base64.RawURLEncoding.DecodeString(encoded)
		var cursor connectionHistoryCursor
		if err != nil || len(raw) > 1024 || json.Unmarshal(raw, &cursor) != nil || cursor.ID == "" || cursor.Last <= 0 {
			return M{"items": []M{}, "complete": false, "error": "分页游标无效"}
		}
		where += " AND (last,id)<(?,?)"
		args = append(args, cursor.Last, cursor.ID)
	}
	ctx, cancel := context.WithTimeout(ctx, historyQueryTimeout)
	defer cancel()
	if business && order == "" {
		order = "CASE display_state WHEN 'ESTABLISHED' THEN 0 WHEN 'Active' THEN 0 WHEN 'Closed' THEN 2 ELSE 1 END, "
	}
	query := cte + "SELECT id,first,last,payload FROM matched WHERE " + where + " ORDER BY " + order + "last DESC,id DESC,first DESC LIMIT ?"
	args = append(args, limit+1)
	if page > 0 {
		query += " OFFSET ?"
		args = append(args, (page-1)*int64(limit))
	}
	ttl := 2 * time.Second
	if end < now()-120 {
		ttl = 30 * time.Second
	}
	revision := m.detailRevision.Load()
	key := func(values ...any) string {
		data, _ := json.Marshal(append(values, revision))
		return fingerprint(string(data))
	}
	// Query callbacks never retain a caller's transaction. Each releases the
	// sole required read connection before the next independent cache lookup.
	result := M{"start": start, "end": end, "summaries": m.historySummaries(), "items": []M{}, "complete": false}
	pageKey := key(query, args)
	if !business {
		pageKey = key(pageKey, live)
	}
	pageData := m.pageCache.read(ctx, pageKey, ttl, func(ctx context.Context) M {
		rows, err := m.app.historyReader().QueryContext(ctx, query, args...)
		items := []M{}
		next := ""
		if err == nil {
			defer rows.Close()
			var last connectionHistoryCursor
			for rows.Next() {
				var cursor connectionHistoryCursor
				var raw string
				var first float64
				if err = rows.Scan(&cursor.ID, &first, &cursor.Last, &raw); err != nil {
					break
				}
				if len(items) == limit {
					if !business {
						encoded, _ := json.Marshal(last)
						next = base64.RawURLEncoding.EncodeToString(encoded)
					}
					break
				}
				var row M
				if err = json.Unmarshal([]byte(raw), &row); err != nil {
					break
				}
				state, note := historyConnectionStatus(row, live[cursor.ID], first, cursor.Last)
				summary := M{"id": cursor.ID, "state": state, "state_note": note}
				for _, key := range []string{"source", "destination", "protocol", "application_protocol", "destination_port", "domain", "domain_basis", "domain_note", "interface", "kind", "upload", "download", "upload_bps", "download_bps", "observed_seconds", "node_id", "node_name", "routing_classification", "routing_note", "route_reason", "system_probe"} {
					summary[key] = row[key]
				}
				if snapshot := live[cursor.ID]; business && num(snapshot["first_seen"]) == first && num(snapshot["last_packet"]) == cursor.Last {
					summary = publicBusinessRow(snapshot)
					summary["id"], summary["state"], summary["state_note"], summary["live_snapshot"] = cursor.ID, state, note, true
				}
				summary["first_seen"], summary["last_packet"] = first, cursor.Last
				items = append(items, publicBusinessRow(summary))
				last = cursor
			}
			if err == nil {
				err = rows.Err()
			}
			_ = rows.Close()
		}

		return M{"items": items, "next_cursor": next, "complete": err == nil}
	})
	if !yes(pageData["complete"]) {
		result["error"] = "连接历史查询超时或不可用，请缩小查询时间范围"
		return result
	}
	result["items"], result["next_cursor"] = pageData["items"], pageData["next_cursor"]
	metadata := m.summaryCache.read(ctx, key(cte, countArgs), ttl, func(ctx context.Context) M {
		var count int
		var up, down sql.NullFloat64
		err := m.app.historyReader().QueryRowContext(ctx, cte+`SELECT COUNT(*),SUM(CASE WHEN json_type(payload,'$.upload') IN ('integer','real') THEN json_extract(payload,'$.upload') END),SUM(CASE WHEN json_type(payload,'$.download') IN ('integer','real') THEN json_extract(payload,'$.download') END) FROM matched`, countArgs...).Scan(&count, &up, &down)
		totals := M{"upload": nil, "download": nil}
		if up.Valid {
			totals["upload"] = up.Float64
		}
		if down.Valid {
			totals["download"] = down.Float64
		}
		if count == 0 {
			totals = M{"upload": 0, "download": 0}
		}
		return M{"total": count, "totals": totals, "complete": err == nil}
	})
	if !yes(metadata["complete"]) {
		result["error"] = "历史连接汇总中断或不可用，请缩小查询时间范围"
		return result
	}
	count := metadata["total"].(int)
	result["total"], result["totals"], result["total_pages"] = count, metadata["totals"], (count+limit-1)/limit
	options := m.optionsCache.read(ctx, key(source, rangeArgs), ttl, func(ctx context.Context) M {
		var interfaces, nodes string
		optionsPrefix := "WITH "
		if business {
			optionsPrefix = prefix
		}
		err := m.app.historyReader().QueryRowContext(ctx, optionsPrefix+`options AS (
 SELECT json_extract(payload,'$.interface') AS iface, json_extract(payload,'$.node_id') AS node, json_extract(payload,'$.node_name') AS name
 FROM `+source+` WHERE module=? AND last>=? AND first<=? AND json_valid(payload)
 ) SELECT (SELECT json_group_array(iface) FROM (SELECT DISTINCT iface FROM options WHERE iface<>'' ORDER BY iface)),
 (SELECT json_group_object(node,name) FROM (SELECT node, COALESCE(MAX(NULLIF(name,'')),node) AS name FROM options WHERE node<>'' GROUP BY node))`, rangeArgs...).Scan(&interfaces, &nodes)
		var ifaceList []string
		var nodeNames map[string]string
		if err != nil || json.Unmarshal([]byte(interfaces), &ifaceList) != nil || json.Unmarshal([]byte(nodes), &nodeNames) != nil {
			return M{"complete": false}
		}
		return M{"complete": true, "filter_options": M{"interfaces": ifaceList, "nodes": nodeNames}}
	})
	if !yes(options["complete"]) {
		result["error"] = "无法读取历史连接筛选项，请缩小查询时间范围"
		return result
	}
	result["filter_options"], result["complete"] = options["filter_options"], true
	return result
}

func normalizeHistoryState(state string) string {
	if state == "结束未确认" {
		return "未知"
	}
	return state
}

// SQL expressions are fixed; user inputs only bind values.
func historyTableClauses(q url.Values) ([]string, []any, string, bool) {
	expressions := map[string]string{
		"first_seen": "first", "last_packet": "last", "age": `json_extract(payload,'$.observed_seconds')`,
		"state": "display_state", "routing": `CASE WHEN COALESCE(json_extract(payload,'$.system_probe'),0)=1 THEN '系统检测' WHEN json_extract(payload,'$.routing_classification')='proxy' THEN '代理' ELSE '归属未确认' END`,
		"domain": `COALESCE(NULLIF(json_extract(payload,'$.domain'),''),'未观测')`, "interface": `COALESCE(NULLIF(json_extract(payload,'$.interface'),''),'未识别')`,
	}
	for _, key := range []string{"source", "destination", "protocol", "upload", "download", "upload_bps", "download_bps"} {
		expressions[key] = `json_extract(payload,'$.` + key + `')`
	}
	expressions["application_protocol"] = `COALESCE(NULLIF(json_extract(payload,'$.application_protocol'),''),'未识别')`
	const dest = `json_extract(payload,'$.destination')`
	const portTail = `substr(` + dest + `,length(rtrim(` + dest + `,'0123456789'))+1)`
	expressions["destination_port"] = `COALESCE(json_extract(payload,'$.destination_port'), CASE WHEN json_extract(payload,'$.protocol') IN ('tcp','udp') AND substr(rtrim(` + dest + `,'0123456789'),-1)=':' AND CAST(` + portTail + ` AS INTEGER) BETWEEN 1 AND 65535 THEN CAST(` + portTail + ` AS INTEGER) END)`
	var predicates []string
	var args []any
	if status := q.Get("status"); status != "" && status != "all" {
		predicates = append(predicates, "display_state=?")
		args = append(args, normalizeHistoryState(status))
	}
	keys := make([]string, 0, len(expressions))
	for key := range expressions {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		expr := expressions[key]
		if text := strings.TrimSpace(q.Get("f_" + key)); text != "" {
			if key == "state" || key == "routing" || key == "protocol" || key == "application_protocol" {
				predicates = append(predicates, "lower("+expr+")=?")
			} else {
				predicates = append(predicates, "instr(lower(CAST("+expr+" AS TEXT)),?)>0")
			}
			if key == "state" {
				text = normalizeHistoryState(text)
			}
			args = append(args, strings.ToLower(text))
		}
		switch key {
		case "destination_port", "upload", "download", "age", "first_seen", "last_packet":
			if (key == "upload" || key == "download") && q.Get("rate_"+key) == "1" {
				expr = expressions[key+"_bps"]
			}
			for _, prefix := range []string{"min_", "max_"} {
				op := ">="
				if prefix == "max_" {
					op = "<="
				}
				if raw := q.Get(prefix + key); raw != "" {
					n, err := strconv.ParseFloat(raw, 64)
					if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
						return nil, nil, "", false
					}
					predicates = append(predicates, expr+op+"?")
					args = append(args, n)
				}
			}
		}
	}
	order := ""
	if key := q.Get("sort"); key != "" {
		expr, ok := expressions[key]
		if !ok {
			return nil, nil, "", false
		}
		if (key == "upload" || key == "download") && q.Get("rate_"+key) == "1" {
			expr = expressions[key+"_bps"]
		}
		dir := "ASC"
		if q.Get("direction") == "desc" {
			dir = "DESC"
		}
		order = "(" + expr + ") IS NULL ASC, (" + expr + ") COLLATE NOCASE " + dir + ", "
	}
	return predicates, args, order, true
}

func (m *ConnectionMonitor) historicalConnectionDetail(ctx context.Context, module, id string) M {
	ctx, cancel := context.WithTimeout(ctx, historyQueryTimeout)
	defer cancel()
	var raw string
	var first, last float64
	if id == "" || len(id) > 512 || m.app.historyReader().QueryRowContext(ctx, "SELECT first,last,payload FROM business_flows WHERE id=? AND module=?", id, module).Scan(&first, &last, &raw) != nil {
		return M{"error": "连接详情不可用或已清理", "complete": false}
	}
	var row M
	if json.Unmarshal([]byte(raw), &row) != nil {
		return M{"error": "连接详情不可用", "complete": false}
	}
	row["first_seen"], row["last_packet"] = first, last
	row["state"], row["state_note"] = historyConnectionStatus(row, m.historyLiveRows(module)[id], first, last)
	return M{"item": publicBusinessRow(row), "complete": true}
}
