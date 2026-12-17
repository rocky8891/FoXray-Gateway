package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"

	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var errTrafficUnavailable = errors.New("流量计数暂不可用")

const trafficMetricsAddress = "127.0.0.1:10086"

type trafficCounter struct {
	Up, Down  uint64
	Available bool
	Status    string
}
type trafficReading struct {
	InterfaceUp                            uint64  `json:"interface_upload,omitempty"`
	InterfaceDown                          uint64  `json:"interface_download,omitempty"`
	ID                                     string  `json:"id"`
	Name                                   string  `json:"name"`
	Source                                 string  `json:"source"`
	At                                     float64 `json:"time"`
	Available                              bool    `json:"available"`
	Status                                 string  `json:"status"`
	RateValid                              bool    `json:"rate_valid"`
	UploadRate                             float64 `json:"upload_bps"`
	DownloadRate                           float64 `json:"download_bps"`
	TotalUp                                uint64  `json:"total_upload"`
	TotalDown                              uint64  `json:"total_download"`
	previous                               trafficCounter
	previousAt                             time.Time
	lastStoredAt                           time.Time
	pendingAt                              time.Time
	nextSample                             time.Time
	previousInterval                       float64
	pendingUp, pendingDown                 uint64
	pendingSeconds                         float64
	totalsDirty                            bool
	pendingUploadPeak, pendingDownloadPeak float64
}
type Traffic struct {
	historyPolicy        M
	modulePolicies       M
	wgNames              []string
	wgNamesAt            time.Time
	app                  *App
	mu                   sync.Mutex
	rows                 map[string]*trafficReading
	client               *http.Client
	started              bool
	policy               M
	wake                 chan struct{}
	storageBytes         int64
	storageMethod        string
	storageChecked       float64
	cleanupError         string
	done                 chan struct{}
	writeWait, queryTime monitorDuration
	historyCache         monitorHistoryCache
	flushMu              sync.Mutex
	flushNotify          chan time.Time
}

