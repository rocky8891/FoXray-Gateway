package gateway

import (
	"context"
	"encoding/json"
	"net"
	"strconv"
	"strings"
)

const (
	warpInternalEntry   = "WARP / 隧道地址"
	warpInternalRule    = "未确认"
	warpRuleDefaultCode = uint32(0xffff)
	warpEntryHostCode   = uint32(1)
	warpEntryLANCode    = uint32(2)
)

type warpSNATRecord struct {
	origSrc       string
	origDst       string
	entryCode     uint32
	lanIface      string
	fromConntrack bool
}

type warpAttributionContext struct {
	hostLocalIPs      map[string]bool
	hostBroadcasts    interfaceBroadcasts
	warpLocalIPs      map[string]bool
	warpHostIPs       map[string]bool
	xraySockets       map[string]bool
	warpHostActive    bool
	warpHostVersion   string
	warpHostLANIface  string
	warpHostSNAT      map[string]warpSNATRecord
	warpHostRules     map[string]uint32
	warpRuleSnapshots map[string]*proxyRuleSnapshot
}

func normalizeAddrHostPort(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	if idx := strings.IndexByte(host, '%'); idx >= 0 {
		host = host[:idx]
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return ""
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return ""
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(n))
}

func extractAddrIP(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		if ip := net.ParseIP(addr); ip != nil {
			return ip.String()
		}
		return ""
	}
	if idx := strings.IndexByte(host, '%'); idx >= 0 {
		host = host[:idx]
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return ""
	}
	return ip.String()
}

func parseIPAddrJSON(raw string, devices ...string) map[string]bool {
	return parseLinkAddresses(raw, nil, devices...)
}

// Reuse the same ip -j addr snapshot for local addresses and directed broadcasts.
// WireGuard links can have a prefix without an explicit "broadcast" field.
func parseLinkAddresses(raw string, broadcasts interfaceBroadcasts, devices ...string) map[string]bool {
	out := map[string]bool{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	allow := map[string]bool{}
	for _, d := range devices {
		if d != "" {
			allow[d] = true
		}
	}
	var links []struct {
		Ifname   string `json:"ifname"`
		AddrInfo []struct {
			Local     string `json:"local"`
			PrefixLen int    `json:"prefixlen"`
		} `json:"addr_info"`
	}
	if json.Unmarshal([]byte(raw), &links) != nil {
		return out
	}
	for _, link := range links {
		if len(allow) > 0 && !allow[link.Ifname] {
			continue
		}
		for _, info := range link.AddrInfo {
			ip := net.ParseIP(strings.TrimSpace(info.Local))
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
				continue
			}
			out[ip.String()] = true
			if broadcasts != nil && link.Ifname != "" && ip.To4() != nil && info.PrefixLen > 0 && info.PrefixLen <= 30 {
				mask := net.CIDRMask(info.PrefixLen, 32)
				network := ip.To4().Mask(mask)
				var dst [4]byte
				for i := range dst {
					dst[i] = network[i] | ^mask[i]
				}
				broadcasts[broadcastKey{link.Ifname, net.IP(dst[:]).String()}] = &net.IPNet{IP: network, Mask: mask}
			}
		}
	}
	return out
}

