package gateway

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
)

// Opt-in maintenance only. A legacy list is replaced only when the installed
// tag is a subset and every fragment has the original, unbound policy.
func migrateDefaultLists(c M, sites map[string][]string) (M, error) {
	report := M{}
	for _, profile := range []string{"gfwlist", "bypass_cn"} {
		s := ruleSetByID(c, "preset_"+profile)
		tag, source, action := "geolocation-!cn", communityProxy, "proxy"
		if profile == "bypass_cn" {
			tag, source, action = "cn", communityDirect, "direct"
		}
		if !yes(s["predefined"]) || s["profile"] != profile || !yes(s["explicit_rules"]) || s["source"] != source || yes(s["auto_update"]) || s["source_format"] != "domain-list" || len(sites[tag]) == 0 || obj(s["feed_previous"])["main"] != nil {
			return nil, errors.New("非手动默认源或已有回退版本，请在编辑器中迁移")
		}
		rows := setRules(s)
		first := slices.IndexFunc(rows, func(v any) bool { return obj(v)["layer"] == "public_list" })
		if first < 0 {
			return nil, errors.New("未找到原公共列表")
		}
		for _, v := range rows[first:] {
			r := obj(v)
			if r["layer"] != "public_list" || r["type"] != "domain" || r["action"] != action || !yes(r["enabled"]) || r["network"] != "tcp,udp" || str(r["port"])+str(r["protocol"])+str(r["node_id"])+str(r["feed_url"]) != "" {
				return nil, errors.New("公共列表已重新排序或单独配置，取消迁移")
			}
		}
		orig := feedItems(s, "main")
		diff := resourceDiff(sites[tag], orig)
		if num(diff["removed"]) != 0 || num(diff["added"]) > 500 {
			return nil, errors.New("共享标签与原列表差异过大，取消迁移")
		}
		covered := map[string]bool{}
		for _, v := range sites[tag] {
			covered[v] = true
		}
		extra := []any{}
		for _, v := range orig {
			if !covered[v] {
				extra = append(extra, v)
			}
		}
		builtin := func(name, act string, targets ...any) M {
			return M{"name": name, "enabled": true, "action": act, "network": "tcp,udp", "port": "", "protocol": "", "type": "geosite", "layer": "builtin", "targets": targets}
		}
		kept := []any{}
		if profile == "bypass_cn" {
			if yes(s["manual_order"]) || first != 8 {
				return nil, errors.New("大陆白名单已手动调整，取消自动迁移")
			}
			for i, name := range []string{"阻断udp443", "代理Google", "绕过局域网IP", "绕过局域网域名", "绕过中国公共DNSIP", "绕过中国公共DNS域名", "绕过中国IP", "绕过中国域名"} {
				r := obj(rows[i])
				if r["layer"] != "builtin" || r["name"] != name || str(r["feed_url"]) != "" {
					return nil, errors.New("大陆白名单预置规则已变更")
				}
			}
			block := obj(rows[0])
			if block["type"] != "any" || block["port"] != "443" || block["network"] != "udp" || block["action"] != "block" || str(block["protocol"]) != "" {
				return nil, errors.New("原 UDP 规则不是默认模板")
			}
			dom := obj(rows[7])
			if dom["type"] != "geosite" || dom["action"] != "direct" || !yes(dom["enabled"]) || dom["network"] != "tcp,udp" || str(dom["protocol"])+str(dom["port"]) != "" || !slices.Equal(dnsOnlyStrings(dom["targets"]), []string{"cn"}) {
				return nil, errors.New("国内域名规则已变更")
			}
			kept = []any{rows[2], rows[3], rows[5], rows[4], builtin("Apple / Google 中国区直连", "direct", "apple-cn", "google-cn"), rows[1], rows[7], rows[6]}
		} else {
			// Keep manual exceptions in their original positions. Only move the
			// trailing service-IP group behind the proxy domain rules.
			if first < 2 {
				return nil, errors.New("缺少原预置规则")
			}
			ip, gfw := obj(rows[first-2]), obj(rows[first-1])
			if ip["layer"] != "builtin" || ip["type"] != "geoip" || ip["action"] != "proxy" || str(ip["node_id"]) != "" || !slices.Equal(dnsOnlyStrings(ip["targets"]), []string{"facebook", "fastly", "google", "netflix", "telegram", "twitter"}) || gfw["layer"] != "builtin" || gfw["action"] != "proxy" || str(gfw["node_id"]) != "" || !slices.Equal(dnsOnlyStrings(gfw["targets"]), []string{"gfw", "greatfire"}) {
				return nil, errors.New("GFW 尾部已自定义，取消自动迁移")
			}
			kept = append(kept, rows[:first-2]...)
			kept = append(kept, gfw, builtin("境外域名代理", "proxy", tag))
			if len(extra) > 0 {
				r := builtin("原代理列表补充", "proxy", extra...)
				r["type"] = "domain"
				delete(r, "layer")
				kept = append(kept, r)
			}
			cdn := clone(ip)
			cdn["name"], cdn["targets"], cdn["enabled"] = "共享 CDN IP", []any{"fastly"}, false
			ip["name"], ip["targets"] = "海外服务 IP", []any{"facebook", "google", "netflix", "telegram", "twitter"}
			kept = append(kept, ip, cdn)
		}
		if profile == "bypass_cn" && len(extra) > 0 {
			r := builtin("原直连列表补充", "direct", extra...)
			r["type"] = "domain"
			delete(r, "layer")
			kept = append(kept, r)
		}
		report[profile] = M{"before": len(rows), "after": len(kept), "original": len(orig), "extra": len(extra), "tag": tag}
		s["rules"], s["manual_order"], s["source"] = kept, true, ""
		// Retain the old download watermark so a stale editor cannot overwrite it.
	}
	return report, nil
}

