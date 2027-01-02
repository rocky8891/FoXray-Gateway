package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	_ "modernc.org/sqlite"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

type App struct {
	feeds             feedTracker
	latencyDone       chan struct{}
	dnsControl        *dnsManager
	dnsWorker         *dnsWorker
	snapshotMu        sync.Mutex
	display           displayCache
	metricsWriter     metricsWriter
	revisions         historyRevisions
	queryGate         chan struct{}
	topologyQueryGate chan struct{}

	historyCleanupTime                      monitorDuration
	historyCleanupDone                      chan struct{}
	measurementMu                           sync.Mutex
	publicRulesMu                           sync.Mutex
	publicRules                             M
	geoCacheMu                              sync.Mutex
	geoCache                                map[string]geoCacheEntry
	logPolicyMu                             sync.RWMutex
	logPruneMu                              sync.Mutex
	logPolicies                             M
	lastLogPrune                            time.Time
	dataMu                                  sync.RWMutex
	monitorData                             M
	monitorMu                               sync.RWMutex
	monitorWriteMu                          sync.Mutex
	detailGate                              sync.RWMutex
	monitoringItems                         M
	connections                             *ConnectionMonitor
	lanDNS                                  *LANResolver
	systemDNS                               *LANResolver
	warpHostDNS                             *LANResolver
	warpLANDNS                              map[string]*LANResolver
	routes                                  *routeObserver
	dnsProbeMu                              sync.Mutex
	dnsProbes                               map[string]*dnsDiagnosticTrace
	dnsObservations                         dnsObservationStore
	proxyObservations                       proxyObservationStore
	updateMu                                sync.Mutex
	listener                                string
	interfaceCache                          interfaceCounterCache
	host                                    *HostMonitor
	traffic                                 *Traffic
	wgKeys                                  map[string]wgKeyMaterial
	warpDisabled                            bool
	base, ui                                string
	readonly                                bool
	runner                                  Runner
	ctx                                     context.Context
	cancel                                  context.CancelFunc
	mu                                      sync.RWMutex
	mutate                                  sync.Mutex
	cfg, native, settings, icmp, components M
	results                                 map[string]M
	history                                 map[string][]M
	active                                  string
	applied                                 bool
	lastSwitch                              float64
	activeSince                             float64
	recoveryIssue                           string
	startupControlID                        string
	verifiedCorePID                         string
	moduleMu                                sync.Mutex
	geoMu                                   sync.RWMutex
	geo                                     M
	jobs                                    jobSet
	logdb, histdb, historyReadDB            *sql.DB
	network                                 *Network
	warpMu                                  sync.Mutex
	warpPolicyMu                            sync.Mutex
	warpOperate                             sync.Mutex
	scoutOperate                            sync.Mutex
	warpEvaluation                          sync.Mutex // serializes automatic selection and one-shot follow-ups
	warpFeedMu                              sync.Mutex
	warpCache                               M
	warpAt                                  time.Time
	warpSettingsCache                       string
	warpSettingsAt                          time.Time
	warpSettingsPID                         string
	warpStatsCache                          string
	warpStatsAt                             time.Time
	warpStatsPID                            string
	warpConnectedSince                      float64
	warpConnectionKey                       string
	probeMu                                 sync.Mutex
	xrayProbeCtx                            context.Context
	stopXrayProbe                           context.CancelFunc
	warpProbeMu                             sync.Mutex
	warpMonitorCtx                          context.Context
	stopWarpMonitor                         context.CancelFunc
	probeFlows                              probeEvidence
	pendingImports                          map[string]M
	lastCandidate                           string
	candidateStreak                         int
	started                                 sync.Once
	stateJSON                               atomic.Pointer[stateResponse]
	snapshotAt                              atomic.Int64
	scoutBudgetMu                           sync.Mutex
	topologyDiagnosticMu                    sync.Mutex
	topologyDiagnostic                      *topologyDiagnosticState
	topologyDiagnosticLast                  M
}

