package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func captureMaintenanceActive(base string) bool {
	r := M{}
	return readJSON(filepath.Join(base, "private", "capture-maintenance.json"), &r) == nil && str(r["status"]) == "armed"
}

// Lightweight maintenance context: no listeners, databases or background jobs.
func captureApp(base string) (*App, error) {
	a := &App{base: base, runner: SystemRunner{}, ctx: context.Background(), cfg: M{}, native: M{}, settings: M{}, components: M{}}
	if err := readJSON(filepath.Join(base, "config.json"), &a.cfg); err != nil {
		return nil, errors.New("接管配置无法读取")
	}
	_ = readJSON(filepath.Join(base, "private", "nodes.json"), &a.native)
	_ = readJSON(filepath.Join(base, "components.json"), &a.components)
	return a, nil
}

func captureFiles(base string) (M, error) {
	result := M{}
	for _, name := range []string{"config.json", "private/nodes.json", "engine.json", "private/network-managed.json", "service-preferences.json"} {
		raw, err := os.ReadFile(filepath.Join(base, name))
		if os.IsNotExist(err) && name != "config.json" {
			continue
		}
		if err != nil {
			return nil, err
		}
		result[name] = fingerprint(string(raw))
	}
	return result, nil
}

func (a *App) captureSnapshot() (M, error) {
	a.mu.RLock()
	c := clone(a.cfg)
	a.mu.RUnlock()
	mode := "off"
	if yes(c["enabled"]) {
		mode = "xray"
	}
	table, tableErr := a.command(4, "", "nft", "-j", "list", "table", "inet", "vpm")
	warp, warpErr := a.command(4, "", "nft", "-j", "list", "table", "ip", warpHostTable)
	managed := M{}
	_ = readJSON(filepath.Join(a.base, "private", "network-managed.json"), &managed)
	var warpSaved M
	for _, v := range arr(managed["warp-host"]) {
		if obj(v)["id"] == "capture" {
			warpSaved = obj(v)
		}
	}
	if mode == "off" && warpSaved != nil {
		mode = "warp"
	}
	result := M{"desired": mode, "host": yes(c["capture_host"]), "lan": yes(c["capture_lan"]), "selected": c["selected"], "verified": false, "time": now()}
	if mode == "off" {
		if tableErr == nil && strings.Contains(table, "vpm") {
			return result, errors.New("保存为关闭但存在 Xray 接管规则")
		}
		if warpErr == nil && strings.Contains(warp, warpHostTable) {
			return result, errors.New("保存为关闭但存在 WARP 接管规则")
		}
		result["verified"] = true
		return result, nil
	}
	if mode == "warp" {
		result["host"], result["lan"], result["lan_dns_mode"] = true, yes(warpSaved["capture_lan"]), warpSaved["lan_dns_mode"]
		if warpErr != nil || !strings.Contains(warp, warpHostTable) {
			return result, errors.New("已保存的 WARP 接管规则缺失")
		}
		route, err := a.command(4, "", "ip", "-4", "route", "get", "1.1.1.1", "mark", "0x40000000")
		if err != nil || !strings.Contains(route, "dev CloudflareWARP") {
			return result, errors.New("WARP 接管策略路由缺失")
		}
		if yes(warpSaved["capture_lan"]) != strings.Contains(warp, "lan_prerouting") {
			return result, errors.New("WARP 接管范围不匹配")
		}
		hash, err := a.warpRulesSignature()
		if err != nil {
			return result, err
		}
		result["rules_hash"] = hash
		result["verified"] = true
		return result, nil
	}
	pid, err := a.command(4, "", "systemctl", "show", "foxray-engine", "-p", "MainPID", "--value")
	p, parseErr := strconv.Atoi(strings.TrimSpace(pid))
	if err != nil || parseErr != nil || p <= 0 {
		return result, errors.New("Xray 核心未运行")
	}
	result["engine_pid"] = strings.TrimSpace(pid)
	if err = a.verifyCaptureCore(strings.TrimSpace(pid)); err != nil {
		return result, err
	}
	if tableErr != nil || !strings.Contains(table, "vpm") {
		return result, errors.New("Xray 接管规则缺失")
	}
	result["rules_hash"] = captureNFTHash(table)
	if err := verifyCaptureScope(table, c); err != nil {
		return result, err
	}
	engine := M{}
	if err = readJSON(filepath.Join(a.base, "engine.json"), &engine); err != nil {
		return result, err
	}
	if !engineUsesCaptureTUN(engine) {
		result["verified"] = true
		return result, nil
	}
	routes, err := a.command(4, "", "ip", "-4", "route", "show", "table", "16080")
	if err != nil || !strings.Contains(routes, "default dev vpm-tun") {
		return result, errors.New("Xray TUN 接管路由缺失")
	}
	rules, err := a.command(4, "", "ip", "-4", "rule", "show", "pref", "16080")
	if err != nil || !strings.Contains(rules, "fwmark 0x100cf") || !strings.Contains(rules, "lookup 16080") || !strings.Contains(rules, "tos 0x04") && !strings.Contains(rules, "tos 0x4") && !strings.Contains(rules, "tos reliability") {
		return result, errors.New("Xray 策略路由选择器不匹配")
	}
	rpf, err := a.command(4, "", "sysctl", "-n", "net.ipv4.conf.vpm-tun.rp_filter")
	if err != nil || strings.TrimSpace(rpf) != "2" {
		return result, errors.New("TUN 宽松反向路径校验尚未生效")
	}
	result["routes"] = strings.TrimSpace(routes)
	result["routing_rule"] = strings.TrimSpace(rules)
	result["rp_filter"] = 2
	result["verified"] = true
	return result, nil
}

