package gateway

import (
	"strconv"
	"strings"
)

const dnsRuleSnapshotVersionLimit = 12

func dnsActionLabel(action string) string {
	if strings.HasPrefix(action, "proxy-node:") {
		return "指定节点"
	}
	if label, ok := map[string]string{
		"rewrite": "本地应答",
		"direct":  "直连",
		"proxy":   "代理",
		"warp":    "WARP",
		"block":   "阻断",
		"private": "域名指定／系统路由",
	}[action]; ok {
		return label
	}
	return "未确认"
}

func dnsRuleTypeKind(r M) string {
	switch str(r["type"]) {
	case "domain":
		return "域名"
	case "ip":
		return "目标 DNS IP"
	case "any":
		return "默认"
	default:
		return "分流"
	}
}

func dnsPriorityPrefix(r M, fallbackPriority string) string {
	if p := strings.TrimSpace(str(r["_priority"])); p != "" {
		return p
	}
	if strings.TrimSpace(fallbackPriority) != "" {
		return strings.TrimSpace(fallbackPriority)
	}
	if str(r["layer"]) == "fallback" {
		return "default"
	}
	return ""
}

func dnsPriorityNumber(priority string, fallbackPos int) int {
	if strings.HasPrefix(priority, "P") {
		if n, err := strconv.Atoi(strings.TrimPrefix(priority, "P")); err == nil && n > 0 {
			return n
		}
	}
	return fallbackPos
}

func dnsRuleSnapshotID(r M, prefix string, pos int) string {
	if id := strings.TrimSpace(str(r["id"])); id != "" {
		return id
	}
	return prefix + strconv.Itoa(pos)
}

func dnsRuleDisplayName(r M, action, priority string) (string, bool) {
	label := routingRuleName(r)
	if label != "" {
		return priorityRuleLabel(priority, label), true
	}
	kind := dnsRuleTypeKind(r)
	if priority == "default" || str(r["layer"]) == "fallback" {
		kind = "默认"
	}
	return priorityRuleLabel(priority, kind+dnsActionLabel(action)), false
}

func dnsConfiguredUpstreams(c M, action string) []string {
	switch {
	case action == "direct":
		if list, err := directDNSServers(c); err == nil {
			return list
		}
	case action == "proxy", action == "warp", strings.HasPrefix(action, "proxy-node:"):
		if list, err := resolverServers(c, "dns_proxy_servers", defaultProxyDNSServers()); err == nil {
			return list
		}
	}
	return nil
}

func dnsRuleConditions(r M, geoTags []string, upstreams []string) []proxyRuleCondition {
	conditions := []proxyRuleCondition{}
	if len(geoTags) > 0 {
		conditions = append(conditions, proxyRuleCondition{
			Field:  "geosite",
			Label:  "GeoSite 标签",
			Values: append([]string{}, geoTags[:min(len(geoTags), 50)]...),
			Total:  len(geoTags),
		})
	}
	targets := dnsOnlyStrings(r["targets"])
	if len(targets) > 0 {
		field, label := "domain", "目标域名"
		if str(r["type"]) == "ip" {
			field, label = "ip", "原目标 DNS IP"
		}
		conditions = append(conditions, proxyRuleCondition{
			Field:  field,
			Label:  label,
			Values: append([]string{}, targets[:min(len(targets), 200)]...),
			Total:  len(targets),
		})
	}
	if port := strings.TrimSpace(str(r["port"])); port != "" {
		conditions = append(conditions, proxyRuleCondition{
			Field:  "port",
			Label:  "目标端口",
			Values: []string{port},
			Total:  1,
		})
	}
	if netw := strings.TrimSpace(str(r["network"])); netw != "" && netw != "all" {
		conditions = append(conditions, proxyRuleCondition{
			Field:  "network",
			Label:  "传输协议",
			Values: []string{netw},
			Total:  1,
		})
	}
	if len(upstreams) > 0 {
		conditions = append(conditions, proxyRuleCondition{
			Field:  "upstream",
			Label:  "规则上游组",
			Values: append([]string{}, upstreams[:min(len(upstreams), 50)]...),
			Total:  len(upstreams),
		})
	}
	return conditions
}

