package gateway

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"
)

type dnsTransportModeKey struct{}

func withDNSTransportMode(ctx context.Context, mode string) context.Context {
	return context.WithValue(ctx, dnsTransportModeKey{}, dnsUpstreamTransport(M{"dns_upstream_transport": mode}))
}

func dnsTransportModeFromContext(ctx context.Context) string {
	if ctx != nil {
		if mode, ok := ctx.Value(dnsTransportModeKey{}).(string); ok && mode != "" {
			return dnsUpstreamTransport(M{"dns_upstream_transport": mode})
		}
	}
	return defaultDNSUpstreamTransport
}

func exchangeWarpDNS(ctx context.Context, dialer *net.Dialer, server string, query []byte) (result []byte, issue error) {
	return exchangeDNSAddressWithMode(ctx, dialer, server, net.JoinHostPort(server, "53"), dnsTransportModeFromContext(ctx), query)
}

func exchangeDNSAddress(ctx context.Context, dialer *net.Dialer, server, address string, query []byte) (result []byte, issue error) {
	return exchangeDNSAddressWithMode(ctx, dialer, server, address, dnsTransportModeFromContext(ctx), query)
}

func exchangeDNSAddressWithMode(ctx context.Context, dialer *net.Dialer, server, address, mode string, query []byte) (result []byte, issue error) {
	started := time.Now()
	mode = dnsUpstreamTransport(M{"dns_upstream_transport": mode})
	transport := "udp"
	if mode == "tcp_prefer" || mode == "tcp_only" {
		transport = "tcp"
	}
	lastLocalAddr := ""
	defer func() {
		dnsObserveAttemptWithLocal(ctx, str(ctx.Value(dnsDiagnosticActionKey{})), server, transport, lastLocalAddr, started, result, issue, validDNSReply(query, result))
	}()
	udpNet, tcpNet := "udp4", "tcp4"
	if net.ParseIP(server).To4() == nil {
		udpNet, tcpNet = "udp6", "tcp6"
	}
	queryOnce := func(callCtx context.Context, network string) ([]byte, error) {
		conn, err := dialer.DialContext(callCtx, network, address)
		if err != nil {
			return nil, err
		}
		defer conn.Close()
		stop := context.AfterFunc(callCtx, func() { conn.Close() })
		defer stop()
		if conn.LocalAddr() != nil {
			lastLocalAddr = conn.LocalAddr().String()
		}
		if trace, ok := callCtx.Value(dnsDiagnosticTraceKey{}).(*dnsDiagnosticTrace); ok {
			flow := M{"action": callCtx.Value(dnsDiagnosticActionKey{}), "network": network[:3], "source": conn.LocalAddr().String(), "target": net.JoinHostPort(server, "53")}
			trace.expect(network[:3], str(flow["source"]), str(flow["target"]))
			trace.mu.Lock()
			trace.flows = append(trace.flows, flow)
			trace.mu.Unlock()
		}
		if deadline, ok := callCtx.Deadline(); ok {
			_ = conn.SetDeadline(deadline)
		}
		var answer []byte
		if strings.HasPrefix(network, "udp") {
			answer = make([]byte, 65535)
			if _, err = conn.Write(query); err == nil {
				var n int
				n, err = conn.Read(answer)
				answer = answer[:n]
			}
		} else {
			size := make([]byte, 2)
			binary.BigEndian.PutUint16(size, uint16(len(query)))
			if _, err = conn.Write(append(size, query...)); err == nil {
				if _, err = io.ReadFull(conn, size); err == nil {
					answer = make([]byte, int(binary.BigEndian.Uint16(size)))
					_, err = io.ReadFull(conn, answer)
				}
			}
		}
		if err != nil {
			return nil, err
		}
		if !validDNSReply(query, answer) {
			return nil, errors.New("DNS 应答无效")
		}
		return answer, nil
	}
	switch mode {
	case "udp_only":
		return queryOnce(ctx, udpNet)
	case "tcp_only":
		return queryOnce(ctx, tcpNet)
	case "tcp_prefer":
		tcpCtx := ctx
		var cancelTCP context.CancelFunc
		if deadline, ok := ctx.Deadline(); ok {
			if rem := time.Until(deadline); rem > 120*time.Millisecond {
				tcpCtx, cancelTCP = context.WithTimeout(ctx, min(rem*3/5, 1200*time.Millisecond))
			}
		}
		answer, err := queryOnce(tcpCtx, tcpNet)
		if cancelTCP != nil {
			cancelTCP()
		}
		if err == nil {
			return answer, nil
		}
		if ctx.Err() != nil {
			return nil, err
		}
		transport = "tcp→udp"
		return queryOnce(ctx, udpNet)
	default:
		answer, err := queryOnce(ctx, udpNet)
		if err != nil {
			return nil, err
		}
		if answer[2]&2 == 0 {
			return answer, nil
		}
		transport = "udp→tcp"
		answer, err = queryOnce(ctx, tcpNet)
		if err != nil {
			return nil, err
		}
		if answer[2]&2 == 0 {
			return answer, nil
		}
		return nil, errors.New("DNS 应答截断")
	}
}

