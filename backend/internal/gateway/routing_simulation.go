package gateway

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
)

// Only merge editable selectors. In particular the client cannot supply an
// engine file, node port, Geo database path or the contents of an outbound.
func (a *App) simulateRoute(d M) (M, error) {
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(str(d["domain"]))), ".")
	ip := strings.TrimSpace(str(d["ip"]))
	netw, proto := str(d["network"]), str(d["protocol"])
	port, err := integer(d["port"], 1, 65535)
	if err != nil || (netw != "tcp" && netw != "udp") || (proto != "" && !supportedApplicationProtocol(proto)) {
		return nil, errors.New("请选择有效的协议，端口范围为 1～65535")
	}
	if !yes(d["warp"]) && proto == "quic" && netw != "udp" {
		return nil, errors.New("QUIC 需要使用 UDP")
	}
	if (name == "" && ip == "") || (name != "" && (!validDNSSuffix(name) || net.ParseIP(name) != nil)) || (ip != "" && net.ParseIP(ip) == nil) {
		return nil, errors.New("请填写有效域名或目标 IP，域名中不要包含协议、端口或路径")
	}
	if ip != "" {
		ip = net.ParseIP(ip).String()
	}
	resolver := str(d["resolver"])
	dnsNet := firstNonempty(str(d["dns_network"]), "udp")
	if (resolver != "" && net.ParseIP(resolver) == nil) || (dnsNet != "udp" && dnsNet != "tcp") {
		return nil, errors.New("请检查原 DNS 地址与 DNS 传输协议")
	}
	a.mu.RLock()
	cfg := dnsCompileConfig(a.cfg)
	for _, k := range []string{"block_proxy_quic", "geo_strategy", "selected"} {
		cfg[k] = a.cfg[k]
	}
	cfg["selected"] = firstNonempty(a.active, str(cfg["selected"]))
	old := M{"rule_sets": clone(a.cfg["rule_sets"]), "custom_rules": clone(a.cfg["custom_rules"])}
	a.mu.RUnlock()
	cfg["rule_sets"] = clone(old["rule_sets"])
	draft := obj(d["draft"])
	for _, k := range []string{"rule_sets", "custom_rules", "active_rule_set", "route_profile", "dns_rewrites", "dns_private_upstreams", "dns_force_proxy", "dns_direct_fallback", "dns_direct_servers", "dns_proxy_servers", "vpn_exclusions", "bypass_ips", "capture_exclusions", "block_proxy_quic", "geo_strategy"} {
		if v, ok := draft[k]; ok {
			cfg[k] = v
		}
	}
	if err := hydrateRuleTargets(cfg, old); err != nil {
		return nil, err
	}
	if err := validateRuleSets(cfg); err != nil {
		return nil, err
	}
	if err := validateCustomRules(cfg); err != nil {
		return nil, err
	}
	if err := validateObservationPolicy(cfg); err != nil {
		return nil, err
	}
	if _, err := normalizeVPNExclusions(cfg["vpn_exclusions"]); err != nil {
		return nil, err
	}
	if r := activeRuleSetObj(cfg); r != nil {
		cfg["route_profile"] = r["profile"]
	}
	plan := compileRoutingPlan(cfg)
	names := plan.ruleNames()
	// Keep the original tag for evidence and conflict checks. The operator
	// sees the editor's priority and name, including on derived QUIC blocks.
	labelFor := func(tag string) string {
		priority := strings.TrimSuffix(tag, ".quic")
		label := priority
		if name := names[priority]; name != "" {
			label = priorityRuleLabel(priority, name)
		} else if priority == "default" || strings.HasPrefix(priority, "legacy.default.") {
			label = "默认规则"
		}
		if tag != priority {
			return quicBlockLabel(label)
		}
		return label
	}
	available := enabledRuleNodes(cfg)
	resolved, err := a.resolveGeoRules(cfg, plan.rows)
	if err != nil {
		return nil, err
	}
	warnings := append(plan.conflicts(available), plan.coverage(resolved)...)
	result := M{"warnings": warnings, "dns": "未提供域名", "rule": "—", "fallback": false}
	rewrites, err := normalizeDNSRewrites(cfg)
	if err != nil {
		return nil, err
	}
	if err := installDNSRewrites(cfg, rewrites); err != nil {
		return nil, err
	}
	rewritten := false
	if name != "" {
		if rec, hit := dnsRewriteMatch(cfg, name); hit {
			rewritten = true
			result["dns"] = "DNS 改写 · 本地应答 · " + strings.Join(rec.addresses(), "、")
			if strings.HasPrefix(rec.Domain, "*.") {
				result["dns_source"] = "通配符匹配 " + rec.Domain + "（多级子域名，不含裸域），TTL 60 秒，未配置的类型返回空应答，不请求上游"
			} else {
				result["dns_source"] = "精确匹配，TTL 60 秒，未配置的类型返回空应答，不请求上游"
			}
			if suffix, _ := dnsPrivateMatch(cfg, name); suffix != "" {
				if strings.HasPrefix(rec.Domain, "*.") {
					warnings = append(warnings, "通配符改写 "+rec.Domain+" 优先于域名指定上游 "+suffix+"。")
				} else {
					warnings = append(warnings, "改写优先于域名指定上游 "+suffix+"，仅限该精确域名。")
				}
			}
		}
	}
	if name != "" && ip == "" {
		warnings = append(warnings, "未提供目标 IP，无法判断仅按 IP 或网段匹配的规则。")
	}
	if ip != "" && (captureBypassAddress(privateIPRanges(cfg), ip) || vpnExcludedTarget(cfg, "", ip)) {
		result["rule"] = "接管前排除"
		result["action"] = "直连"
	}
	if yes(d["warp"]) {
		p, e := a.compileWarpRoutingPolicy(cfg)
		if e != nil {
			return nil, e
		}
		warpLabel := func(idx int, fallback string) string {
			r, tag := obj(p.rules[idx]), p.priorities[idx]
			if display := routingRuleName(r); display != "" {
				return priorityRuleLabel(tag, display)
			}
			return firstNonempty(labelFor(tag), fallback)
		}
		cache := M{}
		if name != "" && !rewritten {
			if _, servers := dnsPrivateMatch(cfg, name); len(servers) > 0 {
				result["dns"] = "域名指定上游"
			} else if warpPrivateName(cfg, name) {
				_, label := warpPrivateDecision(cfg, name)
				result["dns"] = label + " · 系统路由"
			} else {
				act, _, idx, e := warpDNSDecisionIndexed(M{"_warp_policy": p}, name)
				if e != nil {
					return nil, e
				}
				label := "默认规则"
				if idx >= 0 {
					tag := p.priorities[idx]
					label = warpLabel(idx, "域名规则")
					result["dns_source"] = a.explainSelector(cfg, plan, resolved, tag, name, ip)
				}
				result["dns"] = label + " · " + dnsActionLabel(act)
			}
		}
		// Packet routing still uses the supplied mapping after a local reply.
		if name != "" && ip != "" {
			cache[name] = M{ip: now() + 60}
		}
		if result["action"] == nil {
			if ip == "" {
				result["action"] = "需要目标 IP 才能模拟 WARP 地址集"
			} else {
				act, idx := p.packetDecision(cache, ip, netw, port)
				if act == "proxy" {
					act = "warp"
				}
				result["action"] = routeActionLabel(act)
				result["rule"] = "默认规则"
				if idx >= 0 {
					result["rule"] = firstNonempty(p.priorities[idx], "内置或排除规则")
					result["rule_label"] = warpLabel(idx, "内置或排除规则")
					result["source"] = a.explainSelector(cfg, plan, resolved, str(result["rule"]), name, ip)
				}
			}
		}
		warnings = append(warnings, "仅 WARP 按智能 DNS 和输入的域名与 IP 映射推演，实际结果还取决于地址集和系统搜索域。")
		result["warnings"] = warnings
		return result, nil
	}
	if name != "" && !rewritten {
		tmp := &App{cfg: cfg, base: a.base}
		c := newLANResolver(tmp).policySnapshot()
		if yes(c["geo_error"]) {
			return nil, errors.New("DNS 策略编译失败，请检查共享规则库")
		}
		obs := &dnsQueryObservation{}
		ctx := context.WithValue(context.Background(), dnsObservationContextKey{}, obs)
		action, fb := a.lanDNSDecisionContext(ctx, c, name, resolver, dnsNet)
		priority, _, _ := strings.Cut(obs.Rule, " · ")
		result["dns_source"] = a.explainSelector(cfg, plan, resolved, priority, name, resolver)
		result["dns"] = obs.Rule + " · " + dnsActionLabel(action)
		result["fallback"] = fb
		if resolver == "" && dnsNeedsOriginalIP(c) {
			warnings = append(warnings, "未提供原 DNS 地址，无法核对指定 DNS IP 的 53 端口规则。")
		}
	}
	selected := firstNonempty(str(cfg["selected"]), "current")
	outs := []any{warpEngineOutbound(), M{"tag": "out-direct", "protocol": "freedom"}, M{"tag": "out-block", "protocol": "blackhole"}}
	for id := range available {
		outs = append(outs, M{"tag": "out-" + id, "protocol": "socks"})
	}
	if !available[selected] && selected != "direct" && selected != "warp" {
		outs = append(outs, M{"tag": "out-" + selected, "protocol": "socks"})
	}
	direct, err := directDNSServers(cfg)
	if err != nil {
		return nil, err
	}
	rows, err := a.compileTunRules(plan, cfg, resolved, direct, selected, available, outs, nil)
	if err != nil {
		return nil, err
	}
	if result["action"] == nil {
		chosen := ""
		for _, v := range rows {
			r := obj(v)
			if !simulationMatch(r, name, ip, netw, proto, port) {
				continue
			}
			tag := firstNonempty(str(r["ruleTag"]), "内置规则")
			act := strings.TrimPrefix(str(r["outboundTag"]), "out-")
			if result["action"] == nil {
				chosen = act
				result["rule"] = tag
				result["rule_label"] = labelFor(tag)
				if act == "block" && strings.HasSuffix(tag, ".quic") {
					result["rule_note"] = quicBlockExplanation
				}
				result["source"] = a.explainSelector(cfg, plan, resolved, tag, name, ip)
				result["action"] = routeActionLabel(act)
				if act != "direct" && act != "block" && act != "warp" && act != "current" {
					result["action"] = "代理 · " + act
				}
			} else if tag != "default" && !strings.HasPrefix(tag, "default.") && !strings.HasSuffix(str(result["rule"]), ".quic") && act != chosen {
				warnings = append(warnings, fmt.Sprintf("本次输入还命中 %s，优先使用 %s。", labelFor(tag), result["rule_label"]))
				break
			}
		}
	}
	if result["action"] == nil {
		result["rule"] = "默认规则"
		result["action"] = routeActionLabel(plan.fallback)
		if plan.fallback == "proxy" {
			result["action"] = routeActionLabel(selected)
		}
	}
	result["warnings"] = warnings
	return result, nil
}