func verifyCaptureScope(raw string, c M) error {
	var payload M
	if json.Unmarshal([]byte(raw), &payload) != nil {
		return errors.New("接管规则内容不可读取")
	}
	chains := map[string][]M{}
	for _, row := range arr(payload["nftables"]) {
		if rule := obj(obj(row)["rule"]); rule["table"] == "vpm" {
			name := str(rule["chain"])
			chains[name] = append(chains[name], rule)
		}
	}
	marks := func(name string) bool {
		for _, rule := range chains[name] {
			text, _ := json.Marshal(rule["expr"])
			if strings.Contains(string(text), `"dscp"`) && strings.Contains(string(text), `"mangle"`) && !strings.Contains(string(text), `"dport"`) {
				return true
			}
		}
		return false
	}
	if yes(c["capture_host"]) != marks("output") {
		return errors.New("本机接管标记与保存范围不匹配")
	}
	if yes(c["capture_lan"]) != marks("prerouting") {
		return errors.New("LAN 接管标记与保存范围不匹配")
	}
	if yes(c["capture_lan"]) {
		if !marks("prerouting") {
			return errors.New("LAN 接管标记规则缺失")
		}
		topology := currentTopology()
		if topology.Interface == "" || topology.LAN == "" {
			return errors.New("LAN 接管接口与网段未确认")
		}
		encoded, _ := json.Marshal(chains["prerouting"])
		if !strings.Contains(string(encoded), topology.Interface) || !strings.Contains(string(encoded), strings.Split(topology.LAN, "/")[0]) {
			return errors.New("LAN 接管入口与保存范围不匹配")
		}
	}
	return nil
}

// Ignore volatile counters and kernel handles, retain expressions and selectors.
func captureNFTHash(raw string) string {
	var v any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return fingerprint(raw)
	}
	var clean func(any)
	clean = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			delete(x, "handle")
			delete(x, "packets")
			delete(x, "bytes")
			delete(x, "metainfo")
			for _, z := range x {
				clean(z)
			}
		case []any:
			for _, z := range x {
				clean(z)
			}
		}
	}
	clean(v)
	return fingerprint(v)
}

