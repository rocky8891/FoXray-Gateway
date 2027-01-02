package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// The resolver consumes a closed projection. Never persist an App, an engine
// field, a subscription, or the original (extensible) rule maps here.
type dnsRuleWire struct {
	ID, Type, Action, Network, Protocol, Port, Layer, Node string
	Name                                                   string   `json:",omitempty"`
	Priority                                               string   `json:",omitempty"`
	GeoTags                                                []string `json:",omitempty"`
	Enabled                                                bool
	Targets                                                []string
}
type dnsPrivateWire struct {
	Suffix  string
	Servers []string
}
type dnsPolicyWire struct {
	Cache                                       *dnsCacheConfig  `json:",omitempty"`
	Rewrites                                    []dnsRewriteWire `json:",omitempty"`
	Schema                                      int
	DisableDirectFallback                       bool     `json:",omitempty"`
	VPNDomains                                  []string `json:",omitempty"`
	LAN                                         bool
	Direct, Proxy                               []string
	Transport, Profile, DefaultAction           string
	ForceProxy, Explicit, PrivateBypass         bool
	Private                                     []dnsPrivateWire
	PrivateTargets, DirectDomains, ProxyDomains []string
	Ports                                       map[string]int
	Rules                                       []dnsRuleWire
	Warp                                        []dnsRuleWire
	WarpVersion, WarpFallback                   string
	ProxyPort                                   int `json:",omitempty"`
}
type dnsRuntimePolicy struct {
	digest    string
	lan, warp M
	enabled   bool
}
type dnsPolicyKey struct{}

func dnsOnlyStrings(v any) []string {
	if list, ok := v.([]string); ok {
		return slices.Clone(list)
	}
	out := make([]string, 0, len(arr(v)))
	for _, s := range arr(v) {
		if value, ok := s.(string); ok {
			out = append(out, value)
		}
	}
	return out
}
func dnsAnyStrings(v []string) []any {
	out := make([]any, len(v))
	for i, s := range v {
		out[i] = s
	}
	return out
}
func dnsWireRules(rows []any, warp bool, priorities []string, geoTags [][]string) []dnsRuleWire {
	out := make([]dnsRuleWire, len(rows))
	for i, v := range rows {
		r := obj(v)
		prio := str(r["_priority"])
		if prio == "" && i < len(priorities) {
			prio = priorities[i]
		}
		tags := dnsOnlyStrings(r["_geo_tags"])
		if len(tags) == 0 && i < len(geoTags) {
			tags = dnsOnlyStrings(geoTags[i])
		}
		out[i] = dnsRuleWire{ID: str(r["id"]), Name: configuredRuleName(r), Priority: prio, GeoTags: tags, Type: str(r["type"]), Action: str(r["action"]), Network: str(r["network"]), Protocol: str(r["protocol"]), Port: str(r["port"]), Layer: str(r["layer"]), Node: str(r["node_id"]), Enabled: yes(r["enabled"])}
		// Keep WARP row indexes stable, including non-DNS selectors.
		if !warp || r["type"] == "domain" {
			out[i].Targets = dnsOnlyStrings(r["targets"])
		}
	}
	return out
}
func dnsReadRules(rows []dnsRuleWire) []any {
	out := make([]any, len(rows))
	for i, r := range rows {
		m := M{"id": r.ID, "type": r.Type, "action": r.Action, "network": r.Network, "protocol": r.Protocol, "port": r.Port, "layer": r.Layer, "node_id": r.Node, "enabled": r.Enabled, "targets": dnsAnyStrings(r.Targets)}
		if r.Name != "" {
			m["name"] = r.Name
		}
		if r.Priority != "" {
			m["_priority"] = r.Priority
		}
		if len(r.GeoTags) > 0 {
			m["_geo_tags"] = dnsAnyStrings(r.GeoTags)
		}
		out[i] = m
	}
	return out
}
func (a *App) dnsWireSnapshot(warpRequired bool) (*dnsPolicyWire, error) {
	// Compilation is on the control path. Neither the store lock nor App.mu
	// is held while loading the Geo datasets and contacting the worker.
	a.mu.RLock()
	cfg := dnsCompileConfig(a.cfg)
	applied := a.applied
	selected := a.active
	a.mu.RUnlock()
	tmp := &App{base: a.base, cfg: cfg, active: selected}
	x := newLANResolver(tmp).policySnapshot()
	if yes(x["geo_error"]) {
		return nil, errors.New("DNS 规则未完成编译")
	}
	direct, err := directDNSServers(cfg)
	if err != nil {
		return nil, err
	}
	proxy, err := resolverServers(cfg, "dns_proxy_servers", defaultProxyDNSServers())
	if err != nil {
		return nil, err
	}
	if err = validateDNSPrivateUpstreams(cfg); err != nil {
		return nil, err
	}
	p := &dnsPolicyWire{Schema: 1, DisableDirectFallback: cfg["dns_direct_fallback"] == false, VPNDomains: dnsOnlyStrings(x["_vpn_domains"]), LAN: applied && (yes(cfg["capture_lan"]) || yes(cfg["capture_host"])) && yes(cfg["lan_dns_intercept"]), Direct: direct, Proxy: proxy, Transport: dnsUpstreamTransport(cfg), Profile: str(x["route_profile"]), DefaultAction: str(x["_default_action"]), ForceProxy: yes(x["dns_force_proxy"]), Explicit: yes(x["_explicit_rules"]), PrivateBypass: privateDomainBypass(cfg), PrivateTargets: effectivePrivateDomains(cfg), DirectDomains: dnsOnlyStrings(x["_direct_domains"]), ProxyDomains: dnsOnlyStrings(x["_proxy_domains"]), Rules: dnsWireRules(arr(x["custom_rules"]), false, nil, nil), Ports: map[string]int{}}
	cache, err := parseDNSCache(cfg)
	if err != nil {
		return nil, err
	}
	if cache != defaultDNSCache() {
		p.Cache = &cache
	}
	p.Rewrites, err = normalizeDNSRewrites(cfg)
	if err != nil {
		return nil, err
	}
	for _, v := range arr(cfg["dns_private_upstreams"]) {
		r := obj(v)
		if !dnsPrivateEnabled(r) {
			continue
		}
		servers := dnsOnlyStrings(r["servers"])
		for _, suffix := range dnsPrivateSuffixes(r) {
			p.Private = append(p.Private, dnsPrivateWire{suffix, servers})
		}
	}
	for id, port := range obj(x["_dns_node_ports"]) {
		p.Ports[id] = int(num(port))
	}
	p.ProxyPort = p.Ports[selected]
	w, err := a.compileWarpRoutingPolicy(cfg)
	if err != nil && warpRequired {
		return nil, err
	}
	if err == nil {
		p.Warp = dnsWireRules(w.rules, true, w.priorities, w.geoTags)
		p.WarpVersion = w.version
		p.WarpFallback = w.fallback
	}
	return p, nil
}