func routeActionLabel(s string) string {
	switch s {
	case "direct":
		return "直连"
	case "block":
		return "阻断"
	case "warp":
		return "WARP"
	}
	return "代理"
}

func simulationMatch(r M, name, ip, network, proto string, port int) bool {
	if n := str(r["network"]); n != "" && !slices.Contains(strings.Split(n, ","), network) {
		return false
	}
	if protocols := stringSlice(r["protocol"]); len(protocols) > 0 && !slices.Contains(protocols, proto) {
		return false
	}
	if !slices.ContainsFunc(strings.Split(str(r["port"]), ","), func(s string) bool { return dnsDiagnosticPortMatches(s, port) }) {
		return false
	}
	if domains := stringSlice(r["domain"]); len(domains) > 0 {
		return name != "" && slices.ContainsFunc(domains, func(s string) bool { return dnsDomainMatches(name, s) })
	}
	if ips := stringSlice(r["ip"]); len(ips) > 0 {
		return ip != "" && slices.ContainsFunc(ips, func(s string) bool { return dnsDiagnosticAddressMatches(s, ip) })
	}
	return true
}

// Detect definite collisions in linear time without claiming regex equivalence.
func (p routingPlan) conflicts(nodes map[string]bool) []string {
	type firstHit struct{ tag, action string }
	seen := map[string]firstHit{}
	warnings := []string{}
	for i, v := range p.rows {
		r := obj(v)
		if !yes(r["enabled"]) {
			continue
		}
		tag := rulePriority(r, i, p.first)
		node := str(r["node_id"])
		if node != "" && !nodes[node] {
			warnings = append(warnings, tag+" 指定节点不可用，命中时将阻断。")
		}
		kind := str(r["type"])
		targets := arr(r["targets"])
		if kind == "any" {
			targets = []any{"*"}
		}
		for _, v := range targets {
			t := str(v)
			if kind == "domain" && !strings.HasPrefix(t, "regexp:") {
				t = strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(t, "domain:"), "*."))
			}
			key := strings.Join([]string{kind, t, str(r["network"]), str(r["protocol"]), str(r["port"])}, "\x00")
			act := str(r["action"]) + "/" + node
			if prev, ok := seen[key]; ok && prev.tag != tag {
				why := "条件重复"
				if prev.action != act {
					why = "相同条件的出口冲突"
				}
				warnings = append(warnings, fmt.Sprintf("%s 与 %s %s，重叠目标优先使用 %s。", prev.tag, tag, why, prev.tag))
				break
			}
			seen[key] = firstHit{tag, act}
		}
		if len(warnings) >= 20 {
			warnings = append(warnings, "其余提示已折叠。")
			break
		}
	}
	return warnings
}
