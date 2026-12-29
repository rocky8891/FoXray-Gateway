package gateway

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// Preserve source positions even when a target cannot consume a selector.
// Never attach generated metadata to the editable or persisted rule maps.
type routingPlan struct {
	rows     []any
	first    int
	explicit bool
	fallback string
	private  []string
	excluded []any
}

func compileRoutingPlan(c M) routingPlan {
	p := routingPlan{rows: activeRules(c), first: ruleSetFirstRulePriority(c), explicit: explicitRuleSet(c), fallback: routingDefaultAction(c), excluded: arr(customVPNExclusions(c)["domains"])}
	if privateDomainBypass(c) {
		p.private = effectivePrivateDomains(c)
	}
	if !p.explicit && c["route_profile"] == "global" {
		p.fallback = "proxy"
	}
	return p
}

func rulePriority(r M, i, first int) string {
	if r["layer"] == "fallback" {
		return "default"
	}
	if first == 0 {
		return ""
	}
	return "P" + strconv.Itoa(first+i)
}

func configuredRuleName(r M) string {
	return firstNonempty(strings.TrimSpace(str(r["name"])), strings.TrimSpace(str(r["remark"])))
}

// Use the editor's visible name at match time. Only translate legacy defaults
// in their own subscription layer; a source kind alone cannot identify a name.
func routingRuleName(r M) string {
	name := configuredRuleName(r)
	switch {
	case r["layer"] == "direct_exception" && name == "GFWList 直连例外":
		return "直连域名列表"
	case r["layer"] == "public_list" && r["type"] == "domain" && name == "公共域名列表":
		switch r["action"] {
		case "direct":
			return "直连域名列表"
		case "proxy":
			return "代理域名列表"
		}
	}
	return name
}

func (p routingPlan) ruleNames() map[string]string {
	names := map[string]string{}
	if len(p.private) > 0 {
		names["P2"] = "私有域名直连"
	}
	if len(p.excluded) > 0 {
		names["vpn.excluded"] = "VPN 排除域名直连"
	}
	for i, v := range p.rows {
		r := obj(v)
		if yes(r["enabled"]) && r["layer"] != "fallback" {
			names[rulePriority(r, i, p.first)] = routingRuleName(r)
		}
	}
	return names
}

func priorityRuleLabel(tag, name string) string {
	if tag == "" || tag == "vpn.excluded" {
		return name
	}
	return tag + " · " + name
}

const quicBlockExplanation = "已启用「屏蔽代理 QUIC」，仅阻断该规则匹配的 QUIC 流量，其他流量仍按原规则处理。"

// Decorate the decision, never the editor name, selector or callback ID.
func quicBlockLabel(label string) string {
	if strings.HasSuffix(label, "（QUIC）") {
		return label
	}
	return label + "（QUIC）"
}

func (p routingPlan) engineRules(resolved []any, selected string, available map[string]bool) []any {
	rules := []any{}
	if len(p.private) > 0 {
		rules = append(rules, M{"type": "field", "inboundTag": []string{"tun"}, "domain": p.private, "outboundTag": "out-direct", "ruleTag": "P2"})
	}
	if len(p.excluded) > 0 {
		rules = append(rules, M{"type": "field", "inboundTag": []string{"tun"}, "domain": p.excluded, "outboundTag": "out-direct", "ruleTag": "vpn.excluded"})
	}
	return append(rules, renderEngineRulesWithPriority(resolved, selected, available, p.first)...)
}

func (p routingPlan) dnsRules() []any {
	rules := make([]any, 0, len(p.rows))
	for i, v := range p.rows {
		r := obj(v)
		// An IPv4-only legacy fallback is a packet selector, not a domain match.
		if geoKind(r) == "geoip" || r["layer"] == "fallback" {
			continue
		}
		row := clone(r)
		row["_priority"] = rulePriority(r, i, p.first)
		if geoKind(r) == "geosite" {
			row["_geo_tags"] = dnsAnyStrings(dnsOnlyStrings(r["targets"]))
		}
		rules = append(rules, row)
	}
	return rules
}

func ruleContext(tag string, r M, err error) error {
	return fmt.Errorf("分流规则 %s（%s） %w", tag, firstNonempty(str(r["name"]), str(r["type"])), err)
}

func (a *App) compileTunRules(plan routingPlan, c M, resolved []any, dnsServers []string, selected string, available map[string]bool, outs, probes []any) ([]any, error) {
	rules := probes
	if yes(c["dns_force_proxy"]) {
		rules = append(rules, M{"type": "field", "inboundTag": []string{"tun"}, "port": "53", "network": "tcp,udp", "outboundTag": "out-" + selected})
	}
	if len(dnsServers) > 0 && !yes(c["dns_force_proxy"]) {
		rules = append(rules, M{"type": "field", "inboundTag": []string{"tun"}, "ip": dnsServers, "port": "53", "network": "tcp,udp", "outboundTag": "out-direct"})
	}
	if plan.explicit {
		tag := "out-direct"
		if plan.fallback == "proxy" {
			tag = "out-" + selected
		}
		fallback := M{"type": "field", "inboundTag": []string{"tun"}, "outboundTag": tag, "ruleTag": "default"}
		if activeGeoStrategy(c) == "IPIfNonMatch" {
			fallback["ip"] = []string{"0.0.0.0/0", "::/0"}
		}
		rules = append(rules, fallback)
	} else if str(c["route_profile"]) == "gfwlist" {
		data := M{}
		if readJSON(filepath.Join(a.base, "rules", "gfwlist_domains.json"), &data) != nil {
			return nil, errors.New("GFWList 规则不存在，请先更新规则源")
		}
		for _, k := range []string{"direct", "proxy"} {
			domains := []string{}
			for _, d := range arr(data[k]) {
				domains = append(domains, "domain:"+str(d))
			}
			if len(domains) > 0 {
				tag := "out-" + selected
				if k == "direct" {
					tag = "out-direct"
				}
				rules = append(rules, M{"type": "field", "inboundTag": []string{"tun"}, "domain": domains, "outboundTag": tag})
			}
		}
		rules = append(rules, M{"type": "field", "inboundTag": []string{"tun"}, "outboundTag": "out-direct", "ruleTag": "default"})
	} else {
		rules = append(rules, M{"type": "field", "inboundTag": []string{"tun"}, "outboundTag": "out-" + selected, "ruleTag": "default"})
	}

	rules = append(plan.engineRules(resolved, selected, available), rules...)
	if yes(c["block_proxy_quic"]) {
		rules, _ = blockProxiedQUIC(rules, outs)
	}
	return rules, nil
}
