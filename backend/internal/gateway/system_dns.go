package gateway

import (
	"context"
	"errors"
	"net"
	"os"
	"os/user"
	"strconv"
	"strings"
	"time"
)

const systemDNSPort = 1057
const managedDNSMasqFile = "/etc/dnsmasq.d/80-foxray-managed.conf"
const managedDNSMasqMarker = "# FoXray managed DNS entry"

// Distinguish the local adapter's budget from a caller cutting a request short.
var errSystemDNSBudget = errors.New("system DNS lookup budget exhausted")

func managedDNSMasq() bool {
	raw, e := os.ReadFile(managedDNSMasqFile)
	return e == nil && strings.HasPrefix(string(raw), managedDNSMasqMarker+"\n")
}

func dnsmasqUID() string {
	entry, e := user.Lookup("dnsmasq")
	if e != nil {
		return ""
	}
	if _, e = strconv.ParseUint(entry.Uid, 10, 32); e != nil {
		return ""
	}
	return entry.Uid
}

func localDNSBypassRules() string {
	text := "ip daddr 127.0.0.1 return; "
	if uid := dnsmasqUID(); uid != "" {
		text += "meta skuid " + uid + " return; "
	}
	return text
}

// The cache entry in dnsmasq always points at this local policy adapter. Its
// upstream configuration is the same saved configuration used for LAN DNS.
func (d *LANResolver) resolveSystemDNS(ctx context.Context, raw []byte, question dnsQuestion, network string) (response []byte) {
	name := question.name
	d.mu.Lock()
	d.queries++
	d.mu.Unlock()
	defer func() {
		if validDNSReply(raw, response) && response[3]&15 == 0 {
			d.mu.Lock()
			d.answers++
			d.mu.Unlock()
		}
	}()
	ctx, cancel := context.WithTimeoutCause(ctx, 7*time.Second, errSystemDNSBudget)
	defer cancel()
	warp, routeError := d.systemRoute(ctx)
	if routeError {
		return dnsErrorReply(raw, 2, false)
	}
	upstream := currentTopology().DNS
	if warp {
		// No conntrack peer context: dnsmasq is the client of this listener.
		return d.app.warpHostDNS.resolve(ctx, raw, upstream, network)
	}
	// dnsmasq serves host and LAN clients through the same policy adapter.
	if d.captureEnabled(ctx) {
		return d.app.lanDNS.resolve(ctx, raw, upstream, network)
	}
	c := d.requestPolicy(ctx)
	if reply := dnsRewriteReply(ctx, c, raw, question); reply != nil {
		return reply
	}
	privateSuffix, servers := dnsPrivateMatch(c, name)
	action, ruleID, ruleName, reason := "private", "dns-private-upstream:"+privateSuffix, "DNS例外 · 域名指定上游", "域名指定上游"
	if len(servers) == 0 {
		action, ruleID, ruleName, reason = "direct", "dns-system-direct", "default · 系统直连上游", "系统直连上游"
	}
	if len(servers) == 0 && warpPrivateName(c, name) {
		action, ruleID, ruleName, reason = "private", "dns-system-private", "DNS例外 · 系统本地域名上游", "系统本地域名上游"
		ip := net.ParseIP(upstream)
		if ip == nil || !ip.IsGlobalUnicast() || ip.IsLoopback() {
			return dnsErrorReply(raw, 2, false)
		}
		servers = []string{upstream}
	}
	if len(servers) == 0 {
		servers, _ = directDNSServers(c)
	}
	dnsObserveDecisionWithMeta(ctx, c, ruleID, ruleName, action, false, reason)
	ctx = withDNSTransportMode(ctx, dnsUpstreamTransport(c))
	if reply := tryWarpDNSUpstreams(dnsTraceAction(ctx, action), originalDNSDialer(), servers, raw); reply != nil {
		return reply
	}
	return dnsErrorReply(raw, 2, false)
}

func (a *App) flushDNSMasqCache() {
	if !managedDNSMasq() || a.readonly {
		return
	}
	_, _ = a.command(4, "", "systemctl", "kill", "--kill-who=main", "--signal=HUP", "dnsmasq.service")
}