// PresetMaintenance supports an explicit root-only migration while the manager
// is stopped. Never run from startup or the regular package upgrade path.
func PresetMaintenance(base, op, expected string) (M, error) {
	if os.Geteuid() != 0 || base != "/opt/foxray" || captureMaintenanceActive(base) {
		return nil, errors.New("需要以 root 在标准目录、接管维护结束后操作")
	}
	dir := filepath.Join(base, "private")
	st, e := os.Lstat(dir)
	if e != nil || !st.IsDir() || !securePlan(st) {
		return nil, errors.New("需使用 root 私有目录")
	}
	unlock, e := lockPlan(filepath.Join(dir, "preset-maintenance.lock"))
	if e != nil {
		return nil, e
	}
	defer unlock()
	a, e := captureApp(base)
	if e != nil {
		return nil, e
	}
	c := clone(a.cfg)
	if c["active_rule_set"] != "preset_gfwlist" || !yes(c["enabled"]) || !yes(c["block_proxy_quic"]) {
		return nil, errors.New("需要使用 GFW 预置并启用代理 QUIC 屏蔽")
	}
	stamp := func(cfg M) string {
		return fingerprint([]any{cfg["active_rule_set"], cfg["rule_sets"], cfg["geo_library"], cfg["selected"], cfg["block_proxy_quic"]})
	}
	before := stamp(c)
	record := filepath.Join(dir, "preset-v0.9.316.json")
	var report M
	switch op {
	case "preview", "apply":
		groups, e := a.geoRead("geosite", obj(obj(c["geo_library"])["geosite"]))
		if e != nil {
			return nil, e
		}
		report, e = migrateDefaultLists(c, groups)
		if e != nil {
			return nil, e
		}
	case "rollback":
		st, e := os.Lstat(record)
		var saved M
		if e != nil || !st.Mode().IsRegular() || !securePlan(st) || readJSON(record, &saved) != nil || saved["after"] != before {
			return nil, errors.New("回退记录与当前规则不符")
		}
		c["rule_sets"] = saved["sets"]
		if stamp(c) != saved["before"] {
			return nil, errors.New("原规则摘要不符")
		}
		report = M{}
	default:
		return nil, errors.New("需要 preview、apply 或 rollback")
	}
	if e = validateRuleSets(c); e != nil {
		return nil, e
	}
	if e = a.validateGeoReferences(c); e != nil {
		return nil, e
	}
	for _, id := range []string{"preset_gfwlist", "preset_bypass_cn"} {
		trial := clone(c)
		trial["active_rule_set"], trial["route_profile"] = id, ruleSetByID(c, id)["profile"]
		engine, e := a.buildEngine(trial, a.native, str(c["selected"]))
		if e != nil {
			return nil, e
		}
		if e = validateGeneratedRouting(engine); e != nil {
			return nil, e
		}
		f, e := os.CreateTemp(dir, "preset-check-*.json")
		if e != nil {
			return nil, e
		}
		f.Close()
		defer os.Remove(f.Name())
		if e = writeJSON(f.Name(), engine); e != nil {
			return nil, e
		}
		if _, e = a.command(18, "", filepath.Join(base, "xray"), "run", "-test", "-c", f.Name()); e != nil {
			return nil, errors.New("核心校验未通过：" + id)
		}
		tmp := &App{base: base, cfg: trial, active: str(c["selected"]), applied: true}
		wire, e := tmp.dnsWireSnapshot(false)
		if e != nil {
			return nil, e
		}
		if _, e = wire.compile(); e != nil {
			return nil, e
		}
	}
	report["before"], report["after"], report["checked"] = before, stamp(c), true
	if op == "preview" {
		return report, nil
	}
	if expected != before {
		return nil, errors.New("规则已变更，请重新核对")
	}
	out, err := exec.Command("systemctl", "show", "foxray.service", "-p", "ActiveState", "--value").Output()
	if err != nil || string(out) != "inactive\n" {
		return nil, errors.New("请先停止管理单元，保留独立 DNS 和核心")
	}
	live, e := New(base, "", false)
	if e != nil {
		return nil, e
	}
	defer live.Close()
	if stamp(live.cfg) != before || !live.applied || live.active != str(c["selected"]) || live.recoveryIssue != "" {
		return nil, errors.New("现有接管或规则状态不符")
	}
	if op == "apply" {
		if _, e = os.Lstat(record); !os.IsNotExist(e) {
			return nil, errors.New("已有迁移记录，禁止覆盖")
		}
		if e = writeJSON(record, M{"sets": a.cfg["rule_sets"], "before": before, "after": stamp(c)}); e != nil {
			return nil, e
		}
	}
	if e = live.ConnectDNSWorker(); e != nil {
		return nil, e
	}
	if live.dnsControl == nil {
		return nil, errors.New("独立 DNS 未就绪")
	}
	live.startRoutingWebhook()
	e = live.saveXraySettings(M{"rule_sets": c["rule_sets"]}, "预置规则维护")
	live.maintainControlState()
	if e != nil {
		return nil, e
	}
	if !yes(verifiedControlRecord(base)["applied"]) {
		return nil, errors.New("接管记录校验失败，请检查现场")
	}
	live.mu.RLock()
	defer live.mu.RUnlock()
	if stamp(live.cfg) != stamp(c) || !live.applied {
		return nil, errors.New("写入后规则或接管不符，请核对")
	}
	report["operation"] = op
	return report, nil
}