func (a *App) reconcileCaptureRecord(record M) error {
	files, err := captureFiles(a.base)
	if err != nil {
		return err
	}
	expected := obj(record["files"])
	for name, hash := range expected {
		if name == "engine.json" {
			continue
		}
		if files[name] != hash {
			return errors.New("接管配置已并发变化，未覆盖")
		}
	}
	// A core file may change only in webhook metadata, never forwarding.
	saved := M{}
	if err = readJSON(filepath.Join(a.base, "engine.json"), &saved); err != nil && yes(a.cfg["enabled"]) {
		return err
	}
	if captureEngineSemantics(saved, a.base) != str(record["engine_semantics"]) {
		return errors.New("核心转发配置与维护检查点不一致")
	}
	if !yes(a.cfg["enabled"]) {
		return a.reconcileMaintenanceWarp()
	}
	pid, err := a.command(4, "", "systemctl", "show", "foxray-engine", "-p", "MainPID", "--value")
	if err != nil || strings.TrimSpace(pid) == "0" {
		return errors.New("核心尚未运行，未恢复接管")
	}
	if err = a.verifyCaptureCore(strings.TrimSpace(pid)); err != nil {
		return err
	}
	if err = a.ensureCaptureTUN(saved); err != nil {
		return err
	}
	// Keep event-time node exclusions and rule order. DNS may be unavailable
	// while the core restarts; rebuilding exclusions is not a faithful restore.
	if err = a.attachConfig(a.cfg, a.native, str(record["capture_nft"])); err != nil {
		return err
	}
	after, err := a.captureSnapshot()
	if err != nil {
		return err
	}
	a.active = str(a.cfg["selected"])
	a.applied = true
	cfgRaw, _ := os.ReadFile(filepath.Join(a.base, "config.json"))
	engineRaw, _ := os.ReadFile(filepath.Join(a.base, "engine.json"))
	return writeJSON(filepath.Join(a.base, "private", "control-state.json"), M{"time": now(), "active": a.active, "applied": true, "last_switch": num(obj(record["control"])["last_switch"]), "engine_pid": after["engine_pid"], "config_hash": fingerprint(string(cfgRaw)), "engine_hash": fingerprint(string(engineRaw))})
}

func (a *App) reconcileMaintenanceWarp() error {
	managed := M{}
	_ = readJSON(filepath.Join(a.base, "private", "network-managed.json"), &managed)
	var saved M
	for _, row := range arr(managed["warp-host"]) {
		if obj(row)["id"] == "capture" {
			saved = obj(row)
		}
	}
	if saved == nil {
		return nil
	} // Explicitly off never enables capture.
	var topology Topology
	if yes(saved["capture_lan"]) {
		var err error
		topology, err = CheckTopology()
		if err != nil || topology.Interface != str(saved["interface"]) || topology.LAN != str(saved["lan_cidr"]) {
			return errors.New("WARP 保存范围与当前 LAN 不一致")
		}
	}
	if yes(saved["capture_lan"]) {
		value, err := a.command(3, "", "sysctl", "-n", "net.ipv4.ip_forward")
		if err != nil || strings.TrimSpace(value) != "1" {
			return errors.New("WARP LAN 转发未就绪")
		}
	}
	rules, err := a.warpRoutingRules(a.cfg, topology, str(saved["lan_dns_mode"]), yes(saved["capture_lan"]))
	if err != nil {
		return err
	}
	policy, err := a.compileWarpRoutingPolicy(a.cfg)
	if err != nil {
		return err
	}
	unlock, err := a.lockWarpPolicy()
	if err != nil {
		return err
	}
	defer unlock()
	if active, err := a.warpHostTableExists(); err != nil {
		return err
	} else if active {
		rules = "delete table ip " + warpHostTable + "\n" + rules
	}
	rules += a.warpCachedDNSRules(policy)
	if _, err = a.command(5, rules, "nft", "-c", "-f", "-"); err != nil {
		return err
	}
	selector, err := a.command(3, "", "ip", "-4", "rule", "show", "pref", "16077")
	if err != nil {
		return err
	}
	if strings.TrimSpace(selector) == "" {
		if _, err = a.command(3, "", "ip", "-4", "rule", "add", "pref", "16077", "fwmark", "0x40000000/0xffffffff", "lookup", "65743"); err != nil {
			return err
		}
	} else if strings.Join(strings.Fields(selector), " ") != "16077: from all fwmark 0x40000000 lookup 65743" {
		return errors.New("WARP 策略优先级被其他规则占用")
	}
	_, err = a.command(5, rules, "nft", "-f", "-")
	return err
}
func (a *App) verifyCaptureCore(pid string) error {
	n, err := strconv.Atoi(pid)
	if err != nil || n <= 0 {
		return errors.New("核心进程标识无效")
	}
	actual, err := a.command(3, "", "readlink", "-f", "/proc/"+pid+"/exe")
	if err != nil {
		return errors.New("无法核验核心执行程序")
	}
	expected, err := filepath.EvalSymlinks(filepath.Join(a.base, "xray"))
	if err != nil || strings.TrimSpace(actual) != expected {
		return errors.New("运行核心不属于本次安装")
	}
	cmd, err := a.command(3, "", "cat", "/proc/"+pid+"/cmdline")
	if err != nil {
		return errors.New("无法核验核心配置路径")
	}
	args := strings.Split(cmd, "\x00")
	matched := false
	for i, arg := range args {
		if (arg == "-c" || arg == "-config") && i+1 < len(args) && args[i+1] == filepath.Join(a.base, "engine.json") {
			matched = true
		}
	}
	if !matched {
		return errors.New("核心未使用当前安装的配置")
	}
	return nil
}
func captureEngineSemantics(engine M, base string) string {
	e := clone(engine)
	for _, value := range arr(obj(e["routing"])["rules"]) {
		r := obj(value)
		if strings.HasPrefix(str(obj(r["webhook"])["url"]), filepath.Join(base, "run", "routing.sock")+":/routing") {
			delete(r, "webhook")
		}
	}
	return fingerprint(e)
}

