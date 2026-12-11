package gateway

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"time"
)

func exchangeWarpDNS(ctx context.Context, dialer *net.Dialer, server string, query []byte) (result []byte, issue error) {
	started := time.Now()
	transport := "udp"
	defer func() {
		dnsObserveAttempt(ctx, str(ctx.Value(dnsDiagnosticActionKey{})), server, transport, started, result, issue, validDNSReply(query, result))
	}()
	networks := []string{"udp4", "tcp4"}
	if net.ParseIP(server).To4() == nil {
		networks = []string{"udp6", "tcp6"}
	}
	for _, network := range networks {
		if strings.HasPrefix(network, "tcp") {
			transport = "udp→tcp"
		}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(server, "53"))
		if err != nil {
			return nil, err
		}
		if trace, ok := ctx.Value(dnsDiagnosticTraceKey{}).(*dnsDiagnosticTrace); ok {
			flow := M{"action": ctx.Value(dnsDiagnosticActionKey{}), "network": network[:3], "source": conn.LocalAddr().String(), "target": net.JoinHostPort(server, "53")}
			if trace.routes != nil {
				trace.routes.expectProbe(network[:3], str(flow["source"]), str(flow["target"]))
			}
			trace.mu.Lock()
			trace.flows = append(trace.flows, flow)
			trace.mu.Unlock()
		}
		if deadline, ok := ctx.Deadline(); ok {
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
		conn.Close()
		if err != nil {
			return nil, err
		}
		if !validDNSReply(query, answer) {
			return nil, errors.New("DNS 应答无效")
		}
		if answer[2]&2 == 0 {
			return answer, nil
		}
	}
	return nil, errors.New("DNS 应答截断")
}

func warpPrivateName(config M, name string) bool {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	return !strings.Contains(name, ".") || matchConfiguredPrivateDomain(name, effectivePrivateDomains(config)) || privateDomainMatches(name) || strings.HasSuffix(name, ".home.arpa") || strings.HasSuffix(name, ".in-addr.arpa") || strings.HasSuffix(name, ".ip6.arpa")
}

func (d *LANResolver) resolveWarpHost(ctx context.Context, raw []byte, name, original string) []byte {
	d.app.mu.RLock()
	privateServers := dnsPrivateServers(d.app.cfg, name)
	private := warpPrivateName(d.app.cfg, name)
	servers, _ := resolverServers(d.app.cfg, "dns_proxy_servers", defaultProxyDNSServers())
	direct, _ := directDNSServers(d.app.cfg)
	d.app.mu.RUnlock()
	if len(privateServers) > 0 {
		dnsObserveDecision(ctx, d.policySnapshot(), nil, "private", false, "域名指定上游")
		if response := tryWarpDNSUpstreams(dnsTraceAction(ctx, "private"), originalDNSDialer(), privateServers, raw); response != nil {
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
		dnsObserveDecision(ctx, d.policySnapshot(), nil, "private", false, "WARP 本地域名 · 系统路由")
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
		dnsObserveDecision(ctx, d.policySnapshot(), nil, "warp", d.warpLANMode == "smart", "WARP 接管策略")
	}
	if response := tryWarpDNSUpstreams(dnsTraceAction(ctx, action), dialer, servers, raw); response != nil {
		return response
	}
	if !private && d.warpLANMode == "smart" {
		if response := tryWarpDNSUpstreams(dnsTraceAction(ctx, "direct"), directDialer(), direct, raw); response != nil {
			return response
		}
	}
	return dnsErrorReply(raw, 2, false)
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
