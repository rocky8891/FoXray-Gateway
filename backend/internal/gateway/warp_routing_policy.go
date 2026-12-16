package gateway

import (
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// WARP transports IP packets. Classify before policy routing instead of
// capturing only web ports while sending every public DNS query to WARP.
type warpRoutingPolicy struct {
	version    string
	rules      []any
	priorities []string
	geoTags    [][]string
	fallback   string
}

func (a *App) compileWarpRoutingPolicy(c M) (*warpRoutingPolicy, error) {
	rows := []any{}
	priorities := []string{}
	geoTags := [][]string{}
	plan := compileRoutingPlan(c)
	if domains := plan.excluded; len(domains) > 0 {
		rows = append(rows, M{"enabled": true, "type": "domain", "targets": domains, "network": "all", "action": "direct"})
		priorities = append(priorities, "")
		geoTags = append(geoTags, nil)
	}
	if len(plan.private) > 0 {
		rows = append(rows, M{"enabled": true, "type": "domain", "targets": plan.private, "network": "all", "action": "direct"})
		priorities = append(priorities, "P2")
		geoTags = append(geoTags, nil)
	}
	for idx, v := range plan.rows {
		if yes(obj(v)["enabled"]) {
			rows = append(rows, v)
			tag := rulePriority(obj(v), idx, plan.first)
			priorities = append(priorities, tag)
			if geoKind(obj(v)) != "" {
				geoTags = append(geoTags, dnsOnlyStrings(obj(v)["targets"]))
			} else {
				geoTags = append(geoTags, nil)
			}
		}
	}
	resolved, err := a.resolveGeoRules(c, rows)
	if err != nil {
		return nil, err
	}
	// Legacy configurations lack explicit public-list rows. WARP uses GFW
	// selection with direct fallback unless an explicit choice exists.
	if !explicitRuleSet(c) && str(c["route_profile"]) != "global" {
		domains := M{}
		if err := readJSON(filepath.Join(a.base, "rules", "gfwlist_domains.json"), &domains); err != nil {
			return nil, errors.New("WARP 分流需要本地 GFW 域名规则，请先更新规则源")
		}
		for _, action := range []string{"direct", "proxy"} {
			if len(arr(domains[action])) > 0 {
				resolved = append(resolved, M{"enabled": true, "type": "domain", "network": "all", "action": action, "targets": domains[action]})
				priorities = append(priorities, "")
				geoTags = append(geoTags, nil)
			}
		}
	}
	fallback := plan.fallback
	for i, v := range resolved {
		r := obj(v)
		if str(r["protocol"]) != "" {
			return nil, ruleContext(priorities[i], r, errors.New("仅 WARP 接管不能识别 HTTP/TLS/QUIC 等应用协议，请移除此条件或使用 Xray 接管"))
		}
		if str(r["node_id"]) != "" {
			return nil, ruleContext(priorities[i], r, errors.New("仅 WARP 接管不能使用指定 Xray 节点，请改为 WARP 或使用 Xray 接管"))
		}
	}
	p := &warpRoutingPolicy{rules: resolved, priorities: priorities, geoTags: geoTags, fallback: fallback}
	p.version = fingerprint(M{"rules": resolved, "fallback": fallback, "exclusions": c["capture_exclusions"], "bypass": c["bypass_ips"]})[:16]
	return p, nil
}

func (p *warpRoutingPolicy) setName(i int) string { return fmt.Sprintf("d_%s_%d", p.version, i) }
func warpRuleNetwork(r M) string {
	n := str(r["network"])
	if n == "all" || (n == "tcp,udp" && str(r["port"]) == "") {
		return "{ tcp, udp, icmp }"
	}
	if n == "tcp,udp" {
		return "{ tcp, udp }"
	}
	return n
}
func warpRuleVerdict(action string) string {
	if action == "block" {
		return "counter drop"
	}
	if action == "direct" {
		return "counter return"
	}
	return "counter meta mark set 0x40000000 ct mark set 0x40000000 return"
}

// Prediction for diagnostics uses the same ordered selectors and live DNS cache.
// It never turns this prediction into an observation of an actual packet.
func (p *warpRoutingPolicy) packetAction(cache M, target, network string, port int) string {
	act, _ := p.packetDecision(cache, target, network, port)
	return act
}
func (p *warpRoutingPolicy) packetDecision(cache M, target, network string, port int) (string, int) {
	for idx, v := range p.rules {
		r := obj(v)
		n := warpRuleNetwork(r)
		if !strings.Contains(n, network) {
			continue
		}
		if ports := str(r["port"]); ports != "" {
			matched := false
			for _, part := range strings.Split(ports, ",") {
				bounds := strings.Split(part, "-")
				lo, _ := strconv.Atoi(bounds[0])
				hi := lo
				if len(bounds) == 2 {
					hi, _ = strconv.Atoi(bounds[1])
				}
				if port >= lo && port <= hi {
					matched = true
				}
			}
			if !matched {
				continue
			}
		}
		matched := r["type"] == "any"
		if r["type"] == "ip" {
			address, _ := netip.ParseAddr(target)
			for _, v := range arr(r["targets"]) {
				if ip, e := netip.ParseAddr(str(v)); e == nil && ip == address {
					matched = true
				}
				if prefix, e := netip.ParsePrefix(str(v)); e == nil && prefix.Contains(address) {
					matched = true
				}
			}
		}
		if r["type"] == "domain" {
			for domain, items := range cache {
				if num(obj(items)[target]) <= now() {
					continue
				}
				for _, v := range arr(r["targets"]) {
					if dnsDomainMatches(domain, str(v)) {
						matched = true
						break
					}
				}
			}
		}
		if matched {
			return str(r["action"]), idx
		}
	}
	return p.fallback, -1
}
func warpRuleVerdictWithObs(action, proto string, ruleCode uint32, recordObs bool) string {
	if action == "block" {
		return "counter drop"
	}
	if action == "direct" {
		return "counter return"
	}
	if recordObs && (proto == "tcp" || proto == "udp") {
		return fmt.Sprintf("counter meta mark set 0x40000000 ct mark set 0x40000000 add @obs_rule_%s { ct original ip saddr . ct original proto-src . ct original ip daddr . ct original proto-dst : 0x%08x } return", proto, ruleCode)
	}
	return "counter meta mark set 0x40000000 ct mark set 0x40000000 return"
}

func (p *warpRoutingPolicy) nftDefinitions() string {
	var b strings.Builder
	fmt.Fprintf(&b, " chain policy_version_%s { }\n", p.version)
	b.WriteString(" map obs_rule_tcp { type ipv4_addr . inet_service . ipv4_addr . inet_service : mark; flags dynamic,timeout; timeout 10m; size 4096; }\n")
	b.WriteString(" map obs_rule_udp { type ipv4_addr . inet_service . ipv4_addr . inet_service : mark; flags dynamic,timeout; timeout 10m; size 4096; }\n")
	b.WriteString(" map obs_snat_host_tcp { type ipv4_addr . inet_service . ipv4_addr . inet_service : ipv4_addr . inet_service; flags dynamic,timeout; timeout 10m; size 4096; }\n")
	b.WriteString(" map obs_snat_host_udp { type ipv4_addr . inet_service . ipv4_addr . inet_service : ipv4_addr . inet_service; flags dynamic,timeout; timeout 10m; size 4096; }\n")
	b.WriteString(" map obs_snat_lan_tcp { type ipv4_addr . inet_service . ipv4_addr . inet_service : ipv4_addr . inet_service; flags dynamic,timeout; timeout 10m; size 4096; }\n")
	b.WriteString(" map obs_snat_lan_udp { type ipv4_addr . inet_service . ipv4_addr . inet_service : ipv4_addr . inet_service; flags dynamic,timeout; timeout 10m; size 4096; }\n")
	for i, v := range p.rules {
		r := obj(v)
		if r["type"] == "domain" {
			fmt.Fprintf(&b, " set %s { type ipv4_addr; flags timeout; timeout 10m; size 65536; }\n", p.setName(i))
		}
		if r["type"] == "ip" {
			targets := []string{}
			for _, v := range arr(r["targets"]) {
				if ip, e := netip.ParseAddr(str(v)); e == nil && ip.Is4() {
					targets = append(targets, ip.String())
				} else if prefix, e := netip.ParsePrefix(str(v)); e == nil && prefix.Addr().Is4() {
					targets = append(targets, prefix.Masked().String())
				}
			}
			fmt.Fprintf(&b, " set ip_%d { type ipv4_addr; flags interval; auto-merge;", i)
			if len(targets) > 0 {
				fmt.Fprintf(&b, " elements = { %s };", strings.Join(targets, ", "))
			}
			b.WriteString(" }\n")
		}
	}
	b.WriteString(" chain classify {\n")
	for i, v := range p.rules {
		r := obj(v)
		selector := ""
		switch r["type"] {
		case "domain":
			selector = "ip daddr @" + p.setName(i) + " "
		case "ip":
			selector = fmt.Sprintf("ip daddr @ip_%d ", i)
		case "any":
		default:
			continue
		}
		action := str(r["action"])
		netSpec := warpRuleNetwork(r)
		portClause := ""
		if port := str(r["port"]); port != "" {
			portClause = fmt.Sprintf("th dport { %s } ", port)
		}
		if action != "direct" && action != "block" && (netSpec == "{ tcp, udp, icmp }" || netSpec == "{ tcp, udp }") {
			fmt.Fprintf(&b, "  %smeta l4proto tcp %s%s comment \"rule-%d\"\n", selector, portClause, warpRuleVerdictWithObs(action, "tcp", uint32(i+1), true), i+1)
			fmt.Fprintf(&b, "  %smeta l4proto udp %s%s comment \"rule-%d\"\n", selector, portClause, warpRuleVerdictWithObs(action, "udp", uint32(i+1), true), i+1)
			if netSpec == "{ tcp, udp, icmp }" {
				fmt.Fprintf(&b, "  %smeta l4proto icmp %s comment \"rule-%d\"\n", selector, warpRuleVerdictWithObs(action, "icmp", uint32(i+1), false), i+1)
			}
			continue
		}
		recordObs := action != "direct" && action != "block" && (netSpec == "tcp" || netSpec == "udp")
		fmt.Fprintf(&b, "  %smeta l4proto %s %s%s comment \"rule-%d\"\n", selector, netSpec, portClause, warpRuleVerdictWithObs(action, netSpec, uint32(i+1), recordObs), i+1)
	}
	if p.fallback != "direct" && p.fallback != "block" {
		fmt.Fprintf(&b, "  meta l4proto tcp %s comment \"default-%s\"\n", warpRuleVerdictWithObs(p.fallback, "tcp", warpRuleDefaultCode, true), p.fallback)
		fmt.Fprintf(&b, "  meta l4proto udp %s comment \"default-%s\"\n", warpRuleVerdictWithObs(p.fallback, "udp", warpRuleDefaultCode, true), p.fallback)
		fmt.Fprintf(&b, "  meta l4proto icmp %s comment \"default-%s\"\n }\n", warpRuleVerdictWithObs(p.fallback, "icmp", warpRuleDefaultCode, false), p.fallback)
	} else {
		fmt.Fprintf(&b, "  meta l4proto { tcp, udp, icmp } %s comment \"default-%s\"\n }\n", warpRuleVerdict(p.fallback), p.fallback)
	}
	return b.String()
}

func warpPostObsChain(topology Topology, lan bool) string {
	var b strings.Builder
	b.WriteString(" chain postobs {\n  type filter hook postrouting priority 150; policy accept;\n")
	for _, proto := range []string{"tcp", "udp"} {
		if lan && topology.Interface != "" {
			fmt.Fprintf(&b, "  oifname \"CloudflareWARP\" meta mark 0x40000000 meta l4proto %s iifname %q update @obs_snat_lan_%s { ct reply ip daddr . ct reply proto-dst . ct original ip daddr . ct original proto-dst : ct original ip saddr . ct original proto-src } return\n", proto, topology.Interface, proto)
		}
		fmt.Fprintf(&b, "  oifname \"CloudflareWARP\" meta mark 0x40000000 meta l4proto %s update @obs_snat_host_%s { ct reply ip daddr . ct reply proto-dst . ct original ip daddr . ct original proto-dst : ct original ip saddr . ct original proto-src }\n", proto, proto)
	}
	b.WriteString(" }\n")
	return b.String()
}

func (a *App) warpRoutingRules(c M, topology Topology, dnsMode string, lan bool) (string, error) {
	p, err := a.compileWarpRoutingPolicy(c)
	if err != nil {
		return "", err
	}
	rules := warpHostRules
	if lan {
		rules = warpHostRulesForLAN(topology, dnsMode)
	}
	rules = strings.Replace(rules, "table ip foxray_warp_host {\n", "table ip foxray_warp_host {\n"+p.nftDefinitions(), 1)
	rules = strings.TrimSuffix(rules, "}\n") + warpPostObsChain(topology, lan) + "}\n"
	host := captureExclusionReturns(c, "host")
	local := captureExclusionReturns(c, "lan")
	for _, v := range arr(customVPNExclusions(c)["interfaces"]) {
		host += fmt.Sprintf("  oifname %q return\n", str(v))
		local += fmt.Sprintf("  iifname %q return\n", str(v))
	}
	for _, v := range arr(customVPNExclusions(c)["cidrs"]) {
		if prefix, e := netip.ParsePrefix(str(v)); e == nil && prefix.Addr().Is4() {
			line := "  ip daddr " + prefix.Masked().String() + " return\n"
			host += line
			local += line
		}
	}
	for _, v := range arr(c["bypass_ips"]) {
		if prefix, e := netip.ParsePrefix(str(v)); e == nil && prefix.Addr().Is4() {
			line := "  ip daddr " + prefix.Masked().String() + " return\n"
			host += line
			local += line
		} else if ip, e := netip.ParseAddr(str(v)); e == nil && ip.Is4() {
			line := "  ip daddr " + ip.String() + " return\n"
			host += line
			local += line
		}
	}
	rules = strings.Replace(rules, "  tcp dport { 80, 443 } meta mark set 0x40000000\n  udp dport 443 meta mark set 0x40000000", host+"  meta l4proto { tcp, udp } th dport 53 return\n  jump classify", 1)
	rules = strings.Replace(rules, "  tcp dport { 80, 443 } meta mark set 0x40000000 ct mark set 0x40000000\n  udp dport 443 meta mark set 0x40000000 ct mark set 0x40000000", local+"  meta l4proto { tcp, udp } th dport 53 return\n  jump classify", 1)
	// Established WARP flows retain their exit until they close.
	rules = strings.ReplaceAll(rules, "  ct direction reply return", "  ct direction reply return\n  ct mark 0x40000000 meta mark set 0x40000000 return")
	if uid := dnsmasqUID(); uid != "" {
		rules = strings.Replace(rules, "  ip daddr 127.0.0.1 return", "  ip daddr 127.0.0.1 return\n  meta skuid "+uid+" return", 1)
	}
	return rules, nil
}

// The caller retains the old table to roll back if configuration persistence fails.
func (a *App) syncActiveWarpRouting(c M) (string, error) {
	active, err := a.warpHostTableExists()
	if err != nil || !active {
		return "", err
	}
	previous, err := a.command(4, "", "nft", "list", "table", "ip", warpHostTable)
	if err != nil {
		return "", err
	}
	lan := strings.Contains(previous, "chain lan_prerouting")
	topology := Topology{}
	if lan {
		topology, err = CheckTopology()
		if err != nil {
			return "", err
		}
	}
	rules, err := a.warpRoutingRules(c, topology, warpLANDNSMode(previous), lan)
	if err != nil {
		return "", err
	}
	unlock, err := a.lockWarpPolicy()
	if err != nil {
		return "", err
	}
	defer unlock()
	script := "delete table ip " + warpHostTable + "\n" + rules
	p, err := a.compileWarpRoutingPolicy(c)
	if err != nil {
		return "", err
	}
	script += a.warpCachedDNSRules(p)
	if _, err = a.command(10, script, "nft", "-c", "-f", "-"); err != nil {
		return "", err
	}
	if _, err = a.command(10, script, "nft", "-f", "-"); err != nil {
		return "", err
	}
	return previous, nil
}

func (a *App) rememberWarpDNS(c M, raw []byte) error {
	domain, addresses := dnsConnectionAnswers(raw)
	if len(addresses) == 0 {
		return nil
	}
	p, ok := c["_warp_policy"].(*warpRoutingPolicy)
	if !ok {
		return errors.New("WARP 分流策略未就绪")
	}
	unlock, err := a.lockWarpPolicy()
	if err != nil {
		return err
	}
	defer unlock()
	// Confirm the active generation before touching its cache or sets.
	if _, err := a.command(3, "", "nft", "list", "chain", "ip", warpHostTable, "policy_version_"+p.version); err != nil {
		return errors.New("DNS 应答所属 WARP 策略已切换，未同步过期应答")
	}
	cache := a.readWarpDNSCache()
	items := obj(cache[domain])
	if items == nil {
		items = M{}
	}
	for ip, ttl := range addresses {
		if ip.Is4() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() {
			items[ip.String()] = now() + float64(max(1, min(ttl, 600))) + 5
		}
	}
	if len(cache) >= 4096 && cache[domain] == nil {
		return errors.New("WARP DNS 地址缓存已满")
	}
	cache[domain] = items
	var script strings.Builder
	for i, v := range p.rules {
		r := obj(v)
		if r["type"] != "domain" {
			continue
		}
		matched := false
		for _, v := range arr(r["targets"]) {
			if dnsDomainMatches(domain, str(v)) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		ips := []string{}
		for ip := range addresses {
			if ip.Is4() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() {
				ips = append(ips, ip.String())
			}
		}
		sort.Strings(ips)
		for _, ip := range ips {
			ttl := addresses[netip.MustParseAddr(ip)]
			if ttl == 0 {
				ttl = 1
			}
			if ttl > 600 {
				ttl = 600
			}
			// add is idempotent but does not refresh timeouts. The batch ensures
			// existence before delete/add, atomically refreshing without a routing gap.
			fmt.Fprintf(&script, "add element ip %s %s { %s timeout %ds }\ndelete element ip %s %s { %s }\nadd element ip %s %s { %s timeout %ds }\n", warpHostTable, p.setName(i), ip, ttl+5, warpHostTable, p.setName(i), ip, warpHostTable, p.setName(i), ip, ttl+5)
		}
	}
	if script.Len() == 0 {
		return writeJSON(filepath.Join(a.base, "rules", "warp-dns-addresses.json"), cache)
	}
	// Versioned set names prevent an in-flight answer from populating new rules.
	if _, err := a.command(3, script.String(), "nft", "-f", "-"); err != nil {
		return errors.New("DNS 应答已收到，但 WARP 分流地址同步失败，请重试")
	}
	if err := writeJSON(filepath.Join(a.base, "rules", "warp-dns-addresses.json"), cache); err != nil {
		return errors.New("WARP DNS 地址缓存保存失败")
	}
	return nil
}

func (a *App) readWarpDNSCache() M {
	cache := M{}
	_ = readJSON(filepath.Join(a.base, "rules", "warp-dns-addresses.json"), &cache)
	for domain, value := range cache {
		items := obj(value)
		for address, expiry := range items {
			ip, err := netip.ParseAddr(address)
			if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() || num(expiry) <= now() || num(expiry) > now()+606 {
				delete(items, address)
			}
		}
		if len(items) == 0 {
			delete(cache, domain)
		}
	}
	return cache
}

// Reclassify still-valid answers on restart and policy change. Client caches
// remain usable after dnsmasq is flushed; old verdicts are never persisted.
func (a *App) warpCachedDNSRules(p *warpRoutingPolicy) string {
	var b strings.Builder
	cache := a.readWarpDNSCache()
	for i, v := range p.rules {
		r := obj(v)
		if r["type"] != "domain" {
			continue
		}
		addresses := map[string]float64{}
		for domain, value := range cache {
			matched := false
			for _, target := range arr(r["targets"]) {
				if dnsDomainMatches(domain, str(target)) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			for address, expiry := range obj(value) {
				addresses[address] = max(addresses[address], num(expiry))
			}
		}
		for address, expiry := range addresses {
			fmt.Fprintf(&b, "add element ip %s %s { %s timeout %dms }\n", warpHostTable, p.setName(i), address, max(1, int((expiry-now())*1000)))
		}
	}
	return b.String()
}

func (a *App) invalidateDNSPolicies() {
	for _, d := range []*LANResolver{a.lanDNS, a.systemDNS, a.warpHostDNS, a.warpLANDNS["smart"], a.warpLANDNS["force"]} {
		if d != nil {
			d.invalidate()
		}
	}
}

func (a *App) restoreWarpRoutingPolicy() {
	a.mutate.Lock()
	defer a.mutate.Unlock()
	if captureMaintenanceActive(a.base) {
		return
	}
	a.mu.RLock()
	c := clone(a.cfg)
	a.mu.RUnlock()
	if yes(c["enabled"]) {
		return
	}
	if _, err := a.syncActiveWarpRouting(c); err != nil {
		a.audit("warp.policy.restore", "WARP 分流规则恢复失败 · "+err.Error(), false, nil)
		return
	}
	a.invalidateDNSPolicies()
	a.flushDNSMasqCache()
}
