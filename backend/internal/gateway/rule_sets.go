package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func explicitRuleSet(c M) bool {
	for _, v := range arr(c["rule_sets"]) {
		set := obj(v)
		if str(set["id"]) == str(c["active_rule_set"]) {
			return yes(set["explicit_rules"])
		}
	}
	return false
}

func privateDomainBypass(c M) bool {
	if !hasPrivateBypass(str(c["route_profile"])) {
		return false
	}
	for _, v := range arr(c["rule_sets"]) {
		s := obj(v)
		if s["id"] == c["active_rule_set"] && s["private_domain_bypass"] == false {
			return false
		}
	}
	return c["_private_domain_bypass"] != false
}

func routingDefaultAction(c M) string {
	for _, item := range arr(c["rule_sets"]) {
		set := obj(item)
		if str(set["id"]) == str(c["active_rule_set"]) && yes(set["explicit_rules"]) && set["default_action"] == "proxy" {
			return "proxy"
		}
	}
	return "direct"
}

func orderedRoutingRules(rules []any) []any {
	ordered := make([]any, 0, len(rules))
	for _, layer := range []string{"", "direct_exception", "builtin", "public_list", "fallback"} {
		for _, rule := range rules {
			if str(obj(rule)["layer"]) == layer {
				ordered = append(ordered, rule)
			}
		}
	}
	return ordered
}

func activeRuleSetObj(c M) M {
	activeID := str(c["active_rule_set"])
	if activeID == "" {
		return nil
	}
	for _, v := range arr(c["rule_sets"]) {
		s := obj(v)
		if str(s["id"]) == activeID {
			return s
		}
	}
	return nil
}

func rulesHavePrivateDomainBuiltin(rules []any) bool {
	for _, v := range rules {
		r := obj(v)
		if str(r["layer"]) != "builtin" {
			continue
		}
		name := str(r["name"])
		if name == "绕过局域网域名" || name == "私有域名直连" {
			return true
		}
		if str(r["type"]) == "geosite" {
			targets := arr(r["targets"])
			if len(targets) == 1 && str(targets[0]) == "private" {
				return true
			}
		}
	}
	return false
}

func ruleSetShowsPrivateDomainRow(c M) bool {
	if set := activeRuleSetObj(c); set != nil {
		if set["private_domain_bypass"] != false {
			return true
		}
		if _, ok := set["private_domain_targets"].([]any); ok {
			return true
		}
		if str(set["profile"]) == "global" && !rulesHavePrivateDomainBuiltin(arr(set["rules"])) {
			return true
		}
		return false
	}
	return c["_private_domain_bypass"] != false
}

func ruleSetFirstRulePriority(c M) int {
	if ruleSetShowsPrivateDomainRow(c) {
		return 3
	}
	return 2
}

func activeRules(c M) []any {
	for _, v := range arr(c["rule_sets"]) {
		r := obj(v)
		if str(r["id"]) == str(c["active_rule_set"]) {
			if yes(r["explicit_rules"]) {
				return orderedRoutingRules(arr(r["rules"]))
			}
			return arr(r["rules"])
		}
	}
	return arr(c["custom_rules"])
}
func validateProtectedRuleSets(previous, next M) error {
	for _, item := range arr(previous["rule_sets"]) {
		set := obj(item)
		id := str(set["id"])
		if !yes(set["predefined"]) && id != "preset_gfwlist" && id != "preset_bypass_cn" && id != "preset_global" {
			continue
		}
		found := false
		for _, candidate := range arr(next["rule_sets"]) {
			if str(obj(candidate)["id"]) == id && (!yes(set["predefined"]) || yes(obj(candidate)["predefined"])) {
				found = true
				break
			}
		}
		if !found {
			return errors.New("内置规则集不能删除")
		}
	}
	return nil
}

