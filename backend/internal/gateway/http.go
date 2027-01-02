package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	urlpath "path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

func writeResponse(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	raw, err := json.Marshal(data)
	if err != nil {
		status = http.StatusInternalServerError
		raw = []byte(`{"error":"服务响应无法编码"}`)
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(raw)+1))
	w.Header().Set("X-Foxray-Response-Bytes", strconv.Itoa(len(raw)+1))
	w.WriteHeader(status)
	_, _ = w.Write(append(raw, '\n'))
}
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if recover() != nil {
			writeResponse(w, 500, M{"error": "服务请求未完成，状态保持，请查看操作记录"})
		}
	}()
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	host, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() && !ip.IsPrivate() {
		writeResponse(w, 403, M{"error": "仅允许受信任内网访问"})
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		if r.Method == http.MethodGet {
			a.getAPI(w, r)
			return
		}
		if r.Method != http.MethodPost {
			writeResponse(w, 405, M{"error": "方法不支持"})
			return
		}
		if captureMaintenanceActive(a.base) {
			writeResponse(w, 409, M{"error": "接管维护进行中，请稍后再修改配置"})
			return
		}
		previewOnly := r.URL.Path == "/api/network/dns/rewrite-check" || r.URL.Path == "/api/rulesets/simulate" || r.URL.Path == "/api/network/plan" || r.URL.Path == "/api/network/wireguard/keys" || r.URL.Path == "/api/nodes/import/preview"
		if a.readonly && !previewOnly {
			writeResponse(w, 409, M{"error": "当前为只读验证实例，未执行变更"})
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" {
			u, e := url.Parse(origin)
			if e != nil || u.Host != r.Host {
				writeResponse(w, 403, M{"error": "来源校验失败"})
				return
			}
		}
		requestHost := r.Host
		if h, _, e := net.SplitHostPort(r.Host); e == nil {
			requestHost = h
		}
		allowed := requestHost == "127.0.0.1" || requestHost == "localhost" || requestHost == "::1"
		if local, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
			localHost, _, err := net.SplitHostPort(local.String())
			requestIP, localIP := net.ParseIP(requestHost), net.ParseIP(localHost)
			allowed = allowed || err == nil && requestIP != nil && localIP != nil && !localIP.IsUnspecified() && requestIP.Equal(localIP)
		}
		for _, h := range strings.Split(os.Getenv("FOXRAY_ALLOWED_HOSTS"), ",") {
			allowed = allowed || h != "" && h == requestHost
		}
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		authorized, _ := r.Context().Value(managementAuthorizedKey{}).(bool)
		geoUpload := r.URL.Path == "/api/rulesets/geo-upload-preview" && media == "application/octet-stream"
		if (!allowed && !authorized) || (media != "application/json" && !geoUpload) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			writeResponse(w, 403, M{"error": "来源或内容类型无效"})
			return
		}
		if geoUpload {
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(geoDownloadTimeout))
			r.Body = http.MaxBytesReader(w, r.Body, geoMaxBytes)
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				writeResponse(w, 400, M{"error": "读取上传文件失败，文件最大 64 MiB，请重新上传"})
				return
			}
			filename := filepath.Base(strings.ReplaceAll(r.URL.Query().Get("filename"), "\\", "/"))
			if len(filename) > 160 || !strings.EqualFold(filepath.Ext(filename), ".dat") || strings.ContainsAny(filename, "\r\n\x00") {
				writeResponse(w, 400, M{"error": "请选择 GeoIP 或 GeoSite 的 .dat 文件"})
				return
			}
			result, err := a.geoStage(r.URL.Query().Get("kind"), "local-upload", filename, raw, "")
			if err != nil {
				writeResponse(w, 400, M{"error": err.Error()})
				return
			}
			writeResponse(w, 200, result)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16*1024*1024)
		var d M
		decoder := json.NewDecoder(r.Body)
		if decoder.Decode(&d) != nil || d == nil {
			writeResponse(w, 400, M{"error": "JSON 请求无效"})
			return
		}
		if r.URL.Path == "/api/config-backup/export" {
			if !localBackupRequest(r) {
				writeResponse(w, 403, M{"error": "请通过 SSH 隧道打开本机 FoXray 页面后导出"})
				return
			}
			a.exportConfigBackup(w, str(d["password"]), "")
			return
		}
		result, err := a.postAPI(r, d)
		if r.URL.Path != "/api/logs/read-state" && r.URL.Path != "/api/network/dns/rewrite-check" && r.URL.Path != "/api/rulesets/simulate" {
			a.display.invalidate()
		}
		if errors.Is(err, errTopologyConflict) {
			writeResponse(w, http.StatusConflict, M{"error": err.Error()})
			return
		}
		if err != nil {
			writeResponse(w, 400, M{"error": err.Error()})
			return
		}
		if r.URL.Path != "/api/network/dns/rewrite-check" && r.URL.Path != "/api/rulesets/simulate" && r.URL.Path != "/api/network/dns/cache" && r.URL.Path != "/api/manager/service" && r.URL.Path != "/api/manager/recover-control" && r.URL.Path != "/api/monitoring/topology" && r.URL.Path != "/api/monitoring/modules" && r.URL.Path != "/api/monitoring/items" {
			a.maintainControlState()
		}
		writeResponse(w, 200, result)
		return
	}
	path := urlpath.Clean(r.URL.Path)
	if strings.Contains(path, "..") || strings.HasPrefix(path, "/api") {
		writeResponse(w, 404, M{"error": "不存在"})
		return
	}
	if path == "/。" {
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	target := filepath.Join(a.ui, filepath.FromSlash(strings.TrimPrefix(path, "/")))
	if !regular(target) {
		if filepath.Ext(path) != "" || strings.HasPrefix(path, "/assets/") {
			writeResponse(w, http.StatusNotFound, M{"error": "静态资源不存在，请刷新页面"})
			return
		}
		target = filepath.Join(a.ui, "index.html")
	}
	if !regular(target) {
		writeResponse(w, 503, M{"error": "前端资源未安装"})
		return
	}
	if strings.HasPrefix(path, "/assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		extension := filepath.Ext(target)
		if slices.Contains([]string{".js", ".css"}, extension) && regular(target+".gz") {
			w.Header().Add("Vary", "Accept-Encoding")
			if acceptsGzip(r.Header.Get("Accept-Encoding")) && r.Header.Get("Range") == "" {
				if file, err := os.Open(target + ".gz"); err == nil {
					defer file.Close()
					if info, err := file.Stat(); err == nil {
						w.Header().Set("Content-Type", mime.TypeByExtension(extension))
						w.Header().Set("Content-Encoding", "gzip")
						http.ServeContent(w, r, filepath.Base(target), info.ModTime(), file)
						return
					}
				}
			}
		}
	} else {
		// ZIP timestamps may predate the browser's cached release. Always send
		// the current entry document rather than allowing a false 304 response.
		w.Header().Set("Cache-Control", "no-store")
		r = r.Clone(r.Context())
		r.Header.Del("If-Modified-Since")
		r.Header.Del("If-None-Match")
	}
	http.ServeFile(w, r, target)
}
func acceptsGzip(value string) bool {
	for _, encoding := range strings.Split(value, ",") {
		name, options, _ := strings.Cut(encoding, ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		quality, hasQuality := strings.CutPrefix(strings.TrimSpace(options), "q=")
		if !hasQuality {
			return true
		}
		q, err := strconv.ParseFloat(quality, 64)
		return err == nil && q > 0 && q <= 1
	}
	return false
}

func (a *App) getAPI(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if (r.URL.Path == "/api/network/dns/observations" || r.URL.Path == "/api/proxy/observations") && a.topologyQueryGate != nil {
		select {
		case a.topologyQueryGate <- struct{}{}:
			defer func() { <-a.topologyQueryGate }()
		default:
			writeResponse(w, http.StatusTooManyRequests, M{"error": "实时拓扑查询繁忙，请稍后重试", "retry_after_seconds": 1})
			return
		}
	}
	if heavyQuery(r.URL.Path, q.Get("scope")) && a.queryGate != nil {
		ctx, cancel := context.WithTimeout(r.Context(), historyQueryTimeout)
		defer cancel()
		r = r.WithContext(ctx)
		timer := time.NewTimer(1500 * time.Millisecond)
		defer timer.Stop()
		select {
		case a.queryGate <- struct{}{}:
			defer func() { <-a.queryGate }()
		case <-ctx.Done():
			writeResponse(w, 503, M{"error": "历史查询已中断", "complete": false})
			return
		case <-timer.C:
			w.Header().Set("Retry-After", "2")
			writeResponse(w, 429, M{"error": "历史查询繁忙，请稍后重试", "complete": false})
			return
		}
	}
	switch path := r.URL.Path; {
	case path == "/api/monitoring/revisions":
		writeResponse(w, 200, a.revisions.snapshot())
	case path == "/api/health":
		state := M{"ok": true, "version": Version, "backend": "Go"}
		if a.dnsControl != nil {
			ready := a.dnsControl.ready()
			state["dns_ready"] = ready
			if !ready {
				state["ok"] = false
				writeResponse(w, http.StatusServiceUnavailable, state)
				return
			}
		}
		writeResponse(w, 200, state)
	case path == "/api/modules":
		writeResponse(w, 200, a.moduleInventory())
	case path == "/api/migration/check" && a.readonly:
		writeResponse(w, 200, a.migrationCheck())
	case path == "/api/state":
		a.buildSnapshot(false)
		if snapshot := a.stateJSON.Load(); snapshot != nil {
			snapshot.write(w, r)
		} else {
			writeResponse(w, 200, a.state())
		}
	case path == "/api/tasks":
		a.jobs.mu.RLock()
		items := []M{}
		for _, j := range a.jobs.items {
			items = append(items, M{"id": j.ID, "log_id": j.LogID, "title": j.Title, "group": j.Group, "source": j.Source, "ui_action": j.UIAction, "status": j.Status, "message": j.Message, "started": j.Started, "finished": j.Finished, "details": append([]string{}, j.Details...)})
		}
		a.jobs.mu.RUnlock()
		if err := a.loadTaskReads(items); err != nil {
			writeResponse(w, 503, M{"error": "任务阅读状态暂不可读取"})
			return
		}
		writeResponse(w, 200, M{"tasks": items})
	case path == "/api/tasks/history":
		writeResponse(w, 200, a.taskCenterHistory(q.Get("before")))
	case path == "/api/logs/read-state":
		state, err := a.logReadState(r.Context())
		if err != nil {
			writeResponse(w, 503, M{"error": err.Error()})
		} else {
			writeResponse(w, 200, state)
		}
	case path == "/api/operations" || path == "/api/detection-logs":
		kind := ""
		if path == "/api/detection-logs" {
			kind = "probe."
		}
		writeResponse(w, 200, a.operations(q.Get("before"), kind))
	case strings.HasPrefix(path, "/api/operations/"):
		row := a.operation(strings.TrimPrefix(path, "/api/operations/"))
		if row == nil {
			writeResponse(w, 404, M{"error": "记录不存在或已清理"})
		} else {
			writeResponse(w, 200, row)
		}
	case path == "/api/latency-history":
		if q.Get("recent") == "1" {
			writeHistoryResponse(w, r, a.recentLatency(r.Context(), q))
		} else {
			writeHistoryResponse(w, r, a.latencyHistoryContext(r.Context(), q))
		}
	case path == "/api/switches":
		writeResponse(w, 200, a.switchLogs())
	case path == "/api/updates":
		writeResponse(w, 200, a.updatesSnapshot())
	case path == "/api/settings":
		a.mu.RLock()
		settings := clone(a.settings)
		a.mu.RUnlock()
		writeResponse(w, 200, M{"settings": settings, "version": Version, "update": a.updateStatus()})
	case path == "/api/icmp-policy":
		a.mu.RLock()
		policy := clone(a.icmp)
		a.mu.RUnlock()
		writeResponse(w, 200, policy)
	case path == "/api/manager/service":
		writeResponse(w, 200, a.managerServiceStatus())
	case path == "/api/services":
		summary := q.Get("summary") == "1"
		writeResponse(w, 200, a.display.get("services"+strconv.FormatBool(summary), 5*time.Second, func() M { return a.readServices(summary) }))
	case path == "/api/warp":
		writeResponse(w, 200, a.warp())
	case path == "/api/warp/candidate-feeds":
		writeResponse(w, 200, a.warpFeedView(q.Get("source")))
	case path == "/api/warp/host-mode":
		status := a.display.get("warp-host", 3*time.Second, func() M {
			active, err := a.warpHostTableExists()
			if err != nil {
				return M{"error": "无法读取主机接管状态"}
			}
			dnsActive, lanActive := false, false
			lanDNSMode := "client"
			if active {
				rules, _ := a.command(4, "", "nft", "list", "table", "ip", warpHostTable)
				lanActive = strings.Contains(rules, "chain lan_prerouting")
				lanDNSMode = warpLANDNSMode(rules)
				dnsActive = strings.Contains(rules, "chain dns_output") && yes(a.warpHostDNS.status()["ready"])
			}
			return M{"active": active, "dns_active": dnsActive, "lan_active": lanActive, "lan_dns_mode": lanDNSMode, "restore_on_start": a.network.ownedItem("warp-host", "capture") != nil}
		})
		if status["error"] != nil {
			writeResponse(w, 503, status)
			return
		}
		writeResponse(w, 200, status)
	case path == "/api/warp/quality":
		data, err := a.warpHistory(q.Get("protocol"), q.Get("endpoint"))
		if err != nil {
			writeResponse(w, 400, M{"error": "查询端点质量失败"})
			return
		}
		writeResponse(w, 200, data)
	case path == "/api/warp/scout":
		writeResponse(w, 200, a.warpScoutView())
	case path == "/api/config-backup":
		writeResponse(w, 200, M{"ready": !a.readonly && localBackupRequest(r)})
	case path == "/api/backups":
		writeResponse(w, 200, M{"items": a.backups(), "limit": 10})
	case path == "/api/bypass":
		writeResponse(w, 200, a.bypassStatus())
	case path == "/api/diagnostics/result":
		writeResponse(w, 200, a.diagnosticResult(q.Get("job")))
	case path == "/api/diagnostics/history":
		writeResponse(w, 200, a.diagnosticHistory(q.Get("before"), q.Get("kind")))
	case path == "/api/diagnostics/dns/context":
		writeResponse(w, 200, M{"topology": currentTopology(), "interfaces": a.network.Interfaces()})
	case path == "/api/network/plans":
		writeResponse(w, 200, M{"plans": a.network.Plans(), "server_time": now()})
	case path == "/api/time":
		endpoint := q.Get("server")
		if endpoint == "" {
			endpoint = str(a.presentationPolicy()["clock_server"])
		}
		writeResponse(w, 200, displayTime(q.Get("source"), endpoint))
	case path == "/api/system":
		writeResponse(w, 200, a.host.snapshot())
	case path == "/api/system/processes":
		metric := q.Get("metric")
		if metric != "cpu" && metric != "memory" {
			writeResponse(w, http.StatusBadRequest, M{"error": "进程指标无效"})
			return
		}
		items, err := hostTopProcesses(r.Context(), metric)
		if err != nil {
			writeResponse(w, http.StatusServiceUnavailable, M{"error": "进程统计暂不可用，请稍后重试"})
			return
		}
		writeResponse(w, http.StatusOK, M{"items": items})
	case path == "/api/system/service-memory":
		hours := 168.
		if raw := strings.TrimSpace(q.Get("hours")); raw != "" {
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil || v < 1 || v > 720 {
				writeResponse(w, http.StatusBadRequest, M{"error": "时间范围无效（允许 1–720 小时）"})
				return
			}
			hours = v
		}
		report, err := a.host.serviceMemoryReport(r.Context(), hours)
		if err != nil {
			writeResponse(w, http.StatusServiceUnavailable, M{"error": "服务内存统计暂不可用，请稍后重试"})
			return
		}
		writeResponse(w, http.StatusOK, report)
	case path == "/api/system/history":
		writeHistoryResponse(w, r, a.host.historyContext(r.Context(), q))
	case path == "/api/rulesets/resources":
		writeResponse(w, 200, a.resourceView(q))
	case path == "/api/rulesets/subscriptions":
		writeResponse(w, 200, a.subscriptionStatus())
	case path == "/api/rulesets/geo":
		writeResponse(w, 200, a.geoViewQuery(q))
	case path == "/api/rulesets/geo-download-status":
		writeResponse(w, 200, a.geoDownloadStatus(q.Get("kind"), q.Get("id")))
	case path == "/api/rulesets/system-targets":
		if q.Get("kind") == "ip" {
			writeResponse(w, 200, M{"items": captureExclusions(q.Get("profile"))})
		} else {
			writeResponse(w, 200, M{"items": privateDomainTargets})
		}
	case path == "/api/rulesets/targets":
		writeResponse(w, 200, a.ruleTargets(q.Get("ref")))
	case path == "/api/rulesets/builtin":
		writeResponse(w, 200, a.builtinRuleView(q))
	case path == "/api/network/dns/cache":
		page, _ := strconv.Atoi(q.Get("page"))
		result, err := a.cacheOperation(r.Context(), dnsCacheRequest{Action: "list", Scope: q.Get("scope"), Search: q.Get("q"), Page: page})
		if err != nil {
			writeResponse(w, 400, M{"error": err.Error()})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeResponse(w, 200, result)
	case path == "/api/network/dns/upstreams":
		writeResponse(w, 200, a.display.get("dns", 5*time.Second, a.network.DNSUpstreams))
	case path == "/api/network/dns/observations":
		if err := validateObservationQuery(q, dnsObservationFields); err != nil {
			writeResponse(w, 400, M{"error": err.Error()})
			return
		}
		writeResponse(w, 200, a.dnsObservations.view(q))
	case path == "/api/proxy/observations":
		if err := validateObservationQuery(q, proxyObservationFields); err != nil {
			writeResponse(w, 400, M{"error": err.Error()})
			return
		}
		writeResponse(w, 200, a.proxyObservationView(q))
	case strings.HasPrefix(path, "/api/proxy/observations/"):
		row := a.proxyObservations.detail(strings.TrimPrefix(path, "/api/proxy/observations/"))
		if row == nil {
			writeResponse(w, 404, M{"error": "连接记录已过期或被淘汰"})
		} else {
			writeResponse(w, 200, row)
		}
	case strings.HasPrefix(path, "/api/network/dns/observations/"):
		row := a.dnsObservations.detail(strings.TrimPrefix(path, "/api/network/dns/observations/"))
		if row == nil {
			writeResponse(w, 404, M{"error": "查询记录已过期或被淘汰"})
		} else {
			writeResponse(w, 200, row)
		}
	case path == "/api/network/dns":
		writeResponse(w, 200, a.network.DNSView(q.Get("scope"), q.Get("interface")))
	case path == "/api/connections/business-history":
		writeHistoryResponse(w, r, a.connections.businessHistoryContext(r.Context(), q))
	case path == "/api/connections/history":
		writeHistoryResponse(w, r, a.connections.historyContext(r.Context(), q))
	case path == "/api/connections":
		writeHistoryResponse(w, r, a.connections.queryContext(r.Context(), q))
	case path == "/api/connections/history-detail":
		writeResponse(w, 200, a.connections.historicalConnectionDetail(r.Context(), q.Get("module"), q.Get("id")))
	case path == "/api/traffic":
		writeResponse(w, 200, a.traffic.snapshot())
	case path == "/api/traffic/policy":
		if q.Get("module") != "" {
			writeResponse(w, 200, a.traffic.moduleSnapshot(q.Get("module")))
		} else {
			writeResponse(w, 200, a.traffic.policySnapshot())
		}
	case path == "/api/wireguard/monitor-policy":
		writeResponse(w, 200, a.wgMonitorPolicy())
	case path == "/api/warp/monitor-policy":
		writeResponse(w, 200, a.warpMonitorPolicy())
	case path == "/api/monitoring/retention":
		writeResponse(w, 200, a.latencyRetention(q.Get("module")))
	case path == "/api/logs/retention":
		writeResponse(w, 200, a.logRetentionView())
	case path == "/api/monitoring/data-policy":
		writeResponse(w, 200, a.monitorDataView(q.Get("module"), q.Get("kind")))
	case path == "/api/monitoring/history-policy":
		writeResponse(w, 200, a.historyIntervalsView(q.Get("module")))
	case path == "/api/monitoring/probe-intervals":
		writeResponse(w, 200, a.probeIntervals(q.Get("module")))
	case path == "/api/monitoring/items":
		writeResponse(w, 200, a.publicMonitorItems())
	case path == "/api/monitoring/modules":
		writeResponse(w, 200, a.monitorModules())
	case path == "/api/monitoring/topology":
		writeResponse(w, 200, topologyView(a.monitorItemsSnapshot()))
	case path == "/api/monitoring/topology/diagnostic":
		writeResponse(w, 200, a.topologyDiagnosticView())
	case path == "/api/connections/host":
		a.connections.mu.RLock()
		value := clone(obj(a.connections.currentSummaries()["host"]))
		if value["time"] == nil {
			value["time"] = a.connections.at
		}
		a.connections.mu.RUnlock()
		writeResponse(w, 200, value)
	case path == "/api/monitoring/presentation":
		writeResponse(w, 200, a.presentationPolicy())
	case path == "/api/monitoring/display":
		writeResponse(w, 200, a.displayPolicy())
	case path == "/api/probe/policy":
		writeResponse(w, 200, a.probePolicySnapshot())
	case path == "/api/traffic/history-policy":
		writeResponse(w, 200, a.traffic.historyPolicySnapshot(q.Get("module")))
	case path == "/api/traffic/history":
		writeHistoryResponse(w, r, a.traffic.historyContext(r.Context(), q))
	case path == "/api/network/firewall/diagnosis":
		result, err := a.network.FirewallDiagnosis(r.Context(), q)
		if err != nil {
			writeResponse(w, 400, M{"error": err.Error()})
			return
		}
		writeResponse(w, 200, result)
	case path == "/api/network/firewall/service":
		writeResponse(w, 200, a.network.FirewallServiceState(q.Get("driver")))
	case path == "/api/network/firewall/origins":
		writeResponse(w, 200, a.network.FirewallOrigins(r.Context()))
	case path == "/api/network/firewall/cross-zone":
		writeResponse(w, 200, a.network.CrossZoneSnapshot(r.Context()))
	case path == "/api/network/firewall":
		writeResponse(w, 200, a.network.FirewallView(q.Get("driver"), q.Get("zone"), r.Context()))
	case path == "/api/network/interfaces":
		snapshot := a.network.InterfaceSnapshot()
		if q.Get("view") == "xray-bypass" {
			snapshot["automatic_bypass_interfaces"] = a.vpnDevices()
		}
		writeResponse(w, 200, snapshot)
	case path == "/api/network/wireguard/client-template":
		profile, e := readWG(q.Get("name"))
		if e != nil {
			writeResponse(w, 400, M{"error": e.Error()})
			return
		}
		peer, _ := strconv.Atoi(q.Get("peer"))
		template, e := profile.clientTemplate(peer)
		if e != nil {
			writeResponse(w, 400, M{"error": e.Error()})
		} else {
			writeResponse(w, 200, M{"template": template})
		}
	case path == "/api/network/wireguard/profile":
		profile, e := readWG(q.Get("name"))
		if e != nil {
			writeResponse(w, 400, M{"error": e.Error()})
		} else {
			writeResponse(w, 200, profile)
		}
	case strings.HasPrefix(path, "/api/network/"):
		kind := strings.TrimPrefix(path, "/api/network/")
		if kind != "wireguard" && kind != "routes" && kind != "rules" && kind != "firewall" {
			writeResponse(w, 404, M{"error": "模块不存在"})
			return
		}
		writeResponse(w, 200, a.network.Snapshot(kind))
	default:
		writeResponse(w, 404, M{"error": "接口不存在"})
	}
}
func (a *App) postAPI(r *http.Request, d M) (any, error) {
	uiAction := uiActionID(r.Header.Get("X-Foxray-UI-Action"))
	if e := a.moduleRequestAllowed(r.URL.Path, d); e != nil {
		return nil, e
	}
	if r.URL.Path == "/api/modules/komari-check" || (r.URL.Path == "/api/modules" && str(d["module"]) == "komari") {
		if _, hasQuery := komariURLSummary(str(d["url"])); hasQuery {
			signedIn, _ := r.Context().Value(managementSignedInKey{}).(bool)
			if !signedIn || r.TLS == nil {
				return nil, errors.New("请通过 HTTPS 登录 FoXray 后提交带认证参数的 Komari URL")
			}
		}
	}
	switch r.URL.Path {
	case "/api/logs/read-state":
		return a.saveLogReadState(r.Context(), d)
	case "/api/network/dns/cache":
		action := str(d["action"])
		if action != "clear" && action != "delete" {
			return nil, errors.New("无效缓存操作")
		}
		return a.cacheOperation(r.Context(), dnsCacheRequest{Action: action, Scope: str(d["scope"]), ID: str(d["id"])})
	case "/api/network/dns/rewrite-check":
		return checkDNSRewriteSources(d)
	case "/api/network/dns/policy":
		for key := range d {
			if key != "dns_direct_servers" && key != "dns_proxy_servers" && key != "dns_rewrites" && key != "dns_private_upstreams" && key != "dns_upstream_transport" && key != "dns_direct_fallback" {
				return nil, errors.New("DNS 上游配置包含未知字段")
			}
		}
		err := a.saveXraySettings(d, uiAction)
		return M{"ok": err == nil}, err
	case "/api/network/dns/test":
		return a.testDNSUpstream(r.Context(), d)
	case "/api/modules":
		name := str(d["module"])
		if name != "xray" && name != "warp" && name != "wireguard" && name != "komari" {
			return nil, errors.New("模块名称无效")
		}
		if _, ok := d["enabled"].(bool); !ok {
			return nil, errors.New("模块启用状态必须为布尔值")
		}
		if str(d["module"]) == "komari" && str(d["url"]) == "" {
			a.mu.RLock()
			d["url"] = a.components["komari_url"]
			a.mu.RUnlock()
			if str(d["url"]) == "" {
				host, _, _ := net.SplitHostPort(r.Host)
				if host == "" {
					host = r.Host
				}
				d["url"] = "http://" + net.JoinHostPort(host, "25774") + "/"
			}
		}
		identity, e := a.submitUI(uiAction, str(d["module"])+" 模块", "module.settings", func(ctx context.Context, j *Job) error { return a.changeModule(ctx, j, d) })
		return M{"ok": e == nil, "id": identity}, e
	case "/api/modules/komari-check":
		address := str(d["url"])
		if address == "" {
			a.mu.RLock()
			address = str(a.components["komari_url"])
			a.mu.RUnlock()
		}
		if address == "" {
			host, _, _ := net.SplitHostPort(r.Host)
			if host == "" {
				host = r.Host
			}
			address = "http://" + net.JoinHostPort(host, "25774") + "/"
		}
		result, err := probeKomari(r.Context(), address)
		if err == nil {
			result["url"], result["url_has_query"] = komariURLSummary(str(result["url"]))
		}
		return result, err
	case "/api/system/policy":
		e := a.host.configure(d)
		if e == nil {
			a.audit("monitor.settings", "主机监控设置已更新", true, nil, uiAction)
		}
		return M{"ok": e == nil}, e
	case "/api/traffic/enable":
		identity, e := a.submitUI(uiAction, "出口流量统计设置", "traffic", func(ctx context.Context, j *Job) error { return a.enableTraffic(ctx, j, yes(d["enabled"])) })
		return M{"ok": e == nil, "id": identity}, e
	case "/api/traffic/policy":
		var err error
		if r.URL.Query().Get("module") != "" {
			err = a.traffic.configureModule(r.URL.Query().Get("module"), d)
		} else {
			err = a.traffic.configure(d)
		}
		a.audit("monitor.traffic.policy", "流量监控设置已更新", err == nil, nil, uiAction)
		return M{"ok": err == nil}, err
	case "/api/probe/policy":
		err := a.configureProbePolicy(d)
		a.audit("monitor.probe.policy", "节点检测设置已更新", err == nil, nil, uiAction)
		return M{"ok": err == nil}, err
	case "/api/tasks/cancel":
		a.jobs.mu.Lock()
		defer a.jobs.mu.Unlock()
		for _, j := range a.jobs.items {
			if j.ID == str(d["id"]) && j.Status == "running" {
				j.cancel()
				return M{"ok": true}, nil
			}
		}
		return nil, errors.New("运行任务不存在")
	case "/api/wireguard/monitor-policy":
		const action = "monitor.wireguard.icmp.policy"
		if err := a.saveWGMonitor(d); err != nil {
			a.audit(action, "WireGuard ICMP 探测设置保存失败", false, M{"error": err.Error()}, uiAction)
			return nil, err
		}
		failedInterfaces := []string{}
		for key, value := range obj(d["peer_targets"]) {
			if str(obj(value)["recognition_error"]) != "" {
				name, _, _ := strings.Cut(key, "|")
				failedInterfaces = append(failedInterfaces, name)
			}
		}
		failed := len(failedInterfaces)
		if failed > 0 {
			slices.Sort(failedInterfaces)
			a.audit(action, "WireGuard ICMP 探测设置已保存，部分 Peer 自动识别失败", true, M{
				"result_status": "partial", "failed_peers": failed, "failed_interfaces": failedInterfaces,
			}, uiAction)
			return M{"ok": true, "message": fmt.Sprintf("设置已保存，%d 个 Peer 自动识别失败，请查看对端隧道 IP 列。", failed)}, nil
		}
		a.audit(action, "WireGuard ICMP 探测设置已保存", true, nil, uiAction)
		return M{"ok": true}, nil
	case "/api/proxy/pause":
		identity, e := a.submitUI(uiAction, "断开代理", "proxy.pause", func(ctx context.Context, j *Job) error {
			a.mutate.Lock()
			defer a.mutate.Unlock()
			a.mu.RLock()
			currentWarp := a.active == "warp" && !a.applied
			a.mu.RUnlock()
			if currentWarp && a.moduleEnabled("warp") && yes(a.warp()["connected"]) {
				if err := a.serviceAction(ctx, j, "warp", "disconnect", M{}); err != nil {
					return err
				}
			}
			if err := a.proxyControlLocked(M{"enabled": false}, uiAction); err != nil {
				return err
			}
			if !currentWarp && a.moduleEnabled("xray") {
				if _, err := a.command(12, "", "systemctl", "stop", "foxray-engine"); err != nil {
					return err
				}
			}
			a.mu.Lock()
			if currentWarp || !yes(a.components["warp"]) {
				a.active = "direct"
			}
			a.settings["proxy_paused"] = currentWarp
			err := a.persist()
			if err == nil {
				err = writeJSON(filepath.Join(a.base, "manager-settings.json"), a.settings)
			}
			a.mu.Unlock()
			a.audit("proxy.pause", "已临时断开代理", err == nil, M{}, uiAction)
			return err
		})
		return M{"ok": e == nil, "id": identity}, e
	case "/api/proxy":
		identity, e := a.submitUI(uiAction, "Xray 代理模式", "proxy", func(ctx context.Context, j *Job) error {
			a.stage(j, "校验配置与 VPN 排除范围")
			return a.proxyControl(d, uiAction)
		})
		return M{"ok": e == nil, "id": identity}, e
	case "/api/rulesets/simulate":
		return a.simulateRoute(d)
	case "/api/rulesets/import-preview":
		raw, err := downloadPublicFeed(r.Context(), strings.TrimSpace(str(d["source"])), 2048)
		if err != nil {
			return nil, err
		}
		if !json.Valid([]byte(raw)) {
			return nil, errors.New("规则源未返回有效 JSON")
		}
		return M{"json": raw}, nil
	case "/api/rulesets/resources":
		return a.updateResource(r.Context(), d, false, uiAction)
	case "/api/rulesets/feed-preview":
		return a.previewFeed(r.Context(), d)
	case "/api/rulesets/geo-schedule":
		err := a.setGeoHours(d, uiAction)
		return M{"ok": err == nil}, err
	case "/api/rulesets/geo-strategy":
		strategy := str(d["strategy"])
		if strategy != "AsIs" && strategy != "IPOnDemand" && strategy != "IPIfNonMatch" {
			return nil, errors.New("GeoIP 域名解析策略无效")
		}
		err := a.saveXraySettings(M{"geo_strategy": strategy}, uiAction)
		return M{"ok": err == nil}, err
	case "/api/rulesets/geo-preview":
		return a.geoPreview(r.Context(), d)
	case "/api/rulesets/geo-download-preview":
		return a.geoDownload(d, uiAction)
	case "/api/rulesets/geo-apply":
		err := a.geoApply(d, uiAction)
		return M{"ok": err == nil}, err
	case "/api/rulesets/update-preview":
		return a.previewRuleSetUpdate(r.Context(), d)
	case "/api/rulesets/update":
		identity, e := a.submitUI(uiAction, "更新规则集", "rules.update", func(ctx context.Context, j *Job) error { return a.updateRuleSet(ctx, j, str(d["id"])) })
		return M{"ok": e == nil, "id": identity}, e
	case "/api/config":
		delete(d, "geo_strategy")
		if _, exists := d["geo_library"]; exists {
			return nil, errors.New("请通过共享规则库管理入口更新")
		}
		err := a.saveXraySettings(d, uiAction)
		return M{"ok": err == nil}, err
	case "/api/native/activate":
		identity := str(d["id"])
		a.mu.RLock()
		c := clone(a.cfg)
		a.mu.RUnlock()
		if identity == "warp" {
			if a.applied {
				return nil, errors.New("Xray 优先级高于 WARP；管理隧道不会切换当前 Xray 出口")
			}
			j, e := a.submitUI(uiAction, "激活 WARP", "node.switch", func(ctx context.Context, job *Job) error {
				if err := a.serviceAction(ctx, job, "warp", "connect", M{}); err != nil {
					return err
				}
				return a.proxyControl(M{"enabled": false}, uiAction)
			})
			return M{"ok": e == nil, "id": j}, e
		}
		c["selected"], c["enabled"], c["mode"] = identity, true, "manual"
		j, e := a.submitUI(uiAction, "节点切换", "node.switch", func(ctx context.Context, job *Job) error {
			a.stage(job, "切换出口并验证路由")
			return a.proxyControl(c, uiAction)
		})
		return M{"ok": e == nil, "id": j}, e
	case "/api/probe", "/api/speed":
		speed := r.URL.Path == "/api/speed"
		ids := []string{}
		for _, v := range arr(d["ids"]) {
			ids = append(ids, str(v))
		}
		title := map[bool]string{true: "节点带宽测速", false: "节点真连接检测"}[speed]
		if len(ids) == 1 && ids[0] == "warp" {
			title = map[bool]string{true: "WARP 带宽测速", false: "WARP 真连接检测"}[speed]
		}
		j, e := a.submitUI(uiAction, title, map[bool]string{true: "probe.speed", false: "probe.latency"}[speed], func(ctx context.Context, j *Job) error { return a.detect(ctx, j, speed, ids) })
		return M{"ok": e == nil, "id": j}, e
	case "/api/native/node", "/api/native/batch", "/api/native/view", "/api/native/config":
		return a.nodeAction(r.URL.Path, d, uiAction)
	case "/api/nodes/import/preview":
		return a.importPreview(d)
	case "/api/nodes/import/commit":
		return a.importCommit(d, uiAction)
	case "/api/native/subscription":
		return a.subscriptionAction(d, uiAction)
	case "/api/subscriptions/batch":
		if str(d["operation"]) != "update" {
			return a.subscriptionBatch(d, uiAction)
		}
		j, e := a.submitUI(uiAction, "批量更新订阅", "subscription.update", func(ctx context.Context, j *Job) error { return a.updateSubscriptions(ctx, j, d) })
		return M{"ok": e == nil, "id": j}, e
	case "/api/subscriptions/update":
		identity := str(d["id"])
		j, e := a.submitUI(uiAction, "更新订阅", "subscription.update", func(ctx context.Context, j *Job) error {
			return a.updateSubscription(ctx, j, identity, str(d["conflict_policy"]))
		})
		return M{"ok": e == nil, "id": j}, e
	case "/api/manager/service":
		return a.managerServiceAction(d, uiAction)
	case "/api/services/action":
		service, action := str(d["service"]), str(d["action"])
		j, e := a.submitUI(uiAction, "服务操作 · "+service, "service."+action, func(ctx context.Context, j *Job) error { return a.serviceAction(ctx, j, service, action, d) })
		return M{"ok": e == nil, "id": j}, e
	case "/api/monitoring/retention":
		err := a.saveLatencyRetention(d, r.URL.Query().Get("module"))
		return M{"ok": err == nil}, err
	case "/api/warp/monitor-policy":
		err := a.saveWarpMonitor(d)
		return M{"ok": err == nil}, err
	case "/api/logs/retention":
		err := a.saveLogRetention(r.URL.Query().Get("kind"), d)
		return M{"ok": err == nil}, err
	case "/api/monitoring/data-policy":
		err := a.saveMonitorData(r.URL.Query().Get("module"), r.URL.Query().Get("kind"), d)
		if err == nil && (r.URL.Query().Get("module") == "all" || r.URL.Query().Get("kind") == "latency") {
			a.cleanupLatencySize()
		}
		return M{"ok": err == nil}, err
	case "/api/monitoring/history-policy":
		err := a.saveHistoryIntervals(r.URL.Query().Get("module"), d)
		return M{"ok": err == nil}, err
	case "/api/monitoring/probe-intervals":
		err := a.saveProbeIntervals(r.URL.Query().Get("module"), d, uiAction)
		return M{"ok": err == nil}, err
	case "/api/monitoring/items":
		err := a.saveMonitorItems(r.URL.Query().Get("module"), d)
		return M{"ok": err == nil}, err
	case "/api/monitoring/modules":
		err := a.saveMonitorModules(d)
		return M{"ok": err == nil}, err
	case "/api/monitoring/topology":
		return a.saveLiveTopology(d)
	case "/api/monitoring/topology/diagnostic":
		if action := str(d["action"]); action == "stop" {
			return a.stopTopologyDiagnostic("用户手动结束临时排障采集"), nil
		}
		minutes, err := integer(d["minutes"], 15, 60)
		if err != nil || (minutes != 15 && minutes != 30 && minutes != 60) {
			return nil, errors.New("临时排障时长只能是 15、30 或 60 分钟")
		}
		return a.startTopologyDiagnostic(minutes)
	case "/api/monitoring/presentation":
		err := a.savePresentation(d)
		return M{"ok": err == nil}, err
	case "/api/traffic/history-policy":
		err := a.traffic.saveHistoryPolicy(r.URL.Query().Get("module"), d)
		return M{"ok": err == nil}, err
	case "/api/monitoring/display":
		if module := r.URL.Query().Get("module"); module != "" {
			err := a.saveServiceTrafficWindow(module, d)
			return M{"ok": err == nil}, err
		}
		err := a.saveDisplayPolicy(d)
		return M{"ok": err == nil}, err
	case "/api/settings":
		for key := range d {
			if key != "log_retention_days" && key != "measurement_retention_days" && key != "log_max_rows" {
				return nil, errors.New("管理设置包含不支持字段")
			}
		}
		for _, field := range []string{"log_retention_days", "measurement_retention_days"} {
			if _, e := integer(d[field], 1, 365); e != nil {
				return nil, e
			}
		}
		if _, e := integer(d["log_max_rows"], 100, 100000); e != nil {
			return nil, e
		}
		a.mu.Lock()
		for k, v := range d {
			a.settings[k] = v
		}
		e := writeJSON(filepath.Join(a.base, "manager-settings.json"), a.settings)
		a.mu.Unlock()
		a.audit("settings.updated", "管理设置已保存", e == nil, nil, uiAction)
		return M{"ok": e == nil}, e
	case "/api/updates/upgrade":
		service := str(d["service"])
		if !validUpdateService(service) || !yes(d["confirmed"]) {
			return nil, errors.New("请确认所选模块的版本更新")
		}
		id, err := a.submitUI(uiAction, "版本更新 · "+service, "version.upgrade."+service, func(ctx context.Context, j *Job) error {
			return a.upgradeServiceVersion(ctx, j, service, str(d["version"]))
		})
		return M{"ok": err == nil, "id": id}, err
	case "/api/manager/recover-control":
		err := a.recoverControl(d, uiAction)
		return M{"ok": err == nil}, err
	case "/api/updates/policy":
		err := a.saveVersionCheckPolicy(d)
		return M{"ok": err == nil}, err
	case "/api/updates/check":
		service := str(d["service"])
		if !validUpdateService(service) {
			return nil, errors.New("更新模块无效")
		}
		j, e := a.submitUI(uiAction, "版本检查 · "+service, "version.check."+service, func(ctx context.Context, j *Job) error { return a.checkServiceVersion(ctx, j, service) })
		return M{"ok": e == nil, "id": j}, e
	case "/api/settings/check-update":
		j, e := a.submitUI(uiAction, "版本更新检查", "version.check", func(ctx context.Context, j *Job) error { return a.checkUpdate(ctx, j) })
		return M{"ok": e == nil, "id": j}, e
	case "/api/icmp-policy":
		err := a.saveXraySettings(M{"icmp_policy": d}, uiAction)
		return M{"ok": err == nil}, err

	case "/api/backups/create":
		name := str(d["name"])
		j, e := a.submitUI(uiAction, "创建节点与订阅备份", "backup.create", func(ctx context.Context, j *Job) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			a.mutate.Lock()
			defer a.mutate.Unlock()
			if err := ctx.Err(); err != nil {
				return err
			}
			row, err := a.createBackup(name, "manual")
			if err != nil {
				return errors.New("无法保存节点与订阅备份，请检查备份目录权限和可用空间")
			}
			a.stage(j, fmt.Sprintf("已创建备份「%s」。", str(row["name"])))
			return nil
		})
		return M{"ok": e == nil, "id": j}, e
	case "/api/backups/delete":
		message, err := a.deleteBackup(str(d["id"]), uiAction)
		return M{"ok": err == nil, "message": message}, err
	case "/api/backups/restore":
		j, e := a.submitUI(uiAction, "恢复节点与订阅", "backup.restore", func(ctx context.Context, j *Job) error { return a.restoreBackup(str(d["id"]), uiAction) })
		return M{"ok": e == nil, "id": j}, e
	case "/api/warp/candidate-feeds":
		source := r.URL.Query().Get("source")
		if source != "" && source != "online" && source != "bestcf" {
			return nil, errors.New("候选来源无效")
		}
		if str(d["operation"]) == "refresh" {
			job, err := a.submitUI(uiAction, "更新 WARP 候选清单", "warp.feeds", func(ctx context.Context, _ *Job) error { return a.refreshWarpFeeds(ctx, source, false) })
			return M{"id": job}, err
		}
		err := a.saveWarpFeeds(source, d)
		return M{"ok": err == nil}, err
	case "/api/warp/action", "/api/warp/scout", "/api/warp/policy":
		return a.warpAction(r.URL.Path, d, uiAction)
	case "/api/diagnostics":
		title := "目标路径诊断"
		if str(d["kind"]) == "firewall" {
			title = "防火墙规则诊断"
		} else if str(d["kind"]) == "dns" {
			title = "DNS诊断"
		}
		j, e := a.submitUI(uiAction, title, "diagnostic.run", func(ctx context.Context, j *Job) error { return a.diagnose(ctx, j, d) })
		return M{"ok": e == nil, "id": j}, e
	case "/api/diagnostics/replay":
		params := a.diagnosticParams(str(d["id"]))
		if len(params) == 0 {
			return nil, errors.New("历史诊断参数不存在")
		}
		j, e := a.submitUI(uiAction, "重新执行历史诊断", "diagnostic.run", func(ctx context.Context, j *Job) error { return a.diagnose(ctx, j, params) })
		return M{"ok": e == nil, "id": j}, e
	case "/api/network/wireguard/test-interface-probe":
		return a.network.testWGInterfaceProbe(r.Context(), str(d["name"]), str(d["target"]))
	case "/api/network/wireguard/test-peer-probe":
		return a.network.testWGPeerProbe(r.Context(), str(d["name"]), str(d["public_key"]), str(d["target"]))
	case "/api/network/wireguard/protection":
		result, err := a.network.setWireGuardProtection(d)
		if err == nil {
			a.audit("wireguard.protection", "修改 WireGuard 接口保护", true, result, uiAction)
		}
		return result, err
	case "/api/network/wireguard/keys":
		return a.newWGKey(str(d["name"]))
	case "/api/network/plan":
		return a.network.Preview(d)
	case "/api/network/apply":
		j, e := a.submitUI(uiAction, "应用网络变更", "network.apply", func(ctx context.Context, j *Job) error {
			a.stage(j, "校验变更并创建独立回退任务")
			e := a.network.ApplyProgress(ctx, str(d["id"]), func(message string) {
				a.stage(j, message)
				a.jobDetail(j, message)
			})
			if e == nil {
				a.stage(j, "变更已应用，请在期限内确认网络正常")
			}
			return e
		})
		return M{"ok": e == nil, "id": j}, e
	case "/api/network/confirm":
		e := a.network.Confirm(str(d["id"]), uiAction)
		return M{"ok": e == nil}, e
	case "/api/network/rollback":
		a.network.mu.Lock()
		defer a.network.mu.Unlock()
		p := a.network.plans[str(d["id"])]
		if p == nil || p.Status != "awaiting_confirmation" {
			return nil, errors.New("无待回退变更")
		}
		a.mutate.Lock()
		defer a.mutate.Unlock()
		a.network.rollback(p, uiAction)
		return M{"ok": true}, nil
	default:
		return nil, errors.New("接口不存在")
	}
}
func (a *App) latencyHistory(q url.Values) M { return a.latencyHistoryContext(context.Background(), q) }
func (a *App) latencyHistoryContext(ctx context.Context, q url.Values) M {
	end := now()
	if v, e := strconv.ParseFloat(q.Get("end"), 64); e == nil {
		end = v
	}
	hours := 24.
	if v, e := strconv.ParseFloat(q.Get("hours"), 64); e == nil && v > 0 && v <= 8760 {
		hours = v
	}
	start := end - hours*3600
	if v, e := strconv.ParseFloat(q.Get("start"), 64); e == nil {
		start = v
	}
	if start >= end || end-start > 365*86400 {
		return M{"complete": false, "error": "时间范围无效，最多365天"}
	}
	return a.queryLatencyHistory(ctx, q, start, end)
}

func (a *App) updateStatus() M {
	m := M{"status": "idle", "current": Version}
	_ = readJSON(filepath.Join(a.base, "manager-update.json"), &m)
	return m
}
func (a *App) checkUpdate(ctx context.Context, j *Job) error {
	return a.checkServiceVersion(ctx, j, "foxray")
}

func (a *App) subscriptionHTTPClient() *http.Client {
	a.mu.RLock()
	route := str(a.cfg["subscription_download_route"])
	a.mu.RUnlock()
	if route != "direct" {
		return a.httpClient()
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	dialer := directDialer()
	dialer.Resolver = directResolver()
	transport.DialContext = dialer.DialContext
	return &http.Client{Transport: transport, Timeout: 25 * time.Second}
}

func (a *App) httpClient() *http.Client {
	a.mu.RLock()
	port := a.probePortLocked(a.active)
	a.mu.RUnlock()
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if port > 0 {
		u, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
		transport.Proxy = http.ProxyURL(u)
	}
	return &http.Client{Transport: transport, Timeout: 25 * time.Second}
}