func New(base, ui string, readonly bool) (*App, error) {
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{base: base, ui: ui, readonly: readonly, runner: SystemRunner{}, ctx: ctx, cancel: cancel, results: map[string]M{}, history: map[string][]M{}, pendingImports: map[string]M{}, jobs: jobSet{gate: make(chan struct{}, 8)}}
	a.connections = newConnectionMonitor(a)
	a.routes = newRouteObserver()
	a.initDNSResolvers()
	a.queryGate = make(chan struct{}, 2)
	a.topologyQueryGate = make(chan struct{}, 2)
	a.monitoringItems = defaultMonitorItems()
	if err := readJSON(filepath.Join(base, "monitoring-items.json"), &a.monitoringItems); (err != nil && !os.IsNotExist(err)) || a.monitoringItems == nil {
		// Do not collect details or live events if a saved opt-out cannot be read.
		a.monitoringItems = defaultMonitorItems()
		a.monitoringItems["_modules"] = M{"live_topology": false}
		obj(a.monitoringItems["warp"])["latency"] = false
	}
	a.monitoringItems["host"] = canonicalHostMonitorItems(obj(a.monitoringItems["host"]))
	a.cfg = M{"enabled": false, "mode": "manual", "fallback_active": false, "exit_order": []any{}, "selected": "direct", "interval": 60, "latency_enabled": true, "latency_concurrency": 4, "speed_url": "https://cachefly.cachefly.net/100mb.test", "speed_timeout": 15, "speed_enabled": true, "speed_size_mb": 50, "speed_concurrency": 1, "timeout": 10, "failures": 3, "hold": 300, "improvement": 5, "confirmations": 3, "route_profile": "bypass_cn", "capture_host": true, "capture_lan": true, "score_latency_window_minutes": 30, "score_latency_min_samples": 1, "score_metrics": []any{"latency"}, "score_weights": M{"latency": 80, "loss": 10, "speed": 10}, "latency_url": "https://www.google.com/generate_204", "custom_rules": []any{}, "rule_sets": []any{}, "geo_library": M{}, "geo_strategy": "", "active_rule_set": "", "bypass_ips": []any{}, "vpn_exclusions": defaultVPNExclusions(), "capture_exclusions": []any{}, "subscription_download_route": "current", "dns_private_upstreams": []any{}, "dns_direct_servers": defaultDirectDNSServers(), "dns_upstream_transport": defaultDNSUpstreamTransport, "domain_identification": false, "dns_force_proxy": false, "dns_direct_fallback": true, "block_proxy_quic": true, "lan_dns_intercept": true, "dns_proxy_servers": defaultProxyDNSServers(), "endpoints": []any{}}
	a.cfg["dns_rewrites"] = []any{}
	if e := readJSON(filepath.Join(base, "config.json"), &a.cfg); e != nil && !os.IsNotExist(e) {
		cancel()
		return nil, errors.New("代理配置无法读取")
	}
	a.routes.setDomainCollection(yes(a.cfg["domain_identification"]))
	a.routes.onRecord = a.observeProxyRoute
	a.routes.onStatus = a.proxyObservationStatus
	migratePresetSources(a.cfg)
	migrateLegacyCaptureExclusions(a.cfg)
	a.native = M{"nodes": []any{}, "subscriptions": []any{}, "excluded": M{}}
	if e := readJSON(filepath.Join(base, "private", "nodes.json"), &a.native); e != nil && !os.IsNotExist(e) {
		cancel()
		return nil, errors.New("节点数据无法读取")
	}
	a.settings = M{"log_retention_days": 30, "measurement_retention_days": 30, "log_max_rows": 10000, "chart_refresh_seconds": 15}
	settingsErr := readJSON(filepath.Join(base, "manager-settings.json"), &a.settings)
	a.initLiveTopology()
	a.initWarpMonitoring(settingsErr != nil && !os.IsNotExist(settingsErr))
	normalizeRetiredOverview(obj(a.settings["presentation"]))
	a.loadMonitorData()
	a.icmp = M{"enabled": false, "interval": 60, "count": 20, "size": 56, "timeout": 2}
	_ = readJSON(filepath.Join(base, "icmp-policy.json"), &a.icmp)
	_, warpInstalled := exec.LookPath("warp-cli")
	a.components = M{"xray": true, "wireguard": true, "warp": warpInstalled == nil, "komari": false, "komari_url": ""}
	_ = readJSON(filepath.Join(base, "components.json"), &a.components)
	if !readonly && yes(a.components["warp"]) && !yes(a.components["xray"]) && a.cfg["route_profile"] == "gfwlist" && len(arr(a.cfg["rule_sets"])) == 0 {
		data := M{}
		if readJSON(filepath.Join(base, "rules", "gfwlist_domains.json"), &data) == nil {
			rules := []any{}
			for _, action := range []string{"direct", "proxy"} {
				targets := arr(data[action])
				for start := 0; start < len(targets); start += 500 {
					rules = append(rules, M{"name": "公共域名列表", "layer": "public_list", "enabled": true, "type": "domain", "network": "tcp,udp", "action": action, "port": "", "targets": targets[start:min(start+500, len(targets))]})
				}
			}
			if len(rules) > 0 {
				a.cfg["rule_sets"] = []any{M{"id": "warp_gfw_initial", "name": "WARP GFW 分流", "profile": "gfwlist", "explicit_rules": true, "default_action": "direct", "rules": rules, "source": "https://raw.githubusercontent.com/gfwlist/gfwlist/master/gfwlist.txt", "source_format": "gfwlist-base64", "auto_update": false, "interval_hours": 24}}
				a.cfg["active_rule_set"] = "warp_gfw_initial"
				if err := writeJSON(filepath.Join(base, "config.json"), a.cfg); err != nil {
					cancel()
					return nil, err
				}
			}
		}
	}
	if yes(a.components["komari"]) && str(a.components["komari_url"]) == "" {
		a.components["komari_url"] = "http://127.0.0.1:25774/"
	}
	a.geo = M{}
	_ = readJSON(filepath.Join(base, "geo-cache.json"), &a.geo)
	if a.geo == nil {
		a.geo = M{}
	}
	metrics := M{}
	if readJSON(filepath.Join(base, "measurements.json"), &metrics) == nil {
		for k, v := range obj(metrics["results"]) {
			a.results[k] = obj(v)
		}
		for k, v := range obj(metrics["history"]) {
			for _, row := range arr(v) {
				a.history[k] = append(a.history[k], obj(row))
			}
		}
	}
	adoption := M{}
	durable := verifiedControlRecord(base)
	if len(durable) > 0 {
		adoption = clone(durable)
		adoption["time"] = now()
	}
	short := M{}
	_, controlStatErr := os.Stat(filepath.Join(base, "private", "control-state.json"))
	if len(adoption) == 0 && os.IsNotExist(controlStatErr) && readJSON(filepath.Join(base, "private", "go-adoption.json"), &short) == nil && now()-num(short["time"]) < 300 {
		adoption = short
	}
	if len(adoption) > 0 && time.Since(time.Unix(int64(num(adoption["time"])), 0)) < 5*time.Minute {
		if _, err := a.adoptControl(adoption); err != nil {
			a.recoveryIssue = err.Error()
			if !readonly && len(durable) > 0 && yes(durable["applied"]) && !captureMaintenanceActive(base) && str(durable["active"]) == str(a.cfg["selected"]) {
				a.startupControlID = fingerprint(durable)
			}
		}
	}
	if a.active == "" {
		if yes(a.cfg["enabled"]) && a.recoveryIssue == "" {
			a.recoveryIssue = "未找到可验证的 Xray 接管快照，未恢复接管"
		}
		a.active = "direct"
		if yes(a.components["warp"]) {
			a.active = "warp"
		}
	}
	var e error
	a.loadExitRuntime()
	a.logdb, e = openDB(filepath.Join(base, "operation-history.sqlite3"))
	if e != nil {
		cancel()
		return nil, e
	}
	_, e = a.logdb.Exec(`CREATE TABLE IF NOT EXISTS operations(id TEXT PRIMARY KEY,t REAL,level TEXT,action TEXT,status TEXT,message TEXT,details TEXT)`)
	if e != nil {
		return nil, e
	}
	if e = a.installLogReadState(); e != nil {
		return nil, e
	}
	a.loadLogRetention()
	if a.recoveryIssue != "" && !readonly {
		a.audit("proxy.startup", "接管恢复失败："+a.recoveryIssue+"；已保存的接管配置保留", false, nil)
	}
	a.histdb, e = openDB(filepath.Join(base, "latency-history.sqlite3"))
	if e != nil {
		return nil, e
	}
	for _, q := range []string{`CREATE TABLE IF NOT EXISTS samples(node TEXT,t REAL,latency REAL,PRIMARY KEY(node,t))`, `CREATE TABLE IF NOT EXISTS icmp_samples(node TEXT,t REAL,latency REAL,success REAL,sent INTEGER,received INTEGER,status TEXT,PRIMARY KEY(node,t))`} {
		if _, e = a.histdb.Exec(q); e != nil {
			return nil, e
		}
	}
	if e = installLatencyHistory(a.histdb); e != nil {
		return nil, e
	}
	prefs := M{}
	_ = readJSON(filepath.Join(base, "service-preferences.json"), &prefs)
	a.warpDisabled = yes(prefs["warp_manual_stop"])
	a.network = NewNetwork(a)
	a.host, e = NewHostMonitor(a)
	if e != nil {
		return nil, e
	}
	if _, e = a.histdb.Exec(qualitySchema); e != nil {
		return nil, e
	}
	if e = installBusinessHistory(a.histdb); e != nil {
		return nil, e
	}
	a.traffic, e = NewTraffic(a)
	if e != nil {
		return nil, e
	}
	if e = installHistoryUsage(a.histdb); e != nil {
		return nil, e
	}

	historyPath, err := filepath.Abs(filepath.Join(base, "latency-history.sqlite3"))
	if err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(historyPath)}
	// File URI paths require a leading slash before a Windows drive letter.
	if filepath.VolumeName(historyPath) != "" {
		uri.Path = "/" + uri.Path
	}
	uri.RawQuery = "mode=ro&_pragma=busy_timeout(2000)"
	a.historyReadDB, e = sql.Open("sqlite", uri.String())
	if e != nil {
		return nil, e
	}
	a.historyReadDB.SetMaxOpenConns(2)
	a.historyReadDB.SetMaxIdleConns(2)
	return a, nil
}