func NewTraffic(a *App) (*Traffic, error) {
	for _, q := range []string{`CREATE TABLE IF NOT EXISTS traffic_samples(node TEXT,t REAL,up INTEGER,down INTEGER,seconds REAL,PRIMARY KEY(node,t))`, `CREATE INDEX IF NOT EXISTS traffic_history_cover ON traffic_samples(t,node,up,down,seconds)`, `CREATE TABLE IF NOT EXISTS traffic_totals(node TEXT PRIMARY KEY,name TEXT,source TEXT,up INTEGER,down INTEGER)`} {
		if _, e := a.histdb.Exec(q); e != nil {
			return nil, e
		}
	}
	// Existing rows retain NULL peaks because their underlying samples are unavailable.
	for _, column := range []string{"up_peak", "down_peak"} {
		var exists int
		if err := a.histdb.QueryRow("SELECT COUNT(*) FROM pragma_table_info('traffic_samples') WHERE name=?", column).Scan(&exists); err != nil {
			return nil, err
		}
		if exists == 0 {
			if _, err := a.histdb.Exec("ALTER TABLE traffic_samples ADD COLUMN " + column + " REAL"); err != nil {
				return nil, err
			}
		}
	}
	if err := installTrafficRollups(a.histdb); err != nil {
		return nil, err
	}
	t := &Traffic{app: a, rows: map[string]*trafficReading{}, done: make(chan struct{}), client: &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil, MaxIdleConns: 2, MaxIdleConnsPerHost: 2}}}
	t.policy, t.wake = defaultTrafficPolicy(), make(chan struct{}, 1)
	t.historyPolicy = M{}
	_ = readJSON(filepath.Join(a.base, "traffic-history-policy.json"), &t.historyPolicy)
	t.modulePolicies = M{}
	_ = readJSON(filepath.Join(a.base, "traffic-monitor-modules.json"), &t.modulePolicies)
	if days := num(a.settings["measurement_retention_days"]); days >= 1 && days <= 365 {
		t.policy["retention_days"] = days
	}
	_ = readJSON(filepath.Join(a.base, "traffic-monitor-policy.json"), &t.policy)
	if validateTrafficPolicy(t.policy) != nil {
		t.policy = defaultTrafficPolicy()
	}
	if t.modulePolicies == nil {
		t.modulePolicies = M{}
	}
	for _, module := range []string{"xray", "warp", "wireguard"} {
		if p := obj(t.modulePolicies[module]); len(p) > 0 && validateTrafficPolicy(p) != nil {
			delete(t.modulePolicies, module)
		}
	}
	t.recomputeIntervalLocked()
	t.storageBytes, t.storageMethod, _ = t.storageLocked()
	t.storageChecked = now()
	rows, e := a.histdb.Query("SELECT node,name,source,up,down FROM traffic_totals")
	if e == nil {
		defer rows.Close()
		for rows.Next() {
			r := &trafficReading{}
			if rows.Scan(&r.ID, &r.Name, &r.Source, &r.TotalUp, &r.TotalDown) == nil {
				r.Status = "等待采样"
				t.rows[r.ID] = r
			}
		}
	}
	return t, nil
}
func trafficDelta(previous, current uint64) uint64 {
	if current < previous {
		return current
	}
	return current - previous
}
func (t *Traffic) readXray(ctx context.Context) (map[string]trafficCounter, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://"+trafficMetricsAddress+"/debug/vars", nil)
	res, e := t.client.Do(req)
	if e != nil {
		return nil, errTrafficUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errTrafficUnavailable
	}
	raw, e := limitedRead(res.Body, 4*1024*1024)
	if e != nil {
		return nil, errTrafficUnavailable
	}
	var payload struct {
		Stats struct {
			Outbound map[string]struct {
				Up   json.Number `json:"uplink"`
				Down json.Number `json:"downlink"`
			} `json:"outbound"`
		} `json:"stats"`
	}
	if json.Unmarshal(raw, &payload) != nil || payload.Stats.Outbound == nil {
		return nil, errTrafficUnavailable
	}
	counters := map[string]trafficCounter{}
	for tag, v := range payload.Stats.Outbound {
		if !strings.HasPrefix(tag, "out-") {
			continue
		}
		up, _ := strconv.ParseUint(v.Up.String(), 10, 64)
		down, _ := strconv.ParseUint(v.Down.String(), 10, 64)
		counters[strings.TrimPrefix(tag, "out-")] = trafficCounter{Up: up, Down: down, Available: true, Status: "Xray 出口统计"}
	}
	return counters, nil
}
func (t *Traffic) collect() {
	a := t.app
	a.mu.RLock()
	nodes := make([]any, 0, len(arr(a.native["nodes"])))
	for _, v := range arr(a.native["nodes"]) {
		n := obj(v)
		nodes = append(nodes, M{"id": n["id"], "enabled": n["enabled"], "name": n["name"]})
	}
	warp := yes(a.components["warp"])
	a.mu.RUnlock()
	policy := M{}
	_ = readJSON(filepath.Join(a.base, "private", "traffic-policy.json"), &policy)
	counters := map[string]trafficCounter{}
	e := errTrafficUnavailable
	if yes(policy["enabled"]) && a.monitorModuleEnabled("xray") {
		counters, e = t.readXray(a.ctx)
		if counters == nil {
			counters = map[string]trafficCounter{}
		}
	}
	stamp := time.Now()
	meta := map[string]M{}
	disabledNodes := map[string]bool{}
	for _, v := range nodes {
		n := obj(v)
		identity := str(n["id"])
		if n["enabled"] == false {
			disabledNodes[identity] = true
			continue
		}
		meta[identity] = M{"name": n["name"], "source": "Xray"}
		if _, ok := counters[identity]; !ok {
			if counters == nil {
				counters = map[string]trafficCounter{}
			}
			counters[identity] = trafficCounter{Available: e == nil, Status: map[bool]string{true: "暂无传输", false: "核心未启用出口统计或服务不可达"}[e == nil]}
		}
	}
	if warp && a.monitorModuleEnabled("warp") {
		meta["warp"] = M{"name": "Cloudflare WARP", "source": "WARP"}
		c, err := warpTrafficCounter()
		if err != nil {
			c.Status = "WARP 隧道接口不可用"
		}
		counters["warp"] = c
	}
	t.wireguardCounters(counters, meta)
	t.mu.Lock()
	for identity := range disabledNodes {
		if row := t.rows[identity]; row != nil {
			row.Available = false
			row.Status = "已停用"
			row.UploadRate, row.DownloadRate = 0, 0
			row.RateValid = false
			row.previousAt = time.Time{}
			row.nextSample = time.Time{}
			row.pendingUp, row.pendingDown, row.pendingSeconds = 0, 0, 0
			row.pendingUploadPeak, row.pendingDownloadPeak = 0, 0
		}
	}
	for identity, m := range meta {
		current := counters[identity]
		row := t.rows[identity]
		if row == nil {
			row = &trafficReading{ID: identity, lastStoredAt: stamp}
			t.rows[identity] = row
		}
		module := "xray"
		if identity == "warp" {
			module = "warp"
		} else if strings.HasPrefix(identity, "wg:") {
			module = "wireguard"
		}
		moduleInterval := num(t.modulePolicyLocked(module)["interval"])
		if row.nextSample.IsZero() || row.previousInterval != moduleInterval {
			row.nextSample = row.previousAt.Add(time.Duration(moduleInterval) * time.Second)
		}
		if !row.previousAt.IsZero() && stamp.Add(25*time.Millisecond).Before(row.nextSample) && current.Available == row.previous.Available {
			continue
		}
		if row.previousAt.IsZero() || current.Available != row.previous.Available {
			row.nextSample = stamp
		}
		row.nextSample = nextMonitorSlot(row.nextSample, stamp.Add(25*time.Millisecond), time.Duration(moduleInterval)*time.Second)
		if row.lastStoredAt.IsZero() {
			row.lastStoredAt = stamp
		}
		row.Name, row.Source = str(m["name"]), str(m["source"])
		row.At = float64(stamp.UnixMilli()) / 1000
		row.Status, row.Available = current.Status, current.Available
		if module == "wireguard" {
			row.InterfaceUp = current.Up
			row.InterfaceDown = current.Down
		}
		row.UploadRate, row.DownloadRate = 0, 0
		row.RateValid = false
		if current.Available && !row.previousAt.IsZero() && row.previous.Available {
			elapsed := stamp.Sub(row.previousAt).Seconds()
			if elapsed > 0 && elapsed < max(30., max(moduleInterval, row.previousInterval)*3) {
				row.RateValid = current.Up >= row.previous.Up && current.Down >= row.previous.Down
				up, down := trafficDelta(row.previous.Up, current.Up), trafficDelta(row.previous.Down, current.Down)
				row.UploadRate, row.DownloadRate = float64(up)/elapsed, float64(down)/elapsed
				row.TotalUp += up
				row.TotalDown += down
				row.totalsDirty = true
				if row.RateValid {
					row.pendingAt = stamp
					row.pendingUp += up
					row.pendingDown += down
					row.pendingSeconds += elapsed
					row.pendingUploadPeak = max(row.pendingUploadPeak, row.UploadRate)
					row.pendingDownloadPeak = max(row.pendingDownloadPeak, row.DownloadRate)
				}
			}
		}
		row.previous, row.previousAt = current, stamp
		row.previousInterval = moduleInterval
	}
	notify := t.flushNotify
	t.mu.Unlock()
	if notify == nil {
		_ = t.flushDue(stamp, false)
	} else {
		select {
		case notify <- stamp:
		default:
		}
	}
}
func (t *Traffic) flushLocked() error { return t.flushDue(time.Now(), true) }