// Copy only selectors consumed by the DNS compiler. Never serialize node
// configurations or the rest of the management settings for this operation.
func dnsCompileConfig(cfg M) M {
	out := M{}
	for _, k := range []string{"enabled", "capture_host", "capture_lan", "lan_dns_intercept", "dns_cache", "dns_rewrites", "dns_private_upstreams", "dns_direct_servers", "dns_proxy_servers", "dns_force_proxy", "dns_direct_fallback", "dns_upstream_transport", "route_profile", "custom_rules", "active_rule_set", "geo_library", "capture_exclusions", "bypass_ips", "vpn_exclusions", "_private_domain_bypass"} {
		if v, ok := cfg[k]; ok {
			out[k] = v
		}
	}
	for _, v := range arr(cfg["rule_sets"]) {
		set := obj(v)
		if set["id"] != cfg["active_rule_set"] {
			continue
		}
		selected := M{}
		for _, k := range []string{"id", "profile", "rules", "explicit_rules", "manual_order", "private_domain_bypass", "private_domain_targets", "default_action"} {
			if value, ok := set[k]; ok {
				selected[k] = value
			}
		}
		out["rule_sets"] = []any{selected}
		break
	}
	var nodes []any
	for id := range enabledRuleNodes(cfg) {
		nodes = append(nodes, M{"id": id, "enabled": true})
	}
	out["endpoints"] = nodes
	return clone(out)
}
func (p *dnsPolicyWire) compile() (*dnsRuntimePolicy, error) {
	if p == nil || p.Schema != 1 {
		return nil, errors.New("DNS 策略格式不受支持")
	}
	x := M{"dns_direct_fallback": !p.DisableDirectFallback, "_vpn_domains": dnsAnyStrings(p.VPNDomains), "dns_direct_servers": dnsAnyStrings(p.Direct), "dns_proxy_servers": dnsAnyStrings(p.Proxy), "dns_force_proxy": p.ForceProxy, "dns_upstream_transport": p.Transport, "route_profile": p.Profile, "_explicit_rules": p.Explicit, "_default_action": p.DefaultAction, "_private_domain_targets": p.PrivateTargets, "_private_domain_bypass": p.PrivateBypass, "_direct_domains": dnsAnyStrings(p.DirectDomains), "_proxy_domains": dnsAnyStrings(p.ProxyDomains), "custom_rules": dnsReadRules(p.Rules)}
	if p.Cache != nil {
		if err := p.Cache.validate(); err != nil {
			return nil, err
		}
		x["_dns_cache"] = *p.Cache
	}
	// Preserve the precompiled regular expressions for the built-in list.
	if slices.Equal(p.PrivateTargets, privateDomainTargets) {
		x["_private_domain_targets"] = privateDomainTargets
	}
	private := []any{}
	for _, s := range p.Private {
		private = append(private, M{"suffix": s.Suffix, "servers": dnsAnyStrings(s.Servers)})
	}
	x["dns_private_upstreams"] = private
	if err := installDNSRewrites(x, p.Rewrites); err != nil {
		return nil, err
	}
	if err := validateDNSPrivateUpstreams(x); err != nil {
		return nil, err
	}
	if _, err := directDNSServers(x); err != nil {
		return nil, err
	}
	if _, err := resolverServers(x, "dns_proxy_servers", nil); err != nil {
		return nil, err
	}
	ports := M{}
	for k, v := range p.Ports {
		if v < 16100 || v > 65535 {
			return nil, errors.New("无效的 DNS 节点端口")
		}
		ports[k] = v
	}
	x["_dns_node_ports"] = ports
	if p.ProxyPort != 0 {
		found := false
		for _, port := range p.Ports {
			if port == p.ProxyPort {
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New("DNS 默认代理端口未对应已启用节点")
		}
		x["_dns_proxy_port"] = p.ProxyPort
	}
	id := fingerprint(p)
	x["_dns_policy_version"] = id[:16]
	w := M{}
	for k, v := range x {
		w[k] = v
	}
	if p.WarpVersion != "" {
		if len(p.WarpVersion) != 16 || (p.WarpFallback != "direct" && p.WarpFallback != "proxy") {
			return nil, errors.New("无效的 WARP 分流策略")
		}
		for _, c := range p.WarpVersion {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return nil, errors.New("无效的 WARP 策略代次")
			}
		}
		warpPriorities := make([]string, len(p.Warp))
		warpGeoTags := make([][]string, len(p.Warp))
		for i, wr := range p.Warp {
			warpPriorities[i] = wr.Priority
			if len(wr.GeoTags) > 0 {
				warpGeoTags[i] = slices.Clone(wr.GeoTags)
			}
		}
		w["_warp_policy"] = &warpRoutingPolicy{version: p.WarpVersion, rules: dnsReadRules(p.Warp), priorities: warpPriorities, geoTags: warpGeoTags, fallback: p.WarpFallback}
		w["_warp_policy_version"] = p.WarpVersion
		w["_dns_policy_version"] = p.WarpVersion
		if len(p.Rewrites) > 0 {
			w["_dns_policy_version"] = dnsPolicyFingerprint(M{"warp": p.WarpVersion, "rewrites": p.Rewrites})
		}
	} else {
		w["geo_error"] = true
	}
	shared := map[string]*selectorIndex{}
	x["_match"] = buildSelectors(arr(x["custom_rules"]), shared)
	if wp, ok := w["_warp_policy"].(*warpRoutingPolicy); ok {
		wp.indexes = buildSelectors(wp.rules, shared)
	}
	return &dnsRuntimePolicy{digest: id, lan: x, warp: w, enabled: p.LAN}, nil
}
func (d *LANResolver) requestPolicy(ctx context.Context) M {
	if p, _ := ctx.Value(dnsPolicyKey{}).(*dnsRuntimePolicy); p != nil {
		if d.warpHost {
			return p.warp
		}
		return p.lan
	}
	return d.policySnapshot()
}
func (d *LANResolver) captureEnabled(ctx context.Context) bool {
	if p, _ := ctx.Value(dnsPolicyKey{}).(*dnsRuntimePolicy); p != nil {
		return p.enabled
	}
	d.app.mu.RLock()
	defer d.app.mu.RUnlock()
	return d.app.applied && (yes(d.app.cfg["capture_lan"]) || yes(d.app.cfg["capture_host"])) && yes(d.app.cfg["lan_dns_intercept"])
}