const historyQueryTimeout = 5 * time.Second

func (a *App) historyReader() *sql.DB {
	if a.historyReadDB != nil {
		return a.historyReadDB
	}
	return a.histdb
}

func openDB(path string) (*sql.DB, error) {
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return nil, e
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	_ = f.Close()
	db, e := sql.Open("sqlite", path)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	_, e = db.Exec("PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL;")
	return db, e
}
func (a *App) Close() {
	a.stopTopologyDiagnostic("管理服务关闭")
	a.cancel()
	if a.latencyDone != nil {
		<-a.latencyDone
	}
	a.stopMetricsWriter()
	if a.historyCleanupDone != nil {
		<-a.historyCleanupDone
	}
	if a.host != nil {
		a.host.close()
	}
	if a.traffic != nil {
		a.traffic.close()
	}
	if a.network != nil && !a.readonly {
		a.network.rollbackPending()
	}
	if a.logdb != nil {
		a.logdb.Close()
	}
	if a.historyReadDB != nil {
		a.historyReadDB.Close()
	}
	if a.histdb != nil {
		a.histdb.Close()
	}
}
func (a *App) persist() error {
	a.invalidateDNSPolicies()
	a.publicRulesMu.Lock()
	a.publicRules = nil
	a.publicRulesMu.Unlock()
	if err := writeJSON(filepath.Join(a.base, "config.json"), a.cfg); err != nil {
		return err
	}
	a.markDNSDirty()
	return nil
}
func (a *App) persistNative() error {
	return writeJSON(filepath.Join(a.base, "private", "nodes.json"), a.native)
}
func (a *App) writeMetrics() {
	a.mu.RLock()
	data := M{"results": copyMetricResults(a.results), "history": copyMetricHistory(a.history)}
	a.mu.RUnlock()
	_ = writeJSON(filepath.Join(a.base, "measurements.json"), data)
}
func (a *App) audit(action, message string, ok bool, details M, uiAction ...string) error {
	return a.auditWithID(id(), action, message, ok, details, uiAction...)
}
func (a *App) auditWithID(logID, action, message string, ok bool, details M, uiAction ...string) error {
	status, level := "success", "info"
	if !ok {
		status, level = "error", "error"
	}
	if details == nil {
		details = M{}
	}
	if actionID := uiActionID(uiAction...); actionID != "" {
		details = clone(details)
		details["ui_action"] = actionID
	}
	if str(details["result_status"]) == "partial" {
		status, level = "partial", "warning"
	}
	b, _ := json.Marshal(details)
	_, err := a.logdb.Exec("INSERT INTO operations(id,t,level,action,status,message,details) VALUES(?,?,?,?,?,?,?)", logID, now(), level, action, status, label(message), string(b))
	if err != nil {
		return err
	}
	_ = a.pruneLogs(false)
	return nil
}
func (a *App) operations(before, kind string, diagnosticKind ...string) M {
	q := "SELECT id,t,level,action,status,message,details," + logReadSQL + " FROM operations WHERE 1=1"
	args := []any{}
	if kind == "" {
		q += " AND (" + logScope("operations") + " OR " + legacyReapplySQL + ")"
	}
	if before != "" {
		q += " AND t<(SELECT t FROM operations WHERE id=?)"
		args = append(args, before)
	}
	if kind != "" {
		q += " AND action LIKE ?"
		args = append(args, kind+"%")
	}
	if len(diagnosticKind) > 0 {
		switch diagnosticKind[0] {
		case "firewall":
			q += " AND action='diagnostic.result' AND json_extract(details,'$.parameters.kind')='firewall'"
		case "path":
			q += " AND COALESCE(json_extract(details,'$.parameters.kind'),'') NOT IN ('firewall','dns')"
		case "dns":
			q += " AND action='diagnostic.result' AND json_extract(details,'$.parameters.kind')='dns'"
		}
	}
	q += " ORDER BY t DESC LIMIT 50"
	rows, e := a.logdb.Query(q, args...)
	items := []M{}
	if e == nil {
		defer rows.Close()
		for rows.Next() {
			var identity, level, action, status, message, details string
			var t float64
			var read bool
			if rows.Scan(&identity, &t, &level, &action, &status, &message, &details, &read) == nil {
				d := M{}
				_ = json.Unmarshal([]byte(details), &d)
				items = append(items, operationView(M{"id": identity, "time": t, "level": level, "action": action, "status": status, "message": message, "details": d, "read": operationLogAutoRead(action) || read}))
			}
		}
	}
	next := ""
	if len(items) == 50 {
		next = str(items[49]["id"])
	}
	return M{"items": items, "next": next}
}
func (a *App) operation(identity string) M {
	var t float64
	var level, action, status, message, details string
	var read bool
	e := a.logdb.QueryRow("SELECT t,level,action,status,message,details,"+logReadSQL+" FROM operations WHERE id=?", identity).Scan(&t, &level, &action, &status, &message, &details, &read)
	if e != nil {
		return nil
	}
	d := M{}
	_ = json.Unmarshal([]byte(details), &d)
	return operationView(M{"id": identity, "time": t, "level": level, "action": action, "status": status, "message": message, "details": d, "read": operationLogAutoRead(action) || read})
}
func (a *App) maintenance() {
	timer := time.NewTicker(time.Hour)
	defer timer.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-timer.C:
			_ = a.pruneLogs(true)
			if a.histdb != nil {
				_, _ = a.histdb.ExecContext(a.ctx, "DELETE FROM warp_quality WHERE t < ?", time.Now().Unix()-30*86400)
			}
		}
	}
}
func (a *App) publicNative() M {
	nodes, subs := []M{}, []M{}
	counts := map[string]int{}
	for _, v := range arr(a.native["nodes"]) {
		n := obj(v)
		row := M{}
		for _, k := range []string{"id", "name", "enabled", "priority", "subscription", "created", "updated"} {
			row[k] = n[k]
		}
		row["protocol"] = obj(n["outbound"])["type"]
		nodes = append(nodes, row)
		counts[str(n["subscription"])]++
	}
	for _, v := range arr(a.native["subscriptions"]) {
		s := obj(v)
		row := M{}
		for _, k := range []string{"id", "name", "auto_update", "interval", "created", "updated", "error"} {
			row[k] = s[k]
		}
		row["enabled"] = s["enabled"] != false
		// Subscription paths and queries may themselves be bearer credentials.
		if address, err := url.Parse(str(s["url"])); err == nil && address.Scheme == "https" && address.Hostname() != "" {
			origin := url.URL{Scheme: address.Scheme, Host: address.Host}
			row["url_display"] = origin.String()
			if (address.Path != "" && address.Path != "/") || address.RawQuery != "" || address.Fragment != "" || address.User != nil {
				row["url_display"] = origin.String() + "/…"
			}
		}
		row["created"] = first(s["created"], s["created_at"])
		row["count"] = counts[str(s["id"])]
		subs = append(subs, row)
	}
	return M{"nodes": nodes, "subscriptions": subs}
}
func (a *App) state() M {
	a.mu.RLock()
	defer a.mu.RUnlock()
	native := a.publicNative()
	nodes := []M{}
	scores := a.scores()
	connections := a.connections.counts()
	byID := make(map[string]M, len(arr(a.native["nodes"])))
	for _, v := range arr(a.native["nodes"]) {
		n := obj(v)
		byID[str(n["id"])] = n
	}
	lookup := map[string]M{}
	for _, s := range scores {
		lookup[str(s["id"])] = s
	}
	for _, v := range arr(a.cfg["endpoints"]) {
		e := obj(v)
		identity := str(e["id"])
		if identity == "warp" && !yes(a.components["warp"]) && a.active != identity || identity != "warp" && !yes(a.components["xray"]) && a.active != identity {
			continue
		}
		enabled := yes(e["enabled"]) && (identity != "warp" || !a.warpDisabled)
		m := a.results[identity]
		if m == nil {
			m = M{}
		}
		status := "待检测"
		if !enabled {
			status = "停用"
		} else if yes(m["ok"]) {
			status = "可用"
		} else if m["ok"] != nil {
			status = "不可用"
		}
		name, protocol, subscription := str(e["name"]), str(e["kind"]), any(nil)
		geo := M{}
		if n := byID[identity]; n != nil {
			name = str(n["name"])
			protocol = str(obj(n["outbound"])["type"])
			geo = a.entryGeo(str(obj(n["outbound"])["server"]))
			subscription = n["subscription"]
		}
		metrics := M{"latency_ms": m["latency"], "checked_at": m["time"], "bandwidth_kib_s": first(m["last_speed"], m["speed"]), "bandwidth_at": first(m["last_speed_time"], m["speed_time"]), "request_success_pct": lookup[identity]["success_pct"], "latency_average_ms": lookup[identity]["latency_average_ms"], "latency_average_samples": lookup[identity]["latency_average_samples"], "latency_average_window_minutes": lookup[identity]["latency_average_window_minutes"], "latency_average_min_samples": lookup[identity]["latency_average_min_samples"]}
		if a.connections != nil {
			module := "xray"
			if identity == "warp" {
				module = "warp"
			}
			summary := connections["module:"+module]
			if yes(summary["available"]) && !yes(summary["partial"]) && !yes(obj(summary["node_unavailable"])[identity]) {
				metrics["active_connections"] = num(connections[identity]["count"])
				metrics["active_connections_tcp"] = num(obj(connections[identity]["protocols"])["tcp"])
				metrics["active_connections_udp"] = num(obj(connections[identity]["protocols"])["udp"])
				metrics["connections_at"] = summary["time"]
			}
			metrics["connections_note"] = summary["note"]
		}
		for _, k := range []string{"icmp_success_pct", "icmp_average_ms", "packet_loss_at", "packet_loss_status", "packet_loss_pct", "packet_loss_ttl", "latency_probe_count", "latency_probe_successes", "latency_probe_samples"} {
			metrics[k] = copyValue(m[k])
		}
		nodes = append(nodes, M{"id": identity, "name": name, "protocol": protocol, "source": map[bool]string{true: "Xray-core", false: "WARP"}[identity != "warp"], "native": identity != "warp", "enabled": enabled, "priority": e["priority"], "subscription": subscription, "active": a.active == identity, "status": status, "metrics": metrics, "geo": geo, "score": lookup[identity]})
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		return num(obj(nodes[i]["score"])["score"]) > num(obj(nodes[j]["score"])["score"])
	})
	fallback := "direct"
	if yes(a.components["warp"]) && !yes(a.settings["proxy_paused"]) {
		fallback = "warp"
	}
	components := clone(a.components)
	components["komari_url"], components["komari_url_has_query"] = komariURLSummary(str(a.components["komari_url"]))
	settings := clone(a.settings)
	delete(settings, "warp_monitor") // Legacy migration input, not the live policy.
	return M{"capture": a.capturePublicStateLocked(), "dns_proxy": a.lanDNS.status(), "monitoring_items": a.monitorStateSnapshot(), "connection_monitor": M{"xray": connections["module:xray"], "warp": connections["module:warp"], "wireguard": connections["module:wireguard"]}, "version": Version, "backend": "Go", "frontend": "TypeScript/React", "read_only": a.readonly, "config": a.publicConfigLocked(), "nodes": nodes, "native": native, "scores": scores, "state": M{"active": a.active, "applied": a.applied, "last_switch": a.lastSwitch, "active_since": a.activeSince, "recovery_issue": a.recoveryIssue, "history": copyMetricHistory(a.history)}, "components": components, "manager_settings": settings, "icmp_policy": clone(a.icmp), "proxy": M{"enabled": a.applied, "host_exit": map[bool]string{true: a.active, false: fallback}[a.applied && yes(a.cfg["capture_host"])], "lan_exit": map[bool]string{true: a.active, false: fallback}[a.applied && yes(a.cfg["capture_lan"])], "route_profile": a.cfg["route_profile"]}}
}
func first(a, b any) any {
	if a != nil {
		return a
	}
	return b
}

