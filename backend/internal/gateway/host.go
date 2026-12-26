package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type HostMonitor struct {
	app                           *App
	mu                            sync.Mutex
	flushMu                       sync.Mutex
	flushSignal, flushDone        chan struct{}
	current, previous, policy     M
	window                        []M
	lastFlush                     time.Time
	lastServiceMemory             time.Time
	serviceMemoryCollector        func(context.Context, []string) []serviceMemorySample
	linkStates                    map[string]string
	pendingLinks                  []M
	writeFailures, droppedSamples atomic.Int64
	writeWait                     monitorDuration
	done                          chan struct{}
	wake                          chan struct{}
	started                       bool
}

func NewHostMonitor(a *App) (*HostMonitor, error) {
	if _, e := a.histdb.Exec("CREATE TABLE IF NOT EXISTS host_samples(t REAL PRIMARY KEY,payload TEXT)"); e != nil {
		return nil, e
	}
	if err := installHostNetworkSeries(a.histdb); err != nil {
		return nil, err
	}
	if err := installHostChartHistory(a.histdb); err != nil {
		return nil, err
	}
	if err := installServiceMemoryHistory(a.histdb); err != nil {
		return nil, err
	}
	policy := M{"enabled": true, "interval": 2, "storage_interval": 60, "retention_days": 30, "default_interface": "physical", "default_disk": "physical", "default_load": "load1", "default_cpu": "cpu_percent", "default_memory": "memory_percent", "default_partition": "/", "max_storage_mb": 256, "history_extra_interfaces": []any{}}
	_ = readJSON(filepath.Join(a.base, "host-monitor-policy.json"), &policy)
	return &HostMonitor{app: a, current: M{"supported": false, "status": "等待采样"}, policy: policy, lastFlush: time.Now(), done: make(chan struct{}), wake: make(chan struct{}, 1), flushSignal: make(chan struct{}, 1), flushDone: make(chan struct{})}, nil
}

var hostCPUFields = []string{"user", "nice", "system", "idle", "iowait", "hi", "si", "st"}