func warpPrivateName(config M, name string) bool {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	return !strings.Contains(name, ".") || matchConfiguredPrivateDomain(name, effectivePrivateDomains(config)) || privateDomainMatches(name) || strings.HasSuffix(name, ".home.arpa") || strings.HasSuffix(name, ".in-addr.arpa") || strings.HasSuffix(name, ".ip6.arpa")
}

func warpPrivateDecision(c M, name string) (string, string) {
	if privateDomainBypass(c) && matchConfiguredPrivateDomain(strings.TrimSuffix(strings.ToLower(name), "."), effectivePrivateDomains(c)) {
		return "dns-warp-private-rule", "P2 · 私有域名直连"
	}
	return "dns-warp-private-domain", "WARP 本地域名直连"
}

func (d *LANResolver) resolveWarpHost(ctx context.Context, raw []byte, question dnsQuestion, original string) []byte {
	name := question.name
	d.mu.Lock()
	generation := d.policyGeneration
	d.mu.Unlock()
	c := d.requestPolicy(ctx)
	ctx = withDNSTransportMode(ctx, dnsUpstreamTransport(c))
	if reply := dnsRewriteReply(ctx, c, raw, question); reply != nil {
		if reply[3]&15 == 0 && reply[7] != 0 && question.kind == 1 {
			rec, _ := dnsRewriteMatch(c, name)
			if ip := net.ParseIP(rec.IPv4); ip.IsGlobalUnicast() && !ip.IsPrivate() {
				if err := d.app.rememberWarpDNS(c, reply); err != nil {
					dnsTraceStage(ctx, dnsRewriteWarpFailure)
					return dnsErrorReply(raw, 2, false)
				}
			}
		}
		return reply
	}
	privateSuffix, privateServers := dnsPrivateMatch(c, name)
	private := warpPrivateName(c, name)
	servers, _ := resolverServers(c, "dns_proxy_servers", defaultProxyDNSServers())
	direct, _ := directDNSServers(c)
	if len(privateServers) > 0 {
		dnsObserveDecisionWithMeta(ctx, c, "dns-private-upstream:"+privateSuffix, "DNS例外 · 域名指定上游", "private", false, "域名指定上游")
		if response := tryWarpDNSUpstreams(dnsTraceAction(ctx, "private"), originalDNSDialer(), privateServers, raw); response != nil {
			response = capWarpDNSTTL(response)
			if err := d.app.rememberWarpDNS(c, response); err != nil {
				return dnsErrorReply(raw, 2, false)
			}
			return response
		}
		return dnsErrorReply(raw, 2, false)
	}
	if !private {
		rawConfig, _ := os.ReadFile("/etc/resolv.conf")
		for _, line := range strings.Split(string(rawConfig), "\n") {
			fields := strings.Fields(strings.SplitN(line, "#", 2)[0])
			if len(fields) < 2 || (fields[0] != "search" && fields[0] != "domain") {
				continue
			}
			for _, suffix := range fields[1:] {
				suffix = strings.Trim(strings.ToLower(suffix), ".")
				if suffix != "" && (name == suffix || strings.HasSuffix(name, "."+suffix)) {
					private = true
				}
			}
		}
	}
	if len(servers) == 0 {
		servers = []string{"1.1.1.1", "8.8.8.8"}
	}
	dialer := warpDialer()
	action := "warp"
	if private {
		id, label := warpPrivateDecision(c, name)
		dnsObserveDecisionWithMeta(ctx, c, id, label, "private", false, "WARP 本地域名 · 系统路由")
		if peer, ok := ctx.Value(dnsOriginalPeerKey{}).(string); ok && d.warpLANMode == "" {
			original = dnsOriginalConntrack(peer, 1054)
		}
		if d.warpLANMode != "" {
			if ip := net.ParseIP(original); ip == nil || !ip.IsPrivate() {
				original = currentTopology().DNS
			}
			if ip := net.ParseIP(original); ip == nil || !ip.IsPrivate() {
				return dnsErrorReply(raw, 2, false)
			}
		}
		if ip := net.ParseIP(original); ip == nil || ip.To4() == nil {
			return dnsErrorReply(raw, 2, false)
		}
		servers = []string{original}
		dialer = originalDNSDialer()
		action = "private"
	}
	if !private {
		var rule M
		var ruleIdx int
		var err error
		action, rule, ruleIdx, err = warpDNSDecisionIndexed(c, name)
		if err != nil {
			return dnsErrorReply(raw, 2, false)
		}
		if rule != nil {
			prio := ""
			if p, ok := c["_warp_policy"].(*warpRoutingPolicy); ok && p != nil && ruleIdx >= 0 && ruleIdx < len(p.priorities) {
				prio = p.priorities[ruleIdx]
			}
			prio = dnsPriorityPrefix(rule, prio)
			ruleID := dnsRuleSnapshotID(rule, "warp-dns-rule-", ruleIdx+1)
			dnsObserveRule(ctx, c, rule, ruleID, prio, action, "WARP 活动分流规则")
		} else if action == "direct" {
			dnsObserveDecisionWithMeta(ctx, c, "warp-dns-default-direct", "default · 默认直连", action, false, "WARP 活动分流规则")
		} else {
			dnsObserveDecisionWithMeta(ctx, c, "warp-dns-default-warp", "default · 默认WARP", action, false, "WARP 活动分流规则")
		}
		if action == "block" {
			return dnsErrorReply(raw, 5, false)
		}
		if action == "direct" {
			servers, dialer = direct, directDialer()
		}
	}
	var response []byte
	if action == "direct" && !private && publicDNSGroup(servers) {
		response, _ = d.queryDirect(ctx, generation, servers, raw)
	} else {
		response = tryWarpDNSUpstreams(dnsTraceAction(ctx, action), dialer, servers, raw)
	}
	if response != nil {
		if !private {
			response = capWarpDNSTTL(response)
			if err := d.app.rememberWarpDNS(c, response); err != nil {
				dnsTraceStage(ctx, err.Error())
				return dnsErrorReply(raw, 2, false)
			}
		}
		return response
	}
	return dnsErrorReply(raw, 2, false)
}

