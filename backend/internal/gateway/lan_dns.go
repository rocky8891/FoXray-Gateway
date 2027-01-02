package gateway

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const lanDNSPort = 1053
const lanDNSDirectPort = 16953
const lanDNSProxyPort = 16954

type LANResolver struct {
	cacheEpoch                   uint64
	app                          *App
	systemDNS                    bool
	systemRouteAt                time.Time
	routeChecking                chan struct{}
	stopOnCancel                 func() bool
	systemWarp, systemRouteError bool
	warpHost                     bool
	warpLANMode                  string
	mu                           sync.Mutex
	udp                          *net.UDPConn
	tcp                          net.Listener
	issue                        string
	queries, answers, failovers  uint64
	slots                        chan struct{}
	policy                       M
	policyGeneration             uint64
	cooldown                     map[string]time.Time
	proxy                        dnsProxyGuard
	proxyCache                   proxyAnswerCache
	direct                       dnsDirectGuard
	connectionDNS                dnsConnectionCache
	exchange                     func(context.Context, string, string, []byte) ([]byte, error)
}

func newLANResolver(a *App) *LANResolver {
	d := &LANResolver{app: a, slots: make(chan struct{}, 64), cooldown: map[string]time.Time{}}
	d.exchange = exchangeLANQuery
	return d
}
func (d *LANResolver) invalidate() {
	d.mu.Lock()
	d.policy = nil
	d.systemRouteAt = time.Time{}
	d.policyGeneration++
	d.clearProxyLocked()
	d.clearDirectLocked()
	d.cooldown = map[string]time.Time{}
	d.mu.Unlock()
}
func (d *LANResolver) policySnapshot() M {
	d.mu.Lock()
	cached := d.policy
	generation := d.policyGeneration
	d.mu.Unlock()
	if cached != nil {
		return cached
	}
	d.app.mu.RLock()
	fullConfig := dnsCompileConfig(d.app.cfg)
	selected := d.app.active
	d.app.mu.RUnlock()
	plan := compileRoutingPlan(fullConfig)
	c := M{"dns_private_upstreams": fullConfig["dns_private_upstreams"], "dns_direct_servers": fullConfig["dns_direct_servers"], "dns_upstream_transport": dnsUpstreamTransport(fullConfig), "dns_proxy_servers": fullConfig["dns_proxy_servers"], "dns_force_proxy": fullConfig["dns_force_proxy"], "dns_direct_fallback": fullConfig["dns_direct_fallback"] != false, "_explicit_rules": plan.explicit, "_default_action": plan.fallback, "_vpn_domains": plan.excluded}
	if cfg, err := parseDNSCache(fullConfig); err != nil {
		c["geo_error"] = true
	} else if cfg != defaultDNSCache() {
		c["_dns_cache"] = cfg
	}
	rewrites, rewriteErr := normalizeDNSRewrites(fullConfig)
	if rewriteErr != nil || installDNSRewrites(c, rewrites) != nil {
		c["_dns_rewrite_error"] = true
	}
	c["route_profile"] = fullConfig["route_profile"]
	c["_dns_active_set"] = fullConfig["active_rule_set"]
	c["_private_domain_bypass"] = privateDomainBypass(fullConfig)
	c["_private_domain_targets"] = effectivePrivateDomains(fullConfig)
	nodes := enabledRuleNodes(fullConfig)
	if d.warpHost {
		if p, err := d.app.compileWarpRoutingPolicy(fullConfig); err == nil {
			c["_warp_policy"] = p
			c["_warp_policy_version"] = p.version
		} else {
			c["geo_error"] = true
		}
	}
	ports := M{}
	var inbounds []any
	if readEngineField(filepath.Join(d.app.base, "engine.json"), "inbounds", &inbounds) == nil {
		for _, v := range inbounds {
			in := obj(v)
			id, ok := strings.CutPrefix(str(in["tag"]), "probe-")
			port := int(num(in["port"]))
			if ok && nodes[id] && in["listen"] == "127.0.0.1" && in["protocol"] == "http" && port >= 16100 && port <= 65535 {
				ports[id] = port
			}
		}
	}
	c["_dns_node_ports"] = ports
	if port, ok := ports[selected]; ok {
		c["_dns_proxy_port"] = port
	}
	dnsRules := plan.dnsRules()
	c["geo_library"] = fullConfig["geo_library"]
	if rows, err := d.app.resolveGeoRules(c, dnsRules); err == nil {
		c["custom_rules"] = rows
	} else {
		c["geo_error"] = true
	}
	if !yes(c["_explicit_rules"]) {
		domains := M{}
		_ = readJSON(filepath.Join(d.app.base, "rules", "gfwlist_domains.json"), &domains)
		c["_direct_domains"] = domains["direct"]
		c["_proxy_domains"] = domains["proxy"]
	}
	d.mu.Lock()
	if d.policyGeneration != generation {
		d.mu.Unlock()
		return d.policySnapshot()
	}
	if d.warpHost {
		if v := str(c["_warp_policy_version"]); v != "" {
			c["_dns_policy_version"] = v
			if len(rewrites) > 0 {
				c["_dns_policy_version"] = dnsPolicyFingerprint(M{"warp": v, "rewrites": rewrites})
			}
		} else {
			c["_dns_policy_version"] = dnsPolicyFingerprint(c)
		}
	} else {
		c["_dns_policy_version"] = dnsPolicyFingerprint(c)
	}
	c["_match"] = buildSelectors(arr(c["custom_rules"]), map[string]*selectorIndex{})
	d.policy = c
	d.mu.Unlock()
	if d.app != nil {
		d.app.dnsObservations.registerRuleSnapshots(str(c["_dns_policy_version"]), buildDNSRuleSnapshots(c, d.warpHost))
	}
	return c
}
func (d *LANResolver) status() M {
	if m := d.app.dnsControl; m != nil {
		return m.statusAt(d.dnsPort())
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	s := M{"ready": d.udp != nil && d.tcp != nil, "error": d.issue, "queries": d.queries, "answers": d.answers, "failovers": d.failovers}
	if !d.systemDNS {
		s["direct_guard"] = d.direct.statusLocked()
	}
	if !d.systemDNS && !d.warpHost {
		open := 0
		for _, e := range d.proxy.exits {
			if e.cancel != nil {
				open++
			}
		}
		s["proxy_guard"] = M{"open": open, "inflight": d.proxy.inflight, "trips": d.proxy.trips, "rejected": d.proxy.rejected, "probes": d.proxy.probes, "recovered": d.proxy.recovered,
			"cache_lookups": d.proxyCache.lookups, "cache_entries": len(d.proxyCache.entries), "cache_hits": d.proxyCache.hits, "stale_hits": d.proxyCache.stale, "merged": d.proxyCache.merged,
			"rejected_exit": d.proxy.limitedExit, "rejected_total": d.proxy.limitedTotal, "rejected_open": d.proxy.paused,
			"peak_inflight": d.proxy.peak, "peak_exit": d.proxy.peakExit, "last_probe_ms": d.proxy.lastProbeMS, "last_recovery_unix": d.proxy.lastRecovery}
	}
	return s
}
func (d *LANResolver) stop() {
	if d.app.dnsControl != nil {
		d.app.markDNSDirty()
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.policyGeneration++
	d.clearProxyLocked()
	d.clearDirectLocked()
	if d.stopOnCancel != nil {
		d.stopOnCancel()
		d.stopOnCancel = nil
	}
	if d.udp != nil {
		d.udp.Close()
		d.udp = nil
	}
	if d.tcp != nil {
		d.tcp.Close()
		d.tcp = nil
	}
	d.issue = ""
}
func (d *LANResolver) start() error {
	if d.app.dnsControl != nil {
		return d.app.prepareDNSListener(d.dnsPort())
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.udp != nil && d.tcp != nil {
		return nil
	}
	host, port := "0.0.0.0", lanDNSPort
	if d.warpHost {
		host, port = "127.0.0.1", 1054
		if d.warpLANMode != "" {
			host, port = "0.0.0.0", warpLANDNSPort(d.warpLANMode)
		}
	}
	if d.systemDNS {
		host, port = "127.0.0.1", systemDNSPort
	}
	tcp, err := net.Listen("tcp4", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		d.issue = "智能DNS监听端口不可用，原转发设置保持"
		return errors.New(d.issue)
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(host), Port: port})
	if err != nil {
		tcp.Close()
		d.issue = "智能DNS UDP监听不可用，原转发设置保持"
		return errors.New(d.issue)
	}
	if err = enableDNSOriginalDestination(udp); err != nil {
		udp.Close()
		tcp.Close()
		d.issue = "智能DNS原始目标读取不可用"
		return errors.New(d.issue)
	}
	d.tcp, d.udp, d.issue = tcp, udp, ""
	d.stopOnCancel = context.AfterFunc(d.app.ctx, func() { udp.Close(); tcp.Close() })
	go d.serveUDP(udp)
	go d.serveTCP(tcp)
	return nil
}
func lanDNSClientAllowed(ip net.IP) bool {
	_, prefix, err := net.ParseCIDR(currentTopology().LAN)
	return ip.IsLoopback() || err == nil && prefix.Contains(ip)
}
func (d *LANResolver) serveUDP(conn *net.UDPConn) {
	raw := make([]byte, 65535)
	oob := make([]byte, 256)
	for {
		n, on, _, peer, err := conn.ReadMsgUDP(raw, oob)
		if err != nil {
			return
		}
		if !lanDNSClientAllowed(peer.IP) {
			continue
		}
		original := dnsOriginalUDP(oob[:on])
		if d.warpLANMode != "" {
			original = dnsOriginalConntrack(peer.String(), warpLANDNSPort(d.warpLANMode))
			if original == "" {
				continue
			}
		}
		local := dnsLocalUDP(oob[:on])
		select {
		case d.slots <- struct{}{}:
		default:
			continue
		}
		go func(raw []byte, peer *net.UDPAddr, original, local string) {
			defer func() { <-d.slots }()
			ctx := d.app.dnsProbeContext(d.app.ctx, "udp", peer.String(), raw)
			ctx = context.WithValue(ctx, dnsObservationPeerKey{}, peer.String())
			if !d.systemDNS {
				ctx = context.WithValue(ctx, dnsOriginalPeerKey{}, peer.String())
			}
			response := d.resolve(ctx, raw, original, "udp")
			if len(response) > dnsUDPSize(raw) {
				response = dnsErrorReply(raw, 0, true)
			}
			if len(response) > 0 {
				d.connectionDNS.remember(endpointAddress(peer.String()), response, time.Now())
				writeDNSReplyUDP(conn, response, peer, local)
			}
		}(append([]byte{}, raw[:n]...), peer, original, local)
	}
}
func (d *LANResolver) serveTCP(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		peer, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
		if !lanDNSClientAllowed(net.ParseIP(peer)) {
			conn.Close()
			continue
		}
		select {
		case d.slots <- struct{}{}:
		default:
			conn.Close()
			continue
		}
		go func(conn net.Conn) {
			defer conn.Close()
			defer func() { <-d.slots }()
			original := dnsOriginalTCP(conn)
			for count := 0; count < 32; count++ {
				conn.SetDeadline(time.Now().Add(10 * time.Second))
				size := make([]byte, 2)
				if _, err := io.ReadFull(conn, size); err != nil {
					return
				}
				n := int(binary.BigEndian.Uint16(size))
				if n < 12 {
					return
				}
				raw := make([]byte, n)
				if _, err := io.ReadFull(conn, raw); err != nil {
					return
				}
				if d.warpLANMode != "" {
					original = dnsOriginalTCPPort(conn, 53)
					if original == "" {
						return
					}
				}
				ctx := d.app.dnsProbeContext(d.app.ctx, "tcp", conn.RemoteAddr().String(), raw)
				ctx = context.WithValue(ctx, dnsObservationPeerKey{}, conn.RemoteAddr().String())
				response := d.resolve(ctx, raw, original, "tcp")
				if len(response) == 0 {
					return
				}
				d.connectionDNS.remember(endpointAddress(conn.RemoteAddr().String()), response, time.Now())
				binary.BigEndian.PutUint16(size, uint16(len(response)))
				if _, err := conn.Write(append(size, response...)); err != nil {
					return
				}
			}
		}(conn)
	}
}
func (d *LANResolver) resolve(ctx context.Context, raw []byte, original, network string) (response []byte) {
	ctx, ready := d.initQueryContext(ctx)
	if !ready {
		return dnsErrorReply(raw, 2, false)
	}
	ctx, observation := d.observeDNS(ctx, raw, original, network)
	if observation != nil {
		defer func() { d.finishDNSObservation(observation, response) }()
	}
	question, err := parseDNSQuestion(raw)
	if err != nil || raw[2]&0x80 != 0 {
		return dnsErrorReply(raw, 1, false)
	}
	if d.systemDNS {
		dnsTraceStage(ctx, "FoXray 系统 DNS 入口 :1057")
		return d.resolveSystemDNS(ctx, raw, question, network)
	}
	if d.warpHost {
		dnsTraceStage(ctx, "FoXray WARP DNS 解析器")
		return d.resolveWarpHost(ctx, raw, question, original)
	}
	dnsTraceStage(ctx, "FoXray 智能 DNS 解析器 :1053")
	d.mu.Lock()
	generation := d.policyGeneration
	d.mu.Unlock()
	c := d.requestPolicy(ctx)
	if !d.captureEnabled(ctx) {
		return dnsErrorReply(raw, 5, false)
	}
	if reply := dnsRewriteReply(ctx, c, raw, question); reply != nil {
		d.mu.Lock()
		d.queries++
		if reply[3]&15 == 0 {
			d.answers++
		}
		d.mu.Unlock()
		return reply
	}
	if peer, ok := ctx.Value(dnsOriginalPeerKey{}).(string); ok && dnsNeedsOriginalIP(c) {
		resolved := dnsOriginalConntrack(peer, lanDNSPort)
		if resolved == "" {
			return dnsErrorReply(raw, 2, false)
		}
		original = resolved
		if row := dnsQueryObservationFrom(ctx); row != nil {
			row.OriginalDNS = original
		}
	}
	d.mu.Lock()
	d.queries++
	d.mu.Unlock()
	action, fallbackProxy := d.app.lanDNSDecisionContext(ctx, c, question.name, original, network)
	var privateServers []string
	if action == "private" {
		_, privateServers = dnsPrivateMatch(c, question.name)
	}
	if yes(c["geo_error"]) && len(privateServers) == 0 {
		return dnsErrorReply(raw, 2, false)
	}
	if action == "block" {
		return dnsErrorReply(raw, 5, false)
	}
	proxyServers, _ := resolverServers(c, "dns_proxy_servers", defaultProxyDNSServers())
	servers := proxyServers
	if action == "private" {
		servers = privateServers
	}
	if action == "direct" {
		servers, _ = directDNSServers(c)
	}
	transportMode := dnsUpstreamTransport(c)
	ctx = withDNSTransportMode(ctx, transportMode)
	request := ctx
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	directFailed := false
	if action == "direct" && publicDNSGroup(servers) {
		answer, mayFallback := d.queryDirect(ctx, generation, servers, raw)
		if answer != nil {
			d.mu.Lock()
			d.answers++
			d.mu.Unlock()
			return answer
		}
		if !mayFallback || !fallbackProxy {
			return dnsErrorReply(raw, 2, false)
		}
		directFailed = true
		servers = nil
	}
	candidates := []M{}
	for _, server := range servers {
		candidates = append(candidates, M{"action": action, "server": server})
	}
	if action == "direct" && fallbackProxy {
		for _, server := range proxyServers {
			candidates = append(candidates, M{"action": "proxy", "server": server})
		}
	}
	if len(candidates) == 0 {
		return dnsErrorReply(raw, 2, false)
	}
	// Cooldown only reorders servers within their group. Never send a
	// default-direct query to a proxy until the direct group has failed.
	d.mu.Lock()
	nowAt := time.Now()
	for start := 0; start < len(candidates); {
		end := start + 1
		for end < len(candidates) && candidates[end]["action"] == candidates[start]["action"] {
			end++
		}
		healthy, failed := []M{}, []M{}
		for _, candidate := range candidates[start:end] {
			key := str(candidate["action"]) + "|" + str(candidate["server"])
			if nowAt.Before(d.cooldown[key]) {
				failed = append(failed, candidate)
			} else {
				healthy = append(healthy, candidate)
			}
		}
		copy(candidates[start:end], append(healthy, failed...))
		start = end
	}
	d.mu.Unlock()
	var exit *dnsProxyExit
	var replied, transportFailure, refused bool
	for i, candidate := range candidates {
		if ctx.Err() != nil {
			break
		}
		act := str(candidate["action"])
		if exit == nil && proxyDNSAction(act) {
			// Only after routing and any mandatory direct attempts. Followers
			// wait outside both the exit budget and the failure counters.
			flight, answer := d.beginProxyQuery(ctx, generation, act, proxyServers, raw, question)
			if answer != nil {
				return answer
			}
			if flight != nil {
				defer func() {
					response = d.endProxyQuery(request, generation, flight, raw, response, refused)
				}()
			}
			e, key := d.admitProxy(ctx, c, generation, act)
			if e == nil {
				dnsTraceStage(ctx, key)
				return dnsErrorReply(raw, 2, false)
			}
			exit = e
			defer func() {
				ownBudget := request.Err() == nil || context.Cause(request) == errSystemDNSBudget
				d.finishProxy(e, key, act, proxyServers, replied, transportFailure && ownBudget)
			}()
		} else if exit != nil {
			// Another caller may have tripped the breaker during this attempt.
			d.mu.Lock()
			abort := generation != d.policyGeneration || exit.cancel != nil
			d.mu.Unlock()
			if abort {
				break
			}
		}
		dnsTraceAttempt(ctx, act, str(candidate["server"]))
		started := time.Now()
		attemptTimeout := proxyDNSTimeout
		if transportMode == "tcp_prefer" && (candidate["action"] == "direct" || candidate["action"] == "private" || candidate["action"] == "warp") {
			attemptTimeout = 1500 * time.Millisecond
		}
		child, cancelAttempt := context.WithTimeout(ctx, attemptTimeout)
		before := 0
		if row := dnsQueryObservationFrom(ctx); row != nil {
			before = len(row.Attempts)
		}
		response, err := d.exchange(child, str(candidate["action"]), str(candidate["server"]), raw)
		if row := dnsQueryObservationFrom(ctx); row != nil && len(row.Attempts) == before {
			dnsObserveAttempt(child, str(candidate["action"]), str(candidate["server"]), "tcp", started, response, err, validDNSReply(raw, response))
		}
		cancelAttempt()
		key := str(candidate["action"]) + "|" + str(candidate["server"])
		valid := err == nil && validDNSReply(raw, response)
		if exit != nil {
			// A long list can exhaust the request deadline. Count only failures
			// completed before it; a short client deadline alone is not a fault.
			replied = replied || valid
			refused = refused || (valid && response[3]&15 == 5)
			transportFailure = transportFailure || (!valid && ctx.Err() == nil)
		}
		if !valid || response[3]&15 == 2 || response[3]&15 == 5 {
			d.mu.Lock()
			if generation == d.policyGeneration && ctx.Err() == nil {
				d.cooldown[key] = time.Now().Add(30 * time.Second)
			}
			d.mu.Unlock()
			continue
		}
		if trace, ok := ctx.Value(dnsDiagnosticTraceKey{}).(*dnsDiagnosticTrace); ok {
			trace.mu.Lock()
			trace.success = len(trace.flows) - 1
			trace.mu.Unlock()
		}
		d.mu.Lock()
		if generation == d.policyGeneration {
			delete(d.cooldown, key)
		}
		d.answers++
		if i > 0 || directFailed {
			d.failovers++
		}
		d.mu.Unlock()
		return response
	}
	return dnsErrorReply(raw, 2, false)
}
func (a *App) lanDNSAction(c M, domain, original, network string) string {
	action, _ := a.lanDNSDecision(c, domain, original, network)
	return action
}
func (a *App) lanDNSDecision(c M, domain, original, network string) (string, bool) {
	return a.lanDNSDecisionContext(context.Background(), c, domain, original, network)
}
func (a *App) lanDNSDecisionContext(ctx context.Context, c M, domain, original, network string) (string, bool) {
	if suffix, servers := dnsPrivateMatch(c, domain); len(servers) > 0 {
		return dnsObserveDecisionWithMeta(ctx, c, "dns-private-upstream:"+suffix, "DNS例外 · 域名指定上游", "private", false, "域名指定上游")
	}
	if privateDomainBypass(c) && matchConfiguredPrivateDomain(domain, effectivePrivateDomains(c)) {
		return dnsObserveDecisionWithMeta(ctx, c, "dns-private-domain", "P2 · 私有域名直连", "direct", false, "私有域名直连")
	}
	for _, target := range arr(c["_vpn_domains"]) {
		if dnsDomainMatches(domain, str(target)) {
			return dnsObserveDecisionWithMeta(ctx, c, "dns-vpn-excluded", "VPN 排除域名直连", "direct", false, "VPN 排除")
		}
	}
	for index, v := range activeRules(c) {
		r := obj(v)
		// Generic IP bypass rules describe the original resolver's transport, not
		// the queried name. Only explicitly scoped DNS IP rules override smart DNS.
		if r["layer"] == "fallback" || (r["type"] == "ip" && str(r["port"]) == "") {
			continue
		}
		if !yes(r["enabled"]) || str(r["protocol"]) != "" || !dnsRulePort(str(r["port"])) {
			continue
		}
		if n := str(r["network"]); n != "tcp,udp" && n != "all" && n != network {
			continue
		}
		idx, _ := c["_match"].([]*selectorIndex)
		matched := r["type"] == "any" || selectorHit(idx, index, r, domain, original)

		if matched {
			reason := fmt.Sprintf("分流规则 %d", index+1)
			prio := dnsPriorityPrefix(r, "")
			ruleID := dnsRuleSnapshotID(r, "dns-rule-", index+1)
			if node := str(r["node_id"]); r["action"] == "proxy" && node != "" {
				if port := int(num(obj(c["_dns_node_ports"])[node])); port >= 16100 && port <= 65535 {
					act := "proxy-node:" + strconv.Itoa(port)
					return dnsObserveRule(ctx, c, r, ruleID, prio, act, reason)
				}
				return dnsObserveRule(ctx, c, r, ruleID, prio, "block", reason+" · 指定节点不可用")
			}
			if r["action"] == "warp" {
				return dnsObserveRule(ctx, c, r, ruleID, prio, "warp", reason)
			}
			act := str(r["action"])
			return dnsObserveRule(ctx, c, r, ruleID, prio, act, reason)
		}
	}
	if yes(c["dns_force_proxy"]) {
		return dnsObserveDecisionWithMeta(ctx, c, "dns-force-proxy", "DNS例外 · 强制代理 DNS", "proxy", false, "强制代理 DNS")
	}
	allowFallback := c["dns_direct_fallback"] != false
	if yes(c["_explicit_rules"]) || c["route_profile"] == "global" {
		if c["_default_action"] == "proxy" || (!yes(c["_explicit_rules"]) && c["route_profile"] == "global") {
			return dnsObserveDecisionWithMeta(ctx, c, "dns-default-proxy", "default · 默认代理", "proxy", false, "规则集默认代理")
		}
		return dnsObserveDecisionWithMeta(ctx, c, "dns-default-direct", "default · 默认直连", "direct", allowFallback, "规则集默认直连")
	}
	if strings.HasSuffix(domain, ".cn") || domain == "cn" {
		return dnsObserveDecisionWithMeta(ctx, c, "dns-cn-direct", "内置 · .cn 域名直连", "direct", allowFallback, ".cn 域名直连")
	}
	for _, v := range arr(c["_direct_domains"]) {
		if dnsDomainMatches(domain, str(v)) {
			return dnsObserveDecisionWithMeta(ctx, c, "dns-list-direct", "内置 · 直连域名清单", "direct", allowFallback, "直连域名清单")
		}
	}
	for _, v := range arr(c["_proxy_domains"]) {
		if dnsDomainMatches(domain, str(v)) {
			return dnsObserveDecisionWithMeta(ctx, c, "dns-list-proxy", "内置 · 代理域名清单", "proxy", false, "代理域名清单")
		}
	}
	return dnsObserveDecisionWithMeta(ctx, c, "dns-fallback-direct", "default · 默认直连", "direct", allowFallback, "默认直连")
}
func dnsRulePort(value string) bool {
	if value == "" {
		return true
	}
	for _, v := range strings.Split(value, ",") {
		bounds := strings.Split(v, "-")
		lo, e := strconv.Atoi(bounds[0])
		if e != nil {
			continue
		}
		hi := lo
		if len(bounds) == 2 {
			hi, _ = strconv.Atoi(bounds[1])
		}
		if lo <= 53 && 53 <= hi {
			return true
		}
	}
	return false
}
func dnsDomainMatches(domain, rule string) bool {
	rule = strings.TrimSpace(rule)
	if strings.HasPrefix(rule, "regexp:") {
		re, err := regexp.Compile(strings.TrimPrefix(rule, "regexp:"))
		return err == nil && re.MatchString(domain)
	}
	rule = strings.ToLower(strings.TrimSuffix(rule, "."))
	if strings.HasPrefix(rule, "keyword:") {
		return strings.Contains(domain, strings.TrimPrefix(rule, "keyword:"))
	}
	if strings.HasPrefix(rule, "full:") {
		return domain == strings.TrimPrefix(rule, "full:")
	}
	rule = strings.TrimPrefix(strings.TrimPrefix(rule, "domain:"), "*.")
	return domain == rule || strings.HasSuffix(domain, "."+rule)
}
func exchangeLANQuery(ctx context.Context, action, server string, query []byte) ([]byte, error) {
	// A direct resolver must work on networks that filter TCP/53. Keep the
	// bypass mark so UDP cannot re-enter our own DNS interception. Proxy
	// queries still use the selected core outbound through HTTP CONNECT.
	if action == "private" || action == "direct" {
		return exchangeWarpDNS(dnsTraceAction(ctx, action), originalDNSDialer(), server, query)
	}
	if action == "warp" {
		return exchangeWarpDNS(dnsTraceAction(ctx, action), warpDialer(), server, query)
	}
	port := lanDNSProxyPort
	if action == "direct" {
		port = lanDNSDirectPort
	} else if value, ok := strings.CutPrefix(action, "proxy-node:"); ok {
		n, e := strconv.Atoi(value)
		if e != nil || n < 16100 || n > 65535 {
			return nil, errors.New("DNS 代理节点不可用")
		}
		port = n
	}
	dialer := net.Dialer{}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetDeadline(deadline)
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	target := net.JoinHostPort(server, "53")
	if trace, ok := ctx.Value(dnsDiagnosticTraceKey{}).(*dnsDiagnosticTrace); ok {
		flow := M{"action": action, "network": "tcp", "source": conn.LocalAddr().String(), "target": target}
		trace.expect("tcp", str(flow["source"]), target)
		trace.mu.Lock()
		trace.flows = append(trace.flows, flow)
		trace.mu.Unlock()
	}
	if _, err = fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target); err != nil {
		return nil, err
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, &http.Request{Method: "CONNECT"})
	if err != nil {
		return nil, err
	}
	if response.StatusCode != 200 {
		return nil, errors.New("DNS上游代理连接未建立")
	}
	size := make([]byte, 2)
	binary.BigEndian.PutUint16(size, uint16(len(query)))
	if _, err = conn.Write(append(size, query...)); err != nil {
		return nil, err
	}
	if _, err = io.ReadFull(reader, size); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(size))
	if n < 12 {
		return nil, errors.New("DNS应答长度无效")
	}
	raw := make([]byte, n)
	_, err = io.ReadFull(reader, raw)
	return raw, err
}
func configureLANResolverEngine(engine M, selected string) {
	engine["inbounds"] = append(arr(engine["inbounds"]), M{"tag": "smartdns-direct", "listen": "127.0.0.1", "port": lanDNSDirectPort, "protocol": "http", "settings": M{}}, M{"tag": "smartdns-proxy", "listen": "127.0.0.1", "port": lanDNSProxyPort, "protocol": "http", "settings": M{}})
	outbounds := arr(engine["outbounds"])
	direct := false
	for _, v := range outbounds {
		if obj(v)["tag"] == "out-direct" {
			direct = true
		}
	}
	if !direct {
		outbounds = append(outbounds, M{"tag": "out-direct", "protocol": "freedom", "settings": M{"domainStrategy": "UseIPv4"}, "streamSettings": M{"sockopt": outboundSocket(false)}})
	}
	engine["outbounds"] = outbounds
	routing := obj(engine["routing"])
	routing["rules"] = append([]any{M{"type": "field", "inboundTag": []string{"smartdns-direct"}, "outboundTag": "out-direct"}, M{"type": "field", "inboundTag": []string{"smartdns-proxy"}, "outboundTag": "out-" + selected}}, arr(routing["rules"])...)
}
func lanDNSCaptureRules(c M, engineUID ...string) string {
	if !yes(c["lan_dns_intercept"]) || (!yes(c["capture_lan"]) && !yes(c["capture_host"])) {
		return ""
	}
	text := ""
	topology := currentTopology()
	lan := yes(c["capture_lan"]) && topology.Interface != "" && topology.LAN != ""
	for _, v := range arr(customVPNExclusions(c)["interfaces"]) {
		if str(v) == topology.Interface {
			lan = false
		}
	}
	if lan {
		text += fmt.Sprintf(" chain dns_prerouting { type nat hook prerouting priority -100; policy accept; %siifname %q ip saddr %s meta l4proto { tcp, udp } th dport 53 redirect to :%d; }\n", captureExclusionReturns(c, "lan"), topology.Interface, topology.LAN, lanDNSPort)
	}
	if yes(c["capture_host"]) && len(engineUID) > 0 {
		if _, err := strconv.Atoi(engineUID[0]); err == nil {
			skip := ""
			devices := []string{}
			for _, v := range arr(c["_dns_vpn_devices"]) {
				if safeName.MatchString(str(v)) {
					devices = append(devices, strconv.Quote(str(v)))
				}
			}
			if len(devices) > 0 {
				skip = "oifname { " + strings.Join(devices, ", ") + " } return; "
			}
			text += fmt.Sprintf(" chain dns_output { type nat hook output priority -100; policy accept; %smeta skuid %s return; socket mark 0x100cf return; meta l4proto { tcp, udp } th sport %d return; %s%smeta nfproto ipv4 meta l4proto { tcp, udp } th dport 53 redirect to :%d; }\n", localDNSBypassRules(), engineUID[0], lanDNSPort, skip, captureExclusionReturns(c, "host"), lanDNSPort)
		}
	}
	allowLAN := ""
	if lan {
		allowLAN = fmt.Sprintf("iifname %q ip saddr %s meta l4proto { tcp, udp } th dport %d accept; ", topology.Interface, topology.LAN, lanDNSPort)
	}
	text += fmt.Sprintf(" chain dns_input { type filter hook input priority -5; policy accept; iifname \"lo\" meta nfproto ipv4 meta l4proto { tcp, udp } th dport %d accept; %smeta nfproto ipv4 meta l4proto { tcp, udp } th dport %d drop; }\n", lanDNSPort, allowLAN, lanDNSPort)
	return text
}

type dnsOriginalPeerKey struct{}

func dnsNeedsOriginalIP(c M) bool {
	for _, v := range activeRules(c) {
		r := obj(v)
		if yes(r["enabled"]) && r["type"] == "ip" && str(r["port"]) != "" && dnsRulePort(str(r["port"])) {
			return true
		}
	}
	return false
}