// A generation change fences an in-flight nft check. Followers wait without
// blocking resolver bookkeeping. A failed or cancelled check never means direct.
func (d *LANResolver) systemRoute(ctx context.Context) (bool, bool) {
	for {
		d.mu.Lock()
		if time.Since(d.systemRouteAt) < time.Second {
			w, bad := d.systemWarp, d.systemRouteError
			d.mu.Unlock()
			return w, bad
		}
		if done := d.routeChecking; done != nil {
			d.mu.Unlock()
			select {
			case <-ctx.Done():
				return false, true
			case <-done:
				continue
			}
		}
		done := make(chan struct{})
		d.routeChecking = done
		version := d.policyGeneration
		d.mu.Unlock()
		active, err := d.app.warpHostTableExists()
		d.mu.Lock()
		valid := version == d.policyGeneration
		if valid {
			d.systemWarp, d.systemRouteError, d.systemRouteAt = active, err != nil, time.Now()
		}
		d.routeChecking = nil
		close(done)
		d.mu.Unlock()
		if ctx.Err() != nil {
			return false, true
		}
		if valid {
			return active, err != nil
		}
	}
}

type dnsStoredPolicy struct {
	Wire   *dnsPolicyWire
	Digest string
}

func dnsPolicyPath(base string) string { return filepath.Join(base, "private", "dns-policy-v1.json") }
func loadDNSPolicy(base string) (*dnsRuntimePolicy, error) {
	path := dnsPolicyPath(base)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || !securePlan(info) || info.Size() > dnsPolicyLimit {
		return nil, errors.New("DNS 策略文件权限或大小异常")
	}
	var saved dnsStoredPolicy
	if readJSON(path, &saved) != nil || saved.Wire == nil || fingerprint(saved.Wire) != saved.Digest {
		return nil, errors.New("DNS 策略文件校验失败")
	}
	return saved.Wire.compile()
}
func saveDNSPolicy(base string, p *dnsPolicyWire, id string) error {
	raw, err := json.Marshal(dnsStoredPolicy{p, id})
	if err != nil || len(raw) > dnsPolicyLimit {
		return errors.New("DNS 策略超出容量限制")
	}
	return atomicFile(dnsPolicyPath(base), raw, 0600)
}
func (d *LANResolver) initQueryContext(ctx context.Context) (context.Context, bool) {
	if w := d.app.dnsWorker; w != nil && ctx.Value(dnsPolicyKey{}) == nil {
		p := w.policy.Load()
		if p == nil {
			return ctx, false
		}
		ctx = context.WithValue(ctx, dnsPolicyKey{}, p)
	}
	return ctx, true
}
func (a *App) initDNSResolvers() {
	a.lanDNS = newLANResolver(a)
	a.systemDNS = newLANResolver(a)
	a.systemDNS.systemDNS = true
	a.warpHostDNS = newLANResolver(a)
	a.warpHostDNS.warpHost = true
	a.warpLANDNS = map[string]*LANResolver{}
	for _, mode := range []string{"smart", "force"} {
		d := newLANResolver(a)
		d.warpHost = true
		d.warpLANMode = mode
		a.warpLANDNS[mode] = d
	}
}
func (d *LANResolver) dnsPort() int {
	if d.systemDNS {
		return 1057
	}
	if !d.warpHost {
		return 1053
	}
	if d.warpLANMode == "" {
		return 1054
	}
	return warpLANDNSPort(d.warpLANMode)
}
func (a *App) resolverAt(port int) *LANResolver {
	switch port {
	case 1053:
		return a.lanDNS
	case 1054:
		return a.warpHostDNS
	case 1055:
		return a.warpLANDNS["smart"]
	case 1056:
		return a.warpLANDNS["force"]
	case 1057:
		return a.systemDNS
	}
	return nil
}
