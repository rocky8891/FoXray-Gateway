package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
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
	if live != nil && first > 0 && num(live["first_seen"]) == first && num(live["last_packet"]) >= last {
		state := str(live["state"])
		if state == "ESTABLISHED" {
			return "ESTABLISHED", "当前采集确认已建立连接"
		}
		return "Active", "当前采集仍观测到活动流量" + " · " + state
	}
	if strings.EqualFold(str(saved["protocol"]), "tcp") {
		switch raw {
		case "CLOSE", "CLOSED", "TIME_WAIT":
			return "Closed", "已观测到 TCP 终止状态：" + raw
		}
	}
	return "结束未确认", "最后观测状态：" + raw + "；没有确认连接结束的证据"
}

func (m *ConnectionMonitor) historySummaries() M {
	m.mu.RLock()
	defer m.mu.RUnlock()
	summaries := m.currentSummaries()
	summaries["performance"] = M{"collection": m.collectTime.snapshot(), "write_wait": m.writeWait.snapshot(), "rows": m.collectRows.Load()}
	return summaries
}

func (m *ConnectionMonitor) historicalConnectionPage(ctx context.Context, q url.Values, start, end float64) M {
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit < 1 || limit > 100 {
		return M{"items": []M{}, "error": "分页大小必须为 1～100"}
	}
	where := "module=? AND last>=? AND first<=?"
	args := []any{q.Get("module"), start, end}
	for key, field := range map[string]string{"protocol": "protocol", "interface": "interface", "node": "node_id"} {
		if value := q.Get(key); value != "" && value != "all" {
			where += " AND json_extract(payload,'$." + field + "')=?"
			args = append(args, value)
		}
	}
	if query := strings.ToLower(strings.TrimSpace(q.Get("query"))); query != "" {
		const keywordMatch = "instr(lower(COALESCE(json_extract(payload,'$.source'),'') || ' ' || COALESCE(json_extract(payload,'$.destination'),'') || ' ' || COALESCE(json_extract(payload,'$.node_name'),'') || ' ' || COALESCE(json_extract(payload,'$.node_id'),'') || ' ' || COALESCE(json_extract(payload,'$.interface'),'') || ' ' || COALESCE(json_extract(payload,'$.domain'),'') || ' ' || COALESCE(json_extract(payload,'$.application'),'')), ?) > 0"
		match := keywordMatch
		if q.Get("module") == "xray" && query == "youtube" {
			const domain = "lower(rtrim(json_extract(payload,'$.domain'),'.'))"
			match = "(" + match + " OR " + domain + " LIKE '%.googlevideo.com' OR " + domain + "='googlevideo.com')"
		}
		where += " AND " + match
		args = append(args, query)
	}
	countWhere := where
	countArgs := append([]any(nil), args...)
	var page int64
	if q.Has("page") {
		page, err = strconv.ParseInt(q.Get("page"), 10, 32)
		if err != nil || page < 1 || q.Get("cursor") != "" {
			return M{"items": []M{}, "error": "分页参数无效"}
		}
	}
	if encoded := q.Get("cursor"); encoded != "" {
		raw, err := base64.RawURLEncoding.DecodeString(encoded)
		var cursor connectionHistoryCursor
		if err != nil || len(raw) > 1024 || json.Unmarshal(raw, &cursor) != nil || cursor.ID == "" || cursor.Last <= 0 {
			return M{"items": []M{}, "error": "分页游标无效"}
		}
		where += " AND (last,id)<(?,?)"
		args = append(args, cursor.Last, cursor.ID)
	}
	ctx, cancel := context.WithTimeout(ctx, historyQueryTimeout)
	defer cancel()
	query := "SELECT id,first,last,payload FROM business_flows WHERE " + where + " ORDER BY last DESC,id DESC LIMIT ?"
	args = append(args, limit+1)
	if page > 0 {
		query += " OFFSET ?"
		args = append(args, (page-1)*int64(limit))
	}
	rows, err := m.app.historyReader().QueryContext(ctx, query, args...)
	live := m.historyLiveRows(q.Get("module"))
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
				encoded, _ := json.Marshal(last)
				next = base64.RawURLEncoding.EncodeToString(encoded)
				break
			}
			var row M
			if json.Unmarshal([]byte(raw), &row) != nil {
				continue
			}
			state, note := historyConnectionStatus(row, live[cursor.ID], first, cursor.Last)
			summary := M{"id": cursor.ID, "state": state, "state_note": note}
			for _, key := range []string{"source", "destination", "protocol", "domain", "domain_basis", "domain_note", "interface", "kind", "upload", "download", "upload_bps", "download_bps", "observed_seconds", "node_id", "node_name", "routing_classification", "routing_note"} {
				summary[key] = row[key]
			}
			summary["first_seen"], summary["last_packet"] = first, cursor.Last
			items = append(items, summary)
			last = cursor
		}
		if err == nil {
			err = rows.Err()
		}
		_ = rows.Close()
	}
	result := M{"items": items, "next_cursor": next, "start": start, "end": end, "summaries": m.historySummaries()}
	if err != nil {
		result["error"] = "连接历史查询超时或不可用，请缩小查询时间范围"
	}
	if err == nil {
		var count int
		if m.app.historyReader().QueryRowContext(ctx, "SELECT COUNT(*) FROM business_flows WHERE "+countWhere, countArgs...).Scan(&count) == nil {
			result["total"] = count
			result["total_pages"] = (count + limit - 1) / limit
		}
	}
	return result
}

func (m *ConnectionMonitor) historicalConnectionDetail(ctx context.Context, module, id string) M {
	ctx, cancel := context.WithTimeout(ctx, historyQueryTimeout)
	defer cancel()
	var raw string
	var first, last float64
	if id == "" || len(id) > 512 || m.app.historyReader().QueryRowContext(ctx, "SELECT first,last,payload FROM business_flows WHERE id=? AND module=?", id, module).Scan(&first, &last, &raw) != nil {
		return M{"error": "连接详情不可用或已清理"}
	}
	var row M
	if json.Unmarshal([]byte(raw), &row) != nil {
		return M{"error": "连接详情不可用"}
	}
	row["first_seen"], row["last_packet"] = first, last
	row["state"], row["state_note"] = historyConnectionStatus(row, m.historyLiveRows(module)[id], first, last)
	return M{"item": row}
}