func CaptureMaintenance(base, path, action string) (M, error) {
	return captureMaintenanceWithRunner(base, path, action, SystemRunner{})
}
func captureMaintenanceWithRunner(base, path, action string, runner Runner) (M, error) {
	if os.Geteuid() != 0 {
		return nil, errors.New("接管维护仅允许 root")
	}
	absolute, err := filepath.Abs(base)
	if err != nil {
		return nil, err
	}
	base = absolute
	private := filepath.Join(base, "private")
	if path == "" {
		path = filepath.Join(private, "capture-upgrade.json")
	}
	path, err = filepath.Abs(path)
	if err != nil || filepath.Dir(path) != private {
		return nil, errors.New("维护检查点必须在私有目录")
	}
	if err = os.MkdirAll(private, 0700); err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(private); err != nil || resolved != private {
		return nil, errors.New("维护私有目录不能为符号链接")
	}
	if info, err := os.Lstat(private); err != nil || !info.IsDir() || !securePlan(info) {
		return nil, errors.New("维护私有目录权限无效")
	}
	if info, err := os.Lstat(path); err == nil && (!info.Mode().IsRegular() || !securePlan(info)) {
		return nil, errors.New("维护检查点权限无效")
	}
	unlock, err := lockPlan(filepath.Join(private, "capture-maintenance.lock"))
	if err != nil {
		return nil, err
	}
	defer unlock()
	a, err := captureApp(base)
	if err != nil {
		return nil, err
	}
	a.runner = runner
	marker := filepath.Join(private, "capture-maintenance.json")
	record := M{}
	if action == "checkpoint" {
		if captureMaintenanceActive(base) {
			return nil, errors.New("已有接管维护未结束")
		}
		files, err := captureFiles(base)
		if err != nil {
			return nil, err
		}
		engine := M{}
		_ = readJSON(filepath.Join(base, "engine.json"), &engine)
		control := M{}
		_ = readJSON(filepath.Join(private, "control-state.json"), &control)
		if yes(a.cfg["enabled"]) && (control["config_hash"] != files["config.json"] || control["engine_hash"] != files["engine.json"] || control["active"] != a.cfg["selected"]) {
			return nil, errors.New("保存配置与核心身份快照不一致，不能建立维护基线")
		}
		snapshot, issue := a.captureSnapshot()
		record = M{"schema": 1, "created": now(), "base": base, "files": files, "engine_semantics": captureEngineSemantics(engine, base), "before": snapshot, "control": control, "status": "armed"}
		if issue != nil {
			record["preexisting_issue"] = issue.Error()
		} else {
			record["verified_baseline"] = snapshot
		}
		if issue == nil && snapshot["desired"] == "xray" {
			rules, e := a.command(4, "", "nft", "-s", "list", "table", "inet", "vpm")
			if e != nil {
				return nil, errors.New("接管原规则快照读取失败")
			}
			record["capture_nft"] = rules
		}
		if err = writeJSON(path, record); err != nil {
			return nil, err
		}
		if err = writeJSON(marker, M{"status": "armed", "record": path, "created": now()}); err != nil {
			return nil, err
		}
		return M{"checkpoint": path, "baseline_ready": issue == nil, "preexisting_issue": record["preexisting_issue"]}, nil
	}
	if err = readJSON(path, &record); err != nil || record["base"] != base || num(record["schema"]) != 1 {
		return nil, errors.New("接管检查点无效")
	}
	active := M{}
	if readJSON(marker, &active) != nil || active["record"] != path {
		return nil, errors.New("维护检查点不是当前事务")
	}
	status := str(record["status"])
	if status != "armed" && !(action == "rollback" && (status == "rollback" || status == "commit")) && !(action == "commit" && status == "commit") {
		return nil, errors.New("维护检查点已结束，不能重用")
	}
	// Fence writers again when retrying a partially completed terminal action.
	if err = writeJSON(marker, M{"status": "armed", "record": path}); err != nil {
		return nil, err
	}
	if action == "reconcile" || action == "rollback" {
		if err = a.reconcileCaptureRecord(record); err != nil {
			return nil, err
		}
	} else if action != "verify" && action != "commit" {
		return nil, errors.New("未知接管维护动作")
	}
	snapshot, err := a.captureSnapshot()
	if err != nil {
		return snapshot, err
	}
	if action == "verify" || action == "commit" || action == "rollback" {
		engine := M{}
		_ = readJSON(filepath.Join(base, "engine.json"), &engine)
		if captureEngineSemantics(engine, base) != str(record["engine_semantics"]) {
			return nil, errors.New("维护期间核心转发配置发生变化")
		}
		files, err := captureFiles(base)
		if err != nil {
			return nil, err
		}
		for name, hash := range obj(record["files"]) {
			if name != "engine.json" && files[name] != hash {
				return nil, errors.New("维护期间配置变化，验收失败")
			}
		}
		expected := obj(record["verified_baseline"])
		if len(expected) > 0 && snapshot["rules_hash"] != expected["rules_hash"] {
			return nil, errors.New("接管规则内容与已验证基线不一致")
		}
	}
	record["last_verification"] = snapshot
	if record["verified_baseline"] == nil {
		record["verified_baseline"] = snapshot
	}
	if action == "rollback" || action == "commit" {
		record["status"] = action
	}
	if err = writeJSON(path, record); err != nil {
		return nil, err
	}
	if action == "rollback" || action == "commit" {
		if err = writeJSON(marker, M{"status": action, "record": path}); err != nil {
			return nil, err
		}
	}
	return M{"action": action, "verified": true, "capture": snapshot}, nil
}