func buildDNSRuleSnapshots(c M, warp bool) map[string]*proxyRuleSnapshot {
	snaps := map[string]*proxyRuleSnapshot{}
	if c == nil {
		return snaps
	}
	index, _ := c["_dns_rewrites"].(dnsRewriteIndex)
	for name, rec := range index.exact {
		values := rec.addresses()
		snaps["dns-rewrite:"+name] = &proxyRuleSnapshot{
			Name: "DNS 改写", Explanation: "精确匹配本地域名，未配置的记录类型返回空应答，不请求上游。", Action: dnsActionLabel("rewrite"), OutboundTag: "rewrite",
			Conditions: []proxyRuleCondition{
				{Field: "domain", Label: "精确域名", Values: []string{name}, Total: 1},
				{Field: "address", Label: "本地地址", Values: values, Total: len(values)},
			},
		}
	}
	for _, rec := range index.wildcard {
		values := rec.addresses()
		snaps["dns-rewrite:"+rec.Domain] = &proxyRuleSnapshot{
			Name: "DNS 改写 · " + rec.Domain, Explanation: "通配符匹配多级子域名（不含裸域），未配置的记录类型返回空应答，不请求上游。", Action: dnsActionLabel("rewrite"), OutboundTag: "rewrite",
			Conditions: []proxyRuleCondition{
				{Field: "domain", Label: "通配符域名", Values: []string{rec.Domain}, Total: 1},
				{Field: "address", Label: "本地地址", Values: values, Total: len(values)},
			},
		}
	}
	// 1. 域名指定上游（仅在未命中 DNS 改写时使用）
	for _, v := range arr(c["dns_private_upstreams"]) {
		row := obj(v)
		if !dnsPrivateEnabled(row) {
			continue
		}
		servers, err := dnsServers(row["servers"])
		if err != nil {
			continue
		}
		for _, suffix := range dnsPrivateSuffixes(row) {
			if suffix == "" {
				continue
			}
			id := "dns-private-upstream:" + suffix
			snaps[id] = &proxyRuleSnapshot{
				Name:        "DNS例外 · 域名指定上游",
				Explanation: "命中「域名指定上游」后缀条件时，优先发往指定专用 DNS，不进入分流规则集。",
				Position:    1,
				Action:      dnsActionLabel("private"),
				OutboundTag: "private",
				Conditions: []proxyRuleCondition{
					{Field: "domain", Label: "目标域名", Values: []string{"*." + suffix}, Total: 1},
					{Field: "upstream", Label: "指定上游", Values: append([]string{}, servers...), Total: len(servers)},
				},
			}
		}
	}

	// 2. P2 本地域名直连 / WARP 本地域名 / 系统本地域名
	privateTargets := effectivePrivateDomains(c)
	directServers := dnsConfiguredUpstreams(c, "direct")
	proxyServers := dnsConfiguredUpstreams(c, "proxy")

	snaps["dns-private-domain"] = &proxyRuleSnapshot{
		Name:        "P2 · 私有域名直连",
		Explanation: "命中「私有域名直连」列表时，优先走直连 DNS 上游，不走代理分流。",
		Position:    2,
		Action:      dnsActionLabel("direct"),
		OutboundTag: "direct",
		Conditions: []proxyRuleCondition{
			{Field: "domain", Label: "目标域名", Values: append([]string{}, privateTargets[:min(len(privateTargets), 200)]...), Total: len(privateTargets)},
			{Field: "upstream", Label: "规则上游组", Values: append([]string{}, directServers...), Total: len(directServers)},
		},
	}
	snaps["dns-warp-private-domain"] = &proxyRuleSnapshot{
		Name:        "WARP 本地域名直连",
		Explanation: "单标签主机名、私有域名列表、.home.arpa/.arpa 或系统搜索域命中本地域名条件时，按系统路由直查本地上游。",
		Action:      dnsActionLabel("private"),
		OutboundTag: "private",
		Conditions: []proxyRuleCondition{
			{Field: "domain", Label: "目标域名", Values: append([]string{}, privateTargets[:min(len(privateTargets), 200)]...), Total: len(privateTargets)},
		},
	}
	snaps["dns-system-private"] = &proxyRuleSnapshot{
		Name:        "DNS例外 · 系统本地域名上游",
		Explanation: "当前未开启代理接管，本地域名通过系统默认上游解析。",
		Position:    1,
		Action:      dnsActionLabel("private"),
		OutboundTag: "private",
		Conditions: []proxyRuleCondition{
			{Field: "domain", Label: "目标域名", Values: append([]string{}, privateTargets[:min(len(privateTargets), 200)]...), Total: len(privateTargets)},
		},
	}
	snaps["dns-system-direct"] = &proxyRuleSnapshot{
		Name:        "default · 系统直连上游",
		Explanation: "当前未开启代理接管，按系统直连 DNS 上游解析。",
		Position:    1,
		Action:      dnsActionLabel("direct"),
		OutboundTag: "direct",
		Conditions: []proxyRuleCondition{
			{Field: "upstream", Label: "规则上游组", Values: append([]string{}, directServers...), Total: len(directServers)},
		},
	}

	// 3. 规则集明细（WARP 或 Xray/LAN）
	if warp {
		// WARP also handles single-label names and system search suffixes.
		// Only a verified private-domain list hit is an editor P2 decision.
		private := *snaps["dns-warp-private-domain"]
		private.Name, private.Position = "P2 · 私有域名直连", 2
		private.Explanation = "命中私有域名直连列表，按系统路由查询本地上游。"
		snaps["dns-warp-private-rule"] = &private
		if p, ok := c["_warp_policy"].(*warpRoutingPolicy); ok && p != nil {
			for i, v := range p.rules {
				r := obj(v)
				if str(r["port"]) != "" {
					continue
				}
				action := str(r["action"])
				if action == "proxy" {
					action = "warp"
				}
				prio := ""
				if i < len(p.priorities) {
					prio = p.priorities[i]
				}
				prio = dnsPriorityPrefix(r, prio)
				var geoTags []string
				if i < len(p.geoTags) {
					geoTags = p.geoTags[i]
				}
				if len(geoTags) == 0 {
					geoTags = dnsOnlyStrings(r["_geo_tags"])
				}
				pos := dnsPriorityNumber(prio, i+1)
				id := dnsRuleSnapshotID(r, "warp-dns-rule-", i+1)
				name, _ := dnsRuleDisplayName(r, action, prio)
				expl := "按活动规则集顺序匹配，前面的 DNS 规则未命中且满足本条条件时，按「" + dnsActionLabel(action) + "」方式解析。"
				if prio == "default" || str(r["layer"]) == "fallback" {
					expl = "这是默认兜底规则：前面所有域名与例外规则均未命中时，按「" + dnsActionLabel(action) + "」方式解析。"
				}
				snaps[id] = &proxyRuleSnapshot{
					Name:        name,
					Explanation: expl,
					Position:    pos,
					Action:      dnsActionLabel(action),
					OutboundTag: action,
					Conditions:  dnsRuleConditions(r, geoTags, dnsConfiguredUpstreams(c, action)),
				}
			}
			fallbackPos := len(p.rules) + 1
			snaps["warp-dns-default-warp"] = &proxyRuleSnapshot{
				Name:        "default · 默认WARP",
				Explanation: "活动分流规则均未命中时的默认兜底策略：通过 WARP 隧道查询代理 DNS 上游。",
				Position:    fallbackPos,
				Action:      dnsActionLabel("warp"),
				OutboundTag: "warp",
				Conditions: []proxyRuleCondition{
					{Field: "upstream", Label: "规则上游组", Values: append([]string{}, proxyServers...), Total: len(proxyServers)},
				},
			}
			snaps["warp-dns-default-direct"] = &proxyRuleSnapshot{
				Name:        "default · 默认直连",
				Explanation: "活动分流规则均未命中时的默认兜底策略：通过物理网络直连查询直连 DNS 上游。",
				Position:    fallbackPos,
				Action:      dnsActionLabel("direct"),
				OutboundTag: "direct",
				Conditions: []proxyRuleCondition{
					{Field: "upstream", Label: "规则上游组", Values: append([]string{}, directServers...), Total: len(directServers)},
				},
			}
		}
		return snaps
	}

	if domains := dnsOnlyStrings(c["_vpn_domains"]); len(domains) > 0 {
		snaps["dns-vpn-excluded"] = &proxyRuleSnapshot{Name: "VPN 排除域名直连", Explanation: "命中 VPN 排除，直接使用直连 DNS 上游，失败不跨组。", Action: dnsActionLabel("direct"), OutboundTag: "direct", Conditions: []proxyRuleCondition{{Field: "domain", Label: "排除域名", Values: domains[:min(200, len(domains))], Total: len(domains)}}}
	}
	rules := activeRules(c)
	for i, v := range rules {
		r := obj(v)
		if r["type"] == "ip" && str(r["port"]) == "" && r["layer"] != "fallback" {
			continue
		}
		if !yes(r["enabled"]) || str(r["protocol"]) != "" || !dnsRulePort(str(r["port"])) {
			continue
		}
		prio := dnsPriorityPrefix(r, "")
		pos := dnsPriorityNumber(prio, i+1)
		id := dnsRuleSnapshotID(r, "dns-rule-", i+1)
		geoTags := dnsOnlyStrings(r["_geo_tags"])
		action := str(r["action"])
		nodeUnavailable := false
		if node := str(r["node_id"]); action == "proxy" && node != "" {
			if port := int(num(obj(c["_dns_node_ports"])[node])); port >= 16100 && port <= 65535 {
				action = "proxy-node:" + strconv.Itoa(port)
			} else {
				action = "block"
				nodeUnavailable = true
			}
		}
		name, _ := dnsRuleDisplayName(r, action, prio)
		expl := "按活动规则集顺序匹配，前面的 DNS 规则未命中且满足本条条件时，按「" + dnsActionLabel(action) + "」方式解析。"
		if nodeUnavailable {
			expl = "命中本条指定节点规则，但对应节点端口当前不可用，DNS 解析已按阻断处理以避免泄漏。"
		} else if prio == "default" || str(r["layer"]) == "fallback" {
			expl = "这是默认兜底规则：前面所有域名与例外规则均未命中时，按「" + dnsActionLabel(action) + "」方式解析。"
		}
		snaps[id] = &proxyRuleSnapshot{
			Name:        name,
			Explanation: expl,
			Position:    pos,
			Action:      dnsActionLabel(action),
			OutboundTag: action,
			Conditions:  dnsRuleConditions(r, geoTags, dnsConfiguredUpstreams(c, action)),
		}
	}

	fallbackPos := len(rules) + ruleSetFirstRulePriority(c)
	snaps["dns-force-proxy"] = &proxyRuleSnapshot{
		Name:        "DNS例外 · 强制代理 DNS",
		Explanation: "已开启「强制代理 DNS」，未命中显式规则的域名统一走代理 DNS 上游解析。",
		Position:    fallbackPos,
		Action:      dnsActionLabel("proxy"),
		OutboundTag: "proxy",
		Conditions: []proxyRuleCondition{
			{Field: "upstream", Label: "规则上游组", Values: append([]string{}, proxyServers...), Total: len(proxyServers)},
		},
	}
	snaps["dns-default-proxy"] = &proxyRuleSnapshot{
		Name:        "default · 默认代理",
		Explanation: "规则集内显式规则均未命中时，按当前规则集默认动作走代理 DNS 上游。",
		Position:    fallbackPos,
		Action:      dnsActionLabel("proxy"),
		OutboundTag: "proxy",
		Conditions: []proxyRuleCondition{
			{Field: "upstream", Label: "规则上游组", Values: append([]string{}, proxyServers...), Total: len(proxyServers)},
		},
	}
	snaps["dns-default-direct"] = &proxyRuleSnapshot{
		Name:        "default · 默认直连",
		Explanation: "规则集内显式规则均未命中时，按当前规则集默认动作走直连 DNS 上游，是否跨组回退取决于 DNS 回退设置。",
		Position:    fallbackPos,
		Action:      dnsActionLabel("direct"),
		OutboundTag: "direct",
		Conditions: []proxyRuleCondition{
			{Field: "upstream", Label: "规则上游组", Values: append([]string{}, directServers...), Total: len(directServers)},
		},
	}
	snaps["dns-cn-direct"] = &proxyRuleSnapshot{
		Name:        "内置 · .cn 域名直连",
		Explanation: "兼容模式内置规则：.cn 后缀域名优先走直连 DNS 上游。",
		Position:    fallbackPos,
		Action:      dnsActionLabel("direct"),
		OutboundTag: "direct",
		Conditions: []proxyRuleCondition{
			{Field: "domain", Label: "目标域名", Values: []string{"*.cn", "cn"}, Total: 2},
			{Field: "upstream", Label: "规则上游组", Values: append([]string{}, directServers...), Total: len(directServers)},
		},
	}
	directList := dnsOnlyStrings(c["_direct_domains"])
	snaps["dns-list-direct"] = &proxyRuleSnapshot{
		Name:        "内置 · 直连域名清单",
		Explanation: "命中本地直连域名清单，走直连 DNS 上游。",
		Position:    fallbackPos,
		Action:      dnsActionLabel("direct"),
		OutboundTag: "direct",
		Conditions: []proxyRuleCondition{
			{Field: "domain", Label: "目标域名", Values: append([]string{}, directList[:min(len(directList), 200)]...), Total: len(directList)},
			{Field: "upstream", Label: "规则上游组", Values: append([]string{}, directServers...), Total: len(directServers)},
		},
	}
	proxyList := dnsOnlyStrings(c["_proxy_domains"])
	snaps["dns-list-proxy"] = &proxyRuleSnapshot{
		Name:        "内置 · 代理域名清单",
		Explanation: "命中本地代理域名清单（GFW），走代理 DNS 上游。",
		Position:    fallbackPos,
		Action:      dnsActionLabel("proxy"),
		OutboundTag: "proxy",
		Conditions: []proxyRuleCondition{
			{Field: "domain", Label: "目标域名", Values: append([]string{}, proxyList[:min(len(proxyList), 200)]...), Total: len(proxyList)},
			{Field: "upstream", Label: "规则上游组", Values: append([]string{}, proxyServers...), Total: len(proxyServers)},
		},
	}
	snaps["dns-fallback-direct"] = &proxyRuleSnapshot{
		Name:        "default · 默认直连",
		Explanation: "所有显式规则与内置清单均未命中时的兜底策略：走直连 DNS 上游。",
		Position:    fallbackPos,
		Action:      dnsActionLabel("direct"),
		OutboundTag: "direct",
		Conditions: []proxyRuleCondition{
			{Field: "upstream", Label: "规则上游组", Values: append([]string{}, directServers...), Total: len(directServers)},
		},
	}
	return snaps
}