func (t *Traffic) flushDue(at time.Time, force bool) (err error) {
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	t.mu.Lock()
	due := []trafficReading{}
	for _, r := range t.rows {
		if (r.pendingSeconds > 0 || r.totalsDirty) && (force || at.Sub(r.lastStoredAt).Seconds()+0.025 >= t.historyIntervalLocked(trafficModule(r.ID))) {
			due = append(due, *r)
			r.totalsDirty = false
			r.pendingAt = time.Time{}
			r.pendingUp, r.pendingDown, r.pendingSeconds = 0, 0, 0
			r.pendingUploadPeak, r.pendingDownloadPeak = 0, 0
		}
	}
	t.mu.Unlock()
	if len(due) == 0 {
		return nil
	}
	defer func() {
		if err == nil {
			return
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		for _, v := range due {
			if r := t.rows[v.ID]; r != nil {
				r.totalsDirty = true
				if r.pendingAt.IsZero() {
					r.pendingAt = v.pendingAt
				}
				r.pendingUp += v.pendingUp
				r.pendingDown += v.pendingDown
				r.pendingSeconds += v.pendingSeconds
				r.pendingUploadPeak = max(r.pendingUploadPeak, v.pendingUploadPeak)
				r.pendingDownloadPeak = max(r.pendingDownloadPeak, v.pendingDownloadPeak)
			}
		}
	}()
	queued := time.Now()
	tx, e := t.app.histdb.Begin()
	t.writeWait.observe(time.Since(queued))
	if e != nil {
		return e
	}
	defer tx.Rollback()
	stamp := float64(at.UnixMilli()) / 1000
	for _, r := range due {
		if r.pendingSeconds > 0 {
			observed := stamp
			if !r.pendingAt.IsZero() {
				observed = float64(r.pendingAt.UnixMilli()) / 1000
			}
			if _, e = tx.Exec("INSERT INTO traffic_samples(node,t,up,down,seconds,up_peak,down_peak) VALUES(?,?,?,?,?,?,?) ON CONFLICT(node,t) DO UPDATE SET up=excluded.up,down=excluded.down,seconds=excluded.seconds,up_peak=excluded.up_peak,down_peak=excluded.down_peak", r.ID, observed, r.pendingUp, r.pendingDown, r.pendingSeconds, r.pendingUploadPeak, r.pendingDownloadPeak); e != nil {
				return e
			}
		}
		if _, e = tx.Exec("INSERT OR REPLACE INTO traffic_totals(node,name,source,up,down) VALUES(?,?,?,?,?)", r.ID, r.Name, r.Source, r.TotalUp, r.TotalDown); e != nil {
			return e
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	t.app.historyChanged("traffic", stamp)
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, persisted := range due {
		if r := t.rows[persisted.ID]; r != nil {
			period := time.Duration(t.historyIntervalLocked(trafficModule(r.ID))) * time.Second
			if force || period <= 0 || r.lastStoredAt.IsZero() || at.Before(r.lastStoredAt) {
				r.lastStoredAt = at
			} else {
				r.lastStoredAt = nextMonitorSlot(r.lastStoredAt, at.Add(25*time.Millisecond), period).Add(-period)
			}
		}
	}
	return nil
}
func (t *Traffic) historyMaintenance() {
	backfill := time.NewTicker(10 * time.Second)
	defer backfill.Stop()
	storage := time.NewTicker(30 * time.Minute)
	defer storage.Stop()
	cleanup := time.NewTicker(time.Minute)
	defer cleanup.Stop()
	for {
		select {
		case <-t.app.ctx.Done():
			return
		case <-backfill.C:
			_ = t.backfillTrafficRollups()
		case <-storage.C:
			bytes, method, err := t.storageLocked()
			if err != nil {
				continue
			}
			t.mu.Lock()
			t.storageBytes, t.storageMethod, t.storageChecked = bytes, method, now()
			t.mu.Unlock()
		case <-cleanup.C:
			err := t.pruneModulesLocked()
			t.mu.Lock()
			t.cleanupError = ""
			if err != nil {
				t.cleanupError = err.Error()
			}
			t.mu.Unlock()
		}
	}
}

func (t *Traffic) run() {
	slot := time.Now()
	for {
		t.collect()
		t.mu.Lock()
		interval := t.intervalLocked()
		t.mu.Unlock()
		slot = nextMonitorSlot(slot, time.Now(), interval)
		timer := time.NewTimer(time.Until(slot))
		select {
		case <-t.app.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-t.wake:
			timer.Stop()
			slot = time.Now()
		}
	}
}
func (t *Traffic) snapshot() M {
	t.mu.Lock()
	defer t.mu.Unlock()
	intervals := map[string]float64{}
	for _, module := range []string{"xray", "warp", "wireguard"} {
		intervals[module] = num(t.modulePolicyLocked(module)["interval"])
	}
	stamp := now()
	rows := []trafficReading{}
	for _, r := range t.rows {
		copy := *r
		interval := intervals[trafficModule(copy.ID)]
		if stamp-copy.At > max(8., interval*3) {
			copy.Available = false
			copy.RateValid = false
			copy.UploadRate, copy.DownloadRate = 0, 0
			copy.Status = "未继续采样或出口已移除"
		}
		rows = append(rows, copy)
	}
	enabled := M{}
	_ = readJSON(filepath.Join(t.app.base, "private", "traffic-policy.json"), &enabled)
	return M{"items": rows, "interval": min(intervals["xray"], intervals["warp"], intervals["wireguard"]), "storage_interval": t.historyIntervalLocked(""), "storage_intervals": clone(t.historyPolicy), "enabled": yes(enabled["enabled"]), "note": "Xray 为代理出口字节，WARP 为命名空间内隧道 IP 字节；包含该出口内的探测流量，不作为运营商计费依据。历史按各模块的记录间隔汇总，查询时按范围合并；可在监控设置调整记录间隔。"}
}
func (t *Traffic) history(q url.Values) M { return t.historyContext(context.Background(), q) }
func (t *Traffic) historyContext(ctx context.Context, q url.Values) M {
	if q.Get("live") != "0" || q.Get("fresh") == "1" {
		return t.queryHistory(ctx, q)
	}
	ttl := 2 * time.Second
	if end, err := strconv.ParseFloat(q.Get("end"), 64); err == nil && q.Get("start") != "" && end < now()-120 {
		ttl = 30 * time.Second
	}
	return t.historyCache.read(ctx, q.Encode(), ttl, func(ctx context.Context) M { return t.queryHistory(ctx, q) })
}

func (t *Traffic) queryHistory(ctx context.Context, q url.Values) M {
	started := time.Now()
	defer func() { t.queryTime.observe(time.Since(started)) }()
	end := now()
	hours := 24.
	if h, e := strconv.ParseFloat(q.Get("hours"), 64); e == nil && h >= 1./60 && h <= 8760 {
		hours = h
	}
	start := end - hours*3600
	if v, e := strconv.ParseFloat(q.Get("start"), 64); e == nil && v > 0 {
		start = v
	}
	if v, e := strconv.ParseFloat(q.Get("end"), 64); e == nil && v > start {
		end = v
	}
	if end-start > 365*86400 {
		start = end - 365*86400
	}
	t.mu.Lock()
	storageInterval := t.historyIntervalLocked(q.Get("module"))
	samplingInterval := t.samplingIntervalLocked(q.Get("module"))
	t.mu.Unlock()
	width := max(max(storageInterval, samplingInterval), (end-start)/600)
	// This controls display aggregation only. Saved samples and byte totals stay intact.
	if window, err := strconv.Atoi(q.Get("window")); err == nil && window >= 1 && window <= 365*86400 {
		width = max(width, float64(window))
	}
	scope := ""
	var filters []any
	if module := q.Get("module"); module != "" {
		scope += " AND (" + monitorScope(module) + ")"
	}
	selected := map[string]bool{}
	for _, node := range append(q["nodes"], q.Get("node")) {
		if node != "" && node != "all" {
			selected[node] = true
		}
	}
	if len(selected) > 500 {
		return M{"error": "查询目标过多", "complete": false}
	}
	if len(selected) > 0 {
		scope += " AND node IN (" + strings.TrimSuffix(strings.Repeat("?,", len(selected)), ",") + ")"
		for node := range selected {
			filters = append(filters, node)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, historyQueryTimeout)
	defer cancel()
	series := len(selected)
	if series == 0 {
		// Walk primary key prefixes instead of scanning an entire time range.
		err := t.app.historyReader().QueryRowContext(ctx, latencyNodeSQL("traffic_samples")+" SELECT COUNT(*) FROM nodes n WHERE node IS NOT NULL "+scope+" AND EXISTS(SELECT 1 FROM traffic_samples x WHERE x.node=n.node AND t BETWEEN ? AND ?)", start, end).Scan(&series)
		if err != nil {
			return M{"items": []M{}, "complete": false, "error": "流量序列读取失败"}
		}
	}
	if series >= 20 {
		width = historyBucketWidth(start, end, width, series)
	}
	resolution := 0
	if width >= 900 {
		resolution = 900
	} else if end-start >= 86400 && width >= 60 {
		resolution = 60
	}
	var covered int64
	if resolution > 0 && t.app.historyReader().QueryRowContext(ctx, "SELECT since FROM traffic_rollup_cursor WHERE width=?", resolution).Scan(&covered) != nil {
		resolution = 0
	}
	query, args, effectiveWidth := trafficHistoryQuery(width, start, end, scope, filters, resolution, covered)
	var reuseStart, reuseEnd float64
	if q.Get("live") == "0" && q.Get("end") == "" {
		previousWidth, _ := strconv.ParseFloat(q.Get("reuse_width"), 64)
		previousStart, _ := strconv.ParseFloat(q.Get("reuse_start"), 64)
		previousEnd, _ := strconv.ParseFloat(q.Get("reuse_end"), 64)
		if previousWidth == effectiveWidth && previousStart > 0 && previousEnd > previousStart && previousEnd <= end {
			reuseStart = math.Ceil(max(start, previousStart)/effectiveWidth) * effectiveWidth
			// Keep the trailing bucket and recent observations authoritative.
			reuseEnd = math.Floor((previousEnd-max(samplingInterval, storageInterval))/effectiveWidth) * effectiveWidth
			if reuseEnd > reuseStart {
				query, args, effectiveWidth = trafficHistoryQuery(width, start, end, scope+" AND (t<? OR t>=?)", append(filters, reuseStart, reuseEnd), resolution, covered)
			} else {
				reuseStart, reuseEnd = 0, 0
			}
		}
	}
	rows, e := t.app.historyReader().QueryContext(ctx, query+" LIMIT 12001", args...)
	items := []M{}
	if e == nil {
		defer rows.Close()
		for rows.Next() {
			if len(items) >= historyPointLimit {
				e = errors.New("历史序列过多，请减少目标或缩小范围")
				break
			}
			var node string
			var bucket int
			var stamp, seconds float64
			var up, down uint64
			var upPeak, downPeak sql.NullFloat64
			if e = rows.Scan(&node, &bucket, &stamp, &up, &down, &seconds, &upPeak, &downPeak); e != nil {
				break
			}
			uploadRate, downloadRate := 0., 0.
			if seconds > 0 {
				uploadRate, downloadRate = float64(up)/seconds, float64(down)/seconds
			}
			point := M{"id": node, "time": stamp, "bucket_time": float64(bucket) * effectiveWidth, "upload_bps": uploadRate, "download_bps": downloadRate, "upload": up, "download": down, "seconds": seconds}
			if upPeak.Valid {
				point["upload_peak_bps"] = upPeak.Float64
			}
			if downPeak.Valid {
				point["download_peak_bps"] = downPeak.Float64
			}
			items = append(items, point)
		}
		if e == nil {
			e = rows.Err()
		}
		_ = rows.Close()
	}
	t.mu.Lock()
	for _, r := range t.rows {
		if q.Get("live") == "0" {
			break
		}
		if !trafficModuleMatches(q.Get("module"), r.ID) || !r.Available || r.At < start || r.At > end || len(selected) > 0 && !selected[r.ID] {
			continue
		}
		if len(items) >= historyPointLimit {
			e = errors.New("历史序列过多，请减少目标或缩小范围")
			break
		}
		tail := M{"id": r.ID, "time": r.At, "upload_bps": nil, "download_bps": nil, "upload": 0, "download": 0, "seconds": 0, "live_tail": true, "rate_valid": r.RateValid}
		if r.RateValid {
			tail["upload_bps"], tail["download_bps"] = r.UploadRate, r.DownloadRate
		}
		items = append(items, tail)
	}
	t.mu.Unlock()
	result := M{"items": items, "start": start, "end": end, "bucket_seconds": effectiveWidth, "reuse_start": reuseStart, "reuse_end": reuseEnd, "sampling_interval": samplingInterval, "storage_interval": storageInterval, "complete": e == nil, "performance": M{"query": t.queryTime.snapshot(), "write_wait": t.writeWait.snapshot()}}
	if e != nil {
		result["error"] = "流量历史查询中断、超出点数预算或不可用，请减少目标或缩小范围"
	}
	return result
}
func (a *App) enableTraffic(ctx context.Context, j *Job, enabled bool) error {
	a.mutate.Lock()
	defer a.mutate.Unlock()
	path := filepath.Join(a.base, "private", "traffic-policy.json")
	previous := M{}
	_ = readJSON(path, &previous)
	if enabled {
		engine := M{}
		_ = readJSON(filepath.Join(a.base, "engine.json"), &engine)
		if str(obj(engine["metrics"])["listen"]) != trafficMetricsAddress {
			if conn, e := net.DialTimeout("tcp", trafficMetricsAddress, 200*time.Millisecond); e == nil {
				conn.Close()
				return errors.New("本机统计端口已被其他程序占用，未修改核心")
			}
		}
	}
	if e := writeJSON(path, M{"enabled": enabled}); e != nil {
		return e
	}
	if !enabled {
		a.audit("traffic.disable", "已关闭 Xray 统计配置；现有核心将在下次正常更新时移除统计监听", true, nil, uiActionFromContext(ctx))
		return nil
	}
	if str(a.service("foxray-engine")["state"]) != "active" {
		a.audit("traffic.enable", "流量统计将在核心下次启动时生效", true, nil, uiActionFromContext(ctx))
		return nil
	}
	a.mu.RLock()
	cfg, native, active, applied := clone(a.cfg), clone(a.native), a.active, a.applied
	a.mu.RUnlock()
	a.stage(j, "启用本机出口统计；首次启用需要重载 Xray 核心")
	if e := a.startEngine(cfg, native, active); e != nil {
		_ = writeJSON(path, previous)
		_ = a.startEngine(cfg, native, active)
		if applied {
			_ = a.attach(cfg)
		}
		return e
	}
	if applied {
		if e := a.attach(cfg); e != nil {
			_ = writeJSON(path, previous)
			_ = a.startEngine(cfg, native, active)
			_ = a.attach(cfg)
			return e
		}
	}
	a.audit("traffic.enable", "Xray 出口统计已启用，监听仅限本机回环", true, M{"address": trafficMetricsAddress}, uiActionFromContext(ctx))
	return nil
}
func (t *Traffic) start() {
	t.mu.Lock()
	if t.started {
		t.mu.Unlock()
		return
	}
	t.started = true
	t.flushNotify = make(chan time.Time, 1)
	t.mu.Unlock()
	go func() {
		defer close(t.done)
		var workers sync.WaitGroup
		workers.Go(t.historyMaintenance)
		workers.Go(func() {
			for {
				select {
				case <-t.app.ctx.Done():
					return
				case <-t.flushNotify:
					_ = t.flushDue(time.Now(), false)
				}
			}
		})
		t.run()
		workers.Wait()
	}()
}
func (t *Traffic) close() {
	t.mu.Lock()
	started := t.started
	t.mu.Unlock()
	if started {
		<-t.done
	}
	_ = t.flushDue(time.Now(), true)
	t.client.CloseIdleConnections()
}
