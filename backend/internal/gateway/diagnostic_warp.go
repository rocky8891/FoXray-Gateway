package gateway

import (
	"encoding/binary"
	"net"
	"strconv"
	"strings"
)

// Only a matching outbound IPv4 TCP SYN is accepted as interface evidence.
func matchesWarpDiagnosticSYN(packet []byte, target net.IP, sourcePort, targetPort uint16) bool {
	if len(packet) < 40 || packet[0]>>4 != 4 || packet[9] != 6 || binary.BigEndian.Uint16(packet[6:8])&0x3fff != 0 {
		return false
	}
	offset := int(packet[0]&15) * 4
	if offset < 20 || len(packet) < offset+20 || !net.IP(packet[16:20]).Equal(target) {
		return false
	}
	tcp := packet[offset:]
	return binary.BigEndian.Uint16(tcp[:2]) == sourcePort && binary.BigEndian.Uint16(tcp[2:4]) == targetPort && tcp[13]&0x12 == 0x02
}

func (a *App) warpDiagnosticRoute(scope, protocol, target string, port int) (string, bool) {
	if scope != "host" || (protocol != "tls" && protocol != "tcp" && protocol != "icmp") || net.ParseIP(target).To4() == nil || captureBypassAddress(strings.Split(warpCaptureBypassIPv4, ", "), target) {
		return "", false
	}
	if active, err := a.warpHostTableExists(); err != nil || !active {
		return "", false
	}
	a.mu.RLock()
	c := clone(a.cfg)
	a.mu.RUnlock()
	p, err := a.compileWarpRoutingPolicy(c)
	if err != nil {
		return "WARP 分流策略不可用", false
	}
	a.warpPolicyMu.Lock()
	cache := a.readWarpDNSCache()
	a.warpPolicyMu.Unlock()
	network := protocol
	if network == "tls" {
		network = "tcp"
	}
	action := p.packetAction(cache, target, network, port)
	if action == "direct" {
		return "活动分流规则 → 直连（规则推演，非逐包证据）", false
	}
	if action == "block" {
		return "活动分流规则 → 阻断（规则推演）", false
	}
	rows, err := a.commandJSON("ip", "-j", "-4", "route", "get", target, "mark", "0x40000000")
	if err == nil && len(rows) > 0 && str(obj(rows[0])["dev"]) == "CloudflareWARP" {
		return "活动分流规则 → WARP → CloudflareWARP（规则及带标记路由推演）", protocol != "icmp"
	}
	return "WARP 分流已命中，未确认带标记路由", protocol != "icmp"
}

func diagnosticSourcePort(source string) uint16 {
	_, p, err := net.SplitHostPort(source)
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseUint(p, 10, 16)
	return uint16(n)
}