func (s *dnsObservationStore) registerRuleSnapshots(version string, snaps map[string]*proxyRuleSnapshot) {
	if version == "" || len(snaps) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.registerRuleSnapshotsLocked(version, snaps)
}

func (s *dnsObservationStore) registerRuleSnapshotsLocked(version string, snaps map[string]*proxyRuleSnapshot) {
	if version == "" || len(snaps) == 0 {
		return
	}
	if s.ruleVersions == nil {
		s.ruleVersions = map[string]map[string]*proxyRuleSnapshot{}
	}
	if existing, ok := s.ruleVersions[version]; ok {
		for k, v := range snaps {
			if existing[k] == nil {
				existing[k] = v
			}
		}
		return
	}
	copied := make(map[string]*proxyRuleSnapshot, len(snaps))
	for k, v := range snaps {
		copied[k] = v
	}
	s.ruleVersions[version] = copied
	s.versionOrder = append(s.versionOrder, version)
	for len(s.versionOrder) > dnsRuleSnapshotVersionLimit {
		evict := s.versionOrder[0]
		s.versionOrder = s.versionOrder[1:]
		delete(s.ruleVersions, evict)
	}
}

func (s *dnsObservationStore) lookupRuleSnapshotLocked(version, ruleID string) *proxyRuleSnapshot {
	if version == "" || ruleID == "" || s.ruleVersions == nil {
		return nil
	}
	if byID := s.ruleVersions[version]; byID != nil {
		return byID[ruleID]
	}
	return nil
}

func (a *App) registerDNSRuntimeSnapshots(rt *dnsRuntimePolicy) {
	if a == nil || rt == nil {
		return
	}
	if v := str(rt.lan["_dns_policy_version"]); v != "" {
		a.dnsObservations.registerRuleSnapshots(v, buildDNSRuleSnapshots(rt.lan, false))
	}
	if v := str(rt.warp["_dns_policy_version"]); v != "" {
		a.dnsObservations.registerRuleSnapshots(v, buildDNSRuleSnapshots(rt.warp, true))
	}
}

func (a *App) registerDNSWireSnapshots(p *dnsPolicyWire) {
	if a == nil || p == nil {
		return
	}
	if rt, err := p.compile(); err == nil {
		a.registerDNSRuntimeSnapshots(rt)
	}
}