func verifiedControlRecord(base string) M {
	record := M{}
	if readJSON(filepath.Join(base, "private", "control-state.json"), &record) != nil {
		return nil
	}
	for name, key := range map[string]string{"config.json": "config_hash", "engine.json": "engine_hash"} {
		raw, err := os.ReadFile(filepath.Join(base, name))
		if err != nil || record[key] != fingerprint(string(raw)) {
			return nil
		}
	}
	return record
}

// Only an intact, previously applied startup snapshot may recreate missing
// rules. The steady-state poll below remains read-only, including after expiry.
func (a *App) retryStartupCapture() {
	for _, delay := range []time.Duration{2, 4, 8, 16, 30} {
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(delay * time.Second):
		}
		if !a.retryStartupCaptureOnce() {
			return
		}
	}
}

func (a *App) retryStartupCaptureOnce() bool {
	if a.readonly || a.ctx.Err() != nil || a.startupControlID == "" || captureMaintenanceActive(a.base) {
		return false
	}
	if !a.mutate.TryLock() {
		return true
	}
	defer a.mutate.Unlock()
	a.mu.RLock()
	pending := a.recoveryIssue != "" && !a.applied && yes(a.cfg["enabled"]) && yes(a.components["xray"])
	selected := str(a.cfg["selected"])
	dns := yes(a.cfg["lan_dns_intercept"]) && (yes(a.cfg["capture_host"]) || yes(a.cfg["capture_lan"]))
	a.mu.RUnlock()
	if !pending {
		return false
	}
	record := verifiedControlRecord(a.base)
	if !yes(record["applied"]) || selected != str(record["active"]) || fingerprint(record) != a.startupControlID || captureMaintenanceActive(a.base) {
		return false
	}
	ok, err := a.adoptControl(record)
	if err != nil {
		return true
	}
	if ok {
		a.markDNSDirty()
		if a.dnsControl == nil && dns && a.lanDNS != nil {
			_ = a.lanDNS.start()
		}
		a.maintainControlState()
		a.audit("proxy.startup", "已核验并恢复开机接管", true, nil)
	}
	return false
}