func hostRates(previous, current M, elapsed float64) {
	if previous == nil || elapsed <= 0 || elapsed > 600 {
		return
	}
	total := num(current["_cpu_total"]) - num(previous["_cpu_total"])
	idle := num(current["_cpu_idle"]) - num(previous["_cpu_idle"])
	if total > 0 && idle >= 0 {
		current["cpu_percent"] = max(0., min(100., 100*(total-idle)/total))
		for _, key := range hostCPUFields {
			if current["_cpu_"+key] != nil && previous["_cpu_"+key] != nil {
				delta := num(current["_cpu_"+key]) - num(previous["_cpu_"+key])
				if delta >= 0 {
					current["cpu_"+key] = min(100., 100*delta/total)
				}
			}
		}
	}
	cores := M{}
	previousCores := obj(previous["_cpu_cores"])
	for id, counters := range obj(current["_cpu_cores"]) {
		old := obj(previousCores[id])
		if len(old) == 0 {
			continue
		}
		next := obj(counters)
		ticks := num(next["total"]) - num(old["total"])
		idleTicks := num(next["idle"]) - num(old["idle"])
		if ticks > 0 && idleTicks >= 0 && idleTicks <= ticks {
			cores[id] = 100 * (ticks - idleTicks) / ticks
		}
	}
	current["cpu_per_core"] = cores
	for _, kind := range []string{"interfaces", "disks"} {
		old := map[string]M{}
		for _, v := range arr(previous[kind]) {
			r := obj(v)
			old[str(r["name"])] = r
		}
		for _, v := range arr(current[kind]) {
			r := obj(v)
			before := old[str(r["name"])]
			if before == nil || (kind == "interfaces" && (r["link_state"] != nil || before["link_state"] != nil) && (r["link_state"] != "up" || before["link_state"] != "up" || r["ifindex"] != before["ifindex"])) {
				continue
			}
			fields := map[string]string{"receive_total": "download_bps", "send_total": "upload_bps"}
			if kind == "disks" {
				fields = map[string]string{"read_total": "read_bps", "write_total": "write_bps", "read_ops": "read_iops", "write_ops": "write_iops", "busy_ms": "busy_percent"}
			}
			if kind == "disks" && r["io_time_ms"] != nil && before["io_time_ms"] != nil {
				reads := num(r["read_ops"]) - num(before["read_ops"])
				writes := num(r["write_ops"]) - num(before["write_ops"])
				millis := num(r["io_time_ms"]) - num(before["io_time_ms"])
				if reads >= 0 && writes >= 0 && millis >= 0 {
					r["total_iops"] = (reads + writes) / elapsed
					if reads+writes > 0 {
						r["await_ms"] = millis / (reads + writes)
					}
				}
			}
			for input, output := range fields {
				delta := num(r[input]) - num(before[input])
				if delta < 0 {
					continue
				}
				value := delta / elapsed
				if output == "busy_percent" {
					value = min(100., value/10)
				}
				r[output] = value
				if kind == "interfaces" {
					r[output+"_seconds"] = elapsed
				}
			}
		}
	}
}
func hostAggregate(window []M) M {
	latest := clone(window[len(window)-1])
	// Keep valid samples from earlier in the window if a link went down
	// before the final observation. Their coverage excludes the downtime.
	interfaces := map[string]M{}
	order := []string{}
	for _, sample := range window {
		for _, value := range arr(sample["interfaces"]) {
			row := obj(value)
			name := str(row["name"])
			if interfaces[name] == nil {
				order = append(order, name)
			}
			interfaces[name] = row
		}
	}
	if len(order) > 0 {
		rows := make([]any, 0, len(order))
		for _, name := range order {
			rows = append(rows, clone(interfaces[name]))
		}
		latest["interfaces"] = rows
	}
	aggregateHostFields(window, latest)
	for _, kind := range []string{"interfaces", "disks"} {
		for _, v := range arr(latest[kind]) {
			row := obj(v)
			if kind == "disks" {
				weighted, ops := 0., 0.
				for _, sample := range window {
					for _, x := range arr(sample[kind]) {
						r := obj(x)
						if r["name"] == row["name"] && r["await_ms"] != nil && num(r["total_iops"]) > 0 {
							weighted += num(r["await_ms"]) * num(r["total_iops"])
							ops += num(r["total_iops"])
						}
					}
				}
				row["await_ms"] = nil
				if ops > 0 {
					row["await_ms"] = weighted / ops
				}
			}
			for _, key := range []string{"upload_bps", "download_bps", "read_bps", "write_bps", "read_iops", "write_iops", "total_iops", "busy_percent"} {
				sum, count, peak := 0., 0., 0.
				for _, sample := range window {
					for _, x := range arr(sample[kind]) {
						r := obj(x)
						if r["name"] == row["name"] && r[key] != nil {
							weight := 1.
							if kind == "interfaces" {
								weight = num(r[key+"_seconds"])
							}
							sum += num(r[key]) * weight
							count += weight
							if weight > 0 {
								peak = max(peak, num(r[key]))
							}
						}
					}
				}
				if count > 0 {
					row[key] = sum / count
					if kind == "interfaces" {
						row[key+"_seconds"] = count
						row[key+"_peak"] = peak
					}
				}
			}
		}
	}
	delete(latest, "_cpu_total")
	delete(latest, "_cpu_idle")
	for _, key := range hostCPUFields {
		delete(latest, "_cpu_"+key)
	}
	return latest
}
func (h *HostMonitor) collect() {
	if !h.app.monitorModuleEnabled("host") {
		return
	}
	interfaces, interfaceErr := h.app.interfaceCounters()
	raw, e := hostRaw(interfaces)
	h.mu.Lock()
	if e != nil {
		h.current = M{"supported": false, "status": "主机指标暂不可读取", "time": now()}
		h.mu.Unlock()
		return
	}
	elapsed := num(raw["time"]) - num(h.previous["time"])
	hostRates(h.previous, raw, elapsed)
	h.previous = obj(copyValue(raw))
	delete(raw, "_cpu_cores")
	delete(raw, "_cpu_total")
	delete(raw, "_cpu_idle")
	for _, key := range hostCPUFields {
		delete(raw, "_cpu_"+key)
	}
	h.current = raw
	historyRow := obj(copyValue(raw))
	interval := max(1., num(h.app.monitorDataPolicy("host", "metrics")["interval"]))
	historyRow["_observed_seconds"] = min(max(0., elapsed), interval*1.5)
	if elapsed > 1.5*interval || elapsed <= 0 {
		historyRow["_observed_seconds"] = interval
		historyRow["_gap"] = true
		if elapsed > interval*1.5 {
			delete(historyRow, "cpu_percent")
		}
	}

	h.filterNetworkHistory(historyRow, interfaceErr == nil)
	delete(historyRow, "cpu_per_core")
	for _, key := range []string{"user", "nice", "system", "idle", "iowait"} {
		delete(historyRow, "cpu_"+key)
	}
	h.window = append(h.window, historyRow)
	if len(h.window) > 1800 {
		h.droppedSamples.Add(int64(len(h.window) - 1800))
		h.window = append([]M(nil), h.window[len(h.window)-1800:]...)
	}
	due := time.Since(h.lastFlush) >= time.Duration(h.app.historyInterval("host", "metrics"))*time.Second
	if due {
		h.lastFlush = time.Now()
	}
	h.mu.Unlock()
	if due {
		select {
		case h.flushSignal <- struct{}{}:
		default:
		}
	}
}
func (h *HostMonitor) flush() (err error) {
	h.flushMu.Lock()
	defer h.flushMu.Unlock()
	h.mu.Lock()
	window, links := h.window, h.pendingLinks
	h.window, h.pendingLinks = nil, nil
	h.mu.Unlock()
	if len(window) == 0 {
		return nil
	}
	defer func() {
		if err != nil {
			h.mu.Lock()
			h.window = append(window, h.window...)
			if len(h.window) > 1800 {
				h.droppedSamples.Add(int64(len(h.window) - 1800))
				h.window = h.window[len(h.window)-1800:]
			}
			h.pendingLinks = append(links, h.pendingLinks...)
			h.mu.Unlock()
		}
	}()
	sample := hostAggregate(window)
	b, err := json.Marshal(sample)
	if err != nil {
		return err
	}
	queued := time.Now()
	tx, err := h.app.histdb.Begin()
	h.writeWait.observe(time.Since(queued))
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT INTO host_samples(t,payload) VALUES(?,?)", sample["time"], string(b)); err != nil {
		return err
	}
	for _, row := range links {
		if _, err = tx.Exec("INSERT OR IGNORE INTO host_link_events(name,t,state,physical) VALUES(?,?,?,?)", row["name"], row["time"], row["state"], row["physical"]); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	h.app.historyChanged("host", num(sample["time"]))
	h.maybeRecordServiceMemory(num(sample["time"]))
	return nil
}
func (h *HostMonitor) start() {
	h.mu.Lock()
	h.started = true
	h.mu.Unlock()
	go func() {
		defer close(h.flushDone)
		for range h.flushSignal {
			if err := h.flush(); err != nil {
				h.writeFailures.Add(1)
			}
		}
	}()
	go func() {
		defer close(h.done)
		for {
			h.mu.Lock()
			enabled, interval := yes(h.policy["enabled"]), num(h.app.monitorDataPolicy("host", "metrics")["interval"])
			h.mu.Unlock()
			if enabled {
				h.collect()
			}
			timer := time.NewTimer(time.Duration(max(1., interval)) * time.Second)
			select {
			case <-h.app.ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			case <-h.wake:
				timer.Stop()
			}
		}
	}()
}
func (h *HostMonitor) close() {
	h.mu.Lock()
	started := h.started
	h.mu.Unlock()
	if started {
		<-h.done
		close(h.flushSignal)
		<-h.flushDone
	}
	_ = h.flush()
}
func (h *HostMonitor) snapshot() M {
	h.mu.Lock()
	defer h.mu.Unlock()
	policy := clone(h.policy)
	policy["storage_interval"] = h.app.historyInterval("host", "metrics")
	return M{"current": clone(h.current), "policy": policy, "effective_interval": num(h.app.monitorDataPolicy("host", "metrics")["interval"]), "performance": M{"write_wait": h.writeWait.snapshot(), "cleanup": h.app.historyCleanupTime.snapshot(), "write_failures": h.writeFailures.Load(), "dropped_samples": h.droppedSamples.Load()}}
}
func (h *HostMonitor) history(q url.Values) M { return h.historyContext(context.Background(), q) }
func (h *HostMonitor) historyContext(ctx context.Context, q url.Values) M {
	end := now()
	hours := 24.
	if v, e := strconv.ParseFloat(q.Get("hours"), 64); e == nil && v >= 1./60 && v <= 8760 {
		hours = v
	}
	start := end - hours*3600
	if v, e := strconv.ParseFloat(q.Get("start"), 64); e == nil && v > 0 && v < end {
		start = v
	}
	if v, e := strconv.ParseFloat(q.Get("end"), 64); e == nil && v > start && v <= end+60 {
		end = v
	}
	if end-start > 365*86400 {
		start = end - 365*86400
	}
	bucket := historyBucketWidth(start, end, max(10., h.app.historyInterval("host", "metrics")), 1)
	ctx, cancel := context.WithTimeout(ctx, historyQueryTimeout)
	defer cancel()
	if q.Get("view") == "network" {
		return h.networkHistoryContext(ctx, start, end, q)
	}
	var items []M
	var e error
	if q.Get("view") == "charts" {
		var disks int
		e = h.app.historyReader().QueryRowContext(ctx, "SELECT COUNT(DISTINCT name) FROM host_disk_samples WHERE t>=? AND t<=?", start, end).Scan(&disks)
		if e == nil {
			bucket = historyBucketWidth(start, end, bucket, 1+disks)
			items, e = h.chartHistory(ctx, start, end, bucket)
		}
	} else {
		items, e = h.fullHistory(ctx, start, end, bucket)
	}
	h.mu.Lock()
	current := clone(h.current)
	enabled := yes(h.policy["enabled"])
	h.mu.Unlock()
	stamp := num(current["time"])
	last := 0.
	if len(items) > 0 {
		last = num(first(items[len(items)-1]["last_at"], items[len(items)-1]["time"]))
	}
	if enabled && yes(current["supported"]) && stamp >= start && stamp <= end && stamp > last {
		current["live_tail"] = true
		items = append(items, current)
	}
	if q.Get("view") == "charts" {
		for i, row := range items {
			items[i] = hostChartSample(row)
		}
	}
	result := M{"items": items, "start": start, "end": end, "bucket_seconds": bucket, "complete": e == nil, "aggregation": "time_weighted_mean"}
	if e != nil {
		result["error"] = "主机历史查询中断或不可用，请缩小时间范围"
	}
	return result
}
func hostChartSample(row M) M {
	fields := func(source M, keys ...string) M {
		out := M{}
		for _, key := range keys {
			if value, ok := source[key]; ok {
				out[key] = value
			}
		}
		return out
	}
	out := fields(row, "time", "live_tail", "sample_count", "valid_samples", "coverage_seconds", "missing", "legacy_count", "peak_basis", "cpu_percent_peak", "load1_peak", "memory_percent_peak", "memory_available_min", "load1", "load5", "load15", "cpu_percent", "cpu_hi", "cpu_si", "cpu_st",
		"memory_percent", "memory_used", "memory_free", "memory_shared", "memory_buff_cache", "memory_available")
	for _, entry := range []struct {
		kind string
		keys []string
	}{
		{"interfaces", []string{"name", "physical", "download_bps", "upload_bps"}},
		{"disks", []string{"name", "physical", "read_bps", "write_bps", "total_iops", "read_iops", "write_iops", "await_ms"}},
	} {
		values := []any{}
		for _, device := range arr(row[entry.kind]) {
			values = append(values, fields(obj(device), entry.keys...))
		}
		out[entry.kind] = values
	}
	return out
}

