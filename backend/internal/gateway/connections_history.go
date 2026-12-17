package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func connectionRange(q url.Values) (float64, float64, bool) {
	end, hours := now(), 24.
	if n, e := strconv.ParseFloat(q.Get("hours"), 64); e == nil && n >= 1./60 && n <= 8760 {
		hours = n
	}
	start := end - hours*3600
	if n, e := strconv.ParseFloat(q.Get("start"), 64); e == nil && n > 0 {
		start = n
	}
	if n, e := strconv.ParseFloat(q.Get("end"), 64); e == nil && n > 0 {
		end = n
	}
	return start, end, end > start && end-start <= 365*86400
}

func installBusinessHistory(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS business_flows(id TEXT PRIMARY KEY,module TEXT,first REAL,last REAL,payload TEXT);
CREATE INDEX IF NOT EXISTS business_flow_time ON business_flows(module,last);
CREATE INDEX IF NOT EXISTS business_flow_last ON business_flows(last);
CREATE INDEX IF NOT EXISTS business_flow_page ON business_flows(module,last,id);
CREATE TABLE IF NOT EXISTS business_samples(t INTEGER,module TEXT,device TEXT,protocol TEXT,node TEXT,count INTEGER,upload REAL,download REAL,PRIMARY KEY(t,module,device,protocol,node));
CREATE INDEX IF NOT EXISTS business_sample_scope ON business_samples(module,t);
CREATE TABLE IF NOT EXISTS business_peaks(
module TEXT NOT NULL,t INTEGER NOT NULL,device TEXT NOT NULL,protocol TEXT NOT NULL,node TEXT NOT NULL,
count INTEGER NOT NULL,upload REAL,download REAL,partial INTEGER NOT NULL,observations INTEGER NOT NULL,
PRIMARY KEY(module,device,protocol,node,t)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS business_quality(
 module TEXT,t INTEGER,device TEXT,protocol TEXT,node TEXT, samples INTEGER,weighted REAL,seconds REAL,
 latest INTEGER, observed REAL, peak INTEGER,peak_at REAL,
 pending INTEGER,unknown_peak INTEGER,limited INTEGER,failed INTEGER,
 PRIMARY KEY(module,device,protocol,node,t)) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS business_quality_time ON business_quality(module,t);
CREATE TRIGGER IF NOT EXISTS business_quality_cleanup AFTER DELETE ON business_peaks
 BEGIN DELETE FROM business_quality WHERE module=OLD.module AND device=OLD.device AND protocol=OLD.protocol AND node=OLD.node AND t=OLD.t; END;
CREATE INDEX IF NOT EXISTS business_peak_time ON business_peaks(module,t);
CREATE TRIGGER IF NOT EXISTS business_peak_cleanup AFTER DELETE ON business_samples
 WHEN NOT EXISTS(SELECT 1 FROM business_samples WHERE module=OLD.module AND t=OLD.t)
 BEGIN DELETE FROM business_peaks WHERE module=OLD.module AND t=OLD.t; END;
CREATE TABLE IF NOT EXISTS business_node_samples(node TEXT,t INTEGER,count INTEGER,PRIMARY KEY(node,t));`)
	return err
}

func (m *ConnectionMonitor) saveBusinessHistory(rows []M, stamp float64) {
	db := m.app.histdb
	if db == nil {
		return
	}
	if m.persisted == nil {
		m.persisted = map[string]string{}
	}
	if m.pendingGroups == nil {
		m.pendingGroups = map[string]M{}
	}
	groups := map[string]M{}

	for _, r := range rows {
		if yes(r["_deferred"]) || !proxyConnectionCounted(r) || obj(m.summaries[str(r["module"])])["available"] == false {
			continue
		}
		key := str(r["module"]) + "|" + str(r["interface"]) + "|" + str(r["protocol"]) + "|" + str(r["node_id"])
		g := groups[key]
		if g == nil {
			g = M{"module": r["module"], "device": r["interface"], "protocol": r["protocol"], "node": r["node_id"], "count": 0}
			groups[key] = g
		}
		if yes(r["active"]) {
			g["count"] = num(g["count"]) + 1
		}
		if r["upload_bps"] != nil {
			g["upload"] = num(g["upload"]) + num(r["upload_bps"])
		}
		if r["download_bps"] != nil {
			g["download"] = num(g["download"]) + num(r["download_bps"])
		}
	}
	for protocol, value := range obj(obj(m.summaries["host"])["protocols"]) {
		if yes(obj(m.summaries["host"])["_deferred"]) || obj(m.summaries["host"])["available"] == false {
			continue
		}
		groups["host|"+protocol] = M{"module": "host", "device": "", "node": "", "protocol": protocol, "count": value, "upload": nil, "download": nil}
	}
	// Each healthy module gets a zero bucket even when there are no flows.
	for module, summary := range m.summaries {
		if yes(obj(summary)["_deferred"]) {
			continue
		}
		hasFlows := false
		for _, g := range groups {
			if str(g["module"]) == module {
				hasFlows = true
				break
			}
		}
		if yes(obj(summary)["available"]) && !hasFlows {
			groups[module+"|empty"] = M{"module": module, "device": "", "protocol": "", "node": "", "count": 0, "upload": 0, "download": 0}
		}
	}
	if len(m.pendingGroups)+len(groups) > businessPendingLimit || len(m.pendingPeaks)+8*len(groups) > businessPendingLimit {
		m.droppedGroups.Add(int64(len(groups)))
		groups = map[string]M{}
	}
	m.stageBusinessPeaks(groups, stamp)
	for key, g := range groups {
		interval := int64(m.app.historyInterval(str(g["module"]), "connections"))
		bucket := int64(stamp) / interval * interval
		key = strconv.FormatInt(bucket, 10) + "|" + key
		g["_minute"] = bucket
		old := m.pendingGroups[key]
		if old != nil {
			for _, metric := range []string{"count", "upload", "download"} {
				if old[metric] != nil && (g[metric] == nil || num(old[metric]) > num(g[metric])) {
					g[metric] = old[metric]
				}
			}
		}
		m.pendingGroups[key] = g
	}
	if stamp-m.lastPersist < 5 {
		return
	}
	m.app.detailGate.RLock()
	defer m.app.detailGate.RUnlock()
	saveDetails := map[string]bool{}
	for _, module := range []string{"xray", "warp", "wireguard"} {
		saveDetails[module] = m.app.monitorEnabled(module, "connection_details")
	}
	queued := time.Now()
	tx, err := db.Begin()
	m.writeWait.observe(time.Since(queued))
	if err != nil {
		m.historyWriteFailures.Add(1)
		m.setHistoryError("业务连接历史写入失败")
		return
	}
	defer tx.Rollback()
	signatures := map[string]string{}
	changed := false
	for _, r := range rows {
		if !saveDetails[str(r["module"])] || yes(r["_deferred"]) {
			continue
		}
		key := str(r["id"])
		signature := fmt.Sprint(r["system_probe"], "|", r["last_packet"], "|", r["upload"], "|", r["download"], "|", r["state"], "|", r["active"], "|", r["domain"], "|", r["domain_basis"], "|", r["application"], "|", r["application_protocol"], "|", r["routing_classification"], "|", r["outbound_tag"], "|", r["proxy_counted"])
		signatures[key] = signature
		if m.persisted[key] == signature {
			continue
		}
		changed = true
		var payload []byte
		if payload, err = json.Marshal(publicBusinessRow(r)); err != nil {
			break
		}
		if _, err = tx.Exec(`INSERT INTO business_flows VALUES(?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET first=MIN(first,excluded.first),last=excluded.last,payload=excluded.payload`, r["id"], r["module"], r["first_seen"], r["last_packet"], string(payload)); err != nil {
			break
		}
	}
	groups = m.pendingGroups
	for _, g := range groups {
		if err != nil {
			break
		}
		_, err = tx.Exec(`INSERT INTO business_samples VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(t,module,device,protocol,node) DO UPDATE SET count=MAX(count,excluded.count),upload=CASE WHEN upload IS NULL THEN excluded.upload WHEN excluded.upload IS NULL THEN upload ELSE MAX(upload,excluded.upload) END,download=CASE WHEN download IS NULL THEN excluded.download WHEN excluded.download IS NULL THEN download ELSE MAX(download,excluded.download) END`, g["_minute"], businessSampleModule(str(g["module"])), g["device"], g["protocol"], g["node"], g["count"], g["upload"], g["download"])
	}

	if err == nil {
		err = m.persistBusinessPeaks(tx)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		m.historyWriteFailures.Add(1)
		m.setHistoryError("业务连接历史写入失败")
	} else {
		m.setHistoryError("")
		m.lastPersist = stamp
		if changed {
			m.detailRevision.Add(1)
		}
		latest := int64(0)
		for k := range m.pendingPeaks {
			latest = max(latest, k.stamp)
		}
		if latest > 0 {
			m.app.historyChanged("connections", float64(latest))
		}
		m.pendingPeaks = nil
		m.persisted = signatures
		m.pendingGroups = map[string]M{}
	}
}

func (m *ConnectionMonitor) pruneBusinessHistory(db *sql.DB, stamp float64) error {
	defer m.detailRevision.Add(1)
	var err error
	for _, module := range []string{"host", "xray", "warp", "wireguard"} {
		policy := m.app.monitorDataPolicy(module, "connections")
		cutoff := stamp - num(policy["retention_days"])*86400
		if _, err = db.Exec("DELETE FROM business_quality WHERE module=? AND device='' AND protocol='' AND node='' AND samples=0 AND t<?", businessSampleModule(module), cutoff); err != nil {
			return err
		}
		detailCutoff := stamp - min(7, num(policy["retention_days"]))*86400
		if _, err = db.Exec("DELETE FROM business_flows WHERE rowid IN (SELECT rowid FROM business_flows WHERE module=? AND last<? ORDER BY last LIMIT 2000)", module, detailCutoff); err != nil {
			break
		}
		if _, err = db.Exec("DELETE FROM business_samples WHERE module IN (?,?) AND t <= (SELECT MAX(t) FROM (SELECT t FROM business_samples WHERE module IN (?,?) AND t<? ORDER BY t LIMIT 2000))", module, businessSampleModule(module), module, businessSampleModule(module), cutoff); err != nil {
			break
		}
		var bytes, count, samples, nodeCount int64
		bytes, count, err = historyUsage(db, "business_flows", module)
		if err != nil {
			return err
		}
		_, samples, err = historyUsage(db, "business_samples", module)
		if err != nil {
			return err
		}
		nodeScope := "0=1"
		if module != "host" {
			nodeScope = monitorScope(module)
		}
		if _, err = db.Exec("DELETE FROM business_node_samples WHERE rowid IN (SELECT rowid FROM business_node_samples WHERE ("+nodeScope+") AND t<? ORDER BY t LIMIT 2000)", cutoff); err != nil {
			return err
		}
		_, nodeCount, err = historyUsage(db, "business_node_samples", module)
		if err != nil {
			return err
		}
		budget := int64(num(policy["max_storage_mb"]) * 1024 * 1024)
		detailExcess := bytes - min(budget, 256*1024*1024)
		if detailExcess > 0 && count > 0 {
			drop := min(2000, count, (detailExcess*count/max(int64(1), bytes))+1)
			_, err = db.Exec("DELETE FROM business_flows WHERE rowid IN (SELECT rowid FROM business_flows WHERE module=? ORDER BY last LIMIT ?)", module, drop)
			if err != nil {
				break
			}
		}
		_, peakCount, err := historyUsage(db, "business_peaks", module)
		if err != nil {
			return err
		}
		_, qualityCount, err := historyUsage(db, "business_quality", module)
		if err != nil {
			return err
		}
		if excess := (samples+peakCount+qualityCount)*160 + nodeCount*96 - budget; excess > 0 {
			drop := min(2000, samples, excess/160*max(1, samples)/max(1, samples+peakCount)+1)
			_, err = db.Exec("DELETE FROM business_samples WHERE module IN (?,?) AND t <= (SELECT MAX(t) FROM (SELECT t FROM business_samples WHERE module IN (?,?) ORDER BY t LIMIT ?))", module, businessSampleModule(module), module, businessSampleModule(module), drop)
			if err != nil {
				break
			}
			if samples <= drop && nodeCount*96 > budget {
				excess = nodeCount*96 - budget
				_, err = db.Exec("DELETE FROM business_node_samples WHERE rowid IN (SELECT rowid FROM business_node_samples WHERE "+nodeScope+" ORDER BY t LIMIT ?)", min(int64(2000), excess/96+1))
				if err != nil {
					break
				}
			}
		}
	}
	return err
}

func connectionMatches(r M, q url.Values) bool {
	if q.Get("exclude_probes") == "1" && yes(r["system_probe"]) {
		return false
	}
	for key, field := range map[string]string{"module": "module", "protocol": "protocol", "interface": "interface", "node": "node_id"} {
		if v := q.Get(key); v != "" && v != "all" && str(r[field]) != v {
			return false
		}
	}
	search := strings.ToLower(q.Get("query"))
	return search == "" || strings.Contains(strings.ToLower(str(r["source"])+" "+str(r["destination"])+" "+str(r["node_name"])+" "+str(r["interface"])+" "+str(r["domain"])+" "+str(r["application"])+" "+str(r["application_protocol"])), search)
}

func (m *ConnectionMonitor) query(q url.Values) M { return m.queryContext(context.Background(), q) }

func (m *ConnectionMonitor) queryContext(ctx context.Context, q url.Values) M {
	start, end, valid := connectionRange(q)
	if !valid {
		return M{"items": []M{}, "complete": false, "error": "时间范围无效"}
	}
	if q.Get("scope") == "transport" {
		m.mu.RLock()
		defer m.mu.RUnlock()
		rows := []M{}
		for _, r := range m.transport {
			if connectionMatches(r, q) {
				rows = append(rows, publicBusinessRow(r))
			}
		}
		return M{"items": rows, "summaries": m.currentSummaries(), "time": m.at, "note": "仅用于隧道传输诊断；不代表业务连接，不提供传输历史。"}
	}
	if q.Get("scope") == "business" {
		return m.historicalConnectionPage(ctx, q, start, end)
	}
	if q.Get("scope") != "history" {
		snapshot := m.snapshot(q.Get("module"))
		rows := []M{}
		for _, r := range snapshot["items"].([]M) {
			if num(r["last_packet"]) >= start && num(r["first_seen"]) <= end && connectionMatches(r, q) {
				rows = append(rows, r)
			}
		}
		snapshot["items"] = rows
		return snapshot
	}
	if q.Has("limit") {
		return m.historicalConnectionPage(ctx, q, start, end)
	}
	ctx, cancel := context.WithTimeout(ctx, historyQueryTimeout)
	defer cancel()
	rows := []M{}
	result, err := m.queryHistoricalFlows(ctx, q, start, end)
	truncated := false
	live := m.historyLiveRows(q.Get("module"))
	if err == nil {
		defer result.Close()
		scanned := 0
		for result.Next() {
			scanned++
			if scanned > 10000 {
				truncated = true
				break
			}
			var raw string
			var r M
			if err = result.Scan(&raw); err != nil {
				break
			}
			if err = jsonDecode(raw, &r); err != nil {
				break
			}
			if !connectionMatches(r, q) {
				continue
			}
			r["state"], r["state_note"] = historyConnectionStatus(r, live[str(r["id"])], num(r["first_seen"]), num(r["last_packet"]))
			rows = append(rows, r)
		}
		if err == nil {
			err = result.Err()
		}
	}
	out := M{"items": rows, "start": start, "end": end, "truncated": truncated, "complete": err == nil && !truncated, "summaries": m.historySummaries(), "time": now(), "note": "按本模块保留策略保存的连接元数据，单次查询最多10000条；字节为该连接的观测累计值，包含所选区间外已累计部分。图表仅统计所选时间范围。"}
	if err != nil {
		out["error"] = "业务连接历史读取中断或不可用"
	} else if truncated {
		out["error"] = "扫描超过 10000 条，请缩小查询时间范围或使用分页"
	}
	return out
}

func (m *ConnectionMonitor) businessHistory(q url.Values) M {
	return m.businessHistoryContext(context.Background(), q)
}

func (m *ConnectionMonitor) businessHistoryContext(ctx context.Context, q url.Values) M {
	ctx, cancel := context.WithTimeout(ctx, historyQueryTimeout)
	defer cancel()
	start, end, valid := connectionRange(q)
	if !valid {
		return M{"items": []M{}, "complete": false, "error": "时间范围无效"}
	}
	return m.connectionPeaks(ctx, q, start, end)
}

func (m *ConnectionMonitor) setHistoryError(value string) {
	m.mu.Lock()
	m.historyError = value
	m.mu.Unlock()
}

func (m *ConnectionMonitor) queryHistoricalFlows(ctx context.Context, q url.Values, start, end float64) (*sql.Rows, error) {
	where := "module=? AND last>=? AND first<=?"
	args := []any{q.Get("module"), start, end}
	for key, field := range map[string]string{"protocol": "protocol", "interface": "interface", "node": "node_id"} {
		if value := q.Get(key); value != "" && value != "all" {
			where += " AND json_extract(payload,'$." + field + "')=?"
			args = append(args, value)
		}
	}
	return m.app.historyReader().QueryContext(ctx, "SELECT payload FROM business_flows WHERE "+where+" ORDER BY last DESC LIMIT 10001", args...)
}