func (a *App) Start() {
	a.started.Do(func() {
		a.startMetricsWriter()
		a.startRoutingWebhook()
		go a.runWarpSessions()
		go a.runTopologyExpiry()
		if !a.readonly && a.dnsControl == nil {
			if err := a.systemDNS.start(); err != nil {
				a.audit("dns.listener", "本地 DNS 策略监听启动失败", false, nil)
			}
		}
		if !a.readonly && a.dnsControl == nil {
			a.restoreWarpRoutingPolicy()
			if active, _ := a.warpHostTableExists(); active {
				_ = a.warpHostDNS.start()
				if mode, err := a.activeWarpLANDNSMode(); err == nil && mode != "client" {
					_ = a.warpLANDNS[mode].start()
				}
			}
		}
		if !a.readonly && a.dnsControl == nil && a.applied && (yes(a.cfg["capture_lan"]) || yes(a.cfg["capture_host"])) && yes(a.cfg["lan_dns_intercept"]) {
			_ = a.lanDNS.start()
		}
		a.refreshSnapshot()
		a.traffic.start()
		a.host.start()
		a.connections.start()
		a.historyCleanupDone = make(chan struct{})
		go a.runHistoryCleanup()
		go func() {
			t := time.NewTicker(time.Second)
			defer t.Stop()
			for {
				select {
				case <-a.ctx.Done():
					return
				case <-t.C:
					a.refreshCaptureAdoption()
				}
			}
		}()
		if !a.readonly {
			a.latencyDone = make(chan struct{})
			if a.startupControlID != "" {
				go a.retryStartupCapture()
			}
			go a.runLatencyRollups()
			go a.periodic()
			go a.icmpAutomatic()
			go a.wgMonitorLoop()
			go a.network.wgPeerMonitorLoop()
			go a.warpAutomatic()
			go a.warpMonitorLoop()
			go a.warpFeedLoop()
			go a.ruleSetLoop()
			go a.versionCheckLoop()
			go a.geoAutomatic()
			go a.maintenance()
			go func() {
				if captureMaintenanceActive(a.base) {
					return
				}
				if e := a.network.reconcile(); e != nil {
					a.audit("network.reconcile", "持久网络规则未全部恢复", false, nil)
				}
				a.network.restoreWarpCapture()
			}()
		}
	})
}
func (a *App) refreshSnapshot() { a.buildSnapshot(true) }

// No periodic full configuration/history copies without active readers.
func (a *App) buildSnapshot(force bool) {
	if !force && time.Since(time.UnixMilli(a.snapshotAt.Load())) < time.Second {
		return
	}
	a.snapshotMu.Lock()
	defer a.snapshotMu.Unlock()
	if !force && time.Since(time.UnixMilli(a.snapshotAt.Load())) < time.Second {
		return
	}
	b, e := json.Marshal(a.state())
	if e == nil {
		a.stateJSON.Store(&stateResponse{raw: b})
		a.snapshotAt.Store(time.Now().UnixMilli())
	}
}
