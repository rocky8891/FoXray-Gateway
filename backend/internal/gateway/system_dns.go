package gateway

import (
	"context"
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
func (d *LANResolver) resolveSystemDNS(ctx context.Context, raw []byte, name, network string) (response []byte) {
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
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	d.mu.Lock()
	if time.Since(d.systemRouteAt) > time.Second {
		active, e := d.app.warpHostTableExists()
		d.systemWarp = active
		d.systemRouteError = e != nil
		d.systemRouteAt = time.Now()
	}
	warp, routeError := d.systemWarp, d.systemRouteError
	d.mu.Unlock()
	if routeError {
		return dnsErrorReply(raw, 2, false)
	}
	d.app.mu.RLock()
	c := clone(d.app.cfg)
	applied := d.app.applied
	d.app.mu.RUnlock()
	upstream := currentTopology().DNS
	if warp {
		// No conntrack peer context: dnsmasq is the client of this listener.
		return d.app.warpHostDNS.resolve(ctx, raw, upstream, network)
	}
	// dnsmasq serves host and LAN clients through the same policy adapter.
	if applied && (yes(c["capture_host"]) || yes(c["capture_lan"])) && yes(c["lan_dns_intercept"]) {
		return d.app.lanDNS.resolve(ctx, raw, upstream, network)
	}
	servers := dnsPrivateServers(c, name)
	action, reason := "private", "域名指定上游"
	if len(servers) == 0 {
		action, reason = "direct", "系统直连上游"
	}
	if len(servers) == 0 && warpPrivateName(c, name) {
		action, reason = "private", "系统本地域名上游"
		ip := net.ParseIP(upstream)
		if ip == nil || !ip.IsGlobalUnicast() || ip.IsLoopback() {
			return dnsErrorReply(raw, 2, false)
		}
		servers = []string{upstream}
	}
	if len(servers) == 0 {
		servers, _ = directDNSServers(c)
	}
	dnsObserveDecision(ctx, c, nil, action, false, reason)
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