func validateRuleSets(c M) error {
	sets := arr(c["rule_sets"])
	if len(sets) > 30 {
		return errors.New("规则集最多30个")
	}
	ids := map[string]bool{}
	for _, v := range sets {
		r := obj(v)
		format := str(r["source_format"])
		if format != "" && format != "json" && format != "domain-list" && format != "gfwlist-base64" {
			return errors.New("规则源格式无效")
		}
		id := str(r["id"])
		if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`).MatchString(id) || ids[id] || len(str(r["name"])) == 0 || len(str(r["name"])) > 180 {
			return errors.New("规则集名称或标识无效")
		}
		ids[id] = true
		if p := str(r["profile"]); p != "bypass_cn" && p != "global" && p != "gfwlist" {
			return errors.New("规则集分流模式无效")
		}
		if v, exists := r["private_ip_bypass"]; exists {
			if err := validatePrivateIPBypass(v); err != nil {
				return err
			}
		}
		if targets, exists := r["private_domain_targets"]; exists {
			if err := validateCustomRules(M{"custom_rules": []any{M{"action": "direct", "enabled": true, "type": "domain", "network": "tcp,udp", "targets": targets}}}); err != nil {
				return err
			}
		}
		if v, exists := r["private_domain_bypass"]; exists {
			if _, ok := v.(bool); !ok {
				return errors.New("私有域名直连开关无效")
			}
		}
		if strategy, exists := r["geo_strategy"]; exists && strategy != "AsIs" && strategy != "IPOnDemand" && strategy != "IPIfNonMatch" {
			return errors.New("GeoIP 域名解析策略无效")
		}
		if v, exists := r["default_action"]; exists {
			if !yes(r["explicit_rules"]) || (str(v) != "direct" && str(v) != "proxy") {
				return errors.New("未命中时仅支持直连或代理")
			}
			for _, rule := range arr(r["rules"]) {
				if obj(rule)["layer"] == "fallback" {
					return errors.New("未命中动作不能与旧版兜底规则同时配置")
				}
			}
		}
		if e := validateRuleSetRules(r); e != nil {
			for i, raw := range orderedRoutingRules(arr(r["rules"])) {
				row := obj(raw)
				if issue := validateCustomRules(M{"custom_rules": []any{row}}); issue != nil {
					scope := M{"active_rule_set": id, "rule_sets": []any{r}}
					return fmt.Errorf("规则集「%s」%w", str(r["name"]), ruleContext(rulePriority(row, i, ruleSetFirstRulePriority(scope)), row, issue))
				}
			}
			return fmt.Errorf("规则集「%s」%w", str(r["name"]), e)
		}
		if _, e := integer(first(r["interval_hours"], 24), 1, 168); e != nil {
			return e
		}
		if source := str(r["source"]); source != "" {
			u, e := url.Parse(source)
			if e != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
				return errors.New("规则更新地址必须为无认证的 HTTP(S) URL")
			}
		}
		if source := str(r["direct_exceptions_source"]); source != "" {
			if _, err := configuredGFWExceptionSource(source); err != nil {
				return err
			}
		}
		if yes(r["auto_update"]) && str(r["source"]) == "" {
			return errors.New("自动更新需要配置规则源")
		}
	}
	if str(c["active_rule_set"]) != "" && !ids[str(c["active_rule_set"])] {
		return errors.New("活动规则集不存在")
	}
	return nil
}
func routingComparable(c M) M {
	out := clone(c)
	delete(out, "subscription_download_route")
	out["custom_rules"] = activeRules(c)
	out["explicit_rules"] = explicitRuleSet(c)
	out["default_action"] = routingDefaultAction(c)
	out["private_ip_ranges"] = privateIPRanges(c)
	out["private_domain_bypass"] = privateDomainBypass(c)
	if privateDomainBypass(c) {
		out["private_domain_targets"] = effectivePrivateDomains(c)
	}
	out["geo_strategy"] = activeGeoStrategy(c)
	delete(out, "geo_library")
	refs := M{}
	for _, v := range activeRules(c) {
		r := obj(v)
		if k := geoKind(r); k != "" && yes(r["enabled"]) {
			refs[k] = obj(obj(c["geo_library"])[k])["sha256"]
		}
	}
	out["geo_references"] = refs
	delete(out, "rule_sets")
	delete(out, "active_rule_set")
	return out
}
func (a *App) updateRuleSet(ctx context.Context, j *Job, id string) error {
	a.mu.RLock()
	var previous M
	for _, v := range arr(a.cfg["rule_sets"]) {
		if str(obj(v)["id"]) == id {
			previous = clone(obj(v))
		}
	}
	a.mu.RUnlock()
	if previous == nil || str(previous["source"]) == "" {
		return errors.New("规则集没有更新地址")
	}
	a.mu.Lock()
	attempts := M{}
	_ = readJSON(filepath.Join(a.base, "ruleset-update-attempts.json"), &attempts)
	attempts[id] = now()
	_ = writeJSON(filepath.Join(a.base, "ruleset-update-attempts.json"), attempts)
	a.mu.Unlock()
	a.stage(j, "正在下载并校验规则集")
	rules, e := a.downloadRuleSet(ctx, previous)
	if e != nil {
		return e
	}

	a.mutate.Lock()
	defer a.mutate.Unlock()
	if captureMaintenanceActive(a.base) {
		return errors.New("接管维护期间暂停配置写入")
	}
	a.mu.RLock()
	sets := clone(arr(a.cfg["rule_sets"]))
	a.mu.RUnlock()
	found := false
	for i, v := range sets {
		r := obj(v)
		if str(r["id"]) == id {
			if fingerprint(r) != fingerprint(previous) {
				return errors.New("规则集已被编辑，取消过期更新")
			}
			if yes(r["explicit_rules"]) {
				rules = mergePublicRules(arr(r["rules"]), rules)
				if err := validateRuleSetRules(M{"source_format": r["source_format"], "explicit_rules": true, "rules": rules}); err != nil {
					return err
				}
			}
			r["rules"], r["updated"] = rules, now()
			sets[i] = r
			found = true
		}
	}
	if !found {
		return errors.New("规则集已删除，取消更新")
	}
	if e = a.saveXraySettingsLocked(M{"rule_sets": sets}, uiActionFromContext(ctx)); e != nil {
		return e
	}
	a.audit("rules.update", "规则集已更新", true, M{"id": id, "name": previous["name"], "count": len(rules)}, uiActionFromContext(ctx))
	return nil
}
func (a *App) previewRuleSetUpdate(ctx context.Context, draft M) (M, error) {
	if str(draft["layer"]) == "direct_exception" {
		return a.previewGFWListExceptions(ctx, draft)
	}
	id, profile, source, format := str(draft["id"]), str(draft["profile"]), str(draft["source"]), str(draft["source_format"])
	builtin := format == "domain-list" && ((id == "preset_bypass_cn" && source == communityDirect) || (id == "preset_gfwlist" && source == communityProxy))
	if source == "" || (profile != "bypass_cn" && profile != "gfwlist" && profile != "global") {
		return nil, errors.New("规则集来源或基础模式无效")
	}
	if source == gfwExceptionSource && format == "gfwlist-base64" {
		builtin = true
	}
	if !builtin {
		a.mu.RLock()
		for _, value := range arr(a.cfg["rule_sets"]) {
			saved := obj(value)
			if str(saved["id"]) == id && str(saved["source"]) == source {
				builtin = true
				break
			}
		}
		a.mu.RUnlock()
	}
	if format != "" && format != "json" && format != "domain-list" && format != "gfwlist-base64" {
		return nil, errors.New("规则源格式无效")
	}
	previous := M{"source": source, "source_format": format, "profile": profile}
	var rules []any
	var err error
	if builtin {
		rules, err = a.downloadRuleSet(ctx, previous)
	} else {
		var content string
		content, err = downloadPublicFeed(ctx, source, 2048)
		if err == nil {
			rules, err = decodeRuleSource([]byte(content), previous)
		}
	}
	if err != nil {
		return nil, err
	}
	return M{"ok": true, "rules": rules, "updated": now()}, nil
}

func (a *App) downloadRuleSet(ctx context.Context, previous M) ([]any, error) {
	raw, err := a.downloadRuleSource(ctx, str(previous["source"]))
	if err != nil {
		return nil, err
	}
	return decodeRuleSource(raw, previous)
}

func (a *App) downloadRuleSource(ctx context.Context, source string) ([]byte, error) {
	child, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(child, "GET", source, nil)
	if e != nil {
		return nil, errors.New("规则源地址无效")
	}
	res, e := a.httpClient().Do(req)
	if e != nil {
		return nil, errors.New("规则源下载失败，保留原规则")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New("规则源响应异常，保留原规则")
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, 8*1024*1024+1))
	if e != nil || len(raw) > 8*1024*1024 {
		return nil, errors.New("规则源超过8MiB或未完整下载")
	}
	return raw, nil
}

func (a *App) ruleSetLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			if captureMaintenanceActive(a.base) || !a.moduleEnabled("xray") && !a.moduleEnabled("warp") {
				continue
			}
			a.mu.RLock()
			sets := []any{}
			for _, value := range arr(a.cfg["rule_sets"]) {
				r := obj(value)
				sets = append(sets, M{"id": r["id"], "auto_update": r["auto_update"], "updated": r["updated"], "interval_hours": r["interval_hours"]})
			}
			a.mu.RUnlock()
			attempts := M{}
			_ = readJSON(filepath.Join(a.base, "ruleset-update-attempts.json"), &attempts)
			for _, v := range sets {
				r := obj(v)
				if yes(r["auto_update"]) && now()-max(num(r["updated"]), num(attempts[str(r["id"])])) >= num(first(r["interval_hours"], 24))*3600 {
					_, _ = a.submitAutomatic("更新规则集", "rules.update", func(ctx context.Context, j *Job) error { return a.updateRuleSet(ctx, j, str(r["id"])) })
				}
			}
		}
	}
}

// builtinRuleView exposes only public routing selectors, never node connection data.
func (a *App) builtinRuleView(q url.Values) M {
	profile := q.Get("profile")
	rows := []M{}
	if profile != "bypass_cn" && profile != "gfwlist" && profile != "global" {
		return M{"error": "基础模式无效", "items": []M{}}
	}
	if profile == "gfwlist" {
		data := M{}
		if err := readJSON(filepath.Join(a.base, "rules", "gfwlist_domains.json"), &data); err != nil {
			return M{"error": "本机 GFWList 数据暂不可读取", "items": []M{}}
		}
		for _, kind := range []string{"direct", "proxy"} {
			for _, target := range arr(data[kind]) {
				rows = append(rows, M{"action": kind, "type": "域名及子域名", "target": str(target)})
			}
		}
		rows = append(rows, M{"action": "direct", "type": "默认规则", "target": "未匹配流量"})
	} else {
		if profile == "bypass_cn" {
			rows = append(rows, M{"action": "direct", "type": "系统直连标记", "target": "meta mark / ct mark 0x100cf"})
		}
		rows = append(rows, M{"action": "proxy", "type": "默认规则", "target": "其余已接管公网 TCP/UDP"})
	}
	filtered := []M{}
	query := strings.ToLower(strings.TrimSpace(q.Get("query")))
	for _, row := range rows {
		if query == "" || strings.Contains(strings.ToLower(str(row["target"])), query) {
			filtered = append(filtered, row)
		}
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	offset = max(0, min(offset, len(filtered)))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit < 1 || limit > 100 {
		limit = 50
	}
	return M{"items": filtered[offset:min(len(filtered), offset+limit)], "total": len(filtered), "offset": offset, "limit": limit, "profile": profile}
}
