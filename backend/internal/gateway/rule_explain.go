package gateway

import (
	"fmt"
	"net/netip"
	"strings"
)

// Only claim coverage when a previous selector is provably broader. Do
// not infer regexp or keyword containment from a single example query.
func (p routingPlan) coverage(resolved []any) []string {
	type hit struct {
		tag, action string
		order       int
	}
	type scope struct {
		names map[string]hit
		ips   map[netip.Prefix]hit
		bits  map[int]bool
	}
	scopes := map[string]*scope{}
	out := []string{}
	for i, v := range resolved {
		r := obj(v)
		if !yes(r["enabled"]) || (r["type"] != "domain" && r["type"] != "ip") {
			continue
		}
		tag := rulePriority(r, i, p.first)
		if tag == "" {
			tag = fmt.Sprint(i + 1)
		}
		action := str(r["action"]) + "/" + str(r["node_id"])
		bound := strings.Join([]string{str(r["type"]), str(r["network"]), str(r["port"]), str(r["protocol"])}, "|")
		if scopes[bound] == nil {
			scopes[bound] = &scope{map[string]hit{}, map[netip.Prefix]hit{}, map[int]bool{}}
		}
		seen := scopes[bound]
		var prior hit
		overlaps := 0
		for _, v := range arr(r["targets"]) {
			t := str(v)
			var h hit
			consider := func(candidate hit) {
				if candidate.tag != "" && candidate.order < i && (h.tag == "" || candidate.order < h.order) {
					h = candidate
				}
			}
			if r["type"] == "ip" {
				prefix, e := netip.ParsePrefix(t)
				if e != nil {
					if addr, e := netip.ParseAddr(t); e == nil {
						prefix = netip.PrefixFrom(addr, addr.BitLen())
					}
				}
				if !prefix.IsValid() {
					continue
				}
				prefix = prefix.Masked()
				for n := range seen.bits {
					if n <= prefix.Bits() {
						consider(seen.ips[netip.PrefixFrom(prefix.Addr(), n).Masked()])
					}
				}
				if h.tag == "" {
					seen.ips[prefix] = hit{tag, action, i}
					seen.bits[prefix.Bits()] = true
				}
			} else {
				key := t
				if !strings.HasPrefix(t, "regexp:") && !strings.HasPrefix(t, "keyword:") {
					name := strings.ToLower(strings.TrimSuffix(t, "."))
					exact := strings.HasPrefix(name, "full:")
					name = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(name, "full:"), "domain:"), "*.")
					key = "domain:" + name
					if exact {
						key = "full:" + name
						consider(seen.names[key])
					}
					for part := name; part != ""; {
						consider(seen.names["domain:"+part])
						_, part, _ = strings.Cut(part, ".")
					}
				} else {
					consider(seen.names[key])
				}
				if h.tag == "" {
					seen.names[key] = hit{tag, action, i}
				}
			}
			if h.tag != "" {
				overlaps++
				if prior.tag == "" || prior.action == action {
					prior = h
				}
			}
		}
		if overlaps > 0 {
			reason := "重复或覆盖"
			if prior.action != action {
				reason = "出口冲突"
			}
			out = append(out, fmt.Sprintf("%s 有 %d/%d 项已被前序规则覆盖（如 %s），%s，按优先级匹配。", tag, overlaps, len(arr(r["targets"])), prior.tag, reason))
			if len(out) >= 12 {
				break
			}
		}
	}
	return out
}
func (a *App) explainSelector(c M, p routingPlan, resolved []any, priority, domain, ip string) string {
	for i, v := range p.rows {
		tag := rulePriority(obj(v), i, p.first)
		if tag == "" || tag != strings.TrimSuffix(priority, ".quic") {
			continue
		}
		row := obj(v)
		r := obj(resolved[i])
		kind := geoKind(row)
		if r["type"] == "ip" {
			domain = ""
		} else {
			ip = ""
		}
		addr, _ := netip.ParseAddr(ip)
		describe := func(src string, targets []string) string {
			for _, v := range targets {
				if r["type"] == "domain" && domain != "" && dnsDomainMatches(domain, v) {
					return src + " · " + v
				}
				if addr.IsValid() {
					if p, e := netip.ParsePrefix(v); e == nil && p.Contains(addr) {
						return src + " · " + v
					}
					if ip, e := netip.ParseAddr(v); e == nil && ip == addr {
						return src + " · " + v
					}
				}
			}
			return ""
		}
		if kind != "" {
			db, err := a.geoRead(kind, obj(obj(c["geo_library"])[kind]))
			if err != nil {
				return ""
			}
			for _, t := range arr(row["targets"]) {
				if s := describe(kind+":"+str(t), db[str(t)]); s != "" {
					return s
				}
			}
		} else if row["type"] == "subscription" {
			for _, k := range arr(row["targets"]) {
				entry := obj(resources(c)[str(k)])
				items, _ := a.resourceTargets(entry)
				if s := describe(str(entry["name"]), items); s != "" {
					return s
				}
			}
		} else {
			label := firstNonempty(routingRuleName(row), tag)
			if r["layer"] == "public_list" {
				label = "主订阅 · " + label
			}
			return describe(label, dnsOnlyStrings(r["targets"]))
		}
	}
	return ""
}
