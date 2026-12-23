package gateway

import (
	"context"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// The CLI may report an IP without a port. A configured override and idle
// Happy Eyeballs sockets are not evidence of which port carries the tunnel.
func (a *App) observeWarpEndpoint(m M, pid, stats string) {
	ip := str(m["endpoint"])
	transport := str(m["transport"])
	fallback := transport == "MASQUE UDP" && str(m["masque_options"]) == "h3-with-h2-fallback" && !strings.Contains(stats, "HTTPS via UDP")
	reported := str(m["endpoint_address"]) != ""
	addr, err := netip.ParseAddr(ip)
	if (reported && !fallback) || err != nil || !addr.Is4() || !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return
	}
	if n, err := strconv.Atoi(pid); err != nil || n <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(a.ctx, 750*time.Millisecond)
	defer cancel()
	raw, err := a.runner.Run(ctx, []string{"ip", "netns", "exec", "foxray-warp", "ss", "-H", "-ntup", "dst", ip}, "")
	if err != nil {
		return
	}
	sockets := warpPeerSockets(raw, pid, ip)
	if fallback && len(sockets["tcp"]) > 0 {
		if len(sockets["udp"]) > 0 {
			return // No reported transport and both protocols have live sockets.
		}
		// Same TCP-only fallback as before, but scoped to the actual service.
		transport = "MASQUE TCP"
		m["transport"] = transport
	}
	proto := map[string]string{"MASQUE TCP": "tcp", "MASQUE UDP": "udp", "WireGuard UDP": "udp"}[transport]
	if reported || len(sockets[proto]) == 0 {
		return
	}
	tracks, err := a.runner.Run(ctx, []string{"ip", "netns", "exec", "foxray-warp", "conntrack", "-L", "-f", "ipv4", "-d", ip}, "")
	if err != nil || ctx.Err() != nil {
		return
	}
	if peer := uniqueWarpPeer(sockets[proto], proto, tracks); peer != "" {
		// A comparison can recheck this evidence; never persist it as an override.
		m["observed_endpoint_address"] = peer
	}
}

func warpPeerSockets(raw, pid, ip string) map[string]map[string]bool {
	peers := map[string]map[string]bool{"udp": {}, "tcp": {}}
	for _, line := range textLines(raw) {
		f := strings.Fields(line)
		if len(f) < 7 || peers[f[0]] == nil || f[1] != "ESTAB" || !strings.Contains(line, ",pid="+pid+",") {
			continue
		}
		src, dst := normalizeAddrHostPort(f[4]), normalizeAddrHostPort(f[5])
		peer, err := netip.ParseAddrPort(dst)
		if err != nil || peer.Port() == 0 || peer.Addr().String() != ip || src == "" {
			continue
		}
		peers[f[0]][socketMetadataKey(f[0], src, dst)] = true
	}
	return peers
}

func uniqueWarpPeer(sockets map[string]bool, proto, tracks string) string {
	var match string
	for _, line := range textLines(tracks) {
		if proto == "udp" && !strings.Contains(line, "[ASSURED]") {
			continue
		}
		for _, row := range parseTrackedConnections(line, "warp") {
			dst := str(row["destination"])
			if str(row["protocol"]) != proto || !sockets[socketMetadataKey(proto, str(row["source"]), dst)] {
				continue
			}
			if match != "" && match != dst {
				return ""
			}
			match = dst
		}
	}
	return match
}