// Refresh metadata written by a verified maintenance helper; do not apply
// rules from the polling path or silently claim an arbitrary core.
func (a *App) refreshCaptureAdoption() {
	if a.readonly || captureMaintenanceActive(a.base) {
		return
	}
	a.mu.RLock()
	issue := a.recoveryIssue
	a.mu.RUnlock()
	if issue == "" || !a.mutate.TryLock() {
		return
	}
	defer a.mutate.Unlock()
	record := verifiedControlRecord(a.base)
	if !yes(record["applied"]) || captureMaintenanceActive(a.base) {
		return
	}
	// adoptControl/attach take their own config lock; perform read-only checks here.
	pid, err := a.command(3, "", "systemctl", "show", "foxray-engine", "-p", "MainPID", "--value")
	if err != nil || strings.TrimSpace(pid) != str(record["engine_pid"]) {
		return
	}
	snapshot, err := a.captureSnapshot()
	if err != nil || snapshot["engine_pid"] != strings.TrimSpace(pid) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.recoveryIssue == "" || !yes(a.cfg["enabled"]) || str(a.cfg["selected"]) != str(record["active"]) {
		return
	}
	a.active = str(a.cfg["selected"])
	a.applied = true
	a.verifiedCorePID = strings.TrimSpace(pid)
	a.recoveryIssue = ""
	a.markDNSDirty()
}

func (a *App) capturePublicStateLocked() M {
	desired := "off"
	host, lan := yes(a.cfg["capture_host"]), yes(a.cfg["capture_lan"])
	if yes(a.cfg["enabled"]) {
		desired = "xray"
	}
	actual := "off"
	if a.applied {
		actual = "xray"
	}
	if desired == "off" {
		managed := M{}
		_ = readJSON(filepath.Join(a.base, "private", "network-managed.json"), &managed)
		for _, value := range arr(managed["warp-host"]) {
			saved := obj(value)
			if saved["id"] == "capture" {
				desired, host, lan = "warp", true, yes(saved["capture_lan"])
				if active, err := a.warpHostTableExists(); err == nil && active {
					actual = "warp"
				}
			}
		}
	}
	phase := "ready"
	if a.recoveryIssue != "" {
		phase = "failed"
	} else if captureMaintenanceActive(a.base) {
		phase = "maintenance"
	}
	return M{"desired": desired, "actual": actual, "capture_host": host, "capture_lan": lan, "stage": phase, "verified": desired == actual && phase == "ready", "reason": a.recoveryIssue}
}