func parseXrayOwnedSockets(raw string) map[string]bool {
	out := map[string]bool{}
	for _, line := range textLines(raw) {
		if !strings.Contains(line, `("xray",`) {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 6 {
			continue
		}
		proto := strings.ToLower(f[0])
		if proto != "tcp" && proto != "udp" {
			continue
		}
		local := normalizeAddrHostPort(f[4])
		remote := normalizeAddrHostPort(f[5])
		if local == "" || remote == "" {
			continue
		}
		out[socketMetadataKey(proto, local, remote)] = true
	}
	return out
}

func nftProtoName(v any) string {
	switch x := v.(type) {
	case string:
		p := strings.ToLower(strings.TrimSpace(x))
		if p == "tcp" || p == "udp" {
			return p
		}
		if p == "6" {
			return "tcp"
		}
		if p == "17" {
			return "udp"
		}
	case float64:
		if int(x) == 6 {
			return "tcp"
		}
		if int(x) == 17 {
			return "udp"
		}
	case int:
		if x == 6 {
			return "tcp"
		}
		if x == 17 {
			return "udp"
		}
	}
	return ""
}

func nftMarkUint32(v any) (uint32, bool) {
	switch x := v.(type) {
	case float64:
		if x < 0 {
			return 0, false
		}
		return uint32(x), true
	case int:
		if x < 0 {
			return 0, false
		}
		return uint32(x), true
	case string:
		s := strings.TrimSpace(x)
		n, err := strconv.ParseUint(s, 0, 32)
		if err != nil {
			return 0, false
		}
		return uint32(n), true
	}
	return 0, false
}

func parseNFTFourTuple(v any) (src, dst string, ok bool) {
	m := obj(v)
	if inner := obj(m["elem"]); len(inner) > 0 {
		m = inner
	}
	if val := obj(m["val"]); len(val) > 0 {
		m = val
	}
	tuple := arr(m["concat"])
	if len(tuple) != 4 {
		return "", "", false
	}
	ip1, ip2 := str(tuple[0]), str(tuple[2])
	p1, err1 := integer(tuple[1], 0, 65535)
	p2, err2 := integer(tuple[3], 0, 65535)
	if err1 != nil || err2 != nil || net.ParseIP(ip1) == nil || net.ParseIP(ip2) == nil {
		return "", "", false
	}
	return net.JoinHostPort(ip1, strconv.Itoa(p1)), net.JoinHostPort(ip2, strconv.Itoa(p2)), true
}

func parseNFTTwoTuple(v any) (addr string, ok bool) {
	m := obj(v)
	if inner := obj(m["elem"]); len(inner) > 0 {
		m = inner
	}
	if val := obj(m["val"]); len(val) > 0 {
		m = val
	}
	tuple := arr(m["concat"])
	if len(tuple) != 2 {
		return "", false
	}
	ip := str(tuple[0])
	port, err := integer(tuple[1], 0, 65535)
	if err != nil || net.ParseIP(ip) == nil {
		return "", false
	}
	return net.JoinHostPort(ip, strconv.Itoa(port)), true
}

func parseWarpHostNFTAttribution(raw string) (version, lanIface string, snat map[string]warpSNATRecord, rules map[string]uint32) {
	snat = map[string]warpSNATRecord{}
	rules = map[string]uint32{}
	if strings.TrimSpace(raw) == "" {
		return "", "", snat, rules
	}
	var doc struct {
		NFTables []M `json:"nftables"`
	}
	if json.Unmarshal([]byte(raw), &doc) != nil {
		return "", "", snat, rules
	}
	for _, item := range doc.NFTables {
		if ch := obj(item["chain"]); len(ch) > 0 {
			name := str(ch["name"])
			if strings.HasPrefix(name, "policy_version_") {
				version = strings.TrimPrefix(name, "policy_version_")
			}
		}
		if rule := obj(item["rule"]); len(rule) > 0 && str(rule["chain"]) == "lan_prerouting" && lanIface == "" {
			for _, expr := range arr(rule["expr"]) {
				match := obj(obj(expr)["match"])
				left := obj(match["left"])
				if str(obj(left["meta"])["key"]) == "iifname" {
					if right := str(match["right"]); right != "" {
						lanIface = right
						break
					}
				}
			}
		}
	}
	for _, item := range doc.NFTables {
		m := obj(item["map"])
		if len(m) == 0 {
			continue
		}
		name := str(m["name"])
		for _, rawElem := range arr(m["elem"]) {
			pair := arr(rawElem)
			if len(pair) != 2 {
				continue
			}
			switch name {
			case "obs_rule_tcp", "obs_rule_udp":
				proto := strings.TrimPrefix(name, "obs_rule_")
				origSrc, origDst, ok := parseNFTFourTuple(pair[0])
				code, okCode := nftMarkUint32(pair[1])
				if !ok || !okCode {
					continue
				}
				rules[socketMetadataKey(proto, origSrc, origDst)] = code
			case "obs_snat_host_tcp", "obs_snat_host_udp", "obs_snat_lan_tcp", "obs_snat_lan_udp":
				entryCode := warpEntryHostCode
				proto := "tcp"
				if strings.HasPrefix(name, "obs_snat_lan_") {
					entryCode = warpEntryLANCode
				}
				if strings.HasSuffix(name, "_udp") {
					proto = "udp"
				}
				snatSrc, dst, okKey := parseNFTFourTuple(pair[0])
				origSrc, okVal := parseNFTTwoTuple(pair[1])
				if !okKey || !okVal {
					continue
				}
				key := socketMetadataKey(proto, snatSrc, dst)
				if prev, exists := snat[key]; !exists || entryCode > prev.entryCode {
					snat[key] = warpSNATRecord{origSrc: origSrc, origDst: dst, entryCode: entryCode, lanIface: lanIface}
				}
			}
		}
	}
	return version, lanIface, snat, rules
}

// Read-only fallback when an active foxray_warp_host table predates obs_snat.
func parseWarpHostConntrackFallback(raw string, warpHostIPs, hostLocalIPs map[string]bool, lanIface string) map[string]warpSNATRecord {
	out := map[string]warpSNATRecord{}
	for _, line := range textLines(raw) {
		fields := map[string][]string{}
		proto := ""
		for _, word := range strings.Fields(line) {
			if word == "tcp" || word == "udp" {
				proto = word
			}
			if pair := strings.SplitN(word, "=", 2); len(pair) == 2 {
				fields[pair[0]] = append(fields[pair[0]], pair[1])
			}
		}
		if proto == "" || len(fields["mark"]) == 0 || len(fields["src"]) < 2 || len(fields["dst"]) < 2 || len(fields["sport"]) < 2 || len(fields["dport"]) < 2 {
			continue
		}
		mark, err := strconv.ParseUint(fields["mark"][0], 0, 32)
		if err != nil || uint32(mark) != 0x40000000 {
			continue
		}
		snatIP := fields["dst"][1]
		if len(warpHostIPs) > 0 && !warpHostIPs[snatIP] {
			continue
		}
		origSrcIP := fields["src"][0]
		origSrc := net.JoinHostPort(origSrcIP, fields["sport"][0])
		dst := net.JoinHostPort(fields["dst"][0], fields["dport"][0])
		snatSrc := net.JoinHostPort(snatIP, fields["dport"][1])
		entryCode := warpEntryLANCode
		if hostLocalIPs[origSrcIP] {
			entryCode = warpEntryHostCode
		}
		out[socketMetadataKey(proto, snatSrc, dst)] = warpSNATRecord{
			origSrc:       origSrc,
			origDst:       dst,
			entryCode:     entryCode,
			lanIface:      lanIface,
			fromConntrack: true,
		}
	}
	return out
}

func warpPolicyRuleSnapshots(p *warpRoutingPolicy) map[string]*proxyRuleSnapshot {
	out := map[string]*proxyRuleSnapshot{}
	if p == nil || p.version == "" {
		return out
	}
	for i, v := range p.rules {
		r := obj(v)
		action := str(r["action"])
		if action == "direct" || action == "block" {
			continue
		}
		conds := []proxyRuleCondition{}
		kind := "默认"
		if r["type"] == "domain" {
			kind = "域名"
			vals := []string{}
			for _, item := range arr(r["targets"]) {
				if s := str(item); s != "" {
					vals = append(vals, s)
				}
			}
			if len(vals) > 0 {
				conds = append(conds, proxyRuleCondition{Field: "domain", Label: "目标域名", Values: append([]string{}, vals[:min(len(vals), 200)]...), Total: len(vals)})
			}
		} else if r["type"] == "ip" {
			kind = "IP"
			vals := []string{}
			for _, item := range arr(r["targets"]) {
				if s := str(item); s != "" {
					vals = append(vals, s)
				}
			}
			if len(vals) > 0 {
				conds = append(conds, proxyRuleCondition{Field: "ip", Label: "目标 IP", Values: append([]string{}, vals[:min(len(vals), 200)]...), Total: len(vals)})
			}
		}
		if port := str(r["port"]); port != "" {
			if kind == "默认" {
				kind = "端口"
			}
			conds = append(conds, proxyRuleCondition{Field: "port", Label: "目标端口", Values: []string{port}, Total: 1})
		}
		if netName := str(r["network"]); netName != "" && netName != "all" {
			if kind == "默认" {
				kind = "传输协议"
			}
			conds = append(conds, proxyRuleCondition{Field: "network", Label: "传输协议", Values: []string{netName}, Total: 1})
		}
		name, nameKey := routingRuleName(r), ""
		if name == "" {
			name = kind + "WARP"
		} else {
			nameKey = dnsPolicyFingerprint(M{"name": name})
		}
		if i < len(p.priorities) {
			name = priorityRuleLabel(p.priorities[i], name)
		}
		ruleID := "rule-" + strconv.Itoa(i+1)
		out[p.version+"/"+ruleID] = &proxyRuleSnapshot{
			nameKey:     nameKey,
			Name:        name,
			Explanation: "按 foxray_warp_host 规则顺序匹配，前面的规则未命中且满足本条所有条件时，标记 0x40000000 走 WARP 出口。",
			Position:    i + 1,
			Action:      "WARP",
			OutboundTag: "out-warp",
			Conditions:  conds,
		}
	}
	if p.fallback != "direct" && p.fallback != "block" {
		out[p.version+"/default-proxy"] = &proxyRuleSnapshot{
			Name:        "default · 默认WARP",
			Explanation: "foxray_warp_host 默认兜底规则：前面所有规则均未命中时，标记 0x40000000 走 WARP 出口。",
			Position:    len(p.rules) + 1,
			Action:      "WARP",
			OutboundTag: "out-warp",
			Conditions:  []proxyRuleCondition{},
		}
	}
	return out
}

func (m *ConnectionMonitor) collectWarpAttribution(ctx context.Context, xraySockets, hostCT string) *warpAttributionContext {
	attr := &warpAttributionContext{
		warpLocalIPs:      map[string]bool{},
		warpHostIPs:       map[string]bool{},
		xraySockets:       parseXrayOwnedSockets(xraySockets),
		warpHostSNAT:      map[string]warpSNATRecord{},
		warpHostRules:     map[string]uint32{},
		warpRuleSnapshots: map[string]*proxyRuleSnapshot{},
	}
	if raw, err := m.command(ctx, "ip", "netns", "exec", "foxray-warp", "ip", "-j", "addr", "show"); err == nil {
		attr.warpLocalIPs = parseIPAddrJSON(raw, "CloudflareWARP", "fw-uplink")
	}
	if raw, err := m.command(ctx, "ip", "-j", "addr", "show"); err == nil {
		attr.warpHostIPs = parseIPAddrJSON(raw, "CloudflareWARP")
		attr.hostBroadcasts = make(interfaceBroadcasts)
		attr.hostLocalIPs = parseLinkAddresses(raw, attr.hostBroadcasts)
	}
	if raw, err := m.command(ctx, "nft", "-j", "list", "table", "ip", warpHostTable); err == nil {
		attr.warpHostActive = true
		attr.warpHostVersion, attr.warpHostLANIface, attr.warpHostSNAT, attr.warpHostRules = parseWarpHostNFTAttribution(raw)
		if hostCT != "" {
			for key, rec := range parseWarpHostConntrackFallback(hostCT, attr.warpHostIPs, attr.hostLocalIPs, attr.warpHostLANIface) {
				if _, ok := attr.warpHostSNAT[key]; !ok {
					attr.warpHostSNAT[key] = rec
				}
			}
		}
		if attr.warpHostVersion != "" {
			m.app.mu.RLock()
			cfg := clone(m.app.cfg)
			m.app.mu.RUnlock()
			if policy, err := m.app.compileWarpRoutingPolicy(cfg); err == nil && policy.version == attr.warpHostVersion {
				attr.warpRuleSnapshots = warpPolicyRuleSnapshots(policy)
			}
		}
	}
	return attr
}