func (h *HostMonitor) configure(input M) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	next := clone(h.policy)
	for k, v := range input {
		if _, known := next[k]; !known {
			return errors.New("未知主机监控设置")
		}
		next[k] = v
	}
	if _, e := integer(next["interval"], 1, 300); e != nil {
		return e
	}
	if _, e := integer(next["storage_interval"], 10, 3600); e != nil {
		return e
	}
	if num(next["storage_interval"]) < num(next["interval"]) {
		return errors.New("历史汇总间隔不能小于实时采样间隔")
	}
	if _, e := integer(next["retention_days"], 1, 365); e != nil {
		return e
	}
	for _, key := range []string{"default_interface", "default_disk"} {
		if v := str(next[key]); v != "physical" && v != "all" {
			if e := iface(v); e != nil {
				return e
			}
		}
	}
	for key, allowed := range map[string][]string{
		"default_load":   {"load1", "load5", "load15"},
		"default_cpu":    {"cpu_percent", "cpu_hi", "cpu_si", "cpu_st"},
		"default_memory": {"memory_percent", "memory_used", "memory_free", "memory_shared", "memory_buff_cache", "memory_available"},
	} {
		valid := false
		for _, option := range allowed {
			if str(next[key]) == option {
				valid = true
			}
		}
		if !valid {
			return errors.New("默认监控指标无效：" + key)
		}
	}
	if value := str(next["default_partition"]); !strings.HasPrefix(value, "/") || len(value) > 256 || strings.ContainsAny(value, "\n\r\x00") {
		return errors.New("默认分区必须为有效绝对挂载路径")
	}
	if _, ok := next["enabled"].(bool); !ok {
		return errors.New("监控开关无效")
	}
	extras, ok := next["history_extra_interfaces"].([]any)
	if !ok || len(extras) > 32 {
		return errors.New("最多可额外记录 32 个接口")
	}
	seen := map[string]bool{}
	for _, v := range extras {
		name := str(v)
		if iface(name) != nil || seen[name] {
			return errors.New("历史接口名称无效或重复")
		}
		seen[name] = true
	}
	path := filepath.Join(h.app.base, "host-monitor-policy.json")
	stored := M{}
	_ = readJSON(path, &stored)
	legacy := clone(next)
	if stored["storage_interval"] == nil && input["storage_interval"] == nil {
		delete(legacy, "storage_interval")
	}
	if e := writeJSON(path, legacy); e != nil {
		return e
	}
	if input["interval"] != nil || input["retention_days"] != nil || input["max_storage_mb"] != nil {
		p := h.app.monitorDataPolicy("host", "metrics")
		for _, key := range []string{"interval", "retention_days", "max_storage_mb"} {
			if value, ok := input[key]; ok {
				p[key] = value
			}
		}
		p["independent"] = true
		if err := h.app.saveMonitorData("host", "metrics", p); err != nil {
			return err
		}
	}
	if value, ok := input["storage_interval"]; ok {
		if err := h.app.saveHistoryInterval("host", "metrics", value); err != nil {
			return err
		}
	}
	collectionChanged := yes(h.policy["enabled"]) != yes(next["enabled"]) || num(h.policy["interval"]) != num(next["interval"])
	h.policy = next
	if collectionChanged {
		select {
		case h.wake <- struct{}{}:
		default:
		}
	}
	return nil
}