func warpDNSDecision(c M, domain string) (string, M, error) {
	action, rule, _, err := warpDNSDecisionIndexed(c, domain)
	return action, rule, err
}

func warpDNSDecisionIndexed(c M, domain string) (string, M, int, error) {
	p, ok := c["_warp_policy"].(*warpRoutingPolicy)
	if !ok || yes(c["geo_error"]) {
		return "", nil, -1, errors.New("WARP 分流策略不可用")
	}
	for i, v := range p.rules {
		r := obj(v)
		// Ports describe the eventual connection, not the DNS transport.
		// A port-scoped rule cannot choose a universal upstream for a name.
		if str(r["network"]) == "icmp" || str(r["port"]) != "" {
			continue
		}
		matched := r["type"] == "any"
		if r["type"] == "domain" {
			matched = selectorHit(p.indexes, i, r, domain, "")

		}
		if matched {
			action := str(r["action"])
			if action == "proxy" {
				action = "warp"
			}
			return action, r, i, nil
		}
	}
	action := p.fallback
	if action == "proxy" {
		action = "warp"
	}
	return action, nil, -1, nil
}

// Keep client/cache lifetimes no longer than dynamic routing entries. Lowering
// TTLs is valid for signed DNS data; RRSIG original TTL remains untouched.
func capWarpDNSTTL(raw []byte) []byte {
	q, err := parseDNSQuestion(raw)
	if err != nil {
		return raw
	}
	result := append([]byte{}, raw...)
	_, lifetimes := dnsConnectionAnswers(raw)
	offset := q.end
	count := int(binary.BigEndian.Uint16(raw[6:8])) + int(binary.BigEndian.Uint16(raw[8:10])) + int(binary.BigEndian.Uint16(raw[10:12]))
	for i := 0; i < count; i++ {
		_, end, err := dnsName(raw, offset)
		if err != nil || end+10 > len(raw) {
			return raw
		}
		size := int(binary.BigEndian.Uint16(raw[end+8 : end+10]))
		offset = end + 10 + size
		if offset > len(raw) {
			return raw
		}
		if binary.BigEndian.Uint16(raw[end:end+2]) != 41 {
			ttl := binary.BigEndian.Uint32(raw[end+4 : end+8])
			if ttl > 600 {
				binary.BigEndian.PutUint32(result[end+4:end+8], 600)
			}
			kind := binary.BigEndian.Uint16(raw[end : end+2])
			if (kind == 1 && size == 4) || (kind == 28 && size == 16) {
				if ip, ok := netip.AddrFromSlice(raw[end+10 : offset]); ok {
					if lifetime, found := lifetimes[ip.Unmap()]; found {
						binary.BigEndian.PutUint32(result[end+4:end+8], lifetime)
					}
				}
			}
		}
	}
	return result
}

func tryWarpDNSUpstreams(ctx context.Context, dialer *net.Dialer, servers []string, raw []byte) []byte {
	for _, server := range servers {
		dnsTraceAttempt(ctx, str(ctx.Value(dnsDiagnosticActionKey{})), server)
		child, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		response, err := exchangeWarpDNS(child, dialer, server, raw)
		cancel()
		if err == nil && response[3]&15 != 2 && response[3]&15 != 5 {
			if trace, ok := ctx.Value(dnsDiagnosticTraceKey{}).(*dnsDiagnosticTrace); ok {
				trace.mu.Lock()
				trace.success = len(trace.flows) - 1
				trace.mu.Unlock()
			}
			return response
		}
	}
	return nil
}
